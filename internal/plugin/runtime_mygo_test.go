package plugin

import (
	"testing"

	"musicforev/internal/domain"
)

func TestMyGoTrackDTOCarriesAlbumAndArtistIDs(t *testing.T) {
	dto := myGoTrackDTO(myGoTrack{
		ID:   "t1",
		Name: "Night Rain",
		Artists: []myGoArtist{
			{ID: "ar-a", Name: "Aoi"},
			{ID: "ar-b", Name: "Sora"},
		},
		Album: myGoAlbum{
			ID:      "al-1",
			Name:    "Quiet",
			Artists: []myGoArtist{{ID: "ar-a", Name: "Aoi"}},
		},
		Duration: 205_000,
	})
	if dto.AlbumArtist != "Aoi" {
		t.Fatalf("AlbumArtist = %q", dto.AlbumArtist)
	}
	inst := &Instance{manifest: domain.PluginManifest{ID: "plug"}}
	tracks := inst.toDomainTracks([]rawTrackDTO{dto})
	if len(tracks) != 1 {
		t.Fatalf("tracks = %d", len(tracks))
	}
	tr := tracks[0]
	if tr.AlbumID() != "al-1" {
		t.Fatalf("AlbumID = %q, extra=%s", tr.AlbumID(), tr.ExtraJSON)
	}
	refs := tr.ArtistRefs()
	if len(refs) != 2 || refs[0].ID != "ar-a" || refs[1].ID != "ar-b" {
		t.Fatalf("ArtistRefs = %+v", refs)
	}
	if tr.AlbumArtistName() != "Aoi" {
		t.Fatalf("AlbumArtistName = %q", tr.AlbumArtistName())
	}
}

func TestMyGoImageURLFillsSizeTemplate(t *testing.T) {
	cases := []struct{ in, want string }{
		{"https://imge.kugou.com/soft/collection/{size}/20260930/a.jpg", "https://imge.kugou.com/soft/collection/400/20260930/a.jpg"},
		{"https://cdn.example.com/covers/%7Bsize%7D/a.jpg", "https://cdn.example.com/covers/400/a.jpg"},
		{"https://cdn.example.com/covers/static.jpg", "https://cdn.example.com/covers/static.jpg"},
		{"https://p1.music.126.net/abc/cover.jpg", "https://p1.music.126.net/abc/cover.jpg?param=400y400"},
		{"https://p1.music.126.net/abc/cover.jpg?foo=bar", "https://p1.music.126.net/abc/cover.jpg?foo=bar&param=400y400"},
		{"https://p1.music.126.net/abc/cover.jpg?param=100y100", "https://p1.music.126.net/abc/cover.jpg?param=100y100"},
		{"https://notmusic.126.net/abc/cover.jpg", "https://notmusic.126.net/abc/cover.jpg"},
		{"  ", ""},
	}
	for _, tc := range cases {
		if got := myGoImageURL(tc.in); got != tc.want {
			t.Fatalf("myGoImageURL(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	// Track covers fall back to the album image, and both are templated.
	tr := myGoTrackDTO(myGoTrack{Album: myGoAlbum{ImageURL: "https://cdn.example.com/{size}/album.jpg"}})
	if tr.CoverURL != "https://cdn.example.com/400/album.jpg" {
		t.Fatalf("track cover = %q", tr.CoverURL)
	}
	direct := myGoTrackDTO(myGoTrack{ImageURL: "https://cdn.example.com/{size}/track.jpg", Album: myGoAlbum{ImageURL: "https://cdn.example.com/{size}/album.jpg"}})
	if direct.CoverURL != "https://cdn.example.com/400/track.jpg" {
		t.Fatalf("direct track cover = %q", direct.CoverURL)
	}

	col := myGoCollectionDTO("plug", myGoCollection{ID: "1", Name: "Quiet", ImageURL: "https://cdn.example.com/{size}/col.jpg"}, domain.CatalogAlbum)
	if col.CoverURL != "https://cdn.example.com/400/col.jpg" {
		t.Fatalf("collection cover = %q", col.CoverURL)
	}
}
