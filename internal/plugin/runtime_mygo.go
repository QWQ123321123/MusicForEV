package plugin

import (
	"context"
	"crypto/aes"
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/dop251/goja"
	qrcode "github.com/skip2/go-qrcode"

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

const (
	maxPluginTimers    = 64
	maxTimerDelay      = 30 * time.Minute
	maxLocaleFileBytes = 256 * 1024
)

var headerPlaceholderRe = regexp.MustCompile(`\{(setting|storage):([a-zA-Z0-9._-]+)\}`)

func (i *Instance) isMyGo() bool { return i.manifest.Runtime == domain.PluginRuntimeMyGoMusic }

func (i *Instance) installMyGoBindings(rt *goja.Runtime) error {
	if err := mygocompat.InstallWebGlobals(rt); err != nil {
		return err
	}
	if err := i.installTimerBindings(rt); err != nil {
		return err
	}

	host := rt.Get("host").ToObject(rt)
	_ = host.Set("platform", runtime.GOOS)
	_ = host.Set("arch", runtime.GOARCH)
	_ = host.Set("dir", i.dir)
	_ = host.Set("dataDir", i.dataDir)
	_ = host.Set("language", func() string { return "zh-CN" })

	localeMap := i.loadPluginLocales()
	_ = host.Set("t", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) == 0 || goja.IsUndefined(call.Arguments[0]) || goja.IsNull(call.Arguments[0]) {
			return rt.ToValue("")
		}
		key := call.Arguments[0].String()
		tmpl := key
		if translated, ok := localeMap[key]; ok && translated != "" {
			tmpl = translated
		}
		if len(call.Arguments) > 1 && !goja.IsUndefined(call.Arguments[1]) && !goja.IsNull(call.Arguments[1]) {
			if obj := call.Arguments[1].ToObject(rt); obj != nil {
				for _, k := range obj.Keys() {
					v := obj.Get(k)
					if v == nil || goja.IsUndefined(v) {
						continue
					}
					tmpl = strings.ReplaceAll(tmpl, "{"+k+"}", v.String())
				}
			}
		}
		return rt.ToValue(tmpl)
	})

	_ = host.Set("removeDataDir", func(name string) {
		trimmed := strings.TrimSpace(name)
		if trimmed == "" {
			return
		}
		target, err := ResolveContainedPath(i.dataDir, trimmed)
		if err != nil {
			panic(rt.NewGoError(err))
		}
		_ = os.RemoveAll(target)
	})

	_ = host.Set("setting", func(key string) goja.Value {
		return i.readMyGoSetting(rt, key)
	})

	// MyGo Music host.storage preserves JSON-serializable values (strings, objects, arrays, numbers, booleans).
	storage := rt.NewObject()
	_ = storage.Set("get", func(key string) goja.Value {
		if i.kv == nil || key == "" {
			return goja.Null()
		}
		raw, ok, err := i.kv.GetPluginKV(i.hookCtx(), i.manifest.ID, key)
		if err != nil {
			panic(rt.NewGoError(err))
		}
		if !ok {
			return goja.Null()
		}
		var parsed any
		if json.Unmarshal([]byte(raw), &parsed) == nil {
			return rt.ToValue(parsed)
		}
		return rt.ToValue(raw)
	})
	_ = storage.Set("set", func(key string, value goja.Value) {
		if i.kv == nil {
			panic(rt.NewGoError(errors.New("plugin storage unavailable")))
		}
		if value == nil || goja.IsUndefined(value) || goja.IsNull(value) {
			if err := i.kv.DeletePluginKV(i.hookCtx(), i.manifest.ID, key); err != nil {
				panic(rt.NewGoError(err))
			}
			return
		}
		encoded, err := json.Marshal(value.Export())
		if err != nil {
			panic(rt.NewGoError(fmt.Errorf("host.storage.set 序列化失败：%w", err)))
		}
		if err := i.kv.SetPluginKV(i.hookCtx(), i.manifest.ID, key, string(encoded), i.kvQuota); err != nil {
			panic(rt.NewGoError(err))
		}
	})
	delStorage := func(key string) {
		if i.kv == nil || key == "" {
			return
		}
		if err := i.kv.DeletePluginKV(i.hookCtx(), i.manifest.ID, key); err != nil {
			panic(rt.NewGoError(err))
		}
	}
	_ = storage.Set("delete", delStorage)
	_ = storage.Set("remove", delStorage)
	_ = host.Set("storage", storage)

	cryptoObj := rt.NewObject()
	_ = cryptoObj.Set("md5", func(text string) string {
		sum := md5.Sum([]byte(text))
		return hex.EncodeToString(sum[:])
	})
	_ = cryptoObj.Set("sha256", func(text string) string {
		sum := sha256.Sum256([]byte(text))
		return hex.EncodeToString(sum[:])
	})
	_ = cryptoObj.Set("aesEcbEncrypt", func(key, text string) string {
		out, err := aesECBEncryptHex([]byte(key), []byte(text))
		if err != nil {
			panic(rt.NewGoError(err))
		}
		return out
	})
	_ = host.Set("crypto", cryptoObj)

	_ = host.Set("spawn", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) == 0 {
			panic(rt.NewTypeError("host.spawn requires a command"))
		}
		command := call.Arguments[0].String()
		var args []string
		if len(call.Arguments) > 1 && !goja.IsUndefined(call.Arguments[1]) && !goja.IsNull(call.Arguments[1]) {
			if exported, ok := call.Arguments[1].Export().([]any); ok {
				args = make([]string, len(exported))
				for idx, a := range exported {
					args[idx] = fmt.Sprint(a)
				}
			} else if strList, ok := call.Arguments[1].Export().([]string); ok {
				args = append([]string(nil), strList...)
			} else {
				panic(rt.NewTypeError("host.spawn args must be an array of strings"))
			}
		}
		proc, err := i.procs.Spawn(command, args)
		if err != nil {
			panic(rt.NewGoError(err))
		}
		return i.wrapProcessHandle(rt, proc)
	})

	_ = host.Set("signInPrompt", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) == 0 || goja.IsUndefined(call.Arguments[0]) || goja.IsNull(call.Arguments[0]) {
			return goja.Undefined()
		}
		var prompt struct {
			QR   string `json:"qr"`
			Text string `json:"text"`
		}
		_ = decodeExported(call.Arguments[0].Export(), &prompt)
		if i.onAuthPrompt != nil {
			qrContent := strings.TrimSpace(prompt.QR)
			var matrix [][]bool
			if qrContent != "" && len(qrContent) <= 1024 {
				if code, qerr := qrcode.New(qrContent, qrcode.Medium); qerr == nil {
					code.DisableBorder = false
					matrix = code.Bitmap()
				}
			}
			i.onAuthPrompt(i.manifest.ID, domain.PluginAuthSession{
				PluginID: i.manifest.ID,
				Status:   domain.AuthPending,
				QRText:   qrContent,
				QRMatrix: matrix,
				Message:  strings.TrimSpace(prompt.Text),
			})
		}
		return goja.Undefined()
	})

	return mygocompat.InstallFetch(rt, func(request goja.Value) (goja.Value, error) {
		return i.hostFetch(rt, request)
	})
}

