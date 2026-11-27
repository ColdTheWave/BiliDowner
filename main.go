package main

import (
	"embed"
	"fmt"
	"os"
	"path/filepath"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/mac"
)

//go:embed all:frontend/src
var assets embed.FS

func main() {
	// 必须在 NewApp() 之前释放：service.New() 初始化时就会去找 ffmpeg
	useBundledFFmpeg()

	app := NewApp()

	err := wails.Run(&options.App{
		Title:  "Bilidowner",
		Width:  1020,
		Height: 672,
		// 固定尺寸：布局是按这个比例排的，允许缩放会让设置页的控件行拉得很长
		DisableResize: true,
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		BackgroundColour: &options.RGBA{R: 15, G: 15, B: 18, A: 1},
		OnStartup:        app.startup,
		OnDomReady:       app.domReady,
		OnBeforeClose:    app.beforeClose,
		OnShutdown:       app.shutdown,
		Bind: []interface{}{
			app,
			app.service,
		},
		Mac: &mac.Options{
			TitleBar: mac.TitleBarHiddenInset(),
			About: &mac.AboutInfo{
				Title:   "Bilidowner",
				Message: "基于 Lux 解析内核的哔哩哔哩视频下载器",
			},
		},
	})

	if err != nil {
		println("Error:", err.Error())
	}
}

// useBundledFFmpeg 把内置的 ffmpeg 释放到缓存目录，并让后面的查找直接命中它。
// 释放失败就什么都不做，让 service 按老规矩去 PATH 和工作目录里找。
func useBundledFFmpeg() {
	path, err := extractFFmpeg(bundledFFmpeg)
	if err != nil {
		return
	}
	_ = os.Setenv("BILIDOWNER_FFMPEG", path)
}

// extractFFmpeg 把内置的 ffmpeg 写到缓存目录并补上可执行权限。
func extractFFmpeg(data []byte) (string, error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return extractFFmpegTo(filepath.Join(dir, "bilidowner"), data)
}

// extractFFmpegTo 是释放逻辑本身，目录由调用方给，测试里可以换成临时目录。
// 文件名带上内容长度：换一版 ffmpeg 长度就变了，自然落到新文件上，
// 不用额外记录版本号，也不用担心新版本被旧文件挡住。
func extractFFmpegTo(dir string, data []byte) (string, error) {
	if len(data) == 0 {
		return "", fmt.Errorf("没有内置 ffmpeg")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}

	// 文件名带上平台后缀：Windows 少一个 .exe 就没法执行
	path := filepath.Join(dir, fmt.Sprintf("ffmpeg-%d%s", len(data), ffmpegExeSuffix))
	if info, err := os.Stat(path); err == nil && info.Size() == int64(len(data)) {
		return path, nil // 之前已经释放过，直接用
	}
	if err := os.WriteFile(path, data, 0o755); err != nil {
		return "", err
	}
	return path, nil
}
