package backup

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"muse-app/backend/tasks"
)

const (
	scopeCacheTTL = time.Minute
	// defaultSchedulerInterval is how often the scheduler checks whether the
	// next automatic backup is due. The check is cheap (settings + local state).
	defaultSchedulerInterval = time.Hour
)

// Service owns the backup feature: configuration, staging, restic execution,
// scheduling, retention and restore.
type Service struct {
	dataDir      string
	db           *sql.DB
	emit         func(name string, data ...any)
	log          *slog.Logger
	now          func() time.Time
	runner       commandRunner
	lookupRestic func() (string, error)
	proxyFunc    func(*http.Request) (*url.URL, error)
	tasks        *tasks.Manager

	backupDir  string
	stagingDir string
	restoreDir string
	cacheDir   string

	cfgMu sync.Mutex

	resticMu      sync.Mutex
	resticCache   ResticInfo
	resticCacheOK bool
	resticCacheAt time.Time

	scopeMu      sync.Mutex
	scopeCache   []ScopeCategory
	scopeCacheAt time.Time

	schedMu   sync.Mutex
	schedWake chan struct{}

	restoreMu      sync.Mutex
	restore        RestoreState
	restoreCancel  context.CancelFunc
	restoreDone    chan struct{}
	restoreStaging string
}

// NewService constructs the backup service rooted at dataDir. Dependencies
// (proxy resolver, task manager) are wired by the caller after construction.
func NewService(dataDir string, db *sql.DB, emit func(name string, data ...any), log *slog.Logger) *Service {
	if log == nil {
		log = slog.Default()
	}
	root := filepath.Join(dataDir, "backup")
	svc := &Service{
		dataDir:      dataDir,
		db:           db,
		emit:         emit,
		log:          log,
		now:          time.Now,
		runner:       execRunner{},
		lookupRestic: defaultResticLookup,
		backupDir:    root,
		stagingDir:   filepath.Join(root, "staging"),
		restoreDir:   filepath.Join(root, "restore-staging"),
		cacheDir:     filepath.Join(root, "restic-cache"),
	}
	// Leftovers from a crash or a wizard closed while the app exited are not
	// part of any committed snapshot; clear them on construction. The pending
	// replacement directory (restore-pending) is separate and preserved.
	_ = os.RemoveAll(svc.stagingDir)
	_ = os.RemoveAll(svc.restoreDir)
	return svc
}

func (s *Service) nowMs() int64 { return s.now().UnixMilli() }

// SetProxyFunc makes restic follow the app's system-proxy resolver.
func (s *Service) SetProxyFunc(proxy func(*http.Request) (*url.URL, error)) {
	s.proxyFunc = proxy
}

// SetTaskManager wires the unified task kernel (scheduler queueing + active
// task progress in State).
func (s *Service) SetTaskManager(manager *tasks.Manager) {
	s.tasks = manager
}

func (s *Service) emitUpdate() {
	if s.emit != nil {
		s.emit("backup:updated")
	}
}

func (s *Service) logWarn(msg string, args ...any) {
	if s.log != nil {
		s.log.Warn(msg, args...)
	}
}

// State returns the settings page read model.
func (s *Service) State() (*State, error) {
	cfg, err := s.loadConfig()
	if err != nil {
		return nil, err
	}
	now := s.nowMs()
	runs, err := s.listRuns(20)
	if err != nil {
		return nil, err
	}
	target := s.targetView(cfg)
	state := &State{
		Enabled:        cfg.Enabled,
		IntervalHours:  normalizeInterval(cfg.IntervalHours),
		Target:         target,
		DeviceID:       cfg.DeviceID,
		DeviceName:     cfg.DeviceName,
		Restic:         s.resticInfo(),
		LastSuccessAt:  cfg.LastSuccessAt,
		NextRunAt:      nextRunAt(cfg, now),
		LastTestAt:     cfg.LastTestAt,
		LastTestError:  cfg.LastTestError,
		RetentionCount: DefaultRetention,
		Runs:           runs,
		Active:         s.activeTask(),
		Scope:          s.scopeCategories(),
	}
	return state, nil
}

