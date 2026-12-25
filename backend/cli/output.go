package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"time"

	"muse-app/backend/jav"
	"muse-app/backend/javdb"
	"muse-app/backend/video"
)

type videoRow struct {
	video.Video
	Metadata *jav.Detail `json:"metadata,omitempty"`
}

func writeJSON(w io.Writer, value any) error {
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(false)
	return encoder.Encode(value)
}

func printListTable(w io.Writer, rows []videoRow, withMetadata bool) {
	if len(rows) == 0 {
		writeln(w, "没有匹配的影片")
		return
	}
	tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
	if withMetadata {
		writeln(tw, "ID\tCODE\tTITLE\tACTORS\tDURATION\tSIZE\tRES\tCODEC\tSTATUS\tRATING\tSTUDIO\tYEAR")
	} else {
		writeln(tw, "ID\tCODE\tTITLE\tACTORS\tDURATION\tSIZE\tRES\tCODEC\tSTATUS\tRATING")
	}
	for _, row := range rows {
		v := row.Video
		line := fmt.Sprintf("%d\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s",
			v.ID,
			emptyDash(displayCode(v)),
			truncate(displayTitle(v), 48),
			truncate(strings.Join(v.Actors, ", "), 28),
			formatDurationMs(v.DurationMs),
			formatBytes(v.FileSize),
			formatResolution(v.Width, v.Height),
			emptyDash(v.VideoCodec),
			statusLabel(v),
			formatRating(v.JavDBRating, 0),
		)
		if withMetadata {
			studio, year := "-", "-"
			if row.Metadata != nil {
				studio = emptyDash(row.Metadata.Studio)
				year = releaseYear(*row.Metadata)
			}
			line += "\t" + studio + "\t" + year
		}
		writeln(tw, line)
	}
	_ = tw.Flush()
}

func printShow(w io.Writer, v video.Video, metadata *jav.Detail, playlists []playlistRef, snapshot *javdb.Snapshot, preview *previewRow) {
	printKV(w, "ID", fmt.Sprintf("%d", v.ID))
	printKV(w, "Code", emptyDash(displayCode(v)))
	printKV(w, "Title", emptyDash(displayTitle(v)))
	printKV(w, "File name", v.FileName)
	printKV(w, "Path", v.Path)
	if v.RemotePath != "" {
		printKV(w, "Remote path", v.RemotePath)
	}
	printKV(w, "Size", formatBytes(v.FileSize))
	printKV(w, "Duration", formatDurationMs(v.DurationMs))
	printKV(w, "Resolution", formatResolution(v.Width, v.Height))
	printKV(w, "Frame rate", formatFPS(v.FrameRate))
	printKV(w, "Bitrate", formatBitrate(v.Bitrate))
	printKV(w, "Video codec", emptyDash(v.VideoCodec))
	printKV(w, "Audio codec", emptyDash(v.AudioCodec))
	printKV(w, "Status", statusLabel(v))
	printKV(w, "Volume", emptyDash(v.VolumeRoot))
	if v.SourceID > 0 {
		printKV(w, "Source", emptyDash(v.SourceName))
	}
	printKV(w, "Added", formatTimeMillis(v.CreatedAt))
	printKV(w, "Last opened", formatTimeMillis(v.LastOpenedAt))
	printKV(w, "Likes", fmt.Sprintf("%d", v.LikeCount))
	printKV(w, "JavDB rating", formatRating(v.JavDBRating, v.JavDBRatingCount))
	if snapshot != nil {
		printKV(w, "JavDB sync", emptyDash(snapshot.SyncStatus))
		printKV(w, "JavDB comments", emptyDash(snapshot.CommentsStatus))
		printKV(w, "JavDB comments synced", formatTimeMillis(snapshot.CommentsSyncedAt))
		if snapshot.ErrorMessage != "" {
			printKV(w, "JavDB error", snapshot.ErrorMessage)
		}
		for i, comment := range snapshot.Comments {
			writef(w, "  [%d] %s", i+1, emptyDash(comment.Author))
			if comment.PostedAt != "" {
				writef(w, " · %s", comment.PostedAt)
			}
			if comment.UsefulCount > 0 {
				writef(w, " · %d 有用", comment.UsefulCount)
			}
			writeln(w)
			writef(w, "      %s\n", truncate(strings.Join(strings.Fields(comment.Content), " "), 120))
		}
	}
	printKV(w, "Mosaic restored", yesNo(v.MosaicRestored))
	printKV(w, "Watch later", formatTimeMillis(v.WatchLaterAt))
	printKV(w, "Playlists", formatPlaylistRefs(playlists))
	printKV(w, "Preview", formatPreview(preview))
	printKV(w, "Actors", emptyDash(strings.Join(v.Actors, ", ")))
	printKV(w, "Tags", emptyDash(strings.Join(v.Tags, ", ")))
	if v.Notes != "" {
		printKV(w, "Notes", v.Notes)
	}
	if metadata == nil {
		return
	}
	writeln(w)
	printKV(w, "Scraped code", emptyDash(metadata.Code))
	printKV(w, "Original title", emptyDash(metadata.Title))
	printKV(w, "Chinese title", emptyDash(metadata.TitleZh))
	printKV(w, "Title ZH status", emptyDash(metadata.TitleZhStatus))
	printKV(w, "Studio", emptyDash(metadata.Studio))
	printKV(w, "Series", emptyDash(metadata.Series))
	printKV(w, "Release", formatReleaseUnix(metadata.ReleaseUnix))
	printKV(w, "Metadata duration", formatMinutes(metadata.DurationMin))
	printKV(w, "Uncensored", formatOptionalBool(metadata.IsUncensored))
	printKV(w, "Provider", emptyDash(metadata.Provider))
	printKV(w, "Scrape status", emptyDash(metadata.ScrapeStatus))
	printKV(w, "Cover status", emptyDash(metadata.CoverStatus))
	printKV(w, "Code source", emptyDash(metadata.CodeSource))
	printKV(w, "Override mode", emptyDash(metadata.OverrideMode))
	if metadata.LastError != "" {
		printKV(w, "Last error", metadata.LastError)
	}
}

