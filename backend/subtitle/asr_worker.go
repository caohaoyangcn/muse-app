package subtitle

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"slices"
	"sync"
	"time"

	"muse-app/backend/platform"
)

// asrWorkerIdleTimeout is how long an idle speech-recognition process stays
// loaded. A queued film reaches an idle worker about a minute after the
// previous one (that is how long extracting the next audio track takes), so
// the worker must outlive that gap to skip the model reload. Once the queue
// drains the worker exits and hands its share of GPU memory back.
const asrWorkerIdleTimeout = 2 * time.Minute

// errWorkerGone means the process died before it took the job, so nothing was
// transcribed and a fresh process can take the job as if nothing happened.
var errWorkerGone = errors.New("识别进程在接收任务前已退出")

var errWorkerDied = errors.New("识别进程意外退出")

// asrWorkerKey identifies what a resident process has loaded. A worker is only
// reused for a job with the same key: another model (or a replaced model
// directory), interpreter, device or compute type needs its own process.
type asrWorkerKey struct {
	python      string
	model       string
	fingerprint string
	device      string
	compute     string
}

type asrJob struct {
	ID       int    `json:"id"`
	Audio    string `json:"audio"`
	Output   string `json:"output"`
	Language string `json:"language"`
}

// asrWorker is one resident recognition process. Jobs are submitted one at a
// time: the caller that acquired the worker from the pool owns it until the
// job ends, so nextID and stdin need no lock of their own.
type asrWorker struct {
	key    asrWorkerKey
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	events chan workerEvent
	done   chan struct{}
	// pid is the interpreter's own process id. On Windows the configured
	// interpreter is a launcher that starts the real one as a child, and only
	// the child holds the model and the GPU memory.
	pid      int
	nextID   int
	killOnce sync.Once
	// parked numbers the release that put the worker into the pool's idle
	// list; guarded by the pool's mutex.
	parked uint64
}

// asrPool keeps at most one idle process per worker key and hands a busy one
// out to exactly one job at a time. The task runner caps how many subtitle
// tasks run at once, which is what bounds the number of live processes.
type asrPool struct {
	script  func() (string, error)
	log     *slog.Logger
	idleFor time.Duration

	mu      sync.Mutex
	idle    []*asrWorker
	idleSeq uint64
}

func newASRPool(script func() (string, error), log *slog.Logger, idleFor time.Duration) *asrPool {
	return &asrPool{script: script, log: log, idleFor: idleFor}
}

// transcribe submits one audio file to a resident process with the given key,
// streaming progress and returning the recognised segments.
func (p *asrPool) transcribe(ctx context.Context, key asrWorkerKey, job asrJob, onProgress func(processed float64)) ([]Segment, error) {
	for attempt := 0; ; attempt++ {
		w, err := p.acquire(ctx, key)
		if err != nil {
			return nil, err
		}
		segments, err := w.run(ctx, job, onProgress)
		switch {
		case err == nil:
			p.release(w)
			return segments, nil
		case ctx.Err() != nil:
			// The job was paused or cancelled: stop the GPU work now. Killing
			// the process also releases its memory, which is what the pause
			// action promises.
			w.kill()
			return nil, ctx.Err()
		case errors.Is(err, errWorkerGone) && attempt == 0:
			// An idle worker that died between jobs; the job was never started.
			w.kill()
		default:
			// A failure inside a job may have left the model in a bad state
			// (a CUDA error poisons the context), so the process is not reused.
			w.kill()
			return nil, err
		}
	}
}

// retireIdle stops every idle worker: the "pause the pipeline" switch asks for
// the GPU to be let go, not for it to be held against the idle timeout.
func (p *asrPool) retireIdle() {
	p.mu.Lock()
	idle := p.idle
	p.idle = nil
	p.mu.Unlock()
	for _, w := range idle {
		w.kill()
	}
}

// acquire takes an idle worker for the key, or starts one. A dead idle worker
// is noticed by the job that takes it (see errWorkerGone), not here.
func (p *asrPool) acquire(ctx context.Context, key asrWorkerKey) (*asrWorker, error) {
	p.mu.Lock()
	if i := slices.IndexFunc(p.idle, func(w *asrWorker) bool { return w.key == key }); i >= 0 {
		w := p.idle[i]
		p.idle = slices.Delete(p.idle, i, i+1)
		p.mu.Unlock()
		return w, nil
	}
	p.mu.Unlock()
	return p.start(ctx, key)
}

// release parks a worker that finished its job. Its idle clock starts here.
func (p *asrPool) release(w *asrWorker) {
	p.mu.Lock()
	p.idleSeq++
	w.parked = p.idleSeq
	p.idle = append(p.idle, w)
	seq := p.idleSeq
	p.mu.Unlock()
	time.AfterFunc(p.idleFor, func() { p.expire(w, seq) })
}

