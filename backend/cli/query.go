package cli

import (
	"path/filepath"
	"sort"
	"strings"
	"time"

	"muse-app/backend/api"
	"muse-app/backend/jav"
	"muse-app/backend/video"
)

func loadVideos(lib *api.Library, search string) ([]video.Video, error) {
	if strings.TrimSpace(search) != "" {
		return lib.SearchVideos(search)
	}
	return lib.ListVideos()
}

func loadMetadata(lib *api.Library, need bool) (map[int64]jav.Detail, error) {
	if !need {
		return nil, nil
	}
	metadata, err := lib.VideoMetadata()
	if err != nil {
		return nil, databaseError("读取刮削元数据失败：%v", err)
	}
	return metadata, nil
}

func filterVideos(videos []video.Video, metadata map[int64]jav.Detail, f *filters) []video.Video {
	out := make([]video.Video, 0, len(videos))
	for _, v := range videos {
		if !matchesLocal(v, f) {
			continue
		}
		if !matchesReadModel(v, f) {
			continue
		}
		if f.hasMetadataFilter() {
			d, ok := metadata[v.ID]
			if !matchesMetadata(d, ok, f) {
				continue
			}
		}
		out = append(out, v)
	}
	return out
}

func matchesReadModel(v video.Video, f *filters) bool {
	if len(f.Actors) > 0 && !anyMatch(v.Actors, f.Actors) {
		return false
	}
	if len(f.Tags) > 0 && !anyMatch(v.Tags, f.Tags) {
		return false
	}
	return true
}

func matchesLocal(v video.Video, f *filters) bool {
	if len(f.Exts) > 0 {
		ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(v.FileName)), ".")
		if !anyMatch([]string{ext}, f.Exts) {
			return false
		}
	}
	if f.MinSize.set && v.FileSize < f.MinSize.value {
		return false
	}
	if f.MaxSize.set && v.FileSize > f.MaxSize.value {
		return false
	}
	durationMs := f.MinDuration.value.Milliseconds()
	if f.MinDuration.set && v.DurationMs < durationMs {
		return false
	}
	if f.MaxDuration.set && v.DurationMs > f.MaxDuration.value.Milliseconds() {
		return false
	}
	if f.MinWidth.set && v.Width < f.MinWidth.value {
		return false
	}
	if f.MaxWidth.set && v.Width > f.MaxWidth.value {
		return false
	}
	if f.MinHeight.set && v.Height < f.MinHeight.value {
		return false
	}
	if f.MaxHeight.set && v.Height > f.MaxHeight.value {
		return false
	}
	if f.MinFPS.set && v.FrameRate < f.MinFPS.value {
		return false
	}
	if f.MaxFPS.set && v.FrameRate > f.MaxFPS.value {
		return false
	}
	if f.MinBitrate.set && v.Bitrate < f.MinBitrate.value*1000 {
		return false
	}
	if f.MaxBitrate.set && v.Bitrate > f.MaxBitrate.value*1000 {
		return false
	}
	if len(f.VideoCodecs) > 0 && !codecMatch(v.VideoCodec, f.VideoCodecs) {
		return false
	}
	if len(f.AudioCodecs) > 0 && !codecMatch(v.AudioCodec, f.AudioCodecs) {
		return false
	}
	if len(f.Volumes) > 0 && !volumeMatch(v.VolumeRoot, f.Volumes) {
		return false
	}
	if f.LocalOnly && v.SourceID > 0 {
		return false
	}
	if f.RemoteOnly && v.SourceID == 0 {
		return false
	}
	switch f.Status {
	case "available":
		if v.Status != video.StatusAvailable || v.VolumeOffline {
			return false
		}
	case "missing":
		if v.Status != video.StatusMissing {
			return false
		}
	case "offline":
		if !v.VolumeOffline {
			return false
		}
	}
	if f.AddedAfter.set && v.CreatedAt < f.AddedAfter.value.UnixMilli() {
		return false
	}
	if f.AddedBefore.set && v.CreatedAt >= f.AddedBefore.value.AddDate(0, 0, 1).UnixMilli() {
		return false
	}
	if f.OpenedAfter.set || f.OpenedBefore.set {
		if v.LastOpenedAt == 0 {
			return false
		}
		if f.OpenedAfter.set && v.LastOpenedAt < f.OpenedAfter.value.UnixMilli() {
			return false
		}
		if f.OpenedBefore.set && v.LastOpenedAt >= f.OpenedBefore.value.AddDate(0, 0, 1).UnixMilli() {
			return false
		}
	}
	if f.NeverOpened && v.LastOpenedAt != 0 {
		return false
	}
	if f.MinLikes.set && v.LikeCount < f.MinLikes.value {
		return false
	}
	if f.MaxLikes.set && v.LikeCount > f.MaxLikes.value {
		return false
	}
	if f.Rated && v.JavDBRating <= 0 {
		return false
	}
	if f.Unrated && v.JavDBRating > 0 {
		return false
	}
	// A rating range only matches rated videos: an unrated favorite is not
	// "rated zero", so --max-rating must not silently sweep it in.
	if (f.MinRating.set || f.MaxRating.set) && v.JavDBRating <= 0 {
		return false
	}
	if f.MinRating.set && v.JavDBRating < f.MinRating.value {
		return false
	}
	if f.MaxRating.set && v.JavDBRating > f.MaxRating.value {
		return false
	}
	if f.MosaicRestored && !v.MosaicRestored {
		return false
	}
	if f.Unprobed && v.VideoCodec != "" {
		return false
	}
	if f.WatchLater && v.WatchLaterAt <= 0 {
		return false
	}
	if f.Subtitle == "zh" && !v.HasZh {
		return false
	}
	if f.Subtitle == "none" && v.HasZh {
		return false
	}
	return true
}

