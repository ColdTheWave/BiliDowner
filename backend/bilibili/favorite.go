package bilibili

import (
	"context"
	"encoding/json"
	"fmt"

	"bilidowner/backend/netx"
)

const (
	// favoriteFoldersAPI 列出「我创建的」收藏夹，需要登录。
	favoriteFoldersAPI = "https://api.bilibili.com/x/v3/fav/folder/created/list?up_mid=%d&pn=%d&ps=%d"
	// favoriteResourcesAPI 列出收藏夹内容，需要登录。
	favoriteResourcesAPI = "https://api.bilibili.com/x/v3/fav/resource/list?media_id=%d&pn=%d&ps=%d&platform=web"
)

// favoriteFolderPageSize 是收藏夹列表接口的每页条数。
const favoriteFolderPageSize = 20

// FavoriteFolder 是一个收藏夹。
type FavoriteFolder struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
	Cover string `json:"cover"`
	Count int    `json:"count"`
}

// favoriteReferer 返回收藏夹页地址，作为请求的 Referer。
func favoriteReferer(mid int64) string {
	return fmt.Sprintf("https://space.bilibili.com/%d/favlist", mid)
}

type favoriteFoldersResponse struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    struct {
		List []struct {
			ID         int64  `json:"id"`
			Title      string `json:"title"`
			Cover      string `json:"cover"`
			MediaCount int    `json:"media_count"`
		} `json:"list"`
	} `json:"data"`
}

// ListFavoriteFolders 列出某个用户创建的收藏夹，需要登录。
func ListFavoriteFolders(
	ctx context.Context, client *netx.Client, mid int64, page, size int,
) ([]FavoriteFolder, error) {
	body, err := client.GetBytes(ctx,
		fmt.Sprintf(favoriteFoldersAPI, mid, page, size), favoriteReferer(mid))
	if err != nil {
		return nil, err
	}

	var response favoriteFoldersResponse
	if err := json.Unmarshal(body, &response); err != nil {
		return nil, err
	}
	if response.Code != 0 {
		return nil, fmt.Errorf("获取收藏夹列表失败：%d %s", response.Code, response.Message)
	}

	items := response.Data.List
	folders := make([]FavoriteFolder, 0, len(items))
	for _, item := range items {
		folders = append(folders, FavoriteFolder{
			ID:    item.ID,
			Title: item.Title,
			Cover: ThumbURL(item.Cover, 320, 180),
			Count: item.MediaCount,
		})
	}
	return folders, nil
}

type favoriteResourcesResponse struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    struct {
		Medias []struct {
			Bvid     string `json:"bvid"`
			Title    string `json:"title"`
			Cover    string `json:"cover"`
			Duration int    `json:"duration"`
		} `json:"medias"`
		HasMore bool `json:"has_more"`
	} `json:"data"`
}

// ListFavoriteResources 列出收藏夹内容，返回视频列表与是否还有下一页。需要登录。
//
// 收藏夹里除了视频还可能有音频、专栏，那些条目没有 bvid；失效视频同样没有，
// 这里统一跳过。
func ListFavoriteResources(
	ctx context.Context, client *netx.Client, mid, mediaID int64, page, size int,
) ([]VideoBrief, bool, error) {
	body, err := client.GetBytes(ctx,
		fmt.Sprintf(favoriteResourcesAPI, mediaID, page, size), favoriteReferer(mid))
	if err != nil {
		return nil, false, err
	}

	var response favoriteResourcesResponse
	if err := json.Unmarshal(body, &response); err != nil {
		return nil, false, err
	}
	if response.Code != 0 {
		return nil, false, fmt.Errorf("获取收藏夹内容失败：%d %s", response.Code, response.Message)
	}

	videos := make([]VideoBrief, 0, len(response.Data.Medias))
	for _, item := range response.Data.Medias {
		if item.Bvid == "" {
			continue
		}
		videos = append(videos, newVideoBrief(item.Bvid, item.Title, item.Cover, item.Duration))
	}
	return videos, response.Data.HasMore, nil
}
