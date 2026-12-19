package video

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
)

// FileCheckTaskResult is the executor-facing outcome of checking one favorite.
type FileCheckTaskResult struct {
	Status        string
	Removed       bool
	VolumeOffline bool
	Message       string
	Error         string
	Retryable     bool
}

// FingerprintTaskResult is the executor-facing outcome of fingerprinting one
// favorite.
type FingerprintTaskResult struct {
	Status    string
	Digest    string
	Message   string
	Error     string
	Retryable bool
}

// HighlightTaskResult is the executor-facing outcome of generating one
// highlight row.
type HighlightTaskResult struct {
	Status    string
	Message   string
	Error     string
	Retryable bool
}

// CheckVideoFileTask re-answers "is this file still there?" for one favorite.
// Local files use the same volume-trust cleanup as the library-wide pass, so a
// per-video task cannot remove the only copy on a drive whose letter was reused;
// remote favorites use their connection-aware status probe instead.
func (s *Service) CheckVideoFileTask(ctx context.Context, videoID int64) FileCheckTaskResult {
	if err := ctx.Err(); err != nil {
		return FileCheckTaskResult{Status: "cancelled", Message: "已取消", Error: err.Error()}
	}
	v, err := s.repo.Get(videoID)
	if err != nil {
		return FileCheckTaskResult{
			Status:    "failed",
			Message:   "无法读取收藏记录",
			Retryable: true,
		}
	}
	if v.IsRemote() {
		updated, refreshErr := s.RefreshStatus(videoID)
		if refreshErr != nil {
			return FileCheckTaskResult{
				Status:    "failed",
				Message:   "无法检测网盘源文件",
				Retryable: true,
			}
		}
		if updated.SourceOffline || updated.VolumeOffline {
			return FileCheckTaskResult{
				Status:        updated.Status,
				VolumeOffline: true,
				Message:       "网盘离线，暂时无法检测",
				Retryable:     true,
			}
		}
		if updated.Status == StatusAvailable {
			return FileCheckTaskResult{Status: updated.Status, Message: "源文件存在且可读"}
		}
		return FileCheckTaskResult{Status: updated.Status, Message: "源文件缺失"}
	}

	removed, err := s.ReconcileMissing([]int64{videoID})
	if err != nil {
		return FileCheckTaskResult{
			Status:    "failed",
			Message:   "无法检测源文件",
			Retryable: true,
		}
	}
	updated, getErr := s.repo.GetAny(videoID)
	if getErr != nil {
		return FileCheckTaskResult{Status: "removed", Removed: removed[videoID], Message: "收藏记录已不存在"}
	}
	if removed[videoID] {
		return FileCheckTaskResult{
			Status:  StatusMissing,
			Removed: true,
			Message: "文件缺失，已移入回收站",
		}
	}
	if s.volumeDetached(updated.Path) != "" {
		return FileCheckTaskResult{
			Status:        updated.Status,
			VolumeOffline: true,
			Message:       "磁盘未接入，暂时无法检测",
			Retryable:     true,
		}
	}
	if updated.Status == StatusAvailable {
		return FileCheckTaskResult{Status: updated.Status, Message: "源文件存在且可读"}
	}
	return FileCheckTaskResult{Status: updated.Status, Message: "源文件缺失或不可读"}
}

// FingerprintVideoTask computes or revalidates one favorite's content hash.
// The fingerprinter's own process is already idempotent; this wrapper only maps
// its outcome onto the executor contract and respects cancellation between
// steps.
func (s *Service) FingerprintVideoTask(ctx context.Context, videoID int64) FingerprintTaskResult {
	if err := ctx.Err(); err != nil {
		return FingerprintTaskResult{Status: "cancelled", Message: "已取消"}
	}
	if s.fingerprinter == nil {
		return FingerprintTaskResult{
			Status:  "failed",
			Message: ErrFingerprinterUnavailable.Error(),
		}
	}
	out := s.fingerprinter.Process(videoID)
	if err := ctx.Err(); err != nil {
		return FingerprintTaskResult{Status: "cancelled", Message: "已取消"}
	}
	switch out.Status {
	case FingerprintHashed:
		return FingerprintTaskResult{Status: "hashed", Digest: out.Digest, Message: "内容指纹已更新"}
	case FingerprintSkipped:
		return FingerprintTaskResult{Status: "skipped", Digest: out.Digest, Message: "内容指纹已是最新"}
	default:
		message := out.Message
		if message == "" {
			message = "无法读取源文件"
		}
		return FingerprintTaskResult{
			Status:    "failed",
			Error:     message,
			Message:   message,
			Retryable: strings.Contains(strings.ToLower(message), "volume not attached"),
		}
	}
}

// RecoverHighlightsForTasks runs the same persisted recovery as the legacy
// worker and returns the ids the unified kernel should enqueue. It is used only
// when the task kernel owns scheduling, so the two queues never race.
func (s *Service) RecoverHighlightsForTasks() ([]int64, error) {
	requeue, failed, err := s.repo.RecoverHighlights(highlightMaxInterruptions)
	if err != nil {
		return nil, err
	}
	if failed > 0 {
		s.log.Warn("highlights abandoned after repeated interruptions", "count", failed)
	}
	return requeue, nil
}

