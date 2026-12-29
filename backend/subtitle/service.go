package subtitle

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha1"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"muse-app/backend/platform"
)

//go:embed worker/asr_worker.py
var workerScript []byte

const (
	// chunkSeconds is the target length of the audio slice handed to one worker
	// process. Twenty minutes keeps per-chunk resumability useful without
	// paying model load cost too often; actual boundaries are moved into nearby
	// silences (see chunking.go).
	chunkSeconds = 1200.0
)

// Service owns the subtitle pipeline: audio extraction, the faster-whisper
// worker, line cleaning, LLM proofreading/translation and output rendering.
// It is driven by the unified task kernel through RunTask and never writes the
// queue itself.
type Service struct {
	store     *Store
	dataDir   string
	ffmpegBin string
	emit      func(string, ...any)
	log       *slog.Logger

	loadConfig    func() (Config, error)
	chat          ChatClient
	videoSource   func(videoID int64) (*VideoSource, error)
	now           func() time.Time
	llmRetryDelay time.Duration

	models *ModelManager

	probeMu    sync.Mutex
	probeCache *probeCacheEntry
}

// NewService builds the subtitle service over the app database and data dir.
func NewService(store *Store, dataDir, ffmpegBin string, emit func(string, ...any), log *slog.Logger) *Service {
	if log == nil {
		log = slog.Default()
	}
	return &Service{
		store:         store,
		dataDir:       dataDir,
		ffmpegBin:     ffmpegBin,
		emit:          emit,
		log:           log,
		now:           time.Now,
		llmRetryDelay: time.Second,
		loadConfig: func() (Config, error) {
			return DefaultConfig(), nil
		},
		models: NewModelManager(dataDir, emit, log),
	}
}

// Models returns the on-demand model catalog/download manager.
func (s *Service) Models() *ModelManager { return s.models }

// SetConfigLoader wires the runtime configuration source.
func (s *Service) SetConfigLoader(load func() (Config, error)) {
	if load != nil {
		s.loadConfig = load
	}
}

// SetChatClient wires the OpenAI-compatible client used for proofreading and
// translation.
func (s *Service) SetChatClient(chat ChatClient) { s.chat = chat }

// chatPurposeGate is implemented by backend/llm.Client; test doubles without
// a purpose switch keep the pre-purpose behaviour (enabled when available).
type chatPurposeGate interface {
	SubtitlePolishEnabled() bool
}

func chatAllowsSubtitlePolish(chat ChatClient) bool {
	if gate, ok := chat.(chatPurposeGate); ok {
		return gate.SubtitlePolishEnabled()
	}
	return true
}

// SetVideoSource wires the favorite lookup supplied by the API façade.
func (s *Service) SetVideoSource(lookup func(videoID int64) (*VideoSource, error)) {
	s.videoSource = lookup
}

// Config returns the normalized runtime configuration.
func (s *Service) Config() Config {
	if s.loadConfig == nil {
		return DefaultConfig()
	}
	cfg, err := s.loadConfig()
	if err != nil {
		s.log.Warn("read subtitle config failed; using defaults", "err", err)
		return DefaultConfig()
	}
	return cfg.Normalize()
}

func (s *Service) nowMs() int64 { return s.now().UnixMilli() }

func (s *Service) emitUpdate(videoID int64) {
	if s.emit != nil {
		s.emit("video:subtitle:updated", videoID)
	}
}

// Get returns one video's subtitle record, or (nil, nil) when none exists.
// HasASS is filled from disk so the UI can offer backfill for historical
// Chinese-only records.
func (s *Service) Get(videoID int64) (*Record, error) {
	rec, err := s.store.Get(videoID)
	if err != nil || rec == nil {
		return rec, err
	}
	rec.HasASS = s.hasASSFile(videoID, rec)
	return rec, nil
}

// Stats returns record counts grouped by status.
func (s *Service) Stats() (map[string]int, error) { return s.store.CountByStatus() }

// Prepare queues a video: it clears cached intermediates when force is set
// (or when the source file changed) and stamps the row as queued.
func (s *Service) Prepare(videoID int64, force bool, sourceSize, sourceMTime int64) error {
	cfg := s.Config()
	rec, err := s.store.Get(videoID)
	if err != nil {
		return err
	}
	stale := rec != nil && (rec.SourceSize != sourceSize || rec.SourceMTime != sourceMTime)
	if force || stale {
		s.clearCache(videoID)
	}
	if err := s.store.MarkQueued(videoID, cfg.Language, s.ResolvedModelDir(cfg), s.nowMs()); err != nil {
		return err
	}
	s.emitUpdate(videoID)
	return nil
}

func (s *Service) subtitleDir(videoID int64) string {
	return filepath.Join(s.dataDir, RelativeDir, strconv.FormatInt(videoID, 10))
}

func (s *Service) workDir(videoID int64) string {
	return filepath.Join(s.dataDir, RelativeDir, "work", strconv.FormatInt(videoID, 10))
}

func (s *Service) clearCache(videoID int64) {
	dir := s.subtitleDir(videoID)
	for _, sub := range []string{"asr", "llm"} {
		_ = os.RemoveAll(filepath.Join(dir, sub))
	}
	_ = os.RemoveAll(s.workDir(videoID))
}

// Delete removes every generated file belonging to the video (data-dir copy,
// caches and sidecar copies) and the record. The source video is never touched.
func (s *Service) Delete(videoID int64) error {
	rec, err := s.store.Get(videoID)
	if err != nil {
		return err
	}
	_ = os.RemoveAll(s.subtitleDir(videoID))
	_ = os.RemoveAll(s.workDir(videoID))
	if rec != nil {
		for _, path := range rec.SidecarFiles {
			if strings.TrimSpace(path) == "" {
				continue
			}
			if abs, err := filepath.Abs(path); err == nil {
				_ = os.Remove(abs)
			}
		}
	}
	if err := s.store.Delete(videoID); err != nil {
		return err
	}
	s.emitUpdate(videoID)
	return nil
}

