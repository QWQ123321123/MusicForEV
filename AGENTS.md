# MusicForEV Agent & Engineering Guidelines

本文件约束所有对 **MusicForEV** 仓库进行修改的智能体与协作者。任何改动前请先阅读本规范，并同时遵守项目内 [.agents/skills/mygo-maintenance/SKILL.md](.agents/skills/mygo-maintenance/SKILL.md)。

## 1. 技术基线与硬性约束

- **应用名称**：`MusicForEV`
- **框架与版本锁定**：`github.com/egoist/mygo v1.0.0-beta.13`（纯 Go Native UI，响应式 `ui.View` 与 Signal，预发布版）。
  - **禁止**未经用户明确同意升级/切换 `mygo` 版本，不要混用 0.x 即时模式 API。
  - **禁止**引入 WebView 作为主界面渲染方案，或引入 Node/Bun 作为桌面运行时依赖。
- **Go 与构建模式**：Go `1.27.3+`，桌面端必须保持 `CGO_ENABLED=0` 可编译、可测试。
- **API 核验**：调用或修改任何 MyGo API 之前，必须先核对本地 pinned 源码（通过 `go list -m -f '{{.Dir}}' github.com/egoist/mygo` 定位），不得凭记忆猜测签名或行为。
- **优先复用框架能力**：音频播放与峰值（`mygo/audio`）、跨平台着色器（`mygo/ui/shader`）、媒体键/SMTC（`mygo.NowPlaying`）、托盘、全局快捷键、机密存储、文件监视、系统对话框、窗口状态存储（`WindowStateStore`）均优先复用 `mygo v1.0.0-beta.13` 内置 API，避免引入重复第三方库。
- **开源协议与许可红线**：主仓库源码采用 **MIT** 协议。已批准默认启用 `github.com/egoist/mygo/audio/aac`（底层 `go-aac` 为 LGPL 2.1+，且不支持 HE-AAC），但**必须**隔离在 `//go:build !noaac` 文件中，并在仓库维护 `THIRD_PARTY_NOTICES.md` 说明 LGPL 2.1+ 条款与 `-tags noaac` 重编译方式。除已批准的 `audio/aac` 外，不得擅自引入其他 GPL/LGPL/AGPL 依赖；新增第三方 Go 依赖必须保持最小化、无 CGO，并在说明中标注用途与协议。
- **数据路径与便携约定**：默认使用标准系统目录（配置/SQLite/插件/主题在 `AppData`，在线音频 LRU 缓存在 `LocalAppData` 且支持用户自定义路径）；检测到程序同级存在 `portable.flag` 时统一切换至 `./data`。禁止在业务代码中硬编码相对工作目录或 `%AppData%` 字符串，统一经路径解析模块获取。

## 2. 架构边界与依赖方向

遵循严格的单向依赖与职责隔离：

```text
main.go
  -> internal/app
  -> internal/ui (仅读不可变 Snapshot/ViewModel，派发用户动作)
  -> internal/{player,cache,library,smartplaylist,stats,lyrics,source,plugin,theme,store}
  -> internal/domain (零 UI、零 I/O、零第三方运行时依赖)
```

- `main.go`：只做启动配置、依赖装配、托盘/窗口创建与优雅退出，不堆积业务逻辑。
- `internal/domain`：只放领域实体、值对象、常量与错误定义，不得依赖 `mygo/ui`、`database/sql`、网络包或插件运行时。
- `internal/ui`：
  - 不得直接访问 SQLite、磁盘文件、HTTP 网络、`audio.Player` 或 JS 插件运行时。
  - 所有颜色、字体、间距、圆角、边框与透明/磨砂参数必须通过 `internal/theme` Tokens 读取，不得在业务组件中散落硬编码色值。
  - Now Playing 样式必须通过统一 `Renderer` 接口注册，禁止用不断膨胀的 `switch` 把各皮肤渲染细节耦合在主壳体中。