// PrepareHighlightsForTaskKernel performs the startup-only side effects of the
// old highlight worker without starting that worker: stale previews are
// removed and interrupted rows become runnable task subjects.
func (s *Service) PrepareHighlightsForTaskKernel() ([]int64, error) {
	s.purgeStalePreviews()
	return s.RecoverHighlightsForTasks()
}

// GetHighlight returns one highlight row; the task façade uses it to attach a
// recovered row to its video without reaching into the repository.
func (s *Service) GetHighlight(id int64) (*Highlight, error) {
	return s.repo.GetHighlight(id)
}

// PrepareHighlightForTask moves a row back to queued for the task executor.
func (s *Service) PrepareHighlightForTask(id int64) error {
	if repo, ok := s.repo.(interface {
		PrepareHighlightForExecution(int64) (bool, error)
	}); ok {
		_, err := repo.PrepareHighlightForExecution(id)
		return err
	}
	h, err := s.repo.GetHighlight(id)
	if err != nil {
		return err
	}
	if h.Status == HighlightStatusQueued || h.Status == HighlightStatusReady {
		return nil
	}
	if h.Status == HighlightStatusFailed {
		_, err = s.repo.RetryHighlight(h.VideoID, h.ID)
		return err
	}
	return fmt.Errorf("当前精彩时刻状态无法重新执行")
}

// FinishHighlightAsCancelled closes the domain row when the user cancels the
// matching unified task without deleting the highlight.
func (s *Service) FinishHighlightAsCancelled(id int64) {
	h, err := s.repo.GetHighlight(id)
	if err != nil {
		return
	}
	if h.Status == HighlightStatusReady {
		return
	}
	written, err := s.repo.FinishHighlight(id, HighlightStatusFailed, "任务已取消", nowMillis())
	if err != nil || !written {
		return
	}
	h.Status = HighlightStatusFailed
	h.Error = "任务已取消"
	h.FinishedAt = nowMillis()
	h.UpdatedAt = h.FinishedAt
	s.emitHighlightUpdated(h)
}

// ExecuteHighlightTask renders one persisted highlight row under the unified
// kernel. Progress remains phase-level (queued → ffmpeg → finished); the row's
// own status is still the source of truth for the detail page.
func (s *Service) ExecuteHighlightTask(ctx context.Context, id int64) HighlightTaskResult {
	if err := ctx.Err(); err != nil {
		return HighlightTaskResult{Status: "cancelled", Message: "已取消"}
	}
	h, err := s.repo.GetHighlight(id)
	if errors.Is(err, ErrNotFound) {
		return HighlightTaskResult{Status: "cancelled", Message: "精彩时刻已删除"}
	}
	if err != nil {
		return HighlightTaskResult{Status: "failed", Message: err.Error(), Retryable: true}
	}
	if h.Status == HighlightStatusReady {
		return HighlightTaskResult{Status: "succeeded", Message: "精彩时刻已生成"}
	}
	if h.Status != HighlightStatusQueued {
		if err := s.PrepareHighlightForTask(id); err != nil {
			return HighlightTaskResult{Status: "failed", Message: err.Error()}
		}
	}
	claimed, err := s.repo.ClaimHighlight(id)
	if err != nil {
		return HighlightTaskResult{Status: "failed", Message: err.Error(), Retryable: true}
	}
	if !claimed {
		current, readErr := s.repo.GetHighlight(id)
		if errors.Is(readErr, ErrNotFound) {
			return HighlightTaskResult{Status: "cancelled", Message: "精彩时刻已删除"}
		}
		if readErr == nil && current.Status == HighlightStatusReady {
			return HighlightTaskResult{Status: "succeeded", Message: "精彩时刻已生成"}
		}
		return HighlightTaskResult{Status: "failed", Message: "精彩时刻状态已变化，无法领取"}
	}
	h.Status = HighlightStatusRunning

	v, err := s.repo.GetAny(h.VideoID)
	if err != nil {
		s.finishHighlight(h, HighlightStatusFailed, highlightErrDeletedVideo)
		return HighlightTaskResult{Status: "failed", Message: highlightErrDeletedVideo}
	}
	s.rewriteLegacyMediaPath(h)
	if v.DeletedAt > 0 {
		s.finishHighlight(h, HighlightStatusFailed, highlightErrTrashed)
		return HighlightTaskResult{Status: "failed", Message: highlightErrTrashed}
	}
	media, srcErr := s.highlightSource(v)
	if srcErr != nil {
		s.finishHighlight(h, HighlightStatusFailed, srcErr.Error())
		return HighlightTaskResult{
			Status:    "failed",
			Message:   srcErr.Error(),
			Retryable: strings.Contains(srcErr.Error(), "未接入") || strings.Contains(srcErr.Error(), "离线"),
		}
	}
	outPath := s.highlightPath(h)
	if _, genErr := s.generateHighlight(ctx, v, h, media, outPath); genErr != nil {
		if ctx.Err() != nil {
			_ = s.PrepareHighlightForTask(id)
			return HighlightTaskResult{Status: "interrupted", Message: "已暂停或取消"}
		}
		_ = os.Remove(outPath)
		message := "生成精彩时刻失败：" + genErr.Error()
		s.finishHighlight(h, HighlightStatusFailed, message)
		return HighlightTaskResult{Status: "failed", Message: message}
	}
	s.finishHighlight(h, HighlightStatusReady, "")
	return HighlightTaskResult{Status: "succeeded", Message: "精彩时刻已生成"}
}
