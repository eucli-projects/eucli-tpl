package main

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"eucli-tpl-devtools/common/localinst"
	"eucli-tpl-devtools/common/toolutil"
)

const (
	testdataBuildTimeout = 90 * time.Second
	testdataRunTimeout   = 45 * time.Second
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("verify-testdata", flag.ContinueOnError)
	fs.SetOutput(stderr)
	root := fs.String("root", ".", "仓库根目录路径")
	skipBuild := fs.Bool("skip-build", false, "跳过编译并复用 dist/etpl(.exe)")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stdout, "用法: verify-testdata [--root <DIR>] [--skip-build]\n\n在独立临时沙箱验证 eucli-testdata 确定性、路径守卫、clean 清理，并以真实 etpl 二进制消费双源/冲突/坏源/压力样本。\n")
		fs.SetOutput(stdout)
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	absRoot, err := toolutil.CanonicalPath(*root)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "[verify-testdata] 无法解析 --root: %v\n", err)
		return 2
	}

	_, hasGit := os.Stat(filepath.Join(absRoot, ".git"))
	sess, err := localinst.NewSession(localinst.SessionOptions{
		Prefix:   "etpl-verify-testdata",
		RepoRoot: absRoot,
		SkipGit:  hasGit != nil,
	})
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "[verify-testdata] 创建隔离会话失败: %v\n", err)
		return 1
	}
	defer func() { _ = sess.Close() }()

	etplBin, err := prepareEtplBinary(absRoot, sess.TempDir, *skipBuild)
	if err != nil {
		sess.MarkFailed()
		_, _ = fmt.Fprintf(stderr, "[verify-testdata] FAIL: %v\n", err)
		return 1
	}
	genBin, err := buildTestdataCLI(absRoot, sess.TempDir)
	if err != nil {
		sess.MarkFailed()
		_, _ = fmt.Fprintf(stderr, "[verify-testdata] FAIL: %v\n", err)
		return 1
	}

	ghSrv := startMockGitHubServer()
	defer ghSrv.Close()

	if err := verifyGeneratorAndConsume(absRoot, sess, genBin, etplBin, ghSrv.URL); err != nil {
		sess.MarkFailed()
		_, _ = fmt.Fprintf(stderr, "[verify-testdata] FAIL: %v\n", err)
		return 1
	}
	if err := verifyNegativeGuards(absRoot, sess, genBin); err != nil {
		sess.MarkFailed()
		_, _ = fmt.Fprintf(stderr, "[verify-testdata] FAIL (negative-guards): %v\n", err)
		return 1
	}
	if err := sess.VerifyZeroPollution(); err != nil {
		sess.MarkFailed()
		_, _ = fmt.Fprintf(stderr, "[verify-testdata] FAIL (zero-pollution): %v\n", err)
		return 1
	}

	_, _ = fmt.Fprintln(stdout, "[verify-testdata] PASS (determinism + showcase/stress/conflict/broken consumption + guards + clean + zero pollution)")
	return 0
}

func runSubCmd(dir string, env []string, timeout time.Duration, bin string, args ...string) (string, string, int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = dir
	if len(env) > 0 {
		cmd.Env = env
	}
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err := cmd.Run()
	if err == nil {
		return outBuf.String(), errBuf.String(), 0, nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return outBuf.String(), errBuf.String(), exitErr.ExitCode(), nil
	}
	return outBuf.String(), errBuf.String(), -1, err
}

func prepareEtplBinary(absRoot, tempDir string, skipBuild bool) (string, error) {
	exeName := "etpl"
	if runtime.GOOS == "windows" {
		exeName += ".exe"
	}
	if skipBuild {
		candidate := filepath.Join(absRoot, "dist", exeName)
		if _, err := os.Stat(candidate); err == nil {
			return candidate, nil
		}
	}
	outBin := filepath.Join(tempDir, "bin", exeName)
	stdout, stderr, code, err := runSubCmd(absRoot, nil, testdataBuildTimeout, "go", "build", "-trimpath", "-o", outBin, "./cmd/etpl")
	if err != nil || code != 0 {
		return "", fmt.Errorf("构建 etpl 失败 (code=%d): %w\n%s%s", code, err, stdout, stderr)
	}
	return outBin, nil
}