- `Controller.ViewSnapshot()` 供原生视图和只读宿主使用。曲库、元数据、标签、歌单、播放队列、歌词、主题与壁纸、搜索、统计、下载索引和插件目录等可共享底层数据，禁止原地修改或排序（含嵌套指针、切片和映射）；需要独立副本调用 `Snapshot()`，仅需独立设置时调用 `SettingsSnapshot()`。更新共享数据用写时复制或整体替换，曲库投影变化时推进 `CatalogRevision`，不得让筛选结果污染首页全库。
- `internal/player`：只消费 `domain.Track` 与统一 `audio.Decoder` / `io.ReadSeeker`，不感知具体音源是本地文件还是第三方插件；启动播放前配置 `audio.SetLatency(audio.LatencyPlayback)`。
- `internal/source` 与 `internal/plugin`：所有音源与在线歌词必须实现 `internal/source` 统一接口，插件运行时不得向上反向依赖 `internal/ui` 或 `internal/player`。

## 3. MyGo v1.0.0-beta.13 原生 UI 与并发铁律

- **视图与生命周期**：
  - `ui.View` 使用 `func()`，每次窗口挂载执行一次；结构变化使用 `ui.Show`、`ui.For` 或局部 `ui.DynamicOn`。事件处理器只更新状态，不在其中创建元素。
  - 元素引用或 `.Ref(&el)` 仅在挂载期有效，使用前按需检查 `Valid()`；用 `ui.OnCleanup` 清理组件资源。禁止在后台线程调用 `ui.Current()`、操作元素或读写 Signal。
- **信号、身份与输入**：
  - 属性绑定通过 `Get()` 订阅 Signal，单次读取用 `Peek()` 或 `ui.Untrack`；不得在绑定或 memo 中写信号。派生值优先使用 `ui.NewMemo`，集合更新须写时复制。
  - 动态节点使用稳定业务键，长列表使用虚拟化 `ui.List`。窗口快捷键通过 `ui.Shortcut` 注册，输入框和局部控件优先处理自身按键。拖动滑块时保留指针捕获，松开后再刷新快照。
  - 宿主发布新快照后在 UI 线程调用相应窗口的 `Refresh`。播放进度、缓冲和能量使用 `PlaybackChanged` 局部更新，不得按播放时钟重建整窗。
- **渲染纯净无副作用**：禁止在视图构建或绑定中无条件发起网络请求、扫库、解码图片/音频、写库或启动 goroutine；副作用由显式动作处理器或带防重和清理的后台 job 触发。
- **后台线程与过期结果丢弃**：
  - 扫库、标签解析、封面解码/缩放、主色提取、`audio.ReadPeaks`、SQLite 查询、Range 网络缓冲与插件 JS 执行必须全部放在 UI 主线程之外。
  - 后台结果通过 `Window.Update` 异步提交到主线程模型；`Invalidate` 仅用于请求重绘，不替代同步写入。
  - 切歌、切换搜索词、切换页面或关闭窗口时，必须取消对应 `context.Context` 并校验单调递增的 `generation`，立即丢弃过期结果并释放句柄/解码器。
- **绘制性能与低功耗**：
  - `Draw` 回调只负责绘制，不自动订阅信号，按需通过 `Effect` 或 `Watch` 调用元素的 `Repaint()`，不得在其中分配大缓冲区或执行 I/O。
  - 流体着色器、黑胶旋转、逐字歌词等动画仅在播放中、过渡中且窗口可见时使用 `ui.OnFrame` 或 `p.AnimationFrame()`；暂停或隐藏后必须停止高频重绘，并尊重“减弱动态效果”/低功耗设置。
  - 桌面悬浮歌词窗口采用独立无边框透明置顶窗口，锁定点击穿透（`IgnoreMouseEvents`）时必须始终保留全局快捷键与托盘解锁入口。
  - 切歌小窗使用配置 v2 可选字段 `mini_player_mode`（缺省或空串为关闭，`auto` 为切歌时显示，`pinned` 为常驻）。通过 `ShowInactive` 显示，自动模式按成功播放的新曲目计时 5 秒，超时回调通过 `Window.Update` 校验 `generation`。两个桌面浮窗共用 `Controller.OverlaySnapshot()`，其中当前曲目与歌词只读共享，禁止原地修改。

## 4. 第三方在线插件与安全红线

