// Package api is a single transport-independent façade over the business
// services (video.Service and the optional metadata/cloud/task services). Both
// transports — the Wails desktop app (app.go) and the LAN HTTP server (server.go)
// — call exactly these methods, so read/write behaviour, validation and
// orchestration live in one place and can never drift between clients.
//
// Web-specific concerns (HTTP Range streaming, thumbnail URLs, the mobile SPA,
// Platform shell actions like open-in-file-manager) deliberately stay in their own
// layers and are not part of this façade.
package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"muse-app/backend/backup"
	"muse-app/backend/cloud"
	"muse-app/backend/jav"
	"muse-app/backend/javdb"
	"muse-app/backend/playlist"
	"muse-app/backend/scrapecheck"
	"muse-app/backend/similar"
	"muse-app/backend/subtitle"
	"muse-app/backend/tasks"
	"muse-app/backend/video"
	"muse-app/backend/watch"
)

// Recycle-bin retention policy. A trashed favorite is restorable for this long
// by default; the value is a user preference and is clamped to the same range
// everywhere the façade reads it. The default lives here (not in settings) so
// the domain is usable before any preference has been stored.
const (
	DefaultTrashRetentionDays = 14
	MinTrashRetentionDays     = 1
	MaxTrashRetentionDays     = 365
)

// TrashSnapshot is the recycle-bin read model. RetentionDays travels with the
// rows so a client can render "N days left" without a second settings read.
type TrashSnapshot struct {
	Videos        []video.Video `json:"videos"`
	RetentionDays int           `json:"retentionDays"`
}

// Library is the façade that owns the cross-service orchestration shared by
// both transports. It is safe for concurrent use by the desktop bindings and
// the HTTP handlers (the underlying services are themselves concurrency-safe).
type Library struct {
	videos *video.Service
	watch  *watch.Service
	jav    *jav.Service
	javdb  *javdb.Service
	cloud  *cloud.Service
	tasks  *tasks.Manager
	// playlists owns custom playlist CRUD and memberships; the pinned 稍后再看
	// playlist is synthesized over videos.watch_later_at in the façade.
	playlists *playlist.Service
	// subtitles owns the local speech-to-text + LLM proofreading pipeline.
	// Optional: tests that predate the pipeline leave it nil.
	subtitles *subtitle.Service
	// backup owns Cloudflare R2 backups through the bundled restic CLI.
	// Optional: nil on installations/tests that do not wire it.
	backup *backup.Service
	// subtitlePausedLoad / Save read and persist the global pipeline pause
	// switch (keeps the GPU free during gaming). nil keeps the pipeline running.
	subtitlePausedLoad func() (bool, error)
	subtitlePausedSave func(bool) error
	// subtitleConfigLoad / Save read and persist the model/environment settings
	// edited on 设置 → 字幕.
	subtitleConfigLoad func() (subtitle.Config, error)
	subtitleConfigSave func(subtitle.Config) error
	log                *slog.Logger
	// scrapeChecker probes the scrape sites for 设置 → 刮削与连通.
	scrapeChecker *scrapecheck.Checker
	// trashRetention reads the configured retention in days. nil falls back to
	// DefaultTrashRetentionDays.
	trashRetention func() int
	// now is the clock behind the retention sweep; tests replace it so the
	// boundary can be described without sleeping.
	now func() int64
}

// New builds the façade over the given services.
func New(videos *video.Service, log *slog.Logger) *Library {
	l := &Library{
		videos: videos, log: log,
		now: func() int64 { return time.Now().UnixMilli() },
	}
	// Automatic cleanup of a favorite whose file is gone while its volume is
	// attached enters the recycle bin with the missing reason. Wire the façade's
	// one soft-delete path here, so every caller — desktop, LAN server, tests —
	// gets the same orchestration instead of a bare flag update.
	if videos != nil {
		// Automatic cleanup of a missing file enters the recycle bin with the
		// "missing" reason.
		videos.SetMissingRemover(func(id int64) error {
			return l.trashVideo(id, video.TrashReasonMissing)
		})
	}
	return l
}

// SetJavService wires optional JAV metadata enrichment into the façade.
func (l *Library) SetJavService(svc *jav.Service) { l.jav = svc }

// SetJavDBService wires the browser-extension backed JavDB data service.
func (l *Library) SetJavDBService(svc *javdb.Service) { l.javdb = svc }

// SetCloudService wires optional WebDAV sources into the façade.
func (l *Library) SetCloudService(svc *cloud.Service) { l.cloud = svc }

// SetBackupService wires the Cloudflare R2 restic backup service into the
// façade.
func (l *Library) SetBackupService(svc *backup.Service) { l.backup = svc }

// SetScrapeChecker wires the site connectivity probe shared by both transports.
func (l *Library) SetScrapeChecker(checker *scrapecheck.Checker) { l.scrapeChecker = checker }

// SetPlaylistService wires custom playlist persistence into the façade.
func (l *Library) SetPlaylistService(svc *playlist.Service) { l.playlists = svc }

// SetTaskManager wires the unified background-task kernel. Production always
// sets it before exposing the façade; tests that predate the kernel can omit
// it and still exercise pure read/write methods.
func (l *Library) SetTaskManager(manager *tasks.Manager) { l.tasks = manager }

// scrapedCodes loads the authoritative 番号 per favorite for the video read
// model. It is deliberately best effort: a scrape result that cannot be read
// must not fail the library itself, so names simply fall back to file names.
func (l *Library) scrapedCodes() map[int64]string {
	if l.jav == nil {
		return nil
	}
	codes, err := l.jav.Codes()
	if err != nil {
		l.log.Warn("load scraped codes failed", "err", err)
		return nil
	}
	return codes
}

// scrapedTitles loads the scraped original title and Chinese translation per
// favorite. Best effort like scrapedCodes: without it a card simply keeps its
// previous display fallback instead of failing the library read.
func (l *Library) scrapedTitles() map[int64]jav.ScrapedTitle {
	if l.jav == nil {
		return nil
	}
	titles, err := l.jav.Titles()
	if err != nil {
		l.log.Warn("load scraped titles failed", "err", err)
		return nil
	}
	return titles
}

// scrapedActors loads the canonical cast per favorite for the video read
// model. Best effort like scrapedCodes: without a scrape result a favorite
// simply has no actors and never joins an automatic tab group.
func (l *Library) scrapedActors() map[int64][]string {
	if l.jav == nil {
		return nil
	}
	actors, err := l.jav.ActorsByVideo()
	if err != nil {
		l.log.Warn("load scraped actors failed", "err", err)
		return nil
	}
	return actors
}

// scrapedTags loads the scraped genre tags per favorite for the video read
// model. Best effort like scrapedActors: without a scrape result a favorite
// simply carries no tags and never matches a tag filter.
func (l *Library) scrapedTags() map[int64][]string {
	if l.jav == nil {
		return nil
	}
	tags, err := l.jav.TagsByVideo()
	if err != nil {
		l.log.Warn("load scraped tags failed", "err", err)
		return nil
	}
	return tags
}

// videoReadModel bundles the fields a Video carries only for reading. The maps
// are loaded once per batch by loadVideoReadModel and applied to every row.
type videoReadModel struct {
	codes     map[int64]string
	titles    map[int64]jav.ScrapedTitle
	actors    map[int64][]string
	tags      map[int64][]string
	sources   map[int64]cloud.SourceState
	backups   map[string]bool
	ratings   map[int64]javdb.Rating
	subtitles map[int64]subtitle.Languages
}

// loadVideoReadModel reads the projections a batch of favorites needs. Every
// individual read is best effort, so a broken scrape result leaves a field
// empty instead of failing the library.
func (l *Library) loadVideoReadModel() videoReadModel {
	return videoReadModel{
		codes:     l.scrapedCodes(),
		titles:    l.scrapedTitles(),
		actors:    l.scrapedActors(),
		tags:      l.scrapedTags(),
		sources:   l.cloudSources(),
		backups:   l.backedUpKeys(),
		ratings:   l.javdbRatings(),
		subtitles: l.subtitleLanguages(),
	}
}

// subtitleLanguages loads the finished subtitle languages per favorite for the
// card badge. Best effort like the other read-model projections: a missing or
// broken subtitle store only drops the badge, never fails the library read.
func (l *Library) subtitleLanguages() map[int64]subtitle.Languages {
	if l.subtitles == nil {
		return nil
	}
	langs, err := l.subtitles.Availability()
	if err != nil {
		l.log.Warn("load subtitle languages failed", "err", err)
		return nil
	}
	return langs
}

