package backup

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"muse-app/backend/database"
)

func TestPrepareStagingBuildsScopedSanitizedSnapshot(t *testing.T) {
	_, db, dataDir := newTestService(t)
	seedLibrary(t, dataDir, db)
	staging := filepath.Join(t.TempDir(), "staging")

	m, err := prepareStaging(context.Background(), dataDir, db, staging, config{
		DeviceID:   "device-1",
		DeviceName: "DESKTOP-TEST",
	}, "schedule", 123456)
	if err != nil {
		t.Fatalf("prepareStaging: %v", err)
	}
	if m.Format != FormatVersion {
		t.Errorf("format = %q, want %q", m.Format, FormatVersion)
	}
	if m.SchemaVersion != database.RequiredSchemaVersion() {
		t.Errorf("schemaVersion = %d, want %d", m.SchemaVersion, database.RequiredSchemaVersion())
	}
	if m.CreatedAt != 123456 || m.DeviceName != "DESKTOP-TEST" || m.Kind != "schedule" {
		t.Errorf("manifest metadata = %+v", m)
	}

	gotPaths := make([]string, 0, len(m.Files))
	for _, f := range m.Files {
		gotPaths = append(gotPaths, f.Path)
	}
	wantPaths := []string{
		"app.db",
		"avatars/a1.jpg",
		"covers/jav/1.jpg",
		"highlights/h-1.jpg",
		"subtitles/1/meta.json",
		"subtitles/1/zh.ass",
		"subtitles/1/zh.srt",
		"subtitles/1/zh.vtt",
	}
	if !reflect.DeepEqual(gotPaths, wantPaths) {
		t.Errorf("manifest files = %v, want %v", gotPaths, wantPaths)
	}
	if m.Totals.Files != len(wantPaths) {
		t.Errorf("totals.files = %d, want %d", m.Totals.Files, len(wantPaths))
	}

	// Every staged asset is present and every out-of-scope file is absent.
	for _, rel := range wantPaths {
		if _, err := os.Stat(filepath.Join(staging, filepath.FromSlash(rel))); err != nil {
			t.Errorf("staged file %s missing: %v", rel, err)
		}
	}
	for _, rel := range []string{
		"covers/jav/999.jpg",
		"thumbnails/1.jpg",
		"previews/pv-1.mp4",
		"subtitles/1/asr/chunk-000.json",
		"subtitles/1/llm/polish-000.json",
		"subtitles/models/large-v3-turbo/model.bin",
	} {
		if _, err := os.Stat(filepath.Join(staging, filepath.FromSlash(rel))); err == nil {
			t.Errorf("out-of-scope file %s was staged", rel)
		}
	}

	// Manifest.json exists and lists app.db first with the snapshot hash.
	if _, err := os.Stat(filepath.Join(staging, "manifest.json")); err != nil {
		t.Fatalf("manifest.json missing: %v", err)
	}
	if m.Files[0].Path != "app.db" || m.Files[0].Kind != kindDatabase {
		t.Errorf("app.db entry = %+v", m.Files[0])
	}
	if m.Files[0].Size <= 0 || m.Files[0].SHA256 == "" {
		t.Errorf("app.db entry incomplete: %+v", m.Files[0])
	}

	// The staged DB copy is sanitized; the live DB still keeps its secrets.
	snap, err := sql.Open(database.DriverName, filepath.Join(staging, "app.db"))
	if err != nil {
		t.Fatalf("open snapshot: %v", err)
	}
	for _, key := range []string{"llm_api_key_dpapi", "lan_access_key", "extension_pairing_token"} {
		var n int
		if err := snap.QueryRow(`SELECT COUNT(*) FROM settings WHERE key = ?`, key).Scan(&n); err != nil {
			t.Fatalf("query snapshot setting: %v", err)
		}
		if n != 0 {
			t.Errorf("snapshot still contains settings key %q", key)
		}
	}
	var passwordEnc string
	if err := snap.QueryRow(`SELECT password_enc FROM cloud_connections LIMIT 1`).Scan(&passwordEnc); err != nil {
		t.Fatalf("query snapshot cloud connection: %v", err)
	}
	if passwordEnc != "" {
		t.Errorf("snapshot cloud password_enc = %q, want empty", passwordEnc)
	}
	_ = snap.Close()
	var liveSecret string
	if err := db.QueryRow(`SELECT value FROM settings WHERE key = 'llm_api_key_dpapi'`).Scan(&liveSecret); err != nil || liveSecret != "protected-key" {
		t.Errorf("live DB secret changed: value=%q err=%v", liveSecret, err)
	}
}

func TestCleanRelUnderRejectsTraversal(t *testing.T) {
	cases := []struct {
		raw, prefix string
		want        string
		ok          bool
	}{
		{"covers/jav/1.jpg", "covers/jav", "covers/jav/1.jpg", true},
		{"covers\\jav\\1.jpg", "covers/jav", "covers/jav/1.jpg", true},
		{"./covers/jav/./1.jpg", "covers/jav", "covers/jav/1.jpg", true},
		{"../covers/jav/1.jpg", "covers/jav", "", false},
		{"covers/jav/../../secret.txt", "covers/jav", "", false},
		{"/covers/jav/1.jpg", "covers/jav", "", false},
		{"C:/covers/jav/1.jpg", "covers/jav", "", false},
		{"thumbnails/1.jpg", "covers/jav", "", false},
		{"", "covers/jav", "", false},
	}
	for _, tc := range cases {
		got, ok := cleanRelUnder(tc.raw, tc.prefix)
		if ok != tc.ok || got != tc.want {
			t.Errorf("cleanRelUnder(%q, %q) = %q,%v want %q,%v", tc.raw, tc.prefix, got, ok, tc.want, tc.ok)
		}
	}
}

func TestScopeSummaryMatchesReferencedFiles(t *testing.T) {
	_, db, dataDir := newTestService(t)
	seedLibrary(t, dataDir, db)
	cats, err := scopeSummary(dataDir, db)
	if err != nil {
		t.Fatalf("scopeSummary: %v", err)
	}
	byKey := map[string]ScopeCategory{}
	for _, c := range cats {
		byKey[c.Key] = c
	}
	if byKey[kindCover].Count != 1 || byKey[kindCover].Bytes != int64(len("cover-bytes")) {
		t.Errorf("covers summary = %+v", byKey[kindCover])
	}
	if byKey[kindSubtitle].Count != 4 {
		t.Errorf("subtitles count = %d, want 4", byKey[kindSubtitle].Count)
	}
	if byKey[kindAvatar].Count != 1 || byKey[kindHighlight].Count != 1 {
		t.Errorf("avatar/highlight summary = %+v / %+v", byKey[kindAvatar], byKey[kindHighlight])
	}
	if byKey[kindDatabase].Bytes <= 0 {
		t.Errorf("db summary = %+v", byKey[kindDatabase])
	}
	for _, want := range []string{kindDatabase, kindSubtitle, kindCover, kindAvatar, kindHighlight} {
		if _, ok := byKey[want]; !ok {
			t.Errorf("scope summary missing category %q", want)
		}
	}
}

func TestMakeDatabaseSnapshotProducesHealthyConsistentCopy(t *testing.T) {
	_, db, dataDir := newTestService(t)
	seedLibrary(t, dataDir, db)
	version, err := makeDatabaseSnapshot(db, filepath.Join(t.TempDir(), "snap.db"))
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if version != database.RequiredSchemaVersion() {
		t.Errorf("version = %d, want %d", version, database.RequiredSchemaVersion())
	}
}
