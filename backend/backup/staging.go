package backup

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"runtime/debug"
	"sort"
	"strconv"
	"strings"

	"muse-app/backend/database"
)

// manifestFile is one entry inside manifest.json (paths relative to the data
// directory, forward slashes, no leading slash).
type manifestFile struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
	Kind   string `json:"kind"`
}

type manifestTotals struct {
	Files int   `json:"files"`
	Bytes int64 `json:"bytes"`
}

// manifest is written inside the staging directory and therefore stored in the
// restic snapshot. Restore verifies every listed file against it.
type manifest struct {
	Format        string         `json:"format"`
	AppVersion    string         `json:"appVersion"`
	SchemaVersion int            `json:"schemaVersion"`
	DeviceID      string         `json:"deviceId"`
	DeviceName    string         `json:"deviceName"`
	CreatedAt     int64          `json:"createdAt"`
	Kind          string         `json:"kind"`
	Files         []manifestFile `json:"files"`
	Totals        manifestTotals `json:"totals"`
}

type scopeFile struct {
	Rel    string
	Kind   string
	Size   int64
	Exists bool
}

// backupKinds maps the internal file kinds to the scope categories the
// settings page shows.
const (
	kindDatabase  = "db"
	kindSubtitle  = "subtitles"
	kindCover     = "covers"
	kindAvatar    = "avatars"
	kindHighlight = "highlights"
)

// cleanRelUnder normalises a data-dir-relative path and verifies it stays
// under the expected folder prefix. It rejects traversal and absolute paths
// so a corrupted DB value can never make the backup read outside dataDir.
func cleanRelUnder(raw, prefix string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", false
	}
	raw = strings.ReplaceAll(raw, "\\", "/")
	raw = strings.TrimPrefix(raw, "./")
	if strings.HasPrefix(raw, "/") || strings.Contains(raw, ":") {
		return "", false
	}
	clean := path.Clean(raw)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", false
	}
	if !strings.HasPrefix(clean, prefix+"/") {
		return "", false
	}
	return clean, true
}

// referencedFiles queries the snapshot database for the generated files Muse
// owns and that belong to the backup scope. Only entries that exist on disk
// are returned, deduplicated and sorted.
func referencedFiles(q interface {
	Query(string, ...any) (*sql.Rows, error)
}, dataDir string) ([]scopeFile, error) {
	seen := make(map[string]string) // rel -> kind
	add := func(raw, prefix, kind string) {
		rel, ok := cleanRelUnder(raw, prefix)
		if !ok {
			return
		}
		if _, exists := seen[rel]; exists {
			return
		}
		src := filepath.Join(dataDir, filepath.FromSlash(rel))
		info, err := os.Stat(src)
		if err != nil || info.IsDir() {
			return
		}
		seen[rel] = kind
	}

	// Subtitles: outputs plus meta.json for every video with a subtitle
	// record (ready, partial, or a recorded zh_file).
	rows, err := q.Query(`SELECT video_id, zh_file FROM video_subtitles WHERE zh_file <> '' OR status IN ('ready','partial')`)
	if err != nil {
		return nil, fmt.Errorf("query subtitle files: %w", err)
	}
	for rows.Next() {
		var videoID int64
		var zhFile string
		if err := rows.Scan(&videoID, &zhFile); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("scan subtitle files: %w", err)
		}
		dir := "subtitles/" + strconv.FormatInt(videoID, 10)
		for _, name := range []string{"zh.ass", "zh.srt", "zh.vtt", "meta.json"} {
			add(dir+"/"+name, "subtitles", kindSubtitle)
		}
		if zhFile != "" {
			add(zhFile, dir, kindSubtitle)
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, err
	}
	_ = rows.Close()

	// Scraped covers referenced by any favorite row (including trashed rows:
	// their images survive until the row is purged). thumbnail_path copies the
	// scraped cover for cover_source='scraped', so both columns are checked.
	rows, err = q.Query(`SELECT COALESCE(scraped_cover_path, ''), COALESCE(thumbnail_path, '') FROM videos`)
	if err != nil {
		return nil, fmt.Errorf("query cover files: %w", err)
	}
	for rows.Next() {
		var scraped, thumb string
		if err := rows.Scan(&scraped, &thumb); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("scan cover files: %w", err)
		}
		add(scraped, "covers/jav", kindCover)
		add(thumb, "covers/jav", kindCover)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, err
	}
	_ = rows.Close()

	// Actor avatars.
	rows, err = q.Query(`SELECT avatar_path FROM actor_profiles WHERE avatar_path <> ''`)
	if err != nil {
		return nil, fmt.Errorf("query avatar files: %w", err)
	}
	for rows.Next() {
		var avatar string
		if err := rows.Scan(&avatar); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("scan avatar files: %w", err)
		}
		add(avatar, "avatars", kindAvatar)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, err
	}
	_ = rows.Close()

	// Ready highlights only; queued/running rows have no durable media yet.
	rows, err = q.Query(`SELECT media_path FROM video_highlights WHERE status = 'ready' AND media_path <> ''`)
	if err != nil {
		return nil, fmt.Errorf("query highlight files: %w", err)
	}
	for rows.Next() {
		var media string
		if err := rows.Scan(&media); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("scan highlight files: %w", err)
		}
		add(media, "highlights", kindHighlight)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, err
	}
	_ = rows.Close()

	out := make([]scopeFile, 0, len(seen))
	for rel, kind := range seen {
		src := filepath.Join(dataDir, filepath.FromSlash(rel))
		info, err := os.Stat(src)
		if err != nil || info.IsDir() {
			continue
		}
		out = append(out, scopeFile{Rel: rel, Kind: kind, Size: info.Size(), Exists: true})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Rel < out[j].Rel })
	return out, nil
}

