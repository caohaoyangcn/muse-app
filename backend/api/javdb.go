package api

import (
	"encoding/json"
	"fmt"
	"strconv"
	"sync"
	"time"

	"muse-app/backend/jav"
	"muse-app/backend/javdb"
	"muse-app/backend/settings"
	"muse-app/backend/tasks"
	"muse-app/backend/video"
)

func (l *Library) javdbRatings() map[int64]javdb.Rating {
	if l.javdb == nil {
		return nil
	}
	ratings, err := l.javdb.Ratings()
	if err != nil {
		l.log.Warn("load JavDB ratings failed", "err", err)
		return nil
	}
	return ratings
}

func (l *Library) JavDBSettings() (settings.JavDBSyncSettings, error) {
	if l.javdb == nil {
		return settings.JavDBSyncSettings{}, fmt.Errorf("JavDB 同步服务未初始化")
	}
	return l.javdb.Settings()
}

func (l *Library) SetJavDBSettings(value settings.JavDBSyncSettings) error {
	if l.javdb == nil {
		return fmt.Errorf("JavDB 同步服务未初始化")
	}
	if err := l.javdb.SetSettings(value); err != nil {
		return err
	}
	if value.BackgroundSync && value.RatingsEnabled {
		_, _ = l.SyncJavDBMissing(tasks.TriggerRule)
	}
	return nil
}

func (l *Library) JavDBPairingToken() (string, error) {
	if l.javdb == nil {
		return "", fmt.Errorf("JavDB 同步服务未初始化")
	}
	return l.javdb.PairingToken()
}

func (l *Library) RotateJavDBPairingToken() (string, error) {
	if l.javdb == nil {
		return "", fmt.Errorf("JavDB 同步服务未初始化")
	}
	return l.javdb.RotatePairingToken()
}

func (l *Library) VerifyJavDBPairingToken(token string) bool {
	return l.javdb != nil && l.javdb.VerifyPairingToken(token)
}

func (l *Library) JavDBExtensionStatus() javdb.ExtensionStatus {
	if l.javdb == nil {
		return javdb.ExtensionStatus{}
	}
	return l.javdb.ExtensionStatus()
}

func (l *Library) JavDBSnapshot(videoID int64) (*javdb.Snapshot, error) {
	if l.javdb == nil {
		return nil, nil
	}
	return l.javdb.Snapshot(videoID)
}

func (l *Library) JavDBPendingJobs(limit int) ([]javdb.Job, error) {
	if l.javdb == nil {
		return nil, fmt.Errorf("JavDB 同步服务未初始化")
	}
	return l.javdb.PendingJobs(limit)
}

func (l *Library) JavDBSubmit(submission javdb.Submission) error {
	if l.javdb == nil {
		return fmt.Errorf("JavDB 同步服务未初始化")
	}
	return l.javdb.Submit(submission)
}

func (l *Library) JavDBHeartbeat(loggedIn bool, version string) javdb.ExtensionStatus {
	if l.javdb == nil {
		return javdb.ExtensionStatus{}
	}
	l.javdb.Heartbeat(loggedIn, version)
	return l.javdb.ExtensionStatus()
}

// QueueJavDBSync enqueues one refresh. The task dedupe key makes repeated
// clicks idempotent and keeps an in-flight job attached to its waiting task.
func (l *Library) QueueJavDBSync(videoID int64, trigger tasks.Trigger) (tasks.Task, bool, error) {
	if l.javdb == nil {
		return tasks.Task{}, false, fmt.Errorf("JavDB 同步服务未初始化")
	}
	manager, err := l.taskManager()
	if err != nil {
		return tasks.Task{}, false, err
	}
	v, err := l.videos.Get(videoID)
	if err != nil {
		return tasks.Task{}, false, err
	}
	l.attachReadModelOne(v)
	code := javDBVideoCode(v)
	if code == "" {
		return tasks.Task{}, false, fmt.Errorf("这部影片缺少可用的番号")
	}
	payload, _ := json.Marshal(map[string]string{"code": code})
	task, created, err := manager.Enqueue(tasks.NewTask{
		Type:         tasks.TypeJavDBSync,
		Title:        fmt.Sprintf("同步 %s 的 JavDB 评分与热评", code),
		Description:  "使用浏览器扩展读取 JavDB 评分和热门评论",
		SubjectKind:  tasks.SubjectVideo,
		SubjectID:    strconv.FormatInt(videoID, 10),
		SubjectTitle: taskTitleForVideo(*v),
		VideoID:      videoID,
		Trigger:      trigger,
		Payload:      payload,
		DedupeKey:    "javdb_sync:" + strconv.FormatInt(videoID, 10),
		MaxAttempts:  10,
	})
	if err != nil {
		return tasks.Task{}, false, err
	}
	if err := l.javdb.EnsureTask(videoID, code, task.ID); err != nil {
		return tasks.Task{}, false, err
	}
	return task, created, nil
}

