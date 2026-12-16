package cli

import (
	"fmt"
	"os"
	"strings"

	"eucli-tpl/internal/exitcode"
	"eucli-tpl/internal/model"
	"eucli-tpl/internal/store"
)

type entryFlags struct {
	entryID           string
	source            string
	githubRepo        string
	githubRef         string
	githubSubPath     string
	kind              string
	dest              string
	excludes          []string
	noDefaultExcludes bool
	hasAnyEntryFlag   bool
}

type presetSetFlags struct {
	name               string
	specFile           string
	desc               string
	tags               []string
	allowMissingSource bool
	writeOpts          store.WriteOptions
	entry              entryFlags
	hasInlineMeta      bool
}

func (a *appContext) cmdPresetSet(args []string) error {
	f, err := parsePresetSetFlags(args)
	if err != nil {
		return err
	}
	preset, err := a.buildPresetFromSetFlags(f)
	if err != nil {
		return err
	}
	if !f.allowMissingSource {
		if err := checkLocalSourceExists(preset.Entries); err != nil {
			return err
		}
	}

	st, _, err := a.openStore()
	if err != nil {
		return err
	}
	saved, err := st.SavePreset(preset, f.writeOpts)
	if err != nil {
		return err
	}
	if a.jsonMode {
		return a.writeJSON(map[string]any{"dryRun": f.writeOpts.DryRun, "preset": saved})
	}
	if f.writeOpts.DryRun {
		_, _ = fmt.Fprintf(a.stdout, "[预演] 将写入预设 %s（版本 v%d，共 %d 条目）\n", saved.Name, saved.Version, len(saved.Entries))
		return nil
	}
	_, _ = fmt.Fprintf(a.stdout, "已写入预设 %s（版本 v%d，共 %d 条目）\n", saved.Name, saved.Version, len(saved.Entries))
	return nil
}

func parsePresetSetFlags(args []string) (presetSetFlags, error) {
	var (
		f          presetSetFlags
		positional []string
	)
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !strings.HasPrefix(arg, "-") {
			positional = append(positional, arg)
			continue
		}
		if err := applyPresetSetFlag(&f, args, &i); err != nil {
			return f, err
		}
	}
	if len(positional) != 1 {
		return f, exitcode.InvalidArg("用法：etpl preset set <名称> (--spec-file <PATH|-> | --source <PATH> | --github <owner/repo> ...)")
	}
	f.name = positional[0]
	return f, nil
}

func applyPresetSetFlag(f *presetSetFlags, args []string, i *int) error {
	name, inline, hasInline := splitFlag(args[*i])
	switch name {
	case "--spec-file", "--file":
		v, err := consumeFlagValue(args, i, name, inline, hasInline)
		f.specFile = v
		return err
	case "--desc":
		v, err := consumeFlagValue(args, i, name, inline, hasInline)
		f.desc = v
		f.hasInlineMeta = true
		return err
	case "--tag":
		v, err := consumeFlagValue(args, i, name, inline, hasInline)
		f.tags = append(f.tags, v)
		f.hasInlineMeta = true
		return err
	case "--allow-missing-source":
		f.allowMissingSource = true
		return nil
	case "--expected-version":
		raw, err := consumeFlagValue(args, i, name, inline, hasInline)
		if err != nil {
			return err
		}
		v, err := parseInt64Flag(raw, name)
		f.writeOpts.ExpectedVersion = &v
		return err
	case "--dry-run":
		f.writeOpts.DryRun = true
		return nil
	default:
		return applyEntryFlag(&f.entry, args, i, "preset set")
	}
}

func applyEntryFlag(e *entryFlags, args []string, i *int, cmdLabel string) error {
	name, inline, hasInline := splitFlag(args[*i])
	switch name {
	case "--no-default-excludes":
		e.noDefaultExcludes = true
		e.hasAnyEntryFlag = true
		return nil
	case "--entry-id", "--source", "--github", "--ref", "--subpath", "--kind", "--dest", "--exclude":
		v, err := consumeFlagValue(args, i, name, inline, hasInline)
		if err != nil {
			return err
		}
		e.hasAnyEntryFlag = true
		assignEntryFlagValue(e, name, v)
		return nil
	default:
		return exitcode.InvalidArg(fmt.Sprintf("%s 不支持参数 %q", cmdLabel, args[*i]))
	}
}

func assignEntryFlagValue(e *entryFlags, name, v string) {
	switch name {
	case "--entry-id":
		e.entryID = v
	case "--source":
		e.source = v
	case "--github":
		e.githubRepo = v
	case "--ref":
		e.githubRef = v
	case "--subpath":
		e.githubSubPath = v
	case "--kind":
		e.kind = strings.ToLower(strings.TrimSpace(v))
	case "--dest":
		e.dest = v
	case "--exclude":
		e.excludes = append(e.excludes, v)
	}
}

func (a *appContext) buildPresetFromSetFlags(f presetSetFlags) (model.Preset, error) {
	if f.specFile != "" && (f.hasInlineMeta || f.entry.hasAnyEntryFlag) {
		return model.Preset{}, exitcode.InvalidArg("--spec-file 与快捷条目参数互斥，请仅选其一")
	}
	if f.specFile != "" {
		raw, err := a.readFileOrStdin(f.specFile)
		if err != nil {
			return model.Preset{}, err
		}
		var spec presetSpecInput
		if err := model.DecodeStrictJSON(raw, &spec); err != nil {
			return model.Preset{}, exitcode.Validation(fmt.Sprintf("解析预设 JSON 失败：%v", err))
		}
		if spec.Name != "" && spec.Name != f.name {
			return model.Preset{}, exitcode.Validation(fmt.Sprintf("JSON 内 name=%q 与命令行指定的预设名 %q 不一致", spec.Name, f.name))
		}
		preset := model.Preset{
			Name:        f.name,
			Description: spec.Description,
			Tags:        spec.Tags,
			Entries:     spec.Entries,
		}
		if err := preset.ValidateAndNormalize(); err != nil {
			return model.Preset{}, err
		}
		return preset, nil
	}

	entry, err := buildEntryFromFlags(f.entry)
	if err != nil {
		return model.Preset{}, err
	}
	preset := model.Preset{
		Name:        f.name,
		Description: f.desc,
		Tags:        f.tags,
		Entries:     []model.SourceEntry{entry},
	}
	if err := preset.ValidateAndNormalize(); err != nil {
		return model.Preset{}, err
	}
	return preset, nil
}

