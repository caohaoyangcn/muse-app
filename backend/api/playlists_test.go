package api

import (
	"errors"
	"testing"

	"muse-app/backend/playlist"
)

// memPlaylistRepo is a minimal in-memory playlist.Repository for façade tests.
// The real SQL order/active-filter behaviour is covered in backend/playlist.
type memPlaylistRepo struct {
	nextID  int64
	order   []int64
	byID    map[int64]playlist.Playlist
	members map[int64][]int64
}

func newMemPlaylistRepo() *memPlaylistRepo {
	return &memPlaylistRepo{
		byID:    map[int64]playlist.Playlist{},
		members: map[int64][]int64{},
	}
}

func (r *memPlaylistRepo) List() ([]playlist.Playlist, error) {
	out := make([]playlist.Playlist, 0, len(r.order))
	for _, id := range r.order {
		p := r.byID[id]
		p.Count = len(r.members[id])
		out = append(out, p)
	}
	return out, nil
}

func (r *memPlaylistRepo) Get(id int64) (*playlist.Playlist, error) {
	p, ok := r.byID[id]
	if !ok {
		return nil, playlist.ErrNotFound
	}
	p.Count = len(r.members[id])
	return &p, nil
}

func (r *memPlaylistRepo) Create(name string, at int64) (*playlist.Playlist, error) {
	r.nextID++
	p := playlist.Playlist{ID: r.nextID, Name: name, CreatedAt: at, UpdatedAt: at}
	r.byID[p.ID] = p
	r.order = append(r.order, p.ID)
	return &p, nil
}

func (r *memPlaylistRepo) Rename(id int64, name string, at int64) (*playlist.Playlist, error) {
	p, ok := r.byID[id]
	if !ok {
		return nil, playlist.ErrNotFound
	}
	p.Name, p.UpdatedAt = name, at
	r.byID[id] = p
	return r.Get(id)
}

func (r *memPlaylistRepo) Delete(id int64) error {
	if _, ok := r.byID[id]; !ok {
		return playlist.ErrNotFound
	}
	delete(r.byID, id)
	delete(r.members, id)
	for i, existing := range r.order {
		if existing == id {
			r.order = append(r.order[:i], r.order[i+1:]...)
			break
		}
	}
	return nil
}

func (r *memPlaylistRepo) VideoIDs(id int64) ([]int64, error) {
	ids := r.members[id]
	out := make([]int64, 0, len(ids))
	for i := len(ids) - 1; i >= 0; i-- {
		out = append(out, ids[i])
	}
	return out, nil
}

func (r *memPlaylistRepo) AddVideos(id int64, videoIDs []int64, _ int64) error {
	existing := map[int64]bool{}
	for _, id := range r.members[id] {
		existing[id] = true
	}
	for _, videoID := range videoIDs {
		if existing[videoID] {
			continue
		}
		existing[videoID] = true
		r.members[id] = append(r.members[id], videoID)
	}
	return nil
}

func (r *memPlaylistRepo) RemoveVideos(id int64, videoIDs []int64) error {
	drop := map[int64]bool{}
	for _, videoID := range videoIDs {
		drop[videoID] = true
	}
	kept := r.members[id][:0]
	for _, existing := range r.members[id] {
		if !drop[existing] {
			kept = append(kept, existing)
		}
	}
	r.members[id] = kept
	return nil
}

func (r *memPlaylistRepo) PlaylistIDsForVideo(videoID int64) ([]int64, error) {
	out := []int64{}
	for _, id := range r.order {
		for _, member := range r.members[id] {
			if member == videoID {
				out = append(out, id)
				break
			}
		}
	}
	return out, nil
}

func (r *memPlaylistRepo) RemoveVideoFromAll(videoID int64) error {
	for id, ids := range r.members {
		kept := ids[:0]
		for _, existing := range ids {
			if existing != videoID {
				kept = append(kept, existing)
			}
		}
		r.members[id] = kept
	}
	return nil
}

func newPlaylistFacade(t *testing.T) (*Library, *memVideoRepo, *memPlaylistRepo) {
	t.Helper()
	lib, vr := newFacade(t)
	repo := newMemPlaylistRepo()
	lib.SetPlaylistService(playlist.NewService(repo, nil))
	return lib, vr, repo
}

