# MusicForEV 桌面版验收记录

## 0.3.5 预览版 · 2026-12-16

Windows x64，AMD Ryzen 9 7845HX，Go 1.27.4，MyGo v1.0.0-beta.13，`CGO_ENABLED=0`。对照为已经包含首页点击、进度条和在线 MP3 跳转修复的 0.3.4 本地构建（`build/seek-fix`），**不是**下方使用 MyGo v0.11.1 的 0.3.4 发布包。各轮均未访问个人曲库。前六轮未播放音频，前五轮进程测量未强制回收内存，第六轮包含应用自身的托盘空闲回收。第七轮单独测量播放。

### Windows 进程内存

**启动时主窗口隐藏**，不是前台渲染，也不是先显示再缩到托盘。按每个场景独立启动 3 次，每次从第 8 秒开始每秒取样，共 7 个样本；先取进程内中位数，再取 3 个进程的中位数。工作集包含共享驻留页，私有提交量取 `PrivateMemorySize64`，不是任务管理器的私有工作集。数值单位均为 MiB。

| 空库场景 | 工作集：对照 → 预览 | 私有提交量：对照 → 预览 |
| --- | ---: | ---: |
| 无壁纸 | 107.6 → 107.3 | 133.3 → 133.5 |
| 4K 静态壁纸及历史 | 170.2 → 131.0 | 197.1 → 156.5 |

表中为逐次校验窗口状态后的复测结果。4K 场景工作集减少 39.2 MiB（23.0%），私有提交量减少 40.6 MiB（20.6%）；无壁纸时差异不足 1 MiB。首轮预览构建的 4K 场景工作集为 169.6 → 130.6 MiB，与复测趋势一致。该对比不分拆缩图和延迟加载各自的贡献，不能外推到前台播放、GPU 显存或动图。

复测前退出其他 MusicForEV 实例，在仓库根目录运行。两个路径都应指向含 EXE、`Sqlitecore.dll` 和图标的构建目录；本地构建产物不入库。[脚本](Measure-Desktop.ps1)在系统临时目录为每个进程建立独立 `portable.flag`，使用[样本生成器](desktop_fixture.go)关闭更新、创建空库或导入 1 张 3840×2160 和 11 张 640×360 的合成 JPEG（质量 90，浅色、深色均绑定 4K 图）。采样时校验窗口所属进程及隐藏状态，结束后关闭测试进程并清理临时目录。

```powershell
$env:CGO_ENABLED = '0'
./docs/Measure-Desktop.ps1 build/seek-fix/windows-amd64 -Runs 3 | Format-Table -AutoSize
./docs/Measure-Desktop.ps1 build/v0.3.5-preview/windows-amd64 -Runs 3 | Format-Table -AutoSize
```

### 第二轮：无壁纸空闲占用

本轮对照是上一轮的 **0.3.5 预览版**，不是 0.3.4。沿用上述空库、隐藏窗口、无播放的采样方法，在本轮重新测量对照组。两版均启用音频设备监听，不强制 GC，也不清理工作集。

| 指标 | 上一版 3 次读数 | 本版 3 次读数 | 中位数变化 |
| --- | --- | --- | --- |
| 工作集（MiB） | 104.8 / 104.7 / 104.0 | 98.4 / 97.6 / 98.0 | 104.7 → 98.0（−6.4%） |
| 私有提交量（MiB） | 131.8 / 132.0 / 132.0 | 125.1 / 126.4 / 126.2 | 132.0 → 126.2（−4.4%） |

按钮与列表复用不变的动效和状态样式，主题变化时重新生成对应颜色。托盘单独使用 64×64 PNG，应用图标仍使用原图。更换原图后运行 `go generate main.go` 更新托盘资源。上表为合并改动的测量，不能推断单个改动的收益或前台播放时的占用。

[首页刷新基准](../internal/ui/reactive_test.go)使用 `ui.NewTester`、1160×760、默认设置和无壁纸空库，预热 1 秒，每轮执行 100 次 `Refresh()` 和 `Frame()`。3 轮中位数：单次分配 **447,302 → 198,109 B（−55.7%）**，分配次数 **1,139 → 803（−29.5%）**。这是完整刷新，不是播放进度更新；累计分配量不等于常驻内存。另用两个按钮检查浅色常规动效和深色减弱动效下的悬停、按压及移出恢复。

```powershell
$env:CGO_ENABLED = '0'
./docs/Measure-Desktop.ps1 build/v0.3.5-preview/windows-amd64 -Scenes empty -Runs 3 | Format-Table -AutoSize
./docs/Measure-Desktop.ps1 build/v0.3.5-idle/windows-amd64 -Scenes empty -Runs 3 | Format-Table -AutoSize
go test ./internal/ui -run '^$' -bench '^BenchmarkHomeRefresh$' -benchmem -benchtime=100x -count=3
```

### 第三轮：无壁纸后台刷新与封面缓存

**进程对照。** 按前述方法，在本轮重新测量无壁纸空库和[空白原生窗口](native_baseline.go)。空白窗口使用相同尺寸、隐藏标题栏、Mica 和 MyGo 构建标签，只有空的 `ui.View`，不启动播放器服务。以下均为启动时即隐藏，并非前台使用后最小化。

