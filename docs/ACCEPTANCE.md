# MusicForEV 桌面版验收记录

## 内存回归基准 · 2026-12-15

以下为 Windows x64、Go 1.27.4、MyGo v0.11.1 开发版在相同合成输入下的测量。每次分配量是累计分配，不是常驻内存；不含 UI 渲染、GPU 纹理和系统媒体会话。不能直接据此推算任务管理器中的进程占用。

| 场景 | 优化前 | 优化后 |
| --- | ---: | ---: |
| 160 张列表封面缓存的 Go 堆保留量（独立测试） | 90.08 MiB | 22.58 MiB |
| 预取单张 1024 × 1024 JPEG，每次分配 | 约 7.97 MB | 约 1.73 MB |
| 万首队列生成一次引擎进度快照，每次分配 | 约 2.16 MB | 448 B |

独立测试以 160 个不同键分别解码同一张合成 JPEG，不设置播放项，保持缓存存活，比较填充前后 GC 后的 `HeapAlloc`。下列常规基准只报告每次分配及按缩略图尺寸折算的满缓存像素量 `MiB/full-cache`；当前播放项另保留最长边 384 像素的图片和系统媒体会话所需的原始文件内容。

```powershell
$env:CGO_ENABLED = '0'
go test . ./internal/player -run '^$' -bench 'Benchmark(ListCover1024|PlaybackTick10K)$' -benchmem -count=2
```

实机复核：固定窗口、壁纸、曲库与队列，分别记录启动稳定后、滚动浏览封面后、连续切歌并暂停后的私有工作集。确认小窗、播放页和系统媒体面板不会显示上一首的封面，暂停后仍能更新封面和背景色。

## 0.3.4 · 2026-12-13

**自动化检查通过，签名包已构建并通过 Ed25519 校验；实机安装验收未完成。** Windows x64，AMD Ryzen 9 7845HX，Go 1.27.4，MyGo v0.11.1。发布产物位于 `build/windows-amd64/`，安装目录需保留同目录 `Sqlitecore.dll` 及资源。未启动用户的正式曲库。

- **构建**：`CGO_ENABLED=0` 下 MyGo vet、Go vet、全库 18 包测试和 Windows x64 发布构建通过。Windows x64 `noaac`、Windows ARM64、Linux x64、macOS ARM64 的根包编译通过；不等同于这些目标上的打包或实机验证。本轮未重跑全套 `noaac` 测试。
- **测试环境记录**：一次全库测试中 `TestLocalCoverFromCompletedDownloadOffline` 报找不到 `Sqlitecore.dll`。本次全库测试同样仅该用例受 DLL 查找影响；设置 `MYGO_NATIVE_SQLITECORE` 指向 `build/windows-amd64/Sqlitecore.dll` 后根包 30 个测试全部通过，未定位首次失败原因。
- **竞态**：Go 在本机关闭 CGO 时拒绝 `-race`；仅在竞态测试时打开 CGO，根包、store、app、player、source 和下列 UI 子集通过，未覆盖整个 UI 包。
- **曲库和封面**：[增量扫描](../internal/source/incremental_test.go)覆盖文件及图片变化、缓存丢失、目录离线；[目录监视和缓存](../library_watch_test.go)覆盖临时目录新增音频、缓存预算。[列表测试](../internal/ui/library_window_test.go)使用 `ui.NewTester` 在万行列表跳转、切页、恢复位置并检查右键动作与列宽；[封面像素回归](../internal/ui/shell_test.go)覆盖悬停、鼠标与键盘选择及切页重现。
- **数据和恢复**：SQLite 迁移到 v6，应用配置 v2、曲库 JSON v1。[存储回归](../internal/store/snapshots_test.go)覆盖锁图重扫、换源、恢复、备份轮换、选中最早备份、保护失败不导入、损坏检查点回退、清空队列后不恢复旧歌单。[更新测试](../update_host_test.go)检查备份失败后仍可重试；未运行真实更新安装器。

### 万首曲库基准

以下为单次测量，不是均值或性能承诺。扫描样本为临时目录 10,000 个 8 kHz、80 帧、无封面的短 WAV；扫描耗时不含建样本、数据库同步和界面渲染。SQLite 另用临时数据库及合成曲目测量。

| 操作 | 时间 | 范围 |
| --- | ---: | --- |
| 首次扫描 | 3.841 s | 全量解析 10,000 个文件 |
| 无变化复扫 | 59.59 ms | 复用 10,000 首，约为首次扫描的 1/64 |
| SQLite 列表读取 | 42.58 ms | 10,000 行 |
| SQLite 增量同步 | 10.52 ms | 10,000 首中改动 1 首 |

```powershell
$env:CGO_ENABLED = '0'
go tool mygo vet .
go vet ./...
go test ./...
go test . ./internal/store -run '^Test(LocalCoverFromCompletedDownloadOffline|CheckpointRecoveryFallbackAndCleanExit)$' -count=10
go test ./internal/source ./internal/store ./internal/app -run '^$' -bench '10K' -benchtime=1x -benchmem -timeout 6m
try {
  $env:CGO_ENABLED = '1'
  go test -race . ./internal/store ./internal/app ./internal/player ./internal/source
  go test -race ./internal/ui -run '^TestLibrary(Viewport|Artwork|Cover)'
} finally { $env:CGO_ENABLED = '0' }
```

