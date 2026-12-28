package cli

import (
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"muse-app/backend/jav"
	"muse-app/backend/javdb"
	"muse-app/backend/video"
)

type listResponse struct {
	Items    []videoRow `json:"items"`
	Total    int        `json:"total"`
	Returned int        `json:"returned"`
	Limit    int        `json:"limit"`
	Offset   int        `json:"offset"`
}

type showResponse struct {
	Video     video.Video     `json:"video"`
	Metadata  *jav.Detail     `json:"metadata"`
	Playlists []playlistRef   `json:"playlists"`
	JavDB     *javdb.Snapshot `json:"javdb"`
	Preview   *previewRow     `json:"preview"`
}

type actorListResponse struct {
	Items    []jav.ActorSummary `json:"items"`
	Total    int                `json:"total"`
	Returned int                `json:"returned"`
	Limit    int                `json:"limit"`
	Offset   int                `json:"offset"`
}

type tagCount struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

type tagListResponse struct {
	Items    []tagCount `json:"items"`
	Total    int        `json:"total"`
	Returned int        `json:"returned"`
	Limit    int        `json:"limit"`
	Offset   int        `json:"offset"`
}

type trashResponse struct {
	Items         []video.Video `json:"items"`
	Total         int           `json:"total"`
	Returned      int           `json:"returned"`
	Limit         int           `json:"limit"`
	Offset        int           `json:"offset"`
	RetentionDays int           `json:"retentionDays"`
}

type statsResponse struct {
	Videos          int   `json:"videos"`
	Available       int   `json:"available"`
	Missing         int   `json:"missing"`
	Offline         int   `json:"offline"`
	Remote          int   `json:"remote"`
	Trashed         int   `json:"trashed"`
	Archived        int   `json:"archived"`
	TotalSizeBytes  int64 `json:"totalSizeBytes"`
	TotalDurationMs int64 `json:"totalDurationMs"`
	TotalLikes      int64 `json:"totalLikes"`
	Scraped         int   `json:"scraped"`
	WithActors      int   `json:"withActors"`
	WithTags        int   `json:"withTags"`
	WatchLater      int   `json:"watchLater"`
	Playlists       int   `json:"playlists"`
}

type infoResponse struct {
	DataDir       string `json:"dataDir"`
	Database      string `json:"database"`
	SchemaVersion int    `json:"schemaVersion"`
	Videos        int    `json:"videos"`
	Trashed       int    `json:"trashed"`
	Archived      int    `json:"archived"`
}

type facetCount struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

type facetResponse struct {
	Extensions     []facetCount `json:"extensions"`
	Resolutions    []facetCount `json:"resolutions"`
	VideoCodecs    []facetCount `json:"videoCodecs"`
	AudioCodecs    []facetCount `json:"audioCodecs"`
	Volumes        []facetCount `json:"volumes"`
	Statuses       []facetCount `json:"statuses"`
	Studios        []facetCount `json:"studios"`
	Series         []facetCount `json:"series"`
	Providers      []facetCount `json:"providers"`
	ReleaseYears   []facetCount `json:"releaseYears"`
	ScrapeStatuses []facetCount `json:"scrapeStatuses"`
	CoverStatuses  []facetCount `json:"coverStatuses"`
}

