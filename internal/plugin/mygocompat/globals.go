package mygocompat

import (
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"errors"
	"fmt"
	"hash"
	"net/url"
	"sort"
	"strings"

	"github.com/dop251/goja"
)

// InstallWebGlobals installs lightweight, dependency-free Web standard globals commonly used by
// MyGo Music plugins (URL, URLSearchParams, TextEncoder, TextDecoder, atob, btoa, AbortController,
// and Web Crypto helpers) without introducing Node.js or OS access.
func InstallWebGlobals(rt *goja.Runtime) error {
	if rt == nil {
		return errors.New("mygocompat globals require a runtime")
	}
	if err := installBase64Globals(rt); err != nil {
		return err
	}
	if err := installTextCodecGlobals(rt); err != nil {
		return err
	}
	if err := installURLGlobals(rt); err != nil {
		return err
	}
	if err := installAbortGlobals(rt); err != nil {
		return err
	}
	if err := installHeadersAndBufferGlobals(rt); err != nil {
		return err
	}
	if err := installWebCryptoGlobal(rt); err != nil {
		return err
	}
	return nil
}

func installBase64Globals(rt *goja.Runtime) error {
	if err := rt.Set("atob", func(encoded string) string {
		cleaned := strings.Map(func(r rune) rune {
			switch r {
			case ' ', '\t', '\n', '\r', '\f':
				return -1
			default:
				return r
			}
		}, encoded)
		raw, err := base64.StdEncoding.DecodeString(cleaned)
		if err != nil {
			raw, err = base64.RawStdEncoding.DecodeString(cleaned)
			if err != nil {
				panic(rt.NewGoError(fmt.Errorf("atob: invalid base64 input: %w", err)))
			}
		}
		// Latin-1 string semantics matching WHATWG atob.
		runes := make([]rune, len(raw))
		for i, b := range raw {
			runes[i] = rune(b)
		}
		return string(runes)
	}); err != nil {
		return err
	}
	return rt.Set("btoa", func(text string) string {
		raw := make([]byte, 0, len(text))
		for _, r := range text {
			if r > 0xFF {
				panic(rt.NewTypeError("btoa: string contains characters outside the Latin1 range"))
			}
			raw = append(raw, byte(r))
		}
		return base64.StdEncoding.EncodeToString(raw)
	})
}

func installTextCodecGlobals(rt *goja.Runtime) error {
	if err := rt.Set("TextEncoder", func(call goja.ConstructorCall) *goja.Object {
		obj := call.This
		_ = obj.Set("encoding", "utf-8")
		_ = obj.Set("encode", func(c goja.FunctionCall) goja.Value {
			var s string
			if len(c.Arguments) > 0 && !goja.IsUndefined(c.Arguments[0]) {
				s = c.Arguments[0].String()
			}
			ab := rt.NewArrayBuffer([]byte(s))
			ctor, ok := goja.AssertConstructor(rt.Get("Uint8Array"))
			if ok {
				if arr, err := ctor(nil, rt.ToValue(ab)); err == nil {
					return arr
				}
			}
			return rt.ToValue(ab)
		})
		return nil
	}); err != nil {
		return err
	}
	return rt.Set("TextDecoder", func(call goja.ConstructorCall) *goja.Object {
		obj := call.This
		_ = obj.Set("encoding", "utf-8")
		_ = obj.Set("decode", func(c goja.FunctionCall) goja.Value {
			if len(c.Arguments) == 0 || goja.IsUndefined(c.Arguments[0]) || goja.IsNull(c.Arguments[0]) {
				return rt.ToValue("")
			}
			data, err := extractBytes(rt, c.Arguments[0])
			if err != nil {
				panic(rt.NewTypeError(err.Error()))
			}
			return rt.ToValue(string(data))
		})
		return nil
	})
}

type kvPair struct {
	key string
	val string
}

