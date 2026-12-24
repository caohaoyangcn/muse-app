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

// Preview cache tests. They use the real SQLite repository and replace only the
// ffmpeg seam, so what they pin down is the cache's behaviour: when ffmpeg is
// called at all, how requests queue, and how the cache invalidates.

type hoverPreviewFixture struct {
	svc   *Service
	dir   string
	video *Video
	mu    sync.Mutex
	calls []string
}

func newHoverPreviewFixture(t *testing.T) *hoverPreviewFixture {
	t.Helper()
	svc, dir := newTestService(t)
	t.Cleanup(svc.CloseVideoPreviews)
	p := writeFakeVideo(t, dir, "preview.mp4", 100)
	v, err := svc.AddVideo(p)
	if err != nil {
		t.Fatalf("add video: %v", err)
	}
	if err := svc.repo.UpdateMetadata(v.ID, 120_000, 1920, 1080, 30, 4_000_000, "h264", "aac"); err != nil {
		t.Fatalf("update metadata: %v", err)
	}
	v, err = svc.repo.Get(v.ID)
	if err != nil {
		t.Fatalf("re-read video: %v", err)
	}
	f := &hoverPreviewFixture{svc: svc, dir: dir, video: v}
	svc.previews.generate = f.generate
	return f
}

func (f *hoverPreviewFixture) generate(_ context.Context, videoPath string, _ int64, outPath string, _ time.Duration) error {
	f.mu.Lock()
	f.calls = append(f.calls, videoPath)
	f.mu.Unlock()
	return os.WriteFile(outPath, []byte("mp4-preview"), 0o644)
}

func (f *hoverPreviewFixture) callList() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

// writeOnlyGenerate replaces the generator with one that fails or succeeds
// without touching the real fixture list.
func writePreviewOutput(outPath, body string) error {
	return os.WriteFile(outPath, []byte(body), 0o644)
}

