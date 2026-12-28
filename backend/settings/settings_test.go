package settings

import (
	"database/sql"
	"errors"
	"reflect"
	"strings"
	"testing"

	"muse-app/backend/database"
	"muse-app/backend/llm"
	"muse-app/backend/secret"
	"muse-app/backend/windowstate"
)

func newStore(t *testing.T) *Store {
	t.Helper()
	db, err := sql.Open(database.DriverName, "file:"+t.TempDir()+"/app.db")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := database.Migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return New(db)
}

// TestTourSeenDefault verifies a fresh install has not seen the tour.
func TestTourSeenDefault(t *testing.T) {
	s := newStore(t)
	seen, err := s.TourSeen()
	if err != nil {
		t.Fatalf("tour seen: %v", err)
	}
	if seen {
		t.Error("fresh install should not report the tour as seen")
	}
}

// TestHiddenTagsDefaultAndPersistence covers the sidebar shortcut preference:
// a fresh store has no hidden tags, and the list survives a new store over the
// same database (a rebuilt executable must not reset it).
func TestHiddenTagsDefaultAndPersistence(t *testing.T) {
	db, err := sql.Open(database.DriverName, "file:"+t.TempDir()+"/app.db")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := database.Migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	fresh, err := New(db).HiddenTags()
	if err != nil {
		t.Fatalf("read fresh hidden tags: %v", err)
	}
	if len(fresh) != 0 {
		t.Errorf("fresh hidden tags = %v, want empty", fresh)
	}

	if err := New(db).SetHiddenTags([]string{" 剧情 ", "剧情", "", "巨乳"}); err != nil {
		t.Fatalf("set hidden tags: %v", err)
	}
	got, err := New(db).HiddenTags()
	if err != nil {
		t.Fatalf("read hidden tags: %v", err)
	}
	if want := []string{"剧情", "巨乳"}; !reflect.DeepEqual(got, want) {
		t.Errorf("hidden tags = %v, want %v", got, want)
	}

	if err := New(db).SetHiddenTags(nil); err != nil {
		t.Fatalf("clear hidden tags: %v", err)
	}
	cleared, err := New(db).HiddenTags()
	if err != nil {
		t.Fatalf("read cleared hidden tags: %v", err)
	}
	if len(cleared) != 0 {
		t.Errorf("cleared hidden tags = %v, want empty", cleared)
	}
}