func buildTestdataCLI(absRoot, tempDir string) (string, error) {
	exeName := "eucli-testdata"
	if runtime.GOOS == "windows" {
		exeName += ".exe"
	}
	outBin := filepath.Join(tempDir, "bin", exeName)
	stdout, stderr, code, err := runSubCmd(filepath.Join(absRoot, ".dev-tools"), nil, testdataBuildTimeout, "go", "build", "-o", outBin, "./cmd/eucli-testdata")
	if err != nil || code != 0 {
		return "", fmt.Errorf("构建 eucli-testdata 失败 (code=%d): %w\n%s%s", code, err, stdout, stderr)
	}
	return outBin, nil
}

func startMockGitHubServer() *httptest.Server {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range map[string]string{
		"acme-kits-sha1/go-base/main.go": "package main\n",
		"acme-kits-sha1/.git/HEAD":       "ignored",
	} {
		w, _ := zw.Create(name)
		_, _ = w.Write([]byte(body))
	}
	_ = zw.Close()
	zipBytes := buf.Bytes()

	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/acme/kits/contents/LICENSE":
			_, _ = w.Write([]byte("MIT\n"))
		case "/repos/acme/kits/zipball/main":
			_, _ = w.Write(zipBytes)
		default:
			http.NotFound(w, r)
		}
	}))
}

func verifyGeneratorAndConsume(absRoot string, sess *localinst.Session, genBin, etplBin, ghURL string) error {
	genA := filepath.Join(sess.DataDir, "showcase-a")
	genB := filepath.Join(sess.DataDir, "showcase-b")
	isolatedEnv := sess.IsolatedEnv(map[string]string{
		"GITHUB_TOKEN":          "",
		"GH_TOKEN":              "",
		"GH_CONFIG_DIR":         filepath.Join(sess.TempDir, "gh-config"),
		"XDG_STATE_HOME":        filepath.Join(sess.TempDir, "xdg-state"),
		"GH_NO_UPDATE_NOTIFIER": "1",
		"GH_PROMPT_DISABLED":    "1",
	})

	for _, outDir := range []string{genA, genB} {
		stdout, stderr, code, err := runSubCmd(sess.EmptyCWD, isolatedEnv, testdataRunTimeout, genBin,
			"generate", "--out", outDir, "--preset", "showcase", "--seed", "20261216",
			"--github-api-base", ghURL, "--repo-root", absRoot,
		)
		if err != nil || code != 0 {
			return fmt.Errorf("showcase 生成失败 (code=%d): %w\n%s%s", code, err, stdout, stderr)
		}
	}
	idxA, err := os.ReadFile(filepath.Join(genA, "data-dir", "index.json"))
	if err != nil {
		return fmt.Errorf("读取 showcase-a index.json 失败: %w", err)
	}
	idxB, err := os.ReadFile(filepath.Join(genB, "data-dir", "index.json"))
	if err != nil {
		return fmt.Errorf("读取 showcase-b index.json 失败: %w", err)
	}
	if !bytes.Equal(idxA, idxB) {
		return fmt.Errorf("同种子生成的 showcase index.json 不一致")
	}

	if err := verifyEtplConsumption(sess, isolatedEnv, etplBin, genA); err != nil {
		return err
	}

	stressOut := filepath.Join(sess.DataDir, "stress")
	stdout, stderr, code, err := runSubCmd(sess.EmptyCWD, isolatedEnv, testdataRunTimeout, genBin,
		"generate", "--out", stressOut, "--preset", "stress", "--seed", "777", "--count", "20", "--repo-root", absRoot,
	)
	if err != nil || code != 0 {
		return fmt.Errorf("stress 生成失败 (code=%d): %w\n%s%s", code, err, stdout, stderr)
	}
	stressData := filepath.Join(stressOut, "data-dir")
	stdout, stderr, code, err = runSubCmd(sess.EmptyCWD, isolatedEnv, testdataRunTimeout, etplBin, "--data-dir", stressData, "preset", "validate", "--all", "--json")
	if err != nil || code != 0 {
		return fmt.Errorf("stress validate 失败 (code=%d): %w\n%s%s", code, err, stdout, stderr)
	}

	for _, dirToClean := range []string{genA, genB, stressOut} {
		stdout, stderr, code, err := runSubCmd(sess.EmptyCWD, isolatedEnv, testdataRunTimeout, genBin, "clean", "--out", dirToClean, "--repo-root", absRoot)
		if err != nil || code != 0 {
			return fmt.Errorf("clean %s 失败 (code=%d): %w\n%s%s", dirToClean, code, err, stdout, stderr)
		}
		if _, statErr := os.Stat(dirToClean); !os.IsNotExist(statErr) {
			return fmt.Errorf("clean 后目录 %s 仍然存在", dirToClean)
		}
	}
	return nil
}

