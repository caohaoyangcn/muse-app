package video

import (
	"context"
	"errors"
	"strings"
)

// Background pass over the whole library.
//
// The on-demand preview queue in preview.go is deliberately tiny: it drops
// waiting requests when the pointer sweeps across many cards, because every
// request is a disposable cache miss. A library-wide pass cannot use that
// queue — it needs a durable plan, progress the settings page can read, and
// pause/resume controls. It shares the same single worker and the same
// video_previews cache instead: interactive requests always run first, and the
// batch only picks the next candidate when no hover or long-press is waiting.
//
// The job itself is in-memory (the durable truth is which preview rows are
// ready). On startup, when the persisted switch is on, the scan is rebuilt
// from the library and every already-ready fingerprint-matching row is skipped.
// The source video is only read; previews stay inside previews/.

// PreviewBatchStatus* describe what the settings page should render. "done"
// with Total 0 means there was nothing eligible to process (empty library or
// only skipped sources); the client maps that to its empty state.
const (
	PreviewBatchStatusOff     = "off"
	PreviewBatchStatusRunning = "running"
	PreviewBatchStatusPaused  = "paused"
	PreviewBatchStatusDone    = "done"
	PreviewBatchStatusError   = "error"
)

// PreviewBatchState is the settings-page read model. Counts satisfy
// Checked == Generated + Skipped + Failed. ElapsedMs / EtaMs are zero while
// unknown; EtaMs is computed from attempts already observed in this run.
type PreviewBatchState struct {
	Status         string `json:"status"`
	Auto           bool   `json:"auto"`
	Total          int    `json:"total"`
	Checked        int    `json:"checked"`
	Generated      int    `json:"generated"`
	Skipped        int    `json:"skipped"`
	Failed         int    `json:"failed"`
	CurrentVideoID int64  `json:"currentVideoId,omitempty"`
	CurrentName    string `json:"currentName,omitempty"`
	ElapsedMs      int64  `json:"elapsedMs,omitempty"`
	EtaMs          int64  `json:"etaMs,omitempty"`
	Error          string `json:"error,omitempty"`
}

type previewBatchItem struct {
	id   int64
	name string
}

// previewBatchRun is guarded by previews.mu, like the interactive queue and
// pending set, so scheduling and state snapshots are one atomic decision.
type previewBatchRun struct {
	auto   bool
	status string

	items []previewBatchItem
	next  int

	total     int
	checked   int
	generated int
	skipped   int
	failed    int

	currentID     int64
	currentName   string
	currentCancel context.CancelFunc

	// epoch increments whenever a run is started, cancelled or reset. A batch
	// worker finishing an older job compares epochs before touching counters or
	// the pending set, so a pause/recheck can safely hand the same video to an
	// interactive request.
	epoch uint64

	// Time accounting for the "已用 / 预计还需" line. activeMs excludes paused
	// time; workMs/attempts are the observed cost of batch generation attempts.
	activeMs     int64
	runningSince int64
	finishedAt   int64
	workMs       int64
	attempts     int64

	errorText string

	// Preference seams wired by main; nil keeps the batch off, which is what
	// tests that only exercise on-demand previews expect.
	loadAuto func() (bool, error)
	saveAuto func(bool) error
}

// SetPreviewBatchSettings wires the persisted startup switch. main passes the
// settings store getter/setter; tests can pass in-memory closures.
func (s *Service) SetPreviewBatchSettings(load func() (bool, error), save func(bool) error) {
	s.previews.mu.Lock()
	s.previews.batch.loadAuto = load
	s.previews.batch.saveAuto = save
	s.previews.mu.Unlock()
}

// previewBatchItems snapshots the active library. Remote rows are kept in the
// total and classified as skipped by the worker, so the progress line honestly
// accounts for the whole collection instead of hiding sources that can never
// produce a preview.
func previewBatchItems(videos []Video) []previewBatchItem {
	items := make([]previewBatchItem, 0, len(videos))
	for i := range videos {
		v := &videos[i]
		if v.DeletedAt > 0 {
			continue
		}
		name := strings.TrimSpace(v.Title)
		if name == "" {
			name = v.FileName
		}
		items = append(items, previewBatchItem{id: v.ID, name: name})
	}
	return items
}

