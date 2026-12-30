// Package backup owns Muse's Cloudflare R2 backup feature. It prepares a
// curated, sanitized snapshot of the application data in a local staging
// directory and hands it to the bundled restic CLI (S3-compatible backend,
// password-less repository mode). The same package restores a snapshot into a
// staging directory, verifies it against the manifest and applies it either as
// an exported data directory or as a pending replacement processed before the
// database opens on the next launch.
//
// Muse remains the owner of *what* is backed up: restic handles content
// chunking, compression, snapshots, retention and transport. The backup does
// not include source videos, generated caches or credentials.
package backup

import (
	"errors"
	"strings"
)

const (
	// FormatVersion identifies the manifest stored inside a restic snapshot.
	FormatVersion = "muse-restic/1"
	// DefaultRetention is how many snapshots restic keeps (forget --keep-last).
	DefaultRetention = 7
	// DefaultIntervalHours is the default automatic backup interval.
	DefaultIntervalHours = 24
	// MinResticMajor/MinResticMinor is the lowest restic version supporting
	// --insecure-no-password (0.17.0).
	MinResticMajor = 0
	MinResticMinor = 17

	// Target kinds. "r2" uses the restic S3 backend; "local" writes a
	// self-contained zip file into a user-chosen folder.
	TargetKindR2    = "r2"
	TargetKindLocal = "local"
)

// AllowedIntervalHours lists the schedule choices the settings page offers.
var AllowedIntervalHours = []int{6, 24, 72, 168}

// Run statuses stored in backup_runs.
const (
	RunRunning   = "running"
	RunSucceeded = "succeeded"
	RunFailed    = "failed"
	RunCancelled = "cancelled"
)

// Restore phases exposed to the restore wizard.
const (
	PhaseIdle        = "idle"
	PhaseDownloading = "downloading"
	PhaseVerifying   = "verifying"
	PhaseReady       = "ready"
	PhaseDone        = "done"
	PhaseError       = "error"
	PhaseCancelled   = "cancelled"
)

// TargetView is the read model of the configured R2 target. It never carries
// the Secret Access Key; HasSecret reports whether one is stored.
type TargetView struct {
	Kind        string `json:"kind"`
	Name        string `json:"name"`
	LocalPath   string `json:"localPath"`
	AccountID   string `json:"accountId"`
	Bucket      string `json:"bucket"`
	Prefix      string `json:"prefix"`
	AccessKeyID string `json:"accessKeyId"`
	HasSecret   bool   `json:"hasSecret"`
	// Endpoint is the derived restic repository URL for this device.
	Endpoint string `json:"endpoint"`
}

// TargetInput is the settings-form payload. An empty SecretAccessKey keeps the
// previously saved secret, so the target can be edited without re-entering it.
type TargetInput struct {
	Kind            string `json:"kind"`
	Name            string `json:"name"`
	LocalPath       string `json:"localPath"`
	AccountID       string `json:"accountId"`
	Bucket          string `json:"bucket"`
	Prefix          string `json:"prefix"`
	AccessKeyID     string `json:"accessKeyId"`
	SecretAccessKey string `json:"secretAccessKey"`
}

// ResticInfo reports whether the bundled restic binary can be used.
type ResticInfo struct {
	Available bool   `json:"available"`
	Version   string `json:"version"`
	Path      string `json:"path"`
	Error     string `json:"error"`
}

// Run is one recorded backup attempt.
type Run struct {
	ID         int64  `json:"id"`
	SnapshotID string `json:"snapshotId"`
	Trigger    string `json:"trigger"`
	Status     string `json:"status"`
	StartedAt  int64  `json:"startedAt"`
	FinishedAt int64  `json:"finishedAt"`
	AddedBytes int64  `json:"addedBytes"`
	FileCount  int    `json:"fileCount"`
	ErrorCode  string `json:"errorCode"`
	Error      string `json:"error"`
}

// ActiveTask is the live progress of a queued/running backup task.
type ActiveTask struct {
	TaskID  int64   `json:"taskId"`
	State   string  `json:"state"`
	Percent float64 `json:"percent"`
	Done    int     `json:"done"`
	Total   int     `json:"total"`
	Unit    string  `json:"unit"`
	Step    string  `json:"step"`
	Message string  `json:"message"`
}

