package database

import (
	"os"
	"path/filepath"
	"testing"
)

func TestOpenReadOnlyQueriesWithoutWriting(t *testing.T) {
	dir := t.TempDir()
	db, _, err := Open(dir)
	if err != nil {
		t.Fatalf("open writable database: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close writable database: %v", err)
	}

	ro, err := OpenReadOnly(filepath.Join(dir, "app.db"))
	if err != nil {
		t.Fatalf("open read-only database: %v", err)
	}
	t.Cleanup(func() { _ = ro.Close() })

	var tables int
	if err := ro.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='videos'`).Scan(&tables); err != nil {
		t.Fatalf("query schema: %v", err)
	}
	if tables != 1 {
		t.Fatalf("videos table count = %d, want 1", tables)
	}
	if _, err := ro.Exec(`CREATE TABLE should_not_exist (id INTEGER)`); err == nil {
		t.Fatal("read-only handle accepted a write")
	}
}

func TestOpenReadOnlyMissingDatabase(t *testing.T) {
	if _, err := OpenReadOnly(filepath.Join(t.TempDir(), "missing.db")); err == nil {
		t.Fatal("expected a missing database error")
	}
}

func TestOpenReadOnlyHandlesSpaces(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Muse Data")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("create data directory: %v", err)
	}
	db, _, err := Open(dir)
	if err != nil {
		t.Fatalf("open writable database: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close writable database: %v", err)
	}
	ro, err := OpenReadOnly(filepath.Join(dir, "app.db"))
	if err != nil {
		t.Fatalf("open read-only database with spaces: %v", err)
	}
	_ = ro.Close()
}
