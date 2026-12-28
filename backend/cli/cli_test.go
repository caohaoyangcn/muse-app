package cli

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"muse-app/backend/api"
	"muse-app/backend/database"
	"muse-app/backend/jav"
	"muse-app/backend/javdb"
	"muse-app/backend/playlist"
	"muse-app/backend/settings"
	"muse-app/backend/subtitle"
	"muse-app/backend/tasks"
	"muse-app/backend/video"
)

type videoSpec struct {
	name       string
	size       int64
	durationMs int64
	width      int
	height     int
	fps        float64
	bitrate    int64
	videoCodec string
	audioCodec string
	created    int64
	lastOpened int64
	likes      int64
	title      string
	mosaic     bool
	status     string
}

func newTestDB(t *testing.T) (*sql.DB, video.VideoRepository, *jav.SQLiteRepository, string) {
	t.Helper()
	dir := t.TempDir()
	db, _, err := database.Open(dir)
	if err != nil {
		t.Fatalf("open test database: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db, video.NewSQLiteRepository(db), jav.NewSQLiteRepository(db), filepath.Join(dir, "app.db")
}

func createVideo(t *testing.T, repo video.VideoRepository, spec videoSpec) int64 {
	t.Helper()
	if spec.status == "" {
		spec.status = video.StatusAvailable
	}
	v := &video.Video{
		Path:      filepath.Join(t.TempDir(), spec.name),
		FileName:  spec.name,
		FileSize:  spec.size,
		CreatedAt: spec.created,
		UpdatedAt: spec.created,
		Status:    spec.status,
	}
	if err := repo.Create(v); err != nil {
		t.Fatalf("create video %q: %v", spec.name, err)
	}
	if err := repo.UpdateMetadata(v.ID, spec.durationMs, spec.width, spec.height, spec.fps, spec.bitrate, spec.videoCodec, spec.audioCodec); err != nil {
		t.Fatalf("update metadata %q: %v", spec.name, err)
	}
	if spec.lastOpened > 0 {
		if err := repo.UpdateLastOpened(v.ID, spec.lastOpened); err != nil {
			t.Fatalf("update last opened %q: %v", spec.name, err)
		}
	}
	if spec.title != "" {
		if err := repo.UpdateInfo(v.ID, spec.title, ""); err != nil {
			t.Fatalf("update info %q: %v", spec.name, err)
		}
	}
	if spec.mosaic {
		if err := repo.SetMosaicRestored(v.ID, true); err != nil {
			t.Fatalf("set mosaic restored %q: %v", spec.name, err)
		}
	}
	for i := int64(0); i < spec.likes; i++ {
		if _, err := repo.IncrementLikes(v.ID); err != nil {
			t.Fatalf("increment likes %q: %v", spec.name, err)
		}
	}
	return v.ID
}

func attachScrape(t *testing.T, repo *jav.SQLiteRepository, id int64, metadata jav.Metadata, status, cover, titleZh string) {
	t.Helper()
	if err := repo.PrepareTask(id, false); err != nil {
		t.Fatalf("prepare scrape task: %v", err)
	}
	if err := repo.SaveSuccess(id, metadata, "filename", time.Now().UnixMilli()); err != nil {
		t.Fatalf("save scrape result: %v", err)
	}
	if err := repo.SetTaskStatus(id, "", status, "", "", nil); err != nil {
		t.Fatalf("set scrape status: %v", err)
	}
	if cover != "" {
		if err := repo.SetCover(id, cover); err != nil {
			t.Fatalf("set cover status: %v", err)
		}
	}
	if titleZh != "" {
		if err := repo.SetTitleTranslation(id, titleZh, ""); err != nil {
			t.Fatalf("set title translation: %v", err)
		}
	}
}

func runCLI(t *testing.T, dbPath string, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := Run(append([]string{"--db", dbPath}, args...), &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func decodeList(t *testing.T, output string) listResponse {
	t.Helper()
	var response listResponse
	if err := json.Unmarshal([]byte(output), &response); err != nil {
		t.Fatalf("decode list json: %v\n%s", err, output)
	}
	return response
}

func listIDs(response listResponse) []int64 {
	ids := make([]int64, 0, len(response.Items))
	for _, item := range response.Items {
		ids = append(ids, item.ID)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids
}

func assertIDs(t *testing.T, got, want []int64) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("ids = %v, want %v", got, want)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Fatalf("ids = %v, want %v", got, want)
		}
	}
}

func fixture(t *testing.T) (string, map[string]int64) {
	t.Helper()
	db, videos, scrape, dbPath := newTestDB(t)
	created := func(year int, month time.Month, day int) int64 {
		return time.Date(year, month, day, 12, 0, 0, 0, time.Local).UnixMilli()
	}
	ids := map[string]int64{}
	ids["v1"] = createVideo(t, videos, videoSpec{
		name: "ABW-180-1.mp4", size: 1024 * 1024 * 1024, durationMs: 90 * 60 * 1000,
		width: 1920, height: 1080, fps: 29.97, bitrate: 8_000_000,
		videoCodec: "h264", audioCodec: "aac", created: created(2024, time.January, 2),
		likes: 3, title: "第一集",
	})
	ids["v2"] = createVideo(t, videos, videoSpec{
		name: "IPX-633.mkv", size: 3 * 1024 * 1024 * 1024, durationMs: 120 * 60 * 1000,
		width: 3840, height: 2160, fps: 60, bitrate: 20_000_000,
		videoCodec: "hevc", audioCodec: "ac3", created: created(2023, time.December, 1),
		lastOpened: created(2024, time.June, 1), title: "第二集", mosaic: true,
	})
	ids["v3"] = createVideo(t, videos, videoSpec{
		name: "plain.mp4", size: 500 * 1024 * 1024, durationMs: 30 * 60 * 1000,
		width: 1280, height: 720, fps: 30, bitrate: 2_000_000,
		videoCodec: "h264", audioCodec: "", created: created(2023, time.November, 1),
		status: video.StatusMissing,
	})
	ids["trashed"] = createVideo(t, videos, videoSpec{
		name: "trashed.mp4", size: 1, created: created(2024, time.February, 1),
	})
	if err := videos.Trash(ids["trashed"], video.TrashReasonUser, created(2024, time.March, 1)); err != nil {
		t.Fatalf("trash fixture: %v", err)
	}

	release1 := time.Date(2024, time.May, 1, 0, 0, 0, 0, time.UTC).Unix()
	release2 := time.Date(2023, time.January, 15, 0, 0, 0, 0, time.UTC).Unix()
	uncensored := true
	attachScrape(t, scrape, ids["v1"], jav.Metadata{
		Code: "ABW-180", Title: "Original 1", Studio: "FALENO", Series: "Series A",
		ReleaseUnix: &release1, Actors: []string{"三上悠亜"}, Tags: []string{"剧情", "单体"},
		Provider: "javbus",
	}, jav.StatusSucceeded, jav.CoverSucceeded, "中文一")
	attachScrape(t, scrape, ids["v2"], jav.Metadata{
		Code: "IPX-633", Title: "Original 2", Studio: "S1", Series: "Series B",
		ReleaseUnix: &release2, Actors: []string{"葵つかさ"}, Tags: []string{"单体"},
		IsUncensored: &uncensored, Provider: "avmoo",
	}, jav.StatusFailed, jav.CoverNone, "")

	subs := subtitle.NewStore(db)
	if err := subs.Finish(ids["v1"], subtitle.FinishResult{Status: subtitle.StatusReady, HasJA: true, HasZh: true}, created(2024, time.January, 3)); err != nil {
		t.Fatalf("finish zh subtitle fixture: %v", err)
	}
	if err := subs.Finish(ids["v2"], subtitle.FinishResult{Status: subtitle.StatusPartial, HasJA: true}, created(2023, time.December, 2)); err != nil {
		t.Fatalf("finish ja-only subtitle fixture: %v", err)
	}
	if err := videos.SetWatchLaterAt(ids["v1"], created(2024, time.April, 2)); err != nil {
		t.Fatalf("set watch later fixture: %v", err)
	}
	playlists := playlist.NewSQLiteRepository(db)
	customPlaylist, err := playlists.Create("待看片单", created(2024, time.April, 3))
	if err != nil {
		t.Fatalf("create playlist fixture: %v", err)
	}
	if err := playlists.AddVideos(customPlaylist.ID, []int64{ids["v2"], ids["v3"]}, created(2024, time.April, 3)); err != nil {
		t.Fatalf("add playlist fixture: %v", err)
	}
	ids["playlist"] = customPlaylist.ID

	jdSnapshotAt := created(2024, time.May, 2)
	javdbRepo := javdb.NewSQLiteRepository(db)
	if err := javdbRepo.SaveSnapshot(ids["v1"], "ABW-180", 4.43, 2302, javdb.CommentsReady, []javdb.Comment{
		{Author: "alice", Content: "剧情很好，值得收藏", UsefulCount: 12, PostedAt: "2024-04-30"},
	}, 6, false, false, jdSnapshotAt); err != nil {
		t.Fatalf("save JavDB snapshot fixture: %v", err)
	}
	if _, err := javdbRepo.EnsureJob(ids["v1"], "ABW-180", 1, jdSnapshotAt); err != nil {
		t.Fatalf("ensure JavDB job fixture: %v", err)
	}
	if _, err := db.Exec(`UPDATE javdb_sync_jobs SET status=? WHERE video_id=?`, javdb.JobSucceeded, ids["v1"]); err != nil {
		t.Fatalf("finish JavDB job fixture: %v", err)
	}

	taskAt := created(2024, time.May, 4)
	taskStore := tasks.NewSQLiteStore(db)
	failedScrape, _, err := taskStore.Insert(tasks.NewTask{
		Type: tasks.TypeScrape, Title: "刮削 plain.mp4", SubjectKind: tasks.SubjectVideo,
		SubjectID: strconv.FormatInt(ids["v3"], 10), SubjectTitle: "plain.mp4",
		VideoID: ids["v3"], Trigger: tasks.TriggerManual,
	}, "scrape-worker", taskAt)
	if err != nil {
		t.Fatalf("insert failed scrape task: %v", err)
	}
	if exec, err := taskStore.ClaimNext(tasks.TypeScrape, "scrape-fail-token", taskAt+1, taskAt+60_000); err != nil || exec == nil {
		t.Fatalf("claim scrape task: %v", err)
	}
	if err := taskStore.Finish(failedScrape.ID, "scrape-fail-token", tasks.OutcomeFailed, "blocked", "源站限流", "", taskAt+2); err != nil {
		t.Fatalf("finish failed scrape task: %v", err)
	}
	queuedScrape, _, err := taskStore.Insert(tasks.NewTask{
		Type: tasks.TypeScrape, Title: "刮削 ABW-180", SubjectKind: tasks.SubjectVideo,
		SubjectID: strconv.FormatInt(ids["v1"], 10), SubjectTitle: "第一集",
		VideoID: ids["v1"], Trigger: tasks.TriggerManual,
	}, "scrape-worker", taskAt+3)
	if err != nil {
		t.Fatalf("insert queued scrape task: %v", err)
	}
	failedJavDB, _, err := taskStore.Insert(tasks.NewTask{
		Type: tasks.TypeJavDBSync, Title: "JavDB 同步 IPX-633", SubjectKind: tasks.SubjectVideo,
		SubjectID: strconv.FormatInt(ids["v2"], 10), SubjectTitle: "第二集",
		VideoID: ids["v2"], Trigger: tasks.TriggerRule,
	}, "javdb-worker", taskAt+4)
	if err != nil {
		t.Fatalf("insert failed JavDB task: %v", err)
	}
	javdbExec, err := taskStore.ClaimNext(tasks.TypeJavDBSync, "javdb-fail-token", taskAt+5, taskAt+60_000)
	if err != nil || javdbExec == nil {
		t.Fatalf("claim JavDB task: %v", err)
	}
	if err := taskStore.UpsertWorkItem(failedJavDB.ID, javdbExec.AttemptID, "IPX-633", tasks.WorkItemFailed, "", "扩展未响应", taskAt+6); err != nil {
		t.Fatalf("upsert work item: %v", err)
	}
	if err := taskStore.Finish(failedJavDB.ID, "javdb-fail-token", tasks.OutcomeFailed, "network", "连接失败", "", taskAt+7); err != nil {
		t.Fatalf("finish failed JavDB task: %v", err)
	}
	retryJavDB, _, err := taskStore.Insert(tasks.NewTask{
		Type: tasks.TypeJavDBSync, Title: "JavDB 同步 IPX-633（重试）", SubjectKind: tasks.SubjectVideo,
		SubjectID: strconv.FormatInt(ids["v2"], 10), SubjectTitle: "第二集",
		VideoID: ids["v2"], Trigger: tasks.TriggerManual, RetryOf: failedJavDB.ID,
	}, "javdb-worker", taskAt+8)
	if err != nil {
		t.Fatalf("insert retry JavDB task: %v", err)
	}
	ids["taskQueuedScrape"] = queuedScrape.ID
	ids["taskFailedScrape"] = failedScrape.ID
	ids["taskFailedJavDB"] = failedJavDB.ID
	ids["taskRetryJavDB"] = retryJavDB.ID

	previewAt := created(2024, time.May, 5)
	if ok, err := videos.SaveVideoPreview(&video.VideoPreview{
		VideoID: ids["v1"], MediaPath: "previews/pv-" + strconv.FormatInt(ids["v1"], 10) + ".mp4",
		Bytes: 12345, Status: video.PreviewStatusReady, UpdatedAt: previewAt,
	}); err != nil || !ok {
		t.Fatalf("save ready preview fixture = %v, %v", ok, err)
	}
	if ok, err := videos.SaveVideoPreview(&video.VideoPreview{
		VideoID: ids["v2"], Status: video.PreviewStatusFailed, Error: "ffmpeg failed", UpdatedAt: previewAt,
	}); err != nil || !ok {
		t.Fatalf("save failed preview fixture = %v, %v", ok, err)
	}
	if err := settings.New(db).SetPreviewBatchAuto(false); err != nil {
		t.Fatalf("set preview batch setting fixture: %v", err)
	}

	if err := db.Close(); err != nil {
		t.Fatalf("close fixture database: %v", err)
	}
	return dbPath, ids
}

func TestListLocalMetadataFilters(t *testing.T) {
	dbPath, ids := fixture(t)
	active := []int64{ids["v1"], ids["v2"], ids["v3"]}
	sort.Slice(active, func(i, j int) bool { return active[i] < active[j] })

	tests := []struct {
		name string
		args []string
		want []int64
	}{
		{"default active only", nil, active},
		{"min height", []string{"--min-height", "1080"}, []int64{ids["v1"], ids["v2"]}},
		{"video codec", []string{"--video-codec", "hevc"}, []int64{ids["v2"]}},
		{"extension", []string{"--ext", "mkv"}, []int64{ids["v2"]}},
		{"min duration", []string{"--min-duration", "60m"}, []int64{ids["v1"], ids["v2"]}},
		{"min size", []string{"--min-size", "2GB"}, []int64{ids["v2"]}},
		{"never opened", []string{"--never-opened"}, []int64{ids["v1"], ids["v3"]}},
		{"missing", []string{"--status", "missing"}, []int64{ids["v3"]}},
		{"likes", []string{"--min-likes", "2"}, []int64{ids["v1"]}},
		{"mosaic", []string{"--mosaic-restored"}, []int64{ids["v2"]}},
		{"subtitle zh", []string{"--subtitle", "zh"}, []int64{ids["v1"]}},
		{"subtitle none", []string{"--subtitle", "none"}, []int64{ids["v2"], ids["v3"]}},
		{"subtitle any", []string{"--subtitle", "any"}, []int64{ids["v1"], ids["v2"], ids["v3"]}},
		{"audio none", []string{"--audio-codec", "none"}, []int64{ids["v3"]}},
		{"min bitrate", []string{"--min-bitrate", "10000"}, []int64{ids["v2"]}},
		{"min fps", []string{"--min-fps", "50"}, []int64{ids["v2"]}},
		{"opened after", []string{"--opened-after", "2024-05-01"}, []int64{ids["v2"]}},
		{"sort size desc limit", []string{"--sort", "size", "--order", "desc", "--limit", "1"}, []int64{ids["v2"]}},
		{"offset", []string{"--sort", "size", "--order", "desc", "--limit", "1", "--offset", "1"}, []int64{ids["v1"]}},
		{"search scraped title", []string{"--search", "中文一"}, []int64{ids["v1"]}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, output, stderr := runCLI(t, dbPath, append([]string{"list", "--json"}, tt.args...)...)
			if code != 0 {
				t.Fatalf("exit = %d, stderr = %s", code, stderr)
			}
			response := decodeList(t, output)
			assertIDs(t, listIDs(response), tt.want)
		})
	}
}

func TestSubtitleFilterValidation(t *testing.T) {
	dbPath, ids := fixture(t)
	code, output, stderr := runCLI(t, dbPath, "list", "--json", "--subtitle", "zh")
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %s", code, stderr)
	}
	response := decodeList(t, output)
	assertIDs(t, listIDs(response), []int64{ids["v1"]})
	if !response.Items[0].HasZh {
		t.Fatalf("list item hasZh = false, want true: %s", output)
	}
	code, _, stderr = runCLI(t, dbPath, "list", "--json", "--subtitle", "ja")
	if code != exitUsage {
		t.Fatalf("invalid subtitle state exit = %d, stderr = %s; want %d", code, stderr, exitUsage)
	}
}

