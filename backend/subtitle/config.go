package subtitle

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"muse-app/backend/platform"
)

// Subtitle style IDs for the styled ASS output. The values are persisted in
// settings and mirrored by the style picker in 设置 → 字幕.
const (
	StyleClassic = "classic"
	StylePlate   = "plate"
	StyleWarm    = "warm"
	StylePop     = "pop"
	StyleSoft    = "soft"
	// DefaultStyle is the selected 暖金典雅 look.
	DefaultStyle = StyleWarm
)

// ValidStyle reports whether style is one of the embedded ASS variants.
func ValidStyle(style string) bool {
	switch strings.ToLower(strings.TrimSpace(style)) {
	case StyleClassic, StylePlate, StyleWarm, StylePop, StyleSoft:
		return true
	default:
		return false
	}
}

// ValidDevice reports whether device is one of the accepted inference devices.
func ValidDevice(device string) bool {
	switch strings.ToLower(strings.TrimSpace(device)) {
	case "auto", "cuda", "cpu":
		return true
	default:
		return false
	}
}

// ValidComputeType reports whether computeType is understood by the worker.
func ValidComputeType(computeType string) bool {
	switch strings.ToLower(strings.TrimSpace(computeType)) {
	case "auto", "int8_float16", "int8", "float16", "float32":
		return true
	default:
		return false
	}
}

// ValidateConfig rejects configuration values the pipeline cannot honor. The
// returned error is user-facing (shown by the settings page).
func ValidateConfig(cfg Config) error {
	normalized := cfg.Normalize()
	if len(normalized.PythonPath) > 2048 {
		return fmt.Errorf("解释器路径过长（最多 2048 个字符）")
	}
	if len(normalized.ModelDir) > 2048 {
		return fmt.Errorf("自定义模型目录路径过长（最多 2048 个字符）")
	}
	if _, ok := ModelSpecByID(normalized.ModelID); !ok {
		return fmt.Errorf("未知的字幕模型：%s", normalized.ModelID)
	}
	if !ValidDevice(normalized.Device) {
		return fmt.Errorf("不支持的推理设备：%s", normalized.Device)
	}
	if !ValidComputeType(normalized.ComputeType) {
		return fmt.Errorf("不支持的推理精度：%s", normalized.ComputeType)
	}
	if NormalizeDownloadSource(normalized.DownloadSource) == "" {
		return fmt.Errorf("不支持的下载源：%s", normalized.DownloadSource)
	}
	if len(normalized.Language) > 16 {
		return fmt.Errorf("识别语言无效")
	}
	if !ValidStyle(normalized.Style) {
		return fmt.Errorf("不支持的字幕样式：%s", normalized.Style)
	}
	if normalized.Concurrency < MinConcurrency || normalized.Concurrency > MaxConcurrency {
		return fmt.Errorf("字幕并发数必须在 %d-%d 之间", MinConcurrency, MaxConcurrency)
	}
	return nil
}

// BundledRuntimeDir is the runtime folder shipped next to Muse.exe in the
// Windows distribution. Relative to the executable directory.
const BundledRuntimeDir = "runtime/python"

// Sources reported by EnvironmentStatus.Source so the settings page can
// explain which interpreter is in use and hide manual fields when bundled.
const (
	EnvironmentSourceBundled    = "bundled"
	EnvironmentSourceConfigured = "configured"
	EnvironmentSourcePath       = "path"
)

// BundledRuntimePython returns the interpreter bundled next to the running
// executable, or "" when this build/run has no bundled runtime.
func BundledRuntimePython() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return bundledRuntimePythonAt(filepath.Dir(exe))
}

func bundledRuntimePythonAt(exeDir string) string {
	rels := []string{"bin/python3", "bin/python"}
	if runtime.GOOS == "windows" {
		rels = []string{"python.exe", "python3.exe"}
	}
	for _, rel := range rels {
		candidate := filepath.Join(exeDir, filepath.FromSlash(BundledRuntimeDir), filepath.FromSlash(rel))
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate
		}
	}
	return ""
}

// ResolvePythonPath turns the configured interpreter setting into the path or
// command that will be launched. An empty setting prefers the bundled runtime
// next to the executable, then searches PATH.
func ResolvePythonPath(configured string) string {
	path, _ := resolvePythonRuntime(configured)
	return path
}

func resolvePythonRuntime(configured string) (string, string) {
	return resolvePythonRuntimeWith(configured, BundledRuntimePython())
}

func resolvePythonRuntimeWith(configured, bundled string) (string, string) {
	raw := strings.Trim(strings.TrimSpace(configured), `"`)
	if raw != "" {
		expanded := os.ExpandEnv(raw)
		if looksLikePath(raw) {
			return filepath.Clean(expanded), EnvironmentSourceConfigured
		}
		if resolved, err := exec.LookPath(expanded); err == nil {
			return resolved, EnvironmentSourceConfigured
		}
		return expanded, EnvironmentSourceConfigured
	}
	if bundled != "" {
		return bundled, EnvironmentSourceBundled
	}
	candidates := []string{"python3", "python"}
	if runtime.GOOS == "windows" {
		candidates = []string{"python", "python3"}
	}
	for _, candidate := range candidates {
		if resolved, err := exec.LookPath(candidate); err == nil {
			return resolved, EnvironmentSourcePath
		}
	}
	return "", EnvironmentSourcePath
}