// A corrupt value must not break the library: the shortcut simply shows every
// tag again.
func TestHiddenTagsCorruptValueReadsEmpty(t *testing.T) {
	s := newStore(t)
	if err := s.set(keyHiddenTags, "{not json"); err != nil {
		t.Fatalf("seed corrupt value: %v", err)
	}
	got, err := s.HiddenTags()
	if err != nil {
		t.Fatalf("read hidden tags: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("corrupt hidden tags = %v, want empty", got)
	}
}

// TestMarkTourSeenPersists verifies the flag survives a restart: the store is
// rebuilt over the same database, which is what a new app process does.
func TestMarkTourSeenPersists(t *testing.T) {
	db, err := sql.Open(database.DriverName, "file:"+t.TempDir()+"/app.db")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := database.Migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if err := New(db).MarkTourSeen(); err != nil {
		t.Fatalf("mark tour seen: %v", err)
	}
	seen, err := New(db).TourSeen()
	if err != nil {
		t.Fatalf("tour seen: %v", err)
	}
	if !seen {
		t.Error("tour seen flag did not survive a new store")
	}
}

// TestMarkTourSeenIdempotent verifies replays do not corrupt the flag.
func TestMarkTourSeenIdempotent(t *testing.T) {
	s := newStore(t)
	for i := 0; i < 3; i++ {
		if err := s.MarkTourSeen(); err != nil {
			t.Fatalf("mark tour seen (%d): %v", i, err)
		}
	}
	seen, err := s.TourSeen()
	if err != nil {
		t.Fatalf("tour seen: %v", err)
	}
	if !seen {
		t.Error("tour should be seen after repeated marks")
	}
}

// TestServerPortDefault verifies an unset port falls back to the default.
func TestServerPortDefault(t *testing.T) {
	s := newStore(t)
	port, err := s.ServerPort()
	if err != nil {
		t.Fatalf("server port: %v", err)
	}
	if port != DefaultServerPort {
		t.Errorf("default port = %d, want %d", port, DefaultServerPort)
	}
	if DefaultServerPort <= 1023 {
		t.Error("default port should be non-well-known (>1023)")
	}
}

// TestSetAndReadServerPort verifies a configured port round-trips.
func TestSetAndReadServerPort(t *testing.T) {
	s := newStore(t)
	if err := s.SetServerPort(7788); err != nil {
		t.Fatalf("set port: %v", err)
	}
	port, err := s.ServerPort()
	if err != nil {
		t.Fatalf("read port: %v", err)
	}
	if port != 7788 {
		t.Errorf("port = %d, want 7788", port)
	}
}

// TestSetServerPortValidation verifies out-of-range ports are rejected and
// never persisted.
func TestSetServerPortValidation(t *testing.T) {
	s := newStore(t)
	for _, bad := range []int{0, -1, 1024 * 64, 70000} {
		if err := s.SetServerPort(bad); err == nil {
			t.Errorf("SetServerPort(%d) should error", bad)
		}
	}
	// The previous default must be untouched after failed writes.
	port, err := s.ServerPort()
	if err != nil {
		t.Fatalf("read port: %v", err)
	}
	if port != DefaultServerPort {
		t.Errorf("port after rejected writes = %d, want default %d", port, DefaultServerPort)
	}
	// Minimum and maximum bounds are accepted.
	if err := s.SetServerPort(1); err != nil {
		t.Errorf("SetServerPort(1): %v", err)
	}
	if err := s.SetServerPort(65535); err != nil {
		t.Errorf("SetServerPort(65535): %v", err)
	}
}

// TestWindowPlacementRoundTrip verifies the saved geometry survives a restart
// byte for byte, including a negative origin from a monitor left of the primary.
func TestWindowPlacementRoundTrip(t *testing.T) {
	s := newStore(t)
	if _, ok, err := s.WindowPlacement(); err != nil || ok {
		t.Fatalf("unset placement: ok=%v err=%v, want no placement", ok, err)
	}
	want := windowstate.Placement{Left: -1800, Top: 120, Width: 1333, Height: 777, Maximised: true}
	if err := s.SetWindowPlacement(want); err != nil {
		t.Fatalf("set placement: %v", err)
	}
	got, ok, err := s.WindowPlacement()
	if err != nil {
		t.Fatalf("read placement: %v", err)
	}
	if !ok {
		t.Fatal("placement not reported as stored")
	}
	if got != want {
		t.Errorf("placement = %+v, want %+v", got, want)
	}
}

// TestWindowPlacementIgnoresBadValues verifies corrupt or nonsensical stored
// values fall back to the default window instead of moving it somewhere absurd.
func TestWindowPlacementIgnoresBadValues(t *testing.T) {
	s := newStore(t)
	for _, raw := range []string{
		`{"left":`,
		`{"width":0,"height":720}`,
		`{"width":100000,"height":720}`,
	} {
		if err := s.set(keyWindowPlacement, raw); err != nil {
			t.Fatalf("seed placement: %v", err)
		}
		if _, ok, err := s.WindowPlacement(); err != nil || ok {
			t.Errorf("%s: ok=%v err=%v, want no placement", raw, ok, err)
		}
	}
	if err := s.SetWindowPlacement(windowstate.Placement{Width: -5, Height: 600}); err == nil {
		t.Error("SetWindowPlacement accepted an invalid size")
	}
}

func TestScrapeProxyRoundTrip(t *testing.T) {
	s := newStore(t)
	got, err := s.ScrapeProxy()
	if err != nil {
		t.Fatalf("read empty proxy: %v", err)
	}
	if got != "" {
		t.Fatalf("unset proxy = %q, want empty", got)
	}
	if err := s.SetScrapeProxy(" 127.0.0.1:7890 "); err != nil {
		t.Fatalf("set proxy: %v", err)
	}
	got, err = s.ScrapeProxy()
	if err != nil {
		t.Fatalf("read proxy: %v", err)
	}
	if got != "http://127.0.0.1:7890" {
		t.Fatalf("proxy = %q, want canonical http://127.0.0.1:7890", got)
	}
	if err := s.SetScrapeProxy(""); err != nil {
		t.Fatalf("clear proxy: %v", err)
	}
	if got, err = s.ScrapeProxy(); err != nil || got != "" {
		t.Fatalf("proxy after clear = %q err=%v, want empty", got, err)
	}
}

func TestScrapeProxyValidation(t *testing.T) {
	s := newStore(t)
	if err := s.SetScrapeProxy("http://127.0.0.1:7890"); err != nil {
		t.Fatalf("set proxy: %v", err)
	}
	for _, tc := range []struct {
		name string
		in   string
	}{
		{name: "unsupported scheme", in: "ftp://127.0.0.1:21"},
		{name: "missing port", in: "http://127.0.0.1"},
		{name: "port out of range", in: "http://127.0.0.1:70000"},
		{name: "path", in: "http://127.0.0.1:7890/proxy"},
		{name: "newline", in: "http://127.0.0.1:7890\r\nX: y"},
		{name: "too long", in: "http://127.0.0.1:7890/" + strings.Repeat("a", 2048)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := s.SetScrapeProxy(tc.in); err == nil {
				t.Fatalf("SetScrapeProxy(%q) should reject input", tc.in)
			}
		})
	}
	// A rejected write must leave the previous value untouched.
	if got, err := s.ScrapeProxy(); err != nil || got != "http://127.0.0.1:7890" {
		t.Fatalf("proxy after rejected writes = %q err=%v", got, err)
	}
}

