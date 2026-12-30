package backup

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

const (
	localZipPrefix = "Muse-Backup-"
	localZipSuffix = ".zip"
)

var localZipNamePattern = regexp.MustCompile(`^Muse-Backup-[A-Za-z0-9._-]+\.zip$`)

// isLocalZipName reports whether name is one of Muse's own backup archive
// names (no path separators, fixed prefix/suffix). It protects listing,
// restore and retention from touching unrelated files.
func isLocalZipName(name string) bool {
	return localZipNamePattern.MatchString(name)
}

func localSnapshotShortID(name string) string {
	trimmed := strings.TrimPrefix(name, localZipPrefix)
	trimmed = strings.TrimSuffix(trimmed, localZipSuffix)
	return trimmed
}

// localFolderMessage turns a filesystem error into the readable offline
// message shown by the settings page and restore wizard.
func localFolderMessage(folder string, err error) string {
	detail := ""
	if err != nil {
		detail = strings.TrimSpace(err.Error())
	}
	if detail == "" {
		return fmt.Sprintf("无法访问备份文件夹「%s」：请确认磁盘已接入且文件夹可写。", folder)
	}
	return fmt.Sprintf("无法访问备份文件夹「%s」：请确认磁盘已接入且文件夹可写（%s）。", folder, detail)
}

// testLocalFolder verifies the folder can be created/written to by writing and
// deleting a probe file.
func testLocalFolder(folder string) error {
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return err
	}
	info, err := os.Stat(folder)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return errors.New("路径不是文件夹")
	}
	probe, err := os.CreateTemp(folder, ".muse-write-test-*")
	if err != nil {
		return err
	}
	name := probe.Name()
	_, writeErr := probe.WriteString("muse")
	closeErr := probe.Close()
	removeErr := os.Remove(name)
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	if removeErr != nil {
		return removeErr
	}
	return nil
}

func zipMethodFor(name string) uint16 {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".jpg", ".jpeg", ".png", ".gif", ".webp", ".mp4":
		return zip.Store
	default:
		return zip.Deflate
	}
}

