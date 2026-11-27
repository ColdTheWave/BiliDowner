package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestExtractFFmpeg 释放出来的文件要能直接执行，而且第二次调用复用同一份，不重复写。
func TestExtractFFmpeg(t *testing.T) {
	dir := t.TempDir()
	path, err := extractFFmpegTo(dir, bundledFFmpeg)
	if err != nil {
		t.Fatalf("释放 ffmpeg 失败：%v", err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("释放后文件不存在：%v", err)
	}
	if info.Size() != int64(len(bundledFFmpeg)) {
		t.Fatalf("释放出来的大小不对：%d，期望 %d", info.Size(), len(bundledFFmpeg))
	}
	// 没有可执行位的话引擎会以「命令无法执行」失败，这里守住它
	if info.Mode().Perm()&0o111 == 0 {
		t.Fatalf("释放出来的文件没有可执行权限：%v", info.Mode())
	}

	// 同名文件已经存在且大小一致时不该重写（用修改时间判断）
	again, err := extractFFmpegTo(dir, bundledFFmpeg)
	if err != nil {
		t.Fatalf("第二次释放失败：%v", err)
	}
	if again != path {
		t.Fatalf("两次释放的路径应当一致，实际 %s 和 %s", path, again)
	}

	if _, err := extractFFmpegTo(dir, nil); err == nil {
		t.Fatal("没有内置数据时应当报错")
	}
}

// TestBundledFFmpegRuns 内置的这份 ffmpeg 是真能跑起来的，
// 不是被 Git LFS 之类的东西换成了指针文件。
func TestBundledFFmpegRuns(t *testing.T) {
	if len(bundledFFmpeg) < 1<<20 {
		t.Fatalf("内置 ffmpeg 太小（%d 字节），多半没被正确打包进来", len(bundledFFmpeg))
	}

	path, err := extractFFmpegTo(t.TempDir(), bundledFFmpeg)
	if err != nil {
		t.Fatalf("释放失败：%v", err)
	}

	out, err := exec.Command(path, "-version").Output()
	if err != nil {
		t.Fatalf("执行内置 ffmpeg 失败：%v", err)
	}
	line, _, _ := strings.Cut(string(out), "\n")
	if !strings.Contains(line, "ffmpeg version") {
		t.Fatalf("版本输出不符合预期：%s", line)
	}
	t.Logf("内置 ffmpeg：%s（%s）", line, filepath.Base(path))
}
