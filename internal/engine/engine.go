package engine

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"eucli-tpl/internal/exitcode"
	"eucli-tpl/internal/github"
	"eucli-tpl/internal/model"
)

const (
	ActionCreate    = "create"
	ActionSkip      = "skip"
	ActionOverwrite = "overwrite"
)

// PlannedFile describes a single file write operation verified during Phase 1.
type PlannedFile struct {
	FromPreset string `json:"fromPreset"`
	EntryID    string `json:"entryId"`
	SourcePath string `json:"sourcePath"`
	RelPath    string `json:"relPath"`
	TargetPath string `json:"targetPath,omitempty"`
	SizeBytes  int64  `json:"sizeBytes"`
	Action     string `json:"action"`
}

// PlannedDir describes a directory to ensure in targetDir.
type PlannedDir struct {
	FromPreset string `json:"fromPreset"`
	EntryID    string `json:"entryId"`
	RelPath    string `json:"relPath"`
	TargetPath string `json:"targetPath,omitempty"`
}

// MaterializePlan is the immutable, verified output of Phase 1 pre-flight checks.
type MaterializePlan struct {
	Preset          string        `json:"preset"`
	Description     string        `json:"description,omitempty"`
	ResolvedPresets []string      `json:"resolvedPresets"`
	TargetDir       string        `json:"targetDir,omitempty"`
	ConflictPolicy  string        `json:"conflictPolicy"`
	Dirs            []PlannedDir  `json:"dirs"`
	Files           []PlannedFile `json:"files"`
	CreateCount     int           `json:"createCount"`
	SkipCount       int           `json:"skipCount"`
	OverwriteCount  int           `json:"overwriteCount"`
	TotalBytes      int64         `json:"totalBytes"`
	WriteBytes      int64         `json:"writeBytes"`
}

// ApplyReceipt summarizes the completed Phase 2 write execution.
type ApplyReceipt struct {
	Preset           string   `json:"preset"`
	ResolvedPresets  []string `json:"resolvedPresets"`
	TargetDir        string   `json:"targetDir"`
	ConflictPolicy   string   `json:"conflictPolicy"`
	CreatedDirs      int      `json:"createdDirs"`
	CreatedCount     int      `json:"createdCount"`
	SkippedCount     int      `json:"skippedCount"`
	OverwrittenCount int      `json:"overwrittenCount"`
	WrittenBytes     int64    `json:"writtenBytes"`
	CreatedFiles     []string `json:"createdFiles,omitempty"`
	SkippedFiles     []string `json:"skippedFiles,omitempty"`
	OverwrittenFiles []string `json:"overwrittenFiles,omitempty"`
}

