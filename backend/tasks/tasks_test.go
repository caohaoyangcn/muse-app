package tasks

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"muse-app/backend/database"
)

func openTaskStore(t *testing.T) (*SQLiteStore, *sql.DB) {
	t.Helper()
	db, _, err := database.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return NewSQLiteStore(db), db
}

func testManager(t *testing.T, specs ...ExecutorSpec) (*Manager, *SQLiteStore) {
	t.Helper()
	store, _ := openTaskStore(t)
	manager := NewManager(store, slog.New(slog.NewTextHandler(io.Discard, nil)))
	for _, spec := range specs {
		if err := manager.Register(spec); err != nil {
			t.Fatalf("register: %v", err)
		}
	}
	manager.Start()
	t.Cleanup(manager.Close)
	return manager, store
}

func waitTask(t *testing.T, manager *Manager, id int64, want func(Task) bool) Task {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		task, err := manager.Get(id)
		if err != nil {
			t.Fatalf("get task: %v", err)
		}
		if want(task) {
			return task
		}
		time.Sleep(5 * time.Millisecond)
	}
	task, _ := manager.Get(id)
	t.Fatalf("task did not reach expected state: %+v", task)
	return Task{}
}

type progressExecutor struct{}

func (e *progressExecutor) Run(_ context.Context, _ Execution, reporter Reporter) Result {
	done, total := 1, 1
	_ = reporter.Progress(ProgressUpdate{Done: &done, Total: &total, Unit: "部", Step: "写入结果", Message: "完成"})
	return Result{Outcome: OutcomeSucceeded, Message: "完成"}
}

func TestManagerRunsTaskAndReportsProgress(t *testing.T) {
	manager, _ := testManager(t, ExecutorSpec{Type: TypeScrape, Name: "scrape-worker", Executor: &progressExecutor{}})

	task, created, err := manager.Enqueue(NewTask{Type: TypeScrape, VideoID: 7, SubjectTitle: "测试影片"})
	if err != nil || !created {
		t.Fatalf("enqueue: task=%+v created=%v err=%v", task, created, err)
	}
	finished := waitTask(t, manager, task.ID, func(task Task) bool {
		return task.State == StateFinished
	})
	if finished.Outcome != OutcomeSucceeded {
		t.Fatalf("outcome = %q, want succeeded", finished.Outcome)
	}
	if finished.Progress.Done != 1 || finished.Progress.Total != 1 || finished.Progress.Unit != "部" {
		t.Fatalf("progress = %+v, want 1/1 部", finished.Progress)
	}
	attempts, err := manager.Attempts(task.ID)
	if err != nil {
		t.Fatalf("attempts: %v", err)
	}
	if len(attempts) != 1 || attempts[0].State != AttemptSucceeded || attempts[0].Number != 1 {
		t.Fatalf("attempts = %+v, want one succeeded attempt", attempts)
	}
}

func TestManagerDeduplicatesActiveTask(t *testing.T) {
	block := make(chan struct{})
	exec := executorFunc(func(ctx context.Context, _ Execution, _ Reporter) Result {
		select {
		case <-ctx.Done():
		case <-block:
		}
		return Result{Outcome: OutcomeSucceeded}
	})
	manager, _ := testManager(t, ExecutorSpec{Type: TypeScrape, Executor: exec})
	t.Cleanup(func() { close(block) })

	req := NewTask{Type: TypeScrape, VideoID: 9, DedupeKey: "scrape:9"}
	first, created, err := manager.Enqueue(req)
	if err != nil || !created {
		t.Fatalf("first enqueue: %+v %v %v", first, created, err)
	}
	second, created, err := manager.Enqueue(req)
	if err != nil || created {
		t.Fatalf("second enqueue: created=%v err=%v", created, err)
	}
	if second.ID != first.ID {
		t.Fatalf("second id = %d, want %d", second.ID, first.ID)
	}
}

type failingExecutor struct {
	calls int
}

