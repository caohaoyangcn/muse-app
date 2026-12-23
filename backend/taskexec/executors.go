// Package taskexec adapts the domain services to the unified task kernel.
//
// Each executor owns exactly one task type. It receives a claimed attempt,
// calls one domain operation, and returns an outcome. It never writes task
// state directly; progress goes through the reporter and the kernel records
// every transition, retry and history row.
package taskexec

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"muse-app/backend/jav"
	"muse-app/backend/javdb"
	"muse-app/backend/tasks"
)

// JavService is the subset of jav.Service used by the metadata executors.
type JavService interface {
	PrepareScrapeTask(videoID int64, force bool) error
	RunScrapeTask(ctx context.Context, videoID int64, force bool) jav.ScrapeRunResult
	RunTitleTranslationTask(ctx context.Context, videoID int64) jav.TitleTranslationRunResult
	RunActorFillTask(ctx context.Context, name string) jav.ActorFillRunResult
}

// Enqueuer lets an executor schedule a follow-up task (a successful scrape can
// enqueue title translation). It is optional; nil simply skips the follow-up.
type Enqueuer interface {
	Enqueue(req tasks.NewTask) (tasks.Task, bool, error)
}

// JavDBService is the extension-backed part of the JavDB data pipeline.
type JavDBService interface {
	RunTask(ctx context.Context, videoID, taskID int64, code string) javdb.RunResult
}

// RegisterAll registers the three built-in metadata executors and their resource
// pools.
// The concurrency numbers mirror the domain services' former worker counts.
func RegisterAll(manager *tasks.Manager, javSvc JavService) error {
	if javSvc == nil {
		return nil
	}
	specs := []tasks.ExecutorSpec{
		{
			Type:        tasks.TypeScrape,
			Name:        "scrape-worker",
			Executor:    &ScrapeExecutor{Jav: javSvc, Enqueuer: manager},
			Concurrency: 2,
		},
		tasks.ExecutorSpec{
			Type:        tasks.TypeTitleTranslation,
			Name:        "title-translator",
			Executor:    &TitleTranslationExecutor{Jav: javSvc},
			Concurrency: 5,
		},
		tasks.ExecutorSpec{
			Type:        tasks.TypeActorFill,
			Name:        "actor-profile",
			Executor:    &ActorFillExecutor{Jav: javSvc},
			Concurrency: 1,
		},
	}
	for _, spec := range specs {
		if err := manager.Register(spec); err != nil {
			return err
		}
	}
	return nil
}

// RegisterJavDB registers the browser-extension collection executor. It is a
// separate call because the JavDB service depends on the LLM client that is
// assembled after the metadata executors.
func RegisterJavDB(manager *tasks.Manager, svc JavDBService) error {
	if svc == nil {
		return nil
	}
	return manager.Register(tasks.ExecutorSpec{
		Type:        tasks.TypeJavDBSync,
		Name:        "javdb-extension",
		Executor:    &JavDBExecutor{JavDB: svc},
		Concurrency: 2,
		Lease:       30 * time.Second,
		Pausable:    true,
	})
}

// JavDBExecutor turns the extension result into the final snapshot. The fast
// path parks the task when the browser has not answered yet.
type JavDBExecutor struct {
	JavDB JavDBService
}

func (e *JavDBExecutor) Run(ctx context.Context, execution tasks.Execution, reporter tasks.Reporter) tasks.Result {
	var payload struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal(execution.Payload, &payload)
	if payload.Code == "" {
		return tasks.Result{
			Outcome:   tasks.OutcomeFailed,
			ErrorCode: javdb.ErrorParse,
			Error:     "任务缺少番号",
			Message:   "JavDB 同步任务无效",
		}
	}
	_ = reporter.Progress(tasks.ProgressUpdate{
		Done: intPtr(0), Total: intPtr(1), Unit: "部", Step: "等待浏览器扩展", Message: "准备同步 JavDB 数据",
	})
	result := e.JavDB.RunTask(ctx, execution.Task.VideoID, execution.Task.ID, payload.Code)
	if ctx.Err() != nil {
		return tasks.Result{}
	}
	if result.Wait {
		return tasks.Result{
			Wait:      true,
			ErrorCode: result.ErrorCode,
			Error:     result.Error,
			Message:   firstNonEmpty(result.Message, "等待浏览器扩展"),
		}
	}
	if result.Outcome == javdb.RunCancelled {
		return tasks.Result{Outcome: tasks.OutcomeCancelled, Message: result.Message}
	}
	if result.Outcome == javdb.RunFailed {
		return tasks.Result{
			Outcome:   tasks.OutcomeFailed,
			ErrorCode: result.ErrorCode,
			Error:     firstNonEmpty(result.Error, result.Message),
			Message:   result.Message,
			Retryable: result.Retryable,
		}
	}
	done, total := 1, 1
	_ = reporter.Progress(tasks.ProgressUpdate{
		Done: &done, Total: &total, Unit: "部", Step: "保存评分与评论", Message: result.Message,
	})
	return tasks.Result{Outcome: tasks.OutcomeSucceeded, Message: result.Message}
}

// ScrapeExecutor handles one metadata scrape for one favorite.
type ScrapeExecutor struct {
	Jav      JavService
	Enqueuer Enqueuer
}

