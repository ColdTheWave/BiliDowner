package service

import "os/exec"

// revealInFileManager 在资源管理器里定位文件。
//
// /select, 后面直接跟路径，中间不能有空格；路径带空格时由 exec 负责加引号。
// explorer 的返回值不可靠（成功也常返回 1），所以只 Start 不等它结束。
func revealInFileManager(path string) error {
	return exec.Command("explorer", "/select,"+path).Start()
}