// CleanupLegacyJapaneseOutputs removes Japanese subtitle artifacts generated by
// older versions: data-dir ja.srt/ja.vtt files and sidecars ending in .ja.srt.
// For records without Chinese, the untagged .srt was Japanese and is removed
// too. Source videos are never touched; this runs once on app startup so
// players such as MPC-HC stop auto-loading a stale Japanese track.
func (s *Service) CleanupLegacyJapaneseOutputs() {
	if s == nil || s.store == nil {
		return
	}
	recs, err := s.store.listRecords()
	if err != nil {
		s.log.Warn("list subtitle records for japanese cleanup failed", "err", err)
		return
	}
	for _, rec := range recs {
		dir := s.subtitleDir(rec.VideoID)
		_ = os.Remove(filepath.Join(dir, "ja.srt"))
		_ = os.Remove(filepath.Join(dir, "ja.vtt"))
		_ = os.Remove(filepath.Join(dir, "ja.ass"))
		kept := make([]string, 0, len(rec.SidecarFiles))
		removed := false
		for _, raw := range rec.SidecarFiles {
			path := strings.TrimSpace(raw)
			if path == "" {
				removed = true
				continue
			}
			lower := strings.ToLower(path)
			taggedJA := strings.HasSuffix(lower, ".ja.srt") || strings.HasSuffix(lower, ".ja.vtt") ||
				strings.HasSuffix(lower, ".ja.ass")
			untaggedJA := !rec.HasZh &&
				(strings.HasSuffix(lower, ".srt") || strings.HasSuffix(lower, ".ass")) &&
				!strings.HasSuffix(lower, ".zh.srt")
			if taggedJA || untaggedJA {
				if abs, err := filepath.Abs(path); err == nil {
					_ = os.Remove(abs)
				}
				removed = true
				continue
			}
			kept = append(kept, path)
		}
		if removed || rec.HasJA || rec.JARelativePath != "" {
			if err := s.store.clearJapaneseOutputs(rec.VideoID, kept); err != nil {
				s.log.Warn("clear japanese subtitle metadata failed", "video", rec.VideoID, "err", err)
			}
		}
	}
	// Also sweep orphaned numeric subtitle directories so an old ja.srt/ja.vtt
	// cannot survive even if its database row was removed.
	root := filepath.Join(s.dataDir, RelativeDir)
	entries, err := os.ReadDir(root)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		if _, err := strconv.ParseInt(entry.Name(), 10, 64); err != nil {
			continue
		}
		dir := filepath.Join(root, entry.Name())
		_ = os.Remove(filepath.Join(dir, "ja.srt"))
		_ = os.Remove(filepath.Join(dir, "ja.vtt"))
		_ = os.Remove(filepath.Join(dir, "ja.ass"))
	}
}

// MarkPaused records that the running task was paused; the task kernel keeps
// the task in its paused state and resume re-enters RunTask.
func (s *Service) MarkPaused(videoID int64) {
	_ = s.store.MarkPaused(videoID, s.nowMs())
	s.emitUpdate(videoID)
}

// MarkCancelled records a cancellation from the task executor.
func (s *Service) MarkCancelled(videoID int64) {
	_ = s.store.MarkCancelled(videoID, s.nowMs())
	s.emitUpdate(videoID)
}

// Availability reports which generated subtitle languages exist per video.
func (s *Service) Availability() (map[int64]Languages, error) {
	return s.store.ListLanguages()
}

// SRT returns the plain Simplified Chinese fallback SRT body. The bytes always
// carry a UTF-8 BOM so Windows players and WebDAV clients decode CJK text
// correctly, including older data-dir copies written before the BOM rule
// existed. The styled bilingual track is served by ASS.
func (s *Service) SRT(videoID int64, lang string) ([]byte, error) {
	rec, err := s.store.Get(videoID)
	if err != nil {
		return nil, err
	}
	if rec == nil || !rec.HasZh {
		return nil, os.ErrNotExist
	}
	if lang == "" {
		lang = "zh"
	}
	if lang != "zh" {
		return nil, os.ErrNotExist
	}
	path := filepath.Join(s.subtitleDir(videoID), "zh.srt")
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if !bytes.HasPrefix(data, []byte(utf8BOM)) {
		data = append([]byte(utf8BOM), data...)
	}
	return data, nil
}

// VTT returns the Simplified Chinese WebVTT body for LAN playback. lang may be
// "zh" or "".
func (s *Service) VTT(videoID int64, lang string) ([]byte, error) {
	rec, err := s.store.Get(videoID)
	if err != nil {
		return nil, err
	}
	if rec == nil || !rec.HasZh {
		return nil, os.ErrNotExist
	}
	if lang == "" {
		lang = "zh"
	}
	if lang != "zh" {
		return nil, os.ErrNotExist
	}
	path := filepath.Join(s.subtitleDir(videoID), "zh.vtt")
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return data, nil
}

// ASS returns the styled bilingual ASS body (Chinese primary line, smaller
// Japanese secondary line). The UTF-8 BOM matches the SRT fallback so Windows
// players decode CJK text correctly.
func (s *Service) ASS(videoID int64) ([]byte, error) {
	rec, err := s.store.Get(videoID)
	if err != nil {
		return nil, err
	}
	if rec == nil || !rec.HasZh {
		return nil, os.ErrNotExist
	}
	path := filepath.Join(s.subtitleDir(videoID), "zh.ass")
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if !bytes.HasPrefix(data, []byte(utf8BOM)) {
		data = append([]byte(utf8BOM), data...)
	}
	return data, nil
}

// HasASS reports whether a styled bilingual ASS file exists for the video.
// Older records generated before ASS output keep HasZh=true but only have the
// SRT fallback, so the WebDAV tree uses this to expose only files that exist.
func (s *Service) HasASS(videoID int64) bool {
	if s == nil || s.store == nil {
		return false
	}
	rec, err := s.store.Get(videoID)
	if err != nil || rec == nil {
		return false
	}
	return s.hasASSFile(videoID, rec)
}

