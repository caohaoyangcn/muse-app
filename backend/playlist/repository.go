package playlist

import (
	"database/sql"
	"fmt"
)

// Repository isolates playlist persistence from business rules. It deliberately
// only touches playlists and playlist_videos; the video rows and their watch
// later timestamp belong to the video domain.
type Repository interface {
	List() ([]Playlist, error)
	Get(id int64) (*Playlist, error)
	Create(name string, at int64) (*Playlist, error)
	Rename(id int64, name string, at int64) (*Playlist, error)
	Delete(id int64) error
	// VideoIDs returns active video ids in membership order: newest added first.
	VideoIDs(id int64) ([]int64, error)
	AddVideos(id int64, videoIDs []int64, at int64) error
	RemoveVideos(id int64, videoIDs []int64) error
	// PlaylistIDsForVideo lists the custom playlists holding one video, oldest
	// playlist first so the picker order matches the rail.
	PlaylistIDsForVideo(videoID int64) ([]int64, error)
	// RemoveVideoFromAll drops every membership of a permanently deleted video.
	// It runs in the same cleanup path as the video row itself; it never touches
	// a playlist row or a source file.
	RemoveVideoFromAll(videoID int64) error
}

type sqliteRepository struct {
	db *sql.DB
}

// NewSQLiteRepository builds the SQLite-backed repository.
func NewSQLiteRepository(db *sql.DB) Repository {
	return &sqliteRepository{db: db}
}

const playlistColumns = `p.id, p.name, p.created_at, p.updated_at,
	(SELECT COUNT(*) FROM playlist_videos pv
	 JOIN videos v ON v.id = pv.video_id AND v.deleted_at IS NULL
	 WHERE pv.playlist_id = p.id)`

func scanPlaylist(scan func(dest ...any) error) (*Playlist, error) {
	var p Playlist
	if err := scan(&p.ID, &p.Name, &p.CreatedAt, &p.UpdatedAt, &p.Count); err != nil {
		return nil, err
	}
	return &p, nil
}

func (r *sqliteRepository) List() ([]Playlist, error) {
	rows, err := r.db.Query(
		`SELECT ` + playlistColumns + ` FROM playlists p ORDER BY p.created_at ASC, p.id ASC`,
	)
	if err != nil {
		return nil, fmt.Errorf("list playlists: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []Playlist{}
	for rows.Next() {
		p, err := scanPlaylist(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("scan playlist: %w", err)
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}

func (r *sqliteRepository) Get(id int64) (*Playlist, error) {
	row := r.db.QueryRow(`SELECT `+playlistColumns+` FROM playlists p WHERE p.id = ?`, id)
	p, err := scanPlaylist(row.Scan)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get playlist: %w", err)
	}
	return p, nil
}

func (r *sqliteRepository) Create(name string, at int64) (*Playlist, error) {
	res, err := r.db.Exec(
		`INSERT INTO playlists (name, created_at, updated_at) VALUES (?, ?, ?)`,
		name, at, at,
	)
	if err != nil {
		return nil, fmt.Errorf("insert playlist: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, fmt.Errorf("last insert id: %w", err)
	}
	return r.Get(id)
}

func (r *sqliteRepository) Rename(id int64, name string, at int64) (*Playlist, error) {
	res, err := r.db.Exec(`UPDATE playlists SET name = ?, updated_at = ? WHERE id = ?`, name, at, id)
	if err != nil {
		return nil, fmt.Errorf("rename playlist: %w", err)
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return nil, ErrNotFound
	}
	return r.Get(id)
}

func (r *sqliteRepository) Delete(id int64) error {
	tx, err := r.db.Begin()
	if err != nil {
		return fmt.Errorf("delete playlist: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM playlist_videos WHERE playlist_id = ?`, id); err != nil {
		_ = tx.Rollback()
		return fmt.Errorf("delete playlist memberships: %w", err)
	}
	res, err := tx.Exec(`DELETE FROM playlists WHERE id = ?`, id)
	if err != nil {
		_ = tx.Rollback()
		return fmt.Errorf("delete playlist row: %w", err)
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		_ = tx.Rollback()
		return ErrNotFound
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("delete playlist commit: %w", err)
	}
	return nil
}

func (r *sqliteRepository) VideoIDs(id int64) ([]int64, error) {
	rows, err := r.db.Query(
		`SELECT pv.video_id
		   FROM playlist_videos pv
		   JOIN videos v ON v.id = pv.video_id AND v.deleted_at IS NULL
		  WHERE pv.playlist_id = ?
		  ORDER BY pv.added_at DESC, pv.video_id DESC`,
		id,
	)
	if err != nil {
		return nil, fmt.Errorf("list playlist videos: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []int64{}
	for rows.Next() {
		var videoID int64
		if err := rows.Scan(&videoID); err != nil {
			return nil, fmt.Errorf("scan playlist video id: %w", err)
		}
		out = append(out, videoID)
	}
	return out, rows.Err()
}

func (r *sqliteRepository) AddVideos(id int64, videoIDs []int64, at int64) error {
	tx, err := r.db.Begin()
	if err != nil {
		return fmt.Errorf("add playlist videos: %w", err)
	}
	changed := false
	for _, videoID := range videoIDs {
		res, err := tx.Exec(
			`INSERT OR IGNORE INTO playlist_videos (playlist_id, video_id, added_at) VALUES (?, ?, ?)`,
			id, videoID, at,
		)
		if err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("add playlist video %d: %w", videoID, err)
		}
		if n, err := res.RowsAffected(); err == nil && n > 0 {
			changed = true
		}
	}
	if changed {
		if _, err := tx.Exec(`UPDATE playlists SET updated_at = ? WHERE id = ?`, at, id); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("touch playlist: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("add playlist videos commit: %w", err)
	}
	return nil
}

func (r *sqliteRepository) RemoveVideos(id int64, videoIDs []int64) error {
	tx, err := r.db.Begin()
	if err != nil {
		return fmt.Errorf("remove playlist videos: %w", err)
	}
	for _, videoID := range videoIDs {
		if _, err := tx.Exec(
			`DELETE FROM playlist_videos WHERE playlist_id = ? AND video_id = ?`,
			id, videoID,
		); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("remove playlist video %d: %w", videoID, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("remove playlist videos commit: %w", err)
	}
	return nil
}

func (r *sqliteRepository) PlaylistIDsForVideo(videoID int64) ([]int64, error) {
	rows, err := r.db.Query(
		`SELECT pv.playlist_id
		   FROM playlist_videos pv
		   JOIN playlists p ON p.id = pv.playlist_id
		  WHERE pv.video_id = ?
		  ORDER BY p.created_at ASC, p.id ASC`,
		videoID,
	)
	if err != nil {
		return nil, fmt.Errorf("playlists for video: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan playlist id: %w", err)
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

func (r *sqliteRepository) RemoveVideoFromAll(videoID int64) error {
	_, err := r.db.Exec(`DELETE FROM playlist_videos WHERE video_id = ?`, videoID)
	if err != nil {
		return fmt.Errorf("remove video from playlists: %w", err)
	}
	return nil
}
