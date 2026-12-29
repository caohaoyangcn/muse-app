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
// drains the worker exits and hands its share of GPU memory back; while
// subtitle tasks are still queued the pool's keepAlive check renews this
// timeout rather than retiring the worker.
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

// asrPool hands each job a loaded process with the matching key and keeps up
// to max processes alive at once: busy ones are never shared, idle ones are
// reused by key, and when the cap is reached a job waits for one to be freed
// (or evicts the least recently used idle process of another key). A nil
// keepAlive retires idle processes on the idle timeout alone. The cap is
// user-configurable; lowering it kills idle workers immediately and retires
// busy ones as soon as their current job ends.
type asrPool struct {
	script    func() (string, error)
	log       *slog.Logger
	idleFor   time.Duration
	max       int
	keepAlive func() bool

	mu      sync.Mutex
	idle    []*asrWorker
	idleSeq uint64
	// live counts processes that are alive or being started; guarded by mu.
	live int
	// freed is closed and replaced whenever a live slot is freed or a process
	// is parked, waking the jobs waiting in acquire.
	freed chan struct{}
}

func newASRPool(script func() (string, error), log *slog.Logger, idleFor time.Duration, max int) *asrPool {
	return &asrPool{script: script, log: log, idleFor: idleFor, max: max, freed: make(chan struct{})}
}

// setKeepAlive wires the check for whether queued work still needs a loaded
// model. While it reports true an idle process is kept past its idle timeout
// and checked again later, so the next task skips the model reload.
func (p *asrPool) setKeepAlive(keep func() bool) {
	p.mu.Lock()
	p.keepAlive = keep
	p.mu.Unlock()
}

// notifyLocked wakes everyone waiting for a worker slot. Callers hold p.mu.
func (p *asrPool) notifyLocked() {
	close(p.freed)
	p.freed = make(chan struct{})
}

// killWorker stops w and, if this call is what killed it, frees its live slot
// and wakes whoever is waiting for one.
func (p *asrPool) killWorker(w *asrWorker) {
	if !w.kill() {
		return
	}
	p.mu.Lock()
	p.live--
	p.notifyLocked()
	p.mu.Unlock()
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
			p.killWorker(w)
			return nil, ctx.Err()
		case errors.Is(err, errWorkerGone) && attempt == 0:
			// An idle worker that died between jobs; the job was never started.
			p.killWorker(w)
		default:
			// A failure inside a job may have left the model in a bad state
			// (a CUDA error poisons the context), so the process is not reused.
			p.killWorker(w)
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
		p.killWorker(w)
	}
}

// setMax changes the cap on live recognition processes at runtime. Raising it
// wakes jobs waiting for a slot; lowering it kills idle workers right away and
// leaves busy ones to finish their current job before they are retired.
func (p *asrPool) setMax(max int) {
	p.mu.Lock()
	p.max = max
	var excess []*asrWorker
	if max > 0 {
		for p.live > max && len(p.idle) > 0 {
			last := len(p.idle) - 1
			excess = append(excess, p.idle[last])
			p.idle = slices.Delete(p.idle, last, last+1)
			p.live--
		}
	}
	p.notifyLocked()
	p.mu.Unlock()
	for _, w := range excess {
		w.kill()
	}
}

// acquire takes an idle worker for the key, starts one, or waits for a live
// slot when the cap is reached. A dead idle worker is noticed by the job that
// takes it (see errWorkerGone), not here.
func (p *asrPool) acquire(ctx context.Context, key asrWorkerKey) (*asrWorker, error) {
	for {
		p.mu.Lock()
		if i := slices.IndexFunc(p.idle, func(w *asrWorker) bool { return w.key == key }); i >= 0 {
			w := p.idle[i]
			p.idle = slices.Delete(p.idle, i, i+1)
			p.mu.Unlock()
			return w, nil
		}
		atCapacity := p.max > 0 && p.live >= p.max
		if atCapacity && len(p.idle) > 0 {
			// Every slot is taken but an idle process wants a different model
			// or setting: drop the one parked longest ago and start ours.
			w := p.idle[0]
			p.idle = slices.Delete(p.idle, 0, 1)
			p.mu.Unlock()
			p.killWorker(w)
			continue
		}
		if !atCapacity {
			p.live++
			p.mu.Unlock()
			w, err := p.start(ctx, key)
			if err != nil {
				p.mu.Lock()
				p.live--
				p.notifyLocked()
				p.mu.Unlock()
				return nil, err
			}
			return w, nil
		}
		freed := p.freed
		p.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-freed:
		}
	}
}

// release parks a worker that finished its job. Its idle clock starts here. If
// the cap was lowered while the worker was busy, it is retired instead of
// parked so the pool shrinks to the new setting.
func (p *asrPool) release(w *asrWorker) {
	p.mu.Lock()
	if p.max > 0 && p.live > p.max {
		p.mu.Unlock()
		p.killWorker(w)
		return
	}
	p.idleSeq++
	w.parked = p.idleSeq
	p.idle = append(p.idle, w)
	seq := p.idleSeq
	p.notifyLocked()
	p.mu.Unlock()
	time.AfterFunc(p.idleFor, func() { p.expire(w, seq) })
}

// expire retires a worker that has been idle since the release numbered seq.
// Every release starts its own timer, so a worker that took another job and
// was parked again is left to the timer of that later release: an earlier one
// must not retire it shortly after it went idle a second time. While keepAlive
// reports queued work the worker stays and the check repeats after another
// idle timeout.
func (p *asrPool) expire(w *asrWorker, seq uint64) {
	p.mu.Lock()
	i := slices.Index(p.idle, w)
	stale := i < 0 || w.parked != seq
	keep := p.keepAlive
	p.mu.Unlock()
	if stale {
		return
	}
	if keep != nil && keep() {
		time.AfterFunc(p.idleFor, func() { p.expire(w, seq) })
		return
	}
	p.mu.Lock()
	i = slices.Index(p.idle, w)
	if i >= 0 && w.parked == seq {
		p.idle = slices.Delete(p.idle, i, i+1)
	} else {
		i = -1
	}
	p.mu.Unlock()
	if i >= 0 {
		p.killWorker(w)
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
// a killed job can be mistaken for an answer to a later one. It reports whether
// this call is the one that stopped the process; later calls do nothing.
func (w *asrWorker) kill() bool {
	killed := false
	w.killOnce.Do(func() {
		killed = true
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
	return killed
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
