package subtitle

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestValidateConfigAcceptsDefaultsAndRejectsUnknownValues(t *testing.T) {
	if err := ValidateConfig(DefaultConfig()); err != nil {
		t.Fatalf("DefaultConfig rejected: %v", err)
	}
	invalid := []Config{
		{ModelID: "does-not-exist"},
		{Device: "tpu"},
		{DownloadSource: "mystery-mirror"},
		{ComputeType: "float128"},
		{Concurrency: MaxConcurrency + 1},
		{Concurrency: MinConcurrency - 2},
	}
	for _, cfg := range invalid {
		if err := ValidateConfig(cfg); err == nil {
			t.Errorf("ValidateConfig(%+v) unexpectedly succeeded", cfg)
		}
	}
}

func TestCustomModelDirOverridesCatalogAndDetectsFiles(t *testing.T) {
	svc := NewService(nil, t.TempDir(), "ffmpeg", nil, nil)
	custom := filepath.Join(t.TempDir(), "model")
	cfg := Config{ModelID: DefaultModelID, ModelDir: custom}
	if got := svc.ResolvedModelDir(cfg); got != custom {
		t.Fatalf("ResolvedModelDir = %q, want custom %q", got, custom)
	}
	if svc.ModelReady(cfg) {
		t.Fatal("empty custom model dir must not be ready")
	}
	if problem := svc.ModelProblem(cfg); !strings.Contains(problem, "自定义模型目录不可用") {
		t.Fatalf("unexpected problem: %q", problem)
	}

	for name, content := range map[string]string{
		"config.json":     "{}",
		"model.bin":       "weights",
		"tokenizer.json":  "{}",
		"vocabulary.json": "{}",
	} {
		if err := os.MkdirAll(custom, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(custom, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if !svc.ModelReady(cfg) {
		t.Fatalf("custom model dir should be ready, problem=%q", svc.ModelProblem(cfg))
	}
}

func TestModelProblemForMissingCatalogModel(t *testing.T) {
	svc := NewService(nil, t.TempDir(), "ffmpeg", nil, nil)
	problem := svc.ModelProblem(DefaultConfig())
	if !strings.Contains(problem, "字幕模型尚未下载") {
		t.Fatalf("problem = %q, want missing model message", problem)
	}
	if svc.ModelReady(DefaultConfig()) {
		t.Fatal("fresh install must not report a downloaded model")
	}
}

func TestResolvePythonPathHonorsExplicitPath(t *testing.T) {
	explicit := filepath.Join(t.TempDir(), "python.exe")
	if err := os.WriteFile(explicit, []byte("stub"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := ResolvePythonPath(`"` + explicit + `"`); got != explicit {
		t.Fatalf("ResolvePythonPath = %q, want %q", got, explicit)
	}
}

func TestProbeEnvironmentReportsMissingInterpreter(t *testing.T) {
	svc := NewService(nil, t.TempDir(), "ffmpeg", nil, nil)
	svc.SetConfigLoader(func() (Config, error) {
		cfg := DefaultConfig()
		cfg.PythonPath = filepath.Join(t.TempDir(), "no-such-python.exe")
		return cfg, nil
	})
	status := svc.ProbeEnvironment(true)
	if status.Available {
		t.Fatalf("missing interpreter reported available: %+v", status)
	}
	if status.Error == "" {
		t.Fatal("missing interpreter should report an error")
	}
	if status.PythonPath == "" {
		t.Fatal("resolved path should be reported for diagnostics")
	}
}

func TestBundledRuntimeWinsWhenConfiguredPathEmpty(t *testing.T) {
	exeDir := t.TempDir()
	if got := bundledRuntimePythonAt(exeDir); got != "" {
		t.Fatalf("empty exe dir resolved bundle %q", got)
	}
	rel := filepath.Join(BundledRuntimeDir, "python.exe")
	if runtime.GOOS != "windows" {
		rel = filepath.Join(BundledRuntimeDir, "bin", "python3")
	}
	if err := os.MkdirAll(filepath.Join(exeDir, filepath.Dir(rel)), 0o755); err != nil {
		t.Fatal(err)
	}
	bundled := filepath.Join(exeDir, rel)
	if err := os.WriteFile(bundled, []byte("stub"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := bundledRuntimePythonAt(exeDir); got != bundled {
		t.Fatalf("bundledRuntimePythonAt = %q, want %q", got, bundled)
	}
	got, source := resolvePythonRuntimeWith("", bundled)
	if got != bundled || source != EnvironmentSourceBundled {
		t.Fatalf("resolvePythonRuntimeWith(empty) = %q, %q", got, source)
	}
	explicit := filepath.Join(t.TempDir(), "custom-python")
	got, source = resolvePythonRuntimeWith(explicit, bundled)
	if got != explicit || source != EnvironmentSourceConfigured {
		t.Fatalf("explicit path must override bundled: %q, %q", got, source)
	}
}
