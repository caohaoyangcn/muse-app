package backup

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"muse-app/backend/database"
)

// buildRestoreFixture creates a complete staging snapshot (manifest + files +
// sanitized app.db) with extra rows that exercise the restore normalisation:
// a custom cover image that is not backed up, an invalid Python path setting,
// a running task, and a running subtitle record.
func buildRestoreFixture(t *testing.T) (string, *manifest) {
	t.Helper()
	svc, db, dataDir := newTestService(t)
	_ = svc
	seedLibrary(t, dataDir, db)
	mustExec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatalf("fixture exec %q: %v", query, err)
		}
	}
	mustExec(`UPDATE videos SET thumbnail_path = 'thumbnails/2.jpg', cover_source = 'custom_frame', custom_cover_at = 123 WHERE id = 2`)
	mustExec(`INSERT INTO settings (key, value) VALUES ('subtitle_python_path', 'Z:\\not-installed\\python.exe')`)
	mustExec(`INSERT INTO settings (key, value) VALUES ('subtitle_model_dir', 'Z:\\not-installed\\model')`)
	mustExec(`INSERT INTO tasks (type, title, state, created_at, updated_at, trigger) VALUES ('subtitle', '测试字幕', 'running', 10, 10, 'manual')`)
	mustExec(`INSERT INTO task_attempts (task_id, number, state, started_at) VALUES (1, 1, 'running', 10)`)
	mustExec(`INSERT INTO video_subtitles (video_id, status, zh_file, created_at, updated_at) VALUES (2, 'running', '', 10, 10)`)
	// Extend the fixture manifest with a newer-schema marker option later.

	fixtureDir := filepath.Join(t.TempDir(), "fixture")
	m, err := prepareStaging(context.Background(), dataDir, db, fixtureDir, config{
		DeviceID:   "device-restore",
		DeviceName: "DESKTOP-RESTORE",
	}, "manual", 1_700_000_000_000)
	if err != nil {
		t.Fatalf("prepare fixture: %v", err)
	}
	return fixtureDir, m
}

func restoreFixtureRunner(fixtureDir string, tamper func(target string)) func(cmdCall) cmdResult {
	return resticHandler(func(call cmdCall) (cmdResult, bool) {
		if resticCommand(call.Args) != "restore" {
			return cmdResult{}, false
		}
		target := flagValue(call.Args, "--target")
		if target == "" {
			return cmdResult{ExitCode: 1, Stderr: "missing --target"}, true
		}
		if err := copyTree(fixtureDir, target, nil); err != nil {
			return cmdResult{ExitCode: 1, Stderr: err.Error()}, true
		}
		if tamper != nil {
			tamper(target)
		}
		if call.OnLine != nil {
			call.OnLine(`{"message_type":"status","percent_done":0.5,"total_files":8,"files_restored":4,"total_bytes":100,"bytes_restored":50}`)
			call.OnLine(`{"message_type":"summary","total_files":8,"files_restored":8,"total_bytes":100,"bytes_restored":100}`)
		}
		return cmdResult{ExitCode: 0}, true
	})
}

func startVerifiedRestore(t *testing.T, svc *Service, snapshotID string) *RestoreState {
	t.Helper()
	if _, err := svc.StartRestore(snapshotID); err != nil {
		t.Fatalf("StartRestore: %v", err)
	}
	state := waitForRestore(t, svc)
	if state.Phase != PhaseReady || !state.Ready || state.Error != "" {
		t.Fatalf("restore state = %+v", state)
	}
	return state
}

