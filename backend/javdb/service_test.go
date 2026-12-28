package javdb

import (
	"context"
	"database/sql"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"muse-app/backend/database"
	"muse-app/backend/settings"
	"muse-app/backend/video"
)

func newJavDBServiceTest(t *testing.T) (*Service, *SQLiteRepository, int64) {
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
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	videoRepo := video.NewSQLiteRepository(db)
	v := &video.Video{
		Path: filepath.Join(t.TempDir(), "ABP-576.mp4"), FileName: "ABP-576.mp4",
		Title: "测试影片", Status: video.StatusAvailable,
	}
	if err := videoRepo.Create(v); err != nil {
		t.Fatal(err)
	}
	repo := NewSQLiteRepository(db)
	return NewService(repo, settings.New(db), nil, log), repo, v.ID
}

func validCandidate(index int) Candidate {
	return Candidate{
		Author: "user", Content: "剧情完整，演员的表演自然，画面和节奏都不错。",
		UsefulCount: 100 - index, PostedAt: "2025-09-12",
	}
}

func TestServiceWaitsForExtensionThenSavesFiveComments(t *testing.T) {
	svc, _, videoID := newJavDBServiceTest(t)
	if err := svc.EnsureTask(videoID, "ABP-576", 42); err != nil {
		t.Fatal(err)
	}
	first := svc.RunTask(context.Background(), videoID, 42, "ABP-576")
	if !first.Wait || first.ErrorCode != ErrorWaitingExtension {
		t.Fatalf("first run = %#v, want waiting for extension", first)
	}

	var woken int64
	svc.SetTaskWake(func(taskID int64) { woken = taskID })
	candidates := make([]Candidate, 7)
	for i := range candidates {
		candidates[i] = validCandidate(i)
		candidates[i].Content = "剧情完整，演员的表演自然，画面和节奏都不错。" + string(rune('A'+i))
	}
	if err := svc.Submit(Submission{
		VideoID: videoID, Code: "ABP-576", Result: ResultOK,
		Rating: 4.43, RatingCount: 2302, CandidateCount: 7, Candidates: candidates,
	}); err != nil {
		t.Fatal(err)
	}
	if woken != 42 {
		t.Fatalf("woken task = %d, want 42", woken)
	}
	second := svc.RunTask(context.Background(), videoID, 42, "ABP-576")
	if second.Outcome != RunSucceeded {
		t.Fatalf("second run = %#v, want succeeded", second)
	}
	snapshot, err := svc.Snapshot(videoID)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot == nil || snapshot.Rating != 4.43 || snapshot.RatingCount != 2302 {
		t.Fatalf("snapshot = %#v, want rating 4.43 / 2302", snapshot)
	}
	if snapshot.SyncStatus != JobSucceeded || snapshot.Waiting || snapshot.CommentsStatus != CommentsReady {
		t.Fatalf("snapshot state = %#v", snapshot)
	}
	if len(snapshot.Comments) != maxComments || snapshot.CandidatesChecked != 7 {
		t.Fatalf("comments=%d checked=%d, want 5/7", len(snapshot.Comments), snapshot.CandidatesChecked)
	}
}

func TestServicePreservesPreviousRatingWhenRefreshHasNone(t *testing.T) {
	svc, _, videoID := newJavDBServiceTest(t)
	if err := svc.EnsureTask(videoID, "ABP-576", 10); err != nil {
		t.Fatal(err)
	}
	_ = svc.RunTask(context.Background(), videoID, 10, "ABP-576")
	if err := svc.Submit(Submission{VideoID: videoID, Code: "ABP-576", Result: ResultOK, Rating: 4.2, RatingCount: 10}); err != nil {
		t.Fatal(err)
	}
	if result := svc.RunTask(context.Background(), videoID, 10, "ABP-576"); result.Outcome != RunSucceeded {
		t.Fatalf("first result = %#v", result)
	}

	if err := svc.EnsureTask(videoID, "ABP-576", 11); err != nil {
		t.Fatal(err)
	}
	_ = svc.RunTask(context.Background(), videoID, 11, "ABP-576")
	if err := svc.Submit(Submission{VideoID: videoID, Code: "ABP-576", Result: ResultOK}); err != nil {
		t.Fatal(err)
	}
	if result := svc.RunTask(context.Background(), videoID, 11, "ABP-576"); result.Outcome != RunSucceeded {
		t.Fatalf("refresh result = %#v", result)
	}
	snapshot, err := svc.Snapshot(videoID)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot == nil || snapshot.Rating != 4.2 || snapshot.RatingCount != 10 {
		t.Fatalf("snapshot after refresh = %#v, want previous rating preserved", snapshot)
	}
}

