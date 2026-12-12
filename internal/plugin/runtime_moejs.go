package plugin

import (
	"bytes"
	"context"
	"crypto/hmac"
	cryptorand "crypto/rand"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/MoeForge/moejs"
	"github.com/MoeForge/moejs/eventloop"
	"github.com/MoeForge/moejs/webapi"
	"github.com/dop251/goja"
	qrcode "github.com/skip2/go-qrcode"

	"musicforev/internal/domain"
)

const (
	moeMemoryLimit = 256 << 20
	moeFetchWait   = 10 * time.Minute
	moeBufferShim  = `
globalThis.Buffer = {
  from(value, encoding) {
    const enc = String(encoding || "utf8").toLowerCase();
    let bytes;
    if (enc === "base64") {
      const bin = atob(String(value));
      bytes = Uint8Array.from(bin, (ch) => ch.charCodeAt(0));
    } else if (enc === "hex") {
      const text = String(value).replace(/[^0-9a-fA-F]/g, "");
      bytes = new Uint8Array(text.length >> 1);
      for (let i = 0; i < bytes.length; i++) bytes[i] = parseInt(text.slice(i * 2, i * 2 + 2), 16);
    } else {
      bytes = new TextEncoder().encode(String(value));
    }
    return {
      get length() { return bytes.length; },
      toString(outEncoding) {
        const out = String(outEncoding || "utf8").toLowerCase();
        if (out === "base64") {
          let text = "";
          for (const b of bytes) text += String.fromCharCode(b);
          return btoa(text);
        }
        if (out === "hex") {
          let text = "";
          for (const b of bytes) text += b.toString(16).padStart(2, "0");
          return text;
        }
        return new TextDecoder().decode(bytes);
      },
    };
  },
};
`
)

// moeRuntime is the MyGo Music compatibility backend. It uses the same moejs
// engine (compiler, event loop and Web APIs) as upstream MyGo Music, while the
// host side keeps MusicForEV's network, secret, subprocess and media policies.
type moeRuntime struct {
	inst   *Instance
	rt     *moejs.Runtime
	loop   *eventloop.Loop
	api    *webapi.API
	mod    *moejs.Module
	hooks  map[string]moejs.Hook
	cancel context.CancelFunc

	failedMu  sync.Mutex
	failed    bool
	closeOnce sync.Once

	legacyMu sync.Mutex
	legacy   *legacyCryptoBridge
}

func (m *moeRuntime) isFailed() bool {
	m.failedMu.Lock()
	defer m.failedMu.Unlock()
	return m.failed
}

func (m *moeRuntime) markFailed() {
	m.failedMu.Lock()
	m.failed = true
	m.failedMu.Unlock()
}

func (m *moeRuntime) interrupt(reason error) {
	m.markFailed()
	if m.loop != nil {
		m.loop.Interrupt(reason)
	}
}

func (m *moeRuntime) close() {
	m.closeOnce.Do(func() {
		m.markFailed()
		if m.cancel != nil {
			m.cancel()
		}
		if m.api != nil {
			m.api.Close()
		}
		if m.loop != nil {
			m.loop.Terminate()
		}
	})
}

func (i *Instance) closeMoeRuntime() {
	i.moeMu.Lock()
	m := i.mygo
	i.mygo = nil
	i.moeMu.Unlock()
	if m != nil {
		m.close()
	}
}

func (i *Instance) currentMoeRuntime() *moeRuntime {
	i.moeMu.Lock()
	defer i.moeMu.Unlock()
	return i.mygo
}

func (i *Instance) ensureMoeRuntimeOnWorker(ctx context.Context) error {
	if m := i.currentMoeRuntime(); m != nil && !m.isFailed() {
		return nil
	}
	if m := i.currentMoeRuntime(); m != nil {
		m.close()
		i.moeMu.Lock()
		if i.mygo == m {
			i.mygo = nil
		}
		i.moeMu.Unlock()
	}
	m, err := i.newMoeRuntime(ctx)
	if err != nil {
		return err
	}
	i.moeMu.Lock()
	i.mygo = m
	i.moeMu.Unlock()
	return nil
}

// moeModuleLoader maps plugin-local relative specifiers to compiled moejs
// modules. It never reads outside the plugin directory and does not implement
// Node resolution or bare npm packages.
type moeModuleLoader struct {
	inst *Instance
	ctx  context.Context
	mods map[string]*moejs.Module
}

