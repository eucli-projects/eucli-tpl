package model

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"eucli-tpl/internal/exitcode"
)

const (
	SchemaVersion = 2

	DefaultMaxFiles         = 5000
	DefaultMaxTotalBytes    = 100 * 1024 * 1024
	DefaultMaxDownloadBytes = 100 * 1024 * 1024
	DefaultGitHubAPIBase    = "https://api.github.com"
	DefaultGitHubTimeoutMs  = 60000

	DataDirSubfolder = "etpl-data"
	DataDirEnvVar    = "ETPL_DATA_DIR"

	SourceTypeLocal  = "local"
	SourceTypeGitHub = "github"

	EntryKindFile = "file"
	EntryKindDir  = "dir"

	ConflictFail      = "fail"
	ConflictSkip      = "skip"
	ConflictOverwrite = "overwrite"
)

var (
	identifierPattern  = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$`)
	githubOwnerPattern = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,38})$`)
	githubRepoPattern  = regexp.MustCompile(`^[A-Za-z0-9._-]{1,100}$`)

	builtinDefaultExcludes = []string{
		".git",
		".hg",
		".svn",
		".DS_Store",
		"Thumbs.db",
	}

	windowsReservedNames = map[string]struct{}{
		"CON": {}, "PRN": {}, "AUX": {}, "NUL": {},
		"CONIN$": {}, "CONOUT$": {}, "CLOCK$": {},
		"COM1": {}, "COM2": {}, "COM3": {}, "COM4": {}, "COM5": {}, "COM6": {}, "COM7": {}, "COM8": {}, "COM9": {},
		"LPT1": {}, "LPT2": {}, "LPT3": {}, "LPT4": {}, "LPT5": {}, "LPT6": {}, "LPT7": {}, "LPT8": {}, "LPT9": {},
	}
)

// DecodeStrictJSON validates UTF-8, rejects top-level null, disallows unknown fields,
// and rejects trailing non-whitespace tokens.
func DecodeStrictJSON(raw []byte, dst any) error {
	if !utf8.Valid(raw) {
		return fmt.Errorf("输入包含非法 UTF-8 字节序列")
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return fmt.Errorf("JSON 内容为空")
	}
	if bytes.Equal(trimmed, []byte("null")) {
		return fmt.Errorf("JSON 顶层不能为 null")
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return fmt.Errorf("JSON 尾部存在多余数据")
	}
	return nil
}

// Config holds portable global runtime guards persisted in config.json.
type Config struct {
	SchemaVersion    int      `json:"schemaVersion"`
	Version          int64    `json:"version"`
	UpdatedAt        string   `json:"updatedAt,omitempty"`
	MaxFiles         int      `json:"maxFiles"`
	MaxTotalBytes    int64    `json:"maxTotalBytes"`
	MaxDownloadBytes int64    `json:"maxDownloadBytes"`
	GitHubAPIBase    string   `json:"githubApiBase"`
	GitHubTimeoutMs  int      `json:"githubTimeoutMs"`
	DefaultExcludes  []string `json:"defaultExcludes"`
}

func DefaultConfig() Config {
	return Config{
		SchemaVersion:    SchemaVersion,
		Version:          0,
		MaxFiles:         DefaultMaxFiles,
		MaxTotalBytes:    DefaultMaxTotalBytes,
		MaxDownloadBytes: DefaultMaxDownloadBytes,
		GitHubAPIBase:    DefaultGitHubAPIBase,
		GitHubTimeoutMs:  DefaultGitHubTimeoutMs,
		DefaultExcludes:  append([]string(nil), builtinDefaultExcludes...),
	}
}

func (c Config) Validate() error {
	if c.SchemaVersion != 0 && c.SchemaVersion != SchemaVersion {
		return exitcode.ConfigErr("CONFIG_INVALID", fmt.Sprintf("不支持的配置 schemaVersion %d（期望 %d）", c.SchemaVersion, SchemaVersion), nil)
	}
	if c.MaxFiles <= 0 {
		return exitcode.Validation("maxFiles 必须大于 0")
	}
	if c.MaxTotalBytes <= 0 {
		return exitcode.Validation("maxTotalBytes 必须大于 0")
	}
	if c.MaxDownloadBytes <= 0 {
		return exitcode.Validation("maxDownloadBytes 必须大于 0")
	}
	if c.GitHubTimeoutMs <= 0 {
		return exitcode.Validation("githubTimeoutMs 必须大于 0")
	}
	u, err := url.Parse(strings.TrimSpace(c.GitHubAPIBase))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || strings.TrimSpace(u.Host) == "" {
		return exitcode.Validation(fmt.Sprintf("githubApiBase %q 必须为合法 http/https 地址", c.GitHubAPIBase))
	}
	for _, pat := range c.DefaultExcludes {
		if strings.TrimSpace(pat) == "" {
			return exitcode.Validation("defaultExcludes 不能包含空白模式")
		}
		if _, err := path.Match(pat, "sample"); err != nil {
			return exitcode.Validation(fmt.Sprintf("defaultExcludes 模式 %q 非法：%v", pat, err))
		}
	}
	return nil
}

