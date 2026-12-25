package video

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// Background preview-batch tests. Like preview_test.go they use the real
// SQLite repository and replace only the ffmpeg seam, so the behaviour pinned
// here is scheduling, skipping, pause/resume and progress accounting.

type previewBatchFixture struct {
	svc  *Service
	dir  string
	mu   sync.Mutex
	auto bool
	save []bool
}

func newPreviewBatchFixture(t *testing.T) *previewBatchFixture {
	t.Helper()
	svc, dir := newTestService(t)
	t.Cleanup(svc.CloseVideoPreviews)
	f := &previewBatchFixture{svc: svc, dir: dir}
	svc.SetPreviewBatchSettings(
		func() (bool, error) {
			f.mu.Lock()
			defer f.mu.Unlock()
			return f.auto, nil
		},
		func(enabled bool) error {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.auto = enabled
			f.save = append(f.save, enabled)
			return nil
		},
	)
	svc.previews.generate = func(_ context.Context, _ string, _ int64, outPath string, _ time.Duration) error {
		return os.WriteFile(outPath, []byte("mp4"), 0o644)
	}
	return f
}

func (f *previewBatchFixture) addVideo(t *testing.T, name string, size int, durationMs int64) *Video {
	t.Helper()
	p := writeFakeVideo(t, f.dir, name, size)
	v, err := f.svc.AddVideo(p)
	if err != nil {
		t.Fatalf("add %s: %v", name, err)
	}
	if err := f.svc.repo.UpdateMetadata(v.ID, durationMs, 1280, 720, 30, 1, "h264", "aac"); err != nil {
		t.Fatalf("metadata %s: %v", name, err)
	}
	v, err = f.svc.repo.Get(v.ID)
	if err != nil {
		t.Fatalf("re-read %s: %v", name, err)
	}
	return v
}

func (f *previewBatchFixture) setAuto(t *testing.T, enabled bool) {
	t.Helper()
	f.mu.Lock()
	f.auto = enabled
	f.mu.Unlock()
}

