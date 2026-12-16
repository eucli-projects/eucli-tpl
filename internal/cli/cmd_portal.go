package cli

import (
	"fmt"
	"strings"

	"eucli-tpl/internal/exitcode"
	"eucli-tpl/internal/model"
	"eucli-tpl/internal/store"
)

type portalSpecInput struct {
	Content string `json:"content"`
}

type portalSetArgs struct {
	contentSet  bool
	contentVal  string
	contentFile string
	specFile    string
	writeOpts   store.WriteOptions
}

func (a *appContext) cmdPortal(args []string) error {
	sub := "show"
	rest := args
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		sub = strings.ToLower(args[0])
		rest = args[1:]
	}
	switch sub {
	case "show":
		return a.cmdPortalShow(rest)
	case "set":
		return a.cmdPortalSet(rest)
	case "clear":
		return a.cmdPortalClear(rest)
	default:
		return exitcode.InvalidArg(fmt.Sprintf("portal 未知子命令 %q（支持 show / set / clear）", sub))
	}
}

func (a *appContext) cmdPortalShow(args []string) error {
	rawMode := false
	for _, arg := range args {
		if arg == "--raw" {
			rawMode = true
			continue
		}
		return exitcode.InvalidArg(fmt.Sprintf("portal show 不支持参数 %q", arg))
	}
	st, _, err := a.openStore()
	if err != nil {
		return err
	}
	portal, err := st.LoadPortal()
	if err != nil {
		return err
	}
	if a.jsonMode {
		return a.writeJSON(portal)
	}
	if rawMode {
		_, err = fmt.Fprint(a.stdout, portal.Content)
		return err
	}
	if strings.TrimSpace(portal.Content) == "" {
		_, _ = fmt.Fprintln(a.stdout, "当前尚未撰写顶层导读。可用 `etpl portal set --content-file <文档>` 维护模板总目录，或用 `etpl preset list` 查看全部预设。")
		return nil
	}
	_, _ = fmt.Fprint(a.stdout, portal.Content)
	if !strings.HasSuffix(portal.Content, "\n") {
		_, _ = fmt.Fprintln(a.stdout)
	}
	return nil
}

func (a *appContext) cmdPortalSet(args []string) error {
	parsed, err := parsePortalSetArgs(args)
	if err != nil {
		return err
	}
	content, err := a.resolvePortalContent(parsed)
	if err != nil {
		return err
	}
	st, _, err := a.openStore()
	if err != nil {
		return err
	}
	saved, err := st.SavePortal(content, parsed.writeOpts)
	if err != nil {
		return err
	}
	if a.jsonMode {
		return a.writeJSON(map[string]any{"dryRun": parsed.writeOpts.DryRun, "portal": saved})
	}
	if parsed.writeOpts.DryRun {
		_, _ = fmt.Fprintf(a.stdout, "[预演] 将更新顶层导读至版本 v%d（%d 字节）\n", saved.Version, len(saved.Content))
		return nil
	}
	_, _ = fmt.Fprintf(a.stdout, "已更新顶层导读（版本 v%d，%d 字节）\n", saved.Version, len(saved.Content))
	return nil
}

func parsePortalSetArgs(args []string) (portalSetArgs, error) {
	var out portalSetArgs
	for i := 0; i < len(args); i++ {
		name, inline, hasInline := splitFlag(args[i])
		switch name {
		case "--content":
			v, err := consumeFlagValue(args, &i, name, inline, hasInline)
			if err != nil {
				return out, err
			}
			out.contentSet = true
			out.contentVal = v
		case "--content-file":
			v, err := consumeFlagValue(args, &i, name, inline, hasInline)
			if err != nil {
				return out, err
			}
			out.contentFile = v
		case "--spec-file", "--file":
			v, err := consumeFlagValue(args, &i, name, inline, hasInline)
			if err != nil {
				return out, err
			}
			out.specFile = v
		case "--expected-version":
			raw, err := consumeFlagValue(args, &i, name, inline, hasInline)
			if err != nil {
				return out, err
			}
			v, err := parseInt64Flag(raw, name)
			if err != nil {
				return out, err
			}
			out.writeOpts.ExpectedVersion = &v
		case "--dry-run":
			out.writeOpts.DryRun = true
		default:
			return out, exitcode.InvalidArg(fmt.Sprintf("portal set 不支持参数 %q", args[i]))
		}
	}
	return out, nil
}

func (a *appContext) resolvePortalContent(p portalSetArgs) (string, error) {
	sources := 0
	if p.contentSet {
		sources++
	}
	if p.contentFile != "" {
		sources++
	}
	if p.specFile != "" {
		sources++
	}
	if sources != 1 {
		return "", exitcode.InvalidArg("portal set 必须在 --content、--content-file、--spec-file 中且仅指定一种来源")
	}
	if p.contentSet {
		return p.contentVal, nil
	}
	if p.contentFile != "" {
		raw, err := a.readFileOrStdin(p.contentFile)
		if err != nil {
			return "", err
		}
		return string(raw), nil
	}
	raw, err := a.readFileOrStdin(p.specFile)
	if err != nil {
		return "", err
	}
	var spec portalSpecInput
	if err := model.DecodeStrictJSON(raw, &spec); err != nil {
		return "", exitcode.Validation(fmt.Sprintf("解析 portal JSON 失败：%v", err))
	}
	return spec.Content, nil
}

func (a *appContext) cmdPortalClear(args []string) error {
	var writeOpts store.WriteOptions
	for i := 0; i < len(args); i++ {
		name, inline, hasInline := splitFlag(args[i])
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
			return exitcode.InvalidArg(fmt.Sprintf("portal clear 不支持参数 %q", args[i]))
		}
	}
	st, _, err := a.openStore()
	if err != nil {
		return err
	}
	saved, err := st.ClearPortal(writeOpts)
	if err != nil {
		return err
	}
	if a.jsonMode {
		return a.writeJSON(map[string]any{"dryRun": writeOpts.DryRun, "portal": saved})
	}
	if writeOpts.DryRun {
		_, _ = fmt.Fprintf(a.stdout, "[预演] 将清空顶层导读至版本 v%d\n", saved.Version)
		return nil
	}
	_, _ = fmt.Fprintf(a.stdout, "已清空顶层导读（版本 v%d）\n", saved.Version)
	return nil
}
