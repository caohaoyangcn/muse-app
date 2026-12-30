package main

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"muse-app/backend/api"
	"muse-app/backend/backup"
	"muse-app/backend/cloud"
	"muse-app/backend/jav"
	"muse-app/backend/javdb"
	"muse-app/backend/llm"
	"muse-app/backend/platform"
	"muse-app/backend/playlist"
	"muse-app/backend/server"
	"muse-app/backend/settings"
	"muse-app/backend/subtitle"
	"muse-app/backend/tasks"
	"muse-app/backend/video"
	"muse-app/backend/watch"
)

// LLMSettings is the unified LLM configuration edited under 设置 → LLM 配置.
// The API key is never returned to the client; HasAPIKey only reports whether
// one is stored (and therefore whether the configured purposes can run).
// TitleTranslation and SubtitlePolish are the purpose switches (both default
// on). ResumeMissing is the startup title-backfill switch: re-queue
// untranslated titles whenever the app opens.
type LLMSettings struct {
	Provider         string `json:"provider"`
	BaseURL          string `json:"baseUrl"`
	Model            string `json:"model"`
	HasAPIKey        bool   `json:"hasApiKey"`
	ResumeMissing    bool   `json:"resumeMissing"`
	TitleTranslation bool   `json:"titleTranslation"`
	SubtitlePolish   bool   `json:"subtitlePolish"`
}

// LLMSettingsInput is the form payload. An empty APIKey keeps the previously
// saved key, so the provider, endpoint and model can be edited without
// re-entering the secret. For provider=deepseek the backend fixes the official
// endpoint and model; provider=custom uses BaseURL and Model from the form.
type LLMSettingsInput struct {
	Provider         string `json:"provider"`
	BaseURL          string `json:"baseUrl"`
	Model            string `json:"model"`
	APIKey           string `json:"apiKey"`
	ResumeMissing    bool   `json:"resumeMissing"`
	TitleTranslation bool   `json:"titleTranslation"`
	SubtitlePolish   bool   `json:"subtitlePolish"`
}

// App binds the Wails-facing API. All business logic (reads + writes) is
// delegated to the api.Library façade, which the LAN HTTP server shares, so the
// two transports can never drift. Platform-only concerns (open in the system file manager,
// clipboard, file picker, server start/stop) stay here.
type App struct {
	ctx atomic.Pointer[context.Context]
	lib *api.Library
	// videos is retained only for Wails-platform operations that are not part of
	// the shared business façade (open in system player, reveal in the file manager,
	// status refresh, metadata backfill). Shared reads/writes go through lib.
	videos    *video.Service
	server    *server.Server
	settings  *settings.Store
	llmClient *llm.Client
	dataDir   string
	log       *slog.Logger
}

// JavDBSettings is the flat desktop binding shape for the JavDB switches.
type JavDBSettings struct {
	RatingsEnabled    bool `json:"ratingsEnabled"`
	CommentsEnabled   bool `json:"commentsEnabled"`
	BackgroundSync    bool `json:"backgroundSync"`
	RuleFilterEnabled bool `json:"ruleFilterEnabled"`
	LLMReviewEnabled  bool `json:"llmReviewEnabled"`
}

// JavDBExtensionInfo combines the local pairing material with live extension
// presence and library coverage for the settings page.
type JavDBExtensionInfo struct {
	Endpoint     string `json:"endpoint"`
	PairingToken string `json:"pairingToken"`
	Paired       bool   `json:"paired"`
	Connected    bool   `json:"connected"`
	LoggedIn     bool   `json:"loggedIn"`
	LastSeenAt   int64  `json:"lastSeenAt"`
	Version      string `json:"version"`
	RatedCount   int    `json:"ratedCount"`
	TotalCount   int    `json:"totalCount"`
	WaitingCount int    `json:"waitingCount"`
}

// ScrapeProxyRoute mirrors netproxy.Route for the settings connectivity card.
type ScrapeProxyRoute struct {
	Kind    string `json:"kind"`
	Address string `json:"address"`
}

// ScrapeSiteStatus is one probe result shown on 设置 → 刮削与连通.
type ScrapeSiteStatus struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Host       string `json:"host"`
	Reachable  bool   `json:"reachable"`
	StatusCode int    `json:"statusCode"`
	LatencyMs  int64  `json:"latencyMs"`
	Error      string `json:"error"`
}

// ScrapeConnectivity is the payload behind the connectivity test button.
type ScrapeConnectivity struct {
	Proxy ScrapeProxyRoute   `json:"proxy"`
	Sites []ScrapeSiteStatus `json:"sites"`
}

func (a *App) GetJavDBSettings() (JavDBSettings, error) {
	if a.lib == nil {
		return JavDBSettings{}, fmt.Errorf("library not initialized")
	}
	value, err := a.lib.JavDBSettings()
	if err != nil {
		return JavDBSettings{}, err
	}
	return JavDBSettings{
		RatingsEnabled: value.RatingsEnabled, CommentsEnabled: value.CommentsEnabled,
		BackgroundSync: value.BackgroundSync, RuleFilterEnabled: value.RuleFilterEnabled,
		LLMReviewEnabled: value.LLMReviewEnabled,
	}, nil
}

func (a *App) SetJavDBSettings(input JavDBSettings) error {
	if a.lib == nil {
		return fmt.Errorf("library not initialized")
	}
	return a.lib.SetJavDBSettings(settings.JavDBSyncSettings{
		RatingsEnabled: input.RatingsEnabled, CommentsEnabled: input.CommentsEnabled,
		BackgroundSync: input.BackgroundSync, RuleFilterEnabled: input.RuleFilterEnabled,
		LLMReviewEnabled: input.LLMReviewEnabled,
	})
}

