package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"eucli-tpl/internal/engine"
	"eucli-tpl/internal/exitcode"
	"eucli-tpl/internal/model"
)

func (e *runtimeEnv) runPreset(args []string) error {
	if len(args) == 0 {
		return exitcode.InvalidArg("preset 需要子命令：list / show / set / remove / validate（运行 `etpl help preset` 查看用法）")
	}
	switch args[0] {
	case "list":
		return e.runPresetList(args[1:])
	case "show":
		return e.runPresetShow(args[1:])
	case "set":
		return e.runPresetSet(args[1:])
	case "remove":
		return e.runPresetRemove(args[1:])
	case "validate":
		return e.runPresetValidate(args[1:])
	default:
		return exitcode.InvalidArg(fmt.Sprintf("未知 preset 子命令 %q（可用：list / show / set / remove / validate）", args[0]))
	}
}

func (e *runtimeEnv) runPresetList(args []string) error {
	var filterTags []string
	for i := 0; i < len(args); i++ {
		name, inline, hasInline := splitFlagToken(args[i])
		if name != "--tag" {
			return exitcode.InvalidArg(fmt.Sprintf("preset list 未知选项或参数：%s", args[i]))
		}
		val, err := resolveFlagVal(args, &i, name, inline, hasInline)
		if err != nil {
			return err
		}
		filterTags = append(filterTags, strings.TrimSpace(val))
	}

	st, err := e.openStore()
	if err != nil {
		return err
	}
	items, storeVer, err := st.LoadPresets()
	if err != nil {
		return err
	}

	names := make([]string, 0, len(items))
	for name, p := range items {
		if matchesAllTags(p.Tags, filterTags) {
			names = append(names, name)
		}
	}
	sort.Strings(names)

	out := make([]model.Preset, 0, len(names))
	for _, name := range names {
		out = append(out, items[name])
	}

	if e.globals.jsonOutput {
		return e.emitJSON("preset list", map[string]any{"storeVersion": storeVer, "count": len(out), "presets": out})
	}
	if len(out) == 0 {
		e.outln("未找到匹配的模板预设（使用 `etpl preset set` 创建）。")
		return nil
	}
	for _, p := range out {
		line := fmt.Sprintf("- %s (v%d, entries=%d, includes=%d)", p.Name, p.Version, len(p.Entries), len(p.Includes))
		if len(p.Tags) > 0 {
			line += " [" + strings.Join(p.Tags, ", ") + "]"
		}
		if p.Description != "" {
			line += " ｜ " + p.Description
		}
		e.outln(line)
	}
	return nil
}

func matchesAllTags(presetTags, required []string) bool {
	if len(required) == 0 {
		return true
	}
	set := make(map[string]struct{}, len(presetTags))
	for _, t := range presetTags {
		set[strings.ToLower(strings.TrimSpace(t))] = struct{}{}
	}
	for _, req := range required {
		if _, ok := set[strings.ToLower(strings.TrimSpace(req))]; !ok {
			return false
		}
	}
	return true
}

func (e *runtimeEnv) runPresetShow(args []string) error {
	if len(args) == 0 || strings.HasPrefix(args[0], "--") {
		return exitcode.InvalidArg("preset show 需要位置参数：<预设名>")
	}
	presetName := args[0]

	var resolved bool
	for _, a := range args[1:] {
		if a == "--resolved" {
			resolved = true
			continue
		}
		return exitcode.InvalidArg(fmt.Sprintf("preset show 未知选项或参数：%s", a))
	}

	st, err := e.openStore()
	if err != nil {
		return err
	}

	if !resolved {
		p, err := st.GetPreset(presetName)
		if err != nil {
			return err
		}
		if e.globals.jsonOutput {
			return e.emitJSON("preset show", map[string]any{"preset": p})
		}
		e.printPresetDetail(p)
		return nil
	}

	cfg, err := st.LoadConfig()
	if err != nil {
		return err
	}
	presets, _, err := st.LoadPresets()
	if err != nil {
		return err
	}
	plan, err := engine.Plan(presets, cfg, presetName, "", model.ConflictFail)
	if err != nil {
		return err
	}
	if e.globals.jsonOutput {
		return e.emitJSON("preset show", map[string]any{"resolved": true, "plan": plan})
	}
	printPlan(e, plan, false)
	return nil
}

func (e *runtimeEnv) printPresetDetail(p model.Preset) {
	e.outf("预设：%s（版本：%d）\n", p.Name, p.Version)
	if p.Description != "" {
		e.outf("说明：%s\n", p.Description)
	}
	if len(p.Tags) > 0 {
		e.outf("标签：%s\n", strings.Join(p.Tags, ", "))
	}
	if len(p.Includes) > 0 {
		e.outf("引用子预设：%s\n", strings.Join(p.Includes, ", "))
	}
	if len(p.Entries) == 0 {
		return
	}
	e.outln("模板指针清单：")
	for i, ent := range p.Entries {
		id := ent.ID
		if id == "" {
			id = fmt.Sprintf("#%d", i+1)
		}
		dest := displayEntryDest(ent)
		e.outf("  %d. %s [%s] %s -> %s\n", i+1, id, ent.Kind, ent.Source, dest)
	}
}