func matchesMetadata(d jav.Detail, ok bool, f *filters) bool {
	if !ok {
		switch {
		case f.Scraped:
			return false
		case f.hasMetadataValueFilter():
			// A never-scraped favorite has no cover, but it cannot satisfy
			// studio/series/status filters. --no-cover is the one value filter
			// that makes sense without a scrape row.
			return f.NoCover && !f.hasMetadataValueFilterOtherThanCover()
		case f.Unscraped:
			return true
		default:
			return false
		}
	}
	if f.Scraped && d.ScrapeStatus != jav.StatusSucceeded {
		return false
	}
	if f.Unscraped && d.ScrapeStatus == jav.StatusSucceeded {
		return false
	}
	if len(f.Studios) > 0 && !singleMatch(d.Studio, f.Studios) {
		return false
	}
	if len(f.Series) > 0 && !singleMatch(d.Series, f.Series) {
		return false
	}
	if len(f.Providers) > 0 && !singleMatch(d.Provider, f.Providers) {
		return false
	}
	if f.ReleaseAfter.set || f.ReleaseBefore.set || len(f.Years) > 0 {
		if d.ReleaseUnix == nil {
			return false
		}
		release := *d.ReleaseUnix
		if f.ReleaseAfter.set && release < f.ReleaseAfter.value.Unix() {
			return false
		}
		if f.ReleaseBefore.set && release >= f.ReleaseBefore.value.AddDate(0, 0, 1).Unix() {
			return false
		}
		if len(f.Years) > 0 {
			year := time.Unix(release, 0).UTC().Year()
			found := false
			for _, candidate := range f.Years {
				if candidate == year {
					found = true
					break
				}
			}
			if !found {
				return false
			}
		}
	}
	if f.Uncensored && (d.IsUncensored == nil || !*d.IsUncensored) {
		return false
	}
	if f.Censored && (d.IsUncensored == nil || *d.IsUncensored) {
		return false
	}
	if len(f.ScrapeStatuses) > 0 && !singleMatch(d.ScrapeStatus, f.ScrapeStatuses) {
		return false
	}
	if len(f.CoverStatuses) > 0 && !singleMatch(d.CoverStatus, f.CoverStatuses) {
		return false
	}
	switch f.TitleZh {
	case "present":
		if d.TitleZhStatus != jav.TitleZhSucceeded {
			return false
		}
	case "none":
		if d.TitleZhStatus != jav.TitleZhNone {
			return false
		}
	case "failed":
		if d.TitleZhStatus != jav.TitleZhFailed {
			return false
		}
	}
	if f.HasCover && d.CoverStatus != jav.CoverSucceeded {
		return false
	}
	if f.NoCover && d.CoverStatus == jav.CoverSucceeded {
		return false
	}
	return true
}

func (f *filters) hasMetadataValueFilterOtherThanCover() bool {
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
		f.HasCover
}

func anyMatch(values, wants []string) bool {
	for _, value := range values {
		if singleMatch(value, wants) {
			return true
		}
	}
	return false
}

func singleMatch(value string, wants []string) bool {
	for _, want := range wants {
		if strings.EqualFold(strings.TrimSpace(value), strings.TrimSpace(want)) {
			return true
		}
	}
	return false
}