func TestSetJavBusCookieValidation(t *testing.T) {
	s := newStore(t)
	for _, tc := range []struct {
		name  string
		input string
	}{
		{name: "empty", input: ""},
		{name: "whitespace", input: " \t\r\n "},
		{name: "carriage return", input: "PHPSESSID=abc\rdef"},
		{name: "line feed", input: "PHPSESSID=abc\ndef"},
		{name: "nul", input: "PHPSESSID=abc\x00def"},
		{name: "too long", input: strings.Repeat("a", maxJavBusCookieLength+1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := s.SetJavBusCookie(tc.input); err == nil {
				t.Fatalf("SetJavBusCookie(%q) should reject input", tc.input)
			}
		})
	}
}

func TestFC2CookieValidation(t *testing.T) {
	s := newStore(t)
	for _, input := range []string{"", "bad\nvalue", "bad\rvalue", "bad\x00value", strings.Repeat("a", maxFC2CookieLength+1)} {
		if err := s.SetFC2Cookie(input); err == nil {
			t.Fatalf("SetFC2Cookie(%q) should reject input", input)
		}
	}
}

func TestFC2CookieStorage(t *testing.T) {
	if err := secret.Available(); err != nil {
		t.Skipf("secure storage is unavailable: %v", err)
	}
	s := newStore(t)
	t.Cleanup(func() { _ = s.ClearFC2Cookie() })
	cookie := " ageVerified=true; fc2cmadb-session=session-value "
	want := strings.TrimSpace(cookie)
	if err := s.SetFC2Cookie(cookie); err != nil {
		t.Fatalf("set FC2 cookie: %v", err)
	}
	has, err := s.HasFC2Cookie()
	if err != nil || !has {
		t.Fatalf("has FC2 cookie=%v err=%v", has, err)
	}
	got, err := s.GetFC2Cookie()
	if err != nil || got != want {
		t.Fatalf("FC2 cookie=%q err=%v want=%q", got, err, want)
	}
	var stored string
	if err := s.db.QueryRow(`SELECT value FROM settings WHERE key = ?`, keyFC2Cookie).Scan(&stored); err != nil {
		t.Fatalf("read stored FC2 setting: %v", err)
	}
	if strings.Contains(stored, want) {
		t.Fatal("database contains FC2 Cookie plaintext")
	}
	if err := s.ClearFC2Cookie(); err != nil {
		t.Fatalf("clear FC2 cookie: %v", err)
	}
	if has, _ := s.HasFC2Cookie(); has {
		t.Fatal("FC2 cookie remains configured after clear")
	}
}