// PreviewBatchState returns a snapshot for the settings page. It never touches
// the disk or the database.
func (s *Service) PreviewBatchState() *PreviewBatchState {
	now := s.previews.now()
	s.previews.mu.Lock()
	defer s.previews.mu.Unlock()
	state := s.previews.batch.snapshotLocked(now)
	return &state
}

// SetPreviewBatchAuto persists the switch and starts or stops the background
// pass. Turning it on starts immediately (no restart needed); turning it off
// cancels an in-flight batch encode and clears progress without touching the
// interactive queue or any cached preview.
func (s *Service) SetPreviewBatchAuto(enabled bool) (*PreviewBatchState, error) {
	s.previews.mu.Lock()
	b := &s.previews.batch
	if b.auto == enabled {
		settled := b.status == PreviewBatchStatusRunning ||
			b.status == PreviewBatchStatusPaused ||
			b.status == PreviewBatchStatusDone
		if !enabled || settled {
			state := b.snapshotLocked(s.previews.now())
			s.previews.mu.Unlock()
			return &state, nil
		}
	}
	save := b.saveAuto
	s.previews.mu.Unlock()

	if save != nil {
		if err := save(enabled); err != nil {
			return nil, err
		}
	}
	if enabled {
		return s.startPreviewBatchScan()
	}
	s.stopPreviewBatchLocked()
	state := s.PreviewBatchState()
	return state, nil
}

// PausePreviewBatch pauses a running pass. The current batch encode is
// cancelled and put back at the front of the plan, so resuming regenerates
// that video; hover / long-press requests for it can still run on demand
// while the batch is paused.
func (s *Service) PausePreviewBatch() (*PreviewBatchState, error) {
	now := s.previews.now()
	s.previews.mu.Lock()
	defer s.previews.mu.Unlock()
	b := &s.previews.batch
	if b.status != PreviewBatchStatusRunning {
		state := b.snapshotLocked(now)
		return &state, nil
	}
	s.accumulateBatchActiveLocked(now)
	b.status = PreviewBatchStatusPaused
	b.epoch++
	if b.currentCancel != nil {
		b.currentCancel()
		b.currentCancel = nil
	}
	if b.currentID != 0 {
		// Hand the id back to the interactive queue: remove it from pending so
		// a hover or long-press can request it immediately, and rewind the plan
		// so resume tries it again (it will be skipped if an interactive
		// request already produced it).
		delete(s.previews.pending, b.currentID)
		if b.next > 0 {
			b.next--
		}
	}
	state := b.snapshotLocked(now)
	return &state, nil
}

// ResumePreviewBatch resumes a paused pass. It is a no-op for other states.
func (s *Service) ResumePreviewBatch() (*PreviewBatchState, error) {
	now := s.previews.now()
	s.previews.mu.Lock()
	defer s.previews.mu.Unlock()
	b := &s.previews.batch
	if b.status != PreviewBatchStatusPaused || !b.auto {
		state := b.snapshotLocked(now)
		return &state, nil
	}
	s.startPreviewWorkerLocked()
	b.status = PreviewBatchStatusRunning
	b.epoch++
	b.currentID = 0
	b.currentName = ""
	b.runningSince = now
	s.previews.cond.Broadcast()
	state := b.snapshotLocked(now)
	return &state, nil
}

// RecheckPreviewBatch rebuilds the plan from the current library and starts a
// fresh pass when the switch is on. Existing ready previews are reused, so this
// fills gaps (new favorites, changed sources, expired failure cooldowns)
// without deleting anything.
func (s *Service) RecheckPreviewBatch() (*PreviewBatchState, error) {
	s.previews.mu.Lock()
	enabled := s.previews.batch.auto
	s.previews.mu.Unlock()
	if !enabled {
		return s.PreviewBatchState(), nil
	}
	return s.startPreviewBatchScan()
}

