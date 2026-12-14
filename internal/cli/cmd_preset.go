package cli

import (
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
		return exitcode.InvalidArg("preset 需要子命令：list / show / set / patch / add-entry / remove-entry / remove / validate（运行 `etpl help preset` 查看用法）")
	}
	switch args[0] {
	case "list":
		return e.runPresetList(args[1:])
	case "show":
		return e.runPresetShow(args[1:])
	case "set":
		return e.runPresetSet(args[1:])
	case "patch":
		return e.runPresetPatch(args[1:])
	case "add-entry":
		return e.runPresetAddEntry(args[1:])
	case "remove-entry":
		return e.runPresetRemoveEntry(args[1:])
	case "remove":
		return e.runPresetRemove(args[1:])
	case "validate":
		return e.runPresetValidate(args[1:])
	default:
		return exitcode.InvalidArg(fmt.Sprintf("未知 preset 子命令 %q（可用：list / show / set / patch / add-entry / remove-entry / remove / validate）", args[0]))
	}
}

func (e *runtimeEnv) runPresetList(args []string) error {
	pos, flags, err := parseCommandArgs(args, map[string]bool{"--tag": true}, nil)
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return exitcode.InvalidArg(fmt.Sprintf("preset list 不接受位置参数：%v", pos))
	}
	var filterTags []string
	for _, f := range flags {
		if _, err := requireNonEmptyFlagVal(f.Name, f.Value); err != nil {
			return err
		}
		filterTags = append(filterTags, strings.TrimSpace(f.Value))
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
	pos, flags, err := parseCommandArgs(args, nil, map[string]bool{"--resolved": true})
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return exitcode.InvalidArg("preset show 需要唯一位置参数：<预设名>")
	}
	presetName := pos[0]
	resolved := len(flags) > 0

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
	specFileSet        bool
	usedShortcut       bool
	expectedVersion    *int64
	dryRun             bool
	allowMissingSource bool

	desc              string
	descSet           bool
	tags              []string
	includes          []string
	sourcePath        string
	sourceSet         bool
	kind              string
	kindSet           bool
	dest              string
	destSet           bool
	entryID           string
	entryIDSet        bool
	excludes          []string
	noDefaultExcludes bool
}

func parsePresetSetFlags(args []string) (string, presetSetOpts, error) {
	var opts presetSetOpts
	pos, flags, err := parseCommandArgs(
		args,
		map[string]bool{
			"--file":             true,
			"--desc":             true,
			"--tag":              true,
			"--include":          true,
			"--source":           true,
			"--kind":             true,
			"--dest":             true,
			"--entry-id":         true,
			"--exclude":          true,
			"--expected-version": true,
		},
		map[string]bool{
			"--dry-run":              true,
			"--allow-missing-source": true,
			"--no-default-excludes":  true,
		},
	)
	if err != nil {
		return "", opts, err
	}
	if len(pos) != 1 {
		return "", opts, exitcode.InvalidArg("preset set 需要唯一位置参数：<预设名>")
	}
	for _, f := range flags {
		if err := applyPresetSetParsedFlag(f, &opts); err != nil {
			return "", opts, err
		}
	}
	return pos[0], opts, nil
}

func applyPresetSetParsedFlag(f parsedFlag, opts *presetSetOpts) error {
	switch f.Name {
	case "--dry-run":
		opts.dryRun = true
	case "--allow-missing-source":
		opts.allowMissingSource = true
	case "--no-default-excludes":
		opts.noDefaultExcludes = true
		opts.usedShortcut = true
	case "--file":
		if _, err := requireNonEmptyFlagVal(f.Name, f.Value); err != nil {
			return err
		}
		if opts.specFileSet {
			return exitcode.InvalidArg("选项 --file 不能重复传入")
		}
		opts.specFile = f.Value
		opts.specFileSet = true
	case "--expected-version":
		v, err := parseExpectedVersion(f.Value)
		if err != nil {
			return err
		}
		opts.expectedVersion = v
	default:
		return applyPresetShortcutFlag(f.Name, f.Value, opts)
	}
	return nil
}