func verifyEtplConsumption(sess *localinst.Session, env []string, etplBin, genA string) error {
	dataDir := filepath.Join(genA, "data-dir")
	applyOut := filepath.Join(sess.TempDir, "applied-mixed")
	checks := [][]string{
		{"--data-dir", dataDir, "portal"},
		{"--data-dir", dataDir, "index", "verify", "--json"},
		{"--data-dir", dataDir, "preset", "validate", "--all", "--json"},
		{"--data-dir", dataDir, "search", "acme/kits", "--source-type", "github", "--json"},
		{"--data-dir", dataDir, "apply", "mixed-kit", "--to", applyOut, "--json"},
	}
	for _, cmdArgs := range checks {
		stdout, stderr, code, err := runSubCmd(sess.EmptyCWD, env, testdataRunTimeout, etplBin, cmdArgs...)
		if err != nil || code != 0 {
			return fmt.Errorf("etpl %v 失败 (code=%d): %w\n%s%s", cmdArgs, code, err, stdout, stderr)
		}
	}
	if _, err := os.Stat(filepath.Join(applyOut, "src", "main.go")); err != nil {
		return fmt.Errorf("mixed-kit 未写出 GitHub 子目录文件 src/main.go")
	}

	conflictTarget := filepath.Join(genA, "conflict-target")
	_, _, code, _ := runSubCmd(sess.EmptyCWD, env, testdataRunTimeout, etplBin, "--data-dir", dataDir, "apply", "base-local", "--to", conflictTarget)
	if code != 6 {
		return fmt.Errorf("期望冲突样本返回退出码 6，实际 %d", code)
	}
	if raw, _ := os.ReadFile(filepath.Join(conflictTarget, "README.md")); !strings.Contains(string(raw), "EXISTING_DO_NOT_OVERWRITE") {
		return fmt.Errorf("冲突样本 README.md 被破坏")
	}

	brokenDir := filepath.Join(genA, "broken-data-dir")
	_, _, code, _ = runSubCmd(sess.EmptyCWD, env, testdataRunTimeout, etplBin, "--data-dir", brokenDir, "apply", "broken-preset", "--to", filepath.Join(sess.TempDir, "broken-out"))
	if code != 5 {
		return fmt.Errorf("期望缺源样本返回退出码 5，实际 %d", code)
	}
	return nil
}

func verifyNegativeGuards(absRoot string, sess *localinst.Session, genBin string) error {
	foreign := filepath.Join(sess.DataDir, "foreign-dir")
	if err := os.MkdirAll(foreign, 0o755); err != nil {
		return err
	}
	sentinel := filepath.Join(foreign, "keep.txt")
	if err := os.WriteFile(sentinel, []byte("untouched"), 0o644); err != nil {
		return err
	}

	env := sess.IsolatedEnv(nil)
	badCalls := [][]string{
		{"generate", "--repo-root", absRoot, "--preset", "minimal"},
		{"generate", "--out", filepath.Join(absRoot, "illegal-inside"), "--repo-root", absRoot, "--preset", "minimal"},
		{"generate", "--out", foreign, "--repo-root", absRoot, "--preset", "minimal", "--reset"},
		{"clean", "--out", foreign, "--repo-root", absRoot},
	}
	for _, call := range badCalls {
		stdout, stderr, code, err := runSubCmd(sess.EmptyCWD, env, testdataRunTimeout, genBin, call...)
		if err == nil && code == 0 {
			return fmt.Errorf("非法调用 %v 竟返回成功: %s%s", call, stdout, stderr)
		}
	}
	raw, err := os.ReadFile(sentinel)
	if err != nil || string(raw) != "untouched" {
		return fmt.Errorf("受保护陌生目录文件被破坏")
	}
	return nil
}