func (s *Service) hasASSFile(videoID int64, rec *Record) bool {
	if rec == nil || !rec.HasZh {
		return false
	}
	info, err := os.Stat(filepath.Join(s.subtitleDir(videoID), "zh.ass"))
	return err == nil && !info.IsDir() && info.Size() > 0
}

// PendingBackfillIDs lists historical records that have Chinese subtitles but
// no styled bilingual ASS yet.
func (s *Service) PendingBackfillIDs() []int64 {
	if s == nil || s.store == nil {
		return nil
	}
	recs, err := s.store.listRecords()
	if err != nil {
		s.log.Warn("list subtitle records for backfill failed", "err", err)
		return nil
	}
	ids := make([]int64, 0)
	for _, rec := range recs {
		if s.hasASSFile(rec.VideoID, rec) {
			continue
		}
		if rec.HasZh {
			ids = append(ids, rec.VideoID)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids
}

// BackfillCheck reports whether the LLM needed for reverse translation is
// configured and its subtitle-purpose switch is enabled.
func (s *Service) BackfillCheck() error {
	if s.chat == nil {
		return errors.New("尚未配置 LLM，无法把中文字幕翻译成日文；请先到 设置 → LLM 配置")
	}
	if !chatAllowsSubtitlePolish(s.chat) {
		return errors.New("LLM 的「字幕润色」用途未启用；请到 设置 → LLM 配置 → 用途 开启")
	}
	if !s.chat.Available() {
		return errors.New("LLM 当前不可用，无法把中文字幕翻译成日文；请先到 设置 → LLM 配置")
	}
	return nil
}

// RunBackfillTask upgrades one historical Chinese-only subtitle into the
// styled bilingual ASS + SRT pair by translating existing zh.srt back into
// Japanese with the LLM. It never runs ASR and never clears the ASR cache, so
// it is cheap for an existing library and safe to retry batch by batch.
func (s *Service) RunBackfillTask(ctx context.Context, videoID int64, reporter Reporter) RunResult {
	cfg := s.Config()
	if s.videoSource == nil {
		return failedResult("subtitle_config", "字幕服务未初始化", false)
	}
	rec, err := s.store.Get(videoID)
	if err != nil {
		return failedResult("subtitle_source", "无法读取字幕记录："+err.Error(), false)
	}
	if rec == nil || !rec.HasZh {
		return failedResult("subtitle_source", "该影片还没有中文字幕，无法回填双语", false)
	}
	srtPath := filepath.Join(s.subtitleDir(videoID), "zh.srt")
	data, err := os.ReadFile(srtPath)
	if err != nil {
		return failedResult("subtitle_source", "中文字幕文件不可用，无法回填双语", false)
	}
	lines := ParseSRT(data)
	if len(lines) == 0 {
		return failedResult("subtitle_empty", "中文字幕里没有可翻译的台词", false)
	}
	if problem := s.BackfillCheck(); problem != nil {
		return failedResult("subtitle_config", problem.Error(), false)
	}
	src, srcErr := s.videoSource(videoID)
	if srcErr != nil || src == nil {
		if srcErr != nil {
			s.log.Warn("read video source for subtitle backfill failed", "video", videoID, "err", srcErr)
		}
		src = &VideoSource{ID: videoID, FileName: filepath.Base(rec.ZhRelativePath)}
	}

	now := s.nowMs()
	language := rec.Language
	if strings.TrimSpace(language) == "" {
		language = cfg.Language
	}
	if err := s.store.MarkRunning(videoID, language, rec.ASRModel, now); err != nil {
		s.log.Warn("mark subtitle backfill running failed", "video", videoID, "err", err)
	}
	s.emitUpdate(videoID)

	lastStore := time.Time{}
	lastWrittenPct := -1.0
	step := "回填日语"
	report := func(done, total int, message string) {
		pct := 0.0
		if total > 0 && done > 0 {
			pct = float64(done) / float64(total)
		}
		nowTime := time.Now()
		if lastWrittenPct >= 0 && pct-lastWrittenPct < 0.01 && nowTime.Sub(lastStore) < 3*time.Second && pct < 1 {
			return
		}
		lastStore = nowTime
		lastWrittenPct = pct
		if reporter != nil {
			_ = reporter.Progress(done, total, "行", step, message, src.FileName)
		}
		_ = s.store.UpdateProgress(videoID, pct*0.95, step, message, s.nowMs())
		s.emitUpdate(videoID)
	}

	llmDir := filepath.Join(s.subtitleDir(videoID), "llm")
	_ = os.MkdirAll(llmDir, 0o755)
	modelName := s.chat.Model()
	hydrated := hydrateJapaneseFromTranslateCache(lines, llmDir)
	system := backfillJapaneseSystemPrompt(src)
	out := make([]Line, 0, len(lines))
	totalBatches := (len(lines) + llmBatchSize - 1) / llmBatchSize
	warnings := make([]string, 0)
	batchFailures := 0
	missingJa := 0
	for b := 0; b < totalBatches; b++ {
		if ctx.Err() != nil {
			return RunResult{Outcome: OutcomeCancelled}
		}
		lo := b * llmBatchSize
		hi := lo + llmBatchSize
		if hi > len(lines) {
			hi = len(lines)
		}
		batch := lines[lo:hi]
		msg := fmt.Sprintf("第 %d/%d 批", b+1, totalBatches)
		report(lo, len(lines), msg)
		result := append([]Line(nil), batch...)
		missingIdx := make([]int, 0, len(batch))
		for i := range batch {
			if strings.TrimSpace(batch[i].JA) == "" {
				missingIdx = append(missingIdx, i)
			}
		}
		if len(missingIdx) > 0 {
			missingLines := make([]Line, len(missingIdx))
			for i, idx := range missingIdx {
				missingLines[i] = batch[idx]
			}
			user := backfillUserPrompt(missingLines)
			cachePath := filepath.Join(llmDir, batchCacheKey("backfill-ja", b, modelName, system, user))
			translated, cached := loadLLMBatchCache(cachePath, len(missingLines))
			if !cached {
				res, err := s.backfillBatch(ctx, src, missingLines)
				if err != nil {
					if ctx.Err() != nil {
						return RunResult{Outcome: OutcomeCancelled}
					}
					batchFailures++
					warnings = append(warnings, fmt.Sprintf("第 %d 批日文回填失败，保留中文字幕（%v）", b+1, err))
					res = fallbackBackfillLines(missingLines)
				} else if saveErr := saveLLMBatchCache(cachePath, res); saveErr != nil {
					s.log.Warn("save subtitle llm cache failed", "video", videoID, "stage", "backfill-ja", "err", saveErr)
				}
				translated = res
			}
			for i, idx := range missingIdx {
				result[idx].JA = translated[i].JA
			}
		}
		for _, line := range result {
			if strings.TrimSpace(line.JA) == "" {
				missingJa++
			}
		}
		out = append(out, result...)
		report(hi, len(lines), msg)
	}
	if hydrated > 0 {
		s.log.Info("subtitle backfill reused cached japanese", "video", videoID, "hydrated", hydrated)
	}
	if ctx.Err() != nil {
		return RunResult{Outcome: OutcomeCancelled}
	}

	if missingJa > 0 {
		warnings = append(warnings, fmt.Sprintf("%d 行缺少日文译文，仅显示中文字幕", missingJa))
	}
	// Sidecars are written only when the source video is currently mounted;
	// otherwise the upgraded subtitles still live in the Muse data directory.
	writeSrc := *src
	if strings.TrimSpace(writeSrc.Path) == "" || writeSrc.Remote {
		writeSrc.Path = ""
	} else if info, statErr := os.Stat(writeSrc.Path); statErr != nil || info.IsDir() {
		warnings = append(warnings, "影片文件当前不可用，双语字幕只保存在 Muse 数据目录")
		writeSrc.Path = ""
	}
	sidecars, writeWarnings, err := s.writeOutputs(videoID, &writeSrc, out, true, cfg)
	if writeSrc.Path == "" {
		// Keep tracking any sidecars written by an earlier version so Delete
		// can still remove them once the source disk is mounted again.
		sidecars = append([]string(nil), rec.SidecarFiles...)
	}
	if err != nil {
		finishErr := "写入字幕文件失败：" + err.Error()
		_ = s.store.Finish(videoID, FinishResult{
			Status: StatusFailed, HasZh: rec.HasZh, Error: finishErr, Message: finishErr,
			DurationMs: rec.DurationMs, SegmentCount: rec.SegmentCount,
			ZhRelativePath: rec.ZhRelativePath, SidecarFiles: rec.SidecarFiles,
			SourceSize: rec.SourceSize, SourceMTime: rec.SourceMTime,
			ASRModel: rec.ASRModel, ASRVersion: rec.ASRVersion,
			LLM: rec.LLMModel, PromptVersion: rec.PromptVersion,
		}, s.nowMs())
		s.emitUpdate(videoID)
		return failedResult("subtitle_io", finishErr, true)
	}
	warnings = append(warnings, writeWarnings...)

	status := StatusReady
	outcome := OutcomeSucceeded
	if batchFailures > 0 || missingJa > 0 {
		status = StatusPartial
		outcome = OutcomePartial
	}
	message := fmt.Sprintf("已回填日文并生成中日双语字幕，共 %d 条", len(out))
	if len(warnings) > 0 {
		message += "；" + strings.Join(warnings, "；")
	}
	finish := FinishResult{
		Status:         status,
		HasZh:          true,
		DurationMs:     rec.DurationMs,
		SegmentCount:   len(out),
		ZhRelativePath: RelativeDir + "/" + strconv.FormatInt(videoID, 10) + "/zh.srt",
		SidecarFiles:   sidecars,
		SourceSize:     rec.SourceSize,
		SourceMTime:    rec.SourceMTime,
		ASRModel:       rec.ASRModel,
		ASRVersion:     rec.ASRVersion,
		LLM:            modelName,
		PromptVersion:  rec.PromptVersion,
		Message:        message,
	}
	if finish.PromptVersion == "" {
		finish.PromptVersion = PromptVersion
	}
	if status == StatusPartial {
		finish.Error = strings.Join(warnings, "；")
		if finish.Error == "" {
			finish.Error = "部分日文回填未完成"
		}
	}
	if err := s.store.Finish(videoID, finish, s.nowMs()); err != nil {
		s.log.Warn("save subtitle backfill result failed", "video", videoID, "err", err)
	}
	s.emitUpdate(videoID)
	s.log.Info("subtitle backfilled", "video", videoID, "lines", len(out), "status", status, "warnings", len(warnings))
	return RunResult{Outcome: outcome, Message: message, Error: finish.Error, ErrorCode: func() string {
		if status == StatusPartial {
			return "subtitle_partial"
		}
		return ""
	}()}
}

// RunResult helpers.
func failedResult(code, message string, retryable bool) RunResult {
	return RunResult{Outcome: OutcomeFailed, ErrorCode: code, Error: message, Message: message, Retryable: retryable}
}

// RunTask executes the whole pipeline for one favorite. It is safe to call
// again after a pause or a crash: completed ASR chunks and LLM batches are
// loaded from disk caches.
func (s *Service) RunTask(ctx context.Context, videoID int64, reporter Reporter) RunResult {
	cfg := s.Config()
	if s.videoSource == nil {
		return failedResult("subtitle_config", "字幕服务未初始化", false)
	}
	src, err := s.videoSource(videoID)
	if err != nil {
		return failedResult("subtitle_source", "无法读取影片记录："+err.Error(), false)
	}
	if src.Remote {
		return failedResult("subtitle_source", "网盘影片暂不支持本机语音识别，请使用本地文件", false)
	}
	info, err := os.Stat(src.Path)
	if err != nil || info.IsDir() {
		return failedResult("subtitle_source", "影片文件不可用（磁盘未接入或文件缺失）", false)
	}
	if info.Size() <= 0 {
		return failedResult("subtitle_source", "影片文件为空", false)
	}
	if strings.TrimSpace(s.ffmpegBin) == "" {
		return failedResult("subtitle_config", "未找到 ffmpeg，无法提取音轨", false)
	}
	if problem := s.ModelProblem(cfg); problem != "" {
		return failedResult("subtitle_model", problem+"。请到 设置 → 字幕 下载模型或填写自定义模型目录", false)
	}
	pythonPath := ResolvePythonPath(cfg.PythonPath)
	if pythonPath == "" {
		return failedResult("subtitle_config", "未找到 Python 解释器：请到 设置 → 字幕 填写已安装 faster-whisper 的 Python 路径", false)
	}
	modelDir := s.ResolvedModelDir(cfg)
	cfg.ModelDir = modelDir
	cfg.PythonPath = pythonPath

	now := s.nowMs()
	if err := s.store.MarkRunning(videoID, cfg.Language, modelDir, now); err != nil {
		s.log.Warn("mark subtitle running failed", "video", videoID, "err", err)
	}
	s.emitUpdate(videoID)

	workDir := s.workDir(videoID)
	defer func() { _ = os.RemoveAll(workDir) }()

	// Throttle both kernel and record writes: the ASR worker emits one event
	// per segment, which can be thousands for a film.
	lastStore := time.Time{}
	lastWrittenPct := -1.0
	lastStepName := ""
	report := func(done, total int, unit, step, message string) {
		pct := 0.0
		if total > 0 && done > 0 {
			pct = float64(done) / float64(total)
			if pct > 1 {
				pct = 1
			}
		}
		nowTime := time.Now()
		if step == lastStepName && step == "语音识别" && lastWrittenPct >= 0 &&
			pct-lastWrittenPct < 0.01 && nowTime.Sub(lastStore) < 3*time.Second && pct < 1 {
			return
		}
		if step != lastStepName || nowTime.Sub(lastStore) >= 3*time.Second || pct >= 1 {
			lastStore = nowTime
			lastWrittenPct = pct
			lastStepName = step
			if reporter != nil {
				_ = reporter.Progress(done, total, unit, step, message, src.FileName)
			}
			_ = s.store.UpdateProgress(videoID, pct*0.95, step, message, s.nowMs())
			s.emitUpdate(videoID)
		}
	}

	fail := func(code, message string, retryable bool) RunResult {
		_ = s.store.Finish(videoID, FinishResult{
			Status: StatusFailed, Error: message, Message: message,
			SourceSize: info.Size(), SourceMTime: info.ModTime().UnixMilli(),
			ASRModel: cfg.ModelDir, ASRVersion: ASRVersion, PromptVersion: PromptVersion,
		}, s.nowMs())
		s.emitUpdate(videoID)
		return failedResult(code, message, retryable)
	}

	// 1. Extract the audio track once and reuse it across chunk worker runs.
	wavPath := filepath.Join(workDir, "audio.wav")
	if !wavUsable(wavPath) {
		report(0, 0, "", "抽取音频", "正在从影片提取音轨")
		if err := s.extractAudio(ctx, src.Path, wavPath); err != nil {
			if ctx.Err() != nil {
				return RunResult{Outcome: OutcomeCancelled}
			}
			return fail("subtitle_audio", "提取音轨失败："+err.Error(), true)
		}
	}
	track, err := openWavTrack(wavPath)
	if err != nil {
		// A track left by an interrupted or older extraction may be malformed;
		// drop it so the next attempt extracts it again.
		_ = os.Remove(wavPath)
		return fail("subtitle_audio", "读取音轨失败："+err.Error(), true)
	}
	defer track.close()
	duration := track.duration()
	if duration <= 0 {
		return fail("subtitle_audio", "音轨长度无效，无法识别", false)
	}

	// 2. Speech recognition, one cached result per silence-aligned chunk. The
	// cache is keyed by a signature of the chunk's audio, model and settings,
	// so a moved boundary, a replaced model or a changed setting recomputes
	// only what it affects.
	levels, err := track.levels()
	if err != nil {
		return fail("subtitle_audio", "分析音轨失败："+err.Error(), true)
	}
	spans := planChunks(duration, detectPauses(levels), levels)
	asrDir := filepath.Join(s.subtitleDir(videoID), "asr")
	_ = os.MkdirAll(asrDir, 0o755)
	model := modelFingerprint(cfg.ModelDir)
	var segments []Segment
	for i, span := range spans {
		if ctx.Err() != nil {
			return RunResult{Outcome: OutcomeCancelled}
		}
		stepMsg := fmt.Sprintf("第 %d/%d 段", i+1, len(spans))
		pcmHash, err := track.hash(span.start, span.end)
		if err != nil {
			return fail("subtitle_audio", "读取音轨失败："+err.Error(), true)
		}
		signature := asrCacheSignature(cfg, model, pcmHash)
		cached, ok := loadASRCache(asrDir, i, signature)
		if !ok {
			chunkWav := wavPath
			if len(spans) > 1 {
				chunkWav = filepath.Join(workDir, fmt.Sprintf("chunk-%03d.wav", i))
				if err := track.cut(chunkWav, span.start, span.end); err != nil {
					return fail("subtitle_audio", "切分音轨失败："+err.Error(), true)
				}
			}
			report(int(span.start), int(duration), "秒", "语音识别", stepMsg)
			segs, err := s.runWorker(ctx, cfg, chunkWav, filepath.Join(workDir, fmt.Sprintf("chunk-%03d.json", i)), func(processed float64) {
				report(int(span.start+processed), int(duration), "秒", "语音识别", stepMsg)
			})
			if len(spans) > 1 {
				_ = os.Remove(chunkWav)
			}
			if err != nil {
				if ctx.Err() != nil {
					return RunResult{Outcome: OutcomeCancelled}
				}
				return fail("subtitle_asr", "语音识别失败："+err.Error(), true)
			}
			cached = asrChunk{Model: cfg.ModelDir, Signature: signature, Offset: span.start, Duration: span.end - span.start, Segments: segs}
			saveASRCache(asrDir, i, cached)
		}
		for _, seg := range cached.Segments {
			segments = append(segments, shiftSegment(seg, span.start))
		}
		report(int(span.end), int(duration), "秒", "语音识别", stepMsg)
	}
	pruneASRCache(asrDir, len(spans))

	// 3. Deterministic cleaning and cue building before any LLM sees the text.
	// Moan/backchannel spam is dropped here so the LLM never sees (and the
	// viewer never reads) cue after cue of "あー…はぁ…".
	lines := BuildLines(CleanSegments(segments), MaxLineRunes)
	lines, vocalisations := FilterVocalisations(lines)
	if vocalisations > 0 {
		s.log.Info("filtered vocalisation cues", "video", videoID,
			"dropped", vocalisations, "kept", len(lines))
	}
	if len(lines) == 0 {
		return fail("subtitle_empty", "未识别到可用的日语语音（可能整段为音乐或非对白）", false)
	}

	// 4. LLM proofreading + Simplified Chinese translation, batch by batch.
	var warnings []string
	var batchFailures int
	hasZh := false
	finalLines := lines
	translateZh := cfg.TranslateZh
	if !translateZh {
		warnings = append(warnings, "未开启简体中文翻译，不会生成字幕")
	}
	llmPurpose := chatAllowsSubtitlePolish(s.chat)
	llmAvailable := llmPurpose && s.chat != nil && s.chat.Available()
	if translateZh && llmPurpose && !llmAvailable {
		warnings = append(warnings, "LLM 未配置，未进行校对与翻译")
	}
	if llmAvailable {
		llmDir := filepath.Join(s.subtitleDir(videoID), "llm")
		_ = os.MkdirAll(llmDir, 0o755)
		modelName := s.chat.Model()
		out := make([]Line, 0, len(lines))
		totalBatches := (len(lines) + llmBatchSize - 1) / llmBatchSize
		for b := 0; b < totalBatches; b++ {
			if ctx.Err() != nil {
				return RunResult{Outcome: OutcomeCancelled}
			}
			lo := b * llmBatchSize
			hi := lo + llmBatchSize
			if hi > len(lines) {
				hi = len(lines)
			}
			batch := lines[lo:hi]
			report(lo, len(lines), "行", "AI 校对与翻译", fmt.Sprintf("第 %d/%d 批", b+1, totalBatches))

			// Stage 1: Japanese-only proofreading and non-speech removal.
			polishSystem := polishSystemPrompt(src)
			polishUser := llmUserPrompt(batch)
			polishCache := filepath.Join(llmDir, batchCacheKey("polish", b, modelName, polishSystem, polishUser))
			polished, ok := loadLLMBatchCache(polishCache, len(batch))
			if ok {
				polished = retimeCachedLines(polished, batch)
			}
			if !ok {
				res, warn, err := s.polishBatch(ctx, src, batch)
				if err != nil {
					if ctx.Err() != nil {
						return RunResult{Outcome: OutcomeCancelled}
					}
					batchFailures++
					warnings = append(warnings, fmt.Sprintf("第 %d 批日语润色失败，保留原始日语（%v）", b+1, err))
					res = batch
				} else {
					if warn != "" {
						warnings = append(warnings, fmt.Sprintf("第 %d 批：%s", b+1, warn))
					}
					if saveErr := saveLLMBatchCache(polishCache, res); saveErr != nil {
						s.log.Warn("save subtitle llm cache failed", "video", videoID, "stage", "polish", "err", saveErr)
					}
				}
				polished = res
			}

			// Stage 2: translate only the polished Japanese lines.
			result := polished
			if translateZh && len(polished) > 0 {
				translateSystem := translateSystemPrompt(src)
				translateUser := llmUserPrompt(polished)
				translateCache := filepath.Join(llmDir, batchCacheKey("translate", b, modelName, translateSystem, translateUser))
				translated, cached := loadLLMBatchCache(translateCache, len(polished))
				if cached {
					translated = retimeCachedLines(translated, polished)
				}
				if !cached {
					res, warn, err := s.translateBatch(ctx, src, polished)
					if err != nil {
						if ctx.Err() != nil {
							return RunResult{Outcome: OutcomeCancelled}
						}
						batchFailures++
						warnings = append(warnings, fmt.Sprintf("第 %d 批中文翻译失败，保留已润色日语（%v）", b+1, err))
						res = fallbackTranslatedLines(polished)
					} else {
						if warn != "" {
							batchFailures++
							warnings = append(warnings, fmt.Sprintf("第 %d 批：%s", b+1, warn))
						} else if saveErr := saveLLMBatchCache(translateCache, res); saveErr != nil {
							s.log.Warn("save subtitle llm cache failed", "video", videoID, "stage", "translate", "err", saveErr)
						}
					}
					translated = res
				}
				result = translated
			}

			for _, line := range result {
				if strings.TrimSpace(line.ZH) != "" {
					hasZh = true
				}
			}
			out = append(out, result...)
			report(hi, len(lines), "行", "AI 校对与翻译", fmt.Sprintf("第 %d/%d 批", b+1, totalBatches))
		}
		finalLines = out
	}

	// Never emit a Chinese subtitle whose cue count silently fell behind the
	// polished lines: a missing translation must keep the Japanese fallback
	// visible, and any remaining mismatch is reported as partial.
	if hasZh {
		rendered := 0
		for i := range finalLines {
			if cueText(finalLines[i], "zh") == "" {
				finalLines[i].ZH = finalLines[i].JA
			}
			if cueText(finalLines[i], "zh") != "" {
				rendered++
			}
		}
		if rendered != len(finalLines) {
			batchFailures++
			warnings = append(warnings, fmt.Sprintf("字幕条目不完整：应有 %d 条，实际 %d 条", len(finalLines), rendered))
		}
	}

	// 5. Render and write outputs: canonical copy in the data dir, optional
	// sidecars next to the source video.
	sidecars, writeWarnings, err := s.writeOutputs(videoID, src, finalLines, hasZh, cfg)
	if err != nil {
		return fail("subtitle_io", "写入字幕文件失败："+err.Error(), true)
	}
	warnings = append(warnings, writeWarnings...)

	status := StatusReady
	outcome := OutcomeSucceeded
	if !hasZh || batchFailures > 0 {
		status = StatusPartial
		outcome = OutcomePartial
	}
	message := fmt.Sprintf("已生成中日双语字幕，共 %d 条", len(finalLines))
	if !hasZh {
		message = fmt.Sprintf("未生成中文字幕（共识别 %d 条日语台词）", len(finalLines))
	}
	if len(warnings) > 0 {
		message += "；" + strings.Join(warnings, "；")
	}
	dirName := strconv.FormatInt(videoID, 10)
	zhRel := ""
	if hasZh {
		zhRel = RelativeDir + "/" + dirName + "/zh.srt"
	}
	llmModel := ""
	if llmAvailable {
		llmModel = s.chat.Model()
	}
	finish := FinishResult{
		Status:         status,
		HasZh:          hasZh,
		DurationMs:     int64(duration * 1000),
		SegmentCount:   len(finalLines),
		ZhRelativePath: zhRel,
		SidecarFiles:   sidecars,
		SourceSize:     info.Size(),
		SourceMTime:    info.ModTime().UnixMilli(),
		ASRModel:       cfg.ModelDir,
		ASRVersion:     ASRVersion,
		LLM:            llmModel,
		PromptVersion:  PromptVersion,
		Message:        message,
		Error:          "",
	}
	if status == StatusPartial {
		finish.Error = strings.Join(warnings, "；")
		if finish.Error == "" {
			finish.Error = "未生成完整的中文字幕"
		}
	}
	if err := s.store.Finish(videoID, finish, s.nowMs()); err != nil {
		s.log.Warn("save subtitle result failed", "video", videoID, "err", err)
	}
	s.emitUpdate(videoID)
	s.log.Info("subtitle generated", "video", videoID, "lines", len(finalLines), "hasZh", hasZh, "status", status, "warnings", len(warnings))
	return RunResult{Outcome: outcome, Message: message, Error: finish.Error, ErrorCode: func() string {
		if status == StatusPartial {
			return "subtitle_partial"
		}
		return ""
	}()}
}

// ---- audio extraction ----

func wavUsable(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir() && info.Size() > 44
}

func wavDurationSeconds(path string) float64 {
	track, err := openWavTrack(path)
	if err != nil {
		return 0
	}
	defer track.close()
	return track.duration()
}

func (s *Service) extractAudio(ctx context.Context, videoPath, wavPath string) error {
	if err := os.MkdirAll(filepath.Dir(wavPath), 0o755); err != nil {
		return err
	}
	_ = os.Remove(wavPath)
	args := []string{
		"-nostdin", "-hide_banner", "-loglevel", "error", "-y",
		"-i", videoPath,
		"-map", "0:a:0", "-vn", "-ac", "1", "-ar", "16000", "-c:a", "pcm_s16le",
		"-f", "wav", wavPath,
	}
	cmd := platform.CommandContext(ctx, s.ffmpegBin, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		_ = os.Remove(wavPath)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		if len(msg) > 400 {
			msg = msg[len(msg)-400:]
		}
		return errors.New(msg)
	}
	if !wavUsable(wavPath) {
		_ = os.Remove(wavPath)
		return errors.New("影片没有可用的音轨")
	}
	return nil
}

// ---- ASR worker ----

type asrChunk struct {
	Version   string    `json:"version"`
	Signature string    `json:"signature"`
	Model     string    `json:"model"`
	Offset    float64   `json:"offset"`
	Duration  float64   `json:"duration"`
	Segments  []Segment `json:"segments"`
}

func asrCachePath(dir string, idx int) string {
	return filepath.Join(dir, fmt.Sprintf("chunk-%03d.json", idx))
}

// loadASRCache returns chunk idx only when it was produced for exactly this
// signature; entries from older versions carry no signature and never match.
func loadASRCache(dir string, idx int, signature string) (asrChunk, bool) {
	var cached asrChunk
	data, err := os.ReadFile(asrCachePath(dir, idx))
	if err != nil {
		return cached, false
	}
	if err := json.Unmarshal(data, &cached); err != nil {
		return cached, false
	}
	if cached.Version != ASRVersion || cached.Signature == "" || cached.Signature != signature {
		return cached, false
	}
	return cached, true
}

// pruneASRCache drops cached chunks beyond the planned count, left behind when
// a change in audio or planning yields fewer chunks than a previous run.
func pruneASRCache(dir string, count int) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasPrefix(name, "chunk-") || !strings.HasSuffix(name, ".json") {
			continue
		}
		n, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(name, "chunk-"), ".json"))
		if err != nil || n < count {
			continue
		}
		_ = os.Remove(filepath.Join(dir, name))
	}
}