func TestJavBusCookieStorage(t *testing.T) {
	if err := secret.Available(); err != nil {
		t.Skipf("secure storage is unavailable: %v", err)
	}

	s := newStore(t)
	t.Cleanup(func() { _ = s.ClearJavBusCookie() })
	cookie := "  existmag=mag; PHPSESSID=session-value; forum_auth=abc  "
	want := strings.TrimSpace(cookie)
	if err := s.SetJavBusCookie(cookie); err != nil {
		t.Fatalf("set cookie: %v", err)
	}

	has, err := s.HasJavBusCookie()
	if err != nil {
		t.Fatalf("has cookie: %v", err)
	}
	if !has {
		t.Fatal("HasJavBusCookie = false, want true")
	}

	got, err := s.GetJavBusCookie()
	if err != nil {
		t.Fatalf("get cookie: %v", err)
	}
	if got != want {
		t.Fatalf("cookie = %q, want %q", got, want)
	}

	var stored string
	if err := s.db.QueryRow(`SELECT value FROM settings WHERE key = ?`, keyJavBusCookie).Scan(&stored); err != nil {
		t.Fatalf("read stored setting: %v", err)
	}
	if stored == "" {
		t.Fatal("stored protected cookie is empty")
	}
	if strings.Contains(stored, want) {
		t.Fatal("database contains the Cookie plaintext")
	}

	if err := s.ClearJavBusCookie(); err != nil {
		t.Fatalf("clear cookie: %v", err)
	}
	has, err = s.HasJavBusCookie()
	if err != nil {
		t.Fatalf("has cookie after clear: %v", err)
	}
	if has {
		t.Fatal("HasJavBusCookie after clear = true, want false")
	}
	got, err = s.GetJavBusCookie()
	if err != nil {
		t.Fatalf("get cookie after clear: %v", err)
	}
	if got != "" {
		t.Fatalf("cookie after clear = %q, want empty", got)
	}
}

func TestFC2CookieUnsupportedPlatform(t *testing.T) {
	if err := secret.Available(); err == nil {
		t.Skip("secure storage is available on this platform")
	}
	s := newStore(t)
	for name, call := range map[string]func() error{
		"get":   func() error { _, err := s.GetFC2Cookie(); return err },
		"set":   func() error { return s.SetFC2Cookie("ageVerified=true") },
		"has":   func() error { _, err := s.HasFC2Cookie(); return err },
		"clear": s.ClearFC2Cookie,
	} {
		t.Run(name, func(t *testing.T) {
			if err := call(); !errors.Is(err, ErrSecretStorageUnsupported) {
				t.Fatalf("error = %v, want ErrSecretStorageUnsupported", err)
			}
		})
	}
}

func TestJavBusCookieUnsupportedPlatform(t *testing.T) {
	if err := secret.Available(); err == nil {
		t.Skip("secure storage is available on this platform")
	}

	s := newStore(t)
	for name, call := range map[string]func() error{
		"get":   func() error { _, err := s.GetJavBusCookie(); return err },
		"set":   func() error { return s.SetJavBusCookie("PHPSESSID=session") },
		"has":   func() error { _, err := s.HasJavBusCookie(); return err },
		"clear": s.ClearJavBusCookie,
	} {
		t.Run(name, func(t *testing.T) {
			if err := call(); !errors.Is(err, ErrSecretStorageUnsupported) {
				t.Fatalf("error = %v, want ErrSecretStorageUnsupported", err)
			}
		})
	}
}

// TestTrashRetentionDefault verifies an unset preference is reported as
// unconfigured, so the façade can apply its 14-day default.
func TestTrashRetentionDefault(t *testing.T) {
	s := newStore(t)
	days, configured, err := s.TrashRetentionDays()
	if err != nil {
		t.Fatalf("read retention: %v", err)
	}
	if configured || days != 0 {
		t.Errorf("unset retention = (%d, configured=%v), want (0,false)", days, configured)
	}
}

