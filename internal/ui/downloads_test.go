package ui

import (
	"testing"

	"musicforev/internal/domain"
)

func TestSettingsExposesQualityAndDownloadControls(t *testing.T) {
	var actions []domain.Action
	rec := domain.DownloadRecord{
		TrackKey:   "plug:1",
		SourceID:   "plug",
		ItemID:     "1",
		Title:      "Night Rain",
		Artist:     "Aoi",
		Status:     domain.DownloadDownloading,
		Downloaded: 512,
		Total:      1024,
	}
	_, _, tt := newTestShellWithMedia(domain.Snapshot{
		Section:  domain.NavSettings,
		Settings: domain.DefaultSettings(),
		Storage: domain.StorageInfo{
			DownloadDir: `D:\Music\MusicForEV`,
		},
		Downloads:     []domain.DownloadRecord{rec},
		DownloadByKey: map[domain.TrackKey]domain.DownloadRecord{rec.TrackKey: rec},
	}, nil, func(a domain.Action) { actions = append(actions, a) })
	tt.SetSize(1180, 1250)
	tt.Frame()
	selectSettingsTab(t, tt, "下载与缓存")

	for _, want := range []string{"在线音质与下载", "下载目录", "更改目录", "Night Rain", "取消"} {
		if !tt.HasText(want) {
			t.Fatalf("settings page missing %q: %q", want, tt.Texts())
		}
	}
	if err := tt.Click("无损"); err != nil {
		t.Fatalf("click lossless quality failed: %v", err)
	}
	if err := tt.Click("更改下载目录"); err != nil {
		t.Fatalf("click pick download dir failed: %v", err)
	}
	if err := tt.Click("取消下载 Night Rain"); err != nil {
		t.Fatalf("click cancel download failed: %v", err)
	}

	seen := map[domain.ActionKind]domain.Action{}
	for _, a := range actions {
		seen[a.Kind] = a
	}
	if a := seen[domain.ActionSetStreamQuality]; a.StringValue != string(domain.StreamQualityLossless) {
		t.Fatalf("quality action = %+v", a)
	}
	if _, ok := seen[domain.ActionPickDownloadDir]; !ok {
		t.Fatalf("missing pick download dir action: %+v", actions)
	}
	if a := seen[domain.ActionCancelDownload]; a.TrackKey != rec.TrackKey {
		t.Fatalf("cancel action = %+v", a)
	}
}

func TestInspectorAlbumArtistLinksAndDownload(t *testing.T) {
	tr := domain.Track{
		Key:        "plug:1",
		SourceID:   "plug",
		ItemID:     "1",
		Title:      "Night Rain",
		Artist:     "Aoi",
		Album:      "Quiet",
		DurationMS: 205_000,
		Available:  true,
		ExtraJSON:  `{"albumId":"al-1","artists":[{"id":"ar-a","name":"Aoi"}]}`,
	}
	var actions []domain.Action
	_, _, tt := newTestShellWithMedia(domain.Snapshot{
		Section:       domain.NavLibrary,
		Settings:      domain.DefaultSettings(),
		LibraryTracks: []domain.Track{tr},
		TrackMeta: map[domain.TrackKey]domain.TrackUserSummary{
			tr.Key: {InLibrary: true},
		},
		InspectedKey: tr.Key,
	}, nil, func(a domain.Action) { actions = append(actions, a) })
	tt.Frame()

	for _, want := range []string{"专辑", "Quiet", "Aoi", "下载"} {
		if !tt.HasText(want) {
			t.Fatalf("inspector missing %q: %q", want, tt.Texts())
		}
	}
	if err := tt.Click("打开专辑 Quiet"); err != nil {
		t.Fatalf("click album link failed: %v", err)
	}
	if err := tt.Click("打开艺人 Aoi"); err != nil {
		t.Fatalf("click artist link failed: %v", err)
	}
	if err := tt.Click("下载 Night Rain"); err != nil {
		t.Fatalf("click download failed: %v", err)
	}

	seen := map[domain.ActionKind]domain.Action{}
	for _, a := range actions {
		seen[a.Kind] = a
	}
	var album *domain.CatalogCollection
	var artist *domain.CatalogCollection
	for _, a := range actions {
		if a.Kind != domain.ActionOpenCollection || a.Collection == nil {
			continue
		}
		switch a.Collection.Kind {
		case domain.CatalogAlbum:
			album = a.Collection
		case domain.CatalogArtist:
			artist = a.Collection
		}
	}
	if album == nil || album.ID != "al-1" || album.Title != "Quiet" {
		t.Fatalf("album action = %+v", album)
	}
	if artist == nil || artist.ID != "ar-a" || artist.Title != "Aoi" {
		t.Fatalf("artist action = %+v", artist)
	}
	if dl := seen[domain.ActionDownloadTrack]; dl.Track == nil || dl.Track.Key != tr.Key {
		t.Fatalf("download action = %+v", dl)
	}
}