| Windows x64 进程 | 工作集 3 次读数（中位数），MiB | 私有提交量 3 次读数（中位数），MiB |
| --- | --- | --- |
| MyGo 空白窗口 | 77.3 / 77.7 / 77.6（77.6） | 110.8 / 111.0 / 111.5（111.0） |
| 第二轮 `v0.3.5-idle` 复测 | 100.0 / 100.2 / 99.5（100.0） | 125.3 / 125.0 / 124.1（125.0） |
| 第三轮 `v0.3.5-background` | 101.1 / 99.9 / 100.6（100.6） | 127.4 / 126.5 / 125.8（126.5） |

空库启动时未观察到内存下降。空白进程还包含 Go 运行时、系统库和渲染环境，不能当作纯框架开销或 GPU 显存。两版空库都没有填满封面缓存，不能用它们的差值评估浏览后的缓存收缩。

**隐藏后的刷新。** 沿用第二轮的首页基准，另在 `SetWindowHidden(true)` 后预热 1 秒，统计隐藏期间每次 `Refresh()` + `Frame()`，不计隐藏和恢复的单次开销。3 轮中位数如下。隐藏时仍保留控件以维持编辑焦点，恢复时读取最新快照，不回放积压通知。

| UI 测试场景 | 分配字节/次：改动前 → 后 | 分配次数/次：改动前 → 后 |
| --- | ---: | ---: |
| 可见首页 | 198,060 → 198,099 | 803 → 803 |
| 隐藏后的首页 | 196,460 → 0 | 801 → 0 |

隐藏后的每次通知读取主窗口快照 **1 → 0 次**。该数据只覆盖 UI 测试器中的刷新路径，不表示播放器后台零分配。[恢复测试](../internal/ui/reactive_test.go)覆盖两次隐藏和恢复、切歌、仅进度变化、独立小窗、搜索草稿、焦点与 F11；[万首曲库测试](../internal/ui/library_window_test.go)检查滚动位置和封面请求是否重复。

**缩略图保留量。** [独立基准](../cover_memory_test.go)用 160 份独立 192×192 RGBA 缩略图填满缓存，模拟保留 16 张页面封面和 1 张当前播放封面。隐藏前后缓存占用的 Go 活跃堆中位数为 **22.58 → 2.41 MiB**。仅此测试对空缓存、满缓存和收缩后分别执行 GC，以 `HeapAlloc` 相对空缓存的差值计量。结果不含播放大图、原始文件、原生纹理或仍被页面引用的资源，不等于进程工作集降幅。实际保留数量取决于页面；该轮构建不强制回收。[缓存回归](../cover_cache_test.go)覆盖延迟返回的旧封面、后台切歌及还原后重新缓存。

```powershell
$env:CGO_ENABLED = '0'
go test ./internal/ui -run '^$' -bench '^Benchmark(Hidden)?HomeRefresh$' -benchmem -benchtime=100x -count=3
go test . -run '^$' -bench '^BenchmarkBackgroundCoverRetention$' -benchtime=1x -count=3
./docs/Measure-Desktop.ps1 build/v0.3.5-idle/windows-amd64 -Scenes empty -Runs 3 | Format-Table -AutoSize
./docs/Measure-Desktop.ps1 build/v0.3.5-background/windows-amd64 -Scenes native,empty -Runs 3 | Format-Table -AutoSize
```

### 第四轮：无壁纸渲染与万首曲库

**原生窗口对照。** 在本轮修改前按上述隐藏启动方法复测，每个场景 3 个进程取中位数。`native` 与 `native-opaque` 用[相同的空白窗口](native_baseline.go)，仅改变 Mica 选项；`shell` [挂载真实首页](shell_baseline.go)，但不启动 SQLite、音频、托盘等服务。

| 场景 | 工作集（MiB） | 私有提交量（MiB） |
| --- | ---: | ---: |
| `native` 空白窗口，Mica | 75.3 | 109.9 |
| `native-opaque` 空白窗口，关闭 Mica | 78.2 | 115.2 |
| `shell` 空库首页，Mica | 86.4 | 119.5 |
| `empty` 上一版完整空库，Mica | 98.6 | 126.1 |

本机关闭 Mica 没有降低工作集，保留原有外观。各进程均包含系统共享页、Go 运行时和原生渲染资源，差值不能直接归为 D3D11、字体或某项服务的独立占用。`shell` 从执行脚本时的源码构建，不随传入的 EXE 目录切换版本。

**完整进程复测。** `empty` 和 `library10k` 都使用全新的便携目录，不复制随包插件、不设壁纸、不播放，保留每日备份。`library10k` 写入 10,000 条合成本地曲目（1,000 张专辑、100 位歌手），没有音频文件、扫描目录或封面。表内为 3 次独立启动的中位数，峰值取每个进程采样结束时的 `PeakWorkingSet64`，单位 MiB。

