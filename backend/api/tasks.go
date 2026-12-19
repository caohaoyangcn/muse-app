package api

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"muse-app/backend/jav"
	"muse-app/backend/tasks"
	"muse-app/backend/video"
)

const (
	defaultTaskPageLimit = 200
	maxTaskPageLimit     = 1000
)

// TaskCenterItem is one independent task plus the favorite it is attached to.
// Tasks are never collapsed into a per-video aggregate; video grouping is a
// presentation concern built from these rows.
type TaskCenterItem struct {
	Task  tasks.Task   `json:"task"`
	Video *video.Video `json:"video,omitempty"`
}

// TaskCenterFacets carries unfiltered counts for the task-center quick filters.
type TaskCenterFacets struct {
	Types    map[string]int `json:"types"`
	States   map[string]int `json:"states"`
	Outcomes map[string]int `json:"outcomes"`
	Triggers map[string]int `json:"triggers"`
	Statuses map[string]int `json:"statuses"`
}

// TaskCenterPage is the paginated task-center read result.
type TaskCenterPage struct {
	Items  []TaskCenterItem `json:"items"`
	Total  int              `json:"total"`
	Facets TaskCenterFacets `json:"facets"`
}

// TaskCenterDetail is the task detail read model: control-plane row, immutable
// attempt history, optional work items and the original favorite.
type TaskCenterDetail struct {
	Task      tasks.Task       `json:"task"`
	Video     *video.Video     `json:"video,omitempty"`
	Attempts  []tasks.Attempt  `json:"attempts"`
	WorkItems []tasks.WorkItem `json:"workItems"`
}

func (l *Library) taskManager() (*tasks.Manager, error) {
	if l.tasks == nil {
		return nil, fmt.Errorf("任务服务未初始化")
	}
	return l.tasks, nil
}

// QueryTasks filters, searches, sorts and paginates the unified task history.
func (l *Library) QueryTasks(query tasks.Query) (TaskCenterPage, error) {
	manager, err := l.taskManager()
	if err != nil {
		return TaskCenterPage{}, err
	}
	all, err := manager.List(tasks.Query{})
	if err != nil {
		return TaskCenterPage{}, err
	}
	base := query
	base.Limit = 0
	base.Offset = 0
	matched, err := manager.List(base)
	if err != nil {
		return TaskCenterPage{}, err
	}

	selected := make([]tasks.Task, 0, len(matched))
	for _, task := range matched {
		if len(query.Statuses) > 0 && !taskStatusSelected(task, query.Statuses) {
			continue
		}
		selected = append(selected, task)
	}

	keyword := strings.ToLower(strings.TrimSpace(query.Keyword))
	needsVideosBeforePage := keyword != "" || strings.TrimSpace(query.Sort) == "code"
	items := make([]TaskCenterItem, 0, len(selected))
	if needsVideosBeforePage {
		videos := l.loadTaskVideos(selected)
		for _, task := range selected {
			linked := videos[task.VideoID]
			if keyword != "" && !taskMatchesKeyword(task, linked, keyword) {
				continue
			}
			items = append(items, TaskCenterItem{Task: task, Video: linked})
		}
	} else {
		for _, task := range selected {
			items = append(items, TaskCenterItem{Task: task})
		}
	}
	sortTaskItems(items, query.Sort)

	total := len(items)
	limit := query.Limit
	if limit <= 0 {
		limit = defaultTaskPageLimit
	}
	if limit > maxTaskPageLimit {
		limit = maxTaskPageLimit
	}
	offset := max(query.Offset, 0)
	if offset > total {
		offset = total
	}
	end := min(offset+limit, total)
	pageItems := items[offset:end]
	if !needsVideosBeforePage && len(pageItems) > 0 {
		pageTasks := make([]tasks.Task, len(pageItems))
		for i := range pageItems {
			pageTasks[i] = pageItems[i].Task
		}
		videos := l.loadTaskVideos(pageTasks)
		for i := range pageItems {
			pageItems[i].Video = videos[pageItems[i].Task.VideoID]
		}
	}
	page := TaskCenterPage{
		Items:  pageItems,
		Total:  total,
		Facets: taskFacets(all),
	}
	return page, nil
}

