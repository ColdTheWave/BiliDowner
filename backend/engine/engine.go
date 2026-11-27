// Package engine 是自研的下载引擎，用来替代 Lux 的 downloader。
//
// 相比 Lux 的 downloader，它补齐了界面必需的三件事：实时进度回调、context 取消、
// 以及可续传的分片下载。解析部分仍然完全复用 Lux 的 extractors。
package engine

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/iawia002/lux/extractors"
	"github.com/iawia002/lux/utils"

	"bilidowner/backend/danmaku"
	"bilidowner/backend/merger"
	"bilidowner/backend/naming"
	"bilidowner/backend/netx"
)

// Phase 表示任务当前所处的阶段。
type Phase string

const (
	// PhaseResolving 正在解析清晰度，批量加入的条目会先经过这一步。
	PhaseResolving Phase = "resolving"
	// PhaseDownloading 正在下载分片。
	PhaseDownloading Phase = "downloading"
	// PhaseMerging 正在合并音视频。
	PhaseMerging Phase = "merging"
	// PhaseAssets 正在下载弹幕、字幕、封面等附属素材。
	PhaseAssets Phase = "assets"
	// PhaseDone 已完成。
	PhaseDone Phase = "done"
)

// Assets 描述随视频一起下载的附属素材，字段留空表示不下载对应素材。
type Assets struct {
	// DanmakuXML 是弹幕 XML 的地址，为空表示这个视频没有弹幕。
	DanmakuXML string
	// DanmakuASS 为真时把弹幕转换成 ASS 字幕。
	DanmakuASS bool
	// DanmakuRawXML 为真时额外原样保存一份弹幕 XML。
	DanmakuRawXML bool
	// DanmakuConfig 控制弹幕转 ASS 的版面，零值使用默认版面。
	DanmakuConfig danmaku.Config
	// SubtitleURL 是字幕地址，B 站返回的是 JSON，需要 SubtitleTransform 转成 SRT。
	SubtitleURL string
	// SubtitleTransform 把字幕 JSON 转成 SRT。
	SubtitleTransform func([]byte) ([]byte, error)
	// Cover 是封面原图地址。
	Cover string
	// NFO 不为空时按这些元数据生成同名 .nfo 刮削文件。
	NFO *NFO
}

// NFO 是生成刮削文件所需的元数据，字段留空则不写入对应标签。
type NFO struct {
	Title string
	Plot  string
	Up    string
	Date  string
	Bvid  string
	Cover string
}

// Outputs 决定下载完成后产出哪些媒体文件。
// 画面与音轨在 B 站 DASH 里是分开的两路，这里选的就是最终要哪几路：
// 有声视频=两路混流，无声视频=只要画面，两种音频=只要声音。
type Outputs struct {
	VideoSound  bool
	VideoSilent bool
	AudioAAC    bool
	AudioMP3    bool
}

// normalize 保证至少产出一种媒体文件。
// 全都没勾（例如只勾了封面）时按有声视频处理，否则这个任务没有任何产物。
func (o Outputs) normalize() Outputs {
	if !o.VideoSound && !o.VideoSilent && !o.AudioAAC && !o.AudioMP3 {
		return Outputs{VideoSound: true}
	}
	return o
}

// maxNameLength 是文件名长度上限。按「字符数」截断，中文一个字占 3 字节，
// 取 80 可以保证不超过 macOS 的 255 字节上限。
const maxNameLength = 80

// Progress 是一次进度上报。
type Progress struct {
	Phase      Phase   `json:"phase"`
	Percent    float64 `json:"percent"`
	Downloaded int64   `json:"downloaded"`
	Total      int64   `json:"total"`
	Speed      float64 `json:"speed"`
	ETA        int64   `json:"eta"`
	Message    string  `json:"message"`
}

