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
