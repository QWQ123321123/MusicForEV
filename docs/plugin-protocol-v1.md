# MusicForEV Plugin Protocol v1

MusicForEV 提供精简、独立的纯 Go JavaScript 插件协议（基于 `github.com/dop251/goja`，ES2015+ 同步调用模型）。每个插件位于 `<userDataDir>/plugins/<plugin-id>/` 目录（便携模式下位于 `./data/plugins/<plugin-id>/`），支持通过 **插件** 管理页导入本地文件夹或 `.zip` 压缩包（安装前校验 manifest 并展示权限预览）。

仓库自带零外部抓取示例插件：[plugins-example/mock-catalog/](../plugins-example/mock-catalog/)。

## 1. `plugin.json` 清单规范

```json
{
  "schemaVersion": 1,
  "id": "example-source",
  "name": "Example Source",
  "version": "0.1.0",
  "minAppVersion": "0.1.0",
  "author": "Author Name",
  "description": "Short summary",
  "main": "index.js",
  "capabilities": ["browse", "search", "stream", "lyrics", "auth"],
  "permissions": {
    "network": ["api.example.com", "*.cdn.example.com"],
    "localNetwork": false,
    "secrets": true
  },
  "settings": [
    { "key": "endpoint", "label": "Endpoint", "type": "text", "required": true },
    { "key": "apiKey", "label": "API Key", "type": "secret" },
    { "key": "quality", "label": "Preferred Quality", "type": "select", "default": "high", "options": ["lossless", "high", "standard"] }
  ]
}
```

- `schemaVersion`：必须为 `1`。
- `id`：匹配 `^[a-z0-9][a-z0-9-_]{0,63}$`，禁止使用保留名 `local`、`all`，且须与安装目录名一致。
- `main`：插件根目录内的相对 `.js` / `.cjs` / `.mjs` 路径，禁止绝对路径、盘符、符号链接与 `..` 穿越。
- `capabilities`：至少包含一项，合法值为 `browse`、`search`、`stream`、`lyrics`、`auth`。
- `permissions.network`：公网域名白名单，仅允许精确主机名或至少两级后缀的前缀通配符（如 `*.cdn.example.com`），禁止 `*`、`*.com`、协议头或路径。
- `permissions.localNetwork`：默认 `false`。设为 `true` 后，**仍需**用户在插件设置界面逐一显式授权目标 `host` 或 `host:port`（如 `127.0.0.1:8787`）方可访问回环/链路本地/私有内网地址。
- `permissions.secrets`：控制是否允许脚本调用 `host.secrets.*`。
- `settings[].type`：支持 `text`、`secret`、`select`、`number`、`bool`。其中 `secret` 字段由宿主自动存入系统密钥环（`mygo.Secrets`），绝不写入 `plugin_settings` SQLite 表、`kv_settings` 或 UI 快照。

## 2. 导出钩子（`module.exports`）

所有宿主 API 均为同步调用，每个插件在独立 `goja.Runtime` 串行工作线程中执行并受超时 `Interrupt` 保护（死循环超时后自动中断并重建干净运行时）。

| 钩子 | 对应能力 | 参数与返回值 |
| --- | --- | --- |
| `browse(cursor, section)` | `browse` | 返回 `{ section, sections: [{ id, title }], title, tracks, collections, nextCursor, hasMore }` |
| `search(query, kind, page)` | `search` | `kind` 为 `track` / `album` / `playlist` / `artist`，返回 `{ tracks, collections, hasMore }` |
| `getCollection(kind, id, page)` | `browse` / `search` | 返回 `{ collection, tracks, hasMore }` |
| `resolveStream(itemId, quality)` | `stream` | 返回候选数组或 `{ streams: [{ url, headers, format, codec, quality, bitrate, ttlSec, replayGainDb, sizeBytes }] }`；命中 HE-AAC / Opus 等未内置编码时自动尝试下一候选并提示用户 |
| `resolveLyrics(track)` | `lyrics` | 返回 `{ title, artist, format, lrc, tlyric, lines }` 或 `null`；支持标准 LRC、增强逐字 LRC（`<mm:ss.xx>`）及结构化行/字数组 |
| `searchLyrics(query)` | `lyrics` | 可选，返回 `[{ id, title, artist, durationMs, format, lrc, tlyric, lines }]` |
| `authStart()` | `auth` | 返回 `{ sessionId, qrText, verificationUrl, userCode, message, intervalSec, expiresInSec }` |
| `authPoll(sessionId)` | `auth` | 返回 `{ status: "pending" \| "authorized" \| "expired" \| "denied" \| "error", message, accountLabel }` |
| `authLogout()` | `auth` | 清除插件自身登录态及密钥环 token |

## 3. 宿主注入对象（`host`）

外部子进程执行接口（`exec`/`spawn`）与宿主文件系统 API **完全关闭**。

- `host.http.fetch(urlOrReq)`：支持 `GET`/`POST`/`PUT`/`PATCH`/`DELETE`/`HEAD`，请求体上限 1 MiB，响应体上限 4 MiB；对 URL、DNS 解析 IP（禁代理绕过、防 DNS rebinding）及每次 HTTP 重定向跳数（最多 5 跳，跨主机自动剥离 `Authorization`/`Cookie`）重复校验白名单与 SSRF 策略。返回 `{ ok, status, statusText, url, headers, body, text(), json() }`。
- `host.storage.get(key)` / `set(key, value)` / `delete(key)`：按 `plugin-id` 隔离的 SQLite 非敏感 KV 存储，单插件默认配额 1 MiB。
- `host.secrets.get(key)` / `set(key, value)` / `delete(key)`：需 `permissions.secrets: true`，按 `plugin:<id>:<key>` 隔离保存在系统密钥环。
- `host.settings.get()`：返回当前非敏感配置键值映射（自动合并 `default` 值，不含 `secret` 字段）。
- `host.log.info/warn/error(...)`（以及 `console.log/warn/error`）：输出带插件前缀的脱敏日志（自动抹除 `Authorization`、`Cookie`、`Bearer` 令牌与 URL query 参数）。

## 4. ZIP / 目录导入限制

- 单插件最多 `128` 个文件，单文件上限 `8 MiB`，解压总大小上限 `32 MiB`。
- 禁止 `..` 路径穿越（ZipSlip）、绝对路径、盘符前缀、符号链接及非常规文件。
- 卸载插件仅删除插件目录及其私有 `plugin_kv` / `plugin_settings`，并将 `tracks.available` 置为 `0`，**不会**删除用户的 `track_user_meta`、标签、歌单或 `play_events`。