- **仓库内容边界**：主仓库仅实现通用插件协议、宿主运行时、本地兜底音源、无外部抓取的 Mock 示例插件、通用自建服务器（Subsonic/Navidrome 官方 API）示例及 MyGo Music 有限兼容适配器；严禁在仓库内硬编码或提交绕过 DRM、反爬校验或未授权抓取特定商业平台的代码、Cookie、Token 或密钥。
- **在线合集分页**：`getCollection(kind, id, page)` 及兼容详情钩子从第 1 页开始，按 `hasMore`（兼容模式也支持 `more`）续页，`total`、`hotTracks`、`albums`、曲目热度和发布日期均为可选。`ViewSnapshot().Discover` 只读共享，追加与排序不得原地修改已发布页面。详见 `docs/plugin-protocol-v1.md`。
- **合集导航**：逐级返回仅在内存中保留最近 8 层只读详情页和浏览位置，不恢复旧的请求或覆盖后台更新的发现页。`Ctrl+F` 在合集歌曲页聚焦并全选页内搜索；`Esc` 优先处理焦点控件和上层浮层，再逐级返回。切换主页面时清空历史并取消详情请求。
- **Manifest 校验**：所有插件加载前必须校验 `plugin.json` 的 `schemaVersion`、`id`（仅允许安全标识字符 `[a-z0-9][a-z0-9-_]*`）、`version`、`main` 与声明权限。
- **路径穿越与 ZIP 导入防护**：任何插件内资源与隔离目录访问都必须经过 `filepath.Clean`（及符号链接解析）并校验仍在对应插件根目录之内；导入本地 ZIP 插件时必须防范 ZipSlip 穿越，并限制解压总大小与文件数量，且安装前须向用户预览声明权限。
- **网络与资源限制**：
  - `host.http.fetch` 与音频流代理必须校验目标域名命中插件 `permissions.network` 白名单，且对 HTTP 重定向后的每一跳重复校验。
  - 默认禁止访问回环地址、链路本地地址与私有内网网段（防 SSRF）；仅当插件声明 `permissions.localNetwork: true` 且用户在 UI 显式授权目标本机/局域网/自建服务器地址时放行。
  - 所有网络请求、流缓冲与 JS 钩子执行（独立 `goja.Runtime`）必须强制设置超时（通过 `Interrupt` 终止死循环）与体量/内存上限，避免恶意或异常插件挂死主进程。
- **凭据与日志安全**：
  - 插件认证 Token、Cookie 等敏感信息必须通过 `mygo` 机密存储（系统密钥环）按 `plugin-id` 隔离保存，禁止明文写入普通 JSON、SQLite 或仓库文件。
  - 日志输出必须脱敏，禁止打印 `Authorization`、`Cookie`、令牌或完整签名播放链接中的敏感 query 参数。
- **受控子进程（默认关闭，需显式授权）**：插件子进程默认处于关闭状态；经用户批准后，仅允许调用同时命中插件 `permissions.process` 白名单与用户持久化授权列表的可执行程序，始终硬拒绝 `cmd`/`powershell`/`pwsh`/`sh`/`bash` 等系统 Shell 与脚本宿主，一律使用参数数组调用 `exec.CommandContext`（严禁拼接命令字符串），并强制受并发上限、环境白名单脱敏与卸载/停用自动回收约束。

## 5. 曲库数据完整性与配置规范

