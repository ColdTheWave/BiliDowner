package main

import _ "embed"

// bundledFFmpeg 是编进可执行文件里的 ffmpeg（macOS 版）。
// 这样 .app 里只有一个二进制文件，不用在旁边再挂一个几十 MB 的 ffmpeg，
// 拷贝、签名、分发都只需要关心一个文件。
//
//go:embed bin/ffmpeg
var bundledFFmpeg []byte

// ffmpegExeSuffix 是释放到磁盘时文件名要追加的后缀，macOS 上不需要。
const ffmpegExeSuffix = ""