| 场景 | 版本 | 工作集 | 私有提交量 | 峰值工作集 |
| --- | --- | ---: | ---: | ---: |
| 空库 | `v0.3.5-background` | 98.6 | 126.1 | — |
| 空库 | `v0.3.5-render` | 100.0 | 126.0 | 100.0 |
| 万首库 | `v0.3.5-background` | 159.9 | 186.5 | 191.9 |
| 万首库 | `v0.3.5-render` | 152.2 | 177.2 | 179.7 |

万首库工作集减少 7.7 MiB（4.8%），峰值减少 12.2 MiB（6.4%）。空库工作集反而多 1.4 MiB，私有提交量几乎不变，未达到低于 90 MiB 的目标。单独加入备份预分配前，万首库工作集和峰值分别为 152.4 和 179.6 MiB，不能将进程降幅归功于备份调整。这些结果不代表加载插件、前台使用后最小化或长时间播放的内存。

**分配基准。** 下表是单次操作的累计分配量，取 3 轮中位数，不是工作集。[动效样式](../internal/ui/motion.go)按普通和减弱动态效果、前进和后退方向复用，保留动态控件标识。[控制器](../internal/app/catalog_test.go)只在未筛选列表来自同一切片且长度相同时共享，补图使用写时复制。[专辑和歌手分组](../internal/ui/personal_test.go)只保存行号和封面来源，详情连续时借用只读子切片，否则只为当前打开的分组收集歌曲。测试覆盖散行顺序、返回列表、排序变化后播放及清空曲库。

| 场景 | 分配字节/次：改动前 → 后 | 分配次数/次：改动前 → 后 |
| --- | ---: | ---: |
| 可见空库首页完整刷新 | 200,326 → 118,827（−40.7%） | 801 → 705 |
| 隐藏后首页刷新通知 | 0 → 0 | 0 → 0 |
| 万首库发布全库、未筛选曲库和标签列表 | 6,488,093 → 2,162,701（−66.7%） | 3 → 1 |
| 万首库补一首歌的封面 | 6,488,088 → 2,162,690（−66.7%） | 3 → 1 |
| 万首库创建专辑和歌手两组索引 | 15,564,615 → 1,728,083（−88.9%） | 79,480 → 57,446 |
| 万首库导出 JSON 备份 | 68,601,736 → 58,452,513（−14.8%） | 220,385 → 220,345 |

[备份基准](../internal/store/snapshots_test.go)使用临时 SQLite 库，包含查询、转换和缩进编码，以 `io.Discard` 排除写盘；按已查到的各表行数分配切片，避免在生成每日备份时反复扩容。JSON v1、空数组、64 MiB 上限与轮换规则不变。

```powershell
$env:CGO_ENABLED = '0'
go test ./internal/ui -run '^$' -bench '^Benchmark(Hidden)?HomeRefresh$' -benchmem -benchtime=300x -count=3
go test ./internal/ui -run '^$' -bench '^BenchmarkCatalogGroups10K$' -benchmem -benchtime=50x -count=3
go test ./internal/app -run '^$' -bench '^BenchmarkCatalogPublish10K$' -benchmem -benchtime=50x -count=3
$env:MYGO_NATIVE_SQLITECORE = (Resolve-Path build/v0.3.5-render/windows-amd64/Sqlitecore.dll).Path
go test ./internal/store -run '^$' -bench '^BenchmarkSQLite10K$/^ExportBackup$' -benchmem -benchtime=5x -count=3
./docs/Measure-Desktop.ps1 build/v0.3.5-render/windows-amd64 -Scenes native,native-opaque,shell -Runs 3 | Format-Table -AutoSize
./docs/Measure-Desktop.ps1 build/v0.3.5-background/windows-amd64 -Scenes empty,library10k -Runs 3 | Format-Table -AutoSize
./docs/Measure-Desktop.ps1 build/v0.3.5-render/windows-amd64 -Scenes empty,library10k -Runs 3 | Format-Table -AutoSize
```

### 第五轮：无壁纸启动、离线插件与自动备份

重新测量第四轮 `v0.3.5-render` 和本轮 `v0.3.5-startup`。每个进程使用新的便携目录，保留首次每日备份，不复制预装插件。`mock` 场景仅启用一个离线插件：使用仓库的 [mock-catalog 脚本](../plugins-example/mock-catalog/index.js)，独立清单仅声明浏览和搜索，不授予网络、本机、凭据或进程权限。万首库含 100 位歌手、1,000 张专辑，未提供音频和封面文件。两版均无壁纸、隐藏启动、不播放，按上述第 8–14 秒采样法各测 3 次。峰值为最后一次采样时进程的 `PeakWorkingSet64`，包括启动阶段。

| 场景（MiB） | 第四轮工作集 3 次读数 | 本轮工作集 3 次读数 | 工作集中位数 | 私有提交量中位数 | 峰值工作集中位数 |
| --- | --- | --- | ---: | ---: | ---: |
| 空库 | 96.9 / 98.1 / 97.5 | 95.7 / 95.5 / 95.8 | 97.5 → 95.7 | 125.1 → 123.7 | 97.5 → 95.7 |
| 空库 + mock | 98.3 / 99.8 / 99.1 | 97.4 / 97.0 / 97.2 | 99.1 → 97.2 | 125.4 → 123.8 | 99.1 → 97.2 |
| 万首库 | 143.7 / 139.4 / 147.6 | 128.3 / 128.5 / 136.8 | 143.7 → 128.5 | 172.5 → 157.8 | 167.2 → 161.6 |
| 万首库 + mock | 149.7 / 147.5 / 149.8 | 132.9 / 142.6 / 143.0 | 149.7 → 142.6 | 175.7 → 170.0 | 169.2 → 162.8 |