// makeDatabaseSnapshot writes a consistent, sanitized copy of the live
// database to dst and returns its schema version. VACUUM INTO is safe while
// the app holds a WAL connection; the copy is then scrubbed of application
// credentials because backup repositories in password-less mode are not
// confidential.
func makeDatabaseSnapshot(db *sql.DB, dst string) (int, error) {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return 0, fmt.Errorf("create snapshot dir: %w", err)
	}
	_ = os.Remove(dst)
	escaped := strings.ReplaceAll(dst, "'", "''")
	if _, err := db.Exec(`VACUUM INTO '` + escaped + `'`); err != nil {
		return 0, fmt.Errorf("数据库快照失败：%w", err)
	}
	snap, err := sql.Open(database.DriverName, dst)
	if err != nil {
		return 0, fmt.Errorf("open database snapshot: %w", err)
	}
	defer func() { _ = snap.Close() }()
	snap.SetMaxOpenConns(1)
	if _, err := snap.Exec(`PRAGMA busy_timeout=5000`); err != nil {
		return 0, fmt.Errorf("configure database snapshot: %w", err)
	}
	tx, err := snap.Begin()
	if err != nil {
		return 0, fmt.Errorf("begin snapshot sanitize: %w", err)
	}
	if _, err := tx.Exec(
		`DELETE FROM settings WHERE key IN (?,?,?,?,?,?,?)`,
		"llm_api_key_dpapi",
		"lan_access_key",
		"extension_pairing_token",
		"extension_presence",
		"scrape_proxy",
		"javbus_cookie_dpapi",
		"fc2cmadb_cookie_dpapi",
	); err != nil {
		_ = tx.Rollback()
		return 0, fmt.Errorf("sanitize settings snapshot: %w", err)
	}
	if _, err := tx.Exec(`UPDATE cloud_connections SET password_enc = '' WHERE password_enc <> ''`); err != nil {
		_ = tx.Rollback()
		return 0, fmt.Errorf("sanitize cloud credentials snapshot: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit snapshot sanitize: %w", err)
	}
	var integrity string
	if err := snap.QueryRow(`PRAGMA integrity_check`).Scan(&integrity); err != nil {
		return 0, fmt.Errorf("数据库快照完整性检查失败：%w", err)
	}
	if integrity != "ok" {
		return 0, fmt.Errorf("数据库快照完整性检查未通过：%s", integrity)
	}
	var version int
	if err := snap.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		return 0, fmt.Errorf("读取数据库快照版本失败：%w", err)
	}
	return version, nil
}

func sha256File(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

// stageAsset hard-links src into dst (cheap and preserves mtime so restic's
// change detection on Windows skips unchanged files), falling back to a copy
// that restores the modification time.
func stageAsset(src, dst string, info os.FileInfo) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	_ = os.Remove(dst)
	if err := os.Link(src, dst); err == nil {
		return nil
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
		_ = os.Remove(dst)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(dst)
		return err
	}
	_ = os.Chtimes(dst, info.ModTime(), info.ModTime())
	return nil
}

func appVersion() string {
	info, ok := debug.ReadBuildInfo()
	if ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return ""
}

