# Bilidowner

基于 [Lux](https://github.com/iawia002/lux) 解析内核的哔哩哔哩视频下载器，桌面端使用 Wails + Go 实现。

粘贴链接即可解析，勾选想要的内容，加入队列后自动下载，最后由 ffmpeg 混流成片。解析层复用 Lux 的 extractors（源码内置并做了少量补丁），下载引擎、合并、弹幕/字幕/封面产出以及界面均由本项目实现。

> **声明**
>
> - 本应用由 AI 辅助生成。
> - 界面与交互设计致敬 王子周棋洛 的 BiliDown。

## 功能特性

**解析与批量添加**

- 支持单视频、分 P、番剧、课程、UP 主空间、合集、系列、收藏夹
- 可一次解析整份内容（整季番剧/课程、整个合集），勾选后统一加入待下载
- 批量入队只读取标题、封面等基础信息，真正开始下载时才逐条解析清晰度，尽量避免触发风控
- 扫码登录后可获取 UP 主的完整投稿列表，以及自己的收藏夹

**下载**

- 分片并发下载，支持 Range 断点续传与失败重试
- 同时最多运行 3 个下载任务，单任务内部并发数可调（1–8）
- 实时展示进度、速度与剩余时间，支持单条取消、删除以及批量下载
- 待下载队列落盘保存，重启应用后自动恢复；下载历史存入 SQLite，重启后仍在
- 目标文件已存在时自动跳过

**产出内容**

- 媒体：有声视频、无声视频、音频（aac 直接导出，mp3 重新编码）
- 素材：封面原图、NFO 刮削文件、XML 弹幕、ASS 弹幕、SRT 字幕
- 命名模板，可用变量：`%title%` `%up%` `%bvid%` `%quality%` `%codec%` `%audio%` `%date%` `%today%` `%index%` `%index:3%`（序号补零）
- 合集、多 P 视频与课程会自动按容器分目录存放

**画质与网络**

- 画质上限：8K、杜比视界、HDR 真彩、4K、1080P 60 帧、1080P 高码率等
- 音质：Hi-Res 无损、杜比全景声、192K / 132K / 64K
- 编码偏好：AVC (H.264)、HEVC (H.265)、AV1
- 支持 HTTP / SOCKS5 代理，保存后立即生效
- 内置常规浏览器 UA、翻页间隔与并发限制，尽量避开 412 风控

**工具箱**

- BV ↔ av 互转，支持直接粘贴视频链接
- 分离音频（m4a / aac 流拷贝，不损失音质；mp3 重新编码）或分离视频轨
- 合并本地视频与音频，流拷贝不重新编码

**其他**

- 浅色 / 深色主题
- 内置 ffmpeg，发布包开箱即用，无需额外安装

## 技术栈

| 组件 | 说明 |
| --- | --- |
| 运行时 | Go 1.26+，[Wails](https://wails.io) v2.16 |
| 解析 | [Lux](https://github.com/iawia002/lux) v0.24.1，源码内置在 `lux-0.24.1/`，通过 `go.mod` 的 `replace` 引用，并为收藏夹、wbi 签名等做了补丁 |
| 下载引擎 | 自研实现：分片并发、断点续传、context 取消、实时进度回调 |
| 合并 | ffmpeg（`-c copy` 流拷贝），通过 `-progress` 解析进度 |
| 历史存储 | [`modernc.org/sqlite`](https://modernc.org/sqlite)，纯 Go 实现，不需要 CGO |
| 前端 | 原生 HTML / CSS / JavaScript，无构建步骤，直接嵌入二进制 |

## 目录结构

```text
.
├── main.go                  # Wails 入口：窗口配置、内置 ffmpeg 释放
├── app.go                   # 应用生命周期
├── bundled_darwin.go        # macOS 版内置 ffmpeg 的嵌入声明
├── bundled_windows.go       # Windows 版内置 ffmpeg 的嵌入声明
├── bundled_others.go        # 其它平台：不内置，运行时从 PATH 查找
├── backend/
│   ├── bilibili/            # B 站接口：元数据、扫码登录、空间/合集/收藏夹、wbi 签名、BV 号转换
│   ├── engine/              # 下载引擎：分片、续传、进度、素材产出
│   ├── merger/              # ffmpeg 混流 / 拼接封装
│   ├── danmaku/             # 弹幕 XML 转 ASS
│   ├── naming/              # 命名模板渲染与文件名清洗
│   ├── netx/                # 带 context / Cookie / 代理的 HTTP 客户端
│   ├── service/             # 暴露给前端的接口层：解析、队列、设置、登录、工具箱
│   └── store/               # SQLite 下载历史
├── frontend/src/            # 界面资源，直接嵌入二进制
├── lux-0.24.1/              # 内置的 Lux 源码（打补丁后参与编译）
├── build/                   # Wails 打包资源（图标、平台配置）
└── bin/                     # 构建时嵌入的 ffmpeg（不入库，见下文）
```

## 下载安装

在 [Releases](../../releases) 页面下载对应平台的压缩包：

- `Bilidowner-macOS-arm64.zip`（Apple Silicon）
- `Bilidowner-Windows-x64.zip`

目前提供 macOS（Apple Silicon）与 Windows x64 构建。解压后直接运行即可，**发布包已内置 ffmpeg，无需另外安装**。

Releases 中同时提供单独的 `ffmpeg`（macOS）与 `ffmpeg.exe`（Windows）资产，供从源码构建时下载使用。

- macOS：如果系统提示「无法验证开发者」，右键点击应用选择「打开」，或在终端执行：

  ```bash
  xattr -dr com.apple.quarantine /path/to/bilidowner.app
  ```

- Windows：双击 `bilidowner.exe` 运行。

## 从源码构建

### 前置要求

- Go 1.26 或更高版本
- Wails CLI v2.16.0：

  ```bash
  go install github.com/wailsapp/wails/v2/cmd/wails@v2.16.0
  ```

  确保 `$(go env GOPATH)/bin` 已加入 `PATH`。
- ffmpeg 可执行文件（见下一节）
- 前端没有 npm 依赖，不需要 Node.js

### 准备 ffmpeg

ffmpeg 会在编译时通过 `go:embed` 打进二进制，缺少文件会直接编译失败。由于体积较大（macOS 约 45 MB，Windows 约 137 MB），**ffmpeg 二进制不纳入源码仓库**，而是作为单独的资产放在 [Releases](../../releases) 中。

最省事的方式是直接从 Releases 下载 `ffmpeg`（macOS）或 `ffmpeg.exe`（Windows），放入 `bin/` 即可。也可以使用下面的方式：

```bash
# macOS：从 Homebrew 复制（也可使用其它来源）
mkdir -p bin
cp "$(brew --prefix ffmpeg)/bin/ffmpeg" bin/ffmpeg
chmod +x bin/ffmpeg
```

```powershell
# Windows：把 ffmpeg.exe 放到 bin\ffmpeg.exe
mkdir bin
copy ffmpeg.exe bin\ffmpeg.exe
```

- Windows 版 ffmpeg 也可从 [gyan.dev](https://www.gyan.dev/ffmpeg/builds/) 或 [BtbN/FFmpeg-Builds](https://github.com/BtbN/FFmpeg-Builds/releases) 获取。
- Linux 没有内置 ffmpeg，编译不依赖 `bin/`，运行时从 `PATH` 查找 `ffmpeg`。

目录结构应为：

```text
bin/
├── ffmpeg        # macOS
└── ffmpeg.exe    # Windows
```

### 构建

```bash
wails build
```

产物位于 `build/bin/`：macOS 为 `bilidowner.app`，Windows 为 `bilidowner.exe`，ffmpeg 已内置在可执行文件中。

开发调试：

```bash
wails dev
```

如果没有安装 Wails CLI，也可以直接运行：

```bash
go run github.com/wailsapp/wails/v2/cmd/wails@v2.16.0 dev
```

### 测试

```bash
go test ./...
```

`main_test.go` 会实际执行内置的 ffmpeg 来验证打包结果，因此 macOS / Windows 上同样需要先准备好 `bin/ffmpeg`（或 `bin/ffmpeg.exe`）。Linux 没有内置 ffmpeg，相关测试会失败，属预期行为。

## 使用说明

1. 在「设置」页选择存储目录（默认 `~/Downloads`），按需调整画质、音质、编码、命名规则、并发数与重试次数。
2. 需要投稿列表、收藏夹或会员清晰度时，先在「设置 → 账号」扫码登录。
3. 在「解析」页粘贴视频链接、BV 号或 UP 主空间地址，点击「解析」，勾选要下载的条目后点击「添加」。
4. 在「下载列表 → 待下载」页点击「下载视频」批量开始，或单独操作某一条。
5. 下载完成后可在「已下载」页定位文件、查看历史。

## 配置与数据位置

| 平台 | 目录 |
| --- | --- |
| macOS | `~/Library/Application Support/bilidowner/` |
| Windows | `%AppData%\bilidowner\` |

- `preferences.json`：设置与登录凭证
- `queue.json`：待下载队列
- `history.db`：下载历史（SQLite）

> 登录 Cookie 目前以明文保存在 `preferences.json` 中（文件权限 600）。请勿把该文件分享给他人，也不要提交到仓库。

## 常见问题

**解析或下载时报 -412 / 触发风控**

B 站对短时间内的并发请求比较敏感。可以降低「并发数」、调大「重试次数」、扫码登录后再试，或稍等一段时间。

**构建时报 `pattern bin/ffmpeg: no matching files found`**

`go:embed` 找不到 ffmpeg。按「准备 ffmpeg」一节，从 [Releases](../../releases) 下载 `ffmpeg` / `ffmpeg.exe`（或使用其它来源）放到 `bin/` 下，macOS 还需确认可执行权限。

**设置页显示 ffmpeg 不可用**

确认 `bin/ffmpeg` 存在且能执行；从源码运行时若没有内置文件，会回落到 `PATH` 和可执行文件同目录查找。

**macOS 提示「无法验证开发者」**

发布包未签名、未公证。右键选择「打开」，或执行上文中的 `xattr` 命令。

**付费课程 / 大会员内容解析失败**

这类内容需要对应账号权限，登录且已购买/开通后才能解析和下载。

## 免责声明

本项目仅供个人学习与研究使用。请遵守哔哩哔哩用户协议及相关法律法规，不要用于商业用途或大规模抓取。下载内容的版权归原作者所有，请勿二次传播。

## 致谢

- [Lux](https://github.com/iawia002/lux)：解析内核
- [DownKyi](https://github.com/leiurayer/downkyi)：弹幕转 ASS 的算法参考
- [Wails](https://wails.io)：桌面应用框架
- [modernc.org/sqlite](https://modernc.org/sqlite)：纯 Go 的 SQLite 实现
- 王子周棋洛 的 BiliDown：本项目的界面与交互灵感来源

## Buy Me a Coffee

如果这个项目对你有帮助，欢迎扫码请作者喝杯咖啡。

<p align="center">
  <img src="./qr-code.jpg" alt="收款码" width="420">
</p>

## 许可证

本项目基于 [MIT License](LICENSE) 开源。

`lux-0.24.1/` 目录为 Lux 的源码副本，同样遵循其 MIT 许可证。