func (i *Instance) readMyGoSetting(rt *goja.Runtime, key string) goja.Value {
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
}

func (i *Instance) installTimerBindings(rt *goja.Runtime) error {
	if err := rt.Set("setTimeout", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) == 0 {
			return rt.ToValue(0)
		}
		fn, ok := goja.AssertFunction(call.Arguments[0])
		if !ok {
			return rt.ToValue(0)
		}
		var delay time.Duration
		if len(call.Arguments) > 1 && !goja.IsUndefined(call.Arguments[1]) && !goja.IsNull(call.Arguments[1]) {
			ms := call.Arguments[1].ToInteger()
			if ms > 0 {
				delay = time.Duration(ms) * time.Millisecond
			}
		}
		if delay > maxTimerDelay {
			delay = maxTimerDelay
		}
		var extraArgs []goja.Value
		if len(call.Arguments) > 2 {
			extraArgs = append([]goja.Value(nil), call.Arguments[2:]...)
		}

		i.timersMu.Lock()
		if len(i.timers) >= maxPluginTimers {
			i.timersMu.Unlock()
			panic(rt.NewGoError(errors.New("插件定时器数量超过上限")))
		}
		i.nextTimerID++
		id := i.nextTimerID
		var timer *time.Timer
		timer = time.AfterFunc(delay, func() {
			i.timersMu.Lock()
			if cur, exists := i.timers[id]; !exists || cur != timer {
				i.timersMu.Unlock()
				return
			}
			delete(i.timers, id)
			i.timersMu.Unlock()
			i.postEvent(func() {
				_, _ = fn(goja.Undefined(), extraArgs...)
			})
		})
		i.timers[id] = timer
		i.timersMu.Unlock()
		return rt.ToValue(id)
	}); err != nil {
		return err
	}
	return rt.Set("clearTimeout", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) == 0 || goja.IsUndefined(call.Arguments[0]) || goja.IsNull(call.Arguments[0]) {
			return goja.Undefined()
		}
		id := call.Arguments[0].ToInteger()
		i.timersMu.Lock()
		if t, ok := i.timers[id]; ok {
			t.Stop()
			delete(i.timers, id)
		}
		i.timersMu.Unlock()
		return goja.Undefined()
	})
}