万首库无插件时工作集中位数下降 15.2 MiB（10.6%），加离线插件时下降 7.1 MiB（4.7%）。本轮万首库各次读数相差 8.5–10.1 MiB，不能把中位数差当成每次启动的固定节省量。空库下降 1.8 MiB，仍未低于 90 MiB。这些结果不代表真实在线插件、前台交互、托盘恢复或播放中的占用。

本轮取消建窗前和插件首次就绪后的重复全库读取，后台一次发布曲库；初次安装不再重复执行插件初始化，空库或隐藏推荐时推迟推荐请求。每日、导入前和更新前备份改用紧凑 JSON，手动导出仍带缩进。对同一万首 SQLite 样本，原缩进路径和紧凑路径每次累计分配量中位数分别为 **58,451,658 和 44,064,874 B（−24.6%）**，分配次数为 220,347 和 220,342。基准包含查询和编码，不含写盘；不是进程工作集。两种格式均验证了 v1 恢复、大小边界和短写错误。

```powershell
$env:CGO_ENABLED = '0'
./docs/Measure-Desktop.ps1 build/v0.3.5-render/windows-amd64 -Scenes empty,mock,library10k,library10k-mock -Runs 3 | Format-Table -AutoSize
./docs/Measure-Desktop.ps1 build/v0.3.5-startup/windows-amd64 -Scenes empty,mock,library10k,library10k-mock -Runs 3 | Format-Table -AutoSize
$env:MYGO_NATIVE_SQLITECORE = (Resolve-Path build/v0.3.5-startup/windows-amd64/Sqlitecore.dll).Path
go test ./internal/store -run 'Backup|Snapshot' -bench '^BenchmarkSQLite10K/(ExportBackup|AutomaticBackup)$' -benchmem -benchtime=3x -count=3
```

### 第六轮：从前台隐藏到托盘，再恢复

本轮比较第五轮 `startup` 和本轮 `tray` 构建。**不是隐藏启动、最小化或播放中测量。** 两版均使用临时便携目录，不复制插件、无壁纸、不播放，万首库沿用上述无封面的合成样本。每个场景分别跑 3 个进程。脚本在隐藏启动 3 秒后，向测试进程的 MyGo 窗口发送托盘左键消息以显示主窗口，向主窗口发送 `WM_CLOSE` 走关闭到托盘路径，再通过同一托盘消息恢复。前台和恢复后在第 2–4 秒、托盘在第 8–14 秒每秒取样，逐次校验 PID 和可见性。先取每阶段样本中位数，再取 3 个进程中位数，单位 MiB。

| 场景 | 构建 | 前台工作集 | 托盘工作集（三次） | 托盘工作集中位数 | 托盘私有提交量 | 恢复后工作集 |
| --- | --- | ---: | --- | ---: | ---: | ---: |
| 空库 | startup | 103.3 | 102.4 / 103.5 / 103.5 | 103.5 | 127.4 | 104.0 |
| 空库 | tray | 100.9 | 100.4 / 101.0 / 101.1 | 101.0 | 127.2 | 101.1 |
| 万首库 | startup | 140.0 | 139.5 / 147.1 / 140.0 | 140.0 | 166.0 | 140.0 |
| 万首库 | tray | 140.8 | 115.8 / 113.2 / 114.5 | 114.5 | 140.4 | 115.9 |

万首库托盘工作集比上轮低 **25.5 MiB（18.2%）**，私有提交量低 **25.6 MiB**。空库前台已有 2.4 MiB 差异，本轮进入托盘后没有明显下降，不能把两版空库差异归因于回收。万首库从发送恢复消息到 `IsWindowVisible` 为真的中位数为 6 → 5 ms，这不是首帧或可交互时间。本轮万首库从发起隐藏到首次采样这 8 秒内，进程累计 CPU 时间分别为 62 / 31 / 0 ms，包含其他后台工作，不能据此单独计算 GC 耗时。

[托盘回收](../tray_memory.go)仅由明确隐藏触发，5 秒后在窗口线程校验当前代次和可见性，清除隐藏页的派生索引。播放、加载曲目、曲库加载/扫描/筛选、壁纸忙或下载排队/进行中时跳过主动回收。未归还的空闲堆页加上相对上次标记的堆对象增长量达到 4 MiB 才在后台调用 `debug.FreeOSMemory()`，每分钟最多一次，不循环、不清空 Windows 工作集。该阈值不是保证可回收量。恢复或退出会取消尚未执行的任务。最小化或隐藏时暂停新的页面封面队列调度，不取消在途加载或当前播放封面。

复测时主窗口会短暂显示；脚本直接触发 MyGo beta.13 的托盘回调，不代替人工点击通知区图标、长时间播放或音频输出测试。升级框架后应重新核验托盘消息及图标编号。

