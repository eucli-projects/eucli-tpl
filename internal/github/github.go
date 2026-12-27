package github

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"eucli-tpl"
	"eucli-tpl/internal/exitcode"
	"eucli-tpl/internal/model"
)

const (
	AuthSourceEnvGitHubToken = "env:GITHUB_TOKEN"
	AuthSourceEnvGHToken     = "env:GH_TOKEN"
	AuthSourceGHCLI          = "gh-cli"
	AuthSourceAnonymous      = "anonymous"

	githubAPIVersion          = "2022-11-28"
	defaultGHAuthProbeTimeout = 4 * time.Second
)

func userAgentHeader() string {
	return "eucli-tpl/" + euclitpl.Version()
}

// TokenInfo records an ephemeral GitHub token and its origin (never persisted).
type TokenInfo struct {
	Token  string `json:"-"`
	Source string `json:"source"`
}

// TokenResolver discovers an optional GitHub token from env or local gh CLI.
type TokenResolver interface {
	Resolve(ctx context.Context) TokenInfo
}

// StagedSource is the clean local path produced by downloading pure GitHub source code.
type StagedSource struct {
	LocalPath  string
	Kind       string
	AuthSource string
}

// Fetcher downloads pure GitHub files or source archives (zero git clone) into an isolated staging directory.
type Fetcher interface {
	StageEntry(ctx context.Context, entry model.SourceEntry, cfg model.Config, stageDir string) (StagedSource, error)
}

// AutoTokenResolver checks GITHUB_TOKEN -> GH_TOKEN -> optional `gh auth token` -> anonymous.
type AutoTokenResolver struct {
	GHCommand    string
	ProbeTimeout time.Duration
}

// NewAutoTokenResolver returns the default zero-storage credential probe.
func NewAutoTokenResolver() *AutoTokenResolver {
	return &AutoTokenResolver{
		GHCommand:    "gh",
		ProbeTimeout: defaultGHAuthProbeTimeout,
	}
}

// Resolve inspects environment tokens first, then optionally queries local `gh auth token`.
// If `gh` is absent or not logged in, it returns anonymous without error so public repos always work.
func (r *AutoTokenResolver) Resolve(ctx context.Context) TokenInfo {
	if tok := strings.TrimSpace(os.Getenv("GITHUB_TOKEN")); tok != "" {
		return TokenInfo{Token: tok, Source: AuthSourceEnvGitHubToken}
	}
	if tok := strings.TrimSpace(os.Getenv("GH_TOKEN")); tok != "" {
		return TokenInfo{Token: tok, Source: AuthSourceEnvGHToken}
	}
	ghBin := strings.TrimSpace(r.GHCommand)
	if ghBin == "" {
		ghBin = "gh"
	}
	if _, err := exec.LookPath(ghBin); err != nil {
		return TokenInfo{Source: AuthSourceAnonymous}
	}
	probeTimeout := r.ProbeTimeout
	if probeTimeout <= 0 {
		probeTimeout = defaultGHAuthProbeTimeout
	}
	probeCtx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	cmd := exec.CommandContext(probeCtx, ghBin, "auth", "token")
	cmd.Env = append(os.Environ(), "GH_NO_UPDATE_NOTIFIER=1", "GH_PROMPT_DISABLED=1")
	out, err := cmd.Output()
	if err != nil {
		return TokenInfo{Source: AuthSourceAnonymous}
	}
	if tok := strings.TrimSpace(string(out)); tok != "" {
		return TokenInfo{Token: tok, Source: AuthSourceGHCLI}
	}
	return TokenInfo{Source: AuthSourceAnonymous}
}

// HTTPFetcher implements pure-Go HTTP download of GitHub raw files and zipball archives
// with per-session zipball caching for multiple subpaths from the same (repo, ref).
type HTTPFetcher struct {
	Resolver TokenResolver
	mu       sync.Mutex
	zipCache map[string][]byte
}

// NewHTTPFetcher constructs a zero-git HTTP GitHub pure-source fetcher.
func NewHTTPFetcher(resolver TokenResolver) *HTTPFetcher {
	if resolver == nil {
		resolver = NewAutoTokenResolver()
	}
	return &HTTPFetcher{
		Resolver: resolver,
		zipCache: make(map[string][]byte),
	}
}

// StageEntry downloads a single GitHub file or extracts a repo/subpath zipball into stageDir.
func (f *HTTPFetcher) StageEntry(ctx context.Context, entry model.SourceEntry, cfg model.Config, stageDir string) (StagedSource, error) {
	if entry.SourceType != model.SourceTypeGitHub {
		return StagedSource{}, exitcode.Validation(fmt.Sprintf("条目 %q 不是 GitHub 源", entry.ID))
	}
	tok := f.Resolver.Resolve(ctx)
	switch entry.Kind {
	case model.EntryKindFile:
		return f.stageSingleFile(ctx, entry, cfg, stageDir, tok)
	case model.EntryKindDir:
		return f.stageArchiveDir(ctx, entry, cfg, stageDir, tok)
	default:
		return StagedSource{}, exitcode.Validation(fmt.Sprintf("不支持的 GitHub 条目类型 %q", entry.Kind))
	}
}