## 0.3.3 历史基线（非本轮测试结果）

**日期：2026-12-13** · 范围：基于 `mygo.json` 0.3.3 的未发布工作树。**结论：自动化验收通过，实机发布验收待完成。** 本次未修改产品版本，没有签名、上传、安装或发布更新。

### 环境和兼容性

测试机为 Windows x64，AMD Ryzen 9 7845HX，Go 1.27.4，MyGo v0.11.1。除竞态检测外均关闭 CGO。没有修改 Go 模块依赖、SQLite 表结构、插件契约或曲库备份版本。

| 目标 | 本次执行 | 结论及边界 |
| --- | --- | --- |
| Windows x64 默认构建 | `go build`、MyGo vet、Go vet、全库测试（18 个包）、下列基准和压力测试 | 通过。UI 用 `ui.NewTester`，音频控制用模拟后端，不代表实体声卡听测。 |
| Windows x64 `noaac` | 去除可选 AAC 模块后构建、18 个包测试 | 通过。不宣称能在此构建中解码 AAC。 |
| Windows ARM64、Linux x64、macOS ARM64 | `CGO_ENABLED=0` 交叉构建根包 | 三个目标均能编译链接；未在目标设备启动、安装或检验系统集成。 |
| 设置与存储 | 旧 schema 2、异常范围、保存重读、标准与便携路径、备份边界与合并 | 通过。应用设置仍为 v2，曲库 JSON 为 v1；不包含音效和首页偏好。未拿用户的真实数据库做迁移。 |
| 竞态检测 | 根包和 app、player、store、cache、download、plugin、stats、source；UI 的 Personal、DailyMix、Listening、Responsive 系列 | 通过。Windows Go 在 `CGO_ENABLED=0` 下拒绝执行 `-race`，仅竞态测试临时设为 `1`；未跑整个 UI 包的竞态测试。 |

### 功能与稳定性证据

| 场景 | 检查内容 | 复查入口 |
| --- | --- | --- |
| 实时音效 | 60/250/1000/4000/12000 Hz × 8/22.05/44.1/48/96 kHz。可用频段设 +6 dB 后稳态误差不超过 0.02 dB；超出带宽则跳过。另测声道串扰、增益限幅、旁路、单声道、定位清历史与并发调节。 | [音效测试](../internal/player/sound_test.go) |
| 过渡及恢复 | 每轮启动双路交叉淡化，核对两路音效参数，执行跳转、静音/解除、暂停、停止。单测内 100 轮，重复运行 100 次，共 **10,000 轮**。加载期间连续定位、会话映射、临时错误重试、定时和队列用例同时重复 100 次。 | [压力测试](../internal/player/sound_test.go)、[播放回归](../internal/player/playback_regression_test.go) |
| 整理与持久化 | 2 秒边界、组合筛选、排序回退、跨来源候选、缺源、旧设置与越界值。筛选开始时清旧批量操作目标；结果混有缺源时只保存可用曲目。 | [数据库测试](../internal/store/organizer_test.go)、[控制器测试](../internal/app/catalog_test.go) |
| 首页与界面 | 同日稳定、跨日刷新、两类曲目配额、跳过缺源、修订号失效。验证切页重现、键盘焦点、回车提交、隐藏与恢复、860×560 下滚动可达左右平衡；另检查 1120×820 渲染样图。 | [新增 UI 测试](../internal/ui/personal_test.go)、[响应式测试](../internal/ui/responsive_test.go) |
| 库与下载 | 检查备份序列化容量等于上限及超 1 字节、短写、脱敏和重复导入；下载中断、重新启动和主动取消。 | [备份边界](../internal/store/backup_size_test.go)、[曲库合并](../internal/store/collection_test.go)、[下载测试](../internal/download/manager_test.go) |

压力测试采用 Go `testing/synctest`、模拟时钟和音频后端。10,000 轮是控制流程次数，不是播放 10,000 首歌曲，也不能替代连续多小时的内存、功耗和声音质量测试。

### 性能基准

同一机器和工作树，`-benchmem -count=3`，表中为三次测量中位数。`B/op` 是每次操作分配的堆内存，不是常驻内存。

| 基准 | 时间/次 | B/op | 分配次数/次 |
| --- | ---: | ---: | ---: |
| 10,000 首完整独立快照 `Detached` | 2.545 ms | 7,378,322 | 10,043 |
| 同一数据的界面只读快照 `ReadOnly` | 0.637 µs | 464 | 6 |
| 10 ms 立体声块，音效旁路 | 39.08 ns | 0 | 0 |
| 10 ms 立体声块，五段全部开启 | 7.275 µs | 0 | 0 |