// expire retires a worker that has been idle since the release numbered seq.
// Every release starts its own timer, so a worker that took another job and
// was parked again is left to the timer of that later release: an earlier one
// must not retire it shortly after it went idle a second time.
func (p *asrPool) expire(w *asrWorker, seq uint64) {
	p.mu.Lock()
	i := slices.Index(p.idle, w)
	if i >= 0 && w.parked != seq {
		i = -1
	}
	if i >= 0 {
		p.idle = slices.Delete(p.idle, i, i+1)
	}
	p.mu.Unlock()
	if i >= 0 {
		w.kill()
	}
}

func (p *asrPool) start(ctx context.Context, key asrWorkerKey) (*asrWorker, error) {
	script, err := p.script()
	if err != nil {
		return nil, fmt.Errorf("无法释放识别脚本：%w", err)
	}
	// The process outlives the task that started it, so it is not bound to
	// the task's context. It ends on an explicit kill or when our stdin closes.
	cmd := platform.CommandContext(context.Background(), key.python,
		"-u", script,
		"--model", key.model,
		"--device", key.device,
		"--compute-type", key.compute,
	)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("无法启动识别进程：%w", err)
	}
	w := &asrWorker{
		key:    key,
		cmd:    cmd,
		stdin:  stdin,
		events: make(chan workerEvent, 256),
		done:   make(chan struct{}),
	}
	go w.readEvents(stdout)
	for {
		select {
		case <-ctx.Done():
			w.kill()
			return nil, ctx.Err()
		case ev, ok := <-w.events:
			if !ok {
				// Only after the process is gone is its stderr complete.
				w.kill()
				return nil, workerExitError(&stderr)
			}
			switch ev.Type {
			case "worker":
				w.pid = ev.PID
			case "ready":
				if p.log != nil {
					p.log.Info("speech recognition worker ready", "pid", w.pid, "device", key.device)
				}
				return w, nil
			case "error":
				w.kill()
				return nil, errors.New(ev.Message)
			}
		}
	}
}

func (w *asrWorker) readEvents(stdout io.Reader) {
	defer close(w.done)
	defer close(w.events)
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 || line[0] != '{' {
			continue
		}
		var ev workerEvent
		if json.Unmarshal(line, &ev) != nil {
			continue
		}
		w.events <- ev
	}
}

// kill ends the process and waits for its output to be drained, so no event of
// a killed job can be mistaken for an answer to a later one.
func (w *asrWorker) kill() {
	w.killOnce.Do(func() {
		if w.pid > 0 {
			if proc, err := os.FindProcess(w.pid); err == nil {
				_ = proc.Kill()
			}
		}
		if w.cmd.Process != nil {
			_ = w.cmd.Process.Kill()
		}
		_ = w.stdin.Close()
		select {
		case <-w.done:
			for range w.events {
			}
			_ = w.cmd.Wait()
		case <-time.After(10 * time.Second):
			// A process that refuses to die must not hang the task with it.
		}
	})
}

// run submits one job and returns its result. Only events carrying the job's
// id count; anything else is left over from an earlier job.
func (w *asrWorker) run(ctx context.Context, job asrJob, onProgress func(processed float64)) ([]Segment, error) {
	w.nextID++
	job.ID = w.nextID
	data, err := json.Marshal(job)
	if err != nil {
		return nil, err
	}
	_ = os.Remove(job.Output)
	if _, err := fmt.Fprintln(w.stdin, string(data)); err != nil {
		return nil, errWorkerGone
	}
	started := false
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case ev, ok := <-w.events:
			if !ok {
				// A worker that died before echoing the job's id never took it.
				if !started {
					return nil, errWorkerGone
				}
				return nil, errWorkerDied
			}
			switch ev.Type {
			case "started":
				if ev.ID == job.ID {
					started = true
				}
			case "error":
				// A job the worker could not even parse comes back without
				// our id, so before the job has started any error is ours.
				if !started || ev.ID == job.ID {
					return nil, errors.New(ev.Message)
				}
			case "progress":
				if started && onProgress != nil {
					onProgress(ev.Processed)
				}
			case "done":
				if started {
					return readWorkerResult(job.Output)
				}
			}
		}
	}
}

func readWorkerResult(path string) ([]Segment, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("识别进程未生成结果文件：%w", err)
	}
	var parsed struct {
		Segments []Segment `json:"segments"`
	}
	if err := json.Unmarshal(data, &parsed); err != nil {
		return nil, fmt.Errorf("识别结果无法解析：%w", err)
	}
	return parsed.Segments, nil
}

func workerExitError(stderr *bytes.Buffer) error {
	msg := lastLines(string(bytes.TrimSpace(stderr.Bytes())), 3)
	if msg == "" {
		return errWorkerDied
	}
	return errors.New(msg)
}

type workerEvent struct {
	Type      string  `json:"type"`
	ID        int     `json:"id"`
	PID       int     `json:"pid"`
	Stage     string  `json:"stage"`
	Processed float64 `json:"processed"`
	Duration  float64 `json:"duration"`
	Message   string  `json:"message"`
	Segments  int     `json:"segments"`
}