// apply fills the read-model fields: the authoritative 番号 and canonical cast,
// the 马赛克破解 tag, backup state and the cloud source badge.
func (m videoReadModel) apply(v *video.Video) {
	v.JavCode = m.codes[v.ID]
	v.CollectionCode, v.CollectionPart = jav.WorkIdentity(v.FileName, v.JavCode)
	if scraped, ok := m.titles[v.ID]; ok {
		v.JavTitle = scraped.Title
		v.JavTitleZh = scraped.TitleZh
	}
	v.Actors = m.actors[v.ID]
	if v.Actors == nil {
		// The API contract is an array, not JSON null; the workspace tab strip
		// iterates it without a nil guard.
		v.Actors = []string{}
	}
	v.Tags = m.tags[v.ID]
	if v.Tags == nil {
		// Same array contract as Actors: both clients treat a missing tag list
		// as "no tags" and iterate it directly.
		v.Tags = []string{}
	}
	if v.DeletedAt == 0 && v.JavCode != "" {
		v.BackedUp = m.backups[jav.DuplicateKey(v.JavCode, jav.PartForFile(v.FileName, v.JavCode))]
	}
	if v.SourceID > 0 {
		if source, ok := m.sources[v.SourceID]; ok {
			v.SourceName = source.Name
			v.SourceOffline = !source.Online
			v.SourceEnabled = source.Enabled
			if source.WebURL != "" && v.DeletedAt == 0 && source.Enabled {
				if fileURL, err := cloud.FileURL(source.WebURL, v.RemotePath); err == nil {
					v.CloudURL = fileURL
				}
			}
		} else if v.ArchiveSourceName != "" {
			v.SourceName = v.ArchiveSourceName
		}
		if v.DeletedAt > 0 {
			// Archived/trashed rows are historical: do not advertise a live
			// source or a playback URL.
			v.SourceOffline = false
			v.CloudURL = ""
		}
	}
	if rating, ok := m.ratings[v.ID]; ok {
		v.JavDBRating = rating.Value
		v.JavDBRatingCount = rating.Count
	}
	if avail, ok := m.subtitles[v.ID]; ok {
		v.HasZh = avail.HasZh
	}
}

// cloudSources loads the connection names/health the read model needs. It is
// best effort like the scrape read: a source that cannot be listed must not
// fail the library, it only leaves the badge/name empty.
func (l *Library) backedUpKeys() map[string]bool {
	if l.jav == nil {
		return nil
	}
	keys, err := l.jav.BackedUpKeys()
	if err != nil {
		l.log.Warn("load backed-up work keys failed", "err", err)
		return nil
	}
	return keys
}

func (l *Library) cloudSources() map[int64]cloud.SourceState {
	if l.cloud == nil {
		return nil
	}
	sources, err := l.cloud.SourceStates()
	if err != nil {
		l.log.Warn("load cloud source states failed", "err", err)
		return nil
	}
	return sources
}

// attachReadModel fills the read-model fields on a list of favorites. The
// projections live outside the videos table, so every read path that hands the
// UI a Video passes through here.
func (l *Library) attachReadModel(videos []video.Video) {
	if len(videos) == 0 {
		return
	}
	model := l.loadVideoReadModel()
	for i := range videos {
		model.apply(&videos[i])
	}
}

// attachReadModelOne is attachReadModel for a single favorite.
func (l *Library) attachReadModelOne(v *video.Video) {
	if v == nil {
		return
	}
	l.loadVideoReadModel().apply(v)
}

// ---- Reads (shared read model for both transports) ----

// ListVideos returns all favorites, most recently added first.
func (l *Library) ListVideos() ([]video.Video, error) {
	videos, err := l.videos.List()
	if err != nil {
		return nil, err
	}
	l.attachReadModel(videos)
	return videos, nil
}

// SearchVideos filters favorites by file name/path and by the scraped 番号,
// original title or Chinese translation. The scrape columns live in video_jav,
// so the façade merges a second id lookup instead of teaching the video
// repository about another domain's table.
func (l *Library) SearchVideos(keyword string) ([]video.Video, error) {
	videos, err := l.videos.Search(keyword)
	if err != nil {
		return nil, err
	}
	keyword = strings.TrimSpace(keyword)
	if l.jav != nil && keyword != "" {
		ids, err := l.jav.SearchTitleIDs(keyword)
		if err != nil {
			l.log.Warn("search scraped titles failed", "err", err)
		} else if len(ids) > 0 {
			seen := make(map[int64]struct{}, len(videos))
			for _, v := range videos {
				seen[v.ID] = struct{}{}
			}
			for _, id := range ids {
				if _, ok := seen[id]; ok {
					continue
				}
				v, err := l.videos.Get(id)
				if err != nil || v == nil {
					continue
				}
				seen[id] = struct{}{}
				videos = append(videos, *v)
			}
			// Keep the same newest-first order as video.Repository.Search.
			sort.SliceStable(videos, func(i, j int) bool {
				if videos[i].CreatedAt == videos[j].CreatedAt {
					return videos[i].ID > videos[j].ID
				}
				return videos[i].CreatedAt > videos[j].CreatedAt
			})
		}
	}
	l.attachReadModel(videos)
	return videos, nil
}

// ---- Similar videos (详情页底部推荐栏) ----

// SimilarVideo is one recommendation for the 类似影片 row: the favorite itself,
// the score that ordered it (for tests and diagnostics, not for display) and
// the human-readable reasons behind it.
type SimilarVideo struct {
	Video   video.Video `json:"video"`
	Score   float64     `json:"score"`
	Reasons []string    `json:"reasons"`
}

const (
	defaultSimilarLimit = 8
	maxSimilarLimit     = 40
)

// SimilarVideos returns up to limit favorites that look like videoID, best
// first. It is a read-only neighbour query over the scrape results — series,
// style tags, cast, label and release date — scored by backend/similar. Titles
// do not participate yet; the embedding pass is a separate milestone, so a
// library with sparse scrape results simply yields a shorter row.
//
// A favorite with no scrape result, a library smaller than the row and a
// videoID that no longer exists all return an empty slice: 「no neighbours」 is a
// state, not an error.
func (l *Library) SimilarVideos(videoID int64, limit int) ([]SimilarVideo, error) {
	out := make([]SimilarVideo, 0)
	if l.jav == nil || l.videos == nil {
		return out, nil
	}
	if limit <= 0 {
		limit = defaultSimilarLimit
	}
	if limit > maxSimilarLimit {
		limit = maxSimilarLimit
	}

	features, err := l.jav.SimilarFeatures()
	if err != nil {
		return nil, fmt.Errorf("load similar features: %w", err)
	}
	ranked := similar.NewCorpus(features).Rank(videoID, limit)
	if len(ranked) == 0 {
		return out, nil
	}

	// Hydrate through the shared read model, once for the whole row: the cards
	// need the same 番号/译名/演员 projection as every other list.
	videos := make([]video.Video, 0, len(ranked))
	scores := make([]similar.Result, 0, len(ranked))
	for _, r := range ranked {
		v, err := l.videos.Get(r.VideoID)
		if err != nil || v == nil {
			// The favorite was removed between the feature read and this one;
			// the rest of the row is still valid.
			continue
		}
		videos = append(videos, *v)
		scores = append(scores, r)
	}
	l.attachReadModel(videos)
	for i := range videos {
		out = append(out, SimilarVideo{
			Video:   videos[i],
			Score:   scores[i].Score,
			Reasons: scores[i].Reasons,
		})
	}
	return out, nil
}

// Video returns a single favorite by id.
func (l *Library) Video(id int64) (*video.Video, error) {
	v, err := l.videos.Get(id)
	if err != nil {
		return nil, err
	}
	l.attachReadModelOne(v)
	return v, nil
}

// MarkVideoOpened records a playback reported by a transport. The desktop
// records the timestamp inside Open; the LAN client hands playback to an
// external app, so the server never sees it and the client reports it here.
// The value is what the recently-played sort and view read.
func (l *Library) MarkVideoOpened(id int64) error {
	return l.videos.MarkOpened(id)
}

// SetVideoWatchLater adds or removes one favorite from 稍后再看. Both desktop
// and LAN transports use this façade so the queue and its timestamp agree.
func (l *Library) SetVideoWatchLater(id int64, watchLater bool) (*video.Video, error) {
	v, err := l.videos.SetWatchLater(id, watchLater)
	if err != nil {
		return nil, err
	}
	l.attachReadModelOne(v)
	return v, nil
}

