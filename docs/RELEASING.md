# MusicForEV 发布与自动更新

本文说明如何构建带签名的 Windows 安装包、发布 GitHub Release，以及应用内更新如何在中国大陆网络下回退镜像站。

## 1. 签名密钥（只生成一次）

应用只接受由 `updates.publicKey` 对应私钥签名的更新包，公钥已写入 `mygo.json`。

```bash
go tool mygo keygen -o <仓库之外的目录>
```

- `mygo-update.pub` 的内容就是 `mygo.json` 中的 `updates.publicKey`。
- `mygo-update.key` 是私钥，**禁止提交到仓库、Release 或任何公开位置**。请备份到密码管理器；丢失后已安装的客户端将无法再接收自动更新（只能手动下载安装包）。
- 构建时通过环境变量 `MYGO_UPDATER_PRIVATE_KEY` 传入私钥内容，`mygo.json` 不保存私钥路径。

## 2. 发布新版本

1. 修改 `mygo.json` 的 `version`（例如 `0.2.1`），并在 `CHANGELOG.md` 增加 `## 0.2.1` 小节；该小节会作为 GitHub Release 说明和应用内更新说明。
2. 先按[验收报告与实机清单](ACCEPTANCE.md)复核本次候选包，记录测试平台、便携模式、真实音频输出和升级结果。至少运行以下验证：

   ```bash
   go tool mygo vet .
   CGO_ENABLED=0 go test ./...
   ```

3. 构建并签名（私钥只经环境变量传入）：

   > **预装插件资源**：`resources/plugins/` 已在 `.gitignore` 中排除，不进入主仓库。发布构建前把当前要预装的 `netease`、`kugou-lite` 插件目录放到该路径（保留各自的 `LICENSE` / `NOTICE`，并删除 `tests/*.go` 等仅在插件源码仓库使用的文件）。MyGo 会把整个 `plugins/` 目录复制到安装目录，应用首次启动时校验并安装到用户插件目录后自动启用。不要放入 `plugins-example/` 下的示例插件。

   ```bash
   MYGO_UPDATER_PRIVATE_KEY="$(cat <密钥目录>/mygo-update.key)" \
     go tool mygo build -platform windows/amd64 -o build
   ```

4. 在 `build/windows-amd64/` 中确认产物：
   - `MusicForEV.exe`
   - `musicforev-setup-<version>-amd64.exe`
   - `musicforev-<version>-windows-amd64.tar.gz`（签名更新包）
   - `update-windows-amd64.json`（签名清单，`mygo.Updater` 读取）
5. 提交版本号与 CHANGELOG，打标签并推送：

   ```bash
   git add mygo.json CHANGELOG.md
   git commit -m "chore(release): v0.2.1"
   git tag v0.2.1
   git push origin main --tags
   ```

6. 创建 GitHub Release（标签 `v0.2.1`，**不要保持 draft**），上传上述安装包、`*.tar.gz` 与 `update-windows-amd64.json`。可使用 GitHub CLI：

   ```bash
   gh release create v0.2.1 build/windows-amd64/musicforev-setup-*.exe \
     build/windows-amd64/*-windows-amd64.tar.gz \
     build/windows-amd64/update-windows-amd64.json \
     --title "MusicForEV 0.2.1" --notes-file <(sed -n '/^## 0.2.1/,/^## /p' CHANGELOG.md)
   ```

   或通过 REST API 以 draft 创建、上传资产后再 `PATCH {"draft": false}` 发布。发布后 `releases/latest` 才会指向该版本。
7. 验证清单可公开访问：

   ```bash
   curl -fsSL https://github.com/QWQ123321123/MusicForEV/releases/latest/download/update-windows-amd64.json
   ```

### v0.3.5-fix 的版本例外

此标签对应应用版本 `0.3.5.1`。MyGo 将 `0.3.5-fix` 视为早于 `0.3.5` 的预发布版本，因此构建时不要用标签覆盖版本号。仅重建此版时，签名构建后将 `update-windows-amd64.json` 的 `url` 中的 `/download/v0.3.5.1/` 改为 `/download/v0.3.5-fix/`，保留文件名、版本和签名不变。发布前验证更新包的两项 Ed25519 签名，发布后核对 `latest` 返回的清单和实际下载内容。后续常规版本仍按上面的流程发布。

## 3. 应用内更新与镜像回退

支持原地更新的正式版默认在启动约 8 秒后检查新版本，运行期间每 6 小时再检查一次。检查失败时不弹窗，也不清除已发现的更新。新版本发布后，用户会在下一次成功检查时看到主界面提醒，而不是即时推送。

- **查看更新**：打开「设置 → 关于与更新」，查看版本和发布说明。仅在用户确认后下载并安装，重启也需手动确认。
- **安装前备份**：从 0.3.4 预览版起，客户端在调用安装器前先创建曲库 JSON 保护备份。备份失败时应保留待安装更新并显示失败提示；检查数据目录 `backups/` 写入权限、磁盘空间和 64 MiB 上限，解决后可重试。它不替代版本降级或完整数据目录备份。
- **稍后再说**：本次运行不再提示这一版本；仍可在设置中查看。发现更高版本时会再次提醒。
- **自动检查更新**：在「设置 → 关于与更新」关闭后停止后台检查并隐藏提醒，保留手动更新功能。此偏好在重启后仍然生效。

`internal/updater.Source` 实现 MyGo 的 `UpdateSource`：

- 先请求 `https://github.com/QWQ123321123/MusicForEV/releases/latest/download/update-<target>.json`。
- 直连失败后依次尝试 `https://ghfast.top`、`https://gh-proxy.com`、`https://ghproxy.net`，把原始 GitHub URL 作为路径转发。
- 一旦直连失败，本次会话后续资产优先走镜像，避免重复等待超时。
- 镜像只负责传输字节，安装前的 Ed25519 签名校验仍由 `mygo.Updater` 完成，镜像无法伪造可安装的更新。
- 清单限制 1 MiB，请求带 UA `MusicForEV-updater`，重定向仅允许 HTTPS。

镜像站为公共第三方服务，可能变更或失效；若需要企业内网分发，可在 `updater.Options.Mirrors` 中替换为自建代理（仍需保持 HTTPS 与 GitHub Release 路径结构）。

## 4. 注意事项

- `updates.deltas` 当前为 `0`：只发布完整更新包，构建时不会访问 GitHub 查询旧版本。启用增量更新时需保证之前版本的 Release 资产仍可访问。
- 应用安装在用户可写目录（Windows 的安装目录、Linux 的 `~/.local`）才能原地更新；只读目录或包管理器安装会提示手动更新。
- 开发构建（`go run` / `mygo dev`）不检查更新，设置页会显示“开发版”。