func displayEntryDest(ent model.SourceEntry) string {
	if ent.Dest != "" {
		return ent.Dest
	}
	if ent.Kind == model.EntryKindDir {
		return "."
	}
	return filepath.Base(ent.Source)
}

type presetSetOpts struct {
	specFile           string
	usedShortcut       bool
	expectedVersion    *int64
	dryRun             bool
	allowMissingSource bool

	desc              string
	tags              []string
	includes          []string
	sourcePath        string
	kind              string
	dest              string
	entryID           string
	excludes          []string
	noDefaultExcludes bool
}

func parsePresetSetFlags(args []string) (presetSetOpts, error) {
	var opts presetSetOpts
	for i := 0; i < len(args); i++ {
		if err := applyPresetSetFlag(args, &i, &opts); err != nil {
			return opts, err
		}
	}
	return opts, nil
}

func applyPresetSetFlag(args []string, idx *int, opts *presetSetOpts) error {
	name, inline, hasInline := splitFlagToken(args[*idx])
	switch name {
	case "--dry-run":
		opts.dryRun = true
		return nil
	case "--allow-missing-source":
		opts.allowMissingSource = true
		return nil
	case "--no-default-excludes":
		opts.noDefaultExcludes = true
		opts.usedShortcut = true
		return nil
	}

	raw, err := resolveFlagVal(args, idx, name, inline, hasInline)
	if err != nil {
		return err
	}
	switch name {
	case "--file":
		opts.specFile = raw
	case "--expected-version":
		v, err := parseInt64Flag(name, raw)
		if err != nil {
			return err
		}
		opts.expectedVersion = &v
	default:
		return applyPresetShortcutFlag(name, raw, opts)
	}
	return nil
}

func applyPresetShortcutFlag(name, raw string, opts *presetSetOpts) error {
	switch name {
	case "--desc":
		opts.desc = raw
	case "--tag":
		opts.tags = append(opts.tags, raw)
	case "--include":
		opts.includes = append(opts.includes, raw)
	case "--source":
		opts.sourcePath = raw
	case "--kind":
		opts.kind = strings.ToLower(strings.TrimSpace(raw))
	case "--dest":
		opts.dest = raw
	case "--entry-id":
		opts.entryID = raw
	case "--exclude":
		opts.excludes = append(opts.excludes, raw)
	default:
		return exitcode.InvalidArg(fmt.Sprintf("preset set 未知选项或参数：%s", name))
	}
	opts.usedShortcut = true
	return nil
}

func (e *runtimeEnv) buildPresetFromSetOpts(presetName string, opts presetSetOpts) (model.Preset, error) {
	if opts.specFile != "" && opts.usedShortcut {
		return model.Preset{}, exitcode.InvalidArg("preset set 中 --file 与快捷参数互斥，请二选一")
	}
	if opts.specFile != "" {
		return e.loadPresetFromFile(presetName, opts.specFile)
	}
	return buildShortcutPreset(presetName, opts)
}

func (e *runtimeEnv) loadPresetFromFile(presetName, specFile string) (model.Preset, error) {
	raw, err := e.readInputSource(specFile)
	if err != nil {
		return model.Preset{}, err
	}
	var p model.Preset
	if err := json.Unmarshal(raw, &p); err != nil {
		return model.Preset{}, exitcode.InvalidArg(fmt.Sprintf("解析预设文件 JSON 失败：%v", err))
	}
	if p.Name != "" && p.Name != presetName {
		return model.Preset{}, exitcode.Validation(fmt.Sprintf("命令行预设名 %q 与文件中的 name %q 不一致", presetName, p.Name))
	}
	p.Name = presetName
	for i := range p.Entries {
		p.Entries[i].Kind = strings.ToLower(strings.TrimSpace(p.Entries[i].Kind))
		if p.Entries[i].Source != "" && filepath.IsAbs(p.Entries[i].Source) {
			p.Entries[i].Source = filepath.Clean(p.Entries[i].Source)
		}
	}
	return p, nil
}

