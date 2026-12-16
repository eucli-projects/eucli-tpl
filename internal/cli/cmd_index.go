package cli

import (
	"fmt"
	"strings"

	"eucli-tpl/internal/exitcode"
)

func (a *appContext) cmdIndex(args []string) error {
	sub := "show"
	rest := args
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		sub = strings.ToLower(args[0])
		rest = args[1:]
	}
	if len(rest) > 0 {
		return exitcode.InvalidArg(fmt.Sprintf("index %s 不支持多余参数 %q", sub, rest[0]))
	}

	st, _, err := a.openStore()
	if err != nil {
		return err
	}

	switch sub {
	case "show":
		idx, err := st.LoadIndex()
		if err != nil {
			return err
		}
		if a.jsonMode {
			return a.writeJSON(idx)
		}
		_, _ = fmt.Fprintf(a.stdout, "派生索引条目：%d 个（生成时间：%s）\n", len(idx.Entries), idx.GeneratedAt)
		for _, e := range idx.Entries {
			_, _ = fmt.Fprintf(a.stdout, "  %-22s v%-3d local:%d gh:%d\n", e.Name, e.Version, e.LocalCount, e.GitHubCount)
		}
		return nil

	case "verify":
		res, err := st.VerifyIndex()
		if err != nil {
			return err
		}
		if a.jsonMode {
			if !res.InSync {
				return exitcode.ConfigErr("INDEX_OUT_OF_SYNC", "派生索引与事实源不一致", nil).WithDetail("verify", res)
			}
			return a.writeJSON(res)
		}
		if res.InSync {
			_, _ = fmt.Fprintf(a.stdout, "索引一致：共 %d 个预设，index.json 与事实源完全同步\n", res.Presets)
			return nil
		}
		return exitcode.ConfigErr("INDEX_OUT_OF_SYNC", fmt.Sprintf("索引漂移：%s（请运行 etpl index rebuild）", strings.Join(res.Issues, "；")), nil)

	case "rebuild":
		idx, err := st.RebuildIndex()
		if err != nil {
			return err
		}
		if a.jsonMode {
			return a.writeJSON(idx)
		}
		_, _ = fmt.Fprintf(a.stdout, "已重建派生索引：共 %d 个预设\n", len(idx.Entries))
		return nil

	default:
		return exitcode.InvalidArg(fmt.Sprintf("index 未知子命令 %q（支持 show / verify / rebuild）", sub))
	}
}
