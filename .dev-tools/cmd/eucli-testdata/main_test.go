package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestGeneratorDeterminismAppendResetAndOutGuard(t *testing.T) {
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

	// Determinism: identical seed produces byte-identical generated source files.
	outA := filepath.Join(t.TempDir(), "run-a")
	outB := filepath.Join(t.TempDir(), "run-b")
	if _, err := generateData(generateOpts{outDir: outA, preset: "stress", seed: 7777, count: 12}); err != nil {
		t.Fatalf("generate A failed: %v", err)
	}
	if _, err := generateData(generateOpts{outDir: outB, preset: "stress", seed: 7777, count: 12}); err != nil {
		t.Fatalf("generate B failed: %v", err)
	}
	matchesA, _ := filepath.Glob(filepath.Join(outA, "sources", "bulk", "mod-*", "file-000.txt"))
	matchesB, _ := filepath.Glob(filepath.Join(outB, "sources", "bulk", "mod-*", "file-000.txt"))
	if len(matchesA) != 1 || len(matchesB) != 1 {
		t.Fatalf("expected deterministic file-000.txt placement: A=%v B=%v", matchesA, matchesB)
	}
	rawA, _ := os.ReadFile(matchesA[0])
	rawB, _ := os.ReadFile(matchesB[0])
	if !bytes.Equal(rawA, rawB) {
		t.Fatalf("non-deterministic content for identical seed")
	}

	// Append creates non-colliding suffix preset.
	summary, err := generateData(generateOpts{outDir: outA, topics: []string{"rich-tree"}, seed: 7777, append: true})
	if err != nil {
		t.Fatalf("append failed: %v", err)
	}
	if summary["presetCount"].(int) < 3 {
		t.Fatalf("expected appended presetCount >= 3, got %v", summary["presetCount"])
	}

	// Reset refuses unmarked directory, succeeds on marked directory.
	unmarked := t.TempDir()
	if _, err := generateData(generateOpts{outDir: unmarked, preset: "minimal", reset: true}); err == nil {
		t.Fatal("expected reset refusal on unmarked dir")
	}
	if _, err := generateData(generateOpts{outDir: outA, preset: "minimal", reset: true}); err != nil {
		t.Fatalf("reset on marked dir failed: %v", err)
	}
}
