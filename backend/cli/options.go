package cli

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"muse-app/backend/jav"
)

type stringList []string

func (v *stringList) String() string { return strings.Join(*v, ",") }

func (v *stringList) Set(value string) error {
	value = strings.TrimSpace(value)
	if value == "" {
		return fmt.Errorf("值不能为空")
	}
	*v = append(*v, value)
	return nil
}

type csvList []string

func (v *csvList) String() string { return strings.Join(*v, ",") }

func (v *csvList) Set(value string) error {
	for _, part := range strings.Split(value, ",") {
		part = strings.TrimSpace(part)
		if part != "" {
			*v = append(*v, part)
		}
	}
	if len(*v) == 0 {
		return fmt.Errorf("值不能为空")
	}
	return nil
}

type optionalInt struct {
	set   bool
	value int
}

func (v *optionalInt) String() string {
	if !v.set {
		return ""
	}
	return strconv.Itoa(v.value)
}

func (v *optionalInt) Set(raw string) error {
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return fmt.Errorf("需要整数")
	}
	v.set, v.value = true, n
	return nil
}

type optionalInt64 struct {
	set   bool
	value int64
}

func (v *optionalInt64) String() string {
	if !v.set {
		return ""
	}
	return strconv.FormatInt(v.value, 10)
}

func (v *optionalInt64) Set(raw string) error {
	n, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil {
		return fmt.Errorf("需要整数")
	}
	v.set, v.value = true, n
	return nil
}

type optionalFloat struct {
	set   bool
	value float64
}

func (v *optionalFloat) String() string {
	if !v.set {
		return ""
	}
	return strconv.FormatFloat(v.value, 'f', -1, 64)
}

func (v *optionalFloat) Set(raw string) error {
	n, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
		return fmt.Errorf("需要有限数字")
	}
	v.set, v.value = true, n
	return nil
}

type optionalBytes struct {
	set   bool
	value int64
}

func (v *optionalBytes) String() string {
	if !v.set {
		return ""
	}
	return strconv.FormatInt(v.value, 10)
}

func (v *optionalBytes) Set(raw string) error {
	n, err := parseBytes(raw)
	if err != nil {
		return err
	}
	v.set, v.value = true, n
	return nil
}

type optionalDuration struct {
	set   bool
	value time.Duration
}

func (v *optionalDuration) String() string {
	if !v.set {
		return ""
	}
	return v.value.String()
}

func (v *optionalDuration) Set(raw string) error {
	d, err := time.ParseDuration(strings.TrimSpace(raw))
	if err != nil {
		return fmt.Errorf("需要时长，例如 90m 或 1h30m")
	}
	v.set, v.value = true, d
	return nil
}

type optionalDate struct {
	set   bool
	value time.Time
	loc   *time.Location
}

func (v *optionalDate) String() string {
	if !v.set {
		return ""
	}
	return v.value.Format("2006-01-02")
}

func (v *optionalDate) Set(raw string) error {
	loc := v.loc
	if loc == nil {
		loc = time.Local
	}
	parsed, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(raw), loc)
	if err != nil {
		return fmt.Errorf("需要 YYYY-MM-DD")
	}
	v.set, v.value = true, parsed
	return nil
}

type int64List []int64

func (v *int64List) String() string {
	parts := make([]string, len(*v))
	for i, value := range *v {
		parts[i] = strconv.FormatInt(value, 10)
	}
	return strings.Join(parts, ",")
}

func (v *int64List) Set(raw string) error {
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		value, err := strconv.ParseInt(part, 10, 64)
		if err != nil || value <= 0 {
			return fmt.Errorf("需要正整数，收到 %q", part)
		}
		*v = append(*v, value)
	}
	if len(*v) == 0 {
		return fmt.Errorf("值不能为空")
	}
	return nil
}

type yearList []int

func (v *yearList) String() string {
	parts := make([]string, len(*v))
	for i, year := range *v {
		parts[i] = strconv.Itoa(year)
	}
	return strings.Join(parts, ",")
}

func (v *yearList) Set(raw string) error {
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		year, err := strconv.Atoi(part)
		if err != nil || year < 1900 || year > 2200 {
			return fmt.Errorf("年份需要在 1900–2200 之间")
		}
		*v = append(*v, year)
	}
	if len(*v) == 0 {
		return fmt.Errorf("年份不能为空")
	}
	return nil
}

