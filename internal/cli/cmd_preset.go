package cli

import (
	"fmt"
	"os"
	"sort"
	"strings"

	"eucli-tpl/internal/engine"
	"eucli-tpl/internal/exitcode"
	"eucli-tpl/internal/model"
	"eucli-tpl/internal/store"
)

type presetSpecInput struct {
	Name        string              `json:"name,omitempty"`
	Description string              `json:"description,omitempty"`
	Tags        []string            `json:"tags,omitempty"`
	Entries     []model.SourceEntry `json:"entries"`
}

func (a *appContext) cmdPreset(args []string) error {
	if len(args) == 0 {
		return exitcode.InvalidArg("缺少 preset 子命令（list / show / set / patch / add-entry / remove-entry / remove / validate）")
	}
	sub := strings.ToLower(args[0])
	rest := args[1:]
	switch sub {
	case "list":
		return a.cmdPresetList(rest)
	case "show":
		return a.cmdPresetShow(rest)
	case "set":
		return a.cmdPresetSet(rest)
	case "patch":
		return a.cmdPresetPatch(rest)
	case "add-entry":
		return a.cmdPresetAddEntry(rest)
	case "remove-entry":
		return a.cmdPresetRemoveEntry(rest)
	case "remove", "rm", "delete":
		return a.cmdPresetRemove(rest)
	case "validate":
		return a.cmdPresetValidate(rest)
	default:
		return exitcode.InvalidArg(fmt.Sprintf("preset 未知子命令 %q；运行 etpl help preset 查看用法", sub))
	}
}

func (a *appContext) cmdPresetList(args []string) error {
	var (
		sourceType string
		tag        string
	)
	for i := 0; i < len(args); i++ {
		name, inline, hasInline := splitFlag(args[i])
		switch name {
		case "--source-type":
			v, err := consumeFlagValue(args, &i, name, inline, hasInline)
			if err != nil {
				return err
			}
			sourceType = v
		case "--tag":
			v, err := consumeFlagValue(args, &i, name, inline, hasInline)
			if err != nil {
				return err
			}
			tag = v
		default:
			return exitcode.InvalidArg(fmt.Sprintf("preset list 不支持参数 %q", args[i]))
		}
	}

	st, _, err := a.openStore()
	if err != nil {
		return err
	}
	items, err := st.ListPresets(sourceType, tag)
	if err != nil {
		return err
	}
	if a.jsonMode {
		return a.writeJSON(map[string]any{"count": len(items), "presets": items})
	}
	if len(items) == 0 {
		_, _ = fmt.Fprintln(a.stdout, "（当前无符合条件的模板预设）")
		return nil
	}
	for _, p := range items {
		summary := summarizePresetSources(p.Entries)
		_, _ = fmt.Fprintf(a.stdout, "%-24s v%-3d [%-14s]  %s\n", p.Name, p.Version, summary, p.Description)
	}
	return nil
}

func summarizePresetSources(entries []model.SourceEntry) string {
	loc, gh := 0, 0
	for _, e := range entries {
		if e.SourceType == model.SourceTypeGitHub {
			gh++
		} else {
			loc++
		}
	}
	return fmt.Sprintf("local:%d gh:%d", loc, gh)
}

func (a *appContext) cmdPresetShow(args []string) error {
	var positional []string
	for _, arg := range args {
		if strings.HasPrefix(arg, "-") {
			return exitcode.InvalidArg(fmt.Sprintf("preset show 不支持参数 %q", arg))
		}
		positional = append(positional, arg)
	}
	if len(positional) != 1 {
		return exitcode.InvalidArg("用法：etpl preset show <名称> [--json]")
	}
	st, _, err := a.openStore()
	if err != nil {
		return err
	}
	p, err := st.GetPreset(positional[0])
	if err != nil {
		return err
	}
	if a.jsonMode {
		return a.writeJSON(p)
	}
	_, _ = fmt.Fprintf(a.stdout, "名称:      %s\n", p.Name)
	_, _ = fmt.Fprintf(a.stdout, "版本:      v%d\n", p.Version)
	if p.Description != "" {
		_, _ = fmt.Fprintf(a.stdout, "简介:      %s\n", p.Description)
	}
	if len(p.Tags) > 0 {
		_, _ = fmt.Fprintf(a.stdout, "标签:      %s\n", strings.Join(p.Tags, ", "))
	}
	_, _ = fmt.Fprintf(a.stdout, "条目(%d):\n", len(p.Entries))
	for _, e := range p.Entries {
		if e.SourceType == model.SourceTypeGitHub {
			ref := e.Ref
			if ref == "" {
				ref = "默认分支"
			}
			sub := e.SubPath
			if sub == "" {
				sub = "(整仓)"
			}
			_, _ = fmt.Fprintf(a.stdout, "  - %-14s [github/%-4s] %s @%s : %s  ->  %s\n", e.ID, e.Kind, e.Repo, ref, sub, e.Dest)
		} else {
			_, _ = fmt.Fprintf(a.stdout, "  - %-14s [local/%-4s]  %s  ->  %s\n", e.ID, e.Kind, e.Source, e.Dest)
		}
	}
	return nil
}