// SourceEntry is a pointer to either a local template file/dir or a GitHub pure-code source.
type SourceEntry struct {
	ID                 string   `json:"id,omitempty"`
	SourceType         string   `json:"sourceType"` // "local" | "github"
	Kind               string   `json:"kind"`       // "file" | "dir"
	Dest               string   `json:"dest,omitempty"`
	Exclude            []string `json:"exclude,omitempty"`
	UseDefaultExcludes *bool    `json:"useDefaultExcludes,omitempty"`

	// Local pointer field (SourceType == "local")
	Source string `json:"source,omitempty"`

	// GitHub pure-code pointer fields (SourceType == "github")
	Repo    string `json:"repo,omitempty"`    // owner/repo
	Ref     string `json:"ref,omitempty"`     // optional branch, tag, or commit SHA
	SubPath string `json:"subPath,omitempty"` // required for file, optional for dir
}

func (e SourceEntry) ShouldUseDefaultExcludes() bool {
	if e.UseDefaultExcludes == nil {
		return true
	}
	return *e.UseDefaultExcludes
}

// Preset is a completely flat, independent collection of local and/or GitHub source pointers.
type Preset struct {
	SchemaVersion int           `json:"schemaVersion"`
	Name          string        `json:"name"`
	Description   string        `json:"description,omitempty"`
	Tags          []string      `json:"tags,omitempty"`
	Entries       []SourceEntry `json:"entries"`
	Version       int64         `json:"version"`
	CreatedAt     string        `json:"createdAt,omitempty"`
	UpdatedAt     string        `json:"updatedAt,omitempty"`
}

// Portal is the curated user-maintained top-level directory document.
type Portal struct {
	SchemaVersion int    `json:"schemaVersion"`
	Version       int64  `json:"version"`
	Content       string `json:"content"`
	UpdatedAt     string `json:"updatedAt,omitempty"`
}

// IndexEntry is a lightweight derived summary of one preset in index.json.
type IndexEntry struct {
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	Tags        []string `json:"tags,omitempty"`
	Version     int64    `json:"version"`
	LocalCount  int      `json:"localCount"`
	GitHubCount int      `json:"githubCount"`
	Repos       []string `json:"repos,omitempty"`
	UpdatedAt   string   `json:"updatedAt,omitempty"`
}

// Index is the derived JSON index auto-synced on every write and rebuildable anytime.
type Index struct {
	SchemaVersion int          `json:"schemaVersion"`
	GeneratedAt   string       `json:"generatedAt"`
	Entries       []IndexEntry `json:"entries"`
}

func ValidateIdentifier(kindLabel, raw string) error {
	if !identifierPattern.MatchString(raw) {
		return exitcode.Validation(fmt.Sprintf("%s %q 非法：仅允许字母/数字开头，包含字母、数字、点、下划线或连字符，长度 1..64", kindLabel, raw))
	}
	return nil
}

func ValidateConflictPolicy(raw string) (string, error) {
	v := strings.ToLower(strings.TrimSpace(raw))
	if v == "" {
		return ConflictFail, nil
	}
	switch v {
	case ConflictFail, ConflictSkip, ConflictOverwrite:
		return v, nil
	default:
		return "", exitcode.InvalidArg(fmt.Sprintf("非法冲突策略 %q（仅支持 fail / skip / overwrite）", raw))
	}
}

// ValidateGitHubRepo validates strict "owner/repo" syntax (no scheme, no query, no traversal).
func ValidateGitHubRepo(raw string) (string, string, error) {
	trimmed := strings.TrimSpace(raw)
	parts := strings.Split(trimmed, "/")
	if len(parts) != 2 {
		return "", "", exitcode.Validation(fmt.Sprintf("GitHub 仓库标识 %q 非法：必须为 owner/repo 格式", raw))
	}
	owner, repo := parts[0], parts[1]
	if !githubOwnerPattern.MatchString(owner) {
		return "", "", exitcode.Validation(fmt.Sprintf("GitHub 仓库 owner %q 非法", owner))
	}
	if !githubRepoPattern.MatchString(repo) || repo == "." || repo == ".." || strings.HasSuffix(repo, ".git") {
		return "", "", exitcode.Validation(fmt.Sprintf("GitHub 仓库名 %q 非法（请去掉 .git 后缀且不得包含特殊字符）", repo))
	}
	return owner, repo, nil
}

