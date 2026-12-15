# MusicForEV

**一款用 Go 和 MyGo 构建的开源原生桌面音乐播放器，面向 Windows 用户。**

把音乐文件夹加入曲库，就能离线听歌、整理专辑和创建智能歌单。想跟着唱时，可以全屏看逐字歌词；切到其他应用时，可以只把歌词留在桌面。在线音源和歌词可通过插件接入，本地播放不需要安装插件。

MusicForEV is a native Windows music player built with Go and MyGo. It supports local music libraries, smart playlists, word-by-word lyrics, floating desktop lyrics, and crossfade playback.

[下载 Windows x64 安装包](https://github.com/QWQ123321123/MusicForEV/releases) · [使用与故障排查](docs/USER_GUIDE.md) · [变更记录](CHANGELOG.md) · [插件开发](docs/plugin-protocol-v1.md)

![MusicForEV 正在播放页示例：左侧为黑胶唱盘和播放控制，右侧为随音乐高亮的歌词](docs/images/now-playing.png)

## 开始使用

1. **安装**：在 [GitHub Releases](https://github.com/QWQ123321123/MusicForEV/releases) 的 Assets 中下载 `musicforev-setup-<版本号>-amd64.exe` 并运行。`.tar.gz` 和 `update-windows-amd64.json` 供应用内更新使用，无需手动下载。
2. **导入**：在首页点击「添加本地音乐」，选择音乐文件夹，扫描后从「歌曲」播放。支持 FLAC、WAV、MP3、Ogg Vorbis 等格式；默认构建还支持 AAC-LC，不支持 HE-AAC。
3. **进入播放页**：点击底部播放栏的封面或曲名，切换黑胶、沉浸歌词或极简样式。按 `F11` 切换全屏，按 `Esc` 收起当前浮层。

## 播放与歌词

| 功能 | 使用方法 |
| --- | --- |
| **逐字歌词** | 普通 LRC 按行同步；增强 LRC 或插件提供逐字时间戳时，播放页会逐字高亮。歌词快了或慢了，可在「正在播放 → 音效与复读」调整单曲歌词偏移。 |
| **桌面悬浮歌词** | 按 `Ctrl+Alt+L` 显示或隐藏置顶歌词窗。在「设置 → 歌词」调整字号和单双行。双行模式优先显示原文与译文，没有译文时预告下一句。按 `Ctrl+Alt+Shift+L` 或使用托盘菜单切换点击穿透。 |
| **交叉淡化** | 在「设置 → 播放」开启「切歌平滑淡变」，将重叠时长设为 0.5–12 秒。自动切歌时上一首淡出、下一首淡入；单曲循环和 A–B 复读时不启用。 |
| **音效与复读** | 在「设置 → 音效」选择预设，或调整五段均衡器、前级增益、左右平衡与单声道。在「正在播放 → 音效与复读」可变速不变调、设置 A–B 复读和单曲增益。 |
| **动态壁纸** | 在「设置 → 外观 → 自定义壁纸」导入图片、动图或静音循环视频。开启「同步用于正在播放浮层」后，唱盘和歌词背后只显示壁纸，不再透出曲库列表。 |

**本地歌词示例**：将同名歌词放在音频旁边，译文单独存为 `.zh.lrc` 或 `.tr.lrc`。没有同名 `.lrc` 时，播放器会尝试读取音频内嵌歌词。

```text
音乐/
├── 夏末.flac
├── 夏末.lrc
└── 夏末.zh.lrc
```

## 曲库与个性化

- **管理收藏**：用红心、评分和标签整理歌曲，按规则创建随曲库变化的智能歌单。在「首页 → 定制首页」选择常用板块，「今日精选」每天从可用曲库选取至多 30 首歌。
- **整理文件**：自动监视已添加目录的音乐和图片变化，复用未改动曲目的扫描结果。在「歌曲 → 曲库整理」查找缺源、未打标、资料不全或疑似重复的曲目，也可以调整标题列宽。疑似重复项不会自动合并或删除。
- **管理封面**：右键歌曲可更换并锁定封面，重新扫描不会覆盖锁定图片，也不会改写音频文件。「曲库整理 → 补全缺失封面」可批量补图。
- **扩展音源**：在「插件」查看权限并启用音源，再到「发现」搜索。在线试听不会自动入库；可用音质、歌词与离线下载取决于插件和服务授权。

## 数据、备份与更新

曲库、歌单、评分和听歌记录保存在本机。程序每天自动备份曲库，在「设置 → 数据管理」中点击「选择自动备份」即可恢复。**恢复会合并数据，不会回滚整库。**换机时请另存音频原件和数据目录中的 `artwork/`，曲库备份不包含这些文件。

支持应用内更新的正式版默认自动检查新版本，下载与安装由你确认。可在「设置 → 关于与更新」手动检查或关闭自动检查。便携模式、备份范围与迁移步骤见[使用指南](docs/USER_GUIDE.md)。

## 开发和验证

本文对应 [0.3.4](mygo.json)，主要发布平台为 **Windows x64**。其他平台的交叉编译结果不代表已完成实机验证，详见[验收报告](docs/ACCEPTANCE.md)。

使用 Go 1.27.3 或更高版本，框架固定为 `github.com/egoist/mygo v1.0.0-beta.13`（预发布版）。界面使用 MyGo 原生 UI 和 Signal 响应式绑定，不依赖 WebView、Electron 或 Node.js，桌面版可关闭 CGO 构建。首次构建需要下载 `go.mod` 中的模块。在仓库根目录打开 PowerShell：

```powershell
$env:CGO_ENABLED = '0'
go mod download
go run .
```

退出开发实例后，检查和构建：

```powershell
go tool mygo vet .
go vet ./...
go test ./...
go test -tags noaac ./...
go build -o build/MusicForEV.exe .
go build -tags noaac -o build/MusicForEV-noaac.exe .
```

直接 `go build` 得到的是开发可执行文件，不等同于带资源、安装器和签名更新清单的发布包。如果 Windows 测试提示找不到 `Sqlitecore.dll`，可按[验收报告](docs/ACCEPTANCE.md)将 `MYGO_NATIVE_SQLITECORE` 指向本项目构建目录中对应架构的 DLL。正式打包请按 [发布与自动更新](docs/RELEASING.md) 操作。

## 代码与扩展

- `main.go`、`*_host.go`：窗口、托盘、媒体控制、服务装配和后台任务调度。
- `internal/app`、`internal/domain`：动作、快照、设置和领域模型。只读界面由 `ViewSnapshot()` 提供数据；需要可修改副本时使用 `Snapshot()`。
- `internal/ui`、`internal/theme`：原生界面、主题、布局和交互测试。
- `internal/player`、`internal/audiodevice`、`internal/lyrics`：解码、实时音效、队列、设备事件与歌词。
- `internal/store`、`internal/smartplaylist`、`internal/stats`：SQLite、曲库筛选、规则、统计与备份。
- `internal/source`、`internal/plugin`、`internal/market`、`internal/cache`、`internal/download`、`internal/updater`：音源、扩展、缓存、离线下载和应用更新。

编写插件前请阅读 [插件协议](docs/plugin-protocol-v1.md) 和 [市场索引](docs/market-index-v1.md)。可从 [模拟音源](plugins-example/mock-catalog/) 或 [自建服务示例](plugins-example/subsonic/) 开始。开发规范见 [AGENTS.md](AGENTS.md)。

## 许可

主仓库源码使用 [MIT](LICENSE)。默认构建启用 AAC 解码，底层 `go-aac` 采用 LGPL 2.1+，不支持 HE-AAC。可用 `-tags noaac` 构建不包含该模块的版本。分发前请阅读 [第三方声明](THIRD_PARTY_NOTICES.md)，插件按各自许可处理。
