package javdb

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strings"
	"sync"
	"time"

	"muse-app/backend/jav"
	"muse-app/backend/settings"
)

const extensionPresenceWindow = 90 * time.Second

// Service owns JavDB data collection and the extension polling protocol. It
// never performs network I/O to JavDB; the extension is the collector and Muse
// is the durable filter/store.
type Service struct {
	repo  *SQLiteRepository
	store *settings.Store
	judge reviewJudge
	log   *slog.Logger
	now   func() time.Time
	wake  func(taskID int64)

	presenceMu sync.RWMutex
	presence   ExtensionStatus
}

func NewService(repo *SQLiteRepository, store *settings.Store, judge reviewJudge, log *slog.Logger) *Service {
	if log == nil {
		log = slog.Default()
	}
	return &Service{
		repo:  repo,
		store: store,
		judge: judge,
		log:   log,
		now:   func() time.Time { return time.Now() },
	}
}

// SetTaskWake lets the extension result endpoint wake a task that is waiting
// for browser work. Keeping it as a callback avoids coupling this package to
// the task control plane.
func (s *Service) SetTaskWake(wake func(taskID int64)) {
	s.wake = wake
}

func (s *Service) options() filterOptions {
	options := filterOptions{
		commentsEnabled: true,
		ruleFilter:      true,
		llmReview:       true,
	}
	if s.store == nil {
		return options
	}
	value, err := s.store.JavDBSyncSettings()
	if err != nil {
		s.log.Warn("read JavDB sync settings failed", "err", err)
		return options
	}
	options.commentsEnabled = value.CommentsEnabled
	options.ruleFilter = value.RuleFilterEnabled
	options.llmReview = value.LLMReviewEnabled
	return options
}

// Settings returns the user-visible switches for settings pages.
func (s *Service) Settings() (settings.JavDBSyncSettings, error) {
	if s.store == nil {
		return settings.JavDBSyncSettings{
			RatingsEnabled: true, CommentsEnabled: true, BackgroundSync: true,
			RuleFilterEnabled: true, LLMReviewEnabled: true,
		}, nil
	}
	return s.store.JavDBSyncSettings()
}

// SetSettings persists the settings page switches.
func (s *Service) SetSettings(value settings.JavDBSyncSettings) error {
	if s.store == nil {
		return errors.New("设置存储未初始化")
	}
	return s.store.SetJavDBSyncSettings(value)
}

// PairingToken returns the local extension bearer token for the desktop
// settings page.
func (s *Service) PairingToken() (string, error) {
	if s.store == nil {
		return "", errors.New("设置存储未初始化")
	}
	return s.store.ExtensionPairingToken()
}

// RotatePairingToken invalidates all previously paired extension builds and
// forgets the recorded pairing status.
func (s *Service) RotatePairingToken() (string, error) {
	if s.store == nil {
		return "", errors.New("设置存储未初始化")
	}
	token, err := s.store.RotateExtensionPairingToken()
	if err != nil {
		return "", err
	}
	s.presenceMu.Lock()
	s.presence = ExtensionStatus{}
	s.presenceMu.Unlock()
	return token, nil
}

// VerifyPairingToken checks a bearer token in constant time.
func (s *Service) VerifyPairingToken(candidate string) bool {
	if s.store == nil {
		return false
	}
	expected, err := s.store.ExtensionPairingToken()
	if err != nil || expected == "" || candidate == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(strings.TrimSpace(candidate)), []byte(expected)) == 1
}

// EnsureTask registers the job before the task kernel can claim it. Calling it
// from the executor as well closes the enqueue/claim race.
func (s *Service) EnsureTask(videoID int64, code string, taskID int64) error {
	_, err := s.repo.EnsureJob(videoID, strings.TrimSpace(code), taskID, s.now().UnixMilli())
	return err
}