func printKV(w io.Writer, key, value string) {
	writef(w, "%-18s %s\n", key+":", value)
}

func printTrashTable(w io.Writer, items []video.Video) {
	if len(items) == 0 {
		writeln(w, "回收站为空")
		return
	}
	tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
	writeln(tw, "ID\tCODE\tTITLE\tDELETED\tREASON\tPATH")
	for _, v := range items {
		writef(tw, "%d\t%s\t%s\t%s\t%s\t%s\n",
			v.ID,
			emptyDash(displayCode(v)),
			truncate(displayTitle(v), 48),
			formatTimeMillis(v.DeletedAt),
			emptyDash(v.DeleteReason),
			v.Path,
		)
	}
	_ = tw.Flush()
}

func printActorsTable(w io.Writer, items []jav.ActorSummary) {
	if len(items) == 0 {
		writeln(w, "没有演员")
		return
	}
	tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
	writeln(tw, "NAME\tCOUNT\tALIASES")
	for _, item := range items {
		writef(tw, "%s\t%d\t%s\n", item.Name, item.Count, emptyDash(strings.Join(item.Aliases, ", ")))
	}
	_ = tw.Flush()
}

func printTagsTable(w io.Writer, items []tagCount) {
	if len(items) == 0 {
		writeln(w, "没有标签")
		return
	}
	tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
	writeln(tw, "TAG\tCOUNT")
	for _, item := range items {
		writef(tw, "%s\t%d\n", item.Name, item.Count)
	}
	_ = tw.Flush()
}

func printFacets(w io.Writer, facets facetResponse) {
	printFacetSection(w, "extensions", facets.Extensions)
	printFacetSection(w, "resolutions", facets.Resolutions)
	printFacetSection(w, "video codecs", facets.VideoCodecs)
	printFacetSection(w, "audio codecs", facets.AudioCodecs)
	printFacetSection(w, "volumes", facets.Volumes)
	printFacetSection(w, "statuses", facets.Statuses)
	printFacetSection(w, "studios", facets.Studios)
	printFacetSection(w, "series", facets.Series)
	printFacetSection(w, "providers", facets.Providers)
	printFacetSection(w, "release years", facets.ReleaseYears)
	printFacetSection(w, "scrape statuses", facets.ScrapeStatuses)
	printFacetSection(w, "cover statuses", facets.CoverStatuses)
}

func printFacetSection(w io.Writer, title string, items []facetCount) {
	writef(w, "%s:\n", title)
	if len(items) == 0 {
		writeln(w, "  (empty)")
		return
	}
	for _, item := range items {
		writef(w, "  %-32s %d\n", item.Name, item.Count)
	}
}

func printFieldsTable(w io.Writer, fields []fieldSpec) {
	tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
	writeln(tw, "NAME\tGROUP\tTYPE\tUNIT\tFILTERS")
	for _, field := range fields {
		writef(tw, "%s\t%s\t%s\t%s\t%s\n",
			field.Name,
			field.Group,
			field.Type,
			emptyDash(field.Unit),
			emptyDash(strings.Join(field.Filters, ", ")),
		)
	}
	_ = tw.Flush()
}

