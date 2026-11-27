// Package merger 负责把下载好的分片合并成最终文件。
//
// 一期使用 ffmpeg 做流拷贝（-c copy），并通过 -progress pipe:1 解析实时进度。
// 这里没有直接复用 Lux 的 utils.MergeFilesWithSameExtension，原因是它在合并结束
// 后会无条件删除输入分片，一旦失败用户已经下载好的数据会一起丢失；同时它也无法
// 上报进度，大文件混流时界面只能干等。
package merger

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

// Progress 表示一次合并进度。Percent 依据输出体积估算，仅用于界面展示。
type Progress struct {
	Percent float64
}

// Merger 抽象合并实现，二期可整体替换为纯 Go 实现而不影响上层调用。
type Merger interface {
	// Mux 把视频、音频等互相独立的流混流成一个文件，对应 B 站的 DASH 分离流。
	Mux(ctx context.Context, inputs []string, output string, totalSize int64, onProgress func(Progress)) error
	// Concat 把同一格式的多个分片按顺序拼接成一个文件。
	Concat(ctx context.Context, parts []string, output string, totalSize int64, onProgress func(Progress)) error
}

// FFmpeg 是基于 ffmpeg 命令行的合并实现。
type FFmpeg struct {
	// Path 为 ffmpeg 可执行文件路径，为空时使用 PATH 中的 ffmpeg。
	Path string
}

// exe 返回实际使用的 ffmpeg 可执行文件。
func (f *FFmpeg) exe() string {
	if f.Path != "" {
		return f.Path
	}
	return "ffmpeg"
}

// Version 返回 ffmpeg 的版本号，顺带验证它能不能执行。
// 只取输出的第一行，例如「ffmpeg version 6.0 Copyright (c) 2000-2023 the FFmpeg developers」。
func (f *FFmpeg) Version(ctx context.Context) (string, error) {
	out, err := exec.CommandContext(ctx, f.exe(), "-version").Output()
	if err != nil {
		return "", fmt.Errorf("ffmpeg 不可用（%s）：%w", f.exe(), err)
	}
	line, _, _ := strings.Cut(string(out), "\n")
	return strings.TrimSpace(line), nil
}

// Mux 使用多输入流拷贝完成音视频混流。
func (f *FFmpeg) Mux(
	ctx context.Context, inputs []string, output string, totalSize int64, onProgress func(Progress),
) error {
	if len(inputs) == 0 {
		return fmt.Errorf("没有需要合并的输入文件")
	}
	args := baseArgs()
	for _, in := range inputs {
		args = append(args, "-i", in)
	}
	args = append(args, "-c", "copy", output)
	return f.run(ctx, args, totalSize, onProgress)
}

// Concat 使用 concat 分离器按顺序拼接分片。
func (f *FFmpeg) Concat(
	ctx context.Context, parts []string, output string, totalSize int64, onProgress func(Progress),
) error {
	if len(parts) == 0 {
		return fmt.Errorf("没有需要拼接的分片")
	}

	listFile, err := os.CreateTemp(filepath.Dir(output), "concat-*.txt")
	if err != nil {
		return err
	}
	defer os.Remove(listFile.Name()) // nolint
	for _, part := range parts {
		if _, err := fmt.Fprintf(listFile, "file '%s'\n", escapeConcatPath(part)); err != nil {
			listFile.Close() // nolint
			return err
		}
	}
	if err := listFile.Close(); err != nil {
		return err
	}

	args := baseArgs()
	args = append(args,
		"-f", "concat", "-safe", "0", "-i", listFile.Name(),
		"-c", "copy", "-bsf:a", "aac_adtstoasc", output,
	)
	return f.run(ctx, args, totalSize, onProgress)
}

