package plugin

import (
	"context"
	"errors"
	"strings"

	"github.com/dop251/goja"

	"musicforev/internal/domain"
	"musicforev/internal/plugin/mygocompat"
	"musicforev/internal/source"
)

const myGoSearchPageSize = 20

type myGoArtist struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	ImageURL string `json:"imageUrl"`
}

type myGoAlbum struct {
	ID       string       `json:"id"`
	Name     string       `json:"name"`
	ImageURL string       `json:"imageUrl"`
	Artists  []myGoArtist `json:"artists"`
}

type myGoTrack struct {
	ID          string       `json:"id"`
	Name        string       `json:"name"`
	Artists     []myGoArtist `json:"artists"`
	Album       myGoAlbum    `json:"album"`
	Duration    int64        `json:"duration"`
	ImageURL    string       `json:"imageUrl"`
	URL         string       `json:"url"`
	Unavailable bool         `json:"unavailable"`
}

type myGoCollection struct {
	ID       string       `json:"id"`
	Name     string       `json:"name"`
	ImageURL string       `json:"imageUrl"`
	Artists  []myGoArtist `json:"artists"`
	Subtitle string       `json:"subtitle"`
}

type myGoBrowseSection struct {
	Title     string           `json:"title"`
	Tracks    []myGoTrack      `json:"tracks"`
	Albums    []myGoCollection `json:"albums"`
	Artists   []myGoCollection `json:"artists"`
	Playlists []myGoCollection `json:"playlists"`
	MorePage  string           `json:"morePage"`
	PageTitle string           `json:"pageTitle"`
}

type myGoBrowse struct {
	Title    string              `json:"title"`
	Subtitle string              `json:"subtitle"`
	Sections []myGoBrowseSection `json:"sections"`
}

func (i *Instance) isMyGo() bool { return i.manifest.Runtime == domain.PluginRuntimeMyGoMusic }

func (i *Instance) installMyGoBindings(rt *goja.Runtime) error {
	host := rt.Get("host").ToObject(rt)
	_ = host.Set("setting", func(key string) goja.Value {
		for _, field := range i.manifest.Settings {
			if field.Key != key {
				continue
			}
			if field.Type == domain.SettingSecret {
				if i.secrets == nil {
					return goja.Null()
				}
				value, ok, err := i.secrets.Get(key)
				if err != nil {
					panic(rt.NewGoError(err))
				}
				if !ok {
					return goja.Null()
				}
				return rt.ToValue(value)
			}
			return rt.ToValue(i.settingsSnapshot()[key])
		}
		return rt.ToValue("")
	})
	storage := host.Get("storage").ToObject(rt)
	_ = storage.Set("remove", storage.Get("delete"))
	crypto := rt.NewObject()
	_ = crypto.Set("md5", func() {
		panic(rt.NewGoError(errors.New("当前宿主安全策略不允许 MD5；该 MyGo Music 插件的认证方式不受支持")))
	})
	_ = host.Set("crypto", crypto)
	return mygocompat.InstallFetch(rt, func(request goja.Value) (goja.Value, error) {
		return i.hostFetch(rt, request)
	})
}

func myGoArtistsName(items []myGoArtist) string {
	names := make([]string, 0, len(items))
	for _, artist := range items {
		if name := strings.TrimSpace(artist.Name); name != "" {
			names = append(names, name)
		}
	}
	return strings.Join(names, ", ")
}

func myGoTrackDTO(track myGoTrack) rawTrackDTO {
	cover := track.ImageURL
	if cover == "" {
		cover = track.Album.ImageURL
	}
	return rawTrackDTO{
		ItemID:     track.ID,
		Title:      track.Name,
		Artist:     myGoArtistsName(track.Artists),
		Album:      track.Album.Name,
		DurationMS: track.Duration,
		CoverURL:   cover,
	}
}