func (a *App) GetJavDBExtensionInfo() (JavDBExtensionInfo, error) {
	if a.lib == nil {
		return JavDBExtensionInfo{}, fmt.Errorf("library not initialized")
	}
	token, err := a.lib.JavDBPairingToken()
	if err != nil {
		return JavDBExtensionInfo{}, err
	}
	status := a.lib.JavDBExtensionStatus()
	info := JavDBExtensionInfo{
		Endpoint:     "http://127.0.0.1:" + strconv.Itoa(settings.DefaultServerPort),
		PairingToken: token, Paired: status.Paired, Connected: status.Connected, LoggedIn: status.LoggedIn,
		LastSeenAt: status.LastSeenAt, Version: status.Version,
	}
	if a.server != nil {
		serverInfo := a.server.Status()
		if serverInfo.Local != "" {
			info.Endpoint = serverInfo.Local
		} else if serverInfo.Port > 0 {
			info.Endpoint = "http://127.0.0.1:" + strconv.Itoa(serverInfo.Port)
		}
	}
	info.Endpoint = strings.Replace(info.Endpoint, "localhost", "127.0.0.1", 1)
	if videos, err := a.lib.ListVideos(); err == nil {
		info.TotalCount = len(videos)
		for _, video := range videos {
			if video.JavDBRating > 0 {
				info.RatedCount++
			}
		}
	}
	if page, err := a.lib.QueryTasks(tasks.Query{Types: []tasks.Type{tasks.TypeJavDBSync}, States: []tasks.State{tasks.StateWaiting}}); err == nil {
		info.WaitingCount = page.Total
	}
	return info, nil
}

func (a *App) RotateJavDBPairingToken() (string, error) {
	if a.lib == nil {
		return "", fmt.Errorf("library not initialized")
	}
	return a.lib.RotateJavDBPairingToken()
}

func (a *App) SyncJavDB() (int, error) {
	if a.lib == nil {
		return 0, fmt.Errorf("library not initialized")
	}
	return a.lib.SyncJavDBAll(tasks.TriggerManual)
}

func (a *App) SyncVideoJavDB(videoID int64) error {
	if a.lib == nil {
		return fmt.Errorf("library not initialized")
	}
	_, _, err := a.lib.QueueJavDBSync(videoID, tasks.TriggerManual)
	return err
}

func (a *App) JavDBSnapshot(videoID int64) (*javdb.Snapshot, error) {
	if a.lib == nil {
		return nil, fmt.Errorf("library not initialized")
	}
	return a.lib.JavDBSnapshot(videoID)
}

// SetServer wires the LAN server (see SetLibrary).
func (a *App) SetServer(srv *server.Server) { a.server = srv }

// SetSettings wires the persisted-preference store (LAN server port, …).
func (a *App) SetSettings(s *settings.Store) { a.settings = s }

// GetLLMSettings returns the title-translation configuration without the API
// key. The endpoint/model fall back to the llm package defaults, so a fresh
// install shows a usable form instead of empty fields.
func (a *App) GetLLMSettings() (LLMSettings, error) {
	if a.settings == nil {
		return LLMSettings{}, fmt.Errorf("设置存储未初始化")
	}
	cfg, err := a.settings.LLMConfig()
	if err != nil {
		return LLMSettings{}, err
	}
	resume, err := a.settings.LLMResumeMissingTitles()
	if err != nil {
		return LLMSettings{}, err
	}
	return LLMSettings{
		Provider:         cfg.Provider,
		BaseURL:          cfg.BaseURL,
		Model:            cfg.Model,
		HasAPIKey:        cfg.APIKey != "",
		ResumeMissing:    resume,
		TitleTranslation: cfg.TitleTranslation,
		SubtitlePolish:   cfg.SubtitlePolish,
	}, nil
}

// SetLLMSettings validates and persists the provider configuration. The key is
// stored with the platform secret storage (DPAPI on Windows, Keychain on
// macOS); a blank key leaves the existing one untouched.
func (a *App) SetLLMSettings(input LLMSettingsInput) error {
	if a.settings == nil {
		return fmt.Errorf("设置存储未初始化")
	}
	if err := a.settings.SetLLMConfig(llm.Config{
		Provider:         input.Provider,
		BaseURL:          input.BaseURL,
		Model:            input.Model,
		APIKey:           input.APIKey,
		TitleTranslation: input.TitleTranslation,
		SubtitlePolish:   input.SubtitlePolish,
	}); err != nil {
		return err
	}
	return a.settings.SetLLMResumeMissingTitles(input.ResumeMissing)
}

// setLLMClient wires the provider client used by the settings smoke test. The
// scrape path keeps its own reference through jav.Service; both share the same
// settings loader and HTTP transport. Unexported so Wails does not expose an
// internal setter (or the llm.Client type) to the webview.
func (a *App) setLLMClient(client *llm.Client) { a.llmClient = client }

// TestLLMSettings validates the provider values currently in the form by
// translating one short sample title. An empty APIKey reuses the stored key, so
// the endpoint or model can be re-tested without retyping the secret. Nothing
// is persisted: a failed test never saves a bad configuration.
func (a *App) TestLLMSettings(input LLMSettingsInput) (string, error) {
	if a.llmClient == nil {
		return "", fmt.Errorf("片名翻译客户端未初始化")
	}
	apiKey := strings.TrimSpace(input.APIKey)
	if apiKey == "" {
		if a.settings == nil {
			return "", fmt.Errorf("设置存储未初始化")
		}
		stored, err := a.settings.LLMConfig()
		if err != nil {
			return "", err
		}
		apiKey = stored.APIKey
	}
	return a.llmClient.Check(context.Background(), llm.Config{
		// Testing a provider must still work while a purpose is turned off: the
		// smoke test ignores the purpose switches on purpose.
		Provider:         input.Provider,
		BaseURL:          input.BaseURL,
		Model:            input.Model,
		APIKey:           apiKey,
		TitleTranslation: true,
		SubtitlePolish:   true,
	})
}

// ClearLLMAPIKey removes the stored key; translation then reports itself as
// unconfigured until a new one is saved.
func (a *App) ClearLLMAPIKey() error {
	if a.settings == nil {
		return fmt.Errorf("设置存储未初始化")
	}
	return a.settings.ClearLLMAPIKey()
}

// TranslateVideoTitle queues one favorite's 中文译名 translation.
func (a *App) TranslateVideoTitle(videoID int64) error {
	if a.lib == nil {
		return fmt.Errorf("library not initialized")
	}
	return a.lib.TranslateJavTitle(videoID)
}

// TranslateMissingTitles queues every successfully scraped favorite without a
// Chinese title and returns how many were newly queued.
func (a *App) TranslateMissingTitles() (int, error) {
	if a.lib == nil {
		return 0, fmt.Errorf("library not initialized")
	}
	return a.lib.TranslateMissingJavTitles()
}

// QueryTasks returns the unified task-center page with optional filters,
// keyword search, sorting and pagination.
func (a *App) QueryTasks(query tasks.Query) (api.TaskCenterPage, error) {
	if a.lib == nil {
		return api.TaskCenterPage{}, fmt.Errorf("library not initialized")
	}
	return a.lib.QueryTasks(query)
}