// Naming 是生成输出文件名所需的额外信息。
// 模板里能取到多少变量，取决于这里填了多少。
type Naming struct {
	// Template 是命名模板，例如 "%index%-%title%-%quality%"；为空时直接用视频标题。
	Template string
	// Index 是批量下载时的序号，从 1 开始。
	Index int
	// Up / Date / Bvid 分别填充同名变量。
	Up   string
	Date string
	Bvid string
}

// Options 用于配置引擎。
type Options struct {
	// OutputDir 是最终文件的存放目录。
	OutputDir string
	// Threads 是单个任务内部的分片并发数。
	Threads int
	// RetryTimes 是单个分片的失败重试次数。
	RetryTimes int
	Client     *netx.Client
	Merger     merger.Merger
	// Assets 是随视频一起下载的附属素材。
	Assets Assets
	// Folder 是这条下载后放进哪个目录（合集名 / 多 P 视频标题 / 课程名）。
	// 为空表示这条自己一个目录，目录名用命名规则渲染出来的名字。
	Folder string
	// Outputs 决定产出哪些媒体文件，零值按有声视频处理。
	Outputs Outputs
	// Naming 控制输出文件名的生成方式。
	Naming     Naming
	OnProgress func(Progress)
}

// Engine 负责下载并合并单个视频。
type Engine struct {
	opt Options
}

// New 创建引擎并补齐默认值。
func New(opt Options) *Engine {
	if opt.Threads <= 0 {
		opt.Threads = 3
	}
	if opt.RetryTimes <= 0 {
		opt.RetryTimes = 5
	}
	return &Engine{opt: opt}
}

// Download 下载 data 中指定的清晰度，返回主产物文件路径。
// streamID 为空时自动选择清晰度最高的流。
func (e *Engine) Download(
	ctx context.Context, data *extractors.Data, streamID string,
) (string, error) {
	stream, err := pickStream(data, streamID)
	if err != nil {
		return "", err
	}

	outputs := e.opt.Outputs.normalize()
	title := e.outputName(data, stream)

	// 每条自己一个目录，素材跟着落在同一个目录里。
	// 合集是多级的「大合集/子合集/单集」，多 P 和课程是一级容器名加条目名；
	// 单独一条没有容器，就用命名规则渲染出来的名字当目录名。
	dir := e.opt.Folder
	if dir == "" {
		dir = title
	}
	outputDir := filepath.Join(e.opt.OutputDir, folderPath(dir))
	if err := os.MkdirAll(outputDir, 0o755); err != nil {
		return "", err
	}
	base := filepath.Join(outputDir, title)

	plan := planParts(stream, outputs)
	primary := primaryOutput(base, plan, outputs)
	if _, exists, err := utils.FileSize(primary); err != nil {
		return "", err
	} else if exists {
		e.report(Progress{Phase: PhaseDone, Percent: 100, Message: "文件已存在，已跳过"})
		return primary, nil
	}

	parts := make([]string, len(plan.stream.Parts))
	for i, part := range plan.stream.Parts {
		parts[i] = fmt.Sprintf("%s[%d].%s", base, i, part.Ext)
	}

	if err := e.downloadParts(ctx, plan.stream, parts, data.URL); err != nil {
		return "", err
	}

	// 产出：产出全部成功后才清理分片，失败时保留分片以便续传或手动混流兜底。
	produced, err := e.produce(ctx, plan, parts, base, outputs)
	if err != nil {
		return "", err
	}
	for _, part := range parts {
		os.Remove(part) // nolint
	}

	primary = produced[0]
	if err := e.downloadAssets(ctx, primary); err != nil {
		// 素材失败不影响已经下载好的视频，只在完成信息里提示。
		e.report(Progress{
			Phase: PhaseDone, Percent: 100, Total: plan.stream.Size,
			Message: "视频已下载，" + err.Error(),
		})
		return primary, nil
	}

	e.report(Progress{
		Phase: PhaseDone, Percent: 100, Total: plan.stream.Size, Message: "下载完成",
	})
	return primary, nil
}

