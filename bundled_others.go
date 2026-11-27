//go:build !darwin && !windows

package main

// 其它平台没有内置 ffmpeg，启动时会回落到 PATH 与工作目录里去找。
var bundledFFmpeg []byte

const ffmpegExeSuffix = ""
