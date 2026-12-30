package main

import (
	"context"
	"embed"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"runtime/debug"
	"strings"
	"time"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"

	"muse-app/backend/api"
	"muse-app/backend/backup"
	"muse-app/backend/cloud"
	"muse-app/backend/database"
	"muse-app/backend/jav"
	"muse-app/backend/jav/providers"
	"muse-app/backend/javdb"
	"muse-app/backend/llm"
	"muse-app/backend/netproxy"
	"muse-app/backend/platform"
	"muse-app/backend/playlist"
	"muse-app/backend/scrape"
	"muse-app/backend/scrapecheck"
	"muse-app/backend/server"
	"muse-app/backend/settings"
	"muse-app/backend/subtitle"
	"muse-app/backend/taskexec"
	"muse-app/backend/tasks"
	"muse-app/backend/video"
	"muse-app/backend/watch"
)

//go:embed all:frontend/dist
var assets embed.FS

const (
	defaultJavBusBaseURL  = "https://javbus.com"
	defaultFC2BaseURL     = "https://fc2cmadb.com"
	defaultAvmooBaseURL   = "https://avmoo.shop"
	fc2DiagnosticsVersion = 1

	// Initial desktop window geometry. These are the fallback for a first
	// launch, and the lower bound when a saved geometry is restored.
	defaultWindowWidth  = 1100
	defaultWindowHeight = 720
	minWindowWidth      = 960
	minWindowHeight     = 600

	// shutdownDeadline bounds how long the process may spend draining
	// background work after the window closes. Queues are persisted (or
	// re-derived) and resume on the next launch, so an invisible process
	// waiting on a slow disk or a stuck HTTP peer is never acceptable.
	shutdownDeadline = 8 * time.Second
)

func configuredJavBusBaseURL() string {
	baseURL := strings.TrimSpace(os.Getenv("MUSE_JAVBUS_BASE_URL"))
	if baseURL == "" {
		return defaultJavBusBaseURL
	}
	return baseURL
}

// newJavBusProvider keeps runtime-only JavBus configuration at the application
// boundary. Requests follow the user's system proxy through the shared
// resolver; no Cookie is configured or stored.
func newJavBusProvider(log *slog.Logger, proxy *netproxy.Resolver) *providers.JavBus {
	baseURL := configuredJavBusBaseURL()
	provider := providers.NewJavBusWithConfig(baseURL, providers.JavBusConfig{
		HTTP: scrape.Config{
			Transport: proxy.Transport(),
			Timeout:   20 * time.Second,
		},
	})

	if log != nil {
		host := "unknown"
		if parsed, err := url.Parse(baseURL); err == nil && parsed.Host != "" {
			host = parsed.Host
		}
		log.Info("jav provider configured", "provider", provider.Name(), "host", host)
	}
	return provider
}

func newFC2CMADBProvider(log *slog.Logger, proxy *netproxy.Resolver) *providers.FC2CMADB {
	provider := providers.NewFC2CMADBWithLogger(defaultFC2BaseURL, providers.FC2CMADBConfig{
		HTTP: scrape.Config{
			Transport: proxy.Transport(),
			Timeout:   20 * time.Second,
		},
	}, log)
	if log != nil {
		log.Info("jav provider configured", "provider", provider.Name(), "host", "fc2cmadb.com")
	}
	return provider
}