```powershell
$env:CGO_ENABLED = '0'
./docs/Measure-Desktop.ps1 build/v0.3.5-startup/windows-amd64 -TrayCycle -Scenes empty,library10k -Runs 3 | Format-Table -AutoSize
./docs/Measure-Desktop.ps1 build/v0.3.5-tray/windows-amd64 -TrayCycle -Scenes empty,library10k -Runs 3 | Format-Table -AutoSize
```

### 第七轮：无壁纸，连续切换本地 MP3

[测量脚本](Measure-Playback.ps1)用 Go `-overlay` 给当前源码临时加入[播放探针](playback_probe.go)和 DSP 解码器创建、关闭计数，不修改正式程序。`-Build` 只提供 DLL 和图标，不是直接运行该目录下的 EXE。使用新便携目录、空库或万首无封面合成库，均另建 101 首独立的本地静音 MP3 播放队列，不导入个人曲库。Windows 隐藏启动，不是前台或从前台转入托盘。每行对应一个新进程，单位 MiB。

从首曲开始，通过控制器发出 100 次「下一首」。每次须在 5 秒内匹配新曲目的键和队列下标、进入播放状态、进度达到 250 ms、前一解码器已关闭，且 MyGo 输出采样率非零、无设备回退错误。每 10 次采样；最后停止但保留队列，等待 8 秒，检查输出关闭、DSP 关闭计数和全部临时音频可删除。`-Collect` 在每次采样前执行一次 `runtime.GC()`，仅用于观察回收后的堆，不代表日常占用。默认模式的探针不主动触发 GC。

| 场景 | 工作集：第 10 → 50 → 100 次 → 停止 | 私有提交量：第 100 次 → 停止 | Go HeapAlloc：第 20 → 100 次 → 停止 | 句柄：第 10 → 100 次 → 停止 |
| --- | --- | --- | --- | --- |
| 空库，自然回收 | 110.09 → 124.48 → 134.52 → 134.30 | 156.26 → 156.06 | 13.29 → 28.67 → 28.70 | 1001 → 1047 → 1028 |
| 空库，采样前 GC | 110.75 → 118.04 → 118.42 → 115.58 | 140.02 → 137.19 | 9.88 → 9.96 → 4.60 | 1013 → 1041 → 1020 |
| 万首库，自然回收 | 145.45 → 146.05 → 159.16 → 158.96 | 183.05 → 182.86 | 22.94 → 33.40 → 33.44 | 1031 → 1043 → 1024 |
| 万首库，采样前 GC | 122.88 → 128.61 → 128.00 → 127.10 | 150.11 → 148.52 | 14.24 → 14.29 → 8.94 | 1031 → 1047 → 1028 |

四轮各成功 100/100 次，WASAPI 输出为 44.1 kHz，播放时各采样点均为 16 个 goroutine，停止后为 14 个（启动时 13 个），每轮 101 个 DSP 解码器均关闭。自然回收时工作集和私有提交量在停止 8 秒后仍接近末次播放水平，不能用关闭计数推断内存已归还系统。采样前 GC 的两轮中，Go 堆从第 20 到第 100 次变化不足 0.1 MiB，停止后再降约 5.4 MiB。万首库采样堆分析中，`mygo/audio.newStream` 是播放时的主要分配点，停止后不再位于前 12 项。堆分析为抽样值，不等同于 `HeapAlloc`。

**追加长队列对照**：另开一个空库进程，201 个文件，同一进程自然回收，切歌 200/200 次成功。第 10、100、200 次及停止 8 秒后的工作集为 111.06 → 135.88 → 149.34 → 149.20 MiB，私有提交量为 133.09 → 157.96 → 171.27 → 171.21 MiB，句柄数为 995 → 1035 → 1039 → 1035。第 100 到 200 次工作集仍增长 13.46 MiB，未证实已到平台期。停止后 201 个 DSP 解码器全部关闭，goroutine 从 16 回到 14，系统输出关闭。句柄总数未回到启动时的 846，不能据此排除其他原生资源滞留。停止后的延迟回收对照见第八轮。

复测前退出其他 MusicForEV 进程，需有可用系统音频输出。静音样本只验证播放路径和资源生命周期，不验证主观音质、爆音、在线缓冲、真实封面或长时间稳定性。

```powershell
$build = 'build/v0.3.5-tray/windows-amd64'
foreach ($scene in 'empty','library10k') {
    ./docs/Measure-Playback.ps1 -Build $build -Scene $scene | Format-Table -Property *
    ./docs/Measure-Playback.ps1 -Build $build -Scene $scene -Collect | Format-Table -Property *
}
./docs/Measure-Playback.ps1 -Build $build -Switches 200 | Format-Table -Property *
```

### 第八轮：停止后延迟回收与 Windows 句柄分类

实际播放后停止，等待 6 秒再检查停止状态、设备输出和后台任务。满足条件且堆压力估算达到 4 MiB 时，在后台调用一次 `debug.FreeOSMemory()`。与托盘共用一分钟冷却时间，但计时与取消独立。暂停本身、启动时恢复队列、重复停止均不启动停止计时器；重新加载、播放或退出使旧回调失效。停止不清空队列，也不主动释放可见窗口的曲库索引。

