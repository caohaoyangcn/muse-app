package cli

import (
	"flag"
	"fmt"
	"io"
	"strings"

	"muse-app/backend/api"
	"muse-app/backend/video"
)

// previewRow is the durable hover / long-press preview cache entry exposed by
// `show` and `list --preview`. The in-memory queue and batch progress are not
// readable from another process, so only the persisted cache table is reported.
type previewRow struct {
	VideoID     int64  `json:"videoId"`
	Status      string `json:"status"`
	MediaPath   string `json:"mediaPath,omitempty"`
	Bytes       int64  `json:"bytes,omitempty"`
	SourceSize  int64  `json:"sourceSize,omitempty"`
	SourceMtime int64  `json:"sourceMtime,omitempty"`
	Error       string `json:"error,omitempty"`
	UpdatedAt   int64  `json:"updatedAt,omitempty"`
}

func previewRowFrom(row *video.VideoPreview) *previewRow {
	if row == nil {
		return nil
	}
	return &previewRow{
		VideoID:     row.VideoID,
		Status:      row.Status,
		MediaPath:   row.MediaPath,
		Bytes:       row.Bytes,
		SourceSize:  row.SourceSize,
		SourceMtime: row.SourceMtime,
		Error:       row.Error,
		UpdatedAt:   row.UpdatedAt,
	}
}

func previewForVideo(lib *api.Library, videoID int64) (*previewRow, error) {
	row, err := lib.VideoPreviewCache(videoID)
	if err != nil {
		return nil, databaseError("读取预览缓存失败：%v", err)
	}
	return previewRowFrom(row), nil
}

func filterByPreview(videos []video.Video, rows []video.VideoPreview, want string) []video.Video {
	byID := make(map[int64]video.VideoPreview, len(rows))
	for _, row := range rows {
		byID[row.VideoID] = row
	}
	out := make([]video.Video, 0, len(videos))
	for _, v := range videos {
		row, ok := byID[v.ID]
		if want == "none" {
			if !ok {
				out = append(out, v)
			}
			continue
		}
		if ok && row.Status == want {
			out = append(out, v)
		}
	}
	return out
}

type previewsResponse struct {
	ActiveVideos int  `json:"activeVideos"`
	Remote       int  `json:"remote"`
	Ready        int  `json:"ready"`
	Failed       int  `json:"failed"`
	None         int  `json:"none"`
	BatchAuto    bool `json:"batchAuto"`
}

func runPreviews(global globalOptions, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("previews", flag.ContinueOnError)
	help, err := parseFlags(fs, args, stdout, "muse-cli previews")
	if err != nil || help {
		return err
	}
	if fs.NArg() != 0 {
		return usageError("previews 不接受位置参数；用 `list --preview <状态>` 筛选影片")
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
	rows, err := handle.lib.ListVideoPreviews()
	if err != nil {
		return databaseError("读取预览缓存失败：%v", err)
	}
	auto, err := handle.settings.PreviewBatchAuto()
	if err != nil {
		return databaseError("读取预览批量开关失败：%v", err)
	}

	byID := make(map[int64]video.VideoPreview, len(rows))
	for _, row := range rows {
		byID[row.VideoID] = row
	}
	summary := previewsResponse{ActiveVideos: len(videos), BatchAuto: auto}
	for _, v := range videos {
		if v.SourceID > 0 {
			summary.Remote++
		}
		row, ok := byID[v.ID]
		switch {
		case !ok:
			summary.None++
		case row.Status == video.PreviewStatusReady:
			summary.Ready++
		case row.Status == video.PreviewStatusFailed:
			summary.Failed++
		default:
			summary.None++
		}
	}
	if global.JSON {
		return writeJSON(stdout, summary)
	}
	printPreviews(stdout, summary)
	return nil
}

func printPreviews(w io.Writer, summary previewsResponse) {
	printKV(w, "Active videos", fmt.Sprintf("%d", summary.ActiveVideos))
	printKV(w, "Remote", fmt.Sprintf("%d", summary.Remote))
	printKV(w, "Ready", fmt.Sprintf("%d", summary.Ready))
	printKV(w, "Failed", fmt.Sprintf("%d", summary.Failed))
	printKV(w, "None", fmt.Sprintf("%d", summary.None))
	printKV(w, "Batch auto", yesNo(summary.BatchAuto))
}

func formatPreview(row *previewRow) string {
	if row == nil {
		return "-"
	}
	label := row.Status
	if row.Bytes > 0 {
		label += fmt.Sprintf(" (%s)", formatBytes(row.Bytes))
	}
	if strings.TrimSpace(row.Error) != "" {
		label += fmt.Sprintf(": %s", row.Error)
	}
	return label
}