func waitForPreview(t *testing.T, svc *Service, videoID int64, wantStatus string) *VideoPreview {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		row, err := svc.repo.GetVideoPreview(videoID)
		svc.previews.mu.Lock()
		_, pending := svc.previews.pending[videoID]
		svc.previews.mu.Unlock()
		if !pending && err == nil && row.Status == wantStatus {
			return row
		}
		if time.Now().After(deadline) {
			t.Fatalf("preview for video %d did not settle at %q: row=%+v err=%v pending=%v",
				videoID, wantStatus, row, err, pending)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestEnsureVideoPreviewGeneratesThenServesCache(t *testing.T) {
	f := newHoverPreviewFixture(t)

	st, err := f.svc.EnsureVideoPreview(f.video.ID)
	if err != nil {
		t.Fatalf("ensure: %v", err)
	}
	if st.Status != PreviewStatusPending {
		t.Fatalf("first ensure = %+v, want pending", st)
	}

	row := waitForPreview(t, f.svc, f.video.ID, PreviewStatusReady)
	if row.MediaPath != previewRelativePath(f.video.ID) {
		t.Errorf("mediaPath = %q, want %q", row.MediaPath, previewRelativePath(f.video.ID))
	}
	if row.Bytes <= 0 || row.SourceSize != 100 || row.SourceMtime == 0 {
		t.Errorf("row = %+v, want fingerprint and byte count", row)
	}

	st, err = f.svc.EnsureVideoPreview(f.video.ID)
	if err != nil {
		t.Fatalf("second ensure: %v", err)
	}
	if st.Status != PreviewStatusReady || st.MediaPath != row.MediaPath || st.UpdatedAt != row.UpdatedAt {
		t.Errorf("cached ensure = %+v, want ready %+v", st, row)
	}
	if calls := f.callList(); len(calls) != 1 {
		t.Errorf("generator calls = %d, want 1 (cached preview must not re-encode)", len(calls))
	}

	previewPath := filepath.Join(f.dir, PreviewRelativeDir, PreviewFileName(f.video.ID))
	if _, err := os.Stat(previewPath); err != nil {
		t.Fatalf("preview file missing: %v", err)
	}
}

func TestEnsureVideoPreviewUnavailableWithoutGenerating(t *testing.T) {
	f := newHoverPreviewFixture(t)
	var calls int
	record := func(context.Context, string, int64, string, time.Duration) error {
		calls++
		return errors.New("must not run")
	}
	f.svc.previews.generate = record

	// Missing source file.
	if err := os.Remove(f.video.Path); err != nil {
		t.Fatal(err)
	}
	st, err := f.svc.EnsureVideoPreview(f.video.ID)
	if err != nil || st.Status != PreviewStatusUnavailable {
		t.Errorf("missing source = %+v, %v; want unavailable", st, err)
	}

	// Trashed favorite.
	f2 := newHoverPreviewFixture(t)
	if err := f2.svc.repo.Trash(f2.video.ID, TrashReasonUser, nowMillis()); err != nil {
		t.Fatal(err)
	}
	if st, err := f2.svc.EnsureVideoPreview(f2.video.ID); err != nil || st.Status != PreviewStatusUnavailable {
		t.Errorf("trashed = %+v, %v; want unavailable", st, err)
	}

	// Too short / unknown duration.
	f3 := newHoverPreviewFixture(t)
	if err := f3.svc.repo.UpdateMetadata(f3.video.ID, 500, 1280, 720, 30, 1, "h264", "aac"); err != nil {
		t.Fatal(err)
	}
	if st, err := f3.svc.EnsureVideoPreview(f3.video.ID); err != nil || st.Status != PreviewStatusUnavailable {
		t.Errorf("short source = %+v, %v; want unavailable", st, err)
	}
	if err := f3.svc.repo.UpdateMetadata(f3.video.ID, 0, 1280, 720, 30, 1, "h264", "aac"); err != nil {
		t.Fatal(err)
	}
	if st, err := f3.svc.EnsureVideoPreview(f3.video.ID); err != nil || st.Status != PreviewStatusUnavailable {
		t.Errorf("unknown duration = %+v, %v; want unavailable", st, err)
	}

	// Remote favorite, even though its synthetic path exists.
	remote := &Video{
		Path: f.dir, FileName: "remote.mp4", FileSize: 10, DurationMs: 120_000,
		Status: StatusAvailable, SourceID: 1, RemotePath: "/remote.mp4",
	}
	if err := f3.svc.repo.Create(remote); err != nil {
		t.Fatal(err)
	}
	if st, err := f3.svc.EnsureVideoPreview(remote.ID); err != nil || st.Status != PreviewStatusUnavailable {
		t.Errorf("remote = %+v, %v; want unavailable", st, err)
	}

	if _, err := f3.svc.EnsureVideoPreview(9999); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown id err = %v, want ErrNotFound", err)
	}
	// The local fixtures above use the default generator seam, which never got
	// a file to encode; none of these paths may have queued anything.
	for _, svc := range []*Service{f.svc, f2.svc, f3.svc} {
		svc.previews.mu.Lock()
		pending := len(svc.previews.pending)
		svc.previews.mu.Unlock()
		if pending != 0 {
			t.Errorf("unavailable source was queued: pending=%d", pending)
		}
	}
	_ = calls
}

func TestEnsureVideoPreviewDeduplicatesAndDropsOldestQueued(t *testing.T) {
	svc, dir := newTestService(t)
	t.Cleanup(svc.CloseVideoPreviews)

	// Six local favorites with distinct files, all in the same test data dir.
	ids := make([]int64, 0, 6)
	for i := 0; i < 6; i++ {
		p := writeFakeVideo(t, dir, "q"+string(rune('a'+i))+".mp4", 50+i)
		v, err := svc.AddVideo(p)
		if err != nil {
			t.Fatal(err)
		}
		if err := svc.repo.UpdateMetadata(v.ID, 60_000, 1280, 720, 30, 1, "h264", "aac"); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, v.ID)
	}

	var mu sync.Mutex
	var calls []string
	started := make(chan struct{})
	release := make(chan struct{})
	first := true
	svc.previews.generate = func(_ context.Context, videoPath string, _ int64, outPath string, _ time.Duration) error {
		mu.Lock()
		calls = append(calls, videoPath)
		isFirst := first
		first = false
		mu.Unlock()
		if isFirst {
			close(started)
			<-release
		}
		return writePreviewOutput(outPath, "mp4")
	}

	// The first request is picked up by the worker and blocks inside ffmpeg.
	if st, err := svc.EnsureVideoPreview(ids[0]); err != nil || st.Status != PreviewStatusPending {
		t.Fatalf("first ensure = %+v, %v", st, err)
	}
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("worker did not start the first preview")
	}

	// Pressing/hovering the same card again is deduped.
	if st, err := svc.EnsureVideoPreview(ids[0]); err != nil || st.Status != PreviewStatusPending {
		t.Fatalf("duplicate ensure = %+v, %v", st, err)
	}

	// Four waiting slots fill with ids[1..4]; ids[5] drops the oldest waiting
	// (ids[1]) while ids[0] keeps running.
	for _, id := range ids[1:] {
		if st, err := svc.EnsureVideoPreview(id); err != nil || st.Status != PreviewStatusPending {
			t.Fatalf("ensure %d = %+v, %v", id, st, err)
		}
	}
	svc.previews.mu.Lock()
	queued := append([]int64(nil), svc.previews.queue...)
	_, droppedPending := svc.previews.pending[ids[1]]
	svc.previews.mu.Unlock()
	if len(queued) != previewMaxQueued {
		t.Errorf("queued = %v, want %d waiting", queued, previewMaxQueued)
	}
	if droppedPending {
		t.Error("the dropped oldest request is still marked pending")
	}
	wantQueued := []int64{ids[2], ids[3], ids[4], ids[5]}
	if len(queued) == len(wantQueued) {
		for i := range wantQueued {
			if queued[i] != wantQueued[i] {
				t.Errorf("queued = %v, want %v", queued, wantQueued)
				break
			}
		}
	}

	close(release)
	for _, id := range []int64{ids[0], ids[2], ids[3], ids[4], ids[5]} {
		waitForPreview(t, svc, id, PreviewStatusReady)
	}
	// The dropped one was never generated.
	if _, err := svc.repo.GetVideoPreview(ids[1]); !errors.Is(err, ErrNotFound) {
		t.Errorf("dropped request row err = %v, want ErrNotFound", err)
	}
	mu.Lock()
	gotCalls := append([]string(nil), calls...)
	mu.Unlock()
	if len(gotCalls) != 5 {
		t.Fatalf("generator calls = %d (%v), want 5", len(gotCalls), gotCalls)
	}
	if gotCalls[0] != filepath.Join(dir, "qa.mp4") {
		t.Errorf("first generated = %q, want the running request", gotCalls[0])
	}
	for _, want := range []string{"qc.mp4", "qd.mp4", "qe.mp4", "qf.mp4"} {
		found := false
		for _, got := range gotCalls {
			if filepath.Base(got) == want {
				found = true
			}
		}
		if !found {
			t.Errorf("generator calls %v missing %s", gotCalls, want)
		}
	}
}