// partsPlan 描述这次任务要下载哪些分片，以及文件列表里画面与音轨的分界。
type partsPlan struct {
	// stream 是裁剪过的流，只含这次真正要下载的分片。
	stream *extractors.Stream
	// videoCount 是前多少个分片属于画面，其余属于音轨。
	videoCount int
	// audioCount 是音轨分片个数，0 表示这一路没有独立音轨。
	audioCount int
}

// planParts 按勾选的产出挑出要下载的分片。
// 只要音频时就不下画面分片，反过来同理，避免白白下一路用不上的数据。
func planParts(stream *extractors.Stream, outputs Outputs) partsPlan {
	var video, audio []*extractors.Part
	for _, part := range stream.Parts {
		if part.Audio {
			audio = append(audio, part)
		} else {
			video = append(video, part)
		}
	}

	needVideo := outputs.VideoSound || outputs.VideoSilent
	needAudio := outputs.VideoSound || outputs.AudioAAC || outputs.AudioMP3

	picked := *stream
	picked.Parts = nil
	if needVideo {
		picked.Parts = append(picked.Parts, video...)
	}
	if needAudio {
		picked.Parts = append(picked.Parts, audio...)
	}
	picked.Size = 0
	for _, part := range picked.Parts {
		picked.Size += part.Size
	}

	plan := partsPlan{stream: &picked, videoCount: 0, audioCount: 0}
	if needVideo {
		plan.videoCount = len(video)
	}
	if needAudio {
		plan.audioCount = len(audio)
	}
	return plan
}

// primaryOutput 是这次下载的主文件，用来判断是否已存在，也是回给界面的路径。
// 优先画面，其次音频。
func primaryOutput(base string, plan partsPlan, outputs Outputs) string {
	switch {
	case outputs.VideoSound, outputs.VideoSilent:
		return base + "." + plan.stream.Ext
	case outputs.AudioMP3:
		return base + ".mp3"
	default:
		return base + "." + audioExt(plan)
	}
}

// audioExt 是音轨产出的扩展名。音频不重新编码，所以直接沿用分片自己的容器。
func audioExt(plan partsPlan) string {
	if plan.audioCount == 0 {
		return "m4a"
	}
	return plan.stream.Parts[plan.videoCount].Ext
}

// produce 按勾选的产出把下载好的分片做成最终文件，返回产物路径，第一个是主文件。
func (e *Engine) produce(
	ctx context.Context, plan partsPlan, files []string, base string, outputs Outputs,
) ([]string, error) {
	videoFiles := files[:plan.videoCount]
	audioFiles := files[plan.videoCount:]

	var produced []string
	switch {
	case outputs.VideoSound:
		path, err := e.writeVideo(ctx, plan, videoFiles, audioFiles, base, false)
		if err != nil {
			return nil, err
		}
		produced = append(produced, path)
	case outputs.VideoSilent:
		path, err := e.writeVideo(ctx, plan, videoFiles, audioFiles, base, true)
		if err != nil {
			return nil, err
		}
		produced = append(produced, path)
	}

	if outputs.AudioAAC {
		path := base + "." + audioExt(plan)
		if err := e.mux(ctx, plan, audioFiles, path, "正在导出音频…"); err != nil {
			return nil, err
		}
		produced = append(produced, path)
	}
	if outputs.AudioMP3 {
		path := base + ".mp3"
		e.report(Progress{Phase: PhaseMerging, Message: "正在转换 mp3…"})
		if err := e.encodeMP3(ctx, audioFiles, path); err != nil {
			return nil, err
		}
		produced = append(produced, path)
	}
	return produced, nil
}

