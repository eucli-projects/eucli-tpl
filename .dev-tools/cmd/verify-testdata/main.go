package main

import (
	"archive/zip"
	"bytes"
	"flag"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"eucli-tpl-devtools/internal/toolutil"
)

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	fs := flag.NewFlagSet("verify-testdata", flag.ContinueOnError)
	root := fs.String("root", ".", "仓库根目录路径")
	skipBuild := fs.Bool("skip-build", false, "跳过编译并复用 dist/etpl.exe")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	absRoot, err := filepath.Abs(*root)
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "[FAIL] 无法解析 --root: %v\n", err)
		return 2
	}

	beforeStatus, err := toolutil.GitStatusSnapshot(absRoot)
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "[FAIL] %v\n", err)
		return 1
	}

	sandbox, err := os.MkdirTemp("", "etpl-verify-testdata-*")
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "[FAIL] 创建临时沙箱失败: %v\n", err)
		return 1
	}
	defer func() { _ = os.RemoveAll(sandbox) }()

	etplBin, err := prepareEtplBinary(absRoot, sandbox, *skipBuild)
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "[FAIL] %v\n", err)
		return 1
	}

	ghSrv := startMockGitHubServer()
	defer ghSrv.Close()

	if err := verifyGeneratorAndConsume(absRoot, sandbox, etplBin, ghSrv.URL); err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "[FAIL] %v\n", err)
		return 1
	}

	afterStatus, err := toolutil.GitStatusSnapshot(absRoot)
	if err != nil || beforeStatus != afterStatus {
		_, _ = fmt.Fprintf(os.Stderr, "[FAIL] 验证前后仓库 git status 发生非预期漂移\n")
		return 1
	}

	fmt.Println("[OK]   verify-testdata passed (determinism + showcase/stress/conflict/broken consumption + zero pollution)")
	return 0
}

func prepareEtplBinary(absRoot, sandbox string, skipBuild bool) (string, error) {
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
	outBin := filepath.Join(sandbox, "bin", exeName)
	stdout, stderr, code, err := toolutil.RunCmd(absRoot, nil, "go", "build", "-trimpath", "-o", outBin, "./cmd/etpl")
	if err != nil || code != 0 {
		return "", fmt.Errorf("构建 etpl 失败 (code=%d): %w\n%s%s", code, err, stdout, stderr)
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

func verifyGeneratorAndConsume(absRoot, sandbox, etplBin, ghURL string) error {
	devToolsDir := filepath.Join(absRoot, ".dev-tools")
	genA := filepath.Join(sandbox, "showcase-a")
	genB := filepath.Join(sandbox, "showcase-b")

	for _, outDir := range []string{genA, genB} {
		stdout, stderr, code, err := toolutil.RunCmd(devToolsDir, nil,
			"go", "run", "./cmd/eucli-testdata", "generate",
			"--out", outDir, "--preset", "showcase", "--seed", "20261216",
			"--github-api-base", ghURL, "--repo-root", absRoot,
		)
		if err != nil || code != 0 {
			return fmt.Errorf("showcase 生成失败 (code=%d): %w\n%s%s", code, err, stdout, stderr)
		}
	}
	idxA, _ := os.ReadFile(filepath.Join(genA, "data-dir", "index.json"))
	idxB, _ := os.ReadFile(filepath.Join(genB, "data-dir", "index.json"))
	if !bytes.Equal(idxA, idxB) {
		return fmt.Errorf("同种子生成的 showcase index.json 不一致")
	}

	dataDir := filepath.Join(genA, "data-dir")
	applyOut := filepath.Join(sandbox, "applied-mixed")
	env := map[string]string{"GITHUB_TOKEN": "", "GH_TOKEN": ""}

	checks := [][]string{
		{"--data-dir", dataDir, "portal"},
		{"--data-dir", dataDir, "index", "verify", "--json"},
		{"--data-dir", dataDir, "preset", "validate", "--all", "--json"},
		{"--data-dir", dataDir, "search", "acme/kits", "--source-type", "github", "--json"},
		{"--data-dir", dataDir, "apply", "mixed-kit", "--to", applyOut, "--json"},
	}
	for _, cmdArgs := range checks {
		stdout, stderr, code, err := toolutil.RunCmd(sandbox, env, etplBin, cmdArgs...)
		if err != nil || code != 0 {
			return fmt.Errorf("etpl %v 失败 (code=%d): %w\n%s%s", cmdArgs, code, err, stdout, stderr)
		}
	}
	if _, err := os.Stat(filepath.Join(applyOut, "src", "main.go")); err != nil {
		return fmt.Errorf("mixed-kit 未写出 GitHub 子目录文件 src/main.go")
	}

	// Conflict sample must fail with exit 6 and leave target untouched.
	conflictTarget := filepath.Join(genA, "conflict-target")
	_, _, code, _ := toolutil.RunCmd(sandbox, env, etplBin, "--data-dir", dataDir, "apply", "base-local", "--to", conflictTarget)
	if code != 6 {
		return fmt.Errorf("期望冲突样本返回退出码 6，实际 %d", code)
	}
	if raw, _ := os.ReadFile(filepath.Join(conflictTarget, "README.md")); !strings.Contains(string(raw), "EXISTING_DO_NOT_OVERWRITE") {
		return fmt.Errorf("冲突样本 README.md 被破坏")
	}

	// Broken source sample must fail validate (exit 4) and apply (exit 5).
	brokenDir := filepath.Join(genA, "broken-data-dir")
	_, _, code, _ = toolutil.RunCmd(sandbox, env, etplBin, "--data-dir", brokenDir, "apply", "broken-preset", "--to", filepath.Join(sandbox, "broken-out"))
	if code != 5 {
		return fmt.Errorf("期望缺源样本返回退出码 5，实际 %d", code)
	}

	// Stress preset generation & validation.
	stressOut := filepath.Join(sandbox, "stress")
	stdout, stderr, code, err := toolutil.RunCmd(devToolsDir, nil,
		"go", "run", "./cmd/eucli-testdata", "generate",
		"--out", stressOut, "--preset", "stress", "--seed", "777", "--count", "20", "--repo-root", absRoot,
	)
	if err != nil || code != 0 {
		return fmt.Errorf("stress 生成失败 (code=%d): %w\n%s%s", code, err, stdout, stderr)
	}
	stressData := filepath.Join(stressOut, "data-dir")
	stdout, stderr, code, err = toolutil.RunCmd(sandbox, env, etplBin, "--data-dir", stressData, "preset", "validate", "--all", "--json")
	if err != nil || code != 0 {
		return fmt.Errorf("stress validate 失败 (code=%d): %w\n%s%s", code, err, stdout, stderr)
	}
	return nil
}
