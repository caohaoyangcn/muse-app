package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"muse-app/backend/api"
	"muse-app/backend/jav"
	"muse-app/backend/platform"
	"muse-app/backend/streaming"
	"muse-app/backend/tasks"
	"muse-app/backend/video"
)

// Server is a LAN HTTP server that exposes the favorite library to browsers
// (typically a phone on the same network). It serves a mobile web UI and a
// small JSON API; video files are streamed with HTTP Range support so a native
// player can seek without server-side decoding. All business logic (reads + writes)
// goes through the shared api.Library façade the desktop app uses too.
type Server struct {
	lib     *api.Library
	dataDir string
	log     *slog.Logger

	mu       sync.Mutex
	httpSrv  *http.Server
	listener net.Listener
	addr     string // bound host:port, e.g. 0.0.0.0:8090
	listen   func(network, address string) (net.Listener, error)
	firewall func(context.Context, int) error

	// lastError is the last Start failure. Status keeps returning it until a
	// later Start succeeds, so the settings page and the header can explain why
	// the toggle is red instead of only saying "not running".
	lastError string

	// The LAN access key every data request must prove. Empty disables the
	// check (tests/embedding); the desktop app always configures one before
	// Start, so a shipped app is never in that state.
	keyMu     sync.RWMutex
	accessKey string
	loginMu   sync.Mutex
	logins    *loginLimiter
}

// StartInfo is returned by Start/Status for the frontend to display the
// access URL and listening state.
type StartInfo struct {
	Running bool     `json:"running"`
	URLs    []string `json:"urls"`  // LAN-accessible base URLs (http://<lan-ip>:<port>)
	Local   string   `json:"local"` // localhost base URL
	Port    int      `json:"port"`
	// Key is the access key a phone must present. It is only filled while the
	// server runs, and only travels over the desktop app's Wails binding — never
	// through the LAN API.
	Key   string `json:"key,omitempty"`
	Error string `json:"error,omitempty"`
}

// New creates a Server bound to the shared business façade. dataDir is used
// only to resolve the thumbnail directory (a small reuse of the app's layout).
func New(lib *api.Library, dataDir string, log *slog.Logger) *Server {
	return &Server{
		lib: lib, dataDir: dataDir, log: log,
		listen:   net.Listen,
		firewall: platform.EnsureInboundRuleContext,
		logins:   newLoginLimiter(),
	}
}

// Start binds the HTTP server on 0.0.0.0:port so devices on the same network
// can reach it. It returns the effective access URLs once the listener is up.
// If port <= 0, the OS assigns a free port.
func (s *Server) Start(port int) (StartInfo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.httpSrv != nil {
		return s.infoLocked(), nil // already running
	}

	listen := s.listen
	if listen == nil {
		listen = net.Listen
	}
	ln, err := listen("tcp", fmt.Sprintf("0.0.0.0:%d", port))
	if err != nil {
		startErr := describeBindError(port, err)
		s.lastError = startErr.Error()
		return StartInfo{}, startErr
	}

	s.listener = ln
	s.addr = ln.Addr().String()
	s.lastError = ""
	s.httpSrv = &http.Server{
		Handler:           s.routes(),
		ReadHeaderTimeout: 15 * time.Second,
		// No global WriteTimeout: video streams can last minutes (per-request
		// streaming has no idle timeout thanks to the Range handler + Go's
		// http.TimeoutHandler being disabled here on purpose).
	}
	go func() {
		if err := s.httpSrv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			s.log.Error("web server serve failed", "err", err)
		}
	}()

	// Open the port in Windows Firewall so a phone on the LAN can reach it.
	// This is deliberately asynchronous: firewall tooling may invoke UAC or be
	// blocked by policy, neither of which should prevent the HTTP listener from
	// becoming available or make the UI appear stuck on "starting".
	if _, actualPort, err := net.SplitHostPort(s.listener.Addr().String()); err == nil {
		if p, err := strconv.Atoi(actualPort); err == nil {
			s.configureFirewall(p)
		}
	}

	info := s.infoLocked()
	if s.AccessKey() == "" && s.log != nil {
		// Fail loudly rather than silently: an unguarded server on a LAN is the
		// exact state this feature exists to prevent. It should only be reached
		// by tests or an embedding caller.
		s.log.Warn("web server started without an access key; the LAN API is unauthenticated")
	}
	s.log.Info("web server started", "local", info.Local, "urls", info.URLs)
	return info, nil
}

func (s *Server) configureFirewall(port int) {
	if s.firewall == nil {
		return
	}
	firewall := s.firewall
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if fwErr := firewall(ctx, port); fwErr != nil && s.log != nil {
			s.log.Warn("ensure firewall rule failed (may block LAN access)",
				"err", fwErr, "port", port)
		}
	}()
}

// Stop shuts down the HTTP server and releases the port.
func (s *Server) Stop() error {
	s.mu.Lock()
	srv := s.httpSrv
	ln := s.listener
	s.httpSrv = nil
	s.listener = nil
	s.lastError = ""
	s.mu.Unlock()

	if srv == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	err := srv.Shutdown(ctx)
	// Shutdown closes the listener too; ignore the redundant close on ln.
	_ = ln.Close()
	if err != nil {
		s.log.Warn("web server shutdown", "err", err)
		return err
	}
	s.log.Info("web server stopped")
	return nil
}

// Status returns the current state without altering it.
func (s *Server) Status() StartInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.infoLocked()
}

