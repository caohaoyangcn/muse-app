package server

import (
	"database/sql"
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"muse-app/backend/api"
	"muse-app/backend/database"
	"muse-app/backend/video"
)

// newPreviewTestServer starts the real library over a local sample file with
// the access key disabled, mirroring how tests reach the LAN endpoints.
func newPreviewTestServer(t *testing.T, durationMs int64) (repo video.VideoRepository, dir string, base string, v *video.Video) {
	t.Helper()
	dir = t.TempDir()
	mediaPath := filepath.Join(dir, "sample.mp4")
	payload := []byte("0123456789")
	if err := os.WriteFile(mediaPath, payload, 0o644); err != nil {
		t.Fatal(err)
	}

	db, err := sql.Open(database.DriverName, "file:"+filepath.Join(dir, "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if _, err := database.Migrate(db); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, video.PreviewRelativeDir), 0o755); err != nil {
		t.Fatal(err)
	}

	log := slog.New(slog.DiscardHandler)
	repo = video.NewSQLiteRepository(db)
	svc := video.NewService(repo, nil, dir, log, nil)
	t.Cleanup(svc.CloseVideoPreviews)
	lib := api.New(svc, log)
	v = &video.Video{
		Path: mediaPath, FileName: "sample.mp4",
		FileSize: int64(len(payload)), Status: video.StatusAvailable,
	}
	if err := repo.Create(v); err != nil {
		t.Fatal(err)
	}
	if durationMs != 0 {
		if err := repo.UpdateMetadata(v.ID, durationMs, 1280, 720, 30, 1, "h264", "aac"); err != nil {
			t.Fatal(err)
		}
	}

	srv := New(lib, dir, log)
	listenLoopback(srv)
	info, err := srv.Start(0)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	t.Cleanup(func() { _ = srv.Stop() })
	return repo, dir, "http://127.0.0.1:" + strconv.Itoa(info.Port), v
}

func postPreview(t *testing.T, url string) (*http.Response, video.PreviewState) {
	t.Helper()
	res, err := http.Post(url, "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	var state video.PreviewState
	if res.StatusCode == http.StatusOK {
		if err := json.NewDecoder(res.Body).Decode(&state); err != nil {
			t.Fatalf("decode preview state: %v", err)
		}
	}
	return res, state
}

func TestPreviewEndpointReadyServesFileAndCaches(t *testing.T) {
	repo, dir, base, v := newPreviewTestServer(t, 60_000)
	info, err := os.Stat(v.Path)
	if err != nil {
		t.Fatal(err)
	}
	rel := video.PreviewRelativeDir + "/" + video.PreviewFileName(v.ID)
	if ok, err := repo.SaveVideoPreview(&video.VideoPreview{
		VideoID:     v.ID,
		MediaPath:   rel,
		SourceSize:  info.Size(),
		SourceMtime: info.ModTime().UnixNano(),
		Bytes:       10,
		Status:      video.PreviewStatusReady,
		UpdatedAt:   1234,
	}); err != nil || !ok {
		t.Fatalf("save preview row = %v, %v", ok, err)
	}
	previewPath := filepath.Join(dir, video.PreviewRelativeDir, video.PreviewFileName(v.ID))
	if err := os.WriteFile(previewPath, []byte("0123456789"), 0o644); err != nil {
		t.Fatal(err)
	}

	res, state := postPreview(t, base+"/api/videos/"+strconv.FormatInt(v.ID, 10)+"/preview")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("preview endpoint = %d, want 200", res.StatusCode)
	}
	if state.Status != video.PreviewStatusReady || state.MediaPath != rel || state.UpdatedAt != 1234 {
		t.Errorf("state = %+v, want ready with cached path and timestamp", state)
	}

	status, body, _ := getStatusAndBody(t, base+"/previews/"+video.PreviewFileName(v.ID), nil)
	if status != http.StatusOK || body != "0123456789" {
		t.Errorf("preview media = %d %q, want the cached bytes", status, body)
	}
}

func TestPreviewEndpointPendingThenUnavailableAfterFailure(t *testing.T) {
	repo, _, base, v := newPreviewTestServer(t, 60_000)

	// No cached row: the first request queues generation and answers pending.
	// This test service has no ffmpeg binary, so the queued run fails quickly.
	res, state := postPreview(t, base+"/api/videos/"+strconv.FormatInt(v.ID, 10)+"/preview")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("first preview request = %d, want 200", res.StatusCode)
	}
	if state.Status != video.PreviewStatusPending {
		t.Errorf("first state = %+v, want pending", state)
	}

	deadline := time.Now().Add(3 * time.Second)
	for {
		row, err := repo.GetVideoPreview(v.ID)
		if err == nil && row.Status == video.PreviewStatusFailed {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("preview did not settle as failed: row=%+v err=%v", row, err)
		}
		time.Sleep(5 * time.Millisecond)
	}
	// Give the worker a moment to drop the in-memory pending marker.
	deadline = time.Now().Add(3 * time.Second)
	for {
		res, state = postPreview(t, base+"/api/videos/"+strconv.FormatInt(v.ID, 10)+"/preview")
		if res.StatusCode == http.StatusOK && state.Status == video.PreviewStatusUnavailable {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("post-failure state = %+v (status %d), want unavailable", state, res.StatusCode)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestPreviewEndpointUnavailableAndNotFound(t *testing.T) {
	_, _, base, v := newPreviewTestServer(t, 0)

	res, state := postPreview(t, base+"/api/videos/"+strconv.FormatInt(v.ID, 10)+"/preview")
	if res.StatusCode != http.StatusOK || state.Status != video.PreviewStatusUnavailable {
		t.Errorf("unknown-duration preview = %d %+v, want 200 unavailable", res.StatusCode, state)
	}

	res, _ = postPreview(t, base+"/api/videos/999999/preview")
	if res.StatusCode != http.StatusNotFound {
		t.Errorf("missing video preview = %d, want 404", res.StatusCode)
	}
	res, _ = postPreview(t, base+"/api/videos/not-a-number/preview")
	if res.StatusCode != http.StatusBadRequest {
		t.Errorf("invalid id preview = %d, want 400", res.StatusCode)
	}

	// Only the generator's exact preview names are readable.
	for _, name := range []string{"pv-1.mp4.part", "notes.txt", "pv-1.mp4.bak"} {
		status, _, _ := getStatusAndBody(t, base+"/previews/"+name, nil)
		if status != http.StatusNotFound {
			t.Errorf("GET /previews/%s = %d, want 404", name, status)
		}
	}
}
