package api

import (
	"io"
	"log/slog"
	"testing"

	"muse-app/backend/javdb"
	"muse-app/backend/settings"
	"muse-app/backend/taskexec"
	"muse-app/backend/tasks"
)

func TestJavDBSyncWaitsForExtensionThenPersistsSnapshot(t *testing.T) {
	lib, _, manager, db, videoID := newBackgroundLibrary(t)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := javdb.NewService(javdb.NewSQLiteRepository(db), settings.New(db), nil, log)
	svc.SetTaskWake(manager.Wake)
	lib.SetJavDBService(svc)
	if err := taskexec.RegisterJavDB(manager, svc); err != nil {
		t.Fatalf("register JavDB executor: %v", err)
	}
	manager.Start()

	task, created, err := lib.QueueJavDBSync(videoID, tasks.TriggerManual)
	if err != nil || !created {
		t.Fatalf("queue JavDB sync = task:%+v created:%v err:%v", task, created, err)
	}
	waitForTaskItem(t, lib, func(current tasks.Task) bool {
		return current.ID == task.ID && current.State == tasks.StateWaiting
	})

	jobs, err := svc.PendingJobs(10)
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 1 || jobs[0].VideoID != videoID || jobs[0].Code != "IPX-633" {
		t.Fatalf("pending jobs = %+v, want one IPX-633 job", jobs)
	}

	if err := svc.Submit(javdb.Submission{
		VideoID: videoID, Code: "IPX-633", Result: javdb.ResultOK,
		Rating: 4.43, RatingCount: 2302, CandidateCount: 2,
		Candidates: []javdb.Candidate{
			{Author: "akari", Content: "表演自然，节奏舒服，画面也有质感。", UsefulCount: 128},
			{Author: "owl", Content: "剧情完整，角色塑造有说服力。", UsefulCount: 86},
		},
	}); err != nil {
		t.Fatalf("submit extension result: %v", err)
	}
	waitForTaskItem(t, lib, func(current tasks.Task) bool {
		return current.ID == task.ID && current.State == tasks.StateFinished && current.Outcome == tasks.OutcomeSucceeded
	})

	snapshot, err := svc.Snapshot(videoID)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot == nil || snapshot.Rating != 4.43 || snapshot.RatingCount != 2302 {
		t.Fatalf("snapshot = %+v, want 4.43 / 2302", snapshot)
	}
	if snapshot.CommentsStatus != javdb.CommentsReady || len(snapshot.Comments) != 2 {
		t.Fatalf("snapshot comments = %+v, want two ready comments", snapshot)
	}
}

func newVisitTestLibrary(t *testing.T) (*Library, *javdb.Service, *tasks.Manager, int64) {
	t.Helper()
	lib, _, manager, db, videoID := newBackgroundLibrary(t)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := javdb.NewService(javdb.NewSQLiteRepository(db), settings.New(db), nil, log)
	svc.SetTaskWake(manager.Wake)
	lib.SetJavDBService(svc)
	if err := taskexec.RegisterJavDB(manager, svc); err != nil {
		t.Fatalf("register JavDB executor: %v", err)
	}
	manager.Start()
	return lib, svc, manager, videoID
}

func TestRecordJavDBVisitOverwritesSucceededFavoriteOnRepeatVisit(t *testing.T) {
	lib, svc, _, videoID := newVisitTestLibrary(t)
	visit := javdb.Visit{
		Code: "IPX-633", Result: javdb.ResultOK, Rating: 4.43, RatingCount: 2302,
		CandidateCount: 1,
		Candidates: []javdb.Candidate{
			{Author: "akari", Content: "表演自然，节奏舒服，画面也有质感。", UsefulCount: 128},
		},
	}
	updated, err := lib.RecordJavDBVisit(visit)
	if err != nil || updated != 1 {
		t.Fatalf("first visit = %d, err = %v; want 1", updated, err)
	}
	first := waitForTaskItem(t, lib, func(current tasks.Task) bool {
		return current.Type == tasks.TypeJavDBSync && current.State == tasks.StateFinished &&
			current.Outcome == tasks.OutcomeSucceeded
	})
	snapshot, err := svc.Snapshot(videoID)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot == nil || snapshot.Rating != 4.43 || len(snapshot.Comments) != 1 {
		t.Fatalf("snapshot = %+v, want rating 4.43 with one comment", snapshot)
	}

	// Re-opening the same page must overwrite the existing snapshot: ratings
	// and comments can change between visits.
	visit.Rating = 4.9
	visit.RatingCount = 2500
	visit.Candidates = []javdb.Candidate{
		{Author: "owl", Content: "剧情完整，角色塑造有说服力。", UsefulCount: 86},
	}
	updated, err = lib.RecordJavDBVisit(visit)
	if err != nil || updated != 1 {
		t.Fatalf("repeat visit = %d, err = %v; want 1", updated, err)
	}
	waitForTaskItem(t, lib, func(current tasks.Task) bool {
		return current.ID > first.Task.ID && current.Type == tasks.TypeJavDBSync &&
			current.State == tasks.StateFinished && current.Outcome == tasks.OutcomeSucceeded
	})
	snapshot, err = svc.Snapshot(videoID)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot == nil || snapshot.Rating != 4.9 || snapshot.RatingCount != 2500 {
		t.Fatalf("snapshot after repeat visit = %+v, want rating 4.9 / 2500", snapshot)
	}
	if len(snapshot.Comments) != 1 || snapshot.Comments[0].Author != "owl" {
		t.Fatalf("comments after repeat visit = %+v, want the latest visit's comment", snapshot.Comments)
	}
}

