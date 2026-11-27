package service

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/iawia002/lux/extractors"

	"bilidowner/backend/bilibili"
	"bilidowner/backend/engine"
)

// spaceTimeout 是请求空间、合集、收藏夹相关接口的单次超时。
// 列表要逐页翻完，投稿多的 UP 会耗时较久，这里给足余量。
const spaceTimeout = 60 * time.Second

// pageGap 是连续翻页之间的间隔。B 站对空间接口有频率限制，翻太快会返回 -412。
const pageGap = 120 * time.Millisecond

// 各列表接口每页取多少条。
//   - 合集内容接口实测最大 100，超过会返回 -400；
//   - 合集列表接口（page_size 上限 20）、系列、收藏夹、投稿都保持 20。
const (
	seasonPageSize   = 100
	seriesPageSize   = 20
	favoritePageSize = 20
	userPageSize     = 20
)

// favoriteFolderPageSize 是收藏夹列表接口的每页条数。
const favoriteFolderPageSize = 20

// PickTarget.Source 的取值。
const (
	// sourceSpace 表示视频来自 UP 主空间、合集或系列。
	sourceSpace = "space"
	// sourceFavorite 表示视频来自收藏夹。
	sourceFavorite = "favorite"
)

// folderFavorite 是收藏夹分组的 Kind；合集与系列直接用 bilibili 包里的常量。
const folderFavorite = "favorite"

// Folder 是选择列表里可切换的分组，UP 主的合集、系列与收藏夹都用它表示。
type Folder struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Cover string `json:"cover"`
	Total int    `json:"total"`
	// Kind 取值 season（合集）/ series（系列）/ favorite（收藏夹）。
	Kind string `json:"kind"`
}

// newFolderFrom 把接口返回的分组统一转成界面上用的结构。
func newFolderFrom(folder bilibili.Folder) Folder {
	return Folder{
		ID:    folder.ID,
		Name:  folder.Name,
		Cover: folder.Cover,
		Total: folder.Total,
		Kind:  string(folder.Kind),
	}
}

// PickTarget 是一批待勾选的视频，来源可能是 UP 主空间、合集或收藏夹。
type PickTarget struct {
	// Source 取值 space 或 favorite。
	Source string `json:"source"`
	// Mid 是相关用户的 mid，收藏夹来源时是收藏夹所有者的 mid。
	Mid int64 `json:"mid"`
	// FolderID 是当前展示的分组 id：合集号或收藏夹号。
	FolderID int64                 `json:"folderId"`
	Folders  []Folder              `json:"folders"`
	Videos   []bilibili.VideoBrief `json:"videos"`
	Total    int                   `json:"total"`
	// NeedLogin 为真表示投稿列表因未登录拿不到，此时只能浏览合集。
	NeedLogin bool `json:"needLogin"`
}

// ResolveSpace 解析 UP 主空间、合集或收藏夹链接，返回可勾选的视频列表。
//
// 合集内容不需要登录；空间首页的投稿列表与收藏夹需要登录。
func (s *Service) ResolveSpace(rawURL string) (*PickTarget, error) {
	ref, ok := bilibili.ParseSpace(rawURL)
	if !ok {
		return nil, errors.New("这不是 UP 主空间、合集或收藏夹链接")
	}

	ctx, cancel := context.WithTimeout(s.baseContext(), spaceTimeout)
	defer cancel()

	switch {
	case ref.FavID != 0:
		return s.loadFavorite(ctx, ref.Mid, ref.FavID)
	case ref.SeasonID != 0:
		return s.loadSeason(ctx, ref.Mid, ref.SeasonID)
	case ref.SeriesID != 0:
		return s.loadSeries(ctx, ref.Mid, ref.SeriesID)
	default:
		return s.loadSpace(ctx, ref.Mid)
	}
}

