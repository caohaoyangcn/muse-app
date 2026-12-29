package api

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"muse-app/backend/subtitle"
	"muse-app/backend/tasks"
)

// VideoSubtitleState is the detail-panel read model for one favorite: the
// durable subtitle record plus the latest subtitle task (if any) and whether
// the global pipeline is paused.
type VideoSubtitleState struct {
	Record         *subtitle.Record `json:"record,omitempty"`
	Task           *tasks.Task      `json:"task,omitempty"`
	PipelinePaused bool             `json:"pipelinePaused"`
}

// SubtitlePipelineState is the one-click pause/resume read model shown in the
// task center and detail panel.
type SubtitlePipelineState struct {
	Paused          bool    `json:"paused"`
	Queued          int     `json:"queued"`
	Running         int     `json:"running"`
	PausedTasks     int     `json:"pausedTasks"`
	Ready           int     `json:"ready"`
	Partial         int     `json:"partial"`
	Failed          int     `json:"failed"`
	CurrentVideoID  int64   `json:"currentVideoId,omitempty"`
	CurrentName     string  `json:"currentName,omitempty"`
	CurrentStep     string  `json:"currentStep,omitempty"`
	CurrentProgress float64 `json:"currentProgress,omitempty"`
}

// SubtitleSetupState is everything the settings page and detail-panel gate
// need to render the lazy model download flow: the saved config, the resolved
// active model directory, the catalog/download snapshot and Python environment.
type SubtitleSetupState struct {
	Config           subtitle.Config            `json:"config"`
	ResolvedModelDir string                     `json:"resolvedModelDir"`
	Models           []subtitle.ModelStatus     `json:"models"`
	Environment      subtitle.EnvironmentStatus `json:"environment"`
	ModelReady       bool                       `json:"modelReady"`
	ModelProblem     string                     `json:"modelProblem,omitempty"`
	Ready            bool                       `json:"ready"`
	// BackfillPending counts historical records with Chinese subtitles but no
	// styled bilingual ASS yet.
	BackfillPending int    `json:"backfillPending"`
	BackfillReady   bool   `json:"backfillReady"`
	BackfillProblem string `json:"backfillProblem,omitempty"`
}

// SetSubtitleService wires the subtitle pipeline into the façade.
func (l *Library) SetSubtitleService(svc *subtitle.Service) { l.subtitles = svc }

// SetSubtitleConfigSettings wires the persisted model/environment config. The
// same loader feeds the service so editing settings takes effect immediately.
func (l *Library) SetSubtitleConfigSettings(load func() (subtitle.Config, error), save func(subtitle.Config) error) {
	l.subtitleConfigLoad = load
	l.subtitleConfigSave = save
	if l.subtitles != nil && load != nil {
		l.subtitles.SetConfigLoader(load)
	}
}

func (l *Library) subtitleConfig() (subtitle.Config, error) {
	if l.subtitleConfigLoad == nil {
		return subtitle.DefaultConfig(), nil
	}
	cfg, err := l.subtitleConfigLoad()
	if err != nil {
		return subtitle.DefaultConfig(), err
	}
	return cfg.Normalize(), nil
}

// SetSubtitlePauseSettings wires the persisted global pause switch.
func (l *Library) SetSubtitlePauseSettings(load func() (bool, error), save func(bool) error) {
	l.subtitlePausedLoad = load
	l.subtitlePausedSave = save
}

func (l *Library) subtitlePaused() bool {
	if l.subtitlePausedLoad == nil {
		return false
	}
	paused, err := l.subtitlePausedLoad()
	if err != nil {
		return false
	}
	return paused
}

func (l *Library) requireSubtitle() (*subtitle.Service, *tasks.Manager, error) {
	if l.subtitles == nil {
		return nil, nil, errors.New("字幕服务未初始化")
	}
	manager, err := l.taskManager()
	if err != nil {
		return nil, nil, err
	}
	return l.subtitles, manager, nil
}