// RefreshVolumes re-observes the volumes the favorites live on (is the external
// drive plugged in?) and returns what it saw. A volume that came back is
// reconciled: files that were only away stop being reported as missing, and
// files confirmed gone while the volume is attached are removed as favorites
// through RemoveVideo (records and generated assets only, never the source
// video). Both transports need this read: the desktop calls it on startup, the
// HTTP API exposes the answer as VolumeOffline on every video.
func (l *Library) RefreshVolumes() []video.VolumeChange {
	return l.videos.RefreshVolumes()
}

// ScanFileStatuses starts a 文件检测 pass: the startup file-existence check,
// on demand, so a file deleted or moved while the app runs does not have to wait
// for the next launch to be noticed. It returns immediately; the pass reports
// progress and its outcome through FileScanStatus (and, on the desktop, through
// the video:filescan events).
func (l *Library) ScanFileStatuses() video.FileScanStatus {
	return l.videos.ScanFileStatuses()
}

// FileScanStatus returns the current or last 文件检测 pass.
func (l *Library) FileScanStatus() video.FileScanStatus {
	return l.videos.FileScanStatus()
}

// ---- Writes (shared write model; the Web front-end simply does not expose
// these, keeping its capability surface intentional) ----

// mosaicRestoredFileName is the automatic rule behind the 马赛克破解 badge: a
// restored/mosaic-removed work is identified by "restored" or "ltx" in its file
// name. It deliberately lives beside the import path (not in the video domain),
// because the batch add, single add and cloud add must all apply the same rule.
func mosaicRestoredFileName(fileName string) bool {
	base := strings.ToLower(filepath.Base(fileName))
	return strings.Contains(base, "restored") || strings.Contains(base, "ltx")
}

// markMosaicRestored applies the file-name rule after a successful import. A
// failure only logs: the favorite itself was added and the badge can be filled
// in later by a re-add or a migration, so it must not fail the import.
func (l *Library) markMosaicRestored(videoID int64, fileName string) bool {
	if !mosaicRestoredFileName(fileName) {
		return false
	}
	if err := l.videos.SetMosaicRestored(videoID, true); err != nil {
		l.log.Warn("set mosaic restored marker failed", "id", videoID, "err", err)
		return false
	}
	return true
}

// AddVideo adds a single favorite and schedules background metadata scraping.
func (l *Library) AddVideo(path string) (*video.Video, error) {
	v, err := l.videos.AddVideo(path)
	if err != nil {
		return nil, err
	}
	if l.markMosaicRestored(v.ID, v.FileName) {
		// The flag is persisted; keep the returned object in sync so a caller
		// that renders it immediately already shows the badge.
		v.MosaicRestored = true
	}
	if l.jav != nil {
		if _, _, err := l.queueScrapeTask(v.ID, false, tasks.TriggerManual); err != nil && l.log != nil {
			l.log.Warn("queue scrape after add failed", "id", v.ID, "err", err)
		}
	}
	l.attachReadModelOne(v)
	return v, nil
}

// AddVideos adds a batch of paths, one independent result per file. Every
// successfully imported video is scheduled for background metadata scraping.
func (l *Library) AddVideos(paths []string) []video.AddVideoResult {
	results := l.videos.AddVideos(paths)
	for _, r := range results {
		if !r.Success {
			continue
		}
		// A relocated file already went through these rules when it was first
		// imported; re-applying them could mark a row the user had deliberately
		// kept unmarked.
		if !r.Relocated {
			l.markMosaicRestored(r.VideoID, r.Path)
		}
		if l.jav != nil {
			if _, _, err := l.queueScrapeTask(r.VideoID, false, tasks.TriggerManual); err != nil && l.log != nil {
				l.log.Warn("queue scrape after batch add failed", "id", r.VideoID, "err", err)
			}
		}
	}
	return results
}

// RemoveVideo moves a favorite to the recycle bin. It keeps the record, its
// generated images and scraped metadata, so a restore is a flag change.
//
// A record that is already gone removes cleanly rather than erroring: both
// clients report the outcome by reloading, so a list that went stale — a
// removed duplicate, another window, the LAN client — still ends up consistent
// instead of leaving a card that can never be dismissed.
func (l *Library) RemoveVideo(id int64) error {
	return l.trashVideo(id, video.TrashReasonUser)
}

// trashVideo is the one soft-delete orchestration. The reason only explains why
// the favorite left the library; both paths keep the same record.
func (l *Library) trashVideo(id int64, reason string) error {
	return l.videos.Trash(id, reason)
}

// RestoreVideo brings a trashed favorite back into the library. The record keeps
// its id, likes and scraped metadata; the video layer re-establishes its
// file status from the disk.
func (l *Library) RestoreVideo(id int64) error {
	v, err := l.videos.GetAny(id)
	if err != nil {
		return err
	}
	if v.IsRemote() {
		if l.cloud == nil {
			return fmt.Errorf("网盘服务未初始化")
		}
		conn, err := l.cloud.Connection(v.SourceID)
		if err != nil {
			return fmt.Errorf("原网盘连接已删除，无法恢复这条收藏")
		}
		if !conn.Enabled {
			return fmt.Errorf("请先在设置中启用该网盘，再恢复这条收藏")
		}
	}
	return l.videos.Restore(id)
}

// DeleteVideoPermanently is the only path that removes the database row and
// everything generated for it. It never touches the source video or the WebDAV
// file.
func (l *Library) DeleteVideoPermanently(id int64) error {
	if err := l.videos.Remove(id); err != nil {
		return err
	}
	if l.jav != nil {
		_ = l.jav.Delete(id)
	}
	if l.playlists != nil {
		// Membership rows are only associations; dropping them keeps the
		// playlist tables clean without ever touching a video file.
		_ = l.playlists.RemoveVideoFromAll(id)
	}
	return nil
}

// ListTrash returns the recycle bin, newest removal first, together with the
// current retention.
func (l *Library) ListTrash() (TrashSnapshot, error) {
	videos, err := l.videos.ListTrash()
	if err != nil {
		return TrashSnapshot{}, err
	}
	// A trashed favorite still shows under its scraped 番号 (or source name for
	// a cloud favorite), exactly as it did in the library.
	l.attachReadModel(videos)
	return TrashSnapshot{
		Videos:        videos,
		RetentionDays: l.TrashRetentionDays(),
	}, nil
}

// EmptyTrash permanently deletes every trashed favorite. Per-item failures are
// logged and left for the next sweep rather than stopping the whole bin.
func (l *Library) EmptyTrash() (int, error) {
	videos, err := l.videos.ListTrash()
	if err != nil {
		return 0, err
	}
	purged := 0
	for _, v := range videos {
		if err := l.DeleteVideoPermanently(v.ID); err != nil {
			l.log.Warn("empty trash: delete failed", "id", v.ID, "err", err)
			continue
		}
		purged++
	}
	if purged > 0 {
		l.log.Info("trash emptied", "count", purged)
	}
	return purged, nil
}

// TrashRetentionDays returns the effective retention, clamped to the supported
// range. A broken provider or an out-of-range preference falls back to the
// default rather than shortening or extending the policy silently.
func (l *Library) TrashRetentionDays() int {
	days := DefaultTrashRetentionDays
	if l.trashRetention != nil {
		days = l.trashRetention()
	}
	if !ValidTrashRetentionDays(days) {
		return DefaultTrashRetentionDays
	}
	return days
}

// ValidTrashRetentionDays reports whether days is an allowed retention.
func ValidTrashRetentionDays(days int) bool {
	return days >= MinTrashRetentionDays && days <= MaxTrashRetentionDays
}

// SetTrashRetention installs the settings reader behind the retention policy.
// It is called once at startup, before the sweep can run.
func (l *Library) SetTrashRetention(read func() int) {
	l.trashRetention = read
}

// PurgeExpiredTrash permanently deletes the trashed favorites whose retention
// has elapsed. It is safe to call repeatedly and while the app is running: the
// list is re-read from the database and each deletion is idempotent.
func (l *Library) PurgeExpiredTrash() (int, error) {
	videos, err := l.videos.ListTrash()
	if err != nil {
		return 0, err
	}
	now := l.now()
	cutoff := now - int64(l.TrashRetentionDays())*24*60*60*1000
	purged := 0
	for _, v := range videos {
		if v.DeletedAt <= 0 || v.DeletedAt > cutoff {
			continue
		}
		if err := l.DeleteVideoPermanently(v.ID); err != nil {
			l.log.Warn("trash purge: delete failed", "id", v.ID, "err", err)
			continue
		}
		purged++
	}
	if purged > 0 {
		l.log.Info("trash purged expired favorites", "count", purged, "retentionDays", l.TrashRetentionDays())
	}
	return purged, nil
}