// ListFavorites 列出当前登录账号的收藏夹，并载入第一个收藏夹的内容。
func (s *Service) ListFavorites() (*PickTarget, error) {
	ctx, cancel := context.WithTimeout(s.baseContext(), spaceTimeout)
	defer cancel()

	mid, err := s.accountMid(ctx)
	if err != nil {
		return nil, err
	}

	folders, err := bilibili.ListFavoriteFolders(ctx, s.client, mid, 1, favoriteFolderPageSize)
	if err != nil {
		return nil, err
	}
	if len(folders) == 0 {
		return nil, errors.New("这个账号下没有收藏夹")
	}

	target := &PickTarget{Source: sourceFavorite, Mid: mid}
	for _, folder := range folders {
		target.Folders = append(target.Folders, Folder{
			ID: folder.ID, Name: folder.Title, Cover: folder.Cover,
			Total: folder.Count, Kind: folderFavorite,
		})
	}

	// 默认载入第一个收藏夹，免得弹窗打开是空的
	first := folders[0]
	target.FolderID = first.ID
	target.Total = first.Count
	videos, err := fetchAllFavorites(ctx, favoritePageSize, func(page, size int) ([]bilibili.VideoBrief, bool, error) {
		return bilibili.ListFavoriteResources(ctx, s.client, mid, first.ID, page, size)
	})
	if err != nil {
		return nil, err
	}
	target.Videos = videos
	return target, nil
}

// loadSpace 处理 UP 主空间首页：投稿列表需要登录，拿不到时退回只列合集。
func (s *Service) loadSpace(ctx context.Context, mid int64) (*PickTarget, error) {
	target := &PickTarget{Source: sourceSpace, Mid: mid}

	videos, total, err := fetchAllByTotal(ctx, userPageSize, func(page, size int) ([]bilibili.VideoBrief, int, error) {
		return bilibili.ListUserVideos(ctx, s.client, s.signer, mid, page, size)
	})
	if err != nil {
		target.NeedLogin = true
	} else {
		target.Videos = videos
		target.Total = total
	}

	// 合集与系列都不需要登录，无论如何都试一次
	folders, folderErr := bilibili.ListFolders(ctx, s.client, mid)
	if folderErr == nil {
		for _, folder := range folders {
			target.Folders = append(target.Folders, newFolderFrom(folder))
		}
	}

	if target.NeedLogin && len(target.Folders) == 0 {
		if folderErr != nil {
			return nil, folderErr
		}
		return nil, errors.New("没能拿到这个 UP 主的内容，登录后可以获取完整投稿列表")
	}
	return target, nil
}

// loadSeason 处理合集链接。合集与系列列表也一并带上，这样界面上还能切到别的分组。
func (s *Service) loadSeason(ctx context.Context, mid, seasonID int64) (*PickTarget, error) {
	videos, total, err := fetchAllByTotal(ctx, seasonPageSize, func(page, size int) ([]bilibili.VideoBrief, int, error) {
		return bilibili.ListSeasonVideos(ctx, s.client, mid, seasonID, page, size)
	})
	if err != nil {
		return nil, err
	}
	if len(videos) == 0 {
		return nil, errors.New("这个合集里没有视频")
	}

	target := &PickTarget{
		Source:   sourceSpace,
		Mid:      mid,
		FolderID: seasonID,
		Videos:   videos,
		Total:    total,
	}
	s.attachFolders(ctx, target)
	return target, nil
}

// loadSeries 处理系列链接。
func (s *Service) loadSeries(ctx context.Context, mid, seriesID int64) (*PickTarget, error) {
	videos, total, err := fetchAllByTotal(ctx, seriesPageSize, func(page, size int) ([]bilibili.VideoBrief, int, error) {
		return bilibili.ListSeriesVideos(ctx, s.client, mid, seriesID, page, size)
	})
	if err != nil {
		return nil, err
	}
	if len(videos) == 0 {
		return nil, errors.New("这个系列里没有视频")
	}

	target := &PickTarget{
		Source:   sourceSpace,
		Mid:      mid,
		FolderID: seriesID,
		Videos:   videos,
		Total:    total,
	}
	s.attachFolders(ctx, target)
	return target, nil
}

