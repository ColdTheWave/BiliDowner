package bilibili

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"

	"github.com/pkg/errors"

	"github.com/iawia002/lux/extractors"
	"github.com/iawia002/lux/request"
	"github.com/iawia002/lux/utils"
)

// 课程（cheese）走 pugv 系列接口，和主站有两处不同，很容易踩：
//   - 数据放在顶层 data 字段里（pgc 番剧接口是 result）
//   - DASH 流用 snake_case 的 base_url，主站是 camelCase 的 baseUrl
const (
	pugvSeasonAPI  = "https://api.bilibili.com/pugv/view/web/season?"
	pugvPlayURLAPI = "https://api.bilibili.com/pugv/player/web/playurl?"
	pugvReferer    = "https://www.bilibili.com/cheese/"
)

var (
	pugvSeasonPattern = regexp.MustCompile(`/cheese/play/ss(\d+)`)
	pugvEpPattern     = regexp.MustCompile(`/cheese/play/ep(\d+)`)
)

// pugvStream 是课程 DASH 里的一路流，字段名是下划线风格。
type pugvStream struct {
	ID        int    `json:"id"`
	BaseURL   string `json:"base_url"`
	Bandwidth int    `json:"bandwidth"`
	Codecs    string `json:"codecs"`
	Codecid   int    `json:"codecid"`
	MimeType  string `json:"mime_type"`
}

// pugvEpisode 是课程里的一章。
type pugvEpisode struct {
	Aid      int64  `json:"aid"`
	Cid      int64  `json:"cid"`
	ID       int64  `json:"id"`
	Title    string `json:"title"`
	Duration int    `json:"duration"`
	Cover    string `json:"cover"`
	Index    int    `json:"index"`
	Label    string `json:"label"`
}

type pugvSeasonResponse struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    struct {
		SeasonID int64         `json:"season_id"`
		Title    string        `json:"title"`
		Cover    string        `json:"cover"`
		EpCount  int           `json:"ep_count"`
		Episodes []pugvEpisode `json:"episodes"`
	} `json:"data"`
}

type pugvPlayURLResponse struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    struct {
		Quality int `json:"quality"`
		Dash    struct {
			Video []pugvStream `json:"video"`
			Audio []pugvStream `json:"audio"`
		} `json:"dash"`
	} `json:"data"`
}

// parsePugvURL 从课程链接里解析课程号与单集号，解析不出来的是 0。
func parsePugvURL(rawURL string) (seasonID, epID int64) {
	if match := pugvSeasonPattern.FindStringSubmatch(rawURL); len(match) > 1 {
		seasonID, _ = strconv.ParseInt(match[1], 10, 64)
	}
	if match := pugvEpPattern.FindStringSubmatch(rawURL); len(match) > 1 {
		epID, _ = strconv.ParseInt(match[1], 10, 64)
	}
	return seasonID, epID
}

// extractPugv 解析课程链接，每一章返回一条 Data。
func extractPugv(url string, extractOption extractors.Options) ([]*extractors.Data, error) {
	seasonID, epID := parsePugvURL(url)
	if seasonID == 0 && epID == 0 {
		return nil, errors.New(
			"无法从链接里解析出课程号，请使用 www.bilibili.com/cheese/play/ss123 或 ep123 形式的链接",
		)
	}

	query := "season_id=" + strconv.FormatInt(seasonID, 10)
	if seasonID == 0 {
		query = "ep_id=" + strconv.FormatInt(epID, 10)
	}
	body, err := request.Get(pugvSeasonAPI+query, pugvReferer, nil)
	if err != nil {
		return nil, errors.WithStack(err)
	}

	var season pugvSeasonResponse
	if err := json.Unmarshal([]byte(body), &season); err != nil {
		return nil, errors.WithStack(err)
	}
	if season.Code != 0 {
		return nil, errors.Errorf("获取课程信息失败：%d %s", season.Code, season.Message)
	}
	if len(season.Data.Episodes) == 0 {
		return nil, errors.New("这个课程里没有可下载的章节")
	}

	episodes := season.Data.Episodes
	sort.Slice(episodes, func(i, j int) bool { return episodes[i].Index < episodes[j].Index })

	if epID != 0 {
		// 单集链接只下这一集
		filtered := make([]pugvEpisode, 0, 1)
		for _, episode := range episodes {
			if episode.ID == epID {
				filtered = append(filtered, episode)
			}
		}
		if len(filtered) == 0 {
			return nil, errors.Errorf("课程里找不到编号为 %d 的章节", epID)
		}
		episodes = filtered
	} else {
		// 整季链接和番剧一样支持区间与选集
		wanted := utils.NeedDownloadList(
			extractOption.Items, extractOption.ItemStart, extractOption.ItemEnd, len(episodes))
		filtered := make([]pugvEpisode, 0, len(wanted))
		for index, episode := range episodes {
			if slices.Contains(wanted, index+1) {
				filtered = append(filtered, episode)
			}
		}
		episodes = filtered
	}
	if len(episodes) == 0 {
		return nil, errors.New("按当前的选集条件没有匹配到任何章节")
	}

	extracted := make([]*extractors.Data, 0, len(episodes))
	for _, episode := range episodes {
		extracted = append(extracted, pugvDownload(season.Data.Title, episode, extractOption))
	}
	return extracted, nil
}

