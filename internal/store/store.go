package store

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"eucli-tpl/internal/datadir"
	"eucli-tpl/internal/exitcode"
	"eucli-tpl/internal/model"
)

const (
	configFileName  = "config.json"
	presetsFileName = "presets.json"
)

// Store manages portable JSON persistence for config and presets.
type Store struct {
	Dir datadir.Resolved
}

func New(dir datadir.Resolved) *Store {
	return &Store{Dir: dir}
}

func (s *Store) configPath() string  { return filepath.Join(s.Dir.Path, configFileName) }
func (s *Store) presetsPath() string { return filepath.Join(s.Dir.Path, presetsFileName) }

type presetsFile struct {
	SchemaVersion int                     `json:"schemaVersion"`
	Version       int64                   `json:"version"`
	UpdatedAt     string                  `json:"updatedAt,omitempty"`
	Items         map[string]model.Preset `json:"items"`
}

func nowRFC3339() string {
	return time.Now().UTC().Format(time.RFC3339)
}

func readJSONStrict(path string, dst any) (bool, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, exitcode.ConfigErr("CONFIG_INVALID", fmt.Sprintf("读取状态文件失败（%s）：%v", path, err), err)
	}
	if err := model.DecodeStrictJSON(raw, dst); err != nil {
		return true, exitcode.ConfigErr("CONFIG_INVALID", fmt.Sprintf("状态文件格式非法或损坏（%s）：%v", path, err), err)
	}
	return true, nil
}

func marshalIndented(v any) ([]byte, error) {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return nil, exitcode.InternalErr(fmt.Sprintf("序列化状态数据失败：%v", err), err)
	}
	return append(b, '\n'), nil
}

func checkSchemaVersion(path string, ver int) error {
	if ver != 0 && ver != model.SchemaVersion {
		return exitcode.ConfigErr("CONFIG_INVALID", fmt.Sprintf("状态文件 %s 的 schemaVersion=%d 不受支持（期望 %d）", path, ver, model.SchemaVersion), nil)
	}
	return nil
}

// --- Config ---

func (s *Store) LoadConfig() (model.Config, error) {
	cfg := model.DefaultConfig()
	exists, err := readJSONStrict(s.configPath(), &cfg)
	if err != nil {
		return model.Config{}, err
	}
	if !exists {
		return cfg, nil
	}
	if cfg.SchemaVersion == 0 {
		cfg.SchemaVersion = model.SchemaVersion
	}
	if err := cfg.Validate(); err != nil {
		return model.Config{}, exitcode.ConfigErr("CONFIG_INVALID", fmt.Sprintf("配置文件字段非法（%s）：%s", s.configPath(), err.Error()), err)
	}
	return cfg, nil
}

func (s *Store) SaveConfig(next model.Config, expectedVersion *int64, dryRun bool) (model.Config, error) {
	var saved model.Config
	execTx := func() error {
		cur, err := s.LoadConfig()
		if err != nil {
			return err
		}
		if expectedVersion != nil && cur.Version != *expectedVersion {
			return exitcode.ConflictErr(
				"VERSION_CONFLICT",
				fmt.Sprintf("配置版本冲突：期望版本 %d，当前版本 %d", *expectedVersion, cur.Version),
			).WithDetail("expectedVersion", *expectedVersion).WithDetail("currentVersion", cur.Version)
		}
		next.SchemaVersion = model.SchemaVersion
		if next.DefaultExcludes == nil {
			next.DefaultExcludes = []string{}
		}
		if err := next.Validate(); err != nil {
			return err
		}
		next.Version = cur.Version + 1
		next.UpdatedAt = nowRFC3339()

		if !dryRun {
			raw, err := marshalIndented(next)
			if err != nil {
				return err
			}
			if err := datadir.WriteFileAtomic(s.configPath(), raw); err != nil {
				return err
			}
		}
		saved = next
		return nil
	}

	if dryRun {
		if err := execTx(); err != nil {
			return model.Config{}, err
		}
		return saved, nil
	}
	if err := s.Dir.WithWriteLock(execTx); err != nil {
		return model.Config{}, err
	}
	return saved, nil
}

