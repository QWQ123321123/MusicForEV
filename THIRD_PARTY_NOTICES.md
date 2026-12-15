# Third-Party Notices

MusicForEV 的主仓库源代码采用 **MIT** 协议（见 [LICENSE](LICENSE)）。

本项目使用或将在构建中链接以下核心第三方组件：

## 1. MyGo (`github.com/egoist/mygo v1.0.0-beta.13`)
- **协议**：MIT License
- **仓库**：https://github.com/egoist/mygo
- **用途**：纯 Go 原生桌面 UI 框架、窗口与托盘管理、系统媒体控制（NowPlaying）、着色器、机密存储、文件监视、全局快捷键、音频混音输出及预编译 SQLite 原生模块（`plugins/sqlite`）。

## 2. SQLite (via `github.com/egoist/mygo/plugins/sqlite`)
- **协议**：Public Domain（SQLite 源码）；封装插件为 MIT License
- **用途**：本地曲库、个人元数据、智能歌单规则、听歌统计流水与窗口状态持久化。

## 3. go-aac (`github.com/tphakala/go-aac`, via `github.com/egoist/mygo/audio/aac`)
- **协议**：**GNU Lesser General Public License v2.1 or later (LGPL-2.1-or-later)**
- **仓库**：https://github.com/tphakala/go-aac
- **用途**：默认启用时提供纯 Go AAC-LC 解码（不支持 HE-AAC / AAC+），版本 `v0.7.1`。
- **重要说明**：
  - `go-aac` 采用 LGPL-2.1-or-later，与 MusicForEV 主仓库的 MIT 协议不同。
  - 分发默认构建的含 AAC 二进制文件时，须保留本声明与 LGPL-2.1+ 许可文本，并提供对应的完整源代码或目标文件，以便接收者按 LGPL 条款修改/替换 `go-aac` 并重新构建应用。
  - `github.com/egoist/mygo/audio/aac` 的导入已严格隔离在 `internal/player/codec_aac.go`（`//go:build !noaac`）中，并配对 `internal/player/codec_noaac.go`（`//go:build noaac`）。如需构建**不包含** LGPL AAC 解码器的纯 MIT 兼容版本，请使用：
    ```sh
    CGO_ENABLED=0 go build -tags noaac .
    ```

## 4. `golang.org/x/image`
- **协议**：BSD-3-Clause License
- **仓库**：https://pkg.go.dev/golang.org/x/image
- **用途**：复用已有纯 Go 依赖进行 WebP / BMP 壁纸缩略图解码与高质量 `CatmullRom` 缩放。

## 5. UnifrakturMaguntia
- **协议**：SIL Open Font License, Version 1.1（完整许可文本见 `internal/ui/assets/UnifrakturMaguntia-OFL.txt`）
- **版权**：Copyright (c) 2010, j. 'mach' wust (with Reserved Font Name UnifrakturMaguntia); Copyright (c) 2009, Peter Wiegel
- **来源**：https://github.com/google/fonts/tree/main/ofl/unifrakturmaguntia
- **用途**：以 `//go:embed` 内嵌未修改的 `UnifrakturMaguntia-Book.ttf`，用于侧栏品牌标题、页面顶部英文标识及正在播放浮层标题的哥特体（Fraktur）装饰排版。

## 6. goja (`github.com/dop251/goja`)
- **协议**：MIT License
- **仓库**：https://github.com/dop251/goja
- **用途**：纯 Go ECMAScript 2015+ 解释器，为第三方在线音源与歌词插件提供独立沙盒运行时与超时 `Interrupt` 中断能力（零 CGO）。

## 7. go-qrcode (`github.com/skip2/go-qrcode`)
- **协议**：MIT License
- **仓库**：https://github.com/skip2/go-qrcode
- **用途**：纯 Go 二维码矩阵生成，供插件可选扫码/设备码登录流程由宿主原生绘制二维码。

## 8. moejs (`github.com/MoeForge/moejs v0.1.0-alpha.11`)
- **协议**：Apache License 2.0
- **仓库**：https://github.com/MoeForge/moejs
- **用途**：纯 Go JavaScript 引擎，为 `runtime: "mygo-music"` 兼容插件提供原生 ESM/TypeScript 编译、事件循环、Promise、Node 风格 timers 与 `fetch`/Streams/Headers/URL 等 Web API；与上游 MyGo Music v0.1.26 使用的运行时版本一致，零 CGO。
- **说明**：该版本仅依赖 Go 标准库（测试依赖除外），不引入 Node/Bun 或 WebView 运行时。

## 9. 随安装包预装的在线音源插件（可选组件，非主仓库源码）
- **组件**：
  - 网易云音乐插件（`netease` v1.0.0），来源：https://github.com/hubandad/mygo-music-netease
  - Kugou Concept 插件（`kugou-lite` v1.6.0），来源：https://github.com/bitbyte404/mygo-music-kugou-lite
- **协议**：两者均为 MIT License；插件目录内保留各自的 `LICENSE`、`NOTICE` 与第三方声明（Kugou Concept 包含 KuGouMusicApi 与 tiny-inflate 的 MIT 声明）。
- **用途**：作为独立进程内的 goja 沙盒插件提供在线搜索、浏览、流媒体与歌词能力。插件代码不静态链接进 `MusicForEV` 二进制，也不提交到主仓库；发布构建通过在本地暂存 `resources/plugins/` 打包，首次启动时复制到用户插件目录并启用。
- **说明**：插件仅按其 `plugin.json` 声明的域名访问公开网络接口；用户可在“设置 → 插件”中停用或卸载。使用在线音源时请遵守对应平台的服务条款与当地法律。

## 10. MP3 解码器
- **github.com/tphakala/go-mp3 v0.4.0**（MIT License，Copyright (c) 2026 Tomi P. Hakala）：由 MyGo 的 `audio/mp3` 引入，用于常规 MP3 解码。
- **github.com/hajimehoshi/go-mp3 v0.3.4**（Apache License 2.0）：供 `internal/player/mp3_stream.go` 直接使用，支持在线 MP3 的 Range 流式播放和跳转。
- 两者均为纯 Go 实现，无需 CGO。
