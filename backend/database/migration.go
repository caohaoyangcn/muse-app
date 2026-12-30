package database

import (
	"database/sql"
	"fmt"
)

// currentSchemaVersion is the highest applied schema version. It is tracked in
// PRAGMA user_version. Bump it whenever a migration adds a column/table that
// requires (or could benefit from) re-extracting data for pre-existing rows.
const currentSchemaVersion = 41

// RequiredSchemaVersion is the schema version this build reads and writes.
func RequiredSchemaVersion() int { return currentSchemaVersion }

// SchemaVersion reads the applied schema version without migrating.
func SchemaVersion(db *sql.DB) (int, error) { return userVersion(db) }

// MigrationResult reports what happened during Migrate so callers can trigger
// one-off backfills (e.g. re-probing ffprobe for videos created before a new
// metadata field existed).
type MigrationResult struct {
	// SchemaVersion is the user_version after migration.
	SchemaVersion int
	// BackfillVideoMetadata is true when the frame rate (or any metadata added
	// by a later migration) is newly available for already-stored videos,
	// meaning existing rows should be re-probed.
	BackfillVideoMetadata bool
	// BackfillFingerprints is true when the content-fingerprint columns were
	// just created, so no existing row has one. The caller should schedule one
	// background content-duplicate scan to fill them in. Unlike the metadata
	// backfill this is not run on every startup: routine startups find a library
	// that incremental hashing already covers, and a scan touches every file on
	// disk (which may be an external drive that has to spin up).
	BackfillFingerprints bool
}

// schemaV1 matches spec-v1.md §5 with two additions:
//   - width/height columns so the app can show resolution (DoD "获取 resolution")
//   - COLLATE NOCASE on path, because Windows paths differing only in case
//     point to the same file.
//
// V1 only needs "create if missing"; idempotent so it is safe to run even when
// the tables already exist (e.g. pre-versioning installs).
const schemaV1 = `
CREATE TABLE IF NOT EXISTS videos (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    path            TEXT NOT NULL UNIQUE COLLATE NOCASE,
    file_name       TEXT NOT NULL,
    file_size       INTEGER NOT NULL,
    duration_ms     INTEGER,
    width           INTEGER,
    height          INTEGER,
    thumbnail_path  TEXT,
    created_at      INTEGER NOT NULL,
    updated_at      INTEGER NOT NULL,
    last_opened_at  INTEGER,
    status          TEXT NOT NULL DEFAULT 'available'
);
CREATE INDEX IF NOT EXISTS idx_videos_created_at ON videos(created_at DESC);
CREATE INDEX IF NOT EXISTS idx_videos_status ON videos(status);
`

// schemaV5 adds a generic key/value settings table. It holds user preferences
// that must survive restarts (currently only the LAN server's fixed port). Each
// value is stored as text; the settings.Store parses it into the right type.
const schemaV5 = `
CREATE TABLE IF NOT EXISTS settings (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);
`

// A note on version 7–9: those steps were the Actor domain (演员) — actors,
// video_actors, video_faces, the clustering tables and the face-scan history.
// Face recognition was removed once metadata scraping covered the same "who is
// in this video" need, so Migrate no longer creates any of it; schemaV17 drops
// the legacy tables on the next migration. Their numbers are gone from this
// file, and a database stamped 7–9 simply skips forward.