// prepareStaging builds the fixed staging directory: a sanitized app.db
// snapshot, hard-linked (or copied) referenced assets and manifest.json.
func prepareStaging(ctx context.Context, dataDir string, db *sql.DB, stagingDir string, cfg config, kind string, now int64) (*manifest, error) {
	if err := os.RemoveAll(stagingDir); err != nil {
		return nil, fmt.Errorf("clean staging directory: %w", err)
	}
	if err := os.MkdirAll(stagingDir, 0o755); err != nil {
		return nil, fmt.Errorf("create staging directory: %w", err)
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}

	snapshotPath := filepath.Join(stagingDir, "app.db")
	schemaVersion, err := makeDatabaseSnapshot(db, snapshotPath)
	if err != nil {
		return nil, err
	}

	snap, err := sql.Open(database.DriverName, snapshotPath)
	if err != nil {
		return nil, fmt.Errorf("open database snapshot for scope: %w", err)
	}
	snap.SetMaxOpenConns(1)
	files, err := referencedFiles(snap, dataDir)
	_ = snap.Close()
	if err != nil {
		return nil, err
	}

	m := &manifest{
		Format:        FormatVersion,
		AppVersion:    appVersion(),
		SchemaVersion: schemaVersion,
		DeviceID:      cfg.DeviceID,
		DeviceName:    cfg.DeviceName,
		CreatedAt:     now,
		Kind:          kind,
		Files:         make([]manifestFile, 0, len(files)+1),
	}
	dbHash, dbSize, err := sha256File(snapshotPath)
	if err != nil {
		return nil, fmt.Errorf("hash database snapshot: %w", err)
	}
	m.Files = append(m.Files, manifestFile{Path: "app.db", Size: dbSize, SHA256: dbHash, Kind: kindDatabase})
	totals := manifestTotals{Files: 1, Bytes: dbSize}

	for _, file := range files {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		src := filepath.Join(dataDir, filepath.FromSlash(file.Rel))
		info, err := os.Stat(src)
		if err != nil || info.IsDir() {
			continue
		}
		dst := filepath.Join(stagingDir, filepath.FromSlash(file.Rel))
		if err := stageAsset(src, dst, info); err != nil {
			return nil, fmt.Errorf("stage %s: %w", file.Rel, err)
		}
		sum, size, err := sha256File(dst)
		if err != nil {
			return nil, fmt.Errorf("hash %s: %w", file.Rel, err)
		}
		m.Files = append(m.Files, manifestFile{Path: file.Rel, Size: size, SHA256: sum, Kind: file.Kind})
		totals.Files++
		totals.Bytes += size
	}
	sort.SliceStable(m.Files, func(i, j int) bool { return m.Files[i].Path < m.Files[j].Path })
	m.Totals = totals

	encoded, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode manifest: %w", err)
	}
	if err := os.WriteFile(filepath.Join(stagingDir, "manifest.json"), encoded, 0o644); err != nil {
		return nil, fmt.Errorf("write manifest: %w", err)
	}
	return m, nil
}

// readManifest loads and validates the format of a manifest.json.
func readManifest(dir string) (*manifest, error) {
	raw, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return nil, fmt.Errorf("读取快照清单失败：%w", err)
	}
	var m manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("解析快照清单失败：%w", err)
	}
	if m.Format != FormatVersion {
		return nil, fmt.Errorf("不支持的快照格式：%s", m.Format)
	}
	if len(m.Files) == 0 {
		return nil, errors.New("快照清单为空")
	}
	return &m, nil
}

// scopeSummary reports the current size of each backed-up category for the
// settings page. File sizes come from the same referenced-file rules as the
// snapshot, so the numbers match what the next backup would upload.
func scopeSummary(dataDir string, db *sql.DB) ([]ScopeCategory, error) {
	categories := []ScopeCategory{
		{Key: kindDatabase},
		{Key: kindSubtitle},
		{Key: kindCover},
		{Key: kindAvatar},
		{Key: kindHighlight},
	}
	index := make(map[string]int, len(categories))
	for i, c := range categories {
		index[c.Key] = i
	}
	if info, err := os.Stat(filepath.Join(dataDir, "app.db")); err == nil && !info.IsDir() {
		categories[index[kindDatabase]].Count = 1
		categories[index[kindDatabase]].Bytes = info.Size()
	}
	files, err := referencedFiles(db, dataDir)
	if err != nil {
		return nil, err
	}
	for _, file := range files {
		i, ok := index[file.Kind]
		if !ok {
			continue
		}
		categories[i].Count++
		categories[i].Bytes += file.Size
	}
	return categories, nil
}