// RunTask advances one JavDB sync task. It returns Wait when the extension has
// not produced a result yet; the task center keeps the task visible instead of
// treating an offline browser as a failure.
func (s *Service) RunTask(ctx context.Context, videoID int64, taskID int64, code string) RunResult {
	now := s.now().UnixMilli()
	job, err := s.repo.EnsureJob(videoID, strings.TrimSpace(code), taskID, now)
	if err != nil {
		return RunResult{Outcome: RunFailed, ErrorCode: ErrorDatabase, Error: err.Error(), Message: "无法准备 JavDB 同步", Retryable: true}
	}
	if job.TaskID != taskID {
		return RunResult{Outcome: RunFailed, ErrorCode: ErrorDatabase, Error: "JavDB 任务已过期", Message: "任务已被新的同步替换"}
	}

	if job.Status == JobSucceeded {
		return RunResult{Outcome: RunSucceeded, Message: "JavDB 数据已同步"}
	}
	if job.Status == JobFailed {
		return RunResult{Outcome: RunFailed, ErrorCode: ErrorNetwork, Error: "上次 JavDB 同步失败", Message: "JavDB 数据同步失败"}
	}
	if job.Status == JobLoginRequired {
		return RunResult{Wait: true, ErrorCode: ErrorLoginRequired, Message: "需要登录 JavDB"}
	}

	submission, ready, err := s.repo.ResultByTask(taskID)
	if err != nil {
		_ = s.repo.MarkByTask(taskID, JobFailed, ErrorParse, err.Error(), false, true, now)
		return RunResult{Outcome: RunFailed, ErrorCode: ErrorParse, Error: err.Error(), Message: "扩展返回的数据无法解析"}
	}
	if !ready {
		return RunResult{Wait: true, ErrorCode: ErrorWaitingExtension, Message: "等待浏览器扩展"}
	}

	if submission.Result == ResultAuthRequired {
		message := strings.TrimSpace(submission.Message)
		if message == "" {
			message = "请在浏览器中登录 JavDB"
		}
		_ = s.repo.MarkByTask(taskID, JobLoginRequired, ErrorLoginRequired, message, true, true, now)
		return RunResult{Wait: true, ErrorCode: ErrorLoginRequired, Message: message}
	}
	if submission.Result == ResultBlocked {
		message := firstNonEmpty(submission.Message, "JavDB 触发了验证，请在浏览器中完成验证后重试")
		_ = s.repo.MarkByTask(taskID, JobFailed, ErrorBlocked, message, false, true, now)
		return RunResult{Outcome: RunFailed, ErrorCode: ErrorBlocked, Error: message, Message: "JavDB 验证拦截，稍后自动重试", Retryable: true}
	}
	if submission.Result == ResultNotFound {
		message := firstNonEmpty(submission.Message, "JavDB 没有找到这个番号")
		_ = s.repo.MarkByTask(taskID, JobFailed, ErrorNotFound, message, false, true, now)
		return RunResult{Outcome: RunFailed, ErrorCode: ErrorNotFound, Error: message, Message: "未找到 JavDB 页面"}
	}
	if submission.Result == ResultError || submission.Result == "" {
		message := firstNonEmpty(submission.Message, "扩展获取 JavDB 数据失败")
		code := firstNonEmpty(submission.ErrorCode, ErrorNetwork)
		_ = s.repo.MarkByTask(taskID, JobFailed, code, message, false, true, now)
		return RunResult{Outcome: RunFailed, ErrorCode: code, Error: message, Message: "获取 JavDB 数据失败", Retryable: code == ErrorNetwork}
	}
	if submission.Result != ResultOK {
		message := "不支持的扩展结果类型"
		_ = s.repo.MarkByTask(taskID, JobFailed, ErrorParse, message, false, true, now)
		return RunResult{Outcome: RunFailed, ErrorCode: ErrorParse, Error: message, Message: message}
	}
	if jav.LookupKey(submission.Code) != jav.LookupKey(job.Code) {
		message := fmt.Sprintf("扩展返回的番号 %s 与任务 %s 不一致", submission.Code, job.Code)
		_ = s.repo.MarkByTask(taskID, JobFailed, ErrorParse, message, false, true, now)
		return RunResult{Outcome: RunFailed, ErrorCode: ErrorParse, Error: message, Message: "番号不匹配"}
	}
	if math.IsNaN(submission.Rating) || math.IsInf(submission.Rating, 0) || submission.Rating < 0 || submission.Rating > 5 {
		message := "JavDB 评分不在 0–5 范围内"
		_ = s.repo.MarkByTask(taskID, JobFailed, ErrorParse, message, false, true, now)
		return RunResult{Outcome: RunFailed, ErrorCode: ErrorParse, Error: message, Message: "评分解析失败"}
	}

	options := s.options()
	filtered := filterCandidates(ctx, s.repo.VideoTitle(videoID), submission.Candidates, options, s.judge)
	if ctx.Err() != nil {
		return RunResult{Outcome: RunCancelled, Message: "已取消"}
	}
	rating := submission.Rating
	ratingCount := max(submission.RatingCount, 0)
	if !s.ratingsEnabled() {
		rating, ratingCount = 0, 0
	}
	candidatesChecked := max(submission.CandidateCount, len(submission.Candidates))
	if candidatesChecked > maxCandidates {
		candidatesChecked = maxCandidates
	}
	if err := s.repo.SaveSnapshot(
		videoID, job.Code, rating, ratingCount, filtered.status, filtered.comments,
		candidatesChecked, filtered.llmUsed, filtered.llmFailed, now,
	); err != nil {
		_ = s.repo.MarkByTask(taskID, JobFailed, ErrorDatabase, err.Error(), false, true, now)
		return RunResult{Outcome: RunFailed, ErrorCode: ErrorDatabase, Error: err.Error(), Message: "保存 JavDB 数据失败", Retryable: true}
	}
	_ = s.repo.MarkByTask(taskID, JobSucceeded, "", "", false, true, now)
	message := "JavDB 数据已同步"
	switch filtered.status {
	case CommentsEmpty:
		message = "评分已同步，暂无评论"
	case CommentsFiltered:
		message = "评分已同步，评论已过滤"
	case CommentsDisabled:
		message = "评分已同步，评论抓取已关闭"
	}
	return RunResult{Outcome: RunSucceeded, Message: message}
}

