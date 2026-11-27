package naming

import "testing"

func sample() Context {
	return Context{
		Title:   "起风了",
		Quality: "高清 1080P",
		Codec:   "HEVC",
		Audio:   "Hi-Res 无损",
		Up:      "买辣椒也用券",
		Date:    "2024-05-01",
		Today:   "2026-10-01",
		Bvid:    "BV1GJ411x7h7",
		Index:   7,
	}
}

func TestRender(t *testing.T) {
	cases := []struct {
		name     string
		template string
		want     string
	}{
		{"单个变量", "%title%", "起风了"},
		{"音质变量", "%title%-%audio%", "起风了-Hi-Res 无损"},
		{"下载日期变量", "%date%_%today%", "2024-05-01_2026-10-01"},
		{"多个变量与分隔符", "%index%-%title%-%quality%", "7-起风了-高清 1080P"},
		{"变量名不区分大小写", "%TITLE%_%BVID%", "起风了_BV1GJ411x7h7"},
		{"序号不补零", "%index%", "7"},
		{"序号补零到 3 位", "%index:3%", "007"},
		{"宽度小于实际位数时不截断", "%index:1%", "7"},
		{"宽度非法时退回自然数", "%index:abc%", "7"},
		{"宽度超上限时退回自然数", "%index:99%", "7"},
		{"未闭合的百分号原样保留", "a%b", "a%b"},
		{"未知变量原样保留", "x%unknown%y", "x%unknown%y"},
		{"空模板", "", ""},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := Render(c.template, sample()); got != c.want {
				t.Errorf("Render(%q) = %q，期望 %q", c.template, got, c.want)
			}
		})
	}
}

func TestRenderIndexWithoutValue(t *testing.T) {
	// 序号为 0 表示没有编号，应当渲染成空串而不是 "0"
	if got := Render("[%index%]", Context{}); got != "[]" {
		t.Errorf("序号缺省时应当为空，实际得到 %q", got)
	}
}

func TestClean(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"替换路径分隔符", "a/b", "a b"},
		{"替换冒号", "标题: 副标题", "标题 副标题"},
		{"合并连续空白", "a   b", "a b"},
		{"换行当作空白", "标题\n分P", "标题 分P"},
		{"去掉首尾空白与点号", " .a. ", "a"},
		{"去掉控制字符", "a\x00b", "ab"},
		{"全空白返回空串", "   ", ""},
		{"空串", "", ""},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := Clean(c.in); got != c.want {
				t.Errorf("Clean(%q) = %q，期望 %q", c.in, got, c.want)
			}
		})
	}
}

func TestRenderThenClean(t *testing.T) {
	context := sample()
	context.Title = "第 1 期 / 上: 开篇"

	got := Clean(Render("%title%-%up%", context))
	want := "第 1 期 上 开篇-买辣椒也用券"
	if got != want {
		t.Errorf("渲染并净化后得到 %q，期望 %q", got, want)
	}
}