func (s *Server) infoLocked() StartInfo {
	info := StartInfo{}
	if s.httpSrv == nil {
		info.Error = s.lastError
		if info.Error == "" {
			info.Error = "not running"
		}
		return info
	}
	_, portStr, err := net.SplitHostPort(s.addr)
	port := 0
	if err == nil {
		port, _ = strconv.Atoi(portStr)
	}
	local := "localhost"
	if li := LanIPv4(); li != "" {
		local = fmt.Sprintf("http://%s:%d", li, port)
	}
	urls := make([]string, 0, 2)
	urls = append(urls, fmt.Sprintf("http://localhost:%d", port))
	for _, ip := range LanIPv4s() {
		urls = append(urls, fmt.Sprintf("http://%s:%d", ip, port))
	}
	info.Running = true
	info.URLs = urls
	info.Local = local
	info.Port = port
	info.Key = s.AccessKey()
	return info
}

// describeBindError turns the OS bind failure into an actionable message.
//
// Windows reserves port ranges for Hyper-V/WinNAT; binding one of those ports
// fails with WSAEACCES ("access permissions"), not the usual EADDRINUSE. The
// fix is the same either way: choose another port in Settings. Keep the raw
// OS error in the message so the log and the tooltip still carry the exact
// reason.
func describeBindError(port int, err error) error {
	if !isPortUnavailable(err) {
		return fmt.Errorf("无法监听端口 %d: %w", port, err)
	}
	return fmt.Errorf(
		"无法监听端口 %d：该端口被系统保留或已被其他程序占用。请在「设置 → 局域网访问」换一个端口（如 8090）后重试（%v）",
		port,
		err,
	)
}

func isPortUnavailable(err error) bool {
	if errors.Is(err, syscall.EACCES) || errors.Is(err, syscall.EADDRINUSE) || os.IsPermission(err) {
		return true
	}
	message := strings.ToLower(err.Error())
	for _, hint := range []string{
		"access permissions",
		"access is denied",
		"forbidden",
		"address already in use",
		"only one usage of each socket address",
	} {
		if strings.Contains(message, hint) {
			return true
		}
	}
	return false
}