// TaskDetail returns one task with attempt/work-item history and its favorite.
func (a *App) TaskDetail(id int64) (api.TaskCenterDetail, error) {
	if a.lib == nil {
		return api.TaskCenterDetail{}, fmt.Errorf("library not initialized")
	}
	return a.lib.TaskDetail(id)
}

func (a *App) PauseTask(id int64) error {
	if a.lib == nil {
		return fmt.Errorf("library not initialized")
	}
	return a.lib.PauseTask(id)
}

func (a *App) ResumeTask(id int64) error {
	if a.lib == nil {
		return fmt.Errorf("library not initialized")
	}
	return a.lib.ResumeTask(id)
}

func (a *App) CancelTask(id int64) error {
	if a.lib == nil {
		return fmt.Errorf("library not initialized")
	}
	return a.lib.CancelTask(id)
}

func (a *App) RetryTask(id int64) (tasks.Task, error) {
	if a.lib == nil {
		return tasks.Task{}, fmt.Errorf("library not initialized")
	}
	return a.lib.RetryTask(id)
}

// ---- 字幕管线 ----

// GetVideoSubtitle returns one favorite's subtitle record, latest subtitle
// task and whether the global pipeline is paused.
func (a *App) GetVideoSubtitle(videoID int64) (*api.VideoSubtitleState, error) {
	if a.lib == nil {
		return nil, fmt.Errorf("library not initialized")
	}
	return a.lib.VideoSubtitle(videoID)
}

// EnqueueVideoSubtitle adds one favorite to the subtitle pipeline. force
// clears cached ASR/LLM intermediates and regenerates the outputs.
func (a *App) EnqueueVideoSubtitle(videoID int64, force bool) (*api.VideoSubtitleState, error) {
	if a.lib == nil {
		return nil, fmt.Errorf("library not initialized")
	}
	return a.lib.EnqueueVideoSubtitle(videoID, force)
}

// EnqueueVideoSubtitleBackfill upgrades one historical Chinese subtitle into
// the bilingual ASS + SRT pair by translating its Chinese cues to Japanese.
func (a *App) EnqueueVideoSubtitleBackfill(videoID int64) (*api.VideoSubtitleState, error) {
	if a.lib == nil {
		return nil, fmt.Errorf("library not initialized")
	}
	return a.lib.EnqueueVideoSubtitleBackfill(videoID)
}

// BackfillMissingSubtitles queues reverse-translation backfill for all
// historical Chinese-only subtitles.
func (a *App) BackfillMissingSubtitles() (int, error) {
	if a.lib == nil {
		return 0, fmt.Errorf("library not initialized")
	}
	return a.lib.BackfillMissingSubtitles()
}

// CancelVideoSubtitle cancels active subtitle work for one favorite.
func (a *App) CancelVideoSubtitle(videoID int64) error {
	if a.lib == nil {
		return fmt.Errorf("library not initialized")
	}
	return a.lib.CancelVideoSubtitle(videoID)
}

// DeleteVideoSubtitle removes generated subtitle files and the record.
func (a *App) DeleteVideoSubtitle(videoID int64) error {
	if a.lib == nil {
		return fmt.Errorf("library not initialized")
	}
	return a.lib.DeleteVideoSubtitle(videoID)
}

// GetSubtitlePipelineState returns the global subtitle pipeline snapshot.
func (a *App) GetSubtitlePipelineState() (*api.SubtitlePipelineState, error) {
	if a.lib == nil {
		return nil, fmt.Errorf("library not initialized")
	}
	return a.lib.SubtitlePipelineState()
}

// SetSubtitlePipelinePaused is the one-click pause/resume switch: paused stops
// every queued/running subtitle task and keeps new additions waiting.
func (a *App) SetSubtitlePipelinePaused(paused bool) (*api.SubtitlePipelineState, error) {
	if a.lib == nil {
		return nil, fmt.Errorf("library not initialized")
	}
	if paused {
		return a.lib.PauseSubtitlePipeline()
	}
	return a.lib.ResumeSubtitlePipeline()
}

// GetSubtitleSetup returns the subtitle pipeline settings, model catalog,
// download progress and Python environment status.
func (a *App) GetSubtitleSetup() (*api.SubtitleSetupState, error) {
	if a.lib == nil {
		return nil, fmt.Errorf("library not initialized")
	}
	return a.lib.SubtitleSetup()
}

// SetSubtitleConfig saves the subtitle model/environment configuration. The
// caller reloads setup state afterwards (or invalidates the live query).
func (a *App) SetSubtitleConfig(cfg subtitle.Config) error {
	if a.lib == nil {
		return fmt.Errorf("library not initialized")
	}
	return a.lib.SetSubtitleConfig(cfg)
}

// ProbeSubtitleEnvironment re-checks whether the configured Python can import
// faster_whisper (the settings page's 检测环境 button).
func (a *App) ProbeSubtitleEnvironment(force bool) (subtitle.EnvironmentStatus, error) {
	if a.lib == nil {
		return subtitle.EnvironmentStatus{}, fmt.Errorf("library not initialized")
	}
	return a.lib.ProbeSubtitleEnvironment(force)
}

// StartSubtitleModelDownload starts or resumes downloading a catalog model.
func (a *App) StartSubtitleModelDownload(modelID string, source string) (subtitle.DownloadState, error) {
	if a.lib == nil {
		return subtitle.DownloadState{}, fmt.Errorf("library not initialized")
	}
	return a.lib.StartSubtitleModelDownload(modelID, source)
}

// CancelSubtitleModelDownload cancels an active model download.
func (a *App) CancelSubtitleModelDownload(modelID string) (subtitle.DownloadState, error) {
	if a.lib == nil {
		return subtitle.DownloadState{}, fmt.Errorf("library not initialized")
	}
	return a.lib.CancelSubtitleModelDownload(modelID)
}

// DeleteSubtitleModel removes a downloaded model from the Muse data directory.
func (a *App) DeleteSubtitleModel(modelID string) error {
	if a.lib == nil {
		return fmt.Errorf("library not initialized")
	}
	return a.lib.DeleteSubtitleModel(modelID)
}

// RetranslateAllTitles queues every successfully scraped favorite for a fresh
// 中文译名 translation, including works that already have one. It backs the
// settings page's 重新翻译全部译名 action after a prompt or provider change.
func (a *App) RetranslateAllTitles() (int, error) {
	if a.lib == nil {
		return 0, fmt.Errorf("library not initialized")
	}
	return a.lib.RetranslateAllJavTitles()
}

