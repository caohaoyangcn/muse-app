package jav

import (
	"path/filepath"
	"reflect"
	"testing"

	"muse-app/backend/database"
	"muse-app/backend/video"
)

// ListCodes feeds the shared video read model, so it must return exactly the
// saved scrape results: a code is present only after a successful scrape and
// never for a video the user chose to skip.
func TestListCodesReturnsAuthoritativeResults(t *testing.T) {
	db, _, err := database.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open test database: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	repo := NewSQLiteRepository(db)
	videos := video.NewSQLiteRepository(db)
	create := func(name string) int64 {
		t.Helper()
		v := &video.Video{
			Path:      filepath.Join(t.TempDir(), name),
			FileName:  name,
			FileSize:  1,
			CreatedAt: 1,
			UpdatedAt: 1,
			Status:    video.StatusAvailable,
		}
		if err := videos.Create(v); err != nil {
			t.Fatalf("create favorite %q: %v", name, err)
		}
		if err := repo.PrepareTask(v.ID, false); err != nil {
			t.Fatalf("prepare task %q: %v", name, err)
		}
		return v.ID
	}

	scraped := create("a.mp4")
	if err := repo.SaveSuccess(scraped, Metadata{Code: "  IPX-633  "}, "filename", 2); err != nil {
		t.Fatalf("save success: %v", err)
	}
	unscraped := create("b.mp4")
	skipped := create("c.mp4")
	if err := repo.SaveSuccess(skipped, Metadata{Code: "ABW-180"}, "filename", 2); err != nil {
		t.Fatalf("save skipped code: %v", err)
	}
	if err := repo.SetOverride(skipped, OverrideSkip, ""); err != nil {
		t.Fatalf("skip video: %v", err)
	}

	codes, err := repo.ListCodes()
	if err != nil {
		t.Fatalf("list codes: %v", err)
	}
	if got := codes[scraped]; got != "IPX-633" {
		t.Errorf("scraped code = %q, want trimmed IPX-633", got)
	}
	if _, ok := codes[unscraped]; ok {
		t.Error("a video with no scrape result must not carry a code")
	}
	if _, ok := codes[skipped]; ok {
		t.Error("a skipped video must not carry a code")
	}
}

