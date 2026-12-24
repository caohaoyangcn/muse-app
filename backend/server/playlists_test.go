package server

import (
	"database/sql"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"muse-app/backend/api"
	"muse-app/backend/database"
	"muse-app/backend/playlist"
	"muse-app/backend/video"
)

// newPlaylistServer starts a real SQLite-backed library with two favorites and
// the playlist service wired, so the HTTP handlers exercise the same façade and
// persistence as production.
func newPlaylistServer(t *testing.T) (base string, firstID, secondID int64) {
	t.Helper()
	dir := t.TempDir()
	db, err := sql.Open(database.DriverName, "file:"+filepath.Join(dir, "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if _, err := database.Migrate(db); err != nil {
		t.Fatal(err)
	}

	log := slog.New(slog.DiscardHandler)
	repo := video.NewSQLiteRepository(db)
	lib := api.New(video.NewService(repo, nil, dir, log, nil), log)
	lib.SetPlaylistService(playlist.NewService(playlist.NewSQLiteRepository(db), nil))

	ids := make([]int64, 0, 2)
	for _, name := range []string{"a.mp4", "b.mp4"} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte("0123456789"), 0o644); err != nil {
			t.Fatal(err)
		}
		v := &video.Video{Path: path, FileName: name, FileSize: 10, Status: video.StatusAvailable}
		if err := repo.Create(v); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, v.ID)
	}

	srv := New(lib, dir, log)
	listenLoopback(srv)
	info, err := srv.Start(0)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	t.Cleanup(func() { _ = srv.Stop() })
	return "http://127.0.0.1:" + strconv.Itoa(info.Port), ids[0], ids[1]
}

func playlistDo(t *testing.T, method, url, body string) (int, []byte) {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, raw
}

