package bilibili

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	qrcode "github.com/skip2/go-qrcode"

	"bilidowner/backend/netx"
)

const (
	qrGenerateAPI = "https://passport.bilibili.com/x/passport-login/web/qrcode/generate"
	qrPollAPI     = "https://passport.bilibili.com/x/passport-login/web/qrcode/poll?qrcode_key="
	navAPI        = "https://api.bilibili.com/x/web-interface/nav"
)

// 轮询接口返回的业务状态码。
const (
	qrCodeSuccess = 0     // 已确认登录
	qrCodeScanned = 86090 // 已扫码待确认
	qrCodeWaiting = 86101 // 未扫码
	qrCodeExpired = 86038 // 二维码已失效
)

// LoginState 是扫码登录的状态。
type LoginState string

const (
	// LoginWaiting 还没有人扫码。
	LoginWaiting LoginState = "waiting"
	// LoginScanned 已扫码，等待手机上确认。
	LoginScanned LoginState = "scanned"
	// LoginExpired 二维码已过期，需要重新获取。
	LoginExpired LoginState = "expired"
	// LoginSuccess 登录成功。
	LoginSuccess LoginState = "success"
)

// QRCode 是登录二维码。
type QRCode struct {
	// Key 是轮询用的凭证。
	Key string `json:"key"`
	// Image 是二维码图片的 data URL，前端可以直接赋给 img.src。
	Image string `json:"image"`
}

// Account 是登录账号的展示信息。
type Account struct {
	Mid   int64  `json:"mid"`
	Name  string `json:"name"`
	Face  string `json:"face"`
	IsVip bool   `json:"isVip"`
}

// cookieNames 是登录后需要保留的凭证字段。
var cookieNames = []string{"SESSDATA", "bili_jct", "DedeUserID", "DedeUserID__ckMd5"}

type qrGenerateResponse struct {
	Code int `json:"code"`
	Data struct {
		URL       string `json:"url"`
		QRCodeKey string `json:"qrcode_key"`
	} `json:"data"`
}

type qrPollResponse struct {
	Code int `json:"code"`
	Data struct {
		URL     string `json:"url"`
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"data"`
}

type navResponse struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    struct {
		IsLogin   bool   `json:"isLogin"`
		Mid       int64  `json:"mid"`
		Uname     string `json:"uname"`
		Face      string `json:"face"`
		VipStatus int    `json:"vipStatus"`
		// WbiImg 提供 wbi 签名用的两个密钥，见 wbi.go。
		WbiImg struct {
			ImgURL string `json:"img_url"`
			SubURL string `json:"sub_url"`
		} `json:"wbi_img"`
	} `json:"data"`
}

// GenerateQRCode 申请一个登录二维码，并把二维码渲染成 PNG 的 data URL。
func GenerateQRCode(ctx context.Context, client *netx.Client) (*QRCode, error) {
	body, err := client.GetBytes(ctx, qrGenerateAPI, referer)
	if err != nil {
		return nil, err
	}

	var response qrGenerateResponse
	if err := json.Unmarshal(body, &response); err != nil {
		return nil, err
	}
	if response.Code != 0 || response.Data.QRCodeKey == "" {
		return nil, fmt.Errorf("申请登录二维码失败，接口返回 %d", response.Code)
	}

	png, err := qrcode.Encode(response.Data.URL, qrcode.Medium, 256)
	if err != nil {
		return nil, fmt.Errorf("生成二维码图片失败：%w", err)
	}

	return &QRCode{
		Key:   response.Data.QRCodeKey,
		Image: "data:image/png;base64," + base64.StdEncoding.EncodeToString(png),
	}, nil
}

// PollQRCode 查询扫码状态。状态为成功时一并返回拼好的 Cookie 字符串。
func PollQRCode(
	ctx context.Context, client *netx.Client, key string,
) (LoginState, string, error) {
	res, err := client.Do(ctx, http.MethodGet, qrPollAPI+url.QueryEscape(key), referer, nil)
	if err != nil {
		return "", "", err
	}
	defer res.Body.Close() // nolint

	body, err := io.ReadAll(res.Body)
	if err != nil {
		return "", "", err
	}

	var response qrPollResponse
	if err := json.Unmarshal(body, &response); err != nil {
		return "", "", err
	}

	switch response.Data.Code {
	case qrCodeWaiting:
		return LoginWaiting, "", nil
	case qrCodeScanned:
		return LoginScanned, "", nil
	case qrCodeExpired:
		return LoginExpired, "", nil
	case qrCodeSuccess:
		cookie := collectCookie(res, response.Data.URL)
		if cookie == "" {
			return "", "", fmt.Errorf("登录成功但没有拿到凭证")
		}
		return LoginSuccess, cookie, nil
	default:
		return "", "", fmt.Errorf("扫码返回未知状态：%d %s",
			response.Data.Code, response.Data.Message)
	}
}

// collectCookie 从响应头与回跳地址里提取登录凭证。
//
// 这个接口既可能用 Set-Cookie 下发凭证，也可能把凭证拼在 data.url 的查询串里
// （形如 https://passport.biligame.com/crossDomain?SESSDATA=...），两边都取一遍。
func collectCookie(res *http.Response, redirectURL string) string {
	values := make(map[string]string, len(cookieNames))
	for _, cookie := range res.Cookies() {
		values[cookie.Name] = cookie.Value
	}

	if parsed, err := url.Parse(redirectURL); err == nil {
		query := parsed.Query()
		for _, name := range cookieNames {
			if _, exists := values[name]; exists {
				continue
			}
			if value := query.Get(name); value != "" {
				values[name] = value
			}
		}
	}

	parts := make([]string, 0, len(cookieNames))
	for _, name := range cookieNames {
		if value := values[name]; value != "" {
			parts = append(parts, name+"="+value)
		}
	}
	return strings.Join(parts, "; ")
}

// FetchAccount 用当前凭证查询账号信息，凭证失效时返回错误。
func FetchAccount(ctx context.Context, client *netx.Client) (*Account, error) {
	body, err := client.GetBytes(ctx, navAPI, referer)
	if err != nil {
		return nil, err
	}

	var response navResponse
	if err := json.Unmarshal(body, &response); err != nil {
		return nil, err
	}
	if response.Code != 0 || !response.Data.IsLogin {
		return nil, fmt.Errorf("登录态无效，请重新扫码（接口返回 %d %s）",
			response.Code, response.Message)
	}

	return &Account{
		Mid:   response.Data.Mid,
		Name:  response.Data.Uname,
		Face:  ThumbURL(response.Data.Face, 64, 64),
		IsVip: response.Data.VipStatus == 1,
	}, nil
}