func waitPreviewBatch(t *testing.T, svc *Service, what string, ok func(PreviewBatchState) bool) PreviewBatchState {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	var last PreviewBatchState
	for {
		last = *svc.PreviewBatchState()
		if ok(last) {
			return last
		}
		if time.Now().After(deadline) {
			t.Fatalf("preview batch %s: last state = %+v", what, last)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func waitPreviewBatchDone(t *testing.T, svc *Service) PreviewBatchState {
	t.Helper()
	return waitPreviewBatch(t, svc, "done", func(st PreviewBatchState) bool {
		return st.Status == PreviewBatchStatusDone
	})
}

func TestPreviewBatchAutoResumesOnStartup(t *testing.T) {
	f := newPreviewBatchFixture(t)
	videos := []*Video{
		f.addVideo(t, "a.mp4", 100, 120_000),
		f.addVideo(t, "b.mp4", 110, 120_000),
		f.addVideo(t, "c.mp4", 120, 120_000),
	}
	var mu sync.Mutex
	calls := map[string]int{}
	f.svc.previews.generate = func(_ context.Context, videoPath string, _ int64, outPath string, _ time.Duration) error {
		mu.Lock()
		calls[videoPath]++
		mu.Unlock()
		return os.WriteFile(outPath, []byte("mp4"), 0o644)
	}

	f.setAuto(t, true)
	f.svc.StartVideoPreviews()
	state := waitPreviewBatchDone(t, f.svc)

	if state.Status != PreviewBatchStatusDone || !state.Auto {
		t.Errorf("state = %+v, want done with auto on", state)
	}
	if state.Total != 3 || state.Checked != 3 || state.Generated != 3 || state.Skipped != 0 || state.Failed != 0 {
		t.Errorf("counts = %+v, want 3/3 generated", state)
	}
	if state.CurrentVideoID != 0 || state.CurrentName != "" {
		t.Errorf("done state still has current video: %+v", state)
	}
	for _, v := range videos {
		row, err := f.svc.repo.GetVideoPreview(v.ID)
		if err != nil || row.Status != PreviewStatusReady {
			t.Errorf("preview for %d = %+v, %v; want ready", v.ID, row, err)
		}
	}
	mu.Lock()
	for _, v := range videos {
		if calls[v.Path] != 1 {
			t.Errorf("generator calls for %s = %d, want 1", v.FileName, calls[v.Path])
		}
	}
	mu.Unlock()

	// A second startup call is settled: it must not re-encode anything.
	f.svc.StartVideoPreviews()
	time.Sleep(30 * time.Millisecond)
	mu.Lock()
	totalCalls := 0
	for _, n := range calls {
		totalCalls += n
	}
	mu.Unlock()
	if totalCalls != 3 {
		t.Errorf("generator calls after settled restart = %d, want 3", totalCalls)
	}
}

func TestPreviewBatchSkipsIneligibleAndReusesCache(t *testing.T) {
	f := newPreviewBatchFixture(t)
	normal := f.addVideo(t, "normal.mp4", 100, 120_000)
	cached := f.addVideo(t, "cached.mp4", 110, 120_000)
	short := f.addVideo(t, "short.mp4", 120, 500)
	missing := f.addVideo(t, "missing.mp4", 130, 120_000)
	remote := &Video{
		Path: f.dir, FileName: "remote.mp4", FileSize: 140, DurationMs: 120_000,
		Status: StatusAvailable, SourceID: 1, RemotePath: "/remote.mp4",
	}
	if err := f.svc.repo.Create(remote); err != nil {
		t.Fatalf("create remote: %v", err)
	}
	if err := os.Remove(missing.Path); err != nil {
		t.Fatal(err)
	}

	// Pre-generate one cache entry through the ordinary on-demand path.
	if _, err := f.svc.EnsureVideoPreview(cached.ID); err != nil {
		t.Fatalf("ensure cached: %v", err)
	}
	before := waitForPreview(t, f.svc, cached.ID, PreviewStatusReady)

	var mu sync.Mutex
	calls := map[string]int{}
	f.svc.previews.generate = func(_ context.Context, videoPath string, _ int64, outPath string, _ time.Duration) error {
		mu.Lock()
		calls[videoPath]++
		mu.Unlock()
		return os.WriteFile(outPath, []byte("mp4"), 0o644)
	}

	if _, err := f.svc.SetPreviewBatchAuto(true); err != nil {
		t.Fatalf("set auto: %v", err)
	}
	state := waitPreviewBatchDone(t, f.svc)

	if state.Total != 5 || state.Checked != 5 {
		t.Errorf("progress = %+v, want 5/5 checked", state)
	}
	if state.Generated != 1 || state.Skipped != 4 || state.Failed != 0 {
		t.Errorf("counts = %+v, want 1 generated and 4 skipped", state)
	}
	after, err := f.svc.repo.GetVideoPreview(cached.ID)
	if err != nil {
		t.Fatalf("read cached mer: %v", err)
	}
	if after.UpdatedAt != before.UpdatedAt || after.Bytes != before.Bytes {
		t.Errorf("cached preview was re-encoded: before=%+v after=%+v", before, after)
	}
	for _, v := range []*Video{short, missing, remote} {
		row, err := f.svc.repo.GetVideoPreview(v.ID)
		if err == nil && row != nil {
			t.Errorf("ineligible video %d (%s) got a cache row: %+v", v.ID, v.FileName, row)
		}
	}
	if row, err := f.svc.repo.GetVideoPreview(normal.ID); err != nil || row.Status != PreviewStatusReady {
		t.Errorf("normal preview = %+v, %v; want ready", row, err)
	}
	mu.Lock()
	for _, v := range []*Video{short, missing, remote} {
		if calls[v.Path] != 0 {
			t.Errorf("generator ran for ineligible %s (%d calls)", v.FileName, calls[v.Path])
		}
	}
	if calls[normal.Path] != 1 || calls[cached.Path] != 0 {
		t.Errorf("generator calls normal=%d cached=%d, want 1 and 0 (cached reused)", calls[normal.Path], calls[cached.Path])
	}
	mu.Unlock()
}

func TestPreviewBatchFailureCountsContinuesAndRetriesAfterCooldown(t *testing.T) {
	f := newPreviewBatchFixture(t)
	goodA := f.addVideo(t, "good-a.mp4", 100, 120_000)
	bad := f.addVideo(t, "bad.mp4", 110, 120_000)
	goodB := f.addVideo(t, "good-b.mp4", 120, 120_000)

	var mu sync.Mutex
	failBad := true
	calls := 0
	f.svc.previews.generate = func(_ context.Context, videoPath string, _ int64, outPath string, _ time.Duration) error {
		mu.Lock()
		calls++
		shouldFail := failBad && videoPath == bad.Path
		mu.Unlock()
		if shouldFail {
			_ = os.WriteFile(outPath, []byte("partial"), 0o644)
			return errors.New("boom")
		}
		return os.WriteFile(outPath, []byte("mp4"), 0o644)
	}

	if _, err := f.svc.SetPreviewBatchAuto(true); err != nil {
		t.Fatalf("set auto: %v", err)
	}
	state := waitPreviewBatchDone(t, f.svc)
	if state.Total != 3 || state.Checked != 3 || state.Generated != 2 || state.Failed != 1 || state.Skipped != 0 {
		t.Errorf("counts = %+v, want 2 generated, 1 failed", state)
	}
	row, err := f.svc.repo.GetVideoPreview(bad.ID)
	if err != nil || row.Status != PreviewStatusFailed || !strings.Contains(row.Error, "boom") {
		t.Errorf("failed row = %+v, %v; want persisted failure with reason", row, err)
	}
	for _, v := range []*Video{goodA, goodB} {
		if row, err := f.svc.repo.GetVideoPreview(v.ID); err != nil || row.Status != PreviewStatusReady {
			t.Errorf("good preview %d = %+v, %v; want ready", v.ID, row, err)
		}
	}

	// Inside the cooldown a recheck skips the failed source.
	if _, err := f.svc.RecheckPreviewBatch(); err != nil {
		t.Fatalf("recheck inside cooldown: %v", err)
	}
	state = waitPreviewBatchDone(t, f.svc)
	if state.Generated != 0 || state.Skipped != 3 || state.Failed != 0 {
		t.Errorf("recheck inside cooldown = %+v, want 3 skipped (2 cached + cooldown)", state)
	}
	mu.Lock()
	gotCalls := calls
	mu.Unlock()
	if gotCalls != 3 {
		t.Errorf("calls inside cooldown = %d, want 3 (no retry)", gotCalls)
	}

	// After the cooldown the failed video is tried again and succeeds.
	base := f.svc.previews.now()
	f.svc.previews.now = func() int64 { return base + previewFailedCooldown.Milliseconds() + 1 }
	mu.Lock()
	failBad = false
	mu.Unlock()
	if _, err := f.svc.RecheckPreviewBatch(); err != nil {
		t.Fatalf("recheck after cooldown: %v", err)
	}
	state = waitPreviewBatchDone(t, f.svc)
	if state.Total != 3 || state.Checked != 3 || state.Generated != 1 || state.Skipped != 2 || state.Failed != 0 {
		t.Errorf("recheck after cooldown = %+v, want 1 generated, 2 skipped", state)
	}
	if row, err := f.svc.repo.GetVideoPreview(bad.ID); err != nil || row.Status != PreviewStatusReady {
		t.Errorf("retried preview = %+v, %v; want ready", row, err)
	}
}

func TestPreviewBatchPauseCancelsCurrentAndLetsHoverTakeOver(t *testing.T) {
	f := newPreviewBatchFixture(t)
	f.addVideo(t, "first.mp4", 100, 120_000)
	f.addVideo(t, "second.mp4", 110, 120_000)
	videos, err := f.svc.repo.List()
	if err != nil || len(videos) != 2 {
		t.Fatalf("list = %d, %v", len(videos), err)
	}
	// List() is newest-first; whichever item the batch picks first is the one
	// we make block.
	batchFirst := &videos[0]

	started := make(chan struct{})
	var once sync.Once
	var mu sync.Mutex
	calls := map[string]int{}
	f.svc.previews.generate = func(ctx context.Context, videoPath string, _ int64, outPath string, _ time.Duration) error {
		mu.Lock()
		calls[videoPath]++
		n := calls[videoPath]
		mu.Unlock()
		if videoPath == batchFirst.Path && n == 1 {
			once.Do(func() { close(started) })
			<-ctx.Done()
			return ctx.Err()
		}
		return os.WriteFile(outPath, []byte("mp4"), 0o644)
	}

	if _, err := f.svc.SetPreviewBatchAuto(true); err != nil {
		t.Fatalf("set auto: %v", err)
	}
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("batch did not start the first video")
	}
	paused, err := f.svc.PausePreviewBatch()
	if err != nil {
		t.Fatalf("pause: %v", err)
	}
	if paused.Status != PreviewBatchStatusPaused || !paused.Auto {
		t.Errorf("paused state = %+v, want paused with auto on", paused)
	}
	if paused.CurrentVideoID != batchFirst.ID || paused.Checked != 0 || paused.Generated != 0 {
		t.Errorf("paused state = %+v, want current first video and no counted work", paused)
	}

	// The paused current item is no longer owned by the batch, so an on-demand
	// request can generate it while the batch stays paused.
	if st, err := f.svc.EnsureVideoPreview(batchFirst.ID); err != nil || st.Status != PreviewStatusPending {
		t.Fatalf("ensure while paused = %+v, %v; want pending", st, err)
	}
	waitForPreview(t, f.svc, batchFirst.ID, PreviewStatusReady)
	stillPaused := f.svc.PreviewBatchState()
	if stillPaused.Status != PreviewBatchStatusPaused || stillPaused.Checked != 0 {
		t.Errorf("interactive work changed paused batch state: %+v", stillPaused)
	}

	if _, err := f.svc.ResumePreviewBatch(); err != nil {
		t.Fatalf("resume: %v", err)
	}
	state := waitPreviewBatchDone(t, f.svc)
	if state.Total != 2 || state.Checked != 2 || state.Generated != 1 || state.Skipped != 1 || state.Failed != 0 {
		t.Errorf("resumed state = %+v, want first skipped, second generated", state)
	}
	if row, err := f.svc.repo.GetVideoPreview(batchFirst.ID); err != nil || row.Status != PreviewStatusReady {
		t.Errorf("first preview = %+v, %v; want ready", row, err)
	}
	mu.Lock()
	firstCalls := calls[batchFirst.Path]
	mu.Unlock()
	if firstCalls != 2 {
		t.Errorf("first video generator calls = %d, want 2 (cancelled batch + interactive)", firstCalls)
	}
}

func TestPreviewBatchDisableStopsClearsAndKeepsInteractive(t *testing.T) {
	f := newPreviewBatchFixture(t)
	v := f.addVideo(t, "one.mp4", 100, 120_000)
	started := make(chan struct{})
	stopped := make(chan struct{})
	var mu sync.Mutex
	calls := 0
	f.svc.previews.generate = func(ctx context.Context, _ string, _ int64, outPath string, _ time.Duration) error {
		mu.Lock()
		calls++
		n := calls
		mu.Unlock()
		if n == 1 {
			close(started)
			<-ctx.Done()
			close(stopped)
			return ctx.Err()
		}
		return os.WriteFile(outPath, []byte("mp4"), 0o644)
	}

	if _, err := f.svc.SetPreviewBatchAuto(true); err != nil {
		t.Fatalf("set auto: %v", err)
	}
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("batch did not start")
	}
	off, err := f.svc.SetPreviewBatchAuto(false)
	if err != nil {
		t.Fatalf("turn off: %v", err)
	}
	if off.Status != PreviewBatchStatusOff || off.Auto || off.Total != 0 || off.Checked != 0 || off.CurrentVideoID != 0 {
		t.Errorf("off state = %+v, want cleared off state", off)
	}
	select {
	case <-stopped:
	case <-time.After(3 * time.Second):
		t.Fatal("cancelling the batch did not stop ffmpeg")
	}
	if row, err := f.svc.repo.GetVideoPreview(v.ID); err == nil && row != nil {
		t.Errorf("cancelled batch left a row: %+v", row)
	}

	// On-demand preview still works while the batch is off.
	if st, err := f.svc.EnsureVideoPreview(v.ID); err != nil || st.Status != PreviewStatusPending {
		t.Fatalf("ensure while off = %+v, %v; want pending", st, err)
	}
	waitForPreview(t, f.svc, v.ID, PreviewStatusReady)
	if state := f.svc.PreviewBatchState(); state.Status != PreviewBatchStatusOff || state.Auto {
		t.Errorf("interactive preview changed off state: %+v", state)
	}
	f.mu.Lock()
	saved := append([]bool(nil), f.save...)
	f.mu.Unlock()
	if len(saved) != 2 || saved[0] != true || saved[1] != false {
		t.Errorf("saved switches = %v, want [true false]", saved)
	}
}

func TestPreviewBatchInteractiveRequestsRunBeforeNextBatchItem(t *testing.T) {
	f := newPreviewBatchFixture(t)
	for i, name := range []string{"one.mp4", "two.mp4", "three.mp4"} {
		f.addVideo(t, name, 100+i, 120_000)
	}
	videos, err := f.svc.repo.List()
	if err != nil || len(videos) != 3 {
		t.Fatalf("list = %d, %v", len(videos), err)
	}
	batchFirst := &videos[0]
	hovered := &videos[1]
	batchLast := &videos[2]

	started := make(chan struct{})
	release := make(chan struct{})
	var mu sync.Mutex
	var order []string
	var firstOnce sync.Once
	f.svc.previews.generate = func(_ context.Context, videoPath string, _ int64, outPath string, _ time.Duration) error {
		mu.Lock()
		order = append(order, filepath.Base(videoPath))
		mu.Unlock()
		if filepath.Base(videoPath) == batchFirst.FileName {
			firstOnce.Do(func() { close(started) })
			<-release
		}
		return os.WriteFile(outPath, []byte("mp4"), 0o644)
	}

	if _, err := f.svc.SetPreviewBatchAuto(true); err != nil {
		t.Fatalf("set auto: %v", err)
	}
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("batch did not start the first video")
	}
	if st, err := f.svc.EnsureVideoPreview(hovered.ID); err != nil || st.Status != PreviewStatusPending {
		t.Fatalf("hover ensure = %+v, %v; want pending", st, err)
	}
	close(release)

	state := waitPreviewBatchDone(t, f.svc)
	if state.Total != 3 || state.Checked != 3 || state.Generated != 2 || state.Skipped != 1 || state.Failed != 0 {
		t.Errorf("state = %+v, want first+last generated, hovered skipped", state)
	}
	mu.Lock()
	gotOrder := append([]string(nil), order...)
	mu.Unlock()
	wantOrder := []string{batchFirst.FileName, hovered.FileName, batchLast.FileName}
	if len(gotOrder) != len(wantOrder) {
		t.Fatalf("generator order = %v, want %v", gotOrder, wantOrder)
	}
	for i := range wantOrder {
		if gotOrder[i] != wantOrder[i] {
			t.Errorf("generator order = %v, want %v", gotOrder, wantOrder)
			break
		}
	}
}

