package backup

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestLoadConfigCreatesStableDeviceIdentity(t *testing.T) {
	svc, _, _ := newTestService(t)
	fixed := time.UnixMilli(1_700_000_000_000)
	svc.now = func() time.Time { return fixed }

	cfg, err := svc.loadConfig()
	if err != nil {
		t.Fatalf("loadConfig: %v", err)
	}
	if !cfg.Enabled || cfg.IntervalHours != DefaultIntervalHours || cfg.Prefix != "muse-backup" {
		t.Errorf("defaults = %+v", cfg)
	}
	if cfg.DeviceID == "" || cfg.DeviceName == "" {
		t.Errorf("device identity missing: %+v", cfg)
	}
	if cfg.ScheduleAnchorAt != fixed.UnixMilli() {
		t.Errorf("anchor = %d, want %d", cfg.ScheduleAnchorAt, fixed.UnixMilli())
	}
	again, err := svc.loadConfig()
	if err != nil {
		t.Fatalf("second loadConfig: %v", err)
	}
	if again.DeviceID != cfg.DeviceID || again.DeviceName != cfg.DeviceName {
		t.Errorf("device identity changed between loads: %+v vs %+v", again, cfg)
	}
}

func TestSaveTargetValidatesAndKeepsSecret(t *testing.T) {
	svc, _, _ := newTestService(t)
	base := TargetInput{
		Name:            "Cloudflare R2",
		AccountID:       "8f3c2a1b9d4e5f60718293a4b5c6d7e8",
		Bucket:          "muse-backup",
		Prefix:          "/muse-backup/",
		AccessKeyID:     "access-key",
		SecretAccessKey: "secret-key",
	}
	if _, err := svc.SaveTarget(base); err != nil {
		t.Fatalf("SaveTarget: %v", err)
	}
	state, err := svc.State()
	if err != nil {
		t.Fatalf("State: %v", err)
	}
	if state.Target == nil {
		t.Fatal("target view is nil after save")
	}
	if state.Target.Prefix != "muse-backup" {
		t.Errorf("prefix = %q, want trimmed", state.Target.Prefix)
	}
	if !state.Target.HasSecret {
		t.Error("HasSecret = false, want true")
	}
	if !strings.HasPrefix(state.Target.Endpoint, "s3:https://8f3c2a1b9d4e5f60718293a4b5c6d7e8.r2.cloudflarestorage.com/muse-backup/muse-backup/") {
		t.Errorf("endpoint = %q", state.Target.Endpoint)
	}

	// Editing without a secret keeps the stored one.
	updated := base
	updated.SecretAccessKey = ""
	updated.Name = "家庭 NAS"
	if _, err := svc.SaveTarget(updated); err != nil {
		t.Fatalf("SaveTarget without secret: %v", err)
	}
	if !svc.hasStoredSecret() {
		t.Error("empty secret field dropped the stored secret")
	}
	if state, _ := svc.State(); state.Target == nil || state.Target.Name != "家庭 NAS" {
		t.Errorf("target name not updated: %+v", state.Target)
	}
	// A changed endpoint resets the last test result.
	if state, _ := svc.State(); state.LastTestAt != 0 || state.LastTestError != "" {
		t.Errorf("last test not reset after target change: %+v", state)
	}
}

func TestValidateTargetInputRejectsBadValues(t *testing.T) {
	valid := func() TargetInput {
		return TargetInput{Name: "R2", AccountID: "abc123", Bucket: "bucket", Prefix: "muse-backup", AccessKeyID: "key", SecretAccessKey: "secret"}
	}
	cases := []struct {
		name   string
		mutate func(*TargetInput)
	}{
		{"missing account", func(in *TargetInput) { in.AccountID = "" }},
		{"bad account chars", func(in *TargetInput) { in.AccountID = "abc/123" }},
		{"missing bucket", func(in *TargetInput) { in.Bucket = "" }},
		{"bad bucket chars", func(in *TargetInput) { in.Bucket = "-bad bucket" }},
		{"missing key", func(in *TargetInput) { in.AccessKeyID = "" }},
		{"key whitespace", func(in *TargetInput) { in.AccessKeyID = "a b" }},
		{"prefix traversal", func(in *TargetInput) { in.Prefix = "../escape" }},
		{"prefix whitespace", func(in *TargetInput) { in.Prefix = "a b" }},
		{"missing secret", func(in *TargetInput) { in.SecretAccessKey = "" }},
		{"secret newline", func(in *TargetInput) { in.SecretAccessKey = "a\nb" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := valid()
			tc.mutate(&in)
			if err := validateTargetInput(&in, false); err == nil {
				t.Errorf("expected validation error for %s", tc.name)
			}
		})
	}
	in := valid()
	in.SecretAccessKey = ""
	if err := validateTargetInput(&in, true); err != nil {
		t.Errorf("empty secret should be allowed when one is stored: %v", err)
	}
}

func TestRepoURL(t *testing.T) {
	got := repoURL("abc", "bucket", "/muse-backup/", "device-1")
	want := "s3:https://abc.r2.cloudflarestorage.com/bucket/muse-backup/device-1"
	if got != want {
		t.Errorf("repoURL = %q, want %q", got, want)
	}
}

func TestNextRunAtUsesLaterOfSuccessAndAnchor(t *testing.T) {
	cfg := config{Enabled: true, IntervalHours: 24, AccountID: "a", Bucket: "b", AccessKeyID: "k",
		LastSuccessAt: 1000, ScheduleAnchorAt: 5000}
	want := int64(5000) + 24*int64(time.Hour/time.Millisecond)
	if got := nextRunAt(cfg, 0); got != want {
		t.Errorf("nextRunAt = %d, want %d", got, want)
	}
	cfg.LastSuccessAt = 9000
	want = int64(9000) + 24*int64(time.Hour/time.Millisecond)
	if got := nextRunAt(cfg, 0); got != want {
		t.Errorf("nextRunAt with newer success = %d, want %d", got, want)
	}
	cfg.Enabled = false
	if got := nextRunAt(cfg, 0); got != 0 {
		t.Errorf("disabled nextRunAt = %d, want 0", got)
	}
	cfg = config{Enabled: true, IntervalHours: 6, AccountID: "a", Bucket: "b"}
	if got := nextRunAt(cfg, 0); got != 0 {
		t.Errorf("unconfigured key nextRunAt = %d, want 0", got)
	}
}

func TestResolveTargetErrorsWhenUnconfigured(t *testing.T) {
	svc, _, _ := newTestService(t)
	cfg, err := svc.loadConfig()
	if err != nil {
		t.Fatalf("loadConfig: %v", err)
	}
	if _, err := svc.resolveTarget(cfg); !errors.Is(err, ErrNotConfigured) {
		t.Errorf("resolveTarget error = %v, want ErrNotConfigured", err)
	}
}