func runList(global globalOptions, args []string, stdout, stderr io.Writer) error {
	f := newFilters()
	fs := flag.NewFlagSet("list", flag.ContinueOnError)
	registerListFlags(fs, f)
	help, err := parseFlags(fs, args, stdout, "muse-cli list [flags]")
	if err != nil || help {
		return err
	}
	if fs.NArg() != 0 {
		return usageError("list 不接受位置参数；请用 --search 搜索")
	}
	if err := f.validate(); err != nil {
		return err
	}

	handle, err := openLibrary(global, stderr)
	if err != nil {
		return err
	}
	defer handle.Close()

	videos, err := loadVideos(handle.lib, f.Search)
	if err != nil {
		return databaseError("读取影片失败：%v", err)
	}
	metadata, err := loadMetadata(handle.lib, f.requiresMetadata())
	if err != nil {
		return err
	}
	filtered := filterVideos(videos, metadata, f)
	if strings.TrimSpace(f.Playlist) != "" {
		members, err := playlistMembership(handle.lib, f.Playlist)
		if err != nil {
			return err
		}
		filtered = filterByIDSet(filtered, members)
	}
	if f.Preview != "any" {
		rows, err := handle.lib.ListVideoPreviews()
		if err != nil {
			return databaseError("读取预览缓存失败：%v", err)
		}
		filtered = filterByPreview(filtered, rows, f.Preview)
	}
	sortVideos(filtered, metadata, f.Sort, f.Order)
	total := len(filtered)
	page := paginate(filtered, f.Limit, f.Offset)

	rows := make([]videoRow, 0, len(page))
	for _, v := range page {
		row := videoRow{Video: v}
		if metadata != nil {
			if d, ok := metadata[v.ID]; ok {
				copy := d
				row.Metadata = &copy
			}
		}
		rows = append(rows, row)
	}

	if global.JSON {
		return writeJSON(stdout, listResponse{
			Items: rows, Total: total, Returned: len(rows), Limit: f.Limit, Offset: f.Offset,
		})
	}
	printListTable(stdout, rows, metadata != nil)
	return nil
}

