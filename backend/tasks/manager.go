package tasks

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"
)

var (
	errPause    = errors.New("task paused")
	errCancel   = errors.New("task cancelled")
	errShutdown = errors.New("task manager shutting down")
)

// IsPause / IsCancel / IsShutdown expose the cancellation cause so an executor
// can keep a domain row consistent (for example, requeue on pause but mark
// cancelled when the user cancels the task).
func IsPause(ctx context.Context) bool    { return errors.Is(context.Cause(ctx), errPause) }
func IsCancel(ctx context.Context) bool   { return errors.Is(context.Cause(ctx), errCancel) }
func IsShutdown(ctx context.Context) bool { return errors.Is(context.Cause(ctx), errShutdown) }

// ExecutorSpec is the registration record for one task type. Concurrency is
// the size of that type's execution slot pool; Lease is how long a worker may
// go without a heartbeat before its attempt becomes recoverable.
//
// ResourceKey is optional. When set, the scheduler prefers not to run two
// tasks of this type against the same non-empty key (for example the source
// disk) while a queued task with another key can take the free slot. If every
// claimable task shares a busy key, the oldest queued task still runs so the
// queue never stalls on a single disk.
type ExecutorSpec struct {
	Type        Type
	Name        string
	Executor    Executor
	Concurrency int
	Lease       time.Duration
	Pausable    bool
	ResourceKey func(Task) string
}

type runHandle struct {
	cancel context.CancelCauseFunc
	token  string
}

// Manager is the scheduler and the sole writer of task state. Executors are
// deliberately narrow: they receive one claimed attempt and can only report
// progress; Manager records every transition, retry, cancellation and result.
type Manager struct {
	store *SQLiteStore
	log   *slog.Logger
	now   func() time.Time

	mu          sync.RWMutex
	specs       map[Type]ExecutorSpec
	order       []Type
	active      map[Type]int
	resources   map[Type]map[string]int
	runs        map[int64]*runHandle
	pendingWake map[int64]bool
	closed      bool

	ctx    context.Context
	cancel context.CancelCauseFunc
	wg     sync.WaitGroup
	wake   chan struct{}

	emitMu        sync.Mutex
	emitScheduled bool
	emit          func(string, ...any)

	seq atomic.Uint64
}

// NewManager constructs a task kernel over a migrated database. Start must be
// called after every executor is registered so startup recovery sees the full
// registry.
func NewManager(store *SQLiteStore, log *slog.Logger) *Manager {
	if log == nil {
		log = slog.Default()
	}
	ctx, cancel := context.WithCancelCause(context.Background())
	return &Manager{
		store:       store,
		log:         log,
		now:         func() time.Time { return time.Now() },
		specs:       make(map[Type]ExecutorSpec),
		active:      make(map[Type]int),
		resources:   make(map[Type]map[string]int),
		runs:        make(map[int64]*runHandle),
		pendingWake: make(map[int64]bool),
		ctx:         ctx,
		cancel:      cancel,
		wake:        make(chan struct{}, 1),
	}
}

// SetEmitter wires the coalesced tasks:updated event. The emitter is optional:
// tests and headless wiring simply run without one.
func (m *Manager) SetEmitter(emit func(string, ...any)) {
	m.mu.Lock()
	m.emit = emit
	m.mu.Unlock()
}