func TestEnsureVideoPreviewFailureCooldownAndRetry(t *testing.T) {
	f := newHoverPreviewFixture(t)
	var mu sync.Mutex
	calls := 0
	f.svc.previews.generate = func(_ context.Context, _ string, _ int64, outPath string, _ time.Duration) error {
		mu.Lock()
		calls++
		mu.Unlock()
		_ = writePreviewOutput(outPath, "partial")
		return errors.New("boom")
	}

	if st, err := f.svc.EnsureVideoPreview(f.video.ID); err != nil || st.Status != PreviewStatusPending {
		t.Fatalf("ensure = %+v, %v", st, err)
	}
	row := waitForPreview(t, f.svc, f.video.ID, PreviewStatusFailed)
	if !strings.Contains(row.Error, "boom") {
		t.Errorf("error = %q, want the generator reason", row.Error)
	}
	if _, err := os.Stat(filepath.Join(f.dir, PreviewRelativeDir, PreviewFileName(f.video.ID))); !os.IsNotExist(err) {
		t.Errorf("failed generation left a preview file behind: %v", err)
	}

	// Inside the cooldown the request is answered unavailable without ffmpeg.
	base := f.svc.previews.now()
	f.svc.previews.now = func() int64 { return base + 60_000 }
	if st, err := f.svc.EnsureVideoPreview(f.video.ID); err != nil || st.Status != PreviewStatusUnavailable {
		t.Errorf("cooldown ensure = %+v, %v; want unavailable", st, err)
	}
	mu.Lock()
	got := calls
	mu.Unlock()
	if got != 1 {
		t.Errorf("calls inside cooldown = %d, want 1", got)
	}

	// After the cooldown the next request retries.
	f.svc.previews.now = func() int64 { return base + previewFailedCooldown.Milliseconds() + 1 }
	if st, err := f.svc.EnsureVideoPreview(f.video.ID); err != nil || st.Status != PreviewStatusPending {
		t.Errorf("after cooldown ensure = %+v, %v; want pending", st, err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		mu.Lock()
		got = calls
		mu.Unlock()
		if got >= 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("calls after cooldown = %d, want 2", got)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestEnsureVideoPreviewSourceChangeBypassesFailureCooldown(t *testing.T) {
	f := newHoverPreviewFixture(t)
	var mu sync.Mutex
	calls := 0
	f.svc.previews.generate = func(_ context.Context, _ string, _ int64, outPath string, _ time.Duration) error {
		mu.Lock()
		calls++
		mu.Unlock()
		return errors.New("boom")
	}
	if _, err := f.svc.EnsureVideoPreview(f.video.ID); err != nil {
		t.Fatal(err)
	}
	waitForPreview(t, f.svc, f.video.ID, PreviewStatusFailed)

	// Replace the source file: a different size is a different fingerprint, so
	// the cooldown does not apply.
	if err := os.WriteFile(f.video.Path, make([]byte, 200), 0o644); err != nil {
		t.Fatal(err)
	}
	f.svc.previews.now = func() int64 { return nowMillis() }
	if st, err := f.svc.EnsureVideoPreview(f.video.ID); err != nil || st.Status != PreviewStatusPending {
		t.Errorf("changed source = %+v, %v; want pending", st, err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		mu.Lock()
		got := calls
		mu.Unlock()
		if got >= 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("calls = %d, want a retry for the changed source", got)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestEnsureVideoPreviewFingerprintInvalidationAndReuse(t *testing.T) {
	f := newHoverPreviewFixture(t)
	if _, err := f.svc.EnsureVideoPreview(f.video.ID); err != nil {
		t.Fatal(err)
	}
	waitForPreview(t, f.svc, f.video.ID, PreviewStatusReady)
	if calls := f.callList(); len(calls) != 1 {
		t.Fatalf("initial calls = %d, want 1", len(calls))
	}

	// Rewrite with identical bytes and restore the exact mtime: the fingerprint
	// is unchanged, so the cached preview is reused (relink semantics).
	info, err := os.Stat(f.video.Path)
	if err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(f.video.Path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f.video.Path, content, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(f.video.Path, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	st, err := f.svc.EnsureVideoPreview(f.video.ID)
	if err != nil || st.Status != PreviewStatusReady {
		t.Errorf("same fingerprint = %+v, %v; want ready cache hit", st, err)
	}
	if calls := f.callList(); len(calls) != 1 {
		t.Errorf("calls after same-fingerprint rewrite = %d, want 1", len(calls))
	}

	// A changed source invalidates the row and regenerates.
	if err := os.WriteFile(f.video.Path, make([]byte, 300), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(f.video.Path, info.ModTime().Add(time.Hour), info.ModTime().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if st, err := f.svc.EnsureVideoPreview(f.video.ID); err != nil || st.Status != PreviewStatusPending {
		t.Errorf("changed source = %+v, %v; want pending", st, err)
	}
	waitForPreview(t, f.svc, f.video.ID, PreviewStatusReady)
	if calls := f.callList(); len(calls) != 2 {
		t.Errorf("calls after source change = %d, want 2", len(calls))
	}
}

func TestRemoveDeletesPreviewRowAndFile(t *testing.T) {
	f := newHoverPreviewFixture(t)
	if _, err := f.svc.EnsureVideoPreview(f.video.ID); err != nil {
		t.Fatal(err)
	}
	waitForPreview(t, f.svc, f.video.ID, PreviewStatusReady)
	previewPath := filepath.Join(f.dir, PreviewRelativeDir, PreviewFileName(f.video.ID))
	if _, err := os.Stat(previewPath); err != nil {
		t.Fatalf("preview file missing before removal: %v", err)
	}

	if err := f.svc.Remove(f.video.ID); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if _, err := os.Stat(previewPath); !os.IsNotExist(err) {
		t.Errorf("preview file survived permanent removal: %v", err)
	}
	if _, err := f.svc.repo.GetVideoPreview(f.video.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("preview row after removal err = %v, want ErrNotFound", err)
	}
}

func TestStartVideoPreviewsPurgesStaleParts(t *testing.T) {
	svc, dir := newTestService(t)
	t.Cleanup(svc.CloseVideoPreviews)
	previewDir := filepath.Join(dir, PreviewRelativeDir)
	if err := os.MkdirAll(previewDir, 0o755); err != nil {
		t.Fatal(err)
	}
	part := filepath.Join(previewDir, PreviewFileName(7)+".part")
	keep := filepath.Join(previewDir, PreviewFileName(7))
	for _, p := range []string{part, keep} {
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	svc.StartVideoPreviews()

	if _, err := os.Stat(part); !os.IsNotExist(err) {
		t.Errorf("stale .part survived startup: %v", err)
	}
	if _, err := os.Stat(keep); err != nil {
		t.Errorf("finished preview must not be purged at startup: %v", err)
	}
}