// writeVideo 产出画面文件。
// dropAudio 为真表示要的是无声视频；没有独立音轨的流（非 DASH）无所谓丢不丢，
// 这时沿用原来的合并逻辑：多分片拼接、必要时转封装，能直接改名就改名。
func (e *Engine) writeVideo(
	ctx context.Context, plan partsPlan, videoFiles, audioFiles []string,
	base string, dropAudio bool,
) (string, error) {
	output := base + "." + plan.stream.Ext

	switch {
	case len(audioFiles) > 0 && !dropAudio:
		return output, e.mux(ctx, plan, append(videoFiles, audioFiles...), output, "正在合并音视频…")
	case len(audioFiles) > 0:
		// DASH 的画面分片本身就能直接装进 mp4，单独混一路即可得到无声视频
		return output, e.mux(ctx, plan, videoFiles, output, "正在写入无声视频…")
	}

	switch {
	case len(videoFiles) > 1:
		return output, e.concat(ctx, plan, videoFiles, output, "正在拼接分片…")
	case !strings.EqualFold(plan.stream.Parts[0].Ext, plan.stream.Ext):
		// 单个分片但需要转封装，例如 ts 转 mp4。
		return output, e.mux(ctx, plan, videoFiles, output, "正在转换封装…")
	default:
		return output, os.Rename(videoFiles[0], output)
	}
}

// mux 调用合并实现混流，并把合并进度转成界面进度。
func (e *Engine) mux(
	ctx context.Context, plan partsPlan, inputs []string, output, message string,
) error {
	e.report(Progress{Phase: PhaseMerging, Total: plan.stream.Size, Message: message})
	return e.opt.Merger.Mux(ctx, inputs, output, plan.stream.Size, e.mergeProgress(message))
}

// concat 调用合并实现拼接分片。
func (e *Engine) concat(
	ctx context.Context, plan partsPlan, inputs []string, output, message string,
) error {
	e.report(Progress{Phase: PhaseMerging, Total: plan.stream.Size, Message: message})
	return e.opt.Merger.Concat(ctx, inputs, output, plan.stream.Size, e.mergeProgress(message))
}

func (e *Engine) mergeProgress(message string) func(merger.Progress) {
	return func(p merger.Progress) {
		e.report(Progress{
			Phase: PhaseMerging, Percent: p.Percent, Message: message,
		})
	}
}

// encodeMP3 把音轨转成 mp3。
// mp3 编码是可选能力，合并实现不支持时给一句能看懂的提示，而不是静默产出不了文件。
func (e *Engine) encodeMP3(ctx context.Context, inputs []string, output string) error {
	encoder, ok := e.opt.Merger.(interface {
		EncodeMP3(ctx context.Context, input, output string) error
	})
	if !ok {
		return errors.New("当前的合并实现不支持转 mp3")
	}
	if len(inputs) == 0 {
		return errors.New("这个视频没有独立音轨，无法转 mp3")
	}
	return encoder.EncodeMP3(ctx, inputs[0], output)
}

/* ---------- 文件命名 ---------- */

// outputName 生成输出文件名的主体部分（不含扩展名）。
// 优先级：命名模板 > 视频标题。
func (e *Engine) outputName(data *extractors.Data, stream *extractors.Stream) string {
	spec := e.opt.Naming

	var name string
	if spec.Template != "" {
		name = naming.Clean(naming.Render(spec.Template, naming.Context{
			Title:   data.Title,
			Quality: qualityName(stream),
			Codec:   codecName(stream),
			Audio:   stream.Audio,
			Up:      spec.Up,
			Date:    spec.Date,
			Today:   time.Now().Format("2006-01-02"),
			Bvid:    spec.Bvid,
			Index:   spec.Index,
		}))
	}
	if name == "" {
		name = data.Title
	}

	name = utils.FileName(name, "", maxNameLength)
	if name == "" {
		name = "video"
	}
	return name
}

// folderPath 把「大合集/子合集/单集」这样的目录层级收拾成安全路径。
// 逐级清洗而不是整体清洗：分隔符是 /，而标题里的斜杠会被清理掉，
// 整体过一遍的话层级就全糊成一层了。
func folderPath(name string) string {
	var parts []string
	for _, segment := range strings.Split(name, "/") {
		segment = utils.FileName(naming.Clean(segment), "", maxNameLength)
		if segment != "" {
			parts = append(parts, segment)
		}
	}
	if len(parts) == 0 {
		return "video"
	}
	return filepath.Join(parts...)
}

