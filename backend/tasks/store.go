package tasks

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

var (
	ErrNotFound          = errors.New("task not found")
	ErrInvalidTransition = errors.New("invalid task state transition")
	ErrLeaseLost         = errors.New("task lease lost")
	ErrDuplicateType     = errors.New("task executor type already registered")
)

// SQLiteStore owns every control-plane write. Domain packages never create or
// transition tasks directly; Manager is the only caller in production.
type SQLiteStore struct {
	db *sql.DB
}

func NewSQLiteStore(db *sql.DB) *SQLiteStore {
	return &SQLiteStore{db: db}
}

const taskColumns = `
	id, type, title, description, subject_kind, subject_id, subject_title,
	video_id, trigger, priority, executor, state, outcome,
	progress_done, progress_total, progress_failed, progress_unit, current_step, message,
	error_code, error, attempts, max_attempts, worker_token, lease_until,
	next_attempt_at, started_at, finished_at, created_at, updated_at,
	batch_id, retry_of, dedupe_key, payload, version`

type storedTask struct {
	Task
	WorkerToken string
	LeaseUntil  int64
	Version     int64
}

type queryRower interface {
	QueryRow(string, ...any) *sql.Row
}

func getStoredTask(q queryRower, id int64) (*storedTask, error) {
	row := q.QueryRow(`SELECT `+taskColumns+` FROM tasks WHERE id=?`, id)
	t, err := scanStoredTask(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("read task %d: %w", id, err)
	}
	return t, nil
}

func scanStoredTask(scan func(...any) error) (*storedTask, error) {
	var t storedTask
	var payload string
	if err := scan(
		&t.ID, &t.Type, &t.Title, &t.Description, &t.SubjectKind, &t.SubjectID, &t.SubjectTitle,
		&t.VideoID, &t.Trigger, &t.Priority, &t.Executor, &t.State, &t.Outcome,
		&t.Progress.Done, &t.Progress.Total, &t.Progress.Failed, &t.Progress.Unit, &t.Progress.Current, &t.Progress.Message,
		&t.ErrorCode, &t.Error, &t.Attempts, &t.MaxAttempts, &t.WorkerToken, &t.LeaseUntil,
		&t.NextAttemptAt, &t.StartedAt, &t.FinishedAt, &t.CreatedAt, &t.UpdatedAt,
		&t.BatchID, &t.RetryOf, &t.DedupeKey, &payload, &t.Version,
	); err != nil {
		return nil, err
	}
	if strings.TrimSpace(payload) == "" {
		payload = "{}"
	}
	t.Payload = json.RawMessage(payload)
	return &t, nil
}

