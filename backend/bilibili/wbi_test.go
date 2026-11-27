package bilibili

import "testing"

// 下面这组期望值是用一份独立的 Python 实现算出来的，用来交叉验证签名算法。
// 固定 imgKey/subKey/wts 之后结果完全确定，不会因为网络或限流而波动。
const (
	testImgKey   = "7cd084941338484aae1ad9425b84077c"
	testSubKey   = "4932caff0ff746eab6f01bf08b70ac45"
	testMixinKey = "ea1db124af3c7062474693fa704f4ff8"
	testWts      = int64(1790860583)
)

func TestMixinKey(t *testing.T) {
	if got := MixinKey(testImgKey, testSubKey); got != testMixinKey {
		t.Errorf("MixinKey() = %q，期望 %q", got, testMixinKey)
	}
}

func TestSignQuery(t *testing.T) {
	cases := []struct {
		name   string
		params map[string]string
		want   string
	}{
		{
			"常规参数",
			map[string]string{
				"mid": "946974", "token": "", "platform": "web", "web_location": "1550101",
			},
			"mid=946974&platform=web&token=&w_rid=0eb144ef1e566f8edb91488c9b264d51" +
				"&web_location=1550101&wts=1790860583",
		},
		{
			"值里的 !'()* 会被剔除后再参与签名",
			map[string]string{"mid": "946974", "keyword": "a!'()*b", "platform": "web"},
			"keyword=ab&mid=946974&platform=web&w_rid=863215d57d58e1b26c3966ec771b7dd2" +
				"&wts=1790860583",
		},
		{
			"中文与空格按表单规则编码",
			map[string]string{"keyword": "初音 未来", "pn": "1"},
			"keyword=%E5%88%9D%E9%9F%B3+%E6%9C%AA%E6%9D%A5&pn=1" +
				"&w_rid=a6583328b92715e173a8ab817d2749c3&wts=1790860583",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := signQuery(c.params, testWts, testMixinKey); got != c.want {
				t.Errorf("signQuery()\n实际：%s\n期望：%s", got, c.want)
			}
		})
	}
}
