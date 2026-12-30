// Package tasks is the control plane for persistent, user-visible background
// tasks in Muse. Domain packages still own their business results; this package
// owns queueing, leases, retries, cancellation, history and the one state
// machine every task type shares.
package tasks

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// Type identifies which executor handles a task. Types are stable strings so
// they can be stored without a migration when a new executor is registered.
type Type string

const (
	TypeScrape           Type = "scrape"
	TypeTitleTranslation Type = "title_translation"
	TypeActorFill        Type = "actor_fill"
	TypeJavDBSync        Type = "javdb_sync"
	// TypeSubtitle transcribes one favorite's audio with the local
	// faster-whisper worker and runs LLM proofreading/translation. It is only
	// ever queued explicitly by the user; no automatic library-wide pass.
	TypeSubtitle Type = "subtitle"
	// TypeBackup snapshots Muse's application data (database snapshot plus
	// expensive generated assets) to Cloudflare R2 through restic.
	TypeBackup Type = "backup"
)

// SubjectKind names what a task is about. Video-linked tasks carry a real
// video id and are grouped by that favorite in the task center; actor and
// library tasks have no favorite id because they are not about one file.
type SubjectKind string

const (
	SubjectVideo   SubjectKind = "video"
	SubjectActor   SubjectKind = "actor"
	SubjectLibrary SubjectKind = "library"
)

// Trigger explains why a task entered the queue. It never changes execution
// semantics; it is retained for display, filtering and audit history.
type Trigger string

const (
	TriggerManual  Trigger = "manual"
	TriggerStartup Trigger = "startup"
	TriggerWatcher Trigger = "watcher"
	TriggerRule    Trigger = "rule"
	// TriggerSchedule is the periodic backup scheduler.
	TriggerSchedule Trigger = "schedule"
)

// State is the control-plane state. Scan phases and progress text are fields
// on the task, not extra states, so every executor reports progress the same
// way. Retries reuse queued plus NextAttemptAt instead of adding retrying.
type State string

const (
	StateQueued     State = "queued"
	StateRunning    State = "running"
	StateWaiting    State = "waiting"
	StatePaused     State = "paused"
	StateCancelling State = "cancelling"
	StateFinished   State = "finished"
)

// Outcome is set exactly once when a task reaches StateFinished.
type Outcome string

const (
	OutcomeSucceeded Outcome = "succeeded"
	OutcomePartial   Outcome = "partial"
	OutcomeFailed    Outcome = "failed"
	OutcomeCancelled Outcome = "cancelled"
)

// AttemptState is the immutable history of one executor lease.
type AttemptState string

const (
	AttemptRunning     AttemptState = "running"
	AttemptWaiting     AttemptState = "waiting"
	AttemptSucceeded   AttemptState = "succeeded"
	AttemptPartial     AttemptState = "partial"
	AttemptFailed      AttemptState = "failed"
	AttemptRetryable   AttemptState = "retryable"
	AttemptInterrupted AttemptState = "interrupted"
	AttemptCancelled   AttemptState = "cancelled"
)

// WorkItemState is the optional retryable unit inside one attempt.
type WorkItemState string

const (
	WorkItemQueued    WorkItemState = "queued"
	WorkItemRunning   WorkItemState = "running"
	WorkItemSucceeded WorkItemState = "succeeded"
	WorkItemFailed    WorkItemState = "failed"
	WorkItemCancelled WorkItemState = "cancelled"
)

const (
	PriorityLow    = 10
	PriorityNormal = 50
	PriorityHigh   = 80
)

// Progress is the uniform progress contract. Total == 0 means genuinely
// unknown; the UI must not invent a percentage for it.
type Progress struct {
	Done    int    `json:"done"`
	Total   int    `json:"total"`
	Failed  int    `json:"failed"`
	Unit    string `json:"unit,omitempty"`
	Current string `json:"current,omitempty"`
	Message string `json:"message,omitempty"`
}