func codecMatch(value string, wants []string) bool {
	for _, want := range wants {
		want = strings.TrimSpace(want)
		if strings.EqualFold(want, "none") {
			if strings.TrimSpace(value) == "" {
				return true
			}
			continue
		}
		if strings.EqualFold(strings.TrimSpace(value), want) {
			return true
		}
	}
	return false
}

func volumeMatch(root string, wants []string) bool {
	normalized := normalizeVolume(root)
	for _, want := range wants {
		if normalized == normalizeVolume(want) {
			return true
		}
	}
	return false
}

func normalizeVolume(root string) string {
	root = strings.TrimSpace(strings.ToLower(root))
	if root == "/" {
		return root
	}
	return strings.TrimRight(root, `/\`)
}

func sortVideos(videos []video.Video, metadata map[int64]jav.Detail, field, order string) {
	ascending := order == "asc"
	sort.SliceStable(videos, func(i, j int) bool {
		cmp := compareVideos(videos[i], videos[j], metadata, field)
		if cmp == 0 {
			if videos[i].ID == videos[j].ID {
				return false
			}
			if ascending {
				return videos[i].ID < videos[j].ID
			}
			return videos[i].ID > videos[j].ID
		}
		if ascending {
			return cmp < 0
		}
		return cmp > 0
	})
}

func compareVideos(a, b video.Video, metadata map[int64]jav.Detail, field string) int {
	switch field {
	case "opened":
		return compareInt64(a.LastOpenedAt, b.LastOpenedAt)
	case "title":
		return compareText(displayTitle(a), displayTitle(b))
	case "code":
		return compareText(displayCode(a), displayCode(b))
	case "name":
		return compareText(a.FileName, b.FileName)
	case "duration":
		return compareInt64(a.DurationMs, b.DurationMs)
	case "size":
		return compareInt64(a.FileSize, b.FileSize)
	case "width":
		return compareInt64(int64(a.Width), int64(b.Width))
	case "height":
		return compareInt64(int64(a.Height), int64(b.Height))
	case "resolution":
		return compareInt64(int64(a.Width)*int64(a.Height), int64(b.Width)*int64(b.Height))
	case "bitrate":
		return compareInt64(a.Bitrate, b.Bitrate)
	case "fps":
		return compareFloat(a.FrameRate, b.FrameRate)
	case "likes":
		return compareInt64(a.LikeCount, b.LikeCount)
	case "rating":
		return compareFloat(a.JavDBRating, b.JavDBRating)
	case "studio":
		return compareText(detailValue(metadata, a.ID).Studio, detailValue(metadata, b.ID).Studio)
	case "release":
		return compareInt64(releaseValue(metadata, a.ID), releaseValue(metadata, b.ID))
	case "watch-later":
		return compareInt64(a.WatchLaterAt, b.WatchLaterAt)
	default:
		return compareInt64(a.CreatedAt, b.CreatedAt)
	}
}

func detailValue(metadata map[int64]jav.Detail, id int64) jav.Detail {
	if metadata == nil {
		return jav.Detail{}
	}
	return metadata[id]
}

func releaseValue(metadata map[int64]jav.Detail, id int64) int64 {
	d := detailValue(metadata, id)
	if d.ReleaseUnix == nil {
		return 0
	}
	return *d.ReleaseUnix
}

func compareText(a, b string) int {
	return strings.Compare(strings.ToLower(strings.TrimSpace(a)), strings.ToLower(strings.TrimSpace(b)))
}

func compareInt64(a, b int64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	default:
		return 0
	}
}

func compareFloat(a, b float64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	default:
		return 0
	}
}

func paginate[T any](items []T, limit, offset int) []T {
	if offset > len(items) {
		offset = len(items)
	}
	end := len(items)
	if limit > 0 && offset+limit < end {
		end = offset + limit
	}
	return items[offset:end]
}

func displayTitle(v video.Video) string {
	switch {
	case strings.TrimSpace(v.JavTitleZh) != "":
		return v.JavTitleZh
	case strings.TrimSpace(v.JavTitle) != "":
		return v.JavTitle
	case strings.TrimSpace(v.Title) != "":
		return v.Title
	default:
		return v.FileName
	}
}

func displayCode(v video.Video) string {
	if strings.TrimSpace(v.JavCode) != "" {
		return v.JavCode
	}
	return v.CollectionCode
}

func statusLabel(v video.Video) string {
	if v.VolumeOffline {
		return "offline"
	}
	if v.Status == video.StatusMissing {
		return "missing"
	}
	return "available"
}
