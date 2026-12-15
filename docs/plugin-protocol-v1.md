# MusicForEV Plugin Protocol v1

MusicForEV 提供精简、独立的纯 Go JavaScript 插件协议。原生 v1 插件基于 `github.com/dop251/goja` 的 ES2015+ 同步调用模型；`runtime: "mygo-music"` 兼容插件则基于上游 MyGo Music 同款的 `github.com/MoeForge/moejs v0.1.0-alpha.11`（原生 ESM、事件循环与 Web API）。两者均零 CGO、无 WebView、无 Node/Bun 运行时。每个插件位于 `<userDataDir>/plugins/<plugin-id>/` 目录（便携模式下位于 `./data/plugins/<plugin-id>/`），支持通过 **插件** 管理页导入本地文件夹或 `.zip` 压缩包（安装前校验 manifest 并展示权限预览）。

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
| `getCollection(kind, id, page)` | `browse` / `search` | 返回 `{ collection, tracks, hasMore }`，可附 `total`、`hotTracks`、`albums` |
| `resolveStream(itemId, quality)` | `stream` | 返回候选数组或 `{ streams: [{ url, headers, format, codec, quality, bitrate, ttlSec, replayGainDb, sizeBytes }] }`；命中 HE-AAC / Opus 等未内置编码时自动尝试下一候选并提示用户 |
| `resolveLyrics(track)` | `lyrics` | 返回 `{ title, artist, format, lrc, tlyric, lines }` 或 `null`；支持标准 LRC、增强逐字 LRC（`<mm:ss.xx>`）及结构化行/字数组 |
| `searchLyrics(query)` | `lyrics` | 可选，返回 `[{ id, title, artist, durationMs, format, lrc, tlyric, lines }]` |
| `authStart()` | `auth` | 返回 `{ sessionId, qrText, verificationUrl, userCode, message, intervalSec, expiresInSec }` |
| `authPoll(sessionId)` | `auth` | 返回 `{ status: "pending" \| "authorized" \| "expired" \| "denied" \| "error", message, accountLabel }` |
| `authLogout()` | `auth` | 清除插件自身登录态及密钥环 token |

### 曲目对象

`browse` / `search` / `getCollection` 返回的 `tracks[]` 使用以下字段：

| 字段 | 说明 |
| --- | --- |
| `itemId`（或 `id`） | 源内唯一曲目 ID；宿主据此生成 `track_key = "<plugin-id>:<itemId>"` |
| `title` | 曲名；为空时回退为 `itemId` |
| `artist` | 展示用艺人文本，可用 `、` 或 ` / ` 连接多位艺人 |
| `album` | 专辑名 |
| `albumArtist` | 专辑级艺人文本，用于专辑详情副标题 |
| `durationMs` | 时长（毫秒） |
| `coverUrl` | 封面 URL；需受插件网络白名单约束 |
| `replayGainDb` | 可选，ReplayGain 增益（dB） |
| `extra` | 可选对象，承载源内跳转所需的身份信息 |

`extra` 目前识别以下约定字段（缺失或无效时按普通文本降级，不影响播放）：

```json
{
  "albumId": "album-123",
  "albumArtist": "Aoi",
  "artists": [
    { "id": "artist-a", "name": "Aoi" },
    { "id": "artist-b", "name": "Sora" }
  ]
}
```

- 歌曲信息中的专辑/艺人可点击；宿主使用 `extra.albumId` 与 `extra.artists[].id` 调用 `getCollection(kind, id, page)` 打开专辑/艺人合集。
- 没有 ID 的在线曲目保持纯文本，不发起合集请求。
- `resolveStream` 的 `quality` 参数取用户在“设置 → 在线音质与下载”选择的值（`standard` / `high` / `lossless`）；插件不提供无损候选时，宿主会自动以 `high` 重试一次。

### 合集分页与艺人详情