func printStats(w io.Writer, stats statsResponse) {
	printKV(w, "Videos", fmt.Sprintf("%d", stats.Videos))
	printKV(w, "Available", fmt.Sprintf("%d", stats.Available))
	printKV(w, "Missing", fmt.Sprintf("%d", stats.Missing))
	printKV(w, "Offline", fmt.Sprintf("%d", stats.Offline))
	printKV(w, "Remote", fmt.Sprintf("%d", stats.Remote))
	printKV(w, "Trashed", fmt.Sprintf("%d", stats.Trashed))
	printKV(w, "Archived", fmt.Sprintf("%d", stats.Archived))
	printKV(w, "Total size", formatBytes(stats.TotalSizeBytes))
	printKV(w, "Total duration", formatDurationMs(stats.TotalDurationMs))
	printKV(w, "Total likes", fmt.Sprintf("%d", stats.TotalLikes))
	printKV(w, "Scraped", fmt.Sprintf("%d", stats.Scraped))
	printKV(w, "With actors", fmt.Sprintf("%d", stats.WithActors))
	printKV(w, "With tags", fmt.Sprintf("%d", stats.WithTags))
	printKV(w, "Watch later", fmt.Sprintf("%d", stats.WatchLater))
	printKV(w, "Playlists", fmt.Sprintf("%d", stats.Playlists))
}

func printInfo(w io.Writer, info infoResponse) {
	printKV(w, "Data dir", info.DataDir)
	printKV(w, "Database", info.Database)
	printKV(w, "Schema version", fmt.Sprintf("%d", info.SchemaVersion))
	printKV(w, "Videos", fmt.Sprintf("%d", info.Videos))
	printKV(w, "Trashed", fmt.Sprintf("%d", info.Trashed))
	printKV(w, "Archived", fmt.Sprintf("%d", info.Archived))
}

func formatBytes(bytes int64) string {
	if bytes <= 0 {
		return "-"
	}
	units := []string{"B", "KB", "MB", "GB", "TB"}
	value := float64(bytes)
	unit := 0
	for value >= 1024 && unit < len(units)-1 {
		value /= 1024
		unit++
	}
	if unit == 0 {
		return fmt.Sprintf("%d B", bytes)
	}
	return fmt.Sprintf("%.1f %s", value, units[unit])
}

func formatDurationMs(ms int64) string {
	if ms <= 0 {
		return "-"
	}
	duration := time.Duration(ms) * time.Millisecond
	hours := int(duration.Hours())
	minutes := int(duration.Minutes()) % 60
	seconds := int(duration.Seconds()) % 60
	if hours > 0 {
		return fmt.Sprintf("%dh%02dm", hours, minutes)
	}
	if minutes > 0 {
		return fmt.Sprintf("%dm%02ds", minutes, seconds)
	}
	return fmt.Sprintf("%ds", seconds)
}

func formatBitrate(bps int64) string {
	if bps <= 0 {
		return "-"
	}
	if bps >= 1_000_000 {
		return fmt.Sprintf("%.1f Mbps", float64(bps)/1_000_000)
	}
	return fmt.Sprintf("%d kbps", bps/1000)
}

func formatResolution(width, height int) string {
	if width <= 0 || height <= 0 {
		return "-"
	}
	return fmt.Sprintf("%dx%d", width, height)
}

func formatFPS(fps float64) string {
	if fps <= 0 {
		return "-"
	}
	return fmt.Sprintf("%.2f fps", fps)
}

func formatTimeMillis(ms int64) string {
	if ms <= 0 {
		return "-"
	}
	return time.UnixMilli(ms).Local().Format("2006-01-02 15:04")
}

func formatReleaseUnix(unix *int64) string {
	if unix == nil || *unix <= 0 {
		return "-"
	}
	return time.Unix(*unix, 0).UTC().Format("2006-01-02")
}

func formatMinutes(minutes *int) string {
	if minutes == nil || *minutes <= 0 {
		return "-"
	}
	return fmt.Sprintf("%d min", *minutes)
}

func formatOptionalBool(value *bool) string {
	if value == nil {
		return "unknown"
	}
	return yesNo(*value)
}

func formatRating(value float64, count int) string {
	if value <= 0 {
		return "-"
	}
	if count <= 0 {
		return fmt.Sprintf("%.2f", value)
	}
	return fmt.Sprintf("%.2f (%d)", value, count)
}

func releaseYear(metadata jav.Detail) string {
	if metadata.ReleaseUnix == nil || *metadata.ReleaseUnix <= 0 {
		return "-"
	}
	return fmt.Sprintf("%d", time.Unix(*metadata.ReleaseUnix, 0).UTC().Year())
}

func yesNo(value bool) string {
	if value {
		return "yes"
	}
	return "no"
}

func emptyDash(value string) string {
	if strings.TrimSpace(value) == "" {
		return "-"
	}
	return value
}

func truncate(value string, max int) string {
	runes := []rune(value)
	if len(runes) <= max {
		return value
	}
	return string(runes[:max-1]) + "…"
}

func writef(w io.Writer, format string, args ...any) {
	_, _ = fmt.Fprintf(w, format, args...)
}

func writeln(w io.Writer, args ...any) {
	_, _ = fmt.Fprintln(w, args...)
}