func TestListDetailsReturnsActiveScrapeRows(t *testing.T) {
	db, _, err := database.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open test database: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	repo := NewSQLiteRepository(db)
	videos := video.NewSQLiteRepository(db)
	create := func(name string) int64 {
		t.Helper()
		v := &video.Video{
			Path:      filepath.Join(t.TempDir(), name),
			FileName:  name,
			FileSize:  1,
			CreatedAt: 1,
			UpdatedAt: 1,
			Status:    video.StatusAvailable,
		}
		if err := videos.Create(v); err != nil {
			t.Fatalf("create favorite %q: %v", name, err)
		}
		return v.ID
	}

	scraped := create("ABW-180.mp4")
	if err := repo.PrepareTask(scraped, false); err != nil {
		t.Fatalf("prepare task: %v", err)
	}
	release := int64(1714521600)
	duration := 120
	uncensored := false
	if err := repo.SaveSuccess(scraped, Metadata{
		Code:         "ABW-180",
		Title:        "Original title",
		Studio:       "FALENO",
		Series:       "Series A",
		ReleaseUnix:  &release,
		DurationMin:  &duration,
		IsUncensored: &uncensored,
		Actors:       []string{"三上悠亜"},
		Tags:         []string{"剧情", "单体"},
		Provider:     "javbus",
	}, "filename", 2); err != nil {
		t.Fatalf("save scrape result: %v", err)
	}
	if err := repo.SetTaskStatus(scraped, "", StatusSucceeded, "", "", nil); err != nil {
		t.Fatalf("mark task succeeded: %v", err)
	}
	if err := repo.SetCover(scraped, CoverSucceeded); err != nil {
		t.Fatalf("mark cover succeeded: %v", err)
	}
	if err := repo.SetTitleTranslation(scraped, "中文译名", ""); err != nil {
		t.Fatalf("save translation: %v", err)
	}

	unscraped := create("no-detail.mp4")
	trashed := create("trashed.mp4")
	if err := repo.PrepareTask(trashed, false); err != nil {
		t.Fatalf("prepare trashed task: %v", err)
	}
	if err := repo.SaveSuccess(trashed, Metadata{Code: "SSS-001"}, "filename", 2); err != nil {
		t.Fatalf("save trashed result: %v", err)
	}
	if err := videos.Trash(trashed, video.TrashReasonUser, 1000); err != nil {
		t.Fatalf("trash favorite: %v", err)
	}

	details, err := repo.ListDetails()
	if err != nil {
		t.Fatalf("list details: %v", err)
	}
	if _, ok := details[unscraped]; ok {
		t.Error("a favorite without a scrape row must be absent")
	}
	if _, ok := details[trashed]; ok {
		t.Error("a trashed favorite must be absent")
	}
	d, ok := details[scraped]
	if !ok {
		t.Fatal("scraped favorite missing from details")
	}
	if d.Code != "ABW-180" || d.Studio != "FALENO" || d.Series != "Series A" {
		t.Errorf("identity fields = %#v", d)
	}
	if d.ReleaseUnix == nil || *d.ReleaseUnix != release {
		t.Errorf("release = %v, want %d", d.ReleaseUnix, release)
	}
	if d.DurationMin == nil || *d.DurationMin != duration {
		t.Errorf("duration = %v, want %d", d.DurationMin, duration)
	}
	if d.IsUncensored == nil || *d.IsUncensored != uncensored {
		t.Errorf("uncensored = %v, want %v", d.IsUncensored, uncensored)
	}
	if want := []string{"三上悠亜"}; !reflect.DeepEqual(d.Actors, want) {
		t.Errorf("actors = %v, want %v", d.Actors, want)
	}
	if want := []string{"剧情", "单体"}; !reflect.DeepEqual(d.Tags, want) {
		t.Errorf("tags = %v, want %v", d.Tags, want)
	}
	if d.ScrapeStatus != StatusSucceeded || d.CoverStatus != CoverSucceeded {
		t.Errorf("scrape/cover status = %q/%q", d.ScrapeStatus, d.CoverStatus)
	}
	if d.TitleZh != "中文译名" || d.TitleZhStatus != TitleZhSucceeded {
		t.Errorf("translation = %q/%q", d.TitleZh, d.TitleZhStatus)
	}
}

// TestListTagsProjectsScrapedGenres pins the tag projection the library filter
// reads: trashed favorites are excluded, blank/duplicate tags are dropped while
// the provider's order survives, and an override-mode skip still contributes
// its genres (skip only hides the card's code/title).
func TestListTagsProjectsScrapedGenres(t *testing.T) {
	db, _, err := database.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open test database: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	repo := NewSQLiteRepository(db)
	videos := video.NewSQLiteRepository(db)
	create := func(name string) int64 {
		t.Helper()
		v := &video.Video{
			Path:      filepath.Join(t.TempDir(), name),
			FileName:  name,
			FileSize:  1,
			CreatedAt: 1,
			UpdatedAt: 1,
			Status:    video.StatusAvailable,
		}
		if err := videos.Create(v); err != nil {
			t.Fatalf("create favorite %q: %v", name, err)
		}
		if err := repo.PrepareTask(v.ID, false); err != nil {
			t.Fatalf("prepare task %q: %v", name, err)
		}
		return v.ID
	}

	tagged := create("a.mp4")
	if err := repo.SaveSuccess(tagged, Metadata{
		Code: "IPX-633",
		Tags: []string{" Action ", "Action", "", "Drama"},
	}, "filename", 2); err != nil {
		t.Fatalf("save tags: %v", err)
	}
	skipped := create("b.mp4")
	if err := repo.SaveSuccess(skipped, Metadata{Code: "ABW-180", Tags: []string{"剧情"}}, "filename", 2); err != nil {
		t.Fatalf("save skipped tags: %v", err)
	}
	if err := repo.SetOverride(skipped, OverrideSkip, ""); err != nil {
		t.Fatalf("skip video: %v", err)
	}
	unscraped := create("c.mp4")
	trashed := create("d.mp4")
	if err := repo.SaveSuccess(trashed, Metadata{Code: "SSS-001", Tags: []string{"巨乳"}}, "filename", 2); err != nil {
		t.Fatalf("save trashed tags: %v", err)
	}
	if err := videos.Trash(trashed, video.TrashReasonUser, 1000); err != nil {
		t.Fatalf("trash: %v", err)
	}

	tags, err := repo.ListTags()
	if err != nil {
		t.Fatalf("list tags: %v", err)
	}
	if want := []string{"Action", "Drama"}; !reflect.DeepEqual(tags[tagged], want) {
		t.Errorf("tagged tags = %v, want %v", tags[tagged], want)
	}
	if want := []string{"剧情"}; !reflect.DeepEqual(tags[skipped], want) {
		t.Errorf("skipped tags = %v, want %v", tags[skipped], want)
	}
	if _, ok := tags[unscraped]; ok {
		t.Error("a video with no scrape result must not carry tags")
	}
	if _, ok := tags[trashed]; ok {
		t.Error("a trashed video must not contribute tags")
	}
}

