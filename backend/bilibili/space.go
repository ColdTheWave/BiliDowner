package bilibili

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"

	"bilidowner/backend/netx"
)

const (
	// seasonsAPI 列出 UP 主的合集，不需要登录。
	// 注意两处坑：路径是 web-space（DownKyi 里用的 /x/polymer/space/ 已 404），
	// 并且 page_size 超过 20 会返回 -400。
	seasonsAPI = "https://api.bilibili.com/x/polymer/web-space/seasons_series_list?mid=%d&page_num=1&page_size=20"
	// seasonArchivesAPI 列出合集内的视频，不需要登录。
	seasonArchivesAPI = "https://api.bilibili.com/x/polymer/web-space/seasons_archives_list?mid=%d&season_id=%d&page_num=%d&page_size=%d&sort_reverse=false"

	// seriesArchivesAPI 列出系列内的视频，不需要登录。
	// 系列和合集是不同的东西：合集偏「同一主题的若干视频」，系列偏「UP 主自建的播放列表」。
	seriesArchivesAPI = "https://api.bilibili.com/x/series/archives?mid=%d&series_id=%d&only_normal=true&sort=desc&pn=%d&ps=%d"

	// userVideosAPI 列出 UP 主的投稿，需要 wbi 签名且必须登录。
	userVideosAPI = "https://api.bilibili.com/x/space/wbi/arc/search?"
)

// riskControlCode 是 B 站风控拦截时返回的业务错误码。
const riskControlCode = -352

// rateLimitCode 是请求过于频繁时返回的业务错误码。
const rateLimitCode = -504

// VideoBrief 是视频列表里的一项，只带展示需要的字段。
type VideoBrief struct {
	Bvid  string `json:"bvid"`
	Title string `json:"title"`
	// Cover 是缩放后的缩略图，用于列表展示；CoverRaw 是原图，用于落盘保存。
	Cover    string `json:"cover"`
	CoverRaw string `json:"coverRaw"`
	Duration int    `json:"duration"`
}

// newVideoBrief 把列表接口返回的一项转成 VideoBrief，顺便生成缩略图与原图地址。
func newVideoBrief(bvid, title, pic string, duration int) VideoBrief {
	return VideoBrief{
		Bvid:     bvid,
		Title:    title,
		Cover:    ThumbURL(pic, 320, 180),
		CoverRaw: ThumbURL(pic, 0, 0),
		Duration: duration,
	}
}

// Season 是 UP 主的一个合集。
type Season = Folder

// FolderKind 区分分组的类型。
type FolderKind string

const (
	// FolderSeason 是合集。
	FolderSeason FolderKind = "season"
	// FolderSeries 是系列。
	FolderSeries FolderKind = "series"
)

// Folder 是 UP 主的一个合集或系列。
type Folder struct {
	ID    int64      `json:"id"`
	Name  string     `json:"name"`
	Cover string     `json:"cover"`
	Total int        `json:"total"`
	Kind  FolderKind `json:"kind"`
}

// SpaceRef 是从 UP 主空间链接里解析出来的目标。
type SpaceRef struct {
	Mid int64
	// SeasonID 不为 0 表示链接指向的是某个合集。
	SeasonID int64
	// SeriesID 不为 0 表示链接指向的是某个系列。
	SeriesID int64
	// FavID 不为 0 表示链接指向的是某个收藏夹。
	FavID int64
}

var (
	spaceMidPattern    = regexp.MustCompile(`space\.bilibili\.com/(\d+)`)
	spaceSeasonPattern = regexp.MustCompile(`(?:collectiondetail\?.*?sid=|/lists/)(\d+)`)
	spaceSeriesPattern = regexp.MustCompile(`seriesdetail\?.*?sid=(\d+)`)
	spaceFavPattern    = regexp.MustCompile(`fid=(\d+)`)
)