// codecName 从画质描述里识别编码类型。
// B 站把编码拼在清晰度后面，例如「高清 1080P avc1.64001F」。
func codecName(stream *extractors.Stream) string {
	switch quality := stream.Quality; {
	case strings.Contains(quality, "avc1"), strings.Contains(quality, "avc3"):
		return "AVC"
	case strings.Contains(quality, "hev1"), strings.Contains(quality, "hvc1"):
		return "HEVC"
	case strings.Contains(quality, "av01"):
		return "AV1"
	default:
		return ""
	}
}

// qualityName 去掉画质描述尾部的编码串，只保留清晰度本身。
func qualityName(stream *extractors.Stream) string {
	quality := stream.Quality
	if codecName(stream) != "" {
		if idx := strings.LastIndex(quality, " "); idx > 0 {
			quality = quality[:idx]
		}
	}
	return strings.TrimSpace(quality)
}

/* ---------- 附属素材 ---------- */

// bilibiliReferer 是请求 B 站资源时统一使用的来源页。
const bilibiliReferer = "https://www.bilibili.com"

// downloadAssets 下载弹幕、字幕、封面。返回的错误只说明哪些素材失败，不影响视频。
func (e *Engine) downloadAssets(ctx context.Context, output string) error {
	assets := e.opt.Assets
	// 素材与视频同目录同名，播放器可以直接按文件名自动加载弹幕与字幕。
	base := strings.TrimSuffix(output, filepath.Ext(output))

	var failures []string
	if assets.DanmakuXML != "" && (assets.DanmakuASS || assets.DanmakuRawXML) {
		e.report(Progress{Phase: PhaseAssets, Message: "正在下载弹幕…"})
		if err := e.downloadDanmaku(ctx, base, assets); err != nil {
			failures = append(failures, "弹幕")
		}
	}
	if assets.SubtitleURL != "" {
		e.report(Progress{Phase: PhaseAssets, Message: "正在下载字幕…"})
		if err := e.downloadSubtitle(ctx, base, assets); err != nil {
			failures = append(failures, "字幕")
		}
	}
	if assets.Cover != "" {
		e.report(Progress{Phase: PhaseAssets, Message: "正在下载封面…"})
		if err := e.downloadCover(ctx, base, assets.Cover); err != nil {
			failures = append(failures, "封面")
		}
	}
	if assets.NFO != nil {
		e.report(Progress{Phase: PhaseAssets, Message: "正在生成刮削文件…"})
		if err := writeNFO(base+".nfo", *assets.NFO); err != nil {
			failures = append(failures, "NFO")
		}
	}

	if len(failures) > 0 {
		return fmt.Errorf("部分素材下载失败：%s", strings.Join(failures, "、"))
	}
	return nil
}

// downloadDanmaku 下载弹幕，按勾选产出 ASS 字幕和/或原始 XML。
func (e *Engine) downloadDanmaku(ctx context.Context, base string, assets Assets) error {
	body, err := e.opt.Client.GetBytes(ctx, assets.DanmakuXML, bilibiliReferer)
	if err != nil {
		return err
	}

	if assets.DanmakuRawXML {
		if err := os.WriteFile(base+".xml", body, 0o644); err != nil {
			return err
		}
	}
	if !assets.DanmakuASS {
		return nil
	}

	config := assets.DanmakuConfig
	config.Title = filepath.Base(base)
	ass, err := danmaku.Convert(body, config)
	if err != nil {
		return err
	}
	return os.WriteFile(base+".ass", ass, 0o644)
}