func saveASRCache(dir string, idx int, chunk asrChunk) {
	chunk.Version = ASRVersion
	data, err := json.Marshal(chunk)
	if err != nil {
		return
	}
	if err := writeAtomic(asrCachePath(dir, idx), data); err != nil {
		// Cache is an optimization; a read-only cache dir must not fail a run.
		return
	}
}

func shiftSegment(seg Segment, offset float64) Segment {
	seg.Start += offset
	seg.End += offset
	if len(seg.Words) > 0 {
		words := make([]Word, len(seg.Words))
		for i, w := range seg.Words {
			w.Start += offset
			w.End += offset
			words[i] = w
		}
		seg.Words = words
	}
	return seg
}

func (s *Service) ensureWorkerScript() (string, error) {
	path := filepath.Join(s.dataDir, RelativeDir, "worker", "asr_worker.py")
	if existing, err := os.ReadFile(path); err == nil && bytes.Equal(existing, workerScript) {
		return path, nil
	}
	if err := writeAtomic(path, workerScript); err != nil {
		return "", err
	}
	return path, nil
}

type workerEvent struct {
	Type      string  `json:"type"`
	Stage     string  `json:"stage"`
	Processed float64 `json:"processed"`
	Duration  float64 `json:"duration"`
	Message   string  `json:"message"`
	Segments  int     `json:"segments"`
}