// Migrate brings the database structure up to currentSchemaVersion and returns
// what happened so the caller can run any required backfill. It is idempotent:
// every step is safe to run against an already-migrated database, and the
// applied version is tracked in PRAGMA user_version. Pre-versioning installs
// (user_version 0 with V1/V2 already present) are detected structurally and
// upgraded forward without re-running destructive changes.
func Migrate(db *sql.DB) (MigrationResult, error) {
	res := MigrationResult{}
	version, err := userVersion(db)
	if err != nil {
		return res, err
	}
	res.SchemaVersion = version

	if version < 1 {
		if _, err := db.Exec(schemaV1); err != nil {
			return res, fmt.Errorf("migrate database v1: %w", err)
		}
		version = 2
	} else if version < 2 {
		// v2 used to create the user-defined group tables. That feature has
		// been removed; the version number is kept as a historical marker so a
		// pre-versioning install still walks the later steps in order.
		version = 2
	}

	// v3 adds the frame_rate column and needs a backfill of existing rows.
	if version < 3 {
		if err := addColumnIfMissing(db, "videos", "frame_rate", "ALTER TABLE videos ADD COLUMN frame_rate REAL"); err != nil {
			return res, err
		}
		res.BackfillVideoMetadata = true
		version = 3
	}

	// v4 adds the bit_rate column (overall bit rate in bits per second), which
	// also needs a backfill of existing rows.
	if version < 4 {
		if err := addColumnIfMissing(db, "videos", "bit_rate", "ALTER TABLE videos ADD COLUMN bit_rate INTEGER"); err != nil {
			return res, err
		}
		res.BackfillVideoMetadata = true
		version = 4
	}

	// v5 adds the settings table (LAN server fixed port, etc.).
	if version < 5 {
		if _, err := db.Exec(schemaV5); err != nil {
			return res, fmt.Errorf("migrate database v5: %w", err)
		}
		version = 5
	}

	// v6 added parent/child grouping to the retired group tables. A fresh
	// database no longer creates them; an old one may still be upgraded from a
	// stamp where the column does not exist yet, so keep the column available
	// for v29's backfill.
	if version < 6 {
		hasGroups, err := tableExists(db, "video_groups")
		if err != nil {
			return res, err
		}
		if hasGroups {
			if err := addColumnIfMissing(db, "video_groups", "parent_id", `ALTER TABLE video_groups ADD COLUMN parent_id INTEGER`); err != nil {
				return res, fmt.Errorf("migrate database v6: %w", err)
			}
		}
		version = 6
	}

	// v7–v9 (the removed Actor domain) are intentionally absent — see the note
	// above schemaV17. A database at one of those versions falls straight
	// through to v10, and v17 drops the tables it inherited.

	// v10 adds the watched_dirs table for folder watching (目录监控): a list of
	// directories whose video files are auto-imported, including files that
	// appear later. Pure table creation; additive, no backfill.
	if version < 10 {
		if _, err := db.Exec(schemaV10); err != nil {
			return res, fmt.Errorf("migrate database v10: %w", err)
		}
		version = 10
	}

	// v11 adds video-info editing (编辑影片信息): an optional custom title and
	// notes (display falls back to file_name when title is empty), plus the
	// custom-cover marker. custom_cover_at is the timestamp at which the user
	// picked a cover frame (NULL = auto thumbnail); it protects that cover from
	// the automatic frame processor.
	if version < 11 {
		if err := addColumnIfMissing(db, "videos", "title", `ALTER TABLE videos ADD COLUMN title TEXT`); err != nil {
			return res, fmt.Errorf("migrate database v11: %w", err)
		}
		if err := addColumnIfMissing(db, "videos", "notes", `ALTER TABLE videos ADD COLUMN notes TEXT`); err != nil {
			return res, fmt.Errorf("migrate database v11: %w", err)
		}
		if err := addColumnIfMissing(db, "videos", "custom_cover_at", `ALTER TABLE videos ADD COLUMN custom_cover_at INTEGER`); err != nil {
			return res, fmt.Errorf("migrate database v11: %w", err)
		}
		version = 11
	}

	// v12 adds the like counter (点赞数). It is a plain incrementing count owned
	// by the favorite itself (spec: favorites reference files, and a like is a
	// property of the favorite, not of the file), so no backfill is needed.
	if version < 12 {
		if err := addColumnIfMissing(db, "videos", "like_count", `ALTER TABLE videos ADD COLUMN like_count INTEGER NOT NULL DEFAULT 0`); err != nil {
			return res, fmt.Errorf("migrate database v12: %w", err)
		}
		version = 12
	}
	if version < 13 {
		if _, err := db.Exec(schemaV13); err != nil {
			return res, fmt.Errorf("migrate database v13: %w", err)
		}
		if err := addColumnIfMissing(db, "videos", "cover_source", `ALTER TABLE videos ADD COLUMN cover_source TEXT NOT NULL DEFAULT 'auto_frame'`); err != nil {
			return res, fmt.Errorf("migrate database v13 cover source: %w", err)
		}
		if err := addColumnIfMissing(db, "videos", "scraped_cover_path", `ALTER TABLE videos ADD COLUMN scraped_cover_path TEXT`); err != nil {
			return res, fmt.Errorf("migrate database v13 scraped cover: %w", err)
		}
		version = 13
	}
	if version < 14 {
		// v14 creates the persistent task table. Existing installs have no
		// scraped task history to migrate, so recovery starts with new imports.
		if _, err := db.Exec(schemaV14); err != nil {
			return res, fmt.Errorf("migrate database v14: %w", err)
		}
		version = 14
	}
	if version < 15 {
		// v15 allows the initial scrape plus three retry cooldowns.
		if _, err := db.Exec(schemaV15); err != nil {
			return res, fmt.Errorf("migrate database v15: %w", err)
		}
		version = 15
	}
	if version < 16 {
		// v16 stores the per-video preference for replacing the current cover
		// with the downloaded scraped cover. Existing videos opt in by default.
		if err := addColumnIfMissing(db, "videos", "allow_scraped_cover", `ALTER TABLE videos ADD COLUMN allow_scraped_cover INTEGER NOT NULL DEFAULT 1`); err != nil {
			return res, fmt.Errorf("migrate database v16: %w", err)
		}
		version = 16
	}
	if version < 17 {
		// v17 removes the Actor domain (演员 / face recognition). Feature dropped
		// in favour of metadata scraping, which supplies cast info directly.
		if _, err := db.Exec(schemaV17); err != nil {
			return res, fmt.Errorf("migrate database v17: %w", err)
		}
		version = 17
	}
	if version < 18 {
		// v18 stores actor alias merges (演员合并): one actor scraped under two
		// stage names. Pure table creation; the aggregate is computed at read
		// time, so no backfill is needed.
		if _, err := db.Exec(schemaV18); err != nil {
			return res, fmt.Errorf("migrate database v18: %w", err)
		}
		version = 18
	}
	if version < 19 {
		// v19 stores the container's video/audio codec names (ffprobe codec_name)
		// so the LAN client can tell direct-playable files from ones needing a
		// and explain file details precisely. Pre-existing rows have no
		// codec, so a metadata backfill is required.
		if err := addColumnIfMissing(db, "videos", "video_codec", `ALTER TABLE videos ADD COLUMN video_codec TEXT`); err != nil {
			return res, fmt.Errorf("migrate database v19 video codec: %w", err)
		}
		if err := addColumnIfMissing(db, "videos", "audio_codec", `ALTER TABLE videos ADD COLUMN audio_codec TEXT`); err != nil {
			return res, fmt.Errorf("migrate database v19 audio codec: %w", err)
		}
		res.BackfillVideoMetadata = true
		version = 19
	}

	if version < 20 {
		// v20 stores the 查重 (duplicate) dismissals: the user has seen that a
		// 番号 has several copies and chose to keep them all. Pure table
		// creation — the duplicate groups themselves are derived at read time
		// from video_jav.code, so nothing needs backfilling.
		if _, err := db.Exec(schemaV20); err != nil {
			return res, fmt.Errorf("migrate database v20: %w", err)
		}
		version = 20
	}

	if version < 21 {
		// v21 rebuilds jav_scrape_tasks because its max_attempts DEFAULT
		// drifted away from the code: v15 raised the constant to 4 and
		// back-filled the rows that existed then, but CREATE TABLE IF NOT
		// EXISTS never runs again, so the live table kept DEFAULT 3 and every
		// task created afterwards silently got a shorter retry budget than
		// intended. SQLite cannot alter a column default, hence the rebuild.
		// Wrapped in a transaction because the step drops a table: a partial
		// application would otherwise lose the whole scrape queue.
		tx, err := db.Begin()
		if err != nil {
			return res, fmt.Errorf("migrate database v21: %w", err)
		}
		if _, err := tx.Exec(schemaV21); err != nil {
			_ = tx.Rollback()
			return res, fmt.Errorf("migrate database v21: %w", err)
		}
		if err := tx.Commit(); err != nil {
			return res, fmt.Errorf("migrate database v21: %w", err)
		}
		version = 21
	}

	if version < 22 {
		// v22 stores the content fingerprint (部分哈希): the digest that lets the
		// library find the same bytes stored twice, plus the on-disk facts it was
		// computed from and the optional full-file confirmation. Every existing
		// row starts without a fingerprint, so the caller is asked to schedule
		// one background scan; the columns are additive and no media row is
		// touched.
		for _, col := range []struct{ name, alter string }{
			{"content_hash", `ALTER TABLE videos ADD COLUMN content_hash TEXT`},
			{"hash_version", `ALTER TABLE videos ADD COLUMN hash_version INTEGER`},
			{"hash_size", `ALTER TABLE videos ADD COLUMN hash_size INTEGER`},
			{"hash_mtime", `ALTER TABLE videos ADD COLUMN hash_mtime INTEGER`},
			{"hash_at", `ALTER TABLE videos ADD COLUMN hash_at INTEGER`},
			{"hash_error", `ALTER TABLE videos ADD COLUMN hash_error TEXT`},
			{"full_hash", `ALTER TABLE videos ADD COLUMN full_hash TEXT`},
			{"full_hash_at", `ALTER TABLE videos ADD COLUMN full_hash_at INTEGER`},
		} {
			if err := addColumnIfMissing(db, "videos", col.name, col.alter); err != nil {
				return res, fmt.Errorf("migrate database v22 %s: %w", col.name, err)
			}
		}
		// Runs after the columns exist: the index covers content_hash.
		if _, err := db.Exec(schemaV22); err != nil {
			return res, fmt.Errorf("migrate database v22: %w", err)
		}
		res.BackfillFingerprints = true
		version = 22
	}

	if version < 23 {
		// v23 stores actor profiles (演员档案): the avatars, birthdays and
		// measurements the metadata provider returns with a work's cast. The
		// scrape results themselves stay in video_jav.actors_json, which keeps
		// the cast order and the aggregation rules unchanged; this table is an
		// enrichment keyed by the scraped name. actor_fill_tasks is the queue
		// for the backfill run that resolves profiles for names scraped before
		// the profiles were recorded. Pure table creation, no backfill: an
		// existing library fills in on its next scrape or on demand.
		if _, err := db.Exec(schemaV23); err != nil {
			return res, fmt.Errorf("migrate database v23: %w", err)
		}
		version = 23
	}

	if version < 24 {
		// v24 adds cloud (WebDAV) sources: a connection table plus the two
		// columns that turn a favorite into a remote reference. A remote row
		// keeps source_id > 0 and the real WebDAV path in remote_path; its
		// synthetic path is a stable, case-sensitive key that cannot collide
		// with a local Windows path. Local rows default to 0/'' and keep every
		// existing behaviour. Additive, no backfill: there are no remote rows
		// to migrate, and existing library rows are already local.
		if _, err := db.Exec(schemaV24); err != nil {
			return res, fmt.Errorf("migrate database v24: %w", err)
		}
		for _, col := range []struct{ name, alter string }{
			{"source_id", `ALTER TABLE videos ADD COLUMN source_id INTEGER NOT NULL DEFAULT 0`},
			{"remote_path", `ALTER TABLE videos ADD COLUMN remote_path TEXT NOT NULL DEFAULT ''`},
		} {
			if err := addColumnIfMissing(db, "videos", col.name, col.alter); err != nil {
				return res, fmt.Errorf("migrate database v24 %s: %w", col.name, err)
			}
		}
		// Indexes run after the columns exist.
		if _, err := db.Exec(schemaV24Indexes); err != nil {
			return res, fmt.Errorf("migrate database v24 indexes: %w", err)
		}
		version = 24
	}

	if version < 25 {
		// v25 adds the favorite recycle bin (收藏回收站): a soft-delete marker
		// plus the reason the favorite was removed. Rows with deleted_at NULL
		// are active and keep every existing behaviour; a trashed row stays in
		// the table so its id, generated images, group memberships and scraped
		// metadata survive a restore. Additive, no backfill: no existing row is
		// trashed.
		if err := addColumnIfMissing(db, "videos", "deleted_at", `ALTER TABLE videos ADD COLUMN deleted_at INTEGER`); err != nil {
			return res, fmt.Errorf("migrate database v25 deleted_at: %w", err)
		}
		if err := addColumnIfMissing(db, "videos", "delete_reason", `ALTER TABLE videos ADD COLUMN delete_reason TEXT NOT NULL DEFAULT ''`); err != nil {
			return res, fmt.Errorf("migrate database v25 delete_reason: %w", err)
		}
		if _, err := db.Exec(schemaV25Indexes); err != nil {
			return res, fmt.Errorf("migrate database v25 indexes: %w", err)
		}
		version = 25
	}

	if version < 26 {
		// v26 lets a cloud source be retired without losing its history. The
		// connection keeps its credentials but is marked disabled; its active
		// favorites become ordinary recycle-bin rows with reason "archived" and
		// a source-name snapshot, so the trash can still explain them after the
		// connection itself is deleted. Additive, no backfill.
		if err := addColumnIfMissing(db, "cloud_connections", "enabled", `ALTER TABLE cloud_connections ADD COLUMN enabled INTEGER NOT NULL DEFAULT 1`); err != nil {
			return res, fmt.Errorf("migrate database v26 cloud enabled: %w", err)
		}
		if err := addColumnIfMissing(db, "cloud_connections", "disabled_at", `ALTER TABLE cloud_connections ADD COLUMN disabled_at INTEGER`); err != nil {
			return res, fmt.Errorf("migrate database v26 cloud disabled_at: %w", err)
		}
		if err := addColumnIfMissing(db, "videos", "archive_source_name", `ALTER TABLE videos ADD COLUMN archive_source_name TEXT NOT NULL DEFAULT ''`); err != nil {
			return res, fmt.Errorf("migrate database v26 archive source: %w", err)
		}
		if _, err := db.Exec(schemaV26Indexes); err != nil {
			return res, fmt.Errorf("migrate database v26 indexes: %w", err)
		}
		version = 26
	}

	if version < 27 {
		// v27 stores the LLM's Simplified-Chinese translation of the scraped
		// title next to the original (中文译名). title_zh is the translation;
		// title_zh_error records why the last attempt failed ('' means never
		// attempted or succeeded). Additive, no backfill: existing scrapes
		// simply have no translation until the user runs 翻译缺少译名的片名, or a
		// future scrape of the same work fills it in.
		//
		// The leading v13 schema keeps the step self-sufficient: it is a no-op
		// on a normal v26 library but recreates video_jav for a database stamped
		// past v13 without the table (a repaired install, the migration tests).
		if _, err := db.Exec(schemaV13); err != nil {
			return res, fmt.Errorf("migrate database v27 base table: %w", err)
		}
		for _, col := range []struct{ name, alter string }{
			{"title_zh", `ALTER TABLE video_jav ADD COLUMN title_zh TEXT NOT NULL DEFAULT ''`},
			{"title_zh_error", `ALTER TABLE video_jav ADD COLUMN title_zh_error TEXT NOT NULL DEFAULT ''`},
		} {
			if err := addColumnIfMissing(db, "video_jav", col.name, col.alter); err != nil {
				return res, fmt.Errorf("migrate database v27 %s: %w", col.name, err)
			}
		}
		version = 27
	}

	if version < 28 {
		// v28 remembers which system prompt, original title and model produced
		// the stored 中文译名. 重新翻译全部译名 compares this key with the current
		// one and skips rows that are already current, so clicking it no longer
		// overwrites every translation unconditionally. Additive, no backfill:
		// old rows have an empty key and are treated as unknown (they will be
		// refreshed once, after which the key is recorded).
		//
		// schemaV13 keeps the step self-sufficient for a database stamped past
		// v13 without video_jav (a repaired install, the migration tests).
		if _, err := db.Exec(schemaV13); err != nil {
			return res, fmt.Errorf("migrate database v28 base table: %w", err)
		}
		if err := addColumnIfMissing(db, "video_jav", "title_zh_version", `ALTER TABLE video_jav ADD COLUMN title_zh_version TEXT NOT NULL DEFAULT ''`); err != nil {
			return res, fmt.Errorf("migrate database v28 title_zh_version: %w", err)
		}
		version = 28
	}

	if version < 29 {
		// v29 replaces the 马赛克破解 badge's source: the user-defined group is
		// being retired, so the badge becomes a persisted per-favorite marker.
		// Two backfills preserve what the badge looked like before the upgrade:
		//   - the file-name rule the importer has always used (restored / ltx);
		//   - membership in the 马赛克破解 group, including its descendants.
		// The group tables still exist at this point and are dropped by a later
		// migration, once no code reads them.
		if err := addColumnIfMissing(db, "videos", "mosaic_restored", `ALTER TABLE videos ADD COLUMN mosaic_restored INTEGER NOT NULL DEFAULT 0`); err != nil {
			return res, fmt.Errorf("migrate database v29 mosaic_restored: %w", err)
		}
		hasGroupMembers, err := tableExists(db, "video_group_members")
		if err != nil {
			return res, err
		}
		hasGroups, err := tableExists(db, "video_groups")
		if err != nil {
			return res, err
		}
		withParent := false
		if hasGroups {
			withParent, err = columnExists(db, "video_groups", "parent_id")
			if err != nil {
				return res, err
			}
		}

		tx, err := db.Begin()
		if err != nil {
			return res, fmt.Errorf("migrate database v29: %w", err)
		}
		if _, err := tx.Exec(
			`UPDATE videos SET mosaic_restored = 1
			 WHERE lower(file_name) LIKE '%restored%' OR lower(file_name) LIKE '%ltx%'`,
		); err != nil {
			_ = tx.Rollback()
			return res, fmt.Errorf("migrate database v29 file-name backfill: %w", err)
		}
		if hasGroupMembers && hasGroups {
			ids, err := mosaicRestoredGroupVideoIDs(tx, withParent)
			if err != nil {
				_ = tx.Rollback()
				return res, fmt.Errorf("migrate database v29 group backfill: %w", err)
			}
			stmt, err := tx.Prepare(`UPDATE videos SET mosaic_restored = 1 WHERE id = ? AND mosaic_restored = 0`)
			if err != nil {
				_ = tx.Rollback()
				return res, fmt.Errorf("migrate database v29 prepare backfill: %w", err)
			}
			for _, id := range ids {
				if _, err := stmt.Exec(id); err != nil {
					_ = stmt.Close()
					_ = tx.Rollback()
					return res, fmt.Errorf("migrate database v29 backfill video %d: %w", id, err)
				}
			}
			if err := stmt.Close(); err != nil {
				_ = tx.Rollback()
				return res, fmt.Errorf("migrate database v29 close backfill: %w", err)
			}
		}
		if err := tx.Commit(); err != nil {
			return res, fmt.Errorf("migrate database v29 commit: %w", err)
		}
		version = 29
	}

	if version < 30 {
		// v30 drops the retired user-defined group tables. v29 has already
		// copied the only data the application still needs (the 马赛克破解
		// badge marker), so nothing reads these rows any more. A fresh
		// database never created them and the IF EXISTS makes this a no-op.
		tx, err := db.Begin()
		if err != nil {
			return res, fmt.Errorf("migrate database v30: %w", err)
		}
		if _, err := tx.Exec(`DROP TABLE IF EXISTS video_group_members`); err != nil {
			_ = tx.Rollback()
			return res, fmt.Errorf("migrate database v30 members: %w", err)
		}
		if _, err := tx.Exec(`DROP TABLE IF EXISTS video_groups`); err != nil {
			_ = tx.Rollback()
			return res, fmt.Errorf("migrate database v30 groups: %w", err)
		}
		if err := tx.Commit(); err != nil {
			return res, fmt.Errorf("migrate database v30 commit: %w", err)
		}
		version = 30
	}

	if version < 31 {
		// v31 adds the 精彩时刻 table. Existing favorites simply have none, and
		// an older build ignores the table (and never sweeps highlights/), so
		// the step is additive with no backfill. IF NOT EXISTS makes it
		// repeatable for a database a repair already stamped past v31.
		if _, err := db.Exec(schemaV31); err != nil {
			return res, fmt.Errorf("migrate database v31 highlights: %w", err)
		}
		version = 31
	}

	if version < 32 {
		// v32 adds the unified background-task kernel. History from the first
		// per-domain queues is deliberately not imported: the product contract
		// starts with an empty task center and only new work enters this model.
		if _, err := db.Exec(schemaV32); err != nil {
			return res, fmt.Errorf("migrate database v32 tasks: %w", err)
		}
		version = 32
	}

	if version < 33 {
		// File-existence checks are an in-memory maintenance pass, not work
		// that belongs in the persistent task center. Remove the history the
		// previous task-based implementation accumulated.
		tx, err := db.Begin()
		if err != nil {
			return res, fmt.Errorf("migrate database v33: %w", err)
		}
		if _, err := tx.Exec(schemaV33); err != nil {
			_ = tx.Rollback()
			return res, fmt.Errorf("migrate database v33 file scans: %w", err)
		}
		if err := tx.Commit(); err != nil {
			return res, fmt.Errorf("migrate database v33 commit: %w", err)
		}
		version = 33
	}

	if version < 34 {
		// Content fingerprints are maintained transparently by the duplicates
		// page and the importer, not as user-visible tasks. Drop the history
		// the old per-video content-scan queue left behind.
		tx, err := db.Begin()
		if err != nil {
			return res, fmt.Errorf("migrate database v34: %w", err)
		}
		if _, err := tx.Exec(schemaV34); err != nil {
			_ = tx.Rollback()
			return res, fmt.Errorf("migrate database v34 content scans: %w", err)
		}
		if err := tx.Commit(); err != nil {
			return res, fmt.Errorf("migrate database v34 commit: %w", err)
		}
		version = 34
	}

	if version < 35 {
		// 精彩时刻 are rendered by the video service's in-memory worker rather
		// than the persistent task center. Remove the history the old highlight
		// tasks left behind.
		tx, err := db.Begin()
		if err != nil {
			return res, fmt.Errorf("migrate database v35: %w", err)
		}
		if _, err := tx.Exec(schemaV35); err != nil {
			_ = tx.Rollback()
			return res, fmt.Errorf("migrate database v35 highlights: %w", err)
		}
		if err := tx.Commit(); err != nil {
			return res, fmt.Errorf("migrate database v35 commit: %w", err)
		}
		version = 35
	}

	if version < 36 {
		// JavDB ratings and popular comments are collected by the browser
		// extension, but their durable snapshots and the extension work queue
		// belong to Muse. Keeping the queue separate from the task kernel lets a
		// waiting task survive restarts while the extension remains the only
		// component that talks to JavDB.
		tx, err := db.Begin()
		if err != nil {
			return res, fmt.Errorf("migrate database v36: %w", err)
		}
		if _, err := tx.Exec(schemaV36TaskStates); err != nil {
			_ = tx.Rollback()
			return res, fmt.Errorf("migrate database v36 task waiting state: %w", err)
		}
		if _, err := tx.Exec(schemaV36); err != nil {
			_ = tx.Rollback()
			return res, fmt.Errorf("migrate database v36 JavDB data: %w", err)
		}
		if err := tx.Commit(); err != nil {
			return res, fmt.Errorf("migrate database v36 commit: %w", err)
		}
		version = 36
	}

	if version < 37 {
		// 稍后再看 is an explicit, time-ordered bookmark independent from
		// playback history. Existing favorites start outside the queue.
		if err := addColumnIfMissing(db, "videos", "watch_later_at", `ALTER TABLE videos ADD COLUMN watch_later_at INTEGER NOT NULL DEFAULT 0`); err != nil {
			return res, fmt.Errorf("migrate database v37 watch later: %w", err)
		}
		version = 37
	}

	if version < 38 {
		// v38 adds the hover / long-press preview cache table. Previews are
		// derived files addressed by video id, so an existing library starts
		// empty and generates them on demand; the migration is additive. Only
		// ready and failed are persisted: the in-memory queue is deliberately
		// lost on restart and rebuilt by the next hover.
		if _, err := db.Exec(schemaV38); err != nil {
			return res, fmt.Errorf("migrate database v38 video previews: %w", err)
		}
		version = 38
	}

	if version < 39 {
		// v39 adds custom playlists (片单). 稍后再看 stays a built-in pinned
		// playlist backed by videos.watch_later_at, so no rows are copied or
		// backfilled. Memberships only reference favorites; deleting a playlist
		// or a membership never touches the videos table or a source file.
		tx, err := db.Begin()
		if err != nil {
			return res, fmt.Errorf("migrate database v39: %w", err)
		}
		if _, err := tx.Exec(schemaV39Playlists); err != nil {
			_ = tx.Rollback()
			return res, fmt.Errorf("migrate database v39 playlists: %w", err)
		}
		if err := tx.Commit(); err != nil {
			return res, fmt.Errorf("migrate database v39 commit: %w", err)
		}
		version = 39
	}

	if version < 40 {
		// v40 adds video_subtitles: one row per favorite whose audio has been
		// (or is being) transcribed into subtitles. Generated files live under
		// the data directory and next to the source video; this table owns the
		// durable per-video result and progress. Pure table creation, additive,
		// no backfill — the user adds videos to the pipeline explicitly.
		if _, err := db.Exec(schemaV40Subtitles); err != nil {
			return res, fmt.Errorf("migrate database v40 subtitles: %w", err)
		}
		version = 40
	}

	if version < 41 {
		// v41 adds backup_runs: the local history of restic backup attempts
		// shown on 设置 → 备份. The remote snapshots themselves live in restic's
		// repository; this table only records what this installation attempted.
		if _, err := db.Exec(schemaV41BackupRuns); err != nil {
			return res, fmt.Errorf("migrate database v41 backup runs: %w", err)
		}
		version = 41
	}

	res.SchemaVersion = version
	if err := setUserVersion(db, version); err != nil {
		return res, err
	}
	return res, nil
}

