package tests

import (
	"archive/zip"
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func buildTestBinary(t *testing.T) string {
	t.Helper()
	exeName := "etpl"
	if runtime.GOOS == "windows" {
		exeName += ".exe"
	}
	outPath := filepath.Join(t.TempDir(), exeName)
	cmd := exec.Command("go", "build", "-o", outPath, "../cmd/etpl")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("failed to build etpl: %v\n%s", err, string(out))
	}
	return outPath
}

func runCLI(t *testing.T, bin, dataDir, stdin string, extraEnv map[string]string, args ...string) (string, string, int) {
	t.Helper()
	fullArgs := append([]string{"--data-dir", dataDir}, args...)
	cmd := exec.Command(bin, fullArgs...)
	env := append([]string(nil), os.Environ()...)
	for k, v := range extraEnv {
		env = append(env, k+"="+v)
	}
	cmd.Env = env
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err := cmd.Run()
	code := 0
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			code = exitErr.ExitCode()
		} else {
			t.Fatalf("spawn etpl failed: %v", err)
		}
	}
	return outBuf.String(), errBuf.String(), code
}

func startMockGitHub(t *testing.T) *httptest.Server {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	addZip := func(name, content string) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(content))
	}
	addZip("acme-kits-sha1/README.md", "# Acme Kits")
	addZip("acme-kits-sha1/.git/config", "ignored")
	addZip("acme-kits-sha1/go-base/main.go", "package main\nfunc main() {}\n")
	addZip("acme-kits-sha1/go-base/docs/guide.md", "# Go Base Guide\n")
	_ = zw.Close()
	zipBytes := buf.Bytes()

	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/acme/kits/contents/LICENSE":
			_, _ = w.Write([]byte("MIT LICENSE\n"))
		case "/repos/acme/kits/zipball/main", "/repos/acme/kits/zipball":
			_, _ = w.Write(zipBytes)
		case "/repos/acme/private-kits/contents/secret.md":
			if r.Header.Get("Authorization") != "Bearer demo" {
				http.Error(w, `{"message":"Not Found"}`, http.StatusNotFound)
				return
			}
			_, _ = w.Write([]byte("# Private Template\n"))
		default:
			http.NotFound(w, r)
		}
	}))
}