同第七轮的隔离环境，未启用 `-Collect`，加 `-Handles`。每行独立进程一次实测，均为**末次切歌 → 停止 8 秒**，内存单位 MiB。回落是同一进程内的差值，并非每次停止的保证值。

| 场景 | 工作集 | 工作集回落 | 私有提交量 | Go HeapAlloc | 总句柄 |
| --- | ---: | ---: | ---: | ---: | ---: |
| 改前空库，100 次 | 138.96 → 138.75 | 0.21 | 161.69 → 161.49 | 25.33 → 25.37 | 1051 → 1032 |
| 改后空库，100 次 | 135.93 → 115.94 | 19.99 | 158.41 → 138.27 | 28.22 → 12.71 | 1037 → 1016 |
| 改后万首库，100 次 | 158.70 → 138.00 | 20.70 | 181.30 → 160.54 | 53.94 → 31.95 | 1033 → 1012 |
| 改后空库，200 次 | 151.60 → 110.45 | 41.15 | 172.70 → 131.44 | 28.98 → 7.02 | 1047 → 1038 |

四轮切歌全部成功，播放输出 44.1 kHz，停止后输出关闭、解码器均已关闭、所有静音 MP3 均可删除。200 次测试增加了队列长度、下标、当前键校验和 `NumForcedGC` 计数：播放期间强制 GC 为 0，停止后为 1。第 100 → 200 次工作集仍从 137.18 增至 151.60 MiB，本轮改善的是停止后的占用，不能推断播放中也已稳定。

**快速恢复**：另用万首库切歌 100 次，`-Resume` 在停止 1 秒后通过控制器继续播放。7 秒后仍播放原曲，进度超过 6 秒，输出 44.1 kHz，强制 GC 仍为 0。再次停止 8 秒后强制 GC 为 1，工作集 156.05 → 115.91 MiB，102 个 DSP 解码器全部关闭，队列长度、下标和当前键不变。这是隐藏窗口控制器测试，不等同于人工点击或试听。

**句柄排查**：`-Handles` 仅在探针进程内汇总 Windows 对象类型，不查询对象名或路径；快照无法读取或超出 4096 项时报告 `unavailable`。200 次测试中，启动 → 首曲 → 第 100 次 → 第 200 次 → 停止时，`File` 为 38 → 39 → 39 → 39 → 38，四轮停止后均回到 38。200 次测试停止时较启动多 192 个句柄，主要增量为 `Event` +63、`Thread` +36、`EtwRegistration` +22、`IoCompletion` +17。`EtwRegistration` 在首曲已达 189，直到停止不变；线程句柄数不同于系统线程数（107 → 117）。类型统计不能判定各句柄的所有者，也不能排除长期滞留；不要按句柄类型主动关闭运行时或系统持有的对象。

```powershell
$build = 'build/v0.3.5-stop/windows-amd64'
foreach ($scene in 'empty','library10k') {
    ./docs/Measure-Playback.ps1 -Build $build -Scene $scene -Handles | Format-List *
}
./docs/Measure-Playback.ps1 -Build $build -Switches 200 -Handles | Format-List *
./docs/Measure-Playback.ps1 -Build $build -Scene library10k -Resume | Format-Table -Property *
```

### 第九轮：连续播放时的缓存寿命与变速保调

改前空库单独运行 `-Collect`，`alloc_space` 抽样中 `mygo/audio.newStream` 约 33.88 MiB、`newStretcher` 约 4.55 MiB。MyGo beta.13 在第一次启用保调时就创建变速缓冲，且保留到该播放器释放。现改为原速只保存偏好，离开原速时先应用保调偏好再改速度。已变速的同一播放器回到原速后不承诺立即释放该缓冲。未调整采样率、预读长度或 GC 策略。

`audio.Player.Close()` 发出关闭请求后，MyGo 解码线程还可能在读取。由该线程完成最后一次读取和 DSP 处理后，在 `dspDecoder.Close()` 中关闭资源并解除解码器、流、处理回调和音效控制引用；不在切歌请求发出时提前清空。回归测试用暂停的真实 MyGo 播放器阻塞最后一次读取，另测原速、变速、开关保调和切歌后的偏好与后端状态。

**同轮空库对照**：无壁纸、隐藏窗口，分别从改前和改后源码构建探针，使用 `-Switches 200 -Handles`，均不带 `-Collect`。各跑一次，单位 MiB。`liveMiB` 是最近一次 GC 标记的存活堆，并非采样时全部内存；`totalAllocMiB` 是累计 Go 分配量，不能当作当前占用。`goThreads` 是 Go 运行时持有的存活线程数，不是进程总线程数或 `Thread` 句柄数。

| 版本 | 工作集：第 100 → 200 次 → 停止 8 秒 | 私有提交量：同左 | 最近 GC 存活堆：同左 | 首曲至第 200 次累计新增分配 |
| --- | --- | --- | --- | ---: |
| 改前 | 138.62 → 155.59 → 112.60 | 157.71 → 174.58 → 131.45 | 20.28 → 28.29 → 7.54 | 115.07 |
| 改后 | 129.49 → 133.43 → 110.18 | 148.32 → 152.28 → 129.05 | 13.53 → 14.64 → 5.79 | 105.84 |

