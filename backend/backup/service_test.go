package backup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"muse-app/backend/tasks"
)

const testResticVersion = "restic 0.20.0 compiled with go1.26.10 on windows/amd64\n"

func resticHandler(extra func(call cmdCall) (cmdResult, bool)) func(cmdCall) cmdResult {
	return func(call cmdCall) cmdResult {
		if len(call.Args) == 1 && call.Args[0] == "version" {
			return cmdResult{ExitCode: 0, Stdout: testResticVersion}
		}
		if extra != nil {
			if res, ok := extra(call); ok {
				return res
			}
		}
		return cmdResult{ExitCode: 0}
	}
}

func configureTestTarget(t *testing.T, svc *Service) *State {
	t.Helper()
	state, err := svc.SaveTarget(TargetInput{
		Name:            "Cloudflare R2",
		AccountID:       "acct123",
		Bucket:          "muse-backup",
		Prefix:          "muse-backup",
		AccessKeyID:     "AKIA-TEST",
		SecretAccessKey: "SECRET-TEST",
	})
	if err != nil {
		t.Fatalf("SaveTarget: %v", err)
	}
	return state
}

func TestRunTaskSuccessRecordsRunAndRunsRetention(t *testing.T) {
	svc, db, dataDir := newTestService(t)
	seedLibrary(t, dataDir, db)
	fixed := time.Date(2026, 12, 30, 3, 0, 0, 0, time.UTC)
	svc.now = func() time.Time { return fixed }

	var mu sync.Mutex
	var backupArgs []string
	var backupDir string
	runner := &fakeRunner{}
	runner.handler = resticHandler(func(call cmdCall) (cmdResult, bool) {
		switch resticCommand(call.Args) {
		case "cat":
			return cmdResult{ExitCode: 0, Stdout: "{}"}, true
		case "backup":
			mu.Lock()
			backupArgs = append([]string{}, call.Args...)
			backupDir = call.Dir
			mu.Unlock()
			// The staged snapshot must exist when restic runs.
			if _, err := os.Stat(filepath.Join(call.Dir, "app.db")); err != nil {
				t.Errorf("staging app.db missing at backup time: %v", err)
			}
			if _, err := os.Stat(filepath.Join(call.Dir, "manifest.json")); err != nil {
				t.Errorf("staging manifest.json missing: %v", err)
			}
			if envValue(call.Env, "AWS_SECRET_ACCESS_KEY") != "SECRET-TEST" {
				t.Errorf("backup env missing secret")
			}
			if call.OnLine != nil {
				call.OnLine(`{"message_type":"status","percent_done":0.5,"total_files":8,"files_done":4,"total_bytes":200,"bytes_done":100}`)
				call.OnLine(`{"message_type":"summary","snapshot_id":"abcdef1234567890","data_added":4200000,"total_files_processed":8,"total_bytes_processed":256000}`)
			}
			return cmdResult{ExitCode: 0}, true
		case "forget":
			return cmdResult{ExitCode: 0}, true
		}
		return cmdResult{}, false
	})
	svc.runner = runner
	configureTestTarget(t, svc)

	var progressMu sync.Mutex
	var progress []string
	result := svc.RunTask(context.Background(), "schedule", func(done, total int, unit, step, message string) {
		progressMu.Lock()
		progress = append(progress, step+"|"+message)
		progressMu.Unlock()
	})
	if result.Outcome != "succeeded" {
		t.Fatalf("RunTask outcome = %+v", result)
	}

	mu.Lock()
	args := backupArgs
	dir := backupDir
	mu.Unlock()
	joined := strings.Join(args, " ")
	for _, want := range []string{"backup", ".", "--tag muse", "--tag trigger:schedule", "--host ", "--json"} {
		if !strings.Contains(joined, want) {
			t.Errorf("backup args missing %q: %s", want, joined)
		}
	}
	if strings.Contains(joined, "SECRET-TEST") || strings.Contains(joined, "AKIA-TEST") {
		t.Errorf("credentials leaked into args: %s", joined)
	}
	if dir != svc.stagingDir {
		t.Errorf("backup cwd = %q, want staging dir %q", dir, svc.stagingDir)
	}
	if _, err := os.Stat(svc.stagingDir); !os.IsNotExist(err) {
		t.Errorf("staging directory not cleaned after backup: %v", err)
	}

	runs, err := svc.listRuns(10)
	if err != nil {
		t.Fatalf("listRuns: %v", err)
	}
	if len(runs) != 1 {
		t.Fatalf("runs = %+v", runs)
	}
	run := runs[0]
	if run.Status != RunSucceeded || run.SnapshotID != "abcdef1234567890" || run.Trigger != "schedule" || run.FileCount != 8 || run.AddedBytes != 4200000 {
		t.Errorf("run = %+v", run)
	}
	if run.FinishedAt == 0 || run.StartedAt != fixed.UnixMilli() {
		t.Errorf("run timestamps = %+v", run)
	}

	state, err := svc.State()
	if err != nil {
		t.Fatalf("State: %v", err)
	}
	if state.LastSuccessAt != fixed.UnixMilli() {
		t.Errorf("LastSuccessAt = %d, want %d", state.LastSuccessAt, fixed.UnixMilli())
	}
	wantNext := fixed.Add(DefaultIntervalHours * time.Hour).UnixMilli()
	if state.NextRunAt != wantNext {
		t.Errorf("NextRunAt = %d, want %d", state.NextRunAt, wantNext)
	}
	if state.LastTestError != "" || state.LastTestAt != fixed.UnixMilli() {
		t.Errorf("last test fields = %d %q", state.LastTestAt, state.LastTestError)
	}

	// Retention ran with keep-last 7 and prune.
	var forgetArgs []string
	for _, call := range runner.Calls() {
		if resticCommand(call.Args) == "forget" {
			forgetArgs = call.Args
		}
	}
	if len(forgetArgs) == 0 {
		t.Fatal("forget was not called")
	}
	joinedForget := strings.Join(forgetArgs, " ")
	for _, want := range []string{"forget", "--keep-last 7", "--prune"} {
		if !strings.Contains(joinedForget, want) {
			t.Errorf("forget args missing %q: %s", want, joinedForget)
		}
	}

	progressMu.Lock()
	hasUpload := false
	for _, p := range progress {
		if strings.HasPrefix(p, "增量上传|") {
			hasUpload = true
		}
	}
	progressMu.Unlock()
	if !hasUpload {
		t.Errorf("progress did not report upload step: %v", progress)
	}
}