func TestListScrapedMetadataFilters(t *testing.T) {
	dbPath, ids := fixture(t)
	tests := []struct {
		name string
		args []string
		want []int64
	}{
		{"studio", []string{"--studio", "faleno"}, []int64{ids["v1"]}},
		{"series", []string{"--series", "Series B"}, []int64{ids["v2"]}},
		{"year", []string{"--year", "2024"}, []int64{ids["v1"]}},
		{"year 2023", []string{"--year", "2023"}, []int64{ids["v2"]}},
		{"release after", []string{"--release-after", "2024-01-01"}, []int64{ids["v1"]}},
		{"uncensored", []string{"--uncensored"}, []int64{ids["v2"]}},
		{"failed scrape", []string{"--scrape-status", "failed"}, []int64{ids["v2"]}},
		{"scraped", []string{"--scraped"}, []int64{ids["v1"]}},
		{"unscraped", []string{"--unscraped"}, []int64{ids["v2"], ids["v3"]}},
		{"title zh none", []string{"--title-zh", "none"}, []int64{ids["v2"]}},
		{"has cover", []string{"--has-cover"}, []int64{ids["v1"]}},
		{"no cover", []string{"--no-cover"}, []int64{ids["v2"], ids["v3"]}},
		{"actor", []string{"--actor", "三上悠亜"}, []int64{ids["v1"]}},
		{"tag union", []string{"--tag", "单体"}, []int64{ids["v1"], ids["v2"]}},
		{"sort release", []string{"--sort", "release", "--order", "desc", "--limit", "1"}, []int64{ids["v1"]}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, output, stderr := runCLI(t, dbPath, append([]string{"list", "--json"}, tt.args...)...)
			if code != 0 {
				t.Fatalf("exit = %d, stderr = %s", code, stderr)
			}
			response := decodeList(t, output)
			assertIDs(t, listIDs(response), tt.want)
		})
	}

	code, output, stderr := runCLI(t, dbPath, "list", "--json", "--with-metadata")
	if code != 0 {
		t.Fatalf("exit = %d, stderr = %s", code, stderr)
	}
	response := decodeList(t, output)
	for _, item := range response.Items {
		switch item.ID {
		case ids["v1"]:
			if item.Metadata == nil || item.Metadata.Studio != "FALENO" {
				t.Fatalf("v1 metadata = %#v", item.Metadata)
			}
		case ids["v3"]:
			if item.Metadata != nil {
				t.Fatalf("v3 metadata = %#v, want nil", item.Metadata)
			}
		}
	}
}