// createBackupZip packs the staging directory into a self-contained archive in
// destDir and returns its file name and size. The archive is written to a
// temp file and renamed into place, so a cancelled/failed run never leaves a
// partial zip with a backup name.
func createBackupZip(ctx context.Context, stagingDir, destDir string, createdAt int64, m *manifest, report ProgressFunc) (string, int64, error) {
	if report == nil {
		report = func(int, int, string, string, string) {}
	}
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return "", 0, err
	}
	stamp := time.UnixMilli(createdAt).UTC().Format("20060102T150405Z")
	base := localZipPrefix + stamp
	name := base + localZipSuffix
	for i := 2; ; i++ {
		if _, err := os.Stat(filepath.Join(destDir, name)); errors.Is(err, fs.ErrNotExist) {
			break
		}
		name = fmt.Sprintf("%s-%d%s", base, i, localZipSuffix)
	}

	tmp, err := os.CreateTemp(destDir, ".muse-backup-*.part")
	if err != nil {
		return "", 0, err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = tmp.Close()
			_ = os.Remove(tmpPath)
		}
	}()

	entries := make([]string, 0, len(m.Files)+1)
	err = filepath.WalkDir(stagingDir, func(current string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(stagingDir, current)
		if err != nil {
			return err
		}
		entries = append(entries, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		return "", 0, err
	}
	sort.Strings(entries)
	totalFiles := len(entries)
	totalBytes := m.Totals.Bytes
	if totalBytes <= 0 {
		totalBytes = 1
	}

	zw := zip.NewWriter(tmp)
	lastReport := time.Time{}
	processedBytes := int64(0)
	filesDone := 0
	for _, rel := range entries {
		if ctx.Err() != nil {
			return "", 0, ctx.Err()
		}
		src := filepath.Join(stagingDir, filepath.FromSlash(rel))
		info, err := os.Stat(src)
		if err != nil {
			_ = zw.Close()
			return "", 0, err
		}
		header, err := zip.FileInfoHeader(info)
		if err != nil {
			_ = zw.Close()
			return "", 0, err
		}
		header.Name = rel
		header.Method = zipMethodFor(rel)
		writer, err := zw.CreateHeader(header)
		if err != nil {
			_ = zw.Close()
			return "", 0, err
		}
		in, err := os.Open(src)
		if err != nil {
			_ = zw.Close()
			return "", 0, err
		}
		buf := make([]byte, 64*1024)
		for {
			if ctx.Err() != nil {
				_ = in.Close()
				_ = zw.Close()
				return "", 0, ctx.Err()
			}
			n, readErr := in.Read(buf)
			if n > 0 {
				if _, werr := writer.Write(buf[:n]); werr != nil {
					_ = in.Close()
					_ = zw.Close()
					return "", 0, werr
				}
				processedBytes += int64(n)
			}
			if readErr == io.EOF {
				break
			}
			if readErr != nil {
				_ = in.Close()
				_ = zw.Close()
				return "", 0, readErr
			}
		}
		_ = in.Close()
		filesDone++
		if lastReport.IsZero() || time.Since(lastReport) >= 300*time.Millisecond || filesDone == totalFiles {
			lastReport = time.Now()
			percent := float64(processedBytes) / float64(totalBytes)
			if percent > 1 {
				percent = 1
			}
			report(filesDone, totalFiles, "个文件", "生成 ZIP", fmt.Sprintf("%.0f%%", percent*100))
		}
	}
	if err := zw.Close(); err != nil {
		return "", 0, err
	}
	if err := tmp.Close(); err != nil {
		return "", 0, err
	}
	finalPath := filepath.Join(destDir, name)
	if err := os.Rename(tmpPath, finalPath); err != nil {
		return "", 0, err
	}
	cleanup = false
	info, err := os.Stat(finalPath)
	if err != nil {
		return "", 0, err
	}
	return name, info.Size(), nil
}

// pruneLocalBackups keeps the newest keep Muse zip archives and deletes older
// ones. Only files matching Muse's own naming pattern are considered.
func pruneLocalBackups(dir string, keep int) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	type item struct {
		name string
		mod  time.Time
	}
	items := make([]item, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !isLocalZipName(entry.Name()) {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		items = append(items, item{name: entry.Name(), mod: info.ModTime()})
	}
	if len(items) <= keep {
		return nil
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].mod.Equal(items[j].mod) {
			return items[i].name > items[j].name
		}
		return items[i].mod.After(items[j].mod)
	})
	var firstErr error
	for _, old := range items[keep:] {
		if err := os.Remove(filepath.Join(dir, old.name)); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// readZipManifest reads manifest.json from an archive without extracting it.
func readZipManifest(zipPath string) (*manifest, error) {
	reader, err := zip.OpenReader(zipPath)
	if err != nil {
		return nil, err
	}
	defer func() { _ = reader.Close() }()
	for _, file := range reader.File {
		if file.Name != "manifest.json" {
			continue
		}
		rc, err := file.Open()
		if err != nil {
			return nil, err
		}
		data, readErr := io.ReadAll(io.LimitReader(rc, 32<<20))
		_ = rc.Close()
		if readErr != nil {
			return nil, readErr
		}
		var m manifest
		if err := json.Unmarshal(data, &m); err != nil {
			return nil, err
		}
		if m.Format != FormatVersion {
			return nil, fmt.Errorf("不支持的快照格式：%s", m.Format)
		}
		return &m, nil
	}
	return nil, errors.New("ZIP 中缺少 manifest.json")
}

// listLocalSnapshots lists Muse zip archives in the local backup folder. A
// corrupt archive still appears (with fallback metadata) so the restore wizard
// can surface the readable verification error when the user picks it.
func listLocalSnapshots(target targetConfig, cfg config) ([]Snapshot, error) {
	entries, err := os.ReadDir(target.LocalPath)
	if err != nil {
		return nil, &codedError{
			Code:      "offline",
			Message:   localFolderMessage(target.LocalPath, err),
			Retryable: true,
		}
	}
	out := make([]Snapshot, 0)
	for _, entry := range entries {
		if entry.IsDir() || !isLocalZipName(entry.Name()) {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		name := entry.Name()
		snap := Snapshot{
			ID:        name,
			ShortID:   localSnapshotShortID(name),
			Time:      info.ModTime().UnixMilli(),
			Hostname:  cfg.DeviceName,
			Kind:      "manual",
			Tags:      []string{"local"},
			SizeBytes: info.Size(),
		}
		if m, err := readZipManifest(filepath.Join(target.LocalPath, name)); err == nil {
			if m.CreatedAt > 0 {
				snap.Time = m.CreatedAt
			}
			if strings.TrimSpace(m.DeviceName) != "" {
				snap.Hostname = m.DeviceName
			}
			if m.Kind == "schedule" || m.Kind == "manual" {
				snap.Kind = m.Kind
			}
		}
		out = append(out, snap)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Time == out[j].Time {
			return out[i].ID > out[j].ID
		}
		return out[i].Time > out[j].Time
	})
	return out, nil
}

// extractLocalZip safely extracts one local backup archive into stagingDir.
// Entry paths are validated to stay inside stagingDir (zip-slip protection);
// progress is reported as bytes/files processed.
func extractLocalZip(ctx context.Context, zipPath, stagingDir string, onProgress func(percent float64, filesDone, filesTotal int, bytesDone, bytesTotal int64)) error {
	if err := os.RemoveAll(stagingDir); err != nil {
		return err
	}
	if err := os.MkdirAll(stagingDir, 0o755); err != nil {
		return err
	}
	reader, err := zip.OpenReader(zipPath)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("备份文件不存在：%s", filepath.Base(zipPath))
		}
		return fmt.Errorf("无法打开 ZIP 备份：%w", err)
	}
	defer func() { _ = reader.Close() }()

	totalFiles := 0
	var totalBytes uint64
	for _, file := range reader.File {
		if file.FileInfo().IsDir() {
			continue
		}
		totalFiles++
		totalBytes += file.UncompressedSize64
	}
	if onProgress != nil {
		onProgress(0, 0, totalFiles, 0, int64(totalBytes))
	}
	filesDone := 0
	var bytesDone uint64
	buf := make([]byte, 64*1024)
	for _, file := range reader.File {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		raw := strings.ReplaceAll(file.Name, "\\", "/")
		if raw == "" {
			continue
		}
		if strings.HasPrefix(raw, "/") || strings.Contains(raw, ":") {
			return fmt.Errorf("ZIP 包含无效路径：%s", file.Name)
		}
		clean := path.Clean(raw)
		if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
			return fmt.Errorf("ZIP 包含无效路径：%s", file.Name)
		}
		dst := filepath.Join(stagingDir, filepath.FromSlash(clean))
		if file.FileInfo().IsDir() {
			if err := os.MkdirAll(dst, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		rc, err := file.Open()
		if err != nil {
			return fmt.Errorf("解压失败：%s：%w", clean, err)
		}
		out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			_ = rc.Close()
			return err
		}
		copyErr := func() error {
			for {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				n, readErr := rc.Read(buf)
				if n > 0 {
					if _, werr := out.Write(buf[:n]); werr != nil {
						return werr
					}
					bytesDone += uint64(n)
				}
				if readErr == io.EOF {
					return nil
				}
				if readErr != nil {
					return readErr
				}
			}
		}()
		closeOut := out.Close()
		_ = rc.Close()
		if copyErr != nil {
			if errors.Is(copyErr, context.Canceled) {
				return copyErr
			}
			return fmt.Errorf("解压失败：%s：%w", clean, copyErr)
		}
		if closeOut != nil {
			return closeOut
		}
		filesDone++
		if onProgress != nil {
			percent := 0.0
			if totalBytes > 0 {
				percent = float64(bytesDone) / float64(totalBytes)
			} else if totalFiles > 0 {
				percent = float64(filesDone) / float64(totalFiles)
			}
			if percent > 1 {
				percent = 1
			}
			onProgress(percent, filesDone, totalFiles, int64(bytesDone), int64(totalBytes))
		}
	}
	return nil
}
