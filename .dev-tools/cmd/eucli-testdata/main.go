package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math/rand"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"eucli-tpl-devtools/common/testdatagen"
	"eucli-tpl-devtools/common/toolutil"
)

const (
	markerFileName   = ".eucli-testdata.json"
	generatorID      = "eucli-tpl/eucli-testdata-v2"
	fixedTimestamp   = "2026-12-16T00:00:00Z"
	schemaVersion    = 2
	protectedEnvName = "ETPL_DATA_DIR"
)

type topicInfo struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

type presetInfo struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Topics      []string `json:"topics"`
}

var topicCatalog = []topicInfo{
	{Name: "base-minimal", Description: "必备基底：最小 config.json、portal.json、本地文件与目录模板预设及同步 index.json"},
	{Name: "mixed-github", Description: "双源混编：同一预设内混配本地路径与 GitHub 单文件/子目录指针"},
	{Name: "bulk-random", Description: "受控随机批量：按 --seed 与 --count 确定性生成大量本地与 GitHub 平级预设"},
	{Name: "conflict-sample", Description: "目标冲突样本：生成预置同名文件目标目录，供退出码 6 零覆盖验证"},
	{Name: "broken-source", Description: "坏源样本：生成指向缺失本地路径的预设目录，供离线校验与退出码 5 验证"},
}

var presetCatalog = []presetInfo{
	{Name: "minimal", Description: "最小可运行基底态", Topics: []string{"base-minimal"}},
	{Name: "showcase", Description: "功能验收全场景包", Topics: []string{"base-minimal", "mixed-github", "conflict-sample", "broken-source"}},
	{Name: "stress", Description: "高压批量随机预设集", Topics: []string{"base-minimal", "bulk-random"}},
}

type markerData struct {
	Generator string   `json:"generator"`
	Seed      int64    `json:"seed"`
	Count     int      `json:"count"`
	Batches   []string `json:"batches"`
}

type generateOpts struct {
	outDir        string
	repoRoot      string
	preset        string
	topics        []string
	seed          int64
	count         int
	githubAPIBase string
	append        bool
	reset         bool
	asJSON        bool
}

type stringListFlag []string

func (s *stringListFlag) String() string { return strings.Join(*s, ",") }
func (s *stringListFlag) Set(v string) error {
	for _, part := range strings.Split(v, ",") {
		if t := strings.TrimSpace(part); t != "" {
			*s = append(*s, t)
		}
	}
	return nil
}

type tdConfig struct {
	SchemaVersion    int      `json:"schemaVersion"`
	Version          int64    `json:"version"`
	UpdatedAt        string   `json:"updatedAt"`
	MaxFiles         int      `json:"maxFiles"`
	MaxTotalBytes    int64    `json:"maxTotalBytes"`
	MaxDownloadBytes int64    `json:"maxDownloadBytes"`
	GitHubAPIBase    string   `json:"githubApiBase"`
	GitHubTimeoutMs  int      `json:"githubTimeoutMs"`
	DefaultExcludes  []string `json:"defaultExcludes"`
}

type tdPortal struct {
	SchemaVersion int    `json:"schemaVersion"`
	Version       int64  `json:"version"`
	Content       string `json:"content"`
	UpdatedAt     string `json:"updatedAt"`
}

type tdEntry struct {
	ID         string   `json:"id"`
	SourceType string   `json:"sourceType"`
	Kind       string   `json:"kind"`
	Dest       string   `json:"dest,omitempty"`
	Source     string   `json:"source,omitempty"`
	Repo       string   `json:"repo,omitempty"`
	Ref        string   `json:"ref,omitempty"`
	SubPath    string   `json:"subPath,omitempty"`
	Exclude    []string `json:"exclude,omitempty"`
}

type tdPreset struct {
	SchemaVersion int       `json:"schemaVersion"`
	Name          string    `json:"name"`
	Description   string    `json:"description,omitempty"`
	Tags          []string  `json:"tags,omitempty"`
	Entries       []tdEntry `json:"entries"`
	Version       int64     `json:"version"`
	CreatedAt     string    `json:"createdAt"`
	UpdatedAt     string    `json:"updatedAt"`
}

type tdIndexEntry struct {
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	Tags        []string `json:"tags,omitempty"`
	Version     int64    `json:"version"`
	LocalCount  int      `json:"localCount"`
	GitHubCount int      `json:"githubCount"`
	Repos       []string `json:"repos,omitempty"`
	UpdatedAt   string   `json:"updatedAt"`
}

