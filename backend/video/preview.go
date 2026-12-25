package video

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"sync"
	"time"

	"muse-app/backend/thumbnail"
)

// Hover / long-press previews.
//
// A preview is a silent looping montage generated on demand and cached in the
// database and on disk. It shares one queue between desktop hover and mobile
// long-press, but deliberately lives outside 精彩时刻 and the task center: it is
// a disposable cache, not user-owned content. Only ready and failed are durable
// (video_previews); queued and running exist only in memory and are lost on
// restart, where the next hover simply asks again.
//
// The source video is never modified. Remote favorites are refused before they
// can be queued, so this worker only ever hands a local v.Path to ffmpeg.

const (
	// PreviewRelativeDir is the folder preview files live in, relative to the
	// data dir. It is "previews" (plural) on purpose: "preview" already holds
	// unconfirmed highlight previews.
	PreviewRelativeDir = "previews"

	// PreviewStatusReady means a playable cached preview exists.
	PreviewStatusReady = "ready"
	// PreviewStatusPending means the request was accepted and generation is
	// queued or running; the client polls again shortly.
	PreviewStatusPending = "pending"
	// PreviewStatusUnavailable means no preview can be served now (remote,
	// trashed, missing source, too short, failed within the cooldown, ...).
	PreviewStatusUnavailable = "unavailable"
	// PreviewStatusFailed is the persisted cache row after a generation error;
	// clients never receive it (they see unavailable).
	PreviewStatusFailed = "failed"

	// previewMaxQueued is how many not-yet-started requests the queue keeps.
	// Moving the pointer quickly over many cards (or holding several posters)
	// must not pile up work; overflow drops the oldest waiting request. The
	// running encode is never cancelled.
	previewMaxQueued = 4
	// previewFailedCooldown stops a repeatedly failing source from running
	// ffmpeg on every hover. A changed source fingerprint bypasses the cooldown.
	previewFailedCooldown = 10 * time.Minute
	// previewTimeout bounds one local ffmpeg run. A 4K60 source can take up to
	// the high teens of seconds for 15 seconds of output.
	previewTimeout = 45 * time.Second
	// previewMinDurationMs is the shortest source worth a preview.
	previewMinDurationMs int64 = 1000
)

// PreviewState is what both clients ask for when a hover or long-press begins.
// It is a command result, not part of the Video read model, so listing the
// library stays free of per-card preview metadata.
type PreviewState struct {
	Status    string `json:"status"`
	MediaPath string `json:"mediaPath,omitempty"`
	UpdatedAt int64  `json:"updatedAt,omitempty"`
}

// VideoPreview is one video_previews row: the durable cache entry.
//
// Exported because VideoRepository is implemented outside this package in
// tests; it is not returned by the public API (PreviewState is).
type VideoPreview struct {
	VideoID     int64
	MediaPath   string
	SourceSize  int64
	SourceMtime int64
	Bytes       int64
	Status      string
	Error       string
	UpdatedAt   int64
}

var (
	previewFileNamePattern = regexp.MustCompile(`^pv-(\d+)\.mp4$`)
	// previewPartPattern is the write-in-progress name. It is never served and
	// is cleaned at startup; the final file is renamed into place atomically.
	previewPartPattern = regexp.MustCompile(`^pv-(\d+)\.mp4\.part$`)
)

// PreviewFileName is the fixed base name for one favorite's preview.
func PreviewFileName(videoID int64) string {
	return "pv-" + strconv.FormatInt(videoID, 10) + ".mp4"
}

func previewRelativePath(videoID int64) string {
	return PreviewRelativeDir + "/" + PreviewFileName(videoID)
}

// ValidPreviewFileName reports whether name is exactly a generated preview
// file. Callers pass a base name, never a path.
func ValidPreviewFileName(name string) bool {
	return previewFileNamePattern.MatchString(name)
}

func validPreviewPartFileName(name string) bool {
	return previewPartPattern.MatchString(name)
}