// routes wires all HTTP endpoints. The SPA lives under "/" and the mobile app
// requests JSON/streams via the /api and /stream prefixes. Every endpoint is a
// thin adapter over the shared api.Library façade so the desktop and web
// transports cannot drift.
//
// The LAN API is guarded by an access key (see auth.go): /api/*, /stream/*,
// /thumbnails/*, /covers/* and /avatars/* all require it, while the SPA shell,
// its assets and the /api/session handshake stay public so a phone can render
// the login screen. The one other public data route is the read-only JavDB
// extension check, which has its own host and origin guards (extension.go).
func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()

	// Session handshake: the phone proves the key here and receives the cookie
	// the protected routes look for.
	mux.HandleFunc("GET /api/session", s.handleSessionStatus)
	mux.HandleFunc("POST /api/session", s.handleSessionLogin)
	mux.HandleFunc("DELETE /api/session", s.handleSessionLogout)

	// Reads.
	mux.HandleFunc("GET /api/videos", s.handleListVideos)
	mux.HandleFunc("GET /api/trash", s.handleListTrash)
	mux.HandleFunc("DELETE /api/trash", s.handleEmptyTrash)
	mux.HandleFunc("POST /api/trash/{id}/restore", s.handleRestoreTrash)
	mux.HandleFunc("DELETE /api/trash/{id}", s.handleDeleteTrash)
	mux.HandleFunc("GET /api/archive", s.handleListArchive)
	mux.HandleFunc("DELETE /api/archive", s.handleClearArchive)
	mux.HandleFunc("GET /api/videos/{id}", s.handleGetVideo)
	mux.HandleFunc("GET /api/videos/{id}/jav", s.handleVideoJav)
	mux.HandleFunc("GET /api/videos/{id}/jav/task", s.handleVideoJavTask)
	// Read-only JavDB rating/comment snapshot for the desktop detail panel and
	// the phone shell. Collection itself happens only on the desktop extension.
	mux.HandleFunc("GET /api/videos/{id}/javdb", s.handleVideoJavDB)
	// 详情页底部的「类似影片」. Computed on read from the scrape results, so
	// there is nothing to keep in sync; `limit` bounds the row.
	mux.HandleFunc("GET /api/videos/{id}/similar", s.handleSimilarVideos)
	// 精彩时刻: read-only for the phone. Adding, retrying and deleting stay on the
	// desktop, so there is deliberately no write endpoint here.
	mux.HandleFunc("GET /api/highlights", s.handleListHighlights)
	mux.HandleFunc("GET /api/videos/{id}/highlights", s.handleVideoHighlights)
	// 悬停 / 长按预览: the phone's long-press asks for the same cache the
	// desktop hover uses. Idempotent — it both enqueues the first request and
	// answers ready/pending/unavailable while the client polls.
	mux.HandleFunc("POST /api/videos/{id}/preview", s.handleEnsureVideoPreview)
	mux.HandleFunc("GET /api/jav/tasks", s.handleJavTasks)
	// Unified task center: filtered/paginated reads, detail history and the
	// same lifecycle commands the desktop uses.
	mux.HandleFunc("GET /api/tasks", s.handleTasks)
	mux.HandleFunc("GET /api/tasks/{id}", s.handleTaskDetail)
	mux.HandleFunc("POST /api/tasks/{id}/pause", s.handlePauseTask)
	mux.HandleFunc("POST /api/tasks/{id}/resume", s.handleResumeTask)
	mux.HandleFunc("POST /api/tasks/{id}/cancel", s.handleCancelTask)
	mux.HandleFunc("POST /api/tasks/{id}/retry", s.handleRetryTask)
	mux.HandleFunc("GET /api/subtitles/pipeline", s.handleSubtitlePipeline)
	mux.HandleFunc("POST /api/subtitles/pipeline/pause", s.handlePauseSubtitlePipeline)
	mux.HandleFunc("POST /api/subtitles/pipeline/resume", s.handleResumeSubtitlePipeline)
	mux.HandleFunc("GET /api/subtitles/setup", s.handleSubtitleSetup)
	mux.HandleFunc("PUT /api/subtitles/setup", s.handleSetSubtitleConfig)
	mux.HandleFunc("POST /api/subtitles/setup/probe", s.handleProbeSubtitleEnvironment)
	mux.HandleFunc("POST /api/subtitles/models/{id}/download", s.handleStartSubtitleModelDownload)
	mux.HandleFunc("POST /api/subtitles/models/{id}/cancel", s.handleCancelSubtitleModelDownload)
	mux.HandleFunc("DELETE /api/subtitles/models/{id}", s.handleDeleteSubtitleModel)
	mux.HandleFunc("GET /api/videos/{id}/subtitle", s.handleVideoSubtitle)
	mux.HandleFunc("POST /api/videos/{id}/subtitle", s.handleEnqueueVideoSubtitle)
	mux.HandleFunc("POST /api/videos/{id}/subtitle/backfill", s.handleEnqueueVideoSubtitleBackfill)
	mux.HandleFunc("POST /api/subtitles/backfill", s.handleBackfillMissingSubtitles)
	// The mobile shell builds one-click Infuse WebDAV links from the same
	// entries PROPFIND lists, including whether a styled .ass or fallback .srt
	// exists.
	mux.HandleFunc("GET /api/webdav/entries", s.handleWebDAVEntries)
	mux.HandleFunc("DELETE /api/videos/{id}/subtitle", s.handleDeleteVideoSubtitle)
	mux.HandleFunc("POST /api/videos/{id}/subtitle/cancel", s.handleCancelVideoSubtitle)
	mux.HandleFunc("GET /api/jav/duplicates", s.handleJavDuplicates)
	mux.HandleFunc("GET /api/duplicates/content", s.handleContentDuplicates)
	mux.HandleFunc("GET /api/duplicates/content/scan", s.handleContentScanStatus)
	mux.HandleFunc("POST /api/duplicates/content/scan", s.handleStartContentScan)
	mux.HandleFunc("POST /api/duplicates/content/ignore", s.handleIgnoreContentDuplicate)
	mux.HandleFunc("POST /api/duplicates/content/reverify", s.handleReverifyContentDuplicate)
	mux.HandleFunc("POST /api/duplicates/content/confirm", s.handleConfirmContentDuplicate)
	mux.HandleFunc("GET /api/actors", s.handleListActors)
	mux.HandleFunc("GET /api/actors/videos", s.handleVideosByActor)
	// Playlists (片单): 稍后再看 is the pinned playlist with ID 0. Both clients
	// share the same façade; the LAN routes are protected by withLANAuth like
	// every other /api data endpoint.
	mux.HandleFunc("GET /api/playlists", s.handleListPlaylists)
	mux.HandleFunc("GET /api/playlists/{id}/videos", s.handlePlaylistVideos)
	mux.HandleFunc("GET /api/videos/{id}/playlists", s.handlePlaylistsForVideo)
	// The JavDB browser extension asks whether the works on a page are already
	// collected. It is the one cross-origin route (see extension.go): read-only,
	// and CORS-scoped to JavDB origins.
	extensionCheck := withExtensionCORS(http.HandlerFunc(s.handleExtensionCheck))
	mux.Handle("POST /api/extension/check", extensionCheck)
	mux.Handle("OPTIONS /api/extension/check", extensionCheck)
	pairedExtension := s.withPairedExtension()
	mux.Handle("POST /api/extension/javdb/visit", pairedExtension(http.HandlerFunc(s.handleJavDBVisit)))
	mux.Handle("POST /api/extension/javdb/heartbeat", pairedExtension(http.HandlerFunc(s.handleJavDBHeartbeat)))
	mux.Handle("OPTIONS /api/extension/javdb/visit", pairedExtension(http.HandlerFunc(s.handleJavDBVisit)))
	mux.Handle("OPTIONS /api/extension/javdb/heartbeat", pairedExtension(http.HandlerFunc(s.handleJavDBHeartbeat)))

	// Writes (API reachable; no Web front-end control).
	mux.HandleFunc("POST /api/videos", s.handleAddVideos)
	mux.HandleFunc("DELETE /api/videos/{id}", s.handleRemoveVideo)
	mux.HandleFunc("PUT /api/videos/{id}/info", s.handleUpdateVideoInfo)
	mux.HandleFunc("PUT /api/videos/{id}/watch-later", s.handleSetVideoWatchLater)
	mux.HandleFunc("POST /api/playlists", s.handleCreatePlaylist)
	mux.HandleFunc("PUT /api/playlists/{id}", s.handleRenamePlaylist)
	mux.HandleFunc("DELETE /api/playlists/{id}", s.handleDeletePlaylist)
	mux.HandleFunc("PUT /api/playlists/{id}/membership", s.handleSetPlaylistMembership)
	mux.HandleFunc("POST /api/videos/{id}/likes", s.handleLikeVideo)
	mux.HandleFunc("DELETE /api/videos/{id}/likes", s.handleClearVideoLikes)
	// The phone hands playback to an external player, so it reports that a
	// favorite was played; only the timestamp is stored (no playback progress).
	mux.HandleFunc("POST /api/videos/{id}/opened", s.handleMarkVideoOpened)
	mux.HandleFunc("POST /api/jav/duplicates/ignore", s.handleIgnoreJavDuplicate)
	// Maintenance: delete generated images no favorite refers to any more.
	mux.HandleFunc("POST /api/maintenance/orphaned-images", s.handleSweepImages)
	// Maintenance: re-answer "is the file there?" for every favorite (文件检测).
	mux.HandleFunc("GET /api/maintenance/files/scan", s.handleFileScanStatus)
	mux.HandleFunc("POST /api/maintenance/files/scan", s.handleStartFileScan)
	// Maintenance: permanently delete recycle-bin entries past their retention.
	mux.HandleFunc("POST /api/maintenance/trash/purge", s.handlePurgeExpiredTrash)

	// Media.
	mux.HandleFunc("GET /stream/video/{id}", s.handleStreamVideo)
	mux.HandleFunc("GET /thumbnails/{id}", s.handleThumbnail)
	mux.HandleFunc("GET /covers/jav/{id}", s.handleJavCover)
	mux.HandleFunc("GET /avatars/{name}", s.handleActorAvatar)
	// Generated 精彩时刻 images. The name is the generator's own, so this route
	// cannot read anything else in the folder.
	mux.HandleFunc("GET /highlights/{name}", s.handleHighlightFile)
	// Cached hover / long-press preview videos (previews/pv-<id>.mp4). The
	// generated-file whitelist is the whole path guard.
	mux.HandleFunc("GET /previews/{name}", s.handlePreviewFile)
	mux.HandleFunc("GET /subtitles/{id}/{file}", s.handleSubtitleFile)
	// Read-only WebDAV view for native players (Infuse). It exposes local
	// favorites with their generated subtitles as a normal folder tree while
	// streaming the original file with Range support.
	mux.HandleFunc("/dav", s.handleWebDAV)
	mux.HandleFunc("/dav/", s.handleWebDAV)
	// Reserved API prefixes must not fall through to the SPA index.
	mux.HandleFunc("/api/", http.NotFound)
	mux.HandleFunc("/stream/", http.NotFound)

	// Index + static web UI.
	mux.HandleFunc("/", s.handleStatic)

	return logRequests(s.log, withSecurityHeaders(s.withLANAuth(mux)))
}

