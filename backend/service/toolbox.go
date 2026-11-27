package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"bilidowner/backend/bilibili"
	"bilidowner/backend/merger"
)

// toolTimeout 是音视频分离这类本地任务的上限。
const toolTimeout = 30 * time.Minute

// ConvertID 把 BV 号与 av 号互相转换，也可以直接传视频链接。
func (s *Service) ConvertID(input string) (string, error) {
	return bilibili.ConvertID(input)
}

// ToolResult 是工具执行的结果。
type ToolResult struct {
	OutputPath string `json:"outputPath"`
	Message    string `json:"message"`
}

// SelectFile 弹出系统文件选择框，kind 取 video 或 audio。
// 用户取消时返回空串。
func (s *Service) SelectFile(kind string) (string, error) {
	if s.ctx == nil {
		return "", errors.New("应用尚未就绪")
	}

	title := "选择视频文件"
	filters := []runtime.FileFilter{
		{DisplayName: "视频文件", Pattern: "*.mp4;*.mkv;*.flv;*.mov;*.m4v;*.webm;*.ts"},
	}
	if kind == "audio" {
		title = "选择音频文件"
		filters = []runtime.FileFilter{
			{DisplayName: "音频文件", Pattern: "*.m4a;*.mp3;*.aac;*.flac;*.wav;*.ec3;*.opus"},
		}
	}
	filters = append(filters, runtime.FileFilter{DisplayName: "全部文件", Pattern: "*.*"})

	return runtime.OpenFileDialog(s.ctx, runtime.OpenDialogOptions{
		Title:   title,
		Filters: filters,
	})
}

// audioFormats 是分离音频支持的输出格式，值是成功后的提示文案。
var audioFormats = map[string]string{
	"m4a": "已抽出音轨（m4a）",
	"aac": "已抽出音轨（aac）",
	"mp3": "已抽出音轨（mp3，重新编码）",
}

// ExtractAudio 从视频里抽出音轨，format 取 m4a / aac / mp3。
// m4a 与 aac 直接流拷贝，不损失音质；mp3 需要重新编码，会慢一些。
func (s *Service) ExtractAudio(input, format string) (*ToolResult, error) {
	format = strings.ToLower(strings.TrimSpace(format))
	action, ok := audioFormats[format]
	if !ok {
		return nil, fmt.Errorf("不支持的音频格式：%s", format)
	}
	return s.extractStream(input, true, "."+format, action)
}

// ExtractVideo 抽离视频轨（丢掉音轨），使用流拷贝不重新编码。
func (s *Service) ExtractVideo(input string) (*ToolResult, error) {
	return s.extractStream(input, false, filepath.Ext(input), "已抽离视频轨（仅保留画面）")
}

// MergeMedia 把一个视频文件与一个音频文件合并成一个文件，使用流拷贝不重新编码。
func (s *Service) MergeMedia(videoPath, audioPath string) (*ToolResult, error) {
	paths := []string{strings.TrimSpace(videoPath), strings.TrimSpace(audioPath)}
	for _, path := range paths {
		if path == "" {
			return nil, errors.New("请先选择视频文件和音频文件")
		}
		info, err := os.Stat(path)
		if err != nil {
			return nil, fmt.Errorf("读取文件失败：%w", err)
		}
		if info.IsDir() {
			return nil, errors.New("请选择文件而不是文件夹")
		}
	}

	// 输出放在视频文件旁边，已经存在时自动加序号
	output := availablePath(paths[0], "-merged", ".mp4")

	ctx, cancel := context.WithTimeout(s.baseContext(), toolTimeout)
	defer cancel()

	if err := s.merger.Mux(ctx, paths, output, 0, nil); err != nil {
		return nil, err
	}
	if _, err := os.Stat(output); err != nil {
		return nil, errors.New("合并没有产出文件，请确认两个文件里分别是视频轨和音频轨")
	}
	return &ToolResult{OutputPath: output, Message: "已合并"}, nil
}

// extractStream 抽出音轨或视频轨。
// extension 是输出文件的后缀，action 是成功后的提示文案。
func (s *Service) extractStream(input string, audio bool, extension, action string) (*ToolResult, error) {
	input = strings.TrimSpace(input)
	if input == "" {
		return nil, errors.New("请先选择要处理的文件")
	}
	info, err := os.Stat(input)
	if err != nil {
		return nil, fmt.Errorf("读取文件失败：%w", err)
	}
	if info.IsDir() {
		return nil, errors.New("请选择文件而不是文件夹")
	}

	ff, ok := s.merger.(*merger.FFmpeg)
	if !ok {
		return nil, errors.New("当前的合并实现不支持这个工具")
	}

	suffix := "-video"
	if audio {
		suffix = "-audio"
	}
	output := availablePath(input, suffix, extension)

	ctx, cancel := context.WithTimeout(s.baseContext(), toolTimeout)
	defer cancel()

	var reencoded bool
	if audio {
		reencoded, err = ff.ExtractAudio(ctx, input, output)
	} else {
		err = ff.ExtractVideo(ctx, input, output)
	}
	if err != nil {
		return nil, err
	}
	if reencoded {
		action += "（源音轨不是 AAC，已重新编码）"
	}

	// 抽不出轨道时 ffmpeg 会正常退出但不产出文件，这里补一次校验
	if _, statErr := os.Stat(output); statErr != nil {
		return nil, errors.New("这个文件里没有可抽取的轨道")
	}

	return &ToolResult{OutputPath: output, Message: action}, nil
}

// availablePath 在源文件旁边生成输出路径，已存在时追加序号避免覆盖。
func availablePath(input, suffix, extension string) string {
	dir := filepath.Dir(input)
	base := strings.TrimSuffix(filepath.Base(input), filepath.Ext(input))

	for attempt := 0; ; attempt++ {
		name := base + suffix + extension
		if attempt > 0 {
			name = fmt.Sprintf("%s%s-%d%s", base, suffix, attempt, extension)
		}
		path := filepath.Join(dir, name)
		if _, err := os.Stat(path); os.IsNotExist(err) {
			return path
		}
	}
}