func registerListFlags(fs *flag.FlagSet, f *filters) {
	fs.StringVar(&f.Search, "search", "", "按文件名、路径、番号、原标题或中文译名搜索")
	fs.Var(&f.Actors, "actor", "演员名，可重复；同一字段取并集")
	fs.Var(&f.Tags, "tag", "标签，可重复；同一字段取并集")
	fs.Var(&f.Volumes, "volume", "卷根路径，例如 D: 或 D:\\，可重复")
	fs.Var(&f.Exts, "ext", "扩展名，逗号分隔或重复，例如 mp4,mkv")

	fs.StringVar(&f.Status, "status", "any", "文件状态：any、available、missing、offline")
	fs.BoolVar(&f.LocalOnly, "local", false, "只看本地文件")
	fs.BoolVar(&f.RemoteOnly, "remote", false, "只看网盘收藏")

	fs.Var(&f.MinSize, "min-size", "最小文件大小，例如 500MB、2GB")
	fs.Var(&f.MaxSize, "max-size", "最大文件大小，例如 2GB")
	fs.Var(&f.MinDuration, "min-duration", "最短时长，例如 60m、1h30m")
	fs.Var(&f.MaxDuration, "max-duration", "最长时长，例如 2h")

	fs.Var(&f.MinWidth, "min-width", "最小宽度（像素）")
	fs.Var(&f.MaxWidth, "max-width", "最大宽度（像素）")
	fs.Var(&f.MinHeight, "min-height", "最小高度（像素）")
	fs.Var(&f.MaxHeight, "max-height", "最大高度（像素）")
	fs.Var(&f.MinFPS, "min-fps", "最低帧率")
	fs.Var(&f.MaxFPS, "max-fps", "最高帧率")
	fs.Var(&f.MinBitrate, "min-bitrate", "最低码率（kbps）")
	fs.Var(&f.MaxBitrate, "max-bitrate", "最高码率（kbps）")
	fs.Var(&f.VideoCodecs, "video-codec", "视频编码，可重复；none 表示未知")
	fs.Var(&f.AudioCodecs, "audio-codec", "音频编码，可重复；none 表示无音轨")

	fs.Var(&f.AddedAfter, "added-after", "加入日期下限，YYYY-MM-DD，本地时区，含当天")
	fs.Var(&f.AddedBefore, "added-before", "加入日期上限，YYYY-MM-DD，本地时区，含当天")
	fs.Var(&f.OpenedAfter, "opened-after", "最后播放日期下限，YYYY-MM-DD，本地时区，含当天")
	fs.Var(&f.OpenedBefore, "opened-before", "最后播放日期上限，YYYY-MM-DD，本地时区，含当天")
	fs.BoolVar(&f.NeverOpened, "never-opened", false, "只看从未播放过的影片")
	fs.Var(&f.MinLikes, "min-likes", "最低点赞数")
	fs.Var(&f.MaxLikes, "max-likes", "最高点赞数")
	fs.BoolVar(&f.MosaicRestored, "mosaic-restored", false, "只看马赛克破解标记的影片")
	fs.BoolVar(&f.Unprobed, "unprobed", false, "只看尚未探测出视频编码的影片")
	fs.Var(&f.MinRating, "min-rating", "最低 JavDB 评分，例如 4.0")
	fs.Var(&f.MaxRating, "max-rating", "最高 JavDB 评分")
	fs.BoolVar(&f.Rated, "rated", false, "只看有 JavDB 评分的影片")
	fs.BoolVar(&f.Unrated, "unrated", false, "只看没有 JavDB 评分的影片")
	fs.BoolVar(&f.WatchLater, "watch-later", false, "只看稍后再看队列中的影片")
	fs.StringVar(&f.Playlist, "playlist", "", "只看指定片单中的影片：ID（0 为稍后再看）或名称")
	fs.StringVar(&f.Preview, "preview", "any", "悬停预览缓存状态：any、ready、failed、none")
	fs.StringVar(&f.Subtitle, "subtitle", "any", "中文字幕状态：any、zh（有中文字幕）、none（无中文字幕）")

	fs.Var(&f.Studios, "studio", "片商，精确匹配，可重复")
	fs.Var(&f.Series, "series", "系列，精确匹配，可重复")
	fs.Var(&f.Providers, "provider", "刮削来源，例如 javbus、avmoo、fc2cmadb")
	fs.Var(&f.ReleaseAfter, "release-after", "发行日期下限，YYYY-MM-DD（UTC），含当天")
	fs.Var(&f.ReleaseBefore, "release-before", "发行日期上限，YYYY-MM-DD（UTC），含当天")
	fs.Var(&f.Years, "year", "发行年份，逗号分隔或重复，例如 2023,2024")
	fs.BoolVar(&f.Uncensored, "uncensored", false, "只看无码刮削结果")
	fs.BoolVar(&f.Censored, "censored", false, "只看有码刮削结果")
	fs.Var(&f.ScrapeStatuses, "scrape-status", "刮削状态，可重复")
	fs.Var(&f.CoverStatuses, "cover-status", "封面状态，可重复")
	fs.StringVar(&f.TitleZh, "title-zh", "any", "中文译名状态：any、present、none、failed")
	fs.BoolVar(&f.Scraped, "scraped", false, "只看刮削成功的影片")
	fs.BoolVar(&f.Unscraped, "unscraped", false, "只看未刮削成功的影片")
	fs.BoolVar(&f.HasCover, "has-cover", false, "只看有刮削封面的影片")
	fs.BoolVar(&f.NoCover, "no-cover", false, "只看没有刮削封面的影片")
	fs.BoolVar(&f.WithMetadata, "with-metadata", false, "在结果中包含刮削元数据对象")

	fs.StringVar(&f.Sort, "sort", "created", "排序字段：created、opened、title、code、name、duration、size、width、height、resolution、bitrate、fps、likes、release、studio、watch-later、rating")
	fs.StringVar(&f.Order, "order", "desc", "排序方向：asc 或 desc")
	fs.IntVar(&f.Limit, "limit", 50, "返回条数；0 表示不限制")
	fs.IntVar(&f.Offset, "offset", 0, "跳过条数")
}

