package plugin

import (
	"context"
	cryptorand "crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/dop251/goja"
	qrcode "github.com/skip2/go-qrcode"

	"musicforev/internal/cache"
	"musicforev/internal/domain"
	"musicforev/internal/plugin/mygocompat"
	"musicforev/internal/source"
)

const (
	defaultHookTimeout   = 12 * time.Second
	defaultFetchTimeout  = 10 * time.Second
	maxFetchTimeout      = 30 * time.Second
	maxFetchRespBytes    = 4 * 1024 * 1024
	maxFetchReqBodyBytes = 1 * 1024 * 1024
	maxScriptBytes       = 4 * 1024 * 1024
	maxCallStackSize     = 256
)

var (
	errHookTimeout  = errors.New("插件脚本执行超时，已强制中断")
	errPluginClosed = errors.New("插件已停止或正在重载")
	blockedReqHdrs  = map[string]bool{
		"host":              true,
		"content-length":    true,
		"transfer-encoding": true,
		"connection":        true,
		"upgrade":           true,
		"proxy-connection":  true,
		"te":                true,
	}
	allowedHTTPMethods = map[string]bool{
		http.MethodGet:    true,
		http.MethodPost:   true,
		http.MethodPut:    true,
		http.MethodPatch:  true,
		http.MethodDelete: true,
		http.MethodHead:   true,
	}
)

// KVStore provides plugin-scoped persistent non-secret key-value storage.
type KVStore interface {
	GetPluginKV(ctx context.Context, pluginID, key string) (string, bool, error)
	SetPluginKV(ctx context.Context, pluginID, key, value string, quotaBytes int) error
	DeletePluginKV(ctx context.Context, pluginID, key string) error
}

// InstanceOptions configures a single isolated goja plugin runtime instance.
type InstanceOptions struct {
	Manifest      domain.PluginManifest
	Dir           string
	DataDir       string
	Settings      map[string]string
	LocalGrants   []string
	ProcessGrants []string
	KV            KVStore
	KVQuotaBytes  int
	Secrets       *ScopedSecrets
	Cache         *cache.Manager
	AACSupported  bool
	HookTimeout   time.Duration
	Logger        func(level, pluginID, message string)
	OnNotice      func(string)
	OnAuthPrompt  func(pluginID string, session domain.PluginAuthSession)
	OnOpenURL     func(rawURL string)
	OnWebSignIn   func(ctx context.Context, req domain.PluginWebSignInRequest) (domain.PluginWebSignInResult, error)
}

type runtimeJob struct {
	ctx  context.Context
	fn   func(ctx context.Context) (any, error)
	done chan runtimeResult
}

type runtimeResult struct {
	val any
	err error
}

// resolvedStreamTTL keeps freshly resolved candidates (typically signed CDN links) in
// memory long enough to cover the gap between prewarming the next track and the user
// actually switching to it. Signed links outlive this window by a wide margin.
const (
	resolvedStreamTTL        = 2 * time.Minute
	maxResolvedStreamEntries = 256
)

type streamResolveKey struct {
	itemID  string
	quality string
}

type resolvedStreamEntry struct {
	candidates []domain.StreamCandidate
	expires    time.Time
}

type streamResolveCall struct {
	done chan struct{}
	err  error
}

// Instance executes one plugin's JavaScript hooks sequentially on a dedicated goja.Runtime goroutine
// with cooperative/interruptible deadlines, redacted logging, and controlled allowlisted subprocesses.
type Instance struct {
	manifest       domain.PluginManifest
	dir            string
	dataDir        string
	scriptSource   string
	guard          *NetGuard
	mediaGuard     *NetGuard
	procs          *ProcessManager
	fetchClient    *http.Client
	streamClient   *http.Client
	loopbackClient *http.Client

	// coverClient is shared by every artwork request of this plugin. A fresh
	// client per cover would resolve DNS and handshake TLS again for each of the
	// dozens of images a search page loads, which is why rows used to fill in
	// slowly or not at all on a busy network.
	coverClientMu sync.Mutex
	coverClient   *http.Client
	kv            KVStore
	kvQuota       int
	secrets       *ScopedSecrets
	cacheMgr      *cache.Manager
	aacSupported  bool
	hookTimeout   time.Duration
	logger        func(level, pluginID, message string)
	onNotice      func(string)
	onAuthPrompt  func(pluginID string, session domain.PluginAuthSession)
	onOpenURL     func(rawURL string)
	onWebSignIn   func(ctx context.Context, req domain.PluginWebSignInRequest) (domain.PluginWebSignInResult, error)

	settingsMu sync.RWMutex
	settings   map[string]string

	// resolveMu guards the short-lived resolved-stream cache. Signed track URLs are
	// expensive to obtain, so prewarming and playback share one lookup instead of
	// resolving the same track twice in a row.
	resolveMu        sync.Mutex
	resolvedStreams  map[streamResolveKey]resolvedStreamEntry
	resolvingStreams map[streamResolveKey]*streamResolveCall

	rtMu    sync.Mutex
	rt      *goja.Runtime
	exports *goja.Object
	rtDirty bool

	moeMu sync.Mutex
	mygo  *moeRuntime

	timersMu    sync.Mutex
	nextTimerID int64
	timers      map[int64]*time.Timer
	intervals   map[int64]chan struct{}

	activeCtx context.Context
	jobs      chan runtimeJob
	events    chan func()
	stopCh    chan struct{}
	doneCh    chan struct{}
	closeOnce sync.Once
}

// NewInstance reads the manifest-declared main JS file safely within opts.Dir, starts the serialized runtime
// worker goroutine, and evaluates the module exports under the configured hook timeout.
func NewInstance(opts InstanceOptions) (*Instance, error) {
	mainPath, err := ResolveContainedPath(opts.Dir, opts.Manifest.Main)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(mainPath)
	if err != nil {
		return nil, fmt.Errorf("打开插件入口脚本失败：%w", err)
	}
	rawScript, readErr := readBoundedAll(f, maxScriptBytes)
	_ = f.Close()
	if readErr != nil {
		return nil, fmt.Errorf("读取插件入口脚本失败：%w", readErr)
	}
	hookTimeout := opts.HookTimeout
	if hookTimeout <= 0 {
		hookTimeout = defaultHookTimeout
	}
	quota := opts.KVQuotaBytes
	if quota <= 0 {
		quota = domain.DefaultPluginKVQuotaBytes
	}
	logger := opts.Logger
	if logger == nil {
		logger = defaultPluginLog
	}
	guard := NewNetGuard(opts.Manifest.Permissions.Network, opts.Manifest.Permissions.LocalNetwork, opts.LocalGrants)
	guard.SetAllowAllPublic(opts.Manifest.Permissions.AllowAllPublic)
	mediaGuard := guard
	if opts.Manifest.Runtime == domain.PluginRuntimeMyGoMusic {
		// MyGo Music plugins declare permissions.network for JS fetch() calls while returning
		// audio streams and cover imageUrl links hosted on public CDN edges (e.g. *.music.126.net).
		// Allow public CDN hosts for media/covers while preserving strict loopback/LAN SSRF blocking.
		mediaGuard = NewNetGuard(opts.Manifest.Permissions.Network, opts.Manifest.Permissions.LocalNetwork, opts.LocalGrants)
		mediaGuard.SetAllowAllPublic(true)
	}
	dataDir := strings.TrimSpace(opts.DataDir)
	if dataDir == "" {
		dataDir = filepath.Join(filepath.Dir(filepath.Clean(opts.Dir)), ".plugin-data", opts.Manifest.ID)
	}
	procs := newProcessManager(opts.Dir, dataDir, opts.Manifest.Permissions.Process, opts.ProcessGrants)
	inst := &Instance{
		manifest:       opts.Manifest.Clone(),
		dir:            filepath.Clean(opts.Dir),
		dataDir:        filepath.Clean(dataDir),
		scriptSource:   string(rawScript),
		guard:          guard,
		mediaGuard:     mediaGuard,
		procs:          procs,
		fetchClient:    guard.NewHTTPClient(defaultFetchTimeout),
		streamClient:   mediaGuard.NewStreamingHTTPClient(),
		loopbackClient: newLoopbackProxyClient(procs),
		kv:             opts.KV,
		kvQuota:        quota,
		secrets:        opts.Secrets,
		cacheMgr:       opts.Cache,
		aacSupported:   opts.AACSupported,
		hookTimeout:    hookTimeout,
		logger:         logger,
		onNotice:       opts.OnNotice,
		onAuthPrompt:   opts.OnAuthPrompt,
		onOpenURL:      opts.OnOpenURL,
		onWebSignIn:    opts.OnWebSignIn,
		settings:       filterPublicSettings(opts.Manifest, opts.Settings),
		rtDirty:        true,
		timers:         map[int64]*time.Timer{},
		intervals:      map[int64]chan struct{}{},
		jobs:           make(chan runtimeJob),
		events:         make(chan func(), 64),
		stopCh:         make(chan struct{}),
		doneCh:         make(chan struct{}),
	}
	go inst.runLoop()

	initCtx, cancel := context.WithTimeout(context.Background(), hookTimeout)
	defer cancel()
	if _, err := inst.submit(initCtx, func(ctx context.Context) (any, error) {
		return nil, inst.ensureRuntimeOnWorker(ctx)
	}); err != nil {
		inst.Close()
		return nil, err
	}
	return inst, nil
}

