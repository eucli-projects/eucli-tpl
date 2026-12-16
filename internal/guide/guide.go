package guide

import (
	"fmt"
	"strings"

	euclitpl "eucli-tpl"
	"eucli-tpl/internal/exitcode"
)

// Topic describes one embedded documentation guide entry.
type Topic struct {
	Name    string `json:"name"`
	Title   string `json:"title"`
	Summary string `json:"summary"`
	When    string `json:"when"`
	Path    string `json:"-"`
}

var catalog = []Topic{
	{
		Name:    "overview",
		Title:   "体系概览与平级双源指针心智",
		Summary: "讲清 etpl 的定位：平级零嵌套预设、只记本地或 GitHub 指针不囤副本与边界红线",
		When:    "首次接触 etpl 或建立核心心智模型时",
		Path:    "docs/overview.md",
	},
	{
		Name:    "presets",
		Title:   "双源预设编排与安全写入",
		Summary: "单预设混配多条本地路径与 GitHub 入口、命令行/JSON 写入、排除规则与乐观锁",
		When:    "登记模板预设、添加多源条目或批量导入 JSON 清单时",
		Path:    "docs/presets.md",
	},
	{
		Name:    "github",
		Title:   "GitHub 免克隆纯净下载与自动鉴权",
		Summary: "零 git clone、单文件直下与源码归档子目录提取、环境变量/gh 凭据自动探测与公开/私有仓边界",
		When:    "配置 GitHub 公开或私有模板源、排查鉴权或路径问题时",
		Path:    "docs/github.md",
	},
	{
		Name:    "safety",
		Title:   "两阶段安全预检与零覆盖契约",
		Summary: "隔离暂存区、全量防冲突严检、符号链接与 Zip-Slip 拦截、默认零覆盖与失败零写入",
		When:    "理解安全边界或排查冲突拦截与限额报错时",
		Path:    "docs/safety.md",
	},
	{
		Name:    "usage",
		Title:   "顶层导读、检索、索引与语义退出码",
		Summary: "自定义顶层导读维护、跨源检索、派生 JSON 索引校验重建与自动化退出码映射",
		When:    "日常管理大量模板预设或接入自动化脚本时",
		Path:    "docs/usage.md",
	},
}

func List() []Topic {
	out := make([]Topic, len(catalog))
	copy(out, catalog)
	return out
}

func Read(name string) (Topic, string, error) {
	key := strings.ToLower(strings.TrimSpace(name))
	for _, t := range catalog {
		if t.Name == key {
			raw, err := euclitpl.DocsFS.ReadFile(t.Path)
			if err != nil {
				return Topic{}, "", exitcode.InternalErr(fmt.Sprintf("读取内嵌指南 %q 失败", key), err)
			}
			return t, cleanDocForCLI(string(raw)), nil
		}
	}
	names := make([]string, 0, len(catalog))
	for _, t := range catalog {
		names = append(names, t.Name)
	}
	return Topic{}, "", exitcode.NotFoundErr(
		"GUIDE_NOT_FOUND",
		fmt.Sprintf("指南主题 %q 不存在；可用主题：%s（或 all）", name, strings.Join(names, ", ")),
	)
}

func ReadAll() (string, error) {
	var b strings.Builder
	for i, t := range catalog {
		raw, err := euclitpl.DocsFS.ReadFile(t.Path)
		if err != nil {
			return "", exitcode.InternalErr(fmt.Sprintf("读取内嵌指南 %q 失败", t.Name), err)
		}
		if i > 0 {
			b.WriteString("\n\n---\n\n")
		}
		b.WriteString(strings.TrimSpace(cleanDocForCLI(string(raw))))
	}
	b.WriteByte('\n')
	return b.String(), nil
}

func cleanDocForCLI(raw string) string {
	trimmed := strings.TrimLeft(raw, "\r\n")
	if strings.HasPrefix(trimmed, "> 归属：") {
		if idx := strings.IndexByte(trimmed, '\n'); idx >= 0 {
			return strings.TrimLeft(trimmed[idx+1:], "\r\n")
		}
	}
	return raw
}