func buildShortcutPreset(presetName string, opts presetSetOpts) (model.Preset, error) {
	p := model.Preset{
		Name:        presetName,
		Description: opts.desc,
		Tags:        opts.tags,
		Includes:    opts.includes,
	}
	if opts.sourcePath == "" {
		if opts.kind != "" || opts.dest != "" || opts.entryID != "" || len(opts.excludes) > 0 || opts.noDefaultExcludes {
			return model.Preset{}, exitcode.InvalidArg("指定条目参数（--kind/--dest/--entry-id/--exclude/--no-default-excludes）时必须同时指定 --source")
		}
		return p, nil
	}
	absSource, err := filepath.Abs(strings.TrimSpace(opts.sourcePath))
	if err != nil {
		return model.Preset{}, exitcode.Validation(fmt.Sprintf("无法解析源路径 %q：%v", opts.sourcePath, err))
	}
	resolvedKind, err := resolveEntryKind(absSource, opts.kind, opts.allowMissingSource)
	if err != nil {
		return model.Preset{}, err
	}
	var useDef *bool
	if opts.noDefaultExcludes {
		f := false
		useDef = &f
	}
	p.Entries = []model.SourceEntry{{
		ID:                 opts.entryID,
		Kind:               resolvedKind,
		Source:             filepath.Clean(absSource),
		Dest:               opts.dest,
		Exclude:            opts.excludes,
		UseDefaultExcludes: useDef,
	}}
	return p, nil
}

func (e *runtimeEnv) runPresetSet(args []string) error {
	if len(args) == 0 || strings.HasPrefix(args[0], "--") {
		return exitcode.InvalidArg("preset set 需要位置参数：<预设名>")
	}
	presetName := args[0]
	opts, err := parsePresetSetFlags(args[1:])
	if err != nil {
		return err
	}
	p, err := e.buildPresetFromSetOpts(presetName, opts)
	if err != nil {
		return err
	}

	if !opts.allowMissingSource {
		for _, ent := range p.Entries {
			if err := verifySourceOnRegister(ent); err != nil {
				return err
			}
		}
	}

	st, err := e.openStore()
	if err != nil {
		return err
	}
	saved, created, err := st.SetPreset(p, opts.expectedVersion, opts.dryRun)
	if err != nil {
		return err
	}

	action, actionCN := "updated", "更新"
	if created {
		action, actionCN = "created", "新增"
	}
	if e.globals.jsonOutput {
		return e.emitJSON("preset set", map[string]any{"dryRun": opts.dryRun, "action": action, "preset": saved})
	}
	if opts.dryRun {
		e.outf("[预演] 将%s模板预设 %s（目标版本：%d，entries=%d，includes=%d），未写入磁盘。\n",
			actionCN, saved.Name, saved.Version, len(saved.Entries), len(saved.Includes))
		return nil
	}
	e.outf("已%s模板预设 %s（版本：%d，entries=%d，includes=%d）。\n",
		actionCN, saved.Name, saved.Version, len(saved.Entries), len(saved.Includes))
	return nil
}

