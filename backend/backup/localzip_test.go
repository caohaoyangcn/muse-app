package backup

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"muse-app/backend/tasks"
)

func TestCreateBackupZipPacksCuratedFilesAndVerifies(t *testing.T) {
	staging, m := buildRestoreFixture(t)
	dest := filepath.Join(t.TempDir(), "out")
	name, size, err := createBackupZip(context.Background(), staging, dest, m.CreatedAt, m, nil)
	if err != nil {
		t.Fatalf("createBackupZip: %v", err)
	}
	if !isLocalZipName(name) || !strings.HasPrefix(name, "Muse-Backup-") || !strings.HasSuffix(name, ".zip") {
		t.Errorf("zip name = %q", name)
	}
	if size <= 0 {
		t.Errorf("zip size = %d", size)
	}
	info, err := os.Stat(filepath.Join(dest, name))
	if err != nil || info.Size() != size {
		t.Errorf("zip file stat = %v size=%d err=%v", info, size, err)
	}

	zr, err := zip.OpenReader(filepath.Join(dest, name))
	if err != nil {
		t.Fatalf("open zip: %v", err)
	}
	entries := map[string]bool{}
	for _, f := range zr.File {
		entries[f.Name] = true
	}
	_ = zr.Close()
	for _, want := range []string{
		"manifest.json", "app.db", "covers/jav/1.jpg", "avatars/a1.jpg",
		"subtitles/1/zh.ass", "subtitles/1/zh.srt", "subtitles/1/zh.vtt",
		"subtitles/1/meta.json", "highlights/h-1.jpg",
	} {
		if !entries[want] {
			t.Errorf("zip missing %s (entries=%v)", want, entries)
		}
	}
	for _, excluded := range []string{
		"covers/jav/999.jpg", "thumbnails/1.jpg", "previews/pv-1.mp4",
		"subtitles/1/asr/chunk-000.json", "subtitles/1/llm/polish-000.json",
		"subtitles/models/large-v3-turbo/model.bin",
	} {
		if entries[excluded] {
			t.Errorf("zip unexpectedly contains %s", excluded)
		}
	}

	extractDir := filepath.Join(t.TempDir(), "extract")
	progressCalled := false
	err = extractLocalZip(context.Background(), filepath.Join(dest, name), extractDir, func(percent float64, filesDone, filesTotal int, bytesDone, bytesTotal int64) {
		progressCalled = true
		if percent < 0 || percent > 1 {
			t.Errorf("progress percent = %v", percent)
		}
	})
	if err != nil {
		t.Fatalf("extractLocalZip: %v", err)
	}
	if !progressCalled {
		t.Error("extract progress callback not called")
	}
	verified, err := verifyRestoreStaging(extractDir)
	if err != nil {
		t.Fatalf("verifyRestoreStaging: %v", err)
	}
	if verified.Totals.Files != m.Totals.Files || verified.SchemaVersion != m.SchemaVersion {
		t.Errorf("verified manifest = %+v, want totals %+v", verified.Totals, m.Totals)
	}
}

func TestPruneLocalBackupsKeepsNewestMuseZipsOnly(t *testing.T) {
	dir := t.TempDir()
	base := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	var names []string
	for i := 0; i < 9; i++ {
		name := fmt.Sprintf("Muse-Backup-202612%02dT030000Z.zip", i+1)
		names = append(names, name)
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("zip"), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
		stamp := base.Add(time.Duration(i) * time.Hour)
		_ = os.Chtimes(p, stamp, stamp)
	}
	// Unrelated files must never be touched.
	for _, keep := range []string{"keep.zip", "notes.txt", "Muse-Backup-not-a-zip.txt"} {
		if err := os.WriteFile(filepath.Join(dir, keep), []byte("x"), 0o644); err != nil {
			t.Fatalf("write %s: %v", keep, err)
		}
	}
	if err := pruneLocalBackups(dir, 7); err != nil {
		t.Fatalf("pruneLocalBackups: %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read dir: %v", err)
	}
	present := map[string]bool{}
	for _, entry := range entries {
		present[entry.Name()] = true
	}
	for _, old := range names[:2] {
		if present[old] {
			t.Errorf("oldest zip %s was not pruned", old)
		}
	}
	for _, kept := range names[2:] {
		if !present[kept] {
			t.Errorf("newer zip %s was pruned", kept)
		}
	}
	for _, keep := range []string{"keep.zip", "notes.txt", "Muse-Backup-not-a-zip.txt"} {
		if !present[keep] {
			t.Errorf("unrelated file %s was removed", keep)
		}
	}
}