func defaultPluginLog(level, pluginID, msg string) {
	log.Printf("[plugin:%s] %s: %s", pluginID, strings.ToUpper(level), RedactText(msg))
}

func filterPublicSettings(m domain.PluginManifest, raw map[string]string) map[string]string {
	out := make(map[string]string, len(m.Settings))
	for _, field := range m.Settings {
		if field.Type == domain.SettingSecret {
			continue
		}
		if v, ok := raw[field.Key]; ok {
			out[field.Key] = v
		} else if field.Default != "" {
			out[field.Key] = field.Default
		}
	}
	return out
}

// ID returns the plugin's canonical source identifier.
func (i *Instance) ID() string { return i.manifest.ID }

// Name returns the plugin's display name.
func (i *Instance) Name() string { return i.manifest.Name }

// Manifest returns a detached copy of the validated manifest.
func (i *Instance) Manifest() domain.PluginManifest { return i.manifest.Clone() }

// SetSettings updates non-secret settings exposed through host.settings.get().
func (i *Instance) SetSettings(values map[string]string) {
	filtered := filterPublicSettings(i.manifest, values)
	i.settingsMu.Lock()
	i.settings = filtered
	i.settingsMu.Unlock()
}

// SetLocalGrants updates the plugin's user-approved local/LAN hosts immediately.
func (i *Instance) SetLocalGrants(grants []string) {
	i.guard.SetLocalGrants(grants)
	if i.mediaGuard != nil && i.mediaGuard != i.guard {
		i.mediaGuard.SetLocalGrants(grants)
	}
}

// SetProcessGrants updates the plugin's user-approved external executable allowlist immediately.
func (i *Instance) SetProcessGrants(grants []string) {
	if i.procs != nil {
		i.procs.SetGrants(grants)
	}
}

// IsMyGo reports whether this plugin runs under the MyGo Music compatibility runtime.
func (i *Instance) IsMyGo() bool { return i.isMyGo() }

func (i *Instance) settingsSnapshot() map[string]string {
	i.settingsMu.RLock()
	defer i.settingsMu.RUnlock()
	return maps.Clone(i.settings)
}

// CoverHTTPClient is the shared client for artwork downloads. One client per
// plugin keeps CDN connections (DNS, TCP, TLS) alive across a whole page of
// covers instead of paying the handshake for every image.
func (i *Instance) CoverHTTPClient() *http.Client {
	i.coverClientMu.Lock()
	defer i.coverClientMu.Unlock()
	if i.coverClient != nil {
		return i.coverClient
	}
	g := i.mediaGuard
	if g == nil {
		g = i.guard
	}
	client := g.NewHTTPClient(10 * time.Second)
	if tr, ok := client.Transport.(*http.Transport); ok {
		// A search page asks for many images from one CDN host at once.
		tr.MaxIdleConnsPerHost = 8
	}
	i.coverClient = client
	return client
}

// Close interrupts any running hook, stops timers and child processes, tears
// down the worker goroutine, and releases pooled network connections.
func (i *Instance) Close() {
	i.closeOnce.Do(func() {
		close(i.stopCh)
		i.cancelAllTimers()
		if i.procs != nil {
			i.procs.CloseAll()
		}
		i.interruptActive(errPluginClosed)
		i.closeMoeRuntime()
		<-i.doneCh
		i.fetchClient.CloseIdleConnections()
		i.streamClient.CloseIdleConnections()
		i.coverClientMu.Lock()
		coverClient := i.coverClient
		i.coverClientMu.Unlock()
		if coverClient != nil {
			coverClient.CloseIdleConnections()
		}
		if i.loopbackClient != nil {
			i.loopbackClient.CloseIdleConnections()
		}
	})
}

func (i *Instance) cancelAllTimers() {
	i.timersMu.Lock()
	for id, t := range i.timers {
		t.Stop()
		delete(i.timers, id)
	}
	for id, ch := range i.intervals {
		close(ch)
		delete(i.intervals, id)
	}
	i.timersMu.Unlock()
}

func (i *Instance) postEvent(cb func()) {
	if cb == nil {
		return
	}
	select {
	case i.events <- cb:
	case <-i.stopCh:
	}
}

func newLoopbackProxyClient(procs *ProcessManager) *http.Client {
	dialer := &net.Dialer{Timeout: 5 * time.Second, KeepAlive: 15 * time.Second}
	tr := &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			if procs == nil || !procs.IsPluginLoopbackHost(addr) {
				return nil, ErrLocalNetworkDenied
			}
			return dialer.DialContext(ctx, network, addr)
		},
		MaxIdleConns:        8,
		MaxIdleConnsPerHost: 4,
		IdleConnTimeout:     30 * time.Second,
		DisableCompression:  true,
		ForceAttemptHTTP2:   false,
		ReadBufferSize:      64 * 1024,
	}
	return &http.Client{
		Transport: tr,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return errors.New("plugin local proxy stream may not redirect")
		},
	}
}

func (i *Instance) interruptActive(reason error) {
	i.moeMu.Lock()
	mygo := i.mygo
	i.moeMu.Unlock()
	if mygo != nil {
		mygo.interrupt(reason)
	}
	i.rtMu.Lock()
	rt := i.rt
	i.rtMu.Unlock()
	if rt != nil {
		rt.Interrupt(reason)
	}
}

func (i *Instance) runLoop() {
	defer close(i.doneCh)
	for {
		select {
		case <-i.stopCh:
			return
		case cb := <-i.events:
			i.runEventOnWorker(cb)
		case job := <-i.jobs:
			val, err := i.executeWithWatchdog(job.ctx, job.fn)
			job.done <- runtimeResult{val: val, err: err}
		}
	}
}

func (i *Instance) runEventOnWorker(cb func()) {
	if cb == nil {
		return
	}
	i.rtMu.Lock()
	ready := i.rt != nil && !i.rtDirty
	i.rtMu.Unlock()
	if !ready {
		return
	}
	defer func() {
		if r := recover(); r != nil {
			i.logger("warn", i.manifest.ID, "async callback exception: "+RedactText(fmt.Sprint(r)))
		}
	}()
	cb()
}