func resolveEntryKind(absSource, explicitKind string, allowMissing bool) (string, error) {
	info, err := os.Lstat(absSource)
	if os.IsNotExist(err) {
		if !allowMissing {
			return "", exitcode.NotFoundErr("SOURCE_NOT_FOUND", fmt.Sprintf("源模板路径不存在：%s", absSource))
		}
		if explicitKind == "" {
			return "", exitcode.Validation("使用 --allow-missing-source 且源路径暂不存在时，必须显式传入 --kind file|dir")
		}
		return explicitKind, nil
	}
	if err != nil {
		return "", exitcode.SourceErr("SOURCE_READ_FAILED", fmt.Sprintf("无法访问源路径 %s：%v", absSource, err), err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return "", exitcode.SourceErr("SOURCE_INVALID", fmt.Sprintf("源模板路径不能是符号链接：%s", absSource), nil)
	}
	detected, err := detectEntryKind(info, absSource)
	if err != nil {
		return "", err
	}
	if explicitKind != "" && explicitKind != detected {
		return "", exitcode.SourceErr("SOURCE_INVALID", fmt.Sprintf("显式指定的 --kind %q 与源路径实际类型 %q 不一致：%s", explicitKind, detected, absSource), nil)
	}
	return detected, nil
}

func detectEntryKind(info os.FileInfo, absSource string) (string, error) {
	if info.IsDir() {
		return model.EntryKindDir, nil
	}
	if !info.Mode().IsRegular() {
		return "", exitcode.SourceErr("SOURCE_INVALID", fmt.Sprintf("源模板路径不是常规文件或目录：%s", absSource), nil)
	}
	return model.EntryKindFile, nil
}

func verifySourceOnRegister(ent model.SourceEntry) error {
	if !filepath.IsAbs(ent.Source) {
		return exitcode.Validation(fmt.Sprintf("模板条目的 source 必须为绝对路径：%q", ent.Source))
	}
	info, err := os.Lstat(ent.Source)
	if os.IsNotExist(err) {
		return exitcode.NotFoundErr("SOURCE_NOT_FOUND", fmt.Sprintf("源模板路径不存在：%s（若需先登记后补源，请加 --allow-missing-source）", ent.Source))
	}
	if err != nil {
		return exitcode.SourceErr("SOURCE_READ_FAILED", fmt.Sprintf("无法访问源路径 %s：%v", ent.Source, err), err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return exitcode.SourceErr("SOURCE_INVALID", fmt.Sprintf("源模板路径不能是符号链接：%s", ent.Source), nil)
	}
	if ent.Kind == model.EntryKindFile && (info.IsDir() || !info.Mode().IsRegular()) {
		return exitcode.SourceErr("SOURCE_INVALID", fmt.Sprintf("条目声明为 file，但源路径不是常规文件：%s", ent.Source), nil)
	}
	if ent.Kind == model.EntryKindDir && !info.IsDir() {
		return exitcode.SourceErr("SOURCE_INVALID", fmt.Sprintf("条目声明为 dir，但源路径不是目录：%s", ent.Source), nil)
	}
	return nil
}

func (e *runtimeEnv) runPresetRemove(args []string) error {
	if len(args) == 0 || strings.HasPrefix(args[0], "--") {
		return exitcode.InvalidArg("preset remove 需要位置参数：<预设名>")
	}
	presetName := args[0]
	rest := args[1:]

	var (
		expectedVersion *int64
		force           bool
		dryRun          bool
	)
	for i := 0; i < len(rest); i++ {
		name, inline, hasInline := splitFlagToken(rest[i])
		switch name {
		case "--force":
			force = true
		case "--dry-run":
			dryRun = true
		case "--expected-version":
			raw, err := resolveFlagVal(rest, &i, name, inline, hasInline)
			if err != nil {
				return err
			}
			v, err := parseInt64Flag(name, raw)
			if err != nil {
				return err
			}
			expectedVersion = &v
		default:
			return exitcode.InvalidArg(fmt.Sprintf("preset remove 未知选项或参数：%s", rest[i]))
		}
	}

	st, err := e.openStore()
	if err != nil {
		return err
	}
	removed, err := st.RemovePreset(presetName, expectedVersion, force, dryRun)
	if err != nil {
		return err
	}
	if e.globals.jsonOutput {
		return e.emitJSON("preset remove", map[string]any{"dryRun": dryRun, "removed": removed, "forced": force})
	}
	if dryRun {
		e.outf("[预演] 将删除模板预设 %s（当前版本：%d），未写入磁盘。\n", removed.Name, removed.Version)
		return nil
	}
	e.outf("已删除模板预设 %s（原版本：%d）。\n", removed.Name, removed.Version)
	return nil
}

func (e *runtimeEnv) runPresetValidate(args []string) error {
	var (
		validateAll bool
		targetName  string
	)
	for _, a := range args {
		switch {
		case a == "--all":
			validateAll = true
		case strings.HasPrefix(a, "--"):
			return exitcode.InvalidArg(fmt.Sprintf("preset validate 未知选项：%s", a))
		default:
			if targetName != "" {
				return exitcode.InvalidArg("preset validate 最多指定一个预设名（或使用 --all）")
			}
			targetName = a
		}
	}
	if validateAll && targetName != "" {
		return exitcode.InvalidArg("preset validate 中 <预设名> 与 --all 互斥")
	}
	if !validateAll && targetName == "" {
		validateAll = true
	}

	st, err := e.openStore()
	if err != nil {
		return err
	}
	cfg, err := st.LoadConfig()
	if err != nil {
		return err
	}
	presets, _, err := st.LoadPresets()
	if err != nil {
		return err
	}

	var names []string
	if validateAll {
		for k := range presets {
			names = append(names, k)
		}
		sort.Strings(names)
	} else {
		if _, ok := presets[targetName]; !ok {
			return exitcode.NotFoundErr("PRESET_NOT_FOUND", fmt.Sprintf("预设 %q 不存在", targetName))
		}
		names = []string{targetName}
	}

	issues := engine.ValidatePresets(presets, cfg, names)
	if len(issues) > 0 {
		if !e.globals.jsonOutput {
			for _, iss := range issues {
				e.outf("[FAIL] %s: [%s] %s\n", iss.Preset, iss.Code, iss.Message)
			}
		}
		return exitcode.Validation(fmt.Sprintf("共校验 %d 个预设，发现 %d 处问题", len(names), len(issues))).
			WithDetail("checked", len(names)).
			WithDetail("issues", issues)
	}

	if e.globals.jsonOutput {
		return e.emitJSON("preset validate", map[string]any{
			"checked": len(names),
			"valid":   true,
			"issues":  []engine.ValidationIssue{},
		})
	}
	e.outf("校验通过：共检查 %d 个模板预设（全部源指针存活且无路径撞车）。\n", len(names))
	return nil
}