func previewIDFromName(name string) (int64, bool) {
	match := previewFileNamePattern.FindStringSubmatch(name)
	if match == nil {
		return 0, false
	}
	id, err := strconv.ParseInt(match[1], 10, 64)
	if err != nil || id <= 0 {
		return 0, false
	}
	return id, true
}

// previewState owns the in-memory queue, the single worker and the seams tests
// use to describe ffmpeg and time without running either.
type previewState struct {
	mu      sync.Mutex
	cond    *sync.Cond
	queue   []int64
	pending map[int64]struct{} // waiting + running, for dedupe
	ctx     context.Context
	cancel  context.CancelFunc
	wg      sync.WaitGroup
	started bool
	closed  bool

	// batch is the optional full-library pass. It shares this mutex, worker
	// and pending set with the interactive queue; interactive requests always
	// win when both have work.
	batch previewBatchRun

	// Seams, wired by NewService or a test.
	now      func() int64
	generate func(ctx context.Context, videoPath string, durationMs int64, outPath string, timeout time.Duration) error
	fileSize func(path string) (int64, error)
}

func (s *Service) initPreviewState() {
	s.previews.cond = sync.NewCond(&s.previews.mu)
	s.previews.pending = make(map[int64]struct{})
	s.previews.now = nowMillis
	s.previews.fileSize = func(path string) (int64, error) {
		info, err := os.Stat(path)
		if err != nil {
			return 0, err
		}
		return info.Size(), nil
	}
	s.previews.generate = func(ctx context.Context, videoPath string, durationMs int64, outPath string, timeout time.Duration) error {
		return thumbnail.GenerateVideoPreview(ctx, s.ffmpegBin(), videoPath, durationMs, outPath, timeout)
	}
}

// StartVideoPreviews cleans .part leftovers from a previous process, starts
// the single preview worker, and — when the persisted startup switch is on —
// resumes the full-library batch pass. A second call does not restart the
// worker. Calling it is optional for on-demand previews: the first
// EnsureVideoPreview lazily starts the worker too, so the LAN server and tests
// do not depend on startup ordering.
func (s *Service) StartVideoPreviews() {
	s.previews.mu.Lock()
	if !s.previews.started {
		if s.previews.cond == nil {
			s.initPreviewState()
		}
		s.purgeStalePreviewPartsLocked()
		s.startPreviewWorkerLocked()
	}
	load := s.previews.batch.loadAuto
	s.previews.mu.Unlock()

	if load == nil {
		return
	}
	auto, err := load()
	if err != nil {
		s.log.Warn("read preview batch setting failed", "err", err)
		return
	}
	if !auto {
		return
	}
	s.previews.mu.Lock()
	alreadySettled := s.previews.batch.auto &&
		(s.previews.batch.status == PreviewBatchStatusRunning ||
			s.previews.batch.status == PreviewBatchStatusPaused ||
			s.previews.batch.status == PreviewBatchStatusDone)
	s.previews.mu.Unlock()
	if alreadySettled {
		return
	}
	if _, err := s.startPreviewBatchScan(); err != nil {
		s.log.Warn("start preview batch failed", "err", err)
	}
}

// CloseVideoPreviews cancels the running ffmpeg (if any), drops waiting work
// and waits for the worker. Durable rows and finished files are left alone.
func (s *Service) CloseVideoPreviews() {
	s.previews.mu.Lock()
	if !s.previews.started || s.previews.closed {
		s.previews.mu.Unlock()
		return
	}
	s.previews.closed = true
	s.previews.queue = nil
	if s.previews.cancel != nil {
		s.previews.cancel()
	}
	if s.previews.cond != nil {
		s.previews.cond.Broadcast()
	}
	s.previews.mu.Unlock()
	s.previews.wg.Wait()
}

