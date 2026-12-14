package tests

import (
	"bytes"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"eucli-tpl/internal/engine"
	"eucli-tpl/internal/exitcode"
	"eucli-tpl/internal/model"
)

func TestPropertyZeroOverwriteAndRoundtripInvariants(t *testing.T) {
	const fixedSeed = int64(20261214)
	rng := rand.New(rand.NewSource(fixedSeed))
	cfg := model.DefaultConfig()

	for trial := 0; trial < 40; trial++ {
		srcDir := t.TempDir()
		fileCount := 2 + rng.Intn(6)
		expected := make(map[string]string, fileCount)

		for i := 0; i < fileCount; i++ {
			sub := fmt.Sprintf("dir%d", rng.Intn(3))
			rel := fmt.Sprintf("%s/f%d.txt", sub, i)
			body := fmt.Sprintf("trial-%d-file-%d-val-%d", trial, i, rng.Int63())
			mustWrite(t, filepath.Join(srcDir, filepath.FromSlash(rel)), body)
			expected[rel] = body
		}
		// Always inject .git noise to ensure default exclude invariant holds.
		mustWrite(t, filepath.Join(srcDir, ".git", "HEAD"), "ref: refs/heads/main\n")

		presets := map[string]model.Preset{
			"p": {
				Name:    "p",
				Entries: []model.SourceEntry{{Kind: model.EntryKindDir, Source: srcDir, Dest: "."}},
			},
		}

		// Invariant 1: clean target roundtrip matches every expected file byte-for-byte with zero .git leakage.
		cleanTarget := t.TempDir()
		plan, err := engine.Plan(presets, cfg, "p", cleanTarget, model.ConflictFail)
		if err != nil {
			t.Fatalf("trial %d clean plan failed: %v", trial, err)
		}
		if _, err := engine.Apply(plan); err != nil {
			t.Fatalf("trial %d apply failed: %v", trial, err)
		}
		if _, err := os.Stat(filepath.Join(cleanTarget, ".git")); !os.IsNotExist(err) {
			t.Fatalf("trial %d leaked .git directory", trial)
		}
		for rel, want := range expected {
			got, err := os.ReadFile(filepath.Join(cleanTarget, filepath.FromSlash(rel)))
			if err != nil || string(got) != want {
				t.Fatalf("trial %d mismatch on %s: err=%v got=%q want=%q", trial, rel, err, string(got), want)
			}
		}

		// Invariant 2: seeding ANY single existing conflicting file causes Plan(fail) to reject with zero collateral writes.
		conflictTarget := t.TempDir()
		var conflictRel string
		for rel := range expected {
			conflictRel = rel
			break
		}
		sentinel := "ORIGINAL-UNTOUCHED-SENTINEL"
		mustWrite(t, filepath.Join(conflictTarget, filepath.FromSlash(conflictRel)), sentinel)

		_, err = engine.Plan(presets, cfg, "p", conflictTarget, model.ConflictFail)
		if appErr := exitcode.FromError(err); appErr == nil || appErr.ExitCode != exitcode.Conflict {
			t.Fatalf("trial %d expected Conflict on pre-existing %s, got %v", trial, conflictRel, err)
		}
		gotSentinel, err := os.ReadFile(filepath.Join(conflictTarget, filepath.FromSlash(conflictRel)))
		if err != nil || !bytes.Equal(gotSentinel, []byte(sentinel)) {
			t.Fatalf("trial %d sentinel altered on conflict", trial)
		}
	}
}

func FuzzNormalizeDestPath(f *testing.F) {
	seeds := []string{"README.md", "../escape", "a/b/c.txt", `C:\bad`, "CON", "docs/NUL.md", "/abs", "."}
	for _, s := range seeds {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		if !utf8.ValidString(raw) {
			return
		}
		norm, err := model.NormalizeDestPath(raw, false)
		if err != nil {
			return
		}
		// Security invariants for any accepted dest path:
		if strings.HasPrefix(norm, "/") || strings.Contains(norm, "..") || strings.Contains(norm, `\`) {
			t.Fatalf("unsafe normalized dest accepted: raw=%q norm=%q", raw, norm)
		}
		// Idempotency invariant.
		norm2, err := model.NormalizeDestPath(norm, false)
		if err != nil || norm2 != norm {
			t.Fatalf("NormalizeDestPath not idempotent: %q -> %q (err=%v)", norm, norm2, err)
		}
	})
}
