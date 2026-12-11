# MusicForEV Plugin Protocol v1

MusicForEV 提供精简、独立的纯 Go JavaScript 插件协议（基于 `github.com/dop251/goja`，ES2015+ 同步调用模型）。每个插件位于 `<userDataDir>/plugins/<plugin-id>/` 目录（便携模式下位于 `./data/plugins/<plugin-id>/`），支持通过 **插件** 管理页导入本地文件夹或 `.zip` 压缩包（安装前校验 manifest 并展示权限预览）。

仓库自带两个可直接安装的官方示例插件：

- [plugins-example/mock-catalog/](../plugins-example/mock-catalog/)：零外部抓取的离线 Mock 音源。
- [plugins-example/subsonic/](../plugins-example/subsonic/)：通用 Subsonic / Navidrome 自建服务器音源（官方 API token 认证）。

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
- `runtime`：可选。省略时为 MusicForEV 原生 v1 插件；唯一支持的兼容值为 `mygo-music`（MyGo Music 有限兼容适配器，见第 5 节）。其他值一律拒绝加载。
- `capabilities`：至少包含一项，合法值为 `browse`、`search`、`stream`、`lyrics`、`auth`。
- `permissions.network`：公网域名白名单，仅允许精确主机名或至少两级后缀的前缀通配符（如 `*.cdn.example.com`），禁止 `*`、`*.com`、协议头或路径。`runtime: "mygo-music"` 插件导入时上游的 `"*"` 通配会归一化为空白名单，脚本仍须逐主机申请用户授权。
- `permissions.localNetwork`：默认 `false`。设为 `true` 后，**仍需**用户在插件设置界面逐一显式授权目标 `host` 或 `host:port`（如 `127.0.0.1:8787`）方可访问回环/链路本地/私有内网地址；该授权同样适用于用户自建的公网 Subsonic/Navidrome 服务器域名（见第 6 节）。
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
- `host.random.hex(bytes)`：返回 `4`–`64` 字节密码学随机数的十六进制字符串（`crypto/rand`），供 Subsonic 等协议生成 salt 使用；不暴露 `Math.random` 作为安全随机源。
- `host.log.info/warn/error(...)`（以及 `console.log/warn/error`）：输出带插件前缀的脱敏日志（自动抹除 `Authorization`、`Cookie`、`Bearer` 令牌与 URL query 参数）。

## 4. ZIP / 目录导入限制

- 单插件最多 `128` 个文件，单文件上限 `8 MiB`，解压总大小上限 `32 MiB`。
- 禁止 `..` 路径穿越（ZipSlip）、绝对路径、盘符前缀、符号链接及非常规文件。
- 卸载插件仅删除插件目录及其私有 `plugin_kv` / `plugin_settings`，并将 `tracks.available` 置为 `0`，**不会**删除用户的 `track_user_meta`、标签、歌单或 `play_events`。

## 5. MyGo Music 有限兼容适配器

为便于已有 MyGo Music 音源插件迁移，导入器识别 `schemaVersion` 缺失且 `playback: "stream"` 的上游清单，将其归一化为 MusicForEV v1 清单并在 `plugin.json` 写入 `"runtime": "mygo-music"`；原始 ESM 入口文件原样保留，加载时在内存中转换为 CommonJS。该适配器**不是**通用 ESM/Node.js 运行时，仅覆盖单文件、同步可完成的常用音源插件。

支持范围：

- 命名导出 `home` / `browse` / `search` / `stream` / `lyrics`，以及用于补充集合能力的 `album` / `artist` / `playlist`；对应映射为 `browse`、`search`、`stream`、`lyrics` 能力。
- 支持 `export function` / `export async function` / `export const` / `export { a as b }`，以及单文件 `export default { ... }` 与 `const plugin = { ... }; export default plugin;` 默认对象导出形式。
- 异步钩子可返回 Promise，但 Promise 必须在钩子返回时已同步落定：兼容层在同步工作线程内检查 `PromiseState`，不运行事件循环。`fetch` 由宿主同步 `host.http.fetch` 实现并包装为已落定 Promise。
- 运行时额外注入 `host.setting(key)`（secret 字段自动转读系统密钥环）与全局 `fetch`，供上游单文件插件按原有写法读取设置与请求 API。
- 上游 `settings[].type: "password"` 自动映射为 v1 `secret`，强制经系统密钥环保存；含 secret 设置的插件必须声明 `permissions.secrets: true`。
- 上游 `permissions.network: ["*"]` 不会放行全网：归一化为空白名单并开启 `localNetwork`，导入预览会明确提示缺失的主机授权，安装后可根据配置中的服务器 URL 一键授权对应主机；也支持直接拖拽 `.zip` 或插件文件夹到主窗口触发权限预览。

明确不支持（导入或调用时直接报错）：

- `import` / 动态导入 / re-export / 顶层 `await` / CommonJS 与 ESM 混用；Node.js 内置模块、`require`、定时器、事件循环与任意子进程 API。
- `permissions.process` 与 `permissions.requestHeaders`（导入时直接拒绝）；自定义 `navigation` 页面仅告警跳过、不会导入。
- 动态表达式形式的 `default export`（例如导出函数调用返回值或非对象字面量）、多文件依赖及非 `playback: "stream"` 的上游插件。
- `host.crypto.md5` 等未提供的宿主密码学 API 会明确失败；需要协议级 MD5 的插件应在自身 JS 中实现，并使用 `host.random.hex` 生成 salt。
- 上游 `minAppVersion` 仅作提示，不与 MusicForEV 版本混比；未映射的账号、评论、电台、播客等导出不会注册。

## 6. 内置 Subsonic / Navidrome 插件

[plugins-example/subsonic/](../plugins-example/subsonic/) 通过 Subsonic 官方 API 连接自建服务器（Navidrome、Airsonic、Gonic 等兼容实现），不内置任何商业平台抓取逻辑。

- 设置项：服务器地址（`https://music.example.com` 或含端口的 `http://127.0.0.1:4533`）、用户名、密码（`secret`，仅存系统密钥环）、最大码率与音质偏好。
- 认证：按 Subsonic API 规范使用 `t = MD5(password + salt)`、随机 `s`（`host.random.hex(8)`）、`u`、`v=1.16.1`、`c=MusicForEV`、`f=json`；密码不会出现在 URL，token 仅存在于请求 query 中，日志与错误输出会自动脱敏。
- 安装后必须在插件设置页的「自定义主机授权」中显式添加服务器的 `host` 或 `host:port`，否则回环、局域网及未列入公网白名单的自建域名均会被 `NetGuard` 拦截。
- 能力：`browse`（最新/最近/常听/随机/收藏）、`search`（歌曲/专辑/艺术家/歌单）、`getCollection`（专辑/艺术家热门歌曲/歌单）、`resolveStream`、`resolveLyrics`（优先 `getLyricsBySongId` 同步歌词，回退 `getLyrics`）。
- 为降低 token 泄漏面，示例插件不返回封面 URL；服务器端需启用 Subsonic API 并允许所选用户访问。
