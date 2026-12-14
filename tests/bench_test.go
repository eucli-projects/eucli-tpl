package tests

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"eucli-tpl/internal/engine"
	"eucli-tpl/internal/model"
)

func BenchmarkPlanAndApplyTree(b *testing.B) {
	srcDir := b.TempDir()
	for i := 0; i < 20; i++ {
		p := filepath.Join(srcDir, fmt.Sprintf("mod-%02d", i%4), fmt.Sprintf("doc-%02d.md", i))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			b.Fatal(err)
		}
		body := fmt.Sprintf("# Template Doc %d\ncontent line for benchmark\n", i)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			b.Fatal(err)
		}
	}
	presets := map[string]model.Preset{
		"bench-tree": {
			Name:    "bench-tree",
			Entries: []model.SourceEntry{{Kind: model.EntryKindDir, Source: srcDir, Dest: "."}},
		},
	}
	cfg := model.DefaultConfig()

	warmTarget := b.TempDir()
	plan, err := engine.Plan(presets, cfg, "bench-tree", warmTarget, model.ConflictFail)
	if err != nil {
		b.Fatal(err)
	}
	if _, err := engine.Apply(plan); err != nil {
		b.Fatal(err)
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		target := b.TempDir()
		b.StartTimer()

		p, err := engine.Plan(presets, cfg, "bench-tree", target, model.ConflictFail)
		if err != nil {
			b.Fatal(err)
		}
		if _, err := engine.Apply(p); err != nil {
			b.Fatal(err)
		}
	}
}