const schemaV13 = `
CREATE TABLE IF NOT EXISTS video_jav (
    video_id      INTEGER PRIMARY KEY,
    code          TEXT NOT NULL DEFAULT '',
    title         TEXT NOT NULL DEFAULT '',
    studio        TEXT NOT NULL DEFAULT '',
    series        TEXT NOT NULL DEFAULT '',
    release_unix  INTEGER,
    duration_min  INTEGER,
    is_uncensored INTEGER,
    actors_json   TEXT NOT NULL DEFAULT '[]',
    tags_json     TEXT NOT NULL DEFAULT '[]',
    cover_url     TEXT NOT NULL DEFAULT '',
    cover_status  TEXT NOT NULL DEFAULT 'none',
    provider      TEXT NOT NULL DEFAULT '',
    code_source   TEXT NOT NULL DEFAULT 'filename',
    override_mode TEXT NOT NULL DEFAULT 'auto',
    scrape_status TEXT NOT NULL DEFAULT 'queued',
    attempts      INTEGER NOT NULL DEFAULT 0,
    last_error    TEXT NOT NULL DEFAULT '',
    next_retry_at INTEGER,
    fetched_at    INTEGER,
    created_at    INTEGER NOT NULL,
    updated_at    INTEGER NOT NULL,
    FOREIGN KEY (video_id) REFERENCES videos(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_video_jav_code ON video_jav(code);
CREATE INDEX IF NOT EXISTS idx_video_jav_scrape_status ON video_jav(scrape_status);
`

