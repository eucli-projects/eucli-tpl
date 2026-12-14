package tests

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"eucli-tpl/internal/exitcode"
)

func TestE2EHardeningGuardsAndIncrementalOps(t *testing.T) {
	tmp := t.TempDir()
	binDir := filepath.Join(tmp, "bin")
	cwdDir := filepath.Join(tmp, "empty-cwd")
	dataDir := filepath.Join(tmp, "data")
	srcRoot := filepath.Join(tmp, "src")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(cwdDir, 0o755); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(srcRoot, "aaa_new.txt"), "NEW")
	mustWrite(t, filepath.Join(srcRoot, "zzz_ro.txt"), "OVERWRITE_PAYLOAD")
	mustWrite(t, filepath.Join(srcRoot, "CASE.TMP"), "noise")
	mustWrite(t, filepath.Join(srcRoot, "thumbs.db"), "noise")

	etplBin := buildETPL(t, filepath.Join(binDir, "etpl"))

	// 1. help help & clean guide without relative README link.
	res := runCLI(t, etplBin, cwdDir, "", "help", "help")
	if res.ExitCode != 0 || !strings.Contains(res.Stdout, "etpl") {
		t.Fatalf("help help failed: %+v", res)
	}
	res = runCLI(t, etplBin, cwdDir, "", "guide", "safety")
	if res.ExitCode != 0 || strings.Contains(res.Stdout, "./README.md") {
		t.Fatalf("guide safety still contains dead repo link: %+v", res)
	}

	// 2. Reject unknown JSON fields, trailing slash on file dest, trailing dot/space, control chars, CONIN$, NUL .txt.
	badJSONs := []string{
		fmt.Sprintf(`{"entries":[{"kind":"dir","source":%q,"excludes":["*.tmp"]}]}`, srcRoot),
		fmt.Sprintf(`{"entries":[{"kind":"file","source":%q,"dst":"a.txt"}]}`, filepath.Join(srcRoot, "aaa_new.txt")),
		fmt.Sprintf(`{"entries":[{"kind":"file","source":%q,"dest":"sub/"}]}`, filepath.Join(srcRoot, "aaa_new.txt")),
		fmt.Sprintf(`{"entries":[{"kind":"file","source":%q,"dest":"foo."}]}`, filepath.Join(srcRoot, "aaa_new.txt")),
		fmt.Sprintf(`{"entries":[{"kind":"file","source":%q,"dest":"foo "}]}`, filepath.Join(srcRoot, "aaa_new.txt")),
		fmt.Sprintf(`{"entries":[{"kind":"file","source":%q,"dest":"..."}]}`, filepath.Join(srcRoot, "aaa_new.txt")),
		fmt.Sprintf(`{"entries":[{"kind":"file","source":%q,"dest":"CONIN$"}]}`, filepath.Join(srcRoot, "aaa_new.txt")),
		fmt.Sprintf(`{"entries":[{"kind":"file","source":%q,"dest":"NUL .txt"}]}`, filepath.Join(srcRoot, "aaa_new.txt")),
	}
	for i, j := range badJSONs {
		res = runCLI(t, etplBin, cwdDir, j, "--data-dir", dataDir, "preset", "set", fmt.Sprintf("bad-%d", i), "--file", "-", "--json")
		if res.ExitCode != exitcode.InvalidArgument {
			t.Fatalf("case %d expected exit 2, got %+v", i, res)
		}
	}

	// 3. Reject duplicate single-value flags in preset set.
	res = runCLI(t, etplBin, cwdDir, "", "--data-dir", dataDir, "preset", "set", "dup-src",
		"--source", filepath.Join(srcRoot, "aaa_new.txt"),
		"--source", filepath.Join(srcRoot, "zzz_ro.txt"),
	)
	if res.ExitCode != exitcode.InvalidArgument {
		t.Fatalf("expected exit 2 on duplicate --source, got %+v", res)
	}

	// 4. Read-only target under --on-conflict overwrite MUST fail in Phase 1 with ZERO collateral writes!
	res = runCLI(t, etplBin, cwdDir, "", "--data-dir", dataDir, "preset", "set", "ro-test",
		"--source", srcRoot, "--exclude", "*.tmp")
	if res.ExitCode != 0 {
		t.Fatalf("preset set ro-test failed: %+v", res)
	}
	roTarget := filepath.Join(tmp, "ro-target")
	mustWrite(t, filepath.Join(roTarget, "zzz_ro.txt"), "LOCKED_READONLY")
	if err := os.Chmod(filepath.Join(roTarget, "zzz_ro.txt"), 0o444); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chmod(filepath.Join(roTarget, "zzz_ro.txt"), 0o644) }()

	res = runCLI(t, etplBin, cwdDir, "", "--data-dir", dataDir, "apply", "ro-test", "--to", roTarget, "--on-conflict", "overwrite", "--json")
	if res.ExitCode != exitcode.Conflict {
		t.Fatalf("expected exit 6 TARGET_CONFLICT on readonly overwrite preflight, got %+v", res)
	}
	if _, err := os.Stat(filepath.Join(roTarget, "aaa_new.txt")); !os.IsNotExist(err) {
		t.Fatalf("readonly overwrite failure leaked aaa_new.txt onto disk!")
	}

	// 5. Case-insensitive excludes on Windows: CASE.TMP and thumbs.db must NOT be copied.
	cleanTarget := filepath.Join(tmp, "clean-case")
	res = runCLI(t, etplBin, cwdDir, "", "--data-dir", dataDir, "apply", "ro-test", "--to", cleanTarget, "--json")
	if res.ExitCode != 0 {
		t.Fatalf("apply ro-test failed: %+v", res)
	}
	if runtime.GOOS == "windows" {
		if _, err := os.Stat(filepath.Join(cleanTarget, "CASE.TMP")); !os.IsNotExist(err) {
			t.Fatalf("CASE.TMP leaked despite *.tmp exclude on Windows")
		}
		if _, err := os.Stat(filepath.Join(cleanTarget, "thumbs.db")); !os.IsNotExist(err) {
			t.Fatalf("thumbs.db leaked despite default Thumbs.db exclude on Windows")
		}
	}

	// 6. Windows Junction ancestor bypass blocked by canonicalizePath (GetFinalPathNameByHandleW).
	if runtime.GOOS == "windows" {
		realSrc := filepath.Join(tmp, "junc-real-src")
		mustWrite(t, filepath.Join(realSrc, "sub", "keep.txt"), "REAL")
		juncPath := filepath.Join(tmp, "junc-alias")
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", juncPath, realSrc).CombinedOutput(); err == nil {
			res = runCLI(t, etplBin, cwdDir, "", "--data-dir", dataDir, "preset", "set", "junc-p", "--source", realSrc)
			if res.ExitCode != 0 {
				t.Fatalf("preset set junc-p failed: %+v", res)
			}
			res = runCLI(t, etplBin, cwdDir, "", "--data-dir", dataDir, "apply", "junc-p", "--to", filepath.Join(juncPath, "sub"), "--json")
			if res.ExitCode != exitcode.InvalidArgument || !strings.Contains(res.Stdout, "SOURCE_TARGET_OVERLAP") {
				t.Fatalf("expected SOURCE_TARGET_OVERLAP via junction ancestor, got %+v", res)
			}
		} else {
			t.Logf("skipping mklink /J test: %v (%s)", err, string(out))
		}
	}

	// 7. preset validate collects ALL broken entries in one preset (no short-circuit).
	twoMissing := fmt.Sprintf(`{"entries":[
		{"id":"m1","kind":"file","source":%q},
		{"id":"m2","kind":"file","source":%q}
	]}`, filepath.Join(tmp, "missing-1.txt"), filepath.Join(tmp, "missing-2.txt"))
	res = runCLI(t, etplBin, cwdDir, twoMissing, "--data-dir", dataDir, "preset", "set", "two-miss", "--file", "-", "--allow-missing-source")
	if res.ExitCode != 0 {
		t.Fatalf("preset set two-miss failed: %+v", res)
	}
	res = runCLI(t, etplBin, cwdDir, "", "--data-dir", dataDir, "preset", "validate", "two-miss", "--json")
	if res.ExitCode != exitcode.InvalidArgument || !strings.Contains(res.Stdout, "missing-1.txt") || !strings.Contains(res.Stdout, "missing-2.txt") {
		t.Fatalf("preset validate short-circuited instead of reporting all issues: %+v", res)
	}

	// 8. Incremental preset operations: add-entry, patch, remove-entry, plus mixed flag order.
	res = runCLI(t, etplBin, cwdDir, "", "--data-dir", dataDir, "preset", "set", "inc-p", "--source", filepath.Join(srcRoot, "aaa_new.txt"), "--entry-id", "e1")
	if res.ExitCode != 0 {
		t.Fatalf("preset set inc-p failed: %+v", res)
	}
	res = runCLI(t, etplBin, cwdDir, "", "--data-dir", dataDir, "preset", "add-entry", "--entry-id", "e2", "inc-p", "--source", filepath.Join(srcRoot, "zzz_ro.txt"))
	if res.ExitCode != 0 {
		t.Fatalf("preset add-entry failed: %+v", res)
	}
	res = runCLI(t, etplBin, cwdDir, "", "--data-dir", dataDir, "preset", "patch", "inc-p", "--desc", "updated-meta", "--add-tag", "t1")
	if res.ExitCode != 0 {
		t.Fatalf("preset patch failed: %+v", res)
	}
	res = runCLI(t, etplBin, cwdDir, "", "--data-dir", dataDir, "preset", "remove-entry", "inc-p", "--entry-id", "e1", "--json")
	if res.ExitCode != 0 || strings.Contains(res.Stdout, `"e1"`) || !strings.Contains(res.Stdout, `"e2"`) || !strings.Contains(res.Stdout, "updated-meta") {
		t.Fatalf("incremental preset ops failed: %+v", res)
	}

	// 9. Concurrent write stress test: 10 concurrent preset creations MUST ALL succeed and persist!
	var wg sync.WaitGroup
	errs := make(chan string, 10)
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			pname := fmt.Sprintf("conc-%02d", idx)
			cmd := exec.Command(etplBin, "--data-dir", dataDir, "preset", "set", pname, "--source", filepath.Join(srcRoot, "aaa_new.txt"), "--json")
			cmd.Dir = cwdDir
			var out, errB bytes.Buffer
			cmd.Stdout = &out
			cmd.Stderr = &errB
			if err := cmd.Run(); err != nil {
				var ee *exec.ExitError
				code := -1
				if errors.As(err, &ee) {
					code = ee.ExitCode()
				}
				errs <- fmt.Sprintf("%s exit=%d stdout=%s stderr=%s", pname, code, out.String(), errB.String())
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for eMsg := range errs {
		t.Fatalf("concurrent preset set failure: %s", eMsg)
	}
	res = runCLI(t, etplBin, cwdDir, "", "--data-dir", dataDir, "preset", "list", "--json")
	var listResp struct {
		OK   bool `json:"ok"`
		Data struct {
			Presets []struct {
				Name string `json:"name"`
			} `json:"presets"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(res.Stdout), &listResp); err != nil {
		t.Fatal(err)
	}
	found := make(map[string]bool)
	for _, p := range listResp.Data.Presets {
		found[p.Name] = true
	}
	for i := 0; i < 10; i++ {
		pname := fmt.Sprintf("conc-%02d", i)
		if !found[pname] {
			t.Fatalf("concurrent preset %s lost!", pname)
		}
	}
}
