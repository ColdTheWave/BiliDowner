package bilibili

import "testing"

// 这三组是社区里公认的对应关系，用来验证换算表与索引位置没写错。
func TestBvAvConversion(t *testing.T) {
	cases := []struct {
		bv string
		av int64
	}{
		{"BV17x411w7KC", 170001},
		{"BV1GJ411x7h7", 80433022},
		{"BV1xx411c7mD", 2},
	}

	for _, c := range cases {
		t.Run(c.bv, func(t *testing.T) {
			gotAV, err := BvToAv(c.bv)
			if err != nil {
				t.Fatalf("BvToAv(%q) 出错：%v", c.bv, err)
			}
			if gotAV != c.av {
				t.Errorf("BvToAv(%q) = %d，期望 %d", c.bv, gotAV, c.av)
			}

			gotBV, err := AvToBv(c.av)
			if err != nil {
				t.Fatalf("AvToBv(%d) 出错：%v", c.av, err)
			}
			if gotBV != c.bv {
				t.Errorf("AvToBv(%d) = %q，期望 %q", c.av, gotBV, c.bv)
			}
		})
	}
}

func TestConvertID(t *testing.T) {
	cases := []struct {
		name  string
		input string
		want  string
	}{
		{"BV 转 av", "BV17x411w7KC", "av170001"},
		{"av 转 BV", "av170001", "BV17x411w7KC"},
		{"av 前缀大小写不敏感", "AV170001", "BV17x411w7KC"},
		{"首尾空格会被忽略", "  BV17x411w7KC  ", "av170001"},
		{"完整链接", "https://www.bilibili.com/video/BV17x411w7KC", "av170001"},
		{"带参数的链接", "https://www.bilibili.com/video/BV17x411w7KC?p=2&t=1", "av170001"},
		{"av 链接", "https://www.bilibili.com/video/av170001", "BV17x411w7KC"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := ConvertID(c.input)
			if err != nil {
				t.Fatalf("ConvertID(%q) 出错：%v", c.input, err)
			}
			if got != c.want {
				t.Errorf("ConvertID(%q) = %q，期望 %q", c.input, got, c.want)
			}
		})
	}
}

func TestConvertIDInvalid(t *testing.T) {
	for _, input := range []string{"", "   ", "hello", "BV123", "av0", "av-1"} {
		if got, err := ConvertID(input); err == nil {
			t.Errorf("ConvertID(%q) 应当报错，实际返回 %q", input, got)
		}
	}
}