// StartTrashPurge runs the retention sweep now and then on every interval.
// Retroactive changes to the retention are therefore picked up on the next
// tick; App.SetTrashRetentionDays additionally triggers one immediate pass.
// A non-positive interval uses one hour.
func (l *Library) StartTrashPurge(every time.Duration) (stop func()) {
	if every <= 0 {
		every = time.Hour
	}
	done := make(chan struct{})
	var once sync.Once
	go func() {
		if n, err := l.PurgeExpiredTrash(); err != nil {
			l.log.Warn("initial trash purge failed", "err", err)
		} else if n > 0 {
			l.log.Info("initial trash purge removed entries", "count", n)
		}
		ticker := time.NewTicker(every)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				if n, err := l.PurgeExpiredTrash(); err != nil {
					l.log.Warn("trash purge failed", "err", err)
				} else if n > 0 {
					l.log.Info("trash purge removed entries", "count", n)
				}
			}
		}
	}()
	return func() { once.Do(func() { close(done) }) }
}

// RemoveOrphanedImages deletes the generated thumbnails and scraped covers that
// no favorite refers to any more. It is the shared maintenance entry point: the
// desktop calls it in the background at startup, and the HTTP API exposes it so a
// headless LAN deployment can sweep the same folders.
func (l *Library) RemoveOrphanedImages() (video.ImageSweepResult, error) {
	return l.videos.RemoveOrphanedImages()
}

// VideoJav returns the scraped metadata for one favorite.
func (l *Library) VideoJav(videoID int64) (*jav.Detail, error) {
	if l.jav == nil {
		return nil, fmt.Errorf("jav service not configured")
	}
	return l.jav.Get(videoID)
}

// VideoMetadata returns the scraped metadata for every active favorite, keyed
// by video id. It is the batch read behind metadata filters, so a CLI or other
// client never has to issue one VideoJav lookup per row.
func (l *Library) VideoMetadata() (map[int64]jav.Detail, error) {
	if l.jav == nil {
		return nil, fmt.Errorf("jav service not configured")
	}
	return l.jav.Details()
}

func (l *Library) VideoJavTask(videoID int64) (*jav.Task, error) {
	if l.jav == nil {
		return nil, fmt.Errorf("jav service not configured")
	}
	return l.jav.GetTask(videoID)
}

// MaxJavCodeCheckCodes bounds one MatchJavCodes batch. A JavDB listing page
// renders tens of cards; the limit keeps a runaway client from turning the
// endpoint into a whole-library probe.
const MaxJavCodeCheckCodes = 100

// MatchJavCodes answers "is this work in the library?" for 番号 supplied by an
// outside caller (the JavDB browser extension). The codes are read off the
// page, so this method takes them verbatim — LookupKey only strips case and
// spacing, it never extracts anything.
//
// A favorite matches on either side of its own lifecycle: the 番号 the scraper
// recorded (video_jav.code) or, for a favorite that has not been scraped yet,
// the code candidates its file name spells out — the same candidates 查重
// groups on, so the extension and the duplicate panel agree on what a work is.
// Only the first file-name candidate counts: a name like
// "hhd800.com@ABW-180.mp4" carries an unrelated leading token, and reading the
// second candidate as the work would report false matches.
//
// Trashed and archived favorites are returned with InTrash set instead of being
// hidden: "the record is in the recycle bin" is a different answer from "not
// collected", and only the caller can decide what to show.
//
// Results follow the request order, with repeats from the request dropped. The
// read is read-only and safe to call concurrently.
func (l *Library) MatchJavCodes(codes []string) ([]jav.JavCodeCheck, error) {
	wanted := make([]string, 0, len(codes))
	index := make(map[string]int, len(codes))
	// Part keys ("ABC-123-1") whose base code happened to be asked for as well.
	// The base slot stays reserved for the bare work, so the index mapping is
	// completed after every request code has been registered.
	partBase := make(map[string]string, len(codes))
	for _, raw := range codes {
		key := jav.LookupKey(raw)
		if key == "" {
			continue
		}
		if _, seen := index[key]; seen {
			continue
		}
		if len(wanted) >= MaxJavCodeCheckCodes {
			return nil, fmt.Errorf("一次最多查询 %d 个番号", MaxJavCodeCheckCodes)
		}
		index[key] = len(wanted)
		wanted = append(wanted, key)
		// "ABC-123-1" also has to reach a favorite whose unscraped name is
		// keyed as ABC-123 + part 1, and "ABC-123-1" must not be reached by the
		// bare work ABC-123 — the episodes are separate works, exactly as 查重
		// treats them.
		if base := jav.ExtractNameCodes(key + ".mp4"); len(base) > 0 && base[0].Part != "" {
			partBase[key] = base[0].Code
		}
	}
	for partKey, base := range partBase {
		if _, taken := index[base]; !taken {
			index[base] = index[partKey]
		}
	}
	results := make([]jav.JavCodeCheck, len(wanted))
	for i, key := range wanted {
		results[i] = jav.JavCodeCheck{Code: key, Matches: []jav.JavCodeMatch{}}
	}
	if len(wanted) == 0 {
		return results, nil
	}

	videos, err := l.videos.List()
	if err != nil {
		return nil, err
	}
	// A favorite reaches the index through its 番号 or its file name. The
	// recorded 番号 is authoritative; the file name only speaks for a favorite
	// the scraper has not reached yet, and then only its first code candidate
	// ("hhd800.com@ABW-180.mp4" names the site before the work — reading the
	// second candidate would report false matches).
	//
	// The name contributes its base code and, for an episode, the 番号 + part
	// key 查重 groups on. A caller who names the episode ("ABC-123-1") is mapped
	// to the part key, which only an episode file carries, so the bare work
	// ABC-123 is not reported for it.
	keysByVideo := make(map[int64][]string, len(videos))
	record := func(v *video.Video) {
		keys := make([]string, 0, 2)
		if key := jav.LookupKey(v.JavCode); key != "" {
			if part := jav.PartForFile(v.FileName, v.JavCode); part != "" {
				keys = append(keys, jav.DuplicateKey(key, part))
			} else {
				keys = append(keys, key)
			}
		} else if candidates := jav.ExtractNameCodes(v.FileName); len(candidates) > 0 {
			first := candidates[0]
			if code := jav.LookupKey(first.Code); code != "" {
				if first.Part != "" {
					keys = append(keys, jav.DuplicateKey(code, first.Part))
				} else {
					keys = append(keys, code)
				}
			}
		}
		keysByVideo[v.ID] = keys
	}
	model := l.loadVideoReadModel()
	for i := range videos {
		model.apply(&videos[i])
		record(&videos[i])
	}
	// Trashed and archived rows live outside List(); they are read so a binned
	// copy is reported as binned rather than as absent. The read model only
	// speaks for live favorites, so their 番号 is looked up on its own below.
	trashed, err := l.videos.ListTrash()
	if err != nil {
		l.log.Warn("load recycle bin for code check failed", "err", err)
	}
	archived, err := l.videos.ListArchived()
	if err != nil {
		l.log.Warn("load archive for code check failed", "err", err)
	}
	bin := make([]video.Video, 0, len(trashed)+len(archived))
	bin = append(bin, trashed...)
	bin = append(bin, archived...)
	for i := range bin {
		record(&bin[i])
	}

	for _, v := range videos {
		l.matchJavCode(&v, false, keysByVideo[v.ID], index, results)
	}
	for i := range bin {
		l.matchJavCode(&bin[i], true, keysByVideo[bin[i].ID], index, results)
	}
	for i := range results {
		sort.SliceStable(results[i].Matches, func(a, b int) bool {
			left, right := results[i].Matches[a], results[i].Matches[b]
			if left.CreatedAt != right.CreatedAt {
				return left.CreatedAt > right.CreatedAt
			}
			return left.VideoID > right.VideoID
		})
	}
	return results, nil
}

// matchJavCode records v under every queried code it holds.
func (l *Library) matchJavCode(v *video.Video, inTrash bool, keys []string, index map[string]int, results []jav.JavCodeCheck) {
	// A favorite can be reached by both its recorded code and its file name, and
	// two names can resolve to one queried code; it is reported once per code.
	reported := make(map[int]struct{}, len(keys))
	for _, key := range keys {
		pos, ok := index[key]
		if !ok {
			continue
		}
		if _, done := reported[pos]; done {
			continue
		}
		reported[pos] = struct{}{}
		results[pos].Matches = append(results[pos].Matches, javCodeMatchOf(v, inTrash))
	}
}