// TaskDetail returns one task with execution history and its linked favorite.
func (l *Library) TaskDetail(id int64) (TaskCenterDetail, error) {
	manager, err := l.taskManager()
	if err != nil {
		return TaskCenterDetail{}, err
	}
	task, err := manager.Get(id)
	if err != nil {
		return TaskCenterDetail{}, err
	}
	attempts, err := manager.Attempts(id)
	if err != nil {
		return TaskCenterDetail{}, err
	}
	workItems, err := manager.WorkItems(id)
	if err != nil {
		return TaskCenterDetail{}, err
	}
	if attempts == nil {
		attempts = []tasks.Attempt{}
	}
	if workItems == nil {
		workItems = []tasks.WorkItem{}
	}
	linked := l.loadTaskVideos([]tasks.Task{task})[task.VideoID]
	return TaskCenterDetail{
		Task:      task,
		Video:     linked,
		Attempts:  attempts,
		WorkItems: workItems,
	}, nil
}

func (l *Library) PauseTask(id int64) error {
	manager, err := l.taskManager()
	if err != nil {
		return err
	}
	return manager.Pause(id)
}

func (l *Library) ResumeTask(id int64) error {
	manager, err := l.taskManager()
	if err != nil {
		return err
	}
	return manager.Resume(id)
}

func (l *Library) CancelTask(id int64) error {
	manager, err := l.taskManager()
	if err != nil {
		return err
	}
	task, err := manager.Get(id)
	if err != nil {
		return err
	}
	if err := manager.Cancel(id); err != nil {
		return err
	}
	// A queued/paused highlight never reaches its executor, so close its domain
	// row here. A running highlight is closed by the executor after ffmpeg
	// observes the cancellation context.
	if task.Type == tasks.TypeHighlight && task.State != tasks.StateRunning {
		l.finishHighlightTaskSubject(task)
	}
	return nil
}

func (l *Library) RetryTask(id int64) (tasks.Task, error) {
	manager, err := l.taskManager()
	if err != nil {
		return tasks.Task{}, err
	}
	return manager.Retry(id)
}

func (l *Library) loadTaskVideos(taskRows []tasks.Task) map[int64]*video.Video {
	out := make(map[int64]*video.Video)
	if l.videos == nil || len(taskRows) == 0 {
		return out
	}
	seen := make(map[int64]struct{}, len(taskRows))
	ids := make([]int64, 0, len(taskRows))
	for _, task := range taskRows {
		if task.VideoID <= 0 {
			continue
		}
		if _, ok := seen[task.VideoID]; ok {
			continue
		}
		seen[task.VideoID] = struct{}{}
		ids = append(ids, task.VideoID)
	}
	if len(ids) == 0 {
		return out
	}

	rows := make([]video.Video, 0, len(ids))
	if len(ids) <= 8 {
		for _, id := range ids {
			v, err := l.videos.GetAny(id)
			if err != nil {
				continue
			}
			rows = append(rows, *v)
		}
	} else {
		all, err := l.videos.ListAny()
		if err != nil {
			if l.log != nil {
				l.log.Warn("list task videos failed", "err", err)
			}
			return out
		}
		for i := range all {
			if _, ok := seen[all[i].ID]; ok {
				rows = append(rows, all[i])
			}
		}
	}
	l.attachReadModel(rows)
	for i := range rows {
		out[rows[i].ID] = &rows[i]
	}
	return out
}

func taskTitleForVideo(v video.Video) string {
	for _, candidate := range []string{v.JavTitleZh, v.JavTitle, v.Title} {
		if strings.TrimSpace(candidate) != "" {
			return candidate
		}
	}
	return v.FileName
}

func taskFacets(all []tasks.Task) TaskCenterFacets {
	facets := TaskCenterFacets{
		Types:    make(map[string]int),
		States:   make(map[string]int),
		Outcomes: make(map[string]int),
		Triggers: make(map[string]int),
		Statuses: make(map[string]int),
	}
	for _, task := range all {
		facets.Types[string(task.Type)]++
		facets.States[string(task.State)]++
		facets.Statuses[TaskDisplayStatus(task)]++
		if task.Outcome != "" {
			facets.Outcomes[string(task.Outcome)]++
		}
		if task.Trigger != "" {
			facets.Triggers[string(task.Trigger)]++
		}
	}
	return facets
}

// TaskDisplayStatus maps the control plane onto the single composite status
// shown and filtered in the task center.
func TaskDisplayStatus(task tasks.Task) string {
	if task.State == tasks.StateFinished {
		if task.Outcome != "" {
			return string(task.Outcome)
		}
		return "finished"
	}
	return string(task.State)
}