func TestWatchLaterAndPlaylists(t *testing.T) {
	dbPath, ids := fixture(t)
	listTests := []struct {
		name string
		args []string
		want []int64
	}{
		{"watch later flag", []string{"--watch-later"}, []int64{ids["v1"]}},
		{"watch later playlist id", []string{"--playlist", "0"}, []int64{ids["v1"]}},
		{"watch later playlist name", []string{"--playlist", "稍后再看"}, []int64{ids["v1"]}},
		{"custom playlist id", []string{"--playlist", strconv.FormatInt(ids["playlist"], 10)}, []int64{ids["v2"], ids["v3"]}},
		{"custom playlist name", []string{"--playlist", "待看片单"}, []int64{ids["v2"], ids["v3"]}},
		{"sort watch later", []string{"--sort", "watch-later", "--order", "desc", "--limit", "1"}, []int64{ids["v1"]}},
	}
	for _, tt := range listTests {
		t.Run(tt.name, func(t *testing.T) {
			code, output, stderr := runCLI(t, dbPath, append([]string{"list", "--json"}, tt.args...)...)
			if code != 0 {
				t.Fatalf("exit = %d, stderr = %s", code, stderr)
			}
			assertIDs(t, listIDs(decodeList(t, output)), tt.want)
		})
	}

	code, _, stderr := runCLI(t, dbPath, "list", "--json", "--watch-later", "--playlist", "0")
	if code != exitUsage {
		t.Fatalf("conflicting flags exit = %d, stderr = %s; want %d", code, stderr, exitUsage)
	}
	code, _, stderr = runCLI(t, dbPath, "list", "--json", "--playlist", "不存在的片单")
	if code != exitNotFound {
		t.Fatalf("missing playlist exit = %d, stderr = %s; want %d", code, stderr, exitNotFound)
	}

	code, output, stderr := runCLI(t, dbPath, "playlists", "--json")
	if code != 0 {
		t.Fatalf("playlists exit = %d, stderr = %s", code, stderr)
	}
	var lists playlistListResponse
	if err := json.Unmarshal([]byte(output), &lists); err != nil {
		t.Fatalf("decode playlists: %v\n%s", err, output)
	}
	if lists.Total != 2 || len(lists.Items) != 2 {
		t.Fatalf("playlists = %#v", lists)
	}
	watch := lists.Items[0]
	if watch.ID != playlist.WatchLaterID || watch.Name != playlist.WatchLaterName || !watch.BuiltIn || watch.Count != 1 {
		t.Fatalf("built-in playlist = %#v", watch)
	}
	custom := lists.Items[1]
	if custom.ID != ids["playlist"] || custom.Name != "待看片单" || custom.BuiltIn || custom.Count != 2 {
		t.Fatalf("custom playlist = %#v", custom)
	}

	code, output, stderr = runCLI(t, dbPath, "show", strconv.FormatInt(ids["v1"], 10), "--json")
	if code != 0 {
		t.Fatalf("show v1 exit = %d, stderr = %s", code, stderr)
	}
	var shown showResponse
	if err := json.Unmarshal([]byte(output), &shown); err != nil {
		t.Fatalf("decode show v1: %v", err)
	}
	if len(shown.Playlists) != 1 || shown.Playlists[0].ID != playlist.WatchLaterID || !shown.Playlists[0].BuiltIn {
		t.Fatalf("v1 playlists = %#v", shown.Playlists)
	}
	code, output, stderr = runCLI(t, dbPath, "show", strconv.FormatInt(ids["v2"], 10), "--json")
	if code != 0 {
		t.Fatalf("show v2 exit = %d, stderr = %s", code, stderr)
	}
	shown = showResponse{}
	if err := json.Unmarshal([]byte(output), &shown); err != nil {
		t.Fatalf("decode show v2: %v", err)
	}
	if len(shown.Playlists) != 1 || shown.Playlists[0].ID != ids["playlist"] || shown.Playlists[0].Name != "待看片单" {
		t.Fatalf("v2 playlists = %#v", shown.Playlists)
	}

	code, output, stderr = runCLI(t, dbPath, "stats", "--json")
	if code != 0 {
		t.Fatalf("stats exit = %d, stderr = %s", code, stderr)
	}
	var stats statsResponse
	if err := json.Unmarshal([]byte(output), &stats); err != nil {
		t.Fatalf("decode stats: %v", err)
	}
	if stats.WatchLater != 1 || stats.Playlists != 2 {
		t.Fatalf("stats = %#v", stats)
	}
}

