package cli

import (
	"fmt"
	"strings"

	"eucli-tpl/internal/engine"
	"eucli-tpl/internal/exitcode"
	"eucli-tpl/internal/model"
)

func (e *runtimeEnv) runApply(args []string) error {
	if len(args) == 0 || strings.HasPrefix(args[0], "--") {
		return exitcode.InvalidArg("apply 需要位置参数：<预设名>（运行 `etpl help apply` 查看用法）")
	}
	presetName := args[0]
	rest := args[1:]

	var (
		targetDir      string
		conflictPolicy = model.ConflictFail
		dryRun         bool
	)

	for i := 0; i < len(rest); i++ {
		name, inline, hasInline := splitFlagToken(rest[i])
		switch name {
		case "--to":
			raw, err := resolveFlagVal(rest, &i, name, inline, hasInline)
			if err != nil {
				return err
			}
			targetDir = raw
		case "--on-conflict":
			raw, err := resolveFlagVal(rest, &i, name, inline, hasInline)
			if err != nil {
				return err
			}
			conflictPolicy = raw
		case "--dry-run":
			dryRun = true
		default:
			return exitcode.InvalidArg(fmt.Sprintf("apply 未知选项或参数：%s", rest[i]))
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
	if len(r.SkippedFiles) > 0 {
		e.outf("已跳过已有文件：%s\n", strings.Join(r.SkippedFiles, ", "))
	}
	if len(r.OverwrittenFiles) > 0 {
		e.outf("已显式覆写文件：%s\n", strings.Join(r.OverwrittenFiles, ", "))
	}
}
