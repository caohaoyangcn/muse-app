// Package javdb stores JavDB rating/comment snapshots collected by the
// browser extension. Muse never talks to JavDB itself and never stores the
// browser's JavDB cookies; the extension holds the session and writes only the
// completed page data to the paired loopback endpoint.
package javdb

const (
	JobWaiting       = "waiting"
	JobLoginRequired = "login_required"
	JobResultReady   = "result_ready"
	JobSucceeded     = "succeeded"
	JobFailed        = "failed"

	ResultOK           = "ok"
	ResultAuthRequired = "auth_required"
	ResultBlocked      = "blocked"
	ResultNotFound     = "not_found"
	ResultError        = "error"

	CommentsPending  = "pending"
	CommentsReady    = "ready"
	CommentsEmpty    = "empty"
	CommentsFiltered = "filtered_empty"
	CommentsDisabled = "disabled"
	CommentsFailed   = "failed"
	CommentsLogin    = "login_required"
	CommentsBlocked  = "blocked"

	ErrorWaitingExtension = "waiting_extension"
	ErrorLoginRequired    = "login_required"
	ErrorBlocked          = "blocked"
	ErrorNotFound         = "not_found"
	ErrorNetwork          = "network"
	ErrorParse            = "parse"
	ErrorDatabase         = "database"
	ErrorDisabled         = "disabled"

	RunSucceeded = "succeeded"
	RunFailed    = "failed"
	RunCancelled = "cancelled"
)

// Candidate is one review as rendered by JavDB. UsefulCount is zero when the
// site did not expose a helpfulness counter; the extension preserves page
// order in that case.
type Candidate struct {
	Author      string `json:"author"`
	Content     string `json:"content"`
	UsefulCount int    `json:"usefulCount"`
	PostedAt    string `json:"postedAt"`
}

// Comment is one stored, relevant review. Original wording is preserved.
type Comment struct {
	Author      string `json:"author"`
	Content     string `json:"content"`
	UsefulCount int    `json:"usefulCount"`
	PostedAt    string `json:"postedAt"`
}

// Submission is the extension's result for one queued video. Rating is zero
// when the page did not provide one. The backend owns relevance filtering and
// choosing the final five comments.
type Submission struct {
	VideoID        int64       `json:"videoId"`
	Code           string      `json:"code"`
	Result         string      `json:"result"`
	Rating         float64     `json:"rating"`
	RatingCount    int         `json:"ratingCount"`
	Candidates     []Candidate `json:"candidates"`
	CandidateCount int         `json:"candidateCount"`
	ErrorCode      string      `json:"errorCode"`
	Message        string      `json:"message"`
}

// Visit is the extension's result for a JavDB detail page the user has
// actually opened. The page is the source of the code; Muse matches it against
// the library instead of asking the extension to search JavDB for a queued
// movie.
type Visit struct {
	Code           string      `json:"code"`
	Result         string      `json:"result"`
	Rating         float64     `json:"rating"`
	RatingCount    int         `json:"ratingCount"`
	Candidates     []Candidate `json:"candidates"`
	CandidateCount int         `json:"candidateCount"`
	ErrorCode      string      `json:"errorCode"`
	Message        string      `json:"message"`
}

// Job is one pending extension fetch. TaskID links it to the unified task
// center task that owns its state and retry history.
type Job struct {
	VideoID     int64  `json:"videoId"`
	TaskID      int64  `json:"taskId"`
	Code        string `json:"code"`
	Status      string `json:"status"`
	Active      bool   `json:"-"`
	RequestedAt int64  `json:"requestedAt"`
	UpdatedAt   int64  `json:"updatedAt"`
}

// Snapshot is the complete read model for the detail page. It combines the
// last successful snapshot with the current job so the UI can keep showing old
// data while explaining why a refresh is waiting or failed.
type Snapshot struct {
	VideoID           int64     `json:"videoId"`
	Code              string    `json:"code"`
	Rating            float64   `json:"rating"`
	RatingCount       int       `json:"ratingCount"`
	RatingSyncedAt    int64     `json:"ratingSyncedAt"`
	SyncStatus        string    `json:"syncStatus"`
	Waiting           bool      `json:"waiting"`
	CommentsStatus    string    `json:"commentsStatus"`
	CommentsSyncedAt  int64     `json:"commentsSyncedAt"`
	CandidatesChecked int       `json:"candidatesChecked"`
	LLMUsed           bool      `json:"llmUsed"`
	LLMFallback       bool      `json:"llmFallback"`
	ErrorCode         string    `json:"errorCode"`
	ErrorMessage      string    `json:"errorMessage"`
	Comments          []Comment `json:"comments"`
	RequestedAt       int64     `json:"requestedAt"`
	UpdatedAt         int64     `json:"updatedAt"`
}

// Rating is the small projection attached to every library card.
type Rating struct {
	Value float64
	Count int
}

// ExtensionStatus describes the most recent extension heartbeat. Paired stays
// true after the live 90-second presence window ends (and across restarts,
// via settings.ExtensionPresence) so the UI can say "已配对但当前离线" rather
// than "从未配对".
type ExtensionStatus struct {
	Paired     bool   `json:"paired"`
	Connected  bool   `json:"connected"`
	LoggedIn   bool   `json:"loggedIn"`
	LastSeenAt int64  `json:"lastSeenAt"`
	Version    string `json:"version"`
}

// RunResult is the adapter result consumed by the task executor.
type RunResult struct {
	Outcome   string
	Wait      bool
	ErrorCode string
	Error     string
	Message   string
	Retryable bool
}