func applyPresetShortcutFlag(name, raw string, opts *presetSetOpts) error {
	switch name {
	case "--desc":
		if opts.descSet {
			return exitcode.InvalidArg("快捷参数 --desc 不能重复传入")
		}
		opts.desc = raw
		opts.descSet = true
	case "--tag":
		if _, err := requireNonEmptyFlagVal(name, raw); err != nil {
			return err
		}
		opts.tags = append(opts.tags, raw)
	case "--include":
		if _, err := requireNonEmptyFlagVal(name, raw); err != nil {
			return err
		}
		opts.includes = append(opts.includes, raw)
	case "--source":
		if _, err := requireNonEmptyFlagVal(name, raw); err != nil {
			return err
		}
		if opts.sourceSet {
			return exitcode.InvalidArg("快捷参数 --source 不能重复传入（多条目预设请使用 --file 或 `preset add-entry`）")
		}
		opts.sourcePath = raw
		opts.sourceSet = true
	case "--kind":
		if _, err := requireNonEmptyFlagVal(name, raw); err != nil {
			return err
		}
		if opts.kindSet {
			return exitcode.InvalidArg("快捷参数 --kind 不能重复传入")
		}
		opts.kind = strings.ToLower(strings.TrimSpace(raw))
		opts.kindSet = true
	case "--dest":
		if _, err := requireNonEmptyFlagVal(name, raw); err != nil {
			return err
		}
		if opts.destSet {
			return exitcode.InvalidArg("快捷参数 --dest 不能重复传入")
		}
		opts.dest = raw
		opts.destSet = true
	case "--entry-id":
		if _, err := requireNonEmptyFlagVal(name, raw); err != nil {
			return err
		}
		if opts.entryIDSet {
			return exitcode.InvalidArg("快捷参数 --entry-id 不能重复传入")
		}
		opts.entryID = raw
		opts.entryIDSet = true
	case "--exclude":
		if _, err := requireNonEmptyFlagVal(name, raw); err != nil {
			return err
		}
		opts.excludes = append(opts.excludes, raw)
	}
	opts.usedShortcut = true
	return nil
}