func TestPreviewBatchRecheckPicksUpNewVideosAndEmptyLibrary(t *testing.T) {
	empty := newPreviewBatchFixture(t)
	if _, err := empty.svc.SetPreviewBatchAuto(true); err != nil {
		t.Fatalf("empty set auto: %v", err)
	}
	state := waitPreviewBatchDone(t, empty.svc)
	if !state.Auto || state.Total != 0 || state.Checked != 0 || state.Generated != 0 {
		t.Errorf("empty library state = %+v, want done with zero total", state)
	}

	f := newPreviewBatchFixture(t)
	first := f.addVideo(t, "one.mp4", 100, 120_000)
	if _, err := f.svc.SetPreviewBatchAuto(true); err != nil {
		t.Fatalf("set auto: %v", err)
	}
	state = waitPreviewBatchDone(t, f.svc)
	if state.Total != 1 || state.Generated != 1 {
		t.Errorf("initial state = %+v, want 1 generated", state)
	}
	second := f.addVideo(t, "two.mp4", 110, 120_000)
	if state = *f.svc.PreviewBatchState(); state.Total != 1 {
		t.Errorf("adding a favorite should not silently mutate done state: %+v", state)
	}

	if _, err := f.svc.RecheckPreviewBatch(); err != nil {
		t.Fatalf("recheck: %v", err)
	}
	state = waitPreviewBatchDone(t, f.svc)
	if state.Total != 2 || state.Checked != 2 || state.Generated != 1 || state.Skipped != 1 || state.Failed != 0 {
		t.Errorf("recheck state = %+v, want new video generated and old reused", state)
	}
	for _, v := range []*Video{first, second} {
		if row, err := f.svc.repo.GetVideoPreview(v.ID); err != nil || row.Status != PreviewStatusReady {
			t.Errorf("preview %d = %+v, %v; want ready", v.ID, row, err)
		}
	}
}

type brokenListRepo struct {
	VideoRepository
}

func (brokenListRepo) List() ([]Video, error) {
	return nil, errors.New("disk unavailable")
}

func TestPreviewBatchScanErrorIsRetryable(t *testing.T) {
	f := newPreviewBatchFixture(t)
	f.addVideo(t, "one.mp4", 100, 120_000)
	goodRepo := f.svc.repo
	f.svc.repo = brokenListRepo{goodRepo}

	if _, err := f.svc.SetPreviewBatchAuto(true); err != nil {
		t.Fatalf("set auto with broken list: %v", err)
	}
	state := *f.svc.PreviewBatchState()
	if state.Status != PreviewBatchStatusError || !state.Auto || !strings.Contains(state.Error, "读取收藏库失败") {
		t.Errorf("error state = %+v, want error with readable reason", state)
	}

	f.svc.repo = goodRepo
	if _, err := f.svc.RecheckPreviewBatch(); err != nil {
		t.Fatalf("recheck after error: %v", err)
	}
	state = waitPreviewBatchDone(t, f.svc)
	if state.Total != 1 || state.Generated != 1 || state.Failed != 0 || state.Error != "" {
		t.Errorf("state after retry = %+v, want recovered progress", state)
	}
}