func TestLocalBackupTaskCreatesZipWithoutResticAndListsSnapshot(t *testing.T) {
	svc, db, dataDir := newTestService(t)
	seedLibrary(t, dataDir, db)
	fixed := time.Date(2026, 12, 30, 3, 0, 0, 0, time.UTC)
	svc.now = func() time.Time { return fixed }
	// Local mode must not need the restic binary at all.
	svc.lookupRestic = func() (string, error) { return "", errors.New("未找到 restic 组件") }
	svc.resticMu.Lock()
	svc.resticCacheOK = false
	svc.resticMu.Unlock()

	folder := filepath.Join(t.TempDir(), "MuseBackup")
	if _, err := svc.SaveTarget(TargetInput{Kind: TargetKindLocal, LocalPath: folder}); err != nil {
		t.Fatalf("SaveTarget local: %v", err)
	}
	var steps []string
	result := svc.RunTask(context.Background(), "schedule", func(done, total int, unit, step, message string) {
		steps = append(steps, step)
	})
	if result.Outcome != "succeeded" {
		t.Fatalf("RunTask = %+v", result)
	}
	entries, err := os.ReadDir(folder)
	if err != nil {
		t.Fatalf("read backup folder: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("backup folder entries = %d, want 1", len(entries))
	}
	zipName := entries[0].Name()
	if want := "Muse-Backup-20261230T030000Z.zip"; zipName != want {
		t.Errorf("zip name = %q, want %q", zipName, want)
	}
	zipInfo, err := entries[0].Info()
	if err != nil {
		t.Fatalf("zip info: %v", err)
	}
	runs, err := svc.listRuns(10)
	if err != nil || len(runs) != 1 {
		t.Fatalf("runs = %+v err=%v", runs, err)
	}
	run := runs[0]
	if run.Status != RunSucceeded || run.SnapshotID != zipName || run.Trigger != "schedule" ||
		run.AddedBytes != zipInfo.Size() || run.FileCount != 8 {
		t.Errorf("run = %+v (zip size %d)", run, zipInfo.Size())
	}
	if _, err := os.Stat(svc.stagingDir); !os.IsNotExist(err) {
		t.Errorf("staging not cleaned: %v", err)
	}
	state, _ := svc.State()
	if state.LastSuccessAt != fixed.UnixMilli() {
		t.Errorf("LastSuccessAt = %d", state.LastSuccessAt)
	}
	if state.Target == nil || state.Target.Kind != TargetKindLocal || state.Target.LocalPath != folder {
		t.Errorf("state target = %+v", state.Target)
	}
	hasZipStep := false
	for _, step := range steps {
		if step == "生成 ZIP" {
			hasZipStep = true
		}
	}
	if !hasZipStep {
		t.Errorf("progress steps = %v, missing 生成 ZIP", steps)
	}

	snaps, err := svc.ListSnapshots(context.Background())
	if err != nil {
		t.Fatalf("ListSnapshots: %v", err)
	}
	if len(snaps) != 1 {
		t.Fatalf("snaps = %+v", snaps)
	}
	snap := snaps[0]
	if snap.ID != zipName || snap.ShortID != "20261230T030000Z" || snap.Kind != "schedule" ||
		snap.Time != fixed.UnixMilli() || snap.Hostname != state.DeviceName || snap.SizeBytes != zipInfo.Size() {
		t.Errorf("snapshot = %+v", snap)
	}
}

func TestLocalBackupTaskPrunesToSevenAndSuffixesSameSecond(t *testing.T) {
	svc, db, dataDir := newTestService(t)
	seedLibrary(t, dataDir, db)
	folder := filepath.Join(t.TempDir(), "backup")
	if _, err := svc.SaveTarget(TargetInput{Kind: TargetKindLocal, LocalPath: folder}); err != nil {
		t.Fatalf("SaveTarget local: %v", err)
	}
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	svc.now = func() time.Time { return now }
	for i := 0; i < 9; i++ {
		if res := svc.RunTask(context.Background(), "manual", nil); res.Outcome != "succeeded" {
			t.Fatalf("run %d failed: %+v", i, res)
		}
		now = now.Add(time.Hour)
	}
	entries, err := os.ReadDir(folder)
	if err != nil {
		t.Fatalf("read folder: %v", err)
	}
	if len(entries) != DefaultRetention {
		t.Errorf("zip count = %d, want %d", len(entries), DefaultRetention)
	}
	// Oldest two snapshots (00:00 and 01:00) are pruned.
	for _, gone := range []string{"Muse-Backup-20261201T000000Z.zip", "Muse-Backup-20261201T010000Z.zip"} {
		if _, err := os.Stat(filepath.Join(folder, gone)); !os.IsNotExist(err) {
			t.Errorf("old zip %s still present", gone)
		}
	}
	// Two runs in the same second get a suffix instead of overwriting.
	svc.now = func() time.Time { return time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC) }
	if res := svc.RunTask(context.Background(), "manual", nil); res.Outcome != "succeeded" {
		t.Fatalf("same-second first run: %+v", res)
	}
	if res := svc.RunTask(context.Background(), "manual", nil); res.Outcome != "succeeded" {
		t.Fatalf("same-second second run: %+v", res)
	}
	for _, want := range []string{"Muse-Backup-20270102T030405Z.zip", "Muse-Backup-20270102T030405Z-2.zip"} {
		if _, err := os.Stat(filepath.Join(folder, want)); err != nil {
			t.Errorf("expected %s: %v", want, err)
		}
	}
}