- **数据源与个人数据解耦**：所有曲目使用统一键 `track_key = "<source_id>:<item_id>"`，不做激进自动合并。在线曲目采用“试听不污染，操作即入库”（`in_library` 标记），未入库试听仍计入 `play_events`。个人元数据（多标签、评分、红心、备注、单曲增益、歌词偏移、A-B 书签、歌单引用与 `play_events` 听歌流水）与音源侧缓存元数据分表存储；刷新、禁用或卸载插件时，**不得**级联删除用户的个人数据。手动换源（`RelinkTrack`）必须在单事务内原子迁移上述关联数据。
- **应用偏好**：`schema_version: 2` 的 `sound`（五段 `bands_db`、`preamp_db` 各 ±12 dB、`balance` ±100、`mono`、`enabled`）和 `home`（六项 `hide_*`）为可选字段。旧设置缺失时音效旁路、首页板块默认可见；这些偏好不进入曲库 JSON 备份。音效参数只读发布，滤波历史由各解码器独占，跳转后重置。
- **曲库显示与增量扫描**：SQLite v6 在 `cover_overrides` 保存独立锁图引用，展示用 `display_tracks`，增量索引和自动封面更新仍读写 `tracks`。锁图原件存储在 `DataDir/artwork/`，不得作为可淘汰缓存处理。`scan_stamp` 只用于本机增量扫描，目录不可访问时不得据此批量标记缺源。配置 v2 增加可选 `library_title_percent`（40–80，默认 60）和 `library_anchor`（未筛选列表首行 TrackKey）。
- **恢复约定**：`kv_settings.playback_checkpoint` 保存变化的非空会话，正常退出及保存空队列时须在同一事务写 `playback_session` 并清检查点。`DataDir/backups/` 内仅轮换符合程序命名的每日、导入前、更新前备份，共保留 7 份。导入和安装更新前的保护备份失败须停止操作。JSON v1 双向上限 64 MiB，采用合并恢复；可选 `locked_cover` 只备份引用，本机存在对应原件才恢复。不得导出扫描指纹、应用偏好或封面二进制。
- **备份脱敏**：应用内 JSON 整库导出/导入必须带 `schema_version`，且严禁包含插件 Token、Cookie、密码等敏感凭据。
- **数据库迁移**：SQLite 表结构变更必须通过只增不改、幂等且带事务的版本迁移实现；禁止破坏性清空用户库。
- **智能歌单防注入**：智能歌单规则 AST 只允许白名单字段、白名单运算符与受控逻辑组合（`all`/`any`/`none`），编译 SQL 时所有值必须走参数化占位符，严禁将用户输入直接拼入 SQL 语句或 `ORDER BY` 裸片段。
- **应用更新偏好**：`disable_auto_update_checks` 为可选布尔字段，缺省为 `false`（正式版默认自动检查）。自动检查仅提醒，下载、安装与重启均须由用户主动触发。
- **配置文件兼容**：主题 JSON 与应用/布局配置必须包含 `schema_version`，读取时对缺失或非法字段回退到安全默认值并给出清晰非崩溃提示；文件监视热加载必须做防抖，写入配置采用“写临时文件再原子替换”。
- **资源生命周期**：所有 `audio.Player`（流式）、打开的文件、HTTP `Response.Body`、SQLite `Rows`/`Stmt` 与 `mygo.NowPlaying.Control` 返回的 release 函数必须有明确所有者并确保释放，防止句柄与 goroutine 泄漏。

## 6. 变更纪律与验证要求

- **最小精准改动**：每次变更聚焦当前阶段目标，不顺手大改无关模块，不在工作区遗留临时调试脚本或生成垃圾。
- **核心改动验证**：
  - 每次涉及 Go 代码改动后，运行：
    - `go tool mygo vet .`
    - `CGO_ENABLED=0 go test ./...`
  - 修改 `internal/player`、`internal/cache`、`internal/plugin`、`internal/stats` 或其他共享并发状态时，额外运行 `CGO_ENABLED=0 go test -race <packages>`。
  - UI 行为、布局逻辑或回归修复需配套 `ui.NewTester` 测试，覆盖元素消失/重现帧、焦点、输入与快捷键。
  - 如某项视觉/系统行为（着色器、毛玻璃、穿透悬浮窗、托盘、WASAPI 音频输出、媒体键）未在真实桌面窗口中人工确认，必须在最终汇报中如实说明验证边界。
- **验收边界**：Windows 上 `-race` 要求 CGO；记录纯 Go 竞态命令的限制后，可仅对竞态测试启用 CGO，不改变正式构建。基准、兼容矩阵与实机复核清单见 [docs/ACCEPTANCE.md](docs/ACCEPTANCE.md)。
- **文档同步**：修改目录边界、`plugin.json` 契约、SQLite schema 或快捷键/主题配置格式时，同步更新对应文档与本文件。
- **Git 提交约定**：使用 Conventional Commits 风格（如 `feat(player): ...`、`feat(plugin): ...`、`feat(ui): ...`、`fix(store): ...`、`docs: ...`、`chore: ...`）。严禁提交 `build/`、`.mygo/`、编译出的二进制、`*.db`/`*.sqlite*`、缓存目录或任何本地凭据。