第 100 至 200 次工作集增长从 16.97 降至 3.94 MiB；第 200 次工作集低 22.16 MiB，私有提交量低 22.30 MiB。每次切歌平均少分配约 47 KiB。两轮首曲至第 200 次自然 GC 分别为 8、10 次；强制 GC 均为播放期间 0 次，停止后 1 次。两轮均完成 200 次切歌，停止后 201 个解码器全部关闭。不同进程的初始内存、GC 时点和系统线程数存在差异，不能将单次差值视为固定收益。

**改后长队列**：另起一个空库进程，401 个文件、400 次切歌全部成功。`-ObserveIdle` 在停止 8 秒采样后再观察 30 秒。两个停止采样点均无音频输出，401 个解码器均已关闭，全部临时音频可删除。强制 GC 计数播放期间为 0，停止后为 1。

| 采样点 | 工作集 / 私有提交量（MiB） | 最近 GC 存活堆（MiB） | 系统线程 / Go 线程 | 总句柄 | Thread / Event / File |
| --- | ---: | ---: | ---: | ---: | ---: |
| 播放前 | 100.03 / 126.16 | 3.50 | 106 / 17 | 858 | 108 / 153 / 38 |
| 第 100 次 | 128.88 / 147.91 | 13.65 | 118 / 22 | 1045 | 141 / 211 / 39 |
| 第 200 次 | 133.98 / 152.67 | 15.12 | 114 / 22 | 1035 | 141 / 209 / 39 |
| 第 300 次 | 135.29 / 153.83 | 15.53 | 113 / 22 | 1037 | 141 / 211 / 39 |
| 第 400 次 | 136.48 / 154.96 | 15.54 | 114 / 23 | 1049 | 143 / 215 / 39 |
| 停止 8 秒 | 115.49 / 134.03 | 10.32 | 115 / 23 | 1040 | 143 / 213 / 38 |
| 再等 30 秒 | 115.50 / 134.03 | 10.32 | 114 / 23 | 1032 | 141 / 210 / 38 |

第 200 → 400 次工作集增长 2.50 MiB，最近 GC 存活堆增长 0.42 MiB。第 100 → 400 次 `IoCompletion` 为 29 → 31，`WaitCompletionPacket` 为 41 → 42，`IRTimer` 为 54 → 56。未观察到每次切歌都新增一组句柄，但停止并额外等待后总数仍比播放前多 174。仅凭本次计数无法确认各原生对象的持有者或排除长期滞留。

**万首库快速恢复**：独立进程切歌 100 次，停止 1 秒后继续播放，7 秒后原曲进度超过 6 秒，输出 44.1 kHz，强制 GC 仍为 0。末次切歌 → 恢复 → 再次停止 8 秒，工作集 154.16 → 154.13 → 125.76 MiB，私有提交量 173.82 → 173.69 → 146.08 MiB。102 个解码器均关闭，队列、下标与当前曲目校验通过。上述静音测试不等同于手工试听、实际在线音源或前台窗口测试。

```powershell
$build = 'build/v0.3.5-stream/windows-amd64'
./docs/Measure-Playback.ps1 -Build $build -Switches 200 -Handles | Format-List *
./docs/Measure-Playback.ps1 -Build $build -Switches 400 -Handles -ObserveIdle | Format-List *
./docs/Measure-Playback.ps1 -Build $build -Scene library10k -Handles -Resume | Format-List *
```

### 第十轮：在线音频分块、封面下载与播放取色

Windows amd64、Go 1.27.4、MyGo beta.13、`CGO_ENABLED=0`。同机改前、改后各跑 3 组，每组 15 次，取各列中位数。**B/op 是每次操作累计的 Go 分配量，不是常驻内存、进程峰值或停止后的工作集。** 三项使用独立样本，不能相加当作每首歌的节省量。

| 操作 | 改前 B/op | 改后 B/op | 分配量下降 | 改前 → 改后 ms/op |
| --- | ---: | ---: | ---: | ---: |
| 4 MiB 冷缓存音频，64 次 Range 请求 | 1,556,430 | 471,547 | 69.7% | 27.88 → 29.09 |
| 1 MiB 已知长度的封面响应体 | 2,228,390 | 1,048,634 | 52.9% | 0.268 → 0.158 |
| 1024 × 1024 普通 JPEG → 播放封面与环境色 | 7,968,718 | 2,178,841 | 72.7% | 19.75 → 9.64 |

- 音频使用本机 `httptest` 服务、真实 HTTP 客户端和临时磁盘缓存，每次读完关闭并清空测试缓存。包含本地服务端和文件操作，耗时略有波动，不能据此推断真实网络首播提速。原来每块分配一次，现在每个 Range 工作协程复用至多 16 KiB，按需创建等待读写的通知通道。保留 64 KiB 分块和 12 块向前预读。另测两路并发、首块截断重取、跨预读窗口、短尾块、首块阻塞时关闭、跳转和 HTTP 200 回退。
- 封面响应使用内存中的模拟响应体，仅测读取，不含请求或图片解码。已知长度先检查 4 MiB 上限再定长读取；未知长度仍使用有界读取。覆盖过大、截断、多余字节及原有网络授权和响应类型检查。
- 播放封面使用合成 JPEG，普通 JPEG 从同一份解码像素缩放并提取环境色，校验取色与原图一致。播放图最长边仍为 384 像素，列表图为 192 像素；带 EXIF 的 JPEG 和 PNG 仍走 MyGo，另测旋转方向和切歌取消。未使用个人曲库、实际在线平台或前台窗口，未验证实机听感及系统媒体面板显示。

