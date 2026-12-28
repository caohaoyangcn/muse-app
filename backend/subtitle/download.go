package subtitle

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Download source identifiers accepted by the model downloader.
const (
	SourceAuto        = "auto"
	SourceModelScope  = "modelscope"
	SourceHFMirror    = "hf-mirror"
	SourceHuggingFace = "huggingface"
)

// Download status values reported to the settings page.
const (
	DownloadIdle        = "idle"
	DownloadDownloading = "downloading"
	DownloadVerifying   = "verifying"
	DownloadError       = "error"
)

// DownloadState is the live state of one model download.
type DownloadState struct {
	ModelID         string  `json:"modelId"`
	Status          string  `json:"status"`
	Progress        float64 `json:"progress"` // 0..1 across all files
	DownloadedBytes int64   `json:"downloadedBytes"`
	TotalBytes      int64   `json:"totalBytes"`
	CurrentFile     string  `json:"currentFile,omitempty"`
	Source          string  `json:"source,omitempty"`
	Error           string  `json:"error,omitempty"`
	UpdatedAt       int64   `json:"updatedAt"`
}

// ModelStatus combines the static catalog entry with its local installation
// state and any active/last download.
type ModelStatus struct {
	ID          string        `json:"id"`
	Label       string        `json:"label"`
	Description string        `json:"description"`
	SizeBytes   int64         `json:"sizeBytes"`
	Recommended bool          `json:"recommended"`
	Installed   bool          `json:"installed"`
	Path        string        `json:"path"`
	Download    DownloadState `json:"download"`
}

type downloadJob struct {
	cancel   context.CancelFunc
	done     chan struct{}
	lastEmit time.Time
}

// ModelManager owns the model catalog and on-demand downloads into the Muse
// data directory. Downloads are serialized: one large file transfer at a time
// keeps progress reporting simple and avoids saturating the connection.
type ModelManager struct {
	dataDir string
	log     *slog.Logger
	emit    func(string, ...any)
	now     func() time.Time

	mu      sync.Mutex
	catalog []ModelSpec
	states  map[string]DownloadState
	jobs    map[string]*downloadJob

	httpClient *http.Client
	urlFor     func(repo, source, filename string) string
}