func (e *ScrapeExecutor) Run(ctx context.Context, execution tasks.Execution, reporter tasks.Reporter) tasks.Result {
	var payload struct {
		Force bool `json:"force"`
	}
	_ = json.Unmarshal(execution.Payload, &payload)
	_ = reporter.Progress(tasks.ProgressUpdate{
		Done: intPtr(0), Total: intPtr(3), Unit: "步", Step: "准备刮削请求",
	})
	if err := e.Jav.PrepareScrapeTask(execution.Task.VideoID, payload.Force); err != nil {
		return tasks.Result{
			Outcome:   tasks.OutcomeFailed,
			ErrorCode: jav.ErrorDatabase,
			Error:     err.Error(),
			Message:   "无法准备刮削任务",
			Retryable: true,
		}
	}
	result := e.Jav.RunScrapeTask(ctx, execution.Task.VideoID, payload.Force)
	if ctx.Err() != nil {
		return tasks.Result{}
	}
	if result.Outcome == "failed" {
		return tasks.Result{
			Outcome:   tasks.OutcomeFailed,
			ErrorCode: result.ErrorCode,
			Error:     firstNonEmpty(result.Error, result.Message),
			Message:   result.Message,
			Retryable: result.Retryable,
		}
	}
	if result.Outcome == "cancelled" {
		return tasks.Result{Outcome: tasks.OutcomeCancelled, Message: result.Message}
	}
	done, total := 3, 3
	_ = reporter.Progress(tasks.ProgressUpdate{
		Done: &done, Total: &total, Unit: "步", Step: "写入收藏库", Message: result.Message,
	})
	if result.AutoTranslate && e.Enqueuer != nil && execution.Task.VideoID > 0 {
		_, _, _ = e.Enqueuer.Enqueue(tasks.NewTask{
			Type:         tasks.TypeTitleTranslation,
			Title:        "翻译中文片名",
			Description:  "刮削完成后自动翻译影片标题",
			SubjectKind:  tasks.SubjectVideo,
			SubjectID:    fmt.Sprintf("%d", execution.Task.VideoID),
			SubjectTitle: execution.Task.SubjectTitle,
			VideoID:      execution.Task.VideoID,
			Trigger:      tasks.TriggerRule,
			DedupeKey:    fmt.Sprintf("title_translation:%d", execution.Task.VideoID),
		})
	}
	return tasks.Result{Outcome: tasks.OutcomeSucceeded, Message: result.Message}
}

// TitleTranslationExecutor translates one favorite's scraped title.
type TitleTranslationExecutor struct {
	Jav JavService
}

func (e *TitleTranslationExecutor) Run(ctx context.Context, execution tasks.Execution, reporter tasks.Reporter) tasks.Result {
	_ = reporter.Progress(tasks.ProgressUpdate{
		Done: intPtr(0), Total: intPtr(1), Unit: "条", Step: "调用翻译接口",
	})
	result := e.Jav.RunTitleTranslationTask(ctx, execution.Task.VideoID)
	if ctx.Err() != nil {
		return tasks.Result{}
	}
	if !result.Succeeded {
		return tasks.Result{
			Outcome:   tasks.OutcomeFailed,
			ErrorCode: result.ErrorCode,
			Error:     firstNonEmpty(result.Error, result.Message),
			Message:   result.Message,
			Retryable: result.Retryable,
		}
	}
	done, total := 1, 1
	_ = reporter.Progress(tasks.ProgressUpdate{Done: &done, Total: &total, Unit: "条", Step: "写入中文译名", Message: result.Message})
	return tasks.Result{Outcome: tasks.OutcomeSucceeded, Message: result.Message}
}

// ActorFillExecutor resolves one actor profile; the actor name is the subject.
type ActorFillExecutor struct {
	Jav JavService
}

func (e *ActorFillExecutor) Run(ctx context.Context, execution tasks.Execution, reporter tasks.Reporter) tasks.Result {
	name := execution.Task.SubjectID
	_ = reporter.Progress(tasks.ProgressUpdate{
		Done: intPtr(0), Total: intPtr(1), Unit: "位", Step: "查询演员资料",
	})
	result := e.Jav.RunActorFillTask(ctx, name)
	if ctx.Err() != nil {
		return tasks.Result{}
	}
	if result.NotFound {
		done, total := 1, 1
		_ = reporter.Progress(tasks.ProgressUpdate{Done: &done, Total: &total, Unit: "位", Message: result.Message})
		return tasks.Result{
			Outcome:   tasks.OutcomeSucceeded,
			ErrorCode: jav.ErrorNotFound,
			Message:   result.Message,
		}
	}
	if !result.Succeeded {
		return tasks.Result{
			Outcome:   tasks.OutcomeFailed,
			ErrorCode: result.ErrorCode,
			Error:     firstNonEmpty(result.Error, result.Message),
			Message:   result.Message,
			Retryable: result.Retryable,
		}
	}
	done, total := 1, 1
	_ = reporter.Progress(tasks.ProgressUpdate{Done: &done, Total: &total, Unit: "位", Message: result.Message})
	return tasks.Result{Outcome: tasks.OutcomeSucceeded, Message: result.Message}
}

func intPtr(value int) *int { return &value }

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}
