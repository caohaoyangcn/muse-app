package cli

type fieldSpec struct {
	Name        string   `json:"name"`
	Group       string   `json:"group"`
	Type        string   `json:"type"`
	Unit        string   `json:"unit,omitempty"`
	Filters     []string `json:"filters,omitempty"`
	Values      []string `json:"values,omitempty"`
	Description string   `json:"description,omitempty"`
}

type fieldsResponse struct {
	Fields []fieldSpec `json:"fields"`
}

func fieldSpecs() []fieldSpec {
	return []fieldSpec{
		{Name: "id", Group: "library", Type: "int", Filters: []string{"show"}},
		{Name: "code", Group: "library", Type: "string", Filters: []string{"--search", "show"}},
		{Name: "title", Group: "library", Type: "string", Filters: []string{"--search"}},
		{Name: "fileName", Group: "local", Type: "string", Filters: []string{"--search", "show"}},
		{Name: "path", Group: "local", Type: "string", Filters: []string{"--search", "show"}},
		{Name: "ext", Group: "local", Type: "string", Filters: []string{"--ext"}},
		{Name: "size", Group: "local", Type: "int", Unit: "bytes", Filters: []string{"--min-size", "--max-size"}},
		{Name: "duration", Group: "local", Type: "int", Unit: "ms", Filters: []string{"--min-duration", "--max-duration"}},
		{Name: "width", Group: "local", Type: "int", Unit: "px", Filters: []string{"--min-width", "--max-width"}},
		{Name: "height", Group: "local", Type: "int", Unit: "px", Filters: []string{"--min-height", "--max-height"}},
		{Name: "frameRate", Group: "local", Type: "float", Unit: "fps", Filters: []string{"--min-fps", "--max-fps"}},
		{Name: "bitrate", Group: "local", Type: "int", Unit: "bits/s", Description: "--min-bitrate/--max-bitrate 使用 kbps", Filters: []string{"--min-bitrate", "--max-bitrate"}},
		{Name: "videoCodec", Group: "local", Type: "string", Filters: []string{"--video-codec"}},
		{Name: "audioCodec", Group: "local", Type: "string", Filters: []string{"--audio-codec"}},
		{Name: "status", Group: "local", Type: "enum", Values: []string{"available", "missing", "offline", "any"}, Filters: []string{"--status"}},
		{Name: "volume", Group: "local", Type: "string", Filters: []string{"--volume"}},
		{Name: "source", Group: "local", Type: "enum", Values: []string{"local", "remote"}, Filters: []string{"--local", "--remote"}},
		{Name: "createdAt", Group: "local", Type: "date", Unit: "unix ms", Filters: []string{"--added-after", "--added-before"}},
		{Name: "lastOpenedAt", Group: "local", Type: "date", Unit: "unix ms", Filters: []string{"--opened-after", "--opened-before", "--never-opened"}},
		{Name: "likeCount", Group: "library", Type: "int", Filters: []string{"--min-likes", "--max-likes"}},
		{Name: "javdbRating", Group: "javdb", Type: "float", Description: "浏览器扩展收集的 JavDB 评分，0 表示未知", Filters: []string{"--min-rating", "--max-rating", "--rated", "--unrated"}},
		{Name: "watchLaterAt", Group: "library", Type: "date", Unit: "unix ms", Description: "稍后再看加入时间，0 表示不在队列", Filters: []string{"--watch-later"}},
		{Name: "playlist", Group: "library", Type: "array<int>", Description: "所属片单 ID（0 为稍后再看）", Filters: []string{"--playlist"}},
		{Name: "previewStatus", Group: "cache", Type: "enum", Values: []string{"ready", "failed", "none", "any"}, Description: "悬停 / 长按预览缓存状态（由持久化缓存表得出）", Filters: []string{"--preview"}},
		{Name: "mosaicRestored", Group: "library", Type: "bool", Filters: []string{"--mosaic-restored"}},
		{Name: "hasZh", Group: "library", Type: "bool", Description: "已生成简体中文字幕（字幕记录的只读投影）", Filters: []string{"--subtitle"}},
		{Name: "unprobed", Group: "local", Type: "bool", Description: "视频编码为空", Filters: []string{"--unprobed"}},
		{Name: "actors", Group: "scraped", Type: "array<string>", Filters: []string{"--actor"}},
		{Name: "tags", Group: "scraped", Type: "array<string>", Filters: []string{"--tag"}},
		{Name: "studio", Group: "scraped", Type: "string", Filters: []string{"--studio"}},
		{Name: "series", Group: "scraped", Type: "string", Filters: []string{"--series"}},
		{Name: "provider", Group: "scraped", Type: "string", Filters: []string{"--provider"}},
		{Name: "releaseUnix", Group: "scraped", Type: "date", Unit: "unix seconds, UTC", Filters: []string{"--release-after", "--release-before", "--year"}},
		{Name: "durationMin", Group: "scraped", Type: "int", Unit: "minutes"},
		{Name: "isUncensored", Group: "scraped", Type: "bool", Values: []string{"true", "false", "unknown"}, Filters: []string{"--uncensored", "--censored"}},
		{Name: "scrapeStatus", Group: "scraped", Type: "enum", Values: []string{"queued", "running", "succeeded", "no_code", "not_found", "retryable", "blocked", "disabled", "failed"}, Filters: []string{"--scrape-status", "--scraped", "--unscraped"}},
		{Name: "coverStatus", Group: "scraped", Type: "enum", Values: []string{"none", "pending", "succeeded", "failed"}, Filters: []string{"--cover-status", "--has-cover", "--no-cover"}},
		{Name: "titleZhStatus", Group: "scraped", Type: "enum", Values: []string{"none", "succeeded", "failed"}, Filters: []string{"--title-zh"}},
	}
}