// TestTrashedVideosAreHiddenFromJavReads pins the recycle-bin boundary for the
// scrape domain: a trashed favorite keeps its metadata for a restore, but must
// not appear in the task board, duplicate worklist, actor index or retry scan.
func TestTrashedVideosAreHiddenFromJavReads(t *testing.T) {
	db, _, err := database.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open test database: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	repo := NewSQLiteRepository(db)
	videos := video.NewSQLiteRepository(db)
	create := func(name string) *video.Video {
		t.Helper()
		v := &video.Video{
			Path:      filepath.Join(t.TempDir(), name),
			FileName:  name,
			FileSize:  1,
			CreatedAt: 1,
			UpdatedAt: 1,
			Status:    video.StatusAvailable,
		}
		if err := videos.Create(v); err != nil {
			t.Fatalf("create favorite %q: %v", name, err)
		}
		if err := repo.PrepareTask(v.ID, false); err != nil {
			t.Fatalf("prepare task %q: %v", name, err)
		}
		if err := repo.SaveSuccess(v.ID, Metadata{Code: "ABC-123", Actors: []string{"演员甲"}}, "filename", 2); err != nil {
			t.Fatalf("save success %q: %v", name, err)
		}
		return v
	}
	active := create("active.mp4")
	trashed := create("trashed.mp4")
	if err := videos.Trash(trashed.ID, video.TrashReasonUser, 1000); err != nil {
		t.Fatalf("trash: %v", err)
	}

	codes, err := repo.ListCodes()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := codes[trashed.ID]; ok {
		t.Error("trashed favorite still contributes a code")
	}
	if _, ok := codes[active.ID]; !ok {
		t.Error("active favorite lost its code")
	}

	overviews, err := repo.ListTaskOverviews()
	if err != nil {
		t.Fatal(err)
	}
	if len(overviews) != 1 || overviews[0].Video.ID != active.ID {
		t.Errorf("task overviews = %+v, want only the active video", overviews)
	}

	duplicates, err := repo.ListDuplicateCandidates()
	if err != nil {
		t.Fatal(err)
	}
	if len(duplicates) != 1 || duplicates[0].Video.ID != active.ID {
		t.Errorf("duplicate candidates = %+v, want only the active video", duplicates)
	}

	refs, err := repo.ListActorFilmRefs()
	if err != nil {
		t.Fatal(err)
	}
	if len(refs) != 1 || refs[0].VideoID != active.ID {
		t.Errorf("actor refs = %+v, want only the active video", refs)
	}

	ids, err := repo.VideoIDsByActorNames([]string{"演员甲"})
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 1 || ids[0] != active.ID {
		t.Errorf("actor videos = %v, want [%d]", ids, active.ID)
	}

	pending, err := repo.RecoverPending(1000)
	if err != nil {
		t.Fatal(err)
	}
	for _, task := range pending {
		if task.VideoID == trashed.ID {
			t.Errorf("trashed favorite is still in the retry scan: %+v", task)
		}
	}
}