func (e *runtimeEnv) buildPresetFromSetOpts(presetName string, opts presetSetOpts) (model.Preset, error) {
	if opts.specFileSet && opts.usedShortcut {
		return model.Preset{}, exitcode.InvalidArg("preset set 中 --file 与快捷参数互斥，请二选一")
	}
	if opts.specFileSet {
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
	if err := model.DecodeStrictJSON(raw, &p); err != nil {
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
	if !opts.sourceSet {
		if opts.kindSet || opts.destSet || opts.entryIDSet || len(opts.excludes) > 0 || opts.noDefaultExcludes {
			return model.Preset{}, exitcode.InvalidArg("指定条目参数（--kind/--dest/--entry-id/--exclude/--no-default-excludes）时必须同时指定 --source")
		}
		return p, nil
	}
	ent, err := buildEntryFromOpts(opts)
	if err != nil {
		return model.Preset{}, err
	}
	p.Entries = []model.SourceEntry{ent}
	return p, nil
}

func buildEntryFromOpts(opts presetSetOpts) (model.SourceEntry, error) {
	absSource, err := filepath.Abs(strings.TrimSpace(opts.sourcePath))
	if err != nil {
		return model.SourceEntry{}, exitcode.Validation(fmt.Sprintf("无法解析源路径 %q：%v", opts.sourcePath, err))
	}
	resolvedKind, err := resolveEntryKind(absSource, opts.kind, opts.allowMissingSource)
	if err != nil {
		return model.SourceEntry{}, err
	}
	var useDef *bool
	if opts.noDefaultExcludes {
		f := false
		useDef = &f
	}
	return model.SourceEntry{
		ID:                 opts.entryID,
		Kind:               resolvedKind,
		Source:             filepath.Clean(absSource),
		Dest:               opts.dest,
		Exclude:            opts.excludes,
		UseDefaultExcludes: useDef,
	}, nil
}

func (e *runtimeEnv) runPresetSet(args []string) error {
	presetName, opts, err := parsePresetSetFlags(args)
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

type presetPatchOpts struct {
	desc            *string
	addTags         []string
	removeTags      map[string]bool
	addIncludes     []string
	removeIncludes  map[string]bool
	expectedVersion *int64
	dryRun          bool
	changed         bool
}

func parsePresetPatchFlags(args []string) (string, presetPatchOpts, error) {
	opts := presetPatchOpts{
		removeTags:     make(map[string]bool),
		removeIncludes: make(map[string]bool),
	}
	pos, flags, err := parseCommandArgs(
		args,
		map[string]bool{
			"--desc":             true,
			"--add-tag":          true,
			"--remove-tag":       true,
			"--add-include":      true,
			"--remove-include":   true,
			"--expected-version": true,
		},
		map[string]bool{"--dry-run": true},
	)
	if err != nil {
		return "", opts, err
	}
	if len(pos) != 1 {
		return "", opts, exitcode.InvalidArg("preset patch 需要唯一位置参数：<预设名>")
	}
	for _, f := range flags {
		if err := applyPresetPatchFlag(f, &opts); err != nil {
			return "", opts, err
		}
	}
	return pos[0], opts, nil
}

func applyPresetPatchFlag(f parsedFlag, opts *presetPatchOpts) error {
	switch f.Name {
	case "--dry-run":
		opts.dryRun = true
		return nil
	case "--expected-version":
		v, err := parseExpectedVersion(f.Value)
		if err != nil {
			return err
		}
		opts.expectedVersion = v
		return nil
	case "--desc":
		v := f.Value
		opts.desc = &v
	case "--add-tag":
		if _, err := requireNonEmptyFlagVal(f.Name, f.Value); err != nil {
			return err
		}
		opts.addTags = append(opts.addTags, f.Value)
	case "--remove-tag":
		opts.removeTags[f.Value] = true
	case "--add-include":
		if _, err := requireNonEmptyFlagVal(f.Name, f.Value); err != nil {
			return err
		}
		opts.addIncludes = append(opts.addIncludes, f.Value)
	case "--remove-include":
		opts.removeIncludes[f.Value] = true
	}
	opts.changed = true
	return nil
}

func (e *runtimeEnv) runPresetPatch(args []string) error {
	presetName, opts, err := parsePresetPatchFlags(args)
	if err != nil {
		return err
	}
	if !opts.changed {
		return exitcode.InvalidArg("preset patch 至少需要指定一个增量改动选项")
	}

	st, err := e.openStore()
	if err != nil {
		return err
	}
	saved, err := st.PatchPreset(presetName, opts.expectedVersion, opts.dryRun, func(cur *model.Preset) error {
		if opts.desc != nil {
			cur.Description = *opts.desc
		}
		if len(opts.removeTags) > 0 || len(opts.addTags) > 0 {
			var tags []string
			for _, t := range cur.Tags {
				if !opts.removeTags[t] {
					tags = append(tags, t)
				}
			}
			cur.Tags = append(tags, opts.addTags...)
		}
		if len(opts.removeIncludes) > 0 || len(opts.addIncludes) > 0 {
			var incs []string
			for _, inc := range cur.Includes {
				if !opts.removeIncludes[inc] {
					incs = append(incs, inc)
				}
			}
			cur.Includes = model.DeduplicateStrings(append(incs, opts.addIncludes...))
		}
		return nil
	})
	if err != nil {
		return err
	}

	if e.globals.jsonOutput {
		return e.emitJSON("preset patch", map[string]any{"dryRun": opts.dryRun, "preset": saved})
	}
	if opts.dryRun {
		e.outf("[预演] 将增量更新预设 %s（目标版本：%d，entries=%d，includes=%d），未写入磁盘。\n",
			saved.Name, saved.Version, len(saved.Entries), len(saved.Includes))
		return nil
	}
	e.outf("已增量更新预设 %s（版本：%d，entries=%d，includes=%d）。\n",
		saved.Name, saved.Version, len(saved.Entries), len(saved.Includes))
	return nil
}

func (e *runtimeEnv) runPresetAddEntry(args []string) error {
	presetName, opts, err := parsePresetAddEntryFlags(args)
	if err != nil {
		return err
	}
	if !opts.sourceSet {
		return exitcode.InvalidArg("preset add-entry 必须指定 --source <源路径>")
	}
	ent, err := buildEntryFromOpts(opts)
	if err != nil {
		return err
	}
	if !opts.allowMissingSource {
		if err := verifySourceOnRegister(ent); err != nil {
			return err
		}
	}

	st, err := e.openStore()
	if err != nil {
		return err
	}
	saved, err := st.PatchPreset(presetName, opts.expectedVersion, opts.dryRun, func(cur *model.Preset) error {
		cur.Entries = append(cur.Entries, ent)
		return nil
	})
	if err != nil {
		return err
	}

	if e.globals.jsonOutput {
		return e.emitJSON("preset add-entry", map[string]any{"dryRun": opts.dryRun, "preset": saved})
	}
	if opts.dryRun {
		e.outf("[预演] 将向预设 %s 追加条目（目标版本：%d，entries=%d），未写入磁盘。\n",
			saved.Name, saved.Version, len(saved.Entries))
		return nil
	}
	e.outf("已向预设 %s 追加条目（版本：%d，entries=%d）。\n", saved.Name, saved.Version, len(saved.Entries))
	return nil
}

func parsePresetAddEntryFlags(args []string) (string, presetSetOpts, error) {
	var opts presetSetOpts
	pos, flags, err := parseCommandArgs(
		args,
		map[string]bool{
			"--source":           true,
			"--kind":             true,
			"--dest":             true,
			"--entry-id":         true,
			"--exclude":          true,
			"--expected-version": true,
		},
		map[string]bool{
			"--dry-run":              true,
			"--allow-missing-source": true,
			"--no-default-excludes":  true,
		},
	)
	if err != nil {
		return "", opts, err
	}
	if len(pos) != 1 {
		return "", opts, exitcode.InvalidArg("preset add-entry 需要唯一位置参数：<预设名>")
	}
	for _, f := range flags {
		if err := applyPresetSetParsedFlag(f, &opts); err != nil {
			return "", opts, err
		}
	}
	return pos[0], opts, nil
}

func (e *runtimeEnv) runPresetRemoveEntry(args []string) error {
	pos, flags, err := parseCommandArgs(
		args,
		map[string]bool{"--entry-id": true, "--expected-version": true},
		map[string]bool{"--dry-run": true},
	)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return exitcode.InvalidArg("preset remove-entry 需要唯一位置参数：<预设名>")
	}
	presetName := pos[0]
	var (
		entryID         string
		expectedVersion *int64
		dryRun          bool
	)
	for _, f := range flags {
		switch f.Name {
		case "--dry-run":
			dryRun = true
		case "--entry-id":
			if _, err := requireNonEmptyFlagVal(f.Name, f.Value); err != nil {
				return err
			}
			entryID = f.Value
		case "--expected-version":
			v, err := parseExpectedVersion(f.Value)
			if err != nil {
				return err
			}
			expectedVersion = v
		}
	}
	if entryID == "" {
		return exitcode.InvalidArg("preset remove-entry 必须指定 --entry-id <条目ID>")
	}

	st, err := e.openStore()
	if err != nil {
		return err
	}
	saved, err := st.PatchPreset(presetName, expectedVersion, dryRun, func(cur *model.Preset) error {
		next := make([]model.SourceEntry, 0, len(cur.Entries))
		found := false
		for _, ent := range cur.Entries {
			if ent.ID == entryID {
				found = true
				continue
			}
			next = append(next, ent)
		}
		if !found {
			return exitcode.NotFoundErr("ENTRY_NOT_FOUND", fmt.Sprintf("预设 %q 中不存在条目 ID %q", presetName, entryID))
		}
		cur.Entries = next
		return nil
	})
	if err != nil {
		return err
	}

	if e.globals.jsonOutput {
		return e.emitJSON("preset remove-entry", map[string]any{"dryRun": dryRun, "preset": saved})
	}
	if dryRun {
		e.outf("[预演] 将从预设 %s 移除条目 %s（目标版本：%d，剩余 entries=%d），未写入磁盘。\n",
			saved.Name, entryID, saved.Version, len(saved.Entries))
		return nil
	}
	e.outf("已从预设 %s 移除条目 %s（版本：%d，剩余 entries=%d）。\n",
		saved.Name, entryID, saved.Version, len(saved.Entries))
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
	pos, flags, err := parseCommandArgs(
		args,
		map[string]bool{"--expected-version": true},
		map[string]bool{"--force": true, "--dry-run": true},
	)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return exitcode.InvalidArg("preset remove 需要唯一位置参数：<预设名>")
	}
	presetName := pos[0]

	var (
		expectedVersion *int64
		force           bool
		dryRun          bool
	)
	for _, f := range flags {
		switch f.Name {
		case "--force":
			force = true
		case "--dry-run":
			dryRun = true
		case "--expected-version":
			v, err := parseExpectedVersion(f.Value)
			if err != nil {
				return err
			}
			expectedVersion = v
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
	pos, flags, err := parseCommandArgs(args, nil, map[string]bool{"--all": true})
	if err != nil {
		return err
	}
	validateAll := len(flags) > 0
	if len(pos) > 1 {
		return exitcode.InvalidArg("preset validate 最多指定一个预设名（或使用 --all）")
	}
	var targetName string
	if len(pos) == 1 {
		targetName = pos[0]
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