// NewModelManager creates a model manager rooted at dataDir. emit is the app
// event emitter (for example Wails' runtime.EventsEmit); it is called with
// "subtitle:model:updated" and the model id.
func NewModelManager(dataDir string, emit func(string, ...any), log *slog.Logger) *ModelManager {
	if log == nil {
		log = slog.Default()
	}
	transport := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: (&net.Dialer{
			Timeout:   30 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		TLSHandshakeTimeout:   20 * time.Second,
		ResponseHeaderTimeout: 30 * time.Second,
		IdleConnTimeout:       90 * time.Second,
		ForceAttemptHTTP2:     true,
	}
	return &ModelManager{
		dataDir:    dataDir,
		log:        log,
		emit:       emit,
		now:        time.Now,
		catalog:    DefaultModelCatalog(),
		states:     map[string]DownloadState{},
		jobs:       map[string]*downloadJob{},
		httpClient: &http.Client{Transport: transport},
		urlFor:     defaultModelFileURL,
	}
}

// SetProxyFunc makes downloads follow the app's system-proxy resolver instead
// of only the process environment. Call it before starting a download; a nil
// function leaves the environment fallback in place.
func (m *ModelManager) SetProxyFunc(proxy func(*http.Request) (*url.URL, error)) {
	if proxy == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if transport, ok := m.httpClient.Transport.(*http.Transport); ok {
		transport.Proxy = proxy
	}
}

// NormalizeDownloadSource lowercases and validates a download source name.
func NormalizeDownloadSource(source string) string {
	switch strings.ToLower(strings.TrimSpace(source)) {
	case "", SourceAuto:
		return SourceAuto
	case SourceModelScope:
		return SourceModelScope
	case SourceHFMirror:
		return SourceHFMirror
	case SourceHuggingFace:
		return SourceHuggingFace
	default:
		return ""
	}
}

func sourcesFor(source string) []string {
	switch NormalizeDownloadSource(source) {
	case SourceModelScope:
		return []string{SourceModelScope}
	case SourceHFMirror:
		return []string{SourceHFMirror}
	case SourceHuggingFace:
		return []string{SourceHuggingFace}
	default:
		// Mainland-friendly order: ModelScope is reachable directly and serves
		// the same LFS objects; the mirror and official Hub are fallbacks.
		return []string{SourceModelScope, SourceHFMirror, SourceHuggingFace}
	}
}

func sourceLabel(source string) string {
	switch source {
	case SourceModelScope:
		return "ModelScope"
	case SourceHFMirror:
		return "HF-Mirror"
	case SourceHuggingFace:
		return "Hugging Face"
	default:
		return source
	}
}

func defaultModelFileURL(repo, source, filename string) string {
	file := url.PathEscape(filename)
	switch source {
	case SourceModelScope:
		return "https://www.modelscope.cn/api/v1/models/" + repo +
			"/repo?Revision=master&FilePath=" + url.QueryEscape(filename)
	case SourceHFMirror:
		return "https://hf-mirror.com/" + repo + "/resolve/main/" + file
	default:
		return "https://huggingface.co/" + repo + "/resolve/main/" + file
	}
}

func (m *ModelManager) specByID(modelID string) (ModelSpec, bool) {
	modelID = strings.TrimSpace(modelID)
	for _, spec := range m.catalog {
		if spec.ID == modelID {
			return spec, true
		}
	}
	return ModelSpec{}, false
}

// Catalog returns a copy of the configured model catalog.
func (m *ModelManager) Catalog() []ModelSpec {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]ModelSpec, len(m.catalog))
	copy(out, m.catalog)
	return out
}

func (m *ModelManager) emptyState(spec ModelSpec) DownloadState {
	return DownloadState{
		ModelID:    spec.ID,
		Status:     DownloadIdle,
		TotalBytes: spec.TotalSize(),
		UpdatedAt:  m.now().UnixMilli(),
	}
}

// Snapshot lists every catalog model with its installed/download state.
func (m *ModelManager) Snapshot() []ModelStatus {
	m.mu.Lock()
	states := make(map[string]DownloadState, len(m.states))
	for id, state := range m.states {
		states[id] = state
	}
	catalog := make([]ModelSpec, len(m.catalog))
	copy(catalog, m.catalog)
	m.mu.Unlock()

	out := make([]ModelStatus, 0, len(catalog))
	for _, spec := range catalog {
		dir := ModelDir(m.dataDir, spec.ID)
		installed := modelFilesPresent(dir, spec)
		state, ok := states[spec.ID]
		if !ok {
			state = m.emptyState(spec)
		}
		if installed {
			state = DownloadState{
				ModelID:         spec.ID,
				Status:          DownloadIdle,
				Progress:        1,
				DownloadedBytes: spec.TotalSize(),
				TotalBytes:      spec.TotalSize(),
				UpdatedAt:       m.now().UnixMilli(),
			}
		}
		out = append(out, ModelStatus{
			ID:          spec.ID,
			Label:       spec.Label,
			Description: spec.Description,
			SizeBytes:   spec.TotalSize(),
			Recommended: spec.Recommended,
			Installed:   installed,
			Path:        dir,
			Download:    state,
		})
	}
	return out
}

// State returns the current download state for one model.
func (m *ModelManager) State(modelID string) DownloadState {
	m.mu.Lock()
	defer m.mu.Unlock()
	if spec, ok := m.specByID(modelID); ok {
		if state, ok := m.states[modelID]; ok {
			return state
		}
		return m.emptyState(spec)
	}
	return DownloadState{ModelID: modelID, Status: DownloadIdle}
}

