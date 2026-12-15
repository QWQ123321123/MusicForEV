package plugin

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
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
	Popularity  float64      `json:"popularity"`
	ReleaseDate string       `json:"releaseDate"`
}

type myGoCollection struct {
	TrackCount  int          `json:"trackCount"`
	Description string       `json:"description"`
	ID          string       `json:"id"`
	Name        string       `json:"name"`
	ImageURL    string       `json:"imageUrl"`
	Artists     []myGoArtist `json:"artists"`
	Subtitle    string       `json:"subtitle"`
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
	_ = cryptoObj.Set("sha1", func(text string) string {
		sum := sha1.Sum([]byte(text))
		return hex.EncodeToString(sum[:])
	})
	_ = cryptoObj.Set("sha256", func(text string) string {
		sum := sha256.Sum256([]byte(text))
		return hex.EncodeToString(sum[:])
	})
	_ = cryptoObj.Set("sha512", func(text string) string {
		sum := sha512.Sum512([]byte(text))
		return hex.EncodeToString(sum[:])
	})
	_ = cryptoObj.Set("hmacSha1", func(key, text string) string {
		mac := hmac.New(sha1.New, []byte(key))
		_, _ = mac.Write([]byte(text))
		return hex.EncodeToString(mac.Sum(nil))
	})
	_ = cryptoObj.Set("hmacSha256", func(key, text string) string {
		mac := hmac.New(sha256.New, []byte(key))
		_, _ = mac.Write([]byte(text))
		return hex.EncodeToString(mac.Sum(nil))
	})
	_ = cryptoObj.Set("aesEcbEncrypt", func(key, text string) string {
		out, err := aesECBEncryptHex([]byte(key), []byte(text))
		if err != nil {
			panic(rt.NewGoError(err))
		}
		return out
	})
	_ = cryptoObj.Set("aesEcbDecrypt", func(key, hexCipher string) string {
		out, err := aesECBDecryptHex([]byte(key), hexCipher)
		if err != nil {
			panic(rt.NewGoError(err))
		}
		return string(out)
	})
	_ = cryptoObj.Set("aesCbcEncrypt", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) < 3 {
			panic(rt.NewTypeError("host.crypto.aesCbcEncrypt requires (key, iv, text[, format])"))
		}
		key := []byte(call.Arguments[0].String())
		iv := []byte(call.Arguments[1].String())
		plain := []byte(call.Arguments[2].String())
		format := "base64"
		if len(call.Arguments) > 3 && !goja.IsUndefined(call.Arguments[3]) && !goja.IsNull(call.Arguments[3]) {
			format = strings.ToLower(strings.TrimSpace(call.Arguments[3].String()))
		}
		enc, err := aesCBCEncrypt(key, iv, plain)
		if err != nil {
			panic(rt.NewGoError(err))
		}
		if format == "hex" {
			return rt.ToValue(hex.EncodeToString(enc))
		}
		return rt.ToValue(base64.StdEncoding.EncodeToString(enc))
	})
	_ = cryptoObj.Set("aesCbcDecrypt", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) < 3 {
			panic(rt.NewTypeError("host.crypto.aesCbcDecrypt requires (key, iv, cipher[, format])"))
		}
		key := []byte(call.Arguments[0].String())
		iv := []byte(call.Arguments[1].String())
		rawCipher := call.Arguments[2].String()
		format := "base64"
		if len(call.Arguments) > 3 && !goja.IsUndefined(call.Arguments[3]) && !goja.IsNull(call.Arguments[3]) {
			format = strings.ToLower(strings.TrimSpace(call.Arguments[3].String()))
		}
		var raw []byte
		var err error
		if format == "hex" {
			raw, err = hex.DecodeString(strings.TrimSpace(rawCipher))
		} else {
			raw, err = base64.StdEncoding.DecodeString(strings.TrimSpace(rawCipher))
		}
		if err != nil {
			panic(rt.NewGoError(err))
		}
		plain, err := aesCBCDecrypt(key, iv, raw)
		if err != nil {
			panic(rt.NewGoError(err))
		}
		return rt.ToValue(string(plain))
	})
	_ = cryptoObj.Set("rsaEncrypt", func(text, pubExpHex, modHex string) string {
		out, err := rsaNoPadHex([]byte(text), pubExpHex, modHex)
		if err != nil {
			panic(rt.NewGoError(err))
		}
		return out
	})
	_ = host.Set("crypto", cryptoObj)

	openURLFn := func(raw string) {
		u, err := url.Parse(strings.TrimSpace(raw))
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
			panic(rt.NewGoError(errors.New("host.openURL 仅允许 http/https 地址")))
		}
		if i.onOpenURL != nil {
			i.onOpenURL(u.String())
		}
	}
	_ = host.Set("openURL", openURLFn)
	_ = host.Set("openExternal", openURLFn)

	_ = host.Set("readFile", func(rel string) goja.Value {
		trimmed := strings.TrimSpace(rel)
		if trimmed == "" {
			return goja.Null()
		}
		for _, root := range []string{i.dataDir, i.dir} {
			p, err := ResolveContainedPath(root, trimmed)
			if err != nil {
				continue
			}
			f, err := os.Open(p)
			if err != nil {
				continue
			}
			data, rerr := readBoundedAll(f, maxScriptBytes)
			_ = f.Close()
			if rerr == nil {
				return rt.ToValue(string(data))
			}
		}
		return goja.Null()
	})
	_ = host.Set("writeFile", func(rel, content string) {
		if len(content) > maxScriptBytes {
			panic(rt.NewGoError(errors.New("host.writeFile 写入内容超过上限")))
		}
		if err := os.MkdirAll(i.dataDir, 0o755); err != nil {
			panic(rt.NewGoError(err))
		}
		p, err := ResolveContainedPath(i.dataDir, strings.TrimSpace(rel))
		if err != nil {
			panic(rt.NewGoError(err))
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			panic(rt.NewGoError(err))
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			panic(rt.NewGoError(err))
		}
	})

	_ = host.Set("waitForRedirect", func(call goja.FunctionCall) goja.Value {
		promise, resolve, reject := rt.NewPromise()
		var opts struct {
			Port    int    `json:"port"`
			Path    string `json:"path"`
			Timeout int    `json:"timeout"`
			Page    string `json:"page"`
		}
		if len(call.Arguments) > 0 && !goja.IsUndefined(call.Arguments[0]) && !goja.IsNull(call.Arguments[0]) {
			_ = decodeExported(call.Arguments[0].Export(), &opts)
		}
		if opts.Port < 0 || opts.Port > 65535 {
			_ = reject(rt.NewGoError(errors.New("waitForRedirect: invalid port")))
			return rt.ToValue(promise)
		}
		callbackPath := strings.TrimSpace(opts.Path)
		if callbackPath == "" {
			callbackPath = "/"
		}
		if !strings.HasPrefix(callbackPath, "/") {
			callbackPath = "/" + callbackPath
		}
		timeout := 2 * time.Minute
		if opts.Timeout > 0 {
			timeout = min(time.Duration(opts.Timeout)*time.Millisecond, 5*time.Minute)
		}
		pageHTML := opts.Page
		if strings.TrimSpace(pageHTML) == "" {
			pageHTML = "<!doctype html><html><body style='font-family:sans-serif;padding:24px'><h3>授权已完成，可以关闭此页面并返回 MusicForEV。</h3></body></html>"
		}
		addr := fmt.Sprintf("127.0.0.1:%d", opts.Port)
		ln, err := net.Listen("tcp", addr)
		if err != nil {
			_ = reject(rt.NewGoError(fmt.Errorf("waitForRedirect 监听 %s 失败：%w", addr, err)))
			return rt.ToValue(promise)
		}
		hookCtx := i.hookCtx()
		go func() {
			resultCh := make(chan map[string]any, 1)
			var once sync.Once
			srv := &http.Server{
				Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if callbackPath != "/" && r.URL.Path != callbackPath {
						http.NotFound(w, r)
						return
					}
					query := make(map[string]string, len(r.URL.Query()))
					for k, vals := range r.URL.Query() {
						if len(vals) > 0 {
							query[k] = vals[0]
						}
					}
					w.Header().Set("Content-Type", "text/html; charset=utf-8")
					_, _ = w.Write([]byte(pageHTML))
					once.Do(func() {
						resultCh <- map[string]any{
							"url":   "http://" + ln.Addr().String() + r.URL.RequestURI(),
							"path":  r.URL.Path,
							"query": query,
						}
					})
				}),
			}
			go func() { _ = srv.Serve(ln) }()
			timer := time.NewTimer(timeout)
			defer timer.Stop()
			defer func() {
				shutCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				_ = srv.Shutdown(shutCtx)
				cancel()
			}()
			select {
			case res := <-resultCh:
				i.postEvent(func() { _ = resolve(rt.ToValue(res)) })
			case <-timer.C:
				i.postEvent(func() { _ = reject(rt.NewGoError(errors.New("等待登录回调超时"))) })
			case <-hookCtx.Done():
				i.postEvent(func() { _ = reject(rt.NewGoError(mapCtxErr(hookCtx.Err()))) })
			case <-i.stopCh:
			}
		}()
		return rt.ToValue(promise)
	})

	if i.onWebSignIn != nil {
		_ = host.Set("webSignIn", func(call goja.FunctionCall) goja.Value {
			promise, resolve, reject := rt.NewPromise()
			var reqDTO struct {
				URL       string   `json:"url"`
				Title     string   `json:"title"`
				CookiesOf []string `json:"cookiesOf"`
				Until     string   `json:"until"`
				UserAgent string   `json:"userAgent"`
			}
			if len(call.Arguments) > 0 && !goja.IsUndefined(call.Arguments[0]) && !goja.IsNull(call.Arguments[0]) {
				_ = decodeExported(call.Arguments[0].Export(), &reqDTO)
			}
			if strings.TrimSpace(reqDTO.URL) == "" {
				_ = reject(rt.NewGoError(errors.New("host.webSignIn 缺少 url")))
				return rt.ToValue(promise)
			}
			u, uerr := url.Parse(strings.TrimSpace(reqDTO.URL))
			if uerr != nil || (u.Scheme != "http" && u.Scheme != "https") {
				_ = reject(rt.NewGoError(errors.New("host.webSignIn 仅允许 http/https 登录页")))
				return rt.ToValue(promise)
			}
			req := domain.PluginWebSignInRequest{
				PluginID:  i.manifest.ID,
				Title:     strings.TrimSpace(reqDTO.Title),
				URL:       u.String(),
				CookiesOf: append([]string(nil), reqDTO.CookiesOf...),
				Until:     strings.TrimSpace(reqDTO.Until),
				UserAgent: strings.TrimSpace(reqDTO.UserAgent),
			}
			if req.Title == "" {
				req.Title = i.manifest.Name + " 登录"
			}
			hookCtx := i.hookCtx()
			go func() {
				res, err := i.onWebSignIn(hookCtx, req)
				i.postEvent(func() {
					if err != nil {
						_ = reject(rt.NewGoError(err))
						return
					}
					_ = resolve(rt.ToValue(map[string]any{
						"cookie":  res.Cookie,
						"cookies": res.Cookies,
						"url":     res.URL,
					}))
				})
			}()
			return rt.ToValue(promise)
		})
	}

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
	if err := rt.Set("clearTimeout", func(call goja.FunctionCall) goja.Value {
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
	}); err != nil {
		return err
	}
	if err := rt.Set("setInterval", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) == 0 {
			return rt.ToValue(0)
		}
		fn, ok := goja.AssertFunction(call.Arguments[0])
		if !ok {
			return rt.ToValue(0)
		}
		delay := 50 * time.Millisecond
		if len(call.Arguments) > 1 && !goja.IsUndefined(call.Arguments[1]) && !goja.IsNull(call.Arguments[1]) {
			ms := call.Arguments[1].ToInteger()
			if ms > 10 {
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
		if len(i.timers)+len(i.intervals) >= maxPluginTimers {
			i.timersMu.Unlock()
			panic(rt.NewGoError(errors.New("插件定时器数量超过上限")))
		}
		i.nextTimerID++
		id := i.nextTimerID
		stop := make(chan struct{})
		i.intervals[id] = stop
		i.timersMu.Unlock()
		go func() {
			ticker := time.NewTicker(delay)
			defer ticker.Stop()
			for {
				select {
				case <-stop:
					return
				case <-i.stopCh:
					return
				case <-ticker.C:
					i.postEvent(func() {
						_, _ = fn(goja.Undefined(), extraArgs...)
					})
				}
			}
		}()
		return rt.ToValue(id)
	}); err != nil {
		return err
	}
	return rt.Set("clearInterval", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) == 0 || goja.IsUndefined(call.Arguments[0]) || goja.IsNull(call.Arguments[0]) {
			return goja.Undefined()
		}
		id := call.Arguments[0].ToInteger()
		i.timersMu.Lock()
		if ch, ok := i.intervals[id]; ok {
			close(ch)
			delete(i.intervals, id)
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

func aesECBDecryptHex(key []byte, hexCipher string) ([]byte, error) {
	if len(key) != 16 && len(key) != 24 && len(key) != 32 {
		return nil, fmt.Errorf("aesEcbDecrypt 密钥长度必须为 16/24/32 字节（收到 %d）", len(key))
	}
	raw, err := hex.DecodeString(strings.TrimSpace(hexCipher))
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	bs := block.BlockSize()
	if len(raw) == 0 || len(raw)%bs != 0 {
		return nil, errors.New("aesEcbDecrypt 密文长度非法")
	}
	plain := make([]byte, len(raw))
	for off := 0; off < len(raw); off += bs {
		block.Decrypt(plain[off:off+bs], raw[off:off+bs])
	}
	return unpadPKCS7(plain, bs)
}

func aesCBCEncrypt(key, iv, plaintext []byte) ([]byte, error) {
	if len(key) != 16 && len(key) != 24 && len(key) != 32 {
		return nil, fmt.Errorf("aesCbcEncrypt 密钥长度必须为 16/24/32 字节（收到 %d）", len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	bs := block.BlockSize()
	if len(iv) != bs {
		return nil, fmt.Errorf("aesCbcEncrypt IV 长度必须为 %d 字节", bs)
	}
	padLen := bs - (len(plaintext) % bs)
	padded := make([]byte, len(plaintext)+padLen)
	copy(padded, plaintext)
	for idx := len(plaintext); idx < len(padded); idx++ {
		padded[idx] = byte(padLen)
	}
	out := make([]byte, len(padded))
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(out, padded)
	return out, nil
}

func aesCBCDecrypt(key, iv, ciphertext []byte) ([]byte, error) {
	if len(key) != 16 && len(key) != 24 && len(key) != 32 {
		return nil, fmt.Errorf("aesCbcDecrypt 密钥长度必须为 16/24/32 字节（收到 %d）", len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	bs := block.BlockSize()
	if len(iv) != bs || len(ciphertext) == 0 || len(ciphertext)%bs != 0 {
		return nil, errors.New("aesCbcDecrypt IV 或密文长度非法")
	}
	plain := make([]byte, len(ciphertext))
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(plain, ciphertext)
	return unpadPKCS7(plain, bs)
}

func unpadPKCS7(data []byte, blockSize int) ([]byte, error) {
	if len(data) == 0 {
		return nil, errors.New("PKCS7 填充为空")
	}
	pad := int(data[len(data)-1])
	if pad <= 0 || pad > blockSize || pad > len(data) {
		return nil, errors.New("PKCS7 填充非法")
	}
	for _, b := range data[len(data)-pad:] {
		if int(b) != pad {
			return nil, errors.New("PKCS7 填充校验失败")
		}
	}
	return data[:len(data)-pad], nil
}

func rsaNoPadHex(text []byte, pubExpHex, modHex string) (string, error) {
	exp, ok := new(big.Int).SetString(strings.TrimSpace(pubExpHex), 16)
	if !ok {
		return "", errors.New("rsaEncrypt 无效指数")
	}
	mod, ok := new(big.Int).SetString(strings.TrimSpace(modHex), 16)
	if !ok || mod.Sign() <= 0 {
		return "", errors.New("rsaEncrypt 无效模数")
	}
	rev := make([]byte, len(text))
	for i := range text {
		rev[len(text)-1-i] = text[i]
	}
	m := new(big.Int).SetBytes(rev)
	c := new(big.Int).Exp(m, exp, mod)
	out := hex.EncodeToString(c.Bytes())
	wantLen := len(strings.TrimSpace(modHex))
	if len(out) < wantLen {
		out = strings.Repeat("0", wantLen-len(out)) + out
	}
	return out, nil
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

// myGoCoverSize fills the upstream MyGo Music "{size}" template used by sized
// cover URLs (e.g. ".../stdmusic/{size}/cover.jpg"). Leaving the placeholder in
// place requests a literal "{size}" path, which every CDN answers with 404.
const myGoCoverSize = 400

var myGoSizePlaceholderRe = regexp.MustCompile(`(?i)\{size\}|%7Bsize%7D`)

func myGoImageURL(raw string) string {
	u := strings.TrimSpace(raw)
	if u == "" {
		return ""
	}
	u = myGoSizePlaceholderRe.ReplaceAllString(u, strconv.Itoa(myGoCoverSize))
	return withMyGoCoverThumbnail(u)
}

// withMyGoCoverThumbnail asks NetEase's public image CDN for a list-sized
// thumbnail. Its payloads carry original artwork — often several megabytes, and
// occasionally larger than the cover download limit — which made search rows
// slow or blank. The CDN resizes on request; other hosts are left untouched.
func withMyGoCoverThumbnail(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" {
		return raw
	}
	host := strings.ToLower(parsed.Hostname())
	if !strings.HasSuffix(host, ".music.126.net") {
		return raw
	}
	q := parsed.Query()
	if q.Has("param") {
		return raw
	}
	size := strconv.Itoa(myGoCoverSize)
	q.Set("param", size+"y"+size)
	parsed.RawQuery = q.Encode()
	return parsed.String()
}

func myGoTrackDTO(track myGoTrack) rawTrackDTO {
	cover := myGoImageURL(track.ImageURL)
	if cover == "" {
		cover = myGoImageURL(track.Album.ImageURL)
	}
	var artists []map[string]string
	for _, a := range track.Artists {
		if strings.TrimSpace(a.ID) == "" && strings.TrimSpace(a.Name) == "" {
			continue
		}
		artists = append(artists, map[string]string{"id": a.ID, "name": a.Name})
	}
	var extra any
	if id := strings.TrimSpace(track.Album.ID); id != "" || len(artists) > 0 {
		payload := map[string]any{}
		if id != "" {
			payload["albumId"] = id
		}
		if len(artists) > 0 {
			payload["artists"] = artists
		}
		extra = payload
	}
	return rawTrackDTO{
		ItemID:      track.ID,
		Popularity:  track.Popularity,
		ReleaseDate: track.ReleaseDate,
		Title:       track.Name,
		Artist:      myGoArtistsName(track.Artists),
		Album:       track.Album.Name,
		AlbumArtist: myGoArtistsName(track.Album.Artists),
		DurationMS:  track.Duration,
		CoverURL:    cover,
		Extra:       extra,
	}
}

func myGoCollectionDTO(sourceID string, item myGoCollection, kind domain.CatalogKind) domain.CatalogCollection {
	subtitle := item.Subtitle
	if subtitle == "" {
		subtitle = myGoArtistsName(item.Artists)
	}
	return domain.CatalogCollection{
		SourceID:    sourceID,
		ID:          item.ID,
		Kind:        kind,
		Title:       item.Name,
		Subtitle:    subtitle,
		CoverURL:    myGoImageURL(item.ImageURL),
		TrackCount:  item.TrackCount,
		Description: item.Description,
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
	seenSec := map[string]bool{}
	if len(i.manifest.Navigation) > 0 {
		locales := i.loadPluginLocales()
		for _, nav := range i.manifest.Navigation {
			if nav.Page == "" {
				continue
			}
			title := nav.Title
			if t, ok := locales[title]; ok && t != "" {
				title = t
			}
			if title == "" {
				title = nav.Page
			}
			if !seenSec[nav.Page] {
				seenSec[nav.Page] = true
				out.Sections = append(out.Sections, domain.CatalogSection{ID: nav.Page, Title: title})
			}
		}
	}
	var tracks []rawTrackDTO
	for _, sec := range dto.Sections {
		id := sec.MorePage
		if id == "" {
			id = sec.PageTitle
		}
		if id != "" && sec.Title != "" && !seenSec[id] {
			seenSec[id] = true
			out.Sections = append(out.Sections, domain.CatalogSection{ID: id, Title: sec.Title})
		}
		for _, track := range sec.Tracks {
			tracks = append(tracks, myGoTrackDTO(track))
		}
		for _, item := range sec.Albums {
			out.Collections = append(out.Collections, myGoCollectionDTO(i.manifest.ID, item, domain.CatalogAlbum))
		}
		for _, item := range sec.Artists {
			out.Collections = append(out.Collections, myGoCollectionDTO(i.manifest.ID, item, domain.CatalogArtist))
		}
		for _, item := range sec.Playlists {
			out.Collections = append(out.Collections, myGoCollectionDTO(i.manifest.ID, item, domain.CatalogPlaylist))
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
		out.Collections = append(out.Collections, myGoCollectionDTO(i.manifest.ID, item, kind))
	}
	return out, nil
}

func (i *Instance) collectionMyGo(ctx context.Context, kind domain.CatalogKind, id string, page int) (domain.CollectionPage, error) {
	hook := myGoKind(kind)
	if hook == "tracks" {
		return domain.CollectionPage{}, errors.New("MyGo Music 兼容模式不支持单曲集合")
	}
	hookName := hook[:len(hook)-1]
	raw, err := i.callHook(ctx, hookName, map[string]any{"id": id, "page": page})
	if err != nil && strings.Contains(err.Error(), "未实现 "+hookName) {
		raw, err = i.callHook(ctx, "browse", map[string]any{"page": hookName + ":" + id, "pageNumber": page})
	}
	if err != nil {
		return domain.CollectionPage{}, err
	}
	var dto struct {
		myGoCollection                  // Some playlists return metadata at the top level.
		Albums         []myGoCollection `json:"albums"`
		HotTracks      []myGoTrack      `json:"hotTracks"`
		HasMore        bool             `json:"hasMore"`
		More           bool             `json:"more"`
		Total          int              `json:"total"`
		Album          myGoCollection   `json:"album"`
		Artist         myGoCollection   `json:"artist"`
		Playlist       myGoCollection   `json:"playlist"`
		Tracks         []myGoTrack      `json:"tracks"`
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
	if item.ID == "" && item.Name == "" {
		item = dto.myGoCollection
	}
	if dto.Total > 0 {
		item.TrackCount = dto.Total
	} else if dto.TrackCount > 0 {
		item.TrackCount = dto.TrackCount
	}
	out := domain.CollectionPage{Collection: myGoCollectionDTO(i.manifest.ID, item, kind), Page: page, HasMore: dto.HasMore || dto.More}
	for _, album := range dto.Albums {
		if strings.TrimSpace(album.ID) != "" {
			out.Albums = append(out.Albums, myGoCollectionDTO(i.manifest.ID, album, domain.CatalogAlbum))
		}
	}
	if out.Collection.ID == "" {
		out.Collection.ID = id
	}
	convert := func(items []myGoTrack) []domain.Track {
		tracks := make([]rawTrackDTO, 0, len(items))
		for _, track := range items {
			tracks = append(tracks, myGoTrackDTO(track))
		}
		return i.toDomainTracks(tracks)
	}
	out.Tracks, out.HotTracks = convert(dto.Tracks), convert(dto.HotTracks)
	return out, nil
}

func (i *Instance) streamMyGo(ctx context.Context, track domain.Track, quality string) ([]domain.StreamCandidate, error) {
	raw, err := i.callHook(ctx, "stream", map[string]any{"id": track.ItemID, "quality": quality})
	if err != nil || raw == nil {
		return nil, err
	}
	if s, ok := raw.(string); ok {
		if trimmed := strings.TrimSpace(s); trimmed != "" {
			return []domain.StreamCandidate{{URL: trimmed}}, nil
		}
		return nil, nil
	}
	var dto struct {
		URL     string            `json:"url"`
		File    string            `json:"file"`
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
	target := strings.TrimSpace(dto.URL)
	if target == "" {
		target = strings.TrimSpace(dto.File)
	}
	if target == "" {
		return nil, nil
	}
	return []domain.StreamCandidate{{
		URL: target, Format: dto.Type, Quality: dto.Quality, Bitrate: dto.BitRate,
		SizeBytes: dto.Size, ReplayGain: dto.Gain, Headers: dto.Headers,
	}}, nil
}

var (
	bookTitleRe    = regexp.MustCompile(`《([^》]{1,80})》`)
	bracketNoiseRe = regexp.MustCompile(`【[^】]*】|\[[^\]]*\]|（[^）]*）|\([^)]*\)`)
)

func cleanLyricSearchQuery(title, artist string) string {
	t := strings.TrimSpace(title)
	if m := bookTitleRe.FindStringSubmatch(t); len(m) == 2 && strings.TrimSpace(m[1]) != "" {
		return strings.TrimSpace(m[1])
	}
	cleaned := strings.TrimSpace(bracketNoiseRe.ReplaceAllString(t, " "))
	cleaned = strings.Join(strings.Fields(cleaned), " ")
	if cleaned == "" {
		cleaned = t
	}
	a := strings.TrimSpace(artist)
	if a != "" && !strings.Contains(strings.ToLower(cleaned), strings.ToLower(a)) {
		return strings.TrimSpace(cleaned + " " + a)
	}
	return cleaned
}

func (i *Instance) lyricsMyGo(ctx context.Context, track domain.Track) (*source.LyricPayload, error) {
	targetID := track.ItemID
	if track.SourceID != "" && track.SourceID != i.manifest.ID {
		// Cross-source lyrics fallback (e.g., Bilibili / local track falling back to NetEase):
		// search by cleaned song title first instead of passing a foreign source's itemId.
		if !i.manifest.HasCapability(domain.CapSearch) {
			return nil, nil
		}
		q := cleanLyricSearchQuery(track.Title, track.Artist)
		if q == "" {
			return nil, nil
		}
		page, serr := i.searchMyGo(ctx, q, domain.CatalogTrack, 1)
		if serr != nil || len(page.Tracks) == 0 {
			return nil, nil
		}
		targetID = ""
		for _, cand := range page.Tracks {
			if cand.ItemID != "" && cand.Available {
				targetID = cand.ItemID
				break
			}
		}
		if targetID == "" {
			targetID = page.Tracks[0].ItemID
		}
		if targetID == "" {
			return nil, nil
		}
	}

	raw, err := i.callHook(ctx, "lyrics", map[string]any{"id": targetID})
	if err != nil || raw == nil {
		return nil, err
	}
	var dto struct {
		LRC         string `json:"lrc"`
		Synced      string `json:"synced"`
		Plain       string `json:"plain"`
		Translation string `json:"translation"`
		TLyric      string `json:"tlyric"`
		Lines       []struct {
			Start       int64  `json:"start"`
			Time        int64  `json:"time"`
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
	rawLRC := dto.LRC
	if strings.TrimSpace(rawLRC) == "" {
		rawLRC = dto.Synced
	}
	if strings.TrimSpace(rawLRC) == "" {
		rawLRC = dto.Plain
	}
	transLRC := dto.Translation
	if strings.TrimSpace(transLRC) == "" {
		transLRC = dto.TLyric
	}
	payload := &source.LyricPayload{
		SourceID: i.manifest.ID, SourceName: i.manifest.Name,
		Title: track.Title, Artist: track.Artist,
		RawLRC: rawLRC, TranslationLRC: transLRC,
	}
	for _, line := range dto.Lines {
		start := line.Start
		if start == 0 && line.Time > 0 {
			start = line.Time
		}
		out := domain.LyricLine{StartMS: start, EndMS: line.End, Text: line.Text, Translation: line.Translation}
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