func runShow(global globalOptions, args []string, stdout, stderr io.Writer) error {
	parsed, err := parseShowArgs(args)
	if err != nil {
		return err
	}
	if parsed.help {
		_, _ = fmt.Fprint(stdout, `usage: muse-cli show [flags] <id|番号|文件名|路径>

flags:
  --part <值>       只匹配指定上下集标记，例如 1、2、A
  --no-metadata     不读取刮削详情
  --no-javdb        不读取 JavDB 评分与评论快照
`)
		return nil
	}

	handle, err := openLibrary(global, stderr)
	if err != nil {
		return err
	}
	defer handle.Close()

	selected, selectErr := resolveSelector(handle.lib, parsed.selector, parsed.part)
	if selectErr != nil {
		return selectErr
	}
	var metadata *jav.Detail
	if !parsed.noMetadata {
		detail, err := handle.lib.VideoJav(selected.ID)
		switch {
		case err == nil:
			metadata = detail
		case errors.Is(err, sql.ErrNoRows):
			// The favorite has never been scraped; absence is not an error.
		default:
			return databaseError("读取影片刮削详情失败：%v", err)
		}
	}
	var snapshot *javdb.Snapshot
	if !parsed.noJavDB {
		snapshot, err = handle.lib.JavDBSnapshot(selected.ID)
		if err != nil {
			return databaseError("读取 JavDB 快照失败：%v", err)
		}
	}

	playlists, err := videoPlaylists(handle.lib, selected.ID)
	if err != nil {
		return err
	}
	previewRowValue, err := previewForVideo(handle.lib, selected.ID)
	if err != nil {
		return err
	}
	if global.JSON {
		return writeJSON(stdout, showResponse{
			Video: selected, Metadata: metadata, Playlists: playlists, JavDB: snapshot,
			Preview: previewRowValue,
		})
	}
	printShow(stdout, selected, metadata, playlists, snapshot, previewRowValue)
	return nil
}

type showArgs struct {
	selector   string
	part       string
	noMetadata bool
	noJavDB    bool
	help       bool
}

// parseShowArgs accepts flags on either side of the selector, so an agent can
// write both `show ABW-180 --part 1` and `show --part 1 ABW-180`.
func parseShowArgs(args []string) (showArgs, error) {
	var parsed showArgs
	positionals := make([]string, 0, 1)
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--part":
			if i+1 >= len(args) {
				return showArgs{}, usageError("--part 需要一个值")
			}
			i++
			parsed.part = args[i]
		case strings.HasPrefix(arg, "--part="):
			parsed.part = strings.TrimPrefix(arg, "--part=")
		case arg == "--no-metadata":
			parsed.noMetadata = true
		case arg == "--no-javdb":
			parsed.noJavDB = true
		case arg == "-h" || arg == "--help":
			parsed.help = true
		case arg == "--":
			positionals = append(positionals, args[i+1:]...)
			i = len(args)
		case strings.HasPrefix(arg, "-"):
			return showArgs{}, usageError("show 不支持参数 %q", arg)
		default:
			positionals = append(positionals, arg)
		}
	}
	if parsed.help {
		return parsed, nil
	}
	if len(positionals) != 1 {
		return showArgs{}, usageError("show 需要一个 ID、番号、文件名或路径")
	}
	parsed.selector = strings.TrimSpace(positionals[0])
	if parsed.selector == "" {
		return showArgs{}, usageError("show 的查询值不能为空")
	}
	parsed.part = strings.TrimSpace(parsed.part)
	return parsed, nil
}

func resolveSelector(lib interface {
	Video(int64) (*video.Video, error)
	ListVideos() ([]video.Video, error)
}, selector, part string) (video.Video, error) {
	if id, err := strconv.ParseInt(selector, 10, 64); err == nil && id > 0 {
		v, err := lib.Video(id)
		if err == nil {
			return *v, nil
		}
		if errors.Is(err, video.ErrNotFound) {
			return video.Video{}, notFoundError("找不到 ID 为 %d 的影片", id)
		}
		return video.Video{}, databaseError("读取影片失败：%v", err)
	}

	all, err := lib.ListVideos()
	if err != nil {
		return video.Video{}, databaseError("读取影片失败：%v", err)
	}
	matches := make([]video.Video, 0, 1)
	for _, v := range all {
		if selectorMatches(v, selector, part) {
			matches = append(matches, v)
		}
	}
	switch len(matches) {
	case 0:
		if part != "" {
			return video.Video{}, notFoundError("找不到 %q（part=%s）", selector, part)
		}
		return video.Video{}, notFoundError("找不到 %q", selector)
	case 1:
		return matches[0], nil
	default:
		return video.Video{}, ambiguousError(selectorCandidates(matches), "匹配到 %d 部影片，请改用 ID 或 --part", len(matches))
	}
}

