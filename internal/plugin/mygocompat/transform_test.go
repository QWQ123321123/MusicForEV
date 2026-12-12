package mygocompat

import (
	"errors"
	"strings"
	"testing"

	"github.com/dop251/goja"
)

func TestTransformNamedExportsAndAsync(t *testing.T) {
	source := `
const pattern = /export function fake/;
const text = "export const nope = 1";
// export function commented() {}
async function search({query}) {
  await Promise.resolve();
  return {tracks: [{id: query}]};
}
function stream({id}) { return {url: "https://example.com/" + id}; }
export { search, stream as stream };
export const lyrics = async ({id}) => ({lrc: "[00:01.00]" + id});
`
	result, err := Transform("fixture.js", source)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(result.Exports, ",") != "search,stream,lyrics" {
		t.Fatalf("exports = %v", result.Exports)
	}
	rt := goja.New()
	module := rt.NewObject()
	_ = module.Set("exports", rt.NewObject())
	_ = rt.Set("module", module)
	if _, err := rt.RunScript("fixture.js", result.Source); err != nil {
		t.Fatal(err)
	}
	exports := module.Get("exports").ToObject(rt)
	search, ok := goja.AssertFunction(exports.Get("search"))
	if !ok {
		t.Fatal("search was not exported")
	}
	value, err := search(exports, rt.ToValue(map[string]any{"query": "autumn"}))
	if err != nil {
		t.Fatal(err)
	}
	promise, ok := value.Export().(*goja.Promise)
	if !ok || promise.State() != goja.PromiseStateFulfilled {
		t.Fatalf("async search promise = %#v", value.Export())
	}
}

func TestTransformDefaultObject(t *testing.T) {
	src := `
function lyrics({id}) { return {lrc: "[00:01.00]" + id}; }
export default {
  search({query}) { return {tracks: [{id: query}]}; },
  async stream({id}) { return {url: "https://example.com/" + id}; },
  lyrics,
};`
	result, err := Transform("default.js", src)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(result.Exports, ",") != "search,stream,lyrics" {
		t.Fatalf("expected Exports=[search stream lyrics], got %v", result.Exports)
	}
	conv, err := ConvertManifest([]byte(`{"id":"def","name":"Def","version":"1","main":"index.js","playback":"stream"}`), result.Exports)
	if err != nil {
		t.Fatalf("ConvertManifest default object failed: %v", err)
	}
	if len(conv.Manifest.Capabilities) != 3 {
		t.Fatalf("expected 3 mapped capabilities, got %+v", conv.Manifest.Capabilities)
	}
	rt := goja.New()
	module := rt.NewObject()
	_ = module.Set("exports", rt.NewObject())
	_ = rt.Set("module", module)
	if _, err := rt.RunScript("default.js", result.Source); err != nil {
		t.Fatal(err)
	}
	exports := module.Get("exports").ToObject(rt)
	for _, fn := range []string{"search", "stream", "lyrics"} {
		if _, ok := goja.AssertFunction(exports.Get(fn)); !ok {
			t.Fatalf("default object hook %q was not exported", fn)
		}
	}
}

func TestTransformDefaultIdentifierObject(t *testing.T) {
	src := `
async function home() { return {sections: []}; }
const plugin = {
  home,
  "search": ({query}) => ({tracks: [{id: query}]}),
  stream({id}) { return {url: "https://example.com/" + id}; },
};
export default plugin;
`
	result, err := Transform("ident.js", src)
	if err != nil {
		t.Fatalf("Transform default identifier failed: %v", err)
	}
	if strings.Join(result.Exports, ",") != "home,search,stream" {
		t.Fatalf("expected Exports=[home search stream], got %v", result.Exports)
	}
	rt := goja.New()
	module := rt.NewObject()
	_ = module.Set("exports", rt.NewObject())
	_ = rt.Set("module", module)
	if _, err := rt.RunScript("ident.js", result.Source); err != nil {
		t.Fatal(err)
	}
	exports := module.Get("exports").ToObject(rt)
	if _, ok := goja.AssertFunction(exports.Get("search")); !ok {
		t.Fatal("default identifier search hook was not exported")
	}
}

func TestTransformNestedTemplateLiteral(t *testing.T) {
	source := "export function search({query}) {\n  const ok = true;\n  const s = `prefix ${ok ? `nested ${query}` : \"alt\"} suffix`;\n  return {tracks: [{id: s}]};\n}\n"
	result, err := Transform("tpl.js", source)
	if err != nil {
		t.Fatalf("Transform nested template failed: %v", err)
	}
	if strings.Join(result.Exports, ",") != "search" {
		t.Fatalf("exports = %v", result.Exports)
	}
}

func TestTransformRejectsUnsupportedModules(t *testing.T) {
	cases := []string{
		`import x from "x"; export function search() {}`,
		`export {x} from "pkg";`,
		`await fetch("x"); export function search() {}`,
		`export default {}; export function search() {}`,
		`module.exports = {};`,
		`export function {}`,
	}
	for _, source := range cases {
		if _, err := Transform("bad.js", source); err == nil {
			t.Fatalf("expected rejection for %q", source)
		}
	}
	// Relative re-exports are now supported and rewrite to contained require().
	res, err := Transform("re.js", `export {search} from "./sub.js";`)
	if err != nil || !strings.Contains(res.Source, `require("./sub.js")`) || len(res.Exports) != 1 || res.Exports[0] != "search" {
		t.Fatalf("expected relative re-export to succeed, got (%+v, %v)", res, err)
	}
}