const schemaV14 = `
CREATE TABLE IF NOT EXISTS jav_scrape_tasks (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    video_id      INTEGER NOT NULL UNIQUE,
    status        TEXT NOT NULL DEFAULT 'queued',
    force         INTEGER NOT NULL DEFAULT 0,
    attempts      INTEGER NOT NULL DEFAULT 0,
    max_attempts  INTEGER NOT NULL DEFAULT 4,
    next_retry_at INTEGER,
    lease_token   TEXT,
    lease_until   INTEGER,
    error_code    TEXT NOT NULL DEFAULT '',
    last_error    TEXT NOT NULL DEFAULT '',
    error_at      INTEGER,
    created_at    INTEGER NOT NULL,
    updated_at    INTEGER NOT NULL,
    started_at    INTEGER,
    finished_at   INTEGER,
    FOREIGN KEY (video_id) REFERENCES videos(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_jav_scrape_tasks_status ON jav_scrape_tasks(status);
CREATE INDEX IF NOT EXISTS idx_jav_scrape_tasks_retry ON jav_scrape_tasks(next_retry_at);
CREATE INDEX IF NOT EXISTS idx_jav_scrape_tasks_lease ON jav_scrape_tasks(lease_until);
`

const schemaV15 = `
UPDATE jav_scrape_tasks SET max_attempts=4 WHERE max_attempts < 4;
`

// schemaV10 creates watched_dirs: the folder-watch list (目录监控). Each row is
// one directory whose video files (recursively, including future additions) are
// auto-imported into the favorites. path is UNIQUE COLLATE NOCASE like
// videos.path, because Windows paths differing only in case are the same folder.
// last_scan_at records the most recent completed recursive scan (null until the
// first one finishes). Pure table creation; additive, no backfill.
const schemaV10 = `
CREATE TABLE IF NOT EXISTS watched_dirs (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    path         TEXT NOT NULL UNIQUE COLLATE NOCASE,
    created_at   INTEGER NOT NULL,
    last_scan_at INTEGER
);
`

// schemaV24 stores cloud-drive connections. A connection is read-only for
// Muse: it names one WebDAV endpoint (usually an OpenList/AList mount) and
// holds the credentials needed to browse and stream it. password_enc is a
// platform-protected secret (DPAPI on Windows, Keychain on macOS); it is never
// exposed by the read model. root_path scopes every path the user can browse,
// and verify_tls
// is the per-connection self-signed-certificate switch.
const schemaV24 = `
CREATE TABLE IF NOT EXISTS cloud_connections (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    name         TEXT NOT NULL,
    kind         TEXT NOT NULL DEFAULT 'webdav',
    endpoint     TEXT NOT NULL,
    web_url      TEXT NOT NULL DEFAULT '',
    username     TEXT NOT NULL DEFAULT '',
    password_enc TEXT NOT NULL DEFAULT '',
    root_path    TEXT NOT NULL DEFAULT '/',
    verify_tls   INTEGER NOT NULL DEFAULT 1,
    created_at   INTEGER NOT NULL,
    updated_at   INTEGER NOT NULL,
    last_ok_at   INTEGER,
    last_error   TEXT NOT NULL DEFAULT ''
);
`