func (l *Library) latestSubtitleTask(videoID int64) *tasks.Task {
	manager, err := l.taskManager()
	if err != nil {
		return nil
	}
	all, err := manager.List(tasks.Query{Types: []tasks.Type{tasks.TypeSubtitle}})
	if err != nil {
		return nil
	}
	var latest *tasks.Task
	for i := range all {
		if all[i].VideoID != videoID && all[i].SubjectID != strconv.FormatInt(videoID, 10) {
			continue
		}
		if latest == nil || all[i].ID > latest.ID {
			t := all[i]
			latest = &t
		}
	}
	return latest
}

// VideoSubtitle returns the subtitle state for one favorite. A missing record
// is reported as a state with nil Record, not an error.
func (l *Library) VideoSubtitle(videoID int64) (*VideoSubtitleState, error) {
	if l.subtitles == nil {
		return &VideoSubtitleState{PipelinePaused: l.subtitlePaused()}, nil
	}
	rec, err := l.subtitles.Get(videoID)
	if err != nil {
		return nil, err
	}
	return &VideoSubtitleState{
		Record:         rec,
		Task:           l.latestSubtitleTask(videoID),
		PipelinePaused: l.subtitlePaused(),
	}, nil
}

// sourceDrive returns the filesystem volume for path (for example "E:" on
// Windows) so the task scheduler can avoid running two subtitle tasks from the
// same disk at once when another disk's task is queued.
func sourceDrive(path string) string {
	return strings.ToUpper(strings.TrimSpace(filepath.VolumeName(path)))
}

// EnqueueVideoSubtitle adds one favorite to the subtitle pipeline. It is
// idempotent: an active subtitle task for the same video is reused. No
// library-wide pass exists; only this explicit call queues work.
func (l *Library) EnqueueVideoSubtitle(videoID int64, force bool) (*VideoSubtitleState, error) {
	svc, manager, err := l.requireSubtitle()
	if err != nil {
		return nil, err
	}
	if problem := svc.ModelProblem(svc.Config()); problem != "" {
		return nil, errors.New(problem + "。请先到 设置 → 字幕 下载模型")
	}
	if status := svc.ProbeEnvironment(false); !status.Available {
		return nil, errors.New("faster-whisper 环境尚未就绪，请先到 设置 → 字幕 完成环境配置")
	}
	if l.videos == nil {
		return nil, errors.New("视频服务未初始化")
	}
	v, err := l.videos.Get(videoID)
	if err != nil {
		return nil, err
	}
	if v.IsRemote() {
		return nil, errors.New("网盘影片暂不支持本机语音识别，请使用本地文件")
	}
	info, statErr := os.Stat(v.Path)
	if statErr != nil || info.IsDir() {
		return nil, errors.New("影片文件不可用（磁盘未接入或文件缺失）")
	}
	if err := svc.Prepare(videoID, force, info.Size(), info.ModTime().UnixMilli()); err != nil {
		return nil, err
	}
	payload, _ := json.Marshal(map[string]any{
		"force":       force,
		"sourceDrive": sourceDrive(v.Path),
	})
	task, _, err := manager.Enqueue(tasks.NewTask{
		Type:         tasks.TypeSubtitle,
		Title:        "生成字幕",
		Description:  "日语语音识别、LLM 校对与简体中文翻译",
		SubjectKind:  tasks.SubjectVideo,
		SubjectID:    strconv.FormatInt(videoID, 10),
		SubjectTitle: l.taskVideoTitle(videoID),
		VideoID:      videoID,
		Trigger:      tasks.TriggerManual,
		Payload:      payload,
		DedupeKey:    "subtitle:" + strconv.FormatInt(videoID, 10),
		MaxAttempts:  3,
	})
	if err != nil {
		return nil, err
	}
	if l.subtitlePaused() && task.ID > 0 && task.State != tasks.StateFinished {
		if pauseErr := manager.Pause(task.ID); pauseErr != nil && l.log != nil {
			l.log.Warn("pause queued subtitle task failed", "task", task.ID, "err", pauseErr)
		}
	}
	return l.VideoSubtitle(videoID)
}