func TestLocalBackupTaskReportsOfflineFolder(t *testing.T) {
	svc, db, dataDir := newTestService(t)
	seedLibrary(t, dataDir, db)
	folder := filepath.Join(t.TempDir(), "offline-folder")
	if _, err := svc.SaveTarget(TargetInput{Kind: TargetKindLocal, LocalPath: folder}); err != nil {
		t.Fatalf("SaveTarget local: %v", err)
	}
	// Simulate an unmounted/unusable folder: replace it with a file so creating
	// the directory fails.
	if err := os.RemoveAll(folder); err != nil {
		t.Fatalf("remove folder: %v", err)
	}
	if err := os.WriteFile(folder, []byte("not a directory"), 0o644); err != nil {
		t.Fatalf("write blocker: %v", err)
	}
	result := svc.RunTask(context.Background(), "manual", nil)
	if result.Outcome != "failed" || result.ErrorCode != "offline" || !result.Retryable {
		t.Fatalf("result = %+v", result)
	}
	if !strings.Contains(result.Error, "无法访问备份文件夹") {
		t.Errorf("error = %q", result.Error)
	}
	runs, _ := svc.listRuns(10)
	if len(runs) != 1 || runs[0].Status != RunFailed || runs[0].ErrorCode != "offline" {
		t.Errorf("runs = %+v", runs)
	}
	if _, err := os.Stat(svc.stagingDir); !os.IsNotExist(err) {
		t.Errorf("staging not cleaned after failure: %v", err)
	}
}