func (i *Instance) wrapProcessHandle(rt *goja.Runtime, proc *managedProcess) *goja.Object {
	obj := rt.NewObject()
	_ = obj.Set("pid", proc.PID())
	_ = obj.Set("write", func(text string) {
		if err := proc.Write(text); err != nil {
			panic(rt.NewGoError(err))
		}
	})
	_ = obj.Set("closeStdin", func() {
		proc.CloseStdin()
	})
	_ = obj.Set("kill", func() {
		proc.Kill()
	})
	_ = obj.Set("errorOutput", func() string {
		return proc.ErrorOutput()
	})
	_ = obj.Set("readLine", func() goja.Value {
		promise, resolve, _ := rt.NewPromise()
		go func() {
			select {
			case line, ok := <-proc.lines:
				i.postEvent(func() {
					if !ok || line.eof {
						_ = resolve(goja.Null())
						return
					}
					_ = resolve(rt.ToValue(line.text))
				})
			case <-i.stopCh:
			}
		}()
		return rt.ToValue(promise)
	})
	_ = obj.Set("wait", func() goja.Value {
		promise, resolve, _ := rt.NewPromise()
		go func() {
			select {
			case <-proc.waitDone:
				code := proc.ExitCode()
				i.postEvent(func() {
					_ = resolve(rt.ToValue(code))
				})
			case <-i.stopCh:
			}
		}()
		return rt.ToValue(promise)
	})
	return obj
}

func (i *Instance) loadPluginLocales() map[string]string {
	for _, rel := range []string{"locales/zh-CN.json", "locales/zh.json", "locales/zh-Hans.json"} {
		full, err := ResolveContainedPath(i.dir, rel)
		if err != nil {
			continue
		}
		f, err := os.Open(full)
		if err != nil {
			continue
		}
		raw, rerr := readBoundedAll(f, maxLocaleFileBytes)
		_ = f.Close()
		if rerr != nil {
			continue
		}
		var m map[string]string
		if json.Unmarshal(raw, &m) == nil && len(m) > 0 {
			return m
		}
	}
	return nil
}