func TestJavDBRatingAndSnapshot(t *testing.T) {
	dbPath, ids := fixture(t)
	listTests := []struct {
		name string
		args []string
		want []int64
	}{
		{"min rating", []string{"--min-rating", "4"}, []int64{ids["v1"]}},
		{"min rating above value", []string{"--min-rating", "4.5"}, []int64{}},
		{"max rating", []string{"--max-rating", "5"}, []int64{ids["v1"]}},
		{"rated", []string{"--rated"}, []int64{ids["v1"]}},
		{"unrated", []string{"--unrated"}, []int64{ids["v2"], ids["v3"]}},
		{"sort rating", []string{"--sort", "rating", "--order", "desc", "--limit", "1"}, []int64{ids["v1"]}},
	}
	for _, tt := range listTests {
		t.Run(tt.name, func(t *testing.T) {
			code, output, stderr := runCLI(t, dbPath, append([]string{"list", "--json"}, tt.args...)...)
			if code != 0 {
				t.Fatalf("exit = %d, stderr = %s", code, stderr)
			}
			response := decodeList(t, output)
			if len(tt.want) == 0 {
				if len(response.Items) != 0 {
					t.Fatalf("items = %d, want none", len(response.Items))
				}
				return
			}
			assertIDs(t, listIDs(response), tt.want)
		})
	}

	for _, args := range [][]string{
		{"--rated", "--unrated"},
		{"--min-rating", "-1"},
		{"--min-rating", "5", "--max-rating", "4"},
	} {
		code, _, stderr := runCLI(t, dbPath, append([]string{"list", "--json"}, args...)...)
		if code != exitUsage {
			t.Fatalf("args %v exit = %d, stderr = %s; want %d", args, code, stderr, exitUsage)
		}
	}

	code, output, stderr := runCLI(t, dbPath, "show", strconv.FormatInt(ids["v1"], 10), "--json")
	if code != 0 {
		t.Fatalf("show v1 exit = %d, stderr = %s", code, stderr)
	}
	var shown showResponse
	if err := json.Unmarshal([]byte(output), &shown); err != nil {
		t.Fatalf("decode show v1: %v", err)
	}
	if shown.Video.JavDBRating != 4.43 || shown.Video.JavDBRatingCount != 2302 {
		t.Fatalf("video rating = %v (%d)", shown.Video.JavDBRating, shown.Video.JavDBRatingCount)
	}
	if shown.JavDB == nil || shown.JavDB.Rating != 4.43 || shown.JavDB.RatingCount != 2302 {
		t.Fatalf("snapshot = %#v", shown.JavDB)
	}
	if shown.JavDB.SyncStatus != javdb.JobSucceeded || len(shown.JavDB.Comments) != 1 || shown.JavDB.Comments[0].Author != "alice" {
		t.Fatalf("snapshot detail = %#v", shown.JavDB)
	}

	code, output, stderr = runCLI(t, dbPath, "show", strconv.FormatInt(ids["v1"], 10), "--json", "--no-javdb")
	if code != 0 {
		t.Fatalf("show --no-javdb exit = %d, stderr = %s", code, stderr)
	}
	shown = showResponse{}
	if err := json.Unmarshal([]byte(output), &shown); err != nil {
		t.Fatalf("decode show --no-javdb: %v", err)
	}
	if shown.JavDB != nil {
		t.Fatalf("snapshot = %#v, want nil", shown.JavDB)
	}

	code, output, stderr = runCLI(t, dbPath, "show", strconv.FormatInt(ids["v2"], 10), "--json")
	if code != 0 {
		t.Fatalf("show v2 exit = %d, stderr = %s", code, stderr)
	}
	shown = showResponse{}
	if err := json.Unmarshal([]byte(output), &shown); err != nil {
		t.Fatalf("decode show v2: %v", err)
	}
	if shown.JavDB != nil || shown.Video.JavDBRating != 0 {
		t.Fatalf("v2 snapshot = %#v, rating = %v", shown.JavDB, shown.Video.JavDBRating)
	}
}