func (e *failingExecutor) Run(context.Context, Execution, Reporter) Result {
	e.calls++
	return Result{Outcome: OutcomeFailed, Error: "boom"}
}

func TestRetryCreatesNewTaskAndKeepsTerminalHistory(t *testing.T) {
	exec := &failingExecutor{}
	manager, _ := testManager(t, ExecutorSpec{Type: TypeScrape, Executor: exec})
	first, _, err := manager.Enqueue(NewTask{
		Type: TypeScrape, VideoID: 3, DedupeKey: "scrape:3",
		Payload: []byte(`{"force":true}`),
	})
	if err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	finished := waitTask(t, manager, first.ID, func(task Task) bool { return task.State == StateFinished })
	if finished.Outcome != OutcomeFailed {
		t.Fatalf("outcome = %q, want failed", finished.Outcome)
	}
	second, err := manager.Retry(first.ID)
	if err != nil {
		t.Fatalf("retry: %v", err)
	}
	if second.ID == first.ID || second.RetryOf != first.ID {
		t.Fatalf("retry task = %+v, want a new row pointing at %d", second, first.ID)
	}
	waitTask(t, manager, second.ID, func(task Task) bool { return task.State == StateFinished })
	if exec.calls != 2 {
		t.Fatalf("executor calls = %d, want 2", exec.calls)
	}
	original, err := manager.Get(first.ID)
	if err != nil {
		t.Fatalf("get original: %v", err)
	}
	if original.State != StateFinished || original.Outcome != OutcomeFailed {
		t.Fatalf("original changed after retry: %+v", original)
	}
}

func TestRetryBackoffGrowsExponentiallyAndCapsAtTwoMinutes(t *testing.T) {
	cases := []struct {
		attempt int
		want    time.Duration
	}{
		{0, time.Second},
		{1, time.Second},
		{2, 2 * time.Second},
		{3, 4 * time.Second},
		{7, 64 * time.Second},
		{8, 2 * time.Minute},
		{9, 2 * time.Minute},
		{50, 2 * time.Minute},
	}
	for _, tc := range cases {
		if got := retryBackoff(tc.attempt); got != tc.want {
			t.Errorf("retryBackoff(%d) = %v, want %v", tc.attempt, got, tc.want)
		}
	}
}

type interruptOnceExecutor struct {
	calls int
}

func (e *interruptOnceExecutor) Run(ctx context.Context, _ Execution, _ Reporter) Result {
	e.calls++
	if e.calls == 1 {
		<-ctx.Done()
		return Result{}
	}
	return Result{Outcome: OutcomeSucceeded, Message: "完成"}
}

func TestPauseAndResumeQueuesTaskAgain(t *testing.T) {
	exec := &interruptOnceExecutor{}
	manager, _ := testManager(t, ExecutorSpec{Type: TypeScrape, Executor: exec, Pausable: true})
	task, _, err := manager.Enqueue(NewTask{Type: TypeScrape, VideoID: 4})
	if err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	waitTask(t, manager, task.ID, func(task Task) bool { return task.State == StateRunning })
	if err := manager.Pause(task.ID); err != nil {
		t.Fatalf("pause: %v", err)
	}
	paused := waitTask(t, manager, task.ID, func(task Task) bool { return task.State == StatePaused })
	if paused.Outcome != "" {
		t.Fatalf("paused task outcome = %q, want empty", paused.Outcome)
	}
	if err := manager.Resume(task.ID); err != nil {
		t.Fatalf("resume: %v", err)
	}
	finished := waitTask(t, manager, task.ID, func(task Task) bool { return task.State == StateFinished })
	if finished.Outcome != OutcomeSucceeded {
		t.Fatalf("outcome after resume = %q, want succeeded", finished.Outcome)
	}
	if exec.calls != 2 {
		t.Fatalf("executor calls = %d, want 2", exec.calls)
	}
}

