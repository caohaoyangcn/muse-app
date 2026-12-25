package api

import (
	"database/sql"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"testing"
	"time"

	"muse-app/backend/database"
	"muse-app/backend/jav"
	"muse-app/backend/tasks"
	"muse-app/backend/video"
)

// The highlight half of memVideoRepo. It keeps the same "the repository is dumb,
// the service decides" split as the SQLite implementation, including the false
// answers the generator's conditional updates rely on.

func (r *memVideoRepo) CreateHighlight(h *video.Highlight) error {
	r.nextHighlightID++
	h.ID = r.nextHighlightID
	r.highlights = append(r.highlights, *h)
	return nil
}

func (r *memVideoRepo) GetHighlight(id int64) (*video.Highlight, error) {
	for i := range r.highlights {
		if r.highlights[i].ID == id {
			return &r.highlights[i], nil
		}
	}
	return nil, video.ErrNotFound
}

func (r *memVideoRepo) GetVideoHighlight(videoID, id int64) (*video.Highlight, error) {
	h, err := r.GetHighlight(id)
	if err != nil {
		return nil, err
	}
	if h.VideoID != videoID {
		return nil, video.ErrNotFound
	}
	return h, nil
}

func (r *memVideoRepo) ListHighlights(videoID int64) ([]video.Highlight, error) {
	out := make([]video.Highlight, 0)
	for _, h := range r.highlights {
		if h.VideoID == videoID {
			out = append(out, h)
		}
	}
	return out, nil
}

func (r *memVideoRepo) ListReadyHighlights() ([]video.Highlight, error) {
	active := make(map[int64]bool, len(r.all))
	for _, v := range r.all {
		if v.DeletedAt == 0 {
			active[v.ID] = true
		}
	}
	out := make([]video.Highlight, 0)
	for _, h := range r.highlights {
		if h.Status == video.HighlightStatusReady && active[h.VideoID] {
			out = append(out, h)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		ti := highlightSortTime(out[i])
		tj := highlightSortTime(out[j])
		if ti != tj {
			return ti > tj
		}
		return out[i].ID > out[j].ID
	})
	return out, nil
}

func highlightSortTime(h video.Highlight) int64 {
	if h.FinishedAt > 0 {
		return h.FinishedAt
	}
	if h.UpdatedAt > 0 {
		return h.UpdatedAt
	}
	return h.CreatedAt
}

func (r *memVideoRepo) ListQueuedHighlightIDs() ([]int64, error) {
	out := make([]int64, 0)
	for _, h := range r.highlights {
		if h.Status == video.HighlightStatusQueued {
			out = append(out, h.ID)
		}
	}
	return out, nil
}

func (r *memVideoRepo) ListHighlightMediaPaths() ([]string, error) {
	out := make([]string, 0, len(r.highlights))
	for _, h := range r.highlights {
		if h.MediaPath != "" {
			out = append(out, h.MediaPath)
		}
	}
	return out, nil
}

func (r *memVideoRepo) ClaimHighlight(id int64) (bool, error) {
	h, err := r.GetHighlight(id)
	if err != nil || h.Status != video.HighlightStatusQueued {
		return false, nil
	}
	h.Status = video.HighlightStatusRunning
	return true, nil
}

func (r *memVideoRepo) FinishHighlight(id int64, status, errMsg string, finishedAt int64) (bool, error) {
	h, err := r.GetHighlight(id)
	if err != nil {
		return false, nil
	}
	h.Status, h.Error, h.FinishedAt = status, errMsg, finishedAt
	return true, nil
}

func (r *memVideoRepo) SetHighlightMediaPath(id int64, mediaPath string) (bool, error) {
	h, err := r.GetHighlight(id)
	if err != nil {
		return false, nil
	}
	h.MediaPath = mediaPath
	return true, nil
}

func (r *memVideoRepo) RetryHighlight(videoID, id int64) (bool, error) {
	h, err := r.GetVideoHighlight(videoID, id)
	if err != nil || h.Status != video.HighlightStatusFailed {
		return false, nil
	}
	h.Status, h.Error, h.FinishedAt = video.HighlightStatusQueued, "", 0
	return true, nil
}

