package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strings"

	"eucli-tpl-devtools/internal/toolutil"
)

const markerFileName = ".eucli-testdata.json"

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
	{Name: "base-minimal", Description: "必备基底：合法 config.json、基准单文件源模板与最小指针预设"},
	{Name: "rich-tree", Description: "目录树与组合预设：含中文路径/正文、空子目录、.git 杂项与 *.tmp 排除样本"},
	{Name: "bulk-random", Description: "受控随机批量：按 --seed 与 --count 确定性生成多层级源模板树"},
	{Name: "conflict-cases", Description: "冲突验证样本：预置含同名文件的目标目录，验证默认策略零覆盖拦截"},
	{Name: "broken-and-corrupt", Description: "冻结坏指针与坏状态样本：断链源指针预设（退出码 5）与损坏配置目录（退出码 3）"},
}

var presetCatalog = []presetInfo{
	{Name: "minimal", Description: "最小可运行基底态", Topics: []string{"base-minimal"}},
	{Name: "showcase", Description: "功能与安全验收全场景包", Topics: []string{"base-minimal", "rich-tree", "conflict-cases", "broken-and-corrupt"}},
	{Name: "stress", Description: "高压批量随机目录树", Topics: []string{"base-minimal", "bulk-random"}},
}

type markerData struct {
	Generator string   `json:"generator"`
	Seed      int64    `json:"seed"`
	Count     int      `json:"count"`
	Batches   []string `json:"batches"`
}

type generateOpts struct {
	outDir   string
	repoRoot string
	preset   string
	topics   []string
	seed     int64
	count    int
	append   bool
	reset    bool
	asJSON   bool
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

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		printHelp()
		return 0
	}
	switch args[0] {
	case "list":
		return runList(args[1:])
	case "generate":
		return runGenerate(args[1:])
	default:
		_, _ = fmt.Fprintf(os.Stderr, "[FAIL] 未知子命令 %q（可用：list / generate）\n", args[0])
		return 2
	}
}

func printHelp() {
	fmt.Print(`eucli-testdata (eucli-tpl) - 测试数据即代码生成器

用法:
  eucli-testdata list [--json]
  eucli-testdata generate --out <DIR> [--preset minimal|showcase|stress] [--topic <T> ...]
                          [--seed N] [--count N] [--repo-root DIR]
                          [--append] [--reset] [--json]
`)
}

func runList(args []string) int {
	fs := flag.NewFlagSet("list", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "以 JSON 输出目录")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(map[string]any{"topics": topicCatalog, "presets": presetCatalog})
		return 0
	}
	fmt.Println("主题原子：")
	for _, t := range topicCatalog {
		fmt.Printf("  - %-20s %s\n", t.Name, t.Description)
	}
	fmt.Println("叠层预设：")
	for _, p := range presetCatalog {
		fmt.Printf("  - %-20s [%s] %s\n", p.Name, strings.Join(p.Topics, ", "), p.Description)
	}
	return 0
}

func runGenerate(args []string) int {
	fs := flag.NewFlagSet("generate", flag.ContinueOnError)
	var opts generateOpts
	var topics stringListFlag
	fs.StringVar(&opts.outDir, "out", "", "必填：外部输出目录")
	fs.StringVar(&opts.repoRoot, "repo-root", "", "源码仓根目录（用于越界拦截）")
	fs.StringVar(&opts.preset, "preset", "", "预设名：minimal | showcase | stress")
	fs.Var(&topics, "topic", "主题原子名（可重复或逗号分隔）")
	fs.Int64Var(&opts.seed, "seed", 20261214, "确定性随机种子")
	fs.IntVar(&opts.count, "count", 30, "bulk-random 生成文件数")
	fs.BoolVar(&opts.append, "append", false, "防重增量追加模式")
	fs.BoolVar(&opts.reset, "reset", false, "仅在存在生成器标记时重置目录")
	fs.BoolVar(&opts.asJSON, "json", false, "输出 JSON 摘要")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	opts.topics = topics

	summary, err := generateData(opts)
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "[FAIL] %v\n", err)
		return 1
	}
	if opts.asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(summary)
		return 0
	}
	fmt.Printf("[OK]   generated eucli-tpl testdata at %s (topics=%s, seed=%d)\n",
		summary["outDir"], strings.Join(summary["topics"].([]string), ","), opts.seed)
	return 0
}

