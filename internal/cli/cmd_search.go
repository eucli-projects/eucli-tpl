package cli

import (
	"fmt"
	"strings"

	"eucli-tpl/internal/exitcode"
	"eucli-tpl/internal/search"
)

func (a *appContext) cmdSearch(args []string) error {
	var (
		opts       search.Options
		positional []string
	)
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !strings.HasPrefix(arg, "-") {
			positional = append(positional, arg)
			continue
		}
		name, inline, hasInline := splitFlag(arg)
		switch name {
		case "--source-type":
			v, err := consumeFlagValue(args, &i, name, inline, hasInline)
			if err != nil {
				return err
			}
			opts.SourceType = v
		case "--tag":
			v, err := consumeFlagValue(args, &i, name, inline, hasInline)
			if err != nil {
				return err
			}
			opts.Tag = v
		case "--case-sensitive":
			opts.CaseSensitive = true
		case "--limit":
			raw, err := consumeFlagValue(args, &i, name, inline, hasInline)
			if err != nil {
				return err
			}
			v, err := parseIntFlag(raw, name)
			if err != nil {
				return err
			}
			opts.Limit = v
		default:
			return exitcode.InvalidArg(fmt.Sprintf("search 不支持参数 %q", arg))
		}
	}
	if len(positional) == 0 {
		return exitcode.InvalidArg("用法：etpl search <关键词> [--source-type local|github] [--tag <TAG>] [--case-sensitive] [--limit N] [--json]")
	}
	opts.Query = strings.Join(positional, " ")

	st, _, err := a.openStore()
	if err != nil {
		return err
	}
	all, err := st.LoadPresets()
	if err != nil {
		return err
	}
	matches, err := search.Query(all, opts)
	if err != nil {
		return err
	}
	if a.jsonMode {
		return a.writeJSON(map[string]any{"query": opts.Query, "count": len(matches), "matches": matches})
	}
	if len(matches) == 0 {
		_, _ = fmt.Fprintf(a.stdout, "未找到匹配 %q 的模板预设\n", opts.Query)
		return nil
	}
	for _, m := range matches {
		_, _ = fmt.Fprintf(a.stdout, "%-24s [%-12s] (%s)  %s\n",
			m.Name, strings.Join(m.SourceTypes, "+"), strings.Join(m.MatchedIn, ","), m.Snippet)
	}
	return nil
}
