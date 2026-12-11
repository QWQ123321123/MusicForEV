# MusicForEV Plugin Marketplace Index v1 (`market-index.json`)

MusicForEV 插件市场采用中立的 **多订阅源聚合模型**（类似 F-Droid）。主仓库不内置、不默认订阅任何抓取商业平台的第三方源；用户可手动添加社区维护的 `https://` 订阅索引 URL，或在插件页一键载入离线内置示例源（内嵌 [plugins-example/mock-catalog/](../plugins-example/mock-catalog/) 与 [plugins-example/subsonic/](../plugins-example/subsonic/)）。

完整示例文件见：[plugins-example/market-index.example.json](../plugins-example/market-index.example.json)。

## 1. JSON 格式

```json
{
  "schemaVersion": 1,
  "id": "community-example",
  "name": "Example Community Index",
  "homepage": "https://example.org/musicforev-plugins",
  "publisherKeys": ["ed25519:BASE64_PUBLIC_KEY"],
  "updatedAt": "2026-12-10T00:00:00Z",
  "plugins": [
    {
      "id": "example-source",
      "name": "Example Source",
      "version": "1.2.0",
      "minAppVersion": "0.1.0",
      "author": "Someone",
      "license": "MIT",
      "description": "Short summary",
      "tags": ["lyrics", "radio"],
      "homepage": "https://example.org/example-source",
      "capabilities": ["search", "stream", "lyrics"],
      "permissions": {
        "network": ["api.example.org"],
        "localNetwork": false,
        "secrets": true
      },
      "download": {
        "url": "https://example.org/example-source-1.2.0.zip",
        "sha256": "HEX64",
        "size": 48213
      },
      "signature": "BASE64_ED25519_SIG_OVER_SHA256",
      "changelog": "Fix lyric offset"
    }
  ]
}
```

### 字段约束
- `schemaVersion`：必须为 `1`。
- `id` 与每个 `plugins[].id`：遵循插件 slug 规范 `^[a-z0-9][a-z0-9-_]{0,63}$`，排除保留名 `local`、`all`；同一索引内插件 `id` 不可重复，上限 `500` 条。
- `download.url`：远程源仅允许不含凭据的 `https://` 公网地址。内置离线源使用 `builtin:<plugins[].id>`（仅当索引由应用内 `builtin-demo` 源生成时允许，且后缀必须与插件 `id` 完全一致）。
- `download.sha256`：必填，ZIP 压缩包的 64 位十六进制 SHA-256 摘要。
- `download.size`：必填，ZIP 精确字节大小（`1` – `32 MiB`）。
- `publisherKeys` / `signature`（可选）：
  - `publisherKeys` 各项格式为 `ed25519:<base64 编码的 32 字节公钥>`。
  - `signature` 为对 **小写 64 位十六进制 `download.sha256` ASCII 字节串** 的 Ed25519 签名（Base64）。
  - 省略 `signature` 时条目视为“未签名”并在安装预览提示风险；一旦提供 `signature`，必须匹配 `publisherKeys` 中的至少一把公钥，否则直接拒绝安装。

## 2. 安全校验与聚合规则
- **加固拉取**：禁代理环境变量绕过；拨号阶段拦截回环 / 链路本地 / 私有内网 / CGNAT IP（防 SSRF 与 DNS rebinding）；每次 HTTP 重定向复检 `https://` 与公网 IP（最多 5 跳，跨主机剥离 `Authorization`/`Cookie`）。
- **体量与超时**：索引 ≤ `2 MiB`（超时 15 s），插件包 ≤ `32 MiB`（超时 60 s）；使用 `ETag` / `Last-Modified` 条件请求并在 `<cacheDir>/market/` 保存离线快照；默认**仅手动刷新**，启动时不自动联网。
- **权限一致性与升级提醒**：
  - 下载后将 ZIP 真实 `plugin.json` 的 `id`、`version` 与索引逐项核对，若真实权限超出索引声明则**直接拒绝安装**。
  - 覆盖更新若新增了公网域名、新开启 `localNetwork` 或 `secrets`，预览卡片会高亮警示“权限升级”，需用户显式确认后才调用 `plugin.Install`（复用全部 ZipSlip、符号链接、文件数与解压大小上限防护）。
- **多源聚合优先级**：同一插件出现在多个已启用订阅源时，依次按「已安装记录来源（`plugin_origins`）优先 → 更高 SemVer 版本 → 订阅源列表顺序靠前」合并展示。