func (s *Service) runWorker(ctx context.Context, cfg Config, wavPath, outPath string, onProgress func(processed float64)) ([]Segment, error) {
	script, err := s.ensureWorkerScript()
	if err != nil {
		return nil, fmt.Errorf("无法释放识别脚本：%w", err)
	}
	_ = os.Remove(outPath)
	args := []string{
		"-u", script,
		"--audio", wavPath,
		"--model", cfg.ModelDir,
		"--language", cfg.Language,
		"--output", outPath,
		"--device", cfg.Device,
		"--compute-type", cfg.ComputeType,
	}
	cmd := platform.CommandContext(ctx, cfg.PythonPath, args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("无法启动识别进程：%w", err)
	}

	workerMsg := ""
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || !strings.HasPrefix(line, "{") {
			continue
		}
		var ev workerEvent
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			continue
		}
		switch ev.Type {
		case "progress":
			if onProgress != nil {
				onProgress(ev.Processed)
			}
		case "error":
			workerMsg = ev.Message
		}
	}
	waitErr := cmd.Wait()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if waitErr != nil {
		msg := workerMsg
		if msg == "" {
			msg = lastLines(strings.TrimSpace(stderr.String()), 3)
		}
		if msg == "" {
			msg = waitErr.Error()
		}
		return nil, errors.New(msg)
	}
	data, err := os.ReadFile(outPath)
	if err != nil {
		return nil, fmt.Errorf("识别进程未生成结果文件：%w", err)
	}
	var parsed struct {
		Segments []Segment `json:"segments"`
	}
	if err := json.Unmarshal(data, &parsed); err != nil {
		return nil, fmt.Errorf("识别结果无法解析：%w", err)
	}
	return parsed.Segments, nil
}

