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
		Title:   "体系概览与指针事实源心智",
		Summary: "讲清 etpl 是什么、为什么只记路径指针不囤副本以及职责边界",
		When:    "首次接触 etpl 或理解单事实源设计理念时",
		Path:    "docs/overview.md",
	},
	{
		Name:    "presets",
		Title:   "预设编排与排除规则",
		Summary: "单文件/目录树指针映射、dest 相对落点、includes 组合与默认排除规则",
		When:    "设计多源组合模板或排查预设校验错误时",
		Path:    "docs/presets.md",
	},
	{
		Name:    "safety",
		Title:   "两阶段安全预检与零覆盖契约",
		Summary: "写前全量预检、三种冲突策略（默认 fail）、防竞态写入与体量护栏",
		When:    "在已有项目目录初始化模板或排查冲突拦截报错时必读",
		Path:    "docs/safety.md",
	},
	{
		Name:    "usage",
		Title:   "日常使用与语义退出码",
		Summary: "便携数据目录、文件/stdin 复杂入参、双模输出与 0-6 退出码说明",
		When:    "日常配置运维或接入自动化脚本与 AI 工作流时",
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
