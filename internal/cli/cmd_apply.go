package cli

import (
	"context"
	"fmt"
	"strings"

	"eucli-tpl/internal/engine"
	"eucli-tpl/internal/exitcode"
	"eucli-tpl/internal/github"
	"eucli-tpl/internal/model"
)

func (a *appContext) cmdApply(args []string) error {
	var (
		positional     []string
		targetDir      string
		conflictPolicy = model.ConflictFail
		dryRun         bool
	)
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !strings.HasPrefix(arg, "-") {
			positional = append(positional, arg)
			continue
		}
		name, inline, hasInline := splitFlag(arg)
		switch name {
		case "--to":
			v, err := consumeFlagValue(args, &i, name, inline, hasInline)
			if err != nil {
				return err
			}
			targetDir = v
		case "--on-conflict":
			v, err := consumeFlagValue(args, &i, name, inline, hasInline)
			if err != nil {
				return err
			}
			conflictPolicy = v
		case "--dry-run":
			dryRun = true
		default:
			return exitcode.InvalidArg(fmt.Sprintf("apply 不支持参数 %q", arg))
		}
	}

	if len(positional) != 1 || strings.TrimSpace(targetDir) == "" {
		return exitcode.InvalidArg("用法：etpl apply <预设名> --to <目标目录> [--on-conflict fail|skip|overwrite] [--dry-run] [--json]")
	}

	st, _, err := a.openStore()
	if err != nil {
		return err
	}
	cfg, err := st.LoadConfig()
	if err != nil {
		return err
	}
	preset, err := st.GetPreset(positional[0])
	if err != nil {
		return err
	}

	fetcher := github.NewHTTPFetcher(github.NewAutoTokenResolver())
	plan, cleanup, err := engine.PrepareAndPlan(context.Background(), preset, cfg, targetDir, conflictPolicy, fetcher)
	defer cleanup()
	if err != nil {
		return err
	}

	if dryRun {
		if a.jsonMode {
			return a.writeJSON(map[string]any{"dryRun": true, "plan": plan})
		}
		_, _ = fmt.Fprintf(a.stdout, "[预演] 预设 %s -> %s（新增 %d，跳过 %d，覆写 %d，共 %d 字节）\n",
			plan.Preset, plan.TargetDir, plan.CreateCount, plan.SkipCount, plan.OverwriteCount, plan.WriteBytes)
		for _, f := range plan.Files {
			_, _ = fmt.Fprintf(a.stdout, "  [%-9s] %s (%d B)\n", f.Action, f.RelPath, f.SizeBytes)
		}
		return nil
	}

	receipt, err := engine.Apply(plan)
	if err != nil {
		return err
	}
	if a.jsonMode {
		return a.writeJSON(map[string]any{"dryRun": false, "receipt": receipt})
	}
	_, _ = fmt.Fprintf(a.stdout, "应用完成：%s -> %s（新建目录 %d，写入文件 %d，跳过 %d，覆写 %d，总计 %d 字节）\n",
		receipt.Preset, receipt.TargetDir, receipt.CreatedDirs, receipt.CreatedCount, receipt.SkippedCount, receipt.OverwrittenCount, receipt.WrittenBytes)
	return nil
}