// attachFolders 把 UP 主的合集与系列补到 target 上，用于切换分组。
// 拿不到就只显示当前这一个，不影响主流程。
func (s *Service) attachFolders(ctx context.Context, target *PickTarget) {
	folders, err := bilibili.ListFolders(ctx, s.client, target.Mid)
	if err != nil {
		return
	}
	for _, folder := range folders {
		target.Folders = append(target.Folders, newFolderFrom(folder))
	}
}

// loadFavorite 处理收藏夹链接。收藏夹列表只用于生成切换标签，拿不到就只显示当前这个。
func (s *Service) loadFavorite(ctx context.Context, mid, mediaID int64) (*PickTarget, error) {
	videos, err := fetchAllFavorites(ctx, favoritePageSize, func(page, size int) ([]bilibili.VideoBrief, bool, error) {
		return bilibili.ListFavoriteResources(ctx, s.client, mid, mediaID, page, size)
	})
	if err != nil {
		return nil, err
	}
	if len(videos) == 0 {
		return nil, errors.New("这个收藏夹里没有视频")
	}

	target := &PickTarget{
		Source:   sourceFavorite,
		Mid:      mid,
		FolderID: mediaID,
		Videos:   videos,
		Total:    len(videos),
	}

	if folders, err := bilibili.ListFavoriteFolders(ctx, s.client, mid, 1, favoriteFolderPageSize); err == nil {
		for _, folder := range folders {
			target.Folders = append(target.Folders, Folder{
				ID: folder.ID, Name: folder.Title, Cover: folder.Cover,
				Total: folder.Count, Kind: folderFavorite,
			})
			if folder.ID == mediaID {
				target.Total = folder.Count
			}
		}
	}
	if len(target.Folders) == 0 {
		target.Folders = []Folder{{ID: mediaID, Name: "收藏夹", Total: len(videos), Kind: folderFavorite}}
	}
	return target, nil
}

// accountMid 返回当前登录账号的 mid。没登录会直接报错。
func (s *Service) accountMid(ctx context.Context) (int64, error) {
	prefs := s.preferences()
	if prefs.Account.Mid != 0 {
		return prefs.Account.Mid, nil
	}
	if prefs.Cookie == "" {
		return 0, errors.New("请先扫码登录，再查看收藏夹")
	}

	// 有凭证但还没拉过账号信息，这里补一次
	account, err := bilibili.FetchAccount(ctx, s.client)
	if err != nil {
		return 0, err
	}
	s.updatePreferences(func(current *Preferences) {
		current.Account = *account
	})
	return account.Mid, nil
}

// fetchAllByTotal 从第一页一直翻到凑满 total。
// 中途某一页失败就带着已经拿到的部分返回，不让整个列表打不开。
func fetchAllByTotal(
	ctx context.Context, size int,
	fetch func(page, size int) ([]bilibili.VideoBrief, int, error),
) ([]bilibili.VideoBrief, int, error) {
	videos, total, err := fetch(1, size)
	if err != nil {
		return nil, 0, err
	}
	for page := 2; len(videos) < total; page++ {
		if !waitPage(ctx) {
			break
		}
		more, _, err := fetch(page, size)
		if err != nil || len(more) == 0 {
			break
		}
		videos = append(videos, more...)
	}
	return videos, total, nil
}

// fetchAllFavorites 按接口返回的 has_more 一页页翻到最后一页。
// 收藏夹接口不给总数，只能靠这个标志判断。
func fetchAllFavorites(
	ctx context.Context, size int,
	fetch func(page, size int) ([]bilibili.VideoBrief, bool, error),
) ([]bilibili.VideoBrief, error) {
	var videos []bilibili.VideoBrief
	for page := 1; ; page++ {
		if page > 1 && !waitPage(ctx) {
			break
		}
		batch, hasMore, err := fetch(page, size)
		if err != nil {
			if page == 1 {
				return nil, err
			}
			break
		}
		videos = append(videos, batch...)
		if !hasMore || len(batch) == 0 {
			break
		}
	}
	return videos, nil
}

