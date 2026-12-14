//go:build windows

package engine

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

const (
	fileFlagBackupSemantics = 0x02000000
	fileShareAll            = syscall.FILE_SHARE_READ | syscall.FILE_SHARE_WRITE | syscall.FILE_SHARE_DELETE
)

var (
	modKernel32                  = syscall.NewLazyDLL("kernel32.dll")
	procGetFinalPathNameByHandle = modKernel32.NewProc("GetFinalPathNameByHandleW")
)

func isReparsePoint(p string) (bool, error) {
	ptr, err := syscall.UTF16PtrFromString(p)
	if err != nil {
		return false, err
	}
	attrs, err := syscall.GetFileAttributes(ptr)
	if err != nil {
		return false, err
	}
	return (attrs & syscall.FILE_ATTRIBUTE_REPARSE_POINT) != 0, nil
}

func isReadOnlyAttr(p string) (bool, error) {
	ptr, err := syscall.UTF16PtrFromString(p)
	if err != nil {
		return false, err
	}
	attrs, err := syscall.GetFileAttributes(ptr)
	if err != nil {
		return false, err
	}
	return (attrs & syscall.FILE_ATTRIBUTE_READONLY) != 0, nil
}

func canonicalizePath(p string) string {
	cleaned := filepath.Clean(p)
	if resolved, err := finalPathByHandle(cleaned); err == nil {
		return filepath.Clean(resolved)
	}
	var suffix []string
	cur := cleaned
	for {
		if resolved, err := finalPathByHandle(cur); err == nil {
			parts := append([]string{resolved}, suffix...)
			return filepath.Clean(filepath.Join(parts...))
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return cleaned
		}
		suffix = append([]string{filepath.Base(cur)}, suffix...)
		cur = parent
	}
}

func finalPathByHandle(p string) (string, error) {
	ptr, err := syscall.UTF16PtrFromString(p)
	if err != nil {
		return "", err
	}
	h, err := syscall.CreateFile(ptr, 0, fileShareAll, nil, syscall.OPEN_EXISTING, fileFlagBackupSemantics, 0)
	if err != nil {
		return "", err
	}
	defer func() { _ = syscall.CloseHandle(h) }()

	buf := make([]uint16, 512)
	for {
		r1, _, callErr := procGetFinalPathNameByHandle.Call(
			uintptr(h),
			uintptr(unsafe.Pointer(&buf[0])),
			uintptr(len(buf)),
			0,
		)
		if r1 == 0 {
			return "", callErr
		}
		if int(r1) < len(buf) {
			res := syscall.UTF16ToString(buf[:r1])
			res = stripWinLongPrefix(res)
			return res, nil
		}
		buf = make([]uint16, int(r1)+1)
	}
}

func stripWinLongPrefix(s string) string {
	if strings.HasPrefix(s, `\\?\UNC\`) {
		return `\\` + strings.TrimPrefix(s, `\\?\UNC\`)
	}
	return strings.TrimPrefix(s, `\\?\`)
}

// checkTargetOverwriteWritable verifies in Phase 1 that an existing target file is not read-only
// or exclusively locked by another process.
func checkTargetOverwriteWritable(targetPath string) error {
	ro, err := isReadOnlyAttr(targetPath)
	if err == nil && ro {
		return fmt.Errorf("目标文件具有只读属性（ReadOnly），无法覆写：%s", targetPath)
	}
	f, err := os.OpenFile(targetPath, os.O_WRONLY, 0)
	if err != nil {
		return fmt.Errorf("目标文件当前不可写或被其他进程占用：%s（%w）", targetPath, err)
	}
	_ = f.Close()
	return nil
}
