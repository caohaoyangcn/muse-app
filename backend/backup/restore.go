package backup

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"muse-app/backend/database"
)

const (
	pendingRestoreMarkerName = "restore-pending.json"
	pendingRestoreDirName    = "restore-pending"
)

var snapshotIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{4,64}$`)

// PendingRestoreResult reports what ApplyPendingRestore did at startup.
type PendingRestoreResult struct {
	Applied        bool
	SnapshotID     string
	PreRestoreDir  string
	PauseSubtitles bool
}

type pendingRestoreMarker struct {
	SnapshotID     string `json:"snapshotId"`
	PauseSubtitles bool   `json:"pauseSubtitles"`
	CreatedAt      int64  `json:"createdAt"`
}

// StartRestore downloads and verifies one snapshot into a staging directory.
// The wizard polls GetRestoreState (updated via backup:restore:updated events)
// and calls ApplyRestore once Ready is true.
func (s *Service) StartRestore(snapshotID string) (*RestoreState, error) {
	snapshotID = strings.TrimSpace(snapshotID)
	cfg, err := s.loadConfig()
	if err != nil {
		return nil, err
	}
	target, err := s.resolveTarget(cfg)
	if err != nil {
		return nil, err
	}
	isLocal := target.Kind == TargetKindLocal
	if isLocal {
		if !isLocalZipName(snapshotID) {
			return nil, errors.New("快照文件名无效")
		}
	} else if !snapshotIDPattern.MatchString(snapshotID) {
		return nil, errors.New("快照 ID 无效")
	}
	var info ResticInfo
	if !isLocal {
		info = s.resticInfo()
		if !info.Available {
			return nil, errors.New(info.Error)
		}
	}

	s.restoreMu.Lock()
	if s.restore.Running {
		s.restoreMu.Unlock()
		return nil, errors.New("已有恢复任务正在进行")
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	stagingDir := filepath.Join(s.restoreDir, snapshotID)
	s.restoreCancel = cancel
	s.restoreDone = done
	s.restoreStaging = stagingDir
	s.restore = RestoreState{
		Running:    true,
		SnapshotID: snapshotID,
		Phase:      PhaseDownloading,
	}
	state := s.restore
	s.restoreMu.Unlock()
	s.emitRestore()

	if isLocal {
		go s.runLocalRestore(ctx, done, target, snapshotID, stagingDir)
	} else {
		go s.runRestore(ctx, done, info, target, cfg, snapshotID, stagingDir)
	}
	return &state, nil
}

// GetRestoreState returns a copy of the current restore-wizard state.
func (s *Service) GetRestoreState() (*RestoreState, error) {
	s.restoreMu.Lock()
	defer s.restoreMu.Unlock()
	st := s.restore
	if st.Phase == "" {
		st.Phase = PhaseIdle
	}
	return &st, nil
}

// CancelRestore aborts a running restore (or discards a verified staging
// directory) and removes the restore-staging folder. A pending replacement
// ready for the next launch is stored separately and is not touched.
func (s *Service) CancelRestore() (*RestoreState, error) {
	s.restoreMu.Lock()
	cancel := s.restoreCancel
	done := s.restoreDone
	s.restoreCancel = nil
	s.restoreDone = nil
	s.restoreMu.Unlock()

	if cancel != nil {
		cancel()
	}
	if done != nil {
		<-done
	}
	_ = os.RemoveAll(s.restoreDir)

	s.restoreMu.Lock()
	s.restore = RestoreState{Phase: PhaseIdle}
	s.restoreStaging = ""
	out := s.restore
	s.restoreMu.Unlock()
	s.emitRestore()
	return &out, nil
}

func (s *Service) emitRestore() {
	if s.emit != nil {
		s.emit("backup:restore:updated")
	}
}

func (s *Service) updateRestore(fn func(*RestoreState)) {
	s.restoreMu.Lock()
	fn(&s.restore)
	s.restoreMu.Unlock()
}

func (s *Service) runRestore(ctx context.Context, done chan struct{}, info ResticInfo, target targetConfig, cfg config, snapshotID, stagingDir string) {
	defer close(done)
	fail := func(message string) {
		s.updateRestore(func(st *RestoreState) {
			st.Running = false
			st.Ready = false
			st.Phase = PhaseError
			st.Error = message
		})
		s.emitRestore()
	}
	if err := os.RemoveAll(stagingDir); err != nil {
		fail("清理恢复暂存目录失败：" + err.Error())
		return
	}
	if err := os.MkdirAll(stagingDir, 0o755); err != nil {
		fail("创建恢复暂存目录失败：" + err.Error())
		return
	}

	repo := repoURL(target.AccountID, target.Bucket, target.Prefix, cfg.DeviceID)
	env := s.resticEnv(target)
	args := append(s.resticBaseArgs(repo), "restore", snapshotID, "--target", stagingDir, "--json")
	stats := &backupStats{}
	lastEmit := time.Time{}
	lastPercent := 0.0
	onLine := func(line string) {
		if !stats.applyLine(line) {
			return
		}
		s.updateRestore(func(st *RestoreState) {
			st.Percent = stats.Percent
			st.FilesDone = stats.FilesDone
			st.FilesTotal = stats.TotalFiles
			st.BytesDone = stats.BytesDone
			st.BytesTotal = stats.TotalBytes
		})
		if time.Since(lastEmit) >= 300*time.Millisecond || stats.Percent-lastPercent >= 0.05 {
			lastEmit = time.Now()
			lastPercent = stats.Percent
			s.emitRestore()
		}
	}
	runRestoreCmd := func() cmdResult {
		stats = &backupStats{}
		return s.runRestic(ctx, info, args, env, "", onLine)
	}
	res := runRestoreCmd()
	if ctx.Err() != nil {
		s.updateRestore(func(st *RestoreState) {
			st.Running = false
			st.Phase = PhaseCancelled
		})
		s.emitRestore()
		return
	}
	if res.ExitCode != 0 && isLockOutput(res.Stderr, res.Stdout) {
		s.unlockRepo(ctx, info, target, cfg)
		res = runRestoreCmd()
	}
	if ctx.Err() != nil {
		s.updateRestore(func(st *RestoreState) {
			st.Running = false
			st.Phase = PhaseCancelled
		})
		s.emitRestore()
		return
	}
	if res.ExitCode != 0 {
		failure := classifyResticFailure(res.Stderr, res.Stdout, target.Bucket)
		fail(failure.Message)
		return
	}

	s.updateRestore(func(st *RestoreState) {
		st.Phase = PhaseVerifying
		st.Percent = 1
	})
	s.emitRestore()

	m, err := verifyRestoreStaging(stagingDir)
	if err != nil {
		fail(err.Error())
		return
	}
	s.updateRestore(func(st *RestoreState) {
		st.Running = false
		st.Ready = true
		st.Phase = PhaseReady
		st.Percent = 1
		st.FilesDone = len(m.Files)
		st.FilesTotal = len(m.Files)
		st.BytesDone = m.Totals.Bytes
		st.BytesTotal = m.Totals.Bytes
	})
	s.emitRestore()
}

// verifyRestoreStaging validates an extracted/restored staging directory:
// manifest format and schema gate, per-file SHA-256/size and app.db integrity.
func verifyRestoreStaging(stagingDir string) (*manifest, error) {
	m, err := readManifest(stagingDir)
	if err != nil {
		return nil, err
	}
	current := database.RequiredSchemaVersion()
	if m.SchemaVersion > current {
		return nil, fmt.Errorf("备份来自更新版本的 Muse（数据库版本 v%d，当前支持 v%d），请先升级应用后再恢复。", m.SchemaVersion, current)
	}
	if err := verifyRestoredFiles(stagingDir, m); err != nil {
		return nil, err
	}
	if err := checkRestoredDatabase(filepath.Join(stagingDir, "app.db"), m.SchemaVersion); err != nil {
		return nil, err
	}
	return m, nil
}

// runLocalRestore is the 本地文件夹（ZIP） branch of StartRestore: extract the
// chosen zip into staging (with zip-slip checks and progress events), then run
// the same manifest/SHA/database verification the restic path uses.
func (s *Service) runLocalRestore(ctx context.Context, done chan struct{}, target targetConfig, snapshotID, stagingDir string) {
	defer close(done)
	fail := func(message string) {
		s.updateRestore(func(st *RestoreState) {
			st.Running = false
			st.Ready = false
			st.Phase = PhaseError
			st.Error = message
		})
		s.emitRestore()
	}
	zipPath := filepath.Join(target.LocalPath, snapshotID)
	lastEmit := time.Time{}
	lastPercent := 0.0
	err := extractLocalZip(ctx, zipPath, stagingDir, func(percent float64, filesDone, filesTotal int, bytesDone, bytesTotal int64) {
		s.updateRestore(func(st *RestoreState) {
			st.Percent = percent
			st.FilesDone = filesDone
			st.FilesTotal = filesTotal
			st.BytesDone = bytesDone
			st.BytesTotal = bytesTotal
		})
		if time.Since(lastEmit) >= 300*time.Millisecond || percent-lastPercent >= 0.05 || percent >= 1 {
			lastEmit = time.Now()
			lastPercent = percent
			s.emitRestore()
		}
	})
	if ctx.Err() != nil {
		s.updateRestore(func(st *RestoreState) {
			st.Running = false
			st.Phase = PhaseCancelled
		})
		s.emitRestore()
		return
	}
	if err != nil {
		fail(err.Error())
		return
	}
	s.updateRestore(func(st *RestoreState) {
		st.Phase = PhaseVerifying
		st.Percent = 1
	})
	s.emitRestore()
	m, err := verifyRestoreStaging(stagingDir)
	if err != nil {
		fail(err.Error())
		return
	}
	s.updateRestore(func(st *RestoreState) {
		st.Running = false
		st.Ready = true
		st.Phase = PhaseReady
		st.Percent = 1
		st.FilesDone = len(m.Files)
		st.FilesTotal = len(m.Files)
		st.BytesDone = m.Totals.Bytes
		st.BytesTotal = m.Totals.Bytes
	})
	s.emitRestore()
}

// verifyRestoredFiles checks every manifest entry under dir: safe relative
// path, regular file, exact size and SHA-256.
func verifyRestoredFiles(dir string, m *manifest) error {
	if len(m.Files) == 0 {
		return errors.New("快照清单为空")
	}
	hasDB := false
	for _, want := range m.Files {
		rel := strings.ReplaceAll(strings.TrimSpace(want.Path), "\\", "/")
		if rel == "" || strings.HasPrefix(rel, "/") || strings.Contains(rel, ":") {
			return fmt.Errorf("快照清单包含无效路径：%s", want.Path)
		}
		clean := path.Clean(rel)
		if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || clean != rel {
			return fmt.Errorf("快照清单包含无效路径：%s", want.Path)
		}
		if rel == "app.db" {
			hasDB = true
		}
		target := filepath.Join(dir, filepath.FromSlash(rel))
		info, err := os.Stat(target)
		if err != nil {
			return fmt.Errorf("恢复后的文件缺失：%s", rel)
		}
		if info.IsDir() {
			return fmt.Errorf("恢复后的路径不是文件：%s", rel)
		}
		if info.Size() != want.Size {
			return fmt.Errorf("恢复后的文件大小不一致：%s", rel)
		}
		sum, _, err := sha256File(target)
		if err != nil {
			return fmt.Errorf("校验文件失败：%s：%w", rel, err)
		}
		if !strings.EqualFold(sum, want.SHA256) {
			return fmt.Errorf("恢复后的文件 SHA-256 与清单不一致：%s", rel)
		}
	}
	if !hasDB {
		return errors.New("快照清单缺少 app.db")
	}
	return nil
}

func checkRestoredDatabase(path string, manifestVersion int) error {
	snap, err := database.OpenReadOnly(path)
	if err != nil {
		return fmt.Errorf("无法打开恢复后的数据库：%w", err)
	}
	defer func() { _ = snap.Close() }()
	var integrity string
	if err := snap.QueryRow(`PRAGMA integrity_check`).Scan(&integrity); err != nil {
		return fmt.Errorf("恢复后的数据库完整性检查失败：%w", err)
	}
	if integrity != "ok" {
		return fmt.Errorf("恢复后的数据库完整性检查未通过：%s", integrity)
	}
	var version int
	if err := snap.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		return fmt.Errorf("读取恢复后的数据库版本失败：%w", err)
	}
	if manifestVersion > 0 && version != manifestVersion {
		return fmt.Errorf("恢复后的数据库版本（v%d）与快照清单（v%d）不一致", version, manifestVersion)
	}
	if version > database.RequiredSchemaVersion() {
		return fmt.Errorf("恢复后的数据库版本 v%d 高于当前应用支持的 v%d", version, database.RequiredSchemaVersion())
	}
	return nil
}

// ApplyRestore applies a verified restore either as an exported data
// directory or as a pending replacement for the next launch.
func (s *Service) ApplyRestore(req RestoreRequest) (*RestoreState, error) {
	s.restoreMu.Lock()
	st := s.restore
	stagingDir := s.restoreStaging
	s.restoreMu.Unlock()
	if st.Running || !st.Ready || st.SnapshotID == "" {
		return nil, errors.New("恢复尚未准备就绪")
	}
	if stagingDir == "" {
		stagingDir = filepath.Join(s.restoreDir, st.SnapshotID)
	}

	switch strings.TrimSpace(req.Mode) {
	case "export":
		destination := strings.TrimSpace(req.Destination)
		if destination == "" {
			return nil, errors.New("请选择导出文件夹")
		}
		abs, err := filepath.Abs(destination)
		if err != nil {
			return nil, fmt.Errorf("无效的导出文件夹：%w", err)
		}
		if err := ensureEmptyDirectory(abs); err != nil {
			return nil, err
		}
		if err := copyTree(stagingDir, abs, map[string]bool{"manifest.json": true}); err != nil {
			return nil, fmt.Errorf("导出恢复数据失败：%w", err)
		}
		_ = os.RemoveAll(stagingDir)
		s.restoreMu.Lock()
		s.restore = RestoreState{
			SnapshotID: st.SnapshotID,
			Phase:      PhaseDone,
			Mode:       "export",
			ResultDir:  abs,
			Percent:    1,
		}
		out := s.restore
		s.restoreStaging = ""
		s.restoreMu.Unlock()
		s.emitRestore()
		return &out, nil

	case "replace":
		pendingDir := filepath.Join(s.backupDir, pendingRestoreDirName)
		if err := os.MkdirAll(s.backupDir, 0o755); err != nil {
			return nil, fmt.Errorf("准备恢复目录失败：%w", err)
		}
		if err := os.RemoveAll(pendingDir); err != nil {
			return nil, fmt.Errorf("清理旧的待恢复目录失败：%w", err)
		}
		if err := os.Rename(stagingDir, pendingDir); err != nil {
			if copyErr := copyTree(stagingDir, pendingDir, nil); copyErr != nil {
				return nil, fmt.Errorf("准备待应用恢复数据失败：%w", copyErr)
			}
			_ = os.RemoveAll(stagingDir)
		}
		marker := pendingRestoreMarker{
			SnapshotID:     st.SnapshotID,
			PauseSubtitles: req.PauseSubtitles,
			CreatedAt:      s.nowMs(),
		}
		encoded, err := json.MarshalIndent(marker, "", "  ")
		if err != nil {
			return nil, fmt.Errorf("编码待恢复标记失败：%w", err)
		}
		if err := os.WriteFile(filepath.Join(s.backupDir, pendingRestoreMarkerName), encoded, 0o644); err != nil {
			return nil, fmt.Errorf("写入待恢复标记失败：%w", err)
		}
		s.restoreMu.Lock()
		s.restore = RestoreState{
			SnapshotID:      st.SnapshotID,
			Phase:           PhaseDone,
			Mode:            "replace",
			RestartRequired: true,
			Percent:         1,
		}
		out := s.restore
		s.restoreStaging = ""
		s.restoreMu.Unlock()
		s.emitRestore()
		return &out, nil
	default:
		return nil, errors.New("不支持的恢复方式")
	}
}

func ensureEmptyDirectory(dir string) error {
	info, err := os.Stat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return os.MkdirAll(dir, 0o755)
	}
	if err != nil {
		return fmt.Errorf("检查导出文件夹失败：%w", err)
	}
	if !info.IsDir() {
		return errors.New("导出路径不是文件夹，请选择一个空文件夹或新文件夹")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("读取导出文件夹失败：%w", err)
	}
	if len(entries) > 0 {
		return errors.New("目标文件夹不是空文件夹，请选择一个空文件夹或新文件夹")
	}
	return nil
}

// copyTree recursively copies src into dst. skipTop names entries at the root
// of src that are omitted (export excludes manifest.json). Existing files at
// dst are overwritten; directories are merged.
func copyTree(src, dst string, skipTop map[string]bool) error {
	return filepath.WalkDir(src, func(current string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(src, current)
		if err != nil {
			return err
		}
		if rel == "." {
			return os.MkdirAll(dst, 0o755)
		}
		slashRel := filepath.ToSlash(rel)
		if skipTop != nil && !strings.Contains(slashRel, "/") && skipTop[slashRel] {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		target := filepath.Join(dst, rel)
		if entry.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		return copyFileWithMeta(current, target)
	})
}

func copyFileWithMeta(src, dst string) error {
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode().Perm())
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	_ = os.Chtimes(dst, info.ModTime(), info.ModTime())
	return nil
}

// ---- startup pending restore -------------------------------------------

// ApplyPendingRestore consumes a pending replacement prepared by ApplyRestore.
// It must run before database.Open. Current data is moved (never deleted) to
// backup/pre-restore-<timestamp>/, the pending data is placed into the data
// directory and the restored database is normalised. Source videos are never
// touched.
func ApplyPendingRestore(dataDir string, log *slog.Logger) (PendingRestoreResult, error) {
	var result PendingRestoreResult
	markerPath := filepath.Join(dataDir, "backup", pendingRestoreMarkerName)
	raw, err := os.ReadFile(markerPath)
	if errors.Is(err, fs.ErrNotExist) {
		return result, nil
	}
	if err != nil {
		return result, fmt.Errorf("读取待恢复标记失败：%w", err)
	}
	var marker pendingRestoreMarker
	if err := json.Unmarshal(raw, &marker); err != nil {
		return result, fmt.Errorf("解析待恢复标记失败：%w", err)
	}
	pendingDir := filepath.Join(dataDir, "backup", pendingRestoreDirName)
	m, err := readManifest(pendingDir)
	if err != nil {
		return result, fmt.Errorf("待恢复数据不完整：%w", err)
	}
	if m.SchemaVersion > database.RequiredSchemaVersion() {
		return result, fmt.Errorf("待恢复的数据库版本 v%d 高于当前支持 v%d", m.SchemaVersion, database.RequiredSchemaVersion())
	}
	if err := verifyRestoredFiles(pendingDir, m); err != nil {
		return result, err
	}
	if err := checkRestoredDatabase(filepath.Join(pendingDir, "app.db"), m.SchemaVersion); err != nil {
		return result, err
	}

	preDir := nextPreRestoreDir(dataDir)
	if err := os.MkdirAll(preDir, 0o755); err != nil {
		return result, fmt.Errorf("创建恢复前备份目录失败：%w", err)
	}

	// Move the current database and generated directories aside.
	for _, name := range []string{"app.db", "app.db-wal", "app.db-shm"} {
		if err := moveIfExists(filepath.Join(dataDir, name), filepath.Join(preDir, name)); err != nil {
			return result, fmt.Errorf("移走当前数据库失败：%w", err)
		}
	}
	for _, name := range []string{"covers", "avatars", "highlights"} {
		if err := moveIfExists(filepath.Join(dataDir, name), filepath.Join(preDir, name)); err != nil {
			return result, fmt.Errorf("移走当前 %s 目录失败：%w", name, err)
		}
	}
	// Only move the per-video subtitle folders; models/, worker/ and work/
	// stay in place so the Whisper model does not have to be downloaded again.
	currentSubs := filepath.Join(dataDir, "subtitles")
	if entries, err := os.ReadDir(currentSubs); err == nil {
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			if _, err := strconv.ParseInt(entry.Name(), 10, 64); err != nil {
				continue
			}
			dst := filepath.Join(preDir, "subtitles", entry.Name())
			if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
				return result, err
			}
			if err := moveIfExists(filepath.Join(currentSubs, entry.Name()), dst); err != nil {
				return result, fmt.Errorf("移走当前字幕目录失败：%w", err)
			}
		}
	}

	// Place the restored entries into the data directory.
	entries, err := os.ReadDir(pendingDir)
	if err != nil {
		return result, fmt.Errorf("读取待恢复目录失败：%w", err)
	}
	for _, entry := range entries {
		name := entry.Name()
		if name == "manifest.json" {
			continue
		}
		src := filepath.Join(pendingDir, name)
		if name == "subtitles" && entry.IsDir() {
			if err := os.MkdirAll(currentSubs, 0o755); err != nil {
				return result, err
			}
			subEntries, err := os.ReadDir(src)
			if err != nil {
				return result, fmt.Errorf("读取待恢复字幕目录失败：%w", err)
			}
			for _, sub := range subEntries {
				if err := placeEntry(filepath.Join(src, sub.Name()), filepath.Join(currentSubs, sub.Name())); err != nil {
					return result, fmt.Errorf("放置恢复的字幕目录失败：%w", err)
				}
			}
			continue
		}
		if err := placeEntry(src, filepath.Join(dataDir, name)); err != nil {
			return result, fmt.Errorf("放置恢复文件失败：%w", err)
		}
	}

	if err := normalizeRestoredDatabase(dataDir, marker.PauseSubtitles, time.Now().UnixMilli()); err != nil {
		return result, err
	}
	_ = os.RemoveAll(pendingDir)
	_ = os.Remove(markerPath)

	if log != nil {
		log.Info("pending restore applied", "snapshot", marker.SnapshotID, "preRestoreDir", preDir, "pauseSubtitles", marker.PauseSubtitles)
	}
	result = PendingRestoreResult{
		Applied:        true,
		SnapshotID:     marker.SnapshotID,
		PreRestoreDir:  preDir,
		PauseSubtitles: marker.PauseSubtitles,
	}
	return result, nil
}

func nextPreRestoreDir(dataDir string) string {
	stamp := time.Now().Format("20060102-150405")
	base := filepath.Join(dataDir, "backup", "pre-restore-"+stamp)
	candidate := base
	for i := 1; ; i++ {
		if _, err := os.Stat(candidate); errors.Is(err, fs.ErrNotExist) {
			return candidate
		}
		candidate = base + "-" + strconv.Itoa(i)
	}
}

func moveIfExists(src, dst string) error {
	if _, err := os.Stat(src); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	return os.Rename(src, dst)
}

func placeEntry(src, dst string) error {
	if err := os.RemoveAll(dst); err != nil {
		return err
	}
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	return copyTree(src, dst, nil)
}

// normalizeRestoredDatabase applies the documented post-restore fix-ups to a
// freshly placed database: reset user-picked covers whose image was not in the
// backup, clear stale sidecar paths, drop machine-specific settings that no
// longer resolve, return in-flight tasks to a safe state and honour the
// "pause subtitle queue" choice.
func normalizeRestoredDatabase(dataDir string, pauseSubtitles bool, now int64) error {
	dbPath := filepath.Join(dataDir, "app.db")
	db, err := sql.Open(database.DriverName, dbPath)
	if err != nil {
		return fmt.Errorf("打开恢复后的数据库失败：%w", err)
	}
	defer func() { _ = db.Close() }()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`PRAGMA busy_timeout=5000`); err != nil {
		return fmt.Errorf("配置恢复后的数据库失败：%w", err)
	}

	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("开始恢复归一化事务失败：%w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.Exec(`UPDATE video_subtitles SET sidecar_files_json = '[]' WHERE sidecar_files_json <> '[]' AND sidecar_files_json <> ''`); err != nil {
		return fmt.Errorf("清理字幕 sidecar 路径失败：%w", err)
	}
	if _, err := tx.Exec(`DELETE FROM settings WHERE key = 'window_placement'`); err != nil {
		return fmt.Errorf("清理窗口位置设置失败：%w", err)
	}
	for _, key := range []string{"subtitle_python_path", "subtitle_model_dir"} {
		var value string
		err := tx.QueryRow(`SELECT value FROM settings WHERE key = ?`, key).Scan(&value)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return fmt.Errorf("读取设置 %s 失败：%w", key, err)
		}
		value = strings.Trim(strings.TrimSpace(value), `"`)
		if value == "" {
			continue
		}
		if _, statErr := os.Stat(value); statErr != nil {
			if _, err := tx.Exec(`DELETE FROM settings WHERE key = ?`, key); err != nil {
				return fmt.Errorf("清理失效设置 %s 失败：%w", key, err)
			}
		}
	}
	if _, err := tx.Exec(
		`UPDATE tasks SET state = 'finished', outcome = 'cancelled', error = '恢复后未继续', finished_at = ?
		 WHERE state IN ('running','cancelling')`, now,
	); err != nil {
		return fmt.Errorf("回退运行中的任务失败：%w", err)
	}
	if _, err := tx.Exec(
		`UPDATE task_attempts SET state = 'interrupted', finished_at = ? WHERE state IN ('running','waiting')`, now,
	); err != nil {
		return fmt.Errorf("回退运行中的任务尝试失败：%w", err)
	}
	if _, err := tx.Exec(
		`UPDATE video_subtitles SET status = 'queued', step = '已暂停', updated_at = ? WHERE status = 'running'`, now,
	); err != nil {
		return fmt.Errorf("回退运行中的字幕记录失败：%w", err)
	}
	if pauseSubtitles {
		if _, err := tx.Exec(
			`INSERT INTO settings (key, value) VALUES ('subtitle_paused', '1')
			 ON CONFLICT(key) DO UPDATE SET value = '1'`,
		); err != nil {
			return fmt.Errorf("写入字幕暂停设置失败：%w", err)
		}
	}

	// User-picked (or otherwise unbacked) thumbnails are missing after restore:
	// reset the marker so the background processor regenerates an automatic
	// cover instead of showing a broken image forever.
	type coverRow struct {
		id            int64
		thumbnailPath string
	}
	rows, err := tx.Query(`SELECT id, COALESCE(thumbnail_path, '') FROM videos WHERE COALESCE(thumbnail_path, '') <> ''`)
	if err != nil {
		return fmt.Errorf("读取封面记录失败：%w", err)
	}
	var missing []coverRow
	for rows.Next() {
		var row coverRow
		if err := rows.Scan(&row.id, &row.thumbnailPath); err != nil {
			_ = rows.Close()
			return fmt.Errorf("扫描封面记录失败：%w", err)
		}
		rel := strings.ReplaceAll(strings.TrimSpace(row.thumbnailPath), "\\", "/")
		rel = strings.TrimPrefix(rel, "/")
		clean := path.Clean(rel)
		if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || strings.Contains(clean, ":") {
			missing = append(missing, row)
			continue
		}
		if info, statErr := os.Stat(filepath.Join(dataDir, filepath.FromSlash(clean))); statErr != nil || info.IsDir() {
			missing = append(missing, row)
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	_ = rows.Close()
	for _, row := range missing {
		if _, err := tx.Exec(
			`UPDATE videos SET custom_cover_at = NULL, cover_source = 'auto_frame', thumbnail_path = '' WHERE id = ?`,
			row.id,
		); err != nil {
			return fmt.Errorf("重置缺失的手选封面失败：%w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("提交恢复归一化失败：%w", err)
	}
	return nil
}
