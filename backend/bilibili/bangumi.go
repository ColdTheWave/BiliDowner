package bilibili

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"

	"bilidowner/backend/netx"
)

// bangumiSeasonAPI 查询番剧信息。
// 注意 pgc 系列接口的数据放在 result 字段里，不是常见的 data。
const bangumiSeasonAPI = "https://api.bilibili.com/pgc/view/web/season?ep_id=%d"

var bangumiEpPattern = regexp.MustCompile(`/bangumi/play/ep(\d+)`)

// EpisodeMeta 是番剧、课程这类「一集一集」内容的展示信息。
// 它们都没有 bvid，拿不到 view 接口那套元数据。
type EpisodeMeta struct {
	Title    string
	Owner    string
	Cover    string
	CoverRaw string
	Desc     string
	PubDate  int64
	Duration int
}

// BangumiEpID 从番剧链接里解析出 ep 号，解析不出来返回 0。
func BangumiEpID(raw string) int64 {
	match := bangumiEpPattern.FindStringSubmatch(raw)
	if len(match) < 2 {
		return 0
	}
	id, err := strconv.ParseInt(match[1], 10, 64)
	if err != nil {
		return 0
	}
	return id
}

type bangumiSeasonResponse struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Result  struct {
		Title    string `json:"title"`
		Cover    string `json:"cover"`
		Evaluate string `json:"evaluate"`
		Episodes []struct {
			ID       int64  `json:"id"`
			Cover    string `json:"cover"`
			Duration int    `json:"duration"` // 毫秒
			PubTime  int64  `json:"pub_time"`
		} `json:"episodes"`
	} `json:"result"`
}

// FetchBangumiMeta 查询番剧某一集的展示信息。
//
// 番剧没有 bvid，拿不到 view 接口那套元数据，只能走 pgc 接口。
func FetchBangumiMeta(ctx context.Context, client *netx.Client, epID int64) (*EpisodeMeta, error) {
	body, err := client.GetBytes(ctx, fmt.Sprintf(bangumiSeasonAPI, epID), referer)
	if err != nil {
		return nil, err
	}

	var response bangumiSeasonResponse
	if err := json.Unmarshal(body, &response); err != nil {
		return nil, err
	}
	if response.Code != 0 {
		return nil, fmt.Errorf("获取番剧信息失败：%d %s", response.Code, response.Message)
	}

	meta := &EpisodeMeta{
		Title:    response.Result.Title,
		Desc:     response.Result.Evaluate,
		Cover:    ThumbURL(response.Result.Cover, 320, 180),
		CoverRaw: ThumbURL(response.Result.Cover, 0, 0),
	}

	// 优先用当前这一集的封面、时长与发布时间
	for _, episode := range response.Result.Episodes {
		if episode.ID != epID {
			continue
		}
		if episode.Cover != "" {
			meta.Cover = ThumbURL(episode.Cover, 320, 180)
			meta.CoverRaw = ThumbURL(episode.Cover, 0, 0)
		}
		meta.Duration = episode.Duration / 1000
		meta.PubDate = episode.PubTime
		break
	}
	return meta, nil
}
