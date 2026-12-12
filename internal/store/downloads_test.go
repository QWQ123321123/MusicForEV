package store

import (
	"context"
	"testing"

	"musicforev/internal/domain"
)

func TestDownloadRecordsRoundTrip(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer s.Close()

	rec := domain.DownloadRecord{
		TrackKey:      "plug:track1",
		SourceID:      "plug",
		ItemID:        "track1",
		Title:         "Night Rain",
		Artist:        "Aoi",
		Album:         "Quiet",
		DurationMS:    205_000,
		Quality:       domain.StreamQualityLossless,
		ActualQuality: "flac",
		Format:        "flac",
		Bitrate:       1411,
		FilePath:      `C:\Music\Aoi - Night Rain.flac`,
		FileSize:      42_000_000,
		Downloaded:    42_000_000,
		Total:         42_000_000,
		Status:        domain.DownloadCompleted,
		CreatedAt:     100,
		UpdatedAt:     200,
	}
	if err := s.UpsertDownload(ctx, rec); err != nil {
		t.Fatalf("UpsertDownload failed: %v", err)
	}

	got, ok, err := s.GetDownload(ctx, rec.TrackKey)
	if err != nil || !ok {
		t.Fatalf("GetDownload = (%+v, %v, %v)", got, ok, err)
	}
	if got.Title != rec.Title || got.FilePath != rec.FilePath || got.Quality != rec.Quality || got.Bitrate != rec.Bitrate {
		t.Fatalf("round trip mismatch: %+v", got)
	}

	rec.Status = domain.DownloadFailed
	rec.Error = "下载中断"
	rec.Downloaded = 0
	if err := s.UpsertDownload(ctx, rec); err != nil {
		t.Fatalf("UpsertDownload update failed: %v", err)
	}
	got, _, _ = s.GetDownload(ctx, rec.TrackKey)
	if got.Status != domain.DownloadFailed || got.Error != "下载中断" {
		t.Fatalf("upsert did not replace status: %+v", got)
	}

	other := rec
	other.TrackKey = "plug:track2"
	other.ItemID = "track2"
	other.Status = domain.DownloadQueued
	if err := s.UpsertDownload(ctx, other); err != nil {
		t.Fatalf("second UpsertDownload failed: %v", err)
	}
	list, err := s.ListDownloads(ctx)
	if err != nil || len(list) != 2 {
		t.Fatalf("ListDownloads = (%d, %v), want 2", len(list), err)
	}
	if list[0].TrackKey != other.TrackKey {
		t.Fatalf("queued record should sort first, got %+v", list)
	}

	if err := s.DeleteDownload(ctx, rec.TrackKey); err != nil {
		t.Fatalf("DeleteDownload failed: %v", err)
	}
	if _, ok, err := s.GetDownload(ctx, rec.TrackKey); err != nil || ok {
		t.Fatalf("deleted record still present (ok=%v err=%v)", ok, err)
	}
}

func TestDownloadStatusValidationRejectsUnknown(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer s.Close()
	if err := s.UpdateDownloadStatus(ctx, "plug:x", "weird", 0, 0, ""); err == nil {
		t.Fatal("unknown download status should be rejected")
	}
}