func generateData(opts generateOpts) (map[string]any, error) {
	if opts.append && opts.reset {
		return nil, fmt.Errorf("--append 与 --reset 互斥")
	}
	absOut, err := toolutil.ValidateOutDir(opts.outDir, opts.repoRoot, "ETPL_DATA_DIR")
	if err != nil {
		return nil, err
	}
	resolvedTopics, err := resolveTopicSelection(opts.preset, opts.topics, opts.append)
	if err != nil {
		return nil, err
	}

	markerPath := filepath.Join(absOut, markerFileName)
	if opts.reset {
		if err := safeResetDir(absOut, markerPath); err != nil {
			return nil, err
		}
	}

	var marker markerData
	if opts.append {
		raw, err := os.ReadFile(markerPath)
		if err != nil {
			return nil, fmt.Errorf("--append 要求目标目录已存在 %s 标记: %w", markerFileName, err)
		}
		if err := json.Unmarshal(raw, &marker); err != nil {
			return nil, fmt.Errorf("解析既有标记文件失败: %w", err)
		}
	} else {
		if err := os.MkdirAll(absOut, 0o755); err != nil {
			return nil, err
		}
		marker = markerData{Generator: "eucli-tpl-testdata", Seed: opts.seed, Count: opts.count}
	}

	batchSuffix := ""
	if opts.append {
		batchSuffix = fmt.Sprintf("-b%d", len(marker.Batches)+1)
	}

	stateDir := filepath.Join(absOut, "data-dir")
	if err := os.MkdirAll(stateDir, 0o755); err != nil {
		return nil, err
	}
	st, err := loadOrInitState(stateDir, opts.append)
	if err != nil {
		return nil, err
	}

	for _, topic := range resolvedTopics {
		if err := applyTopic(absOut, st, topic, opts, batchSuffix); err != nil {
			return nil, err
		}
	}

	if err := saveState(stateDir, st); err != nil {
		return nil, err
	}

	marker.Batches = append(marker.Batches, strings.Join(resolvedTopics, "+"))
	if err := writeJSONFile(markerPath, marker); err != nil {
		return nil, err
	}

	return map[string]any{
		"outDir":      absOut,
		"dataDir":     stateDir,
		"topics":      resolvedTopics,
		"seed":        opts.seed,
		"presetCount": len(st.presets),
		"append":      opts.append,
	}, nil
}

func safeResetDir(absOut, markerPath string) error {
	info, err := os.Stat(absOut)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("目标路径不是目录：%s", absOut)
	}
	if _, err := os.Stat(markerPath); err != nil {
		return fmt.Errorf("拒绝重置非生成器创建的目录（缺少 %s）：%s", markerFileName, absOut)
	}
	return os.RemoveAll(absOut)
}

func resolveTopicSelection(preset string, extraTopics []string, isAppend bool) ([]string, error) {
	var selected []string
	if !isAppend {
		selected = append(selected, "base-minimal")
	}
	if preset != "" {
		found := false
		for _, p := range presetCatalog {
			if p.Name == preset {
				selected = append(selected, p.Topics...)
				found = true
				break
			}
		}
		if !found {
			return nil, fmt.Errorf("未知预设 %q", preset)
		}
	}
	selected = append(selected, extraTopics...)
	if len(selected) == 0 {
		return nil, fmt.Errorf("请至少指定 --preset 或 --topic")
	}

	validSet := make(map[string]bool, len(topicCatalog))
	for _, t := range topicCatalog {
		validSet[t.Name] = true
	}
	seen := make(map[string]bool)
	dedup := make([]string, 0, len(selected))
	for _, t := range selected {
		if !validSet[t] {
			return nil, fmt.Errorf("未知主题原子 %q", t)
		}
		if !seen[t] {
			seen[t] = true
			dedup = append(dedup, t)
		}
	}
	return dedup, nil
}

type generatedState struct {
	config  map[string]any
	presets map[string]map[string]any
}

func loadOrInitState(stateDir string, isAppend bool) (*generatedState, error) {
	st := &generatedState{
		config: map[string]any{
			"schemaVersion":   1,
			"version":         1,
			"maxFiles":        5000,
			"maxTotalBytes":   104857600,
			"defaultExcludes": []string{".git", ".hg", ".svn", ".DS_Store", "Thumbs.db"},
		},
		presets: map[string]map[string]any{},
	}
	if !isAppend {
		return st, nil
	}
	if raw, err := os.ReadFile(filepath.Join(stateDir, "presets.json")); err == nil {
		var pf struct {
			Items map[string]map[string]any `json:"items"`
		}
		if err := json.Unmarshal(raw, &pf); err != nil {
			return nil, err
		}
		if pf.Items != nil {
			st.presets = pf.Items
		}
	}
	return st, nil
}