func (f *HTTPFetcher) stageSingleFile(
	ctx context.Context,
	entry model.SourceEntry,
	cfg model.Config,
	stageDir string,
	tok TokenInfo,
) (StagedSource, error) {
	owner, repo, err := model.ValidateGitHubRepo(entry.Repo)
	if err != nil {
		return StagedSource{}, err
	}
	subPath, err := model.ValidateGitHubSubPath(entry.SubPath, false)
	if err != nil {
		return StagedSource{}, err
	}

	reqURL := buildContentsURL(cfg.GitHubAPIBase, owner, repo, subPath, entry.Ref)
	body, contentType, err := f.doGetBytes(ctx, reqURL, "application/vnd.github.raw", tok, cfg, entry)
	if err != nil {
		return StagedSource{}, err
	}
	if looksLikeDirectoryJSON(contentType, body) {
		return StagedSource{}, exitcode.SourceErr(
			"SOURCE_INVALID",
			fmt.Sprintf("GitHub 条目 %q（%s/%s）登记为 file，但远端目标是一个目录；请改用 --kind dir", entry.ID, entry.Repo, subPath),
			nil,
		).WithDetail("repo", entry.Repo).WithDetail("subPath", subPath)
	}

	if err := os.MkdirAll(stageDir, 0o755); err != nil {
		return StagedSource{}, exitcode.InternalErr("创建临时暂存目录失败", err)
	}
	fileName := path.Base(subPath)
	localPath := filepath.Join(stageDir, fileName)
	if err := os.WriteFile(localPath, body, 0o644); err != nil {
		return StagedSource{}, exitcode.InternalErr("写入暂存文件失败", err)
	}
	return StagedSource{LocalPath: localPath, Kind: model.EntryKindFile, AuthSource: tok.Source}, nil
}

func (f *HTTPFetcher) stageArchiveDir(
	ctx context.Context,
	entry model.SourceEntry,
	cfg model.Config,
	stageDir string,
	tok TokenInfo,
) (StagedSource, error) {
	owner, repo, err := model.ValidateGitHubRepo(entry.Repo)
	if err != nil {
		return StagedSource{}, err
	}
	subPath, err := model.ValidateGitHubSubPath(entry.SubPath, true)
	if err != nil {
		return StagedSource{}, err
	}

	zipBytes, err := f.fetchZipballCached(ctx, owner, repo, entry.Ref, tok, cfg, entry)
	if err != nil {
		return StagedSource{}, err
	}
	contentDir := filepath.Join(stageDir, "content")
	if err := extractZipSubpath(zipBytes, subPath, contentDir, cfg, entry); err != nil {
		return StagedSource{}, err
	}
	return StagedSource{LocalPath: contentDir, Kind: model.EntryKindDir, AuthSource: tok.Source}, nil
}

func (f *HTTPFetcher) fetchZipballCached(
	ctx context.Context,
	owner, repo, ref string,
	tok TokenInfo,
	cfg model.Config,
	entry model.SourceEntry,
) ([]byte, error) {
	cacheKey := strings.TrimRight(cfg.GitHubAPIBase, "/") + "|" + owner + "/" + repo + "@" + ref + "|" + tok.Source
	f.mu.Lock()
	if cached, ok := f.zipCache[cacheKey]; ok {
		f.mu.Unlock()
		return cached, nil
	}
	f.mu.Unlock()

	reqURL := buildZipballURL(cfg.GitHubAPIBase, owner, repo, ref)
	data, _, err := f.doGetBytes(ctx, reqURL, "application/vnd.github+json", tok, cfg, entry)
	if err != nil {
		return nil, err
	}

	f.mu.Lock()
	if f.zipCache == nil {
		f.zipCache = make(map[string][]byte)
	}
	f.zipCache[cacheKey] = data
	f.mu.Unlock()
	return data, nil
}