type tdIndex struct {
	SchemaVersion int            `json:"schemaVersion"`
	GeneratedAt   string         `json:"generatedAt"`
	Entries       []tdIndexEntry `json:"entries"`
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		printHelp(stdout)
		return 0
	}
	switch args[0] {
	case "list":
		return runList(args[1:], stdout, stderr)
	case "generate":
		return runGenerate(args[1:], stdout, stderr)
	case "clean":
		return runClean(args[1:], stdout, stderr)
	default:
		_, _ = fmt.Fprintf(stderr, "[FAIL] 未知子命令 %q（可用：list / generate / clean）\n", args[0])
		return 2
	}
}

func printHelp(w io.Writer) {
	_, _ = fmt.Fprint(w, `eucli-testdata (eucli-tpl) - 测试数据即代码生成器（v2 平级双源模型）

用法:
  eucli-testdata list [--json]
  eucli-testdata generate --out <DIR> [--preset minimal|showcase|stress] [--topic <T> ...]
                          [--seed N] [--count N] [--github-api-base URL] [--repo-root DIR]
                          [--append] [--reset] [--json]
  eucli-testdata clean --out <DIR> [--repo-root DIR]
`)
}

func runList(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("list", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "以 JSON 输出")
	fs.Usage = func() {
		_, _ = fmt.Fprintln(stdout, "用法: eucli-testdata list [--json]")
		fs.SetOutput(stdout)
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if *asJSON {
		b, _ := json.MarshalIndent(map[string]any{"topics": topicCatalog, "presets": presetCatalog}, "", "  ")
		_, _ = fmt.Fprintln(stdout, string(b))
		return 0
	}
	_, _ = fmt.Fprintln(stdout, "可用主题（--topic）：")
	for _, t := range topicCatalog {
		_, _ = fmt.Fprintf(stdout, "  %-16s %s\n", t.Name, t.Description)
	}
	_, _ = fmt.Fprintln(stdout, "\n可用预设（--preset）：")
	for _, p := range presetCatalog {
		_, _ = fmt.Fprintf(stdout, "  %-16s %s [%s]\n", p.Name, p.Description, strings.Join(p.Topics, ", "))
	}
	return 0
}

func runGenerate(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("generate", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var opts generateOpts
	var topics stringListFlag
	fs.StringVar(&opts.outDir, "out", "", "外部输出目录（必填）")
	fs.StringVar(&opts.repoRoot, "repo-root", "", "仓库根目录（用于防误写守卫）")
	fs.StringVar(&opts.preset, "preset", "", "预设组合（minimal / showcase / stress）")
	fs.Var(&topics, "topic", "主题原子（可重复）")
	fs.Int64Var(&opts.seed, "seed", 20261216, "确定性随机种子")
	fs.IntVar(&opts.count, "count", 20, "bulk-random 随机预设数量")
	fs.StringVar(&opts.githubAPIBase, "github-api-base", "https://api.github.com", "GitHub API 基础地址")
	fs.BoolVar(&opts.append, "append", false, "在既有目录中增量追加新批次")
	fs.BoolVar(&opts.reset, "reset", false, "清空带标记的既有输出目录并重新生成")
	fs.BoolVar(&opts.asJSON, "json", false, "以 JSON 输出摘要")
	fs.Usage = func() {
		_, _ = fmt.Fprintln(stdout, "用法: eucli-testdata generate --out <DIR> [选项]")
		fs.SetOutput(stdout)
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	opts.topics = topics
	summary, err := generateData(opts)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "[FAIL] %v\n", err)
		return 1
	}
	if opts.asJSON {
		b, _ := json.MarshalIndent(summary, "", "  ")
		_, _ = fmt.Fprintln(stdout, string(b))
		return 0
	}
	_, _ = fmt.Fprintf(stdout, "[OK]   generated eucli-tpl v2 testdata -> %s (presets=%d)\n", summary["outDir"], summary["presetCount"])
	return 0
}

func runClean(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("clean", flag.ContinueOnError)
	fs.SetOutput(stderr)
	outDir := fs.String("out", "", "待清理的外部输出目录（必填）")
	repoRoot := fs.String("repo-root", "", "仓库根目录（用于防误删守卫）")
	fs.Usage = func() {
		_, _ = fmt.Fprintln(stdout, "用法: eucli-testdata clean --out <DIR> [--repo-root DIR]")
		fs.SetOutput(stdout)
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	cleaned, err := cleanData(*outDir, *repoRoot)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "[FAIL] %v\n", err)
		return 1
	}
	_, _ = fmt.Fprintf(stdout, "[OK]   cleaned eucli-tpl v2 testdata -> %s\n", cleaned)
	return 0
}