type filters struct {
	Search string

	Actors  stringList
	Tags    stringList
	Volumes stringList
	Exts    csvList

	Status     string
	LocalOnly  bool
	RemoteOnly bool

	MinSize optionalBytes
	MaxSize optionalBytes

	MinDuration optionalDuration
	MaxDuration optionalDuration

	MinWidth  optionalInt
	MaxWidth  optionalInt
	MinHeight optionalInt
	MaxHeight optionalInt
	MinFPS    optionalFloat
	MaxFPS    optionalFloat

	MinBitrate optionalInt64
	MaxBitrate optionalInt64

	VideoCodecs stringList
	AudioCodecs stringList

	AddedAfter  optionalDate
	AddedBefore optionalDate

	OpenedAfter  optionalDate
	OpenedBefore optionalDate
	NeverOpened  bool

	MinLikes       optionalInt64
	MaxLikes       optionalInt64
	MosaicRestored bool
	Unprobed       bool
	Subtitle       string

	MinRating optionalFloat
	MaxRating optionalFloat
	Rated     bool
	Unrated   bool

	WatchLater bool
	Playlist   string

	Preview string

	Studios       stringList
	Series        stringList
	Providers     stringList
	ReleaseAfter  optionalDate
	ReleaseBefore optionalDate
	Years         yearList

	Uncensored bool
	Censored   bool

	ScrapeStatuses stringList
	CoverStatuses  stringList
	TitleZh        string
	Scraped        bool
	Unscraped      bool
	HasCover       bool
	NoCover        bool

	WithMetadata bool
	Sort         string
	Order        string
	Limit        int
	Offset       int
}

func newFilters() *filters {
	f := &filters{
		Status:   "any",
		TitleZh:  "any",
		Preview:  "any",
		Subtitle: "any",
		Sort:     "created",
		Order:    "desc",
		Limit:    50,
	}
	f.AddedAfter.loc = time.Local
	f.AddedBefore.loc = time.Local
	f.OpenedAfter.loc = time.Local
	f.OpenedBefore.loc = time.Local
	// Provider release dates are stored as UTC midnight, so year/date filters
	// must not shift with the user's timezone.
	f.ReleaseAfter.loc = time.UTC
	f.ReleaseBefore.loc = time.UTC
	return f
}

func (f *filters) validate() error {
	if f.Limit < 0 || f.Offset < 0 {
		return usageError("--limit 与 --offset 不能为负数")
	}
	if f.LocalOnly && f.RemoteOnly {
		return usageError("--local 与 --remote 不能同时使用")
	}
	if f.Uncensored && f.Censored {
		return usageError("--uncensored 与 --censored 不能同时使用")
	}
	if f.Scraped && f.Unscraped {
		return usageError("--scraped 与 --unscraped 不能同时使用")
	}
	if f.HasCover && f.NoCover {
		return usageError("--has-cover 与 --no-cover 不能同时使用")
	}
	if f.NeverOpened && (f.OpenedAfter.set || f.OpenedBefore.set) {
		return usageError("--never-opened 不能与 --opened-after/--opened-before 同时使用")
	}
	if f.WatchLater && strings.TrimSpace(f.Playlist) != "" {
		return usageError("--watch-later 不能与 --playlist 同时使用")
	}
	if f.Rated && f.Unrated {
		return usageError("--rated 与 --unrated 不能同时使用")
	}
	if f.MinRating.set && f.MinRating.value < 0 {
		return usageError("--min-rating 不能为负数")
	}
	if f.MaxRating.set && f.MaxRating.value < 0 {
		return usageError("--max-rating 不能为负数")
	}
	if f.MinRating.set && f.MaxRating.set && f.MinRating.value > f.MaxRating.value {
		return usageError("--min-rating 不能大于 --max-rating")
	}
	switch f.Status {
	case "any", "available", "missing", "offline":
	default:
		return usageError("--status 只能是 any、available、missing 或 offline")
	}
	switch f.TitleZh {
	case "any", "present", "none", "failed":
	default:
		return usageError("--title-zh 只能是 any、present、none 或 failed")
	}
	switch f.Preview {
	case "any", "ready", "failed", "none":
	default:
		return usageError("--preview 只能是 any、ready、failed 或 none")
	}
	switch f.Subtitle {
	case "any", "zh", "none":
	default:
		return usageError("--subtitle 只能是 any、zh 或 none")
	}
	switch f.Sort {
	case "created", "opened", "title", "code", "name", "duration", "size", "width", "height", "resolution", "bitrate", "fps", "likes", "release", "studio", "watch-later", "rating":
	default:
		return usageError("不支持的排序字段 %q", f.Sort)
	}
	switch f.Order {
	case "asc", "desc":
	default:
		return usageError("--order 只能是 asc 或 desc")
	}
	if f.MinSize.set && f.MaxSize.set && f.MinSize.value > f.MaxSize.value {
		return usageError("--min-size 不能大于 --max-size")
	}
	if f.MinDuration.set && f.MaxDuration.set && f.MinDuration.value > f.MaxDuration.value {
		return usageError("--min-duration 不能大于 --max-duration")
	}
	if f.MinWidth.set && f.MaxWidth.set && f.MinWidth.value > f.MaxWidth.value {
		return usageError("--min-width 不能大于 --max-width")
	}
	if f.MinHeight.set && f.MaxHeight.set && f.MinHeight.value > f.MaxHeight.value {
		return usageError("--min-height 不能大于 --max-height")
	}
	if f.MinFPS.set && f.MaxFPS.set && f.MinFPS.value > f.MaxFPS.value {
		return usageError("--min-fps 不能大于 --max-fps")
	}
	if f.MinBitrate.set && f.MaxBitrate.set && f.MinBitrate.value > f.MaxBitrate.value {
		return usageError("--min-bitrate 不能大于 --max-bitrate")
	}
	if f.MinLikes.set && f.MaxLikes.set && f.MinLikes.value > f.MaxLikes.value {
		return usageError("--min-likes 不能大于 --max-likes")
	}
	if f.AddedAfter.set && f.AddedBefore.set && f.AddedAfter.value.After(f.AddedBefore.value) {
		return usageError("--added-after 不能晚于 --added-before")
	}
	if f.OpenedAfter.set && f.OpenedBefore.set && f.OpenedAfter.value.After(f.OpenedBefore.value) {
		return usageError("--opened-after 不能晚于 --opened-before")
	}
	if f.ReleaseAfter.set && f.ReleaseBefore.set && f.ReleaseAfter.value.After(f.ReleaseBefore.value) {
		return usageError("--release-after 不能晚于 --release-before")
	}
	if err := validateEnumList(f.ScrapeStatuses, scrapeStatusSet, "--scrape-status"); err != nil {
		return err
	}
	if err := validateEnumList(f.CoverStatuses, coverStatusSet, "--cover-status"); err != nil {
		return err
	}
	return nil
}