// nextRunAt computes the next scheduled attempt time. Both a successful backup
// and a failed attempt move the schedule anchor forward, so a failed automatic
// backup waits for the next interval instead of retrying every tick.
func nextRunAt(cfg config, _ int64) int64 {
	if !cfg.Enabled {
		return 0
	}
	if !targetFieldsPresent(cfg) {
		return 0
	}
	base := cfg.LastSuccessAt
	if cfg.ScheduleAnchorAt > base {
		base = cfg.ScheduleAnchorAt
	}
	if base <= 0 {
		return 0
	}
	return base + int64(normalizeInterval(cfg.IntervalHours))*int64(time.Hour/time.Millisecond)
}

func (s *Service) activeTask() *ActiveTask {
	if s.tasks == nil {
		return nil
	}
	items, err := s.tasks.List(tasks.Query{
		Types:  []tasks.Type{tasks.TypeBackup},
		States: []tasks.State{tasks.StateQueued, tasks.StateRunning, tasks.StateCancelling},
		Limit:  1,
	})
	if err != nil || len(items) == 0 {
		return nil
	}
	t := items[0]
	p := t.Progress
	percent := 0.0
	if p.Total > 0 {
		percent = float64(p.Done) / float64(p.Total)
		if percent < 0 {
			percent = 0
		}
		if percent > 1 {
			percent = 1
		}
	}
	return &ActiveTask{
		TaskID:  t.ID,
		State:   string(t.State),
		Percent: percent,
		Done:    p.Done,
		Total:   p.Total,
		Unit:    p.Unit,
		Step:    p.Current,
		Message: p.Message,
	}
}

func (s *Service) scopeCategories() []ScopeCategory {
	s.scopeMu.Lock()
	if s.scopeCache != nil && time.Since(s.scopeCacheAt) < scopeCacheTTL {
		out := append([]ScopeCategory{}, s.scopeCache...)
		s.scopeMu.Unlock()
		return out
	}
	s.scopeMu.Unlock()

	cats, err := scopeSummary(s.dataDir, s.db)
	if err != nil {
		s.logWarn("backup scope summary failed", "err", err)
		return []ScopeCategory{}
	}
	s.scopeMu.Lock()
	s.scopeCache = cats
	s.scopeCacheAt = time.Now()
	out := append([]ScopeCategory{}, cats...)
	s.scopeMu.Unlock()
	return out
}

func (s *Service) invalidateScope() {
	s.scopeMu.Lock()
	s.scopeCache = nil
	s.scopeMu.Unlock()
}

// SaveTarget validates and persists the Cloudflare R2 target. An empty secret
// keeps the stored one.
func (s *Service) SaveTarget(input TargetInput) (*State, error) {
	s.cfgMu.Lock()
	hasSecret := s.hasStoredSecret()
	if err := validateTargetInput(&input, hasSecret); err != nil {
		s.cfgMu.Unlock()
		return nil, err
	}
	cfg, err := s.loadConfigLocked()
	if err != nil {
		s.cfgMu.Unlock()
		return nil, err
	}
	kind := normalizeTargetKind(input.Kind)
	changedTarget := normalizeTargetKind(cfg.Kind) != kind
	if kind == TargetKindLocal {
		changedTarget = changedTarget || normalizeLocalPath(cfg.LocalPath) != input.LocalPath
		cfg.Kind = TargetKindLocal
		cfg.TargetName = input.Name
		cfg.LocalPath = input.LocalPath
	} else {
		changedTarget = changedTarget ||
			cfg.AccountID != input.AccountID ||
			cfg.Bucket != input.Bucket ||
			normalizePrefix(cfg.Prefix) != input.Prefix ||
			cfg.AccessKeyID != input.AccessKeyID
		if input.SecretAccessKey != "" {
			if err := s.writeSecret(input.SecretAccessKey); err != nil {
				s.cfgMu.Unlock()
				return nil, err
			}
		}
		cfg.Kind = TargetKindR2
		cfg.TargetName = input.Name
		cfg.AccountID = input.AccountID
		cfg.Bucket = input.Bucket
		cfg.Prefix = input.Prefix
		cfg.AccessKeyID = input.AccessKeyID
	}
	if changedTarget {
		cfg.LastTestAt = 0
		cfg.LastTestError = ""
		cfg.ScheduleAnchorAt = s.nowMs()
	}
	if cfg.ScheduleAnchorAt == 0 {
		cfg.ScheduleAnchorAt = s.nowMs()
	}
	if err := s.saveConfigLocked(cfg); err != nil {
		s.cfgMu.Unlock()
		return nil, err
	}
	s.cfgMu.Unlock()
	s.wakeScheduler()
	s.emitUpdate()
	return s.State()
}

