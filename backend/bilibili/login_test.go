package bilibili

import (
	"bytes"
	"context"
	"encoding/base64"
	"image/png"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"bilidowner/backend/netx"
)

// TestLoginFlow 验证二维码申请与轮询链路。
// 需要联网，默认跳过：
//
//	LUX_E2E=1 go test ./backend/bilibili -run TestLoginFlow -v
func TestLoginFlow(t *testing.T) {
	if os.Getenv("LUX_E2E") == "" {
		t.Skip("需要联网，设置 LUX_E2E=1 后运行")
	}

	client := netx.New()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	qr, err := GenerateQRCode(ctx, client)
	if err != nil {
		t.Fatalf("申请二维码失败：%v", err)
	}
	if qr.Key == "" {
		t.Fatal("没有拿到轮询用的 key")
	}

	const prefix = "data:image/png;base64,"
	if !strings.HasPrefix(qr.Image, prefix) {
		t.Fatalf("二维码不是 PNG data URL：%.40s", qr.Image)
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(qr.Image, prefix))
	if err != nil {
		t.Fatalf("二维码 base64 解码失败：%v", err)
	}
	if _, err := png.Decode(bytes.NewReader(raw)); err != nil {
		t.Fatalf("二维码不是合法 PNG：%v", err)
	}
	t.Logf("二维码生成成功，PNG %d 字节", len(raw))

	// 没人扫码时应当返回 waiting，且不带任何凭证
	state, cookie, err := PollQRCode(ctx, client, qr.Key)
	if err != nil {
		t.Fatalf("轮询失败：%v", err)
	}
	if state != LoginWaiting {
		t.Fatalf("未扫码时状态应为 waiting，实际 %s", state)
	}
	if cookie != "" {
		t.Error("尚未登录成功时不应返回凭证")
	}
	t.Log("轮询返回 waiting，符合预期")
}

func TestCollectCookieFromHeaders(t *testing.T) {
	res := &http.Response{Header: http.Header{}}
	res.Header.Add("Set-Cookie", "SESSDATA=abc%2Cdef; Path=/; Domain=.bilibili.com; HttpOnly")
	res.Header.Add("Set-Cookie", "bili_jct=token123; Path=/")
	res.Header.Add("Set-Cookie", "DedeUserID=12345; Path=/")
	// 不在白名单里的 cookie 应当被忽略
	res.Header.Add("Set-Cookie", "sid=zzz; Path=/")

	got := collectCookie(res, "")
	want := "SESSDATA=abc%2Cdef; bili_jct=token123; DedeUserID=12345"
	if got != want {
		t.Errorf("collectCookie() = %q，期望 %q", got, want)
	}
}

func TestCollectCookieFromRedirectURL(t *testing.T) {
	// 接口也可能把凭证拼在回跳地址的查询串里
	res := &http.Response{Header: http.Header{}}
	redirect := "https://passport.biligame.com/crossDomain?DedeUserID=999&DedeUserID__ckMd5=md5" +
		"&SESSDATA=sess&bili_jct=jct&gourl=https%3A%2F%2Fwww.bilibili.com"

	got := collectCookie(res, redirect)
	want := "SESSDATA=sess; bili_jct=jct; DedeUserID=999; DedeUserID__ckMd5=md5"
	if got != want {
		t.Errorf("collectCookie() = %q，期望 %q", got, want)
	}
}

func TestCollectCookiePrefersHeader(t *testing.T) {
	res := &http.Response{Header: http.Header{}}
	res.Header.Add("Set-Cookie", "SESSDATA=from-header; Path=/")

	got := collectCookie(res, "https://example.com/?SESSDATA=from-url&bili_jct=jct")
	if got != "SESSDATA=from-header; bili_jct=jct" {
		t.Errorf("响应头应当优先于回跳地址，实际 %q", got)
	}
}

func TestCollectCookieEmpty(t *testing.T) {
	res := &http.Response{Header: http.Header{}}
	if got := collectCookie(res, ""); got != "" {
		t.Errorf("没有任何凭证时应当返回空串，实际 %q", got)
	}
}