// Task is the public control-plane record. Payload is deliberately absent:
// it is executor-private data (a force flag, ...) and is only supplied through
// Execution.
type Task struct {
	ID            int64           `json:"id"`
	Type          Type            `json:"type"`
	Title         string          `json:"title"`
	Description   string          `json:"description,omitempty"`
	SubjectKind   SubjectKind     `json:"subjectKind,omitempty"`
	SubjectID     string          `json:"subjectId,omitempty"`
	SubjectTitle  string          `json:"subjectTitle,omitempty"`
	VideoID       int64           `json:"videoId,omitempty"`
	Trigger       Trigger         `json:"trigger"`
	Priority      int             `json:"priority"`
	Executor      string          `json:"executor"`
	State         State           `json:"state"`
	Outcome       Outcome         `json:"outcome,omitempty"`
	Progress      Progress        `json:"progress"`
	Attempts      int             `json:"attempts"`
	MaxAttempts   int             `json:"maxAttempts"`
	NextAttemptAt int64           `json:"nextAttemptAt,omitempty"`
	StartedAt     int64           `json:"startedAt,omitempty"`
	FinishedAt    int64           `json:"finishedAt,omitempty"`
	CreatedAt     int64           `json:"createdAt"`
	UpdatedAt     int64           `json:"updatedAt"`
	ErrorCode     string          `json:"errorCode,omitempty"`
	Error         string          `json:"error,omitempty"`
	BatchID       string          `json:"batchId,omitempty"`
	RetryOf       int64           `json:"retryOf,omitempty"`
	Payload       json.RawMessage `json:"-"`
	DedupeKey     string          `json:"-"`
}

// Attempt is one executor run. A failed retry leaves its attempt behind as
// history; the next run is a new row with the next number.
type Attempt struct {
	ID         int64        `json:"id"`
	TaskID     int64        `json:"taskId"`
	Number     int          `json:"number"`
	State      AttemptState `json:"state"`
	ErrorCode  string       `json:"errorCode,omitempty"`
	Error      string       `json:"error,omitempty"`
	Message    string       `json:"message,omitempty"`
	StartedAt  int64        `json:"startedAt"`
	FinishedAt int64        `json:"finishedAt,omitempty"`
}

// WorkItem is a retryable unit persisted only when an executor needs it to
// survive a crash or report independent progress.
type WorkItem struct {
	ID         int64         `json:"id"`
	TaskID     int64         `json:"taskId"`
	AttemptID  int64         `json:"attemptId"`
	Key        string        `json:"key"`
	State      WorkItemState `json:"state"`
	Attempts   int           `json:"attempts"`
	NextRunAt  int64         `json:"nextRunAt,omitempty"`
	Result     string        `json:"result,omitempty"`
	Error      string        `json:"error,omitempty"`
	CreatedAt  int64         `json:"createdAt"`
	UpdatedAt  int64         `json:"updatedAt"`
	FinishedAt int64         `json:"finishedAt,omitempty"`
}

// NewTask is the write request accepted by Manager.Enqueue. Zero values are
// filled with the defaults below. MaxAttempts is the number of attempts the
// kernel may run before a retryable failure becomes terminal.
type NewTask struct {
	Type         Type
	Title        string
	Description  string
	SubjectKind  SubjectKind
	SubjectID    string
	SubjectTitle string
	VideoID      int64
	Trigger      Trigger
	Priority     int
	BatchID      string
	RetryOf      int64
	Payload      json.RawMessage
	DedupeKey    string
	MaxAttempts  int
}

