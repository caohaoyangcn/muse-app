package subtitle

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

// The resident-worker protocol is exercised against a fake interpreter: the
// test binary itself, re-entered with fakeWorkerEnv set. It speaks the same
// lines as worker/asr_worker.py and stamps each result with its process id,
// so a test can tell whether a job ran on a process that was already loaded.

const fakeWorkerEnv = "MUSE_TEST_FAKE_ASR_WORKER"

func TestMain(m *testing.M) {
	if os.Getenv(fakeWorkerEnv) == "1" {
		fakeASRWorker()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func fakeASRWorker() {
	emit := func(payload map[string]any) {
		_ = json.NewEncoder(os.Stdout).Encode(payload)
	}
	failJob, _ := strconv.Atoi(os.Getenv(fakeWorkerEnv + "_FAIL_JOB"))
	emit(map[string]any{"type": "worker", "pid": os.Getpid()})
	if os.Getenv(fakeWorkerEnv+"_LOAD_FAIL") != "" {
		fmt.Fprint(os.Stderr, "Traceback (most recent call last):\nRuntimeError: cuBLAS not available\n")
		emit(map[string]any{"type": "error", "message": "cuBLAS not available"})
		os.Exit(1)
	}
	emit(map[string]any{"type": "ready"})

	in := bufio.NewScanner(os.Stdin)
	for in.Scan() {
		var job struct {
			ID     int    `json:"id"`
			Output string `json:"output"`
		}
		if json.Unmarshal(in.Bytes(), &job) != nil {
			emit(map[string]any{"type": "error", "id": -1, "message": "invalid job"})
			continue
		}
		emit(map[string]any{"type": "started", "id": job.ID})
		if job.ID == failJob {
			emit(map[string]any{"type": "error", "id": job.ID, "message": "CUDA out of memory"})
			continue
		}
		// Only the first process to claim the hang file stalls, so a test can
		// keep one worker busy while another job needs a second one.
		if hangDir := os.Getenv(fakeWorkerEnv + "_HANG_ONCE"); hangDir != "" {
			if claim, err := os.OpenFile(filepath.Join(hangDir, "hang"), os.O_CREATE|os.O_EXCL, 0o644); err == nil {
				_ = claim.Close()
				emit(map[string]any{"type": "progress", "id": job.ID, "processed": 5})
				time.Sleep(time.Minute)
			}
		}
		result := map[string]any{
			"segments": []map[string]any{{
				"start": 0, "end": 5,
				"text": fmt.Sprintf("pid=%d job=%d", os.Getpid(), job.ID),
			}},
		}
		data, _ := json.Marshal(result)
		if err := os.WriteFile(job.Output, data, 0o644); err != nil {
			emit(map[string]any{"type": "error", "id": job.ID, "message": err.Error()})
			continue
		}
		emit(map[string]any{"type": "progress", "id": job.ID, "processed": 5})
		emit(map[string]any{"type": "done", "id": job.ID, "segments": 1})
		if os.Getenv(fakeWorkerEnv+"_EXIT_AFTER_JOB") != "" {
			// Stands in for a worker that dies while idle.
			os.Exit(0)
		}
	}
}

func newTestWorkerPool(t *testing.T, idleFor time.Duration) *asrPool {
	t.Helper()
	python, err := filepath.Abs(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(fakeWorkerEnv, "1")
	// The test binary stands in for the interpreter the key names.
	testWorkerKey.python = python
	return newASRPool(func() (string, error) { return "asr_worker.py", nil }, nil, idleFor)
}

var testWorkerKey = asrWorkerKey{model: "large-v3", fingerprint: "abc", device: "cuda", compute: "int8_float16"}

func runTestJob(t *testing.T, ctx context.Context, p *asrPool, key asrWorkerKey) (string, error) {
	t.Helper()
	out := filepath.Join(t.TempDir(), "chunk.json")
	segments, err := p.transcribe(ctx, key, asrJob{Audio: "chunk.wav", Output: out, Language: "ja"}, nil)
	if err != nil {
		return "", err
	}
	if len(segments) != 1 {
		t.Fatalf("got %d segments, want 1", len(segments))
	}
	return segments[0].Text, nil
}

func TestASRPoolReusesTheLoadedWorkerForLaterJobs(t *testing.T) {
	p := newTestWorkerPool(t, time.Minute)

	first, err := runTestJob(t, context.Background(), p, testWorkerKey)
	if err != nil {
		t.Fatal(err)
	}
	second, err := runTestJob(t, context.Background(), p, testWorkerKey)
	if err != nil {
		t.Fatal(err)
	}

	if first == second {
		t.Fatalf("job ids should differ between jobs: %q", first)
	}
	if pidOf(t, first) != pidOf(t, second) {
		t.Fatalf("second job ran on a new process: %q then %q", first, second)
	}
}

func TestASRPoolKeepsOneWorkerPerModelAndSetting(t *testing.T) {
	p := newTestWorkerPool(t, time.Minute)
	ctx := context.Background()

	base, err := runTestJob(t, ctx, p, testWorkerKey)
	if err != nil {
		t.Fatal(err)
	}
	otherModel := testWorkerKey
	otherModel.model = "medium"
	if got, err := runTestJob(t, ctx, p, otherModel); err != nil {
		t.Fatal(err)
	} else if pidOf(t, got) == pidOf(t, base) {
		t.Fatal("a job for another model ran on the large-v3 worker")
	}
	// The same model directory with replaced weights is another model.
	replaced := testWorkerKey
	replaced.fingerprint = "def"
	if got, err := runTestJob(t, ctx, p, replaced); err != nil {
		t.Fatal(err)
	} else if pidOf(t, got) == pidOf(t, base) {
		t.Fatal("a job for replaced weights ran on the worker that loaded the old ones")
	}
	if got, err := runTestJob(t, ctx, p, testWorkerKey); err != nil {
		t.Fatal(err)
	} else if pidOf(t, got) != pidOf(t, base) {
		t.Fatal("the original worker was not kept for its own jobs")
	}
}

func TestASRPoolStartsASecondWorkerWhileOneIsBusy(t *testing.T) {
	hangOnce := t.TempDir()
	t.Setenv(fakeWorkerEnv+"_HANG_ONCE", hangOnce)
	p := newTestWorkerPool(t, time.Minute)
	busyCtx, cancelBusy := context.WithCancel(context.Background())
	defer cancelBusy()
	transcribing := make(chan struct{})
	busyDone := make(chan error, 1)
	go func() {
		_, err := p.transcribe(busyCtx, testWorkerKey, asrJob{Output: filepath.Join(t.TempDir(), "busy.json")},
			func(float64) {
				select {
				case <-transcribing:
				default:
					close(transcribing)
				}
			})
		busyDone <- err
	}()
	// Wait until the first job really holds a worker: which of the two jobs
	// takes the stalling process is otherwise up to goroutine scheduling.
	select {
	case <-transcribing:
	case err := <-busyDone:
		t.Fatalf("the first job ended before it started transcribing: %v", err)
	case <-time.After(20 * time.Second):
		t.Fatal("the first worker never started transcribing")
	}

	// The busy worker must not be handed out: the next job gets its own.
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if _, err := runTestJob(t, ctx, p, testWorkerKey); err != nil {
		t.Fatalf("a job behind a busy worker did not finish: %v", err)
	}
	cancelBusy()
	if err := <-busyDone; !errors.Is(err, context.Canceled) {
		t.Fatalf("busy job error = %v, want context.Canceled", err)
	}
	if n := p.idleWorkerCount(); n != 1 {
		t.Fatalf("%d idle workers, want only the one that finished its job", n)
	}
}

func TestASRPoolCancelledJobStopsItsWorker(t *testing.T) {
	t.Setenv(fakeWorkerEnv+"_HANG_ONCE", t.TempDir())
	p := newTestWorkerPool(t, time.Minute)
	ctx, cancel := context.WithCancel(context.Background())
	transcribing := make(chan struct{})
	result := make(chan error, 1)
	go func() {
		_, e := p.transcribe(ctx, testWorkerKey, asrJob{Output: filepath.Join(t.TempDir(), "chunk.json")},
			func(float64) {
				select {
				case <-transcribing:
				default:
					close(transcribing)
				}
			})
		result <- e
	}()
	select {
	case <-transcribing:
	case <-time.After(10 * time.Second):
		t.Fatal("the worker never started transcribing")
	}
	cancel()
	if e := <-result; !errors.Is(e, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", e)
	}

	// The interrupted worker is not parked, so the next job loads a new one
	// and that one stays for the job after it.
	if _, err := runTestJob(t, context.Background(), p, testWorkerKey); err != nil {
		t.Fatal(err)
	}
	if n := p.idleWorkerCount(); n != 1 {
		t.Fatalf("%d idle workers after one job, want 1", n)
	}
}

func TestASRPoolFailedJobReportsTheWorkerMessageAndIsNotReused(t *testing.T) {
	t.Setenv(fakeWorkerEnv+"_FAIL_JOB", "1")
	p := newTestWorkerPool(t, time.Minute)
	ctx := context.Background()

	_, err := runTestJob(t, ctx, p, testWorkerKey)
	if err == nil || err.Error() != "CUDA out of memory" {
		t.Fatalf("error = %v, want the worker's message", err)
	}
	if n := p.idleWorkerCount(); n != 0 {
		t.Fatalf("%d idle workers after a failed job, want 0", n)
	}

	t.Setenv(fakeWorkerEnv+"_FAIL_JOB", "")
	if _, err := runTestJob(t, ctx, p, testWorkerKey); err != nil {
		t.Fatalf("job after a failure: %v", err)
	}
}

func TestASRPoolReplacesAWorkerThatDiedWhileIdle(t *testing.T) {
	t.Setenv(fakeWorkerEnv+"_EXIT_AFTER_JOB", "1")
	p := newTestWorkerPool(t, time.Minute)
	ctx := context.Background()

	first, err := runTestJob(t, ctx, p, testWorkerKey)
	if err != nil {
		t.Fatal(err)
	}
	// The worker exits as soon as it answers; whether it dies before or after
	// being parked, the next job must not fail or hang on it.
	second, err := runTestJob(t, ctx, p, testWorkerKey)
	if err != nil {
		t.Fatalf("job submitted to a dead worker: %v", err)
	}
	if pidOf(t, first) == pidOf(t, second) {
		t.Fatalf("job ran on the worker that exited: %q", second)
	}
}

func TestASRPoolRetiresAnIdleWorkerAfterTheTimeout(t *testing.T) {
	p := newTestWorkerPool(t, 80*time.Millisecond)
	ctx := context.Background()

	first, err := runTestJob(t, ctx, p, testWorkerKey)
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, 10*time.Second, func() bool { return p.idleWorkerCount() == 0 })

	second, err := runTestJob(t, ctx, p, testWorkerKey)
	if err != nil {
		t.Fatal(err)
	}
	if pidOf(t, first) == pidOf(t, second) {
		t.Fatalf("job ran on the worker that should have retired: %q", second)
	}
}

func TestASRPoolDoesNotRetireAWorkerOnTheTimerOfAnEarlierJob(t *testing.T) {
	// Each finished job starts an idle timer. A worker that did a later job
	// and has only just gone idle again must outlive the earlier job's timer.
	p := newTestWorkerPool(t, time.Second)
	ctx := context.Background()

	first, err := runTestJob(t, ctx, p, testWorkerKey)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(400 * time.Millisecond)
	if _, err := runTestJob(t, ctx, p, testWorkerKey); err != nil {
		t.Fatal(err)
	}
	// Past the first job's timer, well before the second job's.
	time.Sleep(750 * time.Millisecond)
	third, err := runTestJob(t, ctx, p, testWorkerKey)
	if err != nil {
		t.Fatal(err)
	}
	if pidOf(t, third) != pidOf(t, first) {
		t.Fatalf("worker retired early: job ran on %q, want the one from %q", third, first)
	}

	waitFor(t, 10*time.Second, func() bool { return p.idleWorkerCount() == 0 })
	fourth, err := runTestJob(t, ctx, p, testWorkerKey)
	if err != nil {
		t.Fatal(err)
	}
	if pidOf(t, fourth) == pidOf(t, first) {
		t.Fatalf("worker kept past its idle timeout: %q", fourth)
	}
}

func TestASRPoolRetireIdleStopsTheWorkerWithoutWaitingForTheTimeout(t *testing.T) {
	p := newTestWorkerPool(t, time.Hour)
	ctx := context.Background()

	if _, err := runTestJob(t, ctx, p, testWorkerKey); err != nil {
		t.Fatal(err)
	}
	p.retireIdle()
	if n := p.idleWorkerCount(); n != 0 {
		t.Fatalf("%d idle workers after retireIdle, want 0", n)
	}
	if _, err := runTestJob(t, ctx, p, testWorkerKey); err != nil {
		t.Fatal(err)
	}
	if n := p.idleWorkerCount(); n != 1 {
		t.Fatalf("%d idle workers after the next job, want 1", n)
	}
}

func TestASRPoolReportsAModelThatFailedToLoad(t *testing.T) {
	t.Setenv(fakeWorkerEnv+"_LOAD_FAIL", "1")
	p := newTestWorkerPool(t, time.Minute)

	_, err := runTestJob(t, context.Background(), p, testWorkerKey)
	if err == nil || err.Error() != "cuBLAS not available" {
		t.Fatalf("error = %v, want the worker's message", err)
	}
	if n := p.idleWorkerCount(); n != 0 {
		t.Fatalf("%d idle workers after a failed load, want 0", n)
	}
}

func TestASRPoolReportsAWorkerThatExitsWithoutLoadingAModel(t *testing.T) {
	// The test binary re-entered without the fake-worker switch is not a
	// worker: it exits without ever reporting ready.
	p := newTestWorkerPool(t, time.Minute)
	t.Setenv(fakeWorkerEnv, "")

	_, err := runTestJob(t, context.Background(), p, testWorkerKey)
	if err == nil || errors.Is(err, errWorkerGone) {
		t.Fatalf("error = %v, want the process's last output", err)
	}
}

func pidOf(t *testing.T, text string) string {
	t.Helper()
	var pid, job int
	if _, err := fmt.Sscanf(text, "pid=%d job=%d", &pid, &job); err != nil {
		t.Fatalf("unexpected segment text %q: %v", text, err)
	}
	return strconv.Itoa(pid)
}

func (p *asrPool) idleWorkerCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.idle)
}