func (i *Instance) executeWithWatchdog(ctx context.Context, fn func(context.Context) (any, error)) (val any, err error) {
	if ctx.Err() != nil {
		return nil, mapCtxErr(ctx.Err())
	}
	done := make(chan struct{})
	watchDone := make(chan struct{})
	go func() {
		defer close(watchDone)
		select {
		case <-done:
		case <-ctx.Done():
			select {
			case <-done:
				return
			default:
			}
			i.interruptActive(mapCtxErr(ctx.Err()))
		case <-i.stopCh:
			i.interruptActive(errPluginClosed)
		}
	}()
	i.activeCtx = ctx
	defer func() {
		i.activeCtx = nil
		close(done)
		<-watchDone
		if r := recover(); r != nil {
			i.rtMu.Lock()
			i.rtDirty = true
			i.rtMu.Unlock()
			err = fmt.Errorf("插件内部异常：%s", RedactText(fmt.Sprint(r)))
			return
		}
		i.rtMu.Lock()
		rt := i.rt
		dirty := i.rtDirty
		i.rtMu.Unlock()
		if rt != nil && !dirty {
			rt.ClearInterrupt()
		}
	}()
	return fn(ctx)
}

func mapCtxErr(err error) error {
	if errors.Is(err, context.DeadlineExceeded) {
		return errHookTimeout
	}
	return err
}

func (i *Instance) submit(ctx context.Context, fn func(context.Context) (any, error)) (any, error) {
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, i.hookTimeout)
		defer cancel()
	}
	job := runtimeJob{
		ctx:  ctx,
		fn:   fn,
		done: make(chan runtimeResult, 1),
	}
	select {
	case <-i.stopCh:
		return nil, errPluginClosed
	case <-ctx.Done():
		return nil, mapCtxErr(ctx.Err())
	case i.jobs <- job:
	}
	select {
	case res := <-job.done:
		return res.val, res.err
	case <-ctx.Done():
		return nil, mapCtxErr(ctx.Err())
	case <-i.stopCh:
		return nil, errPluginClosed
	}
}

func (i *Instance) ensureRuntimeOnWorker(ctx context.Context) error {
	if i.isMyGo() {
		return i.ensureMoeRuntimeOnWorker(ctx)
	}
	i.rtMu.Lock()
	clean := i.rt != nil && !i.rtDirty
	i.rtMu.Unlock()
	if clean {
		return nil
	}

	scriptSource := i.scriptSource
	if i.isMyGo() {
		transformed, err := mygocompat.Transform(i.manifest.Main, scriptSource)
		if err != nil {
			return err
		}
		scriptSource = transformed.Source
	}

	rt := goja.New()
	rt.SetMaxCallStackSize(maxCallStackSize)
	i.installHostBindings(rt)
	if i.isMyGo() {
		if err := i.installMyGoBindings(rt); err != nil {
			return err
		}
	}

	moduleObj := rt.NewObject()
	exportsObj := rt.NewObject()
	_ = moduleObj.Set("exports", exportsObj)
	_ = rt.Set("module", moduleObj)
	_ = rt.Set("exports", exportsObj)
	if i.isMyGo() {
		modCache := map[string]goja.Value{}
		_ = rt.Set("require", i.makeRequire(rt, i.manifest.Main, modCache))
	}

	i.rtMu.Lock()
	i.rt = rt
	i.exports = nil
	i.rtDirty = true
	i.rtMu.Unlock()

	if _, err := rt.RunScript(i.manifest.Main, scriptSource); err != nil {
		return i.formatJSError(ctx, err)
	}
	expVal := moduleObj.Get("exports")
	expObj, ok := expVal.(*goja.Object)
	if !ok || expObj == nil {
		return errors.New("插件入口未导出对象（请赋值 module.exports = { ... }）")
	}
	if i.isMyGo() && !i.manifest.HasCapability(domain.CapAuth) {
		if fnVal := expObj.Get("signIn"); fnVal != nil {
			if _, ok := goja.AssertFunction(fnVal); ok {
				i.manifest.Capabilities = append(i.manifest.Capabilities, domain.CapAuth)
			}
		}
	}
	i.rtMu.Lock()
	i.exports = expObj
	i.rtDirty = false
	i.rtMu.Unlock()
	return nil
}

