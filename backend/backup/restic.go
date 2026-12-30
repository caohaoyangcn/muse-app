package backup

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

const resticCacheTTL = 20 * time.Second

// commandRunner is the seam that lets tests drive every restic invocation
// without a real binary. Production uses execRunner.
type commandRunner interface {
	Run(ctx context.Context, path string, args []string, env []string, dir string, onLine func(line string)) cmdResult
}

type cmdResult struct {
	ExitCode int
	Stdout   string
	Stderr   string
	Err      error
}

type execRunner struct{}

// Run starts the command, streams stdout lines to onLine and collects stdout
// and a bounded stderr. A cancelled context kills the process.
func (execRunner) Run(ctx context.Context, path string, args []string, env []string, dir string, onLine func(line string)) cmdResult {
	cmd := exec.CommandContext(ctx, path, args...)
	if dir != "" {
		cmd.Dir = dir
	}
	cmd.Env = env
	var stderr limitedBuffer
	stderr.limit = 64 * 1024
	cmd.Stderr = &stderr
	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		return cmdResult{ExitCode: -1, Err: err}
	}
	if err := cmd.Start(); err != nil {
		return cmdResult{ExitCode: -1, Stderr: stderr.String(), Err: err}
	}
	var stdout strings.Builder
	scanner := bufio.NewScanner(stdoutPipe)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := scanner.Text()
		stdout.WriteString(line)
		stdout.WriteByte('\n')
		if onLine != nil {
			onLine(line)
		}
	}
	waitErr := cmd.Wait()
	code := 0
	if waitErr != nil {
		var exitErr *exec.ExitError
		if errors.As(waitErr, &exitErr) {
			code = exitErr.ExitCode()
		} else {
			code = -1
		}
	}
	return cmdResult{ExitCode: code, Stdout: stdout.String(), Stderr: stderr.String(), Err: waitErr}
}

type limitedBuffer struct {
	buf   bytes.Buffer
	limit int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if b.buf.Len() < b.limit {
		remaining := b.limit - b.buf.Len()
		if len(p) > remaining {
			_, _ = b.buf.Write(p[:remaining])
		} else {
			_, _ = b.buf.Write(p)
		}
	}
	return len(p), nil
}

func (b *limitedBuffer) String() string { return b.buf.String() }

// defaultResticLookup follows the FFmpeg convention: a bundled binary next to
// the app executable (or under Resources/bin on macOS) wins, then PATH.
// MUSE_RESTIC_PATH is honoured for development and tests.
func defaultResticLookup() (string, error) {
	if override := strings.TrimSpace(os.Getenv("MUSE_RESTIC_PATH")); override != "" {
		if info, err := os.Stat(override); err == nil && !info.IsDir() {
			return override, nil
		}
		return "", fmt.Errorf("MUSE_RESTIC_PATH 指向的文件不存在：%s", override)
	}
	name := "restic"
	ext := ""
	if runtime.GOOS == "windows" {
		name = "restic"
		ext = ".exe"
	}
	if exe, err := os.Executable(); err == nil {
		candidates := []string{filepath.Join(filepath.Dir(exe), name+ext)}
		if runtime.GOOS == "darwin" {
			candidates = append(candidates, filepath.Join(filepath.Dir(exe), "..", "Resources", "bin", name))
		}
		for _, candidate := range candidates {
			if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
				return candidate, nil
			}
		}
	}
	if path, err := exec.LookPath(name); err == nil {
		return path, nil
	}
	return "", fmt.Errorf("未找到 restic 组件：请重新安装 Muse，或把 restic 加入 PATH 后重试。")
}

var resticVersionPattern = regexp.MustCompile(`(?i)restic\s+(\d+)\.(\d+)\.(\d+)`)

// parseResticVersion extracts major/minor/patch from `restic version` output.
func parseResticVersion(output string) (int, int, int, bool) {
	m := resticVersionPattern.FindStringSubmatch(output)
	if m == nil {
		return 0, 0, 0, false
	}
	major, err1 := strconv.Atoi(m[1])
	minor, err2 := strconv.Atoi(m[2])
	patch, err3 := strconv.Atoi(m[3])
	if err1 != nil || err2 != nil || err3 != nil {
		return 0, 0, 0, false
	}
	return major, minor, patch, true
}

