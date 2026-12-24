package tests

import (
	"strings"
	"testing"

	"eucli-tpl/internal/model"
)

func TestPropertyGitHubValidatorsRejectTraversalAndBadSchemes(t *testing.T) {
	badRepos := []string{
		"", "onlyowner", "a/b/c", "https://github.com/a/b", "git@github.com:a/b",
		"a/b.git", "../a/b", "-bad/repo", "owner/..", "owner/.",
	}
	for _, r := range badRepos {
		if _, _, err := model.ValidateGitHubRepo(r); err == nil {
			t.Fatalf("expected ValidateGitHubRepo to reject %q", r)
		}
	}

	badSubPaths := []string{
		"/abs/path", "../escape", "a/../b", `win\path`, "a//b", "./rel", "a/.",
	}
	for _, s := range badSubPaths {
		if _, err := model.ValidateGitHubSubPath(s, true); err == nil {
			t.Fatalf("expected ValidateGitHubSubPath to reject %q", s)
		}
	}
}

func FuzzGitHubRepoAndSubPath(f *testing.F) {
	f.Add("eucli-projects/eucli-tpl", "docs/README.md")
	f.Add("https://github.com/a/b", "../secret")
	f.Add("a/b.git", "a\\b")
	f.Fuzz(func(t *testing.T, repo, sub string) {
		owner, name, err := model.ValidateGitHubRepo(repo)
		if err == nil {
			if strings.Contains(owner, "/") || strings.Contains(name, "/") || strings.HasSuffix(name, ".git") {
				t.Fatalf("validated unsafe repo: %q/%q", owner, name)
			}
		}
		cleanSub, err := model.ValidateGitHubSubPath(sub, false)
		if err == nil {
			if strings.HasPrefix(cleanSub, "/") || strings.Contains(cleanSub, "..") || strings.Contains(cleanSub, `\`) {
				t.Fatalf("validated unsafe subPath: %q", cleanSub)
			}
		}
	})
}
