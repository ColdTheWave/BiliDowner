// Package netx 提供带 context 与 Cookie 的轻量 HTTP 客户端。
//
// Lux 自带的 request 包把 Cookie、UA、重试次数放在包级全局变量里，而且 Request
// 方法不接受 context，界面上的「取消下载」无法中断正在进行的请求。下载与接口
// 请求因此统一走这个客户端。
package netx

import (
	"compress/flate"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

// DefaultUserAgent 使用常规浏览器 UA，B 站接口对非常规 UA 容易返回风控错误。
const DefaultUserAgent = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) " +
	"AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36"

// Client 是下载与接口请求共用的 HTTP 客户端。
type Client struct {
	http   *http.Client
	cookie string
}

// New 创建客户端。
func New() *Client {
	return &Client{
		// 不设置总超时：大文件下载可能持续很久，超时控制交给 context。
		http: &http.Client{Transport: newTransport(nil)},
	}
}

// newTransport 创建 transport。proxy 为 nil 时沿用系统环境变量里的代理设置。
func newTransport(proxy func(*http.Request) (*url.URL, error)) *http.Transport {
	if proxy == nil {
		proxy = http.ProxyFromEnvironment
	}
	return &http.Transport{
		Proxy:               proxy,
		MaxIdleConns:        64,
		MaxIdleConnsPerHost: 16,
		IdleConnTimeout:     90 * time.Second,
		TLSHandshakeTimeout: 15 * time.Second,
	}
}

// SetProxy 设置代理，传空字符串表示直连。
//
// 这里自己解析代理地址而不是交给 http.ProxyFromEnvironment：那个函数会把环境变量
// 缓存下来，运行时改了不生效；设置页改完代理需要立刻起作用。
func (c *Client) SetProxy(raw string) error {
	proxy := http.ProxyFromEnvironment
	if raw != "" {
		parsed, err := url.Parse(raw)
		if err != nil || parsed.Host == "" {
			return fmt.Errorf("代理地址不合法：%s", raw)
		}
		proxy = http.ProxyURL(parsed)
	}
	c.http.Transport = newTransport(proxy)
	return nil
}

// SetCookie 更新登录凭证，格式为 "a=b; c=d"，空字符串表示未登录。
func (c *Client) SetCookie(cookie string) {
	c.cookie = cookie
}

// Cookie 返回当前登录凭证。
func (c *Client) Cookie() string {
	return c.cookie
}

// Do 发起一次请求，自动附加 Cookie、User-Agent 与 Referer。
func (c *Client) Do(
	ctx context.Context, method, rawURL, referer string, headers map[string]string,
) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", DefaultUserAgent)
	req.Header.Set("Accept", "*/*")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9")
	if referer != "" {
		req.Header.Set("Referer", referer)
	}
	if c.cookie != "" {
		req.Header.Set("Cookie", c.cookie)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}

	res, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode >= http.StatusBadRequest {
		res.Body.Close() // nolint
		return nil, fmt.Errorf("请求 %s 失败：HTTP %d", rawURL, res.StatusCode)
	}

	body, err := decodeBody(res)
	if err != nil {
		res.Body.Close() // nolint
		return nil, err
	}
	res.Body = body
	return res, nil
}

// decodeBody 按 Content-Encoding 解压响应体。
//
// Go 的标准库只会自动解压它自己协商出来的 gzip，而 B 站的弹幕接口会无条件返回
// deflate（裸 deflate，不带 zlib 头），不处理的话拿到的就是二进制压缩数据。
func decodeBody(res *http.Response) (io.ReadCloser, error) {
	switch res.Header.Get("Content-Encoding") {
	case "gzip":
		reader, err := gzip.NewReader(res.Body)
		if err != nil {
			return nil, err
		}
		return reader, nil
	case "deflate":
		return flate.NewReader(res.Body), nil
	default:
		return res.Body, nil
	}
}

// GetBytes 读取接口返回的完整响应体，用于 JSON 接口调用。
func (c *Client) GetBytes(ctx context.Context, rawURL, referer string) ([]byte, error) {
	res, err := c.Do(ctx, http.MethodGet, rawURL, referer, nil)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close() // nolint
	return io.ReadAll(res.Body)
}