func resticVersionSupported(major, minor int) bool {
	if major > MinResticMajor {
		return true
	}
	if major < MinResticMajor {
		return false
	}
	return minor >= MinResticMinor
}

// resticInfo resolves and versions the restic binary, caching the answer for a
// short window so frequent state reads do not spawn a process each time.
func (s *Service) resticInfo() ResticInfo {
	s.resticMu.Lock()
	defer s.resticMu.Unlock()
	if s.resticCacheOK && time.Since(s.resticCacheAt) < resticCacheTTL {
		return s.resticCache
	}
	info := s.probeRestic()
	s.resticCache = info
	s.resticCacheOK = true
	s.resticCacheAt = time.Now()
	return info
}

func (s *Service) probeRestic() ResticInfo {
	lookup := s.lookupRestic
	if lookup == nil {
		lookup = defaultResticLookup
	}
	path, err := lookup()
	if err != nil {
		return ResticInfo{Available: false, Error: err.Error()}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	runner := s.runner
	if runner == nil {
		runner = execRunner{}
	}
	res := runner.Run(ctx, path, []string{"version"}, os.Environ(), "", nil)
	if ctx.Err() != nil {
		return ResticInfo{Available: false, Path: path, Error: "运行 restic 超时：请检查随包组件是否可执行。"}
	}
	if res.ExitCode != 0 {
		detail := lastNonEmptyLine(res.Stderr)
		if detail == "" {
			detail = "无法执行 restic version"
		}
		return ResticInfo{Available: false, Path: path, Error: "无法运行 restic 组件：" + detail}
	}
	major, minor, patch, ok := parseResticVersion(res.Stdout)
	if !ok {
		return ResticInfo{Available: false, Path: path, Error: "无法识别 restic 版本：请重新安装随包组件。"}
	}
	version := fmt.Sprintf("%d.%d.%d", major, minor, patch)
	if !resticVersionSupported(major, minor) {
		return ResticInfo{
			Available: false,
			Path:      path,
			Version:   version,
			Error:     fmt.Sprintf("restic 版本过低（当前 %s，需要 0.17 或更高）：请更新随包组件。", version),
		}
	}
	return ResticInfo{Available: true, Path: path, Version: version}
}

// resticBaseArgs returns the global flags every command carries. The
// repository runs in restic's password-less mode: no repository password is
// set or stored, matching Muse's no-encryption backup decision.
func (s *Service) resticBaseArgs(repo string) []string {
	return []string{
		"-r", repo,
		"--insecure-no-password",
		"--cache-dir", s.cacheDir,
		"-o", "s3.region=auto",
		"-o", "s3.bucket-lookup=path",
	}
}

func setEnvVar(env []string, key, value string) []string {
	prefix := key + "="
	out := make([]string, 0, len(env)+1)
	replaced := false
	for _, entry := range env {
		name := entry
		if i := strings.IndexByte(entry, '='); i >= 0 {
			name = entry[:i]
		}
		if strings.EqualFold(name, key) {
			if !replaced {
				out = append(out, prefix+value)
				replaced = true
			}
			continue
		}
		out = append(out, entry)
	}
	if !replaced {
		out = append(out, prefix+value)
	}
	return out
}

func removeEnvVar(env []string, key string) []string {
	out := make([]string, 0, len(env))
	for _, entry := range env {
		name := entry
		if i := strings.IndexByte(entry, '='); i >= 0 {
			name = entry[:i]
		}
		if strings.EqualFold(name, key) {
			continue
		}
		out = append(out, entry)
	}
	return out
}

// resticEnv injects the R2 credentials and the app's resolved proxy into the
// subprocess environment. Credentials never appear on the command line.
func (s *Service) resticEnv(target targetConfig) []string {
	env := os.Environ()
	env = setEnvVar(env, "AWS_ACCESS_KEY_ID", target.AccessKeyID)
	env = setEnvVar(env, "AWS_SECRET_ACCESS_KEY", target.Secret)
	env = setEnvVar(env, "AWS_DEFAULT_REGION", "auto")
	if s.proxyFunc != nil {
		probeURL := "https://" + target.AccountID + ".r2.cloudflarestorage.com/"
		if req, err := http.NewRequest(http.MethodGet, probeURL, nil); err == nil {
			if proxyURL, err := s.proxyFunc(req); err == nil {
				if proxyURL != nil {
					env = setEnvVar(env, "HTTPS_PROXY", proxyURL.String())
					env = setEnvVar(env, "HTTP_PROXY", proxyURL.String())
				} else {
					env = removeEnvVar(env, "HTTPS_PROXY")
					env = removeEnvVar(env, "HTTP_PROXY")
					env = removeEnvVar(env, "ALL_PROXY")
				}
			}
		}
	}
	return env
}

// runRestic invokes the runner with the probe's binary path.
func (s *Service) runRestic(ctx context.Context, info ResticInfo, args, env []string, dir string, onLine func(string)) cmdResult {
	runner := s.runner
	if runner == nil {
		runner = execRunner{}
	}
	return runner.Run(ctx, info.Path, args, env, dir, onLine)
}

// ensureRepo verifies that the configured repository exists, initialising it
// (password-less) on first use. An initialised repository is cheap to check
// with `cat config`, so a missing remote repo is detected even if local config
// claimed otherwise.
func (s *Service) ensureRepo(ctx context.Context, info ResticInfo, target targetConfig, cfg config) error {
	repo := repoURL(target.AccountID, target.Bucket, target.Prefix, cfg.DeviceID)
	env := s.resticEnv(target)
	check := s.runRestic(ctx, info, append(s.resticBaseArgs(repo), "cat", "config"), env, "", nil)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if check.ExitCode == 0 {
		return nil
	}
	failure := classifyResticFailure(check.Stderr, check.Stdout, target.Bucket)
	if isRepoMissingOutput(check.Stderr, check.Stdout) && failure.Code == "restic" {
		initRes := s.runRestic(ctx, info, append(s.resticBaseArgs(repo), "init"), env, "", nil)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if initRes.ExitCode == 0 || isRepoExistsOutput(initRes.Stderr, initRes.Stdout) {
			return nil
		}
		f := classifyResticFailure(initRes.Stderr, initRes.Stdout, target.Bucket)
		return &codedError{Code: f.Code, Message: f.Message, Retryable: f.Retryable}
	}
	return &codedError{Code: failure.Code, Message: failure.Message, Retryable: failure.Retryable}
}

// codedError carries the classification across helper boundaries.
type codedError struct {
	Code      string
	Message   string
	Retryable bool
}

func (e *codedError) Error() string { return e.Message }

func isRepoMissingOutput(stderr, stdout string) bool {
	s := strings.ToLower(stderr + "\n" + stdout)
	return strings.Contains(s, "repository does not exist") ||
		strings.Contains(s, "unable to open config file") ||
		(strings.Contains(s, "nosuchkey") && strings.Contains(s, "config")) ||
		strings.Contains(s, "config file does not exist")
}

func isRepoExistsOutput(stderr, stdout string) bool {
	s := strings.ToLower(stderr + "\n" + stdout)
	return strings.Contains(s, "config already exists") ||
		strings.Contains(s, "repository already exists") ||
		strings.Contains(s, "already initialized")
}

func isLockOutput(stderr, stdout string) bool {
	s := strings.ToLower(stderr + "\n" + stdout)
	return strings.Contains(s, "repository is already locked") ||
		strings.Contains(s, "unable to create lock") ||
		strings.Contains(s, "failed to lock repository")
}

func lastNonEmptyLine(text string) string {
	lines := strings.Split(text, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if line != "" {
			return line
		}
	}
	return ""
}

// classifyResticFailure maps restic/S3 errors to user-facing Chinese messages
// and a retry hint. It deliberately only inspects stderr/stdout, never the
// environment, so credentials cannot leak into error messages or logs.
func classifyResticFailure(stderr, stdout, bucket string) codedError {
	combined := strings.ToLower(stderr + "\n" + stdout)
	switch {
	case strings.Contains(combined, "accessdenied"),
		strings.Contains(combined, "invalidaccesskeyid"),
		strings.Contains(combined, "signaturedoesnotmatch"),
		strings.Contains(combined, "403 forbidden"),
		strings.Contains(combined, "status code: 403"),
		strings.Contains(combined, "http 403"):
		return codedError{
			Code:      "auth",
			Message:   "Cloudflare R2 返回 403 AccessDenied：请检查 API 令牌是否拥有该存储桶的 Object Read & Write 权限。",
			Retryable: false,
		}
	case strings.Contains(combined, "nosuchbucket"):
		return codedError{
			Code:      "bucket",
			Message:   fmt.Sprintf("找不到存储桶「%s」：请先在 Cloudflare 控制台创建该桶，或检查 Bucket 名称。", bucket),
			Retryable: false,
		}
	case isLockOutput(stderr, stdout):
		return codedError{
			Code:      "lock",
			Message:   "备份仓库被锁定（可能有另一个 restic 进程正在运行）：已尝试解锁，请稍后重试。",
			Retryable: true,
		}
	case strings.Contains(combined, "dial tcp"),
		strings.Contains(combined, "no such host"),
		strings.Contains(combined, "i/o timeout"),
		strings.Contains(combined, "connection refused"),
		strings.Contains(combined, "connection timed out"),
		strings.Contains(combined, "network is unreachable"),
		strings.Contains(combined, "proxyconnect"),
		strings.Contains(combined, "tls handshake"),
		strings.Contains(combined, "context deadline exceeded"),
		strings.Contains(combined, "temporarily unavailable"):
		return codedError{
			Code:      "network",
			Message:   "无法连接 Cloudflare R2（r2.cloudflarestorage.com）：请检查网络或系统代理是否开启。",
			Retryable: true,
		}
	case strings.Contains(combined, "quota"),
		strings.Contains(combined, "insufficient storage"):
		return codedError{
			Code:      "quota",
			Message:   "Cloudflare R2 存储空间不足或配额受限，请检查 R2 用量与账单。",
			Retryable: false,
		}
	}
	detail := lastNonEmptyLine(stderr)
	if detail == "" {
		detail = lastNonEmptyLine(stdout)
	}
	if len(detail) > 300 {
		detail = detail[:300] + "…"
	}
	if detail == "" {
		detail = "restic 返回了未知错误"
	}
	return codedError{
		Code:      "restic",
		Message:   "备份操作失败：" + detail,
		Retryable: false,
	}
}

// unlockRepo runs `restic unlock` once to clear a stale lock.
func (s *Service) unlockRepo(ctx context.Context, info ResticInfo, target targetConfig, cfg config) {
	repo := repoURL(target.AccountID, target.Bucket, target.Prefix, cfg.DeviceID)
	s.runRestic(ctx, info, append(s.resticBaseArgs(repo), "unlock"), s.resticEnv(target), "", nil)
}

// ---- restic JSON output ------------------------------------------------

// resticMessage covers the NDJSON records emitted by backup/restore --json.
type resticMessage struct {
	MessageType         string   `json:"message_type"`
	PercentDone         *float64 `json:"percent_done"`
	TotalFiles          *int     `json:"total_files"`
	FilesDone           *int     `json:"files_done"`
	FilesRestored       *int     `json:"files_restored"`
	TotalBytes          *int64   `json:"total_bytes"`
	BytesDone           *int64   `json:"bytes_done"`
	BytesRestored       *int64   `json:"bytes_restored"`
	TotalFilesProcessed *int     `json:"total_files_processed"`
	TotalBytesProcessed *int64   `json:"total_bytes_processed"`
	DataAdded           *int64   `json:"data_added"`
	DataAddedPacked     *int64   `json:"data_added_packed"`
	FilesNew            *int     `json:"files_new"`
	FilesChanged        *int     `json:"files_changed"`
	SnapshotID          string   `json:"snapshot_id"`
	CurrentFiles        []string `json:"current_files"`
	Error               *struct {
		Message string `json:"message"`
	} `json:"error"`
}

type backupStats struct {
	Percent             float64
	FilesDone           int
	TotalFiles          int
	BytesDone           int64
	TotalBytes          int64
	SnapshotID          string
	DataAdded           int64
	TotalFilesProcessed int
	FilesNew            int
	FilesChanged        int
	ErrorMessage        string
}

// applyLine consumes one JSON line and reports whether visible progress
// changed. Non-JSON lines (warnings, logs) are ignored.
func (st *backupStats) applyLine(line string) bool {
	line = strings.TrimSpace(line)
	if line == "" || !strings.HasPrefix(line, "{") {
		return false
	}
	var msg resticMessage
	if err := json.Unmarshal([]byte(line), &msg); err != nil {
		return false
	}
	changed := false
	if msg.PercentDone != nil {
		st.Percent = *msg.PercentDone
		changed = true
	}
	if msg.TotalFiles != nil {
		st.TotalFiles = *msg.TotalFiles
		changed = true
	}
	if msg.FilesDone != nil {
		st.FilesDone = *msg.FilesDone
		changed = true
	}
	if msg.FilesRestored != nil {
		st.FilesDone = *msg.FilesRestored
		changed = true
	}
	if msg.TotalBytes != nil {
		st.TotalBytes = *msg.TotalBytes
		changed = true
	}
	if msg.BytesDone != nil {
		st.BytesDone = *msg.BytesDone
		changed = true
	}
	if msg.BytesRestored != nil {
		st.BytesDone = *msg.BytesRestored
		changed = true
	}
	if msg.Error != nil && msg.Error.Message != "" {
		st.ErrorMessage = msg.Error.Message
	}
	if msg.MessageType == "summary" {
		if msg.SnapshotID != "" {
			st.SnapshotID = msg.SnapshotID
		}
		if msg.DataAdded != nil {
			st.DataAdded = *msg.DataAdded
		} else if msg.DataAddedPacked != nil {
			st.DataAdded = *msg.DataAddedPacked
		}
		if msg.TotalFilesProcessed != nil {
			st.TotalFilesProcessed = *msg.TotalFilesProcessed
		}
		if msg.FilesNew != nil {
			st.FilesNew = *msg.FilesNew
		}
		if msg.FilesChanged != nil {
			st.FilesChanged = *msg.FilesChanged
		}
		if msg.TotalFilesProcessed != nil {
			st.TotalFiles = *msg.TotalFilesProcessed
			st.FilesDone = *msg.TotalFilesProcessed
		}
		if msg.TotalBytesProcessed != nil {
			st.TotalBytes = *msg.TotalBytesProcessed
			st.BytesDone = *msg.TotalBytesProcessed
		}
		st.Percent = 1
		changed = true
	}
	return changed
}

// resticSnapshotJSON is one entry of `restic snapshots --json`.
type resticSnapshotJSON struct {
	ID       string   `json:"id"`
	ShortID  string   `json:"short_id"`
	Time     string   `json:"time"`
	Hostname string   `json:"hostname"`
	Tags     []string `json:"tags"`
}

// parseSnapshotsJSON parses restic's snapshot list, keeps only Muse snapshots
// (tag "muse") and sorts newest first.
func parseSnapshotsJSON(raw, fallbackHost string) ([]Snapshot, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return []Snapshot{}, nil
	}
	var entries []resticSnapshotJSON
	if err := json.Unmarshal([]byte(raw), &entries); err != nil {
		return nil, fmt.Errorf("解析 restic 快照列表失败：%w", err)
	}
	out := make([]Snapshot, 0, len(entries))
	for _, entry := range entries {
		if !hasTag(entry.Tags, "muse") {
			continue
		}
		when, err := time.Parse(time.RFC3339Nano, entry.Time)
		if err != nil {
			when, err = time.Parse(time.RFC3339, entry.Time)
			if err != nil {
				continue
			}
		}
		kind := "manual"
		for _, tag := range entry.Tags {
			if strings.HasPrefix(tag, "trigger:") {
				switch strings.TrimPrefix(tag, "trigger:") {
				case "schedule":
					kind = "schedule"
				case "manual":
					kind = "manual"
				}
			}
		}
		host := strings.TrimSpace(entry.Hostname)
		if host == "" {
			host = fallbackHost
		}
		short := strings.TrimSpace(entry.ShortID)
		if short == "" {
			short = shortID(entry.ID)
		}
		tags := append([]string{}, entry.Tags...)
		out = append(out, Snapshot{
			ID:       entry.ID,
			ShortID:  short,
			Time:     when.UnixMilli(),
			Hostname: host,
			Kind:     kind,
			Tags:     tags,
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Time == out[j].Time {
			return out[i].ID > out[j].ID
		}
		return out[i].Time > out[j].Time
	})
	return out, nil
}

func hasTag(tags []string, want string) bool {
	for _, tag := range tags {
		if tag == want {
			return true
		}
	}
	return false
}

func shortID(id string) string {
	id = strings.TrimSpace(id)
	if len(id) > 8 {
		return id[:8]
	}
	return id
}