func (f *HTTPFetcher) doGetBytes(
	ctx context.Context,
	rawURL, accept string,
	tok TokenInfo,
	cfg model.Config,
	entry model.SourceEntry,
) ([]byte, string, error) {
	timeout := time.Duration(cfg.GitHubTimeoutMs) * time.Millisecond
	if timeout <= 0 {
		timeout = time.Duration(model.DefaultGitHubTimeoutMs) * time.Millisecond
	}
	maxBytes := cfg.MaxDownloadBytes
	if maxBytes <= 0 {
		maxBytes = model.DefaultMaxDownloadBytes
	}

	client := &http.Client{
		Timeout: timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return fmt.Errorf("HTTP 重定向次数过多")
			}
			// Never leak Authorization header across hosts (e.g. api.github.com -> codeload.github.com).
			if len(via) > 0 && !strings.EqualFold(req.URL.Host, via[0].URL.Host) {
				req.Header.Del("Authorization")
			}
			return nil
		},
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, "", exitcode.SourceErr("GITHUB_FETCH_FAILED", fmt.Sprintf("构造 GitHub 请求失败：%v", err), err)
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("User-Agent", userAgentHeader())
	req.Header.Set("X-GitHub-Api-Version", githubAPIVersion)
	if tok.Token != "" {
		req.Header.Set("Authorization", "Bearer "+tok.Token)
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil, "", exitcode.SourceErr(
			"GITHUB_FETCH_FAILED",
			fmt.Sprintf("下载 GitHub 源 %q 失败：%v", entry.Repo, err),
			err,
		).WithDetail("repo", entry.Repo)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, "", classifyGitHubHTTPStatus(resp, entry, tok)
	}

	limited := io.LimitReader(resp.Body, maxBytes+1)
	data, err := io.ReadAll(limited)
	if err != nil {
		return nil, "", exitcode.SourceErr("GITHUB_FETCH_FAILED", fmt.Sprintf("读取 GitHub 响应流失败：%v", err), err)
	}
	if int64(len(data)) > maxBytes {
		return nil, "", exitcode.SourceErr(
			"SOURCE_LIMIT_EXCEEDED",
			fmt.Sprintf("GitHub 源 %q 下载体积超过上限 %d 字节", entry.Repo, maxBytes),
			nil,
		).WithDetail("repo", entry.Repo).WithDetail("maxDownloadBytes", maxBytes)
	}
	return data, resp.Header.Get("Content-Type"), nil
}

func classifyGitHubHTTPStatus(resp *http.Response, entry model.SourceEntry, tok TokenInfo) error {
	switch resp.StatusCode {
	case http.StatusUnauthorized:
		return exitcode.SourceErr(
			"GITHUB_AUTH_FAILED",
			fmt.Sprintf("GitHub 凭据无效或已过期（来源：%s），请刷新 `gh auth login` 或检查令牌后重试", tok.Source),
			nil,
		).WithDetail("repo", entry.Repo).WithDetail("authSource", tok.Source)

	case http.StatusForbidden:
		if resp.Header.Get("X-RateLimit-Remaining") == "0" {
			hint := ""
			if tok.Token == "" {
				hint = "（当前为匿名访问；使用 `gh auth login` 登录后额度可显著提升）"
			}
			return exitcode.SourceErr(
				"GITHUB_RATE_LIMITED",
				fmt.Sprintf("触发 GitHub 接口频次限制%s", hint),
				nil,
			).WithDetail("repo", entry.Repo).WithDetail("authSource", tok.Source)
		}
		return exitcode.SourceErr(
			"GITHUB_ACCESS_DENIED",
			fmt.Sprintf("无权访问 GitHub 仓库 %q（若是私有仓，请先登录本机 `gh` 或设置 GITHUB_TOKEN）", entry.Repo),
			nil,
		).WithDetail("repo", entry.Repo)

	case http.StatusNotFound:
		hint := ""
		if tok.Token == "" {
			hint = "（若是私有仓库，当前本机未检测到 `gh` 登录态或令牌，请先运行 `gh auth login` 或设置 GITHUB_TOKEN）"
		}
		return exitcode.NotFoundErr(
			"SOURCE_NOT_FOUND",
			fmt.Sprintf("GitHub 目标不存在或无权访问：%s（ref=%q subPath=%q）%s", entry.Repo, entry.Ref, entry.SubPath, hint),
		).WithDetail("repo", entry.Repo).WithDetail("ref", entry.Ref).WithDetail("subPath", entry.SubPath)

	default:
		return exitcode.SourceErr(
			"GITHUB_FETCH_FAILED",
			fmt.Sprintf("GitHub 返回异常状态码 %d（仓库：%s）", resp.StatusCode, entry.Repo),
			nil,
		).WithDetail("repo", entry.Repo).WithDetail("statusCode", resp.StatusCode)
	}
}

func buildContentsURL(apiBase, owner, repo, subPath, ref string) string {
	base := strings.TrimRight(strings.TrimSpace(apiBase), "/")
	segs := strings.Split(subPath, "/")
	escaped := make([]string, len(segs))
	for i, s := range segs {
		escaped[i] = url.PathEscape(s)
	}
	u := fmt.Sprintf("%s/repos/%s/%s/contents/%s", base, url.PathEscape(owner), url.PathEscape(repo), strings.Join(escaped, "/"))
	if ref != "" {
		u += "?ref=" + url.QueryEscape(ref)
	}
	return u
}

func buildZipballURL(apiBase, owner, repo, ref string) string {
	base := strings.TrimRight(strings.TrimSpace(apiBase), "/")
	u := fmt.Sprintf("%s/repos/%s/%s/zipball", base, url.PathEscape(owner), url.PathEscape(repo))
	if ref != "" {
		u += "/" + url.PathEscape(ref)
	}
	return u
}

func looksLikeDirectoryJSON(contentType string, body []byte) bool {
	if !strings.Contains(strings.ToLower(contentType), "application/json") {
		return false
	}
	trimmed := bytes.TrimSpace(body)
	return len(trimmed) > 0 && trimmed[0] == '['
}
