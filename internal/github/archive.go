package github

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"eucli-tpl/internal/exitcode"
	"eucli-tpl/internal/model"
)

// extractZipSubpath safely extracts a whole repo or a specific subPath from a GitHub zipball
// into contentDir, rejecting Zip-Slip, symlinks, excessive size/counts, and stripping `.git`.
func extractZipSubpath(zipBytes []byte, subPath, contentDir string, cfg model.Config, entry model.SourceEntry) error {
	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil {
		return exitcode.SourceErr("SOURCE_INVALID", fmt.Sprintf("GitHub 源码归档包损坏（%s）：%v", entry.Repo, err), err)
	}

	rootPrefix, err := detectSingleRootPrefix(zr.File, entry.Repo)
	if err != nil {
		return err
	}

	if err := os.MkdirAll(contentDir, 0o755); err != nil {
		return exitcode.InternalErr("创建归档解包目录失败", err)
	}

	var (
		matchedAny bool
		fileCount  int
		totalBytes int64
	)

	for _, zf := range zr.File {
		relInRepo, skip, err := normalizeArchiveEntry(zf, rootPrefix, entry.Repo)
		if err != nil {
			return err
		}
		if skip {
			continue
		}

		relOut, ok := filterBySubPath(relInRepo, subPath)
		if !ok {
			continue
		}
		matchedAny = true

		if zf.FileInfo().IsDir() {
			if relOut != "" {
				if err := os.MkdirAll(filepath.Join(contentDir, filepath.FromSlash(relOut)), 0o755); err != nil {
					return exitcode.InternalErr("创建暂存子目录失败", err)
				}
			}
			continue
		}

		if relOut == "" {
			return exitcode.SourceErr(
				"SOURCE_INVALID",
				fmt.Sprintf("GitHub 条目 %q 的 subPath %q 指向单个文件而非目录；请改用 --kind file", entry.ID, subPath),
				nil,
			)
		}

		fileCount++
		if fileCount > cfg.MaxFiles {
			return exitcode.SourceErr("SOURCE_LIMIT_EXCEEDED", fmt.Sprintf("归档解包文件数超过上限 %d", cfg.MaxFiles), nil)
		}

		written, err := writeZipFileEntry(zf, filepath.Join(contentDir, filepath.FromSlash(relOut)), cfg.MaxTotalBytes-totalBytes)
		if err != nil {
			return err
		}
		totalBytes += written
	}

	if !matchedAny {
		return exitcode.NotFoundErr(
			"SOURCE_NOT_FOUND",
			fmt.Sprintf("GitHub 仓库 %q（ref=%q）中未找到子目录 %q", entry.Repo, entry.Ref, subPath),
		).WithDetail("repo", entry.Repo).WithDetail("subPath", subPath)
	}
	return nil
}

func detectSingleRootPrefix(files []*zip.File, repo string) (string, error) {
	prefix := ""
	for _, zf := range files {
		clean := strings.ReplaceAll(zf.Name, "\\", "/")
		if strings.HasPrefix(clean, "/") || strings.Contains(clean, "..") {
			return "", exitcode.SourceErr("SOURCE_INVALID", fmt.Sprintf("归档包 %q 包含非法越界路径 %q", repo, zf.Name), nil)
		}
		idx := strings.IndexByte(clean, '/')
		if idx <= 0 {
			continue
		}
		cand := clean[:idx+1]
		if prefix == "" {
			prefix = cand
		} else if prefix != cand {
			return "", nil
		}
	}
	return prefix, nil
}

func normalizeArchiveEntry(zf *zip.File, rootPrefix, repo string) (string, bool, error) {
	if zf.Mode()&fs.ModeSymlink != 0 {
		return "", false, exitcode.SourceErr("SOURCE_INVALID", fmt.Sprintf("归档包 %q 包含符号链接条目 %q（拒绝跟随）", repo, zf.Name), nil)
	}
	clean := strings.ReplaceAll(zf.Name, "\\", "/")
	if strings.HasPrefix(clean, "/") || strings.Contains(clean, ":") {
		return "", false, exitcode.SourceErr("SOURCE_INVALID", fmt.Sprintf("归档包 %q 包含绝对路径条目 %q", repo, zf.Name), nil)
	}
	if rootPrefix != "" {
		clean = strings.TrimPrefix(clean, rootPrefix)
	}
	clean = strings.TrimSuffix(clean, "/")
	if clean == "" {
		return "", true, nil
	}
	for _, seg := range strings.Split(clean, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return "", false, exitcode.SourceErr("SOURCE_INVALID", fmt.Sprintf("归档包 %q 包含越界路径段 %q", repo, zf.Name), nil)
		}
		if seg == ".git" {
			return "", true, nil
		}
	}
	return path.Clean(clean), false, nil
}

func filterBySubPath(relInRepo, subPath string) (string, bool) {
	if subPath == "" {
		return relInRepo, true
	}
	if relInRepo == subPath {
		return "", true
	}
	prefix := subPath + "/"
	if strings.HasPrefix(relInRepo, prefix) {
		return strings.TrimPrefix(relInRepo, prefix), true
	}
	return "", false
}

func writeZipFileEntry(zf *zip.File, destPath string, remainingBytes int64) (int64, error) {
	if remainingBytes < 0 {
		return 0, exitcode.SourceErr("SOURCE_LIMIT_EXCEEDED", "归档解包总大小超过上限", nil)
	}
	if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
		return 0, exitcode.InternalErr("创建暂存目录失败", err)
	}
	rc, err := zf.Open()
	if err != nil {
		return 0, exitcode.SourceErr("SOURCE_READ_FAILED", fmt.Sprintf("读取归档条目 %q 失败：%v", zf.Name, err), err)
	}
	defer func() { _ = rc.Close() }()

	out, err := os.OpenFile(destPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return 0, exitcode.InternalErr("创建暂存文件失败", err)
	}
	written, copyErr := io.Copy(out, io.LimitReader(rc, remainingBytes+1))
	closeErr := out.Close()
	if copyErr != nil {
		return 0, exitcode.SourceErr("SOURCE_READ_FAILED", fmt.Sprintf("写出暂存条目 %q 失败：%v", zf.Name, copyErr), copyErr)
	}
	if closeErr != nil {
		return 0, exitcode.InternalErr("关闭暂存文件失败", closeErr)
	}
	if written > remainingBytes {
		return 0, exitcode.SourceErr("SOURCE_LIMIT_EXCEEDED", "归档解包总大小超过安全上限", nil)
	}
	return written, nil
}
