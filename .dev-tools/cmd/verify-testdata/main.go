package main

import (
	"bytes"
	"flag"
	"fmt"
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

	if err := verifyGeneratorAndConsume(absRoot, sandbox, etplBin); err != nil {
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

func verifyGeneratorAndConsume(absRoot, sandbox, etplBin string) error {
	devToolsDir := filepath.Join(absRoot, ".dev-tools")
	outShow1 := filepath.Join(sandbox, "show-1")
	outShow2 := filepath.Join(sandbox, "show-2")
	outStress := filepath.Join(sandbox, "stress")
	cleanCWD := filepath.Join(sandbox, "clean-cwd")
	if err := os.MkdirAll(cleanCWD, 0o755); err != nil {
		return err
	}

	// 1. Generate showcase twice with same seed and assert deterministic source content.
	for _, out := range []string{outShow1, outShow2} {
		stdout, stderr, code, err := toolutil.RunCmd(devToolsDir, nil,
			"go", "run", "./cmd/eucli-testdata", "generate",
			"--out", out, "--repo-root", absRoot, "--preset", "showcase", "--seed", "20261214",
		)
		if err != nil || code != 0 {
			return fmt.Errorf("eucli-testdata showcase 失败 (code=%d): %w\n%s%s", code, err, stdout, stderr)
		}
	}
	srcA, err := os.ReadFile(filepath.Join(outShow1, "sources", "docs-tree", "guides", "入门指南.md"))
	if err != nil {
		return err
	}
	srcB, err := os.ReadFile(filepath.Join(outShow2, "sources", "docs-tree", "guides", "入门指南.md"))
	if err != nil {
		return err
	}
	if !bytes.Equal(srcA, srcB) {
		return fmt.Errorf("同种子 showcase 源模板内容不一致")
	}

	// 2. Consume showcase with real etpl binary: validate, apply clean target, verify zero .git/.tmp leakage.
	dataDir := filepath.Join(outShow1, "data-dir")
	if err := assertCLI(cleanCWD, etplBin, 0, `"valid": true`, "--data-dir", dataDir, "preset", "validate", "--all", "--json"); err != nil {
		return err
	}
	cleanTarget := filepath.Join(sandbox, "applied-clean")
	if err := assertCLI(cleanCWD, etplBin, 0, `"createdCount": 3`, "--data-dir", dataDir, "apply", "repo-showcase", "--to", cleanTarget, "--json"); err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(cleanTarget, "docs", ".git")); !os.IsNotExist(err) {
		return fmt.Errorf(".git 目录泄漏到了目标目录")
	}
	if _, err := os.Stat(filepath.Join(cleanTarget, "docs", "noise.tmp")); !os.IsNotExist(err) {
		return fmt.Errorf("被排除的 noise.tmp 泄漏到了目标目录")
	}

	// 3. Consume preseeded-conflict-target with default fail policy -> exit 6 TARGET_CONFLICT and ZERO collateral writes!
	conflictTarget := filepath.Join(outShow1, "preseeded-conflict-target")
	if err := assertCLI(cleanCWD, etplBin, 6, "TARGET_CONFLICT", "--data-dir", dataDir, "apply", "repo-showcase", "--to", conflictTarget, "--json"); err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(conflictTarget, "docs")); !os.IsNotExist(err) {
		return fmt.Errorf("冲突拒写后残留了非预期 docs 目录")
	}

	// 4. Consume frozen broken-pointer (exit 5) & corrupt-state (exit 3).
	brokenDir := filepath.Join(outShow1, "broken-data")
	if err := assertCLI(cleanCWD, etplBin, 5, "SOURCE_NOT_FOUND", "--data-dir", brokenDir, "apply", "dangling-pointer", "--to", filepath.Join(sandbox, "unused"), "--json"); err != nil {
		return err
	}
	corruptDir := filepath.Join(outShow1, "corrupt-data")
	if err := assertCLI(cleanCWD, etplBin, 3, "CONFIG_INVALID", "--data-dir", corruptDir, "config", "show", "--json"); err != nil {
		return err
	}

	// 5. Generate & consume stress preset (30 files).
	stdout, stderr, code, err := toolutil.RunCmd(devToolsDir, nil,
		"go", "run", "./cmd/eucli-testdata", "generate",
		"--out", outStress, "--repo-root", absRoot, "--preset", "stress", "--seed", "20261214", "--count", "30",
	)
	if err != nil || code != 0 {
		return fmt.Errorf("eucli-testdata stress 失败 (code=%d): %w\n%s%s", code, err, stdout, stderr)
	}
	stressTarget := filepath.Join(sandbox, "applied-stress")
	if err := assertCLI(cleanCWD, etplBin, 0, `"createdCount": 30`, "--data-dir", filepath.Join(outStress, "data-dir"), "apply", "bulk-tree", "--to", stressTarget, "--json"); err != nil {
		return err
	}

	// 6. Verify zero CWD pollution.
	entries, err := os.ReadDir(cleanCWD)
	if err != nil {
		return err
	}
	if len(entries) != 0 {
		return fmt.Errorf("cleanCWD 被污染，发现 %d 个非预期文件", len(entries))
	}
	return nil
}

func assertCLI(cwd, bin string, wantExit int, wantSubstr string, args ...string) error {
	stdout, stderr, code, err := toolutil.RunCmd(cwd, nil, bin, args...)
	if err != nil {
		return fmt.Errorf("执行 etpl %v 失败: %w", args, err)
	}
	if code != wantExit {
		return fmt.Errorf("etpl %v 退出码=%d（期望 %d）\nstdout:\n%s\nstderr:\n%s", args, code, wantExit, stdout, stderr)
	}
	if wantSubstr != "" && !strings.Contains(stdout+stderr, wantSubstr) {
		return fmt.Errorf("etpl %v 输出缺少预期片段 %q\nstdout:\n%s\nstderr:\n%s", args, wantSubstr, stdout, stderr)
	}
	return nil
}