// ParseSpace 从 UP 主空间链接里解析 mid、合集号、系列号与收藏夹号。
// 支持空间首页、collectiondetail?sid=、seriesdetail?sid= 与 favlist?fid=。
func ParseSpace(raw string) (SpaceRef, bool) {
	match := spaceMidPattern.FindStringSubmatch(raw)
	if len(match) < 2 {
		return SpaceRef{}, false
	}
	mid, err := strconv.ParseInt(match[1], 10, 64)
	if err != nil || mid <= 0 {
		return SpaceRef{}, false
	}

	ref := SpaceRef{Mid: mid}
	if season := spaceSeasonPattern.FindStringSubmatch(raw); len(season) > 1 {
		ref.SeasonID, _ = strconv.ParseInt(season[1], 10, 64)
	}
	if series := spaceSeriesPattern.FindStringSubmatch(raw); len(series) > 1 {
		ref.SeriesID, _ = strconv.ParseInt(series[1], 10, 64)
	}
	if fav := spaceFavPattern.FindStringSubmatch(raw); len(fav) > 1 {
		ref.FavID, _ = strconv.ParseInt(fav[1], 10, 64)
	}
	return ref, true
}

// spaceReferer 返回该 mid 的空间页地址，作为请求的 Referer。
func spaceReferer(mid int64) string {
	return fmt.Sprintf("https://space.bilibili.com/%d", mid)
}

// folderMeta 是合集与系列共用的元信息，两者只有 id 字段名不同。
type folderMeta struct {
	SeasonID int64  `json:"season_id"`
	SeriesID int64  `json:"series_id"`
	Name     string `json:"name"`
	Cover    string `json:"cover"`
	Total    int    `json:"total"`
}

type folderListResponse struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    struct {
		ItemsLists struct {
			Seasons []struct {
				Meta folderMeta `json:"meta"`
			} `json:"seasons_list"`
			Series []struct {
				Meta folderMeta `json:"meta"`
			} `json:"series_list"`
		} `json:"items_lists"`
	} `json:"data"`
}

// ListFolders 列出 UP 主的合集与系列，不需要登录。
// 合集排在前面，系列排在后面。
func ListFolders(ctx context.Context, client *netx.Client, mid int64) ([]Folder, error) {
	body, err := client.GetBytes(ctx, fmt.Sprintf(seasonsAPI, mid), spaceReferer(mid))
	if err != nil {
		return nil, err
	}

	var response folderListResponse
	if err := json.Unmarshal(body, &response); err != nil {
		return nil, err
	}
	if response.Code != 0 {
		return nil, fmt.Errorf("获取合集列表失败：%d %s", response.Code, response.Message)
	}

	lists := response.Data.ItemsLists
	folders := make([]Folder, 0, len(lists.Seasons)+len(lists.Series))
	for _, item := range lists.Seasons {
		folders = append(folders, Folder{
			ID:    item.Meta.SeasonID,
			Name:  item.Meta.Name,
			Cover: ThumbURL(item.Meta.Cover, 320, 180),
			Total: item.Meta.Total,
			Kind:  FolderSeason,
		})
	}
	for _, item := range lists.Series {
		folders = append(folders, Folder{
			ID:    item.Meta.SeriesID,
			Name:  item.Meta.Name,
			Cover: ThumbURL(item.Meta.Cover, 320, 180),
			Total: item.Meta.Total,
			Kind:  FolderSeries,
		})
	}
	return folders, nil
}

type seasonArchivesResponse struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    struct {
		Archives []struct {
			Bvid     string `json:"bvid"`
			Title    string `json:"title"`
			Pic      string `json:"pic"`
			Duration int    `json:"duration"`
		} `json:"archives"`
		Page struct {
			Total int `json:"total"`
		} `json:"page"`
	} `json:"data"`
}

