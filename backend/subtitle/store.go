package subtitle

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

// Store persists video_subtitles (schema v40). The table is the durable truth
// for one favorite's subtitle result and progress; the task kernel owns the
// queue/control plane around it.
type Store struct {
	db *sql.DB
}

// NewStore wraps the app database.
func NewStore(db *sql.DB) *Store { return &Store{db: db} }

const recordSelect = `SELECT video_id, status, language, has_ja, has_zh, duration_ms,
	segment_count, ja_file, zh_file, sidecar_files_json, source_size, source_mtime,
	asr_model, asr_version, llm_model, prompt_version, progress, step, message,
	error, created_at, updated_at, finished_at FROM video_subtitles`

func scanRecord(scan func(dest ...any) error) (*Record, error) {
	var rec Record
	var hasJA, hasZh int
	var sidecars string
	err := scan(
		&rec.VideoID, &rec.Status, &rec.Language, &hasJA, &hasZh, &rec.DurationMs,
		&rec.SegmentCount, &rec.JARelativePath, &rec.ZhRelativePath, &sidecars,
		&rec.SourceSize, &rec.SourceMTime, &rec.ASRModel, &rec.ASRVersion,
		&rec.LLMModel, &rec.PromptVersion, &rec.Progress, &rec.Step, &rec.Message,
		&rec.Error, &rec.CreatedAt, &rec.UpdatedAt, &rec.FinishedAt,
	)
	if err != nil {
		return nil, err
	}
	rec.HasJA = hasJA != 0
	rec.HasZh = hasZh != 0
	_ = json.Unmarshal([]byte(sidecars), &rec.SidecarFiles)
	return &rec, nil
}

// Get returns one subtitle record, or (nil, nil) when the video has none.
func (s *Store) Get(videoID int64) (*Record, error) {
	if s == nil || s.db == nil {
		return nil, errors.New("字幕存储未初始化")
	}
	rec, err := scanRecord(s.db.QueryRow(recordSelect+` WHERE video_id=?`, videoID).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read subtitle: %w", err)
	}
	return rec, nil
}

// MarkQueued upserts a queued record. Existing generated outputs stay on disk
// until the new run succeeds; only failure/error text is cleared.
func (s *Store) MarkQueued(videoID int64, language, asrModel string, now int64) error {
	_, err := s.db.Exec(`
		INSERT INTO video_subtitles (video_id, status, language, asr_model, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(video_id) DO UPDATE SET
			status=excluded.status, language=excluded.language, asr_model=excluded.asr_model,
			error='', message='', step='排队中', progress=0, finished_at=0,
			updated_at=excluded.updated_at`,
		videoID, StatusQueued, language, asrModel, now, now)
	if err != nil {
		return fmt.Errorf("queue subtitle: %w", err)
	}
	return nil
}

// MarkRunning transitions an existing or missing row to running.
func (s *Store) MarkRunning(videoID int64, language, asrModel string, now int64) error {
	_, err := s.db.Exec(`
		INSERT INTO video_subtitles (video_id, status, language, asr_model, step, created_at, updated_at)
		VALUES (?, ?, ?, ?, '准备中', ?, ?)
		ON CONFLICT(video_id) DO UPDATE SET
			status=excluded.status, language=excluded.language, asr_model=excluded.asr_model,
			error='', message='', step='准备中', progress=0, finished_at=0,
			updated_at=excluded.updated_at`,
		videoID, StatusRunning, language, asrModel, now, now)
	if err != nil {
		return fmt.Errorf("start subtitle: %w", err)
	}
	return nil
}

// UpdateProgress stores progress without touching the timestamps that define
// the result.
func (s *Store) UpdateProgress(videoID int64, progress float64, step, message string, now int64) error {
	_, err := s.db.Exec(`
		UPDATE video_subtitles SET progress=?, step=?, message=?, updated_at=?
		WHERE video_id=? AND status=?`,
		progress, step, message, now, videoID, StatusRunning)
	if err != nil {
		return fmt.Errorf("update subtitle progress: %w", err)
	}
	return nil
}

// FinishResult is the final state written in one conditional update.
type FinishResult struct {
	Status         string
	HasZh          bool
	DurationMs     int64
	SegmentCount   int
	ZhRelativePath string
	SidecarFiles   []string
	SourceSize     int64
	SourceMTime    int64
	ASRModel       string
	ASRVersion     string
	LLM            string
	PromptVersion  string
	Message        string
	Error          string
}