func main() {
	if wailsBindingBuild {
		runBindingGenerator()
		return
	}

	// muse.config.json / muse.portable next to the exe can move the whole data
	// root (db, generated images, logs) before anything is opened.
	dataDirResolution, err := platform.ResolveDataDir("Muse")
	if err != nil {
		fmt.Fprintf(os.Stderr, "resolve application data directory: %v\n", err)
		os.Exit(1)
	}
	dataDir := dataDirResolution.Path
	log := setupLogging(dataDir)
	log.Info("data directory resolved", "path", dataDir, "source", dataDirResolution.Source)
	if dataDirResolution.Warning != "" {
		log.Warn("data directory config ignored", "warning", dataDirResolution.Warning)
	}
	log.Info("muse build diagnostics", "fc2DiagnosticsVersion", fc2DiagnosticsVersion)
	thumbDir := filepath.Join(dataDir, "thumbnails")
	highlightDir := filepath.Join(dataDir, video.HighlightsRelativeDir)
	previewDir := filepath.Join(dataDir, video.HighlightsPreviewDir)
	videoPreviewsDir := filepath.Join(dataDir, video.PreviewRelativeDir)
	javCoverDir := filepath.Join(dataDir, "covers", "jav")
	actorAvatarDir := filepath.Join(dataDir, "avatars")
	subtitleDir := filepath.Join(dataDir, subtitle.RelativeDir)
	for _, dir := range []string{dataDir, thumbDir, highlightDir, previewDir, videoPreviewsDir, javCoverDir, actorAvatarDir, subtitleDir, filepath.Join(dataDir, "logs")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			log.Error("create data dir failed", "dir", dir, "err", err)
			fatalExit(dataDir)
		}
	}
	enableCrashLog(dataDir, log)
	// A "replace" restore requested from the backup wizard is staged under
	// backup/restore-pending. Apply it before the database opens so the app
	// starts directly on the restored data; the previous data is moved aside,
	// never deleted.
	if restored, err := backup.ApplyPendingRestore(dataDir, log); err != nil {
		log.Error("apply pending restore failed", "err", err)
		fatalExit(dataDir)
	} else if restored.Applied {
		log.Info("pending restore applied", "snapshot", restored.SnapshotID, "preRestoreDir", restored.PreRestoreDir, "pauseSubtitles", restored.PauseSubtitles)
	}

	db, mig, err := database.Open(dataDir)
	if err != nil {
		log.Error("open database failed", "err", err)
		fatalExit(dataDir)
	}
	defer func() { _ = db.Close() }()
	repo := video.NewSQLiteRepository(db)
	taskManager := tasks.NewManager(tasks.NewSQLiteStore(db), log)

	// ffmpeg/ffprobe: bundled next to the exe first, then PATH (platform.FindTool).
	ffprobeBin, err := platform.FindTool("ffprobe")
	if err != nil {
		log.Error(err.Error())
	}
	ffmpegBin, err := platform.FindTool("ffmpeg")
	if err != nil {
		log.Error(err.Error())
	}

	app := NewApp(dataDir, log)
	taskManager.SetEmitter(app.Emit)
	processor := video.NewProcessor(repo, ffprobeBin, ffmpegBin, thumbDir, app.Emit, log, 1)
	videoSvc := video.NewService(repo, processor, dataDir, log, app.Emit)
	// Content fingerprints (部分哈希) run on their own small pool: a pass reads
	// two megabytes per file, so the disks are the limit and not the CPU, and
	// hashing must not compete with thumbnail extraction for workers.
	fingerprinter := video.NewFingerprinter(repo, app.Emit, log, 2)
	videoSvc.SetFingerprinter(fingerprinter)
	app.SetService(videoSvc)
	// Single business façade shared by the desktop bindings and the LAN server.
	lib := api.New(videoSvc, log)
	app.SetLibrary(lib)
	lib.SetPlaylistService(playlist.NewService(playlist.NewSQLiteRepository(db), app.Emit))
	// Outbound requests follow the operating system's proxy settings; the
	// resolver re-reads them every few seconds, so a proxy toggle needs no app
	// restart and there is no Muse-specific proxy setting.
	proxyResolver := netproxy.New()
	cloudSvc := cloud.NewService(cloud.NewSQLiteRepository(db), app.Emit, log)
	cloudSvc.SetProxyFunc(proxyResolver.ProxyFunc)
	lib.SetCloudService(cloudSvc)
	// Cloudflare R2 backup: restic handles chunking/compression/snapshots/
	// retention while Muse decides what data goes in. The scheduler starts
	// after the task kernel so due backups are claimed normally.
	backupSvc := backup.NewService(dataDir, db, app.Emit, log)
	backupSvc.SetProxyFunc(proxyResolver.ProxyFunc)
	backupSvc.SetTaskManager(taskManager)
	lib.SetBackupService(backupSvc)
	// The loopback media proxy is what lets ffprobe/ffmpeg read a remote
	// favorite without WebDAV credentials appearing on a command line. It only
	// binds 127.0.0.1 and is addressed by a per-process random token.
	mediaProxy, proxyErr := cloud.NewMediaProxy(
		func(id int64) (cloud.MediaInfo, error) {
			v, err := videoSvc.Get(id)
			if err != nil {
				return cloud.MediaInfo{}, err
			}
			return cloud.MediaInfo{SourceID: v.SourceID, Path: v.RemotePath, FileName: v.FileName, Size: v.FileSize}, nil
		},
		cloudSvc.OpenRange,
		cloudSvc.StatContext,
		log,
	)
	if proxyErr != nil {
		log.Warn("media proxy not available", "err", proxyErr)
		mediaProxy = nil
	} else if err := mediaProxy.Start(); err != nil {
		log.Warn("media proxy start failed", "err", err)
		mediaProxy = nil
	}
	videoSvc.SetMediaPathResolver(func(v *video.Video) (string, error) {
		if !v.IsRemote() {
			return v.Path, nil
		}
		if mediaProxy == nil {
			return "", fmt.Errorf("网盘媒体代理未启动")
		}
		url := mediaProxy.URL(v.ID)
		if url == "" {
			return "", fmt.Errorf("网盘媒体代理未就绪")
		}
		return url, nil
	})
	// Playback is delegated to OpenList: opening the file page there keeps Muse
	// free of video content and lets OpenList own credentials, transcoding and
	// player behavior.
	videoSvc.SetRemoteSupport(
		func(_ context.Context, v *video.Video) error {
			url, err := cloudSvc.FileURL(v.SourceID, v.RemotePath)
			if err != nil {
				return fmt.Errorf("无法生成 OpenList 打开地址: %w", err)
			}
			return platform.OpenURL(url)
		},
		func(ctx context.Context, v *video.Video) (bool, error) {
			return cloudSvc.Exists(ctx, v.SourceID, v.RemotePath)
		},
		nil,
		func(v *video.Video) bool { return cloudSvc.Online(v.SourceID) },
	)
	videoSvc.SetRemotePage(func(v *video.Video) error {
		url, err := cloudSvc.FileURL(v.SourceID, v.RemotePath)
		if err != nil {
			return err
		}
		return platform.OpenURL(url)
	})
	settingsStore := settings.New(db)
	if err := settingsStore.CleanupLegacySettings(); err != nil {
		log.Warn("cleanup legacy settings failed", "err", err)
	}
	app.SetSettings(settingsStore)
	// The preview batch switch must be readable before any client opens the
	// settings page, so it lives in the app database rather than localStorage.
	videoSvc.SetPreviewBatchSettings(settingsStore.PreviewBatchAuto, settingsStore.SetPreviewBatchAuto)
	// The recycle bin's retention is a user preference. The sweep reads it on
	// every pass, so a changed value applies to entries that are already in the
	// trash without restarting the app.
	lib.SetTrashRetention(func() int {
		days, configured, err := settingsStore.TrashRetentionDays()
		if err != nil || !configured {
			return api.DefaultTrashRetentionDays
		}
		return days
	})
	// The window placement is needed by both OnStartup and shutdown; build it
	// here so shutdown can include its poller as a named step.
	placement := newWindowPlacement(settingsStore, log)
	javRepo := jav.NewSQLiteRepository(db)
	javBusProvider := newJavBusProvider(log, proxyResolver)
	avmooProvider := providers.NewAvmooWithConfig("", providers.AvmooConfig{HTTP: scrape.Config{
		Transport: proxyResolver.Transport(),
	}})
	ordinaryProvider := providers.NewFallbackProviderWithLogger(javBusProvider, avmooProvider, log)
	fc2Provider := newFC2CMADBProvider(log, proxyResolver)
	javProvider := providers.NewRoutedProviderWithLogger(fc2Provider, ordinaryProvider, log)
	log.Info("jav provider routing configured", "ordinary", ordinaryProvider.Name(), "fc2", fc2Provider.Name())
	lib.SetScrapeChecker(scrapecheck.NewChecker(
		proxyResolver.Transport(),
		[]scrapecheck.Site{
			{ID: "javbus", Name: "JavBus", BaseURL: configuredJavBusBaseURL()},
			{ID: "avmoo", Name: "Avmoo", BaseURL: defaultAvmooBaseURL},
			{ID: "fc2cmadb", Name: "FC2CMADB", BaseURL: defaultFC2BaseURL},
		},
		proxyResolver.Route,
	))
	javSvc := jav.NewService(javRepo, repo, javProvider, javCoverDir, app.Emit, log, 2)
	javSvc.SetActorAvatarDir(actorAvatarDir)
	// The backfill resolves names the movie lookups could not describe. Avmoo is
	// the only provider that publishes profiles, so it is the resolver even when
	// javbus supplied the metadata.
	javSvc.SetActorResolver(avmooProvider)
	// 中文译名: one OpenAI-compatible client translates a scraped title after the
	// task has already succeeded. It re-reads the settings on every call, so
	// editing the provider takes effect without a restart, and it shares the
	// system proxy route so an LLM behind the same proxy works too.
	// Several translation workers share this transport; the default idle pool
	// of two connections per host would make each burst reopen connections.
	llmTransport := proxyResolver.Transport()
	llmTransport.MaxIdleConnsPerHost = 8
	llmClient := llm.NewClient(settingsStore.LLMConfig, &http.Client{Transport: llmTransport})
	javSvc.SetTitleTranslator(llmClient)
	javdbSvc := javdb.NewService(javdb.NewSQLiteRepository(db), settingsStore, llmClient, log)
	javdbSvc.SetTaskWake(taskManager.Wake)
	// The in-memory translation queue dies with the process, so a batch cut
	// short by a quit or crash does not resume by itself. This switch (default
	// off, because every translation costs a provider request) lets Start queue
	// whatever is still untranslated; the manual 「翻译缺少译名的片名」 action
	// stays the fallback either way.
	javSvc.SetTitleResumeOnStart(settingsStore.LLMResumeMissingTitles)
	app.setLLMClient(llmClient)
	lib.SetJavService(javSvc)
	lib.SetJavDBService(javdbSvc)
	lib.SetTaskManager(taskManager)
	if err := taskexec.RegisterAll(taskManager, javSvc); err != nil {
		log.Error("register task executors failed", "err", err)
		fatalExit(dataDir)
	}
	if err := taskexec.RegisterJavDB(taskManager, javdbSvc); err != nil {
		log.Error("register JavDB task executor failed", "err", err)
		fatalExit(dataDir)
	}
	// 字幕: local faster-whisper worker + LLM proofreading/translation. Videos
	// enter the pipeline only when the user adds them; there is no automatic
	// library-wide pass. The global pause switch keeps the GPU free for gaming.
	subtitleSvc := subtitle.NewService(subtitle.NewStore(db), dataDir, ffmpegBin, app.Emit, log)
	// Remove Japanese sidecars/data-dir tracks left by older versions before any
	// queued task runs, so MPC-HC cannot auto-load Japanese over Chinese.
	subtitleSvc.CleanupLegacyJapaneseOutputs()
	subtitleSvc.Models().SetProxyFunc(proxyResolver.ProxyFunc)
	subtitleSvc.SetChatClient(llmClient)
	subtitleSvc.SetVideoSource(lib.SubtitleSourceLookup())
	// Keep a loaded recognition process while subtitle tasks are still queued
	// or running, so the film waiting in the queue does not pay for the model
	// load again. Once the queue drains it exits on the idle timeout.
	subtitleSvc.SetWorkerKeepAlive(func() bool {
		pending, err := taskManager.List(tasks.Query{
			Types:  []tasks.Type{tasks.TypeSubtitle},
			States: []tasks.State{tasks.StateQueued, tasks.StateRunning},
			Limit:  1,
		})
		return err == nil && len(pending) > 0
	})
	lib.SetSubtitleService(subtitleSvc)
	lib.SetSubtitlePauseSettings(settingsStore.SubtitlePaused, settingsStore.SetSubtitlePaused)
	lib.SetSubtitleConfigSettings(settingsStore.SubtitleConfig, settingsStore.SetSubtitleConfig)
	subtitleCfg, cfgErr := settingsStore.SubtitleConfig()
	if cfgErr != nil {
		log.Warn("read subtitle config failed; using defaults", "err", cfgErr)
		subtitleCfg = subtitle.DefaultConfig()
	}
	if err := taskexec.RegisterSubtitle(taskManager, subtitleSvc, subtitleCfg.Concurrency); err != nil {
		log.Error("register subtitle task executor failed", "err", err)
		fatalExit(dataDir)
	}
	if err := taskexec.RegisterBackup(taskManager, backupSvc); err != nil {
		log.Error("register backup task executor failed", "err", err)
		fatalExit(dataDir)
	}
	javSvc.SetExternalTaskManagement(true)
	javSvc.Start()
	// 精彩时刻: one background worker renders the user's saved moments into
	// images. Starting it here also re-queues whatever the last process left
	// queued or interrupted.
	videoSvc.StartHighlights()
	// Hover / long-press previews: one silent worker and a disposable cache.
	// Starting it here also clears .part leftovers from a previous process.
	videoSvc.StartVideoPreviews()
	taskManager.Start()
	stopBackupScheduler := backupSvc.StartScheduler(0)
	// LAN web server: exposes the library + streaming to devices on the same
	// network. It starts with the app so the phone URL is ready without opening
	// the header toggle every session; the toggle still stops and restarts it.
	// A port that cannot be bound (another copy of Muse, an unrelated process)
	// is only a warning: the desktop library must keep working and the toggle
	// remains available for a retry.
	lanServer := server.New(app.lib, dataDir, log)
	app.SetServer(lanServer)
	if info, err := app.StartServer(0); err != nil {
		log.Warn("web server auto-start failed", "err", err)
	} else {
		log.Info("web server auto-started", "port", info.Port, "urls", info.URLs)
	}
	// Folder watch (目录监控): persisted auto-monitored directories. Started
	// after every façade dependency is wired so the initial import scan already
	// reaches thumbnail + group auto-tagging; events emitted before Wails
	// startup are no-ops.
	watchSvc := watch.New(watch.NewSQLiteRepository(db), lib, app.Emit, log)
	lib.SetWatchService(watchSvc)
	watchSvc.Start()
	// Cloud sources (WebDAV): probe every configured connection in the
	// background so remote favorites can show an offline badge without any read
	// path waiting on the network. Local-only users have no connections, so this
	// is a no-op for them.
	stopCloudHealth := cloudSvc.StartHealthCheck(0)
	// Volume presence (磁盘未接入): a background poll notices an external drive
	// being unplugged or plugged back in. A returning drive is reconciled as a
	// whole: files that came back are revived, and files confirmed gone are
	// removed as favorites (record, thumbnail and metadata only — the source
	// video is never touched). A drive that is away is still not a missing file.
	stopVolumeWatch := videoSvc.WatchVolumes(0)
	// Generated images outlive their favorites in a few ways removal cannot
	// prevent on its own (a cover downloaded after the row was read, records
	// dropped by an older build). Reconcile the folders against the database at
	// startup and daily after that: one directory read per folder, in the
	// background, never on the path to the first screen.
	stopImageSweep := videoSvc.StartImageSweep(0)
	// Recycle bin retention: sweep once at startup, then hourly. A trashed
	// favorite older than the configured period is permanently removed; the
	// source file is never touched.
	stopTrashPurge := lib.StartTrashPurge(0)
	shutdown := newShutdownManager(log,
		shutdownStep{"window placement", placement.stop},
		shutdownStep{"web server", func() {
			if err := app.server.Stop(); err != nil {
				log.Warn("web server shutdown failed", "err", err)
			}
		}},
		shutdownStep{"cloud health", stopCloudHealth},
		shutdownStep{"media proxy", func() {
			if mediaProxy != nil {
				if err := mediaProxy.Close(); err != nil {
					log.Warn("media proxy shutdown failed", "err", err)
				}
			}
		}},
		shutdownStep{"folder watch", watchSvc.Stop},
		shutdownStep{"volume watch", stopVolumeWatch},
		shutdownStep{"image sweep", stopImageSweep},
		shutdownStep{"trash purge", stopTrashPurge},
		shutdownStep{"backup scheduler", stopBackupScheduler},
		shutdownStep{"task manager", taskManager.Close},
		// Before the thumbnail processor: both drive ffmpeg, and the highlight
		// worker owns its own context, so stopping it first means the shrink of
		// running commands is orderly rather than simultaneous.
		shutdownStep{"preview worker", videoSvc.CloseVideoPreviews},
		shutdownStep{"highlight worker", videoSvc.CloseHighlights},
		shutdownStep{"thumbnail processor", processor.Close},
		shutdownStep{"fingerprinter", fingerprinter.Close},
		shutdownStep{"jav scraper", javSvc.Close},
	)
	defer shutdown.Close()
	// Log the applied schema version; startup also re-probes favorites missing
	// metadata (an idempotent content-based backfill), see App.startup.
	log.Info("database migrated",
		"schemaVersion", mig.SchemaVersion,
		"backfillSuggested", mig.BackfillVideoMetadata,
	)

	// The desktop window remembers its geometry across restarts. The saved
	// placement is read before Wails creates the window so the maximised state
	// can be passed as a start option; the rectangle itself is applied in
	// OnStartup, before the window is first shown.
	savedPlacement, hasSavedPlacement := placement.saved()
	windowStartState := options.Normal
	if hasSavedPlacement && savedPlacement.Maximised {
		windowStartState = options.Maximised
	}

	if err := wails.Run(&options.App{
		Title:            "Muse Video",
		Width:            defaultWindowWidth,
		Height:           defaultWindowHeight,
		MinWidth:         minWindowWidth,
		MinHeight:        minWindowHeight,
		WindowStartState: windowStartState,
		AssetServer: &assetserver.Options{
			Assets:  assets,
			Handler: &thumbnailHandler{dir: thumbDir, coverDir: javCoverDir, avatarDir: actorAvatarDir, highlightDir: highlightDir, previewDir: previewDir, videoPreviewDir: videoPreviewsDir},
		},
		BackgroundColour: &options.RGBA{R: 23, G: 23, B: 27, A: 255},
		OnStartup: func(ctx context.Context) {
			placement.start(ctx, savedPlacement, hasSavedPlacement)
			app.startup(ctx)
			// The migration that created the fingerprint columns also reports
			// that no favorite has one yet, so this is the one startup that
			// scans the library. Later startups leave the library alone: new
			// imports hash themselves, and a scan would wake every drive up.
			if mig.BackfillFingerprints {
				if _, err := lib.ScanContentDuplicates(); err != nil {
					log.Warn("content scan not started", "err", err)
				}
			}
		},
		OnBeforeClose: func(context.Context) bool {
			// Arm the hard-exit deadline before the first close-time work. A
			// window that is gone while Muse.exe lives on in the task manager
			// is almost always a background queue draining (thumbnails,
			// fingerprints, scrapes) or a folder scan on a slow/offline drive;
			// past the deadline the process must end regardless.
			armExitWatchdog(shutdownDeadline, log, shutdown.CurrentStep, os.Exit)
			// The window still exists here; the geometry the user left is the
			// one the next launch should restore.
			placement.flush()
			return false
		},
		OnShutdown: func(context.Context) {
			shutdown.Close()
		},
		Bind: []interface{}{app},
		DragAndDrop: &options.DragAndDrop{
			// Wails handles drops natively and delivers real file paths;
			// macOS must leave WebView drops enabled so in-app card dragging reaches
			// React instead of being intercepted as an empty native file drop.
			EnableFileDrop:     true,
			DisableWebViewDrop: runtime.GOOS != "darwin",
			CSSDropProperty:    "--wails-drop-target",
			CSSDropValue:       "drop",
		},
	}); err != nil {
		log.Error("app run failed", "err", err)
		fatalExit(dataDir)
	}
	// Reached only when the run loop returns on its own (the window was closed).
	// A run whose app.log ends without this line died before its shutdown path;
	// crash.log then holds the reason.
	log.Info("app exiting")
}