// startPreviewWorkerLocked starts the worker; the caller holds previews.mu.
func (s *Service) startPreviewWorkerLocked() {
	if s.previews.started {
		return
	}
	if s.previews.cond == nil {
		s.initPreviewState()
	}
	s.previews.started = true
	s.previews.ctx, s.previews.cancel = context.WithCancel(context.Background())
	s.previews.wg.Add(1)
	go s.previewWorker()
}

// EnsureVideoPreview is the single entry point for both clients. It returns:
//   - ready when a cached file exists and still matches the source fingerprint;
//   - unavailable for remote, trashed, missing, offline, too-short or
//     recently-failed sources (never generating for them);
//   - pending after accepting the request into the in-memory queue.
//
// It is idempotent and cheap to poll while pending.
func (s *Service) EnsureVideoPreview(videoID int64) (*PreviewState, error) {
	v, err := s.repo.GetAny(videoID)
	if err != nil {
		return nil, err
	}
	if v.DeletedAt > 0 || v.IsRemote() || v.DurationMs < previewMinDurationMs {
		return previewUnavailable(), nil
	}
	_, info, err := s.previewSource(v)
	if err != nil {
		return previewUnavailable(), nil
	}

	s.previews.mu.Lock()
	_, waiting := s.previews.pending[videoID]
	s.previews.mu.Unlock()
	if waiting {
		return previewPending(), nil
	}

	size, mtime := info.Size(), info.ModTime().UnixNano()
	row, rowErr := s.repo.GetVideoPreview(videoID)
	if rowErr != nil && !errors.Is(rowErr, ErrNotFound) {
		return nil, rowErr
	}
	if rowErr == nil && row != nil {
		if row.Status == PreviewStatusReady &&
			row.SourceSize == size && row.SourceMtime == mtime &&
			s.previewFileOK(row.MediaPath) {
			return &PreviewState{
				Status:    PreviewStatusReady,
				MediaPath: row.MediaPath,
				UpdatedAt: row.UpdatedAt,
			}, nil
		}
		if row.Status == PreviewStatusFailed &&
			row.SourceSize == size && row.SourceMtime == mtime &&
			s.previews.now()-row.UpdatedAt < previewFailedCooldown.Milliseconds() {
			return previewUnavailable(), nil
		}
	}

	s.previews.mu.Lock()
	s.startPreviewWorkerLocked()
	s.enqueuePreviewLocked(videoID)
	s.previews.mu.Unlock()
	return previewPending(), nil
}

// ListVideoPreviews returns every durable preview cache row, ordered by video
// id. It reads the cache table only and never starts the worker or queues work.
func (s *Service) ListVideoPreviews() ([]VideoPreview, error) {
	return s.repo.ListVideoPreviews()
}

// VideoPreview returns one favorite's durable preview cache row, or nil when
// no preview has been cached. Read-only: unlike EnsureVideoPreview it never
// inspects the source file or queues generation.
func (s *Service) VideoPreview(videoID int64) (*VideoPreview, error) {
	row, err := s.repo.GetVideoPreview(videoID)
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return row, nil
}

func previewPending() *PreviewState {
	return &PreviewState{Status: PreviewStatusPending}
}

func previewUnavailable() *PreviewState {
	return &PreviewState{Status: PreviewStatusUnavailable}
}

// previewSource answers whether the local file can be read right now. Remote
// favorites never reach here. Missing file and detached volume both mean
// "unavailable" — there is nothing for the user to fix in the preview itself.
func (s *Service) previewSource(v *Video) (string, os.FileInfo, error) {
	if v.IsRemote() {
		return "", nil, errors.New("网盘视频不支持预览")
	}
	if root := s.volumeDetached(v.Path); root != "" {
		return "", nil, errors.New("磁盘未接入，无法生成预览")
	}
	info, err := s.stat(v.Path)
	if err != nil {
		return "", nil, errors.New("源文件缺失，无法生成预览")
	}
	if info == nil || info.IsDir() {
		return "", nil, errors.New("源文件缺失，无法生成预览")
	}
	return v.Path, info, nil
}