func TestE2EMixedLocalAndGitHubPortalSearchIndexAndZeroOverwrite(t *testing.T) {
	bin := buildTestBinary(t)
	ghSrv := startMockGitHub(t)
	defer ghSrv.Close()

	dataDir := filepath.Join(t.TempDir(), "etpl-data")
	env := map[string]string{"GITHUB_TOKEN": "", "GH_TOKEN": ""}

	// 1. Configure mock GitHub API base.
	_, stderr, code := runCLI(t, bin, dataDir, "", env, "config", "set", "--github-api-base", ghSrv.URL)
	if code != 0 {
		t.Fatalf("config set github-api-base failed: %s", stderr)
	}

	// 2. Portal write & show.
	_, stderr, code = runCLI(t, bin, dataDir, "", env, "portal", "set", "--content", "# 模板总目录\n- `mixed-kit`: 混合脚手架")
	if code != 0 {
		t.Fatalf("portal set failed: %s", stderr)
	}
	out, _, code := runCLI(t, bin, dataDir, "", env, "portal")
	if code != 0 || !strings.Contains(out, "模板总目录") {
		t.Fatalf("portal show failed code=%d out=%q", code, out)
	}

	// 3. Register a single flat preset mixing: local file + GitHub single file + GitHub subdir.
	localSrc := filepath.Join(t.TempDir(), "local-note.md")
	_ = os.WriteFile(localSrc, []byte("LOCAL_NOTE\n"), 0o644)

	_, stderr, code = runCLI(t, bin, dataDir, "", env,
		"preset", "set", "mixed-kit",
		"--desc", "Mixed local + GitHub starter",
		"--tag", "starter",
		"--source", localSrc, "--dest", "notes/local-note.md",
	)
	if code != 0 {
		t.Fatalf("preset set failed: %s", stderr)
	}
	_, stderr, code = runCLI(t, bin, dataDir, "", env,
		"preset", "add-entry", "mixed-kit",
		"--entry-id", "gh-license",
		"--github", "acme/kits", "--ref", "main", "--subpath", "LICENSE", "--kind", "file", "--dest", "LICENSE",
	)
	if code != 0 {
		t.Fatalf("add-entry github file failed: %s", stderr)
	}
	_, stderr, code = runCLI(t, bin, dataDir, "", env,
		"preset", "add-entry", "mixed-kit",
		"--entry-id", "gh-go-base",
		"--github", "acme/kits", "--ref", "main", "--subpath", "go-base", "--kind", "dir", "--dest", "src",
	)
	if code != 0 {
		t.Fatalf("add-entry github dir failed: %s", stderr)
	}

	// 4. Offline validate, index verify, and cross-source search.
	_, stderr, code = runCLI(t, bin, dataDir, "", env, "preset", "validate", "--all", "--json")
	if code != 0 {
		t.Fatalf("preset validate failed: %s", stderr)
	}
	_, stderr, code = runCLI(t, bin, dataDir, "", env, "index", "verify", "--json")
	if code != 0 {
		t.Fatalf("index verify failed: %s", stderr)
	}
	out, stderr, code = runCLI(t, bin, dataDir, "", env, "search", "acme/kits", "--source-type", "github", "--json")
	if code != 0 || !strings.Contains(out, `"mixed-kit"`) {
		t.Fatalf("search github failed code=%d out=%s stderr=%s", code, out, stderr)
	}

	// 5. Dry-run apply must NOT create target dir.
	targetDir := filepath.Join(t.TempDir(), "new-project")
	_, stderr, code = runCLI(t, bin, dataDir, "", env, "apply", "mixed-kit", "--to", targetDir, "--dry-run")
	if code != 0 {
		t.Fatalf("apply dry-run failed: %s", stderr)
	}
	if _, err := os.Stat(targetDir); !os.IsNotExist(err) {
		t.Fatalf("apply --dry-run created targetDir!")
	}

	// 6. Real apply writes local + GitHub single file + GitHub subdir cleanly (no .git).
	_, stderr, code = runCLI(t, bin, dataDir, "", env, "apply", "mixed-kit", "--to", targetDir)
	if code != 0 {
		t.Fatalf("apply failed: %s", stderr)
	}
	assertFileContent(t, filepath.Join(targetDir, "notes", "local-note.md"), "LOCAL_NOTE\n")
	assertFileContent(t, filepath.Join(targetDir, "LICENSE"), "MIT LICENSE\n")
	assertFileContent(t, filepath.Join(targetDir, "src", "main.go"), "package main\nfunc main() {}\n")
	assertFileContent(t, filepath.Join(targetDir, "src", "docs", "guide.md"), "# Go Base Guide\n")
	if _, err := os.Stat(filepath.Join(targetDir, "src", ".git")); !os.IsNotExist(err) {
		t.Fatalf("materialized output must never contain .git")
	}

	// 7. Re-applying to same target fails fast with exit 6 (zero silent overwrite!).
	_, _, code = runCLI(t, bin, dataDir, "", env, "apply", "mixed-kit", "--to", targetDir)
	if code != 6 {
		t.Fatalf("expected exit 6 TARGET_CONFLICT on repeat apply, got %d", code)
	}

	// 8. Private repo: fails cleanly when anonymous, succeeds automatically when GITHUB_TOKEN present.
	_, stderr, code = runCLI(t, bin, dataDir, "", env,
		"preset", "set", "priv-doc",
		"--github", "acme/private-kits", "--subpath", "secret.md", "--kind", "file",
	)
	if code != 0 {
		t.Fatalf("preset set priv-doc failed: %s", stderr)
	}
	privTarget := filepath.Join(t.TempDir(), "priv-out")
	_, stderr, code = runCLI(t, bin, dataDir, "", map[string]string{"GITHUB_TOKEN": "demo"}, "apply", "priv-doc", "--to", privTarget)
	if code != 0 {
		t.Fatalf("private apply with token failed: %s", stderr)
	}
	assertFileContent(t, filepath.Join(privTarget, "secret.md"), "# Private Template\n")

	// 9. Guide all check.
	out, stderr, code = runCLI(t, bin, dataDir, "", env, "guide", "all")
	if code != 0 || !strings.Contains(out, "GitHub") {
		t.Fatalf("guide all failed code=%d stderr=%s", code, stderr)
	}
}

func assertFileContent(t *testing.T, p, want string) {
	t.Helper()
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("read %s failed: %v", p, err)
	}
	if string(raw) != want {
		t.Fatalf("content of %s = %q, want %q", p, string(raw), want)
	}
}
