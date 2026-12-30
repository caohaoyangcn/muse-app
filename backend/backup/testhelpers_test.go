package backup

import (
	"context"
	"database/sql"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"muse-app/backend/database"
)

type cmdCall struct {
	Path   string
	Args   []string
	Env    []string
	Dir    string
	OnLine func(string)
}

type fakeRunner struct {
	mu      sync.Mutex
	calls   []cmdCall
	handler func(call cmdCall) cmdResult
	def     cmdResult
}

func (f *fakeRunner) Run(ctx context.Context, path string, args []string, env []string, dir string, onLine func(line string)) cmdResult {
	if ctx.Err() != nil {
		return cmdResult{ExitCode: -1, Err: ctx.Err()}
	}
	call := cmdCall{Path: path, Args: append([]string{}, args...), Env: append([]string{}, env...), Dir: dir, OnLine: onLine}
	f.mu.Lock()
	f.calls = append(f.calls, call)
	handler := f.handler
	def := f.def
	f.mu.Unlock()
	if handler != nil {
		return handler(call)
	}
	return def
}

func (f *fakeRunner) Calls() []cmdCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]cmdCall{}, f.calls...)
}

func quietLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// newTestService builds a service over a migrated temp data directory with a
// fake restic binary lookup. Tests replace svc.runner with a fakeRunner.
func newTestService(t *testing.T) (*Service, *sql.DB, string) {
	t.Helper()
	dataDir := t.TempDir()
	db, _, err := database.Open(dataDir)
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	svc := NewService(dataDir, db, nil, quietLogger())
	svc.lookupRestic = func() (string, error) { return "restic.exe", nil }
	return svc, db, dataDir
}

// resticCommand returns the subcommand name from a restic argument list
// (skipping global flags and their values).
func resticCommand(args []string) string {
	valueFlags := map[string]bool{"-r": true, "--cache-dir": true, "-o": true, "--repo": true, "--password-file": true, "--host": true, "--tag": true}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if valueFlags[arg] {
			i++
			continue
		}
		if strings.HasPrefix(arg, "-") {
			continue
		}
		return arg
	}
	return ""
}

func repoArg(args []string) string {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == "-r" {
			return args[i+1]
		}
	}
	return ""
}

func flagValue(args []string, flag string) string {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == flag {
			return args[i+1]
		}
	}
	return ""
}

func envValue(env []string, key string) string {
	for _, entry := range env {
		if strings.HasPrefix(entry, key+"=") {
			return strings.TrimPrefix(entry, key+"=")
		}
	}
	return ""
}

func writeTestFile(t *testing.T, root, rel, content string) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", rel, err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", rel, err)
	}
}

// seedLibrary inserts a small representative library and its generated files:
// a scrolled cover, an avatar, subtitle outputs and one ready highlight, plus
// files that must stay out of the backup (orphans, thumbnails, previews,
// model files) and credentials that must be stripped from the DB snapshot.
func seedLibrary(t *testing.T, dataDir string, db *sql.DB) {
	t.Helper()
	mustExec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatalf("seed exec %q: %v", query, err)
		}
	}
	mustExec(`INSERT INTO videos (id, path, file_name, file_size, created_at, updated_at, status, thumbnail_path, cover_source, scraped_cover_path)
		VALUES (1, 'D:\\video\\ABC-123.mp4', 'ABC-123.mp4', 100, 10, 10, 'available', 'covers/jav/1.jpg', 'scraped', 'covers/jav/1.jpg')`)
	mustExec(`INSERT INTO videos (id, path, file_name, file_size, created_at, updated_at, status)
		VALUES (2, 'D:\\video\\ABC-124.mp4', 'ABC-124.mp4', 100, 10, 10, 'available')`)
	mustExec(`INSERT INTO actor_profiles (name, avatar_path, created_at, updated_at) VALUES ('演员甲', 'avatars/a1.jpg', 10, 10)`)
	mustExec(`INSERT INTO video_subtitles (video_id, status, zh_file, sidecar_files_json, created_at, updated_at)
		VALUES (1, 'ready', 'subtitles/1/zh.srt', '["D:\\\\video\\\\ABC-123.srt"]', 10, 10)`)
	mustExec(`INSERT INTO video_highlights (video_id, kind, start_ms, media_path, status, created_at, updated_at)
		VALUES (1, 'moment', 1000, 'highlights/h-1.jpg', 'ready', 10, 10)`)
	mustExec(`INSERT INTO settings (key, value) VALUES ('llm_api_key_dpapi', 'protected-key')`)
	mustExec(`INSERT INTO settings (key, value) VALUES ('lan_access_key', 'lan-secret')`)
	mustExec(`INSERT INTO settings (key, value) VALUES ('extension_pairing_token', 'pair-token')`)
	mustExec(`INSERT INTO settings (key, value) VALUES ('window_placement', '{"x":1}')`)
	mustExec(`INSERT INTO cloud_connections (name, endpoint, password_enc, created_at, updated_at)
		VALUES ('源', 'https://example.invalid/dav', 'cloud-secret', 10, 10)`)

	writeTestFile(t, dataDir, "covers/jav/1.jpg", "cover-bytes")
	writeTestFile(t, dataDir, "avatars/a1.jpg", "avatar-bytes")
	writeTestFile(t, dataDir, "subtitles/1/zh.ass", "[Script Info]")
	writeTestFile(t, dataDir, "subtitles/1/zh.srt", "1\n00:00:00,000 --> 00:00:01,000\n你好\n")
	writeTestFile(t, dataDir, "subtitles/1/zh.vtt", "WEBVTT")
	writeTestFile(t, dataDir, "subtitles/1/meta.json", "{}")
	writeTestFile(t, dataDir, "subtitles/1/asr/chunk-000.json", "cache")
	writeTestFile(t, dataDir, "subtitles/1/llm/polish-000.json", "cache")
	writeTestFile(t, dataDir, "highlights/h-1.jpg", "highlight-bytes")
	// Out-of-scope files.
	writeTestFile(t, dataDir, "covers/jav/999.jpg", "orphan-cover")
	writeTestFile(t, dataDir, "thumbnails/1.jpg", "thumbnail")
	writeTestFile(t, dataDir, "previews/pv-1.mp4", "preview")
	writeTestFile(t, dataDir, "subtitles/models/large-v3-turbo/model.bin", "model")
}

func waitForRestore(t *testing.T, svc *Service) *RestoreState {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		state, err := svc.GetRestoreState()
		if err != nil {
			t.Fatalf("get restore state: %v", err)
		}
		if !state.Running {
			return state
		}
		if time.Now().After(deadline) {
			t.Fatalf("restore did not finish in time: %+v", state)
		}
		time.Sleep(5 * time.Millisecond)
	}
}