func newURLSearchParamsObject(rt *goja.Runtime, pairs []kvPair, onChange func(encoded string)) *goja.Object {
	obj := rt.NewObject()
	notify := func() {
		if onChange != nil {
			onChange(encodeQueryPairs(pairs))
		}
	}
	_ = obj.Set("append", func(k, v string) {
		pairs = append(pairs, kvPair{key: k, val: v})
		notify()
	})
	_ = obj.Set("set", func(k, v string) {
		found := false
		out := make([]kvPair, 0, len(pairs)+1)
		for _, p := range pairs {
			if p.key == k {
				if !found {
					out = append(out, kvPair{key: k, val: v})
					found = true
				}
				continue
			}
			out = append(out, p)
		}
		if !found {
			out = append(out, kvPair{key: k, val: v})
		}
		pairs = out
		notify()
	})
	_ = obj.Set("delete", func(k string) {
		out := make([]kvPair, 0, len(pairs))
		for _, p := range pairs {
			if p.key != k {
				out = append(out, p)
			}
		}
		pairs = out
		notify()
	})
	_ = obj.Set("get", func(k string) goja.Value {
		for _, p := range pairs {
			if p.key == k {
				return rt.ToValue(p.val)
			}
		}
		return goja.Null()
	})
	_ = obj.Set("getAll", func(k string) []string {
		var out []string
		for _, p := range pairs {
			if p.key == k {
				out = append(out, p.val)
			}
		}
		return out
	})
	_ = obj.Set("has", func(k string) bool {
		for _, p := range pairs {
			if p.key == k {
				return true
			}
		}
		return false
	})
	_ = obj.Set("sort", func() {
		sort.SliceStable(pairs, func(i, j int) bool { return pairs[i].key < pairs[j].key })
		notify()
	})
	_ = obj.Set("toString", func() string {
		return encodeQueryPairs(pairs)
	})
	_ = obj.Set("forEach", func(c goja.FunctionCall) goja.Value {
		if len(c.Arguments) == 0 {
			return goja.Undefined()
		}
		fn, ok := goja.AssertFunction(c.Arguments[0])
		if !ok {
			return goja.Undefined()
		}
		var thisArg goja.Value = goja.Undefined()
		if len(c.Arguments) > 1 {
			thisArg = c.Arguments[1]
		}
		for _, p := range pairs {
			if _, err := fn(thisArg, rt.ToValue(p.val), rt.ToValue(p.key), obj); err != nil {
				panic(err)
			}
		}
		return goja.Undefined()
	})
	_ = obj.Set("keys", func() []string {
		out := make([]string, len(pairs))
		for i, p := range pairs {
			out[i] = p.key
		}
		return out
	})
	_ = obj.Set("values", func() []string {
		out := make([]string, len(pairs))
		for i, p := range pairs {
			out[i] = p.val
		}
		return out
	})
	_ = obj.Set("entries", func() [][]string {
		out := make([][]string, len(pairs))
		for i, p := range pairs {
			out[i] = []string{p.key, p.val}
		}
		return out
	})
	_ = obj.Set("size", len(pairs))
	return obj
}

func parseQueryPairs(raw string) []kvPair {
	q := strings.TrimPrefix(raw, "?")
	if q == "" {
		return nil
	}
	parts := strings.Split(q, "&")
	out := make([]kvPair, 0, len(parts))
	for _, part := range parts {
		if part == "" {
			continue
		}
		k, v, _ := strings.Cut(part, "=")
		dk, err1 := url.QueryUnescape(k)
		if err1 != nil {
			dk = k
		}
		dv, err2 := url.QueryUnescape(v)
		if err2 != nil {
			dv = v
		}
		out = append(out, kvPair{key: dk, val: dv})
	}
	return out
}

func encodeQueryPairs(pairs []kvPair) string {
	if len(pairs) == 0 {
		return ""
	}
	var b strings.Builder
	for i, p := range pairs {
		if i > 0 {
			b.WriteByte('&')
		}
		b.WriteString(url.QueryEscape(p.key))
		b.WriteByte('=')
		b.WriteString(url.QueryEscape(p.val))
	}
	return b.String()
}