// ValidateGitHubRef checks branch/tag/commit string safety.
func ValidateGitHubRef(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	if strings.ContainsAny(trimmed, " \t\r\n?#\\") || strings.Contains(trimmed, "..") || strings.HasPrefix(trimmed, "/") || strings.HasSuffix(trimmed, "/") || strings.HasPrefix(trimmed, "-") {
		return "", exitcode.Validation(fmt.Sprintf("GitHub ref %q 包含非法字符或路径片段", raw))
	}
	return trimmed, nil
}

// ValidateGitHubSubPath validates a clean relative POSIX path inside a GitHub repo.
func ValidateGitHubSubPath(raw string, allowEmpty bool) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		if allowEmpty {
			return "", nil
		}
		return "", exitcode.Validation("GitHub 单文件条目必须指定 --subpath（仓库内相对路径）")
	}
	if strings.Contains(trimmed, "\\") {
		return "", exitcode.Validation(fmt.Sprintf("GitHub subPath %q 必须使用正斜杠 '/' 分隔", raw))
	}
	if strings.HasPrefix(trimmed, "/") {
		return "", exitcode.Validation(fmt.Sprintf("GitHub subPath %q 不能以 '/' 开头", raw))
	}
	parts := strings.Split(trimmed, "/")
	var clean []string
	for _, seg := range parts {
		if seg == "" || seg == "." || seg == ".." {
			return "", exitcode.Validation(fmt.Sprintf("GitHub subPath %q 包含非法路径段 %q", raw, seg))
		}
		clean = append(clean, seg)
	}
	return strings.Join(clean, "/"), nil
}

// ValidateRelPath validates a destination relative path inside targetDir.
func ValidateRelPath(raw string, allowDot bool) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		if allowDot {
			return ".", nil
		}
		return "", exitcode.Validation("目标相对路径不能为空")
	}
	if trimmed == "." {
		if allowDot {
			return ".", nil
		}
		return "", exitcode.Validation("文件条目的 dest 不能为 '.'")
	}
	if filepath.IsAbs(trimmed) || strings.HasPrefix(trimmed, "/") || strings.HasPrefix(trimmed, "\\") || strings.Contains(trimmed, ":") {
		return "", exitcode.Validation(fmt.Sprintf("目标路径 %q 必须为相对路径且不得含盘符", raw))
	}
	normalized := strings.ReplaceAll(trimmed, "\\", "/")
	parts := strings.Split(normalized, "/")
	var clean []string
	for _, seg := range parts {
		if seg == "" || seg == "." || seg == ".." {
			return "", exitcode.Validation(fmt.Sprintf("目标路径 %q 包含非法路径段 %q", raw, seg))
		}
		if err := ValidatePathSegment(seg); err != nil {
			return "", err
		}
		clean = append(clean, seg)
	}
	return strings.Join(clean, "/"), nil
}

// NormalizeDestPath is an alias for ValidateRelPath used by the materialization engine.
func NormalizeDestPath(raw string, allowDot bool) (string, error) {
	return ValidateRelPath(raw, allowDot)
}

// ValidatePathSegment rejects Windows reserved device names, trailing dots/spaces, and control chars.
func ValidatePathSegment(seg string) error {
	if seg == "" || seg == "." || seg == ".." {
		return exitcode.Validation(fmt.Sprintf("非法路径段 %q", seg))
	}
	if strings.HasSuffix(seg, " ") || strings.HasSuffix(seg, ".") {
		return exitcode.Validation(fmt.Sprintf("路径段 %q 不能以空格或点号结尾", seg))
	}
	for _, r := range seg {
		if r < 32 || strings.ContainsRune(`<>:"/\|?*`, r) {
			return exitcode.Validation(fmt.Sprintf("路径段 %q 包含非法字符", seg))
		}
	}
	base := seg
	if dot := strings.IndexByte(seg, '.'); dot >= 0 {
		base = seg[:dot]
	}
	if _, reserved := windowsReservedNames[strings.ToUpper(base)]; reserved {
		return exitcode.Validation(fmt.Sprintf("路径段 %q 命中 Windows 保留设备名", seg))
	}
	return nil
}

// NormalizeTags deduplicates, trims, and sorts tags.
func NormalizeTags(tags []string) []string {
	if len(tags) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(tags))
	out := make([]string, 0, len(tags))
	for _, t := range tags {
		trimmed := strings.TrimSpace(t)
		if trimmed == "" {
			continue
		}
		if _, exists := seen[trimmed]; exists {
			continue
		}
		seen[trimmed] = struct{}{}
		out = append(out, trimmed)
	}
	sort.Strings(out)
	if len(out) == 0 {
		return nil
	}
	return out
}