// javCodeMatchOf projects a favorite into the card-sized shape the extension
// needs. The caller has already filled the read-model fields.
func javCodeMatchOf(v *video.Video, inTrash bool) jav.JavCodeMatch {
	label := v.Title
	if strings.TrimSpace(label) == "" {
		label = v.JavCode
	}
	if strings.TrimSpace(label) == "" {
		label = v.FileName
	}
	actors := v.Actors
	if actors == nil {
		actors = []string{}
	}
	return jav.JavCodeMatch{
		Code:          v.JavCode,
		VideoID:       v.ID,
		InTrash:       inTrash,
		FileName:      v.FileName,
		Label:         label,
		JavCode:       v.JavCode,
		Width:         v.Width,
		Height:        v.Height,
		FileSize:      v.FileSize,
		Actors:        actors,
		CoverPath:     v.ScrapedCoverPath,
		SourceName:    v.SourceName,
		VolumeOffline: v.VolumeOffline,
		Status:        v.Status,
		CreatedAt:     v.CreatedAt,
	}
}

// ListJavTaskOverviews returns the latest persisted scrape task for every
// video, ordered by task creation time (newest first).
func (l *Library) ListJavTaskOverviews() ([]jav.TaskOverview, error) {
	if l.jav == nil {
		return nil, fmt.Errorf("jav service not configured")
	}
	overviews, err := l.jav.ListTaskOverviews()
	if err != nil {
		return nil, err
	}
	model := l.loadVideoReadModel()
	for i := range overviews {
		model.apply(&overviews[i].Video)
	}
	return overviews, nil
}

// ListJavDuplicates returns the recognized works (番号) the library holds more
// than one copy of — the 查重 worklist. Copies sharing a 番号 but carrying
// different part markers ("ABC-123-1" vs "ABC-123-2") are separate episodes,
// not duplicates, and are left out. Groups the user chose to keep whole are
// omitted unless includeIgnored is set.
//
// The read reconciles the versions it is about to show: a file confirmed gone
// on an attached volume is removed as a favorite (through RemoveVideo, with the
// same volume-trust guard as startup), and the worklist is rebuilt. The panel is
// where the user learns that a copy is gone, so it must not keep offering to
// "keep" a version whose file no longer exists; versions that cannot be removed
// safely (detached drive, unreadable file, untrusted volume) stay listed.
func (l *Library) ListJavDuplicates(includeIgnored bool) ([]jav.DuplicateGroup, error) {
	if l.jav == nil {
		return nil, fmt.Errorf("jav service not configured")
	}
	groups, err := l.jav.ListDuplicates(includeIgnored)
	if err != nil {
		return nil, err
	}
	removed, err := l.videos.ReconcileMissing(duplicateMemberIDs(groups))
	if err != nil {
		l.log.Warn("reconcile missing duplicate versions failed", "err", err)
		l.attachDuplicateReadModel(groups)
		return groups, nil
	}
	if len(removed) > 0 {
		// Membership changed, so group sizes and dismissal signatures must be
		// recomputed. Rebuilding also drops a group that is no longer a
		// duplicate.
		groups, err = l.jav.ListDuplicates(includeIgnored)
		if err != nil {
			return nil, err
		}
	}
	l.attachDuplicateReadModel(groups)
	return groups, nil
}

// attachDuplicateReadModel fills the read-model fields on every version in a
// 番号 worklist.
func (l *Library) attachDuplicateReadModel(groups []jav.DuplicateGroup) {
	if len(groups) == 0 {
		return
	}
	model := l.loadVideoReadModel()
	for i := range groups {
		for j := range groups[i].Videos {
			model.apply(&groups[i].Videos[j])
		}
	}
}

// duplicateMemberIDs collects every video id the worklist shows, once.
func duplicateMemberIDs(groups []jav.DuplicateGroup) []int64 {
	ids := make([]int64, 0)
	seen := make(map[int64]bool)
	for _, group := range groups {
		for _, v := range group.Videos {
			if seen[v.ID] {
				continue
			}
			seen[v.ID] = true
			ids = append(ids, v.ID)
		}
	}
	return ids
}

// IgnoreJavDuplicate keeps every copy in one duplicate group, silencing its
// 查重 prompt until the group's membership changes (等价于忽略重复提示).
func (l *Library) IgnoreJavDuplicate(key string) error {
	if l.jav == nil {
		return fmt.Errorf("jav service not configured")
	}
	return l.jav.IgnoreDuplicate(key)
}

// ListContentDuplicates returns the favorites that hold byte-identical files —
// the content dedup worklist. It answers a different question than the 番号
// worklist above: that one groups the different encodes of one work, this one
// groups the same bytes stored twice under another name or on another drive, so
// the same pair may honestly appear in both. Groups the user chose to keep whole
// (保留全部) are omitted unless includeIgnored is set.
func (l *Library) ListContentDuplicates(includeIgnored bool) ([]video.ContentDuplicateGroup, error) {
	groups, err := l.videos.ListContentDuplicates(includeIgnored)
	if err != nil {
		return nil, err
	}
	if len(groups) > 0 {
		model := l.loadVideoReadModel()
		for i := range groups {
			for j := range groups[i].Members {
				model.apply(&groups[i].Members[j].Video)
			}
		}
	}
	return groups, nil
}

// IgnoreContentDuplicate keeps every member of one content-duplicate group
// (保留全部), silencing it until the group's membership changes.
func (l *Library) IgnoreContentDuplicate(hash string) error {
	return l.videos.IgnoreContentDuplicate(hash)
}

// ReverifyContentDuplicate re-reads the fingerprints of a group's members, which
// is how a group whose files changed becomes actionable again.
func (l *Library) ReverifyContentDuplicate(hash string) error {
	return l.videos.ReverifyContentDuplicate(hash)
}

// ConfirmContentDuplicate reads every member of a group in full, turning the
// sampled verdict into a byte-for-byte one before the user acts on it.
func (l *Library) ConfirmContentDuplicate(hash string) error {
	return l.videos.ConfirmContentDuplicate(hash)
}

// ScanContentDuplicates starts the library-wide fingerprint pass in the
// background. Calling it while a pass is running joins that pass.
func (l *Library) ScanContentDuplicates() (video.ContentScanStatus, error) {
	return l.videos.ScanContentDuplicates()
}

// ContentScanStatus returns the current or last library-wide fingerprint pass.
func (l *Library) ContentScanStatus() video.ContentScanStatus {
	return l.videos.ContentScanStatus()
}

// ListActors returns the aggregated cast index (演员): one entry per actor with
// the number of favorites they appear in, derived from the scraped metadata.
func (l *Library) ListActors() ([]jav.ActorSummary, error) {
	if l.jav == nil {
		return nil, fmt.Errorf("jav service not configured")
	}
	return l.jav.ListActors()
}

// VideosByActor returns the full favorites whose scraped cast includes name, in
// the same shape and order as ListVideos so the grid can render it directly.
// Merged stage names (演员合并) are included, so one actor's aliases resolve to
// a single film list.
func (l *Library) VideosByActor(name string) ([]video.Video, error) {
	if l.jav == nil {
		return nil, fmt.Errorf("jav service not configured")
	}
	ids, err := l.jav.VideoIDsByActor(name)
	if err != nil {
		return nil, err
	}
	all, err := l.videos.List()
	if err != nil {
		return nil, err
	}
	byID := make(map[int64]video.Video, len(all))
	for _, v := range all {
		byID[v.ID] = v
	}
	out := make([]video.Video, 0, len(ids))
	for _, id := range ids {
		if v, ok := byID[id]; ok {
			out = append(out, v)
		}
	}
	l.attachReadModel(out)
	return out, nil
}

// MergeActors merges source into target so the two stage names are shown and
// browsed as one actor (演员合并).
func (l *Library) MergeActors(source, target string) error {
	if l.jav == nil {
		return fmt.Errorf("jav service not configured")
	}
	return l.jav.MergeActors(source, target)
}

// UnmergeActor splits alias back out into its own actor (解除合并).
func (l *Library) UnmergeActor(alias string) error {
	if l.jav == nil {
		return fmt.Errorf("jav service not configured")
	}
	return l.jav.UnmergeActor(alias)
}