// Register adds one executor type. Re-registering the same type is an error:
// one type has exactly one executor, and wiring mistakes should fail loudly.
func (m *Manager) Register(spec ExecutorSpec) error {
	if spec.Type == "" || spec.Executor == nil {
		return fmt.Errorf("executor type and implementation are required")
	}
	if spec.Name == "" {
		spec.Name = string(spec.Type)
	}
	if spec.Concurrency < 1 {
		spec.Concurrency = 1
	}
	if spec.Lease <= 0 {
		spec.Lease = 10 * time.Minute
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.specs[spec.Type]; exists {
		return fmt.Errorf("%w: %s", ErrDuplicateType, spec.Type)
	}
	m.specs[spec.Type] = spec
	m.order = append(m.order, spec.Type)
	return nil
}

// SetConcurrency updates how many tasks of one type may run at once. Raising
// the cap claims queued work immediately; lowering it lets already running
// tasks finish and starts no new ones until active falls below the new cap.
func (m *Manager) SetConcurrency(taskType Type, concurrency int) error {
	if concurrency < 1 {
		concurrency = 1
	}
	m.mu.Lock()
	spec, ok := m.specs[taskType]
	if !ok {
		m.mu.Unlock()
		return fmt.Errorf("no executor registered for task type %q", taskType)
	}
	spec.Concurrency = concurrency
	m.specs[taskType] = spec
	m.mu.Unlock()
	m.nudge()
	return nil
}

// Start launches the dispatcher. Recovery runs on the first dispatch tick:
// expired leases return to queued, and persisted queued tasks resume naturally.
func (m *Manager) Start() {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	m.wg.Add(1)
	m.mu.Unlock()
	go m.loop()
}

// Close stops claiming new work, cancels running executors with a shutdown
// cause and waits for them to release their leases. The task rows are returned
// to queued so the next launch resumes them.
func (m *Manager) Close() {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	m.closed = true
	m.cancel(errShutdown)
	m.mu.Unlock()
	m.wg.Wait()
}

// Enqueue inserts one task, reusing an active task with the same dedupe key.
func (m *Manager) Enqueue(req NewTask) (Task, bool, error) {
	m.mu.RLock()
	closed := m.closed
	m.mu.RUnlock()
	if closed {
		return Task{}, false, errShutdown
	}
	m.mu.RLock()
	spec, ok := m.specs[req.Type]
	m.mu.RUnlock()
	if !ok {
		return Task{}, false, fmt.Errorf("no executor registered for task type %q", req.Type)
	}
	task, created, err := m.store.Insert(req, spec.Name, m.now().UnixMilli())
	if err != nil {
		return Task{}, false, err
	}
	if created {
		m.scheduleEmit()
		m.nudge()
	}
	return task, created, nil
}

// EnqueueMany inserts a batch of independent tasks. A non-empty batch id on
// the requests is preserved; otherwise a batch id is generated when more than
// one task is submitted. The returned count is the number newly created.
func (m *Manager) EnqueueMany(requests []NewTask, batchID string) (int, error) {
	if len(requests) == 0 {
		return 0, nil
	}
	if batchID == "" && len(requests) > 1 {
		batchID = fmt.Sprintf("batch-%d-%d", m.now().UnixMilli(), m.seq.Add(1))
	}
	created := 0
	for i := range requests {
		if batchID != "" && requests[i].BatchID == "" {
			requests[i].BatchID = batchID
		}
		_, wasCreated, err := m.Enqueue(requests[i])
		if err != nil {
			return created, err
		}
		if wasCreated {
			created++
		}
	}
	return created, nil
}

func (m *Manager) Get(id int64) (Task, error) {
	return m.store.Get(id)
}

func (m *Manager) List(query Query) ([]Task, error) {
	return m.store.List(query)
}

func (m *Manager) Attempts(taskID int64) ([]Attempt, error) {
	return m.store.ListAttempts(taskID)
}

func (m *Manager) WorkItems(taskID int64) ([]WorkItem, error) {
	return m.store.ListWorkItems(taskID)
}

// RecordWorkItem exposes the optional retryable-unit persistence to executors
// that genuinely need independent recovery. Simple single-step executors do not
// persist work items; their attempt row is enough.
func (m *Manager) RecordWorkItem(taskID, attemptID int64, key string, state WorkItemState, result, errText string) error {
	return m.store.UpsertWorkItem(taskID, attemptID, key, state, result, errText, m.now().UnixMilli())
}

// Pause makes a queued task stop being claimable and cancels a running
// executor with a pause cause. The executor may stop at its next cooperative
// boundary; the task stays paused until Resume.
func (m *Manager) Pause(id int64) error {
	m.mu.RLock()
	task, err := m.store.Get(id)
	m.mu.RUnlock()
	if err != nil {
		return err
	}
	m.mu.RLock()
	spec := m.specs[task.Type]
	handle := m.runs[id]
	m.mu.RUnlock()
	if !spec.Pausable {
		return fmt.Errorf("该任务类型不支持暂停")
	}
	if err := m.store.Pause(id, m.now().UnixMilli()); err != nil {
		return err
	}
	if handle != nil {
		handle.cancel(errPause)
	}
	m.scheduleEmit()
	return nil
}

func (m *Manager) Resume(id int64) error {
	if err := m.store.Resume(id, m.now().UnixMilli()); err != nil {
		return err
	}
	m.scheduleEmit()
	m.nudge()
	return nil
}

func (m *Manager) Cancel(id int64) error {
	if err := m.store.Cancel(id, m.now().UnixMilli()); err != nil {
		return err
	}
	m.mu.RLock()
	handle := m.runs[id]
	m.mu.RUnlock()
	if handle != nil {
		handle.cancel(errCancel)
	}
	m.scheduleEmit()
	m.nudge()
	return nil
}

// Wake requeues a task parked on external work. If the executor is still
// unwinding its wait transition, the wake is remembered so the result is not
// stranded between the two state changes.
func (m *Manager) Wake(id int64) {
	if id <= 0 {
		return
	}
	now := m.now().UnixMilli()
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	task, err := m.store.Get(id)
	if err != nil {
		m.mu.Unlock()
		return
	}
	if task.State == StateWaiting {
		if err := m.store.Wake(id, now); err != nil {
			m.mu.Unlock()
			m.log.Warn("wake waiting task failed", "task", id, "err", err)
			return
		}
		m.mu.Unlock()
		m.scheduleEmit()
		m.nudge()
		return
	}
	if task.State == StateRunning {
		m.pendingWake[id] = true
	}
	m.mu.Unlock()
}

// Retry creates a fresh task for a terminal task. The original row stays
// immutable as history; the new row points back through RetryOf.
func (m *Manager) Retry(id int64) (Task, error) {
	original, err := m.store.Get(id)
	if err != nil {
		return Task{}, err
	}
	if original.State != StateFinished {
		return Task{}, fmt.Errorf("只有已结束的任务可以重试")
	}
	task, _, err := m.Enqueue(NewTask{
		Type:         original.Type,
		Title:        original.Title,
		Description:  original.Description,
		SubjectKind:  original.SubjectKind,
		SubjectID:    original.SubjectID,
		SubjectTitle: original.SubjectTitle,
		VideoID:      original.VideoID,
		Trigger:      TriggerManual,
		Priority:     original.Priority,
		RetryOf:      original.ID,
		Payload:      original.Payload,
		DedupeKey:    original.DedupeKey,
		MaxAttempts:  original.MaxAttempts,
	})
	return task, err
}

// CancelBySubject cancels every active task of one type attached to a domain
// subject.
func (m *Manager) CancelBySubject(taskType Type, kind SubjectKind, subjectID string) (int, error) {
	tasks, err := m.store.List(Query{
		Types:  []Type{taskType},
		States: []State{StateQueued, StateRunning, StatePaused, StateCancelling},
	})
	if err != nil {
		return 0, err
	}
	cancelled := 0
	for _, task := range tasks {
		if task.SubjectKind != kind || task.SubjectID != subjectID {
			continue
		}
		if task.State == StateCancelling || task.State == StateFinished {
			continue
		}
		if err := m.Cancel(task.ID); err != nil {
			return cancelled, err
		}
		cancelled++
	}
	return cancelled, nil
}

func (m *Manager) loop() {
	defer m.wg.Done()
	ticker := time.NewTicker(150 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-m.ctx.Done():
			return
		case <-m.wake:
		case <-ticker.C:
		}
		m.dispatch()
	}
}