func (i *Instance) makeRequire(rt *goja.Runtime, fromRel string, cache map[string]goja.Value) func(string) goja.Value {
	baseDir := path.Dir(strings.ReplaceAll(fromRel, `\`, `/`))
	if baseDir == "." {
		baseDir = ""
	}
	return func(spec string) goja.Value {
		trimmed := strings.TrimSpace(spec)
		if !strings.HasPrefix(trimmed, "./") && !strings.HasPrefix(trimmed, "../") {
			panic(rt.NewGoError(fmt.Errorf("require 仅支持插件目录内相对模块路径，不支持 %q", spec)))
		}
		joined := path.Clean(path.Join(baseDir, trimmed))
		if joined == "." || joined == ".." || strings.HasPrefix(joined, "../") {
			panic(rt.NewGoError(fmt.Errorf("模块路径 %q 试图越出插件根目录", spec)))
		}
		candidates := []string{joined}
		if path.Ext(joined) == "" {
			candidates = append(candidates, joined+".js", joined+".cjs", joined+".mjs", joined+".json", path.Join(joined, "index.js"))
		}
		var resolvedRel, fullPath string
		for _, cand := range candidates {
			p, err := ResolveContainedPath(i.dir, cand)
			if err != nil {
				continue
			}
			info, serr := os.Stat(p)
			if serr == nil && !info.IsDir() {
				resolvedRel = cand
				fullPath = p
				break
			}
		}
		if fullPath == "" {
			panic(rt.NewGoError(fmt.Errorf("未找到插件内模块 %q", spec)))
		}
		if cached, ok := cache[resolvedRel]; ok {
			return cached
		}
		f, err := os.Open(fullPath)
		if err != nil {
			panic(rt.NewGoError(fmt.Errorf("打开模块 %q 失败：%w", resolvedRel, err)))
		}
		raw, rerr := readBoundedAll(f, maxScriptBytes)
		_ = f.Close()
		if rerr != nil {
			panic(rt.NewGoError(fmt.Errorf("读取模块 %q 失败：%w", resolvedRel, rerr)))
		}
		if strings.EqualFold(path.Ext(resolvedRel), ".json") {
			var parsed any
			if err := json.Unmarshal(raw, &parsed); err != nil {
				panic(rt.NewGoError(fmt.Errorf("解析 JSON 模块 %q 失败：%w", resolvedRel, err)))
			}
			val := rt.ToValue(parsed)
			cache[resolvedRel] = val
			return val
		}
		src := string(raw)
		if i.isMyGo() {
			tr, terr := mygocompat.TransformSubmodule(resolvedRel, src)
			if terr != nil {
				panic(rt.NewGoError(fmt.Errorf("转换子模块 %q 失败：%w", resolvedRel, terr)))
			}
			src = tr.Source
		}
		modObj := rt.NewObject()
		expObj := rt.NewObject()
		_ = modObj.Set("exports", expObj)
		cache[resolvedRel] = expObj

		wrapped := "(function(module, exports, require) {\n" + src + "\n})"
		fnVal, err := rt.RunScript(resolvedRel, wrapped)
		if err != nil {
			delete(cache, resolvedRel)
			panic(err)
		}
		fn, ok := goja.AssertFunction(fnVal)
		if !ok {
			delete(cache, resolvedRel)
			panic(rt.NewGoError(fmt.Errorf("模块 %q 包装执行失败", resolvedRel)))
		}
		childReq := i.makeRequire(rt, resolvedRel, cache)
		if _, err := fn(goja.Undefined(), modObj, expObj, rt.ToValue(childReq)); err != nil {
			delete(cache, resolvedRel)
			panic(err)
		}
		finalExp := modObj.Get("exports")
		cache[resolvedRel] = finalExp
		return finalExp
	}
}

func (i *Instance) callHook(ctx context.Context, name string, args ...any) (any, error) {
	return i.submit(ctx, func(runCtx context.Context) (any, error) {
		if err := i.ensureRuntimeOnWorker(runCtx); err != nil {
			return nil, err
		}
		if i.isMyGo() {
			return i.callMoeHook(runCtx, name, args...)
		}
		fnVal := i.exports.Get(name)
		if fnVal == nil || goja.IsUndefined(fnVal) || goja.IsNull(fnVal) {
			return nil, fmt.Errorf("插件 %s 未实现 %s() 钩子", i.manifest.ID, name)
		}
		fn, ok := goja.AssertFunction(fnVal)
		if !ok {
			return nil, fmt.Errorf("插件 %s 导出的 %s 不是函数", i.manifest.ID, name)
		}
		jsArgs := make([]goja.Value, len(args))
		for idx, a := range args {
			jsArgs[idx] = i.rt.ToValue(a)
		}
		ret, err := fn(i.exports, jsArgs...)
		if err != nil {
			return nil, i.formatJSError(runCtx, err)
		}
		if ret == nil || goja.IsUndefined(ret) || goja.IsNull(ret) {
			return nil, nil
		}
		if promise, ok := ret.Export().(*goja.Promise); ok {
			for promise.State() == goja.PromiseStatePending {
				select {
				case cb := <-i.events:
					if cb != nil {
						cb()
					}
				case <-runCtx.Done():
					return nil, mapCtxErr(runCtx.Err())
				case <-i.stopCh:
					return nil, errPluginClosed
				}
			}
			switch promise.State() {
			case goja.PromiseStateFulfilled:
				res := promise.Result()
				if res == nil || goja.IsUndefined(res) || goja.IsNull(res) {
					return nil, nil
				}
				return res.Export(), nil
			case goja.PromiseStateRejected:
				return nil, fmt.Errorf("插件 %s.%s 失败：%s", i.manifest.ID, name, RedactText(promise.Result().String()))
			default:
				return nil, fmt.Errorf("插件 %s.%s 返回了未完成的异步 Promise", i.manifest.ID, name)
			}
		}
		return ret.Export(), nil
	})
}

func (i *Instance) formatJSError(ctx context.Context, err error) error {
	var interrupted *goja.InterruptedError
	if errors.As(err, &interrupted) {
		i.rtMu.Lock()
		i.rtDirty = true
		i.rtMu.Unlock()
		if inner, ok := interrupted.Value().(error); ok {
			return inner
		}
		return errHookTimeout
	}
	if ctx.Err() != nil {
		i.rtMu.Lock()
		i.rtDirty = true
		i.rtMu.Unlock()
		return mapCtxErr(ctx.Err())
	}
	return errors.New(RedactText(err.Error()))
}

func (i *Instance) installHostBindings(rt *goja.Runtime) {
	httpObj := rt.NewObject()
	_ = httpObj.Set("fetch", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) == 0 {
			panic(rt.NewTypeError("host.http.fetch requires a url or request object"))
		}
		resp, err := i.hostFetch(rt, call.Arguments[0])
		if err != nil {
			panic(rt.NewGoError(errors.New(RedactText(err.Error()))))
		}
		return resp
	})

	storageObj := rt.NewObject()
	_ = storageObj.Set("get", func(key string) goja.Value {
		if i.kv == nil || key == "" {
			return goja.Null()
		}
		v, ok, err := i.kv.GetPluginKV(i.hookCtx(), i.manifest.ID, key)
		if err != nil {
			panic(rt.NewGoError(err))
		}
		if !ok {
			return goja.Null()
		}
		return rt.ToValue(v)
	})
	_ = storageObj.Set("set", func(key, value string) {
		if i.kv == nil {
			panic(rt.NewGoError(errors.New("plugin storage unavailable")))
		}
		if err := i.kv.SetPluginKV(i.hookCtx(), i.manifest.ID, key, value, i.kvQuota); err != nil {
			panic(rt.NewGoError(err))
		}
	})
	_ = storageObj.Set("delete", func(key string) {
		if i.kv == nil {
			return
		}
		if err := i.kv.DeletePluginKV(i.hookCtx(), i.manifest.ID, key); err != nil {
			panic(rt.NewGoError(err))
		}
	})

	secretsObj := rt.NewObject()
	requireSecretPerm := func() {
		if !i.manifest.Permissions.Secrets {
			panic(rt.NewGoError(errors.New("插件未声明 permissions.secrets 权限")))
		}
	}
	_ = secretsObj.Set("get", func(key string) goja.Value {
		requireSecretPerm()
		v, ok, err := i.secrets.Get(key)
		if err != nil {
			panic(rt.NewGoError(err))
		}
		if !ok {
			return goja.Null()
		}
		return rt.ToValue(v)
	})
	_ = secretsObj.Set("set", func(key, value string) {
		requireSecretPerm()
		if err := i.secrets.Set(key, value); err != nil {
			panic(rt.NewGoError(err))
		}
	})
	_ = secretsObj.Set("delete", func(key string) {
		requireSecretPerm()
		if err := i.secrets.Delete(key); err != nil {
			panic(rt.NewGoError(err))
		}
	})

	settingsObj := rt.NewObject()
	_ = settingsObj.Set("get", func() map[string]string {
		return i.settingsSnapshot()
	})

	logFn := func(level string) func(goja.FunctionCall) goja.Value {
		return func(call goja.FunctionCall) goja.Value {
			parts := make([]string, len(call.Arguments))
			for idx, a := range call.Arguments {
				parts[idx] = a.String()
			}
			i.logger(level, i.manifest.ID, RedactText(strings.Join(parts, " ")))
			return goja.Undefined()
		}
	}
	logObj := rt.NewObject()
	_ = logObj.Set("info", logFn("info"))
	_ = logObj.Set("warn", logFn("warn"))
	_ = logObj.Set("error", logFn("error"))

	hostObj := rt.NewObject()
	_ = hostObj.Set("http", httpObj)
	_ = hostObj.Set("storage", storageObj)
	_ = hostObj.Set("secrets", secretsObj)
	_ = hostObj.Set("settings", settingsObj)
	_ = hostObj.Set("log", logObj)
	randomObj := rt.NewObject()
	_ = randomObj.Set("hex", func(call goja.FunctionCall) goja.Value {
		size := 16
		if len(call.Arguments) > 0 && !goja.IsUndefined(call.Arguments[0]) && !goja.IsNull(call.Arguments[0]) {
			size = int(call.Arguments[0].ToInteger())
		}
		if size < 4 || size > 64 {
			panic(rt.NewTypeError("host.random.hex 字节长度必须在 4–64 之间"))
		}
		buf := make([]byte, size)
		if _, err := cryptorand.Read(buf); err != nil {
			panic(rt.NewGoError(err))
		}
		return rt.ToValue(hex.EncodeToString(buf))
	})
	_ = hostObj.Set("random", randomObj)
	_ = rt.Set("host", hostObj)

	consoleObj := rt.NewObject()
	_ = consoleObj.Set("log", logFn("info"))
	_ = consoleObj.Set("info", logFn("info"))
	_ = consoleObj.Set("warn", logFn("warn"))
	_ = consoleObj.Set("error", logFn("error"))
	_ = rt.Set("console", consoleObj)
}

func (i *Instance) hookCtx() context.Context {
	if i.activeCtx != nil {
		return i.activeCtx
	}
	return context.Background()
}

type fetchReqSpec struct {
	URL          string            `json:"url"`
	Method       string            `json:"method"`
	Headers      map[string]string `json:"headers"`
	Body         string            `json:"body"`
	TimeoutMS    int               `json:"timeoutMs"`
	ResponseType string            `json:"responseType"`
	Redirect     string            `json:"redirect"`
}

func (i *Instance) hostFetch(rt *goja.Runtime, arg goja.Value) (goja.Value, error) {
	var spec fetchReqSpec
	if s, ok := arg.Export().(string); ok {
		spec.URL = s
	} else {
		if err := decodeExported(arg.Export(), &spec); err != nil {
			return nil, fmt.Errorf("无效的 fetch 请求参数：%w", err)
		}
	}
	if _, err := i.guard.ValidateURL(spec.URL); err != nil {
		return nil, err
	}
	method := strings.ToUpper(strings.TrimSpace(spec.Method))
	if method == "" {
		method = http.MethodGet
	}
	if !allowedHTTPMethods[method] {
		return nil, fmt.Errorf("不支持的 HTTP 方法 %q", method)
	}
	if len(spec.Body) > maxFetchReqBodyBytes {
		return nil, fmt.Errorf("请求体大小超过上限（%d MiB）", maxFetchReqBodyBytes/(1024*1024))
	}
	timeout := defaultFetchTimeout
	if spec.TimeoutMS > 0 {
		timeout = min(time.Duration(spec.TimeoutMS)*time.Millisecond, maxFetchTimeout)
	}
	reqCtx, cancel := context.WithTimeout(i.hookCtx(), timeout)
	defer cancel()

	var bodyReader io.Reader
	if spec.Body != "" {
		bodyReader = strings.NewReader(spec.Body)
	}
	req, err := http.NewRequestWithContext(reqCtx, method, spec.URL, bodyReader)
	if err != nil {
		return nil, ErrInvalidURL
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
		return nil, fmt.Errorf("请求 %s 失败：%s", RedactURL(spec.URL), RedactText(err.Error()))
	}
	defer resp.Body.Close()

	rawBody, err := readBoundedAll(resp.Body, maxFetchRespBytes)
	if err != nil {
		return nil, fmt.Errorf("读取 %s 响应体超过上限（%d MiB）", RedactURL(spec.URL), maxFetchRespBytes/(1024*1024))
	}
	bodyText := string(rawBody)
	if strings.EqualFold(spec.ResponseType, "base64") {
		bodyText = base64.StdEncoding.EncodeToString(rawBody)
	}
	hdrMap := make(map[string]string, len(resp.Header))
	for k, vals := range resp.Header {
		hdrMap[strings.ToLower(k)] = strings.Join(vals, ", ")
	}
	setCookies := append([]string(nil), resp.Header.Values("Set-Cookie")...)
	finalURL := ""
	if resp.Request != nil && resp.Request.URL != nil {
		cp := *resp.Request.URL
		cp.User = nil
		finalURL = cp.String()
	}
	obj := rt.NewObject()
	_ = obj.Set("ok", resp.StatusCode >= 200 && resp.StatusCode < 300)
	_ = obj.Set("status", resp.StatusCode)
	_ = obj.Set("statusText", resp.Status)
	_ = obj.Set("url", finalURL)
	_ = obj.Set("headers", hdrMap)
	_ = obj.Set("_setCookies", setCookies)
	_ = obj.Set("_rawBytes", rt.NewArrayBuffer(rawBody))
	_ = obj.Set("body", bodyText)
	_ = obj.Set("text", func() string { return bodyText })
	_ = obj.Set("json", func() goja.Value {
		var parsed any
		if err := json.Unmarshal(rawBody, &parsed); err != nil {
			panic(rt.NewGoError(fmt.Errorf("解析 JSON 响应失败：%w", err)))
		}
		return rt.ToValue(parsed)
	})
	return obj, nil
}

func applySafeHeaders(dst http.Header, raw map[string]string) {
	for k, v := range raw {
		lk := strings.ToLower(strings.TrimSpace(k))
		if lk == "" || blockedReqHdrs[lk] || strings.ContainsAny(k+v, "\r\n") {
			continue
		}
		dst.Set(k, v)
	}
}

type rawTrackDTO struct {
	ItemID       string  `json:"itemId"`
	ID           string  `json:"id"`
	Title        string  `json:"title"`
	Artist       string  `json:"artist"`
	Album        string  `json:"album"`
	AlbumArtist  string  `json:"albumArtist"`
	DurationMS   int64   `json:"durationMs"`
	CoverURL     string  `json:"coverUrl"`
	ReplayGainDB float64 `json:"replayGainDb"`
	Extra        any     `json:"extra,omitempty"`
	Popularity   float64 `json:"popularity"`
	ReleaseDate  string  `json:"releaseDate"`
}

func (i *Instance) toDomainTracks(items []rawTrackDTO) []domain.Track {
	out := make([]domain.Track, 0, len(items))
	now := time.Now()
	for _, it := range items {
		itemID := strings.TrimSpace(it.ItemID)
		if itemID == "" {
			itemID = strings.TrimSpace(it.ID)
		}
		key, err := domain.FormatTrackKey(i.manifest.ID, itemID)
		if err != nil {
			continue
		}
		extra := "{}"
		if it.Extra != nil {
			if raw, merr := json.Marshal(it.Extra); merr == nil {
				extra = string(raw)
			}
		}
		title := strings.TrimSpace(it.Title)
		if title == "" {
			title = itemID
		}
		out = append(out, domain.Track{
			Key:          key,
			SourceID:     i.manifest.ID,
			ItemID:       itemID,
			Title:        title,
			Artist:       strings.TrimSpace(it.Artist),
			Album:        strings.TrimSpace(it.Album),
			AlbumArtist:  strings.TrimSpace(it.AlbumArtist),
			DurationMS:   max(it.DurationMS, 0),
			CoverRef:     strings.TrimSpace(it.CoverURL),
			ReplayGainDB: it.ReplayGainDB,
			ExtraJSON:    extra,
			Popularity:   it.Popularity,
			ReleaseDate:  it.ReleaseDate,
			Available:    true,
			UpdatedAt:    now,
		})
	}
	return out
}

func (i *Instance) toDomainCollections(items []domain.CatalogCollection) []domain.CatalogCollection {
	out := make([]domain.CatalogCollection, 0, len(items))
	for _, c := range items {
		c.ID = strings.TrimSpace(c.ID)
		if c.ID == "" {
			continue
		}
		c.SourceID = i.manifest.ID
		if !c.Kind.Valid() {
			c.Kind = domain.CatalogPlaylist
		}
		c.Title = strings.TrimSpace(c.Title)
		if c.Title == "" {
			c.Title = c.ID
		}
		out = append(out, c)
	}
	return out
}

// Browse calls the plugin's browse(cursor, section) hook.
func (i *Instance) Browse(ctx context.Context, cursor, section string) (domain.BrowsePage, error) {
	if !i.manifest.HasCapability(domain.CapBrowse) {
		return domain.BrowsePage{}, fmt.Errorf("插件 %s 未声明 browse 能力", i.manifest.Name)
	}
	if i.isMyGo() {
		return i.browseMyGo(ctx, cursor, section)
	}
	raw, err := i.callHook(ctx, "browse", cursor, section)
	if err != nil {
		return domain.BrowsePage{}, err
	}
	var dto struct {
		Section     string                     `json:"section"`
		Sections    []domain.CatalogSection    `json:"sections"`
		Title       string                     `json:"title"`
		Tracks      []rawTrackDTO              `json:"tracks"`
		Collections []domain.CatalogCollection `json:"collections"`
		NextCursor  string                     `json:"nextCursor"`
		HasMore     bool                       `json:"hasMore"`
	}
	if raw != nil {
		if err := decodeExported(raw, &dto); err != nil {
			return domain.BrowsePage{}, fmt.Errorf("解析 browse 返回值失败：%w", err)
		}
	}
	sec := dto.Section
	if sec == "" {
		sec = section
	}
	return domain.BrowsePage{
		SourceID:    i.manifest.ID,
		Section:     sec,
		Sections:    dto.Sections,
		Title:       strings.TrimSpace(dto.Title),
		Tracks:      i.toDomainTracks(dto.Tracks),
		Collections: i.toDomainCollections(dto.Collections),
		NextCursor:  dto.NextCursor,
		HasMore:     dto.HasMore || dto.NextCursor != "",
	}, nil
}

// Search calls the plugin's search(query, kind, page) hook.
func (i *Instance) Search(ctx context.Context, query string, kind domain.CatalogKind, page int) (source.SearchPage, error) {
	if !i.manifest.HasCapability(domain.CapSearch) {
		return source.SearchPage{}, fmt.Errorf("插件 %s 未声明 search 能力", i.manifest.Name)
	}
	if !kind.Valid() {
		kind = domain.CatalogTrack
	}
	if page <= 0 {
		page = 1
	}
	if i.isMyGo() {
		return i.searchMyGo(ctx, query, kind, page)
	}
	raw, err := i.callHook(ctx, "search", query, string(kind), page)
	if err != nil {
		return source.SearchPage{}, err
	}
	var dto struct {
		Tracks      []rawTrackDTO              `json:"tracks"`
		Collections []domain.CatalogCollection `json:"collections"`
		HasMore     bool                       `json:"hasMore"`
	}
	if raw != nil {
		if err := decodeExported(raw, &dto); err != nil {
			return source.SearchPage{}, fmt.Errorf("解析 search 返回值失败：%w", err)
		}
	}
	return source.SearchPage{
		Tracks:      i.toDomainTracks(dto.Tracks),
		Collections: i.toDomainCollections(dto.Collections),
		HasMore:     dto.HasMore,
	}, nil
}

// GetCollection calls the plugin's getCollection(kind, id, page) hook.
func (i *Instance) GetCollection(ctx context.Context, kind domain.CatalogKind, id string, page int) (domain.CollectionPage, error) {
	if page <= 0 {
		page = 1
	}
	if i.isMyGo() {
		return i.collectionMyGo(ctx, kind, id, page)
	}
	raw, err := i.callHook(ctx, "getCollection", string(kind), id, page)
	if err != nil {
		return domain.CollectionPage{}, err
	}
	var dto struct {
		Collection domain.CatalogCollection   `json:"collection"`
		Albums     []domain.CatalogCollection `json:"albums"`
		HotTracks  []rawTrackDTO              `json:"hotTracks"`
		Total      int                        `json:"total"`
		Title      string                     `json:"title"`
		Subtitle   string                     `json:"subtitle"`
		Tracks     []rawTrackDTO              `json:"tracks"`
		HasMore    bool                       `json:"hasMore"`
	}
	if raw != nil {
		if err := decodeExported(raw, &dto); err != nil {
			return domain.CollectionPage{}, fmt.Errorf("解析 getCollection 返回值失败：%w", err)
		}
	}
	col := dto.Collection
	col.SourceID = i.manifest.ID
	if col.ID == "" {
		col.ID = id
	}
	if !col.Kind.Valid() {
		col.Kind = kind
	}
	if col.Title == "" {
		col.Title = dto.Title
	}
	if col.Subtitle == "" {
		col.Subtitle = dto.Subtitle
	}
	if dto.Total > 0 {
		col.TrackCount = dto.Total
	}
	for j := range dto.Albums {
		dto.Albums[j].Kind = domain.CatalogAlbum
	}
	return domain.CollectionPage{
		Albums:     i.toDomainCollections(dto.Albums),
		HotTracks:  i.toDomainTracks(dto.HotTracks),
		Collection: col,
		Tracks:     i.toDomainTracks(dto.Tracks),
		Page:       page,
		HasMore:    dto.HasMore,
	}, nil
}

// OpenStream resolves candidate streams through resolveStream(itemId, quality), filters out unsupported codecs
// (such as HE-AAC / Opus) with user-visible fallback notices, enforces NetGuard validation, and opens via cache.Manager.
func (i *Instance) OpenStream(ctx context.Context, track domain.Track) (*source.StreamHandle, error) {
	if !i.manifest.HasCapability(domain.CapStream) {
		return nil, fmt.Errorf("插件 %s 未声明 stream 能力", i.manifest.Name)
	}
	if i.cacheMgr == nil {
		return nil, errors.New("音频缓存管理器未初始化")
	}
	quality := strings.TrimSpace(string(source.QualityFromContext(ctx)))
	if quality == "" {
		quality = strings.TrimSpace(i.settingsSnapshot()["quality"])
	}
	if quality == "" {
		quality = string(domain.DefaultStreamQuality)
	}
	candidates, fromCache, err := i.resolveStreamCached(ctx, track, quality)
	effectiveQuality := quality
	if err != nil && quality == string(domain.StreamQualityLossless) {
		// Some sources cannot serve lossless for every track; degrade rather than
		// failing playback or the whole batch download.
		effectiveQuality = string(domain.StreamQualityHigh)
		candidates, fromCache, err = i.resolveStreamCached(ctx, track, effectiveQuality)
	}
	if err != nil {
		return nil, err
	}
	if len(candidates) == 0 {
		return nil, fmt.Errorf("插件 %s 未返回可用音频流", i.manifest.Name)
	}

	// Try one resolved batch. The boolean reports whether any candidate actually
	// reached the network, so cached-but-expired URLs can be re-resolved once.
	tryOpen := func(list []domain.StreamCandidate) (*source.StreamHandle, error, bool) {
		var skippedCodecs []string
		var lastErr error
		for _, cand := range list {
			if strings.TrimSpace(cand.URL) == "" {
				continue
			}
			if ok, reason := source.CodecSupported(cand.Format, cand.Codec, i.aacSupported); !ok {
				skippedCodecs = appendUnique(skippedCodecs, reason)
				continue
			}
			if localPath, ok := i.resolvePluginStreamFile(cand.URL); ok {
				f, ferr := os.Open(localPath)
				if ferr != nil {
					lastErr = ferr
					continue
				}
				info, serr := f.Stat()
				var size int64
				if serr == nil {
					size = info.Size()
				}
				hint := strings.ToLower(strings.TrimPrefix(cand.Format, "."))
				if hint == "" {
					hint = strings.ToLower(strings.TrimPrefix(filepath.Ext(localPath), "."))
				}
				return &source.StreamHandle{
					Reader:        f,
					Closer:        f,
					BufferedRatio: func() float64 { return 1 },
					FormatHint:    hint,
					ContentSize:   size,
				}, nil, false
			}

			httpClient := i.streamClient
			isLocalProxy := false
			if parsed, perr := url.Parse(cand.URL); perr == nil && strings.EqualFold(parsed.Scheme, "http") && i.procs != nil && i.procs.IsPluginLoopbackHost(parsed.Host) {
				isLocalProxy = true
				httpClient = i.loopbackClient
			}
			if !isLocalProxy {
				mg := i.mediaGuard
				if mg == nil {
					mg = i.guard
				}
				if _, verr := mg.ValidateURL(cand.URL); verr != nil {
					lastErr = verr
					continue
				}
			}
			hdr := i.ResolveHeadersForURL(ctx, cand.URL, "audio")
			applySafeHeaders(hdr, cand.Headers)
			stream, oerr := i.cacheMgr.Open(ctx, cache.FetchRequest{
				CacheKey:   streamCacheKey(i.manifest.ID, track.ItemID, cand),
				URL:        cand.URL,
				Headers:    hdr,
				HTTPClient: httpClient,
				MaxBytes:   cand.SizeBytes,
			})
			if oerr != nil {
				msg := RedactText(oerr.Error())
				if source.TemporaryStreamFailure(oerr) {
					lastErr = domain.TemporaryStreamError(msg)
				} else {
					lastErr = errors.New(msg)
				}
				continue
			}
			var notice string
			if len(skippedCodecs) > 0 {
				label := cand.Format
				if label == "" {
					label = cand.Quality
				}
				if label == "" {
					label = "备用流"
				}
				notice = fmt.Sprintf("已跳过暂不支持的编码（%s），自动回退至 %s", strings.Join(skippedCodecs, " / "), label)
				if i.onNotice != nil {
					i.onNotice(notice)
				}
			}
			return &source.StreamHandle{
				Reader:        stream,
				Closer:        stream,
				BufferedRatio: stream.BufferedRatio,
				FormatHint:    strings.ToLower(strings.TrimPrefix(cand.Format, ".")),
				ContentSize:   stream.TotalSize(),
				Notice:        notice,
			}, nil, false
		}
		if lastErr != nil && len(skippedCodecs) > 0 {
			return nil, fmt.Errorf("已跳过不支持编码（%s），且备用音频流打开失败：%w", strings.Join(skippedCodecs, " / "), lastErr), true
		}
		if lastErr != nil {
			return nil, lastErr, true
		}
		if len(skippedCodecs) > 0 {
			return nil, fmt.Errorf("该曲目仅提供暂不支持的音频编码（%s）", strings.Join(skippedCodecs, " / ")), false
		}
		return nil, fmt.Errorf("插件 %s 未返回有效音频流地址", i.manifest.Name), false
	}

	handle, openErr, networkTried := tryOpen(candidates)
	if openErr == nil {
		return handle, nil
	}
	if fromCache && networkTried && ctx.Err() == nil {
		// The cached candidate URL may have expired. Resolve once more so a stale
		// signed link does not surface as a playback failure.
		i.invalidateResolvedStream(track, effectiveQuality)
		if fresh, _, ferr := i.resolveStreamCached(ctx, track, effectiveQuality); ferr == nil && len(fresh) > 0 {
			if retried, rerr, _ := tryOpen(fresh); rerr == nil {
				return retried, nil
			}
		}
	}
	return nil, openErr
}

// resolveStreamCached resolves stream candidates for one track/quality, reusing a recent
// result so prewarming, playback, and retries share a single remote lookup. Concurrent
// callers for the same key wait for the in-flight resolve instead of duplicating it.
// The second return value reports whether the candidates came from the cache.
func (i *Instance) resolveStreamCached(ctx context.Context, track domain.Track, quality string) ([]domain.StreamCandidate, bool, error) {
	itemID := strings.TrimSpace(track.ItemID)
	if itemID == "" {
		candidates, err := i.resolveStreamUncached(ctx, track, quality)
		return candidates, false, err
	}
	key := streamResolveKey{itemID: itemID, quality: strings.ToLower(strings.TrimSpace(quality))}
	for {
		i.resolveMu.Lock()
		if entry, ok := i.resolvedStreams[key]; ok {
			if time.Now().Before(entry.expires) {
				candidates := cloneStreamCandidates(entry.candidates)
				i.resolveMu.Unlock()
				return candidates, true, nil
			}
			delete(i.resolvedStreams, key)
		}
		if call, ok := i.resolvingStreams[key]; ok {
			done := call.done
			i.resolveMu.Unlock()
			select {
			case <-done:
				i.resolveMu.Lock()
				entry, cached := i.resolvedStreams[key]
				callErr := call.err
				if cached && time.Now().Before(entry.expires) {
					candidates := cloneStreamCandidates(entry.candidates)
					i.resolveMu.Unlock()
					return candidates, true, nil
				}
				i.resolveMu.Unlock()
				if callErr != nil && !isRetryableResolveErr(callErr) {
					return nil, false, callErr
				}
				continue // the leader was canceled; retry as the new leader
			case <-ctx.Done():
				return nil, false, mapCtxErr(ctx.Err())
			}
		}
		call := &streamResolveCall{done: make(chan struct{})}
		if i.resolvingStreams == nil {
			i.resolvingStreams = map[streamResolveKey]*streamResolveCall{}
		}
		i.resolvingStreams[key] = call
		i.resolveMu.Unlock()

		candidates, err := i.resolveStreamUncached(ctx, track, quality)

		i.resolveMu.Lock()
		delete(i.resolvingStreams, key)
		call.err = err
		if err == nil && len(candidates) > 0 {
			if i.resolvedStreams == nil {
				i.resolvedStreams = map[streamResolveKey]resolvedStreamEntry{}
			}
			i.pruneResolvedStreamsLocked(time.Now())
			i.resolvedStreams[key] = resolvedStreamEntry{
				candidates: cloneStreamCandidates(candidates),
				expires:    time.Now().Add(resolvedStreamTTL),
			}
		}
		close(call.done)
		i.resolveMu.Unlock()
		return candidates, false, err
	}
}

func (i *Instance) resolveStreamUncached(ctx context.Context, track domain.Track, quality string) ([]domain.StreamCandidate, error) {
	if i.isMyGo() {
		return i.streamMyGo(ctx, track, quality)
	}
	raw, err := i.callHook(ctx, "resolveStream", track.ItemID, quality)
	if err != nil {
		return nil, err
	}
	return decodeStreamCandidates(raw)
}

func (i *Instance) invalidateResolvedStream(track domain.Track, quality string) {
	itemID := strings.TrimSpace(track.ItemID)
	if itemID == "" {
		return
	}
	i.resolveMu.Lock()
	delete(i.resolvedStreams, streamResolveKey{itemID: itemID, quality: strings.ToLower(strings.TrimSpace(quality))})
	i.resolveMu.Unlock()
}

// pruneResolvedStreamsLocked bounds the resolve cache in long sessions. Expired entries
// go first; if the map is still full every entry is transient and safe to drop.
func (i *Instance) pruneResolvedStreamsLocked(now time.Time) {
	if len(i.resolvedStreams) < maxResolvedStreamEntries {
		return
	}
	for key, entry := range i.resolvedStreams {
		if !now.Before(entry.expires) {
			delete(i.resolvedStreams, key)
		}
	}
	if len(i.resolvedStreams) >= maxResolvedStreamEntries {
		i.resolvedStreams = map[streamResolveKey]resolvedStreamEntry{}
	}
}

func cloneStreamCandidates(in []domain.StreamCandidate) []domain.StreamCandidate {
	if len(in) == 0 {
		return nil
	}
	out := make([]domain.StreamCandidate, len(in))
	for idx, cand := range in {
		out[idx] = cand
		if len(cand.Headers) > 0 {
			headers := make(map[string]string, len(cand.Headers))
			maps.Copy(headers, cand.Headers)
			out[idx].Headers = headers
		}
	}
	return out
}

func isRetryableResolveErr(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}

func (i *Instance) resolvePluginStreamFile(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.HasPrefix(strings.ToLower(trimmed), "http://") || strings.HasPrefix(strings.ToLower(trimmed), "https://") {
		return "", false
	}
	candPath := trimmed
	if strings.HasPrefix(strings.ToLower(trimmed), "file://") {
		if u, err := url.Parse(trimmed); err == nil && u.Path != "" {
			candPath = u.Path
			if len(candPath) >= 3 && candPath[0] == '/' && candPath[2] == ':' {
				candPath = candPath[1:]
			}
		}
	}
	cleaned := filepath.Clean(candPath)
	for _, root := range []string{i.dataDir, i.dir} {
		if root == "" {
			continue
		}
		realRoot, err := filepath.EvalSymlinks(root)
		if err != nil {
			continue
		}
		realTarget, err := filepath.EvalSymlinks(cleaned)
		if err != nil {
			continue
		}
		if isSubpath(realRoot, realTarget) {
			if info, serr := os.Stat(realTarget); serr == nil && !info.IsDir() {
				return realTarget, true
			}
		}
	}
	return "", false
}

func decodeStreamCandidates(raw any) ([]domain.StreamCandidate, error) {
	if raw == nil {
		return nil, nil
	}
	switch raw.(type) {
	case []any:
		var list []domain.StreamCandidate
		if err := decodeExported(raw, &list); err != nil {
			return nil, fmt.Errorf("解析音频流候选列表失败：%w", err)
		}
		return list, nil
	default:
		var wrap struct {
			Streams []domain.StreamCandidate `json:"streams"`
			URL     string                   `json:"url"`
		}
		if err := decodeExported(raw, &wrap); err != nil {
			return nil, fmt.Errorf("解析音频流结果失败：%w", err)
		}
		if len(wrap.Streams) > 0 {
			return wrap.Streams, nil
		}
		if wrap.URL != "" {
			var single domain.StreamCandidate
			if err := decodeExported(raw, &single); err != nil {
				return nil, fmt.Errorf("解析音频流对象失败：%w", err)
			}
			return []domain.StreamCandidate{single}, nil
		}
		return nil, nil
	}
}

func streamCacheKey(pluginID, itemID string, c domain.StreamCandidate) string {
	q := strings.ToLower(strings.TrimSpace(c.Quality))
	f := strings.ToLower(strings.TrimSpace(c.Format))
	if q != "" || f != "" {
		return fmt.Sprintf("plugin:%s:%s:%s:%s", pluginID, itemID, q, f)
	}
	u, err := url.Parse(c.URL)
	base := c.URL
	if err == nil {
		base = u.Scheme + "://" + u.Host + u.Path
	}
	sum := sha256.Sum256([]byte(base))
	return fmt.Sprintf("plugin:%s:%s:%s", pluginID, itemID, hex.EncodeToString(sum[:8]))
}

// ResolveLyrics calls resolveLyrics(track).
func (i *Instance) ResolveLyrics(ctx context.Context, track domain.Track) (*source.LyricPayload, error) {
	if !i.manifest.HasCapability(domain.CapLyrics) {
		return nil, nil
	}
	if i.isMyGo() {
		return i.lyricsMyGo(ctx, track)
	}
	arg := map[string]any{
		"key":        string(track.Key),
		"sourceId":   track.SourceID,
		"itemId":     track.ItemID,
		"title":      track.Title,
		"artist":     track.Artist,
		"album":      track.Album,
		"durationMs": track.DurationMS,
	}
	raw, err := i.callHook(ctx, "resolveLyrics", arg)
	if err != nil || raw == nil {
		return nil, err
	}
	var dto struct {
		Title          string             `json:"title"`
		Artist         string             `json:"artist"`
		Format         domain.LyricFormat `json:"format"`
		LRC            string             `json:"lrc"`
		TranslationLRC string             `json:"tlyric"`
		Lines          []domain.LyricLine `json:"lines"`
	}
	if err := decodeExported(raw, &dto); err != nil {
		return nil, fmt.Errorf("解析歌词结果失败：%w", err)
	}
	if strings.TrimSpace(dto.LRC) == "" && len(dto.Lines) == 0 {
		return nil, nil
	}
	return &source.LyricPayload{
		SourceID:       i.manifest.ID,
		SourceName:     i.manifest.Name,
		Title:          dto.Title,
		Artist:         dto.Artist,
		Format:         dto.Format,
		RawLRC:         dto.LRC,
		TranslationLRC: dto.TranslationLRC,
		Lines:          dto.Lines,
	}, nil
}

// SearchLyrics calls optional searchLyrics(query).
func (i *Instance) SearchLyrics(ctx context.Context, query string) ([]domain.LyricSearchResult, error) {
	if !i.manifest.HasCapability(domain.CapLyrics) {
		return nil, nil
	}
	if i.isMyGo() {
		// MyGo Music 兼容层只映射按曲目取歌词，不提供独立歌词搜索。
		return nil, nil
	}
	raw, err := i.callHook(ctx, "searchLyrics", query)
	if err != nil || raw == nil {
		return nil, err
	}
	var list []domain.LyricSearchResult
	if err := decodeExported(raw, &list); err != nil {
		return nil, fmt.Errorf("解析歌词搜索结果失败：%w", err)
	}
	for idx := range list {
		list[idx].SourceID = i.manifest.ID
	}
	return list, nil
}

// AuthStart initiates a plugin-defined QR or device-code login session and generates a native QR matrix when applicable.
func (i *Instance) AuthStart(ctx context.Context) (domain.PluginAuthSession, error) {
	if !i.manifest.HasCapability(domain.CapAuth) {
		return domain.PluginAuthSession{}, fmt.Errorf("插件 %s 未声明 auth 登录能力", i.manifest.Name)
	}
	raw, err := i.callHook(ctx, "authStart")
	if err != nil {
		return domain.PluginAuthSession{}, err
	}
	var dto struct {
		SessionID       string `json:"sessionId"`
		QRText          string `json:"qrText"`
		VerificationURL string `json:"verificationUrl"`
		UserCode        string `json:"userCode"`
		Message         string `json:"message"`
		IntervalSec     int    `json:"intervalSec"`
		ExpiresInSec    int64  `json:"expiresInSec"`
	}
	if err := decodeExported(raw, &dto); err != nil {
		return domain.PluginAuthSession{}, fmt.Errorf("解析 authStart 返回值失败：%w", err)
	}
	if strings.TrimSpace(dto.SessionID) == "" {
		return domain.PluginAuthSession{}, errors.New("authStart 缺少 sessionId")
	}
	interval := dto.IntervalSec
	if interval < 1 {
		interval = 2
	} else if interval > 30 {
		interval = 30
	}
	qrContent := strings.TrimSpace(dto.QRText)
	if qrContent == "" {
		qrContent = strings.TrimSpace(dto.VerificationURL)
	}
	var matrix [][]bool
	if qrContent != "" && len(qrContent) <= 1024 {
		if code, qerr := qrcode.New(qrContent, qrcode.Medium); qerr == nil {
			code.DisableBorder = false
			matrix = code.Bitmap()
		}
	}
	var expiresAt int64
	if dto.ExpiresInSec > 0 {
		expiresAt = time.Now().Add(time.Duration(dto.ExpiresInSec) * time.Second).Unix()
	}
	return domain.PluginAuthSession{
		PluginID:        i.manifest.ID,
		SessionID:       strings.TrimSpace(dto.SessionID),
		Status:          domain.AuthPending,
		QRText:          qrContent,
		QRMatrix:        matrix,
		VerificationURL: strings.TrimSpace(dto.VerificationURL),
		UserCode:        strings.TrimSpace(dto.UserCode),
		Message:         strings.TrimSpace(dto.Message),
		IntervalSec:     interval,
		ExpiresAtUnix:   expiresAt,
	}, nil
}

// AuthPoll checks the status of an ongoing QR / device-code login session.
func (i *Instance) AuthPoll(ctx context.Context, sessionID string) (domain.PluginAuthSession, error) {
	if !i.manifest.HasCapability(domain.CapAuth) {
		return domain.PluginAuthSession{}, fmt.Errorf("插件 %s 未声明 auth 登录能力", i.manifest.Name)
	}
	raw, err := i.callHook(ctx, "authPoll", sessionID)
	if err != nil {
		return domain.PluginAuthSession{}, err
	}
	var dto struct {
		Status       string `json:"status"`
		Message      string `json:"message"`
		AccountLabel string `json:"accountLabel"`
	}
	if err := decodeExported(raw, &dto); err != nil {
		return domain.PluginAuthSession{}, fmt.Errorf("解析 authPoll 返回值失败：%w", err)
	}
	status := domain.PluginAuthStatus(strings.ToLower(strings.TrimSpace(dto.Status)))
	switch status {
	case domain.AuthPending, domain.AuthAuthorized, domain.AuthExpired, domain.AuthDenied, domain.AuthError:
	default:
		status = domain.AuthPending
	}
	return domain.PluginAuthSession{
		PluginID:     i.manifest.ID,
		SessionID:    sessionID,
		Status:       status,
		Message:      strings.TrimSpace(dto.Message),
		AccountLabel: strings.TrimSpace(dto.AccountLabel),
	}, nil
}

// AuthLogout asks the plugin to clear its authenticated state.
func (i *Instance) AuthLogout(ctx context.Context) error {
	if !i.manifest.HasCapability(domain.CapAuth) {
		return nil
	}
	if i.isMyGo() {
		_, err := i.callHook(ctx, "signOut")
		if err != nil && strings.Contains(err.Error(), "未实现 signOut") {
			return nil
		}
		return err
	}
	_, err := i.callHook(ctx, "authLogout")
	return err
}

// MyGoSignIn executes a MyGo Music plugin's signIn() hook, streaming live QR prompt updates via OnAuthPrompt.
func (i *Instance) MyGoSignIn(ctx context.Context) (domain.PluginAuthSession, error) {
	if !i.isMyGo() || !i.manifest.HasCapability(domain.CapAuth) {
		return domain.PluginAuthSession{}, fmt.Errorf("插件 %s 未声明兼容登录能力", i.manifest.Name)
	}
	if _, err := i.callHook(ctx, "signIn"); err != nil {
		return domain.PluginAuthSession{}, err
	}
	label := i.myGoAccountLabel(ctx)
	msg := "登录成功"
	if label != "" {
		msg = "已登录：" + label
	}
	return domain.PluginAuthSession{
		PluginID:     i.manifest.ID,
		Status:       domain.AuthAuthorized,
		Message:      msg,
		AccountLabel: label,
	}, nil
}

func decodeExported(val any, dst any) error {
	raw, err := json.Marshal(val)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, dst)
}

func appendUnique(list []string, item string) []string {
	for _, s := range list {
		if s == item {
			return list
		}
	}
	return append(list, item)
}