// ListSeasonVideos 列出合集内的视频，返回视频列表与合集总数。不需要登录。
func ListSeasonVideos(
	ctx context.Context, client *netx.Client, mid, seasonID int64, page, size int,
) ([]VideoBrief, int, error) {
	body, err := client.GetBytes(ctx,
		fmt.Sprintf(seasonArchivesAPI, mid, seasonID, page, size), spaceReferer(mid))
	if err != nil {
		return nil, 0, err
	}

	var response seasonArchivesResponse
	if err := json.Unmarshal(body, &response); err != nil {
		return nil, 0, err
	}
	if response.Code != 0 {
		return nil, 0, fmt.Errorf("获取合集内容失败：%d %s", response.Code, response.Message)
	}

	videos := make([]VideoBrief, 0, len(response.Data.Archives))
	for _, item := range response.Data.Archives {
		videos = append(videos, newVideoBrief(item.Bvid, item.Title, item.Pic, item.Duration))
	}
	return videos, response.Data.Page.Total, nil
}

type seriesArchivesResponse struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    struct {
		Archives []struct {
			Bvid     string `json:"bvid"`
			Title    string `json:"title"`
			Pic      string `json:"pic"`
			Duration int    `json:"duration"`
		} `json:"archives"`
		Page struct {
			Total int `json:"total"`
		} `json:"page"`
	} `json:"data"`
}

// ListSeriesVideos 列出系列内的视频，返回视频列表与系列总数。不需要登录。
func ListSeriesVideos(
	ctx context.Context, client *netx.Client, mid, seriesID int64, page, size int,
) ([]VideoBrief, int, error) {
	body, err := client.GetBytes(ctx,
		fmt.Sprintf(seriesArchivesAPI, mid, seriesID, page, size), spaceReferer(mid))
	if err != nil {
		return nil, 0, err
	}

	var response seriesArchivesResponse
	if err := json.Unmarshal(body, &response); err != nil {
		return nil, 0, err
	}
	if response.Code != 0 {
		return nil, 0, fmt.Errorf("获取系列内容失败：%d %s", response.Code, response.Message)
	}

	videos := make([]VideoBrief, 0, len(response.Data.Archives))
	for _, item := range response.Data.Archives {
		videos = append(videos, newVideoBrief(item.Bvid, item.Title, item.Pic, item.Duration))
	}
	return videos, response.Data.Page.Total, nil
}

type userVideosResponse struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    struct {
		List struct {
			Vlist []struct {
				Bvid     string `json:"bvid"`
				Title    string `json:"title"`
				Pic      string `json:"pic"`
				Duration int    `json:"duration"`
			} `json:"vlist"`
		} `json:"list"`
		Page struct {
			Count int `json:"count"`
		} `json:"page"`
	} `json:"data"`
}

// ListUserVideos 列出 UP 主的最新投稿，返回视频列表与投稿总数。
// 这个接口需要登录：未登录会被风控拦下，返回 -352。
func ListUserVideos(
	ctx context.Context, client *netx.Client, signer *Signer, mid int64, page, size int,
) ([]VideoBrief, int, error) {
	query, err := signer.Sign(ctx, map[string]string{
		"mid":      strconv.FormatInt(mid, 10),
		"pn":       strconv.Itoa(page),
		"ps":       strconv.Itoa(size),
		"order":    "pubdate",
		"tid":      "0",
		"keyword":  "",
		"platform": "web",
	})
	if err != nil {
		return nil, 0, err
	}

	body, err := client.GetBytes(ctx, userVideosAPI+query, spaceReferer(mid))
	if err != nil {
		return nil, 0, err
	}

	var response userVideosResponse
	if err := json.Unmarshal(body, &response); err != nil {
		return nil, 0, err
	}
	if response.Code == riskControlCode {
		return nil, 0, errors.New("获取投稿列表被风控拦截，请先登录后再试")
	}
	if response.Code != 0 {
		return nil, 0, fmt.Errorf("获取投稿列表失败：%d %s", response.Code, response.Message)
	}

	items := response.Data.List.Vlist
	videos := make([]VideoBrief, 0, len(items))
	for _, item := range items {
		videos = append(videos, newVideoBrief(item.Bvid, item.Title, item.Pic, item.Duration))
	}
	return videos, response.Data.Page.Count, nil
}