func TestRecordJavDBVisitFailedVisitKeepsSucceededSnapshot(t *testing.T) {
	lib, svc, _, videoID := newVisitTestLibrary(t)
	if _, err := lib.RecordJavDBVisit(javdb.Visit{
		Code: "IPX-633", Result: javdb.ResultOK, Rating: 4.43, RatingCount: 2302,
	}); err != nil {
		t.Fatal(err)
	}
	waitForTaskItem(t, lib, func(current tasks.Task) bool {
		return current.Type == tasks.TypeJavDBSync && current.State == tasks.StateFinished &&
			current.Outcome == tasks.OutcomeSucceeded
	})

	updated, err := lib.RecordJavDBVisit(javdb.Visit{
		Code: "IPX-633", Result: javdb.ResultBlocked, Message: "JavDB 触发了验证",
	})
	if err != nil || updated != 0 {
		t.Fatalf("blocked visit = %d, err = %v; want 0", updated, err)
	}
	snapshot, err := svc.Snapshot(videoID)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot == nil || snapshot.SyncStatus != javdb.JobSucceeded || snapshot.Rating != 4.43 {
		t.Fatalf("snapshot after blocked visit = %+v, want previous successful snapshot", snapshot)
	}
}

func TestRecordJavDBVisitRefreshesExplicitlyQueuedFavorite(t *testing.T) {
	lib, svc, _, videoID := newVisitTestLibrary(t)
	first := javdb.Visit{Code: "IPX-633", Result: javdb.ResultOK, Rating: 4.43, RatingCount: 2302}
	if _, err := lib.RecordJavDBVisit(first); err != nil {
		t.Fatal(err)
	}
	waitForTaskItem(t, lib, func(current tasks.Task) bool {
		return current.Type == tasks.TypeJavDBSync && current.State == tasks.StateFinished
	})

	// The detail panel's refresh button queues a waiting task; the next real
	// visit is what supplies fresh data.
	task, created, err := lib.QueueJavDBSync(videoID, tasks.TriggerManual)
	if err != nil || !created {
		t.Fatalf("queue refresh = task:%+v created:%v err:%v", task, created, err)
	}
	waitForTaskItem(t, lib, func(current tasks.Task) bool {
		return current.ID == task.ID && current.State == tasks.StateWaiting
	})
	first.Rating = 4.9
	updated, err := lib.RecordJavDBVisit(first)
	if err != nil || updated != 1 {
		t.Fatalf("refresh visit = %d, err = %v; want 1", updated, err)
	}
	waitForTaskItem(t, lib, func(current tasks.Task) bool {
		return current.ID == task.ID && current.State == tasks.StateFinished &&
			current.Outcome == tasks.OutcomeSucceeded
	})
	snapshot, err := svc.Snapshot(videoID)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot == nil || snapshot.Rating != 4.9 {
		t.Fatalf("snapshot = %+v, want refreshed rating 4.9", snapshot)
	}
}

func TestRecordJavDBVisitHonorsVisitSyncSwitch(t *testing.T) {
	lib, svc, _, videoID := newVisitTestLibrary(t)
	if err := svc.SetSettings(settings.JavDBSyncSettings{
		RatingsEnabled: true, CommentsEnabled: true, BackgroundSync: false,
		RuleFilterEnabled: true, LLMReviewEnabled: false,
	}); err != nil {
		t.Fatal(err)
	}
	updated, err := lib.RecordJavDBVisit(javdb.Visit{
		Code: "IPX-633", Result: javdb.ResultOK, Rating: 4.43, RatingCount: 100,
	})
	if err != nil || updated != 0 {
		t.Fatalf("visit with auto-sync off = %d, err = %v; want 0", updated, err)
	}
	snapshot, err := svc.Snapshot(videoID)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot != nil {
		t.Fatalf("snapshot = %+v, want none while visit sync is off", snapshot)
	}
}
