package tests

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"eucli-tpl/internal/exitcode"
	"eucli-tpl/internal/model"
)

func buildETPL(t *testing.T, outPath string) string {
	t.Helper()
	if runtime.GOOS == "windows" && !strings.HasSuffix(outPath, ".exe") {
		outPath += ".exe"
	}
	cmd := exec.Command("go", "build", "-trimpath", "-o", outPath, "./cmd/etpl")
	cmd.Dir = ".."
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("failed to build etpl: %v\n%s", err, string(out))
	}
	return outPath
}

type cliRunResult struct {
	ExitCode int
	Stdout   string
	Stderr   string
}

func runCLI(t *testing.T, bin, cwd, stdin string, args ...string) cliRunResult {
	t.Helper()
	cmd := exec.Command(bin, args...)
	cmd.Dir = cwd
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	env := make([]string, 0, len(os.Environ()))
	for _, kv := range os.Environ() {
		if strings.HasPrefix(strings.ToUpper(kv), model.DataDirEnvVar+"=") {
			continue
		}
		env = append(env, kv)
	}
	cmd.Env = env

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()

	code := 0
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			code = exitErr.ExitCode()
		} else {
			t.Fatalf("failed to execute etpl: %v", err)
		}
	}
	return cliRunResult{
		ExitCode: code,
		Stdout:   stdout.String(),
		Stderr:   stderr.String(),
	}
}

