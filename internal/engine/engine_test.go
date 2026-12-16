package engine_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"eucli-tpl/internal/engine"
	"eucli-tpl/internal/exitcode"
	"eucli-tpl/internal/github"
	"eucli-tpl/internal/model"
)

type fakeFetcher struct {
	files map[string]string
}

func (f *fakeFetcher) StageEntry(_ context.Context, entry model.SourceEntry, _ model.Config, stageDir string) (github.StagedSource, error) {
	if entry.Kind == model.EntryKindFile {
		dst := filepath.Join(stageDir, filepath.Base(entry.SubPath))
		if err := os.WriteFile(dst, []byte(f.files[entry.ID]), 0o644); err != nil {
			return github.StagedSource{}, err
		}
		return github.StagedSource{LocalPath: dst, Kind: model.EntryKindFile, AuthSource: github.AuthSourceAnonymous}, nil
	}
	root := filepath.Join(stageDir, "content")
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0o755); err != nil {
		return github.StagedSource{}, err
	}
	if err := os.WriteFile(filepath.Join(root, "sub", "remote.txt"), []byte(f.files[entry.ID]), 0o644); err != nil {
		return github.StagedSource{}, err
	}
	return github.StagedSource{LocalPath: root, Kind: model.EntryKindDir, AuthSource: github.AuthSourceAnonymous}, nil
}

func TestEnginePrepareAndPlanMixedSourcesZeroOverwriteAndStageCleanup(t *testing.T) {
	localDir := t.TempDir()
	localFile := filepath.Join(localDir, "local.md")
	_ = os.WriteFile(localFile, []byte("LOCAL_BODY"), 0o644)

	preset := model.Preset{
		Name: "mixed",
		Entries: []model.SourceEntry{
			{ID: "loc", SourceType: model.SourceTypeLocal, Kind: model.EntryKindFile, Source: localFile, Dest: "local.md"},
			{ID: "gh-file", SourceType: model.SourceTypeGitHub, Kind: model.EntryKindFile, Repo: "a/b", SubPath: "README.md", Dest: "README.md"},
			{ID: "gh-dir", SourceType: model.SourceTypeGitHub, Kind: model.EntryKindDir, Repo: "a/b", SubPath: "tpl", Dest: "pkg"},
		},
	}
	if err := preset.ValidateAndNormalize(); err != nil {
		t.Fatalf("preset validate: %v", err)
	}
	fetcher := &fakeFetcher{files: map[string]string{
		"gh-file": "REMOTE_README",
		"gh-dir":  "REMOTE_SUB_FILE",
	}}
	cfg := model.DefaultConfig()

	// 1. Clean target apply succeeds and writes all 3 files.
	target := filepath.Join(t.TempDir(), "out")
	plan, cleanup, err := engine.PrepareAndPlan(context.Background(), preset, cfg, target, model.ConflictFail, fetcher)
	if err != nil {
		t.Fatalf("PrepareAndPlan failed: %v", err)
	}
	var stagedSample string
	for _, f := range plan.Files {
		if f.EntryID == "gh-file" {
			stagedSample = f.SourcePath
		}
	}
	receipt, err := engine.Apply(plan)
	cleanup()
	if err != nil {
		t.Fatalf("Apply failed: %v", err)
	}
	if receipt.CreatedCount != 3 {
		t.Fatalf("CreatedCount = %d, want 3", receipt.CreatedCount)
	}
	if raw, _ := os.ReadFile(filepath.Join(target, "pkg", "sub", "remote.txt")); string(raw) != "REMOTE_SUB_FILE" {
		t.Fatalf("unexpected remote.txt content: %q", string(raw))
	}
	// Staging dir must be cleaned up after cleanup()!
	if stagedSample != "" {
		if _, err := os.Stat(stagedSample); !os.IsNotExist(err) {
			t.Fatalf("staging file was not cleaned up: %s", stagedSample)
		}
	}

	// 2. Zero-overwrite check: if target already has README.md (from GitHub entry),
	// Phase 1 MUST reject with TARGET_CONFLICT and write ZERO files (not even local.md!).
	targetConflict := filepath.Join(t.TempDir(), "conflict-out")
	_ = os.MkdirAll(targetConflict, 0o755)
	_ = os.WriteFile(filepath.Join(targetConflict, "README.md"), []byte("EXISTING"), 0o644)

	_, cleanup2, err := engine.PrepareAndPlan(context.Background(), preset, cfg, targetConflict, model.ConflictFail, fetcher)
	cleanup2()
	if err == nil || exitcode.FromError(err).Code != "TARGET_CONFLICT" {
		t.Fatalf("expected TARGET_CONFLICT, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(targetConflict, "local.md")); !os.IsNotExist(err) {
		t.Fatalf("Phase 1 conflict must leave target directory untouched!")
	}
}