func myGoCollectionDTO(item myGoCollection, kind domain.CatalogKind) domain.CatalogCollection {
	subtitle := item.Subtitle
	if subtitle == "" {
		subtitle = myGoArtistsName(item.Artists)
	}
	return domain.CatalogCollection{
		ID:       item.ID,
		Kind:     kind,
		Title:    item.Name,
		Subtitle: subtitle,
		CoverURL: item.ImageURL,
	}
}

func myGoKind(kind domain.CatalogKind) string {
	switch kind {
	case domain.CatalogAlbum:
		return "albums"
	case domain.CatalogArtist:
		return "artists"
	case domain.CatalogPlaylist:
		return "playlists"
	default:
		return "tracks"
	}
}

func (i *Instance) browseMyGo(ctx context.Context, cursor, section string) (domain.BrowsePage, error) {
	var (
		raw any
		err error
	)
	if cursor == "" && section == "" {
		raw, err = i.callHook(ctx, "home")
		if err != nil && strings.Contains(err.Error(), "未实现 home") {
			raw, err = i.callHook(ctx, "browse", map[string]any{"page": ""})
		}
	} else {
		page := section
		if page == "" {
			page = cursor
		}
		raw, err = i.callHook(ctx, "browse", map[string]any{"page": page})
	}
	if err != nil {
		return domain.BrowsePage{}, err
	}
	var dto myGoBrowse
	if raw != nil {
		if err := decodeExported(raw, &dto); err != nil {
			return domain.BrowsePage{}, err
		}
	}
	out := domain.BrowsePage{SourceID: i.manifest.ID, Section: section, Title: dto.Title}
	var tracks []rawTrackDTO
	for _, sec := range dto.Sections {
		id := sec.MorePage
		if id == "" {
			id = sec.PageTitle
		}
		if id != "" && sec.Title != "" {
			out.Sections = append(out.Sections, domain.CatalogSection{ID: id, Title: sec.Title})
		}
		for _, track := range sec.Tracks {
			tracks = append(tracks, myGoTrackDTO(track))
		}
		for _, item := range sec.Albums {
			out.Collections = append(out.Collections, myGoCollectionDTO(item, domain.CatalogAlbum))
		}
		for _, item := range sec.Artists {
			out.Collections = append(out.Collections, myGoCollectionDTO(item, domain.CatalogArtist))
		}
		for _, item := range sec.Playlists {
			out.Collections = append(out.Collections, myGoCollectionDTO(item, domain.CatalogPlaylist))
		}
	}
	out.Tracks = i.toDomainTracks(tracks)
	return out, nil
}

func (i *Instance) searchMyGo(ctx context.Context, query string, kind domain.CatalogKind, page int) (source.SearchPage, error) {
	offset := (page - 1) * myGoSearchPageSize
	raw, err := i.callHook(ctx, "search", map[string]any{"query": query, "kind": myGoKind(kind), "offset": offset})
	if err != nil {
		return source.SearchPage{}, err
	}
	var dto struct {
		Tracks    []myGoTrack      `json:"tracks"`
		Albums    []myGoCollection `json:"albums"`
		Artists   []myGoCollection `json:"artists"`
		Playlists []myGoCollection `json:"playlists"`
		More      bool             `json:"more"`
	}
	if raw != nil {
		if err := decodeExported(raw, &dto); err != nil {
			return source.SearchPage{}, err
		}
	}
	out := source.SearchPage{HasMore: dto.More}
	var tracks []rawTrackDTO
	for _, track := range dto.Tracks {
		tracks = append(tracks, myGoTrackDTO(track))
	}
	out.Tracks = i.toDomainTracks(tracks)
	var collections []myGoCollection
	switch kind {
	case domain.CatalogAlbum:
		collections = dto.Albums
	case domain.CatalogArtist:
		collections = dto.Artists
	case domain.CatalogPlaylist:
		collections = dto.Playlists
	}
	for _, item := range collections {
		out.Collections = append(out.Collections, myGoCollectionDTO(item, kind))
	}
	return out, nil
}