func looksLikePath(value string) bool {
	if filepath.IsAbs(value) {
		return true
	}
	return strings.ContainsAny(value, `/\`)
}

// ResolvedModelDir returns the directory passed to faster-whisper: the custom
// override when present, otherwise the downloaded catalog model directory.
func (s *Service) ResolvedModelDir(cfg Config) string {
	cfg = cfg.Normalize()
	if override := strings.Trim(strings.TrimSpace(cfg.ModelDir), `"`); override != "" {
		return filepath.Clean(os.ExpandEnv(override))
	}
	return ModelDir(s.dataDir, cfg.ModelID)
}

// ModelReady reports whether the configured model directory contains a usable
// CTranslate2 model.
func (s *Service) ModelReady(cfg Config) bool {
	cfg = cfg.Normalize()
	dir := s.ResolvedModelDir(cfg)
	if strings.TrimSpace(cfg.ModelDir) != "" {
		return validModelDir(dir)
	}
	spec, ok := ModelSpecByID(cfg.ModelID)
	if !ok {
		return false
	}
	return modelFilesPresent(dir, spec)
}

// ModelProblem explains why ModelReady is false, or returns "" when ready.
func (s *Service) ModelProblem(cfg Config) string {
	cfg = cfg.Normalize()
	dir := s.ResolvedModelDir(cfg)
	if strings.TrimSpace(cfg.ModelDir) != "" {
		if validModelDir(dir) {
			return ""
		}
		return "自定义模型目录不可用（需要 config.json、model.bin、tokenizer.json 和词表文件）：" + dir
	}
	if spec, ok := ModelSpecByID(cfg.ModelID); ok && modelFilesPresent(dir, spec) {
		return ""
	}
	return "字幕模型尚未下载：" + dir
}

// EnvironmentStatus is the result of probing the configured Python interpreter
// for faster-whisper.
type EnvironmentStatus struct {
	PythonPath string `json:"pythonPath"`
	Source     string `json:"source,omitempty"` // bundled | configured | path
	Available  bool   `json:"available"`
	Version    string `json:"version,omitempty"`
	Error      string `json:"error,omitempty"`
}

type probeCacheEntry struct {
	pythonPath string
	status     EnvironmentStatus
	checkedAt  time.Time
}

const probeCacheTTL = 30 * time.Second

// ProbeEnvironment checks that the configured Python can import
// faster_whisper. Results are cached by resolved interpreter path for 30s so
// download progress refreshes do not spawn a Python process every time; pass
// force=true from the settings page's 检测环境 button.
func (s *Service) ProbeEnvironment(force bool) EnvironmentStatus {
	cfg := s.Config()
	resolved, source := resolvePythonRuntime(cfg.PythonPath)

	s.probeMu.Lock()
	if !force && s.probeCache != nil && s.probeCache.pythonPath == resolved &&
		s.now().Sub(s.probeCache.checkedAt) < probeCacheTTL {
		status := s.probeCache.status
		status.Source = source
		s.probeMu.Unlock()
		return status
	}
	s.probeMu.Unlock()

	status := s.runEnvironmentProbe(resolved)
	status.Source = source
	s.probeMu.Lock()
	s.probeCache = &probeCacheEntry{pythonPath: resolved, status: status, checkedAt: s.now()}
	s.probeMu.Unlock()
	return status
}

func (s *Service) runEnvironmentProbe(resolved string) EnvironmentStatus {
	if resolved == "" {
		return EnvironmentStatus{
			Available: false,
			Error:     "未找到 Python 解释器：请填写安装了 faster-whisper 的 Python 路径",
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	const code = "import faster_whisper; print(getattr(faster_whisper, '__version__', 'unknown'))"
	cmd := platform.CommandContext(ctx, resolved, "-c", code)
	output, err := cmd.CombinedOutput()
	text := strings.TrimSpace(string(output))
	if err == nil {
		version := ""
		if lines := strings.Split(text, "\n"); len(lines) > 0 {
			version = strings.TrimSpace(lines[len(lines)-1])
		}
		return EnvironmentStatus{PythonPath: resolved, Available: true, Version: version}
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return EnvironmentStatus{PythonPath: resolved, Error: "检测超时：Python 解释器没有响应"}
	}
	if isPythonMissing(err) {
		return EnvironmentStatus{PythonPath: resolved, Error: "找不到 Python 解释器：" + resolved}
	}
	message := summarizePythonError(text)
	if message == "" {
		message = err.Error()
	}
	return EnvironmentStatus{PythonPath: resolved, Error: message}
}

func isPythonMissing(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, exec.ErrNotFound) || errors.Is(err, os.ErrNotExist) {
		return true
	}
	lower := strings.ToLower(err.Error())
	return strings.Contains(lower, "executable file not found") ||
		strings.Contains(lower, "system cannot find the file") ||
		strings.Contains(lower, "no such file")
}

func summarizePythonError(output string) string {
	lines := strings.Split(strings.TrimSpace(output), "\n")
	var useful []string
	for i := len(lines) - 1; i >= 0 && len(useful) < 3; i-- {
		line := strings.TrimSpace(lines[i])
		if line == "" {
			continue
		}
		useful = append([]string{line}, useful...)
	}
	message := strings.Join(useful, " | ")
	lower := strings.ToLower(message)
	switch {
	case strings.Contains(lower, "no module named") && strings.Contains(lower, "faster_whisper"):
		return "该 Python 环境未安装 faster-whisper（" + message + "）"
	case strings.Contains(lower, "no module named") && strings.Contains(lower, "ctranslate2"):
		return "该 Python 环境未安装 ctranslate2（" + message + "）"
	case message != "":
		return message
	default:
		return output
	}
}