// TestTrashRetentionRoundTrip verifies the configured value survives a restart.
func TestTrashRetentionRoundTrip(t *testing.T) {
	db, err := sql.Open(database.DriverName, "file:"+t.TempDir()+"/app.db")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := database.Migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if err := New(db).SetTrashRetentionDays(30); err != nil {
		t.Fatalf("set retention: %v", err)
	}
	days, configured, err := New(db).TrashRetentionDays()
	if err != nil || !configured || days != 30 {
		t.Fatalf("retention after restart = (%d, configured=%v, err=%v), want (30,true,nil)", days, configured, err)
	}
}

// TestTrashRetentionCorruptValueFallsBack verifies a damaged value is ignored
// instead of failing startup or silently becoming a shorter policy.
func TestTrashRetentionCorruptValueFallsBack(t *testing.T) {
	s := newStore(t)
	if err := s.set(keyTrashRetention, "not-a-number"); err != nil {
		t.Fatalf("write corrupt value: %v", err)
	}
	days, configured, err := s.TrashRetentionDays()
	if err != nil {
		t.Fatalf("read retention: %v", err)
	}
	if configured || days != 0 {
		t.Errorf("corrupt retention = (%d, configured=%v), want unset", days, configured)
	}
}

// TestLLMConfigDefaults verifies an untouched install reports the default
// endpoint/model, translation enabled, and no key — so the settings form can
// render without the user having configured anything.
func TestLLMConfigDefaults(t *testing.T) {
	s := newStore(t)
	cfg, err := s.LLMConfig()
	if err != nil {
		t.Fatalf("llm config: %v", err)
	}
	if cfg.Provider != llm.ProviderDeepSeek {
		t.Fatalf("provider = %q, want DeepSeek default", cfg.Provider)
	}
	if !cfg.TitleTranslation || !cfg.SubtitlePolish {
		t.Fatalf("purposes should both default to enabled: %+v", cfg)
	}
	if cfg.BaseURL != llm.DefaultBaseURL || cfg.Model != llm.DefaultModel {
		t.Fatalf("config = %+v, want default endpoint and model", cfg)
	}
	if cfg.APIKey != "" {
		t.Errorf("API key = %q, want empty on a fresh install", cfg.APIKey)
	}
	if cfg.Usable() {
		t.Error("a fresh config without a key must not be usable")
	}
}

func TestLLMConfigRoundTrip(t *testing.T) {
	s := newStore(t)
	want := llm.Config{
		Provider:         llm.ProviderCustom,
		TitleTranslation: false,
		SubtitlePolish:   true,
		BaseURL:          "https://api.openai.com/v1",
		Model:            "gpt-4o-mini",
	}
	if err := s.SetLLMConfig(want); err != nil {
		t.Fatalf("set llm config: %v", err)
	}
	got, err := s.LLMConfig()
	if err != nil {
		t.Fatalf("read llm config: %v", err)
	}
	if got != want {
		t.Fatalf("config = %+v, want %+v", got, want)
	}

	// Re-enabling title translation without touching the endpoint must keep both values.
	want.TitleTranslation = true
	if err := s.SetLLMConfig(want); err != nil {
		t.Fatalf("re-enable llm config: %v", err)
	}
	got, err = s.LLMConfig()
	if err != nil {
		t.Fatalf("read enabled llm config: %v", err)
	}
	if got != want {
		t.Fatalf("config after re-enable = %+v, want %+v", got, want)
	}
}

