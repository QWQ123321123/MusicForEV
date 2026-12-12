package market

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"musicforev/internal/domain"
	"musicforev/internal/plugin"
)

const (
	githubAPIBase        = "https://api.github.com"
	githubCommunityTopic = "mygo-music-plugin"
	maxGitHubArchiveSize = 128 * 1024 * 1024
)

var (
	githubOwnerRe = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,38})$`)
	githubRepoRe  = regexp.MustCompile(`^[A-Za-z0-9._-]{1,100}$`)
	githubRefRe   = regexp.MustCompile(`^[A-Za-z0-9._/-]{1,128}$`)
)

// GitHubRepoRef is a validated GitHub repository identifier with optional branch/tag ref.
type GitHubRepoRef struct {
	Owner string
	Repo  string
	Ref   string
}

// FullName returns canonical "owner/repo".
func (r GitHubRepoRef) FullName() string {
	return r.Owner + "/" + r.Repo
}

// ParseGitHubRepoRef parses any of:
//   - "owner/repo" or "owner/repo@ref"
//   - "https://github.com/owner/repo" (optional .git, /tree/<ref>, /releases/tag/<ref>)
//   - "mygo-music://install-plugin?repo=owner/repo" (optional &ref=...)
//   - "musicforev://install-plugin?repo=owner/repo" (optional &ref=...)
func ParseGitHubRepoRef(raw string) (GitHubRepoRef, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return GitHubRepoRef{}, errors.New("请输入 GitHub 仓库地址（owner/repo）、仓库 URL 或协议链接")
	}

	var slug, ref string
	lower := strings.ToLower(trimmed)
	switch {
	case strings.HasPrefix(lower, "mygo-music://"), strings.HasPrefix(lower, "musicforev://"):
		u, err := url.Parse(trimmed)
		if err != nil {
			return GitHubRepoRef{}, fmt.Errorf("无法解析插件协议链接：%w", err)
		}
		action := strings.ToLower(strings.Trim(u.Host+u.Path, "/"))
		if action != "install-plugin" {
			return GitHubRepoRef{}, fmt.Errorf("不支持的插件协议动作 %q（仅支持 install-plugin）", action)
		}
		q := u.Query()
		slug = strings.TrimSpace(q.Get("repo"))
		ref = strings.TrimSpace(q.Get("ref"))
		if slug == "" {
			return GitHubRepoRef{}, errors.New("协议链接缺少 repo=owner/repo 参数")
		}
		if strings.Contains(slug, "://") {
			return ParseGitHubRepoRef(slug)
		}
	case strings.HasPrefix(lower, "https://"), strings.HasPrefix(lower, "http://"):
		u, err := url.Parse(trimmed)
		if err != nil {
			return GitHubRepoRef{}, fmt.Errorf("无法解析 GitHub URL：%w", err)
		}
		host := strings.ToLower(strings.TrimPrefix(u.Hostname(), "www."))
		if host != "github.com" {
			return GitHubRepoRef{}, fmt.Errorf("仅支持 GitHub 仓库地址（github.com），收到 %q", u.Hostname())
		}
		parts := splitNonEmptyPath(u.Path)
		if len(parts) < 2 {
			return GitHubRepoRef{}, errors.New("GitHub 仓库链接缺少 owner/repo 路径")
		}
		slug = parts[0] + "/" + strings.TrimSuffix(parts[1], ".git")
		if len(parts) >= 4 && parts[2] == "tree" {
			ref = strings.Join(parts[3:], "/")
		} else if len(parts) >= 5 && parts[2] == "releases" && parts[3] == "tag" {
			ref = strings.Join(parts[4:], "/")
		}
	default:
		slug = trimmed
	}

	if at := strings.IndexByte(slug, '@'); at > 0 && ref == "" {
		ref = strings.TrimSpace(slug[at+1:])
		slug = strings.TrimSpace(slug[:at])
	}
	slug = strings.Trim(slug, "/")
	parts := strings.Split(slug, "/")
	if len(parts) != 2 {
		return GitHubRepoRef{}, fmt.Errorf("仓库格式无效 %q，请使用 owner/repo 形式", raw)
	}
	owner := strings.TrimSpace(parts[0])
	repo := strings.TrimSuffix(strings.TrimSpace(parts[1]), ".git")
	if !githubOwnerRe.MatchString(owner) || !githubRepoRe.MatchString(repo) || repo == "." || repo == ".." {
		return GitHubRepoRef{}, fmt.Errorf("GitHub 仓库名 %q 包含非法字符", slug)
	}
	if ref != "" {
		if strings.Contains(ref, "..") || !githubRefRe.MatchString(ref) {
			return GitHubRepoRef{}, fmt.Errorf("分支或标签名 %q 非法", ref)
		}
	}
	return GitHubRepoRef{Owner: owner, Repo: repo, Ref: ref}, nil
}

func splitNonEmptyPath(p string) []string {
	raw := strings.Split(p, "/")
	out := make([]string, 0, len(raw))
	for _, seg := range raw {
		if s := strings.TrimSpace(seg); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func (s *Service) githubBaseURL() string {
	if s.githubAPI != "" {
		return strings.TrimRight(s.githubAPI, "/")
	}
	return githubAPIBase
}

// SearchCommunityRepos queries GitHub's public repository search API for topic:mygo-music-plugin.
func (s *Service) SearchCommunityRepos(ctx context.Context, query string) ([]domain.CommunityPluginRepo, error) {
	q := "topic:" + githubCommunityTopic
	if trimmed := strings.TrimSpace(query); trimmed != "" {
		q += " " + trimmed
	}
	endpoint := s.githubBaseURL() + "/search/repositories?q=" + url.QueryEscape(q) + "&sort=stars&order=desc&per_page=30"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "MusicForEV/1.0")

	resp, err := s.indexClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("拉取 GitHub 社区插件失败：%w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
		return nil, errors.New("GitHub 公共 API 触发速率限制，请稍后再试或直接粘贴 owner/repo 仓库地址安装")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("GitHub 社区查询返回 HTTP %d", resp.StatusCode)
	}

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if err != nil {
		return nil, fmt.Errorf("读取 GitHub 社区响应失败：%w", err)
	}

	var payload struct {
		Items []struct {
			FullName      string   `json:"full_name"`
			Name          string   `json:"name"`
			Description   string   `json:"description"`
			HTMLURL       string   `json:"html_url"`
			DefaultBranch string   `json:"default_branch"`
			Stars         int      `json:"stargazers_count"`
			Topics        []string `json:"topics"`
			UpdatedAt     string   `json:"updated_at"`
			Owner         struct {
				Login string `json:"login"`
			} `json:"owner"`
			License *struct {
				SPDXID string `json:"spdx_id"`
			} `json:"license"`
		} `json:"items"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, fmt.Errorf("解析 GitHub 社区响应失败：%w", err)
	}

	out := make([]domain.CommunityPluginRepo, 0, len(payload.Items))
	for _, it := range payload.Items {
		if strings.TrimSpace(it.FullName) == "" {
			continue
		}
		lic := ""
		if it.License != nil && it.License.SPDXID != "" && it.License.SPDXID != "NOASSERTION" {
			lic = it.License.SPDXID
		}
		updated := it.UpdatedAt
		if len(updated) >= 10 {
			updated = updated[:10]
		}
		out = append(out, domain.CommunityPluginRepo{
			FullName:      it.FullName,
			Name:          it.Name,
			Owner:         it.Owner.Login,
			Description:   strings.TrimSpace(it.Description),
			HTMLURL:       it.HTMLURL,
			DefaultBranch: it.DefaultBranch,
			Stars:         it.Stars,
			Topics:        append([]string(nil), it.Topics...),
			UpdatedAt:     updated,
			License:       lic,
		})
	}
	return out, nil
}

