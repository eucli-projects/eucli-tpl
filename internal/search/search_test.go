package search_test

import (
	"testing"

	"eucli-tpl/internal/model"
	"eucli-tpl/internal/search"
)

func TestSearchAcrossLocalAndGitHubEntries(t *testing.T) {
	presets := map[string]model.Preset{
		"go-scaffold": {
			Name:        "go-scaffold",
			Description: "Standard Go CLI skeleton",
			Tags:        []string{"go", "cli"},
			Entries: []model.SourceEntry{
				{ID: "gh-base", SourceType: model.SourceTypeGitHub, Kind: model.EntryKindDir, Repo: "noelle-silva/go-templates", Ref: "main", SubPath: "cli-base"},
			},
		},
		"local-docs": {
			Name:        "local-docs",
			Description: "Local markdown docs template",
			Tags:        []string{"docs"},
			Entries: []model.SourceEntry{
				{ID: "loc-doc", SourceType: model.SourceTypeLocal, Kind: model.EntryKindDir, Source: `E:\templates\doc-pack`},
			},
		},
	}

	hits, err := search.Query(presets, search.Options{Query: "noelle-silva/go-templates", SourceType: model.SourceTypeGitHub})
	if err != nil {
		t.Fatalf("search github failed: %v", err)
	}
	if len(hits) != 1 || hits[0].Name != "go-scaffold" {
		t.Fatalf("unexpected github search hits: %+v", hits)
	}

	hitsLoc, err := search.Query(presets, search.Options{Query: "doc-pack", SourceType: model.SourceTypeLocal})
	if err != nil {
		t.Fatalf("search local failed: %v", err)
	}
	if len(hitsLoc) != 1 || hitsLoc[0].Name != "local-docs" {
		t.Fatalf("unexpected local search hits: %+v", hitsLoc)
	}
}