// Installed reports whether the model directory contains every manifest file
// with the pinned size.
func (m *ModelManager) Installed(modelID string) bool {
	spec, ok := m.specByID(modelID)
	if !ok {
		return false
	}
	return modelFilesPresent(ModelDir(m.dataDir, spec.ID), spec)
}

// Start begins (or resumes) downloading modelID from source. Partial `.part`
// files left by a previous run or cancellation are resumed with Range.
func (m *ModelManager) Start(modelID, source string) (DownloadState, error) {
	spec, ok := m.specByID(modelID)
	if !ok {
		return DownloadState{}, fmt.Errorf("未知的字幕模型：%s", modelID)
	}
	normalizedSource := NormalizeDownloadSource(source)
	if normalizedSource == "" {
		return DownloadState{}, fmt.Errorf("不支持的下载源：%s", source)
	}

	m.mu.Lock()
	if _, exists := m.jobs[spec.ID]; exists {
		state := m.states[spec.ID]
		m.mu.Unlock()
		return state, fmt.Errorf("该模型正在下载中")
	}
	if len(m.jobs) > 0 {
		m.mu.Unlock()
		return DownloadState{}, fmt.Errorf("已有模型正在下载，请等待完成或取消后再试")
	}
	if modelFilesPresent(ModelDir(m.dataDir, spec.ID), spec) {
		state := DownloadState{
			ModelID:         spec.ID,
			Status:          DownloadIdle,
			Progress:        1,
			DownloadedBytes: spec.TotalSize(),
			TotalBytes:      spec.TotalSize(),
			UpdatedAt:       m.now().UnixMilli(),
		}
		m.states[spec.ID] = state
		m.mu.Unlock()
		return state, fmt.Errorf("模型已下载，无需重复下载")
	}
	ctx, cancel := context.WithCancel(context.Background())
	job := &downloadJob{cancel: cancel, done: make(chan struct{})}
	m.jobs[spec.ID] = job
	state := DownloadState{
		ModelID:    spec.ID,
		Status:     DownloadDownloading,
		TotalBytes: spec.TotalSize(),
		Source:     normalizedSource,
		UpdatedAt:  m.now().UnixMilli(),
	}
	m.states[spec.ID] = state
	job.lastEmit = m.now()
	m.mu.Unlock()
	m.notify(spec.ID)

	go m.runDownload(ctx, job, spec, normalizedSource)
	return state, nil
}

// Cancel stops an active download. Partial files are kept for a later resume.
func (m *ModelManager) Cancel(modelID string) (DownloadState, error) {
	modelID = strings.TrimSpace(modelID)
	m.mu.Lock()
	job := m.jobs[modelID]
	if job != nil {
		job.cancel()
	}
	m.mu.Unlock()
	if job != nil {
		<-job.done
	}
	state := m.State(modelID)
	return state, nil
}

// Delete cancels any active download and removes the downloaded model files.
func (m *ModelManager) Delete(modelID string) error {
	spec, ok := m.specByID(modelID)
	if !ok {
		return fmt.Errorf("未知的字幕模型：%s", modelID)
	}
	if _, err := m.Cancel(spec.ID); err != nil {
		return err
	}
	dir := ModelDir(m.dataDir, spec.ID)
	if err := os.RemoveAll(dir); err != nil {
		return fmt.Errorf("删除模型文件失败：%w", err)
	}
	m.mu.Lock()
	delete(m.states, spec.ID)
	m.mu.Unlock()
	m.notify(spec.ID)
	return nil
}

func (m *ModelManager) notify(modelID string) {
	if m.emit != nil {
		m.emit("subtitle:model:updated", modelID)
	}
}

// setState updates the visible state and throttles progress events so the UI
// refetches a few times per second rather than per 128 KB chunk.
func (m *ModelManager) setState(job *downloadJob, state DownloadState, force bool) {
	now := m.now()
	state.UpdatedAt = now.UnixMilli()
	shouldEmit := force
	m.mu.Lock()
	if current, ok := m.jobs[state.ModelID]; ok && current == job {
		if force || now.Sub(job.lastEmit) >= 250*time.Millisecond {
			shouldEmit = true
			job.lastEmit = now
		}
	} else if job != nil {
		// The job was canceled/deleted; do not resurrect its state.
		m.mu.Unlock()
		return
	}
	m.states[state.ModelID] = state
	m.mu.Unlock()
	if shouldEmit {
		m.notify(state.ModelID)
	}
}