// enqueueVideoSubtitleBackfill queues the cheap reverse-translation path for
// one historical Chinese-only record. It deliberately does not call Prepare:
// the ASR cache and existing zh.srt must stay untouched.
func (l *Library) enqueueVideoSubtitleBackfill(videoID int64) error {
	svc, manager, err := l.requireSubtitle()
	if err != nil {
		return err
	}
	if err := svc.BackfillCheck(); err != nil {
		return err
	}
	rec, err := svc.Get(videoID)
	if err != nil {
		return err
	}
	if rec == nil || !rec.HasZh {
		return errors.New("该影片还没有中文字幕，无法回填双语")
	}
	if l.videos == nil {
		return errors.New("视频服务未初始化")
	}
	v, err := l.videos.GetAny(videoID)
	if err != nil {
		return err
	}
	if v.DeletedAt > 0 {
		return errors.New("回收站中的影片无法回填双语")
	}
	sourcePath := v.Path
	if sourcePath == "" {
		sourcePath = v.RemotePath
	}
	payload, _ := json.Marshal(map[string]any{
		"mode":        "backfill",
		"sourceDrive": sourceDrive(sourcePath),
	})
	task, _, err := manager.Enqueue(tasks.NewTask{
		Type:         tasks.TypeSubtitle,
		Title:        "回填双语字幕",
		Description:  "把已有中文字幕翻译成日文，生成双语 ASS 与中文 SRT 兜底",
		SubjectKind:  tasks.SubjectVideo,
		SubjectID:    strconv.FormatInt(videoID, 10),
		SubjectTitle: l.taskVideoTitle(videoID),
		VideoID:      videoID,
		Trigger:      tasks.TriggerManual,
		Payload:      payload,
		DedupeKey:    "subtitle:" + strconv.FormatInt(videoID, 10),
		MaxAttempts:  3,
	})
	if err != nil {
		return err
	}
	if l.subtitlePaused() && task.ID > 0 && task.State != tasks.StateFinished {
		if pauseErr := manager.Pause(task.ID); pauseErr != nil && l.log != nil {
			l.log.Warn("pause queued subtitle backfill failed", "task", task.ID, "err", pauseErr)
		}
	}
	return nil
}

// EnqueueVideoSubtitleBackfill upgrades one historical Chinese subtitle to the
// bilingual ASS + SRT pair by translating its Chinese cues back into Japanese.
func (l *Library) EnqueueVideoSubtitleBackfill(videoID int64) (*VideoSubtitleState, error) {
	if _, _, err := l.requireSubtitle(); err != nil {
		return nil, err
	}
	if err := l.enqueueVideoSubtitleBackfill(videoID); err != nil {
		return nil, err
	}
	return l.VideoSubtitle(videoID)
}

// BackfillMissingSubtitles queues backfill tasks for every historical record
// that has Chinese subtitles but no bilingual ASS yet. Invalid or trashed
// videos are skipped; the returned count is how many were queued.
func (l *Library) BackfillMissingSubtitles() (int, error) {
	svc, _, err := l.requireSubtitle()
	if err != nil {
		return 0, err
	}
	if err := svc.BackfillCheck(); err != nil {
		return 0, err
	}
	ids := svc.PendingBackfillIDs()
	queued := 0
	for _, id := range ids {
		if err := l.enqueueVideoSubtitleBackfill(id); err != nil {
			if l.log != nil {
				l.log.Warn("enqueue subtitle backfill failed", "video", id, "err", err)
			}
			continue
		}
		queued++
	}
	return queued, nil
}