// Insert creates a task, reusing an active row with the same dedupe key when
// one exists. The active set excludes cancelling tasks so a new explicit action
// is not swallowed by a cancellation that has not finished yet.
func (s *SQLiteStore) Insert(req NewTask, executor string, now int64) (Task, bool, error) {
	req.applyDefaults(executor)
	if err := req.Validate(); err != nil {
		return Task{}, false, err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return Task{}, false, fmt.Errorf("begin task insert: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if strings.TrimSpace(req.DedupeKey) != "" {
		var activeID int64
		err := tx.QueryRow(`
			SELECT id FROM tasks
		WHERE dedupe_key=? AND state IN ('queued','running','waiting','paused')
			ORDER BY id LIMIT 1`, req.DedupeKey).Scan(&activeID)
		switch {
		case err == nil:
			existing, readErr := getStoredTask(tx, activeID)
			if readErr != nil {
				return Task{}, false, readErr
			}
			return existing.Task, false, nil
		case !errors.Is(err, sql.ErrNoRows):
			return Task{}, false, fmt.Errorf("check task dedupe: %w", err)
		}
	}

	payload := "{}"
	if len(req.Payload) > 0 {
		payload = string(req.Payload)
	}
	res, err := tx.Exec(`
		INSERT INTO tasks (
			type, title, description, subject_kind, subject_id, subject_title,
			video_id, trigger, priority, executor, state, outcome,
			attempts, max_attempts, created_at, updated_at, batch_id, retry_of,
			dedupe_key, payload
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'queued', '', 0, ?, ?, ?, ?, ?, ?, ?)`,
		req.Type, req.Title, req.Description, req.SubjectKind, req.SubjectID, req.SubjectTitle,
		req.VideoID, req.Trigger, req.Priority, executor, req.MaxAttempts,
		now, now, req.BatchID, req.RetryOf, req.DedupeKey, payload,
	)
	if err != nil {
		return Task{}, false, fmt.Errorf("insert task: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Task{}, false, fmt.Errorf("read task id: %w", err)
	}
	created, err := getStoredTask(tx, id)
	if err != nil {
		return Task{}, false, err
	}
	if err := tx.Commit(); err != nil {
		return Task{}, false, fmt.Errorf("commit task insert: %w", err)
	}
	return created.Task, true, nil
}

func (n *NewTask) applyDefaults(executor string) {
	if strings.TrimSpace(n.Title) == "" {
		n.Title = defaultTitle(n.Type)
	}
	if n.Trigger == "" {
		n.Trigger = TriggerManual
	}
	if n.Priority == 0 {
		n.Priority = PriorityNormal
	}
	if n.MaxAttempts == 0 {
		n.MaxAttempts = 3
	}
	if n.SubjectKind == "" {
		switch {
		case n.VideoID > 0:
			n.SubjectKind = SubjectVideo
			n.SubjectID = fmt.Sprintf("%d", n.VideoID)
		case n.SubjectID != "":
			n.SubjectKind = SubjectActor
		default:
			n.SubjectKind = SubjectLibrary
		}
	}
	if n.SubjectKind == SubjectVideo && n.VideoID > 0 && n.SubjectID == "" {
		n.SubjectID = fmt.Sprintf("%d", n.VideoID)
	}
	if len(n.Payload) == 0 {
		n.Payload = json.RawMessage(`{}`)
	}
	_ = executor
}

func defaultTitle(kind Type) string {
	switch kind {
	case TypeScrape:
		return "刮削影片信息"
	case TypeTitleTranslation:
		return "翻译中文片名"
	case TypeActorFill:
		return "补全演员资料"
	default:
		return string(kind)
	}
}

func (s *SQLiteStore) Get(id int64) (Task, error) {
	t, err := getStoredTask(s.db, id)
	if err != nil {
		return Task{}, err
	}
	return t.Task, nil
}

// List returns every task matching the control-plane filters, already ordered.
// Limit <= 0 means no limit; the API applies keyword matching and pagination
// after hydrating the linked favorites.
func (s *SQLiteStore) List(query Query) ([]Task, error) {
	var where []string
	var args []any
	addIn := func(column string, values []string) {
		if len(values) == 0 {
			return
		}
		placeholders := make([]string, len(values))
		for i, value := range values {
			placeholders[i] = "?"
			args = append(args, value)
		}
		where = append(where, column+" IN ("+strings.Join(placeholders, ",")+")")
	}
	types := make([]string, len(query.Types))
	for i, value := range query.Types {
		types[i] = string(value)
	}
	states := make([]string, len(query.States))
	for i, value := range query.States {
		states[i] = string(value)
	}
	outcomes := make([]string, len(query.Outcomes))
	for i, value := range query.Outcomes {
		outcomes[i] = string(value)
	}
	triggers := make([]string, len(query.Triggers))
	for i, value := range query.Triggers {
		triggers[i] = string(value)
	}
	addIn("type", types)
	addIn("state", states)
	addIn("outcome", outcomes)
	addIn("trigger", triggers)
	if len(query.VideoIDs) > 0 {
		placeholders := make([]string, len(query.VideoIDs))
		for i, id := range query.VideoIDs {
			placeholders[i] = "?"
			args = append(args, id)
		}
		where = append(where, "video_id IN ("+strings.Join(placeholders, ",")+")")
	}

	order := "updated_at DESC, id DESC"
	switch strings.TrimSpace(query.Sort) {
	case "updated_asc":
		order = "updated_at ASC, id ASC"
	case "created_desc":
		order = "created_at DESC, id DESC"
	case "created_asc":
		order = "created_at ASC, id ASC"
	case "priority_desc":
		order = "priority DESC, updated_at DESC, id DESC"
	case "started_desc":
		order = "started_at DESC, updated_at DESC, id DESC"
	}
	sqlText := `SELECT ` + taskColumns + ` FROM tasks`
	if len(where) > 0 {
		sqlText += ` WHERE ` + strings.Join(where, " AND ")
	}
	sqlText += ` ORDER BY ` + order
	if query.Limit > 0 {
		sqlText += ` LIMIT ? OFFSET ?`
		args = append(args, query.Limit, max(query.Offset, 0))
	}
	rows, err := s.db.Query(sqlText, args...)
	if err != nil {
		return nil, fmt.Errorf("list tasks: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]Task, 0)
	for rows.Next() {
		t, err := scanStoredTask(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("scan task: %w", err)
		}
		out = append(out, t.Task)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate tasks: %w", err)
	}
	return out, nil
}

// ClaimNext atomically turns one due queued task into a running attempt. A
// worker_token guard prevents a task whose prior runner is still unwinding from
// being claimed twice after a fast pause/resume.
func (s *SQLiteStore) ClaimNext(taskType Type, token string, now, leaseUntil int64) (*Execution, error) {
	return s.claimNext(taskType, token, now, leaseUntil, nil)
}

// ClaimNextFiltered claims the oldest queued task for which allow returns true,
// preserving priority and FIFO order among eligible tasks. The scheduler uses
// it to avoid running two tasks on the same resource when an alternative is
// queued; passing a nil allow behaves like ClaimNext.
func (s *SQLiteStore) ClaimNextFiltered(taskType Type, token string, now, leaseUntil int64, allow func(Task) bool) (*Execution, error) {
	return s.claimNext(taskType, token, now, leaseUntil, allow)
}

func (s *SQLiteStore) claimNext(taskType Type, token string, now, leaseUntil int64, allow func(Task) bool) (*Execution, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, fmt.Errorf("begin task claim: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var candidates []int64
	if allow == nil {
		var id int64
		err = tx.QueryRow(`
			SELECT id FROM tasks
			WHERE type=? AND state='queued' AND worker_token=''
			  AND (next_attempt_at=0 OR next_attempt_at<=?)
			ORDER BY priority DESC, created_at ASC, id ASC
			LIMIT 1`, taskType, now).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		if err != nil {
			return nil, fmt.Errorf("select queued task: %w", err)
		}
		candidates = []int64{id}
	} else {
		rows, err := tx.Query(`
			SELECT id FROM tasks
			WHERE type=? AND state='queued' AND worker_token=''
			  AND (next_attempt_at=0 OR next_attempt_at<=?)
			ORDER BY priority DESC, created_at ASC, id ASC`, taskType, now)
		if err != nil {
			return nil, fmt.Errorf("select queued tasks: %w", err)
		}
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				_ = rows.Close()
				return nil, fmt.Errorf("scan queued task: %w", err)
			}
			candidates = append(candidates, id)
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("iterate queued tasks: %w", err)
		}
		_ = rows.Close()
	}

	changed := false
	for _, id := range candidates {
		current, err := getStoredTask(tx, id)
		if err != nil {
			return nil, err
		}
		if allow != nil && !allow(current.Task) {
			continue
		}
		if current.Attempts >= current.MaxAttempts {
			if err := finishTaskTx(tx, current, "", OutcomeFailed, "attempts_exhausted", "重试次数已耗尽", "", now); err != nil {
				return nil, err
			}
			changed = true
			continue
		}
		if !validTransition(current.State, StateRunning, "") {
			return nil, fmt.Errorf("%w: %s -> running", ErrInvalidTransition, current.State)
		}
		res, err := tx.Exec(`
			UPDATE tasks
			SET state='running', attempts=attempts+1, worker_token=?, lease_until=?,
			    started_at=CASE WHEN started_at=0 THEN ? ELSE started_at END,
			    next_attempt_at=0, updated_at=?, version=version+1
			WHERE id=? AND state='queued' AND worker_token=''`,
			token, leaseUntil, now, now, id,
		)
		if err != nil {
			return nil, fmt.Errorf("claim task: %w", err)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			continue
		}
		number := current.Attempts + 1
		res, err = tx.Exec(`
			INSERT INTO task_attempts (task_id, number, worker_token, state, started_at)
			VALUES (?, ?, ?, 'running', ?)`, id, number, token, now)
		if err != nil {
			return nil, fmt.Errorf("create task attempt: %w", err)
		}
		attemptID, err := res.LastInsertId()
		if err != nil {
			return nil, fmt.Errorf("read attempt id: %w", err)
		}
		claimed, err := getStoredTask(tx, id)
		if err != nil {
			return nil, err
		}
		if err := tx.Commit(); err != nil {
			return nil, fmt.Errorf("commit task claim: %w", err)
		}
		return &Execution{
			Task:      claimed.Task,
			AttemptID: attemptID,
			Payload:   claimed.Payload,
			Worker:    claimed.Executor,
		}, nil
	}
	if changed {
		if err := tx.Commit(); err != nil {
			return nil, fmt.Errorf("commit exhausted tasks: %w", err)
		}
	}
	return nil, nil
}

func (s *SQLiteStore) UpdateProgress(id int64, token string, update ProgressUpdate, leaseUntil, now int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin task progress: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	t, err := getStoredTask(tx, id)
	if err != nil {
		return err
	}
	if t.State != StateRunning || t.WorkerToken != token {
		return ErrLeaseLost
	}
	p := t.Progress
	if update.Done != nil {
		p.Done = *update.Done
	}
	if update.Total != nil {
		p.Total = *update.Total
	}
	if update.Failed != nil {
		p.Failed = *update.Failed
	}
	if update.Unit != "" {
		p.Unit = update.Unit
	}
	if update.Current != "" {
		p.Current = update.Current
	}
	if update.Step != "" {
		p.Current = update.Step
	}
	if update.Message != "" {
		p.Message = update.Message
	}
	_, err = tx.Exec(`
		UPDATE tasks SET progress_done=?, progress_total=?, progress_failed=?,
		    progress_unit=?, current_step=?, message=?, lease_until=?, updated_at=?,
		    version=version+1
		WHERE id=? AND worker_token=? AND state='running'`,
		p.Done, p.Total, p.Failed, p.Unit, p.Current, p.Message, leaseUntil, now, id, token)
	if err != nil {
		return fmt.Errorf("update task progress: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit task progress: %w", err)
	}
	return nil
}

func (s *SQLiteStore) RenewLease(id int64, token string, leaseUntil, now int64) error {
	res, err := s.db.Exec(`
		UPDATE tasks SET lease_until=?, updated_at=?, version=version+1
		WHERE id=? AND worker_token=? AND state='running'`, leaseUntil, now, id, token)
	if err != nil {
		return fmt.Errorf("renew task lease: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrLeaseLost
	}
	return nil
}

func (s *SQLiteStore) Finish(id int64, token string, outcome Outcome, errorCode, errText, message string, now int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin task finish: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	t, err := getStoredTask(tx, id)
	if err != nil {
		return err
	}
	if t.WorkerToken != token || (t.State != StateRunning && t.State != StateCancelling) {
		return ErrLeaseLost
	}
	if err := finishTaskTx(tx, t, token, outcome, errorCode, errText, message, now); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit task finish: %w", err)
	}
	return nil
}

func finishTaskTx(tx *sql.Tx, t *storedTask, token string, outcome Outcome, errorCode, errText, message string, now int64) error {
	if !validTransition(t.State, StateFinished, outcome) {
		return fmt.Errorf("%w: %s -> finished/%s", ErrInvalidTransition, t.State, outcome)
	}
	res, err := tx.Exec(`
		UPDATE tasks SET state='finished', outcome=?, error_code=?, error=?, message=?,
		    worker_token='', lease_until=0, next_attempt_at=0, finished_at=?, updated_at=?,
		    version=version+1
		WHERE id=? AND state IN ('queued','running','waiting','paused','cancelling')`,
		outcome, errorCode, errText, message, now, now, t.ID)
	if err != nil {
		return fmt.Errorf("finish task: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrInvalidTransition
	}
	if token != "" {
		_, err = tx.Exec(`
			UPDATE task_attempts SET state=?, error_code=?, error=?, message=?, finished_at=?
			WHERE task_id=? AND worker_token=? AND state='running'`,
			attemptStateForOutcome(outcome), errorCode, errText, message, now, t.ID, token)
		if err != nil {
			return fmt.Errorf("finish task attempt: %w", err)
		}
	}
	return nil
}

func (s *SQLiteStore) RetryAfter(id int64, token string, result Result, nextAt, now int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin task retry: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	t, err := getStoredTask(tx, id)
	if err != nil {
		return err
	}
	if t.State != StateRunning || t.WorkerToken != token {
		return ErrLeaseLost
	}
	if t.Attempts >= t.MaxAttempts {
		if err := finishTaskTx(tx, t, token, OutcomeFailed, result.ErrorCode, result.Error, result.Message, now); err != nil {
			return err
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit exhausted task: %w", err)
		}
		return nil
	}
	if !validTransition(t.State, StateQueued, "") {
		return fmt.Errorf("%w: %s -> queued", ErrInvalidTransition, t.State)
	}
	_, err = tx.Exec(`
		UPDATE tasks SET state='queued', outcome='', worker_token='', lease_until=0,
		    next_attempt_at=?, error_code=?, error=?, message=?, updated_at=?, version=version+1
		WHERE id=? AND worker_token=? AND state='running'`,
		nextAt, result.ErrorCode, result.Error, result.Message, now, id, token)
	if err != nil {
		return fmt.Errorf("schedule task retry: %w", err)
	}
	_, err = tx.Exec(`
		UPDATE task_attempts SET state='retryable', error_code=?, error=?, message=?, finished_at=?
		WHERE task_id=? AND worker_token=? AND state='running'`,
		result.ErrorCode, result.Error, result.Message, now, id, token)
	if err != nil {
		return fmt.Errorf("finish retryable attempt: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit task retry: %w", err)
	}
	return nil
}

// Wait parks a running task until an external worker supplies its result. The
// lease is released immediately because no Muse worker remains alive while the
// task waits for the browser extension.
func (s *SQLiteStore) Wait(id int64, token string, result Result, now int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin task wait: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	t, err := getStoredTask(tx, id)
	if err != nil {
		return err
	}
	if t.State != StateRunning || t.WorkerToken != token {
		return ErrLeaseLost
	}
	if !validTransition(t.State, StateWaiting, "") {
		return fmt.Errorf("%w: %s -> waiting", ErrInvalidTransition, t.State)
	}
	if _, err := tx.Exec(`
		UPDATE tasks SET state='waiting', outcome='', worker_token='', lease_until=0,
		    error_code=?, error=?, message=?, updated_at=?, version=version+1
		WHERE id=? AND state='running' AND worker_token=?`,
		result.ErrorCode, result.Error, result.Message, now, id, token); err != nil {
		return fmt.Errorf("park task waiting: %w", err)
	}
	if _, err := tx.Exec(`
		UPDATE task_attempts SET state='waiting', error_code=?, error=?, message=?, finished_at=?
		WHERE task_id=? AND worker_token=? AND state='running'`,
		result.ErrorCode, result.Error, result.Message, now, id, token); err != nil {
		return fmt.Errorf("finish waiting attempt: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit task wait: %w", err)
	}
	return nil
}

// Wake moves a waiting task back to the queue after its external worker
// reports that the expected result is available.
func (s *SQLiteStore) Wake(id int64, now int64) error {
	if _, err := s.db.Exec(`
		UPDATE tasks SET state='queued', next_attempt_at=0, error_code='', error='',
		    message='', updated_at=?, version=version+1
		WHERE id=? AND state='waiting'`, now, id); err != nil {
		return fmt.Errorf("wake waiting task: %w", err)
	}
	return nil
}

// Pause changes queued/running to paused. A running executor is cancelled with a
// pause cause by Manager; the row stays paused while its worker token is being
// released so a quick resume cannot claim the task twice.
func (s *SQLiteStore) Pause(id int64, now int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin task pause: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	t, err := getStoredTask(tx, id)
	if err != nil {
		return err
	}
	if t.State == StatePaused {
		return nil
	}
	if !validTransition(t.State, StatePaused, "") {
		return fmt.Errorf("%w: %s -> paused", ErrInvalidTransition, t.State)
	}
	_, err = tx.Exec(`UPDATE tasks SET state='paused', updated_at=?, version=version+1 WHERE id=?`, now, id)
	if err != nil {
		return fmt.Errorf("pause task: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit task pause: %w", err)
	}
	return nil
}

func (s *SQLiteStore) Resume(id int64, now int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin task resume: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	t, err := getStoredTask(tx, id)
	if err != nil {
		return err
	}
	if t.State == StateQueued {
		return nil
	}
	if !validTransition(t.State, StateQueued, "") {
		return fmt.Errorf("%w: %s -> queued", ErrInvalidTransition, t.State)
	}
	_, err = tx.Exec(`
		UPDATE tasks SET state='queued', next_attempt_at=0, error_code='', error='',
		    updated_at=?, version=version+1 WHERE id=?`, now, id)
	if err != nil {
		return fmt.Errorf("resume task: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit task resume: %w", err)
	}
	return nil
}

// Cancel immediately finishes a queued or paused task and marks a running task
// cancelling; Manager cancels its context and finishes it once the executor
// stops. A terminal task cannot be reopened.
func (s *SQLiteStore) Cancel(id int64, now int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin task cancel: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	t, err := getStoredTask(tx, id)
	if err != nil {
		return err
	}
	switch t.State {
	case StateFinished:
		return fmt.Errorf("任务已结束，不能取消")
	case StateCancelling:
		return nil
	case StateQueued, StateWaiting, StatePaused:
		if err := finishTaskTx(tx, t, t.WorkerToken, OutcomeCancelled, "", "", "已取消", now); err != nil {
			return err
		}
	case StateRunning:
		if !validTransition(t.State, StateCancelling, "") {
			return ErrInvalidTransition
		}
		if _, err := tx.Exec(`UPDATE tasks SET state='cancelling', updated_at=?, version=version+1 WHERE id=?`, now, id); err != nil {
			return fmt.Errorf("mark task cancelling: %w", err)
		}
	default:
		return ErrInvalidTransition
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit task cancel: %w", err)
	}
	return nil
}

// ReleaseAttempt records that an executor stopped because its context was
// cancelled. It never transitions the task; Manager calls SetQueued or Finish
// according to the cancellation cause and the task's current state.
func (s *SQLiteStore) ReleaseAttempt(id int64, token, message string, now int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin release attempt: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	t, err := getStoredTask(tx, id)
	if err != nil {
		return err
	}
	if t.WorkerToken != token {
		return ErrLeaseLost
	}
	if _, err := tx.Exec(`
		UPDATE tasks SET worker_token='', lease_until=0, updated_at=?, version=version+1
		WHERE id=? AND worker_token=?`, now, id, token); err != nil {
		return fmt.Errorf("release task lease: %w", err)
	}
	if _, err := tx.Exec(`
		UPDATE task_attempts SET state='interrupted', message=?, finished_at=?
		WHERE task_id=? AND worker_token=? AND state='running'`, message, now, id, token); err != nil {
		return fmt.Errorf("mark attempt interrupted: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit attempt release: %w", err)
	}
	return nil
}

func (s *SQLiteStore) SetQueued(id int64, nextAt, now int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin requeue task: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	t, err := getStoredTask(tx, id)
	if err != nil {
		return err
	}
	if t.State == StatePaused || t.State == StateCancelling || t.State == StateFinished {
		return nil
	}
	if !validTransition(t.State, StateQueued, "") {
		return fmt.Errorf("%w: %s -> queued", ErrInvalidTransition, t.State)
	}
	_, err = tx.Exec(`
		UPDATE tasks SET state='queued', next_attempt_at=?, worker_token='', lease_until=0,
		    updated_at=?, version=version+1 WHERE id=?`, nextAt, now, id)
	if err != nil {
		return fmt.Errorf("requeue task: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit requeue: %w", err)
	}
	return nil
}

// RecoverExpired returns orphaned running tasks to the queue and finishes
// expired cancelling tasks. It is the crash/lease-expiry safety net.
func (s *SQLiteStore) RecoverExpired(now int64) (int, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, fmt.Errorf("begin task recovery: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	rows, err := tx.Query(`
		SELECT id, state, worker_token FROM tasks
		WHERE state IN ('running','cancelling') AND lease_until>0 AND lease_until<?`, now)
	if err != nil {
		return 0, fmt.Errorf("list expired tasks: %w", err)
	}
	type expired struct {
		id    int64
		state State
		token string
	}
	var list []expired
	for rows.Next() {
		var e expired
		if err := rows.Scan(&e.id, &e.state, &e.token); err != nil {
			_ = rows.Close()
			return 0, fmt.Errorf("scan expired task: %w", err)
		}
		list = append(list, e)
	}
	if err := rows.Close(); err != nil {
		return 0, err
	}
	for _, e := range list {
		if _, err := tx.Exec(`
			UPDATE task_attempts SET state='interrupted', message='任务租约已过期', finished_at=?
			WHERE task_id=? AND worker_token=? AND state='running'`, now, e.id, e.token); err != nil {
			return 0, fmt.Errorf("interrupt expired attempt: %w", err)
		}
		if e.state == StateCancelling {
			_, err = tx.Exec(`
				UPDATE tasks SET state='finished', outcome='cancelled', worker_token='', lease_until=0,
				    finished_at=?, updated_at=?, version=version+1 WHERE id=?`, now, now, e.id)
		} else {
			_, err = tx.Exec(`
				UPDATE tasks SET state='queued', worker_token='', lease_until=0,
				    updated_at=?, version=version+1 WHERE id=?`, now, e.id)
		}
		if err != nil {
			return 0, fmt.Errorf("recover expired task %d: %w", e.id, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit task recovery: %w", err)
	}
	return len(list), nil
}

func (s *SQLiteStore) ListAttempts(taskID int64) ([]Attempt, error) {
	rows, err := s.db.Query(`
		SELECT id, task_id, number, state, error_code, error, message, started_at, finished_at
		FROM task_attempts WHERE task_id=? ORDER BY number DESC, id DESC`, taskID)
	if err != nil {
		return nil, fmt.Errorf("list task attempts: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := make([]Attempt, 0)
	for rows.Next() {
		var a Attempt
		if err := rows.Scan(&a.ID, &a.TaskID, &a.Number, &a.State, &a.ErrorCode, &a.Error, &a.Message, &a.StartedAt, &a.FinishedAt); err != nil {
			return nil, fmt.Errorf("scan task attempt: %w", err)
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *SQLiteStore) ListWorkItems(taskID int64) ([]WorkItem, error) {
	rows, err := s.db.Query(`
		SELECT id, task_id, attempt_id, item_key, state, attempts, next_run_at,
		       result, error, created_at, updated_at, finished_at
		FROM task_work_items WHERE task_id=? ORDER BY id`, taskID)
	if err != nil {
		return nil, fmt.Errorf("list task work items: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := make([]WorkItem, 0)
	for rows.Next() {
		var item WorkItem
		if err := rows.Scan(&item.ID, &item.TaskID, &item.AttemptID, &item.Key, &item.State, &item.Attempts,
			&item.NextRunAt, &item.Result, &item.Error, &item.CreatedAt, &item.UpdatedAt, &item.FinishedAt); err != nil {
			return nil, fmt.Errorf("scan task work item: %w", err)
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// UpsertWorkItem records an optional retryable unit for an execution. The
// unique (task_id, attempt_id, item_key) identity is enforced by this query
// rather than a database constraint because work items are optional.
func (s *SQLiteStore) UpsertWorkItem(taskID, attemptID int64, key string, state WorkItemState, result, errText string, now int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin work item upsert: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var id int64
	err = tx.QueryRow(`
		SELECT id FROM task_work_items
		WHERE task_id=? AND attempt_id=? AND item_key=? LIMIT 1`, taskID, attemptID, key).Scan(&id)
	finished := int64(0)
	if state == WorkItemSucceeded || state == WorkItemFailed || state == WorkItemCancelled {
		finished = now
	}
	switch {
	case errors.Is(err, sql.ErrNoRows):
		_, err = tx.Exec(`
			INSERT INTO task_work_items (task_id, attempt_id, item_key, state, attempts, result, error, created_at, updated_at, finished_at)
			VALUES (?, ?, ?, ?, 1, ?, ?, ?, ?, ?)`,
			taskID, attemptID, key, state, result, errText, now, now, finished)
	case err == nil:
		_, err = tx.Exec(`
			UPDATE task_work_items SET state=?, attempts=attempts+1, result=?, error=?, updated_at=?, finished_at=?
			WHERE id=?`, state, result, errText, now, finished, id)
	default:
		return err
	}
	if err != nil {
		return fmt.Errorf("upsert work item: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit work item: %w", err)
	}
	return nil
}

func attemptStateForOutcome(outcome Outcome) AttemptState {
	switch outcome {
	case OutcomeSucceeded:
		return AttemptSucceeded
	case OutcomePartial:
		return AttemptPartial
	case OutcomeCancelled:
		return AttemptCancelled
	default:
		return AttemptFailed
	}
}

// validTransition is the single transition table for the control plane. It is
// intentionally small: phases and retries are fields, not extra states.
func validTransition(from, to State, outcome Outcome) bool {
	switch from {
	case StateQueued:
		return to == StateRunning || to == StatePaused || to == StateFinished
	case StateRunning:
		return to == StatePaused || to == StateCancelling || to == StateQueued ||
			to == StateWaiting ||
			(to == StateFinished && (outcome == OutcomeSucceeded || outcome == OutcomePartial ||
				outcome == OutcomeFailed || outcome == OutcomeCancelled))
	case StateWaiting:
		return to == StateQueued || to == StatePaused ||
			(to == StateFinished && outcome == OutcomeCancelled)
	case StatePaused:
		return to == StateQueued || (to == StateFinished && outcome == OutcomeCancelled)
	case StateCancelling:
		return to == StateFinished && outcome == OutcomeCancelled
	case StateFinished:
		return false
	default:
		return false
	}
}
