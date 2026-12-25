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

func TestVideoPreviewRepositoryList(t *testing.T) {
	repo := newTestRepo(t)
	first := sampleVideo(`D:\Videos\preview-a.mp4`)
	second := sampleVideo(`D:\Videos\preview-b.mp4`)
	for _, v := range []*Video{first, second} {
		if err := repo.Create(v); err != nil {
			t.Fatalf("create video: %v", err)
		}
	}
	rows := []*VideoPreview{
		{VideoID: second.ID, MediaPath: previewRelativePath(second.ID), Bytes: 200, Status: PreviewStatusReady, UpdatedAt: 20},
		{VideoID: first.ID, Status: PreviewStatusFailed, Error: "boom", UpdatedAt: 10},
	}
	for _, row := range rows {
		if ok, err := repo.SaveVideoPreview(row); err != nil || !ok {
			t.Fatalf("save preview = %v, %v; want true", ok, err)
		}
	}
	listed, err := repo.ListVideoPreviews()
	if err != nil {
		t.Fatalf("list previews: %v", err)
	}
	if len(listed) != 2 {
		t.Fatalf("listed %d rows, want 2", len(listed))
	}
	if listed[0].VideoID != first.ID || listed[0].Status != PreviewStatusFailed || listed[0].Error != "boom" {
		t.Errorf("first row = %+v, want failed row for video %d", listed[0], first.ID)
	}
	if listed[1].VideoID != second.ID || listed[1].Status != PreviewStatusReady || listed[1].Bytes != 200 {
		t.Errorf("second row = %+v, want ready row for video %d", listed[1], second.ID)
	}
}