// schemaV24Indexes adds the remote-reference columns' indexes. The partial
// unique index is BINARY on purpose: WebDAV paths are case-sensitive, unlike
// local Windows paths, so two remote files that differ only in case are two
// different favorites. Local rows (source_id = 0) are outside the index.
const schemaV24Indexes = `
CREATE UNIQUE INDEX IF NOT EXISTS idx_videos_remote ON videos(source_id, remote_path) WHERE source_id > 0;
CREATE INDEX IF NOT EXISTS idx_videos_source ON videos(source_id);
`

// schemaV25Indexes supports the recycle-bin read and sweep queries ("active
// rows" and "expired trash"), which every library list now filters on.
const schemaV25Indexes = `
CREATE INDEX IF NOT EXISTS idx_videos_deleted_at ON videos(deleted_at);
`

// schemaV26Indexes supports archive lists and source deletion checks. The
// existing deleted_at index still covers the active/trash split; this one makes
// "only archived rows" cheap.
const schemaV26Indexes = `
CREATE INDEX IF NOT EXISTS idx_videos_delete_reason ON videos(delete_reason);
`

// schemaV31 stores the 精彩时刻 of a favorite.
//
// A row is one generated image — a single frame ("moment") or a looping clip of a
// time range ("range") — together with the state of the background job that
// produces it. media_path is relative to the data dir and is written when the
// row is inserted as queued, so the orphan sweep can recognise a file that is
// still being generated as owned.
//
// No foreign key on purpose: this database does not enable foreign_keys, so the
// cascade is done by sqliteRepository.Delete's transaction. Pure table creation;
// additive, no backfill.
const schemaV31 = `
CREATE TABLE IF NOT EXISTS video_highlights (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    video_id      INTEGER NOT NULL,
    kind          TEXT NOT NULL CHECK (kind IN ('moment','range')),
    start_ms      INTEGER NOT NULL,
    end_ms        INTEGER NOT NULL DEFAULT 0,
    media_path    TEXT NOT NULL DEFAULT '',
    status        TEXT NOT NULL DEFAULT 'queued'
                  CHECK (status IN ('queued','running','ready','failed')),
    error         TEXT NOT NULL DEFAULT '',
    interruptions INTEGER NOT NULL DEFAULT 0,
    created_at    INTEGER NOT NULL,
    updated_at    INTEGER NOT NULL,
    finished_at   INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_video_highlights_video ON video_highlights(video_id);
CREATE INDEX IF NOT EXISTS idx_video_highlights_status ON video_highlights(status);
`

// schemaV32 is the unified background-task kernel. A task is one user- or
// system-initiated unit of work, an attempt is one executor lease over that
// task, and a work item is the optional retryable unit inside an attempt.
//
// The domain row remains the source of truth for its result; these tables own
// only control-plane state (queueing, leases, progress, retry and history).
// Subject identifiers are stored as text so a task can point at a favorite, an
// actor name or the library without introducing cross-domain foreign keys.
const schemaV32 = `
CREATE TABLE IF NOT EXISTS tasks (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    type            TEXT NOT NULL,
    title           TEXT NOT NULL,
    description     TEXT NOT NULL DEFAULT '',
    subject_kind    TEXT NOT NULL DEFAULT '',
    subject_id      TEXT NOT NULL DEFAULT '',
    subject_title   TEXT NOT NULL DEFAULT '',
    video_id        INTEGER NOT NULL DEFAULT 0,
    trigger         TEXT NOT NULL DEFAULT 'manual',
    priority        INTEGER NOT NULL DEFAULT 50,
    executor        TEXT NOT NULL DEFAULT '',
    state           TEXT NOT NULL DEFAULT 'queued'
                    CHECK (state IN ('queued','running','paused','cancelling','finished')),
    outcome         TEXT NOT NULL DEFAULT ''
                    CHECK (outcome IN ('','succeeded','partial','failed','cancelled')),
    progress_done   INTEGER NOT NULL DEFAULT 0,
    progress_total  INTEGER NOT NULL DEFAULT 0,
    progress_failed INTEGER NOT NULL DEFAULT 0,
    progress_unit   TEXT NOT NULL DEFAULT '',
    current_step    TEXT NOT NULL DEFAULT '',
    message         TEXT NOT NULL DEFAULT '',
    error_code      TEXT NOT NULL DEFAULT '',
    error           TEXT NOT NULL DEFAULT '',
    attempts        INTEGER NOT NULL DEFAULT 0,
    max_attempts    INTEGER NOT NULL DEFAULT 3,
    worker_token    TEXT NOT NULL DEFAULT '',
    lease_until     INTEGER NOT NULL DEFAULT 0,
    next_attempt_at INTEGER NOT NULL DEFAULT 0,
    started_at      INTEGER NOT NULL DEFAULT 0,
    finished_at     INTEGER NOT NULL DEFAULT 0,
    created_at      INTEGER NOT NULL,
    updated_at      INTEGER NOT NULL,
    batch_id        TEXT NOT NULL DEFAULT '',
    retry_of        INTEGER NOT NULL DEFAULT 0,
    dedupe_key      TEXT NOT NULL DEFAULT '',
    payload         TEXT NOT NULL DEFAULT '{}',
    version         INTEGER NOT NULL DEFAULT 1
);
CREATE INDEX IF NOT EXISTS idx_tasks_queue ON tasks(type, state, next_attempt_at, priority DESC, created_at);
CREATE INDEX IF NOT EXISTS idx_tasks_video ON tasks(video_id, updated_at DESC);
CREATE INDEX IF NOT EXISTS idx_tasks_state ON tasks(state, updated_at DESC);
CREATE INDEX IF NOT EXISTS idx_tasks_updated ON tasks(updated_at DESC, id DESC);
CREATE INDEX IF NOT EXISTS idx_tasks_batch ON tasks(batch_id);
CREATE INDEX IF NOT EXISTS idx_tasks_dedupe ON tasks(dedupe_key, state);

CREATE TABLE IF NOT EXISTS task_attempts (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    task_id      INTEGER NOT NULL,
    number       INTEGER NOT NULL,
    worker_token TEXT NOT NULL DEFAULT '',
    state        TEXT NOT NULL DEFAULT 'running'
                 CHECK (state IN ('running','succeeded','partial','failed','retryable','interrupted','cancelled')),
    error_code   TEXT NOT NULL DEFAULT '',
    error        TEXT NOT NULL DEFAULT '',
    message      TEXT NOT NULL DEFAULT '',
    started_at   INTEGER NOT NULL,
    finished_at  INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_task_attempts_task ON task_attempts(task_id, number DESC);

CREATE TABLE IF NOT EXISTS task_work_items (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    task_id      INTEGER NOT NULL,
    attempt_id   INTEGER NOT NULL,
    item_key     TEXT NOT NULL,
    state        TEXT NOT NULL DEFAULT 'queued'
                 CHECK (state IN ('queued','running','succeeded','failed','cancelled')),
    attempts     INTEGER NOT NULL DEFAULT 0,
    next_run_at  INTEGER NOT NULL DEFAULT 0,
    result       TEXT NOT NULL DEFAULT '',
    error        TEXT NOT NULL DEFAULT '',
    created_at   INTEGER NOT NULL,
    updated_at   INTEGER NOT NULL,
    finished_at  INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_task_work_items_task ON task_work_items(task_id, id);
`

// schemaV33 removes retired file-scan tasks. The file-existence pass is now
// an in-memory maintenance job, so its persisted rows would otherwise linger
// as orphaned history in the task center.
const schemaV33 = `
DELETE FROM task_work_items WHERE task_id IN (SELECT id FROM tasks WHERE type = 'file_scan');
DELETE FROM task_attempts WHERE task_id IN (SELECT id FROM tasks WHERE type = 'file_scan');
DELETE FROM tasks WHERE type = 'file_scan';
`

// schemaV34 removes retired content-scan tasks and their attempt history.
const schemaV34 = `
DELETE FROM task_work_items WHERE task_id IN (SELECT id FROM tasks WHERE type = 'content_scan');
DELETE FROM task_attempts WHERE task_id IN (SELECT id FROM tasks WHERE type = 'content_scan');
DELETE FROM tasks WHERE type = 'content_scan';
`

// schemaV35 removes retired highlight tasks and their attempt history.
const schemaV35 = `
DELETE FROM task_work_items WHERE task_id IN (SELECT id FROM tasks WHERE type = 'highlight');
DELETE FROM task_attempts WHERE task_id IN (SELECT id FROM tasks WHERE type = 'highlight');
DELETE FROM tasks WHERE type = 'highlight';
`