// nfoDocument 是刮削文件的 XML 结构，字段名对应 Kodi / Emby 认的那套 movie 标签。
type nfoDocument struct {
	XMLName   xml.Name    `xml:"movie"`
	Title     string      `xml:"title,omitempty"`
	Plot      string      `xml:"plot,omitempty"`
	Studio    string      `xml:"studio,omitempty"`
	Premiered string      `xml:"premiered,omitempty"`
	UniqueID  nfoUniqueID `xml:"uniqueid"`
	Thumb     string      `xml:"thumb,omitempty"`
}

type nfoUniqueID struct {
	Type  string `xml:"type,attr"`
	Value string `xml:",chardata"`
}

// writeNFO 生成媒体库用的刮削文件，文件名与视频同名。
func writeNFO(path string, meta NFO) error {
	doc := nfoDocument{
		Title:     meta.Title,
		Plot:      meta.Plot,
		Studio:    meta.Up,
		Premiered: meta.Date,
		UniqueID:  nfoUniqueID{Type: "bilibili", Value: meta.Bvid},
		Thumb:     meta.Cover,
	}
	body, err := xml.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append([]byte(xml.Header), body...), 0o644)
}

// downloadSubtitle 下载字幕并在需要时转成 SRT。
// 文件名与视频同名，播放器可以直接自动加载。
func (e *Engine) downloadSubtitle(ctx context.Context, base string, assets Assets) error {
	body, err := e.opt.Client.GetBytes(ctx, assets.SubtitleURL, bilibiliReferer)
	if err != nil {
		return err
	}
	if assets.SubtitleTransform != nil {
		if body, err = assets.SubtitleTransform(body); err != nil {
			return err
		}
	}
	return os.WriteFile(base+".srt", body, 0o644)
}

// downloadCover 下载封面原图，扩展名按响应类型推断。
// 文件名与视频同名（只差扩展名），不额外加后缀。
func (e *Engine) downloadCover(ctx context.Context, base, coverURL string) error {
	res, err := e.opt.Client.Do(ctx, http.MethodGet, coverURL, bilibiliReferer, nil)
	if err != nil {
		return err
	}
	defer res.Body.Close() // nolint

	ext := "jpg"
	switch contentType := res.Header.Get("Content-Type"); {
	case strings.Contains(contentType, "png"):
		ext = "png"
	case strings.Contains(contentType, "webp"):
		ext = "webp"
	}

	file, err := os.Create(fmt.Sprintf("%s.%s", base, ext))
	if err != nil {
		return err
	}
	defer file.Close() // nolint

	_, err = io.Copy(file, res.Body)
	return err
}

// downloadParts 并发下载全部待合并分片。
func (e *Engine) downloadParts(
	ctx context.Context, stream *extractors.Stream, paths []string, referer string,
) error {
	started := time.Now()
	var downloaded int64
	var mu sync.Mutex
	var lastReport time.Time

	add := func(n int64) {
		current := atomic.AddInt64(&downloaded, n)

		mu.Lock()
		now := time.Now()
		if now.Sub(lastReport) < 200*time.Millisecond {
			mu.Unlock()
			return
		}
		lastReport = now
		mu.Unlock()

		progress := Progress{
			Phase: PhaseDownloading, Downloaded: current, Total: stream.Size,
		}
		if elapsed := now.Sub(started).Seconds(); elapsed > 0 {
			progress.Speed = float64(current) / elapsed
		}
		if stream.Size > 0 {
			progress.Percent = float64(current) / float64(stream.Size) * 100
		}
		if progress.Speed > 0 && stream.Size > current {
			progress.ETA = int64(float64(stream.Size-current) / progress.Speed)
		}
		e.report(progress)
	}

	if len(paths) == 1 {
		return e.downloadPart(ctx, stream.Parts[0], referer, paths[0], add)
	}

	parent := ctx
	ctx, cancel := context.WithCancel(parent)
	defer cancel()

	sem := make(chan struct{}, e.opt.Threads)
	errCh := make(chan error, len(paths))
	var wg sync.WaitGroup
	for i, part := range stream.Parts {
		wg.Add(1)
		go func(index int, part *extractors.Part) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			if err := e.downloadPart(ctx, part, referer, paths[index], add); err != nil {
				errCh <- err
				cancel()
			}
		}(i, part)
	}
	wg.Wait()
	close(errCh)

	if err, ok := <-errCh; ok {
		return err
	}
	return parent.Err()
}

