package cli

import (
	"strings"

	"eucli-tpl/internal/engine"
	"eucli-tpl/internal/exitcode"
	"eucli-tpl/internal/model"
)

func (e *runtimeEnv) runApply(args []string) error {
	pos, flags, err := parseCommandArgs(
		args,
		map[string]bool{
			"--to":          true,
			"--on-conflict": true,
		},
		map[string]bool{"--dry-run": true},
	)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return exitcode.InvalidArg("apply 需要唯一位置参数：<预设名>（运行 `etpl help apply` 查看用法）")
	}
	presetName := pos[0]

	var (
		targetDir      string
		conflictPolicy = model.ConflictFail
		dryRun         bool
	)
	for _, f := range flags {
		switch f.Name {
		case "--to":
			if _, err := requireNonEmptyFlagVal(f.Name, f.Value); err != nil {
				return err
			}
			targetDir = f.Value
		case "--on-conflict":
			if _, err := requireNonEmptyFlagVal(f.Name, f.Value); err != nil {
				return err
			}
			conflictPolicy = f.Value
		case "--dry-run":
			dryRun = true
		}
	}

	if strings.TrimSpace(targetDir) == "" {
		return exitcode.InvalidArg("apply 必须显式指定 --to <目标目录>（拒绝隐式写入当前目录）")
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

	plan, err := engine.Plan(presets, cfg, presetName, targetDir, conflictPolicy)
	if err != nil {
		return err
	}

	if dryRun {
		if e.globals.jsonOutput {
			return e.emitJSON("apply", map[string]any{"dryRun": true, "plan": plan})
		}
		printPlan(e, plan, true)
		return nil
	}

	receipt, err := engine.Apply(plan)
	if err != nil {
		return err
	}

	if e.globals.jsonOutput {
		return e.emitJSON("apply", map[string]any{"dryRun": false, "receipt": receipt})
	}
	printReceipt(e, receipt)
	return nil
}

func printPlan(e *runtimeEnv, plan *engine.MaterializePlan, isDryRun bool) {
	prefix := ""
	if isDryRun {
		prefix = "[预演] "
	}
	e.outf("%s模板实例化计划：%s\n", prefix, plan.Preset)
	if plan.Description != "" {
		e.outf("说明：%s\n", plan.Description)
	}
	e.outf("展开链路：%s\n", strings.Join(plan.ResolvedPresets, " -> "))
	if plan.TargetDir != "" {
		e.outf("目标目录：%s（冲突策略：%s）\n", plan.TargetDir, plan.ConflictPolicy)
	}
	e.outf("汇总：目录 %d 个 ｜ 文件 %d 个（新建 %d / 跳过 %d / 覆写 %d）｜ 预计写入 %d 字节\n",
		len(plan.Dirs), len(plan.Files), plan.CreateCount, plan.SkipCount, plan.OverwriteCount, plan.WriteBytes)
	if len(plan.Dirs) > 0 {
		e.outln("目录明细：")
		for _, d := range plan.Dirs {
			e.outf("  [DIR]    %s/\n", d.RelPath)
		}
	}
	if len(plan.Files) > 0 {
		e.outln("文件明细：")
		for _, f := range plan.Files {
			e.outf("  [%s] %s (%d bytes) <- %s\n", strings.ToUpper(f.Action), f.RelPath, f.SizeBytes, f.SourcePath)
		}
	}
}

func printReceipt(e *runtimeEnv, r *engine.ApplyReceipt) {
	e.outf("初始化完成：%s -> %s\n", r.Preset, r.TargetDir)
	e.outf("策略：%s ｜ 新建目录 %d 个 ｜ 新建文件 %d 个 ｜ 跳过 %d 个 ｜ 覆写 %d 个 ｜ 共写入 %d 字节\n",
		r.ConflictPolicy, r.CreatedDirs, r.CreatedCount, r.SkippedCount, r.OverwrittenCount, r.WrittenBytes)
	printPathList(e, "已跳过已有文件", r.SkippedFiles)
	printPathList(e, "已显式覆写文件", r.OverwrittenFiles)
}

func printPathList(e *runtimeEnv, label string, paths []string) {
	if len(paths) == 0 {
		return
	}
	if len(paths) <= 3 {
		e.outf("%s：%s\n", label, strings.Join(paths, ", "))
		return
	}
	e.outf("%s（共 %d 项）：\n", label, len(paths))
	for _, p := range paths {
		e.outf("  - %s\n", p)
	}
}