// Selecting the DeepSeek preset must ignore any stale custom endpoint/model so
// a user only needs to enter an API key.
func TestLLMConfigDeepSeekPresetFixesEndpointAndModel(t *testing.T) {
	s := newStore(t)
	if err := s.SetLLMConfig(llm.Config{
		Provider:         llm.ProviderCustom,
		BaseURL:          "https://proxy.example.com/v1",
		Model:            "custom-model",
		TitleTranslation: true,
		SubtitlePolish:   true,
	}); err != nil {
		t.Fatalf("set custom config: %v", err)
	}
	if err := s.SetLLMConfig(llm.Config{
		Provider:         llm.ProviderDeepSeek,
		BaseURL:          "https://proxy.example.com/v1",
		Model:            "custom-model",
		TitleTranslation: true,
		SubtitlePolish:   true,
	}); err != nil {
		t.Fatalf("set deepseek config: %v", err)
	}
	got, err := s.LLMConfig()
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	if got.Provider != llm.ProviderDeepSeek || got.BaseURL != llm.DefaultBaseURL || got.Model != llm.DefaultModel {
		t.Fatalf("config = %+v, want fixed DeepSeek endpoint and model", got)
	}
}

// Legacy rows without llm_provider keep a custom endpoint as provider=custom,
// while the old subtitle LLM switch seeds the subtitle-polish purpose.
func TestLLMConfigLegacyMigration(t *testing.T) {
	s := newStore(t)
	if err := s.set(keyLLMBaseURL, "https://api.openai.com/v1"); err != nil {
		t.Fatal(err)
	}
	if err := s.set(keyLLMModel, "gpt-4o-mini"); err != nil {
		t.Fatal(err)
	}
	if err := s.set(keyLLMTitleTranslate, "0"); err != nil {
		t.Fatal(err)
	}
	if err := s.set(keySubtitleLLMEnabled, "0"); err != nil {
		t.Fatal(err)
	}
	got, err := s.LLMConfig()
	if err != nil {
		t.Fatalf("read legacy config: %v", err)
	}
	if got.Provider != llm.ProviderCustom || got.BaseURL != "https://api.openai.com/v1" || got.Model != "gpt-4o-mini" {
		t.Fatalf("legacy custom provider not preserved: %+v", got)
	}
	if got.TitleTranslation || got.SubtitlePolish {
		t.Fatalf("legacy disabled purposes not preserved: %+v", got)
	}
}

func TestLLMConfigRejectsInvalidEndpoint(t *testing.T) {
	s := newStore(t)
	if err := s.SetLLMConfig(llm.Config{BaseURL: "not a url"}); err == nil {
		t.Fatal("expected an invalid endpoint to be rejected")
	}
}

// TestLLMResumeMissingDefaultsOff verifies the startup backfill is opt-in: an
// untouched install must not spend a provider request on every launch.
func TestLLMResumeMissingDefaultsOff(t *testing.T) {
	s := newStore(t)
	enabled, err := s.LLMResumeMissingTitles()
	if err != nil {
		t.Fatalf("read startup backfill switch: %v", err)
	}
	if enabled {
		t.Error("startup backfill must default to off")
	}
}

func TestLLMResumeMissingRoundTrip(t *testing.T) {
	s := newStore(t)
	if err := s.SetLLMResumeMissingTitles(true); err != nil {
		t.Fatalf("enable startup backfill: %v", err)
	}
	if enabled, err := s.LLMResumeMissingTitles(); err != nil || !enabled {
		t.Fatalf("switch after enable = %v, %v; want true", enabled, err)
	}
	if err := s.SetLLMResumeMissingTitles(false); err != nil {
		t.Fatalf("disable startup backfill: %v", err)
	}
	if enabled, err := s.LLMResumeMissingTitles(); err != nil || enabled {
		t.Fatalf("switch after disable = %v, %v; want false", enabled, err)
	}
	// The switch is independent of the provider configuration: pausing the
	// startup backfill must not change the auto-translate setting.
	cfg, err := s.LLMConfig()
	if err != nil {
		t.Fatalf("read llm config: %v", err)
	}
	if !cfg.TitleTranslation {
		t.Error("toggling the startup backfill must not disable title translation")
	}
}