func taskStatusSelected(task tasks.Task, selected []string) bool {
	status := TaskDisplayStatus(task)
	for _, value := range selected {
		if value == status {
			return true
		}
	}
	return false
}

func taskMatchesKeyword(task tasks.Task, linked *video.Video, keyword string) bool {
	parts := []string{
		task.Title, task.Description, task.SubjectTitle, task.ErrorCode, task.Error,
		task.Progress.Current, task.Progress.Message,
	}
	if linked != nil {
		parts = append(parts,
			linked.FileName, linked.Title, linked.JavCode, linked.JavTitle, linked.JavTitleZh,
			linked.CollectionCode,
		)
	}
	for _, part := range parts {
		if strings.Contains(strings.ToLower(part), keyword) {
			return true
		}
	}
	return false
}

func sortTaskItems(items []TaskCenterItem, order string) {
	switch strings.TrimSpace(order) {
	case "code":
		sort.SliceStable(items, func(i, j int) bool {
			left := taskVideoCode(items[i])
			right := taskVideoCode(items[j])
			if left == right {
				return items[i].Task.UpdatedAt > items[j].Task.UpdatedAt
			}
			return left < right
		})
	case "failed":
		sort.SliceStable(items, func(i, j int) bool {
			leftFailed := items[i].Task.Outcome == tasks.OutcomeFailed || items[i].Task.Outcome == tasks.OutcomePartial
			rightFailed := items[j].Task.Outcome == tasks.OutcomeFailed || items[j].Task.Outcome == tasks.OutcomePartial
			if leftFailed != rightFailed {
				return leftFailed
			}
			return items[i].Task.UpdatedAt > items[j].Task.UpdatedAt
		})
	case "created", "created_asc", "created_desc":
		if order == "created_asc" {
			sort.SliceStable(items, func(i, j int) bool {
				return items[i].Task.CreatedAt < items[j].Task.CreatedAt
			})
		}
	}
}

func taskVideoCode(item TaskCenterItem) string {
	if item.Video == nil {
		return ""
	}
	if item.Video.JavCode != "" {
		return item.Video.JavCode
	}
	if item.Video.CollectionCode != "" {
		return item.Video.CollectionCode
	}
	return item.Video.FileName
}

func (l *Library) queueScrapeTask(videoID int64, force bool, trigger tasks.Trigger) (tasks.Task, bool, error) {
	manager, err := l.taskManager()
	if err != nil {
		return tasks.Task{}, false, err
	}
	payload, _ := json.Marshal(map[string]bool{"force": force})
	return manager.Enqueue(tasks.NewTask{
		Type:         tasks.TypeScrape,
		SubjectKind:  tasks.SubjectVideo,
		SubjectID:    strconv.FormatInt(videoID, 10),
		SubjectTitle: l.taskVideoTitle(videoID),
		VideoID:      videoID,
		Trigger:      trigger,
		Payload:      payload,
		DedupeKey:    "scrape:" + strconv.FormatInt(videoID, 10),
		MaxAttempts:  4,
	})
}

func (l *Library) queueTitleTranslationTask(videoID int64, trigger tasks.Trigger) (tasks.Task, bool, error) {
	manager, err := l.taskManager()
	if err != nil {
		return tasks.Task{}, false, err
	}
	return manager.Enqueue(tasks.NewTask{
		Type:         tasks.TypeTitleTranslation,
		SubjectKind:  tasks.SubjectVideo,
		SubjectID:    strconv.FormatInt(videoID, 10),
		SubjectTitle: l.taskVideoTitle(videoID),
		VideoID:      videoID,
		Trigger:      trigger,
		DedupeKey:    "title_translation:" + strconv.FormatInt(videoID, 10),
	})
}

func (l *Library) enqueueTranslationIDs(ids []int64) (int, error) {
	manager, err := l.taskManager()
	if err != nil {
		return 0, err
	}
	requests := make([]tasks.NewTask, 0, len(ids))
	for _, id := range ids {
		requests = append(requests, tasks.NewTask{
			Type:         tasks.TypeTitleTranslation,
			SubjectKind:  tasks.SubjectVideo,
			SubjectID:    strconv.FormatInt(id, 10),
			SubjectTitle: l.taskVideoTitle(id),
			VideoID:      id,
			Trigger:      tasks.TriggerManual,
			DedupeKey:    "title_translation:" + strconv.FormatInt(id, 10),
		})
	}
	return manager.EnqueueMany(requests, "")
}