func validateEnumList(values []string, allowed map[string]bool, flagName string) error {
	for _, value := range values {
		if !allowed[strings.ToLower(strings.TrimSpace(value))] {
			return usageError("%s 不支持取值 %q", flagName, value)
		}
	}
	return nil
}

var scrapeStatusSet = map[string]bool{
	jav.StatusQueued:    true,
	jav.StatusRunning:   true,
	jav.StatusSucceeded: true,
	jav.StatusNoCode:    true,
	jav.StatusNotFound:  true,
	jav.StatusRetryable: true,
	jav.StatusBlocked:   true,
	jav.StatusDisabled:  true,
	jav.StatusFailed:    true,
}

var coverStatusSet = map[string]bool{
	jav.CoverNone:      true,
	jav.CoverPending:   true,
	jav.CoverSucceeded: true,
	jav.CoverFailed:    true,
}

func (f *filters) requiresMetadata() bool {
	return f.WithMetadata || f.hasMetadataFilter() || f.Sort == "release" || f.Sort == "studio"
}

func (f *filters) hasMetadataFilter() bool {
	return f.hasMetadataValueFilter() || f.Scraped || f.Unscraped
}

func (f *filters) hasMetadataValueFilter() bool {
	return len(f.Studios) > 0 ||
		len(f.Series) > 0 ||
		len(f.Providers) > 0 ||
		f.ReleaseAfter.set ||
		f.ReleaseBefore.set ||
		len(f.Years) > 0 ||
		f.Uncensored ||
		f.Censored ||
		len(f.ScrapeStatuses) > 0 ||
		len(f.CoverStatuses) > 0 ||
		f.TitleZh != "any" ||
		f.HasCover ||
		f.NoCover
}

func parseBytes(raw string) (int64, error) {
	value := strings.ToLower(strings.TrimSpace(raw))
	if value == "" {
		return 0, fmt.Errorf("大小不能为空")
	}
	units := []struct {
		suffix string
		scale  float64
	}{
		{"kib", 1024},
		{"mib", 1024 * 1024},
		{"gib", 1024 * 1024 * 1024},
		{"kb", 1024},
		{"mb", 1024 * 1024},
		{"gb", 1024 * 1024 * 1024},
		{"b", 1},
	}
	scale := float64(1)
	for _, unit := range units {
		if strings.HasSuffix(value, unit.suffix) {
			scale = unit.scale
			value = strings.TrimSpace(strings.TrimSuffix(value, unit.suffix))
			break
		}
	}
	number, err := strconv.ParseFloat(value, 64)
	if err != nil || number < 0 {
		return 0, fmt.Errorf("大小需要是非负数字，例如 500MB、2GB 或 1073741824")
	}
	return int64(number * scale), nil
}