// Query is the task-center read contract. Keyword matching happens after the
// API hydrates the linked videos so it can search current code/title fields
// without coupling the control-plane schema to domain tables.
type Query struct {
	Types    []Type    `json:"types,omitempty"`
	States   []State   `json:"states,omitempty"`
	Outcomes []Outcome `json:"outcomes,omitempty"`
	Triggers []Trigger `json:"triggers,omitempty"`
	// Statuses is the task center's composite "what is the user waiting for"
	// filter: queued/running/paused/cancelling or a finished outcome
	// (succeeded/partial/failed/cancelled). It is evaluated by the façade so
	// one multi-select can span control states and terminal outcomes.
	Statuses []string `json:"statuses,omitempty"`
	// Retryable keeps only terminal non-succeeded tasks (failed, partial,
	// cancelled), matching the retry action in the task center. Like Statuses,
	// it is a façade-level composite filter rather than a stored column.
	Retryable bool    `json:"retryable,omitempty"`
	VideoIDs  []int64 `json:"videoIds,omitempty"`
	Keyword   string  `json:"keyword,omitempty"`
	Sort      string  `json:"sort,omitempty"`
	Limit     int     `json:"limit,omitempty"`
	Offset    int     `json:"offset,omitempty"`
}

// Page is the paginated task read result. Items are hydrated by the façade
// with their linked favorite before travelling to a transport.
type Page struct {
	Items []Task `json:"items"`
	Total int    `json:"total"`
}

// Result is what an executor returns. Retryable is only meaningful when
// Outcome is failed or partial; the manager decides whether the attempt budget
// permits another queued attempt with backoff.
type Result struct {
	Outcome Outcome
	// Wait parks the task until an external worker completes it. The manager
	// records a waiting attempt and the task is neither claimable nor failed.
	Wait      bool
	ErrorCode string
	Error     string
	Message   string
	Retryable bool
}

// ProgressUpdate is the write-only reporter surface an executor receives. An
// executor never calls Store: Manager validates the worker token and lease
// before every control-plane write.
type ProgressUpdate struct {
	Done    *int
	Total   *int
	Failed  *int
	Unit    string
	Current string
	Message string
	Step    string
}

// Reporter is the executor's only way to publish progress. Executors cannot
// transition task state directly; that remains the manager's responsibility.
type Reporter interface {
	Progress(update ProgressUpdate) error
}

// Execution is the immutable context handed to an executor for one attempt.
type Execution struct {
	Task      Task
	AttemptID int64
	Payload   json.RawMessage
	Worker    string
}

// Executor runs one registered task type.
type Executor interface {
	Run(ctx context.Context, execution Execution, reporter Reporter) Result
}

// Validate checks the invariants the store and state machine rely on.
func (t Task) Validate() error {
	if strings.TrimSpace(string(t.Type)) == "" {
		return fmt.Errorf("task type is required")
	}
	if strings.TrimSpace(t.Title) == "" {
		return fmt.Errorf("task title is required")
	}
	if !validTrigger(t.Trigger) {
		return fmt.Errorf("unknown trigger %q", t.Trigger)
	}
	if t.MaxAttempts < 1 {
		return fmt.Errorf("max attempts must be positive")
	}
	return nil
}

// Validate checks a new task request after defaults have been applied.
func (n NewTask) Validate() error {
	if strings.TrimSpace(string(n.Type)) == "" {
		return fmt.Errorf("task type is required")
	}
	if strings.TrimSpace(n.Title) == "" {
		return fmt.Errorf("task title is required")
	}
	if !validTrigger(n.Trigger) {
		return fmt.Errorf("unknown trigger %q", n.Trigger)
	}
	if n.SubjectKind != "" && !validSubjectKind(n.SubjectKind) {
		return fmt.Errorf("unknown subject kind %q", n.SubjectKind)
	}
	if n.MaxAttempts < 1 {
		return fmt.Errorf("max attempts must be positive")
	}
	if len(n.Payload) > 0 && !json.Valid(n.Payload) {
		return fmt.Errorf("task payload is not valid JSON")
	}
	return nil
}

func validTrigger(trigger Trigger) bool {
	switch trigger {
	case TriggerManual, TriggerStartup, TriggerWatcher, TriggerRule, TriggerSchedule:
		return true
	default:
		return false
	}
}

func validSubjectKind(kind SubjectKind) bool {
	switch kind {
	case SubjectVideo, SubjectActor, SubjectLibrary:
		return true
	default:
		return false
	}
}