// PrepareGitHubInstall downloads a plugin ZIP from a GitHub repository (preferring a release .zip asset,
// falling back to the repository zipball) and stages it through plugin.PreviewImport for user approval.
func (s *Service) PrepareGitHubInstall(ctx context.Context, rawRef string) (domain.PluginImportPreview, error) {
	ref, err := ParseGitHubRepoRef(rawRef)
	if err != nil {
		return domain.PluginImportPreview{}, err
	}

	var downloadURL string
	if ref.Ref == "" {
		if assetURL, ok := s.findLatestReleaseZip(ctx, ref); ok {
			downloadURL = assetURL
		}
	}
	if downloadURL == "" {
		downloadURL = s.githubBaseURL() + "/repos/" + url.PathEscape(ref.Owner) + "/" + url.PathEscape(ref.Repo) + "/zipball"
		if ref.Ref != "" {
			downloadURL += "/" + url.PathEscape(ref.Ref)
		}
	}

	tmpDir := filepath.Join(s.cacheDir, "tmp")
	if err := os.MkdirAll(tmpDir, 0o755); err != nil {
		return domain.PluginImportPreview{}, fmt.Errorf("创建临时下载目录失败：%w", err)
	}
	tmpFile, err := os.CreateTemp(tmpDir, "github-plugin-*.zip")
	if err != nil {
		return domain.PluginImportPreview{}, fmt.Errorf("创建临时插件包失败：%w", err)
	}
	tmpPath := tmpFile.Name()
	keep := false
	defer func() {
		_ = tmpFile.Close()
		if !keep {
			_ = os.Remove(tmpPath)
		}
	}()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, downloadURL, nil)
	if err != nil {
		return domain.PluginImportPreview{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json, application/zip, application/octet-stream")
	req.Header.Set("User-Agent", "MusicForEV/1.0")

	resp, err := s.packageClient.Do(req)
	if err != nil {
		return domain.PluginImportPreview{}, fmt.Errorf("下载 GitHub 插件包失败：%w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return domain.PluginImportPreview{}, fmt.Errorf("未找到 GitHub 仓库 %s（或该仓库为私有仓库）", ref.FullName())
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return domain.PluginImportPreview{}, fmt.Errorf("下载 GitHub 插件包返回 HTTP %d", resp.StatusCode)
	}

	hasher := sha256.New()
	limited := io.LimitReader(resp.Body, maxGitHubArchiveSize+1)
	n, copyErr := io.Copy(io.MultiWriter(tmpFile, hasher), limited)
	if copyErr != nil {
		return domain.PluginImportPreview{}, fmt.Errorf("写入 GitHub 插件包失败：%w", copyErr)
	}
	if n > maxGitHubArchiveSize {
		return domain.PluginImportPreview{}, fmt.Errorf("GitHub 插件包超过 %d MiB 安全上限", maxGitHubArchiveSize/(1024*1024))
	}
	if err := tmpFile.Close(); err != nil {
		return domain.PluginImportPreview{}, err
	}

	preview, err := plugin.PreviewImport(tmpPath, s.pluginsDir)
	if err != nil {
		return domain.PluginImportPreview{}, fmt.Errorf("GitHub 仓库 %s 校验未通过：%w", ref.FullName(), err)
	}
	preview.TempFile = true
	preview.FromMarket = true
	preview.MarketSourceID = "github:" + strings.ToLower(ref.FullName())
	preview.MarketSourceName = "GitHub · " + ref.FullName()
	preview.SHA256 = hex.EncodeToString(hasher.Sum(nil))
	preview.Signed = false
	keep = true
	return preview, nil
}

func (s *Service) findLatestReleaseZip(ctx context.Context, ref GitHubRepoRef) (string, bool) {
	endpoint := s.githubBaseURL() + "/repos/" + url.PathEscape(ref.Owner) + "/" + url.PathEscape(ref.Repo) + "/releases/latest"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", false
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "MusicForEV/1.0")
	resp, err := s.indexClient.Do(req)
	if err != nil {
		return "", false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", false
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1024*1024))
	if err != nil {
		return "", false
	}
	var release struct {
		Assets []struct {
			Name               string `json:"name"`
			BrowserDownloadURL string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.Unmarshal(raw, &release); err != nil {
		return "", false
	}
	for _, a := range release.Assets {
		if !strings.HasSuffix(strings.ToLower(strings.TrimSpace(a.Name)), ".zip") {
			continue
		}
		dl := strings.TrimSpace(a.BrowserDownloadURL)
		u, err := s.validateURL(dl)
		if err != nil {
			continue
		}
		host := strings.ToLower(u.Hostname())
		if host == "github.com" || strings.HasSuffix(host, ".github.com") || strings.HasSuffix(host, ".githubusercontent.com") || s.githubAPI != "" {
			return dl, true
		}
	}
	return "", false
}