func cleanData(outDir, repoRoot string) (string, error) {
	absOut, err := testdatagen.ValidateSafeTargetDir(outDir, repoRoot, []string{protectedEnvName})
	if err != nil {
		return "", err
	}
	info, err := os.Stat(absOut)
	if err != nil {
		return "", fmt.Errorf("待清理目录不可访问：%w", err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("待清理路径不是目录：%s", absOut)
	}
	if _, err := readOwnedMarker(filepath.Join(absOut, markerFileName)); err != nil {
		return "", fmt.Errorf("clean 拒绝删除非本生成器管理的目录 %s：%w", absOut, err)
	}
	if err := toolutil.RemoveAllWithRetry(absOut); err != nil {
		return "", err
	}
	return absOut, nil
}

func readOwnedMarker(markerPath string) (markerData, error) {
	raw, err := os.ReadFile(markerPath)
	if err != nil {
		return markerData{}, err
	}
	var marker markerData
	if err := json.Unmarshal(raw, &marker); err != nil {
		return markerData{}, fmt.Errorf("标记文件 %s JSON 损坏: %w", markerFileName, err)
	}
	if marker.Generator != generatorID {
		return markerData{}, fmt.Errorf("标记归属不匹配（generator=%q，期望 %q）", marker.Generator, generatorID)
	}
	return marker, nil
}

func resolveTopics(preset string, explicit []string) ([]string, error) {
	seen := make(map[string]bool)
	var ordered []string
	add := func(name string) error {
		for _, t := range topicCatalog {
			if t.Name == name {
				if !seen[name] {
					seen[name] = true
					ordered = append(ordered, name)
				}
				return nil
			}
		}
		return fmt.Errorf("未知主题 %q", name)
	}

	if preset == "" && len(explicit) == 0 {
		preset = "minimal"
	}
	if preset != "" {
		found := false
		for _, p := range presetCatalog {
			if p.Name == preset {
				found = true
				for _, t := range p.Topics {
					_ = add(t)
				}
				break
			}
		}
		if !found {
			return nil, fmt.Errorf("未知预设 %q", preset)
		}
	}
	for _, t := range explicit {
		if err := add(t); err != nil {
			return nil, err
		}
	}
	return ordered, nil
}

func generateData(opts generateOpts) (map[string]any, error) {
	if opts.append && opts.reset {
		return nil, fmt.Errorf("--append 与 --reset 互斥")
	}
	absOut, err := testdatagen.ValidateSafeTargetDir(opts.outDir, opts.repoRoot, []string{protectedEnvName})
	if err != nil {
		return nil, err
	}
	topics, err := resolveTopics(opts.preset, opts.topics)
	if err != nil {
		return nil, err
	}
	if opts.count <= 0 {
		opts.count = 10
	}
	if strings.TrimSpace(opts.githubAPIBase) == "" {
		opts.githubAPIBase = "https://api.github.com"
	}

	markerPath := filepath.Join(absOut, markerFileName)
	marker, err := prepareOutDir(absOut, markerPath, opts.reset, opts.append)
	if err != nil {
		return nil, err
	}

	dataDir := filepath.Join(absOut, "data-dir")
	presetsDir := filepath.Join(dataDir, "presets")
	srcRoot := filepath.Join(absOut, "sources")
	if err := os.MkdirAll(presetsDir, 0o755); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(srcRoot, 0o755); err != nil {
		return nil, err
	}

	presets := make(map[string]tdPreset)
	if opts.append {
		loadExistingPresets(presetsDir, presets)
	}
	suffix := batchSuffix(opts.append, len(marker.Batches))

	for _, topic := range topics {
		if err := applyTopic(topic, absOut, srcRoot, opts, suffix, presets); err != nil {
			return nil, err
		}
	}

	names, err := persistDataset(dataDir, presetsDir, opts.githubAPIBase, presets)
	if err != nil {
		return nil, err
	}

	marker.Generator = generatorID
	marker.Seed = opts.seed
	marker.Count = opts.count
	marker.Batches = append(marker.Batches, strings.Join(topics, "+"))
	if err := writeJSON(markerPath, marker); err != nil {
		return nil, err
	}

	return map[string]any{
		"outDir":      absOut,
		"dataDir":     dataDir,
		"sourcesDir":  srcRoot,
		"topics":      topics,
		"seed":        opts.seed,
		"presetCount": len(names),
	}, nil
}

func prepareOutDir(absOut, markerPath string, reset, appendMode bool) (markerData, error) {
	var marker markerData
	if reset {
		if _, err := readOwnedMarker(markerPath); err != nil {
			return marker, fmt.Errorf("--reset 拒绝清空无有效 %s 标记的目录：%s (%w)", markerFileName, absOut, err)
		}
		if err := toolutil.RemoveAllWithRetry(absOut); err != nil {
			return marker, err
		}
	}
	if appendMode {
		if existing, err := readOwnedMarker(markerPath); err == nil {
			marker = existing
		}
	}
	if err := os.MkdirAll(absOut, 0o755); err != nil {
		return marker, err
	}
	return marker, nil
}

func loadExistingPresets(presetsDir string, dst map[string]tdPreset) {
	entries, err := os.ReadDir(presetsDir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(presetsDir, e.Name()))
		if err != nil {
			continue
		}
		var p tdPreset
		if json.Unmarshal(raw, &p) == nil && p.Name != "" {
			dst[p.Name] = p
		}
	}
}