// SyncJavDBAll refreshes every live favorite that has a recognizable code.
func (l *Library) SyncJavDBAll(trigger tasks.Trigger) (int, error) {
	videos, err := l.videos.List()
	if err != nil {
		return 0, err
	}
	l.attachReadModel(videos)
	queued := 0
	for i := range videos {
		if javDBVideoCode(&videos[i]) == "" {
			continue
		}
		_, created, err := l.QueueJavDBSync(videos[i].ID, trigger)
		if err != nil {
			return queued, err
		}
		if created {
			queued++
		}
	}
	return queued, nil
}

// SyncJavDBMissing queues ratings that have not been collected yet. Recent
// failures are left alone so the periodic pass does not hammer a blocked site;
// a manual sync or the task center retry can always override that backoff.
func (l *Library) SyncJavDBMissing(trigger tasks.Trigger) (int, error) {
	if l.javdb == nil {
		return 0, nil
	}
	config, err := l.javdb.Settings()
	if err != nil {
		return 0, err
	}
	if !config.RatingsEnabled || (trigger != tasks.TriggerManual && !config.BackgroundSync) {
		return 0, nil
	}
	videos, err := l.videos.List()
	if err != nil {
		return 0, err
	}
	l.attachReadModel(videos)
	manager, err := l.taskManager()
	if err != nil {
		return 0, err
	}
	existing, err := manager.List(tasks.Query{Types: []tasks.Type{tasks.TypeJavDBSync}})
	if err != nil {
		return 0, err
	}
	active := make(map[int64]bool)
	lastFinished := make(map[int64]tasks.Task)
	for _, task := range existing {
		switch task.State {
		case tasks.StateQueued, tasks.StateRunning, tasks.StateWaiting, tasks.StatePaused, tasks.StateCancelling:
			active[task.VideoID] = true
		case tasks.StateFinished:
			if previous, ok := lastFinished[task.VideoID]; !ok || task.UpdatedAt > previous.UpdatedAt {
				lastFinished[task.VideoID] = task
			}
		}
	}
	now := l.now()
	queued := 0
	for i := range videos {
		video := &videos[i]
		if video.JavDBRating > 0 || active[video.ID] || javDBVideoCode(video) == "" {
			continue
		}
		if previous, ok := lastFinished[video.ID]; ok && previous.Outcome != tasks.OutcomeSucceeded &&
			now-previous.UpdatedAt < int64(6*time.Hour/time.Millisecond) {
			continue
		}
		_, created, err := l.QueueJavDBSync(video.ID, trigger)
		if err != nil {
			return queued, err
		}
		if created {
			queued++
		}
	}
	return queued, nil
}

// StartJavDBBackfill runs a missing-rating pass now and then periodically.
// The extension remains the only component that talks to JavDB; this loop only
// keeps durable work available for it to collect.
func (l *Library) StartJavDBBackfill(every time.Duration) (stop func()) {
	if every <= 0 {
		every = 5 * time.Minute
	}
	done := make(chan struct{})
	var once sync.Once
	go func() {
		if queued, err := l.SyncJavDBMissing(tasks.TriggerStartup); err != nil {
			l.log.Warn("initial JavDB backfill failed", "err", err)
		} else if queued > 0 {
			l.log.Info("queued missing JavDB ratings", "count", queued)
		}
		ticker := time.NewTicker(every)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				if queued, err := l.SyncJavDBMissing(tasks.TriggerRule); err != nil {
					l.log.Warn("JavDB backfill failed", "err", err)
				} else if queued > 0 {
					l.log.Info("queued missing JavDB ratings", "count", queued)
				}
			}
		}
	}()
	return func() { once.Do(func() { close(done) }) }
}

func (l *Library) PauseJavDBTask(task tasks.Task, active bool) {
	if l.javdb != nil && task.Type == tasks.TypeJavDBSync {
		l.javdb.SetTaskActive(task.ID, active)
	}
}

func javDBVideoCode(v *video.Video) string {
	if code := jav.LookupKey(v.JavCode); code != "" {
		return code
	}
	if candidates := jav.ExtractNameCodes(v.FileName); len(candidates) > 0 {
		return jav.LookupKey(candidates[0].Code)
	}
	return ""
}