func TestTaskCenterCommands(t *testing.T) {
	dbPath, ids := fixture(t)
	listTests := []struct {
		name string
		args []string
		want []int64
	}{
		{"type javdb sync", []string{"--type", "javdb_sync"}, []int64{ids["taskFailedJavDB"], ids["taskRetryJavDB"]}},
		{"state queued", []string{"--state", "queued"}, []int64{ids["taskQueuedScrape"], ids["taskRetryJavDB"]}},
		{"outcome failed", []string{"--outcome", "failed"}, []int64{ids["taskFailedScrape"], ids["taskFailedJavDB"]}},
		{"status failed", []string{"--status", "failed"}, []int64{ids["taskFailedScrape"], ids["taskFailedJavDB"]}},
		{"status queued", []string{"--status", "queued"}, []int64{ids["taskQueuedScrape"], ids["taskRetryJavDB"]}},
		{"trigger rule", []string{"--trigger", "rule"}, []int64{ids["taskFailedJavDB"]}},
		{"retryable", []string{"--retryable"}, []int64{ids["taskFailedScrape"]}},
		{"video id", []string{"--video", strconv.FormatInt(ids["v2"], 10)}, []int64{ids["taskFailedJavDB"], ids["taskRetryJavDB"]}},
		{"search error", []string{"--search", "连接失败"}, []int64{ids["taskFailedJavDB"]}},
		{"search video code", []string{"--search", "IPX-633"}, []int64{ids["taskFailedJavDB"], ids["taskRetryJavDB"]}},
		{"limit unlimited", []string{"--limit", "0"}, []int64{ids["taskFailedScrape"], ids["taskQueuedScrape"], ids["taskFailedJavDB"], ids["taskRetryJavDB"]}},
	}
	for _, tt := range listTests {
		t.Run(tt.name, func(t *testing.T) {
			code, output, stderr := runCLI(t, dbPath, append([]string{"tasks", "--json"}, tt.args...)...)
			if code != 0 {
				t.Fatalf("exit = %d, stderr = %s", code, stderr)
			}
			var response taskListResponse
			if err := json.Unmarshal([]byte(output), &response); err != nil {
				t.Fatalf("decode tasks json: %v\n%s", err, output)
			}
			assertIDs(t, taskIDs(response.Items), tt.want)
		})
	}

	code, output, stderr := runCLI(t, dbPath, "tasks", "--json", "--sort", "created_asc", "--limit", "1")
	if code != 0 {
		t.Fatalf("sort exit = %d, stderr = %s", code, stderr)
	}
	var sorted taskListResponse
	if err := json.Unmarshal([]byte(output), &sorted); err != nil {
		t.Fatalf("decode sorted tasks: %v", err)
	}
	if sorted.Total != 4 || len(sorted.Items) != 1 || sorted.Items[0].Task.ID != ids["taskFailedScrape"] {
		t.Fatalf("sorted = %#v", sorted)
	}

	for _, args := range [][]string{
		{"--type", "unknown"},
		{"--status", "unknown"},
		{"--limit", "1001"},
		{"--sort", "unknown"},
	} {
		code, _, stderr := runCLI(t, dbPath, append([]string{"tasks", "--json"}, args...)...)
		if code != exitUsage {
			t.Fatalf("args %v exit = %d, stderr = %s; want %d", args, code, stderr, exitUsage)
		}
	}

	code, output, stderr = runCLI(t, dbPath, "task", strconv.FormatInt(ids["taskFailedJavDB"], 10), "--json")
	if code != 0 {
		t.Fatalf("task detail exit = %d, stderr = %s", code, stderr)
	}
	var detail api.TaskCenterDetail
	if err := json.Unmarshal([]byte(output), &detail); err != nil {
		t.Fatalf("decode task detail: %v\n%s", err, output)
	}
	if detail.Task.ID != ids["taskFailedJavDB"] || detail.Task.Outcome != tasks.OutcomeFailed {
		t.Fatalf("detail task = %#v", detail.Task)
	}
	if len(detail.Attempts) != 1 || detail.Attempts[0].State != tasks.AttemptFailed || detail.Attempts[0].Error != "连接失败" {
		t.Fatalf("detail attempts = %#v", detail.Attempts)
	}
	if len(detail.WorkItems) != 1 || detail.WorkItems[0].Key != "IPX-633" {
		t.Fatalf("detail work items = %#v", detail.WorkItems)
	}
	if detail.Video == nil || detail.Video.ID != ids["v2"] {
		t.Fatalf("detail video = %#v", detail.Video)
	}

	code, _, stderr = runCLI(t, dbPath, "task", "999999", "--json")
	if code != exitNotFound {
		t.Fatalf("missing task exit = %d, stderr = %s; want %d", code, stderr, exitNotFound)
	}
	code, _, stderr = runCLI(t, dbPath, "task", "abc", "--json")
	if code != exitUsage {
		t.Fatalf("invalid task id exit = %d, stderr = %s; want %d", code, stderr, exitUsage)
	}
}