func TestCancelRunningTaskFinishesCancelled(t *testing.T) {
	exec := executorFunc(func(ctx context.Context, _ Execution, _ Reporter) Result {
		<-ctx.Done()
		return Result{}
	})
	manager, _ := testManager(t, ExecutorSpec{Type: TypeScrape, Executor: exec})
	task, _, err := manager.Enqueue(NewTask{Type: TypeScrape, VideoID: 8})
	if err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	waitTask(t, manager, task.ID, func(task Task) bool { return task.State == StateRunning })
	if err := manager.Cancel(task.ID); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	finished := waitTask(t, manager, task.ID, func(task Task) bool { return task.State == StateFinished })
	if finished.Outcome != OutcomeCancelled {
		t.Fatalf("outcome = %q, want cancelled", finished.Outcome)
	}
}

type executorFunc func(context.Context, Execution, Reporter) Result

func (f executorFunc) Run(ctx context.Context, execution Execution, reporter Reporter) Result {
	return f(ctx, execution, reporter)
}

type waitingOnceExecutor struct {
	calls int
}

func (e *waitingOnceExecutor) Run(context.Context, Execution, Reporter) Result {
	e.calls++
	if e.calls == 1 {
		return Result{Wait: true, ErrorCode: "waiting_extension", Message: "等待浏览器扩展"}
	}
	return Result{Outcome: OutcomeSucceeded, Message: "完成"}
}