func aesECBEncryptHex(key, plaintext []byte) (string, error) {
	if len(key) != 16 && len(key) != 24 && len(key) != 32 {
		return "", fmt.Errorf("aesEcbEncrypt 密钥长度必须为 16/24/32 字节（收到 %d）", len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	bs := block.BlockSize()
	padLen := bs - (len(plaintext) % bs)
	padded := make([]byte, len(plaintext)+padLen)
	copy(padded, plaintext)
	for idx := len(plaintext); idx < len(padded); idx++ {
		padded[idx] = byte(padLen)
	}
	out := make([]byte, len(padded))
	for off := 0; off < len(padded); off += bs {
		block.Encrypt(out[off:off+bs], padded[off:off+bs])
	}
	return hex.EncodeToString(out), nil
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

func (i *Instance) myGoAccountLabel(ctx context.Context) string {
	raw, err := i.callHook(ctx, "account")
	if err != nil || raw == nil {
		return ""
	}
	var dto struct {
		Name string `json:"name"`
		ID   string `json:"id"`
	}
	if decodeExported(raw, &dto) != nil {
		return ""
	}
	if strings.TrimSpace(dto.Name) != "" {
		return strings.TrimSpace(dto.Name)
	}
	return strings.TrimSpace(dto.ID)
}

// ResolveHeadersForURL evaluates manifest permissions.requestHeaders rules matching rawURL and kind ("audio" or "image"),
// safely interpolating {setting:key} and {storage:key} placeholders only when the host matches.
func (i *Instance) ResolveHeadersForURL(ctx context.Context, rawURL, kind string) http.Header {
	hdr := http.Header{}
	rules := i.manifest.Permissions.RequestHeaders
	if len(rules) == 0 {
		return hdr
	}
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return hdr
	}
	targetHost := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if targetHost == "" {
		return hdr
	}
	settings := i.settingsSnapshot()
	resolvePlaceholder := func(kindName, key string) (string, bool) {
		switch kindName {
		case "setting":
			for _, f := range i.manifest.Settings {
				if f.Key != key {
					continue
				}
				if f.Type == domain.SettingSecret {
					if i.secrets == nil {
						return "", false
					}
					v, ok, err := i.secrets.Get(key)
					if err != nil || !ok || v == "" {
						return "", false
					}
					return v, true
				}
				v := strings.TrimSpace(settings[key])
				return v, v != ""
			}
			v := strings.TrimSpace(settings[key])
			return v, v != ""
		case "storage":
			if i.kv == nil {
				return "", false
			}
			raw, ok, err := i.kv.GetPluginKV(ctx, i.manifest.ID, key)
			if err != nil || !ok || raw == "" {
				return "", false
			}
			var s string
			if json.Unmarshal([]byte(raw), &s) == nil {
				return s, s != ""
			}
			return raw, true
		default:
			return "", false
		}
	}
	interpolate := func(tmpl string) (string, bool) {
		okAll := true
		res := headerPlaceholderRe.ReplaceAllStringFunc(tmpl, func(m string) string {
			sub := headerPlaceholderRe.FindStringSubmatch(m)
			if len(sub) != 3 {
				okAll = false
				return ""
			}
			val, ok := resolvePlaceholder(sub[1], sub[2])
			if !ok {
				okAll = false
				return ""
			}
			return val
		})
		return res, okAll
	}
	kind = strings.ToLower(strings.TrimSpace(kind))
	for _, rule := range rules {
		if len(rule.Kinds) > 0 {
			matchedKind := false
			for _, rk := range rule.Kinds {
				if strings.EqualFold(rk, kind) {
					matchedKind = true
					break
				}
			}
			if !matchedKind {
				continue
			}
		}
		matchedHost := false
		for _, hostPat := range rule.Hosts {
			expanded, ok := interpolate(hostPat)
			if !ok {
				continue
			}
			expanded = strings.TrimSpace(expanded)
			if strings.Contains(expanded, "://") {
				if hu, herr := url.Parse(expanded); herr == nil && hu.Hostname() != "" {
					expanded = hu.Hostname()
				}
			} else if hOnly, _, hasPort := strings.Cut(expanded, ":"); hasPort && !strings.Contains(expanded, "]") {
				expanded = hOnly
			}
			expanded = strings.ToLower(strings.TrimSuffix(expanded, "."))
			if expanded == "" {
				continue
			}
			if matchesAllowlist(targetHost, []string{expanded}) {
				matchedHost = true
				break
			}
		}
		if !matchedHost {
			continue
		}
		for hk, hv := range rule.Headers {
			expanded, ok := interpolate(hv)
			if !ok || strings.TrimSpace(expanded) == "" {
				continue
			}
			lk := strings.ToLower(strings.TrimSpace(hk))
			if lk == "" || blockedReqHdrs[lk] || strings.ContainsAny(hk+expanded, "\r\n") {
				continue
			}
			hdr.Set(hk, expanded)
		}
	}
	return hdr
}