func TestRunTaskFailureClassificationAndAnchor(t *testing.T) {
	cases := []struct {
		name        string
		stderr      string
		wantCode    string
		retryable   bool
		wantMessage string
	}{
		{"auth", "Fatal: unable to open repository: AccessDenied (HTTP 403)", "auth", false, "403 AccessDenied"},
		{"network", "dial tcp 1.2.3.4:443: i/o timeout", "network", true, "无法连接 Cloudflare R2"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc, _, _ := newTestService(t)
			fixed := time.Date(2026, 12, 31, 3, 0, 0, 0, time.UTC)
			svc.now = func() time.Time { return fixed }
			runner := &fakeRunner{}
			runner.handler = resticHandler(func(call cmdCall) (cmdResult, bool) {
				switch resticCommand(call.Args) {
				case "cat":
					return cmdResult{ExitCode: 0}, true
				case "backup":
					return cmdResult{ExitCode: 1, Stderr: tc.stderr}, true
				}
				return cmdResult{}, false
			})
			svc.runner = runner
			configureTestTarget(t, svc)

			result := svc.RunTask(context.Background(), "manual", nil)
			if result.Outcome != "failed" || result.ErrorCode != tc.wantCode || result.Retryable != tc.retryable {
				t.Fatalf("result = %+v", result)
			}
			if !strings.Contains(result.Error, tc.wantMessage) {
				t.Errorf("error = %q, want %q", result.Error, tc.wantMessage)
			}
			if _, err := os.Stat(svc.stagingDir); !os.IsNotExist(err) {
				t.Errorf("staging not cleaned after failure: %v", err)
			}
			runs, _ := svc.listRuns(10)
			if len(runs) != 1 || runs[0].Status != RunFailed || runs[0].ErrorCode != tc.wantCode || runs[0].Error == "" {
				t.Errorf("runs = %+v", runs)
			}
			cfg, _ := svc.loadConfig()
			if cfg.LastSuccessAt != 0 {
				t.Errorf("LastSuccessAt = %d on failure", cfg.LastSuccessAt)
			}
			if cfg.ScheduleAnchorAt != fixed.UnixMilli() {
				t.Errorf("anchor = %d, want failure time %d", cfg.ScheduleAnchorAt, fixed.UnixMilli())
			}
			state, _ := svc.State()
			wantNext := fixed.Add(DefaultIntervalHours * time.Hour).UnixMilli()
			if state.NextRunAt != wantNext {
				t.Errorf("NextRunAt = %d, want %d (wait next interval after failure)", state.NextRunAt, wantNext)
			}
		})
	}
}

