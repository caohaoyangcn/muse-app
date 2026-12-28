package api

import (
	"database/sql"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"

	"muse-app/backend/database"
	"muse-app/backend/jav"
	"muse-app/backend/subtitle"
	"muse-app/backend/video"
)

// memVideoRepo is a minimal in-memory VideoRepository.
type memVideoRepo struct {
	all []video.Video
	// contentIgnores stores the content-duplicate dismissals so the facade test
	// can exercise "keep all" without a database.
	contentIgnores map[string]string
	// highlights and nextHighlightID back the 精彩时刻 methods, which the
	// dashboard projection and the facade passthroughs read.
	highlights      []video.Highlight
	nextHighlightID int64
	// previews backs GetVideoPreview / SaveVideoPreview for the facade test.
	previews map[int64]video.VideoPreview
}

func (r *memVideoRepo) Create(v *video.Video) error {
	v.ID = int64(len(r.all) + 1)
	r.all = append(r.all, *v)
	return nil
}
func (r *memVideoRepo) Get(id int64) (*video.Video, error) {
	v, err := r.GetAny(id)
	if err != nil {
		return nil, err
	}
	if v.DeletedAt > 0 {
		return nil, video.ErrNotFound
	}
	return v, nil
}
func (r *memVideoRepo) GetAny(id int64) (*video.Video, error) {
	for i := range r.all {
		if r.all[i].ID == id {
			return &r.all[i], nil
		}
	}
	return nil, video.ErrNotFound
}
func (r *memVideoRepo) ListAny() ([]video.Video, error) {
	return append([]video.Video(nil), r.all...), nil
}
func (r *memVideoRepo) GetByPath(path string) (*video.Video, error) {
	for i := range r.all {
		if r.all[i].Path == path {
			return &r.all[i], nil
		}
	}
	return nil, video.ErrNotFound
}
func (r *memVideoRepo) GetByRemote(sourceID int64, remotePath string) (*video.Video, error) {
	for i := range r.all {
		if r.all[i].SourceID == sourceID && r.all[i].RemotePath == remotePath {
			return &r.all[i], nil
		}
	}
	return nil, video.ErrNotFound
}
func (r *memVideoRepo) ArchiveBySource(sourceID int64, sourceName string, at int64) (int, error) {
	n := 0
	for i := range r.all {
		if r.all[i].SourceID == sourceID && r.all[i].DeletedAt == 0 {
			r.all[i].DeletedAt = at
			r.all[i].DeleteReason = video.TrashReasonArchived
			r.all[i].ArchiveSourceName = sourceName
			n++
		}
	}
	return n, nil
}
func (r *memVideoRepo) ListArchived() ([]video.Video, error) {
	out := make([]video.Video, 0)
	for i := range r.all {
		if r.all[i].DeletedAt > 0 && r.all[i].DeleteReason == video.TrashReasonArchived {
			out = append(out, r.all[i])
		}
	}
	return out, nil
}
func (r *memVideoRepo) List() ([]video.Video, error) {
	out := make([]video.Video, 0, len(r.all))
	for _, v := range r.all {
		if v.DeletedAt == 0 {
			out = append(out, v)
		}
	}
	return out, nil
}
func (r *memVideoRepo) Search(keyword string) ([]video.Video, error) { return r.List() }
func (r *memVideoRepo) Trash(id int64, reason string, at int64) error {
	v, err := r.GetAny(id)
	if err != nil {
		return err
	}
	if v.DeletedAt == 0 {
		v.DeletedAt, v.DeleteReason = at, reason
	}
	return nil
}
func (r *memVideoRepo) Restore(id int64, at int64) error {
	v, err := r.GetAny(id)
	if err != nil {
		return err
	}
	v.DeletedAt, v.DeleteReason = 0, ""
	return nil
}
func (r *memVideoRepo) ListTrashed() ([]video.Video, error) {
	out := make([]video.Video, 0)
	for _, v := range r.all {
		if v.DeletedAt > 0 {
			out = append(out, v)
		}
	}
	return out, nil
}
func (r *memVideoRepo) Delete(id int64) error {
	out := r.all[:0]
	for _, v := range r.all {
		if v.ID != id {
			out = append(out, v)
		}
	}
	r.all = out
	return nil
}
func (r *memVideoRepo) UpdateStatus(id int64, s string) error { return nil }
func (r *memVideoRepo) UpdateMetadata(id int64, d int64, w, h int, fr float64, br int64, vc, ac string) error {
	return nil
}
func (r *memVideoRepo) UpdateThumbnail(id int64, p string) error               { return nil }
func (r *memVideoRepo) UpdateThumbnailIfAuto(id int64, p string) (bool, error) { return true, nil }
func (r *memVideoRepo) SetScrapedCover(id int64, p string) error               { return nil }
func (r *memVideoRepo) SetScrapedCoverAllowed(id int64, allowed bool) error    { return nil }
func (r *memVideoRepo) ApplyScrapedCoverIfAllowed(id int64, p string) (bool, error) {
	return true, nil
}
func (r *memVideoRepo) SetCoverSource(id int64, source string) error { return nil }
func (r *memVideoRepo) UpdateLastOpened(id int64, t int64) error {
	v, err := r.Get(id)
	if err != nil {
		return err
	}
	v.LastOpenedAt = t
	return nil
}
func (r *memVideoRepo) SetWatchLaterAt(id int64, at int64) error {
	v, err := r.Get(id)
	if err != nil {
		return err
	}
	if at == 0 {
		v.WatchLaterAt = 0
	} else if v.WatchLaterAt == 0 {
		v.WatchLaterAt = at
	}
	return nil
}
func (r *memVideoRepo) ListNeedingMetadata() ([]int64, error) { return nil, nil }
func (r *memVideoRepo) UpdateInfo(id int64, title, notes string) error {
	v, err := r.Get(id)
	if err != nil {
		return err
	}
	v.Title, v.Notes = title, notes
	return nil
}
func (r *memVideoRepo) SetCustomCover(id int64, at int64) error {
	v, err := r.Get(id)
	if err != nil {
		return err
	}
	v.CustomCoverAt = at
	return nil
}
func (r *memVideoRepo) ClearCustomCover(id int64) error {
	v, err := r.Get(id)
	if err != nil {
		return err
	}
	v.CustomCoverAt = 0
	return nil
}
func (r *memVideoRepo) IncrementLikes(id int64) (int64, error) {
	v, err := r.Get(id)
	if err != nil {
		return 0, err
	}
	v.LikeCount++
	return v.LikeCount, nil
}
func (r *memVideoRepo) ClearLikes(id int64) error {
	v, err := r.Get(id)
	if err != nil {
		return err
	}
	v.LikeCount = 0
	return nil
}
func (r *memVideoRepo) SetMosaicRestored(id int64, restored bool) error {
	if !restored {
		return nil
	}
	v, err := r.GetAny(id)
	if err != nil {
		return err
	}
	v.MosaicRestored = true
	return nil
}
func (r *memVideoRepo) UpdateFingerprint(id int64, hash string, version int, size, mtime, at int64) error {
	v, err := r.Get(id)
	if err != nil {
		return err
	}
	v.ContentHash, v.HashVersion = hash, version
	v.HashState = video.FingerprintState{Size: size, Mtime: mtime, At: at}
	return nil
}
func (r *memVideoRepo) UpdateFingerprintFailure(id int64, message string, at int64) error {
	v, err := r.Get(id)
	if err != nil {
		return err
	}
	v.ContentHash, v.HashVersion = "", 0
	v.HashState.Error = message
	v.HashState.At = at
	return nil
}
func (r *memVideoRepo) UpdateFullHash(id int64, hash string, at int64) error {
	v, err := r.Get(id)
	if err != nil {
		return err
	}
	v.HashState.FullHash, v.HashState.FullHashAt = hash, at
	return nil
}
func (r *memVideoRepo) ListNeedingFingerprint(version int) ([]int64, error) {
	ids := make([]int64, 0, len(r.all))
	for i := range r.all {
		if r.all[i].SourceID == 0 && (r.all[i].ContentHash == "" || r.all[i].HashVersion != version) {
			ids = append(ids, r.all[i].ID)
		}
	}
	return ids, nil
}
func (r *memVideoRepo) ListSameSizePeers(size int64, excludeID int64) ([]int64, error) {
	ids := make([]int64, 0, 4)
	for i := range r.all {
		if r.all[i].SourceID == 0 && r.all[i].ID != excludeID && r.all[i].FileSize == size {
			ids = append(ids, r.all[i].ID)
		}
	}
	return ids, nil
}
func (r *memVideoRepo) ListRelocationCandidates(size int64, version int) ([]video.Video, error) {
	out := make([]video.Video, 0, 2)
	for i := range r.all {
		if r.all[i].SourceID == 0 && r.all[i].FileSize == size && r.all[i].ContentHash != "" && r.all[i].HashVersion == version {
			out = append(out, r.all[i])
		}
	}
	return out, nil
}
func (r *memVideoRepo) RelinkPath(id int64, path, fileName, hash string, version int, size, mtime, at int64) error {
	v, err := r.Get(id)
	if err != nil {
		return err
	}
	v.Path, v.FileName, v.Status, v.FileSize = path, fileName, video.StatusAvailable, size
	v.ContentHash, v.HashVersion = hash, version
	v.HashState = video.FingerprintState{Size: size, Mtime: mtime, At: at}
	return nil
}
func (r *memVideoRepo) ListFingerprinted() ([]video.Video, error) {
	out := make([]video.Video, 0, len(r.all))
	for i := range r.all {
		if r.all[i].SourceID == 0 && r.all[i].ContentHash != "" {
			out = append(out, r.all[i])
		}
	}
	return out, nil
}
func (r *memVideoRepo) ListByContentHash(hash string) ([]video.Video, error) {
	out := make([]video.Video, 0, 2)
	for i := range r.all {
		if r.all[i].SourceID == 0 && r.all[i].ContentHash == hash {
			out = append(out, r.all[i])
		}
	}
	return out, nil
}
func (r *memVideoRepo) ListContentDuplicateIgnores() ([]video.IgnoredContentDuplicate, error) {
	out := make([]video.IgnoredContentDuplicate, 0, len(r.contentIgnores))
	for key, ids := range r.contentIgnores {
		out = append(out, video.IgnoredContentDuplicate{Key: key, VideoIDs: ids})
	}
	return out, nil
}
func (r *memVideoRepo) UpsertContentDuplicateIgnore(key, videoIDs string) error {
	if r.contentIgnores == nil {
		r.contentIgnores = map[string]string{}
	}
	r.contentIgnores[key] = videoIDs
	return nil
}
func (r *memVideoRepo) DeleteContentDuplicateIgnore(key string) error {
	delete(r.contentIgnores, key)
	return nil
}
func (r *memVideoRepo) ListVideoIDs() ([]int64, error) {
	ids := make([]int64, 0, len(r.all))
	for _, v := range r.all {
		ids = append(ids, v.ID)
	}
	return ids, nil
}

