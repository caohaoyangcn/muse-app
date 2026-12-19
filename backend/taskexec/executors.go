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

	"muse-app/backend/jav"
	"muse-app/backend/tasks"
	"muse-app/backend/video"
)

// VideoService is the subset of video.Service used by the video executors.
type VideoService interface {
	CheckVideoFileTask(ctx context.Context, videoID int64) video.FileCheckTaskResult
	FingerprintVideoTask(ctx context.Context, videoID int64) video.FingerprintTaskResult
	ExecuteHighlightTask(ctx context.Context, id int64) video.HighlightTaskResult
	FinishHighlightAsCancelled(id int64)
}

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

// RegisterAll registers the six built-in executors and their resource pools.
// The concurrency numbers mirror the domain services' former worker counts.
func RegisterAll(manager *tasks.Manager, videos VideoService, javSvc JavService) error {
	if videos == nil {
		return fmt.Errorf("video service is required")
	}
	specs := []tasks.ExecutorSpec{
		{
			Type:        tasks.TypeContentScan,
			Name:        "content-scan",
			Executor:    &ContentScanExecutor{Videos: videos},
			Concurrency: 2,
			Pausable:    true,
		},
		{
			Type:        tasks.TypeFileScan,
			Name:        "file-scan",
			Executor:    &FileScanExecutor{Videos: videos},
			Concurrency: 4,
		},
		{
			Type:        tasks.TypeHighlight,
			Name:        "highlight-worker",
			Executor:    &HighlightExecutor{Videos: videos},
			Concurrency: 1,
			Pausable:    true,
		},
	}
	if javSvc != nil {
		specs = append(specs,
			tasks.ExecutorSpec{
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
		)
	}
	for _, spec := range specs {
		if err := manager.Register(spec); err != nil {
			return err
		}
	}
	return nil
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

// ContentScanExecutor fingerprints one local favorite.
type ContentScanExecutor struct {
	Videos VideoService
}

func (e *ContentScanExecutor) Run(ctx context.Context, execution tasks.Execution, reporter tasks.Reporter) tasks.Result {
	_ = reporter.Progress(tasks.ProgressUpdate{
		Done: intPtr(0), Total: intPtr(1), Unit: "个文件", Step: "读取文件信息",
	})
	result := e.Videos.FingerprintVideoTask(ctx, execution.Task.VideoID)
	if ctx.Err() != nil {
		return tasks.Result{}
	}
	if result.Status == "failed" {
		return tasks.Result{
			Outcome:   tasks.OutcomeFailed,
			ErrorCode: "fingerprint_failed",
			Error:     firstNonEmpty(result.Error, result.Message),
			Message:   result.Message,
			Retryable: result.Retryable,
		}
	}
	done, total := 1, 1
	_ = reporter.Progress(tasks.ProgressUpdate{Done: &done, Total: &total, Unit: "个文件", Step: "写入指纹记录", Message: result.Message})
	if result.Retryable {
		return tasks.Result{Outcome: tasks.OutcomePartial, Message: result.Message, Retryable: true}
	}
	return tasks.Result{Outcome: tasks.OutcomeSucceeded, Message: result.Message}
}

// FileScanExecutor checks one favorite's source-file state.
type FileScanExecutor struct {
	Videos VideoService
}

func (e *FileScanExecutor) Run(ctx context.Context, execution tasks.Execution, reporter tasks.Reporter) tasks.Result {
	_ = reporter.Progress(tasks.ProgressUpdate{
		Done: intPtr(0), Total: intPtr(1), Unit: "个文件", Step: "检查源文件",
	})
	result := e.Videos.CheckVideoFileTask(ctx, execution.Task.VideoID)
	if ctx.Err() != nil {
		return tasks.Result{}
	}
	if result.Status == "failed" {
		return tasks.Result{
			Outcome:   tasks.OutcomeFailed,
			ErrorCode: "file_check_failed",
			Error:     firstNonEmpty(result.Error, result.Message),
			Message:   result.Message,
			Retryable: result.Retryable,
		}
	}
	done, total := 1, 1
	_ = reporter.Progress(tasks.ProgressUpdate{Done: &done, Total: &total, Unit: "个文件", Step: "更新可用状态", Message: result.Message})
	if result.VolumeOffline || result.Retryable {
		return tasks.Result{
			Outcome:   tasks.OutcomePartial,
			ErrorCode: "source_offline",
			Message:   result.Message,
			Retryable: result.Retryable,
		}
	}
	return tasks.Result{Outcome: tasks.OutcomeSucceeded, Message: result.Message}
}

// HighlightExecutor renders one persisted highlight row.
type HighlightExecutor struct {
	Videos VideoService
}

func (e *HighlightExecutor) Run(ctx context.Context, execution tasks.Execution, reporter tasks.Reporter) tasks.Result {
	var payload struct {
		HighlightID int64 `json:"highlightId"`
	}
	if err := json.Unmarshal(execution.Payload, &payload); err != nil || payload.HighlightID <= 0 {
		return tasks.Result{
			Outcome:   tasks.OutcomeFailed,
			ErrorCode: "invalid_payload",
			Error:     "精彩时刻任务缺少 highlightId",
			Message:   "任务参数无效",
		}
	}
	_ = reporter.Progress(tasks.ProgressUpdate{
		Done: intPtr(1), Total: intPtr(3), Unit: "步", Step: "校验时间点",
	})
	result := e.Videos.ExecuteHighlightTask(ctx, payload.HighlightID)
	if ctx.Err() != nil {
		if tasks.IsCancel(ctx) {
			e.Videos.FinishHighlightAsCancelled(payload.HighlightID)
		}
		return tasks.Result{}
	}
	if result.Status == "cancelled" {
		return tasks.Result{Outcome: tasks.OutcomeCancelled, Message: result.Message}
	}
	if result.Status == "failed" {
		return tasks.Result{
			Outcome:   tasks.OutcomeFailed,
			ErrorCode: "highlight_failed",
			Error:     firstNonEmpty(result.Error, result.Message),
			Message:   result.Message,
			Retryable: result.Retryable,
		}
	}
	done, total := 3, 3
	_ = reporter.Progress(tasks.ProgressUpdate{Done: &done, Total: &total, Unit: "步", Step: "保存生成文件", Message: result.Message})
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