func installURLGlobals(rt *goja.Runtime) error {
	if err := rt.Set("URLSearchParams", func(call goja.ConstructorCall) *goja.Object {
		var pairs []kvPair
		if len(call.Arguments) > 0 && !goja.IsUndefined(call.Arguments[0]) && !goja.IsNull(call.Arguments[0]) {
			arg := call.Arguments[0]
			if s, ok := arg.Export().(string); ok {
				pairs = parseQueryPairs(s)
			} else if obj := arg.ToObject(rt); obj != nil {
				if entriesVal := obj.Get("entries"); entriesVal != nil && !goja.IsUndefined(entriesVal) {
					if fn, ok := goja.AssertFunction(entriesVal); ok {
						if res, err := fn(obj); err == nil {
							if rows, ok := res.Export().([][]string); ok {
								for _, row := range rows {
									if len(row) >= 2 {
										pairs = append(pairs, kvPair{key: row[0], val: row[1]})
									}
								}
							}
						}
					}
				}
				if len(pairs) == 0 {
					for _, k := range obj.Keys() {
						v := obj.Get(k)
						if v == nil || goja.IsUndefined(v) {
							continue
						}
						pairs = append(pairs, kvPair{key: k, val: v.String()})
					}
				}
			}
		}
		return newURLSearchParamsObject(rt, pairs, nil)
	}); err != nil {
		return err
	}

	return rt.Set("URL", func(call goja.ConstructorCall) *goja.Object {
		if len(call.Arguments) == 0 {
			panic(rt.NewTypeError("URL constructor requires at least 1 argument"))
		}
		raw := call.Arguments[0].String()
		var parsed *url.URL
		var err error
		if len(call.Arguments) > 1 && !goja.IsUndefined(call.Arguments[1]) && !goja.IsNull(call.Arguments[1]) {
			base, berr := url.Parse(call.Arguments[1].String())
			if berr != nil {
				panic(rt.NewTypeError("Invalid base URL: " + berr.Error()))
			}
			rel, rerr := url.Parse(raw)
			if rerr != nil {
				panic(rt.NewTypeError("Invalid URL: " + rerr.Error()))
			}
			parsed = base.ResolveReference(rel)
		} else {
			parsed, err = url.Parse(raw)
			if err != nil || parsed.Scheme == "" {
				panic(rt.NewTypeError("Invalid URL: " + raw))
			}
		}
		obj := rt.NewObject()
		syncFields := func() {
			protocol := ""
			if parsed.Scheme != "" {
				protocol = strings.ToLower(parsed.Scheme) + ":"
			}
			origin := ""
			if parsed.Scheme != "" && parsed.Host != "" {
				origin = strings.ToLower(parsed.Scheme) + "://" + parsed.Host
			}
			pathname := parsed.EscapedPath()
			if pathname == "" && parsed.Host != "" {
				pathname = "/"
			}
			search := ""
			if parsed.RawQuery != "" {
				search = "?" + parsed.RawQuery
			}
			hash := ""
			if parsed.Fragment != "" {
				hash = "#" + parsed.Fragment
			}
			username := ""
			password := ""
			if parsed.User != nil {
				username = parsed.User.Username()
				password, _ = parsed.User.Password()
			}
			_ = obj.Set("href", parsed.String())
			_ = obj.Set("origin", origin)
			_ = obj.Set("protocol", protocol)
			_ = obj.Set("username", username)
			_ = obj.Set("password", password)
			_ = obj.Set("host", parsed.Host)
			_ = obj.Set("hostname", parsed.Hostname())
			_ = obj.Set("port", parsed.Port())
			_ = obj.Set("pathname", pathname)
			_ = obj.Set("search", search)
			_ = obj.Set("hash", hash)
		}
		sp := newURLSearchParamsObject(rt, parseQueryPairs(parsed.RawQuery), func(encoded string) {
			parsed.RawQuery = encoded
			syncFields()
		})
		_ = obj.Set("searchParams", sp)
		_ = obj.Set("toString", func() string { return parsed.String() })
		_ = obj.Set("toJSON", func() string { return parsed.String() })
		syncFields()
		return obj
	})
}

