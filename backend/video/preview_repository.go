package video

import (
	"database/sql"
	"fmt"
)

// SQLite persistence for cached hover / long-press previews.
//
// The table holds one row per favorite. SaveVideoPreview is an upsert guarded
// by the video row still existing: a preview that finishes after its favorite
// was permanently deleted must not resurrect an orphan row. The returned bool
// is that guard's answer, and the worker removes the generated file when false.

const videoPreviewColumns = "video_id, media_path, source_size, source_mtime, bytes, status, error, updated_at"

func scanVideoPreview(scan func(dest ...any) error) (*VideoPreview, error) {
	var p VideoPreview
	if err := scan(&p.VideoID, &p.MediaPath, &p.SourceSize, &p.SourceMtime,
		&p.Bytes, &p.Status, &p.Error, &p.UpdatedAt); err != nil {
		return nil, err
	}
	return &p, nil
}

func (r *sqliteRepository) GetVideoPreview(videoID int64) (*VideoPreview, error) {
	p, err := scanVideoPreview(r.db.QueryRow(
		`SELECT `+videoPreviewColumns+` FROM video_previews WHERE video_id = ?`, videoID).Scan)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get video preview: %w", err)
	}
	return p, nil
}

// ListVideoPreviews returns every durable cache row, ordered by video id. The
// interactive queue and the running batch live only in memory, so this is the
// whole persisted state a read-only client can see.
func (r *sqliteRepository) ListVideoPreviews() ([]VideoPreview, error) {
	rows, err := r.db.Query(
		`SELECT ` + videoPreviewColumns + ` FROM video_previews ORDER BY video_id`)
	if err != nil {
		return nil, fmt.Errorf("list video previews: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []VideoPreview{}
	for rows.Next() {
		p, err := scanVideoPreview(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("scan video preview: %w", err)
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}

// SaveVideoPreview inserts or replaces a favorite's cache row, but only while
// the favorite itself still exists. False means the row is gone.
func (r *sqliteRepository) SaveVideoPreview(p *VideoPreview) (bool, error) {
	res, err := r.db.Exec(`
		INSERT OR REPLACE INTO video_previews
		    (video_id, media_path, source_size, source_mtime, bytes, status, error, updated_at)
		SELECT ?, ?, ?, ?, ?, ?, ?, ?
		WHERE EXISTS (SELECT 1 FROM videos WHERE id = ?)`,
		p.VideoID, p.MediaPath, p.SourceSize, p.SourceMtime, p.Bytes,
		p.Status, p.Error, p.UpdatedAt, p.VideoID)
	if err != nil {
		return false, fmt.Errorf("save video preview: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return n > 0, nil
}
