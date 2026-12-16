package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	euclitpl "eucli-tpl"
	"eucli-tpl/internal/datadir"
	"eucli-tpl/internal/exitcode"
	"eucli-tpl/internal/store"
)

type appContext struct {
	stdin        io.Reader
	stdout       io.Writer
	stderr       io.Writer
	jsonMode     bool
	dataDirSet   bool
	dataDirValue string
	stdinUsed    bool
}

type jsonEnvelope struct {
	OK    bool               `json:"ok"`
	Data  any                `json:"data,omitempty"`
	Error *exitcode.AppError `json:"error,omitempty"`
}

// Run is the main CLI entry point returning a semantic exit code.
func Run(rawArgs []string, stdin io.Reader, stdout, stderr io.Writer) int {
	app := &appContext{
		stdin:  stdin,
		stdout: stdout,
		stderr: stderr,
	}

	args, showHelp, showVersion, err := app.extractGlobalFlags(rawArgs)
	if err != nil {
		return app.writeError(err)
	}
	if showVersion {
		return app.cmdVersion()
	}
	if len(args) == 0 {
		_, _ = fmt.Fprint(app.stdout, mainHelpText())
		return exitcode.OK
	}

	cmd := strings.ToLower(args[0])
	rest := args[1:]
	if showHelp {
		return app.cmdHelp([]string{cmd})
	}

	var runErr error
	switch cmd {
	case "apply":
		runErr = app.cmdApply(rest)
	case "portal":
		runErr = app.cmdPortal(rest)
	case "preset":
		runErr = app.cmdPreset(rest)
	case "search":
		runErr = app.cmdSearch(rest)
	case "index":
		runErr = app.cmdIndex(rest)
	case "config":
		runErr = app.cmdConfig(rest)
	case "guide":
		runErr = app.cmdGuide(rest)
	case "version":
		return app.cmdVersion()
	case "help":
		return app.cmdHelp(rest)
	default:
		runErr = exitcode.InvalidArg(fmt.Sprintf("未知命令 %q；运行 etpl --help 查看可用命令", args[0]))
	}
	if runErr != nil {
		return app.writeError(runErr)
	}
	return exitcode.OK
}

func (a *appContext) extractGlobalFlags(raw []string) ([]string, bool, bool, error) {
	var (
		rest        []string
		showHelp    bool
		showVersion bool
	)
	for i := 0; i < len(raw); i++ {
		arg := raw[i]
		if arg == "--" {
			rest = append(rest, raw[i:]...)
			break
		}
		name, inline, hasInline := splitFlag(arg)
		switch name {
		case "--json":
			a.jsonMode = true
		case "--data-dir":
			val, err := consumeFlagValue(raw, &i, name, inline, hasInline)
			if err != nil {
				return nil, false, false, err
			}
			a.dataDirSet = true
			a.dataDirValue = val
		case "-v", "--version":
			if len(rest) == 0 {
				showVersion = true
			} else {
				rest = append(rest, arg)
			}
		case "-h", "--help":
			showHelp = true
		default:
			rest = append(rest, arg)
		}
	}
	return rest, showHelp, showVersion, nil
}

func (a *appContext) openStore() (*store.Store, datadir.Resolved, error) {
	res, err := datadir.Resolve(a.dataDirSet, a.dataDirValue)
	if err != nil {
		return nil, datadir.Resolved{}, err
	}
	return store.New(res), res, nil
}

func (a *appContext) writeJSON(data any) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(jsonEnvelope{OK: true, Data: data}); err != nil {
		return exitcode.InternalErr("输出 JSON 失败", err)
	}
	_, err := a.stdout.Write(buf.Bytes())
	return err
}

func (a *appContext) writeError(err error) int {
	appErr := exitcode.FromError(err)
	if a.jsonMode {
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", "  ")
		_ = enc.Encode(jsonEnvelope{OK: false, Error: appErr})
		_, _ = a.stdout.Write(buf.Bytes())
	} else {
		_, _ = fmt.Fprintf(a.stderr, "错误 [%s]：%s\n", appErr.Code, appErr.Message)
	}
	return appErr.ExitCode
}

func (a *appContext) cmdVersion() int {
	ver := euclitpl.Version()
	if a.jsonMode {
		_ = a.writeJSON(map[string]any{"name": "etpl", "version": ver})
		return exitcode.OK
	}
	_, _ = fmt.Fprintf(a.stdout, "etpl %s\n", ver)
	return exitcode.OK
}

func (a *appContext) cmdHelp(args []string) int {
	topic := ""
	if len(args) > 0 {
		topic = strings.ToLower(strings.TrimSpace(args[0]))
	}
	text, ok := helpFor(topic)
	if !ok {
		return a.writeError(exitcode.InvalidArg(fmt.Sprintf("未知帮助主题 %q；运行 etpl --help 查看总览", topic)))
	}
	_, _ = fmt.Fprint(a.stdout, text)
	return exitcode.OK
}

func (a *appContext) readFileOrStdin(path string) ([]byte, error) {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return nil, exitcode.InvalidArg("文件路径不能为空")
	}
	if trimmed == "-" {
		if a.stdinUsed {
			return nil, exitcode.InvalidArg("同一条命令只能从标准输入 '-' 读取一次")
		}
		a.stdinUsed = true
		data, err := io.ReadAll(a.stdin)
		if err != nil {
			return nil, exitcode.InternalErr(fmt.Sprintf("读取标准输入失败：%v", err), err)
		}
		return data, nil
	}
	data, err := os.ReadFile(trimmed)
	if err != nil {
		return nil, exitcode.InvalidArg(fmt.Sprintf("无法读取文件 %q：%v", trimmed, err))
	}
	return data, nil
}

func splitFlag(arg string) (string, string, bool) {
	if strings.HasPrefix(arg, "--") {
		if eq := strings.IndexByte(arg, '='); eq > 2 {
			return arg[:eq], arg[eq+1:], true
		}
	}
	return arg, "", false
}

func consumeFlagValue(args []string, idx *int, name, inlineVal string, hasInline bool) (string, error) {
	if hasInline {
		return inlineVal, nil
	}
	if *idx+1 >= len(args) {
		return "", exitcode.InvalidArg(fmt.Sprintf("%s 缺少参数值", name))
	}
	*idx++
	return args[*idx], nil
}

func parseInt64Flag(raw, name string) (int64, error) {
	v, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil {
		return 0, exitcode.InvalidArg(fmt.Sprintf("参数 %s 需要整数（收到 %q）", name, raw))
	}
	return v, nil
}

func parseIntFlag(raw, name string) (int, error) {
	v, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return 0, exitcode.InvalidArg(fmt.Sprintf("参数 %s 需要整数（收到 %q）", name, raw))
	}
	return v, nil
}
