// Package database owns the SQLite database lifecycle for Muse.
package database

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite"
)

const DriverName = "sqlite"

// Open opens (creating if needed) the app database inside dataDir and runs any
// pending migrations. The returned MigrationResult tells the caller whether a
// one-off backfill should run (e.g. re-probing metadata for pre-existing rows).
func Open(dataDir string) (*sql.DB, MigrationResult, error) {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, MigrationResult{}, fmt.Errorf("create data dir: %w", err)
	}
	db, err := sql.Open(DriverName, filepath.Join(dataDir, "app.db"))
	if err != nil {
		return nil, MigrationResult{}, fmt.Errorf("open database: %w", err)
	}
	// SQLite allows a single writer: one shared connection avoids SQLITE_BUSY
	// between UI reads and background thumbnail/metadata writes.
	db.SetMaxOpenConns(1)
	for _, pragma := range []string{
		"PRAGMA journal_mode=WAL",
		"PRAGMA busy_timeout=5000",
		"PRAGMA synchronous=NORMAL",
	} {
		if _, err := db.Exec(pragma); err != nil {
			_ = db.Close()
			return nil, MigrationResult{}, fmt.Errorf("apply pragma: %w", err)
		}
	}
	res, err := Migrate(db)
	if err != nil {
		_ = db.Close()
		return nil, MigrationResult{}, err
	}
	return db, res, nil
}

// OpenReadOnly opens an existing database without running migrations. Tools
// that only query the library use this so they can run while the desktop app
// holds the writer connection.
//
// mode=ro is the primary form: it stops SQLite from creating journals or
// writing recovery state. A WAL database can still refuse that open when its
// -shm file is missing (the previous process was killed); the fallback opens
// read-write but sets query_only before any statement runs, so the connection
// can recover the WAL without exposing a write path.
func OpenReadOnly(path string) (*sql.DB, error) {
	if _, err := os.Stat(path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("database not found: %s", path)
		}
		return nil, fmt.Errorf("stat database: %w", err)
	}

	uri := "file:" + filepath.ToSlash(path)
	var lastErr error
	for _, query := range []string{"?mode=ro&_busy_timeout=5000&_query_only=1", "?_busy_timeout=5000&_query_only=1"} {
		db, err := sql.Open(DriverName, uri+query)
		if err != nil {
			lastErr = err
			continue
		}
		db.SetMaxOpenConns(1)
		if err := db.Ping(); err == nil {
			return db, nil
		} else {
			lastErr = err
		}
		_ = db.Close()
	}
	return nil, fmt.Errorf("open database read-only: %s: %w", path, lastErr)
}