// SaveSchedule persists the automatic-backup switch and interval.
func (s *Service) SaveSchedule(enabled bool, intervalHours int) (*State, error) {
	if !validInterval(intervalHours) {
		return nil, errors.New("备份频率无效")
	}
	s.cfgMu.Lock()
	cfg, err := s.loadConfigLocked()
	if err != nil {
		s.cfgMu.Unlock()
		return nil, err
	}
	wasEnabled := cfg.Enabled
	cfg.Enabled = enabled
	cfg.IntervalHours = intervalHours
	if enabled && !wasEnabled {
		cfg.ScheduleAnchorAt = s.nowMs()
	}
	if err := s.saveConfigLocked(cfg); err != nil {
		s.cfgMu.Unlock()
		return nil, err
	}
	s.cfgMu.Unlock()
	s.wakeScheduler()
	s.emitUpdate()
	return s.State()
}

// TestTarget checks the R2 credentials by opening (or initialising) the
// password-less restic repository. Expected failures are returned in
// TestResult.Error rather than as a Go error.
func (s *Service) TestTarget(ctx context.Context, input TargetInput) (TestResult, error) {
	s.cfgMu.Lock()
	hasSecret := s.hasStoredSecret()
	trimmed := input
	if err := validateTargetInput(&trimmed, hasSecret); err != nil {
		s.cfgMu.Unlock()
		return TestResult{OK: false, Error: err.Error()}, nil
	}
	cfg, err := s.loadConfigLocked()
	if err != nil {
		s.cfgMu.Unlock()
		return TestResult{}, err
	}
	if trimmed.Kind == TargetKindLocal {
		matchesSaved := normalizeTargetKind(cfg.Kind) == TargetKindLocal &&
			normalizeLocalPath(cfg.LocalPath) == trimmed.LocalPath
		s.cfgMu.Unlock()
		start := time.Now()
		err := testLocalFolder(trimmed.LocalPath)
		latency := time.Since(start).Milliseconds()
		if err != nil {
			message := localFolderMessage(trimmed.LocalPath, err)
			s.recordTest(matchesSaved, message)
			return TestResult{OK: false, LatencyMs: latency, Error: message}, nil
		}
		s.recordTest(matchesSaved, "")
		return TestResult{OK: true, LatencyMs: latency}, nil
	}
	secretValue := trimmed.SecretAccessKey
	storedSecret := ""
	if hasSecret {
		if storedSecret, err = s.readSecret(); err != nil && secretValue == "" {
			s.cfgMu.Unlock()
			return TestResult{OK: false, Error: err.Error()}, nil
		}
	}
	if secretValue == "" {
		secretValue = storedSecret
	}
	matchesSaved := normalizeTargetKind(cfg.Kind) == TargetKindR2 &&
		cfg.AccountID == trimmed.AccountID &&
		cfg.Bucket == trimmed.Bucket &&
		normalizePrefix(cfg.Prefix) == trimmed.Prefix &&
		cfg.AccessKeyID == trimmed.AccessKeyID &&
		(trimmed.SecretAccessKey == "" || trimmed.SecretAccessKey == storedSecret)
	s.cfgMu.Unlock()

	info := s.resticInfo()
	if !info.Available {
		s.recordTest(matchesSaved, info.Error)
		return TestResult{OK: false, Error: info.Error}, nil
	}
	target := targetConfig{
		Name:        trimmed.Name,
		AccountID:   trimmed.AccountID,
		Bucket:      trimmed.Bucket,
		Prefix:      trimmed.Prefix,
		AccessKeyID: trimmed.AccessKeyID,
		Secret:      secretValue,
	}
	start := time.Now()
	err = s.ensureRepo(ctx, info, target, cfg)
	latency := time.Since(start).Milliseconds()
	if err != nil {
		if ctx.Err() != nil {
			return TestResult{OK: false, Error: "连接测试超时，请检查网络或系统代理。"}, nil
		}
		message := resticErrorMessage(err, target.Bucket)
		s.recordTest(matchesSaved, message)
		return TestResult{OK: false, LatencyMs: latency, Error: message}, nil
	}
	s.recordTest(matchesSaved, "")
	return TestResult{OK: true, LatencyMs: latency}, nil
}