func (l *moeModuleLoader) resolve(referrer moejs.Referrer, specifier string) (*moejs.Module, error) {
	spec := strings.TrimSpace(specifier)
	if spec == "" {
		return nil, errors.New("模块路径为空")
	}
	if strings.ContainsAny(spec, "?#") {
		return nil, fmt.Errorf("不支持带查询参数的模块路径 %q", specifier)
	}
	if !strings.HasPrefix(spec, "./") && !strings.HasPrefix(spec, "../") {
		return nil, fmt.Errorf("MyGo 插件仅支持插件目录内的相对模块路径，不支持 %q（Node/npm 模块不可用）", specifier)
	}
	base := ""
	if referrer != nil {
		base = path.Dir(strings.ReplaceAll(referrer.Name(), `\`, "/"))
		if base == "." {
			base = ""
		}
	}
	rel := path.Clean(path.Join(base, spec))
	if rel == "." || rel == ".." || strings.HasPrefix(rel, "../") {
		return nil, fmt.Errorf("模块路径 %q 越出插件根目录", specifier)
	}
	return l.load(rel)
}

func (l *moeModuleLoader) load(rel string) (*moejs.Module, error) {
	candidates := []string{rel}
	if path.Ext(rel) == "" {
		candidates = append(candidates,
			rel+".js", rel+".mjs", rel+".ts", rel+".json",
			path.Join(rel, "index.js"), path.Join(rel, "index.ts"),
		)
	}
	for _, cand := range candidates {
		cand = path.Clean(cand)
		if cand == "." || cand == ".." || strings.HasPrefix(cand, "../") {
			continue
		}
		if mod, ok := l.mods[cand]; ok {
			return mod, nil
		}
		full, err := ResolveContainedPath(l.inst.dir, cand)
		if err != nil {
			continue
		}
		info, err := os.Stat(full)
		if err != nil || info.IsDir() {
			continue
		}
		raw, err := os.ReadFile(full)
		if err != nil {
			return nil, fmt.Errorf("读取模块 %q 失败：%w", cand, err)
		}
		if len(raw) > maxScriptBytes {
			return nil, fmt.Errorf("模块 %q 超过大小上限（%d MiB）", cand, maxScriptBytes/(1024*1024))
		}
		ext := strings.ToLower(path.Ext(cand))
		if ext == ".cjs" {
			return nil, fmt.Errorf("模块 %q 为 CommonJS 格式；MyGo 兼容运行时使用原生 ESM，请改用 import/export", cand)
		}
		source := strings.TrimPrefix(string(raw), "\ufeff")
		if ext == ".json" {
			source = "export default " + strings.TrimSpace(source) + ";\n"
		}
		mod, err := moejs.CompileWith(cand, source, moejs.CompileOptions{
			TypeScript: ext == ".ts",
			Context:    l.ctx,
		})
		if err != nil {
			return nil, fmt.Errorf("编译模块 %q 失败：%w", cand, err)
		}
		l.mods[cand] = mod
		return mod, nil
	}
	return nil, fmt.Errorf("插件目录内找不到模块 %q", rel)
}

func (i *Instance) newMoeRuntime(ctx context.Context) (*moeRuntime, error) {
	baseCtx, cancel := context.WithCancel(context.Background())
	cleanup := true
	defer func() {
		if cleanup {
			cancel()
		}
	}()

	entryRel := path.Clean(strings.ReplaceAll(i.manifest.Main, `\`, "/"))
	loader := &moeModuleLoader{
		inst: i,
		ctx:  ctx,
		mods: map[string]*moejs.Module{},
	}
	entrySource := strings.TrimPrefix(i.scriptSource, "\ufeff")
	entryExt := strings.ToLower(path.Ext(entryRel))
	if entryExt == ".cjs" {
		return nil, errors.New("MyGo 兼容运行时使用原生 ESM，不支持 CommonJS 入口；请改用 import/export")
	}
	entry, err := moejs.CompileWith(entryRel, entrySource, moejs.CompileOptions{
		TypeScript: entryExt == ".ts",
		Context:    ctx,
	})
	if err != nil {
		return nil, fmt.Errorf("编译插件入口 %q 失败：%w", entryRel, err)
	}
	loader.mods[entryRel] = entry
	linked := entry
	if len(entry.Requests()) > 0 {
		linked, err = moejs.Link(entry, loader.resolve)
		if err != nil {
			return nil, err
		}
	}

	rt := moejs.NewRuntime(moejs.Options{
		MemoryLimit: moeMemoryLimit,
		Locale:      "zh-CN",
		Importer:    &moejs.Importer{Resolve: loader.resolve},
	})
	loop, err := eventloop.New(rt, eventloop.Options{
		OnError: func(err error) {
			i.logger("warn", i.manifest.ID, "MyGo 异步回调异常："+RedactText(err.Error()))
		},
	})
	if err != nil {
		return nil, fmt.Errorf("创建 MyGo 事件循环失败：%w", err)
	}
	fetchClient := i.guard.NewHTTPClient(moeFetchWait)
	api, err := webapi.Install(loop, webapi.Options{
		Client: fetchClient,
		Allow: func(req *http.Request) error {
			if req == nil || req.URL == nil {
				return ErrInvalidURL
			}
			_, err := i.guard.ValidateURL(req.URL.String())
			return err
		},
		Context: baseCtx,
	})
	if err != nil {
		loop.Terminate()
		return nil, fmt.Errorf("安装 MyGo Web API 失败：%w", err)
	}

	m := &moeRuntime{
		inst:   i,
		rt:     rt,
		loop:   loop,
		api:    api,
		mod:    linked,
		hooks:  map[string]moejs.Hook{},
		cancel: cancel,
	}
	for _, name := range linked.Exports() {
		if hook, herr := linked.Hook(name); herr == nil {
			m.hooks[name] = hook
		}
	}
	// MyGo Music plugins commonly put every hook on a default-exported object
	// instead of using named exports. Hook resolves those own properties once.
	for _, name := range []string{
		"home", "browse", "search", "stream", "remotePlay", "lyrics",
		"album", "artist", "playlist", "account", "signIn",
	} {
		if _, ok := m.hooks[name]; ok {
			continue
		}
		if hook, herr := linked.Hook("default", name); herr == nil {
			m.hooks[name] = hook
		}
	}
	if !i.manifest.HasCapability(domain.CapAuth) {
		if _, ok := m.hooks["signIn"]; ok {
			i.manifest.Capabilities = append(i.manifest.Capabilities, domain.CapAuth)
		}
	}
	if err := i.installMoeHost(m); err != nil {
		api.Close()
		loop.Terminate()
		return nil, err
	}
	if err := installMoeGlobals(rt, m, loader, entryRel); err != nil {
		api.Close()
		loop.Terminate()
		return nil, err
	}
	if err := rt.Load(linked); err != nil && !errors.Is(err, moejs.ErrModulePending) {
		api.Close()
		loop.Terminate()
		return nil, fmt.Errorf("加载 MyGo 插件失败：%w", err)
	}
	if err := loop.Start(); err != nil {
		api.Close()
		loop.Terminate()
		return nil, fmt.Errorf("启动 MyGo 事件循环失败：%w", err)
	}
	cleanup = false
	return m, nil
}

func installMoeGlobals(rt *moejs.Runtime, m *moeRuntime, loader *moeModuleLoader, entryRel string) error {
	script, err := moejs.CompileScript("musicforev-buffer-shim.js", moeBufferShim)
	if err != nil {
		return fmt.Errorf("编译 Buffer 兼容层失败：%w", err)
	}
	if _, err := rt.RunScript(script); err != nil {
		return fmt.Errorf("安装 Buffer 兼容层失败：%w", err)
	}
	requireFn := moejs.NativeFunc(func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		spec := strings.TrimSpace(moeString(args, 0))
		if spec == "" {
			return moejs.Undefined(), errors.New("require 需要模块路径")
		}
		if !strings.HasPrefix(spec, "./") && !strings.HasPrefix(spec, "../") {
			return moejs.Undefined(), fmt.Errorf("require 仅支持插件目录内相对路径，不支持 %q", spec)
		}
		base := path.Dir(entryRel)
		if base == "." {
			base = ""
		}
		rel := path.Clean(path.Join(base, spec))
		if rel == "." || rel == ".." || strings.HasPrefix(rel, "../") {
			return moejs.Undefined(), fmt.Errorf("require 路径 %q 越出插件根目录", spec)
		}
		candidates := []string{rel}
		if path.Ext(rel) == "" {
			candidates = append(candidates, rel+".json")
		}
		for _, cand := range candidates {
			if strings.ToLower(path.Ext(cand)) != ".json" {
				continue
			}
			full, err := ResolveContainedPath(m.inst.dir, cand)
			if err != nil {
				continue
			}
			raw, err := os.ReadFile(full)
			if err != nil {
				continue
			}
			if len(raw) > maxScriptBytes {
				return moejs.Undefined(), fmt.Errorf("JSON 模块 %q 超过大小上限", cand)
			}
			v, err := rt.ParseJSON(bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf")))
			if err != nil {
				return moejs.Undefined(), fmt.Errorf("解析 JSON 模块 %q 失败：%w", cand, err)
			}
			return v, nil
		}
		return moejs.Undefined(), fmt.Errorf("require 仅支持插件目录内 .json 模块，找不到 %q", spec)
	})
	if err := rt.SetGlobal("require", requireFn); err != nil {
		return err
	}
	_ = loader
	return nil
}

func moeString(args []moejs.Value, idx int) string {
	if idx < 0 || idx >= len(args) {
		return ""
	}
	return args[idx].String()
}

func moeArgToStruct(rt *moejs.Runtime, v moejs.Value, dst any) error {
	raw, err := rt.AppendJSON(nil, v)
	if err != nil {
		return err
	}
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return nil
	}
	return json.Unmarshal(raw, dst)
}

// legacyCryptoBridge reuses the v1 MyGo host crypto implementation for the two
// legacy algorithms that upstream plugins may still request (MD5 / SHA-1 and
// HMAC-SHA1). The compatibility implementations live in one place,
// runtime_mygo.go, and are never used for password storage or new security
// boundaries.
type legacyCryptoBridge struct {
	rt     *goja.Runtime
	crypto *goja.Object
}

func (i *Instance) newLegacyCryptoBridge() (bridge *legacyCryptoBridge, err error) {
	defer func() {
		if r := recover(); r != nil {
			bridge = nil
			err = fmt.Errorf("初始化兼容加密桥失败：%v", r)
		}
	}()
	rt := goja.New()
	host := rt.NewObject()
	if err := rt.Set("host", host); err != nil {
		return nil, err
	}
	if err := i.installMyGoBindings(rt); err != nil {
		return nil, fmt.Errorf("初始化兼容加密桥失败：%w", err)
	}
	hostVal := rt.Get("host")
	if hostVal == nil || goja.IsUndefined(hostVal) || goja.IsNull(hostVal) {
		return nil, errors.New("兼容加密桥缺少 host 对象")
	}
	cryptoVal := hostVal.ToObject(rt).Get("crypto")
	if cryptoVal == nil || goja.IsUndefined(cryptoVal) || goja.IsNull(cryptoVal) {
		return nil, errors.New("兼容加密桥缺少 host.crypto")
	}
	return &legacyCryptoBridge{rt: rt, crypto: cryptoVal.ToObject(rt)}, nil
}

func (b *legacyCryptoBridge) call(name string, args ...string) (string, error) {
	fnVal := b.crypto.Get(name)
	fn, ok := goja.AssertFunction(fnVal)
	if !ok {
		return "", fmt.Errorf("兼容加密函数 %s 不可用", name)
	}
	values := make([]goja.Value, len(args))
	for idx, arg := range args {
		values[idx] = b.rt.ToValue(arg)
	}
	res, err := fn(goja.Undefined(), values...)
	if err != nil {
		return "", err
	}
	if res == nil || goja.IsUndefined(res) || goja.IsNull(res) {
		return "", nil
	}
	return res.String(), nil
}

func (m *moeRuntime) legacyDigest(name string, args ...string) (string, error) {
	m.legacyMu.Lock()
	defer m.legacyMu.Unlock()
	if m.legacy == nil {
		bridge, err := m.inst.newLegacyCryptoBridge()
		if err != nil {
			return "", err
		}
		m.legacy = bridge
	}
	return m.legacy.call(name, args...)
}

func (i *Instance) installMoeHost(m *moeRuntime) error {
	rt := m.rt
	logFn := func(level string) moejs.NativeFunc {
		return func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			parts := make([]string, len(args))
			for idx, arg := range args {
				parts[idx] = arg.String()
			}
			i.logger(level, i.manifest.ID, RedactText(strings.Join(parts, " ")))
			return moejs.Undefined(), nil
		}
	}
	if err := rt.SetGlobal("console", map[string]any{
		"log":   logFn("info"),
		"info":  logFn("info"),
		"warn":  logFn("warn"),
		"error": logFn("error"),
	}); err != nil {
		return err
	}

	host := map[string]any{
		"platform": runtime.GOOS,
		"arch":     runtime.GOARCH,
		"dir":      i.dir,
		"dataDir":  i.dataDir,
		"language": moejs.NativeFunc(func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
			return moejs.String("zh-CN"), nil
		}),
	}

	locales := i.loadPluginLocales()
	host["t"] = moejs.NativeFunc(func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		key := moeString(args, 0)
		tmpl := key
		if translated, ok := locales[key]; ok && translated != "" {
			tmpl = translated
		}
		if len(args) > 1 && args[1].IsObject() {
			if vars, err := rt.ToGo(args[1]); err == nil {
				if obj, ok := vars.(map[string]any); ok {
					for k, v := range obj {
						tmpl = strings.ReplaceAll(tmpl, "{"+k+"}", fmt.Sprint(v))
					}
				}
			}
		}
		return moejs.String(tmpl), nil
	})

	host["setting"] = moejs.NativeFunc(func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		key := moeString(args, 0)
		for _, field := range i.manifest.Settings {
			if field.Key != key {
				continue
			}
			if field.Type == domain.SettingSecret {
				if i.secrets == nil {
					return moejs.Null(), nil
				}
				value, ok, err := i.secrets.Get(key)
				if err != nil {
					return moejs.Undefined(), err
				}
				if !ok {
					return moejs.Null(), nil
				}
				return moejs.String(value), nil
			}
			return moejs.String(i.settingsSnapshot()[key]), nil
		}
		return moejs.String(""), nil
	})

	storage := map[string]any{
		"get": moejs.NativeFunc(func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			key := moeString(args, 0)
			if i.kv == nil || key == "" {
				return moejs.Undefined(), nil
			}
			raw, ok, err := i.kv.GetPluginKV(i.hookCtx(), i.manifest.ID, key)
			if err != nil {
				return moejs.Undefined(), err
			}
			if !ok {
				return moejs.Undefined(), nil
			}
			v, err := rt.ParseJSON([]byte(raw))
			if err != nil {
				return moejs.String(raw), nil
			}
			return v, nil
		}),
		"set": moejs.NativeFunc(func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			key := moeString(args, 0)
			if i.kv == nil {
				return moejs.Undefined(), errors.New("plugin storage unavailable")
			}
			raw, err := rt.AppendJSON(nil, moejs.Arg(args, 1))
			if err != nil {
				return moejs.Undefined(), fmt.Errorf("host.storage.set 序列化失败：%w", err)
			}
			if err := i.kv.SetPluginKV(i.hookCtx(), i.manifest.ID, key, string(raw), i.kvQuota); err != nil {
				return moejs.Undefined(), err
			}
			return moejs.Undefined(), nil
		}),
		"delete": moejs.NativeFunc(func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			key := moeString(args, 0)
			if i.kv == nil || key == "" {
				return moejs.Undefined(), nil
			}
			return moejs.Undefined(), i.kv.DeletePluginKV(i.hookCtx(), i.manifest.ID, key)
		}),
	}
	storage["remove"] = storage["delete"]
	host["storage"] = storage

	host["crypto"] = map[string]any{
		"md5": moejs.NativeFunc(func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			out, err := m.legacyDigest("md5", moeString(args, 0))
			if err != nil {
				return moejs.Undefined(), err
			}
			return moejs.String(out), nil
		}),
		"sha1": moejs.NativeFunc(func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			out, err := m.legacyDigest("sha1", moeString(args, 0))
			if err != nil {
				return moejs.Undefined(), err
			}
			return moejs.String(out), nil
		}),
		"sha256": moejs.NativeFunc(func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			sum := sha256.Sum256([]byte(moeString(args, 0)))
			return moejs.String(hex.EncodeToString(sum[:])), nil
		}),
		"sha512": moejs.NativeFunc(func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			sum := sha512.Sum512([]byte(moeString(args, 0)))
			return moejs.String(hex.EncodeToString(sum[:])), nil
		}),
		"hmacSha1": moejs.NativeFunc(func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			out, err := m.legacyDigest("hmacSha1", moeString(args, 0), moeString(args, 1))
			if err != nil {
				return moejs.Undefined(), err
			}
			return moejs.String(out), nil
		}),
		"hmacSha256": moejs.NativeFunc(func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			mac := hmac.New(sha256.New, []byte(moeString(args, 0)))
			_, _ = mac.Write([]byte(moeString(args, 1)))
			return moejs.String(hex.EncodeToString(mac.Sum(nil))), nil
		}),
		"aesEcbEncrypt": moejs.NativeFunc(func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			out, err := aesECBEncryptHex([]byte(moeString(args, 0)), []byte(moeString(args, 1)))
			if err != nil {
				return moejs.Undefined(), err
			}
			return moejs.String(out), nil
		}),
		"aesEcbDecrypt": moejs.NativeFunc(func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			out, err := aesECBDecryptHex([]byte(moeString(args, 0)), moeString(args, 1))
			if err != nil {
				return moejs.Undefined(), err
			}
			return moejs.String(string(out)), nil
		}),
		"aesCbcEncrypt": moejs.NativeFunc(func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			enc, err := aesCBCEncrypt([]byte(moeString(args, 0)), []byte(moeString(args, 1)), []byte(moeString(args, 2)))
			if err != nil {
				return moejs.Undefined(), err
			}
			format := "base64"
			if len(args) > 3 && !args[3].IsNullish() {
				format = strings.ToLower(strings.TrimSpace(moeString(args, 3)))
			}
			if format == "hex" {
				return moejs.String(hex.EncodeToString(enc)), nil
			}
			return moejs.String(base64.StdEncoding.EncodeToString(enc)), nil
		}),
		"aesCbcDecrypt": moejs.NativeFunc(func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			format := "base64"
			if len(args) > 3 && !args[3].IsNullish() {
				format = strings.ToLower(strings.TrimSpace(moeString(args, 3)))
			}
			var raw []byte
			var err error
			if format == "hex" {
				raw, err = hex.DecodeString(strings.TrimSpace(moeString(args, 2)))
			} else {
				raw, err = base64.StdEncoding.DecodeString(strings.TrimSpace(moeString(args, 2)))
			}
			if err != nil {
				return moejs.Undefined(), err
			}
			plain, err := aesCBCDecrypt([]byte(moeString(args, 0)), []byte(moeString(args, 1)), raw)
			if err != nil {
				return moejs.Undefined(), err
			}
			return moejs.String(string(plain)), nil
		}),
		"rsaEncrypt": moejs.NativeFunc(func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			out, err := rsaNoPadHex([]byte(moeString(args, 0)), moeString(args, 1), moeString(args, 2))
			if err != nil {
				return moejs.Undefined(), err
			}
			return moejs.String(out), nil
		}),
	}

	host["removeDataDir"] = moejs.NativeFunc(func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		name := strings.TrimSpace(moeString(args, 0))
		if name == "" || path.Clean(filepath.ToSlash(name)) == "." {
			return moejs.Undefined(), errors.New("host.removeDataDir 需要插件数据目录内的子路径")
		}
		target, err := ResolveContainedPath(i.dataDir, name)
		if err != nil {
			return moejs.Undefined(), err
		}
		return moejs.Undefined(), os.RemoveAll(target)
	})

	openURLFn := func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		raw := strings.TrimSpace(moeString(args, 0))
		u, err := url.Parse(raw)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
			return moejs.Undefined(), errors.New("host.openURL 仅允许 http/https 地址")
		}
		if i.onOpenURL != nil {
			i.onOpenURL(u.String())
		}
		return moejs.Undefined(), nil
	}
	host["openURL"] = moejs.NativeFunc(openURLFn)
	host["openExternal"] = moejs.NativeFunc(openURLFn)

	host["readFile"] = moejs.NativeFunc(func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		rel := strings.TrimSpace(moeString(args, 0))
		if rel == "" {
			return moejs.Null(), nil
		}
		for _, root := range []string{i.dataDir, i.dir} {
			full, err := ResolveContainedPath(root, rel)
			if err != nil {
				continue
			}
			raw, err := os.ReadFile(full)
			if err != nil || len(raw) > maxScriptBytes {
				continue
			}
			return moejs.String(string(raw)), nil
		}
		return moejs.Null(), nil
	})
	host["writeFile"] = moejs.NativeFunc(func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		rel := strings.TrimSpace(moeString(args, 0))
		content := moeString(args, 1)
		if len(content) > maxScriptBytes {
			return moejs.Undefined(), errors.New("host.writeFile 写入内容超过上限")
		}
		if err := os.MkdirAll(i.dataDir, 0o755); err != nil {
			return moejs.Undefined(), err
		}
		full, err := ResolveContainedPath(i.dataDir, rel)
		if err != nil {
			return moejs.Undefined(), err
		}
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return moejs.Undefined(), err
		}
		return moejs.Undefined(), os.WriteFile(full, []byte(content), 0o644)
	})

	host["signInPrompt"] = moejs.NativeFunc(func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		if len(args) == 0 || args[0].IsNullish() {
			return moejs.Undefined(), nil
		}
		var prompt struct {
			QR   string `json:"qr"`
			Text string `json:"text"`
		}
		if err := moeArgToStruct(rt, args[0], &prompt); err != nil {
			return moejs.Undefined(), err
		}
		if i.onAuthPrompt != nil {
			qrContent := strings.TrimSpace(prompt.QR)
			var matrix [][]bool
			if qrContent != "" && len(qrContent) <= 1024 {
				if code, err := qrcode.New(qrContent, qrcode.Medium); err == nil {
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
		return moejs.Undefined(), nil
	})

	host["waitForRedirect"] = moejs.NativeFunc(func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		promise, settle := m.loop.NewPromise()
		var opts struct {
			Port    int    `json:"port"`
			Path    string `json:"path"`
			Timeout int64  `json:"timeout"`
			Page    string `json:"page"`
		}
		if len(args) > 0 && !args[0].IsNullish() {
			if err := moeArgToStruct(rt, args[0], &opts); err != nil {
				settle(func(rt *moejs.Runtime) (moejs.Value, error) { return moejs.Undefined(), err })
				return promise, nil
			}
		}
		if opts.Port < 0 || opts.Port > 65535 {
			settle(func(rt *moejs.Runtime) (moejs.Value, error) {
				return moejs.Undefined(), errors.New("waitForRedirect: invalid port")
			})
			return promise, nil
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
		ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", opts.Port))
		if err != nil {
			settle(func(rt *moejs.Runtime) (moejs.Value, error) {
				return moejs.Undefined(), fmt.Errorf("waitForRedirect 监听失败：%w", err)
			})
			return promise, nil
		}
		hookCtx := i.hookCtx()
		go func() {
			resultCh := make(chan map[string]any, 1)
			var once sync.Once
			srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if callbackPath != "/" && r.URL.Path != callbackPath {
					http.NotFound(w, r)
					return
				}
				query := make(map[string]any, len(r.URL.Query()))
				for k, vals := range r.URL.Query() {
					if len(vals) > 0 {
						query[k] = vals[0]
					}
				}
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				_, _ = w.Write([]byte(pageHTML))
				once.Do(func() {
					resultCh <- query
				})
			})}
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
				settle(func(rt *moejs.Runtime) (moejs.Value, error) { return rt.FromGo(res) })
			case <-timer.C:
				settle(func(rt *moejs.Runtime) (moejs.Value, error) {
					return moejs.Undefined(), errors.New("等待登录回调超时")
				})
			case <-hookCtx.Done():
				settle(func(rt *moejs.Runtime) (moejs.Value, error) {
					return moejs.Undefined(), mapCtxErr(hookCtx.Err())
				})
			case <-i.stopCh:
			}
		}()
		return promise, nil
	})

	host["webSignIn"] = moejs.NativeFunc(func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		promise, settle := m.loop.NewPromise()
		if i.onWebSignIn == nil {
			settle(func(rt *moejs.Runtime) (moejs.Value, error) {
				return moejs.Undefined(), errors.New("宿主未配置网页登录窗口")
			})
			return promise, nil
		}
		var dto struct {
			URL       string          `json:"url"`
			Title     string          `json:"title"`
			CookiesOf json.RawMessage `json:"cookiesOf"`
			Until     json.RawMessage `json:"until"`
			UserAgent string          `json:"userAgent"`
		}
		if len(args) > 0 && !args[0].IsNullish() {
			if err := moeArgToStruct(rt, args[0], &dto); err != nil {
				settle(func(rt *moejs.Runtime) (moejs.Value, error) { return moejs.Undefined(), err })
				return promise, nil
			}
		}
		rawURL := strings.TrimSpace(dto.URL)
		u, err := url.Parse(rawURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
			settle(func(rt *moejs.Runtime) (moejs.Value, error) {
				return moejs.Undefined(), errors.New("host.webSignIn 仅允许 http/https 登录页")
			})
			return promise, nil
		}
		cookiesOf := moeCookiesOf(dto.CookiesOf)
		until := moeUntil(dto.Until)
		for _, target := range cookiesOf {
			if _, err := i.guard.ValidateURL(target); err != nil {
				settle(func(rt *moejs.Runtime) (moejs.Value, error) { return moejs.Undefined(), err })
				return promise, nil
			}
		}
		req := domain.PluginWebSignInRequest{
			PluginID:  i.manifest.ID,
			Title:     strings.TrimSpace(dto.Title),
			URL:       u.String(),
			CookiesOf: cookiesOf,
			Until:     until,
			UserAgent: strings.TrimSpace(dto.UserAgent),
		}
		if req.Title == "" {
			req.Title = i.manifest.Name + " 登录"
		}
		hookCtx := i.hookCtx()
		go func() {
			res, err := i.onWebSignIn(hookCtx, req)
			settle(func(rt *moejs.Runtime) (moejs.Value, error) {
				if err != nil {
					return moejs.Undefined(), err
				}
				return rt.FromGo(map[string]any{
					"cookie":  res.Cookie,
					"cookies": res.Cookies,
					"url":     res.URL,
				})
			})
		}()
		return promise, nil
	})

	host["spawn"] = moejs.NativeFunc(func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		if i.procs == nil {
			return moejs.Undefined(), errors.New("受控子进程不可用")
		}
		command := moeString(args, 0)
		var cmdArgs []string
		if len(args) > 1 && !args[1].IsNullish() {
			if err := moeArgToStruct(rt, args[1], &cmdArgs); err != nil {
				return moejs.Undefined(), errors.New("host.spawn args must be an array of strings")
			}
		}
		proc, err := i.procs.Spawn(command, cmdArgs)
		if err != nil {
			return moejs.Undefined(), err
		}
		return m.wrapMoeProcess(proc)
	})

	host["random"] = map[string]any{
		"hex": moejs.NativeFunc(func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			size := 16
			if len(args) > 0 && !args[0].IsNullish() {
				size = int(args[0].AsNumber())
			}
			if size < 4 || size > 64 {
				return moejs.Undefined(), errors.New("host.random.hex 字节长度必须在 4–64 之间")
			}
			buf := make([]byte, size)
			if _, err := cryptorand.Read(buf); err != nil {
				return moejs.Undefined(), err
			}
			return moejs.String(hex.EncodeToString(buf)), nil
		}),
	}

	host["secrets"] = map[string]any{
		"get": moejs.NativeFunc(func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			if !i.manifest.Permissions.Secrets || i.secrets == nil {
				return moejs.Undefined(), errors.New("插件未声明 permissions.secrets 权限")
			}
			value, ok, err := i.secrets.Get(moeString(args, 0))
			if err != nil {
				return moejs.Undefined(), err
			}
			if !ok {
				return moejs.Null(), nil
			}
			return moejs.String(value), nil
		}),
		"set": moejs.NativeFunc(func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			if !i.manifest.Permissions.Secrets || i.secrets == nil {
				return moejs.Undefined(), errors.New("插件未声明 permissions.secrets 权限")
			}
			return moejs.Undefined(), i.secrets.Set(moeString(args, 0), moeString(args, 1))
		}),
		"delete": moejs.NativeFunc(func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			if !i.manifest.Permissions.Secrets || i.secrets == nil {
				return moejs.Undefined(), errors.New("插件未声明 permissions.secrets 权限")
			}
			return moejs.Undefined(), i.secrets.Delete(moeString(args, 0))
		}),
	}

	host["http"] = map[string]any{
		"fetch": moejs.NativeFunc(func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			return i.moeHostFetch(m, args)
		}),
	}
	host["log"] = map[string]any{
		"info":  logFn("info"),
		"warn":  logFn("warn"),
		"error": logFn("error"),
	}

	return rt.SetGlobal("host", host)
}

func moeCookiesOf(raw json.RawMessage) []string {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return nil
	}
	var single string
	if json.Unmarshal(raw, &single) == nil {
		if strings.TrimSpace(single) != "" {
			return []string{strings.TrimSpace(single)}
		}
		return nil
	}
	var list []string
	if json.Unmarshal(raw, &list) == nil {
		out := make([]string, 0, len(list))
		for _, item := range list {
			if item = strings.TrimSpace(item); item != "" {
				out = append(out, item)
			}
		}
		return out
	}
	return nil
}

func moeUntil(raw json.RawMessage) string {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return ""
	}
	var single string
	if json.Unmarshal(raw, &single) == nil {
		return strings.TrimSpace(single)
	}
	var list []string
	if json.Unmarshal(raw, &list) == nil {
		for _, item := range list {
			if item = strings.TrimSpace(item); item != "" {
				return item
			}
		}
	}
	return ""
}

func (m *moeRuntime) wrapMoeProcess(proc *managedProcess) (moejs.Value, error) {
	return m.rt.FromGo(map[string]any{
		"pid": proc.PID(),
		"write": moejs.NativeFunc(func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			return moejs.Undefined(), proc.Write(moeString(args, 0))
		}),
		"closeStdin": moejs.NativeFunc(func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
			proc.CloseStdin()
			return moejs.Undefined(), nil
		}),
		"kill": moejs.NativeFunc(func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
			proc.Kill()
			return moejs.Undefined(), nil
		}),
		"errorOutput": moejs.NativeFunc(func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
			return moejs.String(proc.ErrorOutput()), nil
		}),
		"readLine": moejs.NativeFunc(func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
			promise, settle := m.loop.NewPromise()
			go func() {
				line, ok := <-proc.lines
				settle(func(rt *moejs.Runtime) (moejs.Value, error) {
					if !ok || line.eof {
						return moejs.Null(), nil
					}
					return moejs.String(line.text), nil
				})
			}()
			return promise, nil
		}),
		"wait": moejs.NativeFunc(func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
			promise, settle := m.loop.NewPromise()
			go func() {
				<-proc.waitDone
				code := proc.ExitCode()
				settle(func(rt *moejs.Runtime) (moejs.Value, error) {
					return rt.FromGo(code)
				})
			}()
			return promise, nil
		}),
	})
}

func (i *Instance) moeHostFetch(m *moeRuntime, args []moejs.Value) (moejs.Value, error) {
	var spec fetchReqSpec
	arg := moejs.Arg(args, 0)
	if arg.IsString() {
		spec.URL = arg.String()
	} else {
		if err := moeArgToStruct(m.rt, arg, &spec); err != nil {
			return moejs.Undefined(), fmt.Errorf("无效的 fetch 请求参数：%w", err)
		}
	}
	if _, err := i.guard.ValidateURL(spec.URL); err != nil {
		return moejs.Undefined(), err
	}
	method := strings.ToUpper(strings.TrimSpace(spec.Method))
	if method == "" {
		method = http.MethodGet
	}
	if !allowedHTTPMethods[method] {
		return moejs.Undefined(), fmt.Errorf("不支持的 HTTP 方法 %q", method)
	}
	if len(spec.Body) > maxFetchReqBodyBytes {
		return moejs.Undefined(), fmt.Errorf("请求体大小超过上限（%d MiB）", maxFetchReqBodyBytes/(1024*1024))
	}
	timeout := defaultFetchTimeout
	if spec.TimeoutMS > 0 {
		timeout = min(time.Duration(spec.TimeoutMS)*time.Millisecond, maxFetchTimeout)
	}
	reqCtx, cancel := context.WithTimeout(i.hookCtx(), timeout)
	defer cancel()
	var body io.Reader
	if spec.Body != "" {
		body = strings.NewReader(spec.Body)
	}
	req, err := http.NewRequestWithContext(reqCtx, method, spec.URL, body)
	if err != nil {
		return moejs.Undefined(), ErrInvalidURL
	}
	applySafeHeaders(req.Header, spec.Headers)
	client := i.fetchClient
	if strings.EqualFold(strings.TrimSpace(spec.Redirect), "manual") {
		cp := *i.fetchClient
		cp.CheckRedirect = func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}
		client = &cp
	}
	resp, err := client.Do(req)
	if err != nil {
		return moejs.Undefined(), fmt.Errorf("请求 %s 失败：%s", RedactURL(spec.URL), RedactText(err.Error()))
	}
	defer resp.Body.Close()
	rawBody, err := readBoundedAll(resp.Body, maxFetchRespBytes)
	if err != nil {
		return moejs.Undefined(), fmt.Errorf("读取 %s 响应体超过上限", RedactURL(spec.URL))
	}
	bodyText := string(rawBody)
	if strings.EqualFold(spec.ResponseType, "base64") {
		bodyText = base64.StdEncoding.EncodeToString(rawBody)
	}
	headers := make(map[string]string, len(resp.Header))
	for k, vals := range resp.Header {
		headers[strings.ToLower(k)] = strings.Join(vals, ", ")
	}
	finalURL := ""
	if resp.Request != nil && resp.Request.URL != nil {
		cp := *resp.Request.URL
		cp.User = nil
		finalURL = cp.String()
	}
	return m.rt.FromGo(map[string]any{
		"ok":          resp.StatusCode >= 200 && resp.StatusCode < 300,
		"status":      resp.StatusCode,
		"statusText":  resp.Status,
		"url":         finalURL,
		"headers":     headers,
		"_setCookies": append([]string(nil), resp.Header.Values("Set-Cookie")...),
		"body":        bodyText,
		"text": moejs.NativeFunc(func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
			return moejs.String(bodyText), nil
		}),
		"json": moejs.NativeFunc(func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
			var parsed any
			if err := json.Unmarshal(rawBody, &parsed); err != nil {
				return moejs.Undefined(), fmt.Errorf("解析 JSON 响应失败：%w", err)
			}
			return m.rt.FromGo(parsed)
		}),
	})
}

func moeRejectionMessage(rt *moejs.Runtime, val moejs.Value) string {
	return moeRejectionMessageDepth(rt, val, 0)
}

func moeRejectionMessageDepth(rt *moejs.Runtime, val moejs.Value, depth int) string {
	if !val.IsObject() {
		return val.String()
	}
	msg := ""
	if mv, err := rt.Get(val, "message"); err == nil && !mv.IsNullish() {
		msg = mv.String()
	}
	if depth < 3 {
		if cv, err := rt.Get(val, "cause"); err == nil && !cv.IsNullish() {
			cause := moeRejectionMessageDepth(rt, cv, depth+1)
			if cause != "" && cause != "[object Object]" && cause != msg {
				if display := val.String(); msg == "" || msg == display || msg == "fetch failed" {
					msg = cause
				} else {
					msg += ": " + cause
				}
			}
		}
	}
	if msg == "" || msg == "[object Object]" {
		msg = val.String()
	}
	return msg
}

func (i *Instance) callMoeHook(ctx context.Context, name string, args ...any) (any, error) {
	m := i.currentMoeRuntime()
	if m == nil {
		return nil, errors.New("MyGo 运行时尚未初始化")
	}
	type callResult struct {
		raw []byte
		err error
	}
	resultCh := make(chan callResult, 1)
	var once sync.Once
	finish := func(res callResult) {
		once.Do(func() { resultCh <- res })
	}
	accepted := m.loop.RunOnLoop(func(rt *moejs.Runtime) {
		hook, ok := m.hooks[name]
		if !ok {
			finish(callResult{err: fmt.Errorf("插件 %s 未实现 %s() 钩子", i.manifest.ID, name)})
			return
		}
		jsArgs := make([]moejs.Value, len(args))
		for idx, arg := range args {
			v, err := rt.FromGo(arg)
			if err != nil {
				finish(callResult{err: err})
				return
			}
			jsArgs[idx] = v
		}
		res, err := rt.Call(hook, jsArgs...)
		if err != nil {
			finish(callResult{err: m.formatMoeError(err)})
			return
		}
		thenVal, err := rt.Get(res, "then")
		if err != nil {
			finish(callResult{err: m.formatMoeError(err)})
			return
		}
		if thenVal.IsObject() && thenVal.AsObject().IsCallable() {
			okFn := rt.Function("ok", 1, func(_ *moejs.Realm, _ moejs.Value, cbArgs []moejs.Value) (moejs.Value, error) {
				raw, err := rt.AppendJSON(nil, moejs.Arg(cbArgs, 0))
				finish(callResult{raw: raw, err: err})
				return moejs.Undefined(), nil
			})
			badFn := rt.Function("bad", 1, func(_ *moejs.Realm, _ moejs.Value, cbArgs []moejs.Value) (moejs.Value, error) {
				val := moejs.Arg(cbArgs, 0)
				code, msg := "", moeRejectionMessage(rt, val)
				if val.IsObject() {
					if cv, err := rt.Get(val, "code"); err == nil && !cv.IsNullish() {
						code = cv.String()
					}
				}
				if code != "" {
					msg = code + ": " + msg
				}
				finish(callResult{err: fmt.Errorf("插件 %s.%s 失败：%s", i.manifest.ID, name, RedactText(msg))})
				return moejs.Undefined(), nil
			})
			if _, err := rt.CallFunction(thenVal, res, okFn, badFn); err != nil {
				finish(callResult{err: m.formatMoeError(err)})
			}
			return
		}
		raw, err := rt.AppendJSON(nil, res)
		finish(callResult{raw: raw, err: err})
	})
	if !accepted {
		return nil, errPluginClosed
	}
	select {
	case res := <-resultCh:
		if res.err != nil {
			return nil, res.err
		}
		if len(res.raw) == 0 || bytes.Equal(bytes.TrimSpace(res.raw), []byte("null")) {
			return nil, nil
		}
		var out any
		if err := json.Unmarshal(res.raw, &out); err != nil {
			return nil, err
		}
		return out, nil
	case <-ctx.Done():
		m.interrupt(mapCtxErr(ctx.Err()))
		go m.close()
		return nil, mapCtxErr(ctx.Err())
	case <-i.stopCh:
		return nil, errPluginClosed
	}
}

func (m *moeRuntime) formatMoeError(err error) error {
	var interrupted *moejs.InterruptedError
	if errors.As(err, &interrupted) {
		m.markFailed()
		if inner, ok := interrupted.Value.(error); ok {
			return inner
		}
		return errHookTimeout
	}
	if ctxErr := mapCtxErr(err); ctxErr != err {
		return ctxErr
	}
	var ex *moejs.Exception
	if errors.As(err, &ex) {
		return errors.New(RedactText(ex.Message()))
	}
	if errors.Is(err, moejs.ErrHookNotFound) || errors.Is(err, moejs.ErrNotCallable) {
		return fmt.Errorf("插件 %s 导出的 %s 不是可调用函数", m.inst.manifest.ID, "hook")
	}
	return errors.New(RedactText(err.Error()))
}