func (s *Service) ratingsEnabled() bool {
	if s.store == nil {
		return true
	}
	value, err := s.store.JavDBSyncSettings()
	if err != nil {
		return true
	}
	return value.RatingsEnabled
}

// PendingJobs is the extension's pull queue.
func (s *Service) PendingJobs(limit int) ([]Job, error) {
	return s.repo.PendingJobs(limit)
}

// Submit stores an extension result and wakes its task. The result is not
// trusted for relevance or final ordering until the executor filters it.
func (s *Service) Submit(submission Submission) error {
	if submission.VideoID <= 0 {
		return errors.New("缺少影片 ID")
	}
	job, err := s.repo.JobByVideo(submission.VideoID)
	if errors.Is(err, sql.ErrNoRows) {
		return errors.New("没有等待同步的任务")
	}
	if err != nil {
		return err
	}
	if !job.Active {
		return errors.New("任务已暂停或取消")
	}
	if strings.TrimSpace(submission.Code) == "" {
		submission.Code = job.Code
	}
	if jav.LookupKey(submission.Code) != jav.LookupKey(job.Code) {
		return errors.New("番号与当前任务不一致")
	}
	// A stale session cookie can make the extension report auth_required on
	// every poll. The job is already parked at login_required, so waking the
	// task again would burn its retry budget without any new work.
	if submission.Result == ResultAuthRequired && job.Status == JobLoginRequired {
		return nil
	}
	if len(submission.Candidates) > maxCandidates {
		submission.Candidates = submission.Candidates[:maxCandidates]
	}
	if submission.CandidateCount > maxCandidates {
		submission.CandidateCount = maxCandidates
	}
	taskID, err := s.repo.SaveResult(submission.VideoID, submission, s.now().UnixMilli())
	if err != nil {
		return err
	}
	if s.wake != nil && taskID > 0 {
		s.wake(taskID)
	}
	return nil
}

// Heartbeat updates live extension presence. It is called by the service
// worker even when no work is due. The timestamp and version are also persisted
// so a restart can still distinguish "paired but offline" from "never paired".
func (s *Service) Heartbeat(loggedIn bool, version string) {
	now := s.now().UnixMilli()
	version = strings.TrimSpace(version)
	var pairedAt int64
	if s.store != nil {
		if stored, err := s.store.ExtensionPresence(); err == nil {
			pairedAt = stored.PairedAt
		}
	}
	if pairedAt == 0 {
		pairedAt = now
	}
	s.presenceMu.Lock()
	s.presence = ExtensionStatus{
		Paired:     true,
		LoggedIn:   loggedIn,
		LastSeenAt: now,
		Version:    version,
	}
	s.presenceMu.Unlock()
	if s.store != nil {
		if err := s.store.SaveExtensionPresence(settings.ExtensionPresence{
			PairedAt:   pairedAt,
			LastSeenAt: now,
			Version:    version,
		}); err != nil {
			s.log.Warn("save extension presence failed", "err", err)
		}
	}
}

// ExtensionStatus reports whether the extension was ever paired and whether
// it was seen within the live presence window.
func (s *Service) ExtensionStatus() ExtensionStatus {
	s.presenceMu.RLock()
	value := s.presence
	s.presenceMu.RUnlock()
	if s.store != nil {
		stored, err := s.store.ExtensionPresence()
		if err != nil {
			s.log.Warn("read extension presence failed", "err", err)
		} else if stored.PairedAt > 0 {
			value.Paired = true
			if stored.LastSeenAt > value.LastSeenAt {
				value.LastSeenAt = stored.LastSeenAt
				value.Version = stored.Version
			}
		}
	}
	value.Connected = value.LastSeenAt > 0 && s.now().Sub(time.UnixMilli(value.LastSeenAt)) <= extensionPresenceWindow
	if !value.Connected {
		value.LoggedIn = false
	}
	if !value.Paired {
		value.LastSeenAt = 0
		value.Version = ""
	}
	return value
}

// SetTaskActive hides a paused/cancelled job from the extension and restores
// it on resume.
func (s *Service) SetTaskActive(taskID int64, active bool) {
	if taskID <= 0 {
		return
	}
	if err := s.repo.SetTaskActive(taskID, active, s.now().UnixMilli()); err != nil {
		s.log.Warn("set JavDB task active failed", "task", taskID, "active", active, "err", err)
	}
}

func (s *Service) Snapshot(videoID int64) (*Snapshot, error) {
	return s.repo.Snapshot(videoID)
}

func (s *Service) Ratings() (map[int64]Rating, error) {
	return s.repo.Ratings()
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}