// runBindingGenerator is used by Wails' temporary `bindings` build. Binding
// generation only needs the exported App method set; starting the real
// application here would recover background scrape/watch jobs and block the
// generator while those workers drain during shutdown.
func runBindingGenerator() {
	app := NewApp("", slog.Default())
	if err := wails.Run(&options.App{
		Title: "Muse Video",
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		Bind: []interface{}{app},
	}); err != nil {
		fmt.Fprintf(os.Stderr, "generate Wails bindings: %v\n", err)
		os.Exit(1)
	}
}

// thumbnailHandler serves generated thumbnails to the frontend at
// /thumbnails/<id>.jpg, since the desktop webview blocks file:// images. It
// also serves the covers, the actor avatars, the 精彩时刻 images and the
// hover / long-press preview clips, which are addressed by their generated file
// name.
type thumbnailHandler struct {
	dir             string
	coverDir        string
	avatarDir       string
	highlightDir    string
	previewDir      string
	videoPreviewDir string
}

var thumbnailNamePattern = regexp.MustCompile(`^\d+\.jpg$`)

var coverNamePattern = regexp.MustCompile(`^\d+\.jpg$`)

// avatarNamePattern accepts the provider's performer ids, which are lowercase
// alphanumerics. Anything else is rejected before it reaches the filesystem.
var avatarNamePattern = regexp.MustCompile(`^[a-zA-Z0-9_-]+\.jpg$`)