func (s *Store) ResetConfig(expectedVersion *int64, dryRun bool) (model.Config, error) {
	return s.SaveConfig(model.DefaultConfig(), expectedVersion, dryRun)
}

// --- Presets ---

func (s *Store) loadPresetsFile() (presetsFile, error) {
	pf := presetsFile{
		SchemaVersion: model.SchemaVersion,
		Items:         make(map[string]model.Preset),
	}
	exists, err := readJSONStrict(s.presetsPath(), &pf)
	if err != nil {
		return presetsFile{}, err
	}
	if !exists {
		return pf, nil
	}
	if err := checkSchemaVersion(s.presetsPath(), pf.SchemaVersion); err != nil {
		return presetsFile{}, err
	}
	if pf.Items == nil {
		pf.Items = make(map[string]model.Preset)
	}
	for name, p := range pf.Items {
		if p.Name == "" {
			p.Name = name
		}
		if err := p.Validate(); err != nil {
			return presetsFile{}, exitcode.ConfigErr("CONFIG_INVALID", fmt.Sprintf("预设注册表数据非法（%s / %s）：%s", s.presetsPath(), name, err.Error()), err)
		}
		pf.Items[name] = p
	}
	return pf, nil
}

func (s *Store) LoadPresets() (map[string]model.Preset, int64, error) {
	pf, err := s.loadPresetsFile()
	if err != nil {
		return nil, 0, err
	}
	return pf.Items, pf.Version, nil
}

func (s *Store) GetPreset(name string) (model.Preset, error) {
	items, _, err := s.LoadPresets()
	if err != nil {
		return model.Preset{}, err
	}
	p, ok := items[name]
	if !ok {
		return model.Preset{}, exitcode.NotFoundErr("PRESET_NOT_FOUND", fmt.Sprintf("预设 %q 不存在", name))
	}
	return p, nil
}

func (s *Store) SetPreset(p model.Preset, expectedVersion *int64, dryRun bool) (model.Preset, bool, error) {
	p.Tags = model.DeduplicateStrings(p.Tags)
	if err := p.Validate(); err != nil {
		return model.Preset{}, false, err
	}
	var saved model.Preset
	var created bool

	execTx := func() error {
		pf, err := s.loadPresetsFile()
		if err != nil {
			return err
		}
		existing, existed := pf.Items[p.Name]
		var curVer int64
		if existed {
			curVer = existing.Version
		}
		if expectedVersion != nil && curVer != *expectedVersion {
			return exitcode.ConflictErr(
				"VERSION_CONFLICT",
				fmt.Sprintf("预设 %q 版本冲突：期望版本 %d，当前版本 %d", p.Name, *expectedVersion, curVer),
			).WithDetail("expectedVersion", *expectedVersion).WithDetail("currentVersion", curVer)
		}
		p.Version = curVer + 1
		p.UpdatedAt = nowRFC3339()

		if !dryRun {
			pf.SchemaVersion = model.SchemaVersion
			pf.Items[p.Name] = p
			pf.Version++
			pf.UpdatedAt = p.UpdatedAt
			raw, err := marshalIndented(pf)
			if err != nil {
				return err
			}
			if err := datadir.WriteFileAtomic(s.presetsPath(), raw); err != nil {
				return err
			}
		}
		saved = p
		created = !existed
		return nil
	}

	if dryRun {
		if err := execTx(); err != nil {
			return model.Preset{}, false, err
		}
		return saved, created, nil
	}
	if err := s.Dir.WithWriteLock(execTx); err != nil {
		return model.Preset{}, false, err
	}
	return saved, created, nil
}

