package api

import (
	"errors"
	"sort"

	"muse-app/backend/playlist"
	"muse-app/backend/video"
)

var errPlaylistsUnavailable = errors.New("playlist service is not configured")

// ListPlaylists returns the pinned 稍后再看 playlist first, followed by the
// user's custom playlists in creation order. Counts only include active
// favorites; a trashed favorite keeps its membership for a later restore but is
// not shown in a playlist while it sits in the recycle bin.
func (l *Library) ListPlaylists() ([]playlist.Playlist, error) {
	videos, err := l.videos.List()
	if err != nil {
		return nil, err
	}
	watchCount := 0
	for _, v := range videos {
		if v.WatchLaterAt > 0 {
			watchCount++
		}
	}
	out := []playlist.Playlist{{
		ID:      playlist.WatchLaterID,
		Name:    playlist.WatchLaterName,
		BuiltIn: true,
		Count:   watchCount,
	}}
	if l.playlists == nil {
		return out, nil
	}
	custom, err := l.playlists.List()
	if err != nil {
		return nil, err
	}
	out = append(out, custom...)
	return out, nil
}

// PlaylistVideos returns the videos in one playlist, newest added first. For
// the pinned 稍后再看 playlist this is the existing watch-later queue sorted by
// the timestamp the bookmark was recorded.
func (l *Library) PlaylistVideos(id int64) ([]video.Video, error) {
	if id == playlist.WatchLaterID {
		videos, err := l.videos.List()
		if err != nil {
			return nil, err
		}
		out := make([]video.Video, 0)
		for _, v := range videos {
			if v.WatchLaterAt > 0 {
				out = append(out, v)
			}
		}
		sort.SliceStable(out, func(i, j int) bool {
			if out[i].WatchLaterAt == out[j].WatchLaterAt {
				return out[i].ID > out[j].ID
			}
			return out[i].WatchLaterAt > out[j].WatchLaterAt
		})
		l.attachReadModel(out)
		return out, nil
	}
	if l.playlists == nil {
		return nil, errPlaylistsUnavailable
	}
	ids, err := l.playlists.VideoIDs(id)
	if err != nil {
		return nil, err
	}
	out := make([]video.Video, 0, len(ids))
	for _, videoID := range ids {
		v, err := l.videos.Get(videoID)
		if err != nil {
			if errors.Is(err, video.ErrNotFound) {
				continue
			}
			return nil, err
		}
		out = append(out, *v)
	}
	l.attachReadModel(out)
	return out, nil
}

// PlaylistsForVideo returns every playlist holding a video: the pinned
// 稍后再看 (ID 0) first when applicable, then custom playlist ids. It is what
// pre-checks the multi-select "加入片单…" picker.
func (l *Library) PlaylistsForVideo(videoID int64) ([]int64, error) {
	v, err := l.videos.Get(videoID)
	if err != nil {
		return nil, err
	}
	out := []int64{}
	if v.WatchLaterAt > 0 {
		out = append(out, playlist.WatchLaterID)
	}
	if l.playlists == nil {
		return out, nil
	}
	custom, err := l.playlists.PlaylistIDsForVideo(videoID)
	if err != nil {
		return nil, err
	}
	return append(out, custom...), nil
}

// CreatePlaylist creates a custom playlist after validating its name.
func (l *Library) CreatePlaylist(name string) (*playlist.Playlist, error) {
	if l.playlists == nil {
		return nil, errPlaylistsUnavailable
	}
	return l.playlists.Create(name)
}

// RenamePlaylist changes a custom playlist's name.
func (l *Library) RenamePlaylist(id int64, name string) (*playlist.Playlist, error) {
	if l.playlists == nil {
		return nil, errPlaylistsUnavailable
	}
	return l.playlists.Rename(id, name)
}

// DeletePlaylist removes a custom playlist and its memberships. Library videos
// and source files are never touched.
func (l *Library) DeletePlaylist(id int64) error {
	if l.playlists == nil {
		return errPlaylistsUnavailable
	}
	return l.playlists.Delete(id)
}

// SetPlaylistMembership adds or removes one or more videos in a playlist.
// Playlist ID 0 is the pinned 稍后再看 playlist and delegates to the existing
// watch-later toggle, so its timestamp semantics stay identical. Stale video
// ids (trashed or unknown) are skipped rather than failing the whole batch.
// For custom playlists adding keeps an existing membership's original
// timestamp; removing never touches the library record or the source file.
func (l *Library) SetPlaylistMembership(playlistID int64, videoIDs []int64, member bool) error {
	if len(videoIDs) == 0 {
		return nil
	}
	if playlistID == playlist.WatchLaterID {
		for _, id := range videoIDs {
			_, err := l.videos.SetWatchLater(id, member)
			if errors.Is(err, video.ErrNotFound) {
				continue
			}
			if err != nil {
				return err
			}
		}
		return nil
	}
	if l.playlists == nil {
		return errPlaylistsUnavailable
	}
	if !member {
		return l.playlists.RemoveVideos(playlistID, videoIDs)
	}
	active := make([]int64, 0, len(videoIDs))
	for _, id := range videoIDs {
		if _, err := l.videos.Get(id); err != nil {
			if errors.Is(err, video.ErrNotFound) {
				continue
			}
			return err
		}
		active = append(active, id)
	}
	if len(active) == 0 {
		// Still verify the playlist exists so a deleted target is reported.
		if _, err := l.playlists.Get(playlistID); err != nil {
			return err
		}
		return nil
	}
	return l.playlists.AddVideos(playlistID, active)
}