func mustWrite(t *testing.T, p, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestE2EFullTemplateLifecycleAndSafetyRedlines(t *testing.T) {
	tmp := t.TempDir()
	binDir := filepath.Join(tmp, "bin")
	cwdDir := filepath.Join(tmp, "empty-cwd")
	tplRoot := filepath.Join(tmp, "templates")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(cwdDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// Prepare source templates (file + directory tree with .git noise).
	gitAttrSrc := filepath.Join(tplRoot, "common", ".gitattributes")
	docsDirSrc := filepath.Join(tplRoot, "doc-skeleton")
	mustWrite(t, gitAttrSrc, "* text=auto eol=lf\n")
	mustWrite(t, filepath.Join(docsDirSrc, "README.md"), "# 文档总索引\n")
	mustWrite(t, filepath.Join(docsDirSrc, "guide", "start.md"), "起步指南 v1\n")
	mustWrite(t, filepath.Join(docsDirSrc, ".git", "config"), "[core]\n")
	mustWrite(t, filepath.Join(docsDirSrc, "scratch.bak"), "ignore me\n")

	etplBin := buildETPL(t, filepath.Join(binDir, "etpl"))

	// 1. Version & guide.
	res := runCLI(t, etplBin, cwdDir, "", "--version")
	if res.ExitCode != 0 || !strings.Contains(res.Stdout, "0.1.0") {
		t.Fatalf("unexpected --version: %+v", res)
	}
	res = runCLI(t, etplBin, cwdDir, "", "guide", "safety")
	if res.ExitCode != 0 || !strings.Contains(res.Stdout, "O_CREATE|O_EXCL") {
		t.Fatalf("unexpected guide safety: %+v", res)
	}

	// 2. Register single-file preset via CLI shortcut.
	res = runCLI(t, etplBin, cwdDir, "",
		"preset", "set", "git-base",
		"--source", gitAttrSrc,
		"--desc", "标准 Git 换行基线",
		"--tag", "git",
	)
	if res.ExitCode != 0 {
		t.Fatalf("preset set git-base failed: %+v", res)
	}

	// 3. Register composite directory-tree preset via --file - (stdin).
	repoPresetJSON, _ := json.Marshal(map[string]any{
		"description": "新仓库完整初始骨架",
		"tags":        []string{"repo", "docs"},
		"includes":    []string{"git-base"},
		"entries": []map[string]any{{
			"id":      "docs-dir",
			"kind":    "dir",
			"source":  docsDirSrc,
			"dest":    "docs",
			"exclude": []string{"*.bak"},
		}},
	})
	res = runCLI(t, etplBin, cwdDir, string(repoPresetJSON), "preset", "set", "new-repo", "--file", "-")
	if res.ExitCode != 0 {
		t.Fatalf("preset set new-repo via stdin failed: %+v", res)
	}

	// Validate all presets.
	res = runCLI(t, etplBin, cwdDir, "", "preset", "validate", "--all", "--json")
	if res.ExitCode != 0 {
		t.Fatalf("preset validate failed: %+v", res)
	}

	// 4. Dry-run creates ZERO files in target.
	target1 := filepath.Join(tmp, "proj-1")
	res = runCLI(t, etplBin, cwdDir, "", "apply", "new-repo", "--to", target1, "--dry-run", "--json")
	if res.ExitCode != 0 {
		t.Fatalf("apply --dry-run failed: %+v", res)
	}
	if _, err := os.Stat(target1); !os.IsNotExist(err) {
		t.Fatalf("dry-run must not create target directory")
	}

	// 5. Real apply generates exact structure and excludes .git and *.bak.
	res = runCLI(t, etplBin, cwdDir, "", "apply", "new-repo", "--to", target1, "--json")
	if res.ExitCode != 0 {
		t.Fatalf("apply new-repo failed: %+v", res)
	}
	if b, err := os.ReadFile(filepath.Join(target1, ".gitattributes")); err != nil || string(b) != "* text=auto eol=lf\n" {
		t.Fatalf("missing or wrong .gitattributes: err=%v body=%q", err, string(b))
	}
	if b, err := os.ReadFile(filepath.Join(target1, "docs", "guide", "start.md")); err != nil || string(b) != "起步指南 v1\n" {
		t.Fatalf("missing or wrong docs/guide/start.md: err=%v body=%q", err, string(b))
	}
	if _, err := os.Stat(filepath.Join(target1, "docs", ".git")); !os.IsNotExist(err) {
		t.Fatalf(".git should not be copied")
	}
	if _, err := os.Stat(filepath.Join(target1, "docs", "scratch.bak")); !os.IsNotExist(err) {
		t.Fatalf("scratch.bak should be excluded")
	}

	// 6. Re-applying onto existing target with default fail policy MUST fail with exit 6!
	res = runCLI(t, etplBin, cwdDir, "", "apply", "new-repo", "--to", target1, "--json")
	if res.ExitCode != exitcode.Conflict || !strings.Contains(res.Stdout, "TARGET_CONFLICT") {
		t.Fatalf("expected TARGET_CONFLICT exit 6 on re-apply, got: %+v", res)
	}

	// 7. Pointer live sync: edit source start.md -> apply to proj-2 gets v2 immediately!
	mustWrite(t, filepath.Join(docsDirSrc, "guide", "start.md"), "起步指南 v2 实时同步\n")
	target2 := filepath.Join(tmp, "proj-2")
	res = runCLI(t, etplBin, cwdDir, "", "apply", "new-repo", "--to", target2)
	if res.ExitCode != 0 {
		t.Fatalf("apply to proj-2 failed: %+v", res)
	}
	if b, err := os.ReadFile(filepath.Join(target2, "docs", "guide", "start.md")); err != nil || string(b) != "起步指南 v2 实时同步\n" {
		t.Fatalf("pointer did not pick up live source update: err=%v body=%q", err, string(b))
	}

	// 8. Partial existing target with --on-conflict skip fills only missing file without touching custom edits.
	mustWrite(t, filepath.Join(target1, ".gitattributes"), "# custom user edit\n")
	if err := os.Remove(filepath.Join(target1, "docs", "guide", "start.md")); err != nil {
		t.Fatal(err)
	}
	res = runCLI(t, etplBin, cwdDir, "", "apply", "new-repo", "--to", target1, "--on-conflict", "skip", "--json")
	if res.ExitCode != 0 || !strings.Contains(res.Stdout, `"createdCount": 1`) || !strings.Contains(res.Stdout, `"skippedCount": 2`) {
		t.Fatalf("apply --on-conflict skip unexpected result: %+v", res)
	}
	if b, _ := os.ReadFile(filepath.Join(target1, ".gitattributes")); string(b) != "# custom user edit\n" {
		t.Fatalf("skip overwrote custom edit: %q", string(b))
	}

	// 9. Optimistic lock & referential integrity return exit 6.
	res = runCLI(t, etplBin, cwdDir, "", "preset", "remove", "git-base")
	if res.ExitCode != exitcode.Conflict {
		t.Fatalf("expected exit 6 removing referenced child preset, got %+v", res)
	}
	res = runCLI(t, etplBin, cwdDir, "", "preset", "set", "git-base", "--source", gitAttrSrc, "--expected-version", "99")
	if res.ExitCode != exitcode.Conflict {
		t.Fatalf("expected exit 6 for stale expected-version, got %+v", res)
	}

	// 10. Zero CWD pollution & exact portable data directory under <binDir>/etpl-data.
	cwdEntries, err := os.ReadDir(cwdDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(cwdEntries) != 0 {
		t.Fatalf("CWD was polluted: %v", cwdEntries)
	}
	if _, err := os.Stat(filepath.Join(binDir, model.DataDirSubfolder, "presets.json")); err != nil {
		t.Fatalf("expected portable presets.json under binDir/etpl-data: %v", err)
	}

	// 11. Explicit invalid --data-dir fails with exit 3 and never falls back to portable store.
	badFile := filepath.Join(tmp, "not-a-dir")
	mustWrite(t, badFile, "x")
	res = runCLI(t, etplBin, cwdDir, "", "--data-dir", badFile, "preset", "list", "--json")
	if res.ExitCode != exitcode.ConfigInvalid || strings.Contains(res.Stdout, "new-repo") {
		t.Fatalf("expected exit 3 without fallback, got %+v", res)
	}
}
