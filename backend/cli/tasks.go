package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"strconv"
	"strings"
	"text/tabwriter"

	"muse-app/backend/api"
	"muse-app/backend/tasks"
)

const taskPageMax = 1000

type taskListResponse struct {
	Items    []api.TaskCenterItem `json:"items"`
	Total    int                  `json:"total"`
	Returned int                  `json:"returned"`
	Limit    int                  `json:"limit"`
	Offset   int                  `json:"offset"`
	Facets   api.TaskCenterFacets `json:"facets"`
}

type taskFilters struct {
	Types     csvList
	States    csvList
	Outcomes  csvList
	Triggers  csvList
	Statuses  csvList
	VideoIDs  int64List
	Retryable bool
	Search    string
	Sort      string
	Limit     int
	Offset    int
}

func newTaskFilters() *taskFilters {
	return &taskFilters{Sort: "updated_desc", Limit: 50}
}

func (f *taskFilters) query() tasks.Query {
	return tasks.Query{
		Types:     mapTaskValues(f.Types, func(v string) tasks.Type { return tasks.Type(v) }),
		States:    mapTaskValues(f.States, func(v string) tasks.State { return tasks.State(v) }),
		Outcomes:  mapTaskValues(f.Outcomes, func(v string) tasks.Outcome { return tasks.Outcome(v) }),
		Triggers:  mapTaskValues(f.Triggers, func(v string) tasks.Trigger { return tasks.Trigger(v) }),
		Statuses:  normalizedTaskValues(f.Statuses),
		Retryable: f.Retryable,
		VideoIDs:  []int64(f.VideoIDs),
		Keyword:   strings.TrimSpace(f.Search),
		Sort:      f.Sort,
		Limit:     f.Limit,
		Offset:    f.Offset,
	}
}

func normalizedTaskValues(values []string) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		out = append(out, strings.ToLower(strings.TrimSpace(value)))
	}
	return out
}

func mapTaskValues[T ~string](values []string, convert func(string) T) []T {
	out := make([]T, 0, len(values))
	for _, value := range values {
		out = append(out, convert(strings.ToLower(strings.TrimSpace(value))))
	}
	return out
}

var taskTypeSet = map[string]bool{
	string(tasks.TypeScrape):           true,
	string(tasks.TypeTitleTranslation): true,
	string(tasks.TypeActorFill):        true,
	string(tasks.TypeJavDBSync):        true,
}

var taskStateSet = map[string]bool{
	string(tasks.StateQueued):     true,
	string(tasks.StateRunning):    true,
	string(tasks.StateWaiting):    true,
	string(tasks.StatePaused):     true,
	string(tasks.StateCancelling): true,
	string(tasks.StateFinished):   true,
}

var taskOutcomeSet = map[string]bool{
	string(tasks.OutcomeSucceeded): true,
	string(tasks.OutcomePartial):   true,
	string(tasks.OutcomeFailed):    true,
	string(tasks.OutcomeCancelled): true,
}

var taskTriggerSet = map[string]bool{
	string(tasks.TriggerManual):  true,
	string(tasks.TriggerStartup): true,
	string(tasks.TriggerWatcher): true,
	string(tasks.TriggerRule):    true,
}

var taskStatusSet = map[string]bool{
	"queued":     true,
	"running":    true,
	"waiting":    true,
	"paused":     true,
	"cancelling": true,
	"finished":   true,
	"succeeded":  true,
	"partial":    true,
	"failed":     true,
	"cancelled":  true,
}

var taskSortSet = map[string]bool{
	"updated_desc":  true,
	"updated_asc":   true,
	"created_desc":  true,
	"created_asc":   true,
	"priority_desc": true,
	"started_desc":  true,
	"failed":        true,
	"code":          true,
}

func (f *taskFilters) validate() error {
	if err := validatePaging(f.Limit, f.Offset); err != nil {
		return err
	}
	if f.Limit > taskPageMax {
		return usageError("--limit 最多 %d；导出全部请用 --limit 0", taskPageMax)
	}
	if err := validateEnumList(f.Types, taskTypeSet, "--type"); err != nil {
		return err
	}
	if err := validateEnumList(f.States, taskStateSet, "--state"); err != nil {
		return err
	}
	if err := validateEnumList(f.Outcomes, taskOutcomeSet, "--outcome"); err != nil {
		return err
	}
	if err := validateEnumList(f.Triggers, taskTriggerSet, "--trigger"); err != nil {
		return err
	}
	if err := validateEnumList(f.Statuses, taskStatusSet, "--status"); err != nil {
		return err
	}
	if !taskSortSet[f.Sort] {
		return usageError("不支持的排序字段 %q", f.Sort)
	}
	return nil
}

