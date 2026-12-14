package datadir

import (
	"os"
	"path/filepath"
	"testing"

	"eucli-tpl/internal/exitcode"
	"eucli-tpl/internal/model"
)

func TestResolvePrecedenceAndRejection(t *testing.T) {
	tmp := t.TempDir()
	envDir := filepath.Join(tmp, "from-env")
	flagDir := filepath.Join(tmp, "from-flag")
	regularFile := filepath.Join(tmp, "file.txt")
	if err := os.WriteFile(regularFile, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	t.Setenv(model.DataDirEnvVar, envDir)

	res, err := Resolve(true, flagDir)
	if err != nil || res.Source != SourceFlag || !res.IsOverride || res.Path != flagDir {
		t.Fatalf("unexpected flag resolve: res=%+v err=%v", res, err)
	}

	res, err = Resolve(false, "")
	if err != nil || res.Source != SourceEnv || !res.IsOverride || res.Path != envDir {
		t.Fatalf("unexpected env resolve: res=%+v err=%v", res, err)
	}

	// Empty explicit --data-dir fails with exit 3.
	if _, err := Resolve(true, "  "); exitcode.FromError(err).ExitCode != exitcode.ConfigInvalid {
		t.Fatalf("expected ConfigInvalid for empty --data-dir, got %v", err)
	}

	// Explicit file path fails with exit 3 and never falls back.
	if _, err := Resolve(true, regularFile); exitcode.FromError(err).ExitCode != exitcode.ConfigInvalid {
		t.Fatalf("expected ConfigInvalid for file --data-dir, got %v", err)
	}

	t.Setenv(model.DataDirEnvVar, regularFile)
	if _, err := Resolve(false, ""); exitcode.FromError(err).ExitCode != exitcode.ConfigInvalid {
		t.Fatalf("expected ConfigInvalid for file env dir, got %v", err)
	}
}

func TestWriteFileAtomic(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "presets.json")
	if err := WriteFileAtomic(target, []byte(`{"a":1}`)); err != nil {
		t.Fatal(err)
	}
	if err := WriteFileAtomic(target, []byte(`{"a":2}`)); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "presets.json" {
		t.Fatalf("unexpected leftover files: %v", entries)
	}
}