func lastLines(text string, n int) string {
	if text == "" {
		return ""
	}
	lines := strings.Split(text, "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, " | ")
}

// ---- LLM batch cache ----

// retimeCachedLines keeps the text of a cached reply but takes the cue timings
// from the lines the reply was requested for. The cache stores whole cues, so
// without this a later change to cue timing would be undone by an old reply.
func retimeCachedLines(cached, requested []Line) []Line {
	for i := range cached {
		if i < len(requested) {
			cached[i].Start = requested[i].Start
			cached[i].End = requested[i].End
		}
	}
	return cached
}

func loadLLMBatchCache(path string, expected int) ([]Line, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	var lines []Line
	if err := json.Unmarshal(data, &lines); err != nil {
		return nil, false
	}
	if len(lines) > expected || (expected > 0 && len(lines) == 0) {
		return nil, false
	}
	return lines, true
}

func saveLLMBatchCache(path string, lines []Line) error {
	data, err := json.Marshal(lines)
	if err != nil {
		return err
	}
	return writeAtomic(path, data)
}

// ---- output writing ----

func (s *Service) writeOutputs(videoID int64, src *VideoSource, lines []Line, hasZh bool, cfg Config) (sidecars []string, warnings []string, err error) {
	dir := s.subtitleDir(videoID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, nil, err
	}
	// Older versions wrote ja.srt/ja.vtt and a tagged <video>.ja.srt sidecar;
	// remove them so players such as MPC-HC cannot pick a stale Japanese-only
	// track over the new bilingual pair.
	_ = os.Remove(filepath.Join(dir, "ja.srt"))
	_ = os.Remove(filepath.Join(dir, "ja.vtt"))
	_ = os.Remove(filepath.Join(dir, "ja.ass"))
	zhSRT := ""
	zhASS := ""
	if hasZh {
		zhASS = RenderASS(lines, cfg.Style)
		if err := writeAtomic(filepath.Join(dir, "zh.ass"), []byte(zhASS)); err != nil {
			return nil, nil, err
		}
		zhSRT = RenderSRT(lines, "zh")
		if err := writeAtomic(filepath.Join(dir, "zh.srt"), []byte(zhSRT)); err != nil {
			return nil, nil, err
		}
		if err := writeAtomic(filepath.Join(dir, "zh.vtt"), []byte(RenderVTT(lines, "zh"))); err != nil {
			return nil, nil, err
		}
	} else {
		_ = os.Remove(filepath.Join(dir, "zh.ass"))
		_ = os.Remove(filepath.Join(dir, "zh.srt"))
		_ = os.Remove(filepath.Join(dir, "zh.vtt"))
	}

	if strings.TrimSpace(src.Path) != "" {
		targets, legacy := sidecarTargets(src.Path, src.FileName, hasZh)
		for _, old := range legacy {
			_ = os.Remove(old)
		}
		if cfg.WriteSidecar {
			for _, target := range targets {
				content := zhSRT
				if target.format == "ass" {
					content = zhASS
				}
				if err := writeAtomic(target.path, []byte(content)); err != nil {
					warnings = append(warnings, fmt.Sprintf("写入影片目录字幕 %s 失败（%v）", filepath.Base(target.path), err))
					continue
				}
				sidecars = append(sidecars, target.path)
			}
		}
	}
	meta, _ := json.MarshalIndent(map[string]any{
		"videoId":       videoID,
		"language":      cfg.Language,
		"hasZh":         hasZh,
		"segmentCount":  len(lines),
		"asrModel":      cfg.ModelDir,
		"asrVersion":    ASRVersion,
		"promptVersion": PromptVersion,
		"generatedAt":   s.nowMs(),
	}, "", "  ")
	if err := writeAtomic(filepath.Join(dir, "meta.json"), meta); err != nil {
		warnings = append(warnings, "写入 meta.json 失败（"+err.Error()+"）")
	}
	return sidecars, warnings, nil
}

func sha1Hex(text string) string {
	sum := sha1.Sum([]byte(text))
	return hex.EncodeToString(sum[:])
}
