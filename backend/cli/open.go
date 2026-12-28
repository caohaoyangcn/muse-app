package cli

import (
	"database/sql"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"muse-app/backend/api"
	"muse-app/backend/cloud"
	"muse-app/backend/database"
	"muse-app/backend/jav"
	"muse-app/backend/javdb"
	"muse-app/backend/platform"
	"muse-app/backend/playlist"
	"muse-app/backend/settings"
	"muse-app/backend/subtitle"
	"muse-app/backend/tasks"
	"muse-app/backend/video"
)

type libraryHandle struct {
	lib           *api.Library
	db            *sql.DB
	jav           *jav.Service
	settings      *settings.Store
	dataDir       string
	dbPath        string
	schemaVersion int
}

func (h *libraryHandle) Close() {
	if h == nil {
		return
	}
	if h.jav != nil {
		h.jav.Close()
	}
	if h.db != nil {
		_ = h.db.Close()
	}
}

func openLibrary(global globalOptions, stderr io.Writer) (*libraryHandle, error) {
	dataDir, warning, err := resolveDataDir(global.DataDir)
	if err != nil {
		return nil, databaseError("无法确定 Muse 数据目录：%v", err)
	}
	if warning != "" {
		_, _ = fmt.Fprintf(stderr, "muse-cli: %s\n", warning)
	}
	dbPath := global.DBPath
	if dbPath == "" {
		dbPath = filepath.Join(dataDir, "app.db")
	}
	absoluteDB, err := filepath.Abs(dbPath)
	if err != nil {
		return nil, databaseError("无法解析数据库路径 %s：%v", dbPath, err)
	}

	db, err := database.OpenReadOnly(absoluteDB)
	if err != nil {
		return nil, databaseError("无法只读打开数据库 %s：%v；请先启动一次 Muse，或用 --data-dir/--db 指定正确位置", absoluteDB, err)
	}
	schemaVersion, err := database.SchemaVersion(db)
	if err != nil {
		_ = db.Close()
		return nil, databaseError("读取数据库 schema 版本失败：%v", err)
	}
	required := database.RequiredSchemaVersion()
	if schemaVersion < required {
		_ = db.Close()
		return nil, databaseError("数据库 schema 版本为 %d，当前 muse-cli 需要 %d；请先启动一次新版 Muse 完成迁移", schemaVersion, required)
	}
	if schemaVersion > required {
		_ = db.Close()
		return nil, databaseError("数据库 schema 版本为 %d，高于当前 muse-cli 支持的 %d；请升级 muse-cli", schemaVersion, required)
	}

	log := slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	videoRepo := video.NewSQLiteRepository(db)
	videoSvc := video.NewService(videoRepo, nil, dataDir, log, nil)
	javSvc := jav.NewService(jav.NewSQLiteRepository(db), videoRepo, nil, filepath.Join(dataDir, "covers", "jav"), nil, log, 1)
	cloudSvc := cloud.NewService(cloud.NewSQLiteRepository(db), nil, log)
	playlistSvc := playlist.NewService(playlist.NewSQLiteRepository(db), nil)
	javdbSvc := javdb.NewService(javdb.NewSQLiteRepository(db), nil, nil, log)
	// The manager is never started: it is used only as the read path over the
	// durable tasks/task_attempts/task_work_items tables, so no worker can
	// write to a read-only handle.
	taskManager := tasks.NewManager(tasks.NewSQLiteStore(db), log)
	// Only Availability() is read by the library projection; no model or task
	// worker is touched, so the read-only guarantee holds.
	subtitleSvc := subtitle.NewService(subtitle.NewStore(db), dataDir, "", nil, log)
	lib := api.New(videoSvc, log)
	lib.SetJavService(javSvc)
	lib.SetCloudService(cloudSvc)
	lib.SetPlaylistService(playlistSvc)
	lib.SetJavDBService(javdbSvc)
	lib.SetTaskManager(taskManager)
	lib.SetSubtitleService(subtitleSvc)

	return &libraryHandle{
		lib:           lib,
		db:            db,
		jav:           javSvc,
		settings:      settings.New(db),
		dataDir:       dataDir,
		dbPath:        absoluteDB,
		schemaVersion: schemaVersion,
	}, nil
}

func resolveDataDir(override string) (string, string, error) {
	dir := strings.TrimSpace(override)
	source := "--data-dir"
	if dir == "" {
		dir = strings.TrimSpace(os.Getenv("MUSE_DATA_DIR"))
		source = "MUSE_DATA_DIR"
	}
	if dir == "" {
		resolved, err := platform.ResolveDataDir("Muse")
		if err != nil {
			return "", "", err
		}
		return resolved.Path, resolved.Warning, nil
	}
	absolute, err := filepath.Abs(dir)
	if err != nil {
		return "", "", fmt.Errorf("%s %s: %w", source, dir, err)
	}
	return absolute, "", nil
}
