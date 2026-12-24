// Package playlist owns user-created playlists (片单). Watch Later (稍后再看)
// is represented as the built-in pinned playlist with ID 0; its membership is
// still stored on videos.watch_later_at so the existing queue behaviour and
// timestamps remain unchanged.
package playlist

import "errors"

const (
	// WatchLaterID is the reserved in-memory ID of the pinned 稍后再看 playlist.
	// Custom playlists use SQLite AUTOINCREMENT ids starting at 1.
	WatchLaterID int64 = 0
	// WatchLaterName is the fixed name shown for the built-in playlist.
	WatchLaterName = "稍后再看"
	// MaxNameLength bounds playlist names after trimming whitespace.
	MaxNameLength = 30
)

var (
	ErrNotFound      = errors.New("playlist not found")
	ErrBuiltIn       = errors.New("the built-in playlist cannot be changed")
	ErrNameEmpty     = errors.New("playlist name is empty")
	ErrNameTooLong   = errors.New("playlist name is too long")
	ErrNameDuplicate = errors.New("playlist name already exists")
)

// Playlist is one rail entry. Count only includes active library videos: a
// trashed favorite keeps its membership for a later restore, but never shows
// up in a playlist while it is in the recycle bin.
type Playlist struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	BuiltIn   bool   `json:"builtIn"`
	Count     int    `json:"count"`
	CreatedAt int64  `json:"createdAt"`
	UpdatedAt int64  `json:"updatedAt"`
}

// UserMessage maps playlist errors to strings the UI can show directly.
func UserMessage(err error) string {
	switch {
	case errors.Is(err, ErrNotFound):
		return "找不到片单"
	case errors.Is(err, ErrBuiltIn):
		return "稍后再看是置顶片单，不能重命名、删除或手动加入"
	case errors.Is(err, ErrNameEmpty):
		return "请输入片单名称"
	case errors.Is(err, ErrNameTooLong):
		return "片单名称最多 30 个字"
	case errors.Is(err, ErrNameDuplicate):
		return "已经有同名片单了，换一个名字"
	default:
		return err.Error()
	}
}
