// Package bilibili 封装 B 站的 Web 接口，用于补充 Lux 解析结果之外的信息。
//
// Lux 只负责拿到播放直链，拿不到封面、UP 主、简介这些展示字段，因此这里单独
// 调视频详情接口。
package bilibili

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"bilidowner/backend/netx"
)

const referer = "https://www.bilibili.com"

// viewAPI 是视频详情接口，公开接口，不需要登录态。
const viewAPI = "https://api.bilibili.com/x/web-interface/view?"

// bvPattern 只匹配大小写正确的 BV 号。BV 号区分大小写，故意不用 (?i)。
var bvPattern = regexp.MustCompile(`BV[0-9A-Za-z]{10}`)

// avPattern 匹配裸 av 号或链接里的 /av 号。
var avPattern = regexp.MustCompile(`(?i)(?:^|/)av(\d+)`)

// VideoMeta 是界面上要展示的视频信息。
type VideoMeta struct {
	Bvid     string
	Aid      int64
	Title    string
	Cover    string // 缩略图，用于列表展示
	CoverRaw string // 原图，用于落盘保存
	Owner    string
	Duration int
	PubDate  int64
	Desc     string
}

type viewResponse struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    struct {
		Bvid     string `json:"bvid"`
		Aid      int64  `json:"aid"`
		Title    string `json:"title"`
		Pic      string `json:"pic"`
		Duration int    `json:"duration"`
		PubDate  int64  `json:"pubdate"`
		Desc     string `json:"desc"`
		Owner    struct {
			Name string `json:"name"`
		} `json:"owner"`
	} `json:"data"`
}

// ID 从链接或裸 ID 中解析出 BV 号与 av 号，两者最多命中一个。
// 短链（b23.tv）与番剧（ep/ss）解析不出来，调用方需要容忍这种情况。
func ID(raw string) (bvid string, aid int64) {
	if match := bvPattern.FindString(raw); match != "" {
		return match, 0
	}
	if match := avPattern.FindStringSubmatch(raw); len(match) > 1 {
		aid, _ = strconv.ParseInt(match[1], 10, 64)
	}
	return "", aid
}

// ThumbURL 把 B 站图片地址转成 https，并附加服务端缩放参数。
// 原图动辄几百 KB，加 @320w_180h_1c.webp 后只有几 KB。
func ThumbURL(raw string, width, height int) string {
	if raw == "" {
		return ""
	}
	url := strings.Replace(raw, "http://", "https://", 1)
	// 去掉可能已经存在的缩放参数，避免叠加
	if idx := strings.Index(url, "@"); idx > 0 {
		url = url[:idx]
	}
	if width <= 0 || height <= 0 {
		return url
	}
	return fmt.Sprintf("%s@%dw_%dh_1c.webp", url, width, height)
}

// FetchMeta 拉取视频详情。bvid 与 aid 至少提供一个。
func FetchMeta(ctx context.Context, client *netx.Client, bvid string, aid int64) (*VideoMeta, error) {
	var query string
	switch {
	case bvid != "":
		query = "bvid=" + bvid
	case aid > 0:
		query = "aid=" + strconv.FormatInt(aid, 10)
	default:
		return nil, fmt.Errorf("缺少 bvid 或 aid")
	}

	body, err := client.GetBytes(ctx, viewAPI+query, referer)
	if err != nil {
		return nil, err
	}

	var response viewResponse
	if err := json.Unmarshal(body, &response); err != nil {
		return nil, err
	}
	if response.Code != 0 {
		return nil, fmt.Errorf("视频详情接口返回 %d：%s", response.Code, response.Message)
	}

	return &VideoMeta{
		Bvid:     response.Data.Bvid,
		Aid:      response.Data.Aid,
		Title:    response.Data.Title,
		Cover:    ThumbURL(response.Data.Pic, 320, 180),
		CoverRaw: ThumbURL(response.Data.Pic, 0, 0),
		Owner:    response.Data.Owner.Name,
		Duration: response.Data.Duration,
		PubDate:  response.Data.PubDate,
		Desc:     response.Data.Desc,
	}, nil
}