func newFacade(t *testing.T) (*Library, *memVideoRepo) {
	t.Helper()
	discard := slog.New(slog.NewTextHandler(io.Discard, nil))
	vr := &memVideoRepo{all: []video.Video{
		{ID: 10, Path: filepath.Join(t.TempDir(), "a.mp4"), FileName: "a.mp4", Status: video.StatusAvailable},
		{ID: 20, Path: filepath.Join(t.TempDir(), "b.mp4"), FileName: "b.mp4", Status: video.StatusMissing},
	}}
	lib := New(video.NewService(vr, nil, t.TempDir(), discard, nil), discard)
	return lib, vr
}

// MarkVideoOpened is the transport entry for a playback the server itself never
// sees (the phone hands it to an external player). It must store the timestamp
// the 最近播放 view and sort read, and reject an unknown id.
func TestMarkVideoOpenedThroughFacade(t *testing.T) {
	lib, vr := newFacade(t)
	if err := lib.MarkVideoOpened(10); err != nil {
		t.Fatalf("mark opened: %v", err)
	}
	got, err := vr.Get(10)
	if err != nil {
		t.Fatal(err)
	}
	if got.LastOpenedAt <= 0 {
		t.Errorf("lastOpenedAt = %d, want a recorded timestamp", got.LastOpenedAt)
	}
	if err := lib.MarkVideoOpened(404); !errors.Is(err, video.ErrNotFound) {
		t.Errorf("unknown id err = %v, want ErrNotFound", err)
	}
}