// CancelVideoSubtitle cancels active subtitle work for one favorite. Generated
// files from a previous completed run stay until DeleteVideoSubtitle.
func (l *Library) CancelVideoSubtitle(videoID int64) error {
	svc, manager, err := l.requireSubtitle()
	if err != nil {
		return err
	}
	if _, err := manager.CancelBySubject(tasks.TypeSubtitle, tasks.SubjectVideo, strconv.FormatInt(videoID, 10)); err != nil {
		return err
	}
	svc.MarkCancelled(videoID)
	return nil
}

// DeleteVideoSubtitle cancels active work and removes generated subtitle files
// (data-dir copies, caches and sidecars next to the video). The video file is
// never touched.
func (l *Library) DeleteVideoSubtitle(videoID int64) error {
	svc, manager, err := l.requireSubtitle()
	if err != nil {
		return err
	}
	_, _ = manager.CancelBySubject(tasks.TypeSubtitle, tasks.SubjectVideo, strconv.FormatInt(videoID, 10))
	return svc.Delete(videoID)
}

// SubtitlePipelineState returns the global pipeline snapshot.
func (l *Library) SubtitlePipelineState() (*SubtitlePipelineState, error) {
	if l.subtitles == nil {
		return &SubtitlePipelineState{Paused: l.subtitlePaused()}, nil
	}
	state := &SubtitlePipelineState{Paused: l.subtitlePaused()}
	if stats, err := l.subtitles.Stats(); err == nil {
		state.Ready = stats[subtitle.StatusReady]
		state.Partial = stats[subtitle.StatusPartial]
		state.Failed = stats[subtitle.StatusFailed]
	}
	manager, err := l.taskManager()
	if err != nil {
		return state, nil
	}
	all, err := manager.List(tasks.Query{Types: []tasks.Type{tasks.TypeSubtitle}})
	if err != nil {
		return state, nil
	}
	for i := range all {
		t := all[i]
		if t.State == tasks.StateFinished {
			continue
		}
		switch t.State {
		case tasks.StateQueued:
			state.Queued++
		case tasks.StateRunning:
			state.Running++
			if state.CurrentVideoID == 0 {
				state.CurrentVideoID = t.VideoID
				state.CurrentName = strings.TrimSpace(t.SubjectTitle)
				if state.CurrentName == "" {
					state.CurrentName = strings.TrimSpace(t.Progress.Current)
				}
				state.CurrentStep = t.Progress.Current
				if t.Progress.Total > 0 {
					state.CurrentProgress = float64(t.Progress.Done) / float64(t.Progress.Total)
				}
			}
		case tasks.StatePaused:
			state.PausedTasks++
		}
	}
	return state, nil
}

// PauseSubtitlePipeline is the one-click "don't use the GPU now" switch: it
// persists the paused flag and pauses every queued or running subtitle task.
// The running faster-whisper process is killed at the next cooperative stop,
// and idle recognition processes are stopped at once rather than after their
// idle timeout; finished ASR chunks and LLM batches are cached for resume.
func (l *Library) PauseSubtitlePipeline() (*SubtitlePipelineState, error) {
	if subs, manager, err := l.requireSubtitle(); err != nil {
		return nil, err
	} else {
		if l.subtitlePausedSave != nil {
			if err := l.subtitlePausedSave(true); err != nil {
				return nil, err
			}
		}
		all, err := manager.List(tasks.Query{
			Types:  []tasks.Type{tasks.TypeSubtitle},
			States: []tasks.State{tasks.StateQueued, tasks.StateRunning},
		})
		if err != nil {
			return nil, err
		}
		for _, t := range all {
			if err := manager.Pause(t.ID); err != nil && l.log != nil {
				l.log.Warn("pause subtitle task failed", "task", t.ID, "err", err)
			}
		}
		subs.RetireIdleWorkers()
	}
	return l.SubtitlePipelineState()
}

