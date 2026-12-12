package mygocompat

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/dop251/goja"
)

// FetchCallback is adapted by the parent plugin runtime to its guarded hostFetch.
type FetchCallback func(request goja.Value) (goja.Value, error)

var allowedFetchFields = map[string]bool{
	"url": true, "method": true, "headers": true, "body": true,
	"timeoutMs": true, "responseType": true,
	"redirect": true, "signal": true, "credentials": true, "cache": true,
	"mode": true, "referrer": true, "referrerPolicy": true,
}

// InstallFetch exposes a small Promise-based fetch surface without an event loop.
func InstallFetch(rt *goja.Runtime, callback FetchCallback) error {
	if rt == nil || callback == nil {
		return errors.New("mygocompat fetch requires a runtime and callback")
	}
	resolve, reject, err := promiseFunctions(rt)
	if err != nil {
		return err
	}
	return rt.Set("fetch", func(call goja.FunctionCall) goja.Value {
		request, err := buildRequest(rt, call)
		if err != nil {
			return reject(err)
		}
		resp, err := callback(request)
		if err != nil {
			return reject(err)
		}
		wrapped, err := wrapResponse(rt, resp, resolve, reject)
		if err != nil {
			return reject(err)
		}
		return resolve(wrapped)
	})
}

type promiseResolver func(any) goja.Value

func promiseFunctions(rt *goja.Runtime) (promiseResolver, promiseResolver, error) {
	ctorVal := rt.Get("Promise")
	ctor, ok := ctorVal.(*goja.Object)
	if !ok || ctor == nil {
		return nil, nil, errors.New("goja Promise is unavailable")
	}
	makeFn := func(name string) (promiseResolver, error) {
		fn, ok := goja.AssertFunction(ctor.Get(name))
		if !ok {
			return nil, fmt.Errorf("goja Promise.%s is unavailable", name)
		}
		return func(value any) goja.Value {
			if errValue, ok := value.(error); ok {
				value = rt.NewGoError(errValue)
			}
			result, err := fn(ctor, rt.ToValue(value))
			if err != nil {
				panic(rt.NewGoError(err))
			}
			return result
		}, nil
	}
	resolve, err := makeFn("resolve")
	if err != nil {
		return nil, nil, err
	}
	reject, err := makeFn("reject")
	if err != nil {
		return nil, nil, err
	}
	return resolve, reject, nil
}

func buildRequest(rt *goja.Runtime, call goja.FunctionCall) (goja.Value, error) {
	if len(call.Arguments) == 0 {
		return nil, errors.New("fetch requires a URL or request object")
	}
	req := rt.NewObject()
	input := call.Arguments[0]
	if s, ok := input.Export().(string); ok {
		_ = req.Set("url", s)
	} else {
		obj := input.ToObject(rt)
		if obj == nil || goja.IsNull(input) || goja.IsUndefined(input) {
			return nil, errors.New("fetch input must be a URL string or plain request object")
		}
		if href := obj.Get("href"); href != nil && !goja.IsUndefined(href) && !goja.IsNull(href) && obj.Get("url") == nil {
			_ = req.Set("url", href.String())
		} else {
			for _, key := range obj.Keys() {
				if !allowedFetchFields[key] {
					continue
				}
				if err := req.Set(key, obj.Get(key)); err != nil {
					return nil, err
				}
			}
		}
	}
	if len(call.Arguments) > 1 && !goja.IsUndefined(call.Arguments[1]) && !goja.IsNull(call.Arguments[1]) {
		init := call.Arguments[1].ToObject(rt)
		if init == nil {
			return nil, errors.New("fetch init must be an object")
		}
		for _, key := range init.Keys() {
			if key == "url" || !allowedFetchFields[key] {
				continue
			}
			val := init.Get(key)
			if key == "signal" && val != nil && !goja.IsUndefined(val) && !goja.IsNull(val) {
				if sigObj := val.ToObject(rt); sigObj != nil {
					if ab := sigObj.Get("aborted"); ab != nil && ab.ToBoolean() {
						return nil, errors.New("AbortError: The operation was aborted")
					}
				}
				continue
			}
			if key == "headers" && val != nil && !goja.IsUndefined(val) && !goja.IsNull(val) {
				if hObj := val.ToObject(rt); hObj != nil {
					if mVal := hObj.Get("_map"); mVal != nil && !goja.IsUndefined(mVal) && !goja.IsNull(mVal) {
						val = mVal
					}
				}
			}
			if key == "body" && val != nil && !goja.IsUndefined(val) && !goja.IsNull(val) {
				if _, ok := val.Export().(string); !ok {
					if rawBytes, berr := extractBytes(rt, val); berr == nil && rawBytes != nil {
						val = rt.ToValue(string(rawBytes))
					} else if bObj := val.ToObject(rt); bObj != nil {
						if ts := bObj.Get("toString"); ts != nil && !goja.IsUndefined(ts) {
							if fn, ok := goja.AssertFunction(ts); ok {
								if sVal, err := fn(bObj); err == nil {
									val = sVal
								}
							}
						}
					}
				}
			}
			if err := req.Set(key, val); err != nil {
				return nil, err
			}
		}
	}
	if req.Get("url") == nil || goja.IsUndefined(req.Get("url")) || req.Get("url").String() == "" {
		return nil, errors.New("fetch request is missing url")
	}
	return req, nil
}

