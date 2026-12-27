package tests

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	euclitpl "eucli-tpl"
	"eucli-tpl/internal/cli"
	"eucli-tpl/internal/exitcode"
)

var semverThreeSegRe = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)

func TestContractVersionAndReleaseManifestSync(t *testing.T) {
	ver := euclitpl.Version()
	if !semverThreeSegRe.MatchString(ver) {
		t.Fatalf("version.json must hold a valid 3-segment semver, got %q", ver)
	}

	root := filepath.Join("..")
	rawManifest, err := os.ReadFile(filepath.Join(root, "eucli-cli.json"))
	if err != nil {
		t.Fatalf("read eucli-cli.json failed: %v", err)
	}
	var manifest struct {
		ID            string `json:"id"`
		VersionSource string `json:"versionSource"`
		Package       struct {
			WindowsExecutable string   `json:"windowsExecutable"`
			LinuxExecutable   string   `json:"linuxExecutable"`
			Include           []string `json:"include"`
		} `json:"package"`
	}
	if err := json.Unmarshal(rawManifest, &manifest); err != nil {
		t.Fatalf("invalid eucli-cli.json: %v", err)
	}
	if manifest.ID != "eucli-tpl" {
		t.Fatalf("expected eucli-cli.json id=eucli-tpl, got %q", manifest.ID)
	}
	if manifest.VersionSource != "version.json" {
		t.Fatalf("expected versionSource=version.json, got %q", manifest.VersionSource)
	}
	if manifest.Package.WindowsExecutable != "etpl.exe" {
		t.Fatalf("expected windowsExecutable=etpl.exe, got %q", manifest.Package.WindowsExecutable)
	}
	if manifest.Package.LinuxExecutable != "etpl" {
		t.Fatalf("expected linuxExecutable=etpl, got %q", manifest.Package.LinuxExecutable)
	}
	for _, rel := range manifest.Package.Include {
		info, statErr := os.Stat(filepath.Join(root, filepath.FromSlash(rel)))
		if statErr != nil || info.IsDir() {
			t.Fatalf("eucli-cli.json include file %q missing or is a directory: %v", rel, statErr)
		}
	}

	var out, errBuf bytes.Buffer
	code := cli.Run([]string{"--version"}, strings.NewReader(""), &out, &errBuf)
	if code != exitcode.OK || !strings.Contains(out.String(), ver) {
		t.Fatalf("--version failed: code=%d out=%q err=%q", code, out.String(), errBuf.String())
	}
}
