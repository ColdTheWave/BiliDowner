package main

import _ "embed"

// bundledFFmpeg 是编进可执行文件里的 ffmpeg（Windows 版）。
// 整个应用分发出去就是一个 exe，用户不用另外去装 ffmpeg。
//
//go:embed bin/ffmpeg.exe
var bundledFFmpeg []byte

// ffmpegExeSuffix 是释放到磁盘时文件名要追加的后缀。
// Windows 只认扩展名，少了 .exe 释放出来也执行不了。
const ffmpegExeSuffix = ".exe"