func (a *appContext) cmdPresetPatch(args []string) error {
	var (
		positional []string
		patch      store.PresetPatch
		changed    bool
		writeOpts  store.WriteOptions
	)
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !strings.HasPrefix(arg, "-") {
			positional = append(positional, arg)
			continue
		}
		name, inline, hasInline := splitFlag(arg)
		switch name {
		case "--desc":
			v, err := consumeFlagValue(args, &i, name, inline, hasInline)
			if err != nil {
				return err
			}
			patch.Description = &v
			changed = true
		case "--add-tag":
			v, err := consumeFlagValue(args, &i, name, inline, hasInline)
			if err != nil {
				return err
			}
			patch.AddTags = append(patch.AddTags, v)
			changed = true
		case "--remove-tag":
			v, err := consumeFlagValue(args, &i, name, inline, hasInline)
			if err != nil {
				return err
			}
			patch.RemoveTags = append(patch.RemoveTags, v)
			changed = true
		case "--expected-version":
			raw, err := consumeFlagValue(args, &i, name, inline, hasInline)
			if err != nil {
				return err
			}
			v, err := parseInt64Flag(raw, name)
			if err != nil {
				return err
			}
			writeOpts.ExpectedVersion = &v
		case "--dry-run":
			writeOpts.DryRun = true
		default:
			return exitcode.InvalidArg(fmt.Sprintf("preset patch 不支持参数 %q", arg))
		}
	}
	if len(positional) != 1 {
		return exitcode.InvalidArg("用法：etpl preset patch <名称> [--desc ...] [--add-tag ...] [--remove-tag ...]")
	}
	if !changed {
		return exitcode.InvalidArg("preset patch 未指定任何待更新字段")
	}

	st, _, err := a.openStore()
	if err != nil {
		return err
	}
	saved, err := st.PatchPreset(positional[0], patch, writeOpts)
	if err != nil {
		return err
	}
	if a.jsonMode {
		return a.writeJSON(map[string]any{"dryRun": writeOpts.DryRun, "preset": saved})
	}
	if writeOpts.DryRun {
		_, _ = fmt.Fprintf(a.stdout, "[预演] 将更新预设 %s（版本 v%d）\n", saved.Name, saved.Version)
		return nil
	}
	_, _ = fmt.Fprintf(a.stdout, "已更新预设 %s（版本 v%d）\n", saved.Name, saved.Version)
	return nil
}

func (a *appContext) cmdPresetRemove(args []string) error {
	var (
		positional []string
		writeOpts  store.WriteOptions
	)
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !strings.HasPrefix(arg, "-") {
			positional = append(positional, arg)
			continue
		}
		name, inline, hasInline := splitFlag(arg)
		switch name {
		case "--expected-version":
			raw, err := consumeFlagValue(args, &i, name, inline, hasInline)
			if err != nil {
				return err
			}
			v, err := parseInt64Flag(raw, name)
			if err != nil {
				return err
			}
			writeOpts.ExpectedVersion = &v
		case "--dry-run":
			writeOpts.DryRun = true
		default:
			return exitcode.InvalidArg(fmt.Sprintf("preset remove 不支持参数 %q", arg))
		}
	}
	if len(positional) != 1 {
		return exitcode.InvalidArg("用法：etpl preset remove <名称> [--expected-version N] [--dry-run] [--json]")
	}

	st, _, err := a.openStore()
	if err != nil {
		return err
	}
	removed, err := st.RemovePreset(positional[0], writeOpts)
	if err != nil {
		return err
	}
	if a.jsonMode {
		return a.writeJSON(map[string]any{"dryRun": writeOpts.DryRun, "removed": removed})
	}
	if writeOpts.DryRun {
		_, _ = fmt.Fprintf(a.stdout, "[预演] 将删除预设 %s（版本 v%d）\n", removed.Name, removed.Version)
		return nil
	}
	_, _ = fmt.Fprintf(a.stdout, "已删除预设 %s\n", removed.Name)
	return nil
}

