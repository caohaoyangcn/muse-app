package video

import (
	"errors"
	"testing"
)

func TestVideoPreviewRepositoryUpsertAndDelete(t *testing.T) {
	repo := newTestRepo(t)
	v := sampleVideo(`D:\Videos\preview.mp4`)
	if err := repo.Create(v); err != nil {
		t.Fatalf("create video: %v", err)
	}

	if _, err := repo.GetVideoPreview(v.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing preview row err = %v, want ErrNotFound", err)
	}

	ready := &VideoPreview{
		VideoID:     v.ID,
		MediaPath:   previewRelativePath(v.ID),
		SourceSize:  1234,
		SourceMtime: 5678,
		Bytes:       400,
		Status:      PreviewStatusReady,
		UpdatedAt:   100,
	}
	if ok, err := repo.SaveVideoPreview(ready); err != nil || !ok {
		t.Fatalf("save ready = %v, %v; want true", ok, err)
	}
	got, err := repo.GetVideoPreview(v.ID)
	if err != nil {
		t.Fatalf("get preview: %v", err)
	}
	if got.MediaPath != ready.MediaPath || got.SourceSize != 1234 || got.SourceMtime != 5678 ||
		got.Bytes != 400 || got.Status != PreviewStatusReady || got.UpdatedAt != 100 {
		t.Errorf("got %+v, want %+v", got, ready)
	}

	// A later failed run replaces the ready row in place.
	failed := &VideoPreview{
		VideoID:     v.ID,
		SourceSize:  1234,
		SourceMtime: 5678,
		Status:      PreviewStatusFailed,
		Error:       "boom",
		UpdatedAt:   200,
	}
	if ok, err := repo.SaveVideoPreview(failed); err != nil || !ok {
		t.Fatalf("save failed = %v, %v; want true", ok, err)
	}
	got, err = repo.GetVideoPreview(v.ID)
	if err != nil {
		t.Fatalf("get failed preview: %v", err)
	}
	if got.Status != PreviewStatusFailed || got.MediaPath != "" || got.Error != "boom" || got.UpdatedAt != 200 {
		t.Errorf("got %+v, want the failed row", got)
	}

	// A row for a video that no longer exists is refused rather than orphaned.
	orphan := &VideoPreview{VideoID: v.ID + 99, MediaPath: "previews/pv-100.mp4", Status: PreviewStatusReady, UpdatedAt: 1}
	if ok, err := repo.SaveVideoPreview(orphan); err != nil || ok {
		t.Errorf("save for missing video = %v, %v; want false", ok, err)
	}

	// Permanent delete removes the preview row in the same transaction.
	if err := repo.Delete(v.ID); err != nil {
		t.Fatalf("delete video: %v", err)
	}
	if _, err := repo.GetVideoPreview(v.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("preview row after delete err = %v, want ErrNotFound", err)
	}
}