func (r *memVideoRepo) RecoverHighlights(maxInterruptions int) ([]int64, int, error) {
	failed := 0
	for i := range r.highlights {
		h := &r.highlights[i]
		if h.Status != video.HighlightStatusRunning {
			continue
		}
		h.Interruptions++
		if h.Interruptions >= maxInterruptions {
			h.Status = video.HighlightStatusFailed
			h.Error = "生成被多次中断"
			failed++
			continue
		}
		h.Status = video.HighlightStatusQueued
	}
	ids, err := r.ListQueuedHighlightIDs()
	return ids, failed, err
}

func (r *memVideoRepo) DeleteHighlight(videoID, id int64) error {
	out := r.highlights[:0]
	for _, h := range r.highlights {
		if h.ID != id || h.VideoID != videoID {
			out = append(out, h)
		}
	}
	r.highlights = out
	return nil
}

// newHighlightLibrary wires a real façade over a migrated database with one
// favorite whose file exists, so the highlight service reaches its generator.
// The processor has no ffmpeg, which makes every generation fail fast: that is
// the cheapest way to reach a finished round in a test.
func newHighlightLibrary(t *testing.T) (*Library, *video.Service, int64) {
	t.Helper()
	dataDir := t.TempDir()
	db, err := sql.Open(database.DriverName, "file:"+filepath.Join(dataDir, "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if _, err := database.Migrate(db); err != nil {
		t.Fatal(err)
	}

	discard := slog.New(slog.NewTextHandler(io.Discard, nil))
	vr := video.NewSQLiteRepository(db)
	processor := video.NewProcessor(vr, "", "", filepath.Join(dataDir, "thumbnails"), nil, discard, 1)
	svc := video.NewService(vr, processor, dataDir, discard, nil)
	lib := New(svc, discard)
	manager := tasks.NewManager(tasks.NewSQLiteStore(db), discard)
	lib.SetTaskManager(manager)
	t.Cleanup(manager.Close)

	p := filepath.Join(dataDir, "moment.mp4")
	if err := os.WriteFile(p, []byte("video"), 0o644); err != nil {
		t.Fatal(err)
	}
	v := &video.Video{
		Path: p, FileName: "moment.mp4", FileSize: 5, DurationMs: 60_000,
		Status: video.StatusAvailable, CreatedAt: 1, UpdatedAt: 1,
	}
	if err := vr.Create(v); err != nil {
		t.Fatal(err)
	}
	return lib, svc, v.ID
}

// A highlight add is handled by the video service's in-memory worker and never
// creates a row in the persistent task center.
func TestHighlightGenerationRunsOutsideTaskKernel(t *testing.T) {
	lib, svc, videoID := newHighlightLibrary(t)
	t.Cleanup(svc.CloseHighlights)
	svc.StartHighlights()

	added, err := lib.AddVideoHighlight(videoID, 1000, 0)
	if err != nil {
		t.Fatalf("add highlight: %v", err)
	}
	if added.Status != video.HighlightStatusQueued {
		t.Fatalf("added highlight = %+v, want queued", added)
	}

	deadline := time.Now().Add(3 * time.Second)
	for {
		list, err := lib.ListVideoHighlights(videoID)
		if err != nil {
			t.Fatalf("list highlights: %v", err)
		}
		for i := range list {
			if list[i].ID != added.ID {
				continue
			}
			if list[i].Status == video.HighlightStatusFailed {
				page, err := lib.QueryTasks(tasks.Query{Limit: 100})
				if err != nil {
					t.Fatal(err)
				}
				if page.Total != 0 {
					t.Fatalf("highlight created %d persisted tasks, want none", page.Total)
				}
				lib.tasks = nil
				if err := lib.DeleteVideoHighlight(videoID, added.ID); err != nil {
					t.Fatalf("delete highlight without task manager: %v", err)
				}
				return
			}
			if list[i].Status == video.HighlightStatusReady {
				t.Fatalf("highlight generated without ffmpeg: %+v", list[i])
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("highlight did not finish: %+v", list)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// TestHighlightFacadePassThrough keeps the four façade methods honest: the read
// returns what the service stored, validation happens once, and the two writes
// reach the service.
func TestHighlightFacadePassThrough(t *testing.T) {
	lib, svc, videoID := newHighlightLibrary(t)
	t.Cleanup(svc.CloseHighlights)

	added, err := lib.AddVideoHighlight(videoID, 90_000, 0)
	if err != nil {
		t.Fatalf("add: %v", err)
	}
	list, err := lib.ListVideoHighlights(videoID)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list) != 1 || list[0].ID != added.ID || list[0].Kind != video.HighlightKindMoment {
		t.Fatalf("list = %+v", list)
	}

	// An impossible range is refused by the same rules the desktop applies.
	if _, err := lib.AddVideoHighlight(videoID, 5000, 4000); err == nil {
		t.Error("an impossible range must be refused")
	}
	if list, _ := lib.ListVideoHighlights(videoID); len(list) != 1 {
		t.Errorf("a refused add stored a row: %+v", list)
	}

	// Unknown ids: delete is idempotent, retry reports the miss.
	if err := lib.DeleteVideoHighlight(videoID, 999); err != nil {
		t.Errorf("delete unknown: %v", err)
	}
	if err := lib.RetryVideoHighlight(videoID, 999); err == nil {
		t.Error("retrying a highlight that does not exist should report it")
	}

	if err := lib.DeleteVideoHighlight(videoID, added.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if list, _ := lib.ListVideoHighlights(videoID); len(list) != 0 {
		t.Errorf("highlights after delete = %+v", list)
	}
}

// TestHighlightPreviewPassThrough: the façade forwards the preview calls to the
// service, which validates before it renders anything — so a request that can
// never be saved is refused without touching ffmpeg. The render itself needs a
// real tool and is covered by the video package's integration test.
func TestHighlightPreviewPassThrough(t *testing.T) {
	lib, svc, videoID := newHighlightLibrary(t)
	t.Cleanup(svc.CloseHighlights)

	if _, err := lib.PreviewVideoHighlight(videoID, 5000, 4000); err == nil {
		t.Error("an impossible range must be refused")
	}
	if _, err := lib.AddVideoHighlightFromPreview(videoID, 5000, 4000,
		"preview/p-1-5000-4000-1-1.mp4"); err == nil {
		t.Error("an impossible range must be refused")
	}
	// A preview that is not there cannot be adopted; the dialog falls back to the
	// queue instead of failing the save.
	if _, err := lib.AddVideoHighlightFromPreview(videoID, 1000, 6000,
		"preview/p-1-1000-6000-1-1.mp4"); err == nil {
		t.Error("a missing preview must be reported as stale")
	}
	// Discarding something that is not a preview is a no-op, not a delete.
	if err := lib.DiscardVideoHighlightPreview("../../etc/passwd"); err != nil {
		t.Errorf("discard foreign path: %v", err)
	}
}

// TestListHighlightsGallery verifies that ListHighlights pairs ready highlights
// with their owning favorite's read model (title, actors, tags) and excludes
// non-ready or trashed entries.
func TestListHighlightsGallery(t *testing.T) {
	dataDir := t.TempDir()
	db, err := sql.Open(database.DriverName, "file:"+filepath.Join(dataDir, "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if _, err := database.Migrate(db); err != nil {
		t.Fatal(err)
	}

	discard := slog.New(slog.NewTextHandler(io.Discard, nil))
	vr := video.NewSQLiteRepository(db)
	jr := jav.NewSQLiteRepository(db)
	processor := video.NewProcessor(vr, "", "", filepath.Join(dataDir, "thumbnails"), nil, discard, 1)
	svc := video.NewService(vr, processor, dataDir, discard, nil)
	t.Cleanup(svc.CloseHighlights)
	jSvc := jav.NewService(jr, vr, nil, dataDir, nil, discard, 1)
	lib := New(svc, discard)
	lib.SetJavService(jSvc)

	p := filepath.Join(dataDir, "SSIS-001.mp4")
	if err := os.WriteFile(p, []byte("video"), 0o644); err != nil {
		t.Fatal(err)
	}
	v := &video.Video{
		Path: p, FileName: "SSIS-001.mp4", FileSize: 5, DurationMs: 60_000,
		Status: video.StatusAvailable, CreatedAt: 1, UpdatedAt: 1,
	}
	if err := vr.Create(v); err != nil {
		t.Fatal(err)
	}
	if err := jr.PrepareTask(v.ID, false); err != nil {
		t.Fatal(err)
	}
	if err := jr.SaveSuccess(v.ID, jav.Metadata{
		Code:   "SSIS-001",
		Title:  "Original Title",
		Actors: []string{"演员甲"},
		Tags:   []string{"单体作品"},
	}, "filename", 1); err != nil {
		t.Fatal(err)
	}
	if err := jr.SetTitleTranslation(v.ID, "中文译名", ""); err != nil {
		t.Fatal(err)
	}

	h1 := &video.Highlight{
		VideoID: v.ID, Kind: video.HighlightKindMoment, StartMs: 1000,
		MediaPath: "highlights/h-1-1-1.jpg", Status: video.HighlightStatusReady,
		CreatedAt: 10, UpdatedAt: 10, FinishedAt: 100,
	}
	h2 := &video.Highlight{
		VideoID: v.ID, Kind: video.HighlightKindRange, StartMs: 2000, EndMs: 7000,
		MediaPath: "highlights/h-1-2-2.mp4", Status: video.HighlightStatusReady,
		CreatedAt: 20, UpdatedAt: 20, FinishedAt: 200,
	}
	queued := &video.Highlight{
		VideoID: v.ID, Kind: video.HighlightKindMoment, StartMs: 3000,
		MediaPath: "highlights/h-1-3-3.jpg", Status: video.HighlightStatusQueued,
		CreatedAt: 30, UpdatedAt: 30,
	}
	for _, h := range []*video.Highlight{h1, h2, queued} {
		if err := vr.CreateHighlight(h); err != nil {
			t.Fatal(err)
		}
	}

	items, err := lib.ListHighlights()
	if err != nil {
		t.Fatalf("list highlights: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("len(items) = %d, want 2 ready highlights", len(items))
	}
	if items[0].Highlight.ID != h2.ID || items[1].Highlight.ID != h1.ID {
		t.Errorf("order = [%d, %d], want newest first [%d, %d]",
			items[0].Highlight.ID, items[1].Highlight.ID, h2.ID, h1.ID)
	}
	if items[0].Video.JavCode != "SSIS-001" || items[0].Video.JavTitleZh != "中文译名" {
		t.Errorf("video read model not attached: %+v", items[0].Video)
	}
	if len(items[0].Video.Actors) != 1 || items[0].Video.Actors[0] != "演员甲" {
		t.Errorf("actors = %v, want [演员甲]", items[0].Video.Actors)
	}
	if len(items[0].Video.Tags) != 1 || items[0].Video.Tags[0] != "单体作品" {
		t.Errorf("tags = %v, want [单体作品]", items[0].Video.Tags)
	}

	if err := lib.RemoveVideo(v.ID); err != nil {
		t.Fatalf("remove video: %v", err)
	}
	items, err = lib.ListHighlights()
	if err != nil {
		t.Fatalf("list after trash: %v", err)
	}
	if len(items) != 0 {
		t.Errorf("trashed favorite's highlights still appeared: %+v", items)
	}
}

// memVideoRepo preview methods: the facade test for EnsureVideoPreview uses a
// minimal cache map keyed by video id.
func (r *memVideoRepo) GetVideoPreview(videoID int64) (*video.VideoPreview, error) {
	for i := range r.all {
		if r.all[i].ID == videoID {
			if r.previews == nil {
				return nil, video.ErrNotFound
			}
			if p, ok := r.previews[videoID]; ok {
				copied := p
				return &copied, nil
			}
		}
	}
	return nil, video.ErrNotFound
}

func (r *memVideoRepo) ListVideoPreviews() ([]video.VideoPreview, error) {
	out := make([]video.VideoPreview, 0, len(r.previews))
	for _, p := range r.previews {
		out = append(out, p)
	}
	return out, nil
}

func (r *memVideoRepo) SaveVideoPreview(p *video.VideoPreview) (bool, error) {
	if _, err := r.GetAny(p.VideoID); err != nil {
		return false, nil
	}
	if r.previews == nil {
		r.previews = make(map[int64]video.VideoPreview)
	}
	r.previews[p.VideoID] = *p
	return true, nil
}
