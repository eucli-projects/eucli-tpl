package cli

import (
	"fmt"
	"strings"

	"eucli-tpl/internal/exitcode"
	"eucli-tpl/internal/model"
)

func (e *runtimeEnv) runConfig(args []string) error {
	if len(args) == 0 {
		return exitcode.InvalidArg("config 需要子命令：show / set / reset（运行 `etpl help config` 查看用法）")
	}
	switch args[0] {
	case "show":
		return e.runConfigShow(args[1:])
	case "set":
		return e.runConfigSet(args[1:])
	case "reset":
		return e.runConfigReset(args[1:])
	default:
		return exitcode.InvalidArg(fmt.Sprintf("未知 config 子命令 %q（可用：show / set / reset）", args[0]))
	}
}

func (e *runtimeEnv) runConfigShow(args []string) error {
	if len(args) > 0 {
		return exitcode.InvalidArg(fmt.Sprintf("config show 不接受多余参数：%v", args))
	}
	st, err := e.openStore()
	if err != nil {
		return err
	}
	cfg, err := st.LoadConfig()
	if err != nil {
		return err
	}
	if e.globals.jsonOutput {
		return e.emitJSON("config show", map[string]any{"config": cfg, "dataDir": st.Dir})
	}
	e.outf("数据目录：%s（来源：%s）\n", st.Dir.Path, st.Dir.Source)
	if st.Dir.IsOverride {
		e.outln("提示：当前使用显式覆盖的数据目录，而非默认便携目录。")
	}
	e.outf("版本：%d\n", cfg.Version)
	e.outf("maxFiles：%d\n", cfg.MaxFiles)
	e.outf("maxTotalBytes：%d\n", cfg.MaxTotalBytes)
	e.outf("defaultExcludes：%s\n", strings.Join(cfg.DefaultExcludes, ", "))
	return nil
}

type configSetOpts struct {
	changed           bool
	newExcludes       []string
	excludesSpecified bool
	clearExcludes     bool
	expectedVersion   *int64
	dryRun            bool
}

func parseConfigSetFlags(args []string, cfg *model.Config) (configSetOpts, error) {
	var opts configSetOpts
	pos, flags, err := parseCommandArgs(
		args,
		map[string]bool{
			"--max-files":        true,
			"--max-total-bytes":  true,
			"--default-exclude":  true,
			"--expected-version": true,
		},
		map[string]bool{
			"--dry-run":                true,
			"--clear-default-excludes": true,
		},
	)
	if err != nil {
		return opts, err
	}
	if len(pos) > 0 {
		return opts, exitcode.InvalidArg(fmt.Sprintf("config set 不接受位置参数：%v", pos))
	}
	for _, f := range flags {
		if err := applyParsedConfigFlag(f, cfg, &opts); err != nil {
			return opts, err
		}
	}
	return opts, nil
}

func applyParsedConfigFlag(f parsedFlag, cfg *model.Config, opts *configSetOpts) error {
	switch f.Name {
	case "--dry-run":
		opts.dryRun = true
	case "--clear-default-excludes":
		opts.clearExcludes = true
		opts.changed = true
	case "--max-files":
		v, err := parseIntFlag(f.Name, f.Value)
		if err != nil {
			return err
		}
		cfg.MaxFiles = v
		opts.changed = true
	case "--max-total-bytes":
		v, err := parseInt64Flag(f.Name, f.Value)
		if err != nil {
			return err
		}
		cfg.MaxTotalBytes = v
		opts.changed = true
	case "--default-exclude":
		if _, err := requireNonEmptyFlagVal(f.Name, f.Value); err != nil {
			return err
		}
		opts.newExcludes = append(opts.newExcludes, f.Value)
		opts.excludesSpecified = true
		opts.changed = true
	case "--expected-version":
		v, err := parseExpectedVersion(f.Value)
		if err != nil {
			return err
		}
		opts.expectedVersion = v
	}
	return nil
}

func (e *runtimeEnv) runConfigSet(args []string) error {
	st, err := e.openStore()
	if err != nil {
		return err
	}
	cfg, err := st.LoadConfig()
	if err != nil {
		return err
	}
	opts, err := parseConfigSetFlags(args, &cfg)
	if err != nil {
		return err
	}
	if opts.excludesSpecified && opts.clearExcludes {
		return exitcode.InvalidArg("--default-exclude 与 --clear-default-excludes 互斥")
	}
	if !opts.changed {
		return exitcode.InvalidArg("config set 至少需要指定一个待修改的配置项")
	}
	if opts.excludesSpecified {
		cfg.DefaultExcludes = opts.newExcludes
	} else if opts.clearExcludes {
		cfg.DefaultExcludes = []string{}
	}

	saved, err := st.SaveConfig(cfg, opts.expectedVersion, opts.dryRun)
	if err != nil {
		return err
	}
	if e.globals.jsonOutput {
		return e.emitJSON("config set", map[string]any{"dryRun": opts.dryRun, "config": saved})
	}
	if opts.dryRun {
		e.outf("[预演] 配置校验通过（目标版本：%d），未写入磁盘。\n", saved.Version)
		return nil
	}
	e.outf("配置已更新（版本：%d，目录：%s）。\n", saved.Version, st.Dir.Path)
	return nil
}

func (e *runtimeEnv) runConfigReset(args []string) error {
	pos, flags, err := parseCommandArgs(
		args,
		map[string]bool{"--expected-version": true},
		map[string]bool{"--yes": true, "--dry-run": true},
	)
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return exitcode.InvalidArg(fmt.Sprintf("config reset 不接受位置参数：%v", pos))
	}
	var (
		yes             bool
		dryRun          bool
		expectedVersion *int64
	)
	for _, f := range flags {
		switch f.Name {
		case "--yes":
			yes = true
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
	if !yes && !dryRun {
		return exitcode.InvalidArg("重置全局配置具有破坏性，请显式传入 --yes 确认（或先使用 --dry-run 预演）")
	}
	st, err := e.openStore()
	if err != nil {
		return err
	}
	saved, err := st.ResetConfig(expectedVersion, dryRun)
	if err != nil {
		return err
	}
	if e.globals.jsonOutput {
		return e.emitJSON("config reset", map[string]any{"dryRun": dryRun, "config": saved})
	}
	if dryRun {
		e.outf("[预演] 将重置为默认配置（目标版本：%d），未写入磁盘。\n", saved.Version)
		return nil
	}
	e.outf("配置已重置为默认值（版本：%d）。\n", saved.Version)
	return nil
}