// TestTitleTranslationStorage verifies the two 中文译名 columns and the bulk
// work list: only successfully scraped, non-trashed, untranslated works are
// candidates, and a re-scrape clears a translation that no longer matches.
func TestTitleTranslationStorage(t *testing.T) {
	db, _, err := database.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open test database: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	repo := NewSQLiteRepository(db)
	videos := video.NewSQLiteRepository(db)
	create := func(name, title, status string) int64 {
		t.Helper()
		v := &video.Video{
			Path:      filepath.Join(t.TempDir(), name),
			FileName:  name,
			FileSize:  1,
			CreatedAt: 1,
			UpdatedAt: 1,
			Status:    video.StatusAvailable,
		}
		if err := videos.Create(v); err != nil {
			t.Fatalf("create favorite %q: %v", name, err)
		}
		if err := repo.PrepareTask(v.ID, false); err != nil {
			t.Fatalf("prepare task %q: %v", name, err)
		}
		if err := repo.SaveSuccess(v.ID, Metadata{Code: "IPX-633", Title: title}, "filename", 2); err != nil {
			t.Fatalf("save success %q: %v", name, err)
		}
		if err := repo.SetTaskStatus(v.ID, "", status, "", "", nil); err != nil {
			t.Fatalf("set task status %q: %v", name, err)
		}
		return v.ID
	}

	untranslated := create("a.mp4", "元タイトル A", StatusSucceeded)
	translated := create("b.mp4", "元タイトル B", StatusSucceeded)
	if err := repo.SetTitleTranslationVersion(translated, "乙的中文名", "v-old", ""); err != nil {
		t.Fatalf("save translation: %v", err)
	}
	_ = create("c.mp4", "元タイトル C", StatusFailed)
	trashed := create("d.mp4", "元タイトル D", StatusSucceeded)
	if _, err := db.Exec(`UPDATE videos SET deleted_at = 1 WHERE id = ?`, trashed); err != nil {
		t.Fatalf("trash favorite: %v", err)
	}
	emptyTitle := create("e.mp4", "   ", StatusSucceeded)

	candidates, err := repo.ListTitleTranslationCandidates()
	if err != nil {
		t.Fatalf("list candidates: %v", err)
	}
	if !reflect.DeepEqual(candidates, []int64{untranslated}) {
		t.Fatalf("candidates = %#v, want only the untranslated succeeded favorite", candidates)
	}
	// 重新翻译全部译名 works from a wider list: it includes rows that already
	// have a translation, while still skipping failed, trashed and titleless
	// rows.
	refreshable, err := repo.ListTitleRetranslationCandidates()
	if err != nil {
		t.Fatalf("list retranslation candidates: %v", err)
	}
	gotIDs := make([]int64, len(refreshable))
	for i := range refreshable {
		gotIDs[i] = refreshable[i].VideoID
	}
	if !reflect.DeepEqual(gotIDs, []int64{untranslated, translated}) {
		t.Fatalf("retranslation candidates = %#v, want every succeeded titled favorite", refreshable)
	}
	if refreshable[0].TitleZh != "" || refreshable[0].Version != "" {
		t.Fatalf("untranslated candidate = %+v, want no stored translation/version", refreshable[0])
	}
	if refreshable[1].TitleZh != "乙的中文名" || refreshable[1].Version != "v-old" {
		t.Fatalf("translated candidate = %+v, want the stored title and version", refreshable[1])
	}
	_ = emptyTitle

	// Success and failure columns are mutually exclusive, so a later success
	// clears an earlier failure message and vice versa.
	if err := repo.SetTitleTranslation(untranslated, "", "LLM 鉴权失败"); err != nil {
		t.Fatalf("save failure: %v", err)
	}
	d, err := repo.Get(untranslated)
	if err != nil {
		t.Fatalf("get failed detail: %v", err)
	}
	if d.TitleZh != "" || d.TitleZhError != "LLM 鉴权失败" || d.TitleZhStatus != TitleZhFailed {
		t.Fatalf("failed detail = (%q, %q, %q)", d.TitleZh, d.TitleZhError, d.TitleZhStatus)
	}
	if err := repo.SetTitleTranslation(untranslated, "甲的中文名", ""); err != nil {
		t.Fatalf("save late success: %v", err)
	}
	d, err = repo.Get(untranslated)
	if err != nil {
		t.Fatalf("get translated detail: %v", err)
	}
	if d.TitleZh != "甲的中文名" || d.TitleZhError != "" || d.TitleZhStatus != TitleZhSucceeded {
		t.Fatalf("translated detail = (%q, %q, %q)", d.TitleZh, d.TitleZhError, d.TitleZhStatus)
	}

	// A failed refresh keeps the previous translation and records the error:
	// 重新翻译 must not turn a readable title into a blank row.
	if err := repo.SetTitleTranslationFailure(translated, "LLM 请求过于频繁"); err != nil {
		t.Fatalf("save refresh failure: %v", err)
	}
	d, err = repo.Get(translated)
	if err != nil {
		t.Fatalf("get kept translation: %v", err)
	}
	if d.TitleZh != "乙的中文名" || d.TitleZhError != "LLM 请求过于频繁" || d.TitleZhStatus != TitleZhFailed {
		t.Fatalf("kept translation = (%q, %q, %q), want the old title plus the refresh error", d.TitleZh, d.TitleZhError, d.TitleZhStatus)
	}
	refreshable, err = repo.ListTitleRetranslationCandidates()
	if err != nil {
		t.Fatalf("list candidates after refresh failure: %v", err)
	}
	if got := refreshable[1].Version; got != "v-old" {
		t.Fatalf("version after a failed refresh = %q, want the kept translation's version", got)
	}
	if got := refreshable[1].TitleZhError; got != "LLM 请求过于频繁" {
		t.Fatalf("error after a failed refresh = %q, want it visible to the retry filter", got)
	}
	if err := repo.SetTitleTranslationVersion(translated, "乙的新译名", "v-new", ""); err != nil {
		t.Fatalf("save refreshed translation: %v", err)
	}
	d, err = repo.Get(translated)
	if err != nil {
		t.Fatalf("get refreshed translation: %v", err)
	}
	if d.TitleZh != "乙的新译名" || d.TitleZhError != "" || d.TitleZhStatus != TitleZhSucceeded {
		t.Fatalf("refreshed translation = (%q, %q, %q), want the error cleared", d.TitleZh, d.TitleZhError, d.TitleZhStatus)
	}
	refreshable, err = repo.ListTitleRetranslationCandidates()
	if err != nil {
		t.Fatalf("list candidates after refresh: %v", err)
	}
	if got := refreshable[1].Version; got != "v-new" {
		t.Fatalf("version after refresh = %q, want v-new", got)
	}

	// A forced re-scrape replaces the title, so the old translation is cleared.
	if err := repo.SaveSuccess(untranslated, Metadata{Code: "IPX-633", Title: "新しいタイトル"}, "filename", 3); err != nil {
		t.Fatalf("re-save success: %v", err)
	}
	d, err = repo.Get(untranslated)
	if err != nil {
		t.Fatalf("get re-scraped detail: %v", err)
	}
	if d.TitleZh != "" || d.TitleZhError != "" || d.TitleZhStatus != TitleZhNone {
		t.Fatalf("re-scraped translation = (%q, %q, %q), want none", d.TitleZh, d.TitleZhError, d.TitleZhStatus)
	}
	refreshable, err = repo.ListTitleRetranslationCandidates()
	if err != nil {
		t.Fatalf("list candidates after re-scrape: %v", err)
	}
	if got := refreshable[0].Version; got != "" {
		t.Fatalf("version after a re-scrape = %q, want it cleared with the stale title", got)
	}
}

