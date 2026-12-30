package taskexec

import (
	"context"
	"time"

	"muse-app/backend/backup"
	"muse-app/backend/tasks"
)

// BackupService is the backup surface the executor drives. RunTask returns a
// domain result; progress is forwarded through the callback to the kernel.
type BackupService interface {
	RunTask(ctx context.Context, trigger string, report backup.ProgressFunc) backup.RunResult
}

// BackupExecutor adapts the R2 restic backup service to the unified task
// kernel. One backup runs at a time; cancellation kills the restic subprocess
// and never commits a partial snapshot.
type BackupExecutor struct {
	Backup BackupService
}

// Run executes one backup attempt.
func (e *BackupExecutor) Run(ctx context.Context, execution tasks.Execution, reporter tasks.Reporter) tasks.Result {
	trigger := "manual"
	if execution.Task.Trigger == tasks.TriggerSchedule {
		trigger = "schedule"
	}
	result := e.Backup.RunTask(ctx, trigger, func(done, total int, unit, step, message string) {
		d, t := done, total
		_ = reporter.Progress(tasks.ProgressUpdate{
			Done:    &d,
			Total:   &t,
			Unit:    unit,
			Step:    step,
			Message: message,
		})
	})
	if ctx.Err() != nil {
		return tasks.Result{}
	}
	switch result.Outcome {
	case "succeeded":
		return tasks.Result{Outcome: tasks.OutcomeSucceeded, Message: result.Message}
	case "cancelled":
		return tasks.Result{Outcome: tasks.OutcomeCancelled, Message: result.Message}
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

// RegisterBackup registers the backup executor with concurrency 1 so two
// backups can never race on the same staging directory or repository lock.
func RegisterBackup(manager *tasks.Manager, svc BackupService) error {
	if svc == nil || manager == nil {
		return nil
	}
	return manager.Register(tasks.ExecutorSpec{
		Type:        tasks.TypeBackup,
		Name:        "backup-worker",
		Executor:    &BackupExecutor{Backup: svc},
		Concurrency: 1,
		Lease:       10 * time.Minute,
	})
}
