package service

import "os/exec"

// revealInFileManager 在访达里定位文件。-R 表示展开父目录并选中它。
func revealInFileManager(path string) error {
	return exec.Command("open", "-R", path).Start()
}
