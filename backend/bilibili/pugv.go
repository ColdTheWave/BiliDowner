package bilibili

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"

	"bilidowner/backend/netx"
)

// pugvSeasonAPI 查询课程信息。同样注意数据在顶层 data 里，且是 snake_case。
const pugvSeasonAPI = "https://api.bilibili.com/pugv/view/web/season?ep_id=%d"

// pugvReferer 是课程接口要求的 Referer。
const pugvReferer = "https://www.bilibili.com/cheese/"

var pugvEpPattern = regexp.MustCompile(`/cheese/play/ep(\d+)`)

// PugvEpID 从课程链接里解析出章节号，解析不出来返回 0。
func PugvEpID(raw string) int64 {
	match := pugvEpPattern.FindStringSubmatch(raw)
	if len(match) < 2 {
		return 0
	}
	id, err := strconv.ParseInt(match[1], 10, 64)
	if err != nil {
		return 0
	}
	return id
}

type pugvSeasonResponse struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    struct {
		SeasonID int64  `json:"season_id"`
		Title    string `json:"title"`
		Cover    string `json:"cover"`
		// Brief 是个对象而不是字符串，写成 string 会让整个 Unmarshal 失败
		Brief struct {
			Content string `json:"content"`
		} `json:"brief"`
		UpInfo struct {
			Uname string `json:"uname"`
		} `json:"up_info"`
		Episodes []struct {
			ID       int64  `json:"id"`
			Cover    string `json:"cover"`
			Duration int    `json:"duration"`
		} `json:"episodes"`
	} `json:"data"`
}

// FetchPugvMeta 查询课程某一章的展示信息。
func FetchPugvMeta(
	ctx context.Context, client *netx.Client, epID int64,
) (*EpisodeMeta, error) {
	body, err := client.GetBytes(ctx, fmt.Sprintf(pugvSeasonAPI, epID), pugvReferer)
	if err != nil {
		return nil, err
	}

	var response pugvSeasonResponse
	if err := json.Unmarshal(body, &response); err != nil {
		return nil, err
	}
	if response.Code != 0 {
		return nil, fmt.Errorf("获取课程信息失败：%d %s", response.Code, response.Message)
	}

	meta := &EpisodeMeta{
		Title:    response.Data.Title,
		Owner:    response.Data.UpInfo.Uname,
		Desc:     response.Data.Brief.Content,
		Cover:    ThumbURL(response.Data.Cover, 320, 180),
		CoverRaw: ThumbURL(response.Data.Cover, 0, 0),
	}

	// 优先用当前这一章的封面与时长
	for _, episode := range response.Data.Episodes {
		if episode.ID != epID {
			continue
		}
		if episode.Cover != "" {
			meta.Cover = ThumbURL(episode.Cover, 320, 180)
			meta.CoverRaw = ThumbURL(episode.Cover, 0, 0)
		}
		meta.Duration = episode.Duration
		break
	}
	return meta, nil
}
