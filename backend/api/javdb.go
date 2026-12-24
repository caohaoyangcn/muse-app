package api

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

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
	return l.javdb.SetSettings(value)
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

// RecordJavDBVisit handles data parsed from a JavDB detail page the user has
// actually opened in their browser. There is no background fetch: Muse matches
// the page's 番号 against live favorites and submits the latest data. Ratings
// and comments can change between visits, so a successful visit always
// re-queues and overwrites an already-succeeded favorite instead of skipping
// it. A failed visit never replaces a successful snapshot and never creates
// work for a favorite that has not been collected yet.
func (l *Library) RecordJavDBVisit(visit javdb.Visit) (int, error) {
	if l.javdb == nil {
		return 0, fmt.Errorf("JavDB 同步服务未初始化")
	}
	code := jav.LookupKey(visit.Code)
	if code == "" {
		return 0, fmt.Errorf("缺少番号")
	}
	config, err := l.javdb.Settings()
	if err != nil {
		return 0, err
	}
	// The settings switch keeps its historical wire name; it now controls
	// whether a real page visit may submit data automatically.
	if !config.BackgroundSync || (!config.RatingsEnabled && !config.CommentsEnabled) {
		return 0, nil
	}
	result := strings.TrimSpace(visit.Result)
	if result == "" {
		result = javdb.ResultOK
	}
	switch result {
	case javdb.ResultOK, javdb.ResultAuthRequired, javdb.ResultBlocked, javdb.ResultNotFound, javdb.ResultError:
	default:
		return 0, fmt.Errorf("不支持的采集结果 %q", result)
	}
	checks, err := l.MatchJavCodes([]string{code})
	if err != nil {
		return 0, err
	}
	if len(checks) == 0 {
		return 0, nil
	}
	updated := 0
	for _, match := range checks[0].Matches {
		if match.InTrash {
			continue
		}
		snapshot, err := l.javdb.Snapshot(match.VideoID)
		if err != nil {
			return updated, err
		}
		// A failed page visit must not downgrade an existing successful
		// snapshot or create work for a favorite that has never been queued.
		if result != javdb.ResultOK &&
			(snapshot == nil || snapshot.SyncStatus == javdb.JobSucceeded) {
			continue
		}
		if snapshot == nil ||
			snapshot.SyncStatus == javdb.JobSucceeded ||
			snapshot.SyncStatus == javdb.JobFailed {
			if _, _, err := l.QueueJavDBSync(match.VideoID, tasks.TriggerRule); err != nil {
				return updated, err
			}
		}
		submission := javdb.Submission{
			VideoID:        match.VideoID,
			Code:           code,
			Result:         result,
			Rating:         visit.Rating,
			RatingCount:    visit.RatingCount,
			Candidates:     visit.Candidates,
			CandidateCount: visit.CandidateCount,
			ErrorCode:      visit.ErrorCode,
			Message:        visit.Message,
		}
		if err := l.javdb.Submit(submission); err != nil {
			return updated, err
		}
		updated++
	}
	return updated, nil
}

// SyncJavDBAll marks every live favorite that has a recognizable code for
// collection. Nothing is fetched in the background: each movie is collected
// the next time the user opens its JavDB detail page.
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