func (m *Manager) dispatch() {
	nowTime := m.now()
	now := nowTime.UnixMilli()
	if _, err := m.store.RecoverExpired(now); err != nil {
		m.log.Warn("recover expired tasks failed", "err", err)
	}
	m.mu.RLock()
	order := append([]Type(nil), m.order...)
	m.mu.RUnlock()
	for _, taskType := range order {
		for {
			m.mu.RLock()
			spec, ok := m.specs[taskType]
			active := m.active[taskType]
			closed := m.closed
			busy := make(map[string]bool, len(m.resources[taskType]))
			for key, count := range m.resources[taskType] {
				if count > 0 {
					busy[key] = true
				}
			}
			m.mu.RUnlock()
			if !ok || closed || active >= spec.Concurrency {
				break
			}
			token := m.nextToken()
			leaseUntil := now + spec.Lease.Milliseconds()
			var execution *Execution
			var err error
			if spec.ResourceKey != nil && len(busy) > 0 {
				execution, err = m.store.ClaimNextFiltered(taskType, token, now, leaseUntil, func(task Task) bool {
					key := spec.ResourceKey(task)
					return key == "" || !busy[key]
				})
				if err != nil {
					m.log.Warn("claim task failed", "type", taskType, "err", err)
					break
				}
			}
			if execution == nil && err == nil {
				execution, err = m.store.ClaimNext(taskType, token, now, leaseUntil)
				if err != nil {
					m.log.Warn("claim task failed", "type", taskType, "err", err)
					break
				}
			}
			if execution == nil {
				break
			}
			m.launch(spec, execution, token)
		}
	}
}