// previewFileOK reports whether a ready row still points at a non-empty
// preview inside the previews/ folder. Only the base name is trusted.
func (s *Service) previewFileOK(rel string) bool {
	if rel == "" {
		return false
	}
	name := filepath.Base(filepath.FromSlash(rel))
	if !ValidPreviewFileName(name) {
		return false
	}
	if s.previews.fileSize == nil {
		return false
	}
	size, err := s.previews.fileSize(filepath.Join(s.dataDir, PreviewRelativeDir, name))
	return err == nil && size > 0
}

func (s *Service) enqueuePreviewLocked(videoID int64) {
	if _, ok := s.previews.pending[videoID]; ok {
		return
	}
	if len(s.previews.queue) >= previewMaxQueued {
		oldest := s.previews.queue[0]
		s.previews.queue = s.previews.queue[1:]
		delete(s.previews.pending, oldest)
		s.log.Debug("preview queue full; dropped oldest", "dropped", oldest, "video", videoID)
	}
	s.previews.queue = append(s.previews.queue, videoID)
	s.previews.pending[videoID] = struct{}{}
	s.previews.cond.Signal()
}

type previewJob struct {
	id     int64
	batch  bool
	epoch  uint64
	ctx    context.Context
	cancel context.CancelFunc
}

// acquirePreviewJob blocks until the worker has something to do. Interactive
// requests are checked first on every wake-up; a batch job is only handed out
// when no hover / long-press request is waiting.
func (s *Service) acquirePreviewJob() (previewJob, bool) {
	s.previews.mu.Lock()
	defer s.previews.mu.Unlock()
	for {
		if s.previews.closed {
			return previewJob{}, false
		}
		if len(s.previews.queue) > 0 {
			id := s.previews.queue[0]
			s.previews.queue[0] = 0
			s.previews.queue = s.previews.queue[1:]
			return previewJob{id: id, ctx: s.previews.ctx}, true
		}
		if s.previews.batch.status == PreviewBatchStatusRunning {
			if job, ok := s.jobFromBatchLocked(); ok {
				return job, true
			}
		}
		s.previews.cond.Wait()
	}
}

// previewWorker renders queued videos one at a time. One worker is intentional:
// ffmpeg is CPU and disk bound, and interactive previews share it with the
// optional library-wide batch with priority over the batch.
func (s *Service) previewWorker() {
	defer s.previews.wg.Done()
	for {
		job, ok := s.acquirePreviewJob()
		if !ok {
			return
		}
		if job.batch {
			s.processPreviewBatchItem(job)
			continue
		}

		s.generateVideoPreview(job.ctx, job.id)

		s.previews.mu.Lock()
		delete(s.previews.pending, job.id)
		s.previews.mu.Unlock()
	}
}

type previewOutcome int

const (
	previewOutcomeSkipped previewOutcome = iota
	previewOutcomeReady
	previewOutcomeFailed
	previewOutcomeInterrupted
)

func (s *Service) generateVideoPreview(ctx context.Context, videoID int64) previewOutcome {
	v, err := s.repo.GetAny(videoID)
	if err != nil {
		return previewOutcomeSkipped
	}
	if v.DeletedAt > 0 || v.IsRemote() || v.DurationMs < previewMinDurationMs {
		return previewOutcomeSkipped
	}
	media, info, err := s.previewSource(v)
	if err != nil {
		return previewOutcomeSkipped
	}
	return s.generatePreviewForVideo(ctx, v, media, info)
}