func TestTestTargetLocalFolder(t *testing.T) {
	svc, _, _ := newTestService(t)
	svc.lookupRestic = func() (string, error) { return "", errors.New("未找到 restic 组件") }
	svc.resticMu.Lock()
	svc.resticCacheOK = false
	svc.resticMu.Unlock()

	folder := filepath.Join(t.TempDir(), "new-folder")
	result, err := svc.TestTarget(context.Background(), TargetInput{Kind: TargetKindLocal, LocalPath: folder})
	if err != nil || !result.OK || result.Error != "" {
		t.Fatalf("TestTarget local = %+v err=%v", result, err)
	}
	if info, err := os.Stat(folder); err != nil || !info.IsDir() {
		t.Errorf("backup folder was not created: %v", err)
	}
	if entries, _ := os.ReadDir(folder); len(entries) != 0 {
		t.Errorf("probe file left behind: %v", entries)
	}

	// A matching saved target persists the test timestamp.
	if _, err := svc.SaveTarget(TargetInput{Kind: TargetKindLocal, LocalPath: folder}); err != nil {
		t.Fatalf("SaveTarget: %v", err)
	}
	if _, err := svc.TestTarget(context.Background(), TargetInput{Kind: TargetKindLocal, LocalPath: folder}); err != nil {
		t.Fatalf("TestTarget saved: %v", err)
	}
	state, _ := svc.State()
	if state.LastTestAt == 0 || state.LastTestError != "" {
		t.Errorf("last test not recorded: %+v", state)
	}

	// A file path is rejected as a folder.
	filePath := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(filePath, []byte("x"), 0o644); err != nil {
		t.Fatalf("write file: %v", err)
	}
	bad, err := svc.TestTarget(context.Background(), TargetInput{Kind: TargetKindLocal, LocalPath: filePath})
	if err != nil || bad.OK || !strings.Contains(bad.Error, "不是文件夹") {
		t.Errorf("TestTarget file path = %+v err=%v", bad, err)
	}
}