// ScopeCategory reports the current size of one backed-up category so the
// settings page can show what will be uploaded.
type ScopeCategory struct {
	Key   string `json:"key"`
	Count int    `json:"count"`
	Bytes int64  `json:"bytes"`
}

// State is the settings page read model.
type State struct {
	Enabled        bool            `json:"enabled"`
	IntervalHours  int             `json:"intervalHours"`
	Target         *TargetView     `json:"target"`
	DeviceID       string          `json:"deviceId"`
	DeviceName     string          `json:"deviceName"`
	Restic         ResticInfo      `json:"restic"`
	LastSuccessAt  int64           `json:"lastSuccessAt"`
	NextRunAt      int64           `json:"nextRunAt"`
	LastTestAt     int64           `json:"lastTestAt"`
	LastTestError  string          `json:"lastTestError"`
	RetentionCount int             `json:"retentionCount"`
	Runs           []Run           `json:"runs"`
	Active         *ActiveTask     `json:"active"`
	Scope          []ScopeCategory `json:"scope"`
}

// TestResult is the connection check shown in the target dialog.
type TestResult struct {
	OK        bool   `json:"ok"`
	LatencyMs int64  `json:"latencyMs"`
	Error     string `json:"error"`
}

// Snapshot is one restic snapshot as shown in the restore wizard.
type Snapshot struct {
	ID       string   `json:"id"`
	ShortID  string   `json:"shortId"`
	Time     int64    `json:"time"`
	Hostname string   `json:"hostname"`
	Kind     string   `json:"kind"`
	Tags     []string `json:"tags"`
	// SizeBytes is the zip file size for local-folder snapshots; restic
	// snapshots leave it 0 because the repository size is not per-snapshot.
	SizeBytes int64 `json:"sizeBytes"`
}

// RestoreState is the live restore-wizard state.
type RestoreState struct {
	Running         bool    `json:"running"`
	SnapshotID      string  `json:"snapshotId"`
	Phase           string  `json:"phase"`
	Percent         float64 `json:"percent"`
	FilesDone       int     `json:"filesDone"`
	FilesTotal      int     `json:"filesTotal"`
	BytesDone       int64   `json:"bytesDone"`
	BytesTotal      int64   `json:"bytesTotal"`
	Error           string  `json:"error"`
	Mode            string  `json:"mode"`
	ResultDir       string  `json:"resultDir"`
	RestartRequired bool    `json:"restartRequired"`
	Ready           bool    `json:"ready"`
}

// RestoreRequest selects how a verified restore is applied.
type RestoreRequest struct {
	Mode           string `json:"mode"` // export | replace
	Destination    string `json:"destination"`
	PauseSubtitles bool   `json:"pauseSubtitles"`
}

// RunResult is the domain outcome of one backup attempt, mirrored to the task
// kernel by taskexec.BackupExecutor.
type RunResult struct {
	Outcome   string // succeeded | failed | cancelled
	ErrorCode string
	Error     string
	Message   string
	Retryable bool
}

// ProgressFunc is the narrow progress surface the task executor hands to
// Service.RunTask.
type ProgressFunc func(done, total int, unit, step, message string)

// Errors surfaced to callers.
var (
	ErrNotConfigured   = errors.New("尚未配置备份目标")
	ErrSecretRequired  = errors.New("请填写 Secret Access Key")
	ErrNoActiveRestore = errors.New("没有进行中的恢复")
)

// validInterval reports whether hours is one of the offered schedule choices.
func validInterval(hours int) bool {
	for _, allowed := range AllowedIntervalHours {
		if hours == allowed {
			return true
		}
	}
	return false
}

// normalizeInterval coerces unknown values back to the default.
func normalizeInterval(hours int) int {
	if validInterval(hours) {
		return hours
	}
	return DefaultIntervalHours
}

// normalizePrefix trims slashes and whitespace so the repository path is
// stable and cannot escape the bucket path.
func normalizePrefix(raw string) string {
	prefix := strings.TrimSpace(raw)
	prefix = strings.ReplaceAll(prefix, "\\", "/")
	prefix = strings.Trim(prefix, "/")
	for strings.Contains(prefix, "//") {
		prefix = strings.ReplaceAll(prefix, "//", "/")
	}
	return prefix
}
