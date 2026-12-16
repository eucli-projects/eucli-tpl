package store_test

import (
	"os"
	"path/filepath"
	"testing"

	"eucli-tpl/internal/datadir"
	"eucli-tpl/internal/exitcode"
	"eucli-tpl/internal/model"
	"eucli-tpl/internal/store"
)

func TestStoreFlatMixedPresetsPortalAndAutoSyncedIndex(t *testing.T) {
	dir := t.TempDir()
	st := store.New(datadir.Resolved{Path: dir, Source: datadir.SourceFlag})

	// Portal lifecycle: default empty -> dry-run -> save -> version conflict -> clear.
	p0, err := st.LoadPortal()
	if err != nil || p0.Version != 0 || p0.Content != "" {
		t.Fatalf("unexpected initial portal: %+v err=%v", p0, err)
	}
	if _, err := st.SavePortal("# 模板总目录", store.WriteOptions{DryRun: true}); err != nil {
		t.Fatalf("portal dry-run failed: %v", err)
	}
	if pCheck, _ := st.LoadPortal(); pCheck.Version != 0 {
		t.Fatalf("dry-run mutated portal")
	}
	p1, err := st.SavePortal("# 模板总目录\n- starter", store.WriteOptions{})
	if err != nil || p1.Version != 1 {
		t.Fatalf("SavePortal failed: %+v err=%v", p1, err)
	}
	stale := int64(0)
	if _, err := st.SavePortal("x", store.WriteOptions{ExpectedVersion: &stale}); err == nil || exitcode.FromError(err).Code != "VERSION_CONFLICT" {
		t.Fatalf("expected VERSION_CONFLICT, got %v", err)
	}
	okVer := int64(1)
	if p2, err := st.ClearPortal(store.WriteOptions{ExpectedVersion: &okVer}); err != nil || p2.Version != 2 || p2.Content != "" {
		t.Fatalf("ClearPortal failed: %+v err=%v", p2, err)
	}

	// Flat preset mixing local path + GitHub source.
	srcFile := filepath.Join(t.TempDir(), "local.txt")
	_ = os.WriteFile(srcFile, []byte("hi"), 0o644)

	saved, err := st.SavePreset(model.Preset{
		Name:        "starter",
		Description: "Mixed local + github starter",
		Tags:        []string{"starter"},
		Entries: []model.SourceEntry{
			{ID: "loc1", SourceType: model.SourceTypeLocal, Kind: model.EntryKindFile, Source: srcFile},
			{ID: "gh1", SourceType: model.SourceTypeGitHub, Kind: model.EntryKindDir, Repo: "noelle-silva/starter", Ref: "main", SubPath: "base"},
		},
	}, store.WriteOptions{})
	if err != nil {
		t.Fatalf("SavePreset failed: %v", err)
	}
	if saved.Version != 1 || len(saved.Entries) != 2 {
		t.Fatalf("unexpected saved preset: %+v", saved)
	}

	// Derived index.json must be automatically synced!
	idx, err := st.LoadIndex()
	if err != nil || len(idx.Entries) != 1 || idx.Entries[0].LocalCount != 1 || idx.Entries[0].GitHubCount != 1 {
		t.Fatalf("unexpected auto-synced index: %+v err=%v", idx, err)
	}
	vr, err := st.VerifyIndex()
	if err != nil || !vr.InSync {
		t.Fatalf("VerifyIndex expected in-sync, got %+v err=%v", vr, err)
	}

	// Remove index.json -> VerifyIndex detects drift -> RebuildIndex repairs it.
	_ = os.Remove(filepath.Join(dir, "index.json"))
	vr2, err := st.VerifyIndex()
	if err != nil || vr2.InSync {
		t.Fatalf("VerifyIndex should detect missing index.json, got %+v err=%v", vr2, err)
	}
	if rebuilt, err := st.RebuildIndex(); err != nil || len(rebuilt.Entries) != 1 {
		t.Fatalf("RebuildIndex failed: %+v err=%v", rebuilt, err)
	}
}