```powershell
$env:CGO_ENABLED = '0'
$env:MYGO_NATIVE_SQLITECORE = (Resolve-Path build/v0.3.5-online/windows-amd64/Sqlitecore.dll).Path
go test -p 1 -run '^$' -bench '^(BenchmarkColdRange4MiB|BenchmarkCoverResponse1MiB|BenchmarkPlaybackCover1024)$' -benchmem -benchtime=15x -count=3 ./internal/cache ./internal/plugin .
```

### 控制器快照

同一组 Go 基准运行 3 遍，取中位数。每次操作的累计分配量不是进程驻留量。万首曲库和 300 行歌词为两个独立样本，均使用默认设置。

| 读取方式 | 对照 B/op | 预览 B/op | 预览 allocs/op |
| --- | ---: | ---: | ---: |
| 万首曲库，只读 `ViewSnapshot()` | 464 | 192 | 4 |
| 万首曲库，独立 `Snapshot()` | 8,091,050 | 8,091,081 | 10,043 |
| 300 行歌词，主界面 `ViewSnapshot()` | 22,352 | 192 | 4 |
| 300 行歌词，浮窗 `OverlaySnapshot()` | 0 | 0 | 0 |

原有主视图已共享曲库。此次让只读宿主也避免复制整库，并共享歌词、歌单等数据；需要编辑的独立副本仍有原先的成本。更新歌单封面和插件授权等内容时使用写时复制，[回归测试](../internal/app/catalog_test.go)检查旧视图不变。

```powershell
$env:CGO_ENABLED = '0'
go test ./internal/app -run '^$' -bench 'Benchmark(CatalogSnapshot10K|DesktopSnapshots)$' -benchmem -benchtime=250ms -count=3
```

### 验证范围

- `go tool mygo vet .`、`go vet ./...`、`go test -count=1 ./...`（18 个包）、`go build -tags noaac -o NUL .` 和 Windows x64 预览构建通过。预览版未签名，不含安装器。
- Windows 下 `CGO_ENABLED=0 go test -race` 被 Go 拒绝，仅为竞态测试打开 CGO，根包、`internal/app`、`internal/ui`、`internal/player`、`internal/store`、`internal/audiodevice` 均通过。
- [原生 UI 测试](../internal/ui/reactive_test.go)覆盖封面刷新时点击继续播放、拖动后单次跳转、壁纸历史滚动和重现；[播放器测试](../internal/player/mp3_stream_test.go)对比跳转和连续解码的 PCM。另有[壁纸分档与取消](../wallpaper_host_test.go)和[超大图片导入](../internal/store/wallpapers_test.go)回归。
- 待人工复核：固定前台窗口与缩放比例，分别记录无壁纸、4K 壁纸、滚动历史、隐藏和恢复、连续播放后的内存；跨 DPI 移窗并切换填充/适应，检查清晰度与动图、视频暂停恢复；通过真实 WASAPI 输出试听拖动本地和在线歌曲后的声音，复核首页和桌面小窗交互、托盘图标清晰度及耳机断连暂停。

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
- [ ] **重复启动**：先退出其他 MusicForEV 实例，运行 `./docs/Measure-Desktop.ps1 <构建目录> -Scenes empty -TrayCycle -CheckRelaunch`，验证再次启动后第二进程正常退出、原进程的同一窗口从托盘恢复。另在播放时分别最小化、关闭到托盘和最大化，再打开桌面快捷方式，确认原窗口回到前台、最大化状态保持、播放进度不中断；彻底退出后可重新启动。
- [ ] **切歌小窗**：在其他应用中输入时连续切歌，确认小窗置顶且不抢焦点，最后一首播放 5 秒后收起；同曲暂停再播放不重弹。跨屏拖动并重启检查位置，验证托盘切换常驻、播放控件、关闭小窗及主窗选择「直接退出」后进程结束。
- [ ] **数据**：在旧库副本和新便携目录中分别启动。切换音效和首页后正常退出重启；用小样本核对歌单顺序、个人数据、同名曲目及缺源状态。导入备份两次，核对记录不重复。
- [ ] **长时稳定性**：建议连续播放至少 8 小时，穿插断网、重连、下载续传、切歌、换肤及最小化。每 30 分钟记录工作集、句柄和 CPU；确认无持续异常增长、卡死或后台意外出声。
- [ ] **安装更新**：用签名测试候选包在隔离环境中验证提醒、稍后再说、关闭自动检查、断网重试、校验和更新后重新启动，确认版本和数据保留。交叉编译通过的平台仍须各自进行安装、启动与播放验证。