func resticErrorMessage(err error, bucket string) string {
	var coded *codedError
	if errors.As(err, &coded) {
		return coded.Message
	}
	return err.Error()
}

func (s *Service) recordTest(matchesSaved bool, testError string) {
	if !matchesSaved {
		return
	}
	s.cfgMu.Lock()
	cfg, err := s.loadConfigLocked()
	if err != nil {
		s.cfgMu.Unlock()
		return
	}
	cfg.LastTestAt = s.nowMs()
	cfg.LastTestError = testError
	_ = s.saveConfigLocked(cfg)
	s.cfgMu.Unlock()
	s.emitUpdate()
}

// RecheckRestic re-probes the restic binary and returns fresh state (the
// settings page's "重新检测" action when the component is missing).
func (s *Service) RecheckRestic() (*State, error) {
	s.RecheckResticInfo()
	return s.State()
}

// RecheckResticInfo clears the cached probe only.
func (s *Service) RecheckResticInfo() ResticInfo {
	s.resticMu.Lock()
	s.resticCacheOK = false
	s.resticMu.Unlock()
	return s.resticInfo()
}

// RunBackupNow enqueues a manual backup. Dedupe key "backup" reuses an active
// queued/running backup instead of creating a second one.
func (s *Service) RunBackupNow() error {
	cfg, err := s.loadConfig()
	if err != nil {
		return err
	}
	target, err := s.resolveTarget(cfg)
	if err != nil {
		return err
	}
	if target.Kind == TargetKindR2 {
		info := s.resticInfo()
		if !info.Available {
			return errors.New(info.Error)
		}
	}
	if s.tasks == nil {
		return errors.New("任务中心未初始化")
	}
	_, _, err = s.tasks.Enqueue(tasks.NewTask{
		Type:        tasks.TypeBackup,
		Title:       "备份到 Cloudflare R2",
		Description: "把应用数据增量备份到 Cloudflare R2",
		SubjectKind: tasks.SubjectLibrary,
		Trigger:     tasks.TriggerManual,
		Priority:    tasks.PriorityNormal,
		DedupeKey:   "backup",
		MaxAttempts: 1,
	})
	return err
}

func (s *Service) enqueueScheduledBackup(title string) error {
	if s.tasks == nil {
		return errors.New("任务中心未初始化")
	}
	_, _, err := s.tasks.Enqueue(tasks.NewTask{
		Type:        tasks.TypeBackup,
		Title:       title,
		Description: "把应用数据增量备份到 Cloudflare R2",
		SubjectKind: tasks.SubjectLibrary,
		Trigger:     tasks.TriggerSchedule,
		Priority:    tasks.PriorityLow,
		DedupeKey:   "backup",
	})
	return err
}

// StartScheduler launches the automatic backup loop and returns a stop
// function. An interval of 0 uses the default (hourly) check period.
func (s *Service) StartScheduler(interval time.Duration) func() {
	if interval <= 0 {
		interval = defaultSchedulerInterval
	}
	wake := make(chan struct{}, 1)
	s.schedMu.Lock()
	s.schedWake = wake
	s.schedMu.Unlock()
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.checkSchedule()
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				s.checkSchedule()
			case <-wake:
				s.checkSchedule()
			}
		}
	}()
	return func() {
		close(stop)
		select {
		case <-done:
		case <-time.After(2 * time.Second):
		}
		s.schedMu.Lock()
		if s.schedWake == wake {
			s.schedWake = nil
		}
		s.schedMu.Unlock()
	}
}