func TestWaitingTaskReleasesWorkerThenWakeContinues(t *testing.T) {
	exec := &waitingOnceExecutor{}
	manager, _ := testManager(t, ExecutorSpec{Type: TypeJavDBSync, Executor: exec})
	request := NewTask{Type: TypeJavDBSync, VideoID: 11, DedupeKey: "javdb_sync:11"}
	task, created, err := manager.Enqueue(request)
	if err != nil || !created {
		t.Fatalf("enqueue: task=%+v created=%v err=%v", task, created, err)
	}
	waiting := waitTask(t, manager, task.ID, func(task Task) bool { return task.State == StateWaiting })
	if waiting.Outcome != "" {
		t.Fatalf("waiting outcome = %q, want empty", waiting.Outcome)
	}
	if waiting.ErrorCode != "waiting_extension" {
		t.Fatalf("waiting error code = %q", waiting.ErrorCode)
	}

	duplicate, created, err := manager.Enqueue(request)
	if err != nil || created || duplicate.ID != task.ID {
		t.Fatalf("dedupe while waiting = %+v created=%v err=%v", duplicate, created, err)
	}
	attempts, err := manager.Attempts(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(attempts) != 1 || attempts[0].State != AttemptWaiting {
		t.Fatalf("attempts after wait = %+v, want one waiting attempt", attempts)
	}
	if exec.calls != 1 {
		t.Fatalf("executor calls while waiting = %d, want 1", exec.calls)
	}

	manager.Wake(task.ID)
	finished := waitTask(t, manager, task.ID, func(task Task) bool { return task.State == StateFinished })
	if finished.Outcome != OutcomeSucceeded || exec.calls != 2 {
		t.Fatalf("after wake: outcome=%q calls=%d, want succeeded/2", finished.Outcome, exec.calls)
	}
}

func TestWaitingTaskCanBeCancelledOrPaused(t *testing.T) {
	t.Run("cancel", func(t *testing.T) {
		exec := &waitingOnceExecutor{}
		manager, _ := testManager(t, ExecutorSpec{Type: TypeJavDBSync, Executor: exec})
		task, _, err := manager.Enqueue(NewTask{Type: TypeJavDBSync, VideoID: 12})
		if err != nil {
			t.Fatal(err)
		}
		waitTask(t, manager, task.ID, func(task Task) bool { return task.State == StateWaiting })
		if err := manager.Cancel(task.ID); err != nil {
			t.Fatalf("cancel waiting: %v", err)
		}
		finished := waitTask(t, manager, task.ID, func(task Task) bool { return task.State == StateFinished })
		if finished.Outcome != OutcomeCancelled {
			t.Fatalf("outcome = %q, want cancelled", finished.Outcome)
		}
	})

	t.Run("pause and resume", func(t *testing.T) {
		exec := &waitingOnceExecutor{}
		manager, _ := testManager(t, ExecutorSpec{Type: TypeJavDBSync, Executor: exec, Pausable: true})
		task, _, err := manager.Enqueue(NewTask{Type: TypeJavDBSync, VideoID: 13})
		if err != nil {
			t.Fatal(err)
		}
		waitTask(t, manager, task.ID, func(task Task) bool { return task.State == StateWaiting })
		if err := manager.Pause(task.ID); err != nil {
			t.Fatalf("pause waiting: %v", err)
		}
		waitTask(t, manager, task.ID, func(task Task) bool { return task.State == StatePaused })
		if err := manager.Resume(task.ID); err != nil {
			t.Fatalf("resume waiting: %v", err)
		}
		finished := waitTask(t, manager, task.ID, func(task Task) bool { return task.State == StateFinished })
		if finished.Outcome != OutcomeSucceeded {
			t.Fatalf("outcome after resume = %q, want succeeded", finished.Outcome)
		}
	})
}

func TestStateTransitionTableRejectsTerminalReopen(t *testing.T) {
	if validTransition(StateFinished, StateQueued, "") {
		t.Fatal("finished task must not reopen")
	}
	if validTransition(StateFinished, StateRunning, "") {
		t.Fatal("finished task must not run again")
	}
	if !validTransition(StateRunning, StateQueued, "") {
		t.Fatal("running task must be able to return to queued for a retry")
	}
	if !validTransition(StateRunning, StateWaiting, "") || !validTransition(StateWaiting, StateQueued, "") {
		t.Fatal("waiting tasks must be parked and woken explicitly")
	}
	if validTransition(StateWaiting, StateFinished, OutcomeFailed) {
		t.Fatal("a waiting task must not finish as a failure without a wake")
	}
}

func TestMigrationCreatesTaskTables(t *testing.T) {
	_, db := openTaskStore(t)
	for _, table := range []string{"tasks", "task_attempts", "task_work_items"} {
		var n int
		if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?`, table).Scan(&n); err != nil || n != 1 {
			t.Fatalf("table %s count = %d, err = %v", table, n, err)
		}
	}
}

type recordingBlockingExecutor struct {
	mu      sync.Mutex
	started []int64
	release chan struct{}
}

func (e *recordingBlockingExecutor) Run(ctx context.Context, execution Execution, _ Reporter) Result {
	e.mu.Lock()
	e.started = append(e.started, execution.Task.ID)
	e.mu.Unlock()
	select {
	case <-e.release:
		return Result{Outcome: OutcomeSucceeded}
	case <-ctx.Done():
		return Result{}
	}
}

func (e *recordingBlockingExecutor) startedIDs() []int64 {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]int64(nil), e.started...)
}

func waitStartedCount(t *testing.T, exec *recordingBlockingExecutor, want int) []int64 {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if ids := exec.startedIDs(); len(ids) >= want {
			return ids
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("started tasks = %v, want at least %d", exec.startedIDs(), want)
	return nil
}

func driveKey(task Task) string {
	var payload struct {
		SourceDrive string `json:"sourceDrive"`
	}
	_ = json.Unmarshal(task.Payload, &payload)
	return payload.SourceDrive
}

func TestManagerPrefersDifferentResourcesWhenConcurrencyAllows(t *testing.T) {
	store, _ := openTaskStore(t)
	manager := NewManager(store, slog.New(slog.NewTextHandler(io.Discard, nil)))
	exec := &recordingBlockingExecutor{release: make(chan struct{})}
	if err := manager.Register(ExecutorSpec{
		Type:        TypeSubtitle,
		Executor:    exec,
		Concurrency: 2,
		ResourceKey: driveKey,
	}); err != nil {
		t.Fatalf("register: %v", err)
	}
	t.Cleanup(manager.Close)

	newTask := func(title, drive string) Task {
		payload, _ := json.Marshal(map[string]any{"sourceDrive": drive})
		task, _, err := manager.Enqueue(NewTask{Type: TypeSubtitle, Title: title, Payload: payload})
		if err != nil {
			t.Fatalf("enqueue %s: %v", title, err)
		}
		return task
	}
	a1 := newTask("A1", "A:")
	a2 := newTask("A2", "A:")
	b1 := newTask("B1", "B:")

	manager.Start()
	started := waitStartedCount(t, exec, 2)
	if !containsID(started[:2], a1.ID) || !containsID(started[:2], b1.ID) {
		t.Fatalf("first started tasks = %v, want %d (A1) and %d (B1) on different drives", started[:2], a1.ID, b1.ID)
	}
	queued, err := manager.Get(a2.ID)
	if err != nil {
		t.Fatal(err)
	}
	if queued.State != StateQueued {
		t.Fatalf("same-drive task state = %s, want queued while another drive runs", queued.State)
	}
	close(exec.release)
	for _, id := range []int64{a1.ID, a2.ID, b1.ID} {
		waitTask(t, manager, id, func(task Task) bool { return task.State == StateFinished })
	}
}

func TestManagerFallsBackToSameResourceWhenNoAlternativeQueued(t *testing.T) {
	store, _ := openTaskStore(t)
	manager := NewManager(store, slog.New(slog.NewTextHandler(io.Discard, nil)))
	exec := &recordingBlockingExecutor{release: make(chan struct{})}
	if err := manager.Register(ExecutorSpec{
		Type:        TypeSubtitle,
		Executor:    exec,
		Concurrency: 2,
		ResourceKey: driveKey,
	}); err != nil {
		t.Fatalf("register: %v", err)
	}
	t.Cleanup(manager.Close)

	payload, _ := json.Marshal(map[string]any{"sourceDrive": "A:"})
	first, _, err := manager.Enqueue(NewTask{Type: TypeSubtitle, Title: "A1", Payload: payload})
	if err != nil {
		t.Fatal(err)
	}
	second, _, err := manager.Enqueue(NewTask{Type: TypeSubtitle, Title: "A2", Payload: payload})
	if err != nil {
		t.Fatal(err)
	}

	manager.Start()
	started := waitStartedCount(t, exec, 2)
	if !containsID(started, first.ID) || !containsID(started, second.ID) {
		t.Fatalf("started tasks = %v, want both same-drive tasks to fill free slots", started)
	}
	close(exec.release)
	for _, id := range []int64{first.ID, second.ID} {
		waitTask(t, manager, id, func(task Task) bool { return task.State == StateFinished })
	}
}

func TestManagerSetConcurrencyStartsQueuedWorkImmediately(t *testing.T) {
	exec := &recordingBlockingExecutor{release: make(chan struct{})}
	manager, _ := testManager(t, ExecutorSpec{
		Type:        TypeScrape,
		Executor:    exec,
		Concurrency: 1,
	})
	t.Cleanup(func() { close(exec.release) })

	first, _, err := manager.Enqueue(NewTask{Type: TypeScrape, Title: "first"})
	if err != nil {
		t.Fatal(err)
	}
	waitStartedCount(t, exec, 1)
	second, _, err := manager.Enqueue(NewTask{Type: TypeScrape, Title: "second"})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	if queued, _ := manager.Get(second.ID); queued.State != StateQueued {
		t.Fatalf("second task state = %s, want queued at concurrency 1", queued.State)
	}

	if err := manager.SetConcurrency(TypeScrape, 2); err != nil {
		t.Fatalf("SetConcurrency: %v", err)
	}
	started := waitStartedCount(t, exec, 2)
	if !containsID(started, first.ID) || !containsID(started, second.ID) {
		t.Fatalf("started tasks after raising concurrency = %v, want both", started)
	}
}

func containsID(ids []int64, want int64) bool {
	for _, id := range ids {
		if id == want {
			return true
		}
	}
	return false
}