func (h *thumbnailHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case strings.HasPrefix(r.URL.Path, "/thumbnails/"):
		name := path.Base(r.URL.Path)
		if !thumbnailNamePattern.MatchString(name) {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFile(w, r, filepath.Join(h.dir, name))
	case strings.HasPrefix(r.URL.Path, "/covers/jav/"):
		name := path.Base(r.URL.Path)
		if !coverNamePattern.MatchString(name) {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFile(w, r, filepath.Join(h.coverDir, name))
	case strings.HasPrefix(r.URL.Path, "/avatars/"):
		name := path.Base(r.URL.Path)
		if !avatarNamePattern.MatchString(name) {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFile(w, r, filepath.Join(h.avatarDir, name))
	case strings.HasPrefix(r.URL.Path, "/highlights/"):
		// The generated-file shape is the whole guard: it admits only the names
		// the generator writes, so this route cannot be used to read anything
		// else in the folder or above it.
		name := path.Base(r.URL.Path)
		if !video.ValidHighlightFileName(name) {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFile(w, r, filepath.Join(h.highlightDir, name))
	case strings.HasPrefix(r.URL.Path, "/preview/"):
		// A not-yet-saved highlight preview. Desktop only: the phone cannot add
		// a highlight, so the LAN server has no route for these files.
		name := path.Base(r.URL.Path)
		if !video.ValidHighlightPreviewFileName(name) {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFile(w, r, filepath.Join(h.previewDir, name))
	case strings.HasPrefix(r.URL.Path, "/previews/"):
		// Cached hover / long-press preview clips. The generated-file shape is
		// the whole guard: only pv-<id>.mp4 is served, never .part or other
		// files in previews/.
		name := path.Base(r.URL.Path)
		if !video.ValidPreviewFileName(name) {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFile(w, r, filepath.Join(h.videoPreviewDir, name))
	default:
		http.NotFound(w, r)
	}
}

func setupLogging(dataDir string) *slog.Logger {
	logDir := filepath.Join(dataDir, "logs")
	if err := os.MkdirAll(logDir, 0o755); err != nil {
		return slog.New(slog.NewTextHandler(os.Stderr, nil))
	}
	logPath := filepath.Join(logDir, "app.log")
	// V1 log strategy: append, but start fresh when the file grows past 10 MB.
	if info, err := os.Stat(logPath); err == nil && info.Size() > 10*1024*1024 {
		_ = os.Remove(logPath)
	}
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err == nil {
		// GUI apps have an invalid stderr handle (no console). io.MultiWriter
		// stops at the first writer that errors, so combining stderr here would
		// silently drop every log line. Write only to the file; stderr is used
		// solely as a fallback when the file cannot be opened.
		return slog.New(slog.NewTextHandler(f, nil))
	}
	return slog.New(slog.NewTextHandler(os.Stderr, nil))
}

func fatalExit(dataDir string) {
	fmt.Fprintf(os.Stderr, "Startup failed; see %s\n", filepath.Join(dataDir, "logs", "app.log"))
	os.Exit(1)
}

// enableCrashLog keeps unhandled panics and fatal runtime errors on disk.
//
// A GUI process has no console: the runtime's report goes to stderr, which
// nobody can read, and slog never sees it. Without this, an app that "closed by
// itself" leaves an app.log that simply stops — and no crash record in Windows
// either, because it is not a native fault. The runtime duplicates the
// descriptor, so the handle here can be closed immediately.
func enableCrashLog(dataDir string, log *slog.Logger) {
	logPath := filepath.Join(dataDir, "logs", "crash.log")
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		log.Warn("crash log unavailable", "path", logPath, "err", err)
		return
	}
	defer func() { _ = f.Close() }()
	if err := debug.SetCrashOutput(f, debug.CrashOptions{}); err != nil {
		log.Warn("crash log unavailable", "path", logPath, "err", err)
		return
	}
	log.Info("crash log armed", "path", logPath)
}