func TestAPIPlaylistsCRUDAndMembership(t *testing.T) {
	base, first, second := newPlaylistServer(t)

	// Initially only the pinned 稍后再看 playlist exists.
	status, raw := playlistDo(t, http.MethodGet, base+"/api/playlists", "")
	if status != http.StatusOK {
		t.Fatalf("list playlists status = %d, body=%s", status, raw)
	}
	var playlists []playlist.Playlist
	if err := json.Unmarshal(raw, &playlists); err != nil {
		t.Fatalf("decode playlists: %v", err)
	}
	if len(playlists) != 1 || playlists[0].ID != 0 || playlists[0].Name != "稍后再看" || !playlists[0].BuiltIn {
		t.Fatalf("initial playlists = %+v", playlists)
	}

	// Watch Later membership uses ID 0 and keeps the existing queue order.
	status, raw = playlistDo(t, http.MethodPut, base+"/api/playlists/0/membership",
		`{"videoIds":[`+strconv.FormatInt(first, 10)+`],"member":true}`)
	if status != http.StatusNoContent {
		t.Fatalf("add watch later membership status = %d, body=%s", status, raw)
	}
	status, raw = playlistDo(t, http.MethodGet, base+"/api/playlists/0/videos", "")
	if status != http.StatusOK {
		t.Fatalf("watch later videos status = %d, body=%s", status, raw)
	}
	var videos []video.Video
	if err := json.Unmarshal(raw, &videos); err != nil {
		t.Fatalf("decode watch later videos: %v", err)
	}
	if len(videos) != 1 || videos[0].ID != first {
		t.Fatalf("watch later videos = %+v", videos)
	}

	// Create a custom playlist, validate names, add members and read them back.
	status, raw = playlistDo(t, http.MethodPost, base+"/api/playlists", `{"name":"周末观影"}`)
	if status != http.StatusOK {
		t.Fatalf("create playlist status = %d, body=%s", status, raw)
	}
	var created playlist.Playlist
	if err := json.Unmarshal(raw, &created); err != nil {
		t.Fatalf("decode created playlist: %v", err)
	}
	if created.ID <= 0 || created.Name != "周末观影" || created.BuiltIn {
		t.Fatalf("created = %+v", created)
	}
	status, raw = playlistDo(t, http.MethodPost, base+"/api/playlists", `{"name":"周末观影"}`)
	if status != http.StatusBadRequest || !strings.Contains(string(raw), "已经有同名片单") {
		t.Fatalf("duplicate create status = %d, body=%s", status, raw)
	}
	status, raw = playlistDo(t, http.MethodPost, base+"/api/playlists", `{"name":"   "}`)
	if status != http.StatusBadRequest || !strings.Contains(string(raw), "请输入片单名称") {
		t.Fatalf("empty name status = %d, body=%s", status, raw)
	}

	customURL := base + "/api/playlists/" + strconv.FormatInt(created.ID, 10)
	status, raw = playlistDo(t, http.MethodPut, customURL+"/membership",
		`{"videoIds":[`+strconv.FormatInt(first, 10)+`,`+strconv.FormatInt(second, 10)+`],"member":true}`)
	if status != http.StatusNoContent {
		t.Fatalf("add membership status = %d, body=%s", status, raw)
	}
	status, raw = playlistDo(t, http.MethodGet, customURL+"/videos", "")
	if status != http.StatusOK {
		t.Fatalf("playlist videos status = %d, body=%s", status, raw)
	}
	videos = nil
	if err := json.Unmarshal(raw, &videos); err != nil {
		t.Fatalf("decode playlist videos: %v", err)
	}
	if len(videos) != 2 {
		t.Fatalf("playlist videos count = %d, want 2", len(videos))
	}

	status, raw = playlistDo(t, http.MethodGet, base+"/api/videos/"+strconv.FormatInt(first, 10)+"/playlists", "")
	if status != http.StatusOK {
		t.Fatalf("video playlists status = %d, body=%s", status, raw)
	}
	var ids []int64
	if err := json.Unmarshal(raw, &ids); err != nil {
		t.Fatalf("decode video playlists: %v", err)
	}
	if len(ids) != 2 || ids[0] != 0 || ids[1] != created.ID {
		t.Fatalf("video playlists = %v, want [0 %d]", ids, created.ID)
	}

	status, raw = playlistDo(t, http.MethodPut, customURL, `{"name":"周末重看"}`)
	if status != http.StatusOK {
		t.Fatalf("rename status = %d, body=%s", status, raw)
	}
	var renamed playlist.Playlist
	if err := json.Unmarshal(raw, &renamed); err != nil || renamed.Name != "周末重看" {
		t.Fatalf("renamed = %+v, err=%v", renamed, err)
	}

	// Removing a member leaves the favorite in the library.
	status, raw = playlistDo(t, http.MethodPut, customURL+"/membership",
		`{"videoIds":[`+strconv.FormatInt(first, 10)+`],"member":false}`)
	if status != http.StatusNoContent {
		t.Fatalf("remove membership status = %d, body=%s", status, raw)
	}
	status, raw = playlistDo(t, http.MethodGet, customURL+"/videos", "")
	if status != http.StatusOK {
		t.Fatalf("playlist videos after remove status = %d, body=%s", status, raw)
	}
	videos = nil
	_ = json.Unmarshal(raw, &videos)
	if len(videos) != 1 || videos[0].ID != second {
		t.Fatalf("playlist videos after remove = %+v", videos)
	}
	status, raw = playlistDo(t, http.MethodGet, base+"/api/videos", "")
	if status != http.StatusOK || !strings.Contains(string(raw), "a.mp4") {
		t.Fatalf("library after membership remove status = %d, body=%s", status, raw)
	}

	// Built-in playlist cannot be renamed or deleted; deleting a custom one
	// leaves the library intact.
	if status, raw = playlistDo(t, http.MethodDelete, base+"/api/playlists/0", ""); status != http.StatusBadRequest {
		t.Errorf("delete built-in status = %d, body=%s, want 400", status, raw)
	}
	if status, raw = playlistDo(t, http.MethodDelete, customURL, ""); status != http.StatusNoContent {
		t.Fatalf("delete playlist status = %d, body=%s", status, raw)
	}
	if status, _ = playlistDo(t, http.MethodGet, customURL+"/videos", ""); status != http.StatusNotFound {
		t.Errorf("videos of deleted playlist status = %d, want 404", status)
	}
	if status, raw = playlistDo(t, http.MethodGet, base+"/api/videos", ""); status != http.StatusOK || !strings.Contains(string(raw), "a.mp4") || !strings.Contains(string(raw), "b.mp4") {
		t.Errorf("library after playlist delete status = %d, body=%s", status, raw)
	}

	if status, _ = playlistDo(t, http.MethodPut, customURL+"/membership", `{bad json`); status != http.StatusBadRequest {
		t.Errorf("bad membership body status = %d, want 400", status)
	}
	if status, _ = playlistDo(t, http.MethodPut, base+"/api/playlists/-1/membership", `{"videoIds":[1],"member":true}`); status != http.StatusBadRequest {
		t.Errorf("negative playlist id status = %d, want 400", status)
	}
}
