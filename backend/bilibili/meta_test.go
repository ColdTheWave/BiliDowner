package bilibili

import "testing"

func TestID(t *testing.T) {
	cases := []struct {
		name     string
		raw      string
		wantBvid string
		wantAid  int64
	}{
		{"完整链接", "https://www.bilibili.com/video/BV1GJ411x7h7", "BV1GJ411x7h7", 0},
		{"带参数链接", "https://www.bilibili.com/video/BV1GJ411x7h7/?p=2", "BV1GJ411x7h7", 0},
		{"裸 BV 号", "BV1GJ411x7h7", "BV1GJ411x7h7", 0},
		{"av 链接", "https://www.bilibili.com/video/av20827366", "", 20827366},
		{"裸 av 号", "av20827366", "", 20827366},
		{"短链解析不出", "https://b23.tv/abcdefg", "", 0},
		{"番剧解析不出", "https://www.bilibili.com/bangumi/play/ep123456", "", 0},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			bvid, aid := ID(c.raw)
			if bvid != c.wantBvid || aid != c.wantAid {
				t.Errorf("ID(%q) = (%q, %d)，期望 (%q, %d)",
					c.raw, bvid, aid, c.wantBvid, c.wantAid)
			}
		})
	}
}

func TestThumbURL(t *testing.T) {
	cases := []struct {
		name   string
		raw    string
		width  int
		height int
		want   string
	}{
		{
			"http 转 https 并附加缩放参数",
			"http://i1.hdslb.com/bfs/archive/abc.jpg", 320, 180,
			"https://i1.hdslb.com/bfs/archive/abc.jpg@320w_180h_1c.webp",
		},
		{
			"已有的缩放参数会被替换而不是叠加",
			"https://i1.hdslb.com/bfs/archive/abc.jpg@640w_400h_1c.webp", 320, 180,
			"https://i1.hdslb.com/bfs/archive/abc.jpg@320w_180h_1c.webp",
		},
		{
			"宽高为 0 时只做 https 转换，返回原图",
			"http://i1.hdslb.com/bfs/archive/abc.jpg", 0, 0,
			"https://i1.hdslb.com/bfs/archive/abc.jpg",
		},
		{"空地址", "", 320, 180, ""},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := ThumbURL(c.raw, c.width, c.height); got != c.want {
				t.Errorf("ThumbURL(%q) = %q，期望 %q", c.raw, got, c.want)
			}
		})
	}
}
