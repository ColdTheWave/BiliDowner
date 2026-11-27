// Package naming 按用户配置的模板生成输出文件名。
//
// 模板用 %变量% 占位，例如 "%index%-%title%-%quality%"。变量名不区分大小写，
// 未知变量原样保留，方便用户一眼看出自己写错了。
package naming

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// DefaultTemplate 是默认命名模板，直接使用视频标题。
const DefaultTemplate = "%title%"

// Context 是渲染模板时可用的取值。
type Context struct {
	Title   string // 视频标题
	Quality string // 清晰度，例如「高清 1080P」
	Codec   string // 编码，例如 HEVC
	Audio   string // 音质，例如「Hi-Res 无损」
	Up      string // UP 主昵称
	Date    string // 发布日期，格式 2006-01-02
	Today   string // 下载日期（今天），格式 2006-01-02
	Bvid    string // BV 号
	Index   int    // 批量下载时的序号，从 1 开始
}

// placeholder 匹配 %name% 与 %name:参数% 两种写法。
var placeholder = regexp.MustCompile(`%([a-zA-Z]+)(?::([^%]*))?%`)

// maxIndexWidth 限制序号补位宽度的上限，避免用户写出 %index:999% 这种离谱值。
const maxIndexWidth = 10

// Render 把模板里的占位符替换成实际取值。
func Render(template string, context Context) string {
	return placeholder.ReplaceAllStringFunc(template, func(token string) string {
		groups := placeholder.FindStringSubmatch(token)
		name := strings.ToLower(groups[1])

		switch name {
		case "title":
			return context.Title
		case "quality":
			return context.Quality
		case "codec":
			return context.Codec
		case "audio":
			return context.Audio
		case "up":
			return context.Up
		case "date":
			return context.Date
		case "today":
			return context.Today
		case "bvid":
			return context.Bvid
		case "index":
			return formatIndex(context.Index, groups[2])
		default:
			return token
		}
	})
}

// formatIndex 按最小位数补零：序号 7 配 %index:3% 得到 007。
func formatIndex(index int, width string) string {
	if index <= 0 {
		return ""
	}
	if width == "" {
		return strconv.Itoa(index)
	}

	size, err := strconv.Atoi(width)
	if err != nil || size <= 0 || size > maxIndexWidth {
		return strconv.Itoa(index)
	}
	return fmt.Sprintf("%0*d", size, index)
}

// illegalChars 是文件名里不能出现的字符。
// macOS 上只有 / 和 : 真的有问题，这里顺手把 Windows 的也挡掉，
// 免得文件拷到 Windows 上打不开。
var illegalChars = strings.NewReplacer(
	"\\", " ", "/", " ", ":", " ", "*", " ", "?", " ",
	"\"", " ", "<", " ", ">", " ", "|", " ",
)

// Clean 把渲染结果整理成可以直接当文件名用的字符串：
// 替换非法字符、合并连续空白（换行与制表符也当作空白）、
// 去掉剩余的控制字符与首尾的空白和点号。
func Clean(name string) string {
	name = illegalChars.Replace(name)
	name = strings.Join(strings.Fields(name), " ")
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, name)
	return strings.Trim(name, " .")
}