func TestPlaylistsIncludePinnedWatchLater(t *testing.T) {
	lib, vr, _ := newPlaylistFacade(t)
	// Two explicit queue timestamps, so ordering is deterministic.
	vr.all[0].WatchLaterAt = 100
	vr.all[1].WatchLaterAt = 200

	list, err := lib.ListPlaylists()
	if err != nil {
		t.Fatalf("list playlists: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("playlists = %+v, want only the pinned watch later", list)
	}
	watch := list[0]
	if watch.ID != playlist.WatchLaterID || watch.Name != "稍后再看" || !watch.BuiltIn || watch.Count != 2 {
		t.Fatalf("pinned playlist = %+v", watch)
	}

	videos, err := lib.PlaylistVideos(playlist.WatchLaterID)
	if err != nil {
		t.Fatalf("watch later videos: %v", err)
	}
	if len(videos) != 2 || videos[0].ID != 20 || videos[1].ID != 10 {
		t.Fatalf("watch later order = %+v, want 20 then 10 (newest first)", videos)
	}
	if _, err := lib.RenamePlaylist(playlist.WatchLaterID, "新名字"); !errors.Is(err, playlist.ErrBuiltIn) {
		t.Errorf("rename built-in err = %v, want ErrBuiltIn", err)
	}
	if err := lib.DeletePlaylist(playlist.WatchLaterID); !errors.Is(err, playlist.ErrBuiltIn) {
		t.Errorf("delete built-in err = %v, want ErrBuiltIn", err)
	}
}

func TestCustomPlaylistCRUDAndMembership(t *testing.T) {
	lib, _, _ := newPlaylistFacade(t)
	created, err := lib.CreatePlaylist("周末观影")
	if err != nil {
		t.Fatalf("create playlist: %v", err)
	}
	if created.ID == 0 || created.Name != "周末观影" || created.BuiltIn {
		t.Fatalf("created = %+v", created)
	}
	if _, err := lib.CreatePlaylist("周末观影"); !errors.Is(err, playlist.ErrNameDuplicate) {
		t.Errorf("duplicate name err = %v, want ErrNameDuplicate", err)
	}
	if _, err := lib.RenamePlaylist(created.ID, "周末重看"); err != nil {
		t.Fatalf("rename: %v", err)
	}

	// Stale/unknown video ids are skipped rather than failing the batch.
	if err := lib.SetPlaylistMembership(created.ID, []int64{10, 404, 20}, true); err != nil {
		t.Fatalf("add members: %v", err)
	}
	videos, err := lib.PlaylistVideos(created.ID)
	if err != nil {
		t.Fatalf("playlist videos: %v", err)
	}
	if len(videos) != 2 || videos[0].ID != 20 || videos[1].ID != 10 {
		t.Fatalf("playlist videos = %+v, want 20 then 10", videos)
	}

	ids, err := lib.PlaylistsForVideo(10)
	if err != nil {
		t.Fatalf("playlists for video: %v", err)
	}
	if len(ids) != 1 || ids[0] != created.ID {
		t.Fatalf("playlists for video = %v, want [%d]", ids, created.ID)
	}

	if err := lib.SetPlaylistMembership(created.ID, []int64{10}, false); err != nil {
		t.Fatalf("remove member: %v", err)
	}
	videos, _ = lib.PlaylistVideos(created.ID)
	if len(videos) != 1 || videos[0].ID != 20 {
		t.Fatalf("videos after remove = %+v", videos)
	}

	// Deleting the playlist leaves the library and the videos untouched.
	if err := lib.DeletePlaylist(created.ID); err != nil {
		t.Fatalf("delete playlist: %v", err)
	}
	all, err := lib.ListVideos()
	if err != nil {
		t.Fatalf("list videos: %v", err)
	}
	if len(all) != 2 {
		t.Errorf("videos after playlist delete = %d, want 2", len(all))
	}
	if err := lib.SetPlaylistMembership(created.ID, []int64{10}, true); !errors.Is(err, playlist.ErrNotFound) {
		t.Errorf("adding to deleted playlist err = %v, want ErrNotFound", err)
	}
}

func TestPlaylistMembershipWatchLaterDelegatesToQueue(t *testing.T) {
	lib, vr, _ := newPlaylistFacade(t)
	if err := lib.SetPlaylistMembership(playlist.WatchLaterID, []int64{10, 404}, true); err != nil {
		t.Fatalf("add watch later batch: %v", err)
	}
	got, err := vr.Get(10)
	if err != nil || got.WatchLaterAt <= 0 {
		t.Fatalf("video 10 watchLaterAt = %d, err=%v", got.WatchLaterAt, err)
	}
	ids, err := lib.PlaylistsForVideo(10)
	if err != nil || len(ids) != 1 || ids[0] != playlist.WatchLaterID {
		t.Fatalf("playlists for watch-later video = %v, err=%v", ids, err)
	}
	if err := lib.SetPlaylistMembership(playlist.WatchLaterID, []int64{10}, false); err != nil {
		t.Fatalf("remove watch later batch: %v", err)
	}
	got, _ = vr.Get(10)
	if got.WatchLaterAt != 0 {
		t.Errorf("watchLaterAt after remove = %d, want 0", got.WatchLaterAt)
	}
}

func TestDeleteVideoPermanentlyDropsPlaylistMemberships(t *testing.T) {
	lib, _, _ := newPlaylistFacade(t)
	p, err := lib.CreatePlaylist("周末")
	if err != nil {
		t.Fatal(err)
	}
	if err := lib.SetPlaylistMembership(p.ID, []int64{10, 20}, true); err != nil {
		t.Fatal(err)
	}
	if err := lib.DeleteVideoPermanently(10); err != nil {
		t.Fatalf("permanent delete: %v", err)
	}
	videos, err := lib.PlaylistVideos(p.ID)
	if err != nil || len(videos) != 1 || videos[0].ID != 20 {
		t.Fatalf("playlist videos after permanent delete = %+v, err=%v", videos, err)
	}
	list, err := lib.ListPlaylists()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[1].ID != p.ID || list[1].Count != 1 {
		t.Errorf("playlists after permanent delete = %+v", list)
	}
}