- `getCollection(kind, id, page)` 的 `page` 从 1 开始。每次只返回当前页 `tracks`，顺序应稳定，建议每页 50–100 首。只有明确返回 `hasMore: true` 才会续页；单页旧插件无需修改。用 `total` 或 `collection.trackCount` 表示总曲数（不是本页条数），未知时省略。失败请抛出错误，宿主保留前面各页，用户可重试同一页。空页、整页重复或达到已知总数时停止续页。
- MyGo Music 兼容模式调用 `artist({id, page})`、`album({id, page})` 或 `playlist({id, page})`，兼容 `more`、`hasMore` 与顶层 `trackCount`。回退到 `browse` 时保留字符串 `page`，另传 `pageNumber`。仅返回总数不能代替实现分页。
- 艺人首页可附 `hotTracks`（同 `tracks`）和 `albums`（专辑卡片，须有 `id`），后续页可省略。无专辑列表时可从已加载歌曲的专辑 ID 和名称生成入口。宿主始终使用当前音源打开专辑。
- 歌曲可选 `popularity`（正数，越高越热门）和 `releaseDate`（`YYYY-MM-DD`）。两者只用于在线展示，不进入备份。未提供 `hotTracks` 时，宿主可按已加载歌曲的热度展示前 50 首；无热度信息不推断热门顺序。

## 3. 宿主注入对象（`host`）

外部子进程执行接口（`exec`/`spawn`）与宿主文件系统 API 对原生 v1 插件默认关闭；`runtime: "mygo-music"` 插件仅能通过受控子进程白名单与用户显式授权调用 `host.spawn`（见第 5 节）。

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

## 5. MyGo Music 兼容适配器

为便于已有 MyGo Music 音源插件迁移，导入器识别 `schemaVersion` 缺失、`playback` 为 `stream` 或 `remote` 的上游清单，将其归一化为 MusicForEV v1 清单并在 `plugin.json` 写入 `"runtime": "mygo-music"`；原始 ESM/TypeScript 入口文件原样保留。加载时使用与上游 MyGo Music v0.1.26 相同的 `github.com/MoeForge/moejs v0.1.0-alpha.11` 纯 Go 引擎，提供原生 ESM/TypeScript 编译、事件循环、Promise、Node 风格 timers、`fetch`/Streams/Headers/URL 等 Web API。该适配器**不是**完整 Node.js 运行时：不提供 Node 内置模块、外部 npm 包或 CommonJS 入口；所有代码仍受 256 MiB 内存上限、钩子超时与 `Interrupt` 终止保护。

支持范围：