func buildEntryFromFlags(e entryFlags) (model.SourceEntry, error) {
	hasLocal := strings.TrimSpace(e.source) != ""
	hasGH := strings.TrimSpace(e.githubRepo) != ""
	if hasLocal && hasGH {
		return model.SourceEntry{}, exitcode.InvalidArg("--source（本地路径）与 --github（GitHub 源）互斥")
	}
	if !hasLocal && !hasGH {
		return model.SourceEntry{}, exitcode.InvalidArg("必须指定 --source <本地路径> 或 --github <owner/repo>")
	}

	ent := model.SourceEntry{
		ID:      e.entryID,
		Dest:    e.dest,
		Exclude: e.excludes,
	}
	if e.noDefaultExcludes {
		v := false
		ent.UseDefaultExcludes = &v
	}

	if hasLocal {
		return populateLocalEntry(ent, e)
	}
	return populateGitHubEntry(ent, e), nil
}

func populateLocalEntry(ent model.SourceEntry, e entryFlags) (model.SourceEntry, error) {
	ent.SourceType = model.SourceTypeLocal
	ent.Source = e.source
	ent.Kind = e.kind
	if ent.Kind != "" {
		return ent, nil
	}
	info, err := os.Lstat(e.source)
	if err != nil {
		return model.SourceEntry{}, exitcode.InvalidArg(fmt.Sprintf("本地源 %q 不存在，无法自动探测类型，请显式传入 --kind file|dir", e.source))
	}
	if info.IsDir() {
		ent.Kind = model.EntryKindDir
	} else {
		ent.Kind = model.EntryKindFile
	}
	return ent, nil
}

func populateGitHubEntry(ent model.SourceEntry, e entryFlags) model.SourceEntry {
	ent.SourceType = model.SourceTypeGitHub
	ent.Repo = e.githubRepo
	ent.Ref = e.githubRef
	ent.SubPath = e.githubSubPath
	ent.Kind = e.kind
	if ent.Kind == "" {
		ent.Kind = model.EntryKindDir
	}
	return ent
}

func (a *appContext) cmdPresetAddEntry(args []string) error {
	var (
		positional         []string
		ef                 entryFlags
		allowMissingSource bool
		writeOpts          store.WriteOptions
	)
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !strings.HasPrefix(arg, "-") {
			positional = append(positional, arg)
			continue
		}
		name, inline, hasInline := splitFlag(arg)
		switch name {
		case "--allow-missing-source":
			allowMissingSource = true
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
			if err := applyEntryFlag(&ef, args, &i, "preset add-entry"); err != nil {
				return err
			}
		}
	}
	if len(positional) != 1 {
		return exitcode.InvalidArg("用法：etpl preset add-entry <名称> (--source <PATH> | --github <owner/repo>) [条目参数...]")
	}
	ent, err := buildEntryFromFlags(ef)
	if err != nil {
		return err
	}
	if err := ent.ValidateAndNormalize(0); err != nil {
		return err
	}
	if !allowMissingSource {
		if err := checkLocalSourceExists([]model.SourceEntry{ent}); err != nil {
			return err
		}
	}

	st, _, err := a.openStore()
	if err != nil {
		return err
	}
	saved, err := st.AddEntry(positional[0], ent, writeOpts)
	if err != nil {
		return err
	}
	if a.jsonMode {
		return a.writeJSON(map[string]any{"dryRun": writeOpts.DryRun, "preset": saved})
	}
	if writeOpts.DryRun {
		_, _ = fmt.Fprintf(a.stdout, "[预演] 将向预设 %s 追加条目（版本 v%d）\n", saved.Name, saved.Version)
		return nil
	}
	_, _ = fmt.Fprintf(a.stdout, "已向预设 %s 追加条目（版本 v%d，共 %d 条目）\n", saved.Name, saved.Version, len(saved.Entries))
	return nil
}

func (a *appContext) cmdPresetRemoveEntry(args []string) error {
	var (
		positional []string
		entryID    string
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
		case "--entry-id":
			v, err := consumeFlagValue(args, &i, name, inline, hasInline)
			if err != nil {
				return err
			}
			entryID = v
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
			return exitcode.InvalidArg(fmt.Sprintf("preset remove-entry 不支持参数 %q", arg))
		}
	}
	if len(positional) != 1 || strings.TrimSpace(entryID) == "" {
		return exitcode.InvalidArg("用法：etpl preset remove-entry <名称> --entry-id <ID>")
	}
	st, _, err := a.openStore()
	if err != nil {
		return err
	}
	saved, err := st.RemoveEntry(positional[0], entryID, writeOpts)
	if err != nil {
		return err
	}
	if a.jsonMode {
		return a.writeJSON(map[string]any{"dryRun": writeOpts.DryRun, "preset": saved})
	}
	_, _ = fmt.Fprintf(a.stdout, "已从预设 %s 移除条目 %s（版本 v%d）\n", saved.Name, entryID, saved.Version)
	return nil
}