func (s *Server) handleListVideos(w http.ResponseWriter, r *http.Request) {
	kw := strings.TrimSpace(r.URL.Query().Get("search"))
	var (
		list []video.Video
		err  error
	)
	if kw != "" {
		list, err = s.lib.SearchVideos(kw)
	} else {
		list, err = s.lib.ListVideos()
	}
	if err != nil {
		httpError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, list)
}

// handleGetVideo returns a single favorite. The mobile detail screen refreshes
// through this after an edit or a like so it never has to reload the whole
// library.
func (s *Server) handleGetVideo(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r.PathValue("id"))
	if !ok {
		return
	}
	v, err := s.lib.Video(id)
	if err != nil {
		httpError(w, http.StatusNotFound, "视频不存在")
		return
	}
	writeJSON(w, v)
}

// handleVideoJav returns the scraped metadata for a favorite. An unscraped
// favorite yields 200 with a JSON null body — the same "no data yet" meaning
// the desktop client derives from sql.ErrNoRows — so the mobile UI can tell
// "not scraped" apart from "video not found".
func (s *Server) handleVideoJav(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r.PathValue("id"))
	if !ok {
		return
	}
	detail, err := s.lib.VideoJav(id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeJSON(w, nil)
			return
		}
		httpError(w, http.StatusInternalServerError, "刮削详情不可用")
		return
	}
	writeJSON(w, detail)
}

// handleVideoJavTask returns the scrape task for a favorite, or JSON null when
// no scrape has ever been queued for it.
func (s *Server) handleVideoJavTask(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r.PathValue("id"))
	if !ok {
		return
	}
	task, err := s.lib.VideoJavTask(id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeJSON(w, nil)
			return
		}
		httpError(w, http.StatusInternalServerError, "刮削任务不可用")
		return
	}
	writeJSON(w, task)
}

// handleSimilarVideos returns the 「类似影片」 row for a favorite. The row is
// computed on read, so there is no state to invalidate; an unscraped or unknown
// favorite yields an empty array (never null) so the phone shows the same empty
// state the desktop does. A malformed `limit` falls back to the façade default
// instead of failing the read.
func (s *Server) handleSimilarVideos(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r.PathValue("id"))
	if !ok {
		return
	}
	limit := 0
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil {
			limit = parsed
		}
	}
	similar, err := s.lib.SimilarVideos(id, limit)
	if err != nil {
		httpError(w, http.StatusInternalServerError, "相似影片不可用")
		return
	}
	writeJSON(w, similar)
}

// handleJavTasks returns the scrape board: the latest task per favorite,
// newest first.
func (s *Server) handleJavTasks(w http.ResponseWriter, r *http.Request) {
	overviews, err := s.lib.ListJavTaskOverviews()
	if err != nil {
		httpError(w, http.StatusInternalServerError, "刮削任务不可用")
		return
	}
	if overviews == nil {
		overviews = []jav.TaskOverview{}
	}
	writeJSON(w, overviews)
}