- [快照基准](../internal/app/catalog_test.go)含一万首可用曲目、每首两项标签、曲库和标签列表、个人元数据。对照的是同一版本的两条路径，不是旧版整机对比。只读快照复用不可变数据；更新时仍可能复制。不能据此推算整帧耗时、实际帧率或所有列表的加载时间。
- [音效基准](../internal/player/sound_test.go)每次复制并处理 48 kHz 双声道 480 帧，五段为 +4/+1/−3/+2/+3 dB，前级 −5 dB。测量稳态音效处理，不包含解码、设备、网络、换参或两路混音。零堆分配仅指该测试路径。

### 复跑方法（PowerShell，仓库根目录）

```powershell
$env:CGO_ENABLED = '0'
go version
go list -m github.com/egoist/mygo
go tool mygo vet .
go vet ./...
go test ./...
go test -tags noaac ./...
go test ./internal/player -run '^Test(SoundCrossfadeStress|CrossfadeControls|LoadingSeekUsesLastPosition|RestoreSessionMapsPlayheadToOriginalTrack|SleepAtBoundary|SleepAndQueueEditing|StreamRetryAndCancel)$' -count=100
go test ./internal/app ./internal/player -run '^$' -bench 'Benchmark(CatalogSnapshot10K|Sound)$' -benchmem -count=3
```

请逐条确认退出码。Windows 上曾在 MyGo vet 后紧接着运行根包构建时遇到临时资源 `mygo_windows_amd64.syso` 消失。独立重跑 vet 和测试通过；不要并发运行 MyGo 资源生成与 Go 构建，不要把该临时文件加入版本库。

竞态检测需要可用的本机 C 编译器。以下命令不改变 `go env -w` 持久配置：

```powershell
$env:CGO_ENABLED = '1'
try {
  go test -race . ./internal/app ./internal/player ./internal/store ./internal/cache ./internal/download ./internal/plugin ./internal/stats ./internal/source
  go test -race ./internal/ui -run '^Test(Personal|DailyMix|Listening|Responsive)'
} finally { $env:CGO_ENABLED = '0' }
```

交叉编译检查建议在新的 PowerShell 会话执行，仅把结果写入临时目录：

```powershell
$env:CGO_ENABLED = '0'
$out = New-Item -ItemType Directory -Path (Join-Path $env:TEMP ('MusicForEV-' + [guid]::NewGuid()))
try {
  go build -tags noaac -o (Join-Path $out.FullName 'noaac.exe') .
  if ($LASTEXITCODE) { throw 'noaac build failed' }
  foreach ($target in 'windows/amd64','windows/arm64','linux/amd64','darwin/arm64') {
    $env:GOOS,$env:GOARCH = $target.Split('/')
    go build -o (Join-Path $out.FullName ($target.Replace('/','-') + '.bin')) .
    if ($LASTEXITCODE) { throw "Build failed: $target" }
  }
} finally { $env:GOOS = $null; $env:GOARCH = $null }
```

## 发布前实机清单（尚未勾选）

- [ ] **封面与列表**：在含真实大图的混合曲库中快速滚动、选择、切页、重启，确认未闪回播放图标。锁图后替换同名侧图并重扫，检查列表、播放栏和系统媒体面板；解锁后检查自动图。批量补图中途停止，检查已有结果。
- [ ] **备份与故障恢复**：在独立测试库里试验外接盘掉线、重接、保护备份写入失败及恢复最早备份。播放超过一个检查点周期后异常退出，重启核对曲目、位置和暂停状态，再清空队列复测。

使用独立测试目录及自有音频，不要直接覆盖个人曲库。记录系统版本、设备、构建标识、开始/结束时间和异常复现步骤。任何数据损坏、崩溃、错误出声或签名校验失败都应阻止发布。

- [ ] **音频**：Windows WASAPI 用扬声器、有线和蓝牙设备分别播放 WAV/FLAC/MP3/Ogg/AAC-LC，低音量对比旁路与各预设，切歌和拖动时检查爆音、音量突变、声道方向。淡变中暂停、静音、停止应无残留声音。断开耳机检查自动暂停。
- [ ] **原生桌面**：在 100%、150%、200% 缩放下调整窗口和多显示器，检查文字、布局、流体效果、毛玻璃、桌面歌词穿透及快捷键/托盘解锁、SMTC 与媒体键。休眠恢复后核对进度和输出设备。
- [ ] **切歌小窗**：在其他应用中输入时连续切歌，确认小窗置顶且不抢焦点，最后一首播放 5 秒后收起；同曲暂停再播放不重弹。跨屏拖动并重启检查位置，验证托盘切换常驻、播放控件、关闭小窗及主窗选择「直接退出」后进程结束。
- [ ] **数据**：在旧库副本和新便携目录中分别启动。切换音效和首页后正常退出重启；用小样本核对歌单顺序、个人数据、同名曲目及缺源状态。导入备份两次，核对记录不重复。
- [ ] **长时稳定性**：建议连续播放至少 8 小时，穿插断网、重连、下载续传、切歌、换肤及最小化。每 30 分钟记录工作集、句柄和 CPU；确认无持续异常增长、卡死或后台意外出声。
- [ ] **安装更新**：用签名测试候选包在隔离环境中验证提醒、稍后再说、关闭自动检查、断网重试、校验和更新后重新启动，确认版本和数据保留。交叉编译通过的平台仍须各自进行安装、启动与播放验证。