func TestConvertManifestSecurityMapping(t *testing.T) {
	raw := []byte(`{
		"id":"navidrome-test","name":"Navidrome Test","version":"1.2.0","main":"index.js","playback":"stream",
		"minAppVersion":"0.1.8",
		"permissions":{"network":["*"]},
		"settings":[{"key":"server","label":"Server","type":"text"},{"key":"password","label":"Password","type":"password"}]
	}`)
	result, err := ConvertManifest(raw, []string{"home", "search", "stream", "lyrics", "remotePlay"})
	if err != nil {
		t.Fatal(err)
	}
	m := result.Manifest
	if m.SchemaVersion != 1 || m.Runtime != "mygo-music" || !m.Permissions.LocalNetwork || !m.Permissions.Secrets {
		t.Fatalf("unexpected normalized manifest: %+v", m)
	}
	if len(m.Permissions.Network) != 0 || len(m.Capabilities) != 4 || m.Settings[1].Type != "secret" {
		t.Fatalf("unsafe or incomplete mapping: %+v", m)
	}
	if len(result.Warnings) == 0 {
		t.Fatal("expected explicit compatibility warnings")
	}
}

func TestConvertManifestRejectsShellProcessAndAllowsBinaries(t *testing.T) {
	shellRaw := []byte(`{"id":"x","name":"X","version":"1","main":"index.js","playback":"stream","permissions":{"process":["sh"]}}`)
	if _, err := ConvertManifest(shellRaw, []string{"search"}); err == nil {
		t.Fatal("expected shell process permission to be rejected")
	}
	binRaw := []byte(`{"id":"bili","name":"Bili","version":"1","main":"index.js","playback":"stream","permissions":{"network":["api.example.com"],"process":["ffmpeg","/opt/homebrew/bin/ffmpeg"]},"requestHeaders":[{"hosts":["*.example.com"],"kinds":["image"],"headers":{"Referer":"https://example.com"}}]}`)
	res, err := ConvertManifest(binRaw, []string{"search", "stream", "signIn"})
	if err != nil {
		t.Fatalf("ConvertManifest allowlisted process failed: %v", err)
	}
	if len(res.Manifest.Permissions.Process) != 2 || len(res.Manifest.Permissions.RequestHeaders) != 1 {
		t.Fatalf("unexpected converted permissions: %+v", res.Manifest.Permissions)
	}
	if !res.Manifest.HasCapability("auth") {
		t.Fatalf("expected signIn export to map to auth capability, got %+v", res.Manifest.Capabilities)
	}
}

func TestFetchPromiseSurface(t *testing.T) {
	rt := goja.New()
	var called bool
	err := InstallFetch(rt, func(request goja.Value) (goja.Value, error) {
		called = true
		obj := request.ToObject(rt)
		if obj.Get("method").String() != "POST" || obj.Get("body").String() != "payload" {
			t.Fatalf("unexpected request: %#v", request.Export())
		}
		resp := rt.NewObject()
		_ = resp.Set("ok", true)
		_ = resp.Set("status", 200)
		hdrs := rt.NewObject()
		_ = hdrs.Set("Content-Type", "application/json")
		_ = resp.Set("headers", hdrs)
		_ = resp.Set("body", `{"title":"autumn"}`)
		return resp, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = rt.RunString(`async function run() {
		const response = await fetch("https://example.com/rest", {method: "POST", body: "payload"});
		const data = await response.json();
		const text = await response.text();
		return data.title + ":" + response.status + ":" + text.length + ":" + response.headers.get("content-type");
	}`)
	if err != nil {
		t.Fatal(err)
	}
	run, _ := goja.AssertFunction(rt.Get("run"))
	value, err := run(rt.NewObject())
	if err != nil {
		t.Fatal(err)
	}
	promise := value.Export().(*goja.Promise)
	if promise.State() != goja.PromiseStateFulfilled || promise.Result().String() != "autumn:200:18:application/json" {
		t.Fatalf("unexpected fetch result: %s (%v)", promise.Result(), promise.State())
	}
	if !called {
		t.Fatal("guarded callback was not called")
	}
}

func TestFetchRejectionAndAbortedSignal(t *testing.T) {
	rt := goja.New()
	calls := 0
	if err := InstallFetch(rt, func(request goja.Value) (goja.Value, error) {
		calls++
		return nil, errors.New("denied")
	}); err != nil {
		t.Fatal(err)
	}
	_, _ = rt.RunString(`async function denied() {
		try { await fetch("https://example.com"); return "miss"; } catch (e) { return "caught"; }
	}
	async function aborted() {
		try { await fetch("https://example.com", {signal: {aborted: true}}); return "miss"; } catch (e) { return "rejected"; }
	}`)
	for name, want := range map[string]string{"denied": "caught", "aborted": "rejected"} {
		fn, _ := goja.AssertFunction(rt.Get(name))
		value, err := fn(rt.NewObject())
		if err != nil {
			t.Fatal(err)
		}
		promise := value.Export().(*goja.Promise)
		if promise.Result().String() != want {
			t.Fatalf("%s = %s", name, promise.Result())
		}
	}
	if calls != 1 {
		t.Fatalf("aborted signal must not reach guarded callback, calls=%d", calls)
	}
}