func (s *Service) generatePreviewForVideo(ctx context.Context, v *Video, media string, info os.FileInfo) previewOutcome {
	dir := filepath.Join(s.dataDir, PreviewRelativeDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		s.log.Warn("create preview dir failed", "dir", dir, "err", err)
		return previewOutcomeFailed
	}
	outPath := filepath.Join(dir, PreviewFileName(v.ID))
	sourceSize, sourceMtime := info.Size(), info.ModTime().UnixNano()

	if genErr := s.previews.generate(ctx, media, v.DurationMs, outPath, previewTimeout); genErr != nil {
		if ctx.Err() != nil {
			// Shutdown, pause or a recheck interrupted ffmpeg. Keep whatever
			// previous row/file existed; the next attempt retries from scratch.
			return previewOutcomeInterrupted
		}
		_ = os.Remove(outPath)
		s.savePreviewFailure(v.ID, sourceSize, sourceMtime, previewErrorText("生成预览失败："+genErr.Error()))
		return previewOutcomeFailed
	}

	bytes, statErr := s.previews.fileSize(outPath)
	if statErr != nil || bytes <= 0 {
		_ = os.Remove(outPath)
		s.savePreviewFailure(v.ID, sourceSize, sourceMtime, "生成预览失败：输出文件无效")
		return previewOutcomeFailed
	}
	saved, saveErr := s.repo.SaveVideoPreview(&VideoPreview{
		VideoID:     v.ID,
		MediaPath:   previewRelativePath(v.ID),
		SourceSize:  sourceSize,
		SourceMtime: sourceMtime,
		Bytes:       bytes,
		Status:      PreviewStatusReady,
		UpdatedAt:   s.previews.now(),
	})
	if saveErr != nil {
		_ = os.Remove(outPath)
		s.log.Warn("save preview failed", "video", v.ID, "err", saveErr)
		return previewOutcomeFailed
	}
	if !saved {
		// The favorite was permanently deleted while ffmpeg ran. Its row is
		// gone, so the file must go too instead of becoming an orphan.
		_ = os.Remove(outPath)
		return previewOutcomeSkipped
	}
	s.log.Info("preview generated", "video", v.ID, "bytes", bytes, "path", previewRelativePath(v.ID))
	return previewOutcomeReady
}

func (s *Service) savePreviewFailure(videoID, sourceSize, sourceMtime int64, message string) {
	saved, err := s.repo.SaveVideoPreview(&VideoPreview{
		VideoID:     videoID,
		MediaPath:   "",
		SourceSize:  sourceSize,
		SourceMtime: sourceMtime,
		Status:      PreviewStatusFailed,
		Error:       message,
		UpdatedAt:   s.previews.now(),
	})
	if err != nil {
		s.log.Warn("save preview failure failed", "video", videoID, "err", err)
		return
	}
	if saved {
		s.log.Warn("preview generation failed", "video", videoID, "err", message)
	}
}

const maxPreviewErrorLen = 400

func previewErrorText(message string) string {
	if len(message) <= maxPreviewErrorLen {
		return message
	}
	return message[:maxPreviewErrorLen]
}

// removePreviewFiles deletes a favorite's cached preview and any interrupted
// .part file. Called on permanent deletion together with the row cascade.
func (s *Service) removePreviewFiles(videoID int64) {
	dir := filepath.Join(s.dataDir, PreviewRelativeDir)
	name := PreviewFileName(videoID)
	for _, path := range []string{filepath.Join(dir, name), filepath.Join(dir, name+".part")} {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			s.log.Warn("remove preview file failed", "path", path, "err", err)
		}
	}
}

// purgeStalePreviewPartsLocked removes .part files left by a previous process.
// Only startup calls this, before the worker can have a write in flight.
func (s *Service) purgeStalePreviewPartsLocked() {
	dir := filepath.Join(s.dataDir, PreviewRelativeDir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			s.log.Warn("read preview dir failed", "dir", dir, "err", err)
		}
		return
	}
	removed := 0
	for _, entry := range entries {
		if entry.IsDir() || !validPreviewPartFileName(entry.Name()) {
			continue
		}
		if err := os.Remove(filepath.Join(dir, entry.Name())); err == nil {
			removed++
		}
	}
	if removed > 0 {
		s.log.Info("stale preview parts removed", "files", removed)
	}
}