func runTasks(global globalOptions, args []string, stdout, stderr io.Writer) error {
	f := newTaskFilters()
	fs := flag.NewFlagSet("tasks", flag.ContinueOnError)
	fs.Var(&f.Types, "type", "任务类型，可重复或逗号分隔：scrape、title_translation、actor_fill、javdb_sync")
	fs.Var(&f.States, "state", "控制面状态，可重复或逗号分隔：queued、running、waiting、paused、cancelling、finished")
	fs.Var(&f.Outcomes, "outcome", "终态结果，可重复或逗号分隔：succeeded、partial、failed、cancelled")
	fs.Var(&f.Triggers, "trigger", "触发来源，可重复或逗号分隔：manual、startup、watcher、rule")
	fs.Var(&f.Statuses, "status", "任务中心显示状态，可重复或逗号分隔：queued、running、waiting、paused、cancelling、finished、succeeded、partial、failed、cancelled")
	fs.Var(&f.VideoIDs, "video", "关联影片 ID，可重复或逗号分隔")
	fs.BoolVar(&f.Retryable, "retryable", false, "只看可重试的终态任务（未重试的 failed、partial、cancelled）")
	fs.StringVar(&f.Search, "search", "", "按任务标题、错误、关联影片番号或片名搜索")
	fs.StringVar(&f.Sort, "sort", "updated_desc", "排序：updated_desc、updated_asc、created_desc、created_asc、priority_desc、started_desc、failed、code")
	addPagingFlags(fs, &f.Limit, &f.Offset)
	help, err := parseFlags(fs, args, stdout, "muse-cli tasks [flags]")
	if err != nil || help {
		return err
	}
	if fs.NArg() != 0 {
		return usageError("tasks 不接受位置参数；用 `task <ID>` 查看单个任务详情")
	}
	if err := f.validate(); err != nil {
		return err
	}

	handle, err := openLibrary(global, stderr)
	if err != nil {
		return err
	}
	defer handle.Close()
	page, err := loadTaskPage(handle.lib, f.query(), f.Limit, f.Offset)
	if err != nil {
		return databaseError("读取任务失败：%v", err)
	}
	if global.JSON {
		return writeJSON(stdout, taskListResponse{
			Items: page.Items, Total: page.Total, Returned: len(page.Items),
			Limit: f.Limit, Offset: f.Offset, Facets: page.Facets,
		})
	}
	printTasksTable(stdout, page.Items)
	return nil
}

// loadTaskPage keeps --limit 0 truly unlimited: api.QueryTasks caps one call at
// 1000 rows, so an unlimited export walks its pages until Total is reached.
func loadTaskPage(lib *api.Library, query tasks.Query, limit, offset int) (api.TaskCenterPage, error) {
	query.Offset = offset
	if limit > 0 {
		query.Limit = limit
		return lib.QueryTasks(query)
	}
	all := api.TaskCenterPage{Items: []api.TaskCenterItem{}}
	for {
		query.Limit = taskPageMax
		page, err := lib.QueryTasks(query)
		if err != nil {
			return api.TaskCenterPage{}, err
		}
		all.Total = page.Total
		all.Facets = page.Facets
		all.Items = append(all.Items, page.Items...)
		query.Offset += len(page.Items)
		if len(page.Items) == 0 || query.Offset >= page.Total {
			return all, nil
		}
	}
}

func runTask(global globalOptions, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("task", flag.ContinueOnError)
	help, err := parseFlags(fs, args, stdout, "muse-cli task <ID>")
	if err != nil || help {
		return err
	}
	if fs.NArg() != 1 {
		return usageError("task 需要且只需要一个任务 ID")
	}
	id, err := strconv.ParseInt(strings.TrimSpace(fs.Arg(0)), 10, 64)
	if err != nil || id <= 0 {
		return usageError("任务 ID 必须是正整数")
	}

	handle, err := openLibrary(global, stderr)
	if err != nil {
		return err
	}
	defer handle.Close()
	detail, err := handle.lib.TaskDetail(id)
	if err != nil {
		if errors.Is(err, tasks.ErrNotFound) {
			return notFoundError("找不到 ID 为 %d 的任务", id)
		}
		return databaseError("读取任务详情失败：%v", err)
	}
	if global.JSON {
		return writeJSON(stdout, detail)
	}
	printTaskDetail(stdout, detail)
	return nil
}

func printTasksTable(w io.Writer, items []api.TaskCenterItem) {
	if len(items) == 0 {
		writeln(w, "没有匹配的任务")
		return
	}
	tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
	writeln(tw, "ID\tTYPE\tSTATUS\tATTEMPTS\tPROGRESS\tSUBJECT\tUPDATED\tERROR")
	for _, item := range items {
		task := item.Task
		writef(tw, "%d\t%s\t%s\t%d/%d\t%s\t%s\t%s\t%s\n",
			task.ID,
			task.Type,
			api.TaskDisplayStatus(task),
			task.Attempts,
			task.MaxAttempts,
			taskProgressLabel(task.Progress),
			truncate(emptyDash(taskSubject(item)), 36),
			formatTimeMillis(task.UpdatedAt),
			truncate(emptyDash(taskErrorLabel(task)), 40),
		)
	}
	_ = tw.Flush()
}