func TestRunTaskRetriesOnceAfterLock(t *testing.T) {
	svc, db, dataDir := newTestService(t)
	seedLibrary(t, dataDir, db)
	runner := &fakeRunner{}
	var backupCalls int
	runner.handler = resticHandler(func(call cmdCall) (cmdResult, bool) {
		switch resticCommand(call.Args) {
		case "cat":
			return cmdResult{ExitCode: 0}, true
		case "backup":
			backupCalls++
			if backupCalls == 1 {
				return cmdResult{ExitCode: 1, Stderr: "Fatal: repository is already locked exclusively by PID 42"}, true
			}
			if call.OnLine != nil {
				call.OnLine(`{"message_type":"summary","snapshot_id":"1111222233334444","data_added":100,"total_files_processed":8,"total_bytes_processed":10}`)
			}
			return cmdResult{ExitCode: 0}, true
		}
		return cmdResult{}, false
	})
	svc.runner = runner
	configureTestTarget(t, svc)
	result := svc.RunTask(context.Background(), "manual", nil)
	if result.Outcome != "succeeded" {
		t.Fatalf("result = %+v", result)
	}
	var commands []string
	for _, call := range runner.Calls() {
		cmd := resticCommand(call.Args)
		if cmd == "version" {
			continue
		}
		commands = append(commands, cmd)
	}
	want := []string{"cat", "backup", "unlock", "backup", "forget"}
	if strings.Join(commands, ",") != strings.Join(want, ",") {
		t.Errorf("commands = %v, want %v", commands, want)
	}
}

func TestRunTaskCancelledDoesNotRecordSuccess(t *testing.T) {
	svc, db, dataDir := newTestService(t)
	seedLibrary(t, dataDir, db)
	ctx, cancel := context.WithCancel(context.Background())
	runner := &fakeRunner{}
	runner.handler = resticHandler(func(call cmdCall) (cmdResult, bool) {
		switch resticCommand(call.Args) {
		case "cat":
			return cmdResult{ExitCode: 0}, true
		case "backup":
			cancel()
			return cmdResult{ExitCode: -1, Err: context.Canceled}, true
		}
		return cmdResult{}, false
	})
	svc.runner = runner
	configureTestTarget(t, svc)
	result := svc.RunTask(ctx, "manual", nil)
	if result.Outcome != "cancelled" {
		t.Fatalf("result = %+v", result)
	}
	runs, _ := svc.listRuns(10)
	if len(runs) != 1 || runs[0].Status != RunCancelled {
		t.Errorf("runs = %+v", runs)
	}
	state, _ := svc.State()
	if state.LastSuccessAt != 0 {
		t.Errorf("cancelled run marked success: %+v", state)
	}
	if _, err := os.Stat(svc.stagingDir); !os.IsNotExist(err) {
		t.Errorf("staging not cleaned after cancel: %v", err)
	}
}