func (l *Library) queueHighlightTask(h *video.Highlight, trigger tasks.Trigger) (tasks.Task, bool, error) {
	manager, err := l.taskManager()
	if err != nil {
		return tasks.Task{}, false, err
	}
	payload, _ := json.Marshal(map[string]int64{"highlightId": h.ID})
	return manager.Enqueue(tasks.NewTask{
		Type:         tasks.TypeHighlight,
		SubjectKind:  tasks.SubjectHighlight,
		SubjectID:    strconv.FormatInt(h.ID, 10),
		SubjectTitle: l.taskVideoTitle(h.VideoID),
		VideoID:      h.VideoID,
		Trigger:      trigger,
		Payload:      payload,
		DedupeKey:    "highlight:" + strconv.FormatInt(h.ID, 10),
	})
}

func (l *Library) taskVideoTitle(videoID int64) string {
	if l.videos == nil || videoID <= 0 {
		return ""
	}
	v, err := l.videos.GetAny(videoID)
	if err != nil {
		return ""
	}
	return taskTitleForVideo(*v)
}

func (l *Library) finishHighlightTaskSubject(task tasks.Task) {
	if l.videos == nil {
		return
	}
	id, err := strconv.ParseInt(task.SubjectID, 10, 64)
	if err != nil || id <= 0 {
		return
	}
	l.videos.FinishHighlightAsCancelled(id)
}

// RecoverHighlightTasks runs the highlight startup recovery and submits every
// recovered row through the unified kernel.
func (l *Library) RecoverHighlightTasks() error {
	if l.videos == nil {
		return nil
	}
	ids, err := l.videos.PrepareHighlightsForTaskKernel()
	if err != nil {
		return err
	}
	for _, id := range ids {
		h, err := l.videos.GetHighlight(id)
		if err != nil {
			continue
		}
		if _, _, err := l.queueHighlightTask(h, tasks.TriggerStartup); err != nil {
			return err
		}
	}
	return nil
}

// QueueContentScan submits one fingerprint task per eligible local favorite.
func (l *Library) QueueContentScan(trigger tasks.Trigger) error {
	if l.videos == nil {
		return nil
	}
	videos, err := l.videos.List()
	if err != nil {
		return err
	}
	requests := make([]tasks.NewTask, 0, len(videos))
	for _, v := range videos {
		if v.IsRemote() || v.Status != video.StatusAvailable {
			continue
		}
		requests = append(requests, tasks.NewTask{
			Type:         tasks.TypeContentScan,
			SubjectKind:  tasks.SubjectVideo,
			SubjectID:    strconv.FormatInt(v.ID, 10),
			SubjectTitle: taskTitleForVideo(v),
			VideoID:      v.ID,
			Trigger:      trigger,
			DedupeKey:    "content_scan:" + strconv.FormatInt(v.ID, 10),
		})
	}
	manager, err := l.taskManager()
	if err != nil {
		return err
	}
	_, err = manager.EnqueueMany(requests, "")
	return err
}

// QueueFileScan submits one file-existence task per active favorite.
func (l *Library) QueueFileScan(trigger tasks.Trigger) error {
	if l.videos == nil {
		return nil
	}
	videos, err := l.videos.List()
	if err != nil {
		return err
	}
	requests := make([]tasks.NewTask, 0, len(videos))
	for _, v := range videos {
		requests = append(requests, tasks.NewTask{
			Type:         tasks.TypeFileScan,
			SubjectKind:  tasks.SubjectVideo,
			SubjectID:    strconv.FormatInt(v.ID, 10),
			SubjectTitle: taskTitleForVideo(v),
			VideoID:      v.ID,
			Trigger:      trigger,
			DedupeKey:    "file_scan:" + strconv.FormatInt(v.ID, 10),
		})
	}
	manager, err := l.taskManager()
	if err != nil {
		return err
	}
	_, err = manager.EnqueueMany(requests, "")
	return err
}

