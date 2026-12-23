package javdb

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

// SQLiteRepository owns the JavDB snapshot tables and the extension work queue.
type SQLiteRepository struct {
	db *sql.DB
}

func NewSQLiteRepository(db *sql.DB) *SQLiteRepository {
	return &SQLiteRepository{db: db}
}

// EnsureJob creates or re-targets the fetch job for a task. Re-targeting a new
// task starts a fresh fetch while leaving the previous successful snapshot in
// place, so cards never lose their last rating during a refresh.
func (r *SQLiteRepository) EnsureJob(videoID int64, code string, taskID, now int64) (Job, error) {
	if videoID <= 0 || taskID <= 0 {
		return Job{}, fmt.Errorf("invalid JavDB job target")
	}
	tx, err := r.db.Begin()
	if err != nil {
		return Job{}, fmt.Errorf("begin JavDB job: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	existing, err := jobByVideo(tx, videoID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return Job{}, err
	}
	if errors.Is(err, sql.ErrNoRows) {
		if _, err := tx.Exec(`INSERT INTO javdb_sync_jobs (
			video_id, task_id, code, status, active, result_json, requested_at, updated_at
		) VALUES (?, ?, ?, ?, 1, '', ?, ?)`,
			videoID, taskID, code, JobWaiting, now, now); err != nil {
			return Job{}, fmt.Errorf("insert JavDB job: %w", err)
		}
	} else if existing.TaskID != taskID {
		if _, err := tx.Exec(`UPDATE javdb_sync_jobs SET
			task_id=?, code=?, status=?, active=1, result_json='', error_code='', last_error='',
			candidates_checked=0, requested_at=?, updated_at=? WHERE video_id=?`,
			taskID, code, JobWaiting, now, now, videoID); err != nil {
			return Job{}, fmt.Errorf("retarget JavDB job: %w", err)
		}
	} else if existing.Status == JobFailed {
		if _, err := tx.Exec(`UPDATE javdb_sync_jobs SET
			code=?, status=?, active=1, result_json='', error_code='', last_error='',
			candidates_checked=0, requested_at=?, updated_at=? WHERE video_id=?`,
			code, JobWaiting, now, now, videoID); err != nil {
			return Job{}, fmt.Errorf("reset failed JavDB job: %w", err)
		}
	} else {
		if _, err := tx.Exec(`UPDATE javdb_sync_jobs SET code=?, updated_at=? WHERE video_id=?`,
			code, now, videoID); err != nil {
			return Job{}, fmt.Errorf("refresh JavDB job: %w", err)
		}
	}
	job, err := jobByVideo(tx, videoID)
	if err != nil {
		return Job{}, err
	}
	if err := tx.Commit(); err != nil {
		return Job{}, fmt.Errorf("commit JavDB job: %w", err)
	}
	return job, nil
}

// JobByTask finds the job attached to a unified task.
func (r *SQLiteRepository) JobByTask(taskID int64) (*Job, error) {
	return jobByTask(r.db, taskID)
}

// JobByVideo returns the current job, if any.
func (r *SQLiteRepository) JobByVideo(videoID int64) (*Job, error) {
	job, err := jobByVideo(r.db, videoID)
	if err != nil {
		return nil, err
	}
	return &job, nil
}

// SaveResult stores the extension's payload and wakes the owning task. The
// payload stays private to the repository; the task executor consumes it.
func (r *SQLiteRepository) SaveResult(videoID int64, submission Submission, now int64) (int64, error) {
	encoded, err := json.Marshal(submission)
	if err != nil {
		return 0, fmt.Errorf("encode JavDB submission: %w", err)
	}
	tx, err := r.db.Begin()
	if err != nil {
		return 0, fmt.Errorf("begin JavDB result: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	job, err := jobByVideo(tx, videoID)
	if err != nil {
		return 0, err
	}
	if !job.Active {
		return 0, fmt.Errorf("JavDB job is paused or cancelled")
	}
	if job.Status == JobSucceeded || job.Status == JobFailed || job.Status == "" {
		return 0, fmt.Errorf("JavDB job is no longer active")
	}
	if _, err := tx.Exec(`UPDATE javdb_sync_jobs SET
		status=?, active=1, result_json=?, candidates_checked=?, error_code='', last_error='', updated_at=?
		WHERE video_id=?`, JobResultReady, string(encoded), len(submission.Candidates), now, videoID); err != nil {
		return 0, fmt.Errorf("save JavDB result: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit JavDB result: %w", err)
	}
	return job.TaskID, nil
}

// PendingJobs returns active work the extension can fetch now. A job in
// login_required stays in this set so a later successful login can resume it
// without the user re-queueing every title.
func (r *SQLiteRepository) PendingJobs(limit int) ([]Job, error) {
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	rows, err := r.db.Query(`SELECT video_id, task_id, code, status, active, requested_at, updated_at
		FROM javdb_sync_jobs
		WHERE active=1 AND result_json='' AND status IN (?, ?)
		ORDER BY requested_at ASC, video_id ASC LIMIT ?`, JobWaiting, JobLoginRequired, limit)
	if err != nil {
		return nil, fmt.Errorf("list JavDB jobs: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := make([]Job, 0)
	for rows.Next() {
		var job Job
		if err := rows.Scan(&job.VideoID, &job.TaskID, &job.Code, &job.Status, &job.Active, &job.RequestedAt, &job.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan JavDB job: %w", err)
		}
		out = append(out, job)
	}
	return out, rows.Err()
}

// MarkByTask updates a job only when it still belongs to the given task. This
// prevents a late result from a cancelled attempt from overwriting a newer
// refresh.
func (r *SQLiteRepository) MarkByTask(taskID int64, status, errorCode, lastError string, active bool, clearResult bool, now int64) error {
	activeValue := 0
	if active {
		activeValue = 1
	}
	resultSQL := ""
	if clearResult {
		resultSQL = ", result_json=''"
	}
	_, err := r.db.Exec(`UPDATE javdb_sync_jobs SET
		status=?, active=?, error_code=?, last_error=?, updated_at=?`+resultSQL+`
		WHERE task_id=?`, status, activeValue, errorCode, lastError, now, taskID)
	if err != nil {
		return fmt.Errorf("update JavDB job by task: %w", err)
	}
	return nil
}

// SetTaskActive hides or restores a job when the unified task is paused,
// cancelled or resumed.
func (r *SQLiteRepository) SetTaskActive(taskID int64, active bool, now int64) error {
	value := 0
	if active {
		value = 1
	}
	_, err := r.db.Exec(`UPDATE javdb_sync_jobs SET active=?, updated_at=? WHERE task_id=?`, value, now, taskID)
	if err != nil {
		return fmt.Errorf("set JavDB job active: %w", err)
	}
	return nil
}

// Snapshot combines durable data with the current job. A queued refresh keeps
// the previous rating/comments visible, which is why both sources are read.
func (r *SQLiteRepository) Snapshot(videoID int64) (*Snapshot, error) {
	row := r.db.QueryRow(`SELECT
		j.video_id, j.code, COALESCE(s.rating, 0), COALESCE(s.rating_count, 0),
		COALESCE(s.rating_synced_at, 0), COALESCE(s.comments_status, ?),
		COALESCE(s.comments_synced_at, 0), COALESCE(s.candidates_checked, 0),
		COALESCE(s.llm_used, 0), COALESCE(s.llm_fallback, 0),
		j.status, j.error_code, j.last_error, j.requested_at,
		COALESCE(s.updated_at, j.updated_at)
		FROM javdb_sync_jobs j LEFT JOIN javdb_snapshots s ON s.video_id = j.video_id
		WHERE j.video_id = ?`, CommentsPending, videoID)
	var snapshot Snapshot
	var llmUsed, llmFallback int
	err := row.Scan(
		&snapshot.VideoID, &snapshot.Code, &snapshot.Rating, &snapshot.RatingCount,
		&snapshot.RatingSyncedAt, &snapshot.CommentsStatus, &snapshot.CommentsSyncedAt,
		&snapshot.CandidatesChecked, &llmUsed, &llmFallback,
		&snapshot.SyncStatus, &snapshot.ErrorCode, &snapshot.ErrorMessage,
		&snapshot.RequestedAt, &snapshot.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read JavDB snapshot: %w", err)
	}
	snapshot.LLMUsed = llmUsed != 0
	snapshot.LLMFallback = llmFallback != 0
	snapshot.Waiting = snapshot.SyncStatus == JobWaiting || snapshot.SyncStatus == JobLoginRequired || snapshot.SyncStatus == JobResultReady
	snapshot.Comments = []Comment{}
	rows, err := r.db.Query(`SELECT author, content, useful_count, posted_at
		FROM javdb_comments WHERE video_id=? ORDER BY position ASC`, videoID)
	if err != nil {
		return nil, fmt.Errorf("read JavDB comments: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var comment Comment
		if err := rows.Scan(&comment.Author, &comment.Content, &comment.UsefulCount, &comment.PostedAt); err != nil {
			return nil, fmt.Errorf("scan JavDB comment: %w", err)
		}
		snapshot.Comments = append(snapshot.Comments, comment)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return &snapshot, nil
}

// Ratings returns all non-zero rating projections for library cards.
func (r *SQLiteRepository) Ratings() (map[int64]Rating, error) {
	rows, err := r.db.Query(`SELECT video_id, rating, rating_count FROM javdb_snapshots WHERE rating > 0`)
	if err != nil {
		return nil, fmt.Errorf("list JavDB ratings: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := make(map[int64]Rating)
	for rows.Next() {
		var videoID int64
		var rating Rating
		if err := rows.Scan(&videoID, &rating.Value, &rating.Count); err != nil {
			return nil, fmt.Errorf("scan JavDB rating: %w", err)
		}
		out[videoID] = rating
	}
	return out, rows.Err()
}

// SaveSnapshot atomically replaces the visible rating/comments snapshot. When
// a refresh did not produce a rating, the previous rating is preserved.
func (r *SQLiteRepository) SaveSnapshot(
	videoID int64,
	code string,
	rating float64,
	ratingCount int,
	commentsStatus string,
	comments []Comment,
	candidatesChecked int,
	llmUsed bool,
	llmFallback bool,
	now int64,
) error {
	tx, err := r.db.Begin()
	if err != nil {
		return fmt.Errorf("begin JavDB snapshot: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var previousRating float64
	var previousCount int
	var previousSyncedAt int64
	err = tx.QueryRow(`SELECT rating, rating_count, rating_synced_at FROM javdb_snapshots WHERE video_id=?`, videoID).
		Scan(&previousRating, &previousCount, &previousSyncedAt)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("read previous JavDB snapshot: %w", err)
	}
	if rating > 0 {
		previousRating = rating
		previousCount = max(ratingCount, 0)
		previousSyncedAt = now
	}
	llmUsedValue, llmFallbackValue := 0, 0
	if llmUsed {
		llmUsedValue = 1
	}
	if llmFallback {
		llmFallbackValue = 1
	}
	_, err = tx.Exec(`INSERT INTO javdb_snapshots (
		video_id, code, rating, rating_count, rating_synced_at, comments_status,
		comments_synced_at, candidates_checked, llm_used, llm_fallback, updated_at
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT(video_id) DO UPDATE SET
		code=excluded.code, rating=excluded.rating, rating_count=excluded.rating_count,
		rating_synced_at=excluded.rating_synced_at, comments_status=excluded.comments_status,
		comments_synced_at=excluded.comments_synced_at, candidates_checked=excluded.candidates_checked,
		llm_used=excluded.llm_used, llm_fallback=excluded.llm_fallback, updated_at=excluded.updated_at`,
		videoID, code, previousRating, previousCount, previousSyncedAt, commentsStatus,
		now, candidatesChecked, llmUsedValue, llmFallbackValue, now)
	if err != nil {
		return fmt.Errorf("upsert JavDB snapshot: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM javdb_comments WHERE video_id=?`, videoID); err != nil {
		return fmt.Errorf("clear JavDB comments: %w", err)
	}
	for index, comment := range comments {
		if index >= 5 {
			break
		}
		if _, err := tx.Exec(`INSERT INTO javdb_comments (
			video_id, position, author, content, useful_count, posted_at
		) VALUES (?, ?, ?, ?, ?, ?)`,
			videoID, index, comment.Author, comment.Content, comment.UsefulCount, comment.PostedAt); err != nil {
			return fmt.Errorf("insert JavDB comment: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit JavDB snapshot: %w", err)
	}
	return nil
}

// VideoTitle returns a human label for the LLM prompt.
func (r *SQLiteRepository) VideoTitle(videoID int64) string {
	var title string
	err := r.db.QueryRow(`SELECT COALESCE(
		NULLIF(v.title, ''),
		NULLIF(j.title_zh, ''),
		NULLIF(j.title, ''),
		v.file_name
	) FROM videos v LEFT JOIN video_jav j ON j.video_id=v.id WHERE v.id=?`, videoID).Scan(&title)
	if err != nil {
		return ""
	}
	return title
}

type rowQuerier interface {
	QueryRow(string, ...any) *sql.Row
}

func jobByVideo(q rowQuerier, videoID int64) (Job, error) {
	var job Job
	err := q.QueryRow(`SELECT video_id, task_id, code, status, active, requested_at, updated_at
		FROM javdb_sync_jobs WHERE video_id=?`, videoID).
		Scan(&job.VideoID, &job.TaskID, &job.Code, &job.Status, &job.Active, &job.RequestedAt, &job.UpdatedAt)
	if err != nil {
		return Job{}, err
	}
	return job, nil
}

func jobByTask(q rowQuerier, taskID int64) (*Job, error) {
	var job Job
	err := q.QueryRow(`SELECT video_id, task_id, code, status, active, requested_at, updated_at
		FROM javdb_sync_jobs WHERE task_id=? ORDER BY updated_at DESC LIMIT 1`, taskID).
		Scan(&job.VideoID, &job.TaskID, &job.Code, &job.Status, &job.Active, &job.RequestedAt, &job.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &job, nil
}

// ResultByTask returns the raw submission only when the job is ready for the
// executor. ok is false for a waiting or already-processed job.
func (r *SQLiteRepository) ResultByTask(taskID int64) (Submission, bool, error) {
	var raw, status string
	err := r.db.QueryRow(`SELECT status, result_json FROM javdb_sync_jobs WHERE task_id=?`, taskID).Scan(&status, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return Submission{}, false, nil
	}
	if err != nil {
		return Submission{}, false, fmt.Errorf("read JavDB result: %w", err)
	}
	if raw == "" || status != JobResultReady {
		return Submission{}, false, nil
	}
	var submission Submission
	if err := json.Unmarshal([]byte(raw), &submission); err != nil {
		return Submission{}, false, fmt.Errorf("decode JavDB result: %w", err)
	}
	return submission, true, nil
}