func (s *Service) wakeScheduler() {
	s.schedMu.Lock()
	wake := s.schedWake
	s.schedMu.Unlock()
	if wake == nil {
		return
	}
	select {
	case wake <- struct{}{}:
	default:
	}
}

// checkSchedule enqueues a scheduled backup when the configured interval has
// elapsed since the last success or last failed attempt.
func (s *Service) checkSchedule() {
	cfg, err := s.loadConfig()
	if err != nil || !cfg.Enabled {
		return
	}
	target, err := s.resolveTarget(cfg)
	if err != nil {
		return
	}
	if target.Kind == TargetKindR2 {
		info := s.resticInfo()
		if !info.Available {
			return
		}
	}
	now := s.nowMs()
	due := nextRunAt(cfg, now)
	if due == 0 || now < due {
		return
	}
	if err := s.enqueueScheduledBackup("定时备份到 Cloudflare R2"); err != nil {
		s.logWarn("enqueue scheduled backup failed", "err", err)
	}
}

// ---- run history --------------------------------------------------------

func (s *Service) listRuns(limit int) ([]Run, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := s.db.Query(`
		SELECT id, snapshot_id, trigger, status, started_at, finished_at,
		       added_bytes, file_count, error_code, error
		FROM backup_runs
		ORDER BY started_at DESC, id DESC
		LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("list backup runs: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := make([]Run, 0)
	for rows.Next() {
		var run Run
		if err := rows.Scan(
			&run.ID, &run.SnapshotID, &run.Trigger, &run.Status, &run.StartedAt,
			&run.FinishedAt, &run.AddedBytes, &run.FileCount, &run.ErrorCode, &run.Error,
		); err != nil {
			return nil, fmt.Errorf("scan backup run: %w", err)
		}
		out = append(out, run)
	}
	return out, rows.Err()
}

func (s *Service) insertRun(trigger string, startedAt int64) (int64, error) {
	res, err := s.db.Exec(`
		INSERT INTO backup_runs (snapshot_id, trigger, status, started_at)
		VALUES ('', ?, ?, ?)`, trigger, RunRunning, startedAt)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (s *Service) finishRun(id int64, status, snapshotID string, addedBytes int64, fileCount int, errorCode, errMsg string, finishedAt int64) {
	if id <= 0 {
		return
	}
	if _, err := s.db.Exec(`
		UPDATE backup_runs
		SET status = ?, snapshot_id = ?, added_bytes = ?, file_count = ?,
		    error_code = ?, error = ?, finished_at = ?
		WHERE id = ?`,
		status, snapshotID, addedBytes, fileCount, errorCode, errMsg, finishedAt, id,
	); err != nil {
		s.logWarn("update backup run failed", "id", id, "err", err)
	}
}

func (s *Service) recordRunSuccess(now int64) {
	s.cfgMu.Lock()
	cfg, err := s.loadConfigLocked()
	if err == nil {
		cfg.LastSuccessAt = now
		cfg.ScheduleAnchorAt = now
		cfg.LastTestAt = now
		cfg.LastTestError = ""
		_ = s.saveConfigLocked(cfg)
	}
	s.cfgMu.Unlock()
	s.invalidateScope()
}

func (s *Service) recordRunFailure(now int64) {
	s.cfgMu.Lock()
	cfg, err := s.loadConfigLocked()
	if err == nil {
		cfg.ScheduleAnchorAt = now
		_ = s.saveConfigLocked(cfg)
	}
	s.cfgMu.Unlock()
}

// ---- backup run ---------------------------------------------------------

// RunTask executes one backup attempt for the task kernel. It prepares the
// staging snapshot, then either packs it into a local zip (本地文件夹 mode) or
// runs `restic backup --json` (Cloudflare R2 mode), records the outcome and
// applies the retention policy. Trigger is "manual" or "schedule".
func (s *Service) RunTask(ctx context.Context, trigger string, report ProgressFunc) RunResult {
	if report == nil {
		report = func(int, int, string, string, string) {}
	}
	if trigger != "schedule" {
		trigger = "manual"
	}
	cfg, err := s.loadConfig()
	if err != nil {
		return RunResult{Outcome: "failed", ErrorCode: "config", Error: err.Error(), Message: "读取备份配置失败"}
	}
	target, err := s.resolveTarget(cfg)
	if err != nil {
		msg := err.Error()
		if errors.Is(err, ErrNotConfigured) || errors.Is(err, ErrSecretRequired) {
			msg = "尚未完成备份目标配置"
		}
		return RunResult{Outcome: "failed", ErrorCode: "config", Error: msg, Message: "备份配置不完整"}
	}
	isLocal := target.Kind == TargetKindLocal
	var info ResticInfo
	if !isLocal {
		info = s.resticInfo()
		if !info.Available {
			return RunResult{Outcome: "failed", ErrorCode: "restic_unavailable", Error: info.Error, Message: "restic 组件不可用"}
		}
	}

	now := s.nowMs()
	runID, err := s.insertRun(trigger, now)
	if err != nil {
		s.logWarn("insert backup run failed", "err", err)
		runID = 0
	}
	defer func() { _ = os.RemoveAll(s.stagingDir) }()

	finishFailure := func(code, message string, retryable bool) RunResult {
		code = strings.TrimSpace(code)
		if code == "" {
			code = "restic"
		}
		s.finishRun(runID, RunFailed, "", 0, 0, code, message, s.nowMs())
		s.recordRunFailure(s.nowMs())
		s.emitUpdate()
		return RunResult{Outcome: "failed", ErrorCode: code, Error: message, Message: "备份失败", Retryable: retryable}
	}

	if isLocal {
		return s.runLocalBackupTask(ctx, cfg, target, trigger, report, runID, now, finishFailure)
	}

	report(0, 1, "步", "检查备份仓库", "")
	if err := s.ensureRepo(ctx, info, target, cfg); err != nil {
		if ctx.Err() != nil {
			s.finishRun(runID, RunCancelled, "", 0, 0, "cancelled", "已取消", s.nowMs())
			s.emitUpdate()
			return RunResult{Outcome: "cancelled", Message: "已取消"}
		}
		var coded *codedError
		if errors.As(err, &coded) {
			return finishFailure(coded.Code, coded.Message, coded.Retryable)
		}
		return finishFailure("network", resticErrorMessage(err, target.Bucket), true)
	}

	report(0, 1, "步", "准备快照文件", "正在生成 app.db 快照并收集文件")
	m, err := prepareStaging(ctx, s.dataDir, s.db, s.stagingDir, cfg, trigger, now)
	if err != nil {
		if ctx.Err() != nil {
			s.finishRun(runID, RunCancelled, "", 0, 0, "cancelled", "已取消", s.nowMs())
			s.emitUpdate()
			return RunResult{Outcome: "cancelled", Message: "已取消"}
		}
		return finishFailure("prepare", err.Error(), false)
	}
	report(1, 1, "步", "准备快照文件", fmt.Sprintf("%d 个文件", len(m.Files)))

	repo := repoURL(target.AccountID, target.Bucket, target.Prefix, cfg.DeviceID)
	env := s.resticEnv(target)
	args := append(s.resticBaseArgs(repo),
		"backup", ".",
		"--tag", "muse",
		"--tag", "trigger:"+trigger,
		"--host", cfg.DeviceName,
		"--json",
	)
	stats := &backupStats{}
	lastReport := time.Time{}
	runBackup := func() cmdResult {
		stats = &backupStats{}
		return s.runRestic(ctx, info, args, env, s.stagingDir, func(line string) {
			if !stats.applyLine(line) {
				return
			}
			if !lastReport.IsZero() && time.Since(lastReport) < 400*time.Millisecond && stats.Percent < 1 {
				return
			}
			lastReport = time.Now()
			report(stats.FilesDone, stats.TotalFiles, "个文件", "增量上传", fmt.Sprintf("%.0f%%", stats.Percent*100))
		})
	}
	res := runBackup()
	if ctx.Err() != nil {
		s.finishRun(runID, RunCancelled, "", 0, 0, "cancelled", "已取消", s.nowMs())
		s.emitUpdate()
		return RunResult{Outcome: "cancelled", Message: "已取消"}
	}
	if res.ExitCode != 0 && isLockOutput(res.Stderr, res.Stdout) {
		s.unlockRepo(ctx, info, target, cfg)
		res = runBackup()
	}
	if ctx.Err() != nil {
		s.finishRun(runID, RunCancelled, "", 0, 0, "cancelled", "已取消", s.nowMs())
		s.emitUpdate()
		return RunResult{Outcome: "cancelled", Message: "已取消"}
	}
	if res.ExitCode != 0 {
		failure := classifyResticFailure(res.Stderr, res.Stdout, target.Bucket)
		message := failure.Message
		if stats.ErrorMessage != "" {
			message = stats.ErrorMessage
		}
		if res.ExitCode == 3 {
			failure.Code = "partial"
			failure.Retryable = true
			if message == "" || failure.Message == "" {
				message = "部分文件读取失败，快照不完整"
			}
			message = "部分文件读取失败：" + message
		}
		return finishFailure(failure.Code, message, failure.Retryable)
	}
	if stats.SnapshotID == "" {
		// Older or altered restic builds may omit snapshot_id in the summary;
		// look it up from the snapshot list rather than failing a completed
		// backup.
		if snaps, err := s.listSnapshots(ctx, info, target, cfg); err == nil && len(snaps) > 0 {
			stats.SnapshotID = snaps[0].ID
		}
	}
	if stats.SnapshotID == "" {
		return finishFailure("restic", "备份完成但未返回快照 ID", false)
	}
	labels := manifestFileCount(m)
	s.finishRun(runID, RunSucceeded, stats.SnapshotID, stats.DataAdded, labels, "", "", s.nowMs())
	s.recordRunSuccess(s.nowMs())
	report(1, 1, "步", "清理旧快照", fmt.Sprintf("保留最近 %d 份", DefaultRetention))
	s.runRetention(ctx, info, target, cfg)
	s.emitUpdate()
	return RunResult{
		Outcome: "succeeded",
		Message: fmt.Sprintf("已上传 %s（快照 %s）", formatBytesHuman(stats.DataAdded), shortID(stats.SnapshotID)),
	}
}

// runLocalBackupTask is the 本地文件夹（ZIP） branch of RunTask: prepare the
// same curated/sanitized staging directory as R2 mode, pack it into a zip in
// the chosen folder, record the run and prune old archives. No restic binary
// or network is involved.
func (s *Service) runLocalBackupTask(
	ctx context.Context,
	cfg config,
	target targetConfig,
	trigger string,
	report ProgressFunc,
	runID int64,
	createdAt int64,
	finishFailure func(code, message string, retryable bool) RunResult,
) RunResult {
	report(0, 1, "步", "检查备份文件夹", "")
	if err := os.MkdirAll(target.LocalPath, 0o755); err != nil {
		return finishFailure("offline", localFolderMessage(target.LocalPath, err), true)
	}
	if info, err := os.Stat(target.LocalPath); err != nil || !info.IsDir() {
		return finishFailure("offline", localFolderMessage(target.LocalPath, err), true)
	}

	report(0, 1, "步", "准备快照文件", "正在生成 app.db 快照并收集文件")
	m, err := prepareStaging(ctx, s.dataDir, s.db, s.stagingDir, cfg, trigger, createdAt)
	if err != nil {
		if ctx.Err() != nil {
			s.finishRun(runID, RunCancelled, "", 0, 0, "cancelled", "已取消", s.nowMs())
			s.emitUpdate()
			return RunResult{Outcome: "cancelled", Message: "已取消"}
		}
		return finishFailure("prepare", err.Error(), false)
	}
	report(1, 1, "步", "准备快照文件", fmt.Sprintf("%d 个文件", len(m.Files)))

	zipName, zipSize, err := createBackupZip(ctx, s.stagingDir, target.LocalPath, m.CreatedAt, m, report)
	if err != nil {
		if ctx.Err() != nil {
			s.finishRun(runID, RunCancelled, "", 0, 0, "cancelled", "已取消", s.nowMs())
			s.emitUpdate()
			return RunResult{Outcome: "cancelled", Message: "已取消"}
		}
		return finishFailure("offline", localFolderMessage(target.LocalPath, err), true)
	}
	s.finishRun(runID, RunSucceeded, zipName, zipSize, manifestFileCount(m), "", "", s.nowMs())
	s.recordRunSuccess(s.nowMs())
	report(1, 1, "步", "清理旧快照", fmt.Sprintf("保留最近 %d 份", DefaultRetention))
	if err := pruneLocalBackups(target.LocalPath, DefaultRetention); err != nil {
		s.logWarn("prune local backups failed", "folder", target.LocalPath, "err", err)
	}
	s.emitUpdate()
	return RunResult{
		Outcome: "succeeded",
		Message: fmt.Sprintf("已导出 %s（%s）", zipName, formatBytesHuman(zipSize)),
	}
}

func manifestFileCount(m *manifest) int {
	if m == nil {
		return 0
	}
	if m.Totals.Files > 0 {
		return m.Totals.Files
	}
	return len(m.Files)
}

// runRetention keeps the newest DefaultRetention snapshots and prunes unused
// packs. Failures are logged and never fail the backup that just succeeded.
func (s *Service) runRetention(ctx context.Context, info ResticInfo, target targetConfig, cfg config) {
	repo := repoURL(target.AccountID, target.Bucket, target.Prefix, cfg.DeviceID)
	args := append(s.resticBaseArgs(repo),
		"forget",
		"--keep-last", strconv.Itoa(DefaultRetention),
		"--prune",
	)
	res := s.runRestic(ctx, info, args, s.resticEnv(target), "", nil)
	if res.ExitCode != 0 && ctx.Err() == nil {
		s.logWarn("restic retention failed", "detail", lastNonEmptyLine(res.Stderr))
	}
}

// ListSnapshots returns the restic snapshots tagged as Muse, newest first.
func (s *Service) ListSnapshots(ctx context.Context) ([]Snapshot, error) {
	cfg, err := s.loadConfig()
	if err != nil {
		return nil, err
	}
	target, err := s.resolveTarget(cfg)
	if err != nil {
		return nil, err
	}
	if target.Kind == TargetKindLocal {
		return listLocalSnapshots(target, cfg)
	}
	info := s.resticInfo()
	if !info.Available {
		return nil, errors.New(info.Error)
	}
	return s.listSnapshots(ctx, info, target, cfg)
}

func (s *Service) listSnapshots(ctx context.Context, info ResticInfo, target targetConfig, cfg config) ([]Snapshot, error) {
	repo := repoURL(target.AccountID, target.Bucket, target.Prefix, cfg.DeviceID)
	res := s.runRestic(ctx, info, append(s.resticBaseArgs(repo), "snapshots", "--json"), s.resticEnv(target), "", nil)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if res.ExitCode != 0 {
		if isRepoMissingOutput(res.Stderr, res.Stdout) {
			return []Snapshot{}, nil
		}
		failure := classifyResticFailure(res.Stderr, res.Stdout, target.Bucket)
		return nil, &codedError{Code: failure.Code, Message: failure.Message, Retryable: failure.Retryable}
	}
	snaps, err := parseSnapshotsJSON(res.Stdout, cfg.DeviceName)
	if err != nil {
		return nil, err
	}
	return snaps, nil
}

func formatBytesHuman(bytes int64) string {
	if bytes <= 0 {
		return "0 B"
	}
	units := []string{"B", "KB", "MB", "GB", "TB"}
	value := float64(bytes)
	i := 0
	for value >= 1024 && i < len(units)-1 {
		value /= 1024
		i++
	}
	if value >= 100 || i == 0 {
		return fmt.Sprintf("%.0f %s", value, units[i])
	}
	return fmt.Sprintf("%.1f %s", value, units[i])
}
