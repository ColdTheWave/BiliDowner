// Package danmaku 把 B 站弹幕转换成 ASS 字幕。
//
// 算法参照 DownKyi 的 Danmaku2Ass：三种弹幕各有自己的运动方式，滚动弹幕横向飘过，
// 顶部与底部弹幕原地停留；同屏行位用一套「每行何时腾空」的碰撞表来分配。
package danmaku

import (
	"encoding/xml"
	"fmt"
	"strconv"
	"strings"
)

// 弹幕的显示方式。
const (
	styleNone   = "none"   // 高级弹幕、代码弹幕等，不转换
	styleScroll = "scroll" // 横向滚动
	styleTop    = "top"    // 顶部停留
	styleBottom = "bottom" // 底部停留
)

// defaultFontSize 是 B 站弹幕的基准字号，用于换算每条弹幕的相对大小。
const defaultFontSize = 25

// danmaku 是一条解析后的弹幕。
type danmaku struct {
	start     float64 // 出现时间（秒）
	style     string
	color     int // RGB 十进制整数
	content   string
	sizeRatio float64 // 相对基准字号的倍率
}

// xmlDocument 对应弹幕 XML 的根节点。
type xmlDocument struct {
	Items []xmlItem `xml:"d"`
}

type xmlItem struct {
	Params  string `xml:"p,attr"`
	Content string `xml:",chardata"`
}

// parse 解析弹幕 XML。单条弹幕格式不对时跳过而不是整体失败。
func parse(body []byte) ([]danmaku, error) {
	var document xmlDocument
	if err := xml.Unmarshal(body, &document); err != nil {
		return nil, fmt.Errorf("解析弹幕 XML 失败：%w", err)
	}

	items := make([]danmaku, 0, len(document.Items))
	for _, item := range document.Items {
		parsed, ok := parseItem(item)
		if ok {
			items = append(items, parsed)
		}
	}
	return items, nil
}

// parseItem 解析单条弹幕。p 属性的格式为：
// 出现时间,模式,字号,颜色,发送时间戳,弹幕池,用户哈希,行ID
func parseItem(item xmlItem) (danmaku, bool) {
	fields := strings.Split(item.Params, ",")
	if len(fields) < 4 {
		return danmaku{}, false
	}

	start, err := strconv.ParseFloat(strings.TrimSpace(fields[0]), 64)
	if err != nil || start < 0 {
		return danmaku{}, false
	}
	mode, err := strconv.Atoi(strings.TrimSpace(fields[1]))
	if err != nil {
		return danmaku{}, false
	}

	fontSize, err := strconv.Atoi(strings.TrimSpace(fields[2]))
	if err != nil || fontSize <= 0 {
		fontSize = defaultFontSize
	}
	color, err := strconv.Atoi(strings.TrimSpace(fields[3]))
	if err != nil {
		color = 0xFFFFFF
	}

	content := strings.TrimSpace(item.Content)
	if content == "" {
		return danmaku{}, false
	}

	return danmaku{
		start:     start,
		style:     styleOf(mode),
		color:     color,
		content:   content,
		sizeRatio: float64(fontSize) / defaultFontSize,
	}, true
}

// styleOf 把弹幕模式映射成显示方式。
func styleOf(mode int) string {
	switch mode {
	case 1, 2, 3, 6:
		// 1/2/3 是普通滚动，6 是逆向滚动，统一按滚动处理
		return styleScroll
	case 4:
		return styleBottom
	case 5:
		return styleTop
	default:
		// 7 高级弹幕、8 代码弹幕、9 BAS 弹幕暂不支持
		return styleNone
	}
}