func (s *Store) PatchPreset(name string, expectedVersion *int64, dryRun bool, mutator func(cur *model.Preset) error) (model.Preset, error) {
	var saved model.Preset
	execTx := func() error {
		pf, err := s.loadPresetsFile()
		if err != nil {
			return err
		}
		existing, ok := pf.Items[name]
		if !ok {
			return exitcode.NotFoundErr("PRESET_NOT_FOUND", fmt.Sprintf("预设 %q 不存在", name))
		}
		if expectedVersion != nil && existing.Version != *expectedVersion {
			return exitcode.ConflictErr(
				"VERSION_CONFLICT",
				fmt.Sprintf("预设 %q 版本冲突：期望版本 %d，当前版本 %d", name, *expectedVersion, existing.Version),
			).WithDetail("expectedVersion", *expectedVersion).WithDetail("currentVersion", existing.Version)
		}
		next := existing
		if err := mutator(&next); err != nil {
			return err
		}
		next.Name = name
		next.Tags = model.DeduplicateStrings(next.Tags)
		if err := next.Validate(); err != nil {
			return err
		}
		next.Version = existing.Version + 1
		next.UpdatedAt = nowRFC3339()

		if !dryRun {
			pf.SchemaVersion = model.SchemaVersion
			pf.Items[name] = next
			pf.Version++
			pf.UpdatedAt = next.UpdatedAt
			raw, err := marshalIndented(pf)
			if err != nil {
				return err
			}
			if err := datadir.WriteFileAtomic(s.presetsPath(), raw); err != nil {
				return err
			}
		}
		saved = next
		return nil
	}

	if dryRun {
		if err := execTx(); err != nil {
			return model.Preset{}, err
		}
		return saved, nil
	}
	if err := s.Dir.WithWriteLock(execTx); err != nil {
		return model.Preset{}, err
	}
	return saved, nil
}

func (s *Store) withWriteTx(dryRun bool, tx func() error) error {
	if dryRun {
		return tx()
	}
	return s.Dir.WithWriteLock(tx)
}

func findPresetRefs(presets map[string]model.Preset, targetName string) []string {
	var refs []string
	for otherName, other := range presets {
		if otherName == targetName {
			continue
		}
		for _, inc := range other.Includes {
			if inc == targetName {
				refs = append(refs, otherName)
				break
			}
		}
	}
	sort.Strings(refs)
	return refs
}

func (s *Store) RemovePreset(name string, expectedVersion *int64, force, dryRun bool) (model.Preset, error) {
	var removed model.Preset
	err := s.withWriteTx(dryRun, func() error {
		pf, err := s.loadPresetsFile()
		if err != nil {
			return err
		}
		existing, ok := pf.Items[name]
		if !ok {
			return exitcode.NotFoundErr("PRESET_NOT_FOUND", fmt.Sprintf("预设 %q 不存在", name))
		}
		if expectedVersion != nil && existing.Version != *expectedVersion {
			return exitcode.ConflictErr(
				"VERSION_CONFLICT",
				fmt.Sprintf("预设 %q 版本冲突：期望版本 %d，当前版本 %d", name, *expectedVersion, existing.Version),
			).WithDetail("expectedVersion", *expectedVersion).WithDetail("currentVersion", existing.Version)
		}

		if !force {
			if refs := findPresetRefs(pf.Items, name); len(refs) > 0 {
				return exitcode.ConflictErr(
					"PRESET_IN_USE",
					fmt.Sprintf("预设 %q 正被其他预设引用：%v（如确认删除请显式传入 --force）", name, refs),
				).WithDetail("referencedBy", refs)
			}
		}

		if !dryRun {
			delete(pf.Items, name)
			pf.Version++
			pf.UpdatedAt = nowRFC3339()
			raw, err := marshalIndented(pf)
			if err != nil {
				return err
			}
			if err := datadir.WriteFileAtomic(s.presetsPath(), raw); err != nil {
				return err
			}
		}
		removed = existing
		return nil
	})
	if err != nil {
		return model.Preset{}, err
	}
	return removed, nil
}
