package api

import (
	"context"
	"database/sql"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"muse-app/backend/database"
	"muse-app/backend/jav"
	"muse-app/backend/taskexec"
	"muse-app/backend/tasks"
	"muse-app/backend/video"
)

type bgTranslator struct{ result string }

func (t bgTranslator) Configured() bool { return true }
func (t bgTranslator) Available() bool  { return true }

func (t bgTranslator) TranslateTitle(context.Context, string) (string, error) {
	return t.result, nil
}

func (t bgTranslator) TranslateTitles(_ context.Context, titles []string) ([]string, []error) {
	translations := make([]string, len(titles))
	errs := make([]error, len(titles))
	for i := range titles {
		translations[i] = t.result
	}
	return translations, errs
}

func newBackgroundLibrary(t *testing.T) (*Library, *jav.Service, *tasks.Manager, *sql.DB, int64) {
	t.Helper()
	db, err := sql.Open(database.DriverName, "file:"+filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if _, err := database.Migrate(db); err != nil {
		t.Fatal(err)
	}

	discard := slog.New(slog.NewTextHandler(io.Discard, nil))
	vr := video.NewSQLiteRepository(db)
	videoSvc := video.NewService(vr, nil, t.TempDir(), discard, nil)
	lib := New(videoSvc, discard)
	javRepo := jav.NewSQLiteRepository(db)
	svc := jav.NewService(javRepo, vr, nil, "", nil, discard, 1)
	t.Cleanup(svc.Close)
	lib.SetJavService(svc)

	manager := tasks.NewManager(tasks.NewSQLiteStore(db), discard)
	if err := taskexec.RegisterAll(manager, svc); err != nil {
		t.Fatal(err)
	}
	lib.SetTaskManager(manager)
	t.Cleanup(manager.Close)

	v := &video.Video{
		Path:      filepath.Join(t.TempDir(), "IPX-633.mp4"),
		FileName:  "IPX-633.mp4",
		FileSize:  7,
		Status:    video.StatusAvailable,
		CreatedAt: 1,
		UpdatedAt: 1,
	}
	if err := vr.Create(v); err != nil {
		t.Fatal(err)
	}
	if err := javRepo.PrepareTask(v.ID, false); err != nil {
		t.Fatal(err)
	}
	if err := javRepo.SaveSuccess(v.ID, jav.Metadata{Code: "IPX-633", Title: "となりの人妻"}, "filename", 1); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE jav_scrape_tasks SET status='succeeded', finished_at=1 WHERE video_id=?`, v.ID); err != nil {
		t.Fatal(err)
	}
	return lib, svc, manager, db, v.ID
}

func waitForTaskItem(t *testing.T, lib *Library, match func(tasks.Task) bool) TaskCenterItem {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		page, err := lib.QueryTasks(tasks.Query{Limit: 100})
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range page.Items {
			if match(item.Task) {
				return item
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("task did not reach the expected state")
	return TaskCenterItem{}
}

func TestQueryTasksKeepsIndependentRowsLinkedToVideo(t *testing.T) {
	lib, _, _, _, videoID := newBackgroundLibrary(t)
	if _, _, err := lib.queueScrapeTask(videoID, false, tasks.TriggerManual); err != nil {
		t.Fatal(err)
	}
	if _, _, err := lib.queueTitleTranslationTask(videoID, tasks.TriggerRule); err != nil {
		t.Fatal(err)
	}

	page, err := lib.QueryTasks(tasks.Query{Sort: "updated_desc", Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 2 || len(page.Items) != 2 {
		t.Fatalf("page = %+v, want two independent tasks", page)
	}
	for _, item := range page.Items {
		if item.Video == nil || item.Video.ID != videoID || item.Video.JavCode != "IPX-633" {
			t.Fatalf("item video = %+v, want the linked favorite", item.Video)
		}
		if item.Task.VideoID != videoID {
			t.Fatalf("task = %+v, want video %d", item.Task, videoID)
		}
	}
	if page.Facets.Types[string(tasks.TypeScrape)] != 1 ||
		page.Facets.Types[string(tasks.TypeTitleTranslation)] != 1 {
		t.Fatalf("facets = %+v", page.Facets)
	}

	paged, err := lib.QueryTasks(tasks.Query{Sort: "updated_desc", Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	if paged.Total != 2 || len(paged.Items) != 1 {
		t.Fatalf("paged = %+v, want one returned row out of two", paged)
	}
	if paged.Items[0].Video == nil || paged.Items[0].Video.JavCode != "IPX-633" {
		t.Fatalf("paged video = %+v, want the linked favorite", paged.Items[0].Video)
	}

	filtered, err := lib.QueryTasks(tasks.Query{
		Types:   []tasks.Type{tasks.TypeScrape},
		Keyword: "ipx-633",
		Limit:   1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if filtered.Total != 1 || filtered.Items[0].Task.Type != tasks.TypeScrape {
		t.Fatalf("filtered = %+v, want only the scrape task", filtered)
	}
}

func TestTaskDisplayStatusMapsControlPlaneAndOutcome(t *testing.T) {
	cases := []struct {
		name string
		task tasks.Task
		want string
	}{
		{name: "queued", task: tasks.Task{State: tasks.StateQueued}, want: "queued"},
		{name: "running", task: tasks.Task{State: tasks.StateRunning}, want: "running"},
		{name: "paused", task: tasks.Task{State: tasks.StatePaused}, want: "paused"},
		{name: "cancelling", task: tasks.Task{State: tasks.StateCancelling}, want: "cancelling"},
		{
			name: "succeeded",
			task: tasks.Task{State: tasks.StateFinished, Outcome: tasks.OutcomeSucceeded},
			want: "succeeded",
		},
		{
			name: "partial",
			task: tasks.Task{State: tasks.StateFinished, Outcome: tasks.OutcomePartial},
			want: "partial",
		},
		{
			name: "failed",
			task: tasks.Task{State: tasks.StateFinished, Outcome: tasks.OutcomeFailed},
			want: "failed",
		},
		{
			name: "cancelled",
			task: tasks.Task{State: tasks.StateFinished, Outcome: tasks.OutcomeCancelled},
			want: "cancelled",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := TaskDisplayStatus(tc.task); got != tc.want {
				t.Fatalf("TaskDisplayStatus(%+v) = %q, want %q", tc.task, got, tc.want)
			}
		})
	}
}

func TestTaskCanRetryMatchesTerminalNonSuccessOutcomes(t *testing.T) {
	cases := []struct {
		name string
		task tasks.Task
		want bool
	}{
		{name: "queued", task: tasks.Task{State: tasks.StateQueued}, want: false},
		{name: "running", task: tasks.Task{State: tasks.StateRunning}, want: false},
		{name: "paused", task: tasks.Task{State: tasks.StatePaused}, want: false},
		{name: "cancelling", task: tasks.Task{State: tasks.StateCancelling}, want: false},
		{
			name: "finished without outcome",
			task: tasks.Task{State: tasks.StateFinished},
			want: false,
		},
		{
			name: "succeeded",
			task: tasks.Task{State: tasks.StateFinished, Outcome: tasks.OutcomeSucceeded},
			want: false,
		},
		{
			name: "partial",
			task: tasks.Task{State: tasks.StateFinished, Outcome: tasks.OutcomePartial},
			want: true,
		},
		{
			name: "failed",
			task: tasks.Task{State: tasks.StateFinished, Outcome: tasks.OutcomeFailed},
			want: true,
		},
		{
			name: "cancelled",
			task: tasks.Task{State: tasks.StateFinished, Outcome: tasks.OutcomeCancelled},
			want: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := taskCanRetry(tc.task, nil); got != tc.want {
				t.Fatalf("taskCanRetry(%+v) = %v, want %v", tc.task, got, tc.want)
			}
		})
	}
}

func TestQueryTasksFiltersCompositeStatusWithUnfilteredFacets(t *testing.T) {
	lib, _, _, _, videoID := newBackgroundLibrary(t)
	if _, _, err := lib.queueScrapeTask(videoID, false, tasks.TriggerManual); err != nil {
		t.Fatal(err)
	}
	cancelled, _, err := lib.queueTitleTranslationTask(videoID, tasks.TriggerRule)
	if err != nil {
		t.Fatal(err)
	}
	if err := lib.CancelTask(cancelled.ID); err != nil {
		t.Fatal(err)
	}

	page, err := lib.QueryTasks(tasks.Query{
		Statuses: []string{"cancelled"},
		Limit:    100,
	})
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 1 || len(page.Items) != 1 {
		t.Fatalf("filtered page = %+v, want only the cancelled task", page)
	}
	if page.Items[0].Task.ID != cancelled.ID || page.Items[0].Task.Outcome != tasks.OutcomeCancelled {
		t.Fatalf("filtered item = %+v, want cancelled task %d", page.Items[0], cancelled.ID)
	}
	if page.Facets.Statuses["queued"] != 1 || page.Facets.Statuses["cancelled"] != 1 {
		t.Fatalf("facets = %+v, want unfiltered queued and cancelled counts", page.Facets)
	}
	if page.Facets.Types[string(tasks.TypeScrape)] != 1 ||
		page.Facets.Types[string(tasks.TypeTitleTranslation)] != 1 {
		t.Fatalf("type facets = %+v, want unfiltered counts", page.Facets.Types)
	}
}

func TestQueryTasksFiltersRetryableWithUnfilteredFacet(t *testing.T) {
	lib, _, _, _, videoID := newBackgroundLibrary(t)
	if _, _, err := lib.queueScrapeTask(videoID, false, tasks.TriggerManual); err != nil {
		t.Fatal(err)
	}
	cancelled, _, err := lib.queueTitleTranslationTask(videoID, tasks.TriggerRule)
	if err != nil {
		t.Fatal(err)
	}
	if err := lib.CancelTask(cancelled.ID); err != nil {
		t.Fatal(err)
	}

	page, err := lib.QueryTasks(tasks.Query{Retryable: true, Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 1 || len(page.Items) != 1 {
		t.Fatalf("filtered page = %+v, want only the cancelled task", page)
	}
	if page.Items[0].Task.ID != cancelled.ID || page.Items[0].Task.Outcome != tasks.OutcomeCancelled {
		t.Fatalf("filtered item = %+v, want cancelled task %d", page.Items[0], cancelled.ID)
	}
	if page.Facets.Retryable != 1 {
		t.Fatalf("retryable facet = %d, want 1", page.Facets.Retryable)
	}
	if page.Facets.Statuses["queued"] != 1 || page.Facets.Statuses["cancelled"] != 1 {
		t.Fatalf("facets = %+v, want unfiltered queued and cancelled counts", page.Facets)
	}

	intersected, err := lib.QueryTasks(tasks.Query{
		Statuses:  []string{"queued"},
		Retryable: true,
		Limit:     100,
	})
	if err != nil {
		t.Fatal(err)
	}
	if intersected.Total != 0 {
		t.Fatalf("intersected page = %+v, want no queued retryable task", intersected)
	}
}

func TestQueryTasksExcludesRetriedTaskFromRetryableFilter(t *testing.T) {
	lib, _, _, _, videoID := newBackgroundLibrary(t)
	failed, _, err := lib.queueTitleTranslationTask(videoID, tasks.TriggerManual)
	if err != nil {
		t.Fatal(err)
	}
	if err := lib.CancelTask(failed.ID); err != nil {
		t.Fatal(err)
	}
	retried, err := lib.RetryTask(failed.ID)
	if err != nil {
		t.Fatal(err)
	}

	page, err := lib.QueryTasks(tasks.Query{Retryable: true, Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 0 || len(page.Items) != 0 {
		t.Fatalf("retryable page = %+v, want the superseded failure hidden", page)
	}
	if page.Facets.Retryable != 0 {
		t.Fatalf("retryable facet = %d, want 0", page.Facets.Retryable)
	}

	history, err := lib.QueryTasks(tasks.Query{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	if history.Total != 2 {
		t.Fatalf("history total = %d, want both the failure and its retry", history.Total)
	}
	seen := make(map[int64]bool, len(history.Items))
	for _, item := range history.Items {
		seen[item.Task.ID] = true
	}
	if !seen[failed.ID] || !seen[retried.ID] {
		t.Fatalf("history ids = %v, want failed %d and retried %d", seen, failed.ID, retried.ID)
	}
}

func TestQueryTasksOffersOnlyLatestFailedRetryInChain(t *testing.T) {
	lib, _, _, _, videoID := newBackgroundLibrary(t)
	failed, _, err := lib.queueTitleTranslationTask(videoID, tasks.TriggerManual)
	if err != nil {
		t.Fatal(err)
	}
	if err := lib.CancelTask(failed.ID); err != nil {
		t.Fatal(err)
	}
	retried, err := lib.RetryTask(failed.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := lib.CancelTask(retried.ID); err != nil {
		t.Fatal(err)
	}

	page, err := lib.QueryTasks(tasks.Query{Retryable: true, Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 1 || len(page.Items) != 1 || page.Items[0].Task.ID != retried.ID {
		t.Fatalf("retryable page = %+v, want only the latest failure %d", page, retried.ID)
	}
	if page.Facets.Retryable != 1 {
		t.Fatalf("retryable facet = %d, want 1", page.Facets.Retryable)
	}
}

func TestActorFillStatusAdaptsUnifiedTaskHistory(t *testing.T) {
	lib, _, manager, db, _ := newBackgroundLibrary(t)
	created, err := manager.EnqueueMany([]tasks.NewTask{
		{
			Type:         tasks.TypeActorFill,
			SubjectKind:  tasks.SubjectActor,
			SubjectID:    "葵つかさ",
			SubjectTitle: "葵つかさ",
			Trigger:      tasks.TriggerManual,
			DedupeKey:    "actor_fill:葵つかさ",
		},
		{
			Type:         tasks.TypeActorFill,
			SubjectKind:  tasks.SubjectActor,
			SubjectID:    "水野あかり",
			SubjectTitle: "水野あかり",
			Trigger:      tasks.TriggerManual,
			DedupeKey:    "actor_fill:水野あかり",
		},
		{
			Type:         tasks.TypeActorFill,
			SubjectKind:  tasks.SubjectActor,
			SubjectID:    "白石みなみ",
			SubjectTitle: "白石みなみ",
			Trigger:      tasks.TriggerManual,
			DedupeKey:    "actor_fill:白石みなみ",
		},
	}, "batch-actors")
	if err != nil {
		t.Fatal(err)
	}
	if created != 3 {
		t.Fatalf("created = %d, want 3", created)
	}
	rows, err := manager.List(tasks.Query{Types: []tasks.Type{tasks.TypeActorFill}})
	if err != nil {
		t.Fatal(err)
	}
	byName := make(map[string]int64, len(rows))
	for _, row := range rows {
		byName[row.SubjectID] = row.ID
	}
	if _, err := db.Exec(
		`UPDATE tasks SET state='running', current_step='正在查询演员资料' WHERE id=?`,
		byName["葵つかさ"],
	); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(
		`UPDATE tasks SET state='finished', outcome='succeeded', error_code=? WHERE id=?`,
		jav.ErrorNotFound, byName["水野あかり"],
	); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(
		`UPDATE tasks SET state='finished', outcome='failed', error='timeout' WHERE id=?`,
		byName["白石みなみ"],
	); err != nil {
		t.Fatal(err)
	}

	status, err := lib.ActorFillStatus()
	if err != nil {
		t.Fatal(err)
	}
	if status.Total != 3 || status.Running != 1 || status.Current != "正在查询演员资料" ||
		status.NotFound != 1 || status.Failed != 1 || !status.Active {
		t.Fatalf("status = %+v, want one running, one not found and one failed", status)
	}
}

func TestTranslateMissingTitlesRunsThroughKernel(t *testing.T) {
	lib, svc, manager, _, videoID := newBackgroundLibrary(t)
	svc.SetTitleTranslator(bgTranslator{result: "邻家的人妻"})
	manager.Start()
	queued, err := lib.TranslateMissingJavTitles()
	if err != nil {
		t.Fatalf("translate missing: %v", err)
	}
	if queued != 1 {
		t.Fatalf("queued = %d, want 1", queued)
	}

	item := waitForTaskItem(t, lib, func(task tasks.Task) bool {
		return task.Type == tasks.TypeTitleTranslation && task.State == tasks.StateFinished
	})
	if item.Task.Outcome != tasks.OutcomeSucceeded {
		t.Fatalf("task = %+v, want succeeded", item.Task)
	}
	if item.Task.Progress.Done != 1 || item.Task.Progress.Total != 1 {
		t.Fatalf("progress = %+v, want one completed translation", item.Task.Progress)
	}
	detail, err := lib.TaskDetail(item.Task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(detail.Attempts) != 1 || detail.Attempts[0].State != tasks.AttemptSucceeded {
		t.Fatalf("attempts = %+v, want one succeeded attempt", detail.Attempts)
	}
	if detail.Video == nil || detail.Video.ID != videoID {
		t.Fatalf("detail video = %+v", detail.Video)
	}
}

func TestTaskCancelAndRetryPreserveHistory(t *testing.T) {
	lib, _, _, _, videoID := newBackgroundLibrary(t)
	created, _, err := lib.queueTitleTranslationTask(videoID, tasks.TriggerManual)
	if err != nil {
		t.Fatal(err)
	}
	if err := lib.CancelTask(created.ID); err != nil {
		t.Fatal(err)
	}
	cancelled, err := lib.TaskDetail(created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if cancelled.Task.State != tasks.StateFinished || cancelled.Task.Outcome != tasks.OutcomeCancelled {
		t.Fatalf("cancelled task = %+v", cancelled.Task)
	}

	retried, err := lib.RetryTask(created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if retried.ID == created.ID || retried.RetryOf != created.ID || retried.State != tasks.StateQueued {
		t.Fatalf("retried task = %+v", retried)
	}
}

func TestQueryTasksWithoutManagerReturnsError(t *testing.T) {
	lib := New(nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if _, err := lib.QueryTasks(tasks.Query{}); err == nil {
		t.Fatal("want an error without a wired task manager")
	}
}

func TestFileScanRunsOutsideTaskKernel(t *testing.T) {
	lib, _, manager, db, videoID := newBackgroundLibrary(t)
	var mediaPath string
	if err := db.QueryRow(`SELECT path FROM videos WHERE id = ?`, videoID).Scan(&mediaPath); err != nil {
		t.Fatalf("read video path: %v", err)
	}
	if err := os.WriteFile(mediaPath, []byte("video"), 0o644); err != nil {
		t.Fatalf("write media fixture: %v", err)
	}
	lib.tasks = nil

	started := lib.ScanFileStatuses()
	if !started.Running || started.StartedAt == 0 {
		t.Fatalf("started = %+v, want a running pass", started)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		status := lib.FileScanStatus()
		if !status.Running {
			if status.Total != 1 || status.Checked != 1 || status.Error != "" {
				t.Fatalf("status = %+v, want a clean one-file pass", status)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("file scan did not finish")
		}
		time.Sleep(10 * time.Millisecond)
	}

	rows, err := manager.List(tasks.Query{Types: []tasks.Type{"file_scan"}})
	if err != nil {
		t.Fatalf("list tasks: %v", err)
	}
	if len(rows) != 0 {
		t.Fatalf("file scan created %d persisted tasks, want none", len(rows))
	}
}

func TestContentScanRunsOutsideTaskKernel(t *testing.T) {
	lib, _, manager, db, videoID := newBackgroundLibrary(t)
	var mediaPath string
	if err := db.QueryRow(`SELECT path FROM videos WHERE id = ?`, videoID).Scan(&mediaPath); err != nil {
		t.Fatalf("read video path: %v", err)
	}
	if err := os.WriteFile(mediaPath, []byte("video!!"), 0o644); err != nil {
		t.Fatalf("write media fixture: %v", err)
	}
	discard := slog.New(slog.NewTextHandler(io.Discard, nil))
	fp := video.NewFingerprinter(video.NewSQLiteRepository(db), nil, discard, 1)
	t.Cleanup(fp.Close)
	lib.videos.SetFingerprinter(fp)
	lib.tasks = nil

	started, err := lib.ScanContentDuplicates()
	if err != nil {
		t.Fatalf("start content scan: %v", err)
	}
	if !started.Running || started.StartedAt == 0 {
		t.Fatalf("started = %+v, want a running pass", started)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		status := lib.ContentScanStatus()
		if !status.Running {
			if status.ExamineTotal != 1 || status.Examined != 1 ||
				status.Total != 1 || status.Done != 1 || status.Hashed != 1 || status.Failed != 0 {
				t.Fatalf("status = %+v, want a clean one-file pass", status)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("content scan did not finish")
		}
		time.Sleep(10 * time.Millisecond)
	}

	rows, err := manager.List(tasks.Query{Types: []tasks.Type{"content_scan"}})
	if err != nil {
		t.Fatalf("list tasks: %v", err)
	}
	if len(rows) != 0 {
		t.Fatalf("content scan created %d persisted tasks, want none", len(rows))
	}
}

func TestHighlightRunsOutsideTaskKernel(t *testing.T) {
	lib, _, manager, db, videoID := newBackgroundLibrary(t)
	var mediaPath string
	if err := db.QueryRow(`SELECT path FROM videos WHERE id = ?`, videoID).Scan(&mediaPath); err != nil {
		t.Fatalf("read video path: %v", err)
	}
	if err := os.WriteFile(mediaPath, []byte("video"), 0o644); err != nil {
		t.Fatalf("write media fixture: %v", err)
	}
	lib.videos.StartHighlights()
	t.Cleanup(lib.videos.CloseHighlights)
	lib.tasks = nil

	added, err := lib.AddVideoHighlight(videoID, 1000, 0)
	if err != nil {
		t.Fatalf("add highlight: %v", err)
	}
	deadline := time.Now().Add(3 * time.Second)
	settled := false
	for !settled {
		list, err := lib.ListVideoHighlights(videoID)
		if err != nil {
			t.Fatalf("list highlights: %v", err)
		}
		for i := range list {
			if list[i].ID != added.ID {
				continue
			}
			if list[i].Status == video.HighlightStatusFailed {
				settled = true
				break
			}
			if list[i].Status == video.HighlightStatusReady {
				t.Fatalf("highlight generated without a processor: %+v", list[i])
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("highlight did not finish: %+v", list)
		}
		time.Sleep(10 * time.Millisecond)
	}
	rows, err := manager.List(tasks.Query{Types: []tasks.Type{"highlight"}})
	if err != nil {
		t.Fatalf("list tasks: %v", err)
	}
	if len(rows) != 0 {
		t.Fatalf("highlight created %d persisted tasks, want none", len(rows))
	}
}
