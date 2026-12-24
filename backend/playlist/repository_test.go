package playlist

import (
	"database/sql"
	"errors"
	"strings"
	"testing"

	"muse-app/backend/database"
)

func openTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db, _, err := database.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open migrated database: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func insertVideo(t *testing.T, db *sql.DB, name string, deletedAt any) int64 {
	t.Helper()
	res, err := db.Exec(
		`INSERT INTO videos (path, file_name, file_size, created_at, updated_at, status, deleted_at)
		 VALUES (?, ?, 1, 1, 1, 'available', ?)`,
		`D:\videos\`+name, name, deletedAt,
	)
	if err != nil {
		t.Fatalf("insert video %s: %v", name, err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("video id: %v", err)
	}
	return id
}

func newTestService(t *testing.T) (*Service, *sql.DB) {
	t.Helper()
	db := openTestDB(t)
	return NewService(NewSQLiteRepository(db), nil), db
}

func TestServiceCreatesListsRenamesDeletesCustomPlaylist(t *testing.T) {
	svc, _ := newTestService(t)
	at := int64(100)
	svc.now = func() int64 { return at }

	created, err := svc.Create("  周末观影  ")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if created.ID <= 0 || created.Name != "周末观影" || created.BuiltIn || created.Count != 0 {
		t.Fatalf("created = %+v", created)
	}
	if created.CreatedAt != at || created.UpdatedAt != at {
		t.Errorf("timestamps = (%d,%d), want %d", created.CreatedAt, created.UpdatedAt, at)
	}

	at = 200
	renamed, err := svc.Rename(created.ID, "周末重看")
	if err != nil {
		t.Fatalf("rename: %v", err)
	}
	if renamed.Name != "周末重看" || renamed.UpdatedAt != 200 {
		t.Errorf("renamed = %+v", renamed)
	}

	list, err := svc.List()
	if err != nil || len(list) != 1 || list[0].Name != "周末重看" {
		t.Fatalf("list = %+v, err=%v", list, err)
	}

	if err := svc.Delete(created.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := svc.Get(created.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("get deleted playlist err = %v, want ErrNotFound", err)
	}
}

func TestServiceValidatesNames(t *testing.T) {
	svc, _ := newTestService(t)
	if _, err := svc.Create("周末观影"); err != nil {
		t.Fatalf("create: %v", err)
	}
	cases := []struct {
		name string
		raw  string
		want error
	}{
		{"empty", "   ", ErrNameEmpty},
		{"too long", strings.Repeat("片", MaxNameLength+1), ErrNameTooLong},
		{"builtin reserved", "稍后再看", ErrNameDuplicate},
		{"duplicate", " 周末观影 ", ErrNameDuplicate},
		{"duplicate ascii case", "MOVIE", ErrNameDuplicate},
	}
	if _, err := svc.Create("Movie"); err != nil {
		t.Fatalf("create movie: %v", err)
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := svc.Create(tc.raw); !errors.Is(err, tc.want) {
				t.Errorf("Create(%q) err = %v, want %v", tc.raw, err, tc.want)
			}
		})
	}
	if _, err := svc.Create(strings.Repeat("片", MaxNameLength)); err != nil {
		t.Errorf("exactly %d runes should be accepted: %v", MaxNameLength, err)
	}
}

func TestServiceProtectsBuiltInPlaylist(t *testing.T) {
	svc, _ := newTestService(t)
	if _, err := svc.Rename(WatchLaterID, "新名字"); !errors.Is(err, ErrBuiltIn) {
		t.Errorf("rename built-in err = %v, want ErrBuiltIn", err)
	}
	if err := svc.Delete(WatchLaterID); !errors.Is(err, ErrBuiltIn) {
		t.Errorf("delete built-in err = %v, want ErrBuiltIn", err)
	}
	if err := svc.AddVideos(WatchLaterID, []int64{1}); !errors.Is(err, ErrBuiltIn) {
		t.Errorf("add to built-in err = %v, want ErrBuiltIn", err)
	}
	if err := svc.RemoveVideos(WatchLaterID, []int64{1}); !errors.Is(err, ErrBuiltIn) {
		t.Errorf("remove from built-in err = %v, want ErrBuiltIn", err)
	}
}

func TestRepositoryMembershipOrderAndActiveFilter(t *testing.T) {
	svc, db := newTestService(t)
	first := insertVideo(t, db, "first.mp4", nil)
	second := insertVideo(t, db, "second.mp4", nil)

	now := int64(100)
	svc.now = func() int64 { return now }
	p, err := svc.Create("周末")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	now = 200
	if err := svc.AddVideos(p.ID, []int64{first}); err != nil {
		t.Fatalf("add first: %v", err)
	}
	now = 300
	if err := svc.AddVideos(p.ID, []int64{second}); err != nil {
		t.Fatalf("add second: %v", err)
	}
	ids, err := svc.VideoIDs(p.ID)
	if err != nil {
		t.Fatalf("video ids: %v", err)
	}
	if len(ids) != 2 || ids[0] != second || ids[1] != first {
		t.Fatalf("video ids = %v, want [%d %d] (newest first)", ids, second, first)
	}

	// A trashed favorite keeps its membership but disappears from reads/count.
	if _, err := db.Exec(`UPDATE videos SET deleted_at = 999 WHERE id = ?`, second); err != nil {
		t.Fatalf("trash video: %v", err)
	}
	ids, err = svc.VideoIDs(p.ID)
	if err != nil || len(ids) != 1 || ids[0] != first {
		t.Fatalf("video ids while trashed = %v, err=%v", ids, err)
	}
	got, err := svc.Get(p.ID)
	if err != nil || got.Count != 1 {
		t.Fatalf("count while trashed = %d, err=%v", got.Count, err)
	}

	// Restoring brings the same membership and original order back.
	if _, err := db.Exec(`UPDATE videos SET deleted_at = NULL WHERE id = ?`, second); err != nil {
		t.Fatalf("restore video: %v", err)
	}
	ids, _ = svc.VideoIDs(p.ID)
	if len(ids) != 2 || ids[0] != second {
		t.Fatalf("video ids after restore = %v", ids)
	}
}

func TestDuplicateMembershipKeepsOriginalOrder(t *testing.T) {
	svc, db := newTestService(t)
	first := insertVideo(t, db, "first.mp4", nil)
	second := insertVideo(t, db, "second.mp4", nil)
	now := int64(100)
	svc.now = func() int64 { return now }
	p, _ := svc.Create("周末")

	svc.now = func() int64 { return 100 }
	_ = svc.AddVideos(p.ID, []int64{first})
	svc.now = func() int64 { return 200 }
	_ = svc.AddVideos(p.ID, []int64{second})
	svc.now = func() int64 { return 300 }
	if err := svc.AddVideos(p.ID, []int64{first}); err != nil {
		t.Fatalf("re-add first: %v", err)
	}
	ids, _ := svc.VideoIDs(p.ID)
	if len(ids) != 2 || ids[0] != second || ids[1] != first {
		t.Fatalf("video ids after re-add = %v, want original order [%d %d]", ids, second, first)
	}
}

func TestDeletingPlaylistAndPermanentVideoOnlyDropAssociations(t *testing.T) {
	svc, db := newTestService(t)
	first := insertVideo(t, db, "first.mp4", nil)
	second := insertVideo(t, db, "second.mp4", nil)
	p, _ := svc.Create("周末")
	if err := svc.AddVideos(p.ID, []int64{first, second}); err != nil {
		t.Fatalf("add: %v", err)
	}

	if err := svc.Delete(p.ID); err != nil {
		t.Fatalf("delete playlist: %v", err)
	}
	var memberships int
	if err := db.QueryRow(`SELECT COUNT(*) FROM playlist_videos WHERE playlist_id = ?`, p.ID).Scan(&memberships); err != nil {
		t.Fatalf("count memberships: %v", err)
	}
	if memberships != 0 {
		t.Errorf("memberships after playlist delete = %d, want 0", memberships)
	}
	var videos int
	if err := db.QueryRow(`SELECT COUNT(*) FROM videos`).Scan(&videos); err != nil {
		t.Fatalf("count videos: %v", err)
	}
	if videos != 2 {
		t.Errorf("videos after playlist delete = %d, want 2 (library untouched)", videos)
	}

	// Permanent video deletion cleans memberships but keeps the playlist row.
	p2, _ := svc.Create("另一个片单")
	if err := svc.AddVideos(p2.ID, []int64{first, second}); err != nil {
		t.Fatalf("add p2: %v", err)
	}
	if err := svc.RemoveVideoFromAll(first); err != nil {
		t.Fatalf("remove video from all: %v", err)
	}
	ids, err := svc.VideoIDs(p2.ID)
	if err != nil || len(ids) != 1 || ids[0] != second {
		t.Fatalf("video ids after remove video from all = %v, err=%v", ids, err)
	}
	if _, err := svc.Get(p2.ID); err != nil {
		t.Fatalf("playlist should remain after video cleanup: %v", err)
	}
}

func TestPlaylistIDsForVideoInCreationOrder(t *testing.T) {
	svc, db := newTestService(t)
	videoID := insertVideo(t, db, "first.mp4", nil)
	now := int64(100)
	svc.now = func() int64 { return now }
	a, _ := svc.Create("甲")
	now = 200
	b, _ := svc.Create("乙")
	if err := svc.AddVideos(b.ID, []int64{videoID}); err != nil {
		t.Fatal(err)
	}
	if err := svc.AddVideos(a.ID, []int64{videoID}); err != nil {
		t.Fatal(err)
	}
	ids, err := svc.PlaylistIDsForVideo(videoID)
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 2 || ids[0] != a.ID || ids[1] != b.ID {
		t.Fatalf("playlist ids = %v, want [%d %d]", ids, a.ID, b.ID)
	}
}