func selectorMatches(v video.Video, selector, part string) bool {
	if part != "" && !strings.EqualFold(strings.TrimSpace(v.CollectionPart), strings.TrimSpace(part)) {
		return false
	}
	if selector == "" {
		return false
	}
	key := jav.LookupKey(selector)
	if key != "" && (jav.LookupKey(v.JavCode) == key || jav.LookupKey(v.CollectionCode) == key) {
		return true
	}
	if strings.EqualFold(v.FileName, selector) {
		return true
	}
	if samePath(v.Path, selector) {
		return true
	}
	for _, candidate := range []string{v.Title, v.JavTitle, v.JavTitleZh} {
		if candidate != "" && strings.EqualFold(candidate, selector) {
			return true
		}
	}
	return false
}

func samePath(a, b string) bool {
	return strings.EqualFold(
		filepath.Clean(filepath.FromSlash(a)),
		filepath.Clean(filepath.FromSlash(b)),
	)
}

func selectorCandidates(videos []video.Video) []candidate {
	out := make([]candidate, 0, len(videos))
	for _, v := range videos {
		out = append(out, candidate{
			ID:       v.ID,
			Code:     displayCode(v),
			FileName: v.FileName,
			Path:     v.Path,
			Part:     v.CollectionPart,
		})
	}
	return out
}

func runActors(global globalOptions, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("actors", flag.ContinueOnError)
	var search string
	var limit, offset int
	fs.StringVar(&search, "search", "", "按演员名或别名搜索")
	addPagingFlags(fs, &limit, &offset)
	help, err := parseFlags(fs, args, stdout, "muse-cli actors [flags]")
	if err != nil || help {
		return err
	}
	if fs.NArg() != 0 {
		return usageError("actors 不接受位置参数")
	}
	if err := validatePaging(limit, offset); err != nil {
		return err
	}

	handle, err := openLibrary(global, stderr)
	if err != nil {
		return err
	}
	defer handle.Close()
	actors, err := handle.lib.ListActors()
	if err != nil {
		return databaseError("读取演员索引失败：%v", err)
	}
	needle := strings.ToLower(strings.TrimSpace(search))
	filtered := make([]jav.ActorSummary, 0, len(actors))
	for _, actor := range actors {
		if needle == "" || actorSearchMatch(actor, needle) {
			filtered = append(filtered, actor)
		}
	}
	sort.SliceStable(filtered, func(i, j int) bool {
		if filtered[i].Count != filtered[j].Count {
			return filtered[i].Count > filtered[j].Count
		}
		return strings.ToLower(filtered[i].Name) < strings.ToLower(filtered[j].Name)
	})
	total := len(filtered)
	page := paginate(filtered, limit, offset)
	if global.JSON {
		return writeJSON(stdout, actorListResponse{Items: page, Total: total, Returned: len(page), Limit: limit, Offset: offset})
	}
	printActorsTable(stdout, page)
	return nil
}

func actorSearchMatch(actor jav.ActorSummary, needle string) bool {
	if strings.Contains(strings.ToLower(actor.Name), needle) {
		return true
	}
	for _, alias := range actor.Aliases {
		if strings.Contains(strings.ToLower(alias), needle) {
			return true
		}
	}
	return false
}