// ValidateAndNormalize validates one SourceEntry (either local or github) and normalizes defaults.
func (e *SourceEntry) ValidateAndNormalize(idx int) error {
	if strings.TrimSpace(e.ID) == "" {
		e.ID = fmt.Sprintf("entry-%d", idx+1)
	}
	if err := ValidateIdentifier("条目 ID", e.ID); err != nil {
		return err
	}

	e.SourceType = strings.ToLower(strings.TrimSpace(e.SourceType))
	if e.SourceType == "" {
		if strings.TrimSpace(e.Repo) != "" {
			e.SourceType = SourceTypeGitHub
		} else {
			e.SourceType = SourceTypeLocal
		}
	}

	e.Kind = strings.ToLower(strings.TrimSpace(e.Kind))
	if e.Kind != EntryKindFile && e.Kind != EntryKindDir {
		return exitcode.Validation(fmt.Sprintf("条目 %q 的 kind %q 非法（仅支持 file 或 dir）", e.ID, e.Kind))
	}

	for _, pat := range e.Exclude {
		if strings.TrimSpace(pat) == "" {
			return exitcode.Validation(fmt.Sprintf("条目 %q 的 exclude 包含空白模式", e.ID))
		}
		if _, err := path.Match(pat, "sample"); err != nil {
			return exitcode.Validation(fmt.Sprintf("条目 %q 的 exclude 模式 %q 非法：%v", e.ID, pat, err))
		}
	}

	switch e.SourceType {
	case SourceTypeLocal:
		if err := e.validateLocalEntry(); err != nil {
			return err
		}
	case SourceTypeGitHub:
		if err := e.validateGitHubEntry(); err != nil {
			return err
		}
	default:
		return exitcode.Validation(fmt.Sprintf("条目 %q 的 sourceType %q 非法（仅支持 local 或 github）", e.ID, e.SourceType))
	}

	normDest, err := ValidateRelPath(e.Dest, e.Kind == EntryKindDir)
	if err != nil {
		return err
	}
	e.Dest = normDest
	return nil
}

func (e *SourceEntry) validateLocalEntry() error {
	if strings.TrimSpace(e.Repo) != "" || strings.TrimSpace(e.Ref) != "" || strings.TrimSpace(e.SubPath) != "" {
		return exitcode.Validation(fmt.Sprintf("本地条目 %q 不能设置 GitHub 字段（repo/ref/subPath）", e.ID))
	}
	src := strings.TrimSpace(e.Source)
	if src == "" {
		return exitcode.Validation(fmt.Sprintf("本地条目 %q 缺少 source 路径", e.ID))
	}
	abs, err := filepath.Abs(src)
	if err != nil {
		return exitcode.Validation(fmt.Sprintf("本地条目 %q 的 source %q 无法解析：%v", e.ID, src, err))
	}
	e.Source = filepath.Clean(abs)
	if strings.TrimSpace(e.Dest) == "" {
		if e.Kind == EntryKindFile {
			e.Dest = filepath.Base(e.Source)
		} else {
			e.Dest = "."
		}
	}
	return nil
}

func (e *SourceEntry) validateGitHubEntry() error {
	if strings.TrimSpace(e.Source) != "" {
		return exitcode.Validation(fmt.Sprintf("GitHub 条目 %q 不能设置本地 source 路径", e.ID))
	}
	owner, repo, err := ValidateGitHubRepo(e.Repo)
	if err != nil {
		return err
	}
	e.Repo = owner + "/" + repo
	ref, err := ValidateGitHubRef(e.Ref)
	if err != nil {
		return err
	}
	e.Ref = ref
	sub, err := ValidateGitHubSubPath(e.SubPath, e.Kind == EntryKindDir)
	if err != nil {
		return err
	}
	e.SubPath = sub
	if strings.TrimSpace(e.Dest) == "" {
		if e.Kind == EntryKindFile {
			e.Dest = path.Base(e.SubPath)
		} else {
			e.Dest = "."
		}
	}
	return nil
}

// ValidateAndNormalize validates a flat independent Preset.
func (p *Preset) ValidateAndNormalize() error {
	if err := ValidateIdentifier("预设名", p.Name); err != nil {
		return err
	}
	if len(p.Entries) == 0 {
		return exitcode.Validation(fmt.Sprintf("预设 %q 必须至少包含一条源条目（local 或 github）", p.Name))
	}
	p.SchemaVersion = SchemaVersion
	p.Tags = NormalizeTags(p.Tags)
	seenIDs := make(map[string]struct{}, len(p.Entries))
	for i := range p.Entries {
		if err := p.Entries[i].ValidateAndNormalize(i); err != nil {
			return err
		}
		if _, dup := seenIDs[p.Entries[i].ID]; dup {
			return exitcode.Validation(fmt.Sprintf("预设 %q 包含重复条目 ID %q", p.Name, p.Entries[i].ID))
		}
		seenIDs[p.Entries[i].ID] = struct{}{}
	}
	return nil
}