func (m *Manager) launch(spec ExecutorSpec, execution *Execution, token string) {
	runCtx, cancel := context.WithCancelCause(m.ctx)
	handle := &runHandle{cancel: cancel, token: token}
	resourceKey := ""
	if spec.ResourceKey != nil {
		resourceKey = spec.ResourceKey(execution.Task)
	}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		cancel(errShutdown)
		_ = m.store.ReleaseAttempt(execution.Task.ID, token, "任务管理器已关闭", m.now().UnixMilli())
		_ = m.store.SetQueued(execution.Task.ID, 0, m.now().UnixMilli())
		return
	}
	m.active[spec.Type]++
	if resourceKey != "" {
		keyed := m.resources[spec.Type]
		if keyed == nil {
			keyed = make(map[string]int)
			m.resources[spec.Type] = keyed
		}
		keyed[resourceKey]++
	}
	m.runs[execution.Task.ID] = handle
	m.wg.Add(1)
	m.mu.Unlock()

	go func() {
		defer m.wg.Done()
		defer func() {
			cancel(nil)
			m.mu.Lock()
			delete(m.runs, execution.Task.ID)
			delete(m.pendingWake, execution.Task.ID)
			if m.active[spec.Type] > 0 {
				m.active[spec.Type]--
			}
			if resourceKey != "" {
				if keyed := m.resources[spec.Type]; keyed != nil {
					if keyed[resourceKey] > 0 {
						keyed[resourceKey]--
					}
					if keyed[resourceKey] == 0 {
						delete(keyed, resourceKey)
					}
				}
			}
			m.mu.Unlock()
			m.nudge()
			m.scheduleEmit()
		}()

		heartbeatDone := make(chan struct{})
		go m.heartbeat(runCtx, execution.Task.ID, token, spec.Lease, heartbeatDone)

		var result Result
		func() {
			defer func() {
				if recovered := recover(); recovered != nil {
					result = Result{
						Outcome:   OutcomeFailed,
						ErrorCode: "executor_panic",
						Error:     fmt.Sprintf("执行器异常：%v", recovered),
					}
					m.log.Error("task executor panicked", "task", execution.Task.ID, "type", execution.Task.Type, "panic", recovered)
				}
			}()
			result = spec.Executor.Run(runCtx, *execution, reporter{manager: m, taskID: execution.Task.ID, token: token, lease: spec.Lease})
		}()
		close(heartbeatDone)

		m.finishExecution(runCtx, *execution, token, result)
	}()
}

func (m *Manager) heartbeat(ctx context.Context, taskID int64, token string, lease time.Duration, done <-chan struct{}) {
	interval := lease / 3
	if interval < time.Second {
		interval = time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-done:
			return
		case <-ctx.Done():
			return
		case <-ticker.C:
			now := m.now().UnixMilli()
			if err := m.store.RenewLease(taskID, token, now+lease.Milliseconds(), now); err != nil {
				return
			}
		}
	}
}