// downloadPart 下载单个分片，支持断点续传与失败重试。
func (e *Engine) downloadPart(
	ctx context.Context, part *extractors.Part, referer, path string, add func(int64),
) error {
	// 已经下载完整的分片直接跳过。
	if size, exists, err := utils.FileSize(path); err != nil {
		return err
	} else if exists && (part.Size <= 0 || size == part.Size) {
		add(size)
		return nil
	}

	tmpPath := path + ".download"
	var offset int64
	if size, exists, err := utils.FileSize(tmpPath); err != nil {
		return err
	} else if exists {
		offset = size
	}

	flags := os.O_CREATE | os.O_WRONLY
	if offset > 0 {
		flags |= os.O_APPEND
	} else {
		flags |= os.O_TRUNC
	}
	file, err := os.OpenFile(tmpPath, flags, 0o644)
	if err != nil {
		return err
	}
	// macOS 允许在文件打开期间重命名，因此这里不做显式 Close。
	defer file.Close() // nolint
	if offset > 0 {
		add(offset)
	}

	var lastErr error
	for attempt := 0; attempt < e.opt.RetryTimes; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}

		headers := map[string]string{}
		if offset > 0 {
			headers["Range"] = fmt.Sprintf("bytes=%d-", offset)
		}

		res, err := e.opt.Client.Do(ctx, http.MethodGet, part.URL, referer, headers)
		if err != nil {
			lastErr = err
		} else {
			written, copyErr := io.Copy(&progressWriter{w: file, add: add}, res.Body)
			res.Body.Close() // nolint
			offset += written
			if copyErr == nil {
				return os.Rename(tmpPath, path)
			}
			lastErr = copyErr
		}

		if err := ctx.Err(); err != nil {
			return err
		}
		// 退避一下再重试：同一个地址连着敲只会让风控更严，
		// 顺便用可取消的等待，取消任务时不用干等这一秒
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(attempt+1) * time.Second):
		}
	}
	return fmt.Errorf("分片下载失败（%s）：%w", filepath.Base(path), lastErr)
}

// progressWriter 在写入的同时上报已写入的字节数。
type progressWriter struct {
	w   io.Writer
	add func(int64)
}

func (p *progressWriter) Write(b []byte) (int, error) {
	n, err := p.w.Write(b)
	if n > 0 {
		p.add(int64(n))
	}
	return n, err
}

func (e *Engine) report(progress Progress) {
	if e.opt.OnProgress != nil {
		e.opt.OnProgress(progress)
	}
}

// pickStream 选择要下载的流，未指定时取清晰度最高的那个。
func pickStream(data *extractors.Data, streamID string) (*extractors.Stream, error) {
	if len(data.Streams) == 0 {
		return nil, errors.New("没有可用的视频流")
	}
	if streamID != "" {
		stream, ok := data.Streams[streamID]
		if !ok {
			return nil, fmt.Errorf("不存在的清晰度：%s", streamID)
		}
		return stream, nil
	}

	ids := SortStreams(data.Streams)
	return data.Streams[ids[0]], nil
}

// SortStreams 返回按清晰度从高到低排序后的流 ID。
func SortStreams(streams map[string]*extractors.Stream) []string {
	ids := make([]string, 0, len(streams))
	for id := range streams {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		return qualityRank(ids[i]) > qualityRank(ids[j])
	})
	return ids
}

// qualityRank 从形如 "80-12" 的流 ID 中取出清晰度数值。
func qualityRank(id string) int {
	prefix := id
	if idx := strings.IndexAny(id, "-_"); idx > 0 {
		prefix = id[:idx]
	}
	rank, err := strconv.Atoi(prefix)
	if err != nil {
		return 0
	}
	return rank
}