// startPreviewBatchScan lists the library outside the lock, then replaces the
// current plan. A list failure becomes an error state the settings page can
// show and retry (the switch stays on).
func (s *Service) startPreviewBatchScan() (*PreviewBatchState, error) {
	videos, err := s.repo.List()
	if err != nil {
		now := s.previews.now()
		s.previews.mu.Lock()
		b := &s.previews.batch
		b.epoch++
		if b.currentCancel != nil {
			b.currentCancel()
			b.currentCancel = nil
		}
		if b.currentID != 0 {
			delete(s.previews.pending, b.currentID)
		}
		b.auto = true
		b.status = PreviewBatchStatusError
		b.errorText = "读取收藏库失败：" + err.Error()
		b.errorText = previewErrorText(b.errorText)
		b.items = nil
		b.next = 0
		b.total = 0
		b.checked = 0
		b.generated = 0
		b.skipped = 0
		b.failed = 0
		b.currentID = 0
		b.currentName = ""
		b.runningSince = 0
		b.finishedAt = 0
		b.workMs = 0
		b.attempts = 0
		b.activeMs = 0
		state := b.snapshotLocked(now)
		s.previews.mu.Unlock()
		return &state, nil
	}

	items := previewBatchItems(videos)
	now := s.previews.now()
	s.previews.mu.Lock()
	defer s.previews.mu.Unlock()
	if s.previews.closed {
		state := s.previews.batch.snapshotLocked(now)
		return &state, nil
	}
	s.startPreviewWorkerLocked()
	b := &s.previews.batch
	b.epoch++
	if b.currentCancel != nil {
		b.currentCancel()
		b.currentCancel = nil
	}
	if b.currentID != 0 {
		delete(s.previews.pending, b.currentID)
	}
	b.auto = true
	b.status = PreviewBatchStatusRunning
	b.items = items
	b.next = 0
	b.total = len(items)
	b.checked = 0
	b.generated = 0
	b.skipped = 0
	b.failed = 0
	b.currentID = 0
	b.currentName = ""
	b.workMs = 0
	b.attempts = 0
	b.activeMs = 0
	b.finishedAt = 0
	b.errorText = ""
	if len(items) == 0 {
		b.status = PreviewBatchStatusDone
		b.runningSince = 0
		b.finishedAt = now
	} else {
		b.runningSince = now
		s.previews.cond.Broadcast()
	}
	state := b.snapshotLocked(now)
	return &state, nil
}

// stopPreviewBatchLocked turns the switch off and resets the job. The caller
// holds previews.mu.
func (s *Service) stopPreviewBatchLocked() {
	b := &s.previews.batch
	b.epoch++
	if b.currentCancel != nil {
		b.currentCancel()
		b.currentCancel = nil
	}
	if b.currentID != 0 {
		delete(s.previews.pending, b.currentID)
	}
	b.auto = false
	b.status = PreviewBatchStatusOff
	b.items = nil
	b.next = 0
	b.total = 0
	b.checked = 0
	b.generated = 0
	b.skipped = 0
	b.failed = 0
	b.currentID = 0
	b.currentName = ""
	b.runningSince = 0
	b.finishedAt = 0
	b.workMs = 0
	b.attempts = 0
	b.activeMs = 0
	b.errorText = ""
}

func (s *Service) accumulateBatchActiveLocked(now int64) {
	b := &s.previews.batch
	if b.runningSince > 0 {
		if now > b.runningSince {
			b.activeMs += now - b.runningSince
		}
		b.runningSince = 0
	}
}

func (s *Service) finishPreviewBatchLocked(now int64) {
	b := &s.previews.batch
	s.accumulateBatchActiveLocked(now)
	b.status = PreviewBatchStatusDone
	b.finishedAt = now
	b.currentID = 0
	b.currentName = ""
	if b.currentCancel != nil {
		b.currentCancel()
		b.currentCancel = nil
	}
}

func (b *previewBatchRun) snapshotLocked(now int64) PreviewBatchState {
	state := PreviewBatchState{
		Status:         b.status,
		Auto:           b.auto,
		Total:          b.total,
		Checked:        b.checked,
		Generated:      b.generated,
		Skipped:        b.skipped,
		Failed:         b.failed,
		CurrentVideoID: b.currentID,
		CurrentName:    b.currentName,
	}
	if state.Status == "" {
		state.Status = PreviewBatchStatusOff
	}
	switch b.status {
	case PreviewBatchStatusRunning:
		state.ElapsedMs = b.activeMs
		if b.runningSince > 0 && now > b.runningSince {
			state.ElapsedMs += now - b.runningSince
		}
		remaining := b.total - b.checked
		if b.currentID != 0 && remaining > 0 {
			remaining--
		}
		if b.attempts > 0 && remaining > 0 {
			state.EtaMs = (b.workMs / b.attempts) * int64(remaining)
		}
	case PreviewBatchStatusPaused, PreviewBatchStatusDone:
		state.ElapsedMs = b.activeMs
	case PreviewBatchStatusError:
		state.Error = b.errorText
	}
	return state
}