func (m *Manager) finishExecution(ctx context.Context, execution Execution, token string, result Result) {
	now := m.now().UnixMilli()
	if cause := context.Cause(ctx); cause != nil {
		switch {
		case errors.Is(cause, errPause):
			_ = m.store.ReleaseAttempt(execution.Task.ID, token, "已暂停", now)
		case errors.Is(cause, errCancel):
			_ = m.store.Finish(execution.Task.ID, token, OutcomeCancelled, "", "", "已取消", now)
		case errors.Is(cause, errShutdown):
			_ = m.store.ReleaseAttempt(execution.Task.ID, token, "程序退出，等待下次启动继续", now)
			_ = m.store.SetQueued(execution.Task.ID, 0, now)
		default:
			_ = m.store.ReleaseAttempt(execution.Task.ID, token, cause.Error(), now)
			_ = m.store.SetQueued(execution.Task.ID, 0, now)
		}
		return
	}

	if result.Outcome == "" {
		result.Outcome = OutcomeFailed
	}
	if result.Wait {
		if err := m.store.Wait(execution.Task.ID, token, result, now); err != nil && !errors.Is(err, ErrLeaseLost) {
			m.log.Warn("park task waiting failed", "task", execution.Task.ID, "err", err)
			return
		}
		m.mu.Lock()
		shouldWake := m.pendingWake[execution.Task.ID]
		delete(m.pendingWake, execution.Task.ID)
		m.mu.Unlock()
		if shouldWake {
			if err := m.store.Wake(execution.Task.ID, now); err != nil && !errors.Is(err, ErrLeaseLost) {
				m.log.Warn("wake task after wait failed", "task", execution.Task.ID, "err", err)
			} else {
				m.nudge()
			}
		}
		m.scheduleEmit()
		return
	}
	if result.Outcome == OutcomeFailed && result.Error == "" {
		result.Error = "任务执行失败"
	}
	if result.Retryable && (result.Outcome == OutcomeFailed || result.Outcome == OutcomePartial) &&
		execution.Task.Attempts < execution.Task.MaxAttempts {
		nextAt := now + retryBackoff(execution.Task.Attempts).Milliseconds()
		if err := m.store.RetryAfter(execution.Task.ID, token, result, nextAt, now); err != nil && !errors.Is(err, ErrLeaseLost) {
			m.log.Warn("schedule task retry failed", "task", execution.Task.ID, "err", err)
		}
		return
	}
	if err := m.store.Finish(execution.Task.ID, token, result.Outcome, result.ErrorCode, result.Error, result.Message, now); err != nil && !errors.Is(err, ErrLeaseLost) {
		m.log.Warn("finish task failed", "task", execution.Task.ID, "err", err)
	}
}

func retryBackoff(attempt int) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	delay := time.Second << min(attempt-1, 7)
	if delay > 2*time.Minute {
		delay = 2 * time.Minute
	}
	return delay
}

func (m *Manager) nextToken() string {
	var raw [8]byte
	if _, err := rand.Read(raw[:]); err == nil {
		return fmt.Sprintf("%d-%s", m.now().UnixNano(), hex.EncodeToString(raw[:]))
	}
	return fmt.Sprintf("%d-%d", m.now().UnixNano(), m.seq.Add(1))
}

func (m *Manager) nudge() {
	select {
	case m.wake <- struct{}{}:
	default:
	}
}

func (m *Manager) scheduleEmit() {
	m.emitMu.Lock()
	if m.emitScheduled {
		m.emitMu.Unlock()
		return
	}
	m.emitScheduled = true
	m.emitMu.Unlock()
	time.AfterFunc(200*time.Millisecond, func() {
		m.emitMu.Lock()
		m.emitScheduled = false
		m.emitMu.Unlock()
		m.mu.RLock()
		emit := m.emit
		m.mu.RUnlock()
		if emit != nil {
			emit("tasks:updated")
		}
	})
}

type reporter struct {
	manager *Manager
	taskID  int64
	token   string
	lease   time.Duration
}

func (r reporter) Progress(update ProgressUpdate) error {
	now := r.manager.now().UnixMilli()
	err := r.manager.store.UpdateProgress(r.taskID, r.token, update, now+r.lease.Milliseconds(), now)
	if err != nil && !errors.Is(err, ErrLeaseLost) {
		return err
	}
	r.manager.scheduleEmit()
	return err
}
