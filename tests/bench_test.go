package tests

import (
	"fmt"
	"testing"

	"eucli-tpl/internal/model"
	"eucli-tpl/internal/search"
)

func BenchmarkSearch100Presets(b *testing.B) {
	presets := make(map[string]model.Preset, 100)
	for i := 0; i < 100; i++ {
		name := fmt.Sprintf("tpl-%03d", i)
		presets[name] = model.Preset{
			Name:        name,
			Description: fmt.Sprintf("Template kit %03d for Go services", i),
			Tags:        []string{"go", fmt.Sprintf("group-%d", i%5)},
			Entries: []model.SourceEntry{
				{ID: "e1", SourceType: model.SourceTypeGitHub, Kind: model.EntryKindDir, Repo: fmt.Sprintf("acme/repo-%d", i), Ref: "main", SubPath: "scaffold"},
			},
		}
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := search.Query(presets, search.Options{Query: "scaffold", SourceType: model.SourceTypeGitHub}); err != nil {
			b.Fatalf("search failed: %v", err)
		}
	}
}