// Finish stores the terminal result (ready / partial / failed).
func (s *Store) Finish(videoID int64, res FinishResult, now int64) error {
	sidecars, _ := json.Marshal(res.SidecarFiles)
	if len(res.SidecarFiles) == 0 {
		sidecars = []byte("[]")
	}
	progress := 1.0
	if res.Status != StatusReady && res.Status != StatusPartial {
		progress = 0
	}
	_, err := s.db.Exec(`
		INSERT INTO video_subtitles (
			video_id, status, language, has_ja, has_zh, duration_ms, segment_count,
			ja_file, zh_file, sidecar_files_json, source_size, source_mtime,
			asr_model, asr_version, llm_model, prompt_version, progress, step, message, error,
			created_at, updated_at, finished_at
		) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(video_id) DO UPDATE SET
			status=excluded.status, has_ja=excluded.has_ja, has_zh=excluded.has_zh,
			duration_ms=excluded.duration_ms, segment_count=excluded.segment_count,
			ja_file=excluded.ja_file, zh_file=excluded.zh_file,
			sidecar_files_json=excluded.sidecar_files_json,
			source_size=excluded.source_size, source_mtime=excluded.source_mtime,
			asr_model=excluded.asr_model, asr_version=excluded.asr_version,
			llm_model=excluded.llm_model,
			prompt_version=excluded.prompt_version, progress=excluded.progress,
			step=excluded.step, message=excluded.message, error=excluded.error,
			finished_at=excluded.finished_at, updated_at=excluded.updated_at`,
		videoID, res.Status, "ja", 0, boolInt(res.HasZh), res.DurationMs,
		res.SegmentCount, "", res.ZhRelativePath, string(sidecars),
		res.SourceSize, res.SourceMTime, res.ASRModel, res.ASRVersion, res.LLM, res.PromptVersion,
		progress, statusStep(res.Status), res.Message, res.Error, now, now, now)
	if err != nil {
		return fmt.Errorf("finish subtitle: %w", err)
	}
	return nil
}

func statusStep(status string) string {
	switch status {
	case StatusReady:
		return "已完成"
	case StatusPartial:
		return "部分完成"
	case StatusFailed:
		return "失败"
	}
	return ""
}

// MarkPaused returns a running row to queued so the UI shows it waiting for
// the user to resume, without clearing the uploaded/cached work.
func (s *Store) MarkPaused(videoID int64, now int64) error {
	_, err := s.db.Exec(`
		UPDATE video_subtitles SET status=?, step='已暂停', updated_at=?
		WHERE video_id=? AND status=?`,
		StatusQueued, now, videoID, StatusRunning)
	if err != nil {
		return fmt.Errorf("pause subtitle: %w", err)
	}
	return nil
}

// MarkCancelled records a user cancellation without discarding existing files.
func (s *Store) MarkCancelled(videoID int64, now int64) error {
	_, err := s.db.Exec(`
		UPDATE video_subtitles SET status=?, step='已取消', updated_at=?,
			finished_at=CASE WHEN finished_at=0 THEN ? ELSE finished_at END
		WHERE video_id=? AND status IN (?, ?)`,
		StatusCancelled, now, now, videoID, StatusQueued, StatusRunning)
	if err != nil {
		return fmt.Errorf("cancel subtitle: %w", err)
	}
	return nil
}

// Delete removes the record. File removal is the service's job.
func (s *Store) Delete(videoID int64) error {
	_, err := s.db.Exec(`DELETE FROM video_subtitles WHERE video_id=?`, videoID)
	if err != nil {
		return fmt.Errorf("delete subtitle: %w", err)
	}
	return nil
}

// Languages is the set of generated subtitle languages available for one video.
// Muse only emits Simplified Chinese; has_ja/ja_file remain in the schema for
// older databases but are ignored and cleared by cleanup.
type Languages struct {
	HasZh     bool
	UpdatedAt int64
}

// ListLanguages returns the languages available per video for every finished
// subtitle record. It backs read-only projections such as the LAN WebDAV view,
// which must not open one query per favorite.
func (s *Store) ListLanguages() (map[int64]Languages, error) {
	if s == nil || s.db == nil {
		return nil, errors.New("字幕存储未初始化")
	}
	rows, err := s.db.Query(
		`SELECT video_id, has_zh, updated_at FROM video_subtitles WHERE status IN (?, ?)`,
		StatusReady, StatusPartial)
	if err != nil {
		return nil, fmt.Errorf("list subtitle languages: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := make(map[int64]Languages)
	for rows.Next() {
		var id int64
		var hasZh int
		var updatedAt int64
		if err := rows.Scan(&id, &hasZh, &updatedAt); err != nil {
			return nil, err
		}
		if hasZh == 0 {
			continue
		}
		out[id] = Languages{HasZh: true, UpdatedAt: updatedAt}
	}
	return out, rows.Err()
}

// listRecords returns every subtitle row for one-off cleanup passes.
func (s *Store) listRecords() ([]*Record, error) {
	if s == nil || s.db == nil {
		return nil, errors.New("字幕存储未初始化")
	}
	rows, err := s.db.Query(recordSelect)
	if err != nil {
		return nil, fmt.Errorf("list subtitle records: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []*Record
	for rows.Next() {
		rec, err := scanRecord(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

// clearJapaneseOutputs drops legacy Japanese flags and updates the sidecar
// list after old files were removed from disk.
func (s *Store) clearJapaneseOutputs(videoID int64, sidecars []string) error {
	data, _ := json.Marshal(sidecars)
	if len(sidecars) == 0 {
		data = []byte("[]")
	}
	_, err := s.db.Exec(`UPDATE video_subtitles SET has_ja=0, ja_file='', sidecar_files_json=? WHERE video_id=?`,
		string(data), videoID)
	if err != nil {
		return fmt.Errorf("clear japanese subtitle metadata: %w", err)
	}
	return nil
}

// CountByStatus returns how many videos sit in each terminal record status.
func (s *Store) CountByStatus() (map[string]int, error) {
	rows, err := s.db.Query(`SELECT status, COUNT(*) FROM video_subtitles GROUP BY status`)
	if err != nil {
		return nil, fmt.Errorf("count subtitles: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := make(map[string]int)
	for rows.Next() {
		var status string
		var n int
		if err := rows.Scan(&status, &n); err != nil {
			return nil, err
		}
		out[status] = n
	}
	return out, rows.Err()
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}
