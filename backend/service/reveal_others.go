//go:build !darwin && !windows

package service

import (
	"os/exec"
	"path/filepath"
)

// revealInFileManager 在 Linux 桌面上用文件管理器打开文件所在的目录。
// xdg-open 没有「选中某个文件」的通用写法，只能退而求其次打开目录。
func revealInFileManager(path string) error {
	return exec.Command("xdg-open", filepath.Dir(path)).Start()
}