// ContentScanStatus adapts the legacy duplicate-scan status read model from
// the unified task history so the duplicates page and task center agree.
func (l *Library) ContentScanStatus() video.ContentScanStatus {
	rows, ok := l.recentTaskBatch(tasks.TypeContentScan)
	if !ok {
		return video.ContentScanStatus{}
	}
	status := video.ContentScanStatus{
		Running: hasActiveTask(rows),
		Phase:   "comparing",
		Total:   len(rows),
	}
	if !status.Running {
		status.Phase = ""
	}
	for _, row := range rows {
		if row.State == tasks.StateFinished {
			status.Done++
			switch row.Outcome {
			case tasks.OutcomeSucceeded:
				status.Hashed++
			case tasks.OutcomeFailed, tasks.OutcomePartial:
				status.Failed++
			}
		}
		start := row.StartedAt
		if start == 0 {
			start = row.CreatedAt
		}
		if status.StartedAt == 0 || start < status.StartedAt {
			status.StartedAt = start
		}
		if row.FinishedAt > status.FinishedAt {
			status.FinishedAt = row.FinishedAt
		}
	}
	status.ExamineTotal = status.Total
	status.Examined = status.Total
	return status
}

// FileScanStatus adapts the legacy file-scan status read model from the
// unified task history.
func (l *Library) FileScanStatus() video.FileScanStatus {
	rows, ok := l.recentTaskBatch(tasks.TypeFileScan)
	if !ok {
		return video.FileScanStatus{}
	}
	status := video.FileScanStatus{
		Running: hasActiveTask(rows),
		Total:   len(rows),
	}
	for _, row := range rows {
		if row.State == tasks.StateFinished {
			status.Checked++
			switch row.Outcome {
			case tasks.OutcomeFailed:
				status.Error = row.Error
			case tasks.OutcomePartial:
				status.Offline++
			}
			if strings.Contains(row.Progress.Message, "移入回收站") {
				status.Removed++
			}
		}
		start := row.StartedAt
		if start == 0 {
			start = row.CreatedAt
		}
		if status.StartedAt == 0 || start < status.StartedAt {
			status.StartedAt = start
		}
		if row.FinishedAt > status.FinishedAt {
			status.FinishedAt = row.FinishedAt
		}
	}
	return status
}

// ActorFillStatus adapts the legacy actor-index progress line to the unified
// actor_fill task history.
func (l *Library) actorFillStatus() jav.ActorFillStatus {
	rows, ok := l.recentTaskBatch(tasks.TypeActorFill)
	if !ok {
		return jav.ActorFillStatus{}
	}
	status := jav.ActorFillStatus{
		Total:  len(rows),
		Active: hasActiveTask(rows),
	}
	for _, row := range rows {
		switch row.State {
		case tasks.StateQueued, tasks.StatePaused:
			status.Queued++
		case tasks.StateRunning, tasks.StateCancelling:
			status.Running++
			if status.Current == "" {
				status.Current = strings.TrimSpace(row.Progress.Current)
				if status.Current == "" {
					status.Current = row.SubjectTitle
				}
			}
		case tasks.StateFinished:
			switch {
			case row.Outcome == tasks.OutcomeSucceeded && row.ErrorCode == jav.ErrorNotFound:
				status.NotFound++
			case row.Outcome == tasks.OutcomeSucceeded:
				status.Succeeded++
			default:
				status.Failed++
			}
		}
	}
	return status
}

func (l *Library) recentTaskBatch(taskType tasks.Type) ([]tasks.Task, bool) {
	if l.tasks == nil {
		return nil, false
	}
	rows, err := l.tasks.List(tasks.Query{Types: []tasks.Type{taskType}, Sort: "updated_desc"})
	if err != nil || len(rows) == 0 {
		return nil, false
	}
	batch := ""
	for _, row := range rows {
		if hasActiveTask([]tasks.Task{row}) && row.BatchID != "" {
			batch = row.BatchID
			break
		}
	}
	if batch == "" {
		batch = rows[0].BatchID
	}
	if batch == "" {
		return rows[:1], true
	}
	out := make([]tasks.Task, 0, len(rows))
	for _, row := range rows {
		if row.BatchID == batch {
			out = append(out, row)
		}
	}
	return out, len(out) > 0
}

func hasActiveTask(rows []tasks.Task) bool {
	for _, row := range rows {
		if row.State == tasks.StateQueued || row.State == tasks.StateRunning || row.State == tasks.StatePaused || row.State == tasks.StateCancelling {
			return true
		}
	}
	return false
}