// TestListTitlesAndSearchTitlesParams cover the read-model projections behind
// the 【番号】译名 card title: the original/translated pair, and the keyword
// search that lets a user find a card by either half even though the file name
// says nothing about it.
func TestListTitlesAndSearchTitlesParams(t *testing.T) {
	db, _, err := database.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open test database: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	repo := NewSQLiteRepository(db)
	videos := video.NewSQLiteRepository(db)
	create := func(name string) int64 {
		t.Helper()
		v := &video.Video{
			Path:      filepath.Join(t.TempDir(), name),
			FileName:  name,
			FileSize:  1,
			CreatedAt: 1,
			UpdatedAt: 1,
			Status:    video.StatusAvailable,
		}
		if err := videos.Create(v); err != nil {
			t.Fatalf("create favorite %q: %v", name, err)
		}
		if err := repo.PrepareTask(v.ID, false); err != nil {
			t.Fatalf("prepare task %q: %v", name, err)
		}
		return v.ID
	}

	translated := create("a.mp4")
	if err := repo.SaveSuccess(translated, Metadata{Code: "IPX-633", Title: "となりの人妻"}, "filename", 2); err != nil {
		t.Fatalf("save translated work: %v", err)
	}
	if err := repo.SetTitleTranslation(translated, "邻家的人妻", ""); err != nil {
		t.Fatalf("save translation: %v", err)
	}

	untranslated := create("b.mp4")
	if err := repo.SaveSuccess(untranslated, Metadata{Code: "ABW-180", Title: "あの娘"}, "filename", 2); err != nil {
		t.Fatalf("save untranslated work: %v", err)
	}
	// A failed task still has a scraped title; the read model keeps it so the
	// original title stands in until a later translation succeeds.
	if err := repo.SetTaskStatus(untranslated, "", StatusFailed, "", "", nil); err != nil {
		t.Fatalf("fail task: %v", err)
	}

	unscraped := create("c.mp4")
	skipped := create("d.mp4")
	if err := repo.SaveSuccess(skipped, Metadata{Code: "SSIS-001", Title: "スキップ"}, "filename", 2); err != nil {
		t.Fatalf("save skipped work: %v", err)
	}
	if err := repo.SetOverride(skipped, OverrideSkip, ""); err != nil {
		t.Fatalf("skip work: %v", err)
	}
	trashed := create("e.mp4")
	if err := repo.SaveSuccess(trashed, Metadata{Code: "TRASH-1", Title: "ゴミ"}, "filename", 2); err != nil {
		t.Fatalf("save trashed work: %v", err)
	}
	if err := videos.Trash(trashed, video.TrashReasonUser, 1000); err != nil {
		t.Fatalf("trash favorite: %v", err)
	}

	titles, err := repo.ListTitles()
	if err != nil {
		t.Fatalf("list titles: %v", err)
	}
	if got := titles[translated]; got.Title != "となりの人妻" || got.TitleZh != "邻家的人妻" {
		t.Errorf("translated pair = %+v", got)
	}
	if got := titles[untranslated]; got.Title != "あの娘" || got.TitleZh != "" {
		t.Errorf("untranslated pair = %+v", got)
	}
	if _, ok := titles[unscraped]; ok {
		t.Error("an unscraped favorite must not carry a scraped title")
	}
	if _, ok := titles[skipped]; ok {
		t.Error("a skipped favorite must not carry a scraped title")
	}
	if _, ok := titles[trashed]; ok {
		t.Error("a trashed favorite must not carry a scraped title")
	}

	for _, tc := range []struct {
		name    string
		keyword string
		want    []int64
	}{
		{name: "translation", keyword: "邻家", want: []int64{translated}},
		{name: "original title", keyword: "あの娘", want: []int64{untranslated}},
		{name: "code is case-insensitive", keyword: "ipx-633", want: []int64{translated}},
		{name: "code", keyword: "ABW", want: []int64{untranslated}},
		{name: "skipped and trashed are excluded", keyword: "SSIS", want: []int64{}},
		{name: "wildcards are literal", keyword: "%", want: []int64{}},
		{name: "blank", keyword: "   ", want: []int64{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := repo.SearchTitleIDs(tc.keyword)
			if err != nil {
				t.Fatalf("search: %v", err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("SearchTitleIDs(%q) = %#v, want %#v", tc.keyword, got, tc.want)
			}
		})
	}
}