func runTags(global globalOptions, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("tags", flag.ContinueOnError)
	var search string
	var limit, offset int
	fs.StringVar(&search, "search", "", "按标签名搜索")
	addPagingFlags(fs, &limit, &offset)
	help, err := parseFlags(fs, args, stdout, "muse-cli tags [flags]")
	if err != nil || help {
		return err
	}
	if fs.NArg() != 0 {
		return usageError("tags 不接受位置参数")
	}
	if err := validatePaging(limit, offset); err != nil {
		return err
	}

	handle, err := openLibrary(global, stderr)
	if err != nil {
		return err
	}
	defer handle.Close()
	videos, err := handle.lib.ListVideos()
	if err != nil {
		return databaseError("读取影片失败：%v", err)
	}
	counts := make(map[string]int)
	for _, v := range videos {
		for _, tag := range v.Tags {
			tag = strings.TrimSpace(tag)
			if tag != "" {
				counts[tag]++
			}
		}
	}
	needle := strings.ToLower(strings.TrimSpace(search))
	items := make([]tagCount, 0, len(counts))
	for name, count := range counts {
		if needle == "" || strings.Contains(strings.ToLower(name), needle) {
			items = append(items, tagCount{Name: name, Count: count})
		}
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Count != items[j].Count {
			return items[i].Count > items[j].Count
		}
		return strings.ToLower(items[i].Name) < strings.ToLower(items[j].Name)
	})
	total := len(items)
	page := paginate(items, limit, offset)
	if global.JSON {
		return writeJSON(stdout, tagListResponse{Items: page, Total: total, Returned: len(page), Limit: limit, Offset: offset})
	}
	printTagsTable(stdout, page)
	return nil
}

func runTrash(global globalOptions, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("trash", flag.ContinueOnError)
	var search string
	var limit, offset int
	fs.StringVar(&search, "search", "", "按文件名、路径、番号或标题搜索")
	addPagingFlags(fs, &limit, &offset)
	help, err := parseFlags(fs, args, stdout, "muse-cli trash [flags]")
	if err != nil || help {
		return err
	}
	if fs.NArg() != 0 {
		return usageError("trash 不接受位置参数")
	}
	if err := validatePaging(limit, offset); err != nil {
		return err
	}

	handle, err := openLibrary(global, stderr)
	if err != nil {
		return err
	}
	defer handle.Close()
	snapshot, err := handle.lib.ListTrash()
	if err != nil {
		return databaseError("读取回收站失败：%v", err)
	}
	needle := strings.ToLower(strings.TrimSpace(search))
	filtered := make([]video.Video, 0, len(snapshot.Videos))
	for _, v := range snapshot.Videos {
		if needle == "" || trashSearchMatch(v, needle) {
			filtered = append(filtered, v)
		}
	}
	total := len(filtered)
	page := paginate(filtered, limit, offset)
	if global.JSON {
		return writeJSON(stdout, trashResponse{
			Items: page, Total: total, Returned: len(page),
			Limit: limit, Offset: offset, RetentionDays: snapshot.RetentionDays,
		})
	}
	printTrashTable(stdout, page)
	return nil
}

func trashSearchMatch(v video.Video, needle string) bool {
	for _, value := range []string{v.FileName, v.Path, v.Title, v.JavCode, v.JavTitle, v.JavTitleZh} {
		if strings.Contains(strings.ToLower(value), needle) {
			return true
		}
	}
	return false
}

func runStats(global globalOptions, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("stats", flag.ContinueOnError)
	help, err := parseFlags(fs, args, stdout, "muse-cli stats")
	if err != nil || help {
		return err
	}
	if fs.NArg() != 0 {
		return usageError("stats 不接受位置参数")
	}
	handle, err := openLibrary(global, stderr)
	if err != nil {
		return err
	}
	defer handle.Close()
	stats, err := collectStats(handle)
	if err != nil {
		return err
	}
	if global.JSON {
		return writeJSON(stdout, stats)
	}
	printStats(stdout, stats)
	return nil
}

