package domain

import "testing"

func TestTrackExtraMetaParsesAlbumAndArtists(t *testing.T) {
	tr := Track{
		ExtraJSON: `{"albumId":"al-1","albumArtist":"Aoi","artists":[{"id":"ar-1","name":"Aoi"},{"id":"","name":"Aoi"},{"id":"ar-2"}]}`,
	}
	if got := tr.AlbumID(); got != "al-1" {
		t.Fatalf("AlbumID = %q", got)
	}
	if got := tr.AlbumArtistName(); got != "Aoi" {
		t.Fatalf("AlbumArtistName = %q", got)
	}
	refs := tr.ArtistRefs()
	if len(refs) != 2 {
		t.Fatalf("ArtistRefs = %+v, want 2 deduped refs", refs)
	}
	if refs[0].ID != "ar-1" || refs[0].Name != "Aoi" || refs[1].ID != "ar-2" {
		t.Fatalf("unexpected refs: %+v", refs)
	}
}

func TestTrackExtraMetaToleratesMissingOrInvalidJSON(t *testing.T) {
	for _, raw := range []string{"", "{}", "not json", `{"album":{"id":"a","name":"Album"}}`} {
		tr := Track{ExtraJSON: raw}
		_ = tr.AlbumID()
		_ = tr.AlbumArtistName()
		_ = tr.ArtistRefs()
	}
	if got := (Track{ExtraJSON: `{"album":{"id":"a","name":"Album Name"}}`}).AlbumArtistName(); got != "Album Name" {
		t.Fatalf("album fallback name = %q", got)
	}
}

func TestSettingsNormalizeStreamQualityAndDownloadDir(t *testing.T) {
	in := DefaultSettings()
	in.StreamQuality = "ultra"
	in.DownloadDir = "  D:\\Music\\EV  "
	got, warnings := in.Normalize()
	if got.StreamQuality != DefaultStreamQuality {
		t.Fatalf("quality = %q, want default", got.StreamQuality)
	}
	if got.DownloadDir != `D:\Music\EV` {
		t.Fatalf("download dir = %q", got.DownloadDir)
	}
	found := false
	for _, warning := range warnings {
		if warning == "在线音质设置无效，已回退为较高音质" {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing quality warning: %v", warnings)
	}

	empty := DefaultSettings()
	empty.SchemaVersion = SettingsSchemaVersion
	got, warnings = empty.Normalize()
	if got.StreamQuality != DefaultStreamQuality || len(warnings) != 0 {
		t.Fatalf("empty quality should default silently, got %q warnings=%v", got.StreamQuality, warnings)
	}
}