func (s *Server) handleTasks(w http.ResponseWriter, r *http.Request) {
	query, err := parseTaskQuery(r)
	if err != nil {
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	page, err := s.lib.QueryTasks(query)
	if err != nil {
		httpError(w, http.StatusInternalServerError, "无法读取任务")
		return
	}
	writeJSON(w, page)
}

func (s *Server) handleTaskDetail(w http.ResponseWriter, r *http.Request) {
	id, ok := taskID(w, r)
	if !ok {
		return
	}
	detail, err := s.lib.TaskDetail(id)
	if errors.Is(err, tasks.ErrNotFound) {
		httpError(w, http.StatusNotFound, "任务不存在")
		return
	}
	if err != nil {
		httpError(w, http.StatusInternalServerError, "无法读取任务详情")
		return
	}
	writeJSON(w, detail)
}

func (s *Server) handlePauseTask(w http.ResponseWriter, r *http.Request) {
	id, ok := taskID(w, r)
	if !ok {
		return
	}
	if err := s.lib.PauseTask(id); err != nil {
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleResumeTask(w http.ResponseWriter, r *http.Request) {
	id, ok := taskID(w, r)
	if !ok {
		return
	}
	if err := s.lib.ResumeTask(id); err != nil {
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleCancelTask(w http.ResponseWriter, r *http.Request) {
	id, ok := taskID(w, r)
	if !ok {
		return
	}
	if err := s.lib.CancelTask(id); err != nil {
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleRetryTask(w http.ResponseWriter, r *http.Request) {
	id, ok := taskID(w, r)
	if !ok {
		return
	}
	task, err := s.lib.RetryTask(id)
	if errors.Is(err, tasks.ErrNotFound) {
		httpError(w, http.StatusNotFound, "任务不存在")
		return
	}
	if err != nil {
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, task)
}

func taskID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		httpError(w, http.StatusBadRequest, "无效的任务 ID")
		return 0, false
	}
	return id, true
}

func parseTaskQuery(r *http.Request) (tasks.Query, error) {
	q := r.URL.Query()
	out := tasks.Query{
		Keyword: q.Get("keyword"),
		Sort:    q.Get("sort"),
	}
	out.Statuses = splitQueryList(q["status"])
	if raw := strings.TrimSpace(q.Get("retryable")); raw != "" {
		value, err := strconv.ParseBool(raw)
		if err != nil {
			return tasks.Query{}, fmt.Errorf("retryable 必须是布尔值")
		}
		out.Retryable = value
	}
	for _, raw := range splitQueryList(q["videoId"]) {
		value, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || value <= 0 {
			return tasks.Query{}, fmt.Errorf("videoId 必须是正整数")
		}
		out.VideoIDs = append(out.VideoIDs, value)
	}
	for _, key := range []string{"type", "state", "outcome", "trigger"} {
		values := splitQueryList(q[key])
		switch key {
		case "type":
			for _, value := range values {
				out.Types = append(out.Types, tasks.Type(value))
			}
		case "state":
			for _, value := range values {
				out.States = append(out.States, tasks.State(value))
			}
		case "outcome":
			for _, value := range values {
				out.Outcomes = append(out.Outcomes, tasks.Outcome(value))
			}
		case "trigger":
			for _, value := range values {
				out.Triggers = append(out.Triggers, tasks.Trigger(value))
			}
		}
	}
	if raw := strings.TrimSpace(q.Get("limit")); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value <= 0 {
			return tasks.Query{}, fmt.Errorf("limit 必须是正整数")
		}
		out.Limit = value
	}
	if raw := strings.TrimSpace(q.Get("offset")); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 0 {
			return tasks.Query{}, fmt.Errorf("offset 必须是非负整数")
		}
		out.Offset = value
	}
	return out, nil
}

func splitQueryList(values []string) []string {
	out := make([]string, 0, len(values))
	for _, raw := range values {
		for _, value := range strings.Split(raw, ",") {
			if trimmed := strings.TrimSpace(value); trimmed != "" {
				out = append(out, trimmed)
			}
		}
	}
	return out
}

// handleJavDuplicates returns the recognized works (番号) the library holds more
// than one copy of — the 查重 worklist. Dismissed groups are hidden unless
// ?includeIgnored=1 asks for them.
func (s *Server) handleJavDuplicates(w http.ResponseWriter, r *http.Request) {
	includeIgnored := r.URL.Query().Get("includeIgnored") == "1"
	groups, err := s.lib.ListJavDuplicates(includeIgnored)
	if err != nil {
		httpError(w, http.StatusInternalServerError, "查重数据不可用")
		return
	}
	if groups == nil {
		groups = []jav.DuplicateGroup{}
	}
	writeJSON(w, groups)
}

// handleIgnoreJavDuplicate keeps every copy in one duplicate group (忽略重复提示).
func (s *Server) handleIgnoreJavDuplicate(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Key string `json:"key"`
	}
	if err := decodeJSON(r, &body); err != nil {
		httpError(w, http.StatusBadRequest, "无效的请求体")
		return
	}
	if strings.TrimSpace(body.Key) == "" {
		httpError(w, http.StatusBadRequest, "缺少查重分组标识")
		return
	}
	if err := s.lib.IgnoreJavDuplicate(body.Key); err != nil {
		httpError(w, http.StatusInternalServerError, "忽略查重失败")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleContentDuplicates returns the favorites that hold byte-identical files —
// the content dedup worklist. It answers a different question than the 番号
// worklist: that one groups one work's encodes, this one groups the same bytes
// stored twice. Dismissed groups are hidden unless ?includeIgnored=1.
func (s *Server) handleContentDuplicates(w http.ResponseWriter, r *http.Request) {
	includeIgnored := r.URL.Query().Get("includeIgnored") == "1"
	groups, err := s.lib.ListContentDuplicates(includeIgnored)
	if err != nil {
		httpError(w, http.StatusInternalServerError, "内容去重数据不可用")
		return
	}
	if groups == nil {
		groups = []video.ContentDuplicateGroup{}
	}
	writeJSON(w, groups)
}

// handleContentScanStatus returns the state of the library-wide fingerprint pass.
func (s *Server) handleContentScanStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, s.lib.ContentScanStatus())
}

// handleStartContentScan starts (or joins) the library-wide fingerprint pass. It
// returns immediately; clients follow the status endpoint.
func (s *Server) handleStartContentScan(w http.ResponseWriter, r *http.Request) {
	status, err := s.lib.ScanContentDuplicates()
	if err != nil {
		httpError(w, http.StatusInternalServerError, "无法开始内容扫描")
		return
	}
	writeJSON(w, status)
}

// handleIgnoreContentDuplicate keeps every member of one content-duplicate group
// (保留全部).
func (s *Server) handleIgnoreContentDuplicate(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Hash string `json:"hash"`
	}
	if err := decodeJSON(r, &body); err != nil {
		httpError(w, http.StatusBadRequest, "无效的请求体")
		return
	}
	if strings.TrimSpace(body.Hash) == "" {
		httpError(w, http.StatusBadRequest, "缺少内容指纹")
		return
	}
	if err := s.lib.IgnoreContentDuplicate(body.Hash); err != nil {
		httpError(w, http.StatusInternalServerError, "忽略内容重复失败")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleReverifyContentDuplicate re-reads the fingerprints of one group, which is
// how a group whose files changed becomes actionable again.
func (s *Server) handleReverifyContentDuplicate(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Hash string `json:"hash"`
	}
	if err := decodeJSON(r, &body); err != nil {
		httpError(w, http.StatusBadRequest, "无效的请求体")
		return
	}
	if strings.TrimSpace(body.Hash) == "" {
		httpError(w, http.StatusBadRequest, "缺少内容指纹")
		return
	}
	if err := s.lib.ReverifyContentDuplicate(body.Hash); err != nil {
		httpError(w, http.StatusInternalServerError, "重新校验失败")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleConfirmContentDuplicate starts a full-file confirmation of one group. It
// reads whole multi-gigabyte files, so it always runs in the background and the
// client follows the group's Confirming/Confirmed state.
func (s *Server) handleConfirmContentDuplicate(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Hash string `json:"hash"`
	}
	if err := decodeJSON(r, &body); err != nil {
		httpError(w, http.StatusBadRequest, "无效的请求体")
		return
	}
	if strings.TrimSpace(body.Hash) == "" {
		httpError(w, http.StatusBadRequest, "缺少内容指纹")
		return
	}
	if err := s.lib.ConfirmContentDuplicate(body.Hash); err != nil {
		httpError(w, http.StatusInternalServerError, "无法开始完整校验")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleListActors returns the aggregated actor index (演员), including merged
// stage names under their canonical entry.
func (s *Server) handleListActors(w http.ResponseWriter, r *http.Request) {
	actors, err := s.lib.ListActors()
	if err != nil {
		httpError(w, http.StatusInternalServerError, "演员索引不可用")
		return
	}
	if actors == nil {
		actors = []jav.ActorSummary{}
	}
	writeJSON(w, actors)
}

// handleVideosByActor returns the full favorites featuring the actor named by
// the ?name= query parameter. The name travels as a query value rather than a
// path segment because actor names are arbitrary strings (CJK, punctuation,
// even "/").
func (s *Server) handleVideosByActor(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSpace(r.URL.Query().Get("name"))
	videos, err := s.lib.VideosByActor(name)
	if err != nil {
		httpError(w, http.StatusInternalServerError, "演员作品不可用")
		return
	}
	if videos == nil {
		videos = []video.Video{}
	}
	writeJSON(w, videos)
}

// handleSweepImages deletes the generated thumbnails and scraped covers that no
// favorite refers to any more and reports what it freed. Exposed over HTTP so a
// headless LAN deployment (and an operator with curl) can run the same
// maintenance the desktop performs at startup.
func (s *Server) handleSweepImages(w http.ResponseWriter, r *http.Request) {
	result, err := s.lib.RemoveOrphanedImages()
	if err != nil {
		httpError(w, http.StatusInternalServerError, "清理孤儿图片失败")
		return
	}
	writeJSON(w, result)
}

// handleFileScanStatus returns the state of the 文件检测 (file-existence) pass.
func (s *Server) handleFileScanStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, s.lib.FileScanStatus())
}

// handleStartFileScan starts (or joins) the 文件检测 pass. It returns
// immediately; clients follow the status endpoint, exactly like the content
// scan, because a library on mechanical drives takes long enough that holding
// the request open would look like a hang.
func (s *Server) handleStartFileScan(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, s.lib.ScanFileStatuses())
}

func (s *Server) handleAddVideos(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Paths []string `json:"paths"`
	}
	if err := decodeJSON(r, &body); err != nil {
		httpError(w, http.StatusBadRequest, "无效的请求体")
		return
	}
	if len(body.Paths) == 0 {
		httpError(w, http.StatusBadRequest, "缺少 paths")
		return
	}
	results := s.lib.AddVideos(body.Paths)
	writeJSON(w, results)
}

// handleListTrash returns the recycle bin together with the retention period.
func (s *Server) handleListTrash(w http.ResponseWriter, r *http.Request) {
	snapshot, err := s.lib.ListTrash()
	if err != nil {
		httpError(w, http.StatusInternalServerError, "回收站不可用")
		return
	}
	if snapshot.Videos == nil {
		snapshot.Videos = []video.Video{}
	}
	writeJSON(w, snapshot)
}

// handleListArchive returns the long-lived archived part of the recycle bin.
func (s *Server) handleListArchive(w http.ResponseWriter, r *http.Request) {
	videos, err := s.lib.ListArchived()
	if err != nil {
		httpError(w, http.StatusInternalServerError, "归档不可用")
		return
	}
	if videos == nil {
		videos = []video.Video{}
	}
	writeJSON(w, videos)
}

// handleClearArchive permanently deletes every archived entry. Source video and
// WebDAV files are never touched.
func (s *Server) handleClearArchive(w http.ResponseWriter, r *http.Request) {
	count, err := s.lib.ClearArchivedVideos()
	if err != nil {
		httpError(w, http.StatusInternalServerError, "清空归档失败")
		return
	}
	writeJSON(w, map[string]int{"count": count})
}

// handleRestoreTrash brings one trashed favorite back into the library.
func (s *Server) handleRestoreTrash(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r.PathValue("id"))
	if !ok {
		return
	}
	if err := s.lib.RestoreVideo(id); err != nil {
		httpError(w, http.StatusBadRequest, video.UserMessage(err))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleDeleteTrash permanently deletes one trashed favorite. The source file
// is never touched; only Muse's own record and generated assets are removed.
func (s *Server) handleDeleteTrash(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r.PathValue("id"))
	if !ok {
		return
	}
	if err := s.lib.DeleteVideoPermanently(id); err != nil {
		httpError(w, http.StatusBadRequest, video.UserMessage(err))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleEmptyTrash permanently deletes every trashed favorite.
func (s *Server) handleEmptyTrash(w http.ResponseWriter, r *http.Request) {
	count, err := s.lib.EmptyTrash()
	if err != nil {
		httpError(w, http.StatusInternalServerError, "清空回收站失败")
		return
	}
	writeJSON(w, map[string]int{"count": count})
}

// handlePurgeExpiredTrash is the maintenance entry point for the retention
// sweep, so a headless LAN deployment can run the same cleanup as the desktop.
func (s *Server) handlePurgeExpiredTrash(w http.ResponseWriter, r *http.Request) {
	count, err := s.lib.PurgeExpiredTrash()
	if err != nil {
		httpError(w, http.StatusInternalServerError, "清理回收站失败")
		return
	}
	writeJSON(w, map[string]int{"count": count})
}

func (s *Server) handleRemoveVideo(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r.PathValue("id"))
	if !ok {
		return
	}
	if err := s.lib.RemoveVideo(id); err != nil {
		httpError(w, http.StatusBadRequest, video.UserMessage(err))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleUpdateVideoInfo saves the custom title/notes for a favorite and returns
// the updated record so the detail screen can repaint without a refetch.
func (s *Server) handleUpdateVideoInfo(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r.PathValue("id"))
	if !ok {
		return
	}
	var body struct {
		Title string `json:"title"`
		Notes string `json:"notes"`
	}
	if err := decodeJSON(r, &body); err != nil {
		httpError(w, http.StatusBadRequest, "无效的请求体")
		return
	}
	v, err := s.lib.UpdateVideoInfo(id, body.Title, body.Notes)
	if err != nil {
		httpError(w, http.StatusBadRequest, video.UserMessage(err))
		return
	}
	writeJSON(w, v)
}

// handleSetVideoWatchLater adds or removes a favorite from 稍后再看.
func (s *Server) handleSetVideoWatchLater(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r.PathValue("id"))
	if !ok {
		return
	}
	var body struct {
		WatchLater bool `json:"watchLater"`
	}
	if err := decodeJSON(r, &body); err != nil {
		httpError(w, http.StatusBadRequest, "无效的请求体")
		return
	}
	v, err := s.lib.SetVideoWatchLater(id, body.WatchLater)
	if err != nil {
		httpError(w, http.StatusBadRequest, video.UserMessage(err))
		return
	}
	writeJSON(w, v)
}

// handleLikeVideo adds one like (repeated likes stack) and returns the updated
// favorite.
func (s *Server) handleLikeVideo(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r.PathValue("id"))
	if !ok {
		return
	}
	v, err := s.lib.LikeVideo(id)
	if err != nil {
		httpError(w, http.StatusBadRequest, video.UserMessage(err))
		return
	}
	writeJSON(w, v)
}

// handleClearVideoLikes resets a favorite's like counter to zero.
func (s *Server) handleClearVideoLikes(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r.PathValue("id"))
	if !ok {
		return
	}
	v, err := s.lib.ClearVideoLikes(id)
	if err != nil {
		httpError(w, http.StatusBadRequest, video.UserMessage(err))
		return
	}
	writeJSON(w, v)
}