func collectStats(handle *libraryHandle) (statsResponse, error) {
	videos, err := handle.lib.ListVideos()
	if err != nil {
		return statsResponse{}, databaseError("读取影片失败：%v", err)
	}
	trash, err := handle.lib.ListTrash()
	if err != nil {
		return statsResponse{}, databaseError("读取回收站失败：%v", err)
	}
	archived, err := handle.lib.ListArchived()
	if err != nil {
		return statsResponse{}, databaseError("读取归档失败：%v", err)
	}
	playlists, err := handle.lib.ListPlaylists()
	if err != nil {
		return statsResponse{}, databaseError("读取片单失败：%v", err)
	}
	stats := statsResponse{
		Videos:    len(videos),
		Trashed:   len(trash.Videos),
		Archived:  len(archived),
		Playlists: len(playlists),
	}
	for _, v := range videos {
		stats.TotalSizeBytes += v.FileSize
		stats.TotalDurationMs += v.DurationMs
		stats.TotalLikes += v.LikeCount
		if v.VolumeOffline {
			stats.Offline++
		}
		switch {
		case v.Status == video.StatusMissing:
			stats.Missing++
		case v.Status == video.StatusAvailable && !v.VolumeOffline:
			stats.Available++
		}
		if v.SourceID > 0 {
			stats.Remote++
		}
		if v.JavCode != "" {
			stats.Scraped++
		}
		if len(v.Actors) > 0 {
			stats.WithActors++
		}
		if len(v.Tags) > 0 {
			stats.WithTags++
		}
		if v.WatchLaterAt > 0 {
			stats.WatchLater++
		}
	}
	return stats, nil
}

func runInfo(global globalOptions, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("info", flag.ContinueOnError)
	help, err := parseFlags(fs, args, stdout, "muse-cli info")
	if err != nil || help {
		return err
	}
	if fs.NArg() != 0 {
		return usageError("info 不接受位置参数")
	}
	handle, err := openLibrary(global, stderr)
	if err != nil {
		return err
	}
	defer handle.Close()
	videos, err := handle.lib.ListVideos()
	if err != nil {
		return databaseError("读取影片失败：%v", err)
	}
	trash, err := handle.lib.ListTrash()
	if err != nil {
		return databaseError("读取回收站失败：%v", err)
	}
	archived, err := handle.lib.ListArchived()
	if err != nil {
		return databaseError("读取归档失败：%v", err)
	}
	info := infoResponse{
		DataDir:       handle.dataDir,
		Database:      handle.dbPath,
		SchemaVersion: handle.schemaVersion,
		Videos:        len(videos),
		Trashed:       len(trash.Videos),
		Archived:      len(archived),
	}
	if global.JSON {
		return writeJSON(stdout, info)
	}
	printInfo(stdout, info)
	return nil
}

func runFacets(global globalOptions, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("facets", flag.ContinueOnError)
	help, err := parseFlags(fs, args, stdout, "muse-cli facets")
	if err != nil || help {
		return err
	}
	if fs.NArg() != 0 {
		return usageError("facets 不接受位置参数")
	}
	handle, err := openLibrary(global, stderr)
	if err != nil {
		return err
	}
	defer handle.Close()
	videos, err := handle.lib.ListVideos()
	if err != nil {
		return databaseError("读取影片失败：%v", err)
	}
	metadata, err := loadMetadata(handle.lib, true)
	if err != nil {
		return err
	}
	facets := collectFacets(videos, metadata)
	if global.JSON {
		return writeJSON(stdout, facets)
	}
	printFacets(stdout, facets)
	return nil
}

