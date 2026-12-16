package model_test

import (
	"testing"

	"eucli-tpl/internal/model"
)

func TestSourceEntryValidationLocalAndGitHub(t *testing.T) {
	// Valid GitHub single file entry.
	ghFile := model.SourceEntry{
		SourceType: model.SourceTypeGitHub,
		Kind:       model.EntryKindFile,
		Repo:       "noelle-silva/demo-templates",
		Ref:        "main",
		SubPath:    "docs/README.md",
	}
	if err := ghFile.ValidateAndNormalize(0); err != nil {
		t.Fatalf("valid github file entry failed: %v", err)
	}
	if ghFile.Dest != "README.md" {
		t.Fatalf("default dest for github file = %q, want README.md", ghFile.Dest)
	}

	// Valid GitHub whole-repo dir entry (empty subPath allowed).
	ghRepo := model.SourceEntry{
		SourceType: model.SourceTypeGitHub,
		Kind:       model.EntryKindDir,
		Repo:       "noelle-silva/demo-templates",
	}
	if err := ghRepo.ValidateAndNormalize(1); err != nil {
		t.Fatalf("valid github dir entry failed: %v", err)
	}
	if ghRepo.Dest != "." {
		t.Fatalf("default dest for github dir = %q, want '.'", ghRepo.Dest)
	}

	// Reject invalid cases.
	badCases := []struct {
		name  string
		entry model.SourceEntry
	}{
		{"github_file_missing_subpath", model.SourceEntry{SourceType: "github", Kind: "file", Repo: "a/b"}},
		{"github_bad_repo_url", model.SourceEntry{SourceType: "github", Kind: "dir", Repo: "https://github.com/a/b"}},
		{"github_dot_git_suffix", model.SourceEntry{SourceType: "github", Kind: "dir", Repo: "a/b.git"}},
		{"github_traversal_subpath", model.SourceEntry{SourceType: "github", Kind: "file", Repo: "a/b", SubPath: "../secret"}},
		{"github_backslash_subpath", model.SourceEntry{SourceType: "github", Kind: "file", Repo: "a/b", SubPath: `a\b.txt`}},
		{"github_with_local_source", model.SourceEntry{SourceType: "github", Kind: "dir", Repo: "a/b", Source: "/tmp/x"}},
		{"local_with_repo", model.SourceEntry{SourceType: "local", Kind: "dir", Source: "/tmp/x", Repo: "a/b"}},
		{"bad_source_type", model.SourceEntry{SourceType: "command", Kind: "dir", Source: "/tmp/x"}},
		{"windows_reserved_dest", model.SourceEntry{SourceType: "github", Kind: "file", Repo: "a/b", SubPath: "x.txt", Dest: "CON.txt"}},
	}
	for _, tc := range badCases {
		t.Run(tc.name, func(t *testing.T) {
			e := tc.entry
			if err := e.ValidateAndNormalize(0); err == nil {
				t.Fatalf("expected validation error for %s", tc.name)
			}
		})
	}

	// Strict JSON rejects legacy `includes` field cleanly (flat zero-nesting contract).
	var p model.Preset
	if err := model.DecodeStrictJSON([]byte(`{"name":"x","includes":["y"],"entries":[]}`), &p); err == nil {
		t.Fatalf("expected strict JSON to reject removed 'includes' field")
	}
}
