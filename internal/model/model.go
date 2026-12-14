package model

import (
	"fmt"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"eucli-tpl/internal/exitcode"
)

const (
	SchemaVersion = 1

	DefaultMaxFiles      = 5000
	DefaultMaxTotalBytes = 100 * 1024 * 1024

	DataDirSubfolder = "etpl-data"
	DataDirEnvVar    = "ETPL_DATA_DIR"

	EntryKindFile = "file"
	EntryKindDir  = "dir"

	ConflictFail      = "fail"
	ConflictSkip      = "skip"
	ConflictOverwrite = "overwrite"
)

var (
	identifierPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$`)

	builtinDefaultExcludes = []string{
		".git",
		".hg",
		".svn",
		".DS_Store",
		"Thumbs.db",
	}

	windowsReservedNames = map[string]struct{}{
		"CON": {}, "PRN": {}, "AUX": {}, "NUL": {},
		"COM1": {}, "COM2": {}, "COM3": {}, "COM4": {}, "COM5": {}, "COM6": {}, "COM7": {}, "COM8": {}, "COM9": {},
		"LPT1": {}, "LPT2": {}, "LPT3": {}, "LPT4": {}, "LPT5": {}, "LPT6": {}, "LPT7": {}, "LPT8": {}, "LPT9": {},
	}
)

// Config holds portable global runtime guards persisted in config.json.
type Config struct {
	SchemaVersion   int      `json:"schemaVersion"`
	Version         int64    `json:"version"`
	UpdatedAt       string   `json:"updatedAt,omitempty"`
	MaxFiles        int      `json:"maxFiles"`
	MaxTotalBytes   int64    `json:"maxTotalBytes"`
	DefaultExcludes []string `json:"defaultExcludes"`
}

func DefaultConfig() Config {
	return Config{
		SchemaVersion:   SchemaVersion,
		Version:         0,
		MaxFiles:        DefaultMaxFiles,
		MaxTotalBytes:   DefaultMaxTotalBytes,
		DefaultExcludes: append([]string(nil), builtinDefaultExcludes...),
	}
}

func (c Config) Validate() error {
	if c.MaxFiles <= 0 {
		return exitcode.Validation("maxFiles 必须大于 0")
	}
	if c.MaxTotalBytes <= 0 {
		return exitcode.Validation("maxTotalBytes 必须大于 0")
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

// SourceEntry is a pointer to a real template file or directory on disk (never copies content).
type SourceEntry struct {
	ID                 string   `json:"id,omitempty"`
	Kind               string   `json:"kind"`
	Source             string   `json:"source"`
	Dest               string   `json:"dest,omitempty"`
	Exclude            []string `json:"exclude,omitempty"`
	UseDefaultExcludes *bool    `json:"useDefaultExcludes,omitempty"`
}

func (e SourceEntry) ShouldUseDefaultExcludes() bool {
	if e.UseDefaultExcludes == nil {
		return true
	}
	return *e.UseDefaultExcludes
}

// Preset defines a named template materialization recipe.
type Preset struct {
	Name        string        `json:"name"`
	Description string        `json:"description,omitempty"`
	Tags        []string      `json:"tags,omitempty"`
	Includes    []string      `json:"includes,omitempty"`
	Entries     []SourceEntry `json:"entries,omitempty"`
	Version     int64         `json:"version"`
	UpdatedAt   string        `json:"updatedAt,omitempty"`
}

func ValidateIdentifier(kind, id string) error {
	if !identifierPattern.MatchString(id) {
		return exitcode.Validation(fmt.Sprintf("%s 标识 %q 非法：仅允许字母、数字、点、下划线、短横线，且以字母或数字开头（1-64 字符）", kind, id))
	}
	return nil
}

func ValidateConflictPolicy(raw string) (string, error) {
	p := strings.ToLower(strings.TrimSpace(raw))
	if p == "" {
		return ConflictFail, nil
	}
	switch p {
	case ConflictFail, ConflictSkip, ConflictOverwrite:
		return p, nil
	default:
		return "", exitcode.InvalidArg(fmt.Sprintf("不支持的 --on-conflict 策略 %q（可选：fail / skip / overwrite）", raw))
	}
}

// NormalizeDestPath validates that a relative destination path is safe and cannot escape targetDir.
// Returns a clean forward-slash relative path (or "." when allowDot is true and input is empty or ".").
func NormalizeDestPath(raw string, allowDot bool) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "." {
		if allowDot {
			return ".", nil
		}
		return "", exitcode.Validation("文件条目的 dest 不能为空或 '.'")
	}
	if strings.ContainsRune(trimmed, 0) {
		return "", exitcode.Validation("dest 路径包含非法空字符")
	}
	if filepath.IsAbs(trimmed) || strings.HasPrefix(trimmed, "/") || strings.HasPrefix(trimmed, `\`) {
		return "", exitcode.Validation(fmt.Sprintf("dest 必须为相对路径，禁止绝对路径：%q", raw))
	}
	if len(trimmed) >= 2 && trimmed[1] == ':' {
		return "", exitcode.Validation(fmt.Sprintf("dest 必须为相对路径，禁止携带盘符：%q", raw))
	}

	slashed := strings.ReplaceAll(trimmed, `\`, "/")
	segments := strings.Split(slashed, "/")
	cleanSegs := make([]string, 0, len(segments))
	for _, seg := range segments {
		if seg == "" || seg == "." {
			continue
		}
		if seg == ".." {
			return "", exitcode.Validation(fmt.Sprintf("dest 路径禁止包含 '..' 越界穿越：%q", raw))
		}
		if err := validatePathSegment(seg); err != nil {
			return "", err
		}
		cleanSegs = append(cleanSegs, seg)
	}
	if len(cleanSegs) == 0 {
		if allowDot {
			return ".", nil
		}
		return "", exitcode.Validation(fmt.Sprintf("dest 路径 %q 解析为空", raw))
	}
	return strings.Join(cleanSegs, "/"), nil
}

func validatePathSegment(seg string) error {
	if strings.ContainsAny(seg, `<>:"|?*`) {
		return exitcode.Validation(fmt.Sprintf("目标路径段 %q 包含非法字符", seg))
	}
	base := seg
	if dot := strings.IndexByte(base, '.'); dot >= 0 {
		base = base[:dot]
	}
	if _, reserved := windowsReservedNames[strings.ToUpper(base)]; reserved {
		return exitcode.Validation(fmt.Sprintf("目标路径段 %q 为 Windows 保留设备名", seg))
	}
	return nil
}