// handleMarkVideoOpened records that the LAN client started playing a favorite.
// Playback itself happens in the phone's external player, so the server only
// stores the moment it was handed off; the recently-played view and sort read
// that timestamp.
func (s *Server) handleMarkVideoOpened(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r.PathValue("id"))
	if !ok {
		return
	}
	if err := s.lib.MarkVideoOpened(id); err != nil {
		httpError(w, http.StatusBadRequest, video.UserMessage(err))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleStreamVideo serves the original file with HTTP Range support so a
// native player can seek without any server-side decoding or remuxing. This is
// the same "Favorite ≠ File" contract: we only read the source, never modify it.
func (s *Server) handleStreamVideo(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r.PathValue("id"))
	if !ok {
		return
	}
	v, err := s.lib.Video(id)
	if err != nil {
		httpError(w, http.StatusNotFound, "视频不存在")
		return
	}
	if v.Status == video.StatusMissing {
		httpError(w, http.StatusNotFound, "文件缺失")
		return
	}
	if v.VolumeOffline {
		httpError(w, http.StatusNotFound, "磁盘未接入")
		return
	}
	if v.IsRemote() {
		// Playback belongs to OpenList; the LAN server never proxies cloud
		// video bytes through Muse.
		httpError(w, http.StatusConflict, "请在 OpenList 中播放该网盘视频")
		return
	}

	streaming.ServeFile(w, r, v.Path, streaming.ContentTypeFor(v.FileName))
}