func printTaskDetail(w io.Writer, detail api.TaskCenterDetail) {
	task := detail.Task
	printKV(w, "ID", fmt.Sprintf("%d", task.ID))
	printKV(w, "Type", string(task.Type))
	printKV(w, "Title", task.Title)
	printKV(w, "Status", api.TaskDisplayStatus(task))
	printKV(w, "State", string(task.State))
	printKV(w, "Outcome", emptyDash(string(task.Outcome)))
	printKV(w, "Trigger", string(task.Trigger))
	printKV(w, "Priority", fmt.Sprintf("%d", task.Priority))
	printKV(w, "Executor", emptyDash(task.Executor))
	printKV(w, "Attempts", fmt.Sprintf("%d/%d", task.Attempts, task.MaxAttempts))
	printKV(w, "Progress", taskProgressLabel(task.Progress))
	if task.ErrorCode != "" {
		printKV(w, "Error code", task.ErrorCode)
	}
	if task.Error != "" {
		printKV(w, "Error", task.Error)
	}
	if task.Description != "" {
		printKV(w, "Description", task.Description)
	}
	if task.SubjectTitle != "" {
		printKV(w, "Subject", task.SubjectTitle)
	}
	if detail.Video != nil {
		v := detail.Video
		printKV(w, "Video", fmt.Sprintf("#%d %s %s", v.ID, emptyDash(displayCode(*v)), truncate(displayTitle(*v), 60)))
	}
	if task.BatchID != "" {
		printKV(w, "Batch", task.BatchID)
	}
	if task.RetryOf > 0 {
		printKV(w, "Retry of", fmt.Sprintf("%d", task.RetryOf))
	}
	printKV(w, "Created", formatTimeMillis(task.CreatedAt))
	printKV(w, "Started", formatTimeMillis(task.StartedAt))
	printKV(w, "Finished", formatTimeMillis(task.FinishedAt))
	printKV(w, "Updated", formatTimeMillis(task.UpdatedAt))
	if task.NextAttemptAt > 0 {
		printKV(w, "Next attempt", formatTimeMillis(task.NextAttemptAt))
	}

	if len(detail.Attempts) > 0 {
		writeln(w)
		writeln(w, "Attempts:")
		tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
		writeln(tw, "NUMBER\tSTATE\tSTARTED\tFINISHED\tERROR")
		for _, attempt := range detail.Attempts {
			writef(tw, "%d\t%s\t%s\t%s\t%s\n",
				attempt.Number, attempt.State,
				formatTimeMillis(attempt.StartedAt), formatTimeMillis(attempt.FinishedAt),
				truncate(emptyDash(firstNonEmpty(attempt.Error, attempt.ErrorCode, attempt.Message)), 48))
		}
		_ = tw.Flush()
	}
	if len(detail.WorkItems) > 0 {
		writeln(w)
		writeln(w, "Work items:")
		tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
		writeln(tw, "KEY\tSTATE\tATTEMPTS\tERROR")
		for _, item := range detail.WorkItems {
			writef(tw, "%s\t%s\t%d\t%s\n",
				truncate(item.Key, 32), item.State, item.Attempts,
				truncate(emptyDash(firstNonEmpty(item.Error, item.Result)), 48))
		}
		_ = tw.Flush()
	}
}

func taskSubject(item api.TaskCenterItem) string {
	if strings.TrimSpace(item.Task.SubjectTitle) != "" {
		return item.Task.SubjectTitle
	}
	if item.Video != nil {
		if code := displayCode(*item.Video); code != "" {
			return code
		}
		return displayTitle(*item.Video)
	}
	return item.Task.Title
}

func taskProgressLabel(progress tasks.Progress) string {
	if progress.Done == 0 && progress.Total == 0 && progress.Failed == 0 &&
		progress.Unit == "" && progress.Current == "" && progress.Message == "" {
		return "-"
	}
	total := "?"
	if progress.Total > 0 {
		total = strconv.Itoa(progress.Total)
	}
	label := fmt.Sprintf("%d/%s", progress.Done, total)
	if progress.Unit != "" {
		label += " " + progress.Unit
	}
	if progress.Current != "" {
		label += " " + progress.Current
	}
	if progress.Failed > 0 {
		label += fmt.Sprintf(" (失败 %d)", progress.Failed)
	}
	return label
}

func taskErrorLabel(task tasks.Task) string {
	if strings.TrimSpace(task.Error) != "" {
		return task.Error
	}
	if strings.TrimSpace(task.ErrorCode) != "" {
		return task.ErrorCode
	}
	return ""
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}