// ActorProfile returns one actor's scraped profile (头像 / 生日 / 三围 …),
// resolving merged aliases. No profile is not an error: the actor may simply
// not have been enriched yet.
func (l *Library) ActorProfile(name string) (*jav.ActorProfile, error) {
	if l.jav == nil {
		return nil, fmt.Errorf("jav service not configured")
	}
	return l.jav.ActorProfile(name)
}

// StartActorFill queues a profile backfill (补全演员信息) for every actor that
// has none yet and returns how many names were newly queued. It is deliberately
// fire-and-forget: the run happens in the background and the actor index follows
// its progress through ActorFillStatus.
func (l *Library) StartActorFill() (int, error) {
	if l.jav == nil {
		return 0, fmt.Errorf("jav service not configured")
	}
	names, err := l.jav.MissingActorNames()
	if err != nil {
		return 0, err
	}
	manager, err := l.taskManager()
	if err != nil {
		return 0, err
	}
	requests := make([]tasks.NewTask, 0, len(names))
	for _, name := range names {
		requests = append(requests, tasks.NewTask{
			Type:         tasks.TypeActorFill,
			SubjectKind:  tasks.SubjectActor,
			SubjectID:    name,
			SubjectTitle: name,
			Trigger:      tasks.TriggerManual,
			DedupeKey:    "actor_fill:" + name,
		})
	}
	return manager.EnqueueMany(requests, "")
}

// ActorFillStatus reports the background profile backfill's progress.
func (l *Library) ActorFillStatus() (jav.ActorFillStatus, error) {
	if l.jav == nil {
		return jav.ActorFillStatus{}, fmt.Errorf("jav service not configured")
	}
	return l.actorFillStatus(), nil
}

// CheckScrapeConnectivity probes every scrape site through the active system
// proxy route. It lives on the façade so the desktop settings page and any
// future LAN client get the same results.
func (l *Library) CheckScrapeConnectivity(ctx context.Context) (scrapecheck.Report, error) {
	if l.scrapeChecker == nil {
		return scrapecheck.Report{}, fmt.Errorf("连通性测试未初始化")
	}
	return l.scrapeChecker.Check(ctx), nil
}

func (l *Library) ScrapeVideoJav(videoID int64, force bool) error {
	if l.jav == nil {
		return fmt.Errorf("jav service not configured")
	}
	_, _, err := l.queueScrapeTask(videoID, force, tasks.TriggerManual)
	if err != nil {
		return err
	}
	return nil
}

// ScrapeVideosJav schedules a library-wide asynchronous scrape pass. force
// resets successful tasks too; explicitly skipped videos remain skipped.
func (l *Library) ScrapeVideosJav(force bool) (int, error) {
	if l.jav == nil {
		return 0, fmt.Errorf("jav service not configured")
	}
	videos, err := l.videos.List()
	if err != nil {
		return 0, err
	}
	ids := make([]int64, 0, len(videos))
	for _, v := range videos {
		ids = append(ids, v.ID)
	}
	candidates, err := l.jav.ScrapeCandidateIDs(ids, !force)
	if err != nil {
		return 0, err
	}
	manager, err := l.taskManager()
	if err != nil {
		return 0, err
	}
	requests := make([]tasks.NewTask, 0, len(candidates))
	payload, _ := json.Marshal(map[string]bool{"force": force})
	for _, id := range candidates {
		requests = append(requests, tasks.NewTask{
			Type:         tasks.TypeScrape,
			SubjectKind:  tasks.SubjectVideo,
			SubjectID:    strconv.FormatInt(id, 10),
			SubjectTitle: l.taskVideoTitle(id),
			VideoID:      id,
			Trigger:      tasks.TriggerManual,
			Payload:      payload,
			DedupeKey:    "scrape:" + strconv.FormatInt(id, 10),
			MaxAttempts:  4,
		})
	}
	return manager.EnqueueMany(requests, "")
}

func (l *Library) SetVideoJavOverride(videoID int64, mode, code string) error {
	if l.jav == nil {
		return fmt.Errorf("jav service not configured")
	}
	return l.jav.SetOverride(videoID, mode, code)
}

// TranslateJavTitle queues one favorite's 中文译名 translation. The work runs
// on the scraper's translation queue, so the call returns before the provider
// answers; the detail panel follows the result through the scrape event.
func (l *Library) TranslateJavTitle(videoID int64) error {
	if l.jav == nil {
		return fmt.Errorf("jav service not configured")
	}
	if err := l.jav.ValidateTitleTranslationTask(videoID); err != nil {
		return err
	}
	_, _, err := l.queueTitleTranslationTask(videoID, tasks.TriggerManual)
	return err
}

// TranslateMissingJavTitles queues every successfully scraped favorite without
// a Chinese title and returns how many were newly queued.
func (l *Library) TranslateMissingJavTitles() (int, error) {
	if l.jav == nil {
		return 0, fmt.Errorf("jav service not configured")
	}
	if !l.jav.TitleTranslationAvailable() {
		return 0, fmt.Errorf("尚未配置 LLM 片名翻译，请先在「设置 → LLM 配置」中填写 API Key 并勾选「片名翻译」用途")
	}
	ids, err := l.jav.TitleTranslationCandidateIDs()
	if err != nil {
		return 0, err
	}
	return l.enqueueTranslationIDs(ids)
}

// RetranslateAllJavTitles queues every successfully scraped favorite's title
// for a fresh translation, including works that already have a Chinese title,
// and returns how many were newly queued.
func (l *Library) RetranslateAllJavTitles() (int, error) {
	if l.jav == nil {
		return 0, fmt.Errorf("jav service not configured")
	}
	if !l.jav.TitleTranslationAvailable() {
		return 0, fmt.Errorf("尚未配置 LLM 片名翻译，请先在「设置 → LLM 配置」中填写 API Key 并勾选「片名翻译」用途")
	}
	ids, err := l.jav.TitleTranslationRefreshCandidateIDs()
	if err != nil {
		return 0, err
	}
	return l.enqueueTranslationIDs(ids)
}

// ---- Video info editing (编辑影片信息) ----
//
// Thin passthroughs: no cross-service orchestration is needed today, but the
// methods live on the façade so both transports (and future callers) keep one
// entry point per the repo convention.

// UpdateVideoInfo saves a custom title/notes for a favorite. An empty title
// means the UI keeps showing the scraped 番号, or the file name without one.
func (l *Library) UpdateVideoInfo(id int64, title, notes string) (*video.Video, error) {
	v, err := l.videos.UpdateInfo(id, title, notes)
	if err != nil {
		return nil, err
	}
	l.attachReadModelOne(v)
	return v, nil
}

// LikeVideo adds one like to a favorite's counter (repeated likes stack) and
// returns the updated record.
func (l *Library) LikeVideo(id int64) (*video.Video, error) {
	v, err := l.videos.LikeVideo(id)
	if err != nil {
		return nil, err
	}
	l.attachReadModelOne(v)
	return v, nil
}

// ClearVideoLikes resets a favorite's like counter to zero ("清空点赞数").
func (l *Library) ClearVideoLikes(id int64) (*video.Video, error) {
	v, err := l.videos.ClearVideoLikes(id)
	if err != nil {
		return nil, err
	}
	l.attachReadModelOne(v)
	return v, nil
}

// SetVideoCover extracts the frame at atSec (seconds) as the favorite's cover
// and marks it custom, protecting it from automatic regeneration.
func (l *Library) SetVideoCover(id int64, atSec float64) (*video.Video, error) {
	v, err := l.videos.SetCover(id, atSec)
	if err != nil {
		return nil, err
	}
	l.attachReadModelOne(v)
	return v, nil
}

// ResetVideoCover reverts the cover to the automatically generated thumbnail.
func (l *Library) ResetVideoCover(id int64) (*video.Video, error) {
	v, err := l.videos.ResetCover(id)
	if err != nil {
		return nil, err
	}
	l.attachReadModelOne(v)
	return v, nil
}

// SetVideoScrapedCoverAllowed stores the per-video preference for allowing a
// scraped cover to replace the current cover.
func (l *Library) SetVideoScrapedCoverAllowed(id int64, allowed bool) (*video.Video, error) {
	v, err := l.videos.SetScrapedCoverAllowed(id, allowed)
	if err != nil {
		return nil, err
	}
	l.attachReadModelOne(v)
	return v, nil
}

// ---- 精彩时刻 (highlight moments) ----

// HighlightItem pairs one finished 精彩时刻 with the active favorite it belongs
// to, so the library-wide 精彩时刻 view can render clips and screenshots
// alongside the film's title, actors, tags and availability state.
type HighlightItem struct {
	Highlight video.Highlight `json:"highlight"`
	Video     video.Video     `json:"video"`
}