func (m *ModelManager) finishJob(specID string, job *downloadJob, state *DownloadState, force bool) {
	m.mu.Lock()
	if current, ok := m.jobs[specID]; ok && current == job {
		delete(m.jobs, specID)
	}
	if state == nil {
		delete(m.states, specID)
	} else {
		state.UpdatedAt = m.now().UnixMilli()
		m.states[specID] = *state
	}
	m.mu.Unlock()
	if force {
		m.notify(specID)
	}
}

func (m *ModelManager) runDownload(ctx context.Context, job *downloadJob, spec ModelSpec, source string) {
	defer close(job.done)

	dir := ModelDir(m.dataDir, spec.ID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		m.finishJob(spec.ID, job, &DownloadState{
			ModelID: spec.ID, Status: DownloadError, TotalBytes: spec.TotalSize(),
			Error: "无法创建模型目录：" + err.Error(),
		}, true)
		return
	}
	total := spec.TotalSize()
	var completed int64

	for _, file := range spec.Files {
		if ctx.Err() != nil {
			m.finishJob(spec.ID, job, nil, true)
			return
		}
		finalPath := filepath.Join(dir, file.Name)
		partPath := finalPath + ".part"

		if info, err := os.Stat(finalPath); err == nil && !info.IsDir() && info.Size() == file.Size {
			completed += file.Size
			continue
		} else if err == nil {
			_ = os.Remove(finalPath)
		}
		if info, err := os.Stat(partPath); err == nil {
			if info.IsDir() || info.Size() > file.Size {
				_ = os.RemoveAll(partPath)
			} else if info.Size() == file.Size {
				m.setState(job, m.downloadState(spec, DownloadVerifying, float64(completed+file.Size), total, file.Name, source, ""), true)
				if err := verifyFileSHA256(partPath, file.SHA256); err != nil {
					_ = os.Remove(partPath)
					m.fail(spec, job, completed, file.Name, fmt.Sprintf("%s 校验失败（SHA-256 不匹配）", file.Name))
					return
				}
				if err := os.Rename(partPath, finalPath); err != nil {
					m.fail(spec, job, completed, file.Name, "保存模型文件失败："+err.Error())
					return
				}
				completed += file.Size
				m.setState(job, m.downloadState(spec, DownloadDownloading, float64(completed), total, "", source, ""), true)
				continue
			}
		}

		sources := sourcesFor(source)
		var failures []string
		downloaded := false
		for _, src := range sources {
			if ctx.Err() != nil {
				m.finishJob(spec.ID, job, nil, true)
				return
			}
			link := m.urlFor(spec.Repo, src, file.Name)
			m.setState(job, m.downloadState(spec, DownloadDownloading, float64(completed), total, file.Name, src, ""), true)
			err := m.downloadFile(ctx, link, partPath, file.Size, func(written int64) {
				m.setState(job, m.downloadState(spec, DownloadDownloading, float64(completed+written), total, file.Name, src, ""), false)
			})
			if err == nil {
				downloaded = true
				break
			}
			if ctx.Err() != nil {
				m.finishJob(spec.ID, job, nil, true)
				return
			}
			failures = append(failures, sourceLabel(src)+": "+err.Error())
			m.log.Warn("subtitle model source failed", "model", spec.ID, "file", file.Name, "source", src, "err", err)
		}
		if !downloaded {
			msg := "下载失败"
			if len(failures) > 0 {
				msg = "下载失败（" + strings.Join(failures, "；") + "）"
			}
			m.fail(spec, job, completed, file.Name, msg)
			return
		}

		m.setState(job, m.downloadState(spec, DownloadVerifying, float64(completed+file.Size), total, file.Name, source, ""), true)
		if err := verifyFileSHA256(partPath, file.SHA256); err != nil {
			_ = os.Remove(partPath)
			m.fail(spec, job, completed, file.Name, fmt.Sprintf("%s 校验失败（SHA-256 不匹配）", file.Name))
			return
		}
		if err := os.Rename(partPath, finalPath); err != nil {
			m.fail(spec, job, completed, file.Name, "保存模型文件失败："+err.Error())
			return
		}
		completed += file.Size
		m.setState(job, m.downloadState(spec, DownloadDownloading, float64(completed), total, "", source, ""), true)
	}

	m.finishJob(spec.ID, job, nil, true)
	m.log.Info("subtitle model downloaded", "model", spec.ID)
}