// schemaV36 stores the JavDB extension snapshot and its pending-work queue.
// Snapshots retain the last successful rating when a refresh fails, while the
// job row is deliberately separate: retrying a failed fetch must not erase what
// the detail page can already show. Comments are a small ordered snapshot (at
// most five rows), so replacing them per successful fetch is simpler than
// versioning individual reviews.
const schemaV36 = `
CREATE TABLE IF NOT EXISTS javdb_snapshots (
    video_id          INTEGER PRIMARY KEY,
    code              TEXT NOT NULL DEFAULT '',
    rating            REAL NOT NULL DEFAULT 0,
    rating_count      INTEGER NOT NULL DEFAULT 0,
    rating_synced_at  INTEGER NOT NULL DEFAULT 0,
    comments_status   TEXT NOT NULL DEFAULT 'pending',
    comments_synced_at INTEGER NOT NULL DEFAULT 0,
    candidates_checked INTEGER NOT NULL DEFAULT 0,
    llm_used          INTEGER NOT NULL DEFAULT 0,
    llm_fallback      INTEGER NOT NULL DEFAULT 0,
    updated_at        INTEGER NOT NULL,
    FOREIGN KEY (video_id) REFERENCES videos(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS javdb_comments (
    video_id      INTEGER NOT NULL,
    position      INTEGER NOT NULL,
    author        TEXT NOT NULL DEFAULT '',
    content       TEXT NOT NULL,
    useful_count  INTEGER NOT NULL DEFAULT 0,
    posted_at     TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (video_id, position),
    FOREIGN KEY (video_id) REFERENCES videos(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_javdb_comments_video ON javdb_comments(video_id, position);

CREATE TABLE IF NOT EXISTS javdb_sync_jobs (
    video_id          INTEGER PRIMARY KEY,
    task_id           INTEGER NOT NULL DEFAULT 0,
    code              TEXT NOT NULL DEFAULT '',
    status            TEXT NOT NULL DEFAULT 'waiting',
    active            INTEGER NOT NULL DEFAULT 1,
    result_json       TEXT NOT NULL DEFAULT '',
    candidates_checked INTEGER NOT NULL DEFAULT 0,
    error_code        TEXT NOT NULL DEFAULT '',
    last_error        TEXT NOT NULL DEFAULT '',
    requested_at      INTEGER NOT NULL,
    updated_at        INTEGER NOT NULL,
    FOREIGN KEY (video_id) REFERENCES videos(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_javdb_sync_jobs_task ON javdb_sync_jobs(task_id);
CREATE INDEX IF NOT EXISTS idx_javdb_sync_jobs_pending ON javdb_sync_jobs(active, status, video_id);
`

// schemaV36TaskStates rebuilds the two tables whose CHECK constraints predate
// the waiting phase used while a task is parked on the browser extension.
const schemaV36TaskStates = `
DROP INDEX IF EXISTS idx_tasks_queue;
DROP INDEX IF EXISTS idx_tasks_video;
DROP INDEX IF EXISTS idx_tasks_state;
DROP INDEX IF EXISTS idx_tasks_updated;
DROP INDEX IF EXISTS idx_tasks_batch;
DROP INDEX IF EXISTS idx_tasks_dedupe;
ALTER TABLE tasks RENAME TO tasks_v35;
CREATE TABLE tasks (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    type            TEXT NOT NULL,
    title           TEXT NOT NULL,
    description     TEXT NOT NULL DEFAULT '',
    subject_kind    TEXT NOT NULL DEFAULT '',
    subject_id      TEXT NOT NULL DEFAULT '',
    subject_title   TEXT NOT NULL DEFAULT '',
    video_id        INTEGER NOT NULL DEFAULT 0,
    trigger         TEXT NOT NULL DEFAULT 'manual',
    priority        INTEGER NOT NULL DEFAULT 50,
    executor        TEXT NOT NULL DEFAULT '',
    state           TEXT NOT NULL DEFAULT 'queued'
                    CHECK (state IN ('queued','running','waiting','paused','cancelling','finished')),
    outcome         TEXT NOT NULL DEFAULT ''
                    CHECK (outcome IN ('','succeeded','partial','failed','cancelled')),
    progress_done   INTEGER NOT NULL DEFAULT 0,
    progress_total  INTEGER NOT NULL DEFAULT 0,
    progress_failed INTEGER NOT NULL DEFAULT 0,
    progress_unit   TEXT NOT NULL DEFAULT '',
    current_step    TEXT NOT NULL DEFAULT '',
    message         TEXT NOT NULL DEFAULT '',
    error_code      TEXT NOT NULL DEFAULT '',
    error           TEXT NOT NULL DEFAULT '',
    attempts        INTEGER NOT NULL DEFAULT 0,
    max_attempts    INTEGER NOT NULL DEFAULT 3,
    worker_token    TEXT NOT NULL DEFAULT '',
    lease_until     INTEGER NOT NULL DEFAULT 0,
    next_attempt_at INTEGER NOT NULL DEFAULT 0,
    started_at      INTEGER NOT NULL DEFAULT 0,
    finished_at     INTEGER NOT NULL DEFAULT 0,
    created_at      INTEGER NOT NULL,
    updated_at      INTEGER NOT NULL,
    batch_id        TEXT NOT NULL DEFAULT '',
    retry_of        INTEGER NOT NULL DEFAULT 0,
    dedupe_key      TEXT NOT NULL DEFAULT '',
    payload         TEXT NOT NULL DEFAULT '{}',
    version         INTEGER NOT NULL DEFAULT 1
);
INSERT INTO tasks (
    id, type, title, description, subject_kind, subject_id, subject_title,
    video_id, trigger, priority, executor, state, outcome,
    progress_done, progress_total, progress_failed, progress_unit, current_step, message,
    error_code, error, attempts, max_attempts, worker_token, lease_until,
    next_attempt_at, started_at, finished_at, created_at, updated_at,
    batch_id, retry_of, dedupe_key, payload, version
) SELECT
    id, type, title, description, subject_kind, subject_id, subject_title,
    video_id, trigger, priority, executor, state, outcome,
    progress_done, progress_total, progress_failed, progress_unit, current_step, message,
    error_code, error, attempts, max_attempts, worker_token, lease_until,
    next_attempt_at, started_at, finished_at, created_at, updated_at,
    batch_id, retry_of, dedupe_key, payload, version
FROM tasks_v35;
DROP TABLE tasks_v35;
CREATE INDEX IF NOT EXISTS idx_tasks_queue ON tasks(type, state, next_attempt_at, priority DESC, created_at);
CREATE INDEX IF NOT EXISTS idx_tasks_video ON tasks(video_id, updated_at DESC);
CREATE INDEX IF NOT EXISTS idx_tasks_state ON tasks(state, updated_at DESC);
CREATE INDEX IF NOT EXISTS idx_tasks_updated ON tasks(updated_at DESC, id DESC);
CREATE INDEX IF NOT EXISTS idx_tasks_batch ON tasks(batch_id);
CREATE INDEX IF NOT EXISTS idx_tasks_dedupe ON tasks(dedupe_key, state);

DROP INDEX IF EXISTS idx_task_attempts_task;
ALTER TABLE task_attempts RENAME TO task_attempts_v35;
CREATE TABLE task_attempts (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    task_id      INTEGER NOT NULL,
    number       INTEGER NOT NULL,
    worker_token TEXT NOT NULL DEFAULT '',
    state        TEXT NOT NULL DEFAULT 'running'
                 CHECK (state IN ('running','waiting','succeeded','partial','failed','retryable','interrupted','cancelled')),
    error_code   TEXT NOT NULL DEFAULT '',
    error        TEXT NOT NULL DEFAULT '',
    message      TEXT NOT NULL DEFAULT '',
    started_at   INTEGER NOT NULL,
    finished_at  INTEGER NOT NULL DEFAULT 0
);
INSERT INTO task_attempts (
    id, task_id, number, worker_token, state, error_code, error, message, started_at, finished_at
) SELECT id, task_id, number, worker_token, state, error_code, error, message, started_at, finished_at
FROM task_attempts_v35;
DROP TABLE task_attempts_v35;
CREATE INDEX IF NOT EXISTS idx_task_attempts_task ON task_attempts(task_id, number DESC);
`

// userVersion reads PRAGMA user_version.
func userVersion(db *sql.DB) (int, error) {
	var v int
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil {
		return 0, fmt.Errorf("read user_version: %w", err)
	}
	return v, nil
}

// setUserVersion writes PRAGMA user_version.
func setUserVersion(db *sql.DB, v int) error {
	if _, err := db.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, v)); err != nil {
		return fmt.Errorf("write user_version %d: %w", v, err)
	}
	return nil
}

