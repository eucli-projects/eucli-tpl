package datadir

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"eucli-tpl/internal/exitcode"
	"eucli-tpl/internal/model"
)

const (
	SourceFlag     = "flag"
	SourceEnv      = "env"
	SourcePortable = "portable"
)

// Resolved identifies the active data directory and its provenance.
type Resolved struct {
	Path       string `json:"path"`
	Source     string `json:"source"`
	IsOverride bool   `json:"isOverride"`
}

// Resolve selects the data directory by priority:
// 1. --data-dir (explicit empty or file path fails immediately, never falls back)
// 2. ETPL_DATA_DIR (explicit empty or file path fails immediately, never falls back)
// 3. <exeDir>/etpl-data (portable default, never CWD)
func Resolve(flagProvided bool, flagValue string) (Resolved, error) {
	if flagProvided {
		cleaned, err := normalizeExplicit(flagValue, "--data-dir")
		if err != nil {
			return Resolved{}, err
		}
		return Resolved{Path: cleaned, Source: SourceFlag, IsOverride: true}, nil
	}
	if envVal, ok := os.LookupEnv(model.DataDirEnvVar); ok {
		cleaned, err := normalizeExplicit(envVal, model.DataDirEnvVar)
		if err != nil {
			return Resolved{}, err
		}
		return Resolved{Path: cleaned, Source: SourceEnv, IsOverride: true}, nil
	}
	exePath, err := os.Executable()
	if err != nil {
		return Resolved{}, exitcode.ConfigErr("DATA_DIR_INVALID", "无法解析可执行文件位置以确定便携数据目录", err)
	}
	if resolvedExe, err := filepath.EvalSymlinks(exePath); err == nil {
		exePath = resolvedExe
	}
	portableDir := filepath.Join(filepath.Dir(exePath), model.DataDirSubfolder)
	if err := validateNotFile(portableDir, "默认便携数据目录"); err != nil {
		return Resolved{}, err
	}
	return Resolved{Path: portableDir, Source: SourcePortable, IsOverride: false}, nil
}

func normalizeExplicit(raw, origin string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", exitcode.ConfigErr("DATA_DIR_INVALID", fmt.Sprintf("显式指定的 %s 不能为空（拒绝回退默认数据目录）", origin), nil)
	}
	abs, err := filepath.Abs(trimmed)
	if err != nil {
		return "", exitcode.ConfigErr("DATA_DIR_INVALID", fmt.Sprintf("显式指定的 %s=%q 无法解析为合法路径", origin, trimmed), err)
	}
	if err := validateNotFile(abs, origin); err != nil {
		return "", err
	}
	return abs, nil
}

func validateNotFile(dirPath, origin string) error {
	info, err := os.Stat(dirPath)
	if err == nil {
		if !info.IsDir() {
			return exitcode.ConfigErr(
				"DATA_DIR_INVALID",
				fmt.Sprintf("%s 指向已有普通文件而非目录：%s（拒绝回退默认数据目录）", origin, dirPath),
				nil,
			)
		}
		return nil
	}
	if !os.IsNotExist(err) {
		return exitcode.ConfigErr("DATA_DIR_INVALID", fmt.Sprintf("无法访问 %s（%s）：%v", origin, dirPath, err), err)
	}
	cur := filepath.Dir(dirPath)
	for {
		pInfo, pErr := os.Stat(cur)
		if pErr == nil {
			if !pInfo.IsDir() {
				return exitcode.ConfigErr("DATA_DIR_INVALID", fmt.Sprintf("%s 的上级路径为普通文件而非目录：%s", origin, cur), nil)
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

func (r Resolved) EnsureDir() error {
	if err := validateNotFile(r.Path, r.Source); err != nil {
		return err
	}
	if err := os.MkdirAll(r.Path, 0o755); err != nil {
		return exitcode.ConfigErr("DATA_DIR_INVALID", fmt.Sprintf("无法创建数据目录 %s：%v", r.Path, err), err)
	}
	return nil
}

func WriteFileAtomic(targetPath string, data []byte) error {
	dir := filepath.Dir(targetPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return exitcode.ConfigErr("DATA_DIR_INVALID", fmt.Sprintf("无法准备数据目录 %s：%v", dir, err), err)
	}
	tmp, err := os.CreateTemp(dir, ".etpl-tmp-*")
	if err != nil {
		return exitcode.ConfigErr("DATA_DIR_INVALID", fmt.Sprintf("数据目录不可写（%s）：%v", dir, err), err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return exitcode.InternalErr(fmt.Sprintf("写入临时文件失败：%v", err), err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return exitcode.InternalErr(fmt.Sprintf("刷盘临时文件失败：%v", err), err)
	}
	if err := tmp.Close(); err != nil {
		return exitcode.InternalErr(fmt.Sprintf("关闭临时文件失败：%v", err), err)
	}
	if err := replaceWithRetry(tmpPath, targetPath); err != nil {
		return exitcode.InternalErr(fmt.Sprintf("原子替换文件 %s 失败：%v", targetPath, err), err)
	}
	cleanup = false
	return nil
}

func replaceWithRetry(tmpPath, targetPath string) error {
	var err error
	for attempt := 0; attempt < 6; attempt++ {
		err = os.Rename(tmpPath, targetPath)
		if err == nil {
			return nil
		}
		timer := time.NewTimer(time.Duration(5*(attempt+1)) * time.Millisecond)
		<-timer.C
	}
	return err
}