func batchSuffix(appendMode bool, existing int) string {
	if appendMode && existing > 0 {
		return fmt.Sprintf("-b%d", existing+1)
	}
	return ""
}

func stampPreset(presets map[string]tdPreset, p tdPreset) {
	p.SchemaVersion = schemaVersion
	p.Version = 1
	p.CreatedAt = fixedTimestamp
	p.UpdatedAt = fixedTimestamp
	presets[p.Name] = p
}

func applyTopic(topic, absOut, srcRoot string, opts generateOpts, suffix string, presets map[string]tdPreset) error {
	switch topic {
	case "base-minimal":
		return addBaseMinimal(srcRoot, suffix, presets)
	case "mixed-github":
		return addMixedGitHub(srcRoot, suffix, presets)
	case "bulk-random":
		return addBulkRandom(srcRoot, opts.seed, opts.count, suffix, presets)
	case "conflict-sample":
		return writeConflictSample(absOut)
	case "broken-source":
		return writeBrokenSample(absOut, opts.githubAPIBase)
	}
	return nil
}

func addBaseMinimal(srcRoot, suffix string, presets map[string]tdPreset) error {
	baseDir := filepath.Join(srcRoot, "base"+suffix)
	if err := os.MkdirAll(filepath.Join(baseDir, "docs"), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(baseDir, "README.md"), []byte("# Base Template\n"), 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(baseDir, "docs", "overview.md"), []byte("# Overview\n"), 0o644); err != nil {
		return err
	}
	stampPreset(presets, tdPreset{
		Name:        "base-local" + suffix,
		Description: "本地基础目录模板",
		Tags:        []string{"base", "local"},
		Entries: []tdEntry{
			{ID: "base-dir", SourceType: "local", Kind: "dir", Source: baseDir, Dest: "."},
		},
	})
	return nil
}

func addMixedGitHub(srcRoot, suffix string, presets map[string]tdPreset) error {
	localNote := filepath.Join(srcRoot, "local-note"+suffix+".md")
	if err := os.WriteFile(localNote, []byte("# Local Note\n"), 0o644); err != nil {
		return err
	}
	stampPreset(presets, tdPreset{
		Name:        "mixed-kit" + suffix,
		Description: "本地与 GitHub 纯净源码混编预设",
		Tags:        []string{"github", "mixed"},
		Entries: []tdEntry{
			{ID: "loc-note", SourceType: "local", Kind: "file", Source: localNote, Dest: "notes/local-note.md"},
			{ID: "gh-license", SourceType: "github", Kind: "file", Repo: "acme/kits", Ref: "main", SubPath: "LICENSE", Dest: "LICENSE"},
			{ID: "gh-base", SourceType: "github", Kind: "dir", Repo: "acme/kits", Ref: "main", SubPath: "go-base", Dest: "src"},
		},
	})
	return nil
}

func addBulkRandom(srcRoot string, seed int64, count int, suffix string, presets map[string]tdPreset) error {
	rng := rand.New(rand.NewSource(seed))
	bulkDir := filepath.Join(srcRoot, "bulk"+suffix)
	if err := os.MkdirAll(bulkDir, 0o755); err != nil {
		return err
	}
	for i := 0; i < count; i++ {
		name := fmt.Sprintf("rand-%03d%s", i, suffix)
		if rng.Intn(2) == 0 {
			f := filepath.Join(bulkDir, fmt.Sprintf("file-%03d.txt", i))
			if err := os.WriteFile(f, []byte(fmt.Sprintf("seed=%d idx=%d\n", seed, i)), 0o644); err != nil {
				return err
			}
			stampPreset(presets, tdPreset{
				Name:        name,
				Description: fmt.Sprintf("随机本地预设 %03d", i),
				Tags:        []string{"stress", "local"},
				Entries: []tdEntry{
					{ID: "e1", SourceType: "local", Kind: "file", Source: f, Dest: fmt.Sprintf("file-%03d.txt", i)},
				},
			})
		} else {
			stampPreset(presets, tdPreset{
				Name:        name,
				Description: fmt.Sprintf("随机 GitHub 预设 %03d", i),
				Tags:        []string{"stress", "github"},
				Entries: []tdEntry{
					{ID: "e1", SourceType: "github", Kind: "dir", Repo: fmt.Sprintf("acme/tpl-%02d", i%10), Ref: "main", SubPath: "kit", Dest: "."},
				},
			})
		}
	}
	return nil
}

