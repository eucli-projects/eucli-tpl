package store

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"time"

	"eucli-tpl/internal/datadir"
	"eucli-tpl/internal/exitcode"
	"eucli-tpl/internal/model"
)

const (
	configFileName = "config.json"
	portalFileName = "portal.json"
	indexFileName  = "index.json"
	presetsDirName = "presets"
)

// Store provides atomic, lock-serialized JSON persistence and an auto-synced derived index.
type Store struct {
	Dir datadir.Resolved
}

// WriteOptions controls optimistic concurrency and dry-run planning.
type WriteOptions struct {
	ExpectedVersion *int64
	DryRun          bool
}

// PresetPatch describes incremental metadata updates to an existing preset.
type PresetPatch struct {
	Description *string
	AddTags     []string
	RemoveTags  []string
}

// IndexVerifyResult summarizes whether index.json matches presets/*.json.
type IndexVerifyResult struct {
	InSync  bool     `json:"inSync"`
	Issues  []string `json:"issues,omitempty"`
	Presets int      `json:"presets"`
	Indexed int      `json:"indexed"`
}

func New(dir datadir.Resolved) *Store {
	return &Store{Dir: dir}
}

func (s *Store) configPath() string { return filepath.Join(s.Dir.Path, configFileName) }
func (s *Store) portalPath() string { return filepath.Join(s.Dir.Path, portalFileName) }
func (s *Store) indexPath() string  { return filepath.Join(s.Dir.Path, indexFileName) }
func (s *Store) presetsDir() string { return filepath.Join(s.Dir.Path, presetsDirName) }
func (s *Store) presetPath(name string) string {
	return filepath.Join(s.presetsDir(), name+".json")
}

// LoadConfig reads config.json or returns clean defaults when absent.
func (s *Store) LoadConfig() (model.Config, error) {
	raw, err := os.ReadFile(s.configPath())
	if err != nil {
		if os.IsNotExist(err) {
			return model.DefaultConfig(), nil
		}
		return model.Config{}, exitcode.ConfigErr("CONFIG_INVALID", fmt.Sprintf("读取配置失败：%v", err), err)
	}
	cfg := model.DefaultConfig()
	if err := model.DecodeStrictJSON(raw, &cfg); err != nil {
		return model.Config{}, exitcode.ConfigErr("CONFIG_INVALID", fmt.Sprintf("配置 JSON 损坏：%v", err), err)
	}
	if err := cfg.Validate(); err != nil {
		return model.Config{}, err
	}
	return cfg, nil
}

// SaveConfig validates and atomically writes config.json.
func (s *Store) SaveConfig(cfg model.Config, dryRun bool) (model.Config, error) {
	cfg.SchemaVersion = model.SchemaVersion
	if err := cfg.Validate(); err != nil {
		return model.Config{}, err
	}
	var saved model.Config
	exec := func() error {
		cur, err := s.LoadConfig()
		if err != nil {
			return err
		}
		cfg.Version = cur.Version + 1
		cfg.UpdatedAt = nowRFC3339()
		saved = cfg
		if dryRun {
			return nil
		}
		return writeJSONAtomic(s.configPath(), cfg)
	}
	return saved, s.runWriteOp(dryRun, exec)
}

// ResetConfig restores default portable configuration.
func (s *Store) ResetConfig(dryRun bool) (model.Config, error) {
	return s.SaveConfig(model.DefaultConfig(), dryRun)
}

// LoadPortal reads the user-maintained top-level portal document (version 0 if absent).
func (s *Store) LoadPortal() (model.Portal, error) {
	raw, err := os.ReadFile(s.portalPath())
	if err != nil {
		if os.IsNotExist(err) {
			return model.Portal{SchemaVersion: model.SchemaVersion, Version: 0}, nil
		}
		return model.Portal{}, exitcode.ConfigErr("CONFIG_INVALID", fmt.Sprintf("读取顶层导读失败：%v", err), err)
	}
	var p model.Portal
	if err := model.DecodeStrictJSON(raw, &p); err != nil {
		return model.Portal{}, exitcode.ConfigErr("CONFIG_INVALID", fmt.Sprintf("顶层导读 JSON 损坏：%v", err), err)
	}
	return p, nil
}