// tableExists reports whether a table is present. Migrations that resurrect or
// retire an old feature need it because a fresh database never created the
// table, while an upgraded one still has it.
func tableExists(db *sql.DB, table string) (bool, error) {
	var n int
	if err := db.QueryRow(
		`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?`, table,
	).Scan(&n); err != nil {
		return false, fmt.Errorf("check table %s: %w", table, err)
	}
	return n > 0, nil
}

// columnExists reports whether a table already has the named column. It is the
// read-only half of addColumnIfMissing, used when a migration must branch on an
// old install's actual shape.
func columnExists(db *sql.DB, table, column string) (bool, error) {
	rows, err := db.Query(`PRAGMA table_info(` + table + `)`)
	if err != nil {
		return false, fmt.Errorf("inspect columns of %s: %w", table, err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var cid, notNull, pk int
		var name, ctype string
		var dflt any
		if err := rows.Scan(&cid, &name, &ctype, &notNull, &dflt, &pk); err != nil {
			return false, fmt.Errorf("scan column info of %s: %w", table, err)
		}
		if name == column {
			return true, nil
		}
	}
	return false, rows.Err()
}

// rowsQuerier is the subset of *sql.Tx / *sql.DB used by the migration readers,
// so a backfill can run inside the transaction that will write its result.
type rowsQuerier interface {
	Query(query string, args ...any) (*sql.Rows, error)
}

// mosaicRestoredGroupVideoIDs collects the favorites visible in the retired
// 马赛克破解 group: direct members plus, when the old schema still has the
// parent_id column, every descendant group's members. The group feature is
// being removed, so this is the one place that still understands its schema.
func mosaicRestoredGroupVideoIDs(q rowsQuerier, withParent bool) ([]int64, error) {
	query := `SELECT DISTINCT m.video_id
		FROM video_group_members m
		JOIN video_groups g ON g.id = m.group_id
		WHERE TRIM(g.name) = ?`
	if withParent {
		query = `WITH RECURSIVE tree(id) AS (
			SELECT id FROM video_groups WHERE TRIM(name) = ?
			UNION ALL
			SELECT g.id FROM video_groups g JOIN tree t ON g.parent_id = t.id
		)
		SELECT DISTINCT m.video_id
		FROM video_group_members m
		JOIN tree t ON t.id = m.group_id`
	}
	rows, err := q.Query(query, "马赛克破解")
	if err != nil {
		return nil, fmt.Errorf("query restored group members: %w", err)
	}
	defer func() { _ = rows.Close() }()

	ids := make([]int64, 0)
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan restored group member: %w", err)
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// addColumnIfMissing runs an ALTER TABLE ADD COLUMN only when the target table
// does not already have the named column. SQLite has no "ADD COLUMN IF NOT
// EXISTS", so we introspect PRAGMA table_info instead.
func addColumnIfMissing(db *sql.DB, table, column, alterSQL string) error {
	rows, err := db.Query(`PRAGMA table_info(` + table + `)`)
	if err != nil {
		return fmt.Errorf("inspect columns: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var cid, notNull, pk int
		var name, ctype string
		var dflt any
		if err := rows.Scan(&cid, &name, &ctype, &notNull, &dflt, &pk); err != nil {
			return fmt.Errorf("scan column info: %w", err)
		}
		if name == column {
			return nil // already present
		}
	}
	if _, err := db.Exec(alterSQL); err != nil {
		return fmt.Errorf("alter table %s add column %s: %w", table, column, err)
	}
	return nil
}

// schemaV17 removes the Actor domain (演员) — the face-recognition feature that
// was dropped once metadata scraping covered cast info. It drops every table
// the feature created across v7–v9 and clears its concurrency preference. The
// tables are self-contained (no FKs into videos), so no media row is affected.
const schemaV17 = `
DROP TABLE IF EXISTS face_recognize_history_matches;
DROP TABLE IF EXISTS face_recognize_history_faces;
DROP TABLE IF EXISTS face_recognize_history;
DROP TABLE IF EXISTS faces;
DROP TABLE IF EXISTS face_scan_matches;
DROP TABLE IF EXISTS face_scan_run_faces;
DROP TABLE IF EXISTS face_scan_runs;
DROP TABLE IF EXISTS unknown_faces;
DROP TABLE IF EXISTS actor_candidates;
DROP TABLE IF EXISTS video_faces;
DROP TABLE IF EXISTS video_actors;
DROP TABLE IF EXISTS actors;
DELETE FROM settings WHERE key = 'actor_concurrency';
`

// schemaV18 stores actor alias merges (演员合并): the same performer scraped
// under two stage names. Each row maps one scraped name (alias) to the
// canonical name it should be shown as. The actor list itself stays derived
// from video_jav.actors_json, so merging is a pure read-time reinterpretation
// and needs no backfill. Names are matched exactly, like the cast lookups.
const schemaV18 = `
CREATE TABLE IF NOT EXISTS actor_aliases (
    alias      TEXT PRIMARY KEY,
    canonical  TEXT NOT NULL,
    created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_actor_aliases_canonical ON actor_aliases(canonical);
`

// schemaV20 stores the 查重 dismissals. One row per duplicate group the user
// chose to keep as-is ("保留两者"), keyed by the group's 番号 + part marker.
// video_ids holds the group's member ids at dismissal time (ascending, comma
// separated): the prompt comes back when the membership changes, so a newly
// added copy of the same work is still surfaced instead of silently inheriting
// an old dismissal. Nothing needs backfilling — the groups are derived at read
// time from video_jav.code, and the part marker from the file names.
const schemaV20 = `
CREATE TABLE IF NOT EXISTS jav_duplicate_ignores (
    dup_key    TEXT PRIMARY KEY,
    video_ids  TEXT NOT NULL,
    created_at INTEGER NOT NULL
);
`

// javScrapeTasksSchema is the canonical column list of jav_scrape_tasks, held
// in one place so the v21 rebuild cannot drift from the table it replaces.
// schemaV14 keeps its own literal copy on purpose: editing a migration constant
// that has already been applied changes nothing for existing installs, which is
// exactly the mistake v21 exists to repair.
const javScrapeTasksSchema = `(
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    video_id      INTEGER NOT NULL UNIQUE,
    status        TEXT NOT NULL DEFAULT 'queued',
    force         INTEGER NOT NULL DEFAULT 0,
    attempts      INTEGER NOT NULL DEFAULT 0,
    max_attempts  INTEGER NOT NULL DEFAULT 4,
    next_retry_at INTEGER,
    lease_token   TEXT,
    lease_until   INTEGER,
    error_code    TEXT NOT NULL DEFAULT '',
    last_error    TEXT NOT NULL DEFAULT '',
    error_at      INTEGER,
    created_at    INTEGER NOT NULL,
    updated_at    INTEGER NOT NULL,
    started_at    INTEGER,
    finished_at   INTEGER,
    FOREIGN KEY (video_id) REFERENCES videos(id) ON DELETE CASCADE
)`

// schemaV21 rebuilds jav_scrape_tasks so the stored max_attempts DEFAULT matches
// schemaV14's constant again (v15 changed the constant, which existing tables
// ignore), then repairs the rows the stale default already affected.
//
// The retry budget is what makes this more than cosmetic: ClaimTask only claims
// a task while attempts < max_attempts, so a task created with DEFAULT 3 whose
// third attempt failed could never be claimed again, while the recovery scan
// kept re-enqueueing it as retryable — a permanent queue entry that never made
// progress. Raising the old rows to 4 gives them the retry v15 intended, and
// any row already at its limit is normalised to a terminal status so it stops
// masquerading as pending work.
//
// The leading CREATE TABLE IF NOT EXISTS makes the step self-sufficient: a
// database stamped past v14 without the table would otherwise fail the INSERT
// and leave the app unable to start.
const schemaV21 = `
DROP TABLE IF EXISTS jav_scrape_tasks_v21;
CREATE TABLE IF NOT EXISTS jav_scrape_tasks ` + javScrapeTasksSchema + `;
CREATE TABLE jav_scrape_tasks_v21 ` + javScrapeTasksSchema + `;
INSERT INTO jav_scrape_tasks_v21 (id, video_id, status, force, attempts, max_attempts, next_retry_at, lease_token, lease_until, error_code, last_error, error_at, created_at, updated_at, started_at, finished_at)
    SELECT id, video_id, status, force, attempts, max_attempts, next_retry_at, lease_token, lease_until, error_code, last_error, error_at, created_at, updated_at, started_at, finished_at FROM jav_scrape_tasks;
DROP TABLE jav_scrape_tasks;
ALTER TABLE jav_scrape_tasks_v21 RENAME TO jav_scrape_tasks;
CREATE INDEX IF NOT EXISTS idx_jav_scrape_tasks_status ON jav_scrape_tasks(status);
CREATE INDEX IF NOT EXISTS idx_jav_scrape_tasks_retry ON jav_scrape_tasks(next_retry_at);
CREATE INDEX IF NOT EXISTS idx_jav_scrape_tasks_lease ON jav_scrape_tasks(lease_until);
UPDATE jav_scrape_tasks SET max_attempts=4 WHERE max_attempts < 4;
UPDATE jav_scrape_tasks SET status='failed', next_retry_at=NULL, lease_token=NULL, lease_until=NULL
    WHERE status='retryable' AND attempts >= max_attempts;
`

// schemaV22 stores the dismissals for content duplicates (内容重复): the user has
// seen that several favorites hold byte-identical files and chose to keep them
// all. The shape mirrors jav_duplicate_ignores on purpose — the same
// "member set changed means the decision expired" semantics apply — but the
// table is separate so each domain owns its own cleanup rules.
//
// dup_key is the content fingerprint the group was formed around, and video_ids
// is the ascending id list of its members at the moment of the dismissal.
const schemaV22 = `
CREATE TABLE IF NOT EXISTS content_duplicate_ignores (
    dup_key    TEXT PRIMARY KEY,
    video_ids  TEXT NOT NULL,
    created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_videos_content_hash ON videos(content_hash);
`

// schemaV23 stores actor profiles (演员档案) and their backfill queue.
//
// actor_profiles is keyed by the scraped actor name — the same string that
// appears in video_jav.actors_json and that the actor index aggregates on — so
// a profile can never point at a name the library does not show. star_id is the
// provider's stable performer id; it is what lets a second scrape of the same
// performer land on the same row after a stage-name change. avatar_path is a
// data-dir-relative path (avatars/<star_id>.jpg), mirroring covers/jav/<id>.jpg.
//
// actor_fill_tasks is one row per actor name that the backfill run has to
// resolve. It is deliberately separate from actor_profiles: a name with a
// terminal failure (not found, no matching performer) must stay recorded so the
// run does not retry it forever on every start.
// schemaV38 stores the cached hover / long-press preview of a local favorite.
// media_path is relative to the data dir (previews/pv-<id>.mp4); source_size
// and source_mtime are the fingerprint that invalidates the row when the source
// file changes. No ON DELETE CASCADE is relied on because SQLite foreign keys
// are not enabled on this connection — permanent deletion removes the row in
// the same transaction as the favorite.
const schemaV38 = `
CREATE TABLE IF NOT EXISTS video_previews (
    video_id      INTEGER PRIMARY KEY REFERENCES videos(id) ON DELETE CASCADE,
    media_path    TEXT    NOT NULL,
    source_size   INTEGER NOT NULL DEFAULT 0,
    source_mtime  INTEGER NOT NULL DEFAULT 0,
    bytes         INTEGER NOT NULL DEFAULT 0,
    status        TEXT    NOT NULL DEFAULT 'ready',
    error         TEXT    NOT NULL DEFAULT '',
    updated_at    INTEGER NOT NULL
);
`

const schemaV23 = `
CREATE TABLE IF NOT EXISTS actor_profiles (
    name              TEXT PRIMARY KEY,
    provider          TEXT NOT NULL DEFAULT '',
    star_id           TEXT NOT NULL DEFAULT '',
    avatar_url        TEXT NOT NULL DEFAULT '',
    avatar_path       TEXT NOT NULL DEFAULT '',
    birthday          TEXT NOT NULL DEFAULT '',
    height_cm         INTEGER,
    bust_cm           INTEGER,
    cup               TEXT NOT NULL DEFAULT '',
    waist_cm          INTEGER,
    hip_cm            INTEGER,
    blood_type        TEXT NOT NULL DEFAULT '',
    hometown          TEXT NOT NULL DEFAULT '',
    hobby             TEXT NOT NULL DEFAULT '',
    movie_count       INTEGER,
    last_release_unix INTEGER,
    aliases_json      TEXT NOT NULL DEFAULT '[]',
    fetched_at        INTEGER,
    created_at        INTEGER NOT NULL,
    updated_at        INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_actor_profiles_star ON actor_profiles(star_id);

CREATE TABLE IF NOT EXISTS actor_fill_tasks (
    name          TEXT PRIMARY KEY,
    status        TEXT NOT NULL DEFAULT 'queued',
    attempts      INTEGER NOT NULL DEFAULT 0,
    max_attempts  INTEGER NOT NULL DEFAULT 3,
    error_code    TEXT NOT NULL DEFAULT '',
    last_error    TEXT NOT NULL DEFAULT '',
    next_retry_at INTEGER,
    created_at    INTEGER NOT NULL,
    updated_at    INTEGER NOT NULL,
    finished_at   INTEGER
);
CREATE INDEX IF NOT EXISTS idx_actor_fill_tasks_status ON actor_fill_tasks(status);
CREATE INDEX IF NOT EXISTS idx_actor_fill_tasks_retry ON actor_fill_tasks(next_retry_at);
`

// schemaV40Subtitles stores per-favorite subtitle results and progress.
// No foreign key on purpose (foreign_keys is off in this database): the video
// deletion paths remove the generated subtitle files and row explicitly.
const schemaV40Subtitles = `
CREATE TABLE IF NOT EXISTS video_subtitles (
    video_id           INTEGER PRIMARY KEY,
    status             TEXT NOT NULL DEFAULT 'queued',
    language           TEXT NOT NULL DEFAULT 'ja',
    has_ja             INTEGER NOT NULL DEFAULT 0,
    has_zh             INTEGER NOT NULL DEFAULT 0,
    duration_ms        INTEGER NOT NULL DEFAULT 0,
    segment_count      INTEGER NOT NULL DEFAULT 0,
    ja_file            TEXT NOT NULL DEFAULT '',
    zh_file            TEXT NOT NULL DEFAULT '',
    sidecar_files_json TEXT NOT NULL DEFAULT '[]',
    source_size        INTEGER NOT NULL DEFAULT 0,
    source_mtime       INTEGER NOT NULL DEFAULT 0,
    asr_model          TEXT NOT NULL DEFAULT '',
    asr_version        TEXT NOT NULL DEFAULT '',
    llm_model          TEXT NOT NULL DEFAULT '',
    prompt_version     TEXT NOT NULL DEFAULT '',
    progress           REAL NOT NULL DEFAULT 0,
    step               TEXT NOT NULL DEFAULT '',
    message            TEXT NOT NULL DEFAULT '',
    error              TEXT NOT NULL DEFAULT '',
    created_at         INTEGER NOT NULL,
    updated_at         INTEGER NOT NULL,
    finished_at        INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_video_subtitles_status ON video_subtitles(status);
`

// schemaV41BackupRuns stores the local history of restic backup attempts for
// 设置 → 备份. Snapshot payloads and retention live in the restic repository on
// Cloudflare R2; this table is only the local attempt log (progress is in the
// task kernel while a run is active). error_code carries the classified
// failure (network/auth/bucket/...) so the page can distinguish an offline
// target from a permissions error.
const schemaV41BackupRuns = `
CREATE TABLE IF NOT EXISTS backup_runs (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    snapshot_id   TEXT NOT NULL DEFAULT '',
    trigger       TEXT NOT NULL DEFAULT 'manual',
    status        TEXT NOT NULL DEFAULT 'running'
                  CHECK (status IN ('running','succeeded','failed','cancelled')),
    started_at    INTEGER NOT NULL,
    finished_at   INTEGER NOT NULL DEFAULT 0,
    added_bytes   INTEGER NOT NULL DEFAULT 0,
    file_count    INTEGER NOT NULL DEFAULT 0,
    error_code    TEXT NOT NULL DEFAULT '',
    error         TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_backup_runs_started ON backup_runs(started_at DESC, id DESC);
`

// schemaV39Playlists stores custom playlists and their video memberships.
// Names are unique with NOCASE so SQLite also protects the rule if two writers
// race past the service check. added_at is the unix-milli time a video joined
// the playlist; reads order newest first. There is no foreign key on purpose
// (this database does not enable foreign_keys), so both playlist deletion and
// permanent video deletion explicitly remove the membership rows.
const schemaV39Playlists = `
CREATE TABLE IF NOT EXISTS playlists (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    name       TEXT NOT NULL,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_playlists_name ON playlists(name COLLATE NOCASE);
CREATE TABLE IF NOT EXISTS playlist_videos (
    playlist_id INTEGER NOT NULL,
    video_id    INTEGER NOT NULL,
    added_at    INTEGER NOT NULL,
    PRIMARY KEY (playlist_id, video_id)
);
CREATE INDEX IF NOT EXISTS idx_playlist_videos_video ON playlist_videos(video_id);
CREATE INDEX IF NOT EXISTS idx_playlist_videos_added ON playlist_videos(playlist_id, added_at DESC, video_id DESC);
`
