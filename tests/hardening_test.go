package tests

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestE2EHardeningStrictJSONOptimisticLockAndDataDirGuard(t *testing.T) {
	bin := buildTestBinary(t)
	dataDir := filepath.Join(t.TempDir(), "etpl-data")

	// 1. Invalid --data-dir pointing to file fails with exit 3.
	f := filepath.Join(t.TempDir(), "regular-file")
	_ = os.WriteFile(f, []byte("x"), 0o644)
	_, _, code := runCLI(t, bin, f, "", nil, "preset", "list")
	if code != 3 {
		t.Fatalf("expected exit 3 when --data-dir is file, got %d", code)
	}

	// 2. Reject legacy 'includes' field via --spec-file JSON (flat zero-nesting contract).
	_, _, code = runCLI(t, bin, dataDir, `{"name":"bad","includes":["other"],"entries":[{"sourceType":"github","kind":"dir","repo":"a/b"}]}`, nil, "preset", "set", "bad", "--spec-file", "-")
	if code != 2 {
		t.Fatalf("expected exit 2 rejecting legacy 'includes', got %d", code)
	}

	// 3. Valid --spec-file JSON via stdin + optimistic version conflict.
	spec := `{"description":"JSON spec","tags":["json"],"entries":[{"id":"gh1","sourceType":"github","kind":"dir","repo":"acme/repo","ref":"main","subPath":"tpl"}]}`
	_, stderr, code := runCLI(t, bin, dataDir, spec, nil, "preset", "set", "from-json", "--spec-file", "-")
	if code != 0 {
		t.Fatalf("preset set --spec-file failed: %s", stderr)
	}
	_, _, code = runCLI(t, bin, dataDir, "", nil, "preset", "patch", "from-json", "--desc", "stale", "--expected-version", "99")
	if code != 6 {
		t.Fatalf("expected exit 6 VERSION_CONFLICT, got %d", code)
	}
	_, stderr, code = runCLI(t, bin, dataDir, "", nil, "preset", "patch", "from-json", "--desc", "fresh", "--expected-version", "1")
	if code != 0 {
		t.Fatalf("preset patch matching version failed: %s", stderr)
	}

	// 4. Index rebuild after deletion restores verify pass.
	_ = os.Remove(filepath.Join(dataDir, "index.json"))
	_, _, code = runCLI(t, bin, dataDir, "", nil, "index", "verify")
	if code != 3 {
		t.Fatalf("expected exit 3 when index.json missing, got %d", code)
	}
	out, stderr, code := runCLI(t, bin, dataDir, "", nil, "index", "rebuild", "--json")
	if code != 0 || !strings.Contains(out, `"from-json"`) {
		t.Fatalf("index rebuild failed code=%d out=%s stderr=%s", code, out, stderr)
	}
}