// ResumeSubtitlePipeline clears the persisted pause flag and re-queues every
// paused subtitle task.
func (l *Library) ResumeSubtitlePipeline() (*SubtitlePipelineState, error) {
	if _, manager, err := l.requireSubtitle(); err != nil {
		return nil, err
	} else {
		if l.subtitlePausedSave != nil {
			if err := l.subtitlePausedSave(false); err != nil {
				return nil, err
			}
		}
		all, err := manager.List(tasks.Query{
			Types:  []tasks.Type{tasks.TypeSubtitle},
			States: []tasks.State{tasks.StatePaused},
		})
		if err != nil {
			return nil, err
		}
		for _, t := range all {
			if err := manager.Resume(t.ID); err != nil && l.log != nil {
				l.log.Warn("resume subtitle task failed", "task", t.ID, "err", err)
			}
		}
	}
	return l.SubtitlePipelineState()
}

// SubtitleVTT returns the WebVTT body for LAN playback, preferring Simplified
// Chinese when available.
func (l *Library) SubtitleVTT(videoID int64, lang string) ([]byte, error) {
	if l.subtitles == nil {
		return nil, errors.New("字幕服务未初始化")
	}
	return l.subtitles.VTT(videoID, lang)
}

// subtitleSourceLookup builds the favorite lookup the subtitle service uses.
// It lives in the façade so the service never reads the videos table directly.
func (l *Library) subtitleSourceLookup(videoID int64) (*subtitle.VideoSource, error) {
	if l.videos == nil {
		return nil, errors.New("视频服务未初始化")
	}
	v, err := l.videos.GetAny(videoID)
	if err != nil {
		return nil, err
	}
	// GetAny reads the videos row only; attach the shared read-model projections
	// so scraped code/title/cast/tags reach the LLM just like they reach the UI.
	l.attachReadModelOne(v)
	src := &subtitle.VideoSource{
		ID:            v.ID,
		Path:          v.Path,
		FileName:      v.FileName,
		Title:         v.Title,
		OriginalTitle: v.JavTitle,
		TitleZh:       v.JavTitleZh,
		Code:          v.JavCode,
		Actors:        append([]string(nil), v.Actors...),
		Tags:          append([]string(nil), v.Tags...),
		DurationMs:    v.DurationMs,
		FileSize:      v.FileSize,
		Remote:        v.IsRemote(),
	}
	// Studio/series/release date are part of the scanned JAV detail and are not
	// projected onto every Video row. Missing metadata is not fatal: subtitles
	// still run with whatever fields exist.
	if l.jav != nil {
		if d, detailErr := l.jav.Get(videoID); detailErr == nil && d != nil {
			src.Studio = d.Studio
			src.Series = d.Series
			if d.ReleaseUnix != nil {
				src.ReleaseUnix = *d.ReleaseUnix
			}
			if src.Code == "" {
				src.Code = d.Code
			}
			if src.OriginalTitle == "" {
				src.OriginalTitle = d.Title
			}
			if src.TitleZh == "" {
				src.TitleZh = d.TitleZh
			}
			if len(src.Actors) == 0 {
				src.Actors = append([]string(nil), d.Actors...)
			}
			if len(src.Tags) == 0 {
				src.Tags = append([]string(nil), d.Tags...)
			}
		}
	}
	if src.Title == "" {
		src.Title = src.OriginalTitle
	}
	if src.Title == "" {
		src.Title = src.TitleZh
	}
	if src.Path == "" {
		src.Path = v.RemotePath
	}
	return src, nil
}

// SubtitleSourceLookup is exposed for main wiring (the subtitle service is
// built before the Library is fully assembled).
func (l *Library) SubtitleSourceLookup() func(int64) (*subtitle.VideoSource, error) {
	return l.subtitleSourceLookup
}