func TestInspectorLocalAlbumArtistFocusLibrary(t *testing.T) {
	tr := domain.Track{
		Key:        "local:1",
		SourceID:   "local",
		ItemID:     "1",
		Title:      "Night Rain",
		Artist:     "Aoi",
		Album:      "Quiet",
		DurationMS: 205_000,
		Available:  true,
	}
	var actions []domain.Action
	_, _, tt := newTestShellWithMedia(domain.Snapshot{
		Section:       domain.NavLibrary,
		Settings:      domain.DefaultSettings(),
		LibraryTracks: []domain.Track{tr},
		TrackMeta: map[domain.TrackKey]domain.TrackUserSummary{
			tr.Key: {InLibrary: true},
		},
		InspectedKey: tr.Key,
	}, nil, func(a domain.Action) { actions = append(actions, a) })
	tt.Frame()

	if tt.HasText("下载 Night Rain") {
		t.Fatal("local tracks should not offer download")
	}
	if err := tt.Click("筛选专辑 Quiet"); err != nil {
		t.Fatalf("click local album link failed: %v", err)
	}
	if err := tt.Click("筛选艺人 Aoi"); err != nil {
		t.Fatalf("click local artist link failed: %v", err)
	}
	var album, artist *domain.Action
	for i := range actions {
		a := actions[i]
		if a.Kind != domain.ActionFocusLibrary {
			continue
		}
		switch a.CatalogKind {
		case domain.CatalogAlbum:
			album = &a
		case domain.CatalogArtist:
			artist = &a
		}
	}
	if album == nil || album.StringValue != "Quiet" {
		t.Fatalf("album focus action = %+v", album)
	}
	if artist == nil || artist.StringValue != "Aoi" {
		t.Fatalf("artist focus action = %+v", artist)
	}
}

func TestLibraryExactAlbumArtistFilterChips(t *testing.T) {
	var actions []domain.Action
	_, _, tt := newTestShellWithMedia(domain.Snapshot{
		Section:  domain.NavLibrary,
		Settings: domain.DefaultSettings(),
		LibraryFilter: domain.LibraryFilter{
			Album:  "Quiet",
			Artist: "Aoi",
		},
	}, nil, func(a domain.Action) { actions = append(actions, a) })
	tt.Frame()

	if !tt.HasText("专辑：Quiet") || !tt.HasText("艺人：Aoi") {
		t.Fatalf("missing exact filter chips: %q", tt.Texts())
	}
	if err := tt.Click("专辑：Quiet"); err != nil {
		t.Fatalf("click album chip failed: %v", err)
	}
	if err := tt.Click("艺人：Aoi"); err != nil {
		t.Fatalf("click artist chip failed: %v", err)
	}

	var albumCleared, artistCleared bool
	for _, a := range actions {
		if a.Kind != domain.ActionSetLibraryFilter || a.LibraryFilter == nil {
			continue
		}
		if a.LibraryFilter.Album == "" {
			albumCleared = true
		}
		if a.LibraryFilter.Artist == "" {
			artistCleared = true
		}
	}
	if !albumCleared || !artistCleared {
		t.Fatalf("filter clear actions missing: %+v", actions)
	}
}