func TestLLMAPIKeyStorage(t *testing.T) {
	if err := secret.Available(); err != nil {
		t.Skipf("secure storage is unavailable: %v", err)
	}
	s := newStore(t)
	t.Cleanup(func() { _ = s.ClearLLMAPIKey() })
	if err := s.SetLLMAPIKey("sk-secret-value"); err != nil {
		t.Fatalf("set api key: %v", err)
	}
	has, err := s.HasLLMAPIKey()
	if err != nil {
		t.Fatalf("has api key: %v", err)
	}
	if !has {
		t.Fatal("HasLLMAPIKey = false, want true")
	}
	cfg, err := s.LLMConfig()
	if err != nil {
		t.Fatalf("llm config: %v", err)
	}
	if cfg.APIKey != "sk-secret-value" || !cfg.Usable() {
		t.Fatalf("config = %+v, want the stored usable key", cfg)
	}

	var stored string
	if err := s.db.QueryRow(`SELECT value FROM settings WHERE key = ?`, keyLLMAPIKey).Scan(&stored); err != nil {
		t.Fatalf("read stored key: %v", err)
	}
	if stored == "" || strings.Contains(stored, "sk-secret-value") {
		t.Fatalf("stored key = %q, want protected ciphertext only", stored)
	}

	// Saving an endpoint without a key must keep the key.
	if err := s.SetLLMConfig(llm.Config{Provider: llm.ProviderCustom, TitleTranslation: true, SubtitlePolish: true, BaseURL: "https://api.openai.com/v1", Model: "gpt-4o-mini"}); err != nil {
		t.Fatalf("set config without key: %v", err)
	}
	cfg, err = s.LLMConfig()
	if err != nil {
		t.Fatalf("llm config after endpoint change: %v", err)
	}
	if cfg.APIKey != "sk-secret-value" {
		t.Fatalf("API key = %q, want the previous key", cfg.APIKey)
	}

	if err := s.ClearLLMAPIKey(); err != nil {
		t.Fatalf("clear api key: %v", err)
	}
	has, err = s.HasLLMAPIKey()
	if err != nil {
		t.Fatalf("has api key after clear: %v", err)
	}
	if has {
		t.Fatal("HasLLMAPIKey after clear = true, want false")
	}
}

func TestLLMAPIKeyUnsupportedPlatform(t *testing.T) {
	if err := secret.Available(); err == nil {
		t.Skip("secure storage is available on this platform")
	}
	s := newStore(t)
	if err := s.SetLLMAPIKey("sk-secret-value"); err == nil {
		t.Fatal("expected setting a key to fail without secure storage")
	}
	if err := s.ClearLLMAPIKey(); err == nil {
		t.Fatal("expected clearing a key to fail without secure storage")
	}
	has, err := s.HasLLMAPIKey()
	if err != nil {
		t.Fatalf("has api key: %v", err)
	}
	if has {
		t.Fatal("HasLLMAPIKey = true without secure storage")
	}
	// The rest of the configuration stays readable, so the form still works.
	cfg, err := s.LLMConfig()
	if err != nil {
		t.Fatalf("llm config: %v", err)
	}
	if cfg.APIKey != "" || cfg.Usable() {
		t.Fatalf("config = %+v, want no key and not usable", cfg)
	}
}

// PreviewBatchAuto defaults to on so a fresh install starts filling previews
// in the background, and the choice survives a rebuilt store (new process).
func TestPreviewBatchAutoDefaultAndPersistence(t *testing.T) {
	s := newStore(t)
	got, err := s.PreviewBatchAuto()
	if err != nil {
		t.Fatalf("read default: %v", err)
	}
	if !got {
		t.Error("fresh install should default preview batch auto to true")
	}
	if err := s.SetPreviewBatchAuto(false); err != nil {
		t.Fatalf("set false: %v", err)
	}
	reopened := New(s.db)
	got, err = reopened.PreviewBatchAuto()
	if err != nil {
		t.Fatalf("read persisted: %v", err)
	}
	if got {
		t.Error("preview batch auto should persist false across store rebuilds")
	}
	if err := reopened.SetPreviewBatchAuto(true); err != nil {
		t.Fatalf("set true: %v", err)
	}
	got, err = New(s.db).PreviewBatchAuto()
	if err != nil || !got {
		t.Errorf("persisted true = %v, %v", got, err)
	}
}
