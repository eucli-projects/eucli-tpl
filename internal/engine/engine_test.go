package engine

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"eucli-tpl/internal/exitcode"
	"eucli-tpl/internal/model"
)

func writeFile(t *testing.T, p, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestTwoPhaseStrictZeroOverwriteAndPolicies(t *testing.T) {
	srcRoot := t.TempDir()
	writeFile(t, filepath.Join(srcRoot, "README.md"), "模板 README v1")
	writeFile(t, filepath.Join(srcRoot, "docs", "usage.md"), "模板使用说明")
	writeFile(t, filepath.Join(srcRoot, ".git", "HEAD"), "ref: refs/heads/main")
	writeFile(t, filepath.Join(srcRoot, "ignore.tmp"), "temp noise")
	if err := os.MkdirAll(filepath.Join(srcRoot, "empty-sub"), 0o755); err != nil {
		t.Fatal(err)
	}

	presets := map[string]model.Preset{
		"repo": {
			Name: "repo",
			Entries: []model.SourceEntry{{
				ID:      "tree",
				Kind:    model.EntryKindDir,
				Source:  srcRoot,
				Dest:    ".",
				Exclude: []string{"*.tmp"},
			}},
		},
	}
	cfg := model.DefaultConfig()

	// 1. Target has ONE pre-existing file README.md -> Phase 1 MUST reject whole batch with ZERO other files written!
	targetFail := t.TempDir()
	writeFile(t, filepath.Join(targetFail, "README.md"), "已有心血文档")

	_, err := Plan(presets, cfg, "repo", targetFail, model.ConflictFail)
	appErr := exitcode.FromError(err)
	if appErr == nil || appErr.ExitCode != exitcode.Conflict || appErr.Code != "TARGET_CONFLICT" {
		t.Fatalf("expected TARGET_CONFLICT, got %v", err)
	}
	// Verify zero collateral writes occurred (docs/usage.md & empty-sub must NOT exist, README untouched).
	if _, statErr := os.Stat(filepath.Join(targetFail, "docs")); !os.IsNotExist(statErr) {
		t.Fatalf("failed pre-flight must not create any directory")
	}
	gotExisting, _ := os.ReadFile(filepath.Join(targetFail, "README.md"))
	if string(gotExisting) != "已有心血文档" {
		t.Fatalf("existing file was modified on fail: %q", string(gotExisting))
	}

	// 2. Explicit --on-conflict skip writes only missing files and skips README.md.
	planSkip, err := Plan(presets, cfg, "repo", targetFail, model.ConflictSkip)
	if err != nil {
		t.Fatalf("plan skip failed: %v", err)
	}
	receiptSkip, err := Apply(planSkip)
	if err != nil {
		t.Fatalf("apply skip failed: %v", err)
	}
	if receiptSkip.CreatedCount != 1 || receiptSkip.SkippedCount != 1 {
		t.Fatalf("unexpected skip receipt: %+v", receiptSkip)
	}
	// .git and *.tmp must be excluded; empty-sub must be created; README untouched.
	if _, err := os.Stat(filepath.Join(targetFail, ".git")); !os.IsNotExist(err) {
		t.Fatalf(".git should have been excluded by default")
	}
	if _, err := os.Stat(filepath.Join(targetFail, "ignore.tmp")); !os.IsNotExist(err) {
		t.Fatalf("ignore.tmp should have been excluded")
	}
	if info, err := os.Stat(filepath.Join(targetFail, "empty-sub")); err != nil || !info.IsDir() {
		t.Fatalf("empty-sub directory should be preserved: err=%v", err)
	}
	gotExisting, _ = os.ReadFile(filepath.Join(targetFail, "README.md"))
	if string(gotExisting) != "已有心血文档" {
		t.Fatalf("skip policy altered existing file: %q", string(gotExisting))
	}

	// 3. Pointer live sync: update source README.md -> explicit overwrite immediately reflects v2!
	writeFile(t, filepath.Join(srcRoot, "README.md"), "模板 README v2 最新版")
	planOverwrite, err := Plan(presets, cfg, "repo", targetFail, model.ConflictOverwrite)
	if err != nil {
		t.Fatalf("plan overwrite failed: %v", err)
	}
	receiptOW, err := Apply(planOverwrite)
	if err != nil {
		t.Fatalf("apply overwrite failed: %v", err)
	}
	if receiptOW.OverwrittenCount != 2 {
		t.Fatalf("expected 2 overwritten files, got %+v", receiptOW)
	}
	gotUpdated, _ := os.ReadFile(filepath.Join(targetFail, "README.md"))
	if string(gotUpdated) != "模板 README v2 最新版" {
		t.Fatalf("expected live updated v2 content, got %q", string(gotUpdated))
	}

	// 4. File-vs-Directory type collision is ALWAYS rejected even under overwrite!
	targetTypeClash := t.TempDir()
	if err := os.MkdirAll(filepath.Join(targetTypeClash, "README.md"), 0o755); err != nil {
		t.Fatal(err)
	}
	_, err = Plan(presets, cfg, "repo", targetTypeClash, model.ConflictOverwrite)
	appErr = exitcode.FromError(err)
	if appErr == nil || appErr.ExitCode != exitcode.Conflict || appErr.Code != "TARGET_CONFLICT" {
		t.Fatalf("expected type collision TARGET_CONFLICT even on overwrite, got %v", err)
	}
}

func TestSafetyGuardsOverlapPlanCollisionLimitsAndCycles(t *testing.T) {
	tmp := t.TempDir()
	srcDir := filepath.Join(tmp, "src")
	fileA := filepath.Join(tmp, "a.txt")
	fileB := filepath.Join(tmp, "b.txt")
	writeFile(t, filepath.Join(srcDir, "x.txt"), "1234567890")
	writeFile(t, fileA, "A")
	writeFile(t, fileB, "B")

	cfg := model.DefaultConfig()

	// 1. Source-target overlap: target inside sourceDir -> SOURCE_TARGET_OVERLAP (exit 2).
	dirPresets := map[string]model.Preset{
		"d": {
			Name: "d",
			Entries: []model.SourceEntry{{
				Kind:   model.EntryKindDir,
				Source: srcDir,
			}},
		},
	}
	_, err := Plan(dirPresets, cfg, "d", filepath.Join(srcDir, "nested"), model.ConflictFail)
	appErr := exitcode.FromError(err)
	if appErr == nil || appErr.ExitCode != exitcode.InvalidArgument || appErr.Code != "SOURCE_TARGET_OVERLAP" {
		t.Fatalf("expected SOURCE_TARGET_OVERLAP for nested target, got %v", err)
	}

	// Source-target overlap: target equals sourceDir.
	_, err = Plan(dirPresets, cfg, "d", srcDir, model.ConflictFail)
	if exitcode.FromError(err).Code != "SOURCE_TARGET_OVERLAP" {
		t.Fatalf("expected SOURCE_TARGET_OVERLAP for equal dir, got %v", err)
	}

	// 2. Intra-plan collision (same relative path, including Windows case-insensitive clash).
	secondDest := "same.txt"
	if runtime.GOOS == "windows" {
		secondDest = "SAME.TXT"
	}
	clashPresets := map[string]model.Preset{
		"clash": {
			Name: "clash",
			Entries: []model.SourceEntry{
				{ID: "e1", Kind: model.EntryKindFile, Source: fileA, Dest: "same.txt"},
				{ID: "e2", Kind: model.EntryKindFile, Source: fileB, Dest: secondDest},
			},
		},
	}
	_, err = Plan(clashPresets, cfg, "clash", filepath.Join(tmp, "out"), model.ConflictFail)
	if appErr := exitcode.FromError(err); appErr.ExitCode != exitcode.Conflict || appErr.Code != "PLAN_CONFLICT" {
		t.Fatalf("expected PLAN_CONFLICT, got %v", err)
	}

	// 3. Missing source pointer -> SOURCE_NOT_FOUND (exit 5).
	missingPresets := map[string]model.Preset{
		"broken": {
			Name: "broken",
			Entries: []model.SourceEntry{{
				Kind:   model.EntryKindFile,
				Source: filepath.Join(tmp, "gone.txt"),
			}},
		},
	}
	_, err = Plan(missingPresets, cfg, "broken", filepath.Join(tmp, "out2"), model.ConflictFail)
	if appErr := exitcode.FromError(err); appErr.ExitCode != exitcode.NotFound || appErr.Code != "SOURCE_NOT_FOUND" {
		t.Fatalf("expected SOURCE_NOT_FOUND, got %v", err)
	}

	// 4. Safety ceiling maxTotalBytes -> SOURCE_LIMIT_EXCEEDED (exit 4).
	tinyCfg := model.DefaultConfig()
	tinyCfg.MaxTotalBytes = 5
	_, err = Plan(dirPresets, tinyCfg, "d", filepath.Join(tmp, "out3"), model.ConflictFail)
	if appErr := exitcode.FromError(err); appErr.ExitCode != exitcode.SourceFailed || appErr.Code != "SOURCE_LIMIT_EXCEEDED" {
		t.Fatalf("expected SOURCE_LIMIT_EXCEEDED, got %v", err)
	}

	// 5. Cycle in includes -> VALIDATION_FAILED (exit 2).
	cycPresets := map[string]model.Preset{
		"p1": {Name: "p1", Includes: []string{"p2"}},
		"p2": {Name: "p2", Includes: []string{"p1"}},
	}
	_, err = Plan(cycPresets, cfg, "p1", "", model.ConflictFail)
	if err == nil || !strings.Contains(err.Error(), "循环引用") {
		t.Fatalf("expected cycle error, got %v", err)
	}
}