func applyTopic(absOut string, st *generatedState, topic string, opts generateOpts, suffix string) error {
	srcBase := filepath.Join(absOut, "sources")
	switch topic {
	case "base-minimal":
		baseFile := filepath.Join(srcBase, "base"+suffix, ".gitattributes")
		if err := writeTextFile(baseFile, "* text=auto eol=lf\n*.ps1 text eol=crlf\n"); err != nil {
			return err
		}
		name := "base-git" + suffix
		st.presets[name] = map[string]any{
			"name":        name,
			"description": "必备基底：标准 Git 换行属性模板",
			"tags":        []string{"base"},
			"entries": []any{map[string]any{
				"id": "gitattributes", "kind": "file", "source": baseFile, "dest": ".gitattributes",
			}},
			"version": 1,
		}
	case "rich-tree":
		treeDir := filepath.Join(srcBase, "docs-tree"+suffix)
		if err := writeTextFile(filepath.Join(treeDir, "README.md"), "# 文档总索引\n"); err != nil {
			return err
		}
		if err := writeTextFile(filepath.Join(treeDir, "guides", "入门指南.md"), "模板起步内容 v1\n"); err != nil {
			return err
		}
		if err := writeTextFile(filepath.Join(treeDir, ".git", "HEAD"), "ref: refs/heads/main\n"); err != nil {
			return err
		}
		if err := writeTextFile(filepath.Join(treeDir, "noise.tmp"), "excluded temp file\n"); err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Join(treeDir, "empty-dir"), 0o755); err != nil {
			return err
		}
		baseName := "base-git"
		if _, ok := st.presets[baseName]; !ok {
			baseName = "base-git" + suffix
		}
		name := "repo-showcase" + suffix
		st.presets[name] = map[string]any{
			"name":        name,
			"description": "组合目录树与基底文件的完整初始化骨架",
			"tags":        []string{"showcase"},
			"includes":    []string{baseName},
			"entries": []any{map[string]any{
				"id": "docs-tree", "kind": "dir", "source": treeDir, "dest": "docs",
				"exclude": []string{"*.tmp"},
			}},
			"version": 1,
		}
	case "bulk-random":
		rng := rand.New(rand.NewSource(opts.seed))
		bulkDir := filepath.Join(srcBase, "bulk"+suffix)
		n := opts.count
		if n <= 0 {
			n = 16
		}
		for i := 0; i < n; i++ {
			sub := fmt.Sprintf("mod-%02d", rng.Intn(5))
			p := filepath.Join(bulkDir, sub, fmt.Sprintf("file-%03d.txt", i))
			body := fmt.Sprintf("seed=%d idx=%d val=%d\n", opts.seed, i, rng.Intn(100000))
			if err := writeTextFile(p, body); err != nil {
				return err
			}
		}
		name := "bulk-tree" + suffix
		st.presets[name] = map[string]any{
			"name":        name,
			"description": fmt.Sprintf("种子 %d 确定性批量模板树（%d 文件）", opts.seed, n),
			"tags":        []string{"bulk"},
			"entries":     []any{map[string]any{"id": "bulk-dir", "kind": "dir", "source": bulkDir, "dest": "."}},
			"version":     1,
		}
	case "conflict-cases":
		targetSeed := filepath.Join(absOut, "preseeded-conflict-target"+suffix)
		if err := writeTextFile(filepath.Join(targetSeed, ".gitattributes"), "# existing user file must never be overwritten\n"); err != nil {
			return err
		}
	case "broken-and-corrupt":
		brokenData := filepath.Join(absOut, "broken-data")
		if err := os.MkdirAll(brokenData, 0o755); err != nil {
			return err
		}
		brokenPresets := map[string]any{
			"schemaVersion": 1,
			"version":       1,
			"items": map[string]any{
				"dangling-pointer": map[string]any{
					"name": "dangling-pointer",
					"entries": []any{map[string]any{
						"kind": "file", "source": filepath.Join(absOut, "nonexistent-template.md"),
					}},
					"version": 1,
				},
			},
		}
		if err := writeJSONFile(filepath.Join(brokenData, "presets.json"), brokenPresets); err != nil {
			return err
		}
		corruptData := filepath.Join(absOut, "corrupt-data")
		if err := os.MkdirAll(corruptData, 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(corruptData, "config.json"), []byte("{corrupt-frozen-sample"), 0o644); err != nil {
			return err
		}
	}
	return nil
}

func saveState(stateDir string, st *generatedState) error {
	if err := writeJSONFile(filepath.Join(stateDir, "config.json"), st.config); err != nil {
		return err
	}
	prEnvelope := map[string]any{"schemaVersion": 1, "version": 1, "items": st.presets}
	return writeJSONFile(filepath.Join(stateDir, "presets.json"), prEnvelope)
}

func writeTextFile(path, body string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(body), 0o644)
}

func writeJSONFile(path string, v any) error {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(raw, '\n'), 0o644)
}