func taskIDs(items []api.TaskCenterItem) []int64 {
	out := make([]int64, 0, len(items))
	for _, item := range items {
		out = append(out, item.Task.ID)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func TestPreviewCacheCommands(t *testing.T) {
	dbPath, ids := fixture(t)
	listTests := []struct {
		name string
		args []string
		want []int64
	}{
		{"ready", []string{"--preview", "ready"}, []int64{ids["v1"]}},
		{"failed", []string{"--preview", "failed"}, []int64{ids["v2"]}},
		{"none", []string{"--preview", "none"}, []int64{ids["v3"]}},
		{"any", []string{"--preview", "any"}, []int64{ids["v1"], ids["v2"], ids["v3"]}},
	}
	for _, tt := range listTests {
		t.Run(tt.name, func(t *testing.T) {
			code, output, stderr := runCLI(t, dbPath, append([]string{"list", "--json"}, tt.args...)...)
			if code != 0 {
				t.Fatalf("exit = %d, stderr = %s", code, stderr)
			}
			assertIDs(t, listIDs(decodeList(t, output)), tt.want)
		})
	}
	code, _, stderr := runCLI(t, dbPath, "list", "--json", "--preview", "stale")
	if code != exitUsage {
		t.Fatalf("invalid preview state exit = %d, stderr = %s; want %d", code, stderr, exitUsage)
	}

	code, output, stderr := runCLI(t, dbPath, "previews", "--json")
	if code != 0 {
		t.Fatalf("previews exit = %d, stderr = %s", code, stderr)
	}
	var summary previewsResponse
	if err := json.Unmarshal([]byte(output), &summary); err != nil {
		t.Fatalf("decode previews: %v\n%s", err, output)
	}
	want := previewsResponse{ActiveVideos: 3, Remote: 0, Ready: 1, Failed: 1, None: 1, BatchAuto: false}
	if summary != want {
		t.Fatalf("previews = %#v, want %#v", summary, want)
	}

	code, output, stderr = runCLI(t, dbPath, "show", strconv.FormatInt(ids["v1"], 10), "--json")
	if code != 0 {
		t.Fatalf("show v1 exit = %d, stderr = %s", code, stderr)
	}
	var shown showResponse
	if err := json.Unmarshal([]byte(output), &shown); err != nil {
		t.Fatalf("decode show v1: %v", err)
	}
	if shown.Preview == nil || shown.Preview.Status != video.PreviewStatusReady || shown.Preview.Bytes != 12345 {
		t.Fatalf("v1 preview = %#v", shown.Preview)
	}
	if shown.Preview.MediaPath != "previews/pv-"+strconv.FormatInt(ids["v1"], 10)+".mp4" {
		t.Fatalf("v1 preview path = %q", shown.Preview.MediaPath)
	}

	code, output, stderr = runCLI(t, dbPath, "show", strconv.FormatInt(ids["v2"], 10), "--json")
	if code != 0 {
		t.Fatalf("show v2 exit = %d, stderr = %s", code, stderr)
	}
	shown = showResponse{}
	if err := json.Unmarshal([]byte(output), &shown); err != nil {
		t.Fatalf("decode show v2: %v", err)
	}
	if shown.Preview == nil || shown.Preview.Status != video.PreviewStatusFailed || shown.Preview.Error != "ffmpeg failed" {
		t.Fatalf("v2 preview = %#v", shown.Preview)
	}

	code, output, stderr = runCLI(t, dbPath, "show", strconv.FormatInt(ids["v3"], 10), "--json")
	if code != 0 {
		t.Fatalf("show v3 exit = %d, stderr = %s", code, stderr)
	}
	shown = showResponse{}
	if err := json.Unmarshal([]byte(output), &shown); err != nil {
		t.Fatalf("decode show v3: %v", err)
	}
	if shown.Preview != nil {
		t.Fatalf("v3 preview = %#v, want nil", shown.Preview)
	}
}

func TestShowByIDCodeAndPart(t *testing.T) {
	db, videos, scrape, dbPath := newTestDB(t)
	first := createVideo(t, videos, videoSpec{name: "ABW-180-1.mp4", size: 1, status: video.StatusAvailable})
	second := createVideo(t, videos, videoSpec{name: "ABW-180-2.mp4", size: 1, status: video.StatusAvailable})
	attachScrape(t, scrape, first, jav.Metadata{Code: "ABW-180", Studio: "FALENO"}, jav.StatusSucceeded, "", "")
	attachScrape(t, scrape, second, jav.Metadata{Code: "ABW-180", Studio: "FALENO"}, jav.StatusSucceeded, "", "")
	if err := db.Close(); err != nil {
		t.Fatalf("close database: %v", err)
	}

	code, output, stderr := runCLI(t, dbPath, "show", strconv.FormatInt(first, 10), "--json")
	if code != 0 {
		t.Fatalf("show id exit = %d, stderr = %s", code, stderr)
	}
	var byID showResponse
	if err := json.Unmarshal([]byte(output), &byID); err != nil {
		t.Fatalf("decode show id: %v", err)
	}
	if byID.Video.ID != first {
		t.Fatalf("show id = %d, want %d", byID.Video.ID, first)
	}

	code, output, _ = runCLI(t, dbPath, "show", "ABW-180", "--json")
	if code != exitAmbiguous {
		t.Fatalf("ambiguous exit = %d, want %d; output=%s", code, exitAmbiguous, output)
	}
	code, _, stderr = runCLI(t, dbPath, "show", "ABW-180", "--json")
	if code != exitAmbiguous {
		t.Fatalf("ambiguous stderr exit = %d, want %d", code, exitAmbiguous)
	}
	if !strings.Contains(stderr, `"code":"ambiguous"`) || !strings.Contains(stderr, `"id":1`) || !strings.Contains(stderr, `"id":2`) {
		t.Fatalf("ambiguous stderr = %s", stderr)
	}

	code, output, stderr = runCLI(t, dbPath, "show", "ABW-180", "--part", "2", "--json")
	if code != 0 {
		t.Fatalf("show part exit = %d, stderr = %s", code, stderr)
	}
	var byPart showResponse
	if err := json.Unmarshal([]byte(output), &byPart); err != nil {
		t.Fatalf("decode show part: %v", err)
	}
	if byPart.Video.ID != second {
		t.Fatalf("show part id = %d, want %d", byPart.Video.ID, second)
	}
}

func TestFacetsAndFields(t *testing.T) {
	dbPath, _ := fixture(t)
	code, output, stderr := runCLI(t, dbPath, "facets", "--json")
	if code != 0 {
		t.Fatalf("facets exit = %d, stderr = %s", code, stderr)
	}
	var facets facetResponse
	if err := json.Unmarshal([]byte(output), &facets); err != nil {
		t.Fatalf("decode facets: %v", err)
	}
	if !hasFacet(facets.Extensions, "mp4") || !hasFacet(facets.Resolutions, "1920x1080") {
		t.Fatalf("facets = %#v", facets)
	}
	if !hasFacet(facets.Studios, "FALENO") {
		t.Fatalf("studios = %#v", facets.Studios)
	}

	code, output, stderr = runCLI(t, dbPath, "fields", "--json")
	if code != 0 {
		t.Fatalf("fields exit = %d, stderr = %s", code, stderr)
	}
	if !strings.Contains(output, `"name":"size"`) || !strings.Contains(output, `"name":"studio"`) {
		t.Fatalf("fields = %s", output)
	}
	for _, field := range []string{"watchLaterAt", "javdbRating", "previewStatus", "playlist", "hasZh"} {
		if !strings.Contains(output, `"name":"`+field+`"`) {
			t.Fatalf("fields contract missing %q: %s", field, output)
		}
	}
}

func hasFacet(items []facetCount, name string) bool {
	for _, item := range items {
		if item.Name == name && item.Count > 0 {
			return true
		}
	}
	return false
}

func TestInfoStatsAndTrash(t *testing.T) {
	dbPath, ids := fixture(t)
	code, output, stderr := runCLI(t, dbPath, "info", "--json")
	if code != 0 {
		t.Fatalf("info exit = %d, stderr = %s", code, stderr)
	}
	var info infoResponse
	if err := json.Unmarshal([]byte(output), &info); err != nil {
		t.Fatalf("decode info: %v", err)
	}
	if info.SchemaVersion != database.RequiredSchemaVersion() || info.Videos != 3 || info.Trashed != 1 {
		t.Fatalf("info = %#v", info)
	}

	code, output, stderr = runCLI(t, dbPath, "stats", "--json")
	if code != 0 {
		t.Fatalf("stats exit = %d, stderr = %s", code, stderr)
	}
	var stats statsResponse
	if err := json.Unmarshal([]byte(output), &stats); err != nil {
		t.Fatalf("decode stats: %v", err)
	}
	if stats.Videos != 3 || stats.Scraped != 2 || stats.WithActors != 2 || stats.WithTags != 2 {
		t.Fatalf("stats = %#v", stats)
	}

	code, output, stderr = runCLI(t, dbPath, "trash", "--json")
	if code != 0 {
		t.Fatalf("trash exit = %d, stderr = %s", code, stderr)
	}
	var trash trashResponse
	if err := json.Unmarshal([]byte(output), &trash); err != nil {
		t.Fatalf("decode trash: %v", err)
	}
	if trash.Total != 1 || trash.Items[0].ID != ids["trashed"] || trash.RetentionDays <= 0 {
		t.Fatalf("trash = %#v", trash)
	}
}

func TestDatabaseErrors(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing.db")
	code, _, stderr := runCLI(t, missing, "list", "--json")
	if code != exitDatabase {
		t.Fatalf("missing db exit = %d, want %d", code, exitDatabase)
	}
	if !strings.Contains(stderr, `"code":"database_unavailable"`) {
		t.Fatalf("missing db stderr = %s", stderr)
	}

	db, _, _, dbPath := newTestDB(t)
	if _, err := db.Exec(`PRAGMA user_version = 1`); err != nil {
		t.Fatalf("set old schema: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close database: %v", err)
	}
	code, _, stderr = runCLI(t, dbPath, "list", "--json")
	if code != exitDatabase || !strings.Contains(stderr, "schema") {
		t.Fatalf("schema mismatch exit = %d, stderr = %s", code, stderr)
	}
}

func TestFieldsWithoutDatabase(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := Run([]string{"fields", "--json"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("fields exit = %d, stderr = %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), `"fields"`) {
		t.Fatalf("fields output = %s", stdout.String())
	}
}

func TestOpenReadOnlyRejectsWrites(t *testing.T) {
	dbPath, _ := fixture(t)
	db, err := database.OpenReadOnly(dbPath)
	if err != nil {
		t.Fatalf("open read-only: %v", err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.Exec(`CREATE TABLE should_not_exist (id INTEGER)`); err == nil {
		t.Fatal("read-only handle accepted a write")
	}
}