func installAbortGlobals(rt *goja.Runtime) error {
	_, err := rt.RunString(`
(function() {
  if (typeof globalThis.AbortController !== "undefined") return;
  function AbortSignal() {
    this.aborted = false;
    this.reason = undefined;
    this._listeners = [];
  }
  AbortSignal.prototype.addEventListener = function(type, fn) {
    if (type === "abort" && typeof fn === "function") this._listeners.push(fn);
  };
  AbortSignal.prototype.removeEventListener = function(type, fn) {
    if (type !== "abort") return;
    this._listeners = this._listeners.filter(function(x) { return x !== fn; });
  };
  AbortSignal.prototype.throwIfAborted = function() {
    if (this.aborted) throw this.reason || new Error("AbortError");
  };
  function AbortController() {
    this.signal = new AbortSignal();
  }
  AbortController.prototype.abort = function(reason) {
    if (this.signal.aborted) return;
    this.signal.aborted = true;
    this.signal.reason = reason !== undefined ? reason : new Error("AbortError");
    var list = this.signal._listeners.slice();
    for (var i = 0; i < list.length; i++) {
      try { list[i].call(this.signal, { type: "abort", target: this.signal }); } catch (_) {}
    }
  };
  globalThis.AbortSignal = AbortSignal;
  globalThis.AbortController = AbortController;
})();
`)
	return err
}