func (i *Instance) collectionMyGo(ctx context.Context, kind domain.CatalogKind, id string, page int) (domain.CollectionPage, error) {
	hook := myGoKind(kind)
	if hook == "tracks" {
		return domain.CollectionPage{}, errors.New("MyGo Music 兼容模式不支持单曲集合")
	}
	raw, err := i.callHook(ctx, hook[:len(hook)-1], map[string]any{"id": id})
	if err != nil {
		return domain.CollectionPage{}, err
	}
	var dto struct {
		Album    myGoCollection `json:"album"`
		Artist   myGoCollection `json:"artist"`
		Playlist myGoCollection `json:"playlist"`
		Tracks   []myGoTrack    `json:"tracks"`
	}
	if raw != nil {
		if err := decodeExported(raw, &dto); err != nil {
			return domain.CollectionPage{}, err
		}
	}
	item := dto.Album
	if kind == domain.CatalogArtist {
		item = dto.Artist
	} else if kind == domain.CatalogPlaylist {
		item = dto.Playlist
	}
	out := domain.CollectionPage{Collection: myGoCollectionDTO(item, kind), Page: page}
	out.Collection.SourceID = i.manifest.ID
	if out.Collection.ID == "" {
		out.Collection.ID = id
	}
	var tracks []rawTrackDTO
	for _, track := range dto.Tracks {
		tracks = append(tracks, myGoTrackDTO(track))
	}
	out.Tracks = i.toDomainTracks(tracks)
	return out, nil
}

func (i *Instance) streamMyGo(ctx context.Context, track domain.Track, quality string) ([]domain.StreamCandidate, error) {
	raw, err := i.callHook(ctx, "stream", map[string]any{"id": track.ItemID, "quality": quality})
	if err != nil || raw == nil {
		return nil, err
	}
	var dto struct {
		URL     string            `json:"url"`
		Type    string            `json:"type"`
		Quality string            `json:"quality"`
		BitRate int               `json:"bitRate"`
		Size    int64             `json:"size"`
		Gain    float64           `json:"gain"`
		Headers map[string]string `json:"headers"`
	}
	if err := decodeExported(raw, &dto); err != nil {
		return nil, err
	}
	if strings.TrimSpace(dto.URL) == "" {
		return nil, nil
	}
	return []domain.StreamCandidate{{
		URL: dto.URL, Format: dto.Type, Quality: dto.Quality, Bitrate: dto.BitRate,
		SizeBytes: dto.Size, ReplayGain: dto.Gain, Headers: dto.Headers,
	}}, nil
}

func (i *Instance) lyricsMyGo(ctx context.Context, track domain.Track) (*source.LyricPayload, error) {
	raw, err := i.callHook(ctx, "lyrics", map[string]any{"id": track.ItemID})
	if err != nil || raw == nil {
		return nil, err
	}
	var dto struct {
		LRC         string `json:"lrc"`
		Translation string `json:"translation"`
		Lines       []struct {
			Start       int64  `json:"start"`
			End         int64  `json:"end"`
			Text        string `json:"text"`
			Translation string `json:"translation"`
			Words       []struct {
				Start int64  `json:"start"`
				End   int64  `json:"end"`
				Text  string `json:"text"`
			} `json:"words"`
		} `json:"lines"`
	}
	if err := decodeExported(raw, &dto); err != nil {
		return nil, err
	}
	payload := &source.LyricPayload{
		SourceID: i.manifest.ID, SourceName: i.manifest.Name,
		Title: track.Title, Artist: track.Artist,
		RawLRC: dto.LRC, TranslationLRC: dto.Translation,
	}
	for _, line := range dto.Lines {
		out := domain.LyricLine{StartMS: line.Start, EndMS: line.End, Text: line.Text, Translation: line.Translation}
		for _, word := range line.Words {
			out.Words = append(out.Words, domain.LyricWord{StartMS: word.Start, EndMS: word.End, Text: word.Text})
		}
		if len(out.Words) > 0 {
			payload.Format = domain.LyricFormatWords
		}
		payload.Lines = append(payload.Lines, out)
	}
	if len(payload.Lines) == 0 && strings.TrimSpace(payload.RawLRC) == "" {
		return nil, nil
	}
	return payload, nil
}
