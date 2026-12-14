package store

import (
	"os"
	"path/filepath"
	"testing"

	"eucli-tpl/internal/datadir"
	"eucli-tpl/internal/exitcode"
	"eucli-tpl/internal/model"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()
	return New(datadir.Resolved{Path: t.TempDir(), Source: datadir.SourceFlag, IsOverride: true})
}

func TestStoreOptimisticLockCorruptAndRefIntegrity(t *testing.T) {
	st := newTestStore(t)

	cfg, err := st.LoadConfig()
	if err != nil || cfg.MaxFiles != model.DefaultMaxFiles {
		t.Fatalf("load default config failed: cfg=%+v err=%v", cfg, err)
	}

	// Dry-run does not create file.
	cfg.MaxFiles = 100
	if _, err := st.SaveConfig(cfg, nil, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(st.Dir.Path, configFileName)); !os.IsNotExist(err) {
		t.Fatalf("dry-run should not write config.json")
	}

	v0 := int64(0)
	if _, err := st.SaveConfig(cfg, &v0, false); err != nil {
		t.Fatal(err)
	}
	// Stale expected version fails with exit 6.
	if _, err := st.SaveConfig(cfg, &v0, false); exitcode.FromError(err).ExitCode != exitcode.Conflict {
		t.Fatalf("expected VERSION_CONFLICT, got %v", err)
	}

	// Referential protection on included preset.
	srcFile := filepath.Join(t.TempDir(), "base.txt")
	if err := os.WriteFile(srcFile, []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}
	base := model.Preset{
		Name: "base",
		Entries: []model.SourceEntry{{
			Kind:   model.EntryKindFile,
			Source: srcFile,
		}},
	}
	if _, _, err := st.SetPreset(base, nil, false); err != nil {
		t.Fatal(err)
	}
	parent := model.Preset{
		Name:     "parent",
		Includes: []string{"base"},
	}
	if _, _, err := st.SetPreset(parent, nil, false); err != nil {
		t.Fatal(err)
	}

	_, err = st.RemovePreset("base", nil, false, false)
	if appErr := exitcode.FromError(err); appErr.ExitCode != exitcode.Conflict || appErr.Code != "PRESET_IN_USE" {
		t.Fatalf("expected PRESET_IN_USE, got %+v", appErr)
	}
	if _, err := st.RemovePreset("base", nil, true, false); err != nil {
		t.Fatalf("forced remove failed: %v", err)
	}

	// Corrupt JSON fails loudly with exit 3.
	if err := os.WriteFile(filepath.Join(st.Dir.Path, presetsFileName), []byte("{bad"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.LoadPresets(); exitcode.FromError(err).ExitCode != exitcode.ConfigInvalid {
		t.Fatalf("expected ConfigInvalid on corrupt presets.json, got %v", err)
	}
}