func installHeadersAndBufferGlobals(rt *goja.Runtime) error {
	_, err := rt.RunString(`
(function() {
  if (typeof globalThis.queueMicrotask === "undefined") {
    globalThis.queueMicrotask = function(fn) {
      Promise.resolve().then(fn);
    };
  }
  if (typeof globalThis.structuredClone === "undefined") {
    globalThis.structuredClone = function(val) {
      return val === undefined ? undefined : JSON.parse(JSON.stringify(val));
    };
  }
  if (typeof globalThis.Headers === "undefined") {
    function Headers(init) {
      this._map = Object.create(null);
      if (!init) return;
      if (init instanceof Headers) {
        init.forEach((v, k) => this.append(k, v));
      } else if (Array.isArray(init)) {
        for (var i = 0; i < init.length; i++) {
          if (init[i] && init[i].length >= 2) this.append(init[i][0], init[i][1]);
        }
      } else if (typeof init === "object") {
        var keys = Object.keys(init);
        for (var j = 0; j < keys.length; j++) this.set(keys[j], init[keys[j]]);
      }
    }
    Headers.prototype.set = function(k, v) { this._map[String(k).toLowerCase()] = String(v); };
    Headers.prototype.append = function(k, v) {
      var lk = String(k).toLowerCase();
      this._map[lk] = lk in this._map ? this._map[lk] + ", " + String(v) : String(v);
    };
    Headers.prototype.get = function(k) {
      var lk = String(k).toLowerCase();
      return lk in this._map ? this._map[lk] : null;
    };
    Headers.prototype.has = function(k) { return String(k).toLowerCase() in this._map; };
    Headers.prototype.delete = function(k) { delete this._map[String(k).toLowerCase()]; };
    Headers.prototype.forEach = function(cb, thisArg) {
      var keys = Object.keys(this._map);
      for (var i = 0; i < keys.length; i++) cb.call(thisArg, this._map[keys[i]], keys[i], this);
    };
    Headers.prototype.entries = function() {
      var keys = Object.keys(this._map), out = [];
      for (var i = 0; i < keys.length; i++) out.push([keys[i], this._map[keys[i]]]);
      return out;
    };
    Headers.prototype.keys = function() { return Object.keys(this._map); };
    Headers.prototype.values = function() { return Object.keys(this._map).map((k) => this._map[k]); };
    globalThis.Headers = Headers;
  }
  if (typeof globalThis.Buffer === "undefined") {
    function _toHex(bytes) {
      var out = "";
      for (var i = 0; i < bytes.length; i++) {
        var h = bytes[i].toString(16);
        out += h.length === 1 ? "0" + h : h;
      }
      return out;
    }
    function _fromHex(str) {
      var clean = String(str).replace(/[^0-9a-fA-F]/g, "");
      var out = new Uint8Array(Math.floor(clean.length / 2));
      for (var i = 0; i < out.length; i++) out[i] = parseInt(clean.substr(i * 2, 2), 16);
      return out;
    }
    function _bytesToB64(bytes) {
      var s = "";
      for (var i = 0; i < bytes.length; i++) s += String.fromCharCode(bytes[i]);
      return btoa(s);
    }
    function _b64ToBytes(str) {
      var s = atob(String(str));
      var out = new Uint8Array(s.length);
      for (var i = 0; i < s.length; i++) out[i] = s.charCodeAt(i) & 0xff;
      return out;
    }
    function _wrapBuf(u8) {
      u8.toString = function(enc) {
        var e = (enc || "utf8").toLowerCase();
        if (e === "hex") return _toHex(this);
        if (e === "base64") return _bytesToB64(this);
        if (e === "base64url") return _bytesToB64(this).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
        if (e === "latin1" || e === "binary") {
          var s = "";
          for (var i = 0; i < this.length; i++) s += String.fromCharCode(this[i]);
          return s;
        }
        return new TextDecoder().decode(this);
      };
      u8._isBuffer = true;
      return u8;
    }
    var Buffer = {
      isBuffer: function(v) { return Boolean(v && (v._isBuffer || v instanceof Uint8Array)); },
      alloc: function(n, fill) {
        var u8 = new Uint8Array(n || 0);
        if (fill !== undefined) u8.fill(typeof fill === "number" ? fill : String(fill).charCodeAt(0));
        return _wrapBuf(u8);
      },
      from: function(input, enc) {
        if (typeof input === "string") {
          var e = (enc || "utf8").toLowerCase();
          if (e === "hex") return _wrapBuf(_fromHex(input));
          if (e === "base64") return _wrapBuf(_b64ToBytes(input));
          if (e === "base64url") return _wrapBuf(_b64ToBytes(input.replace(/-/g, "+").replace(/_/g, "/")));
          if (e === "latin1" || e === "binary") {
            var b = new Uint8Array(input.length);
            for (var i = 0; i < input.length; i++) b[i] = input.charCodeAt(i) & 0xff;
            return _wrapBuf(b);
          }
          return _wrapBuf(new TextEncoder().encode(input));
        }
        if (input instanceof ArrayBuffer) return _wrapBuf(new Uint8Array(input));
        if (ArrayBuffer.isView(input)) return _wrapBuf(new Uint8Array(input.buffer, input.byteOffset, input.byteLength));
        if (Array.isArray(input)) return _wrapBuf(new Uint8Array(input));
        return _wrapBuf(new Uint8Array(0));
      },
      concat: function(list) {
        var total = 0;
        for (var i = 0; i < list.length; i++) total += list[i].length;
        var out = new Uint8Array(total);
        var off = 0;
        for (var j = 0; j < list.length; j++) { out.set(list[j], off); off += list[j].length; }
        return _wrapBuf(out);
      }
    };
    globalThis.Buffer = Buffer;
  }
})();
`)
	return err
}