func TestServiceSurfacesLoginAndBlockedStates(t *testing.T) {
	t.Run("login required waits", func(t *testing.T) {
		svc, _, videoID := newJavDBServiceTest(t)
		if err := svc.EnsureTask(videoID, "ABP-576", 21); err != nil {
			t.Fatal(err)
		}
		_ = svc.RunTask(context.Background(), videoID, 21, "ABP-576")
		if err := svc.Submit(Submission{VideoID: videoID, Code: "ABP-576", Result: ResultAuthRequired}); err != nil {
			t.Fatal(err)
		}
		result := svc.RunTask(context.Background(), videoID, 21, "ABP-576")
		if !result.Wait || result.ErrorCode != ErrorLoginRequired {
			t.Fatalf("login result = %#v, want waiting/login required", result)
		}
		job, err := svc.PendingJobs(10)
		if err != nil || len(job) != 1 || job[0].Status != JobLoginRequired {
			t.Fatalf("pending jobs = %#v, err = %v; want login_required job retained", job, err)
		}
		snapshot, err := svc.Snapshot(videoID)
		if err != nil || snapshot == nil || snapshot.SyncStatus != JobLoginRequired || !snapshot.Waiting {
			t.Fatalf("snapshot = %#v, err = %v", snapshot, err)
		}
	})

	t.Run("blocked fails and retries", func(t *testing.T) {
		svc, _, videoID := newJavDBServiceTest(t)
		if err := svc.EnsureTask(videoID, "ABP-576", 22); err != nil {
			t.Fatal(err)
		}
		_ = svc.RunTask(context.Background(), videoID, 22, "ABP-576")
		if err := svc.Submit(Submission{VideoID: videoID, Code: "ABP-576", Result: ResultBlocked, Message: "被验证拦截"}); err != nil {
			t.Fatal(err)
		}
		result := svc.RunTask(context.Background(), videoID, 22, "ABP-576")
		if result.Outcome != RunFailed || result.ErrorCode != ErrorBlocked || !result.Retryable {
			t.Fatalf("blocked result = %#v, want retryable failure", result)
		}
		snapshot, err := svc.Snapshot(videoID)
		if err != nil || snapshot == nil || snapshot.SyncStatus != JobFailed || snapshot.ErrorCode != ErrorBlocked {
			t.Fatalf("snapshot = %#v, err = %v", snapshot, err)
		}
		// Retrying the same task resets the failed job and waits for a fresh submission.
		if retry := svc.RunTask(context.Background(), videoID, 22, "ABP-576"); !retry.Wait {
			t.Fatalf("retry result = %#v, want waiting for a new submission", retry)
		}
		jobs, err := svc.PendingJobs(10)
		if err != nil || len(jobs) != 1 || jobs[0].Status != JobWaiting {
			t.Fatalf("pending jobs after blocked retry = %#v, err = %v; want waiting job", jobs, err)
		}
	})
}

func TestRepeatedLoginRequiredResultDoesNotWakeTask(t *testing.T) {
	svc, _, videoID := newJavDBServiceTest(t)
	if err := svc.EnsureTask(videoID, "ABP-576", 23); err != nil {
		t.Fatal(err)
	}
	wakes := 0
	svc.SetTaskWake(func(int64) { wakes++ })
	if err := svc.Submit(Submission{VideoID: videoID, Code: "ABP-576", Result: ResultAuthRequired}); err != nil {
		t.Fatal(err)
	}
	if wakes != 1 {
		t.Fatalf("wakes after first result = %d, want 1", wakes)
	}
	if result := svc.RunTask(context.Background(), videoID, 23, "ABP-576"); !result.Wait || result.ErrorCode != ErrorLoginRequired {
		t.Fatalf("login result = %#v, want waiting/login required", result)
	}

	wakes = 0
	if err := svc.Submit(Submission{VideoID: videoID, Code: "ABP-576", Result: ResultAuthRequired}); err != nil {
		t.Fatal(err)
	}
	if wakes != 0 {
		t.Fatalf("wakes after repeated login result = %d, want 0", wakes)
	}
	jobs, err := svc.PendingJobs(10)
	if err != nil || len(jobs) != 1 || jobs[0].Status != JobLoginRequired {
		t.Fatalf("pending jobs = %#v, err = %v; want login_required job retained", jobs, err)
	}
}

func TestExtensionStatusTracksPairingAcrossRestartAndRotation(t *testing.T) {
	svc, _, _ := newJavDBServiceTest(t)
	base := time.Now()
	svc.now = func() time.Time { return base }

	if status := svc.ExtensionStatus(); status.Paired || status.Connected {
		t.Fatalf("fresh status = %+v, want unpaired", status)
	}
	svc.Heartbeat(true, "1.4.0")
	status := svc.ExtensionStatus()
	if !status.Paired || !status.Connected || !status.LoggedIn || status.Version != "1.4.0" {
		t.Fatalf("live status = %+v", status)
	}

	restarted := NewService(svc.repo, svc.store, nil, svc.log)
	restarted.now = func() time.Time { return base.Add(extensionPresenceWindow + time.Second) }
	status = restarted.ExtensionStatus()
	if !status.Paired || status.Connected || status.LoggedIn {
		t.Fatalf("restarted offline status = %+v, want paired but offline", status)
	}
	if status.LastSeenAt != base.UnixMilli() || status.Version != "1.4.0" {
		t.Fatalf("persisted presence = %+v", status)
	}

	if _, err := restarted.RotatePairingToken(); err != nil {
		t.Fatal(err)
	}
	status = restarted.ExtensionStatus()
	if status.Paired || status.Connected || status.LastSeenAt != 0 || status.Version != "" {
		t.Fatalf("status after rotation = %+v, want unpaired", status)
	}
}