// CheckScrapeConnectivity probes JavBus, Avmoo and FC2CMADB through the same
// system proxy route the scraper uses, and reports which route was active.
func (a *App) CheckScrapeConnectivity() (ScrapeConnectivity, error) {
	if a.lib == nil {
		return ScrapeConnectivity{}, fmt.Errorf("library not initialized")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	report, err := a.lib.CheckScrapeConnectivity(ctx)
	if err != nil {
		return ScrapeConnectivity{}, err
	}
	out := ScrapeConnectivity{
		Proxy: ScrapeProxyRoute{Kind: report.Proxy.Kind, Address: report.Proxy.Address},
		Sites: make([]ScrapeSiteStatus, 0, len(report.Sites)),
	}
	for _, site := range report.Sites {
		out.Sites = append(out.Sites, ScrapeSiteStatus{
			ID: site.ID, Name: site.Name, Host: site.Host, Reachable: site.Reachable,
			StatusCode: site.StatusCode, LatencyMs: site.LatencyMs, Error: site.Error,
		})
	}
	return out, nil
}

func NewApp(dataDir string, log *slog.Logger) *App {
	return &App{dataDir: dataDir, log: log}
}

// SetLibrary wires the shared business façade. Annotation: this must be called
// after the platform services are wired; the Server factory also receives the
// same façade.
func (a *App) SetLibrary(lib *api.Library) { a.lib = lib }

// SetService wires the video service for Wails-platform operations (open in
// default player, reveal in the file manager, status/metadata tasks).
func (a *App) SetService(svc *video.Service) { a.videos = svc }

// EventContext returns the live Wails context once startup has run, or nil.
func (a *App) EventContext() context.Context {
	if p := a.ctx.Load(); p != nil {
		return *p
	}
	return nil
}

// Emit forwards a backend event to the frontend; no-op before startup.
func (a *App) Emit(name string, data ...any) {
	if ctx := a.ctx.Load(); ctx != nil {
		runtime.EventsEmit(*ctx, name, data...)
	}
}

func (a *App) startup(ctx context.Context) {
	a.ctx.Store(&ctx)
	// Re-check every favorite's file existence in the background (spec-v1.md §20).
	go func() {
		if a.videos != nil {
			a.videos.RefreshAllStatuses()
		}
	}()
	// Re-process favorites missing metadata or an automatic cover. Run on every
	// startup: it is idempotent and self-healing, so a transient media-read
	// failure does not permanently leave a favorite without its cover.
	go func() {
		a.videos.BackfillProcessing()
	}()
	// Drag & drop listeners live on the frontend (Library.tsx calls the JS
	// runtime OnFileDrop, which installs the window handlers that stop the
	// webview from navigating to the dropped file). The JS callback then
	// calls the AddVideos binding, so there is a single handling path.
}

// ListVideos returns all favorites, most recently added first.
func (a *App) ListVideos() ([]video.Video, error) {
	return a.lib.ListVideos()
}

// SearchVideos filters favorites by file name or path.
func (a *App) SearchVideos(keyword string) ([]video.Video, error) {
	return a.lib.SearchVideos(keyword)
}

// AddVideo adds a single favorite via the file picker.
func (a *App) AddVideo(path string) (*video.Video, error) {
	return a.lib.AddVideo(path)
}

// AddVideos adds a batch of paths, one independent result per file.
func (a *App) AddVideos(paths []string) []video.AddVideoResult {
	return a.lib.AddVideos(paths)
}

// RemoveVideo moves the favorite to the recycle bin. The record, its generated
// images, group memberships and scraped metadata are retained so it can be
// restored.
func (a *App) RemoveVideo(id int64) error {
	return a.lib.RemoveVideo(id)
}

// ListTrash returns the recycle bin together with the effective retention.
func (a *App) ListTrash() (api.TrashSnapshot, error) {
	return a.lib.ListTrash()
}

// RestoreVideo brings a trashed favorite back into the library.
func (a *App) RestoreVideo(id int64) error {
	return a.lib.RestoreVideo(id)
}

// DeleteVideoPermanently removes one trashed favorite and everything Muse
// generated for it. The source video is never touched.
func (a *App) DeleteVideoPermanently(id int64) error {
	return a.lib.DeleteVideoPermanently(id)
}

// EmptyTrash permanently deletes every trashed favorite.
func (a *App) EmptyTrash() (int, error) {
	return a.lib.EmptyTrash()
}

// PurgeExpiredTrash permanently deletes the trashed favorites past the
// configured retention and reports how many were removed.
func (a *App) PurgeExpiredTrash() (int, error) {
	return a.lib.PurgeExpiredTrash()
}

// GetTrashRetentionDays returns the effective recycle-bin retention in days.
func (a *App) GetTrashRetentionDays() int {
	if a.lib == nil {
		return api.DefaultTrashRetentionDays
	}
	return a.lib.TrashRetentionDays()
}

// SetTrashRetentionDays persists the retention and immediately applies it to
// entries that are already past the new (possibly shorter) period.
func (a *App) SetTrashRetentionDays(days int) error {
	if !api.ValidTrashRetentionDays(days) {
		return fmt.Errorf("保留天数必须在 %d-%d 之间", api.MinTrashRetentionDays, api.MaxTrashRetentionDays)
	}
	if a.settings == nil {
		return fmt.Errorf("设置存储未初始化")
	}
	if err := a.settings.SetTrashRetentionDays(days); err != nil {
		return err
	}
	if a.lib != nil {
		go func() {
			n, err := a.lib.PurgeExpiredTrash()
			if a.log == nil {
				return
			}
			if err != nil {
				a.log.Warn("apply trash retention failed", "err", err)
			} else if n > 0 {
				a.log.Info("trash retention applied", "count", n)
			}
		}()
	}
	return nil
}

// UpdateVideoInfo saves a custom title/notes for a favorite (编辑影片信息).
func (a *App) UpdateVideoInfo(id int64, title, notes string) (*video.Video, error) {
	return a.lib.UpdateVideoInfo(id, title, notes)
}

// SetVideoCover installs the frame at atSec (seconds from the start) as the
// favorite's custom cover, extracted with ffmpeg.
func (a *App) SetVideoCover(id int64, atSec float64) (*video.Video, error) {
	return a.lib.SetVideoCover(id, atSec)
}

// ResetVideoCover reverts the cover to the automatic thumbnail.
func (a *App) ResetVideoCover(id int64) (*video.Video, error) {
	return a.lib.ResetVideoCover(id)
}

// SetVideoScrapedCoverAllowed configures whether a scraped cover may replace
// this video's current cover. The preference is stored per video.
func (a *App) SetVideoScrapedCoverAllowed(id int64, allowed bool) (*video.Video, error) {
	return a.lib.SetVideoScrapedCoverAllowed(id, allowed)
}

func (a *App) VideoJav(videoID int64) (*jav.Detail, error)   { return a.lib.VideoJav(videoID) }
func (a *App) VideoJavTask(videoID int64) (*jav.Task, error) { return a.lib.VideoJavTask(videoID) }

// ---- 精彩时刻 (highlight moments) ----
//
// Desktop only. The phone reads the same rows over HTTP but cannot add, retry or
// delete them.

// ListHighlights returns every finished 精彩时刻 across active favorites,
// newest first, paired with its owning favorite's read model.
func (a *App) ListHighlights() ([]api.HighlightItem, error) {
	return a.lib.ListHighlights()
}

// ListVideoHighlights returns a favorite's saved moments and ranges.
func (a *App) ListVideoHighlights(videoID int64) ([]video.Highlight, error) {
	return a.lib.ListVideoHighlights(videoID)
}

// AddVideoHighlight queues a screenshot (endMs == 0) or a looping clip of a time
// range. It returns immediately; the image arrives through a background event.
func (a *App) AddVideoHighlight(videoID, startMs, endMs int64) (*video.Highlight, error) {
	return a.lib.AddVideoHighlight(videoID, startMs, endMs)
}

// RetryVideoHighlight re-queues a highlight whose generation failed.
func (a *App) RetryVideoHighlight(videoID, highlightID int64) error {
	return a.lib.RetryVideoHighlight(videoID, highlightID)
}

// DeleteVideoHighlight removes one highlight and its generated image. The source
// video is never touched.
func (a *App) DeleteVideoHighlight(videoID, highlightID int64) error {
	return a.lib.DeleteVideoHighlight(videoID, highlightID)
}

// PreviewVideoHighlight renders the request into the preview folder and returns
// what to show. Nothing is saved: the dialog calls this to let the user confirm
// the animation before deciding.
func (a *App) PreviewVideoHighlight(videoID, startMs, endMs int64) (*video.HighlightPreview, error) {
	return a.lib.PreviewVideoHighlight(videoID, startMs, endMs)
}

// AddVideoHighlightFromPreview saves a confirmed preview without re-encoding it.
func (a *App) AddVideoHighlightFromPreview(videoID, startMs, endMs int64, previewPath string) (*video.Highlight, error) {
	return a.lib.AddVideoHighlightFromPreview(videoID, startMs, endMs, previewPath)
}

// DiscardVideoHighlightPreview deletes a preview the user closed the dialog on.
func (a *App) DiscardVideoHighlightPreview(previewPath string) error {
	return a.lib.DiscardVideoHighlightPreview(previewPath)
}

// EnsureVideoPreview returns the cached hover / long-press preview state for a
// favorite. The desktop card calls this when the pointer rests on it; the LAN
// client calls the same façade over POST /api/videos/{id}/preview.
func (a *App) EnsureVideoPreview(videoID int64) (*video.PreviewState, error) {
	return a.lib.EnsureVideoPreview(videoID)
}

// GetPreviewBatchState returns the settings-page progress snapshot for the
// background full-library preview pass.
func (a *App) GetPreviewBatchState() (*video.PreviewBatchState, error) {
	return a.lib.GetPreviewBatchState()
}

// SetPreviewBatchAuto persists and applies the startup preview-batch switch.
func (a *App) SetPreviewBatchAuto(enabled bool) (*video.PreviewBatchState, error) {
	return a.lib.SetPreviewBatchAuto(enabled)
}

// PausePreviewBatch pauses the running full-library preview pass.
func (a *App) PausePreviewBatch() (*video.PreviewBatchState, error) {
	return a.lib.PausePreviewBatch()
}

// ResumePreviewBatch resumes a paused full-library preview pass.
func (a *App) ResumePreviewBatch() (*video.PreviewBatchState, error) {
	return a.lib.ResumePreviewBatch()
}

// RecheckPreviewBatch rescans the library to fill preview gaps without
// deleting cached files.
func (a *App) RecheckPreviewBatch() (*video.PreviewBatchState, error) {
	return a.lib.RecheckPreviewBatch()
}

// CheckJavCodes answers "is this work already collected?" for 番号 taken from a
// JavDB page. The desktop settings page uses it to prove that the same query
// the browser extension makes over HTTP works from inside the app.
func (a *App) CheckJavCodes(codes []string) ([]jav.JavCodeCheck, error) {
	return a.lib.MatchJavCodes(codes)
}

func (a *App) ListJavTaskOverviews() ([]jav.TaskOverview, error) {
	return a.lib.ListJavTaskOverviews()
}

// ListActors returns the aggregated cast index (演员词条 + 出演影片数).
func (a *App) ListActors() ([]jav.ActorSummary, error) { return a.lib.ListActors() }

// VideosByActor returns the favorites an actor appears in.
func (a *App) VideosByActor(name string) ([]video.Video, error) {
	return a.lib.VideosByActor(name)
}

// SimilarVideos returns the 「类似影片」 row for a favorite: up to limit
// neighbors ranked by series, style tags, cast, label and release date, each
// with the reasons behind it. A favorite with no scrape result yields an empty
// row rather than an error.
func (a *App) SimilarVideos(videoID int64, limit int) ([]api.SimilarVideo, error) {
	return a.lib.SimilarVideos(videoID, limit)
}

// MergeActors merges two scraped stage names into one actor (演员合并).
func (a *App) MergeActors(source, target string) error {
	return a.lib.MergeActors(source, target)
}

// UnmergeActor splits a merged stage name back out (解除合并).
func (a *App) UnmergeActor(alias string) error { return a.lib.UnmergeActor(alias) }

// ActorProfile returns one actor's scraped profile (头像 / 生日 / 三围 …).
func (a *App) ActorProfile(name string) (*jav.ActorProfile, error) {
	return a.lib.ActorProfile(name)
}

// StartActorFill queues a profile backfill for the actors that have none yet
// (补全演员信息) and returns how many names were newly queued.
func (a *App) StartActorFill() (int, error) { return a.lib.StartActorFill() }

// ActorFillStatus reports the background profile backfill's progress.
func (a *App) ActorFillStatus() (jav.ActorFillStatus, error) {
	return a.lib.ActorFillStatus()
}

// ListJavDuplicates returns the recognized works (番号) the library holds more
// than one copy of — the 查重 worklist.
func (a *App) ListJavDuplicates(includeIgnored bool) ([]jav.DuplicateGroup, error) {
	return a.lib.ListJavDuplicates(includeIgnored)
}

// IgnoreJavDuplicate keeps every copy in a duplicate group (忽略重复提示).
func (a *App) IgnoreJavDuplicate(key string) error { return a.lib.IgnoreJavDuplicate(key) }

// ListContentDuplicates returns the favorites that hold byte-identical files —
// the content dedup worklist (内容重复).
func (a *App) ListContentDuplicates(includeIgnored bool) ([]video.ContentDuplicateGroup, error) {
	return a.lib.ListContentDuplicates(includeIgnored)
}

// IgnoreContentDuplicate keeps every member of one content-duplicate group
// (保留全部).
func (a *App) IgnoreContentDuplicate(hash string) error {
	return a.lib.IgnoreContentDuplicate(hash)
}

// ReverifyContentDuplicate re-reads the fingerprints of one content-duplicate
// group.
func (a *App) ReverifyContentDuplicate(hash string) error {
	return a.lib.ReverifyContentDuplicate(hash)
}

// ConfirmContentDuplicate reads a content-duplicate group's files in full so the
// verdict is byte-for-byte before the user acts on it.
func (a *App) ConfirmContentDuplicate(hash string) error {
	return a.lib.ConfirmContentDuplicate(hash)
}

// ScanContentDuplicates starts the library-wide fingerprint pass.
func (a *App) ScanContentDuplicates() (video.ContentScanStatus, error) {
	return a.lib.ScanContentDuplicates()
}

// ContentScanStatus returns the current or last fingerprint pass.
func (a *App) ContentScanStatus() video.ContentScanStatus { return a.lib.ContentScanStatus() }

func (a *App) ScrapeVideoJav(videoID int64, force bool) error {
	return a.lib.ScrapeVideoJav(videoID, force)
}
func (a *App) ScrapeVideosJav(force bool) (int, error) {
	return a.lib.ScrapeVideosJav(force)
}
func (a *App) SetVideoJavOverride(videoID int64, mode, code string) error {
	return a.lib.SetVideoJavOverride(videoID, mode, code)
}

// LikeVideo adds one like to a favorite's counter (repeated likes stack).
func (a *App) LikeVideo(id int64) (*video.Video, error) {
	return a.lib.LikeVideo(id)
}

// ClearVideoLikes resets a favorite's like counter to zero.
func (a *App) ClearVideoLikes(id int64) (*video.Video, error) {
	return a.lib.ClearVideoLikes(id)
}

// SetVideoWatchLater adds or removes one favorite from 稍后再看.
func (a *App) SetVideoWatchLater(id int64, watchLater bool) (*video.Video, error) {
	return a.lib.SetVideoWatchLater(id, watchLater)
}

// ListPlaylists returns the pinned 稍后再看 playlist followed by custom
// playlists, each with its active video count.
func (a *App) ListPlaylists() ([]playlist.Playlist, error) {
	return a.lib.ListPlaylists()
}

// PlaylistVideos returns one playlist's videos, newest added first. ID 0 is
// the built-in 稍后再看 playlist.
func (a *App) PlaylistVideos(id int64) ([]video.Video, error) {
	return a.lib.PlaylistVideos(id)
}

// PlaylistsForVideo returns the playlist ids (0 = 稍后再看) holding a video.
func (a *App) PlaylistsForVideo(videoID int64) ([]int64, error) {
	return a.lib.PlaylistsForVideo(videoID)
}

// CreatePlaylist creates a custom playlist.
func (a *App) CreatePlaylist(name string) (*playlist.Playlist, error) {
	return a.lib.CreatePlaylist(name)
}

// RenamePlaylist renames a custom playlist.
func (a *App) RenamePlaylist(id int64, name string) (*playlist.Playlist, error) {
	return a.lib.RenamePlaylist(id, name)
}

// DeletePlaylist deletes a custom playlist and its memberships; library
// favorites and source files are untouched.
func (a *App) DeletePlaylist(id int64) error {
	return a.lib.DeletePlaylist(id)
}

// SetPlaylistMembership adds or removes videos in a playlist. ID 0 is the
// pinned 稍后再看 playlist.
func (a *App) SetPlaylistMembership(playlistID int64, videoIDs []int64, member bool) error {
	return a.lib.SetPlaylistMembership(playlistID, videoIDs, member)
}

// OpenVideo plays the file with the system default player.
func (a *App) OpenVideo(id int64) error {
	return a.videos.Open(id)
}

// OpenContainingFolder reveals the file in the system file manager.
func (a *App) OpenContainingFolder(id int64) error {
	return a.videos.OpenContainingFolder(id)
}

// CopyPath puts the video's absolute path on the clipboard.
func (a *App) CopyPath(id int64) error {
	v, err := a.videos.Get(id)
	if err != nil {
		return err
	}
	path := v.Path
	if v.IsRemote() {
		// The synthetic cloud:// key is an implementation detail; a user copying
		// a remote path wants the WebDAV path.
		path = v.RemotePath
	}
	if err := runtime.ClipboardSetText(a.EventContext(), path); err != nil {
		if err := platform.CopyText(path); err != nil {
			return fmt.Errorf("copy path failed: %w", err)
		}
	}
	return nil
}

// RefreshStatus re-checks one favorite's file existence.
func (a *App) RefreshStatus(id int64) (*video.Video, error) {
	return a.videos.RefreshStatus(id)
}

// RefreshVolumes re-observes which volumes the favorites live on and returns
// each one's attachment state. The library calls it once after mounting, so a
// drive that is unplugged is marked on the grid without waiting for the
// background poll. A drive that came back is reconciled too: a file it confirms
// gone is removed as a favorite (record and generated assets only).
func (a *App) RefreshVolumes() []video.VolumeChange {
	return a.lib.RefreshVolumes()
}

// ScanFileStatuses starts the manual file-existence pass (文件检测) and returns
// immediately. It is the startup check made reachable: a file deleted or moved
// while the app runs is noticed without a restart. Progress and the outcome
// arrive through the video:filescan events and FileScanStatus.
func (a *App) ScanFileStatuses() video.FileScanStatus {
	return a.lib.ScanFileStatuses()
}

// FileScanStatus returns the current or last file-existence pass, including the
// one startup already ran.
func (a *App) FileScanStatus() video.FileScanStatus {
	return a.lib.FileScanStatus()
}

// PickVideoFiles opens the native multi-file picker with a video filter.
func (a *App) PickVideoFiles() ([]string, error) {
	return runtime.OpenMultipleFilesDialog(a.EventContext(), runtime.OpenDialogOptions{
		Title: "添加视频",
		Filters: []runtime.FileFilter{
			{DisplayName: "视频文件 (*.mp4;*.mkv;*.webm;*.mov;*.avi;*.m4v)", Pattern: "*.mp4;*.mkv;*.webm;*.mov;*.avi;*.m4v"},
		},
	})
}

// ---- Server mode (局域网访问) ----

// StartServer launches the LAN HTTP server and returns the access URLs for a
// phone/browser on the same network. When port <= 0 (the frontend's default and
// the app's startup call), the server binds to the fixed, configurable port
// from Settings > 服务器 (falling back to settings.DefaultServerPort). Pass a
// positive port to override the configured one for a single start.
func (a *App) StartServer(port int) (server.StartInfo, error) {
	if a.server == nil {
		return server.StartInfo{}, fmt.Errorf("服务未初始化")
	}
	if port <= 0 {
		port = settings.DefaultServerPort
		if a.settings != nil {
			configured, err := a.settings.ServerPort()
			if err != nil {
				return server.StartInfo{}, err
			}
			port = configured
		}
	}
	// The key is loaded before the listener exists, so there is no window in
	// which the LAN API answers unauthenticated. A settings read failure stops
	// the start instead of silently serving the library to the network.
	if a.server.AccessKey() == "" && a.settings != nil {
		key, err := a.settings.LanAccessKey()
		if err != nil {
			return server.StartInfo{}, fmt.Errorf("无法读取局域网访问口令: %w", err)
		}
		a.server.SetAccessKey(key)
	}
	return a.server.Start(port)
}

// GetLanAccessKey returns the secret a phone enters once to use the LAN web UI.
// It is displayed in Settings > 局域网访问 and embedded in the URL the header copies.
func (a *App) GetLanAccessKey() (string, error) {
	if a.settings == nil {
		return "", fmt.Errorf("设置存储未初始化")
	}
	return a.settings.LanAccessKey()
}

// RotateLanAccessKey replaces the key everywhere: the stored value, the running
// server and therefore every issued cookie. Devices must enter the new key on
// their next request, and previously copied stream URLs stop working.
func (a *App) RotateLanAccessKey() (string, error) {
	if a.settings == nil {
		return "", fmt.Errorf("设置存储未初始化")
	}
	key, err := a.settings.RotateLanAccessKey()
	if err != nil {
		return "", err
	}
	if a.server != nil {
		a.server.SetAccessKey(key)
	}
	return key, nil
}

// GetServerPort returns the current fixed LAN server port (the configured
// value, or the default when none has been set).
func (a *App) GetServerPort() (int, error) {
	if a.settings == nil {
		return settings.DefaultServerPort, nil
	}
	return a.settings.ServerPort()
}

// SetServerPort validates and persists the fixed LAN server port used on the
// next server start. The backend returns a user-facing Chinese message when
// the value is out of range.
func (a *App) SetServerPort(port int) error {
	if a.settings == nil {
		return fmt.Errorf("设置存储未初始化")
	}
	return a.settings.SetServerPort(port)
}

// StopServer shuts down the LAN HTTP server.
func (a *App) StopServer() error {
	if a.server == nil {
		return nil
	}
	return a.server.Stop()
}

// ServerStatus returns whether the server is running and its access URLs.
func (a *App) ServerStatus() server.StartInfo {
	if a.server == nil {
		return server.StartInfo{}
	}
	return a.server.Status()
}

// ---- Folder watch (目录监控) ----

// PickWatchDir opens the native directory picker for the folder-watch list.
func (a *App) PickWatchDir() (string, error) {
	return runtime.OpenDirectoryDialog(a.EventContext(), runtime.OpenDialogOptions{
		Title: "选择要监控的目录",
	})
}

// ListWatchDirs returns the auto-monitored directory list.
func (a *App) ListWatchDirs() ([]watch.WatchedDir, error) {
	return a.lib.ListWatchDirs()
}

// AddWatchDir registers a directory for watching: its videos (recursively) are
// imported now, and video files that appear later are picked up automatically.
func (a *App) AddWatchDir(path string) (*watch.WatchedDir, error) {
	return a.lib.AddWatchDir(path)
}

// RemoveWatchDir unregisters a monitored directory; existing favorites are kept.
func (a *App) RemoveWatchDir(id int64) error {
	return a.lib.RemoveWatchDir(id)
}

// RescanWatchDirs schedules an immediate rescan of every monitored directory.
// Outcomes arrive asynchronously via the watch:scanned event.
func (a *App) RescanWatchDirs() {
	a.lib.RescanWatchDirs()
}

// ---- Cloud sources (WebDAV) ----

// ListCloudConnections returns the configured WebDAV sources and their last
// observed health. Local-only users see an empty list.
func (a *App) ListCloudConnections() ([]cloud.ConnectionView, error) {
	return a.lib.ListCloudConnections()
}

// SaveCloudConnection creates or updates a source; the password is protected
// before it is written and never returned.
func (a *App) SaveCloudConnection(input cloud.ConnectionInput) (*cloud.ConnectionView, error) {
	return a.lib.SaveCloudConnection(input)
}

// ArchiveCloudConnection disables a source and moves its active favorites into
// the long-lived archive part of the recycle bin.
func (a *App) ArchiveCloudConnection(id int64) (int, error) {
	return a.lib.ArchiveCloudConnection(id)
}

// EnableCloudConnection re-enables a source without restoring its archive.
func (a *App) EnableCloudConnection(id int64) error {
	return a.lib.EnableCloudConnection(id)
}

// ListArchived returns archived recycle-bin entries.
func (a *App) ListArchived() ([]video.Video, error) {
	return a.lib.ListArchived()
}

// ClearArchivedVideos permanently deletes every archived entry.
func (a *App) ClearArchivedVideos() (int, error) {
	return a.lib.ClearArchivedVideos()
}

// ClearArchivedSource permanently deletes one source's archived entries.
func (a *App) ClearArchivedSource(sourceID int64) (int, error) {
	return a.lib.ClearArchivedSource(sourceID)
}

// DeleteCloudConnection removes a source, refusing while favorites still use it.
func (a *App) DeleteCloudConnection(id int64) error {
	return a.lib.DeleteCloudConnection(id)
}

// TestCloudConnection checks the address/credentials before saving.
func (a *App) TestCloudConnection(input cloud.ConnectionInput) (cloud.TestResult, error) {
	return a.lib.TestCloudConnection(input)
}

// BrowseCloud lists one remote collection for the browser dialog.
func (a *App) BrowseCloud(id int64, path string) ([]cloud.Entry, error) {
	return a.lib.BrowseCloud(id, path)
}

// AddCloudVideos adds the selected remote files to the library.
func (a *App) AddCloudVideos(sourceID int64, paths []string) []video.AddVideoResult {
	return a.lib.AddCloudVideos(sourceID, paths)
}

// CloudStorageAvailable reports whether a password can be protected on this
// platform (DPAPI on Windows, Keychain on macOS).
func (a *App) CloudStorageAvailable() bool { return a.lib.CloudStorageAvailable() }

// OpenCloudPage opens a remote favorite's OpenList/web management page. Muse
// itself remains read-only.
func (a *App) OpenCloudPage(videoID int64) error {
	url, err := a.lib.CloudPageURL(videoID)
	if err != nil {
		return err
	}
	return platform.OpenURL(url)
}

// ---- Cloudflare R2 backup (restic) ----

// GetBackupState returns the backup settings page read model.
func (a *App) GetBackupState() (*backup.State, error) {
	if a.lib == nil {
		return nil, fmt.Errorf("library not initialized")
	}
	return a.lib.BackupState()
}

// RecheckBackupRestic re-probes the bundled restic component.
func (a *App) RecheckBackupRestic() (*backup.State, error) {
	if a.lib == nil {
		return nil, fmt.Errorf("library not initialized")
	}
	return a.lib.RecheckBackupRestic()
}

// SaveBackupTarget validates and saves the Cloudflare R2 target settings.
func (a *App) SaveBackupTarget(input backup.TargetInput) (*backup.State, error) {
	if a.lib == nil {
		return nil, fmt.Errorf("library not initialized")
	}
	return a.lib.SaveBackupTarget(input)
}

// TestBackupTarget checks the R2 credentials by opening/initialising the
// restic repository. Expected failures are returned in TestResult.Error.
func (a *App) TestBackupTarget(input backup.TargetInput) (backup.TestResult, error) {
	if a.lib == nil {
		return backup.TestResult{Error: "library not initialized"}, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	return a.lib.TestBackupTarget(ctx, input)
}

// SetBackupSchedule persists the automatic backup switch and interval.
func (a *App) SetBackupSchedule(enabled bool, intervalHours int) (*backup.State, error) {
	if a.lib == nil {
		return nil, fmt.Errorf("library not initialized")
	}
	return a.lib.SaveBackupSchedule(enabled, intervalHours)
}

// RunBackupNow enqueues a manual backup task.
func (a *App) RunBackupNow() error {
	if a.lib == nil {
		return fmt.Errorf("library not initialized")
	}
	return a.lib.RunBackupNow()
}

// ListBackupSnapshots lists the restic snapshots on Cloudflare R2.
func (a *App) ListBackupSnapshots() ([]backup.Snapshot, error) {
	if a.lib == nil {
		return nil, fmt.Errorf("library not initialized")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	return a.lib.ListBackupSnapshots(ctx)
}

// StartBackupRestore starts downloading and verifying a snapshot for restore.
func (a *App) StartBackupRestore(snapshotID string) (*backup.RestoreState, error) {
	if a.lib == nil {
		return nil, fmt.Errorf("library not initialized")
	}
	return a.lib.StartBackupRestore(snapshotID)
}

// GetBackupRestoreState returns the live restore-wizard state.
func (a *App) GetBackupRestoreState() (*backup.RestoreState, error) {
	if a.lib == nil {
		return nil, fmt.Errorf("library not initialized")
	}
	return a.lib.BackupRestoreState()
}

// CancelBackupRestore aborts a running restore and clears staging data.
func (a *App) CancelBackupRestore() (*backup.RestoreState, error) {
	if a.lib == nil {
		return nil, fmt.Errorf("library not initialized")
	}
	return a.lib.CancelBackupRestore()
}

// ApplyBackupRestore applies a verified restore (export to folder or pending
// replacement processed on the next launch).
func (a *App) ApplyBackupRestore(req backup.RestoreRequest) (*backup.RestoreState, error) {
	if a.lib == nil {
		return nil, fmt.Errorf("library not initialized")
	}
	return a.lib.ApplyBackupRestore(req)
}

// PickBackupRestoreDir opens the native folder picker for the restore export
// destination.
func (a *App) PickBackupRestoreDir() (string, error) {
	return runtime.OpenDirectoryDialog(a.EventContext(), runtime.OpenDialogOptions{
		Title: "选择恢复导出的文件夹",
	})
}

// PickBackupTargetDir opens the native folder picker for the local ZIP backup
// target folder.
func (a *App) PickBackupTargetDir() (string, error) {
	return runtime.OpenDirectoryDialog(a.EventContext(), runtime.OpenDialogOptions{
		Title: "选择备份文件夹",
	})
}

// ---- Guided tour (新手引导) ----

// GetTourSeen reports whether the first-run guided tour has already played. The
// flag is database state, not a webview preference: a disposable or corrupted
// webview profile must not bring the welcome back on every launch.
func (a *App) GetTourSeen() (bool, error) {
	if a.settings == nil {
		return false, nil
	}
	return a.settings.TourSeen()
}

// SetTourSeen records that the tour played, so later launches start in the
// library. It is safe to call more than once (replays from Settings).
func (a *App) SetTourSeen() error {
	if a.settings == nil {
		return fmt.Errorf("设置存储未初始化")
	}
	return a.settings.MarkTourSeen()
}

// GetHiddenTags returns the tags the user removed from the sidebar shortcut.
// It is database state like the tour flag: a rebuilt executable or a reset
// webview profile must not bring every hidden tag back.
func (a *App) GetHiddenTags() ([]string, error) {
	if a.settings == nil {
		return []string{}, nil
	}
	return a.settings.HiddenTags()
}

// SetHiddenTags persists the sidebar shortcut's hidden list.
func (a *App) SetHiddenTags(tags []string) error {
	if a.settings == nil {
		return fmt.Errorf("设置存储未初始化")
	}
	return a.settings.SetHiddenTags(tags)
}