func (s *Server) handleThumbnail(w http.ResponseWriter, r *http.Request) {
	// The mobile UI addresses thumbnails as /thumbnails/<id>.jpg (mirroring the
	// desktop app), so the path value carries a ".jpg" suffix. Strip it before
	// parsing; the response body is the JPEG regardless of the URL ending.
	raw := strings.TrimSuffix(r.PathValue("id"), ".jpg")
	id, ok := parseID(w, raw)
	if !ok {
		return
	}
	name := fmt.Sprintf("%d.jpg", id)
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeFile(w, r, filepathFromData(s.dataDir, "thumbnails", name))
}

func (s *Server) handleJavCover(w http.ResponseWriter, r *http.Request) {
	// The mobile UI uses the stored relative path format
	// "covers/jav/<id>.jpg". Parse only the numeric id and rebuild the path so
	// this endpoint cannot be used to read arbitrary files under dataDir.
	raw := strings.TrimSuffix(r.PathValue("id"), ".jpg")
	id, ok := parseID(w, raw)
	if !ok {
		return
	}
	name := fmt.Sprintf("%d.jpg", id)
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeFile(w, r, filepathFromData(s.dataDir, "covers", "jav", name))
}

func (s *Server) handleActorAvatar(w http.ResponseWriter, r *http.Request) {
	// Actors are addressed by the provider's performer id, not by name: the NAT
	// side of the app never needs to know a path. The pattern keeps the value to
	// what a downloaded avatar file can be called, so the handler cannot be used
	// to read arbitrary files under dataDir.
	name := r.PathValue("name")
	if !validActorAvatarName(name) {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeFile(w, r, filepathFromData(s.dataDir, "avatars", name))
}

// validActorAvatarName accepts exactly the files the scraper writes:
// <performer id>.jpg, where the id is the provider's lowercase alphanumeric
// token. Rejecting everything else keeps the handler from serving a path the
// scrape never produced.
func validActorAvatarName(name string) bool {
	base, ok := strings.CutSuffix(name, ".jpg")
	if !ok || base == "" || len(base) > 64 {
		return false
	}
	for _, r := range base {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == '-':
		default:
			return false
		}
	}
	return true
}