func TestLocalRestoreFromZipWithoutRestic(t *testing.T) {
	fixtureStaging, m := buildRestoreFixture(t)
	folder := filepath.Join(t.TempDir(), "backups")
	zipName, zipSize, err := createBackupZip(context.Background(), fixtureStaging, folder, m.CreatedAt, m, nil)
	if err != nil {
		t.Fatalf("createBackupZip: %v", err)
	}
	svc, _, _ := newTestService(t)
	svc.lookupRestic = func() (string, error) { return "", errors.New("未找到 restic 组件") }
	svc.resticMu.Lock()
	svc.resticCacheOK = false
	svc.resticMu.Unlock()
	if _, err := svc.SaveTarget(TargetInput{Kind: TargetKindLocal, LocalPath: folder}); err != nil {
		t.Fatalf("SaveTarget local: %v", err)
	}

	snaps, err := svc.ListSnapshots(context.Background())
	if err != nil || len(snaps) != 1 {
		t.Fatalf("ListSnapshots = %+v err=%v", snaps, err)
	}
	if snaps[0].ID != zipName || snaps[0].SizeBytes != zipSize || snaps[0].Time != m.CreatedAt {
		t.Errorf("snapshot = %+v", snaps[0])
	}

	state := startVerifiedRestore(t, svc, zipName)
	if state.FilesTotal != len(m.Files) {
		t.Errorf("ready filesTotal = %d, want %d", state.FilesTotal, len(m.Files))
	}
	dest := filepath.Join(t.TempDir(), "MuseRestore")
	out, err := svc.ApplyRestore(RestoreRequest{Mode: "export", Destination: dest})
	if err != nil {
		t.Fatalf("ApplyRestore export: %v", err)
	}
	if out.Mode != "export" || out.ResultDir != dest {
		t.Errorf("apply result = %+v", out)
	}
	for _, rel := range []string{"app.db", "covers/jav/1.jpg", "subtitles/1/zh.srt", "highlights/h-1.jpg"} {
		if _, err := os.Stat(filepath.Join(dest, filepath.FromSlash(rel))); err != nil {
			t.Errorf("exported %s missing: %v", rel, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dest, "manifest.json")); err == nil {
		t.Error("manifest.json should not be exported")
	}
}

func TestLocalRestoreRejectsZipSlipAndCorruptArchives(t *testing.T) {
	folder := t.TempDir()
	svc, _, _ := newTestService(t)
	if _, err := svc.SaveTarget(TargetInput{Kind: TargetKindLocal, LocalPath: folder}); err != nil {
		t.Fatalf("SaveTarget local: %v", err)
	}

	// Zip-slip archive: an entry trying to escape the staging folder.
	slipName := "Muse-Backup-zipslip.zip"
	slipPath := filepath.Join(folder, slipName)
	f, err := os.Create(slipPath)
	if err != nil {
		t.Fatalf("create slip zip: %v", err)
	}
	zw := zip.NewWriter(f)
	w, err := zw.Create("../evil.txt")
	if err != nil {
		t.Fatalf("create entry: %v", err)
	}
	_, _ = w.Write([]byte("evil"))
	_ = zw.Close()
	_ = f.Close()

	if _, err := svc.StartRestore(slipName); err != nil {
		t.Fatalf("StartRestore zipslip: %v", err)
	}
	state := waitForRestore(t, svc)
	if state.Phase != PhaseError || !strings.Contains(state.Error, "无效路径") {
		t.Errorf("zipslip state = %+v", state)
	}
	if _, err := os.Stat(filepath.Join(svc.restoreDir, "evil.txt")); err == nil {
		t.Error("zip-slip entry escaped staging directory")
	}

	// Corrupt archive: fails with a readable open error.
	badName := "Muse-Backup-corrupt.zip"
	if err := os.WriteFile(filepath.Join(folder, badName), []byte("not a zip"), 0o644); err != nil {
		t.Fatalf("write corrupt zip: %v", err)
	}
	if _, err := svc.StartRestore(badName); err != nil {
		t.Fatalf("StartRestore corrupt: %v", err)
	}
	state = waitForRestore(t, svc)
	if state.Phase != PhaseError || !strings.Contains(state.Error, "无法打开 ZIP 备份") {
		t.Errorf("corrupt state = %+v", state)
	}

	// Invalid snapshot names (path traversal / unrelated files) are refused.
	for _, bad := range []string{"../other.zip", "notes.txt", "Muse-Backup-/bad.zip"} {
		if _, err := svc.StartRestore(bad); err == nil {
			t.Errorf("StartRestore(%q) should be rejected", bad)
		}
	}
}

func TestLocalScheduleEnqueuesWithoutRestic(t *testing.T) {
	svc, _, _ := newTestService(t)
	now := time.Date(2026, 12, 30, 3, 0, 0, 0, time.UTC)
	svc.now = func() time.Time { return now }
	svc.lookupRestic = func() (string, error) { return "", errors.New("未找到 restic 组件") }
	svc.resticMu.Lock()
	svc.resticCacheOK = false
	svc.resticMu.Unlock()
	folder := t.TempDir()
	if _, err := svc.SaveTarget(TargetInput{Kind: TargetKindLocal, LocalPath: folder}); err != nil {
		t.Fatalf("SaveTarget local: %v", err)
	}
	if _, err := svc.SaveSchedule(true, 24); err != nil {
		t.Fatalf("SaveSchedule: %v", err)
	}
	manager := newTestTaskManager(t)
	svc.SetTaskManager(manager)
	svc.now = func() time.Time { return now.Add(25 * time.Hour) }
	svc.checkSchedule()
	items, err := manager.List(tasks.Query{})
	if err != nil {
		t.Fatalf("list tasks: %v", err)
	}
	if len(items) != 1 || items[0].Type != tasks.TypeBackup || items[0].Trigger != tasks.TriggerSchedule {
		t.Errorf("tasks = %+v", items)
	}
}

func TestFirstRunWithoutKindDefaultsToR2(t *testing.T) {
	svc, _, _ := newTestService(t)
	cfg, err := svc.loadConfig()
	if err != nil {
		t.Fatalf("loadConfig: %v", err)
	}
	if cfg.Kind != TargetKindR2 {
		t.Errorf("default kind = %q, want %q", cfg.Kind, TargetKindR2)
	}
}