// SubtitleSetup returns the settings snapshot for the lazy model download flow.
func (l *Library) SubtitleSetup() (*SubtitleSetupState, error) {
	if l.subtitles == nil {
		return nil, errors.New("字幕服务未初始化")
	}
	cfg, err := l.subtitleConfig()
	if err != nil {
		return nil, err
	}
	svc := l.subtitles
	problem := svc.ModelProblem(cfg)
	env := svc.ProbeEnvironment(false)
	state := &SubtitleSetupState{
		Config:           cfg,
		ResolvedModelDir: svc.ResolvedModelDir(cfg),
		Models:           svc.Models().Snapshot(),
		Environment:      env,
		ModelReady:       problem == "",
		ModelProblem:     problem,
		Ready:            problem == "" && env.Available,
		BackfillPending:  len(svc.PendingBackfillIDs()),
		BackfillReady:    true,
	}
	if checkErr := svc.BackfillCheck(); checkErr != nil {
		state.BackfillReady = false
		state.BackfillProblem = checkErr.Error()
	}
	return state, nil
}

// SetSubtitleConfig validates and persists the subtitle model/environment
// configuration edited on 设置 → 字幕. The concurrency setting is applied to
// both the recognition worker pool and the task scheduler immediately, without
// restarting the app or interrupting running tasks.
func (l *Library) SetSubtitleConfig(cfg subtitle.Config) error {
	if err := subtitle.ValidateConfig(cfg); err != nil {
		return err
	}
	if l.subtitleConfigSave == nil {
		return errors.New("字幕设置存储未初始化")
	}
	normalized := cfg.Normalize()
	if err := l.subtitleConfigSave(normalized); err != nil {
		return err
	}
	if l.subtitles != nil {
		l.subtitles.SetConcurrency(normalized.Concurrency)
		if l.subtitleConfigLoad != nil {
			l.subtitles.SetConfigLoader(l.subtitleConfigLoad)
		}
	}
	if l.tasks != nil {
		if err := l.tasks.SetConcurrency(tasks.TypeSubtitle, normalized.Concurrency); err != nil && l.log != nil {
			l.log.Warn("apply subtitle task concurrency failed", "err", err)
		}
	}
	return nil
}

// ProbeSubtitleEnvironment re-checks the configured Python interpreter.
func (l *Library) ProbeSubtitleEnvironment(force bool) (subtitle.EnvironmentStatus, error) {
	if l.subtitles == nil {
		return subtitle.EnvironmentStatus{}, errors.New("字幕服务未初始化")
	}
	return l.subtitles.ProbeEnvironment(force), nil
}

// StartSubtitleModelDownload starts or resumes downloading one catalog model.
// An empty source uses the persisted download-source preference.
func (l *Library) StartSubtitleModelDownload(modelID, source string) (subtitle.DownloadState, error) {
	if l.subtitles == nil {
		return subtitle.DownloadState{}, errors.New("字幕服务未初始化")
	}
	if strings.TrimSpace(source) == "" {
		cfg, err := l.subtitleConfig()
		if err != nil {
			return subtitle.DownloadState{}, err
		}
		source = cfg.DownloadSource
	}
	if subtitle.NormalizeDownloadSource(source) == "" {
		return subtitle.DownloadState{}, errors.New("不支持的下载源")
	}
	return l.subtitles.Models().Start(modelID, source)
}

// CancelSubtitleModelDownload cancels an active model download, keeping any
// partial files for a later resume.
func (l *Library) CancelSubtitleModelDownload(modelID string) (subtitle.DownloadState, error) {
	if l.subtitles == nil {
		return subtitle.DownloadState{}, errors.New("字幕服务未初始化")
	}
	return l.subtitles.Models().Cancel(modelID)
}

// DeleteSubtitleModel removes downloaded model files from the Muse data dir.
func (l *Library) DeleteSubtitleModel(modelID string) error {
	if l.subtitles == nil {
		return errors.New("字幕服务未初始化")
	}
	return l.subtitles.Models().Delete(modelID)
}