func writeConflictSample(absOut string) error {
	target := filepath.Join(absOut, "conflict-target")
	if err := os.MkdirAll(target, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(target, "README.md"), []byte("EXISTING_DO_NOT_OVERWRITE\n"), 0o644)
}

func writeBrokenSample(absOut, apiBase string) error {
	brokenData := filepath.Join(absOut, "broken-data-dir")
	presetsDir := filepath.Join(brokenData, "presets")
	if err := os.MkdirAll(presetsDir, 0o755); err != nil {
		return err
	}
	if err := writeJSON(filepath.Join(brokenData, "config.json"), defaultConfig(apiBase)); err != nil {
		return err
	}
	p := tdPreset{
		SchemaVersion: schemaVersion,
		Name:          "broken-preset",
		Description:   "缺失本地源样本",
		Version:       1,
		CreatedAt:     fixedTimestamp,
		UpdatedAt:     fixedTimestamp,
		Entries: []tdEntry{
			{ID: "missing", SourceType: "local", Kind: "file", Source: filepath.Join(absOut, "does-not-exist.txt"), Dest: "x.txt"},
		},
	}
	return writeJSON(filepath.Join(presetsDir, "broken-preset.json"), p)
}

func persistDataset(dataDir, presetsDir, apiBase string, presets map[string]tdPreset) ([]string, error) {
	if err := writeJSON(filepath.Join(dataDir, "config.json"), defaultConfig(apiBase)); err != nil {
		return nil, err
	}
	if err := writeJSON(filepath.Join(dataDir, "portal.json"), tdPortal{
		SchemaVersion: schemaVersion,
		Version:       1,
		Content:       "# 模板导读\n- `base-local`: 本地基底\n- `mixed-kit`: 双源混编",
		UpdatedAt:     fixedTimestamp,
	}); err != nil {
		return nil, err
	}
	names := make([]string, 0, len(presets))
	for n := range presets {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		if err := writeJSON(filepath.Join(presetsDir, n+".json"), presets[n]); err != nil {
			return nil, err
		}
	}
	if err := writeJSON(filepath.Join(dataDir, "index.json"), buildIndex(presets, names)); err != nil {
		return nil, err
	}
	return names, nil
}

func defaultConfig(apiBase string) tdConfig {
	return tdConfig{
		SchemaVersion:    schemaVersion,
		Version:          1,
		UpdatedAt:        fixedTimestamp,
		MaxFiles:         5000,
		MaxTotalBytes:    100 * 1024 * 1024,
		MaxDownloadBytes: 100 * 1024 * 1024,
		GitHubAPIBase:    apiBase,
		GitHubTimeoutMs:  60000,
		DefaultExcludes:  []string{".git", ".hg", ".svn", ".DS_Store", "Thumbs.db"},
	}
}

func buildIndex(presets map[string]tdPreset, sortedNames []string) tdIndex {
	entries := make([]tdIndexEntry, 0, len(sortedNames))
	for _, n := range sortedNames {
		p := presets[n]
		loc, gh := 0, 0
		repoSet := make(map[string]struct{})
		for _, e := range p.Entries {
			if e.SourceType == "github" {
				gh++
				repoSet[e.Repo] = struct{}{}
			} else {
				loc++
			}
		}
		var repos []string
		for r := range repoSet {
			repos = append(repos, r)
		}
		sort.Strings(repos)
		entries = append(entries, tdIndexEntry{
			Name:        p.Name,
			Description: p.Description,
			Tags:        p.Tags,
			Version:     p.Version,
			LocalCount:  loc,
			GitHubCount: gh,
			Repos:       repos,
			UpdatedAt:   p.UpdatedAt,
		})
	}
	return tdIndex{
		SchemaVersion: schemaVersion,
		GeneratedAt:   fixedTimestamp,
		Entries:       entries,
	}
}

func writeJSON(path string, v any) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return err
	}
	return toolutil.AtomicWriteFile(path, buf.Bytes(), 0o644)
}