func TestRestoreExportCopiesVerifiedData(t *testing.T) {
	fixtureDir, m := buildRestoreFixture(t)
	svc, _, _ := newTestService(t)
	svc.runner = &fakeRunner{handler: restoreFixtureRunner(fixtureDir, nil)}
	configureTestTarget(t, svc)

	if _, err := svc.StartRestore("not-a-snapshot"); err == nil {
		t.Fatal("invalid snapshot id accepted")
	}
	state := startVerifiedRestore(t, svc, "abcdef12")
	if state.SnapshotID != "abcdef12" || state.FilesTotal != len(m.Files) || state.BytesTotal != m.Totals.Bytes {
		t.Errorf("verified state = %+v", state)
	}

	dest := filepath.Join(t.TempDir(), "MuseRestore")
	out, err := svc.ApplyRestore(RestoreRequest{Mode: "export", Destination: dest})
	if err != nil {
		t.Fatalf("ApplyRestore export: %v", err)
	}
	if out.Mode != "export" || out.ResultDir != dest || out.Phase != PhaseDone {
		t.Errorf("apply result = %+v", out)
	}
	for _, rel := range []string{
		"app.db",
		"covers/jav/1.jpg",
		"avatars/a1.jpg",
		"subtitles/1/zh.srt",
		"subtitles/1/zh.ass",
		"subtitles/1/zh.vtt",
		"subtitles/1/meta.json",
		"highlights/h-1.jpg",
	} {
		if _, err := os.Stat(filepath.Join(dest, filepath.FromSlash(rel))); err != nil {
			t.Errorf("exported file %s missing: %v", rel, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dest, "manifest.json")); err == nil {
		t.Error("manifest.json should not be exported into the data folder")
	}
	for _, rel := range []string{"covers/jav/999.jpg", "subtitles/1/asr/chunk-000.json", "subtitles/models/large-v3-turbo/model.bin"} {
		if _, err := os.Stat(filepath.Join(dest, filepath.FromSlash(rel))); err == nil {
			t.Errorf("out-of-scope file %s was restored", rel)
		}
	}

	// Restore staging is gone after export; a fresh restore also refuses a
	// non-empty export destination.
	if _, err := os.Stat(svc.restoreDir); !os.IsNotExist(err) {
		if entries, readErr := os.ReadDir(svc.restoreDir); readErr == nil && len(entries) > 0 {
			t.Error("restore staging directory was not cleaned")
		}
	}
	if err := ensureEmptyDirectory(dest); err == nil {
		t.Error("non-empty export directory accepted")
	}
}

func TestRestoreDetectsTamperedFile(t *testing.T) {
	fixtureDir, _ := buildRestoreFixture(t)
	svc, _, _ := newTestService(t)
	svc.runner = &fakeRunner{handler: restoreFixtureRunner(fixtureDir, func(target string) {
		// Same size as the original so the integrity failure is the SHA-256
		// mismatch rather than a size mismatch.
		_ = os.WriteFile(filepath.Join(target, "covers", "jav", "1.jpg"), []byte("tampered-xx"), 0o644)
	})}
	configureTestTarget(t, svc)
	if _, err := svc.StartRestore("abcdef12"); err != nil {
		t.Fatalf("StartRestore: %v", err)
	}
	state := waitForRestore(t, svc)
	if state.Phase != PhaseError || !strings.Contains(state.Error, "SHA-256") {
		t.Fatalf("tampered restore state = %+v", state)
	}
	if _, err := svc.ApplyRestore(RestoreRequest{Mode: "export", Destination: t.TempDir()}); err == nil {
		t.Error("ApplyRestore accepted a failed verification")
	}
}

func TestRestoreRejectsNewerSchemaSnapshot(t *testing.T) {
	fixtureDir, m := buildRestoreFixture(t)
	m.SchemaVersion = database.RequiredSchemaVersion() + 1
	encoded, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		t.Fatalf("marshal manifest: %v", err)
	}
	if err := os.WriteFile(filepath.Join(fixtureDir, "manifest.json"), encoded, 0o644); err != nil {
		t.Fatalf("write manifest: %v", err)
	}
	svc, _, _ := newTestService(t)
	svc.runner = &fakeRunner{handler: restoreFixtureRunner(fixtureDir, nil)}
	configureTestTarget(t, svc)
	if _, err := svc.StartRestore("abcdef12"); err != nil {
		t.Fatalf("StartRestore: %v", err)
	}
	state := waitForRestore(t, svc)
	if state.Phase != PhaseError || !strings.Contains(state.Error, "更新版本") {
		t.Fatalf("newer schema restore state = %+v", state)
	}
}