func (a *appContext) cmdPresetValidate(args []string) error {
	var (
		allMode    bool
		positional []string
	)
	for _, arg := range args {
		switch {
		case arg == "--all":
			allMode = true
		case strings.HasPrefix(arg, "-"):
			return exitcode.InvalidArg(fmt.Sprintf("preset validate 不支持参数 %q", arg))
		default:
			positional = append(positional, arg)
		}
	}
	if allMode && len(positional) > 0 {
		return exitcode.InvalidArg("--all 与具体预设名互斥")
	}
	if !allMode && len(positional) == 0 {
		allMode = true
	}
	if len(positional) > 1 {
		return exitcode.InvalidArg("用法：etpl preset validate [<名称> | --all] [--json]")
	}

	st, _, err := a.openStore()
	if err != nil {
		return err
	}
	cfg, err := st.LoadConfig()
	if err != nil {
		return err
	}
	all, err := st.LoadPresets()
	if err != nil {
		return err
	}

	var targets []string
	if allMode {
		for n := range all {
			targets = append(targets, n)
		}
		sort.Strings(targets)
	} else {
		if _, ok := all[positional[0]]; !ok {
			return exitcode.NotFoundErr("PRESET_NOT_FOUND", fmt.Sprintf("预设 %q 不存在", positional[0]))
		}
		targets = []string{positional[0]}
	}

	allIssues := engine.ValidatePresets(all, cfg, targets)

	if a.jsonMode {
		if len(allIssues) > 0 {
			return exitcode.SourceErr("VALIDATION_FAILED", fmt.Sprintf("校验发现 %d 处问题", len(allIssues)), nil).
				WithDetail("issues", allIssues)
		}
		return a.writeJSON(map[string]any{"valid": true, "count": len(targets), "validated": targets})
	}
	if len(allIssues) > 0 {
		for _, iss := range allIssues {
			_, _ = fmt.Fprintf(a.stderr, "[FAIL] %s (%s): %s\n", iss.Preset, iss.Code, iss.Message)
		}
		return exitcode.SourceErr("VALIDATION_FAILED", fmt.Sprintf("预设离线校验发现 %d 处问题", len(allIssues)), nil)
	}
	_, _ = fmt.Fprintf(a.stdout, "离线校验通过：共检查 %d 个预设（本地源存在且 GitHub 指针格式合法）\n", len(targets))
	return nil
}

func checkLocalSourceExists(entries []model.SourceEntry) error {
	for _, e := range entries {
		if e.SourceType != model.SourceTypeLocal {
			continue
		}
		info, err := os.Lstat(e.Source)
		if os.IsNotExist(err) {
			return exitcode.NotFoundErr("SOURCE_NOT_FOUND", fmt.Sprintf("本地源路径不存在：%s（若暂未就绪可加 --allow-missing-source）", e.Source))
		}
		if err != nil {
			return exitcode.SourceErr("SOURCE_READ_FAILED", fmt.Sprintf("无法访问本地源路径 %s：%v", e.Source, err), err)
		}
		if e.Kind == model.EntryKindFile && info.IsDir() {
			return exitcode.SourceErr("SOURCE_INVALID", fmt.Sprintf("条目 %q 声明为 file，但源路径是目录：%s", e.ID, e.Source), nil)
		}
		if e.Kind == model.EntryKindDir && !info.IsDir() {
			return exitcode.SourceErr("SOURCE_INVALID", fmt.Sprintf("条目 %q 声明为 dir，但源路径是文件：%s", e.ID, e.Source), nil)
		}
	}
	return nil
}