// SavePortal atomically updates the curated top-level portal document.
func (s *Store) SavePortal(content string, opts WriteOptions) (model.Portal, error) {
	var saved model.Portal
	exec := func() error {
		cur, err := s.LoadPortal()
		if err != nil {
			return err
		}
		if err := checkExpectedVersion("portal", cur.Version, opts.ExpectedVersion); err != nil {
			return err
		}
		next := model.Portal{
			SchemaVersion: model.SchemaVersion,
			Version:       cur.Version + 1,
			Content:       content,
			UpdatedAt:     nowRFC3339(),
		}
		saved = next
		if opts.DryRun {
			return nil
		}
		return writeJSONAtomic(s.portalPath(), next)
	}
	return saved, s.runWriteOp(opts.DryRun, exec)
}

// ClearPortal empties portal content while incrementing its version.
func (s *Store) ClearPortal(opts WriteOptions) (model.Portal, error) {
	return s.SavePortal("", opts)
}

// LoadPresets loads all authoritative presets from presets/*.json.
func (s *Store) LoadPresets() (map[string]model.Preset, error) {
	entries, err := os.ReadDir(s.presetsDir())
	if err != nil {
		if os.IsNotExist(err) {
			return map[string]model.Preset{}, nil
		}
		return nil, exitcode.ConfigErr("CONFIG_INVALID", fmt.Sprintf("扫描预设目录失败：%v", err), err)
	}
	out := make(map[string]model.Preset, len(entries))
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		expectedName := strings.TrimSuffix(e.Name(), ".json")
		p, err := s.readPresetFile(filepath.Join(s.presetsDir(), e.Name()), expectedName)
		if err != nil {
			return nil, err
		}
		out[p.Name] = p
	}
	return out, nil
}

// GetPreset loads one preset by name.
func (s *Store) GetPreset(name string) (model.Preset, error) {
	if err := model.ValidateIdentifier("预设名", name); err != nil {
		return model.Preset{}, err
	}
	return s.readPresetFile(s.presetPath(name), name)
}

func (s *Store) readPresetFile(path, expectedName string) (model.Preset, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return model.Preset{}, exitcode.NotFoundErr("PRESET_NOT_FOUND", fmt.Sprintf("预设 %q 不存在", expectedName)).
				WithDetail("preset", expectedName)
		}
		return model.Preset{}, exitcode.ConfigErr("CONFIG_INVALID", fmt.Sprintf("读取预设 %q 失败：%v", expectedName, err), err)
	}
	var p model.Preset
	if err := model.DecodeStrictJSON(raw, &p); err != nil {
		return model.Preset{}, exitcode.ConfigErr("CONFIG_INVALID", fmt.Sprintf("预设文件 %q 损坏：%v", filepath.Base(path), err), err)
	}
	if expectedName != "" && p.Name != expectedName {
		return model.Preset{}, exitcode.ConfigErr("CONFIG_INVALID", fmt.Sprintf("预设文件 %q 内 name=%q 与文件名不一致", filepath.Base(path), p.Name), nil)
	}
	if err := p.ValidateAndNormalize(); err != nil {
		return model.Preset{}, exitcode.ConfigErr("CONFIG_INVALID", fmt.Sprintf("预设 %q 内容无效：%v", p.Name, err), err)
	}
	return p, nil
}