// ListHighlights returns every finished 精彩时刻 across active favorites,
// newest first, each paired with its owning favorite's read model.
func (l *Library) ListHighlights() ([]HighlightItem, error) {
	if l.videos == nil {
		return []HighlightItem{}, nil
	}
	highlights, err := l.videos.ListReadyHighlights()
	if err != nil {
		return nil, err
	}
	if len(highlights) == 0 {
		return []HighlightItem{}, nil
	}
	// Read only the favorites that actually own a highlight: the gallery is a
	// view of a few rows, not of the whole library, and the library read model
	// gets expensive on a large collection.
	model := l.loadVideoReadModel()
	videos := make(map[int64]video.Video, 8)
	out := make([]HighlightItem, 0, len(highlights))
	for _, h := range highlights {
		v, ok := videos[h.VideoID]
		if !ok {
			owner, err := l.videos.Get(h.VideoID)
			if err != nil {
				// The favorite was trashed or removed between the two reads.
				continue
			}
			v = *owner
			model.apply(&v)
			videos[h.VideoID] = v
		}
		out = append(out, HighlightItem{Highlight: h, Video: v})
	}
	return out, nil
}

// ListVideoHighlights returns a favorite's saved moments and ranges in timeline
// order. Every status is included: the desktop shows a pending or failed card,
// the phone hides the failed ones. It is a read, so the LAN client may call it.
func (l *Library) ListVideoHighlights(videoID int64) ([]video.Highlight, error) {
	if l.videos == nil {
		return []video.Highlight{}, nil
	}
	return l.videos.ListHighlights(videoID)
}

// AddVideoHighlight queues a single frame (endMs == 0) or a looping clip of a
// time range. It returns as soon as the row is written: the image is produced by
// the background generator and announced through video:highlight:updated.
func (l *Library) AddVideoHighlight(videoID, startMs, endMs int64) (*video.Highlight, error) {
	if l.videos == nil {
		return nil, fmt.Errorf("视频服务未初始化")
	}
	return l.videos.AddHighlight(videoID, startMs, endMs)
}

// RetryVideoHighlight re-queues one highlight whose last generation failed.
func (l *Library) RetryVideoHighlight(videoID, highlightID int64) error {
	if l.videos == nil {
		return fmt.Errorf("视频服务未初始化")
	}
	return l.videos.RetryHighlight(videoID, highlightID)
}

// DeleteVideoHighlight removes one highlight and the image it generated. The
// source video is never touched.
func (l *Library) DeleteVideoHighlight(videoID, highlightID int64) error {
	if l.videos == nil {
		return fmt.Errorf("视频服务未初始化")
	}
	return l.videos.DeleteHighlight(videoID, highlightID)
}

// PreviewVideoHighlight renders the request into the preview folder without
// recording anything, so the dialog can show the real clip before it is saved.
func (l *Library) PreviewVideoHighlight(videoID, startMs, endMs int64) (*video.HighlightPreview, error) {
	if l.videos == nil {
		return nil, fmt.Errorf("视频服务未初始化")
	}
	return l.videos.PreviewHighlight(videoID, startMs, endMs)
}

// AddVideoHighlightFromPreview saves a confirmed preview: the rendered file is
// adopted as the highlight's image instead of being generated a second time.
func (l *Library) AddVideoHighlightFromPreview(videoID, startMs, endMs int64, previewPath string) (*video.Highlight, error) {
	if l.videos == nil {
		return nil, fmt.Errorf("视频服务未初始化")
	}
	return l.videos.AddHighlightFromPreview(videoID, startMs, endMs, previewPath)
}

// DiscardVideoHighlightPreview deletes a preview the user chose not to save.
func (l *Library) DiscardVideoHighlightPreview(previewPath string) error {
	if l.videos == nil {
		return nil
	}
	return l.videos.DiscardHighlightPreview(previewPath)
}

// ---- 悬停 / 长按预览 ----

// EnsureVideoPreview returns the cached hover / long-press preview state for a
// favorite: ready with a playable path, pending while queued or generating, or
// unavailable when no preview can be served. Both desktop hover and LAN
// long-press call this same state machine; remote favorites are refused there.
func (l *Library) EnsureVideoPreview(videoID int64) (*video.PreviewState, error) {
	if l.videos == nil {
		return nil, fmt.Errorf("视频服务未初始化")
	}
	return l.videos.EnsureVideoPreview(videoID)
}

// GetPreviewBatchState returns the background full-library preview pass the
// desktop settings page shows. It is a pure in-memory snapshot.
func (l *Library) GetPreviewBatchState() (*video.PreviewBatchState, error) {
	if l.videos == nil {
		return nil, fmt.Errorf("视频服务未初始化")
	}
	return l.videos.PreviewBatchState(), nil
}

// ListVideoPreviews returns the durable hover / long-press preview cache rows.
// It reads the cache table only: no worker is started and no generation is
// queued, so read-only clients can inspect what is cached.
func (l *Library) ListVideoPreviews() ([]video.VideoPreview, error) {
	if l.videos == nil {
		return nil, fmt.Errorf("视频服务未初始化")
	}
	return l.videos.ListVideoPreviews()
}

// VideoPreviewCache returns one favorite's durable preview cache row, or nil
// when no preview has been cached yet. Read-only, unlike EnsureVideoPreview.
func (l *Library) VideoPreviewCache(videoID int64) (*video.VideoPreview, error) {
	if l.videos == nil {
		return nil, fmt.Errorf("视频服务未初始化")
	}
	return l.videos.VideoPreview(videoID)
}

// SetPreviewBatchAuto persists and applies the startup preview-batch switch.
func (l *Library) SetPreviewBatchAuto(enabled bool) (*video.PreviewBatchState, error) {
	if l.videos == nil {
		return nil, fmt.Errorf("视频服务未初始化")
	}
	return l.videos.SetPreviewBatchAuto(enabled)
}

// PausePreviewBatch pauses the running full-library preview pass.
func (l *Library) PausePreviewBatch() (*video.PreviewBatchState, error) {
	if l.videos == nil {
		return nil, fmt.Errorf("视频服务未初始化")
	}
	return l.videos.PausePreviewBatch()
}

// ResumePreviewBatch resumes a paused full-library preview pass.
func (l *Library) ResumePreviewBatch() (*video.PreviewBatchState, error) {
	if l.videos == nil {
		return nil, fmt.Errorf("视频服务未初始化")
	}
	return l.videos.ResumePreviewBatch()
}

// RecheckPreviewBatch rescans the library to fill preview gaps without
// deleting cached files.
func (l *Library) RecheckPreviewBatch() (*video.PreviewBatchState, error) {
	if l.videos == nil {
		return nil, fmt.Errorf("视频服务未初始化")
	}
	return l.videos.RecheckPreviewBatch()
}

// ---- Cloud sources (WebDAV) ----

// ListCloudConnections returns the configured sources. It never touches the
// network; the settings page can open instantly and the list shows the last
// observed health.
func (l *Library) ListCloudConnections() ([]cloud.ConnectionView, error) {
	if l.cloud == nil {
		return []cloud.ConnectionView{}, nil
	}
	return l.cloud.ListConnections()
}

// SaveCloudConnection creates or updates a source. The password is protected
// before it reaches SQLite; the returned view never contains it.
func (l *Library) SaveCloudConnection(input cloud.ConnectionInput) (*cloud.ConnectionView, error) {
	if l.cloud == nil {
		return nil, fmt.Errorf("网盘服务未初始化")
	}
	return l.cloud.SaveConnection(input)
}

// DeleteCloudConnection removes a source and refuses while favorites still
// point at it.
func (l *Library) DeleteCloudConnection(id int64) error {
	if l.cloud == nil {
		return fmt.Errorf("网盘服务未初始化")
	}
	return l.cloud.DeleteConnection(id)
}

// TestCloudConnection probes the form values (or the stored row) and reports a
// readable result instead of throwing for the expected failures.
func (l *Library) TestCloudConnection(input cloud.ConnectionInput) (cloud.TestResult, error) {
	if l.cloud == nil {
		return cloud.TestResult{Error: "网盘服务未初始化"}, nil
	}
	return l.cloud.TestConnection(input)
}

// BrowseCloud lists one remote collection (directories first).
func (l *Library) BrowseCloud(id int64, path string) ([]cloud.Entry, error) {
	if l.cloud == nil {
		return nil, fmt.Errorf("网盘服务未初始化")
	}
	return l.cloud.Browse(id, path)
}