// RemoveVideo is now a soft delete: the record moves to the recycle bin.
func TestRemoveVideoMovesToTrashKeepsMembers(t *testing.T) {
	lib, vr := newFacade(t)
	if err := lib.RemoveVideo(10); err != nil {
		t.Fatal(err)
	}
	if v, err := vr.GetAny(10); err != nil || v.DeletedAt == 0 || v.DeleteReason != video.TrashReasonUser {
		t.Fatalf("trashed row = %+v, err=%v", v, err)
	}
	if _, err := vr.Get(10); !errors.Is(err, video.ErrNotFound) {
		t.Errorf("trashed row must not be visible to Get: %v", err)
	}
	trash, err := lib.ListTrash()
	if err != nil {
		t.Fatal(err)
	}
	if len(trash.Videos) != 1 || trash.Videos[0].ID != 10 {
		t.Errorf("trash = %+v, want video 10", trash)
	}
	if trash.RetentionDays != DefaultTrashRetentionDays {
		t.Errorf("retention = %d, want %d", trash.RetentionDays, DefaultTrashRetentionDays)
	}
}

// A stale list (the record was already removed) must not surface an error.
func TestRemoveVideoAlreadyGone(t *testing.T) {
	lib, _ := newFacade(t)
	if err := lib.RemoveVideo(10); err != nil {
		t.Fatalf("first remove: %v", err)
	}
	if err := lib.RemoveVideo(10); err != nil {
		t.Errorf("removing an already trashed favorite must succeed, got %v", err)
	}
	if err := lib.RemoveVideo(999); err != nil {
		t.Errorf("removing an unknown favorite must succeed, got %v", err)
	}
}

// Permanent deletion stays idempotent for a stale card.
func TestDeleteVideoPermanentlyClearsRelations(t *testing.T) {
	lib, _ := newFacade(t)
	if err := lib.DeleteVideoPermanently(10); err != nil {
		t.Fatalf("permanent delete: %v", err)
	}
	if err := lib.DeleteVideoPermanently(999); err != nil {
		t.Errorf("deleting an unknown favorite must succeed, got %v", err)
	}
}