// ValidationIssue records one problem found by offline/live preset validation.
type ValidationIssue struct {
	Preset  string `json:"preset"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

type planBuilder struct {
	cfg             model.Config
	absTarget       string
	canonicalTarget string
	filesByKey      map[string]PlannedFile
	dirsByKey       map[string]PlannedDir
	totalBytes      int64
	totalFiles      int
}

// PrepareAndPlan stages any GitHub entries into an isolated temporary directory, then runs
// the full Phase 1 pre-flight plan over both local and staged GitHub entries.
// Callers MUST invoke the returned cleanup function once Apply (or dry-run) finishes.
func PrepareAndPlan(
	ctx context.Context,
	preset model.Preset,
	cfg model.Config,
	targetDir string,
	conflictPolicy string,
	fetcher github.Fetcher,
) (*MaterializePlan, func(), error) {
	noop := func() {}
	policy, err := model.ValidateConflictPolicy(conflictPolicy)
	if err != nil {
		return nil, noop, err
	}
	if err := preset.ValidateAndNormalize(); err != nil {
		return nil, noop, err
	}

	absTarget, canonicalTarget, err := prepareTargetPaths(targetDir)
	if err != nil {
		return nil, noop, err
	}

	stageRoot, stagedEntries, err := stageEntries(ctx, preset, cfg, fetcher)
	cleanup := func() {
		if stageRoot != "" {
			_ = os.RemoveAll(stageRoot)
		}
	}
	if err != nil {
		cleanup()
		return nil, noop, err
	}

	b := &planBuilder{
		cfg:             cfg,
		absTarget:       absTarget,
		canonicalTarget: canonicalTarget,
		filesByKey:      make(map[string]PlannedFile),
		dirsByKey:       make(map[string]PlannedDir),
	}
	for idx, ent := range stagedEntries {
		if err := b.collectEntry(preset.Name, idx, ent); err != nil {
			cleanup()
			return nil, noop, err
		}
	}
	if len(b.filesByKey) == 0 && len(b.dirsByKey) == 0 {
		cleanup()
		return nil, noop, exitcode.Validation(fmt.Sprintf("预设 %q 展开后没有任何待生成的目录或文件", preset.Name))
	}

	plan := b.finalizePlan(preset, []string{preset.Name}, policy)
	if absTarget != "" {
		if err := inspectTargetConflicts(plan); err != nil {
			cleanup()
			return nil, noop, err
		}
	} else {
		plan.CreateCount = len(plan.Files)
		plan.WriteBytes = b.totalBytes
	}
	return plan, cleanup, nil
}

func stageEntries(
	ctx context.Context,
	preset model.Preset,
	cfg model.Config,
	fetcher github.Fetcher,
) (string, []model.SourceEntry, error) {
	needsStage := false
	for _, ent := range preset.Entries {
		if ent.SourceType == model.SourceTypeGitHub {
			needsStage = true
			break
		}
	}
	if !needsStage {
		return "", preset.Entries, nil
	}
	if fetcher == nil {
		fetcher = github.NewHTTPFetcher(github.NewAutoTokenResolver())
	}
	stageRoot, err := os.MkdirTemp("", "etpl-stage-*")
	if err != nil {
		return "", nil, exitcode.InternalErr("创建临时暂存根目录失败", err)
	}

	out := make([]model.SourceEntry, len(preset.Entries))
	for i, ent := range preset.Entries {
		if ent.SourceType != model.SourceTypeGitHub {
			out[i] = ent
			continue
		}
		entryDir := filepath.Join(stageRoot, fmt.Sprintf("entry-%02d", i+1))
		if err := os.MkdirAll(entryDir, 0o755); err != nil {
			return stageRoot, nil, exitcode.InternalErr("创建条目暂存目录失败", err)
		}
		staged, err := fetcher.StageEntry(ctx, ent, cfg, entryDir)
		if err != nil {
			return stageRoot, nil, err
		}
		resolved := ent
		resolved.SourceType = model.SourceTypeLocal
		resolved.Source = staged.LocalPath
		resolved.Kind = staged.Kind
		out[i] = resolved
	}
	return stageRoot, out, nil
}

// Plan runs strict Phase 1 pre-flight verification without mutating the target filesystem.
func Plan(
	presets map[string]model.Preset,
	cfg model.Config,
	rootName string,
	targetDir string,
	conflictPolicy string,
) (*MaterializePlan, error) {
	policy, err := model.ValidateConflictPolicy(conflictPolicy)
	if err != nil {
		return nil, err
	}
	root, ok := presets[rootName]
	if !ok {
		return nil, exitcode.NotFoundErr("PRESET_NOT_FOUND", fmt.Sprintf("预设 %q 不存在", rootName))
	}

	absTarget, canonicalTarget, err := prepareTargetPaths(targetDir)
	if err != nil {
		return nil, err
	}

	b := &planBuilder{
		cfg:             cfg,
		absTarget:       absTarget,
		canonicalTarget: canonicalTarget,
		filesByKey:      make(map[string]PlannedFile),
		dirsByKey:       make(map[string]PlannedDir),
	}
	for idx, ent := range root.Entries {
		if ent.SourceType == model.SourceTypeGitHub {
			return nil, exitcode.InternalErr("engine.Plan requires PrepareAndPlan for GitHub entries", nil)
		}
		if err := b.collectEntry(root.Name, idx, ent); err != nil {
			return nil, err
		}
	}

	if len(b.filesByKey) == 0 && len(b.dirsByKey) == 0 {
		return nil, exitcode.Validation(fmt.Sprintf("预设 %q 展开后没有任何待生成的目录或文件", rootName))
	}

	plan := b.finalizePlan(root, []string{root.Name}, policy)
	if absTarget != "" {
		if err := inspectTargetConflicts(plan); err != nil {
			return nil, err
		}
	} else {
		plan.CreateCount = len(plan.Files)
		plan.WriteBytes = b.totalBytes
	}
	return plan, nil
}

func prepareTargetPaths(targetDir string) (string, string, error) {
	trimmed := strings.TrimSpace(targetDir)
	if trimmed == "" {
		return "", "", nil
	}
	absTarget, err := filepath.Abs(trimmed)
	if err != nil {
		return "", "", exitcode.ValidationCode("TARGET_INVALID", fmt.Sprintf("目标目录 %q 无法解析：%v", targetDir, err))
	}
	if err := validateTargetRoot(absTarget); err != nil {
		return "", "", err
	}
	return absTarget, canonicalizePath(absTarget), nil
}

func (b *planBuilder) addDir(d PlannedDir) error {
	if d.RelPath == "." || d.RelPath == "" {
		return nil
	}
	key := relKey(d.RelPath)
	if existingFile, conflict := b.filesByKey[key]; conflict {
		return exitcode.ConflictErr(
			"PLAN_CONFLICT",
			fmt.Sprintf("预设内部目标路径冲突：%q 同时作为文件（%s/%s）与目录（%s/%s）",
				d.RelPath, existingFile.FromPreset, existingFile.EntryID, d.FromPreset, d.EntryID),
		).WithDetail("relPath", d.RelPath)
	}
	if _, exists := b.dirsByKey[key]; !exists {
		b.dirsByKey[key] = d
	}
	return nil
}

func (b *planBuilder) addParentDirs(relFile, fromPreset, entryID string) error {
	dir := path.Dir(relFile)
	if dir == "." || dir == "" {
		return nil
	}
	parts := strings.Split(dir, "/")
	for i := range parts {
		prefix := strings.Join(parts[:i+1], "/")
		if err := b.addDir(PlannedDir{FromPreset: fromPreset, EntryID: entryID, RelPath: prefix}); err != nil {
			return err
		}
	}
	return nil
}

func (b *planBuilder) addFile(f PlannedFile) error {
	key := relKey(f.RelPath)
	if existingDir, conflict := b.dirsByKey[key]; conflict {
		return exitcode.ConflictErr(
			"PLAN_CONFLICT",
			fmt.Sprintf("预设内部目标路径冲突：%q 同时作为目录（%s/%s）与文件（%s/%s）",
				f.RelPath, existingDir.FromPreset, existingDir.EntryID, f.FromPreset, f.EntryID),
		).WithDetail("relPath", f.RelPath)
	}
	if existingFile, conflict := b.filesByKey[key]; conflict {
		return exitcode.ConflictErr(
			"PLAN_CONFLICT",
			fmt.Sprintf("预设内部目标路径撞车：%q 被多个源重复映射（%s/%s -> %s 与 %s/%s -> %s）",
				f.RelPath,
				existingFile.FromPreset, existingFile.EntryID, existingFile.SourcePath,
				f.FromPreset, f.EntryID, f.SourcePath),
		).WithDetail("relPath", f.RelPath)
	}
	if err := b.addParentDirs(f.RelPath, f.FromPreset, f.EntryID); err != nil {
		return err
	}
	b.totalFiles++
	if b.totalFiles > b.cfg.MaxFiles {
		return exitcode.SourceErr(
			"SOURCE_LIMIT_EXCEEDED",
			fmt.Sprintf("待生成文件总数超过安全上限 %d（可通过 `etpl config set --max-files` 调整）", b.cfg.MaxFiles),
			nil,
		).WithDetail("maxFiles", b.cfg.MaxFiles)
	}
	b.totalBytes += f.SizeBytes
	if b.totalBytes > b.cfg.MaxTotalBytes {
		return exitcode.SourceErr(
			"SOURCE_LIMIT_EXCEEDED",
			fmt.Sprintf("待生成内容总大小超过安全上限 %d 字节（可通过 `etpl config set --max-total-bytes` 调整）", b.cfg.MaxTotalBytes),
			nil,
		).WithDetail("maxTotalBytes", b.cfg.MaxTotalBytes)
	}
	b.filesByKey[key] = f
	return nil
}

func (b *planBuilder) collectEntry(presetName string, idx int, ent model.SourceEntry) error {
	entryID := ent.ID
	if entryID == "" {
		entryID = fmt.Sprintf("%s#%d", presetName, idx+1)
	}
	lstat, err := statRealSource(presetName, entryID, ent.Source)
	if err != nil {
		return err
	}
	canonicalSrc := canonicalizePath(ent.Source)

	switch ent.Kind {
	case model.EntryKindFile:
		return b.collectFileEntry(presetName, entryID, ent, lstat, canonicalSrc)
	case model.EntryKindDir:
		return b.collectDirEntry(presetName, entryID, ent, lstat, canonicalSrc)
	default:
		return exitcode.Validation(fmt.Sprintf("不支持的条目类型 %q", ent.Kind))
	}
}

func statRealSource(presetName, entryID, source string) (os.FileInfo, error) {
	lstat, err := os.Lstat(source)
	if os.IsNotExist(err) {
		return nil, exitcode.NotFoundErr(
			"SOURCE_NOT_FOUND",
			fmt.Sprintf("预设 %q 条目 %q 指向的源路径不存在：%s", presetName, entryID, source),
		).WithDetail("preset", presetName).WithDetail("entryId", entryID).WithDetail("source", source)
	}
	if err != nil {
		return nil, exitcode.SourceErr(
			"SOURCE_READ_FAILED",
			fmt.Sprintf("无法访问预设 %q 条目 %q 的源路径 %s：%v", presetName, entryID, source, err),
			err,
		)
	}
	if lstat.Mode()&os.ModeSymlink != 0 {
		return nil, exitcode.SourceErr(
			"SOURCE_INVALID",
			fmt.Sprintf("预设 %q 条目 %q 指向符号链接而非真实文件/目录（拒绝跟随）：%s", presetName, entryID, source),
			nil,
		)
	}
	if rp, rpErr := isReparsePoint(source); rpErr == nil && rp {
		return nil, exitcode.SourceErr(
			"SOURCE_INVALID",
			fmt.Sprintf("预设 %q 条目 %q 指向目录联接或重解析点（拒绝跟随）：%s", presetName, entryID, source),
			nil,
		)
	}
	return lstat, nil
}

func (b *planBuilder) collectFileEntry(presetName, entryID string, ent model.SourceEntry, lstat os.FileInfo, canonicalSrc string) error {
	if lstat.IsDir() || !lstat.Mode().IsRegular() {
		return exitcode.SourceErr("SOURCE_INVALID", fmt.Sprintf("预设 %q 条目 %q 登记为 file，但源路径不是常规文件：%s", presetName, entryID, ent.Source), nil)
	}
	if err := verifyFileReadable(ent.Source); err != nil {
		return err
	}
	relDest := ent.Dest
	if strings.TrimSpace(relDest) == "" {
		relDest = filepath.Base(ent.Source)
	}
	relDest, err := model.NormalizeDestPath(relDest, false)
	if err != nil {
		return err
	}
	var targetPath string
	if b.absTarget != "" {
		targetPath = filepath.Join(b.absTarget, filepath.FromSlash(relDest))
		if pathsEqual(canonicalSrc, canonicalizePath(targetPath)) {
			return exitcode.ValidationCode("SOURCE_TARGET_OVERLAP", fmt.Sprintf("目标输出路径与源文件完全重合（禁止自我覆写）：%s", ent.Source))
		}
	}
	return b.addFile(PlannedFile{
		FromPreset: presetName,
		EntryID:    entryID,
		SourcePath: ent.Source,
		RelPath:    relDest,
		TargetPath: targetPath,
		SizeBytes:  lstat.Size(),
		Action:     ActionCreate,
	})
}

func (b *planBuilder) collectDirEntry(presetName, entryID string, ent model.SourceEntry, lstat os.FileInfo, canonicalSrc string) error {
	if !lstat.IsDir() {
		return exitcode.SourceErr("SOURCE_INVALID", fmt.Sprintf("预设 %q 条目 %q 登记为 dir，但源路径不是目录：%s", presetName, entryID, ent.Source), nil)
	}
	if b.absTarget != "" && dirOverlapsTarget(canonicalSrc, b.canonicalTarget) {
		return exitcode.ValidationCode(
			"SOURCE_TARGET_OVERLAP",
			fmt.Sprintf("目标目录 %s 与源模板目录 %s 存在重合或包含关系（禁止递归或自我覆写）", b.absTarget, ent.Source),
		)
	}
	destBase, err := model.NormalizeDestPath(ent.Dest, true)
	if err != nil {
		return err
	}
	if destBase != "." {
		if err := b.addDir(PlannedDir{FromPreset: presetName, EntryID: entryID, RelPath: destBase}); err != nil {
			return err
		}
	}

	patterns := buildExcludePatterns(b.cfg, ent)
	return filepath.WalkDir(ent.Source, func(curPath string, d fs.DirEntry, wErr error) error {
		return b.visitDirNode(presetName, entryID, ent.Source, destBase, patterns, curPath, d, wErr)
	})
}

func dirOverlapsTarget(canonicalSrc, canonicalTarget string) bool {
	return pathsEqual(canonicalSrc, canonicalTarget) ||
		isSubPath(canonicalTarget, canonicalSrc) ||
		isSubPath(canonicalSrc, canonicalTarget)
}

func (b *planBuilder) visitDirNode(
	presetName, entryID, srcRoot, destBase string,
	patterns []string,
	curPath string,
	d fs.DirEntry,
	wErr error,
) error {
	if wErr != nil {
		return exitcode.SourceErr("SOURCE_READ_FAILED", fmt.Sprintf("遍历源目录 %s 失败：%v", curPath, wErr), wErr)
	}
	relOS, err := filepath.Rel(srcRoot, curPath)
	if err != nil {
		return exitcode.InternalErr("计算源相对路径失败", err)
	}
	if relOS == "." {
		return nil
	}
	relSlash := filepath.ToSlash(relOS)
	if matchesExclude(relSlash, d.Name(), patterns) {
		if d.IsDir() {
			return filepath.SkipDir
		}
		return nil
	}
	if d.Type()&os.ModeSymlink != 0 {
		return exitcode.SourceErr("SOURCE_INVALID", fmt.Sprintf("源模板目录包含符号链接（安全起见拒绝跟随，请显式排除或使用真实文件）：%s", curPath), nil)
	}
	if rp, rpErr := isReparsePoint(curPath); rpErr == nil && rp {
		return exitcode.SourceErr("SOURCE_INVALID", fmt.Sprintf("源模板目录包含目录联接或重解析点（拒绝跟随）：%s", curPath), nil)
	}

	mappedRel := relSlash
	if destBase != "." {
		mappedRel = destBase + "/" + relSlash
	}
	mappedRel, err = model.NormalizeDestPath(mappedRel, false)
	if err != nil {
		return err
	}
	if d.IsDir() {
		return b.addDir(PlannedDir{FromPreset: presetName, EntryID: entryID, RelPath: mappedRel})
	}
	if !d.Type().IsRegular() {
		return exitcode.SourceErr("SOURCE_INVALID", fmt.Sprintf("源模板包含非常规文件：%s", curPath), nil)
	}
	info, err := d.Info()
	if err != nil {
		return exitcode.SourceErr("SOURCE_READ_FAILED", fmt.Sprintf("读取源文件元信息失败（%s）：%v", curPath, err), err)
	}
	if err := verifyFileReadable(curPath); err != nil {
		return err
	}
	var targetPath string
	if b.absTarget != "" {
		targetPath = filepath.Join(b.absTarget, filepath.FromSlash(mappedRel))
	}
	return b.addFile(PlannedFile{
		FromPreset: presetName,
		EntryID:    entryID,
		SourcePath: curPath,
		RelPath:    mappedRel,
		TargetPath: targetPath,
		SizeBytes:  info.Size(),
		Action:     ActionCreate,
	})
}

func (b *planBuilder) finalizePlan(root model.Preset, resolvedNames []string, policy string) *MaterializePlan {
	dirs := make([]PlannedDir, 0, len(b.dirsByKey))
	for _, d := range b.dirsByKey {
		if b.absTarget != "" {
			d.TargetPath = filepath.Join(b.absTarget, filepath.FromSlash(d.RelPath))
		}
		dirs = append(dirs, d)
	}
	sort.Slice(dirs, func(i, j int) bool { return dirs[i].RelPath < dirs[j].RelPath })

	files := make([]PlannedFile, 0, len(b.filesByKey))
	for _, f := range b.filesByKey {
		files = append(files, f)
	}
	sort.Slice(files, func(i, j int) bool { return files[i].RelPath < files[j].RelPath })

	return &MaterializePlan{
		Preset:          root.Name,
		Description:     root.Description,
		ResolvedPresets: resolvedNames,
		TargetDir:       b.absTarget,
		ConflictPolicy:  policy,
		Dirs:            dirs,
		Files:           files,
		TotalBytes:      b.totalBytes,
	}
}

func inspectTargetConflicts(plan *MaterializePlan) error {
	var typeConflicts []string
	var fileConflicts []string
	var writeBlockers []string

	for _, d := range plan.Dirs {
		info, err := os.Lstat(d.TargetPath)
		if err == nil {
			if rp, _ := isReparsePoint(d.TargetPath); rp || info.Mode()&os.ModeSymlink != 0 {
				typeConflicts = append(typeConflicts, fmt.Sprintf("%s（目标为符号链接或目录联接，禁止穿越写入）", d.RelPath))
				continue
			}
			if !info.IsDir() {
				typeConflicts = append(typeConflicts, fmt.Sprintf("%s（目标已存在同名文件，无法建目录）", d.RelPath))
			}
		} else if !os.IsNotExist(err) {
			return exitcode.InternalErr(fmt.Sprintf("检查目标路径 %s 失败：%v", d.TargetPath, err), err)
		}
	}

	for i := range plan.Files {
		f := &plan.Files[i]
		info, err := os.Lstat(f.TargetPath)
		if err != nil {
			if os.IsNotExist(err) {
				f.Action = ActionCreate
				plan.CreateCount++
				plan.WriteBytes += f.SizeBytes
				continue
			}
			return exitcode.InternalErr(fmt.Sprintf("检查目标文件 %s 失败：%v", f.TargetPath, err), err)
		}
		if rp, _ := isReparsePoint(f.TargetPath); rp || info.Mode()&os.ModeSymlink != 0 {
			typeConflicts = append(typeConflicts, fmt.Sprintf("%s（目标为符号链接或重解析点，禁止覆写）", f.RelPath))
			continue
		}
		if info.IsDir() {
			typeConflicts = append(typeConflicts, fmt.Sprintf("%s（目标已存在同名目录，无法写文件）", f.RelPath))
			continue
		}
		switch plan.ConflictPolicy {
		case model.ConflictFail:
			fileConflicts = append(fileConflicts, f.RelPath)
		case model.ConflictSkip:
			f.Action = ActionSkip
			plan.SkipCount++
		case model.ConflictOverwrite:
			if wErr := checkTargetOverwriteWritable(f.TargetPath); wErr != nil {
				writeBlockers = append(writeBlockers, fmt.Sprintf("%s（%v）", f.RelPath, wErr))
				continue
			}
			f.Action = ActionOverwrite
			plan.OverwriteCount++
			plan.WriteBytes += f.SizeBytes
		}
	}

	if len(typeConflicts) > 0 {
		return exitcode.ConflictErr(
			"TARGET_CONFLICT",
			fmt.Sprintf("预检失败：目标目录存在 %d 处文件/目录类型冲突（已中止，零改动）：%s",
				len(typeConflicts), strings.Join(typeConflicts, "; ")),
		).WithDetail("typeConflicts", typeConflicts)
	}
	if len(writeBlockers) > 0 {
		return exitcode.ConflictErr(
			"TARGET_CONFLICT",
			fmt.Sprintf("预检失败：目标目录有 %d 个文件只读或被占用，无法安全覆写（已中止，零改动）：%s",
				len(writeBlockers), strings.Join(writeBlockers, "; ")),
		).WithDetail("writeBlockers", writeBlockers)
	}
	if len(fileConflicts) > 0 {
		return exitcode.ConflictErr(
			"TARGET_CONFLICT",
			fmt.Sprintf("预检失败：目标目录已存在 %d 个同名文件，默认策略禁止覆盖（已中止，零改动）：%s",
				len(fileConflicts), strings.Join(fileConflicts, ", ")),
		).WithDetail("conflicts", fileConflicts).WithDetail("conflictCount", len(fileConflicts))
	}
	return nil
}

// Apply executes Phase 2: clean stream read-and-write based strictly on a verified MaterializePlan.
func Apply(plan *MaterializePlan) (*ApplyReceipt, error) {
	if plan == nil || strings.TrimSpace(plan.TargetDir) == "" {
		return nil, exitcode.Validation("执行计划缺少有效的目标目录")
	}

	if err := os.MkdirAll(plan.TargetDir, 0o755); err != nil {
		return nil, exitcode.InternalErr(fmt.Sprintf("创建目标根目录 %s 失败：%v", plan.TargetDir, err), err)
	}

	createdDirs := 0
	for _, d := range plan.Dirs {
		if _, err := os.Stat(d.TargetPath); os.IsNotExist(err) {
			if err := os.MkdirAll(d.TargetPath, 0o755); err != nil {
				return nil, exitcode.InternalErr(fmt.Sprintf("创建目标目录 %s 失败：%v", d.TargetPath, err), err)
			}
			createdDirs++
		}
	}

	receipt := &ApplyReceipt{
		Preset:          plan.Preset,
		ResolvedPresets: plan.ResolvedPresets,
		TargetDir:       plan.TargetDir,
		ConflictPolicy:  plan.ConflictPolicy,
		CreatedDirs:     createdDirs,
	}

	for _, f := range plan.Files {
		switch f.Action {
		case ActionSkip:
			receipt.SkippedCount++
			receipt.SkippedFiles = append(receipt.SkippedFiles, f.RelPath)
		case ActionCreate:
			n, err := writeNewFileExclusive(f.SourcePath, f.TargetPath)
			if err != nil {
				return nil, err
			}
			receipt.CreatedCount++
			receipt.WrittenBytes += n
			receipt.CreatedFiles = append(receipt.CreatedFiles, f.RelPath)
		case ActionOverwrite:
			n, err := writeOverwriteAtomic(f.SourcePath, f.TargetPath)
			if err != nil {
				return nil, err
			}
			receipt.OverwrittenCount++
			receipt.WrittenBytes += n
			receipt.OverwrittenFiles = append(receipt.OverwrittenFiles, f.RelPath)
		default:
			return nil, exitcode.InternalErr(fmt.Sprintf("未知文件执行动作 %q", f.Action), nil)
		}
	}

	return receipt, nil
}

func writeNewFileExclusive(srcPath, dstPath string) (int64, error) {
	if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
		return 0, exitcode.InternalErr(fmt.Sprintf("创建父目录失败（%s）：%v", dstPath, err), err)
	}
	src, err := os.Open(srcPath)
	if err != nil {
		return 0, exitcode.SourceErr("SOURCE_READ_FAILED", fmt.Sprintf("读取源文件 %s 失败：%v", srcPath, err), err)
	}
	defer func() { _ = src.Close() }()

	dst, err := os.OpenFile(dstPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		if os.IsExist(err) {
			return 0, exitcode.ConflictErr(
				"TARGET_CONFLICT",
				fmt.Sprintf("写入阶段检测到并发新出现的同名文件（内核级拦截，绝不覆盖）：%s", dstPath),
			)
		}
		return 0, exitcode.InternalErr(fmt.Sprintf("创建目标文件 %s 失败：%v", dstPath, err), err)
	}

	n, copyErr := io.Copy(dst, src)
	if copyErr != nil {
		_ = dst.Close()
		_ = os.Remove(dstPath)
		return 0, exitcode.InternalErr(fmt.Sprintf("写入目标文件 %s 失败：%v", dstPath, copyErr), copyErr)
	}
	if err := dst.Sync(); err != nil {
		_ = dst.Close()
		return 0, exitcode.InternalErr(fmt.Sprintf("刷盘目标文件 %s 失败：%v", dstPath, err), err)
	}
	if err := dst.Close(); err != nil {
		return 0, exitcode.InternalErr(fmt.Sprintf("关闭目标文件 %s 失败：%v", dstPath, err), err)
	}
	return n, nil
}

func writeOverwriteAtomic(srcPath, dstPath string) (int64, error) {
	parent := filepath.Dir(dstPath)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return 0, exitcode.InternalErr(fmt.Sprintf("创建父目录失败（%s）：%v", dstPath, err), err)
	}
	src, err := os.Open(srcPath)
	if err != nil {
		return 0, exitcode.SourceErr("SOURCE_READ_FAILED", fmt.Sprintf("读取源文件 %s 失败：%v", srcPath, err), err)
	}
	defer func() { _ = src.Close() }()

	tmp, err := os.CreateTemp(parent, ".etpl-write-*")
	if err != nil {
		return 0, exitcode.InternalErr(fmt.Sprintf("创建临时写入文件失败（%s）：%v", parent, err), err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	n, copyErr := io.Copy(tmp, src)
	if copyErr != nil {
		_ = tmp.Close()
		return 0, exitcode.InternalErr(fmt.Sprintf("写入临时文件失败（%s）：%v", dstPath, copyErr), copyErr)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return 0, exitcode.InternalErr(fmt.Sprintf("刷盘临时文件失败（%s）：%v", dstPath, err), err)
	}
	if err := tmp.Close(); err != nil {
		return 0, exitcode.InternalErr(fmt.Sprintf("关闭临时文件失败（%s）：%v", dstPath, err), err)
	}
	if err := os.Rename(tmpPath, dstPath); err != nil {
		return 0, exitcode.InternalErr(fmt.Sprintf("原子覆写目标文件 %s 失败：%v", dstPath, err), err)
	}
	cleanup = false
	return n, nil
}

// ValidatePresets inspects each preset and reports all broken/invalid entries without short-circuiting.
func ValidatePresets(presets map[string]model.Preset, cfg model.Config, names []string) []ValidationIssue {
	sorted := append([]string(nil), names...)
	sort.Strings(sorted)
	var issues []ValidationIssue
	for _, name := range sorted {
		issues = append(issues, validateSinglePresetAll(presets, cfg, name)...)
	}
	return issues
}

func validateSinglePresetAll(presets map[string]model.Preset, cfg model.Config, rootName string) []ValidationIssue {
	p, ok := presets[rootName]
	if !ok {
		return []ValidationIssue{{Preset: rootName, Code: "PRESET_NOT_FOUND", Message: fmt.Sprintf("预设 %q 不存在", rootName)}}
	}
	if err := p.ValidateAndNormalize(); err != nil {
		appErr := exitcode.FromError(err)
		return []ValidationIssue{{Preset: rootName, Code: appErr.Code, Message: appErr.Message}}
	}

	b := &planBuilder{
		cfg:        cfg,
		filesByKey: make(map[string]PlannedFile),
		dirsByKey:  make(map[string]PlannedDir),
	}
	var issues []ValidationIssue
	hasGitHub := false
	for idx, ent := range p.Entries {
		if ent.SourceType == model.SourceTypeGitHub {
			hasGitHub = true
			continue
		}
		if entErr := b.collectEntry(p.Name, idx, ent); entErr != nil {
			appErr := exitcode.FromError(entErr)
			issues = append(issues, ValidationIssue{
				Preset:  rootName,
				Code:    appErr.Code,
				Message: appErr.Message,
			})
		}
	}
	if !hasGitHub && len(issues) == 0 && len(b.filesByKey) == 0 && len(b.dirsByKey) == 0 {
		issues = append(issues, ValidationIssue{
			Preset:  rootName,
			Code:    "VALIDATION_FAILED",
			Message: fmt.Sprintf("预设 %q 展开后没有任何待生成的目录或文件", rootName),
		})
	}
	return issues
}

func validateTargetRoot(absTarget string) error {
	info, err := os.Lstat(absTarget)
	if err == nil {
		if rp, _ := isReparsePoint(absTarget); rp || info.Mode()&os.ModeSymlink != 0 {
			return exitcode.ValidationCode("TARGET_INVALID", fmt.Sprintf("目标路径不能为符号链接或目录联接：%s", absTarget))
		}
		if !info.IsDir() {
			return exitcode.ValidationCode("TARGET_INVALID", fmt.Sprintf("目标路径已存在且不是目录：%s", absTarget))
		}
		return nil
	}
	if !os.IsNotExist(err) {
		return exitcode.ValidationCode("TARGET_INVALID", fmt.Sprintf("无法访问目标路径 %s：%v", absTarget, err))
	}
	cur := filepath.Dir(absTarget)
	for {
		pInfo, pErr := os.Lstat(cur)
		if pErr == nil {
			if !pInfo.IsDir() {
				return exitcode.ValidationCode("TARGET_INVALID", fmt.Sprintf("目标路径的上级为普通文件而非目录：%s", cur))
			}
			break
		}
		if !os.IsNotExist(pErr) {
			break
		}
		next := filepath.Dir(cur)
		if next == cur {
			break
		}
		cur = next
	}
	return nil
}

func verifyFileReadable(srcPath string) error {
	f, err := os.Open(srcPath)
	if err != nil {
		return exitcode.SourceErr("SOURCE_READ_FAILED", fmt.Sprintf("源文件不可读（%s）：%v", srcPath, err), err)
	}
	_ = f.Close()
	return nil
}

func buildExcludePatterns(cfg model.Config, ent model.SourceEntry) []string {
	var patterns []string
	if ent.ShouldUseDefaultExcludes() {
		patterns = append(patterns, cfg.DefaultExcludes...)
	}
	patterns = append(patterns, ent.Exclude...)
	return patterns
}

func matchesExclude(relSlash, baseName string, patterns []string) bool {
	if runtime.GOOS == "windows" {
		baseLower := strings.ToLower(baseName)
		relLower := strings.ToLower(relSlash)
		for _, pat := range patterns {
			patLower := strings.ToLower(pat)
			if ok, _ := path.Match(patLower, baseLower); ok {
				return true
			}
			if ok, _ := path.Match(patLower, relLower); ok {
				return true
			}
		}
		return false
	}
	for _, pat := range patterns {
		if ok, _ := path.Match(pat, baseName); ok {
			return true
		}
		if ok, _ := path.Match(pat, relSlash); ok {
			return true
		}
	}
	return false
}

func relKey(rel string) string {
	if runtime.GOOS == "windows" {
		return strings.ToLower(rel)
	}
	return rel
}

func pathsEqual(a, b string) bool {
	if runtime.GOOS == "windows" {
		return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
	}
	return filepath.Clean(a) == filepath.Clean(b)
}

func isSubPath(child, parent string) bool {
	rel, err := filepath.Rel(parent, child)
	if err != nil || rel == "." || rel == ".." {
		return false
	}
	return !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