// CloudStorageAvailable reports whether a WebDAV password can be protected on
// this platform. Anonymous sources remain usable when it cannot.
func (l *Library) CloudStorageAvailable() bool {
	return l.cloud != nil && l.cloud.StorageAvailable()
}

// AddCloudVideos validates each selected remote path and adds it as a
// read-only favorite. Stat is the authoritative source of the display name and
// size; the browser's snapshot may be stale. One failure never blocks the rest.
func (l *Library) AddCloudVideos(sourceID int64, paths []string) []video.AddVideoResult {
	results := make([]video.AddVideoResult, 0, len(paths))
	for _, p := range paths {
		result := video.AddVideoResult{Path: p}
		if l.cloud == nil {
			result.Error = "网盘服务未初始化"
			results = append(results, result)
			continue
		}
		entry, err := l.cloud.Stat(sourceID, p)
		if err != nil {
			result.Error = cloud.UserMessage(err)
			results = append(results, result)
			continue
		}
		if entry.IsDir {
			result.Error = "文件夹不能直接加入收藏"
			results = append(results, result)
			continue
		}
		v, created, err := l.videos.AddRemoteVideo(sourceID, entry.Path, entry.Name, entry.Size)
		if err != nil {
			result.Error = video.UserMessage(err)
			results = append(results, result)
			continue
		}
		if created {
			l.markMosaicRestored(v.ID, v.FileName)
		}
		result.Success = true
		result.VideoID = v.ID
		if l.jav != nil {
			if _, _, err := l.queueScrapeTask(v.ID, false, tasks.TriggerManual); err != nil && l.log != nil {
				l.log.Warn("queue scrape after cloud add failed", "id", v.ID, "err", err)
			}
		}
		results = append(results, result)
	}
	return results
}

// CloudPageURL returns the OpenList file page for a remote favorite. Opening it
// hands playback to OpenList; Muse never streams or stores the video.
func (l *Library) CloudPageURL(videoID int64) (string, error) {
	if l.cloud == nil {
		return "", fmt.Errorf("网盘服务未初始化")
	}
	v, err := l.videos.Get(videoID)
	if err != nil {
		return "", err
	}
	if !v.IsRemote() {
		return "", fmt.Errorf("该视频不在网盘上")
	}
	return l.cloud.FileURL(v.SourceID, v.RemotePath)
}

// ArchiveCloudConnection retires one cloud source and moves its active
// favorites into the recycle bin with reason archived. It is deliberately not
// reversible in bulk: enabling the source again leaves the archive untouched.
func (l *Library) ArchiveCloudConnection(id int64) (int, error) {
	if l.cloud == nil {
		return 0, fmt.Errorf("网盘服务未初始化")
	}
	view, err := l.cloud.Connection(id)
	if err != nil {
		return 0, err
	}
	if !view.Enabled {
		return 0, nil
	}
	if err := l.cloud.DisableConnection(id); err != nil {
		return 0, err
	}
	n, err := l.videos.ArchiveBySource(id, view.Name)
	if err != nil {
		// Do not leave a disabled source with active favorites if the archive
		// update failed; the user's intent is atomic.
		_ = l.cloud.EnableConnection(id)
		return 0, err
	}
	return n, nil
}

// EnableCloudConnection makes a retired source usable again. Archived favorites
// stay archived; the user must restore them manually.
func (l *Library) EnableCloudConnection(id int64) error {
	if l.cloud == nil {
		return fmt.Errorf("网盘服务未初始化")
	}
	return l.cloud.EnableConnection(id)
}

// ListArchived returns the long-lived archived part of the recycle bin.
func (l *Library) ListArchived() ([]video.Video, error) {
	videos, err := l.videos.ListArchived()
	if err != nil {
		return nil, err
	}
	l.attachReadModel(videos)
	return videos, nil
}

// ClearArchivedVideos permanently deletes every archived row. This is the
// explicit "clear archive" action; normal trash retention never touches it.
func (l *Library) ClearArchivedVideos() (int, error) {
	videos, err := l.videos.ListArchived()
	if err != nil {
		return 0, err
	}
	return l.deleteArchived(videos)
}

// ClearArchivedSource permanently deletes the archive of one source.
func (l *Library) ClearArchivedSource(sourceID int64) (int, error) {
	videos, err := l.videos.ListArchived()
	if err != nil {
		return 0, err
	}
	filtered := videos[:0]
	for _, v := range videos {
		if v.SourceID == sourceID {
			filtered = append(filtered, v)
		}
	}
	return l.deleteArchived(filtered)
}

func (l *Library) deleteArchived(videos []video.Video) (int, error) {
	deleted := 0
	for _, v := range videos {
		if err := l.DeleteVideoPermanently(v.ID); err != nil {
			l.log.Warn("clear archive: delete failed", "id", v.ID, "err", err)
			continue
		}
		deleted++
	}
	return deleted, nil
}

// ---- Cloudflare R2 backup (restic) ----

func (l *Library) requireBackup() (*backup.Service, error) {
	if l.backup == nil {
		return nil, fmt.Errorf("备份服务未初始化")
	}
	return l.backup, nil
}

// BackupState returns the settings page read model: target, schedule, restic
// availability, recent runs, live task progress and backup scope sizes.
func (l *Library) BackupState() (*backup.State, error) {
	svc, err := l.requireBackup()
	if err != nil {
		return nil, err
	}
	return svc.State()
}

// RecheckBackupRestic re-probes the bundled restic binary and returns fresh
// state (the settings page's 重新检测 action).
func (l *Library) RecheckBackupRestic() (*backup.State, error) {
	svc, err := l.requireBackup()
	if err != nil {
		return nil, err
	}
	return svc.RecheckRestic()
}

// SaveBackupTarget validates and persists the R2 target; an empty secret keeps
// the stored one.
func (l *Library) SaveBackupTarget(input backup.TargetInput) (*backup.State, error) {
	svc, err := l.requireBackup()
	if err != nil {
		return nil, err
	}
	return svc.SaveTarget(input)
}

// TestBackupTarget checks the form values (or the stored target) with restic.
func (l *Library) TestBackupTarget(ctx context.Context, input backup.TargetInput) (backup.TestResult, error) {
	svc, err := l.requireBackup()
	if err != nil {
		return backup.TestResult{Error: err.Error()}, nil
	}
	return svc.TestTarget(ctx, input)
}

// SaveBackupSchedule persists the automatic backup switch and interval.
func (l *Library) SaveBackupSchedule(enabled bool, intervalHours int) (*backup.State, error) {
	svc, err := l.requireBackup()
	if err != nil {
		return nil, err
	}
	return svc.SaveSchedule(enabled, intervalHours)
}

// RunBackupNow enqueues a manual backup task (deduplicated while active).
func (l *Library) RunBackupNow() error {
	svc, err := l.requireBackup()
	if err != nil {
		return err
	}
	return svc.RunBackupNow()
}

// ListBackupSnapshots lists the restic snapshots on Cloudflare R2 for the
// restore wizard.
func (l *Library) ListBackupSnapshots(ctx context.Context) ([]backup.Snapshot, error) {
	svc, err := l.requireBackup()
	if err != nil {
		return nil, err
	}
	return svc.ListSnapshots(ctx)
}

// StartBackupRestore downloads and verifies a snapshot into the restore
// staging directory.
func (l *Library) StartBackupRestore(snapshotID string) (*backup.RestoreState, error) {
	svc, err := l.requireBackup()
	if err != nil {
		return nil, err
	}
	return svc.StartRestore(snapshotID)
}

// BackupRestoreState returns the live restore-wizard state.
func (l *Library) BackupRestoreState() (*backup.RestoreState, error) {
	svc, err := l.requireBackup()
	if err != nil {
		return nil, err
	}
	return svc.GetRestoreState()
}

// CancelBackupRestore aborts the restore and clears staging data.
func (l *Library) CancelBackupRestore() (*backup.RestoreState, error) {
	svc, err := l.requireBackup()
	if err != nil {
		return nil, err
	}
	return svc.CancelRestore()
}

// ApplyBackupRestore applies a verified restore as an exported folder or a
// pending replacement for the next launch.
func (l *Library) ApplyBackupRestore(req backup.RestoreRequest) (*backup.RestoreState, error) {
	svc, err := l.requireBackup()
	if err != nil {
		return nil, err
	}
	return svc.ApplyRestore(req)
}

// ---- Group suggestions were removed with the custom-group feature. ----