func newActorFacade(t *testing.T, casts [][]string) *Library {
	t.Helper()
	db, err := sql.Open(database.DriverName, "file:"+filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if _, err := database.Migrate(db); err != nil {
		t.Fatal(err)
	}

	discard := slog.New(slog.NewTextHandler(io.Discard, nil))
	vr := video.NewSQLiteRepository(db)
	lib := New(video.NewService(vr, nil, t.TempDir(), discard, nil), discard)

	javRepo := jav.NewSQLiteRepository(db)
	svc := jav.NewService(javRepo, vr, nil, "", nil, discard, 1)
	t.Cleanup(svc.Close)
	lib.SetJavService(svc)

	for i, cast := range casts {
		v := &video.Video{
			Path:     filepath.Join(t.TempDir(), "v"+string(rune('a'+i))+".mp4"),
			FileName: "v" + string(rune('a'+i)) + ".mp4",
			Status:   video.StatusAvailable,
		}
		if err := vr.Create(v); err != nil {
			t.Fatal(err)
		}
		if err := javRepo.PrepareTask(v.ID, false); err != nil {
			t.Fatal(err)
		}
		if err := javRepo.SaveSuccess(v.ID, jav.Metadata{Code: "C" + v.FileName, Actors: cast}, "filename", 1); err != nil {
			t.Fatal(err)
		}
	}
	return lib
}

// The facade attaches the authoritative 番号 to the favorites it hands both
// transports, so the UI can show the work's identity instead of the file name.
func TestListVideosCarriesScrapedCode(t *testing.T) {
	lib := newActorFacade(t, [][]string{{"A"}, {"A"}})

	videos, err := lib.ListVideos()
	if err != nil {
		t.Fatal(err)
	}
	if len(videos) != 2 {
		t.Fatalf("got %d videos, want 2", len(videos))
	}
	for _, v := range videos {
		if want := "C" + v.FileName; v.JavCode != want {
			t.Errorf("ListVideos code = %q, want %q", v.JavCode, want)
		}
	}

	single, err := lib.Video(videos[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if want := "C" + single.FileName; single.JavCode != want {
		t.Errorf("Video code = %q, want %q", single.JavCode, want)
	}

	// The scrape board reads its favorites through a separate query; it must
	// carry the same code.
	overviews, err := lib.ListJavTaskOverviews()
	if err != nil {
		t.Fatal(err)
	}
	if len(overviews) != 2 {
		t.Fatalf("got %d task overviews, want 2", len(overviews))
	}
	for _, overview := range overviews {
		if want := "C" + overview.Video.FileName; overview.Video.JavCode != want {
			t.Errorf("task overview code = %q, want %q", overview.Video.JavCode, want)
		}
	}
}

// The same read model carries the canonical scraped cast. The workspace tab
// strip groups open films by these names, so merged aliases must already be
// folded and the list must be sorted and non-nil.
func TestListVideosCarriesScrapedActors(t *testing.T) {
	lib := newActorFacade(t, [][]string{{"B", "C"}, {"A"}, {}})
	if err := lib.MergeActors("B", "A"); err != nil {
		t.Fatal(err)
	}

	videos, err := lib.ListVideos()
	if err != nil {
		t.Fatal(err)
	}
	if len(videos) != 3 {
		t.Fatalf("got %d videos, want 3", len(videos))
	}
	byID := make(map[int64]video.Video, len(videos))
	for _, v := range videos {
		byID[v.ID] = v
	}
	want := map[int64][]string{
		1: {"A", "C"},
		2: {"A"},
		3: {},
	}
	for id, cast := range want {
		v, ok := byID[id]
		if !ok {
			t.Fatalf("video %d missing from %+v", id, videos)
		}
		if !reflect.DeepEqual(v.Actors, cast) {
			t.Errorf("video %d actors = %v, want %v", id, v.Actors, cast)
		}
	}

	single, err := lib.Video(1)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(single.Actors, []string{"A", "C"}) {
		t.Errorf("single video actors = %v, want [A C]", single.Actors)
	}
}

// The import rule behind the 马赛克破解 badge is the file name alone, and it
// only ever turns the marker on. It is applied by the single, batch and cloud
// add paths, so testing the helper pins the behaviour they share.
func TestMarkMosaicRestoredUsesFileNameRule(t *testing.T) {
	lib, repo := newFacade(t)

	if !lib.markMosaicRestored(10, "Movie.Restored.4K.mkv") {
		t.Fatal("a restored file name should set the marker")
	}
	if !lib.markMosaicRestored(20, "LTX-001.mp4") {
		t.Fatal("an ltx file name should set the marker")
	}
	if lib.markMosaicRestored(10, "ordinary.mp4") {
		t.Error("an ordinary file name must not set the marker")
	}
	if !repo.all[0].MosaicRestored || !repo.all[1].MosaicRestored {
		t.Errorf("markers = [%v,%v], want both set", repo.all[0].MosaicRestored, repo.all[1].MosaicRestored)
	}
}

// Favorites marked as mosaic-restored carry the badge both clients render
// beside the name; favorites without the marker do not.
func TestListVideosCarriesRestoredBadge(t *testing.T) {
	lib, repo := newFacade(t)
	repo.all[0].MosaicRestored = true // only the first favorite is restored

	videos, err := lib.ListVideos()
	if err != nil {
		t.Fatal(err)
	}
	byID := make(map[int64]video.Video, len(videos))
	for _, v := range videos {
		byID[v.ID] = v
	}
	if !byID[10].MosaicRestored {
		t.Error("favorite with the marker should carry the badge")
	}
	if byID[20].MosaicRestored {
		t.Error("favorite without the marker must not carry the badge")
	}

	single, err := lib.Video(10)
	if err != nil {
		t.Fatal(err)
	}
	if !single.MosaicRestored {
		t.Error("single-favorite read should carry the badge too")
	}
}

// The facade attaches scraped genre tags to the favorites both transports read;
// the tag filter depends on this projection, and an unscraped favorite must
// still answer with an empty array rather than null.
func TestListVideosCarriesScrapedTags(t *testing.T) {
	db, err := sql.Open(database.DriverName, "file:"+filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if _, err := database.Migrate(db); err != nil {
		t.Fatal(err)
	}

	discard := slog.New(slog.NewTextHandler(io.Discard, nil))
	vr := video.NewSQLiteRepository(db)
	lib := New(video.NewService(vr, nil, t.TempDir(), discard, nil), discard)
	javRepo := jav.NewSQLiteRepository(db)
	svc := jav.NewService(javRepo, vr, nil, "", nil, discard, 1)
	t.Cleanup(svc.Close)
	lib.SetJavService(svc)

	tagged := &video.Video{
		Path:     filepath.Join(t.TempDir(), "tagged.mp4"),
		FileName: "tagged.mp4",
		Status:   video.StatusAvailable,
	}
	plain := &video.Video{
		Path:     filepath.Join(t.TempDir(), "plain.mp4"),
		FileName: "plain.mp4",
		Status:   video.StatusAvailable,
	}
	for _, v := range []*video.Video{tagged, plain} {
		if err := vr.Create(v); err != nil {
			t.Fatal(err)
		}
		if err := javRepo.PrepareTask(v.ID, false); err != nil {
			t.Fatal(err)
		}
	}
	if err := javRepo.SaveSuccess(tagged.ID, jav.Metadata{Code: "ABC-123", Tags: []string{"Action", "Drama"}}, "filename", 1); err != nil {
		t.Fatal(err)
	}

	videos, err := lib.ListVideos()
	if err != nil {
		t.Fatal(err)
	}
	byID := make(map[int64]video.Video, len(videos))
	for _, v := range videos {
		byID[v.ID] = v
	}
	if want := []string{"Action", "Drama"}; !reflect.DeepEqual(byID[tagged.ID].Tags, want) {
		t.Errorf("ListVideos tags = %v, want %v", byID[tagged.ID].Tags, want)
	}
	if got := byID[plain.ID].Tags; got == nil || len(got) != 0 {
		t.Errorf("unscraped tags = %#v, want an empty non-nil array", got)
	}

	single, err := lib.Video(tagged.ID)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"Action", "Drama"}; !reflect.DeepEqual(single.Tags, want) {
		t.Errorf("Video tags = %v, want %v", single.Tags, want)
	}
}

// Without a JAV service the read model is still complete; the code is simply
// absent, which is what makes the UI fall back to the file name.
func TestListVideosWithoutJavServiceLeavesCodeEmpty(t *testing.T) {
	lib, _ := newFacade(t)
	videos, err := lib.ListVideos()
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range videos {
		if v.JavCode != "" {
			t.Errorf("code = %q, want empty without a JAV service", v.JavCode)
		}
		if len(v.Actors) != 0 {
			t.Errorf("actors = %v, want empty without a JAV service", v.Actors)
		}
	}
}

// The grid groups a multi-part work by the identity the read model carries:
// the scraped 番号 when there is one, otherwise the code the file name spells,
// plus the part marker that name attaches to it. A bare copy has an empty part
// and is what the UI shows as 全集.
func TestListVideosCarriesCollectionIdentity(t *testing.T) {
	discard := slog.New(slog.NewTextHandler(io.Discard, nil))
	vr := &memVideoRepo{all: []video.Video{
		{ID: 1, Path: filepath.Join(t.TempDir(), "abc-123-1.mp4"), FileName: "abc-123-1.mp4", Status: video.StatusAvailable},
		{ID: 2, Path: filepath.Join(t.TempDir(), "abc-123-2.mp4"), FileName: "abc-123-2.mp4", Status: video.StatusAvailable},
		{ID: 3, Path: filepath.Join(t.TempDir(), "abc-123.mp4"), FileName: "abc-123.mp4", Status: video.StatusAvailable},
		{ID: 4, Path: filepath.Join(t.TempDir(), "abc-123-B.mp4"), FileName: "abc-123-B.mp4", Status: video.StatusAvailable},
		{ID: 5, Path: filepath.Join(t.TempDir(), "holiday-video-1080p.mp4"), FileName: "holiday-video-1080p.mp4", Status: video.StatusAvailable},
	}}
	lib := New(video.NewService(vr, nil, t.TempDir(), discard, nil), discard)

	videos, err := lib.ListVideos()
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][2]string{
		"abc-123-1.mp4":           {"ABC-123", "1"},
		"abc-123-2.mp4":           {"ABC-123", "2"},
		"abc-123.mp4":             {"ABC-123", ""},
		"abc-123-B.mp4":           {"ABC-123", "B"},
		"holiday-video-1080p.mp4": {"", ""},
	}
	if len(videos) != len(want) {
		t.Fatalf("got %d videos, want %d", len(videos), len(want))
	}
	for _, v := range videos {
		expected, ok := want[v.FileName]
		if !ok {
			t.Fatalf("unexpected file %q", v.FileName)
		}
		if v.CollectionCode != expected[0] || v.CollectionPart != expected[1] {
			t.Errorf("%s collection = (%q, %q), want (%q, %q)",
				v.FileName, v.CollectionCode, v.CollectionPart, expected[0], expected[1])
		}
	}
}

// VideosByActor resolves the actor's video ids back into full favorites in the
// same newest-first shape as ListVideos.
func TestVideosByActorResolvesObjects(t *testing.T) {
	lib := newActorFacade(t, [][]string{{"A"}, {"A", "B"}, {"B"}})

	actors, err := lib.ListActors()
	if err != nil {
		t.Fatal(err)
	}
	want := []jav.ActorSummary{{Name: "A", Count: 2}, {Name: "B", Count: 2}}
	if len(actors) != len(want) ||
		actors[0].Name != want[0].Name || actors[0].Count != want[0].Count ||
		actors[1].Name != want[1].Name || actors[1].Count != want[1].Count {
		t.Fatalf("actors=%+v, want %+v", actors, want)
	}

	got, err := lib.VideosByActor("A")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d videos, want 2", len(got))
	}
	for _, v := range got {
		if v.FileName == "" {
			t.Errorf("actor video not resolved to a full object: %+v", v)
		}
	}
}

// The facade reports a missing jav service rather than panicking.
func TestVideosByActorWithoutJavService(t *testing.T) {
	lib, _ := newFacade(t)
	if _, err := lib.VideosByActor("A"); err == nil {
		t.Fatal("want an error when the jav service is not configured")
	}
	if _, err := lib.ListActors(); err == nil {
		t.Fatal("want an error when the jav service is not configured")
	}
	if err := lib.MergeActors("A", "B"); err == nil {
		t.Fatal("want an error when the jav service is not configured")
	}
	if err := lib.UnmergeActor("A"); err == nil {
		t.Fatal("want an error when the jav service is not configured")
	}
}

// Merging through the facade folds one actor's films into the other, and the
// merged film list spans both scraped names.
func TestMergeActorsThroughFacade(t *testing.T) {
	lib := newActorFacade(t, [][]string{{"A"}, {"A"}, {"B"}})
	if err := lib.MergeActors("B", "A"); err != nil {
		t.Fatal(err)
	}
	actors, err := lib.ListActors()
	if err != nil {
		t.Fatal(err)
	}
	if len(actors) != 1 || actors[0].Name != "A" || actors[0].Count != 3 {
		t.Fatalf("actors=%+v, want one entry {A 3}", actors)
	}
	if len(actors[0].Aliases) != 1 || actors[0].Aliases[0] != "B" {
		t.Fatalf("aliases=%v, want [B]", actors[0].Aliases)
	}

	got, err := lib.VideosByActor("B")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("looking up merged alias gave %d films, want 3", len(got))
	}
}