- 命名导出 `home` / `browse` / `search` / `stream` / `remotePlay` / `lyrics` / `signIn` / `account`，以及用于补充集合能力的 `album` / `artist` / `playlist`；分别映射为 `browse`、`search`、`stream`、`lyrics`、`auth` 能力。也支持上游常见的 `export default { search, stream, ... }` 对象形式。
- 原生 ESM `import` / `export`（命名、`export { a as b }`、re-export、`export default`）；多文件插件可用相对路径加载插件目录内的 `.js` / `.mjs` / `.ts` / `.json` 辅助模块。JSON 模块按 `export default` 包装；为兼容旧插件，入口文件中的 `require("./x.json")` 仅支持读取 JSON。
- 异步钩子可返回 Promise；事件循环会等待 `setTimeout` / `setInterval` / `setImmediate`、`host.waitForRedirect`、`host.webSignIn`、`host.spawn` 等异步回调完成。`fetch` 由事件循环与 Web API 实现，所有请求受超时、响应体大小、网络白名单与逐跳重定向校验限制。
- 注入常用 Web 全局：`atob` / `btoa`、`TextEncoder` / `TextDecoder`、`URL` / `URLSearchParams`、`Headers`、`AbortController`，以及 `Buffer` 最小兼容层（UTF-8 / base64 / hex）；`crypto.subtle` 由 moejs 提供。
- 宿主能力：`host.setting`、`host.storage`（含 JSON 值与 remove/delete）、`host.http.fetch`、`host.crypto`（md5/sha1/sha256/sha512、HMAC、AES-ECB/CBC、RSA 加密）、`host.random.hex`、`host.readFile` / `host.writeFile`（限制在插件数据目录）、`host.waitForRedirect`、`host.webSignIn`、`host.signInPrompt`、`host.openURL` / `host.openExternal`、`host.removeDataDir`、`host.t` / `host.platform` / `host.arch` / `host.dir` / `host.dataDir` / `host.language`、`host.spawn` 与 `host.log`；`host.setting(key)` 对 secret 字段自动转读系统密钥环。
- `host.crypto.md5` / `sha1` 仅为上游协议兼容保留（部分服务端签名要求），复用宿主已批准的 v1 兼容实现，不用于密码存储或新的安全边界。
- 上游 `settings[].type: "password"` 自动映射为 v1 `secret`，强制经系统密钥环保存；含 secret 设置的插件必须声明 `permissions.secrets: true`。
- 上游 `permissions.network: ["*"]` 归一化为“允许任意公网主机”，但本机、局域网与链路本地地址仍需显式主机授权；具名网络白名单会归一化为精确主机条目。安装后可根据配置中的服务器 URL 一键授权主机，也支持直接拖拽 `.zip` 或插件文件夹到主窗口触发权限预览。
- 上游 `permissions.process` 作为受控子进程白名单导入，但安装后默认拒绝执行，需用户在预览或插件详情中逐项授权；系统 Shell/脚本宿主始终硬拒绝，调用只使用参数数组。
- 上游 `permissions.requestHeaders` 归一化为宿主请求头规则，仅在匹配的音频/封面请求上注入，受保护请求头一律拒绝；`navigation` 声明的页面映射为浏览分区。
- 上游封面 URL 中的 `{size}` / `%7Bsize%7D` 图片尺寸占位符由适配器统一替换为 `400` 后再交给封面缓存与网络校验，避免插件未展开模板时请求到 404 路径。
- `playback: "remote"` 可导入但会告警：发现、搜索、歌词与认证接入，远程播放需插件自身进程/外部端配合。

明确不支持或仅部分支持：

- CommonJS 入口（`main` 为 `.cjs` 或仅使用 `module.exports`）不受支持，导入时需为 ESM；请在插件入口改用 `import` / `export`。
- Node.js 内置模块（`fs`、`path`、`child_process`、`node:*` 等）与外部/npm 包不受支持；`require` 仅接受插件目录内相对 `.json` 路径，且解析后必须仍位于插件根目录内。
- `playback` 为 `stream` / `remote` 之外的上游插件在导入时报错；未映射的账号、评论、电台、播客等导出不会注册为能力。
- 上游 `minAppVersion` 仅作提示，不与 MusicForEV 版本混比。

## 6. 内置 Subsonic / Navidrome 插件

[plugins-example/subsonic/](../plugins-example/subsonic/) 通过 Subsonic 官方 API 连接自建服务器（Navidrome、Airsonic、Gonic 等兼容实现），不内置任何商业平台抓取逻辑。

- 设置项：服务器地址（`https://music.example.com` 或含端口的 `http://127.0.0.1:4533`）、用户名、密码（`secret`，仅存系统密钥环）、最大码率与音质偏好。
- 认证：按 Subsonic API 规范使用 `t = MD5(password + salt)`、随机 `s`（`host.random.hex(8)`）、`u`、`v=1.16.1`、`c=MusicForEV`、`f=json`；密码不会出现在 URL，token 仅存在于请求 query 中，日志与错误输出会自动脱敏。
- 安装后必须在插件设置页的「自定义主机授权」中显式添加服务器的 `host` 或 `host:port`，否则回环、局域网及未列入公网白名单的自建域名均会被 `NetGuard` 拦截。
- 能力：`browse`（最新/最近/常听/随机/收藏）、`search`（歌曲/专辑/艺术家/歌单）、`getCollection`（专辑/艺术家热门歌曲/歌单）、`resolveStream`、`resolveLyrics`（优先 `getLyricsBySongId` 同步歌词，回退 `getLyrics`）。
- 为降低 token 泄漏面，示例插件不返回封面 URL；服务器端需启用 Subsonic API 并允许所选用户访问。