func (e SourceEntry) Validate() error {
	if e.ID != "" {
		if err := ValidateIdentifier("条目 ID", e.ID); err != nil {
			return err
		}
	}
	if strings.TrimSpace(e.Source) == "" {
		return exitcode.Validation("模板条目必须指定 source 源路径")
	}
	if !filepath.IsAbs(e.Source) {
		return exitcode.Validation(fmt.Sprintf("模板条目的 source 必须为绝对路径：%q", e.Source))
	}
	switch e.Kind {
	case EntryKindFile:
		if strings.TrimSpace(e.Dest) != "" {
			if _, err := NormalizeDestPath(e.Dest, false); err != nil {
				return err
			}
		}
		if len(e.Exclude) > 0 {
			return exitcode.Validation("file 类型条目不允许配置 exclude（仅 dir 类型支持排除规则）")
		}
	case EntryKindDir:
		if _, err := NormalizeDestPath(e.Dest, true); err != nil {
			return err
		}
		for _, pat := range e.Exclude {
			if strings.TrimSpace(pat) == "" {
				return exitcode.Validation("exclude 不能包含空白模式")
			}
			if _, err := path.Match(pat, "sample"); err != nil {
				return exitcode.Validation(fmt.Sprintf("exclude 模式 %q 非法：%v", pat, err))
			}
		}
	default:
		return exitcode.Validation(fmt.Sprintf("不支持的条目类型 %q（仅支持 file 或 dir）", e.Kind))
	}
	return nil
}

func (p Preset) Validate() error {
	if err := ValidateIdentifier("预设", p.Name); err != nil {
		return err
	}
	if len(p.Includes) == 0 && len(p.Entries) == 0 {
		return exitcode.Validation("预设至少需要包含一个 includes 引用或一个 entries 模板指针")
	}
	for _, inc := range p.Includes {
		if err := ValidateIdentifier("引用预设", inc); err != nil {
			return err
		}
		if inc == p.Name {
			return exitcode.Validation(fmt.Sprintf("预设 %q 不能直接引用自身", p.Name))
		}
	}
	seenIDs := make(map[string]struct{}, len(p.Entries))
	for i, ent := range p.Entries {
		if err := ent.Validate(); err != nil {
			return exitcode.Validation(fmt.Sprintf("第 %d 个模板条目非法：%s", i+1, err.Error()))
		}
		if ent.ID != "" {
			if _, dup := seenIDs[ent.ID]; dup {
				return exitcode.Validation(fmt.Sprintf("预设 %q 中存在重复的条目 ID %q", p.Name, ent.ID))
			}
			seenIDs[ent.ID] = struct{}{}
		}
	}
	return nil
}