func collectFacets(videos []video.Video, metadata map[int64]jav.Detail) facetResponse {
	extensions := make(counter)
	resolutions := make(counter)
	videoCodecs := make(counter)
	audioCodecs := make(counter)
	volumes := make(counter)
	statuses := make(counter)
	studios := make(counter)
	series := make(counter)
	providers := make(counter)
	releaseYears := make(counter)
	scrapeStatuses := make(counter)
	coverStatuses := make(counter)

	for _, v := range videos {
		ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(v.FileName)), ".")
		if ext == "" {
			ext = "unknown"
		}
		extensions.add(ext)
		resolutions.add(resolutionFacet(v.Width, v.Height))
		if strings.TrimSpace(v.VideoCodec) == "" {
			videoCodecs.add("unknown")
		} else {
			videoCodecs.add(v.VideoCodec)
		}
		if strings.TrimSpace(v.AudioCodec) == "" {
			audioCodecs.add("none")
		} else {
			audioCodecs.add(v.AudioCodec)
		}
		switch {
		case v.SourceID > 0:
			volumes.add("remote")
		case strings.TrimSpace(v.VolumeRoot) == "":
			volumes.add("unknown")
		default:
			volumes.add(v.VolumeRoot)
		}
		statuses.add(statusLabel(v))
		if d, ok := metadata[v.ID]; ok {
			studios.add(orUnknown(d.Studio))
			series.add(orUnknown(d.Series))
			providers.add(orUnknown(d.Provider))
			releaseYears.add(releaseYearFacet(d))
			scrapeStatuses.add(orUnknown(d.ScrapeStatus))
			coverStatuses.add(orUnknown(d.CoverStatus))
		} else {
			// Keep unscraped favorites visible in the distributions instead of
			// silently dropping them from every scraped facet.
			studios.add("unknown")
			series.add("unknown")
			providers.add("unknown")
			releaseYears.add("unknown")
			scrapeStatuses.add("unknown")
			coverStatuses.add("unknown")
		}
	}
	return facetResponse{
		Extensions:     extensions.list(),
		Resolutions:    resolutions.list(),
		VideoCodecs:    videoCodecs.list(),
		AudioCodecs:    audioCodecs.list(),
		Volumes:        volumes.list(),
		Statuses:       statuses.list(),
		Studios:        studios.list(),
		Series:         series.list(),
		Providers:      providers.list(),
		ReleaseYears:   releaseYears.list(),
		ScrapeStatuses: scrapeStatuses.list(),
		CoverStatuses:  coverStatuses.list(),
	}
}

type counter map[string]int

func (c counter) add(value string) {
	value = strings.TrimSpace(value)
	if value == "" {
		value = "unknown"
	}
	c[value]++
}

func (c counter) list() []facetCount {
	out := make([]facetCount, 0, len(c))
	for name, count := range c {
		out = append(out, facetCount{Name: name, Count: count})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out
}

func orUnknown(value string) string {
	if strings.TrimSpace(value) == "" {
		return "unknown"
	}
	return value
}

func resolutionFacet(width, height int) string {
	if width <= 0 || height <= 0 {
		return "unknown"
	}
	return fmt.Sprintf("%dx%d", width, height)
}

func releaseYearFacet(metadata jav.Detail) string {
	if metadata.ReleaseUnix == nil || *metadata.ReleaseUnix <= 0 {
		return "unknown"
	}
	return fmt.Sprintf("%d", time.Unix(*metadata.ReleaseUnix, 0).UTC().Year())
}

func runFields(global globalOptions, args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("fields", flag.ContinueOnError)
	help, err := parseFlags(fs, args, stdout, "muse-cli fields")
	if err != nil || help {
		return err
	}
	if fs.NArg() != 0 {
		return usageError("fields 不接受位置参数")
	}
	fields := fieldSpecs()
	if global.JSON {
		return writeJSON(stdout, fieldsResponse{Fields: fields})
	}
	printFieldsTable(stdout, fields)
	return nil
}

func addPagingFlags(fs *flag.FlagSet, limit, offset *int) {
	fs.IntVar(limit, "limit", 50, "返回条数；0 表示不限制")
	fs.IntVar(offset, "offset", 0, "跳过条数")
}

func validatePaging(limit, offset int) error {
	if limit < 0 || offset < 0 {
		return usageError("--limit 与 --offset 不能为负数")
	}
	return nil
}
