package api

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"muse-app/backend/subtitle"
	"muse-app/backend/video"
)

// WebDAVEntry is one local favorite exposed through the read-only LAN WebDAV
// view. Remote cloud favorites are excluded: only files Muse can open locally
// are served. HasZh says whether the generated Chinese subtitle exists;
// HasAss says whether the styled bilingual ASS (Chinese primary + Japanese
// secondary) is present. Legacy records only have the SRT fallback, so the
// two flags are reported separately. Japanese-only tracks are never exposed.
type WebDAVEntry struct {
	ID                int64  `json:"id"`
	Path              string `json:"path"`
	FileName          string `json:"fileName"`
	FileSize          int64  `json:"fileSize"`
	UpdatedAt         int64  `json:"updatedAt"`
	HasZh             bool   `json:"hasZh"`
	HasAss            bool   `json:"hasAss"`
	SubtitleUpdatedAt int64  `json:"subtitleUpdatedAt"`
}

// WebDAVEntries returns the local favorites the LAN WebDAV server may expose.
// Favorites whose disk is offline or whose file is marked missing are omitted
// so a WebDAV client never sees a playable-looking file that would 404.
func (l *Library) WebDAVEntries() ([]WebDAVEntry, error) {
	if l.videos == nil {
		return nil, errors.New("视频服务未初始化")
	}
	videos, err := l.videos.List()
	if err != nil {
		return nil, err
	}
	langs := map[int64]subtitle.Languages{}
	if l.subtitles != nil {
		if loaded, err := l.subtitles.Availability(); err == nil {
			langs = loaded
		} else if l.log != nil {
			l.log.Warn("load subtitle languages for webdav failed", "err", err)
		}
	}
	out := make([]WebDAVEntry, 0, len(videos))
	for _, v := range videos {
		if v.IsRemote() || v.Status != video.StatusAvailable || v.VolumeOffline {
			continue
		}
		path := strings.TrimSpace(v.Path)
		if path == "" {
			continue
		}
		name := strings.TrimSpace(v.FileName)
		if name == "" {
			name = filepath.Base(path)
		}
		entry := WebDAVEntry{
			ID:        v.ID,
			Path:      path,
			FileName:  name,
			FileSize:  v.FileSize,
			UpdatedAt: v.UpdatedAt,
		}
		if avail, ok := langs[v.ID]; ok {
			entry.HasZh = avail.HasZh
			entry.SubtitleUpdatedAt = avail.UpdatedAt
		}
		if entry.HasZh && l.subtitles != nil {
			entry.HasAss = l.subtitles.HasASS(v.ID)
		}
		out = append(out, entry)
	}
	return out, nil
}

// SubtitleSRT returns the generated Simplified Chinese fallback subtitle bytes
// for the LAN WebDAV view, always prefixed with a UTF-8 BOM.
func (l *Library) SubtitleSRT(videoID int64, lang string) ([]byte, error) {
	if l.subtitles == nil {
		return nil, os.ErrNotExist
	}
	return l.subtitles.SRT(videoID, lang)
}

// SubtitleASS returns the styled bilingual ASS bytes for the LAN WebDAV view.
func (l *Library) SubtitleASS(videoID int64) ([]byte, error) {
	if l.subtitles == nil {
		return nil, os.ErrNotExist
	}
	return l.subtitles.ASS(videoID)
}