// ListPresets lists flat presets sorted by name, optionally filtered by sourceType and tag.
func (s *Store) ListPresets(sourceType, tag string) ([]model.Preset, error) {
	st := strings.ToLower(strings.TrimSpace(sourceType))
	if st != "" && st != model.SourceTypeLocal && st != model.SourceTypeGitHub {
		return nil, exitcode.InvalidArg("筛选类型 --source-type 仅支持 local 或 github")
	}
	all, err := s.LoadPresets()
	if err != nil {
		return nil, err
	}
	tagFilter := strings.TrimSpace(tag)
	out := make([]model.Preset, 0, len(all))
	for _, p := range all {
		if st != "" && !presetHasSourceType(p, st) {
			continue
		}
		if tagFilter != "" && !presetHasTag(p.Tags, tagFilter) {
			continue
		}
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// SavePreset validates, atomically writes a flat preset, and auto-syncs index.json.
func (s *Store) SavePreset(candidate model.Preset, opts WriteOptions) (model.Preset, error) {
	if err := candidate.ValidateAndNormalize(); err != nil {
		return model.Preset{}, err
	}
	var saved model.Preset
	exec := func() error {
		all, err := s.LoadPresets()
		if err != nil {
			return err
		}
		existing, exists := all[candidate.Name]
		var curVer int64
		if exists {
			curVer = existing.Version
		}
		if err := checkExpectedVersion(candidate.Name, curVer, opts.ExpectedVersion); err != nil {
			return err
		}

		now := nowRFC3339()
		if exists {
			candidate.CreatedAt = existing.CreatedAt
		} else {
			candidate.CreatedAt = now
		}
		candidate.UpdatedAt = now
		candidate.Version = curVer + 1
		saved = candidate

		if opts.DryRun {
			return nil
		}
		return s.commitPresetAndIndex(all, candidate)
	}
	return saved, s.runWriteOp(opts.DryRun, exec)
}

// PatchPreset applies metadata/tag updates to an existing preset and syncs index.json.
func (s *Store) PatchPreset(name string, patch PresetPatch, opts WriteOptions) (model.Preset, error) {
	if err := model.ValidateIdentifier("预设名", name); err != nil {
		return model.Preset{}, err
	}
	var saved model.Preset
	exec := func() error {
		all, err := s.LoadPresets()
		if err != nil {
			return err
		}
		cur, ok := all[name]
		if !ok {
			return exitcode.NotFoundErr("PRESET_NOT_FOUND", fmt.Sprintf("预设 %q 不存在", name))
		}
		if err := checkExpectedVersion(name, cur.Version, opts.ExpectedVersion); err != nil {
			return err
		}
		next := cur
		if patch.Description != nil {
			next.Description = *patch.Description
		}
		if len(patch.AddTags) > 0 || len(patch.RemoveTags) > 0 {
			next.Tags = applyTagPatch(next.Tags, patch.AddTags, patch.RemoveTags)
		}
		if err := next.ValidateAndNormalize(); err != nil {
			return err
		}
		next.Version = cur.Version + 1
		next.UpdatedAt = nowRFC3339()
		saved = next
		if opts.DryRun {
			return nil
		}
		return s.commitPresetAndIndex(all, next)
	}
	return saved, s.runWriteOp(opts.DryRun, exec)
}

// AddEntry appends a local or GitHub entry to an existing preset and syncs index.json.
func (s *Store) AddEntry(name string, entry model.SourceEntry, opts WriteOptions) (model.Preset, error) {
	if err := model.ValidateIdentifier("预设名", name); err != nil {
		return model.Preset{}, err
	}
	var saved model.Preset
	exec := func() error {
		all, err := s.LoadPresets()
		if err != nil {
			return err
		}
		cur, ok := all[name]
		if !ok {
			return exitcode.NotFoundErr("PRESET_NOT_FOUND", fmt.Sprintf("预设 %q 不存在", name))
		}
		if err := checkExpectedVersion(name, cur.Version, opts.ExpectedVersion); err != nil {
			return err
		}
		next := cur
		next.Entries = append(append([]model.SourceEntry(nil), cur.Entries...), entry)
		if err := next.ValidateAndNormalize(); err != nil {
			return err
		}
		next.Version = cur.Version + 1
		next.UpdatedAt = nowRFC3339()
		saved = next
		if opts.DryRun {
			return nil
		}
		return s.commitPresetAndIndex(all, next)
	}
	return saved, s.runWriteOp(opts.DryRun, exec)
}

// RemoveEntry deletes one entry by ID from an existing preset and syncs index.json.
func (s *Store) RemoveEntry(name, entryID string, opts WriteOptions) (model.Preset, error) {
	if err := model.ValidateIdentifier("预设名", name); err != nil {
		return model.Preset{}, err
	}
	var saved model.Preset
	exec := func() error {
		all, err := s.LoadPresets()
		if err != nil {
			return err
		}
		cur, ok := all[name]
		if !ok {
			return exitcode.NotFoundErr("PRESET_NOT_FOUND", fmt.Sprintf("预设 %q 不存在", name))
		}
		if err := checkExpectedVersion(name, cur.Version, opts.ExpectedVersion); err != nil {
			return err
		}
		filtered := make([]model.SourceEntry, 0, len(cur.Entries))
		found := false
		for _, e := range cur.Entries {
			if e.ID == entryID {
				found = true
				continue
			}
			filtered = append(filtered, e)
		}
		if !found {
			return exitcode.NotFoundErr("ENTRY_NOT_FOUND", fmt.Sprintf("预设 %q 中不存在条目 %q", name, entryID))
		}
		next := cur
		next.Entries = filtered
		if err := next.ValidateAndNormalize(); err != nil {
			return err
		}
		next.Version = cur.Version + 1
		next.UpdatedAt = nowRFC3339()
		saved = next
		if opts.DryRun {
			return nil
		}
		return s.commitPresetAndIndex(all, next)
	}
	return saved, s.runWriteOp(opts.DryRun, exec)
}

// RemovePreset deletes an independent flat preset and syncs index.json.
func (s *Store) RemovePreset(name string, opts WriteOptions) (model.Preset, error) {
	if err := model.ValidateIdentifier("预设名", name); err != nil {
		return model.Preset{}, err
	}
	var removed model.Preset
	exec := func() error {
		all, err := s.LoadPresets()
		if err != nil {
			return err
		}
		cur, ok := all[name]
		if !ok {
			return exitcode.NotFoundErr("PRESET_NOT_FOUND", fmt.Sprintf("预设 %q 不存在", name))
		}
		if err := checkExpectedVersion(name, cur.Version, opts.ExpectedVersion); err != nil {
			return err
		}
		removed = cur
		if opts.DryRun {
			return nil
		}
		if err := os.Remove(s.presetPath(name)); err != nil && !os.IsNotExist(err) {
			return exitcode.InternalErr(fmt.Sprintf("删除预设 %q 失败：%v", name, err), err)
		}
		delete(all, name)
		return writeJSONAtomic(s.indexPath(), buildIndexModel(all))
	}
	return removed, s.runWriteOp(opts.DryRun, exec)
}

// LoadIndex reads index.json; returns empty index when store has no presets.
func (s *Store) LoadIndex() (model.Index, error) {
	raw, err := os.ReadFile(s.indexPath())
	if err != nil {
		if os.IsNotExist(err) {
			all, lerr := s.LoadPresets()
			if lerr == nil && len(all) == 0 {
				return model.Index{SchemaVersion: model.SchemaVersion, Entries: []model.IndexEntry{}}, nil
			}
			return model.Index{}, exitcode.ConfigErr("INDEX_MISSING", "派生索引 index.json 不存在，请运行 etpl index rebuild 重建", err)
		}
		return model.Index{}, exitcode.ConfigErr("INDEX_CORRUPT", fmt.Sprintf("读取索引失败：%v", err), err)
	}
	var idx model.Index
	if err := model.DecodeStrictJSON(raw, &idx); err != nil {
		return model.Index{}, exitcode.ConfigErr("INDEX_CORRUPT", fmt.Sprintf("索引 index.json 损坏：%v", err), err)
	}
	if idx.Entries == nil {
		idx.Entries = []model.IndexEntry{}
	}
	return idx, nil
}

// VerifyIndex compares index.json against authoritative presets/*.json files.
func (s *Store) VerifyIndex() (IndexVerifyResult, error) {
	all, err := s.LoadPresets()
	if err != nil {
		return IndexVerifyResult{}, err
	}
	expected := buildIndexModel(all)

	raw, readErr := os.ReadFile(s.indexPath())
	if readErr != nil {
		if os.IsNotExist(readErr) {
			if len(all) == 0 {
				return IndexVerifyResult{InSync: true}, nil
			}
			return IndexVerifyResult{InSync: false, Issues: []string{"index.json 缺失"}, Presets: len(all)}, nil
		}
		return IndexVerifyResult{}, exitcode.ConfigErr("INDEX_CORRUPT", fmt.Sprintf("读取 index.json 失败：%v", readErr), readErr)
	}

	var actual model.Index
	if err := model.DecodeStrictJSON(raw, &actual); err != nil {
		return IndexVerifyResult{InSync: false, Issues: []string{fmt.Sprintf("index.json 损坏：%v", err)}, Presets: len(all)}, nil
	}

	var issues []string
	if actual.SchemaVersion != model.SchemaVersion {
		issues = append(issues, fmt.Sprintf("schemaVersion 不一致：实际 %d，期望 %d", actual.SchemaVersion, model.SchemaVersion))
	}
	if !reflect.DeepEqual(actual.Entries, expected.Entries) {
		issues = append(issues, "entries 与 presets/*.json 事实源不一致")
	}
	return IndexVerifyResult{
		InSync:  len(issues) == 0,
		Issues:  issues,
		Presets: len(all),
		Indexed: len(actual.Entries),
	}, nil
}

// RebuildIndex deterministically regenerates index.json from presets/*.json.
func (s *Store) RebuildIndex() (model.Index, error) {
	var rebuilt model.Index
	err := s.Dir.WithWriteLock(func() error {
		all, err := s.LoadPresets()
		if err != nil {
			return err
		}
		idx := buildIndexModel(all)
		if err := writeJSONAtomic(s.indexPath(), idx); err != nil {
			return err
		}
		rebuilt = idx
		return nil
	})
	return rebuilt, err
}

func (s *Store) runWriteOp(dryRun bool, fn func() error) error {
	if dryRun {
		return fn()
	}
	return s.Dir.WithWriteLock(fn)
}

func (s *Store) commitPresetAndIndex(all map[string]model.Preset, p model.Preset) error {
	if err := writeJSONAtomic(s.presetPath(p.Name), p); err != nil {
		return err
	}
	all[p.Name] = p
	return writeJSONAtomic(s.indexPath(), buildIndexModel(all))
}

func buildIndexModel(all map[string]model.Preset) model.Index {
	names := make([]string, 0, len(all))
	for n := range all {
		names = append(names, n)
	}
	sort.Strings(names)

	entries := make([]model.IndexEntry, 0, len(names))
	for _, n := range names {
		p := all[n]
		localCount := 0
		ghCount := 0
		repoSet := make(map[string]struct{})
		for _, e := range p.Entries {
			if e.SourceType == model.SourceTypeGitHub {
				ghCount++
				repoSet[e.Repo] = struct{}{}
			} else {
				localCount++
			}
		}
		var repos []string
		for r := range repoSet {
			repos = append(repos, r)
		}
		sort.Strings(repos)
		entries = append(entries, model.IndexEntry{
			Name:        p.Name,
			Description: p.Description,
			Tags:        append([]string(nil), p.Tags...),
			Version:     p.Version,
			LocalCount:  localCount,
			GitHubCount: ghCount,
			Repos:       repos,
			UpdatedAt:   p.UpdatedAt,
		})
	}
	return model.Index{
		SchemaVersion: model.SchemaVersion,
		GeneratedAt:   nowRFC3339(),
		Entries:       entries,
	}
}

func checkExpectedVersion(target string, actual int64, expected *int64) error {
	if expected == nil {
		return nil
	}
	if actual != *expected {
		return exitcode.ConflictErr(
			"VERSION_CONFLICT",
			fmt.Sprintf("目标 %q 版本冲突：期望版本 %d，实际版本 %d", target, *expected, actual),
		).WithDetail("target", target).WithDetail("expectedVersion", *expected).WithDetail("actualVersion", actual)
	}
	return nil
}

func applyTagPatch(cur, add, remove []string) []string {
	drop := make(map[string]struct{}, len(remove))
	for _, t := range remove {
		drop[strings.TrimSpace(t)] = struct{}{}
	}
	var out []string
	for _, t := range cur {
		if _, rm := drop[t]; !rm {
			out = append(out, t)
		}
	}
	out = append(out, add...)
	return model.NormalizeTags(out)
}

func presetHasSourceType(p model.Preset, want string) bool {
	for _, e := range p.Entries {
		if e.SourceType == want {
			return true
		}
	}
	return false
}

func presetHasTag(tags []string, want string) bool {
	for _, t := range tags {
		if strings.EqualFold(t, want) {
			return true
		}
	}
	return false
}

func writeJSONAtomic(path string, v any) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return exitcode.InternalErr(fmt.Sprintf("序列化 JSON 失败：%v", err), err)
	}
	return datadir.WriteFileAtomic(path, buf.Bytes())
}

func nowRFC3339() string {
	return time.Now().UTC().Format(time.RFC3339)
}