func wrapResponse(rt *goja.Runtime, value goja.Value, resolve, reject promiseResolver) (goja.Value, error) {
	obj, ok := value.(*goja.Object)
	if !ok || obj == nil {
		return nil, errors.New("guarded fetch returned an invalid response")
	}
	out := rt.NewObject()
	for _, key := range []string{"ok", "status", "statusText", "url", "body"} {
		if err := out.Set(key, obj.Get(key)); err != nil {
			return nil, err
		}
	}
	if err := out.Set("headers", wrapHeaders(rt, obj.Get("headers"), obj.Get("_setCookies"))); err != nil {
		return nil, err
	}
	var body string
	if bodyVal := obj.Get("body"); bodyVal != nil && !goja.IsUndefined(bodyVal) && !goja.IsNull(bodyVal) {
		body = bodyVal.String()
	}
	rawAB := obj.Get("_rawBytes")
	_ = out.Set("text", func() goja.Value { return resolve(rt.ToValue(body)) })
	_ = out.Set("json", func() goja.Value {
		var parsed any
		if err := json.Unmarshal([]byte(body), &parsed); err != nil {
			return reject(fmt.Errorf("解析 JSON 响应失败：%w", err))
		}
		return resolve(rt.ToValue(parsed))
	})
	_ = out.Set("arrayBuffer", func() goja.Value {
		if rawAB != nil && !goja.IsUndefined(rawAB) && !goja.IsNull(rawAB) {
			return resolve(rawAB)
		}
		return resolve(rt.ToValue(rt.NewArrayBuffer([]byte(body))))
	})
	_ = out.Set("bytes", func() goja.Value {
		abVal := rawAB
		if abVal == nil || goja.IsUndefined(abVal) || goja.IsNull(abVal) {
			abVal = rt.ToValue(rt.NewArrayBuffer([]byte(body)))
		}
		if ctor, ok := goja.AssertConstructor(rt.Get("Uint8Array")); ok {
			if arr, err := ctor(nil, abVal); err == nil {
				return resolve(arr)
			}
		}
		return resolve(abVal)
	})
	_ = out.Set("clone", func() goja.Value {
		cloned, err := wrapResponse(rt, value, resolve, reject)
		if err != nil {
			panic(rt.NewGoError(err))
		}
		return cloned
	})
	return out, nil
}

func wrapHeaders(rt *goja.Runtime, raw goja.Value, setCookiesVal goja.Value) *goja.Object {
	headers := rt.NewObject()
	lower := map[string]string{}
	if raw != nil && !goja.IsUndefined(raw) && !goja.IsNull(raw) {
		if src := raw.ToObject(rt); src != nil {
			for _, k := range src.Keys() {
				v := src.Get(k)
				if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
					continue
				}
				str := v.String()
				_ = headers.Set(k, str)
				lower[strings.ToLower(k)] = str
			}
		}
	}
	var setCookies []string
	if setCookiesVal != nil && !goja.IsUndefined(setCookiesVal) && !goja.IsNull(setCookiesVal) {
		if list, ok := setCookiesVal.Export().([]string); ok {
			setCookies = append([]string(nil), list...)
		}
	}
	_ = headers.Set("get", func(name string) goja.Value {
		if val, ok := lower[strings.ToLower(strings.TrimSpace(name))]; ok {
			return rt.ToValue(val)
		}
		return goja.Null()
	})
	_ = headers.Set("has", func(name string) bool {
		_, ok := lower[strings.ToLower(strings.TrimSpace(name))]
		return ok
	})
	_ = headers.Set("getSetCookie", func() []string {
		return append([]string(nil), setCookies...)
	})
	_ = headers.Set("forEach", func(c goja.FunctionCall) goja.Value {
		if len(c.Arguments) == 0 {
			return goja.Undefined()
		}
		fn, ok := goja.AssertFunction(c.Arguments[0])
		if !ok {
			return goja.Undefined()
		}
		for k, v := range lower {
			if _, err := fn(goja.Undefined(), rt.ToValue(v), rt.ToValue(k), headers); err != nil {
				panic(err)
			}
		}
		return goja.Undefined()
	})
	_ = headers.Set("entries", func() [][]string {
		out := make([][]string, 0, len(lower))
		for k, v := range lower {
			out = append(out, []string{k, v})
		}
		return out
	})
	return headers
}