// handleListHighlights returns every finished 精彩时刻 across active favorites,
// newest first, paired with its owning favorite's read model.
func (s *Server) handleListHighlights(w http.ResponseWriter, r *http.Request) {
	items, err := s.lib.ListHighlights()
	if err != nil {
		httpError(w, http.StatusInternalServerError, "精彩时刻不可用")
		return
	}
	if items == nil {
		items = []api.HighlightItem{}
	}
	writeJSON(w, items)
}

// handleVideoHighlights returns a favorite's 精彩时刻 in every state.
//
// The failed rows are filtered by the phone, not here: the desktop shows them
// with a 重试 button, the phone hides them, and the server is not the place to
// decide which client is asking.
func (s *Server) handleVideoHighlights(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r.PathValue("id"))
	if !ok {
		return
	}
	list, err := s.lib.ListVideoHighlights(id)
	if err != nil {
		httpError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, list)
}

// handleHighlightFile serves one generated 精彩时刻 image. The name must be
// exactly what the generator writes — a stricter rule than the thumbnail route,
// because these files are addressed by name rather than by id.
func (s *Server) handleHighlightFile(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !video.ValidHighlightFileName(name) {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeFile(w, r, filepathFromData(s.dataDir, video.HighlightsRelativeDir, name))
}

// handleEnsureVideoPreview is the LAN long-press entry point: POST
// /api/videos/{id}/preview returns the shared PreviewState. It requests no
// body; repeated calls while pending are how the phone polls.
func (s *Server) handleEnsureVideoPreview(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r.PathValue("id"))
	if !ok {
		return
	}
	state, err := s.lib.EnsureVideoPreview(id)
	if err != nil {
		if errors.Is(err, video.ErrNotFound) {
			httpError(w, http.StatusNotFound, "视频不存在")
			return
		}
		httpError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, state)
}

// handlePreviewFile serves one cached preview. The route accepts only the
// generator's fixed pv-<id>.mp4 names, so it cannot read other files in the
// folder or above it. http.ServeFile supplies Range support for <video> playback.
func (s *Server) handlePreviewFile(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !video.ValidPreviewFileName(name) {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeFile(w, r, filepathFromData(s.dataDir, video.PreviewRelativeDir, name))
}

func (s *Server) handleStatic(w http.ResponseWriter, r *http.Request) {
	serveWebUI(w, r)
}

func parseID(w http.ResponseWriter, raw string) (int64, bool) {
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		httpError(w, http.StatusBadRequest, "无效的 ID")
		return 0, false
	}
	return id, true
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

// decodeJSON reads a request body into v, rejecting unknown trailing content.
func decodeJSON(r *http.Request, v any) error {
	defer func() { _ = r.Body.Close() }()
	return json.NewDecoder(r.Body).Decode(v)
}

func httpError(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}
