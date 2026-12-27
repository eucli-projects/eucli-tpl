package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestGeneratorDeterminismAppendResetCleanAndOutGuard(t *testing.T) {
	var out, errBuf bytes.Buffer
	if code := run([]string{"--help"}, &out, &errBuf); code != 0 {
		t.Fatalf("expected --help exit 0, got %d", code)
	}
	if code := run([]string{"list", "--json"}, &out, &errBuf); code != 0 {
		t.Fatalf("expected list --json exit 0, got %d", code)
	}

	repoDir := t.TempDir()
	if _, err := generateData(generateOpts{outDir: "", preset: "minimal"}); err == nil {
		t.Fatal("expected empty --out rejected")
	}
	if _, err := generateData(generateOpts{outDir: filepath.Join(repoDir, "sub"), repoRoot: repoDir, preset: "minimal"}); err == nil {
		t.Fatal("expected inside-repo --out rejected")
	}
	protected := t.TempDir()
	t.Setenv("ETPL_DATA_DIR", protected)
	if _, err := generateData(generateOpts{outDir: protected, preset: "minimal"}); err == nil {
		t.Fatal("expected ETPL_DATA_DIR overlap rejected")
	}
	t.Setenv("ETPL_DATA_DIR", "")

	outA := filepath.Join(t.TempDir(), "run-a")
	outB := filepath.Join(t.TempDir(), "run-b")
	if _, err := generateData(generateOpts{outDir: outA, preset: "stress", seed: 2026, count: 10}); err != nil {
		t.Fatalf("generate A failed: %v", err)
	}
	if _, err := generateData(generateOpts{outDir: outB, preset: "stress", seed: 2026, count: 10}); err != nil {
		t.Fatalf("generate B failed: %v", err)
	}
	rawA, err := os.ReadFile(filepath.Join(outA, "data-dir", "index.json"))
	if err != nil {
		t.Fatal(err)
	}
	rawB, err := os.ReadFile(filepath.Join(outB, "data-dir", "index.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(rawA, rawB) {
		t.Fatalf("non-deterministic index.json for identical seed")
	}

	summary, err := generateData(generateOpts{outDir: outA, topics: []string{"mixed-github"}, seed: 2026, append: true})
	if err != nil {
		t.Fatalf("append failed: %v", err)
	}
	if summary["presetCount"].(int) <= 11 {
		t.Fatalf("expected appended preset count > 11, got %v", summary["presetCount"])
	}

	unmarked := t.TempDir()
	if _, err := generateData(generateOpts{outDir: unmarked, preset: "minimal", reset: true}); err == nil {
		t.Fatal("expected reset refusal on unmarked dir")
	}
	if _, err := cleanData(unmarked, repoDir); err == nil {
		t.Fatal("expected clean refusal on unmarked dir")
	}
	if _, err := generateData(generateOpts{outDir: outA, preset: "minimal", reset: true}); err != nil {
		t.Fatalf("reset on marked dir failed: %v", err)
	}
	if _, err := cleanData(outA, repoDir); err != nil {
		t.Fatalf("clean on marked dir failed: %v", err)
	}
	if _, err := os.Stat(outA); !os.IsNotExist(err) {
		t.Fatalf("expected cleaned dir %s to be removed", outA)
	}
}