// ExtractAudio 把音轨抽到独立文件，输出格式由扩展名决定：
//   - .mp3 没有流拷贝路径，直接用 libmp3lame 重编码；
//   - .aac 流拷贝成 ADTS；
//   - 其余（.m4a）流拷贝进 mp4 容器。
//
// 流拷贝不损失音质，但要求源音轨是 AAC；源是 FLAC、Opus 这类时拷贝会失败，
// 这时自动改成重编码兜底。返回值 reencoded 表示是否走了兜底，供界面如实提示。
func (f *FFmpeg) ExtractAudio(ctx context.Context, input, output string) (bool, error) {
	ext := strings.ToLower(filepath.Ext(output))

	if ext == ".mp3" {
		return false, f.run(ctx, append(baseArgs(), "-i", input, "-vn",
			"-c:a", "libmp3lame", "-q:a", "2", output), 0, nil)
	}

	copyArgs := append(baseArgs(), "-i", input, "-vn", "-c:a", "copy")
	if ext == ".aac" {
		copyArgs = append(copyArgs, "-f", "adts")
	}
	if err := f.run(ctx, append(copyArgs, output), 0, nil); err == nil {
		return false, nil
	}

	// 拷贝失败（源不是 AAC）时改成重编码。先清掉可能残留的半截文件，
	// 免得重编码也失败时留下一个看起来像成功的空壳。
	_ = os.Remove(output)
	encodeArgs := append(baseArgs(), "-i", input, "-vn", "-c:a", "aac", "-b:a", "192k")
	if ext == ".aac" {
		encodeArgs = append(encodeArgs, "-f", "adts")
	}
	return true, f.run(ctx, append(encodeArgs, output), 0, nil)
}

// ExtractVideo 抽离视频轨（丢掉音轨），使用流拷贝，不重新编码。
func (f *FFmpeg) ExtractVideo(ctx context.Context, input, output string) error {
	return f.run(ctx, append(baseArgs(), "-i", input, "-an", "-c:v", "copy", output), 0, nil)
}

// EncodeMP3 把输入里的音轨转成 mp3。
// 这是整个下载流程里唯一需要重新编码的产出：mp3 没有对应的流拷贝路径，
// 只能用 libmp3lame 重压一遍，所以它会明显比其他产出慢。
func (f *FFmpeg) EncodeMP3(ctx context.Context, input, output string) error {
	args := append(baseArgs(), "-i", input, "-vn", "-c:a", "libmp3lame", "-q:a", "2", output)
	return f.run(ctx, args, 0, nil)
}

// baseArgs 是共用参数：静默输出、只报错误，并把进度以 key=value 写到标准输出。
func baseArgs() []string {
	return []string{"-y", "-hide_banner", "-loglevel", "error", "-nostats", "-progress", "pipe:1"}
}

// escapeConcatPath 转义 concat 列表里的单引号。
func escapeConcatPath(path string) string {
	return strings.ReplaceAll(path, "'", `'\''`)
}

func (f *FFmpeg) run(
	ctx context.Context, args []string, totalSize int64, onProgress func(Progress),
) error {
	cmd := exec.CommandContext(ctx, f.exe(), args...)

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("无法启动 ffmpeg：%w", err)
	}

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		readProgress(stdout, totalSize, onProgress)
	}()

	err = cmd.Wait()
	wg.Wait()

	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("ffmpeg 合并失败：%w\n%s", err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

// readProgress 解析 ffmpeg -progress 的 key=value 输出。
func readProgress(r io.Reader, totalSize int64, onProgress func(Progress)) {
	if onProgress == nil {
		return
	}
	scanner := bufio.NewScanner(r)
	var current int64
	for scanner.Scan() {
		key, value, ok := strings.Cut(scanner.Text(), "=")
		if !ok {
			continue
		}
		switch key {
		case "total_size":
			if n, err := strconv.ParseInt(value, 10, 64); err == nil {
				current = n
			}
		case "progress":
			var p Progress
			if totalSize > 0 {
				p.Percent = math.Min(100, float64(current)/float64(totalSize)*100)
			}
			if value == "end" {
				p.Percent = 100
			}
			onProgress(p)
		}
	}
}