// pugvDownload 取某一章的播放地址并组装成 Data。
func pugvDownload(
	seasonTitle string, episode pugvEpisode, extractOption extractors.Options,
) *extractors.Data {
	title := episode.Title
	if seasonTitle != "" && !extractOption.EpisodeTitleOnly {
		title = fmt.Sprintf("%s %s", seasonTitle, episode.Title)
	}

	// 先把标题、链接、弹幕装好；取播放地址失败时只补一个 Err，
	// 这样界面仍然能说明是哪一章出的问题。
	data := &extractors.Data{
		Site:    "哔哩哔哩 bilibili.com",
		Title:   title,
		Type:    extractors.DataTypeVideo,
		Streams: map[string]*extractors.Stream{},
		URL:     fmt.Sprintf("https://www.bilibili.com/cheese/play/ep%d", episode.ID),
		Cover:   episode.Cover,
		// 整门课程归到一个目录，用课程名
		Folder: seasonTitle,
		Captions: map[string]*extractors.CaptionPart{
			"danmaku": {
				Part: extractors.Part{
					URL: fmt.Sprintf("https://comment.bilibili.com/%d.xml", episode.Cid),
					Ext: "xml",
				},
			},
		},
	}
	fail := func(err error) *extractors.Data {
		data.Err = err
		return data
	}

	api := fmt.Sprintf(
		"%savid=%d&cid=%d&ep_id=%d&qn=127&fnver=0&fnval=4048&fourk=1",
		pugvPlayURLAPI, episode.Aid, episode.Cid, episode.ID,
	)
	body, err := request.Get(api, pugvReferer, nil)
	if err != nil {
		return fail(errors.WithStack(err))
	}

	var response pugvPlayURLResponse
	if err := json.Unmarshal([]byte(body), &response); err != nil {
		return fail(errors.WithStack(err))
	}
	if response.Code != 0 {
		// 付费章节没买会走到这里
		return fail(errors.Errorf(
			"获取播放地址失败：%d %s（付费章节需要先在网页端购买）",
			response.Code, response.Message))
	}
	if len(response.Data.Dash.Video) == 0 {
		return fail(errors.New("这个章节没有返回可下载的视频流"))
	}

	audioPart, audioLabel, err := pickPugvAudio(response.Data.Dash.Audio)
	if err != nil {
		return fail(err)
	}

	for _, stream := range response.Data.Dash.Video {
		size, err := request.Size(stream.BaseURL, pugvReferer)
		if err != nil {
			return fail(err)
		}

		parts := make([]*extractors.Part, 0, 2)
		parts = append(parts, &extractors.Part{
			URL:  stream.BaseURL,
			Size: size,
			Ext:  getExtFromMimeType(stream.MimeType),
		})
		if audioPart != nil {
			parts = append(parts, audioPart)
		}
		var total int64
		for _, part := range parts {
			total += part.Size
		}

		id := fmt.Sprintf("%d-%d", stream.ID, stream.Codecid)
		data.Streams[id] = &extractors.Stream{
			Parts:   parts,
			Size:    total,
			Quality: fmt.Sprintf("%s %s", qualityString[stream.ID], stream.Codecs),
			Audio:   audioLabel,
		}
		if audioPart != nil {
			data.Streams[id].NeedMux = true
		}
	}
	return data
}

// pickPugvAudio 按码率挑一路音轨，返回音轨零件与描述。
func pickPugvAudio(streams []pugvStream) (*extractors.Part, string, error) {
	var chosen *pugvStream
	bandwidth := 0
	for index := range streams {
		if streams[index].Bandwidth > bandwidth {
			bandwidth = streams[index].Bandwidth
			chosen = &streams[index]
		}
	}
	if chosen == nil || chosen.BaseURL == "" {
		return nil, "", nil
	}

	size, err := request.Size(chosen.BaseURL, pugvReferer)
	if err != nil {
		return nil, "", err
	}

	label := audioQualityString[chosen.ID]
	if label == "" {
		label = "普通音质"
	}
	return &extractors.Part{URL: chosen.BaseURL, Size: size, Ext: "m4a"}, label, nil
}