func TestListSnapshotsAndMissingRepo(t *testing.T) {
	svc, _, _ := newTestService(t)
	runner := &fakeRunner{}
	runner.handler = resticHandler(func(call cmdCall) (cmdResult, bool) {
		if resticCommand(call.Args) == "snapshots" {
			return cmdResult{ExitCode: 0, Stdout: `[{"id":"aaaaaaaa1111","short_id":"aaaaaaaa","time":"2026-12-30T03:00:00Z","hostname":"DESKTOP-TEST","tags":["muse","trigger:schedule"]},{"id":"bbbbbbbb2222","short_id":"bbbbbbbb","time":"2026-12-29T03:00:00Z","hostname":"DESKTOP-TEST","tags":["other"]}]`}, true
		}
		return cmdResult{}, false
	})
	svc.runner = runner
	// Not configured → error before touching restic.
	if _, err := svc.ListSnapshots(context.Background()); err == nil {
		t.Fatal("expected not-configured error")
	}
	configureTestTarget(t, svc)
	snaps, err := svc.ListSnapshots(context.Background())
	if err != nil {
		t.Fatalf("ListSnapshots: %v", err)
	}
	if len(snaps) != 1 || snaps[0].ID != "aaaaaaaa1111" || snaps[0].Kind != "schedule" {
		t.Errorf("snaps = %+v", snaps)
	}

	// A missing repository lists as empty rather than an error.
	svc2, _, _ := newTestService(t)
	runner2 := &fakeRunner{}
	runner2.handler = resticHandler(func(call cmdCall) (cmdResult, bool) {
		if resticCommand(call.Args) == "snapshots" {
			return cmdResult{ExitCode: 1, Stderr: "Fatal: unable to open config file: repository does not exist"}, true
		}
		return cmdResult{}, false
	})
	svc2.runner = runner2
	configureTestTarget(t, svc2)
	empty, err := svc2.ListSnapshots(context.Background())
	if err != nil || len(empty) != 0 {
		t.Errorf("missing repo snapshots = %v err=%v", empty, err)
	}
}

func TestTestTargetInitialisesRepoAndPersistsResult(t *testing.T) {
	svc, _, _ := newTestService(t)
	runner := &fakeRunner{}
	var catCalls int
	runner.handler = resticHandler(func(call cmdCall) (cmdResult, bool) {
		switch resticCommand(call.Args) {
		case "cat":
			catCalls++
			if catCalls == 1 {
				return cmdResult{ExitCode: 1, Stderr: "Fatal: unable to open config file: repository does not exist"}, true
			}
			return cmdResult{ExitCode: 0}, true
		case "init":
			return cmdResult{ExitCode: 0}, true
		}
		return cmdResult{}, false
	})
	svc.runner = runner
	input := TargetInput{Name: "R2", AccountID: "acct", Bucket: "bucket", Prefix: "muse-backup", AccessKeyID: "AKIA", SecretAccessKey: "SECRET"}
	// Testing an unsaved target initialises the repo but does not touch saved state.
	result, err := svc.TestTarget(context.Background(), input)
	if err != nil || !result.OK || result.Error != "" {
		t.Fatalf("TestTarget unsaved = %+v err=%v", result, err)
	}
	state, _ := svc.State()
	if state.Target != nil || state.LastTestAt != 0 {
		t.Errorf("unsaved test wrote state: %+v", state)
	}

	configureTestTarget(t, svc)
	storedInput := TargetInput{
		Name: "Cloudflare R2", AccountID: "acct123", Bucket: "muse-backup",
		Prefix: "muse-backup", AccessKeyID: "AKIA-TEST",
	}
	if _, err := svc.TestTarget(context.Background(), storedInput); err != nil {
		t.Fatalf("TestTarget saved: %v", err)
	}
	state, _ = svc.State()
	if state.LastTestAt == 0 || state.LastTestError != "" {
		t.Errorf("saved test result not persisted: %+v", state)
	}

	// A failing test against the stored target persists the readable error.
	svc2, _, _ := newTestService(t)
	runner2 := &fakeRunner{}
	runner2.handler = resticHandler(func(call cmdCall) (cmdResult, bool) {
		if resticCommand(call.Args) == "cat" {
			return cmdResult{ExitCode: 1, Stderr: "Fatal: AccessDenied (HTTP 403)"}, true
		}
		return cmdResult{}, false
	})
	svc2.runner = runner2
	configureTestTarget(t, svc2)
	fail, _ := svc2.TestTarget(context.Background(), storedInput)
	if fail.OK || !strings.Contains(fail.Error, "403 AccessDenied") {
		t.Errorf("TestTarget auth failure = %+v", fail)
	}
	state2, _ := svc2.State()
	if state2.LastTestError == "" || !strings.Contains(state2.LastTestError, "403") {
		t.Errorf("last test error not saved: %+v", state2)
	}
}

