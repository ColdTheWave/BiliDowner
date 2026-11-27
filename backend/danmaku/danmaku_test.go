package danmaku

import (
	"strings"
	"testing"
)

// buildXML 拼一份弹幕 XML，params 里每项对应一条弹幕的 p 属性。
func buildXML(entries ...[2]string) []byte {
	var builder strings.Builder
	builder.WriteString(`<?xml version="1.0" encoding="UTF-8"?><i>`)
	builder.WriteString("\n<chatserver>chat.bilibili.com</chatserver>\n")
	for _, entry := range entries {
		builder.WriteString(`<d p="`)
		builder.WriteString(entry[0])
		builder.WriteString(`">`)
		builder.WriteString(entry[1])
		builder.WriteString(`</d>`)
	}
	builder.WriteString("</i>")
	return []byte(builder.String())
}

func dialogueLines(ass string) []string {
	var lines []string
	for _, line := range strings.Split(ass, "\n") {
		if strings.HasPrefix(line, "Dialogue:") {
			lines = append(lines, line)
		}
	}
	return lines
}

func TestConvertScrollDanmaku(t *testing.T) {
	body := buildXML([2]string{"1.00,1,25,16777215,0,0,abc,0", "测试"})

	ass, err := Convert(body, Config{Title: "示例"})
	if err != nil {
		t.Fatalf("转换失败：%v", err)
	}
	text := string(ass)

	if !strings.Contains(text, "PlayResX: 1920") || !strings.Contains(text, "PlayResY: 1080") {
		t.Error("头部缺少默认分辨率")
	}
	if !strings.Contains(text, "Title: 示例") {
		t.Error("头部缺少标题")
	}

	lines := dialogueLines(text)
	if len(lines) != 1 {
		t.Fatalf("期望 1 行 Dialogue，实际 %d 行", len(lines))
	}

	// 1920 宽、12 秒基准 → 速度 160；宽 200、时长 (1920+200)/160=13 秒
	want := `Dialogue: -1,0:00:01.00,0:00:14.00,Danmaku,,0000,0000,0000,,` +
		`{\move(2020, 50, -100, 50)\3c&H000000}测试`
	if lines[0] != want {
		t.Errorf("滚动弹幕输出不符\n实际：%s\n期望：%s", lines[0], want)
	}
}

func TestConvertStayedDanmaku(t *testing.T) {
	body := buildXML(
		[2]string{"2.00,5,25,16711680,0,0,abc,0", "顶部"},
		[2]string{"3.00,4,25,16777215,0,0,abc,0", "底部"},
	)

	ass, err := Convert(body, Config{})
	if err != nil {
		t.Fatalf("转换失败：%v", err)
	}
	lines := dialogueLines(string(ass))
	if len(lines) != 2 {
		t.Fatalf("期望 2 行 Dialogue，实际 %d 行", len(lines))
	}

	// 顶部：\an8 锚点在上边缘；颜色 0xFF0000 转成 BGR 的 0000FF
	wantTop := `Dialogue: -2,0:00:02.00,0:00:06.00,Danmaku,,0000,0000,0000,,` +
		`{\an8\pos(960, 0)\c&H0000FF\3c&H000000}顶部`
	if lines[0] != wantTop {
		t.Errorf("顶部弹幕输出不符\n实际：%s\n期望：%s", lines[0], wantTop)
	}

	// 底部：\an2 锚点在下边缘。顶与底共用同一套行池，顶部已占了第 0 行，
	// 所以底部落在第 1 行，y = 1080 - 1*50 = 1030
	wantBottom := `Dialogue: -2,0:00:03.00,0:00:07.00,Danmaku,,0000,0000,0000,,` +
		`{\an2\pos(960, 1030)\3c&H000000}底部`
	if lines[1] != wantBottom {
		t.Errorf("底部弹幕输出不符\n实际：%s\n期望：%s", lines[1], wantBottom)
	}
}

func TestConvertDropsUnsupportedAndOverflow(t *testing.T) {
	// 同屏只留 1 行时，第二条同时出现的滚动弹幕应当被丢弃
	body := buildXML(
		[2]string{"1.00,1,25,16777215,0,0,abc,0", "第一条"},
		[2]string{"1.00,1,25,16777215,0,0,abc,0", "第二条"},
		[2]string{"1.00,7,25,16777215,0,0,abc,0", "高级弹幕"},
		[2]string{"1.00,1,25,16777215,0,0,abc,0", ""},
		[2]string{"坏数据", "无法解析"},
	)

	ass, err := Convert(body, Config{LineCount: 1})
	if err != nil {
		t.Fatalf("转换失败：%v", err)
	}
	lines := dialogueLines(string(ass))
	if len(lines) != 1 {
		t.Fatalf("期望只保留 1 条，实际 %d 条：%v", len(lines), lines)
	}
	if !strings.Contains(lines[0], "第一条") {
		t.Errorf("保留的应当是第一条，实际：%s", lines[0])
	}
}

func TestConvertScalesFontSize(t *testing.T) {
	// 字号 50 相对基准 25 是 2 倍，应当额外输出 \fs
	body := buildXML([2]string{"1.00,1,50,16777215,0,0,abc,0", "大字"})

	ass, err := Convert(body, Config{})
	if err != nil {
		t.Fatalf("转换失败：%v", err)
	}
	line := dialogueLines(string(ass))[0]
	if !strings.Contains(line, `\fs100`) {
		t.Errorf("应当带上放大后的字号，实际：%s", line)
	}
}

func TestConvertFilterByStyle(t *testing.T) {
	body := buildXML(
		[2]string{"1.00,1,25,16777215,0,0,abc,0", "滚动"},
		[2]string{"1.00,5,25,16777215,0,0,abc,0", "顶部"},
		[2]string{"1.00,4,25,16777215,0,0,abc,0", "底部"},
	)

	ass, err := Convert(body, Config{FilterTop: true, FilterBottom: true})
	if err != nil {
		t.Fatalf("转换失败：%v", err)
	}
	lines := dialogueLines(string(ass))
	if len(lines) != 1 || !strings.Contains(lines[0], "滚动") {
		t.Errorf("屏蔽后应当只剩滚动弹幕，实际：%v", lines)
	}
}

func TestDisplayLength(t *testing.T) {
	cases := []struct {
		text string
		want int
	}{
		{"abc", 3},
		{"中文", 4},
		{"a中", 3},
		{"", 0},
	}
	for _, c := range cases {
		if got := displayLength(c.text); got != c.want {
			t.Errorf("displayLength(%q) = %d，期望 %d", c.text, got, c.want)
		}
	}
}

func TestAssTime(t *testing.T) {
	cases := []struct {
		seconds float64
		want    string
	}{
		{0, "0:00:00.00"},
		{1, "0:00:01.00"},
		{65.25, "0:01:05.25"},
		{3661.5, "1:01:01.50"},
		{-1, "0:00:00.00"},
	}
	for _, c := range cases {
		if got := assTime(c.seconds); got != c.want {
			t.Errorf("assTime(%v) = %q，期望 %q", c.seconds, got, c.want)
		}
	}
}