func (m *ModelManager) downloadState(spec ModelSpec, status string, downloaded float64, total int64, currentFile, source, errText string) DownloadState {
	progress := 0.0
	if total > 0 {
		progress = downloaded / float64(total)
		if progress > 1 {
			progress = 1
		}
	}
	return DownloadState{
		ModelID:         spec.ID,
		Status:          status,
		Progress:        progress,
		DownloadedBytes: int64(downloaded),
		TotalBytes:      total,
		CurrentFile:     currentFile,
		Source:          source,
		Error:           errText,
	}
}

func (m *ModelManager) fail(spec ModelSpec, job *downloadJob, completed int64, currentFile, message string) {
	m.finishJob(spec.ID, job, &DownloadState{
		ModelID:         spec.ID,
		Status:          DownloadError,
		Progress:        float64(completed) / float64(spec.TotalSize()),
		DownloadedBytes: completed,
		TotalBytes:      spec.TotalSize(),
		CurrentFile:     currentFile,
		Error:           message,
	}, true)
}

func (m *ModelManager) downloadFile(ctx context.Context, link, dst string, expected int64, onBytes func(int64)) error {
	offset := int64(0)
	if info, err := os.Stat(dst); err == nil && !info.IsDir() {
		offset = info.Size()
		if offset > expected {
			_ = os.Remove(dst)
			offset = 0
		}
	} else if err != nil && !os.IsNotExist(err) {
		return err
	}
	if offset == expected {
		return nil
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "Muse/1.0")
	req.Header.Set("Accept-Encoding", "identity")
	if offset > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
	}
	resp, err := m.httpClient.Do(req)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return context.Canceled
		}
		return fmt.Errorf("请求失败：%w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusRequestedRangeNotSatisfiable && offset == expected {
		return nil
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
		detail := strings.TrimSpace(string(body))
		if detail != "" {
			return fmt.Errorf("HTTP %d: %s", resp.StatusCode, detail)
		}
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if resp.StatusCode == http.StatusOK && offset > 0 {
		// Server ignored Range: restart from zero.
		offset = 0
	}

	file, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()
	if offset == 0 {
		if err := file.Truncate(0); err != nil {
			return err
		}
	}
	if _, err := file.Seek(offset, io.SeekStart); err != nil {
		return err
	}

	written := offset
	if onBytes != nil {
		onBytes(written)
	}
	buf := make([]byte, 128*1024)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if _, err := file.Write(buf[:n]); err != nil {
				return err
			}
			written += int64(n)
			if onBytes != nil {
				onBytes(written)
			}
		}
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			return fmt.Errorf("读取下载流失败：%w", readErr)
		}
	}
	if err := file.Close(); err != nil {
		return err
	}
	if written != expected {
		return fmt.Errorf("下载不完整：已收到 %d / %d 字节", written, expected)
	}
	return nil
}

func verifyFileSHA256(path, expected string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	got := hex.EncodeToString(h.Sum(nil))
	if !strings.EqualFold(got, strings.TrimSpace(expected)) {
		return fmt.Errorf("sha256 mismatch: got %s want %s", got, expected)
	}
	return nil
}