// newDuplicateFacade builds a façade whose favorites carry real file names and
// recognized 番号, so the 查重 worklist is exercised end to end through the
// façade both transports use.
func newDuplicateFacade(t *testing.T, entries [][2]string) (*Library, video.VideoRepository) {
	t.Helper()
	db, err := sql.Open(database.DriverName, "file:"+filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if _, err := database.Migrate(db); err != nil {
		t.Fatal(err)
	}

	discard := slog.New(slog.NewTextHandler(io.Discard, nil))
	vr := video.NewSQLiteRepository(db)
	lib := New(video.NewService(vr, nil, t.TempDir(), discard, nil), discard)
	javRepo := jav.NewSQLiteRepository(db)
	svc := jav.NewService(javRepo, vr, nil, "", nil, discard, 1)
	t.Cleanup(svc.Close)
	lib.SetJavService(svc)

	for i, entry := range entries {
		v := &video.Video{
			Path:      filepath.Join(t.TempDir(), entry[0]),
			FileName:  entry[0],
			Status:    video.StatusAvailable,
			CreatedAt: int64(i + 1),
			UpdatedAt: int64(i + 1),
		}
		// The worklist now reconciles its members against the disk, so the
		// fixtures have to describe files that exist. Tests that need a missing
		// version remove the file after the fixture is built.
		if err := os.WriteFile(v.Path, []byte("fixture"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := vr.Create(v); err != nil {
			t.Fatal(err)
		}
		if err := javRepo.PrepareTask(v.ID, false); err != nil {
			t.Fatal(err)
		}
		if err := javRepo.SaveSuccess(v.ID, jav.Metadata{Code: entry[1]}, "filename", 1); err != nil {
			t.Fatal(err)
		}
	}
	return lib, vr
}

// The façade exposes the duplicate worklist and the "keep both" dismissal both
// transports call.
func TestDuplicateWorklistThroughFacade(t *testing.T) {
	lib, _ := newDuplicateFacade(t, [][2]string{
		{"abc-123.mp4", "ABC-123"},
		{"abc-123_1.mp4", "ABC-123"}, // part 1: an episode, so a separate work
		{"abc-123-2.mp4", "ABC-123"}, // part 2 of that episode pair
		{"abc-123 bd.mkv", "ABC-123"},
	})

	groups, err := lib.ListJavDuplicates(false)
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 1 {
		t.Fatalf("groups = %#v, want one (the two unmarked copies)", groups)
	}
	if groups[0].Key != "ABC-123" || groups[0].Code != "ABC-123" || groups[0].Part != "" {
		t.Fatalf("group = %+v, want key/code ABC-123 with no part", groups[0])
	}
	if len(groups[0].Videos) != 2 || groups[0].Videos[0].FileName != "abc-123 bd.mkv" {
		t.Fatalf("group videos = %#v, want the two unmarked copies newest first", groups[0].Videos)
	}

	if err := lib.IgnoreJavDuplicate(groups[0].Key); err != nil {
		t.Fatal(err)
	}
	visible, err := lib.ListJavDuplicates(false)
	if err != nil {
		t.Fatal(err)
	}
	if len(visible) != 0 {
		t.Fatalf("groups after dismissal = %#v, want none", visible)
	}
}

// TestDuplicateWorklistRemovesAMissingVersion is the read-path behaviour the
// panel relies on: a copy whose file is gone on an attached drive is removed
// before the worklist is returned, so the user is never offered "keep" for a
// file that no longer exists. One copy left means the work is not a duplicate
// any more.
func TestDuplicateWorklistRemovesAMissingVersion(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("automatic cleanup needs an identifiable volume (Windows drive letters)")
	}
	lib, vr := newDuplicateFacade(t, [][2]string{
		{"abc-123.mp4", "ABC-123"},
		{"abc-123 bd.mkv", "ABC-123"},
	})

	all, err := vr.List()
	if err != nil {
		t.Fatal(err)
	}
	var goneID, keptID int64
	var gonePath string
	for _, v := range all {
		if v.FileName == "abc-123.mp4" {
			goneID, gonePath = v.ID, v.Path
			continue
		}
		keptID = v.ID
	}
	if goneID == 0 || keptID == 0 {
		t.Fatalf("fixture videos = %#v", all)
	}
	if err := os.Remove(gonePath); err != nil {
		t.Fatal(err)
	}

	groups, err := lib.ListJavDuplicates(false)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(groups) != 0 {
		t.Fatalf("groups = %#v, want none: one copy is not a duplicate", groups)
	}
	if _, err := vr.Get(goneID); !errors.Is(err, video.ErrNotFound) {
		t.Errorf("missing version still recorded: err = %v, want ErrNotFound", err)
	}
	if _, err := vr.Get(keptID); err != nil {
		t.Errorf("the present version must stay: %v", err)
	}
}

// Without a jav service the façade reports the gap instead of panicking.
func TestDuplicatesWithoutJavService(t *testing.T) {
	lib, _ := newFacade(t)
	if _, err := lib.ListJavDuplicates(false); err == nil {
		t.Fatal("want an error when the jav service is not configured")
	}
	if err := lib.IgnoreJavDuplicate("ABC-123"); err == nil {
		t.Fatal("want an error when the jav service is not configured")
	}
}

// newContentDuplicateFacade builds a façade over a real database and a real
// directory, so the content worklist is exercised end to end: the fingerprints
// are read from the rows and the files are checked on disk.
func newContentDuplicateFacade(t *testing.T) (*Library, video.VideoRepository, string) {
	t.Helper()
	db, err := sql.Open(database.DriverName, "file:"+filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if _, err := database.Migrate(db); err != nil {
		t.Fatal(err)
	}
	discard := slog.New(slog.NewTextHandler(io.Discard, nil))
	vr := video.NewSQLiteRepository(db)
	lib := New(video.NewService(vr, nil, t.TempDir(), discard, nil), discard)
	return lib, vr, t.TempDir()
}

// addIdenticalFavorite writes a file of the same bytes and records it as a
// favorite whose fingerprint is already known.
func addIdenticalFavorite(t *testing.T, repo video.VideoRepository, dir, name, digest string, createdAt int64) *video.Video {
	t.Helper()
	path := filepath.Join(dir, name)
	content := make([]byte, 1024)
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat %s: %v", name, err)
	}
	v := &video.Video{
		Path:      path,
		FileName:  name,
		FileSize:  info.Size(),
		Status:    video.StatusAvailable,
		CreatedAt: createdAt,
		UpdatedAt: createdAt,
	}
	if err := repo.Create(v); err != nil {
		t.Fatalf("create %s: %v", name, err)
	}
	if err := repo.UpdateFingerprint(v.ID, digest, video.FingerprintVersion, info.Size(), info.ModTime().UnixNano(), createdAt); err != nil {
		t.Fatalf("fingerprint %s: %v", name, err)
	}
	return v
}

// The façade exposes the content worklist and its "keep all" dismissal, which is
// what both transports call.
func TestContentDuplicateWorklistThroughFacade(t *testing.T) {
	lib, repo, dir := newContentDuplicateFacade(t)
	addIdenticalFavorite(t, repo, dir, "a.mp4", "digest-one", 1)
	addIdenticalFavorite(t, repo, dir, "b.mp4", "digest-one", 2)
	addIdenticalFavorite(t, repo, dir, "c.mp4", "digest-two", 3)

	groups, err := lib.ListContentDuplicates(false)
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 1 {
		t.Fatalf("groups = %#v, want one (the two files sharing digest-one)", groups)
	}
	if groups[0].Hash != "digest-one" || len(groups[0].Members) != 2 {
		t.Fatalf("group = %+v, want digest-one with two members", groups[0])
	}
	if groups[0].Members[0].Video.FileName != "b.mp4" {
		t.Errorf("first member = %q, want the newest copy b.mp4", groups[0].Members[0].Video.FileName)
	}
	if groups[0].ReclaimableBytes != 1024 {
		t.Errorf("reclaimable = %d, want one copy's 1024 bytes", groups[0].ReclaimableBytes)
	}

	if err := lib.IgnoreContentDuplicate(groups[0].Hash); err != nil {
		t.Fatal(err)
	}
	visible, err := lib.ListContentDuplicates(false)
	if err != nil {
		t.Fatal(err)
	}
	if len(visible) != 0 {
		t.Fatalf("groups after dismissal = %#v, want none", visible)
	}
	withIgnored, err := lib.ListContentDuplicates(true)
	if err != nil {
		t.Fatal(err)
	}
	if len(withIgnored) != 1 || !withIgnored[0].Ignored {
		t.Fatalf("groups with ignored = %#v, want the dismissed group", withIgnored)
	}
}

// A façade whose content dedup is not wired reports the gap rather than
// pretending the library is duplicate-free.
func TestContentDuplicatesWithoutFingerprintWorker(t *testing.T) {
	lib, _, _ := newContentDuplicateFacade(t)
	if _, err := lib.ScanContentDuplicates(); err == nil {
		t.Fatal("want an error when no fingerprint worker is wired")
	}
	if err := lib.ReverifyContentDuplicate("digest-one"); err == nil {
		t.Fatal("want an error when no fingerprint worker is wired")
	}
	// Reading the worklist needs no worker: an unhashed library simply has none.
	if groups, err := lib.ListContentDuplicates(false); err != nil || len(groups) != 0 {
		t.Fatalf("groups = %#v, err = %v, want an empty worklist", groups, err)
	}
}

// TestTrashSnapshotCarriesRetention verifies the recycle-bin read model: the
// retention travels with the rows so the UI can render "N days left".
func TestTrashSnapshotCarriesRetention(t *testing.T) {
	lib, vr := newFacade(t)
	vr.all[0].DeletedAt = 1000
	vr.all[0].DeleteReason = video.TrashReasonUser
	lib.SetTrashRetention(func() int { return 30 })

	snapshot, err := lib.ListTrash()
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.RetentionDays != 30 {
		t.Errorf("retention = %d, want 30", snapshot.RetentionDays)
	}
	if len(snapshot.Videos) != 1 || snapshot.Videos[0].ID != 10 {
		t.Fatalf("videos = %+v, want video 10", snapshot.Videos)
	}
}

// TestTrashRetentionClampsInvalidValues keeps a broken preference from silently
// turning into a one-day policy.
func TestTrashRetentionClampsInvalidValues(t *testing.T) {
	lib, _ := newFacade(t)
	for _, days := range []int{0, -5, MaxTrashRetentionDays + 1} {
		lib.SetTrashRetention(func() int { return days })
		if got := lib.TrashRetentionDays(); got != DefaultTrashRetentionDays {
			t.Errorf("retention(%d) = %d, want default %d", days, got, DefaultTrashRetentionDays)
		}
	}
	lib.SetTrashRetention(func() int { return 30 })
	if got := lib.TrashRetentionDays(); got != 30 {
		t.Errorf("valid retention = %d, want 30", got)
	}
}

// TestPurgeExpiredTrashOnlyRemovesPastTheRetention pins the boundary and proves
// the purge hard-deletes what it removes.
func TestPurgeExpiredTrashOnlyRemovesPastTheRetention(t *testing.T) {
	lib, vr := newFacade(t)
	const day = int64(24 * 60 * 60 * 1000)
	lib.now = func() int64 { return 100 * day }
	lib.SetTrashRetention(func() int { return 14 })
	vr.all[0].DeletedAt = 87 * day // exactly 13 days old: kept
	vr.all[0].DeleteReason = video.TrashReasonUser
	vr.all[1].DeletedAt = 80 * day // 20 days old: purged
	vr.all[1].DeleteReason = video.TrashReasonMissing

	purged, err := lib.PurgeExpiredTrash()
	if err != nil {
		t.Fatalf("purge: %v", err)
	}
	if purged != 1 {
		t.Errorf("purged = %d, want 1", purged)
	}
	if _, err := vr.GetAny(20); !errors.Is(err, video.ErrNotFound) {
		t.Errorf("expired row still present: %v", err)
	}
	if _, err := vr.GetAny(10); err != nil {
		t.Errorf("row inside retention was removed: %v", err)
	}
}

// TestEmptyTrashPurgesEverythingAndReportsCount covers the explicit action.
func TestEmptyTrashPurgesEverythingAndReportsCount(t *testing.T) {
	lib, vr := newFacade(t)
	vr.all[0].DeletedAt = 1000
	vr.all[1].DeletedAt = 2000
	count, err := lib.EmptyTrash()
	if err != nil {
		t.Fatalf("empty: %v", err)
	}
	if count != 2 {
		t.Errorf("count = %d, want 2", count)
	}
	trash, err := lib.ListTrash()
	if err != nil {
		t.Fatal(err)
	}
	if len(trash.Videos) != 0 {
		t.Errorf("trash still has %d rows", len(trash.Videos))
	}
}

// TestSearchVideosMatchesScrapedTitlesAndProjectsDisplayFields pins the
// 【番号】译名 read model: the list carries both title halves, and a keyword
// matching the code, original title or translation finds the favorite even
// though its file name says nothing about it.
func TestSearchVideosMatchesScrapedTitlesAndProjectsDisplayFields(t *testing.T) {
	db, err := sql.Open(database.DriverName, "file:"+filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if _, err := database.Migrate(db); err != nil {
		t.Fatal(err)
	}

	discard := slog.New(slog.NewTextHandler(io.Discard, nil))
	vr := video.NewSQLiteRepository(db)
	lib := New(video.NewService(vr, nil, t.TempDir(), discard, nil), discard)
	javRepo := jav.NewSQLiteRepository(db)
	svc := jav.NewService(javRepo, vr, nil, "", nil, discard, 1)
	t.Cleanup(svc.Close)
	lib.SetJavService(svc)

	create := func(name string, createdAt int64) *video.Video {
		t.Helper()
		v := &video.Video{
			Path:      filepath.Join(t.TempDir(), name),
			FileName:  name,
			Status:    video.StatusAvailable,
			CreatedAt: createdAt,
			UpdatedAt: createdAt,
		}
		if err := vr.Create(v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	scraped := create("a.mp4", 10)
	if err := javRepo.PrepareTask(scraped.ID, false); err != nil {
		t.Fatal(err)
	}
	if err := javRepo.SaveSuccess(scraped.ID, jav.Metadata{Code: "IPX-633", Title: "となりの人妻"}, "filename", 2); err != nil {
		t.Fatal(err)
	}
	if err := javRepo.SetTaskStatus(scraped.ID, "", jav.StatusSucceeded, "", "", nil); err != nil {
		t.Fatal(err)
	}
	if err := javRepo.SetTitleTranslation(scraped.ID, "邻家的人妻", ""); err != nil {
		t.Fatal(err)
	}
	unscraped := create("b.mp4", 20)

	list, err := lib.ListVideos()
	if err != nil {
		t.Fatal(err)
	}
	byID := map[int64]video.Video{}
	for _, v := range list {
		byID[v.ID] = v
	}
	if got := byID[scraped.ID]; got.JavTitle != "となりの人妻" || got.JavTitleZh != "邻家的人妻" || got.JavCode != "IPX-633" {
		t.Errorf("scraped projection = %+v", got)
	}
	if got := byID[unscraped.ID]; got.JavTitle != "" || got.JavTitleZh != "" {
		t.Errorf("unscraped projection = %+v, want empty titles", got)
	}

	for _, keyword := range []string{"邻家", "ipx-633", "人妻"} {
		got, err := lib.SearchVideos(keyword)
		if err != nil {
			t.Fatalf("search %q: %v", keyword, err)
		}
		if len(got) != 1 || got[0].ID != scraped.ID {
			t.Fatalf("search %q = %+v, want only the scraped favorite", keyword, got)
		}
		if got[0].JavTitleZh != "邻家的人妻" {
			t.Errorf("search %q forgot the translation: %+v", keyword, got[0])
		}
	}

	// A file-name match still works and is not duplicated by the scrape lookup.
	got, err := lib.SearchVideos("a.mp4")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != scraped.ID {
		t.Fatalf("file-name search = %+v, want one non-duplicated row", got)
	}
}

// The subtitle pipeline receives the same scraped metadata the UI shows, so
// the proofreading LLM can resolve names, studios, series and genre vocabulary.
func TestSubtitleSourceCarriesScrapedFilmMetadata(t *testing.T) {
	dir := t.TempDir()
	db, err := sql.Open(database.DriverName, "file:"+filepath.Join(dir, "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if _, err := database.Migrate(db); err != nil {
		t.Fatal(err)
	}
	discard := slog.New(slog.NewTextHandler(io.Discard, nil))
	vr := video.NewSQLiteRepository(db)
	lib := New(video.NewService(vr, nil, dir, discard, nil), discard)
	javRepo := jav.NewSQLiteRepository(db)
	svc := jav.NewService(javRepo, vr, nil, "", nil, discard, 1)
	t.Cleanup(svc.Close)
	lib.SetJavService(svc)

	v := &video.Video{
		Path: filepath.Join(dir, "MIDA-345.mp4"), FileName: "MIDA-345.mp4",
		Title: "用户标题", Status: video.StatusAvailable, CreatedAt: 1, UpdatedAt: 1,
	}
	if err := vr.Create(v); err != nil {
		t.Fatal(err)
	}
	if err := vr.UpdateInfo(v.ID, "用户标题", ""); err != nil {
		t.Fatal(err)
	}
	release := int64(1735689600)
	if err := javRepo.PrepareTask(v.ID, false); err != nil {
		t.Fatal(err)
	}
	if err := javRepo.SaveSuccess(v.ID, jav.Metadata{
		Code: "MIDA-345", Title: "オリジナル作品", Studio: "MOODYZ", Series: "系列名",
		ReleaseUnix: &release, Actors: []string{"演员甲", "演员乙"}, Tags: []string{"剧情", "单体"},
	}, "filename", 1); err != nil {
		t.Fatal(err)
	}
	if err := javRepo.SetTaskStatus(v.ID, "", jav.StatusSucceeded, "", "", nil); err != nil {
		t.Fatal(err)
	}
	if err := javRepo.SetTitleTranslation(v.ID, "中文译名", ""); err != nil {
		t.Fatal(err)
	}

	src, err := lib.SubtitleSourceLookup()(v.ID)
	if err != nil {
		t.Fatal(err)
	}
	if src.Code != "MIDA-345" || src.Title != "用户标题" || src.OriginalTitle != "オリジナル作品" || src.TitleZh != "中文译名" {
		t.Errorf("titles/code = %+v", src)
	}
	if src.Studio != "MOODYZ" || src.Series != "系列名" || src.ReleaseUnix != release {
		t.Errorf("studio/series/release = %+v", src)
	}
	if !reflect.DeepEqual(src.Actors, []string{"演员乙", "演员甲"}) || !reflect.DeepEqual(src.Tags, []string{"剧情", "单体"}) {
		t.Errorf("actors/tags = %v / %v", src.Actors, src.Tags)
	}
}

// Every read path that hands the UI a Video carries the Chinese subtitle
// projection, so cards can show the 中文字幕 badge without a per-card query.
func TestVideoReadModelCarriesSubtitleAvailability(t *testing.T) {
	dir := t.TempDir()
	db, err := sql.Open(database.DriverName, "file:"+filepath.Join(dir, "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if _, err := database.Migrate(db); err != nil {
		t.Fatal(err)
	}
	discard := slog.New(slog.NewTextHandler(io.Discard, nil))
	vr := &memVideoRepo{all: []video.Video{
		{ID: 1, Path: filepath.Join(dir, "zh.mp4"), FileName: "zh.mp4", Status: video.StatusAvailable},
		{ID: 2, Path: filepath.Join(dir, "ja.mp4"), FileName: "ja.mp4", Status: video.StatusAvailable},
		{ID: 3, Path: filepath.Join(dir, "none.mp4"), FileName: "none.mp4", Status: video.StatusAvailable},
	}}
	lib := New(video.NewService(vr, nil, dir, discard, nil), discard)
	store := subtitle.NewStore(db)
	if err := store.Finish(1, subtitle.FinishResult{Status: subtitle.StatusReady, HasJA: true, HasZh: true}, 1); err != nil {
		t.Fatal(err)
	}
	if err := store.Finish(2, subtitle.FinishResult{Status: subtitle.StatusPartial, HasJA: true}, 1); err != nil {
		t.Fatal(err)
	}
	if err := store.MarkQueued(3, "ja", "model", 1); err != nil {
		t.Fatal(err)
	}
	lib.SetSubtitleService(subtitle.NewService(store, dir, "", nil, discard))

	list, err := lib.ListVideos()
	if err != nil {
		t.Fatal(err)
	}
	byID := map[int64]video.Video{}
	for _, v := range list {
		byID[v.ID] = v
	}
	if got := byID[1]; !got.HasZh {
		t.Errorf("video 1 hasZh = %v, want true", got.HasZh)
	}
	if got := byID[2]; got.HasZh {
		t.Errorf("video 2 hasZh = %v, want false for JA-only subtitle", got.HasZh)
	}
	if got := byID[3]; got.HasZh {
		t.Errorf("video 3 hasZh = %v, want false while queued", got.HasZh)
	}
	single, err := lib.Video(1)
	if err != nil {
		t.Fatal(err)
	}
	if !single.HasZh {
		t.Errorf("single video hasZh = %v, want true", single.HasZh)
	}
}