func TestLibraryRowOffersDownloadForOnlineTracks(t *testing.T) {
	online := domain.Track{
		Key: "plug:1", SourceID: "plug", ItemID: "1",
		Title: "Night Rain", Artist: "Aoi", Album: "Quiet",
		DurationMS: 205_000, Available: true,
	}
	local := domain.Track{
		Key: "local:1", SourceID: "local", ItemID: "1",
		Title: "Morning Sun", Artist: "Aoi", Available: true,
	}
	var actions []domain.Action
	_, _, tt := newTestShellWithMedia(domain.Snapshot{
		Section:       domain.NavLibrary,
		Settings:      domain.DefaultSettings(),
		LibraryTracks: []domain.Track{online, local},
	}, nil, func(a domain.Action) { actions = append(actions, a) })
	tt.Frame()

	if err := tt.RightClick("Morning Sun"); err != nil {
		t.Fatal(err)
	}
	for _, item := range tt.Menu() {
		if item == "下载" {
			t.Fatal("local library row should not offer download")
		}
	}
	tt.CloseMenu()
	if err := tt.RightClick("Night Rain"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("下载"); err != nil {
		t.Fatal(err)
	}
	// Clicking the row's download button also hovers that row, which arms a
	// speculative stream prepare; only the download action must be asserted here.
	var downloads []domain.Action
	for _, a := range actions {
		if a.Kind == domain.ActionDownloadTrack {
			downloads = append(downloads, a)
		}
	}
	if len(downloads) != 1 || downloads[0].Track == nil || downloads[0].Track.Key != online.Key {
		t.Fatalf("download action = %+v", downloads)
	}
}

func TestCollectionPageIsGlobalAndDownloads(t *testing.T) {
	tracks := []domain.Track{
		{Key: "plug:1", SourceID: "plug", ItemID: "1", Title: "Night Rain", Artist: "Aoi", Album: "Quiet", DurationMS: 205_000, Available: true},
		{Key: "plug:2", SourceID: "plug", ItemID: "2", Title: "Morning Sun", Artist: "Aoi", Album: "Quiet", DurationMS: 190_000, Available: true},
	}
	page := &domain.CollectionPage{
		Collection: domain.CatalogCollection{
			SourceID: "plug",
			ID:       "al-1",
			Kind:     domain.CatalogAlbum,
			Title:    "Quiet",
		},
		Tracks: tracks,
	}
	var actions []domain.Action
	// The collection is opened from the Library inspector, so it must render
	// globally even when the active section is not Discover.
	_, _, tt := newTestShellWithMedia(domain.Snapshot{
		Section:  domain.NavLibrary,
		Settings: domain.DefaultSettings(),
		Discover: domain.DiscoverState{Collection: page},
	}, nil, func(a domain.Action) { actions = append(actions, a) })
	tt.SetSize(1180, 1600)
	tt.Frame()

	for _, want := range []string{"专辑 · plug", "Quiet", "Night Rain", "Morning Sun", "← 返回", "下载全部"} {
		if !tt.HasText(want) {
			t.Fatalf("collection page missing %q: %q", want, tt.Texts())
		}
	}

	if err := tt.Click("下载 Night Rain"); err != nil {
		t.Fatalf("click row download failed: %v", err)
	}
	if err := tt.Click("下载全部"); err != nil {
		t.Fatalf("click download all failed: %v", err)
	}
	if err := tt.Click("← 返回"); err != nil {
		t.Fatalf("click back failed: %v", err)
	}

	var batch *domain.Action
	var single *domain.Action
	var closed bool
	for i := range actions {
		a := actions[i]
		switch a.Kind {
		case domain.ActionDownloadTracks:
			batch = &a
		case domain.ActionDownloadTrack:
			single = &a
		case domain.ActionCloseCollection:
			closed = true
		}
	}
	if single == nil || single.Track == nil || single.Track.Key != tracks[0].Key {
		t.Fatalf("row download action = %+v", single)
	}
	if batch == nil || len(batch.Tracks) != len(tracks) || batch.Tracks[1].Key != tracks[1].Key {
		t.Fatalf("download all action = %+v", batch)
	}
	if !closed {
		t.Fatalf("back did not dispatch close collection: %+v", actions)
	}
}

func TestCollectionPendingShowsRetry(t *testing.T) {
	req := &domain.CatalogCollection{
		SourceID: "plug",
		ID:       "ar-a",
		Kind:     domain.CatalogArtist,
		Title:    "Aoi",
	}
	var actions []domain.Action
	_, _, tt := newTestShellWithMedia(domain.Snapshot{
		Section:  domain.NavSettings,
		Settings: domain.DefaultSettings(),
		Discover: domain.DiscoverState{
			CollectionReq:   req,
			CollectionError: "网络请求失败",
		},
	}, nil, func(a domain.Action) { actions = append(actions, a) })
	tt.SetSize(1180, 1200)
	tt.Frame()

	for _, want := range []string{"艺人 · plug", "Aoi", "网络请求失败", "重试加载"} {
		if !tt.HasText(want) {
			t.Fatalf("pending collection missing %q: %q", want, tt.Texts())
		}
	}
	if err := tt.Click("重试加载"); err != nil {
		t.Fatalf("click retry failed: %v", err)
	}
	var retry *domain.Action
	for i := range actions {
		if actions[i].Kind == domain.ActionOpenCollection {
			retry = &actions[i]
		}
	}
	if retry == nil || retry.Collection == nil || retry.Collection.ID != req.ID || retry.Collection.Kind != req.Kind {
		t.Fatalf("retry action = %+v", retry)
	}
}