func installWebCryptoGlobal(rt *goja.Runtime) error {
	resolve, reject, err := promiseFunctions(rt)
	if err != nil {
		return err
	}
	cryptoObj := rt.NewObject()
	_ = cryptoObj.Set("randomUUID", func() string {
		var b [16]byte
		_, _ = rand.Read(b[:])
		b[6] = (b[6] & 0x0f) | 0x40
		b[8] = (b[8] & 0x3f) | 0x80
		return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
	})
	_ = cryptoObj.Set("getRandomValues", func(c goja.FunctionCall) goja.Value {
		if len(c.Arguments) == 0 {
			panic(rt.NewTypeError("crypto.getRandomValues requires a TypedArray"))
		}
		obj := c.Arguments[0].ToObject(rt)
		if obj == nil {
			panic(rt.NewTypeError("crypto.getRandomValues requires a TypedArray"))
		}
		lengthVal := obj.Get("length")
		if lengthVal == nil || goja.IsUndefined(lengthVal) {
			panic(rt.NewTypeError("crypto.getRandomValues requires a TypedArray"))
		}
		n := int(lengthVal.ToInteger())
		if n < 0 || n > 65536 {
			panic(rt.NewTypeError("crypto.getRandomValues length out of range"))
		}
		buf := make([]byte, n)
		_, _ = rand.Read(buf)
		for i := 0; i < n; i++ {
			_ = obj.Set(fmt.Sprintf("%d", i), int(buf[i]))
		}
		return c.Arguments[0]
	})
	subtle := rt.NewObject()
	_ = subtle.Set("digest", func(c goja.FunctionCall) goja.Value {
		if len(c.Arguments) < 2 {
			return reject(errors.New("crypto.subtle.digest requires algorithm and data"))
		}
		alg := ""
		if s, ok := c.Arguments[0].Export().(string); ok {
			alg = s
		} else if obj := c.Arguments[0].ToObject(rt); obj != nil {
			if name := obj.Get("name"); name != nil && !goja.IsUndefined(name) {
				alg = name.String()
			}
		}
		data, err := extractBytes(rt, c.Arguments[1])
		if err != nil {
			return reject(err)
		}
		var h hash.Hash
		switch strings.ToUpper(strings.TrimSpace(alg)) {
		case "SHA-1":
			h = sha1.New()
		case "SHA-256":
			h = sha256.New()
		case "SHA-384":
			h = sha512.New384()
		case "SHA-512":
			h = sha512.New()
		default:
			return reject(fmt.Errorf("crypto.subtle.digest: unsupported algorithm %q", alg))
		}
		_, _ = h.Write(data)
		return resolve(rt.ToValue(rt.NewArrayBuffer(h.Sum(nil))))
	})
	_ = cryptoObj.Set("subtle", subtle)
	return rt.Set("crypto", cryptoObj)
}

func extractBytes(rt *goja.Runtime, v goja.Value) ([]byte, error) {
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return nil, nil
	}
	if ab, ok := v.Export().(goja.ArrayBuffer); ok {
		return append([]byte(nil), ab.Bytes()...), nil
	}
	if raw, ok := v.Export().([]byte); ok {
		return append([]byte(nil), raw...), nil
	}
	if obj := v.ToObject(rt); obj != nil {
		if bufVal := obj.Get("buffer"); bufVal != nil && !goja.IsUndefined(bufVal) {
			if ab, ok := bufVal.Export().(goja.ArrayBuffer); ok {
				b := ab.Bytes()
				off := 0
				length := len(b)
				if ov := obj.Get("byteOffset"); ov != nil && !goja.IsUndefined(ov) {
					off = int(ov.ToInteger())
				}
				if lv := obj.Get("byteLength"); lv != nil && !goja.IsUndefined(lv) {
					length = int(lv.ToInteger())
				}
				if off >= 0 && length >= 0 && off+length <= len(b) {
					return append([]byte(nil), b[off:off+length]...), nil
				}
			}
		}
		if lv := obj.Get("length"); lv != nil && !goja.IsUndefined(lv) {
			n := int(lv.ToInteger())
			if n >= 0 && n <= 8*1024*1024 {
				out := make([]byte, n)
				for i := 0; i < n; i++ {
					if elem := obj.Get(fmt.Sprintf("%d", i)); elem != nil && !goja.IsUndefined(elem) {
						out[i] = byte(elem.ToInteger())
					}
				}
				return out, nil
			}
		}
	}
	return nil, errors.New("expected ArrayBuffer or TypedArray")
}
