package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCheckVersionAndManifest(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "version.json"), []byte(`{"version":"0.1.0"}`), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "README.md"), []byte("# ok\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "eucli-cli.json"), []byte(`{
		"id": "eucli-tpl",
		"versionSource": "version.json",
		"package": { "windowsExecutable": "etpl.exe", "linuxExecutable": "etpl", "include": ["README.md"] }
	}`), 0o644)

	if err := checkVersionAndManifest(dir, "eucli-tpl", "etpl.exe", "etpl"); err != nil {
		t.Fatalf("expected valid manifest, got %v", err)
	}

	_ = os.WriteFile(filepath.Join(dir, "version.json"), []byte(`{"version":"bad"}`), 0o644)
	if err := checkVersionAndManifest(dir, "eucli-tpl", "etpl.exe", "etpl"); err == nil {
		t.Fatal("expected invalid semver error")
	}

	_ = os.WriteFile(filepath.Join(dir, "version.json"), []byte(`{"version":"0.1.0"}`), 0o644)
	_ = os.Remove(filepath.Join(dir, "README.md"))
	if err := checkVersionAndManifest(dir, "eucli-tpl", "etpl.exe", "etpl"); err == nil {
		t.Fatal("expected missing include error")
	}

	_ = os.WriteFile(filepath.Join(dir, "README.md"), []byte("# ok\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "eucli-cli.json"), []byte(`{
		"id": "eucli-tpl",
		"versionSource": "version.json",
		"package": { "windowsExecutable": "etpl.exe", "include": ["README.md"] }
	}`), 0o644)
	if err := checkVersionAndManifest(dir, "eucli-tpl", "etpl.exe", "etpl"); err == nil {
		t.Fatal("expected missing linuxExecutable error")
	}
}
