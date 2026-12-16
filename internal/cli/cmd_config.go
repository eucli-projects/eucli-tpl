package cli

import (
	"fmt"
	"strings"

	"eucli-tpl/internal/datadir"
	"eucli-tpl/internal/exitcode"
	"eucli-tpl/internal/model"
	"eucli-tpl/internal/store"
)

func (a *appContext) cmdConfig(args []string) error {
	sub := "show"
	rest := args
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		sub = strings.ToLower(args[0])
		rest = args[1:]
	}
	st, resolved, err := a.openStore()
	if err != nil {
		return err
	}
	switch sub {
	case "show":
		return a.cmdConfigShow(st, resolved, rest)
	case "set":
		return a.cmdConfigSet(st, rest)
	case "reset":
		return a.cmdConfigReset(st, rest)
	default:
		return exitcode.InvalidArg(fmt.Sprintf("config 未知子命令 %q（支持 show / set / reset）", sub))
	}
}

func (a *appContext) cmdConfigShow(st *store.Store, resolved datadir.Resolved, rest []string) error {
	if len(rest) > 0 {
		return exitcode.InvalidArg(fmt.Sprintf("config show 不支持参数 %q", rest[0]))
	}
	cfg, err := st.LoadConfig()
	if err != nil {
		return err
	}
	if a.jsonMode {
		return a.writeJSON(map[string]any{"dataDir": resolved, "config": cfg})
	}
	_, _ = fmt.Fprintf(a.stdout, "数据目录:          %s（来源：%s）\n", resolved.Path, resolved.Source)
	_, _ = fmt.Fprintf(a.stdout, "最大文件数:        %d\n", cfg.MaxFiles)
	_, _ = fmt.Fprintf(a.stdout, "落盘总字节上限:    %d\n", cfg.MaxTotalBytes)
	_, _ = fmt.Fprintf(a.stdout, "下载体积上限(B):   %d\n", cfg.MaxDownloadBytes)
	_, _ = fmt.Fprintf(a.stdout, "GitHub API 地址:   %s\n", cfg.GitHubAPIBase)
	_, _ = fmt.Fprintf(a.stdout, "GitHub 超时(ms):   %d\n", cfg.GitHubTimeoutMs)
	_, _ = fmt.Fprintf(a.stdout, "默认排除模式:      %s\n", strings.Join(cfg.DefaultExcludes, ", "))
	return nil
}

func (a *appContext) cmdConfigSet(st *store.Store, rest []string) error {
	cfg, err := st.LoadConfig()
	if err != nil {
		return err
	}
	changed, dryRun, err := parseConfigSetArgs(rest, &cfg)
	if err != nil {
		return err
	}
	if !changed {
		return exitcode.InvalidArg("config set 未指定任何配置项")
	}
	saved, err := st.SaveConfig(cfg, dryRun)
	if err != nil {
		return err
	}
	if a.jsonMode {
		return a.writeJSON(map[string]any{"dryRun": dryRun, "config": saved})
	}
	if dryRun {
		_, _ = fmt.Fprintln(a.stdout, "[预演] 全局配置校验通过")
		return nil
	}
	_, _ = fmt.Fprintln(a.stdout, "已更新全局便携配置")
	return nil
}

func parseConfigSetArgs(rest []string, cfg *model.Config) (bool, bool, error) {
	changed := false
	dryRun := false
	for i := 0; i < len(rest); i++ {
		name, inline, hasInline := splitFlag(rest[i])
		switch name {
		case "--dry-run":
			dryRun = true
		case "--max-files", "--max-total-bytes", "--max-download-bytes", "--github-api-base", "--github-timeout-ms", "--add-exclude", "--remove-exclude":
			raw, err := consumeFlagValue(rest, &i, name, inline, hasInline)
			if err != nil {
				return false, false, err
			}
			if err := applyConfigFlag(cfg, name, raw); err != nil {
				return false, false, err
			}
			changed = true
		default:
			return false, false, exitcode.InvalidArg(fmt.Sprintf("config set 不支持参数 %q", rest[i]))
		}
	}
	return changed, dryRun, nil
}

func applyConfigFlag(cfg *model.Config, name, raw string) error {
	switch name {
	case "--max-files":
		v, err := parseIntFlag(raw, name)
		if err != nil {
			return err
		}
		cfg.MaxFiles = v
	case "--max-total-bytes":
		v, err := parseInt64Flag(raw, name)
		if err != nil {
			return err
		}
		cfg.MaxTotalBytes = v
	case "--max-download-bytes":
		v, err := parseInt64Flag(raw, name)
		if err != nil {
			return err
		}
		cfg.MaxDownloadBytes = v
	case "--github-api-base":
		cfg.GitHubAPIBase = strings.TrimSpace(raw)
	case "--github-timeout-ms":
		v, err := parseIntFlag(raw, name)
		if err != nil {
			return err
		}
		cfg.GitHubTimeoutMs = v
	case "--add-exclude":
		cfg.DefaultExcludes = appendUniqueExclude(cfg.DefaultExcludes, raw)
	case "--remove-exclude":
		cfg.DefaultExcludes = removeExclude(cfg.DefaultExcludes, raw)
	}
	return nil
}

func appendUniqueExclude(list []string, pat string) []string {
	for _, x := range list {
		if x == pat {
			return list
		}
	}
	return append(list, pat)
}

func removeExclude(list []string, pat string) []string {
	out := make([]string, 0, len(list))
	for _, x := range list {
		if x != pat {
			out = append(out, x)
		}
	}
	return out
}

func (a *appContext) cmdConfigReset(st *store.Store, rest []string) error {
	dryRun := false
	for _, arg := range rest {
		if arg == "--dry-run" {
			dryRun = true
			continue
		}
		return exitcode.InvalidArg(fmt.Sprintf("config reset 不支持参数 %q", arg))
	}
	saved, err := st.ResetConfig(dryRun)
	if err != nil {
		return err
	}
	if a.jsonMode {
		return a.writeJSON(map[string]any{"dryRun": dryRun, "config": saved})
	}
	if dryRun {
		_, _ = fmt.Fprintln(a.stdout, "[预演] 将恢复默认配置")
		return nil
	}
	_, _ = fmt.Fprintln(a.stdout, "已恢复默认便携配置")
	return nil
}
