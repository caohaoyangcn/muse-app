package taskexec

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"muse-app/backend/subtitle"
	"muse-app/backend/tasks"
)

// SubtitleService is the subtitle pipeline surface the executor drives.
type SubtitleService interface {
	RunTask(ctx context.Context, videoID int64, reporter subtitle.Reporter) subtitle.RunResult
	RunBackfillTask(ctx context.Context, videoID int64, reporter subtitle.Reporter) subtitle.RunResult
	MarkPaused(videoID int64)
	MarkCancelled(videoID int64)
}

// SubtitleExecutor adapts the subtitle pipeline to the unified task kernel. A
// subtitle task is pausable (the GPU process is killed on pause), retryable on
// transient failures, and reports per-chunk progress to the task center.
type SubtitleExecutor struct {
	Subs SubtitleService
}

type subtitleReporter struct{ r tasks.Reporter }

func (a subtitleReporter) Progress(done, total int, unit, step, message, current string) error {
	d, t := done, total
	return a.r.Progress(tasks.ProgressUpdate{
		Done:    &d,
		Total:   &t,
		Unit:    unit,
		Step:    step,
		Message: message,
		Current: current,
	})
}

// Run executes one subtitle attempt.
func (e *SubtitleExecutor) Run(ctx context.Context, execution tasks.Execution, reporter tasks.Reporter) tasks.Result {
	videoID := execution.Task.VideoID
	if videoID <= 0 {
		return tasks.Result{
			Outcome:   tasks.OutcomeFailed,
			ErrorCode: "subtitle_invalid",
			Error:     "任务缺少影片",
			Message:   "字幕任务无效",
		}
	}
	var payload struct {
		Mode string `json:"mode"`
	}
	_ = json.Unmarshal(execution.Task.Payload, &payload)
	run := e.Subs.RunTask
	if payload.Mode == "backfill" {
		run = e.Subs.RunBackfillTask
	}
	result := run(ctx, videoID, subtitleReporter{r: reporter})
	if ctx.Err() != nil {
		// The kernel records the pause/cancel/shutdown transition; the domain
		// row only needs to reflect what the user will see.
		switch {
		case tasks.IsPause(ctx):
			e.Subs.MarkPaused(videoID)
		case tasks.IsCancel(ctx):
			e.Subs.MarkCancelled(videoID)
		}
		return tasks.Result{}
	}
	switch result.Outcome {
	case subtitle.OutcomeSucceeded:
		return tasks.Result{Outcome: tasks.OutcomeSucceeded, Message: result.Message}
	case subtitle.OutcomePartial:
		return tasks.Result{
			Outcome:   tasks.OutcomePartial,
			ErrorCode: result.ErrorCode,
			Error:     result.Error,
			Message:   result.Message,
		}
	case subtitle.OutcomeCancelled:
		e.Subs.MarkCancelled(videoID)
		return tasks.Result{Outcome: tasks.OutcomeCancelled, Message: "已取消"}
	default:
		return tasks.Result{
			Outcome:   tasks.OutcomeFailed,
			ErrorCode: result.ErrorCode,
			Error:     result.Error,
			Message:   result.Message,
			Retryable: result.Retryable,
		}
	}
}

// subtitleConcurrency is how many subtitle tasks may run at once. Audio
// extraction (disk-bound, up to several minutes on a slow drive), LLM batches
// (network) and GPU transcription barely share resources, so several tasks
// overlap their phases and keep the GPU fed. It matches asrPoolMaxWorkers (5)
// so all loaded turbo workers can transcribe at the same time; tasks beyond the
// pool cap wait for a free worker instead of competing for GPU memory.
const subtitleConcurrency = 5

// RegisterSubtitle registers the subtitle executor.
func RegisterSubtitle(manager *tasks.Manager, svc SubtitleService) error {
	if svc == nil {
		return nil
	}
	return manager.Register(tasks.ExecutorSpec{
		Type:        tasks.TypeSubtitle,
		Name:        "subtitle-worker",
		Executor:    &SubtitleExecutor{Subs: svc},
		Concurrency: subtitleConcurrency,
		Lease:       2 * time.Minute,
		Pausable:    true,
		ResourceKey: subtitleSourceDrive,
	})
}

// subtitleSourceDrive is the scheduler resource key for subtitle tasks: two
// concurrent tasks should read different source disks whenever the queue allows
// it. When every claimable task shares a busy disk the scheduler still runs
// them, and the subtitle service serializes their audio extraction per volume
// so one drive is never split between two ffmpeg processes. Older tasks
// without the hint return an empty key and keep plain FIFO ordering.
func subtitleSourceDrive(task tasks.Task) string {
	var payload struct {
		SourceDrive string `json:"sourceDrive"`
	}
	if err := json.Unmarshal(task.Payload, &payload); err != nil {
		return ""
	}
	return strings.ToUpper(strings.TrimSpace(payload.SourceDrive))
}