func TestRestoreReplaceIsAppliedAtNextStartup(t *testing.T) {
	fixtureDir, m := buildRestoreFixture(t)
	destSvc, destDB, destDataDir := newTestService(t)
	destSvc.runner = &fakeRunner{handler: restoreFixtureRunner(fixtureDir, nil)}
	configureTestTarget(t, destSvc)

	// Existing data that must be moved aside (never deleted) and preserved
	// assets that live outside the backup scope (Whisper models).
	writeTestFile(t, destDataDir, "covers/jav/old.jpg", "old-cover")
	writeTestFile(t, destDataDir, "subtitles/999/zh.srt", "old-subtitle")
	writeTestFile(t, destDataDir, "subtitles/models/large-v3-turbo/model.bin", "keep-model")
	if _, err := destDB.Exec(`INSERT INTO settings (key, value) VALUES ('window_placement', '{"x":9}')`); err != nil {
		t.Fatalf("seed existing db: %v", err)
	}

	startVerifiedRestore(t, destSvc, "abcdef12")
	out, err := destSvc.ApplyRestore(RestoreRequest{Mode: "replace", PauseSubtitles: true})
	if err != nil {
		t.Fatalf("ApplyRestore replace: %v", err)
	}
	if !out.RestartRequired || out.Mode != "replace" || out.Phase != PhaseDone {
		t.Errorf("replace apply result = %+v", out)
	}
	if _, err := os.Stat(filepath.Join(destDataDir, "backup", pendingRestoreDirName, "manifest.json")); err != nil {
		t.Errorf("pending restore directory missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(destDataDir, "backup", pendingRestoreMarkerName)); err != nil {
		t.Errorf("pending restore marker missing: %v", err)
	}

	// Simulate the next launch: the app's DB connection is closed before
	// ApplyPendingRestore runs.
	_ = destDB.Close()
	result, err := ApplyPendingRestore(destDataDir, quietLogger())
	if err != nil {
		t.Fatalf("ApplyPendingRestore: %v", err)
	}
	if !result.Applied || result.SnapshotID != "abcdef12" || !result.PauseSubtitles {
		t.Errorf("apply pending result = %+v", result)
	}
	if result.PreRestoreDir == "" {
		t.Fatal("pre-restore directory not reported")
	}
	if _, err := os.Stat(filepath.Join(result.PreRestoreDir, "app.db")); err != nil {
		t.Errorf("old app.db not moved to pre-restore dir: %v", err)
	}
	if _, err := os.Stat(filepath.Join(result.PreRestoreDir, "covers", "jav", "old.jpg")); err != nil {
		t.Errorf("old cover not moved to pre-restore dir: %v", err)
	}
	if _, err := os.Stat(filepath.Join(result.PreRestoreDir, "subtitles", "999", "zh.srt")); err != nil {
		t.Errorf("old subtitle dir not moved to pre-restore dir: %v", err)
	}
	if _, err := os.Stat(filepath.Join(destDataDir, "subtitles", "models", "large-v3-turbo", "model.bin")); err != nil {
		t.Errorf("model directory was not preserved: %v", err)
	}
	if _, err := os.Stat(filepath.Join(destDataDir, "covers", "jav", "old.jpg")); err == nil {
		t.Error("old cover still present in active data dir")
	}
	if _, err := os.Stat(filepath.Join(destDataDir, "backup", pendingRestoreDirName)); err == nil {
		t.Error("pending restore directory was not cleaned up")
	}
	if _, err := os.Stat(filepath.Join(destDataDir, "backup", pendingRestoreMarkerName)); err == nil {
		t.Error("pending restore marker was not cleaned up")
	}

	// Verify the restored files and normalised database.
	for _, rel := range []string{"app.db", "covers/jav/1.jpg", "avatars/a1.jpg", "subtitles/1/zh.srt", "highlights/h-1.jpg"} {
		if _, err := os.Stat(filepath.Join(destDataDir, filepath.FromSlash(rel))); err != nil {
			t.Errorf("restored file %s missing: %v", rel, err)
		}
	}
	restored, err := sql.Open(database.DriverName, filepath.Join(destDataDir, "app.db"))
	if err != nil {
		t.Fatalf("open restored db: %v", err)
	}
	defer func() { _ = restored.Close() }()
	var integrity string
	if err := restored.QueryRow(`PRAGMA integrity_check`).Scan(&integrity); err != nil || integrity != "ok" {
		t.Errorf("restored db integrity = %q err=%v", integrity, err)
	}
	for _, key := range []string{"llm_api_key_dpapi", "lan_access_key", "extension_pairing_token", "window_placement", "subtitle_python_path", "subtitle_model_dir"} {
		var n int
		if err := restored.QueryRow(`SELECT COUNT(*) FROM settings WHERE key = ?`, key).Scan(&n); err != nil || n != 0 {
			t.Errorf("restored settings still contains %q (n=%d err=%v)", key, n, err)
		}
	}
	var paused string
	if err := restored.QueryRow(`SELECT value FROM settings WHERE key = 'subtitle_paused'`).Scan(&paused); err != nil || paused != "1" {
		t.Errorf("subtitle_paused = %q err=%v", paused, err)
	}

	var coverSource, thumbPath string
	var customCover sql.NullInt64
	if err := restored.QueryRow(`SELECT cover_source, thumbnail_path, custom_cover_at FROM videos WHERE id = 2`).Scan(&coverSource, &thumbPath, &customCover); err != nil {
		t.Fatalf("read restored video 2: %v", err)
	}
	if coverSource != "auto_frame" || thumbPath != "" || customCover.Valid {
		t.Errorf("custom cover not reset: source=%q thumb=%q custom=%v", coverSource, thumbPath, customCover)
	}
	var scrapedThumb, scrapedSource string
	if err := restored.QueryRow(`SELECT thumbnail_path, cover_source FROM videos WHERE id = 1`).Scan(&scrapedThumb, &scrapedSource); err != nil {
		t.Fatalf("read restored video 1: %v", err)
	}
	if scrapedThumb != "covers/jav/1.jpg" || scrapedSource != "scraped" {
		t.Errorf("scraped cover changed: %q %q", scrapedThumb, scrapedSource)
	}

	var sidecars string
	if err := restored.QueryRow(`SELECT sidecar_files_json FROM video_subtitles WHERE video_id = 1`).Scan(&sidecars); err != nil || sidecars != "[]" {
		t.Errorf("sidecar_files_json = %q err=%v", sidecars, err)
	}
	var subStatus string
	if err := restored.QueryRow(`SELECT status FROM video_subtitles WHERE video_id = 2`).Scan(&subStatus); err != nil || subStatus != "queued" {
		t.Errorf("running subtitle status = %q err=%v", subStatus, err)
	}
	var taskState, taskOutcome, taskError string
	if err := restored.QueryRow(`SELECT state, outcome, error FROM tasks WHERE id = 1`).Scan(&taskState, &taskOutcome, &taskError); err != nil {
		t.Fatalf("read restored task: %v", err)
	}
	if taskState != "finished" || taskOutcome != "cancelled" || taskError == "" {
		t.Errorf("running task not neutralised: %q %q %q", taskState, taskOutcome, taskError)
	}
	var attemptState string
	if err := restored.QueryRow(`SELECT state FROM task_attempts WHERE task_id = 1`).Scan(&attemptState); err != nil || attemptState != "interrupted" {
		t.Errorf("running attempt = %q err=%v", attemptState, err)
	}
	_ = m
}

func TestApplyPendingRestoreNoMarkerIsNoop(t *testing.T) {
	dataDir := t.TempDir()
	res, err := ApplyPendingRestore(dataDir, quietLogger())
	if err != nil || res.Applied {
		t.Errorf("no-marker result = %+v err=%v", res, err)
	}
}

func TestRestoreCancelCleansStaging(t *testing.T) {
	fixtureDir, _ := buildRestoreFixture(t)
	svc, _, _ := newTestService(t)
	svc.runner = &fakeRunner{handler: restoreFixtureRunner(fixtureDir, nil)}
	configureTestTarget(t, svc)
	startVerifiedRestore(t, svc, "abcdef12")
	if _, err := os.Stat(filepath.Join(svc.restoreDir, "abcdef12")); err != nil {
		t.Fatalf("staging missing before cancel: %v", err)
	}
	state, err := svc.CancelRestore()
	if err != nil {
		t.Fatalf("CancelRestore: %v", err)
	}
	if state.Phase != PhaseIdle || state.Ready || state.Running {
		t.Errorf("state after cancel = %+v", state)
	}
	if _, err := os.Stat(filepath.Join(svc.restoreDir, "abcdef12")); err == nil {
		t.Error("restore staging not removed by cancel")
	}
	// Cancelling after a pending replace must not delete the pending data.
}

func TestVerifyRestoredFilesRejectsMissingAndMismatched(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, dir, "app.db", "db")
	writeTestFile(t, dir, "covers/jav/1.jpg", "data")
	m := &manifest{Format: FormatVersion, Files: []manifestFile{
		{Path: "app.db", Size: 2, SHA256: shaForTest(t, "db")},
		{Path: "covers/jav/1.jpg", Size: 4, SHA256: shaForTest(t, "data")},
	}}
	if err := verifyRestoredFiles(dir, m); err != nil {
		t.Fatalf("valid files rejected: %v", err)
	}
	m.Files[1].SHA256 = strings.Repeat("0", 64)
	if err := verifyRestoredFiles(dir, m); err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Errorf("mismused sha accepted: %v", err)
	}
	m.Files[1].Path = "../escape.jpg"
	if err := verifyRestoredFiles(dir, m); err == nil {
		t.Error("traversal path accepted")
	}
	m.Files[1].Path = "covers/jav/missing.jpg"
	if err := verifyRestoredFiles(dir, m); err == nil || !strings.Contains(err.Error(), "缺失") {
		t.Errorf("missing file error = %v", err)
	}
	if err := verifyRestoredFiles(dir, &manifest{Format: FormatVersion}); err == nil {
		t.Error("empty manifest accepted")
	}
}

func shaForTest(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, "f")
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatalf("write temp: %v", err)
	}
	sum, _, err := sha256File(p)
	if err != nil {
		t.Fatalf("hash temp: %v", err)
	}
	return sum
}