func TestRunBackupNowRequiresTargetAndRestic(t *testing.T) {
	svc, _, _ := newTestService(t)
	if err := svc.RunBackupNow(); err == nil {
		t.Fatal("RunBackupNow without target should fail")
	}
	// Missing restic component.
	svc.lookupRestic = func() (string, error) { return "", errors.New("未找到 restic 组件：请重新安装 Muse") }
	svc.resticMu.Lock()
	svc.resticCacheOK = false
	svc.resticMu.Unlock()
	configureTestTarget(t, svc)
	err := svc.RunBackupNow()
	if err == nil || !strings.Contains(err.Error(), "restic") {
		t.Errorf("RunBackupNow without restic = %v", err)
	}
}

func TestSaveScheduleValidatesAndUpdatesState(t *testing.T) {
	svc, _, _ := newTestService(t)
	svc.runner = &fakeRunner{handler: resticHandler(nil)}
	if _, err := svc.SaveSchedule(true, 13); err == nil {
		t.Fatal("invalid interval accepted")
	}
	state, err := svc.SaveSchedule(false, 6)
	if err != nil {
		t.Fatalf("SaveSchedule: %v", err)
	}
	if state.Enabled || state.IntervalHours != 6 || state.NextRunAt != 0 {
		t.Errorf("state = %+v", state)
	}
	// Configure target then enabling sets an anchor so nextRunAt is future.
	configureTestTarget(t, svc)
	state, err = svc.SaveSchedule(true, 72)
	if err != nil {
		t.Fatalf("enable schedule: %v", err)
	}
	if !state.Enabled || state.IntervalHours != 72 || state.NextRunAt == 0 {
		t.Errorf("enabled state = %+v", state)
	}
}

func TestCheckScheduleEnqueuesWhenDue(t *testing.T) {
	svc, _, _ := newTestService(t)
	now := time.Date(2026, 12, 30, 3, 0, 0, 0, time.UTC)
	svc.now = func() time.Time { return now }
	svc.runner = &fakeRunner{handler: resticHandler(nil)}
	configureTestTarget(t, svc)
	_, _ = svc.SaveSchedule(true, 24)
	svc.tasks = nil // checkSchedule returns without enqueueing when tasks manager is absent (no panic)
	svc.checkSchedule()

	// With a task manager, a due schedule enqueues one backup task (deduped).
	manager := newTestTaskManager(t)
	svc.SetTaskManager(manager)
	svc.now = func() time.Time { return now.Add(25 * time.Hour) }
	svc.checkSchedule()
	items, err := manager.List(tasks.Query{})
	if err != nil {
		t.Fatalf("list tasks: %v", err)
	}
	if len(items) != 1 || items[0].Type != "backup" || items[0].Trigger != "schedule" {
		t.Fatalf("tasks = %+v", items)
	}
	// Not due yet → no new task.
	svc.checkSchedule()
	items, _ = manager.List(tasks.Query{})
	if len(items) != 1 {
		t.Errorf("duplicate task enqueued: %+v", items)
	}
}

type stubExecutor struct{}

func (stubExecutor) Run(context.Context, tasks.Execution, tasks.Reporter) tasks.Result {
	return tasks.Result{Outcome: tasks.OutcomeSucceeded}
}

// helper for scheduler tests: a task store + manager without starting the loop.
func newTestTaskManager(t *testing.T) *tasks.Manager {
	t.Helper()
	_, db, _ := newTestService(t)
	manager := tasks.NewManager(tasks.NewSQLiteStore(db), quietLogger())
	if err := manager.Register(tasks.ExecutorSpec{
		Type:        tasks.TypeBackup,
		Name:        "backup-test",
		Executor:    stubExecutor{},
		Concurrency: 1,
	}); err != nil {
		t.Fatalf("register backup: %v", err)
	}
	return manager
}
