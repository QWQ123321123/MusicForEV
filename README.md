# MusicForEV

MusicForEV 是一款原生桌面音乐播放器。可以只使用本地文件，也可以通过插件接入音源和歌词。曲库、歌单、评分与听歌记录保存在本机。本文描述 0.3.4 的功能，历史版本见 [变更记录](CHANGELOG.md)。

## 开始使用

1. 在 Windows 上运行正式版安装包，或按下文从源码启动。首次进入首页，选择「添加本地音乐文件夹」。
2. 从「歌曲」试听，给喜欢的音乐点红心或打分。打开「曲库整理」找出缺源、未打标、资料不全或疑似重复的曲目。整理不会自动合并文件。添加目录后会监视音乐和图片变化，未改动的曲目可复用扫描结果。右键歌曲可更换并锁定封面；「曲库整理」可批量补图和调整标题列宽。
3. 用「首页 → 定制首页」选择常用板块；「今日精选」每天从可用曲库选取至多 30 首音乐。
4. 在「设置 → 音效」选择预设，或调整五段均衡器、前级增益、左右平衡和单声道。默认关闭，随时可旁路对听。

程序每天自动备份曲库。可在「设置 → 数据管理 → 选择自动备份」合并恢复，**不是整库回滚**。跨设备迁移时还需另存音频及数据目录中的 `artwork/`。

更多操作见 [使用与故障排查](docs/USER_GUIDE.md)，包括快捷键、下载、便携模式、备份范围和更新提醒。升级或迁移前请分别保存曲库备份和音频原件。

## 开发和验证

使用 Go 1.27.3 或更高版本，框架固定为 `github.com/egoist/mygo v0.11.1`。桌面应用不需要 WebView、Node 或 CGO。首次构建需要下载 `go.mod` 中的模块。以下为仓库根目录下的 PowerShell 命令：

```powershell
$env:CGO_ENABLED = '0'
go mod download
go run .
```

退出开发实例后，检查和构建：

```powershell
go tool mygo vet .
go test ./...
go test -tags noaac ./...
go build -o build/MusicForEV.exe .
go build -tags noaac -o build/MusicForEV-noaac.exe .
```

直接 `go build` 得到的是开发可执行文件，不等同于带资源、安装器和签名更新清单的发布包。验证结果、跨平台构建方法和实机验收步骤见 [验收报告](docs/ACCEPTANCE.md)。正式打包请按 [发布与自动更新](docs/RELEASING.md) 操作。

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