// jobFromBatchLocked picks the next candidate while the caller holds
// previews.mu. It marks the id pending so hover/long-press polling sees the
// work in flight, and returns false when the plan is exhausted (finishing the
// run as a side effect).
func (s *Service) jobFromBatchLocked() (previewJob, bool) {
	b := &s.previews.batch
	for b.next < len(b.items) {
		item := b.items[b.next]
		b.next++
		if _, busy := s.previews.pending[item.id]; busy {
			// An interactive request already owns this id. When the queue is
			// empty this should be rare (a waiting request would be picked
			// first), but counting it as skipped keeps the progress line honest
			// and avoids ever running two encodes for the same video.
			b.checked++
			b.skipped++
			continue
		}
		b.currentID = item.id
		b.currentName = item.name
		s.previews.pending[item.id] = struct{}{}
		ctx, cancel := context.WithCancel(s.previews.ctx)
		b.currentCancel = cancel
		return previewJob{id: item.id, batch: true, epoch: b.epoch, ctx: ctx, cancel: cancel}, true
	}
	s.finishPreviewBatchLocked(s.previews.now())
	return previewJob{}, false
}

// runPreviewBatchCandidate classifies one candidate against the same rules as
// EnsureVideoPreview: remote, trashed, missing, offline, too-short, ready and
// cooling-down sources are skipped without running ffmpeg.
func (s *Service) runPreviewBatchCandidate(ctx context.Context, videoID int64) previewOutcome {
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
	size, mtime := info.Size(), info.ModTime().UnixNano()
	row, rowErr := s.repo.GetVideoPreview(videoID)
	if rowErr != nil && !errors.Is(rowErr, ErrNotFound) {
		s.log.Warn("read preview cache failed during batch", "video", videoID, "err", rowErr)
		return previewOutcomeFailed
	}
	if rowErr == nil && row != nil {
		if row.Status == PreviewStatusReady &&
			row.SourceSize == size && row.SourceMtime == mtime &&
			s.previewFileOK(row.MediaPath) {
			return previewOutcomeSkipped
		}
		if row.Status == PreviewStatusFailed &&
			row.SourceSize == size && row.SourceMtime == mtime &&
			s.previews.now()-row.UpdatedAt < previewFailedCooldown.Milliseconds() {
			return previewOutcomeSkipped
		}
	}
	return s.generatePreviewForVideo(ctx, v, media, info)
}

// processPreviewBatchItem runs one picked batch job and records its outcome.
// A pause / switch-off / recheck bumps the epoch and cancels the job, so the
// late return is ignored unless the job still owns the current batch slot.
func (s *Service) processPreviewBatchItem(job previewJob) {
	started := s.previews.now()
	outcome := s.runPreviewBatchCandidate(job.ctx, job.id)
	finished := s.previews.now()
	elapsed := finished - started
	if elapsed < 0 {
		elapsed = 0
	}
	if job.cancel != nil {
		job.cancel()
	}

	s.previews.mu.Lock()
	defer s.previews.mu.Unlock()
	b := &s.previews.batch
	if b.epoch != job.epoch || b.status != PreviewBatchStatusRunning || b.currentID != job.id {
		return
	}
	delete(s.previews.pending, job.id)
	b.currentCancel = nil
	b.currentID = 0
	b.currentName = ""
	if outcome == previewOutcomeInterrupted {
		return
	}
	b.checked++
	switch outcome {
	case previewOutcomeReady:
		b.generated++
		b.attempts++
		b.workMs += elapsed
	case previewOutcomeFailed:
		b.failed++
		b.attempts++
		b.workMs += elapsed
	case previewOutcomeSkipped:
		b.skipped++
	}
}