// waitPage 在翻页之间停一下，翻太快容易触发风控。
// context 已取消时返回 false，调用方据此结束翻页。
func waitPage(ctx context.Context) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(pageGap):
		return true
	}
}

// EnqueueVideos 把选中的视频一次性加入「待下载」列表，返回创建好的条目。
//
// 这里只记录标题、封面等基础信息，清晰度等真正开始下载时再解析，
// 避免一次性对几十个视频发起解析请求触发风控。
func (s *Service) EnqueueVideos(videos []bilibili.VideoBrief) ([]Item, error) {
	if len(videos) == 0 {
		return nil, errors.New("没有选中任何视频")
	}

	created := make([]Item, 0, len(videos))
	content := s.preferences().Content
	for _, video := range videos {
		if video.Bvid == "" {
			continue
		}

		id := fmt.Sprintf("i%d", atomic.AddInt64(&s.seq, 1))
		item := &Item{
			ID:        id,
			State:     StatePending,
			URL:       "https://www.bilibili.com/video/" + video.Bvid,
			Bvid:      video.Bvid,
			Title:     video.Title,
			Cover:     video.Cover,
			CoverRaw:  video.CoverRaw,
			Duration:  video.Duration,
			Content:   content,
			Message:   "等待下载",
			CreatedAt: time.Now().Unix(),
		}

		s.mu.Lock()
		s.items[id] = item
		s.order = append(s.order, id)
		snapshot := *item
		s.mu.Unlock()

		s.emit(snapshot)
		created = append(created, snapshot)
	}

	if len(created) == 0 {
		return nil, errors.New("没有有效的视频")
	}
	s.saveQueue()
	return created, nil
}

// itemURL 读取条目的原始链接。
func (s *Service) itemURL(id string) string {
	s.mu.Lock()
	defer s.mu.Unlock()

	if item, ok := s.items[id]; ok {
		return item.URL
	}
	return ""
}

// itemMetaIfNeeded 只在条目还没有封面时才去查元数据。
// 展开成多条的条目在解析阶段没查过，这里补上；单独一条入队时已经查过，直接跳过。
func (s *Service) itemMetaIfNeeded(id string) *itemMeta {
	s.mu.Lock()
	item, ok := s.items[id]
	need := ok && item.CoverRaw == ""
	s.mu.Unlock()

	if !need {
		return nil
	}
	return s.fetchMeta(s.itemURL(id))
}

// resolveStreams 给批量加入的条目补一次解析，并把清晰度回填到条目上。
func (s *Service) resolveStreams(id string) (*extractors.Data, error) {
	s.updateItem(id, func(item *Item) {
		item.Phase = string(engine.PhaseResolving)
		item.Message = "正在解析清晰度…"
	})

	// 只解析这一条：合集成员的链接要是还去展开合集，拿回来的第一条不是要下的那一条
	data, err := s.resolveData(s.itemURL(id), false)
	if err != nil {
		return nil, err
	}

	// 展开成多条的条目在解析阶段没查过元数据，这里补一次，
	// 封面要用于「封面」产出和下载记录，UP 主与简介用于展示。
	// 网络请求放在锁外面，别占着 s.mu 等接口。
	meta := s.itemMetaIfNeeded(id)

	streams := streamInfos(data[0].Streams)
	prefs := s.preferences()
	selected := pickStreamID(streams, prefs.Quality, prefs.Codec)
	s.mu.Lock()
	item, ok := s.items[id]
	var snapshot Item
	if ok {
		// 缓存解析结果，重试时不用再解析一次
		s.resolved[id] = data[0]
		item.Streams = streams
		item.StreamID = selected
		applyMeta(item, meta)
		snapshot = *item
	}
	s.mu.Unlock()

	// 条目可能中途被移除了，那就只把解析结果返回给下载流程
	if ok {
		s.emit(snapshot)
	}
	return data[0], nil
}
