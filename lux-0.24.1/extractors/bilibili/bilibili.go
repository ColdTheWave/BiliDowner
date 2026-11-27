package bilibili

import (
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/pkg/errors"

	"github.com/iawia002/lux/extractors"
	"github.com/iawia002/lux/parser"
	"github.com/iawia002/lux/request"
	"github.com/iawia002/lux/utils"
)

func init() {
	bilibiliExtractor := New()
	extractors.Register("bilibili", bilibiliExtractor)
	extractors.Register("b23", bilibiliExtractor)
}

const (
	bilibiliAPI        = "https://api.bilibili.com/x/player/playurl?"
	bilibiliBangumiAPI = "https://api.bilibili.com/pgc/player/web/playurl?"
	bilibiliTokenAPI   = "https://api.bilibili.com/x/player/playurl/token?"
)

const referer = "https://www.bilibili.com"

var utoken string

func genAPI(aid, cid, quality int, bvid string, bangumi bool, cookie string) (string, error) {
	var (
		err        error
		baseAPIURL string
		params     string
	)
	if cookie != "" && utoken == "" {
		utoken, err = request.Get(
			fmt.Sprintf("%said=%d&cid=%d", bilibiliTokenAPI, aid, cid),
			referer,
			nil,
		)
		if err != nil {
			return "", err
		}
		var t token
		err = json.Unmarshal([]byte(utoken), &t)
		if err != nil {
			return "", err
		}
		if t.Code != 0 {
			return "", errors.Errorf("cookie error: %s", t.Message)
		}
		utoken = t.Data.Token
	}
	var api string
	if bangumi {
		// The parameters need to be sorted by name
		// qn=0 flag makes the CDN address different every time
		// quality=120(4k) is the highest quality so far
		// fnval 是位掩码，4048 = 16+64+128+256+512+1024+2048，
		// 即同时要 DASH、HDR、4K、杜比音频、杜比视界、8K 与 AV1
		params = fmt.Sprintf(
			"cid=%d&bvid=%s&qn=%d&type=&otype=json&fourk=1&fnver=0&fnval=4048",
			cid, bvid, quality,
		)
		baseAPIURL = bilibiliBangumiAPI
	} else {
		params = fmt.Sprintf(
			"avid=%d&cid=%d&bvid=%s&qn=%d&type=&otype=json&fourk=1&fnver=0&fnval=4048",
			aid, cid, bvid, quality,
		)
		baseAPIURL = bilibiliAPI
	}
	api = baseAPIURL + params
	// bangumi utoken also need to put in params to sign, but the ordinary video doesn't need
	if !bangumi && utoken != "" {
		api = fmt.Sprintf("%s&utoken=%s", api, utoken)
	}
	return api, nil
}

type bilibiliOptions struct {
	url      string
	html     string
	bangumi  bool
	aid      int
	cid      int
	bvid     string
	page     int
	subtitle string
}

func extractBangumi(url, html string, extractOption extractors.Options) ([]*extractors.Data, error) {
	dataString := utils.MatchOneOf(html, `<script\s+id="__NEXT_DATA__"\s+type="application/json"\s*>(.*?)</script\s*>`)[1]
	epArrayString := utils.MatchOneOf(dataString, `"episodes"\s*:\s*(.+?)\s*,\s*"user_status"`)[1]
	fullVideoIdString := utils.MatchOneOf(dataString, `"videoId"\s*:\s*"(ep|ss)(\d+)"`)
	epSsString := fullVideoIdString[1] // "ep" or "ss"
	videoIdString := fullVideoIdString[2]

	var epArray []json.RawMessage
	err := json.Unmarshal([]byte(epArrayString), &epArray)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	var data bangumiData
	for _, jsonByte := range epArray {
		var epInfo bangumiEpData
		err := json.Unmarshal(jsonByte, &epInfo)
		if err != nil {
			return nil, errors.WithStack(err)
		}
		videoId, err := strconv.ParseInt(videoIdString, 10, 0)
		if err != nil {
			return nil, errors.WithStack(err)
		}
		if epInfo.ID == int(videoId) || (epSsString == "ss" && epInfo.TitleFormat == "第1话") {
			data.EpInfo = epInfo
		}
		data.EpList = append(data.EpList, epInfo)
	}

	sort.Slice(data.EpList, func(i, j int) bool {
		return data.EpList[i].EpID < data.EpList[j].EpID
	})

	// ep 链接只下这一话；ss 链接下整季
	if !extractOption.Playlist || strings.Contains(url, "/play/ep") {
		aid := data.EpInfo.Aid
		cid := data.EpInfo.Cid
		bvid := data.EpInfo.BVid
		titleFormat := data.EpInfo.TitleFormat
		longTitle := data.EpInfo.LongTitle
		if aid <= 0 || cid <= 0 || bvid == "" {
			aid = data.EpList[0].Aid
			cid = data.EpList[0].Cid
			bvid = data.EpList[0].BVid
			titleFormat = data.EpList[0].TitleFormat
			longTitle = data.EpList[0].LongTitle
		}
		options := bilibiliOptions{
			url:     url,
			html:    html,
			bangumi: true,
			aid:     aid,
			cid:     cid,
			bvid:    bvid,

			subtitle: fmt.Sprintf("%s %s", titleFormat, longTitle),
		}
		return []*extractors.Data{bilibiliDownload(options, extractOption)}, nil
	}

	// handle bangumi playlist
	needDownloadItems := utils.NeedDownloadList(extractOption.Items, extractOption.ItemStart, extractOption.ItemEnd, len(data.EpList))
	extractedData := make([]*extractors.Data, len(needDownloadItems))
	wgp := utils.NewWaitGroupPool(extractOption.ThreadNumber)
	dataIndex := 0
	for index, u := range data.EpList {
		if !slices.Contains(needDownloadItems, index+1) {
			continue
		}
		wgp.Add()
		id := u.EpID
		if id == 0 {
			id = u.ID
		}
		// html content can't be reused here
		options := bilibiliOptions{
			url:     fmt.Sprintf("https://www.bilibili.com/bangumi/play/ep%d", id),
			bangumi: true,
			aid:     u.Aid,
			cid:     u.Cid,
			bvid:    u.BVid,

			subtitle: fmt.Sprintf("%s %s", u.TitleFormat, u.LongTitle),
		}
		go func(index int, options bilibiliOptions, extractedData []*extractors.Data) {
			defer wgp.Done()
			extractedData[index] = bilibiliDownload(options, extractOption)
		}(dataIndex, options, extractedData)
		dataIndex++
	}
	wgp.Wait()
	return extractedData, nil
}

func getMultiPageData(html string) (*multiPage, error) {
	var data multiPage
	multiPageDataString := utils.MatchOneOf(
		html, `window.__INITIAL_STATE__=(.+?);\(function`,
	)
	if multiPageDataString == nil {
		return &data, errors.New("this page has no playlist")
	}
	err := json.Unmarshal([]byte(multiPageDataString[1]), &data)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	return &data, nil
}

func extractFestival(url, html string, extractOption extractors.Options) ([]*extractors.Data, error) {
	matches := utils.MatchAll(html, "<\\s*script[^>]*>\\s*window\\.__INITIAL_STATE__=([\\s\\S]*?);\\s?\\(function[\\s\\S]*?<\\/\\s*script\\s*>")
	if len(matches) < 1 {
		return nil, errors.WithStack(extractors.ErrURLParseFailed)
	}
	if len(matches[0]) < 2 {
		return nil, errors.New("could not find video in page")
	}

	var festivalData festival
	err := json.Unmarshal([]byte(matches[0][1]), &festivalData)
	if err != nil {
		return nil, errors.WithStack(err)
	}

	options := bilibiliOptions{
		url:  url,
		html: html,
		aid:  festivalData.VideoInfo.Aid,
		bvid: festivalData.VideoInfo.BVid,
		cid:  festivalData.VideoInfo.Cid,
		page: 0,
	}

	return []*extractors.Data{bilibiliDownload(options, extractOption)}, nil
}

func extractNormalVideo(url, html string, extractOption extractors.Options) ([]*extractors.Data, error) {
	pageData, err := getMultiPageData(html)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	// 链接里明确带了 ?p=N 时只下这一 P；否则整条链接的内容都下
	explicitPage := utils.MatchOneOf(url, `\?p=(\d+)`) != nil
	if !extractOption.Playlist || explicitPage {
		// handle URL that has a playlist, mainly for unified titles
		// <h1> tag does not include subtitles
		// bangumi doesn't need this
		pageString := utils.MatchOneOf(url, `\?p=(\d+)`)
		var p int
		if pageString == nil {
			// https://www.bilibili.com/video/av20827366/
			p = 1
		} else {
			// https://www.bilibili.com/video/av20827366/?p=2
			p, _ = strconv.Atoi(pageString[1])
		}

		if len(pageData.VideoData.Pages) < p || p < 1 {
			return nil, errors.WithStack(extractors.ErrURLParseFailed)
		}

		page := pageData.VideoData.Pages[p-1]
		options := bilibiliOptions{
			url:  url,
			html: html,
			aid:  pageData.Aid,
			bvid: pageData.BVid,
			cid:  page.Cid,
			page: p,
		}
		// "part":"" or "part":"Untitled"
		if page.Part == "Untitled" || len(pageData.VideoData.Pages) == 1 {
			options.subtitle = ""
		} else {
			options.subtitle = page.Part
		}
		return []*extractors.Data{bilibiliDownload(options, extractOption)}, nil
	}

	// handle normal video playlist
	if len(pageData.Sections) == 0 {
		// B 站现在很多合辑不再把章节写进页面里的 sections，需要补查一次接口。
		// 补到就按多集处理，补不到再退回分 P。
		if sections := fetchUgcSections(pageData.BVid); len(sections) > 0 {
			pageData.Sections = sections
			return multiEpisodeDownload(url, html, extractOption, pageData)
		}
		// https://www.bilibili.com/video/av20827366/?p=* each video in playlist has different p=?
		return multiPageDownload(url, html, extractOption, pageData)
	}
	// handle another kind of playlist
	// https://www.bilibili.com/video/av*** each video in playlist has different av/bv id
	return multiEpisodeDownload(url, html, extractOption, pageData)
}

// fetchUgcSections 通过 view 接口取视频所属合辑的章节列表。
// 页面里的 sections 经常是空的，接口里的 ugc_season 才是准的。
func fetchUgcSections(bvid string) []multiEpisodeData {
	if bvid == "" {
		return nil
	}

	body, err := request.Get(
		fmt.Sprintf("https://api.bilibili.com/x/web-interface/view?bvid=%s", bvid), referer, nil)
	if err != nil {
		return nil
	}

	var response struct {
		Code int `json:"code"`
		Data struct {
			UgcSeason *struct {
				Title    string `json:"title"`
				Sections []struct {
					Title    string `json:"title"`
					Episodes []struct {
						Aid   int64  `json:"aid"`
						Cid   int64  `json:"cid"`
						Title string `json:"title"`
						BVid  string `json:"bvid"`
						// 每集的时长和封面在这个嵌套字段里，
						// 用来在列表上显示时长和各不相同的封面
						Arc struct {
							Duration int64  `json:"duration"`
							Pic      string `json:"pic"`
						} `json:"arc"`
					} `json:"episodes"`
				} `json:"sections"`
			} `json:"ugc_season"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &response); err != nil || response.Code != 0 {
		return nil
	}
	if response.Data.UgcSeason == nil {
		return nil
	}

	var sections []multiEpisodeData
	for _, section := range response.Data.UgcSeason.Sections {
		episodes := make([]episode, 0, len(section.Episodes))
		for _, item := range section.Episodes {
			episode := episode{
				Aid:   int(item.Aid),
				Cid:   int(item.Cid),
				Title: item.Title,
				BVid:  item.BVid,
			}
			episode.Arc.Duration = int(item.Arc.Duration)
			episode.Arc.Pic = item.Arc.Pic
			episodes = append(episodes, episode)
		}
		if len(episodes) > 0 {
			sections = append(sections, multiEpisodeData{
				Title:       section.Title,
				SeasonTitle: response.Data.UgcSeason.Title,
				Episodes:    episodes,
			})
		}
	}
	return sections
}

// episodeURL 给合辑里的某一集生成它自己的地址。
// 合集展开出来的每一集都有各自的 BV 号，条目必须带上各自的地址，
// 否则重新解析时会全部落回链接里的那一个视频。
func episodeURL(bvid string, aid int) string {
	if bvid != "" {
		return fmt.Sprintf("https://www.bilibili.com/video/%s", bvid)
	}
	return fmt.Sprintf("https://www.bilibili.com/video/av%d", aid)
}

// pageURL 给多 P 的链接补上 ?p=N，理由同上：每一 P 要有各自的地址。
func pageURL(rawURL string, page int) string {
	if page <= 1 {
		return rawURL
	}
	sep := "?"
	if strings.Contains(rawURL, "?") {
		sep = "&"
	}
	return fmt.Sprintf("%s%sp=%d", rawURL, sep, page)
}

// metaOnlyData 组装一份只带基本信息的解析结果，不解析清晰度。
func metaOnlyData(url, title, cover, folder string, duration, aid int) *extractors.Data {
	if title == "" {
		title = url
	}
	return &extractors.Data{
		URL:      url,
		Site:     "哔哩哔哩 bilibili.com",
		Title:    title,
		Type:     extractors.DataTypeVideo,
		Duration: duration,
		Cover:    cover,
		Folder:   folder,
		Aid:      aid,
	}
}

// handle multi episode download
func multiEpisodeDownload(url, html string, extractOption extractors.Options, pageData *multiPage) ([]*extractors.Data, error) {
	// 一个合集下面可以分好几章（子合集），每一章各有各的分集。
	// 这里把所有章摊平成一条列表——只取 Sections[0] 会漏掉后面章节里的视频。
	var episodes []episode
	var folders []string
	for _, section := range pageData.Sections {
		for _, u := range section.Episodes {
			episodes = append(episodes, u)
			folders = append(folders, episodeFolder(section.SeasonTitle, section.Title, u.Title))
		}
	}

	needDownloadItems := utils.NeedDownloadList(extractOption.Items, extractOption.ItemStart, extractOption.ItemEnd, len(episodes))
	extractedData := make([]*extractors.Data, len(needDownloadItems))

	// 只有真的展开出多条时才省掉逐条解析：单独一集走完整解析，
	// 界面上才能列出可选画质。
	if extractOption.MetaOnly && len(episodes) > 1 {
		dataIndex := 0
		for index, u := range episodes {
			if !slices.Contains(needDownloadItems, index+1) {
				continue
			}
			extractedData[dataIndex] = metaOnlyData(
				episodeURL(u.BVid, u.Aid), u.Title, u.Arc.Pic, folders[index], u.Arc.Duration, u.Aid,
			)
			dataIndex++
		}
		return extractedData, nil
	}

	wgp := utils.NewWaitGroupPool(extractOption.ThreadNumber)
	dataIndex := 0
	for index, u := range episodes {
		if !slices.Contains(needDownloadItems, index+1) {
			continue
		}
		wgp.Add()
		options := bilibiliOptions{
			// 每一集用各自的地址与页面，共用第一条的 html 会把标题也带错
			url:      episodeURL(u.BVid, u.Aid),
			aid:      u.Aid,
			bvid:     u.BVid,
			cid:      u.Cid,
			subtitle: fmt.Sprintf("%s P%d", u.Title, index+1),
		}
		go func(index int, folder string, options bilibiliOptions) {
			defer wgp.Done()
			data := bilibiliDownload(options, extractOption)
			if data != nil {
				data.Folder = folder
			}
			extractedData[index] = data
		}(dataIndex, folders[index], options)
		dataIndex++
	}
	wgp.Wait()
	return extractedData, nil
}

// episodeFolder 拼出一集该落在哪个目录：大合集名/子合集名/单集名。
// 哪一级名字为空就跳过；页面数据里拿不到大合集名时，自然退化成两级。
// 用 / 分隔，引擎那边会逐级收拾成合法目录名。
func episodeFolder(season, section, episode string) string {
	parts := make([]string, 0, 3)
	for _, name := range []string{season, section, episode} {
		name = folderSegment(name)
		if name == "" || (len(parts) > 0 && name == parts[len(parts)-1]) {
			continue
		}
		parts = append(parts, name)
	}
	return strings.Join(parts, "/")
}

// folderSegment 把一节名字里的路径分隔符清掉。
// 标题里经常带斜杠（例如「【日系/流行/摇滚】」），留着会被当成多出一层目录。
func folderSegment(name string) string {
	return strings.NewReplacer("/", " ", "\\", " ").Replace(strings.TrimSpace(name))
}

// handle multi page download
func multiPageDownload(url, html string, extractOption extractors.Options, pageData *multiPage) ([]*extractors.Data, error) {
	pages := pageData.VideoData.Pages
	needDownloadItems := utils.NeedDownloadList(extractOption.Items, extractOption.ItemStart, extractOption.ItemEnd, len(pages))
	extractedData := make([]*extractors.Data, len(needDownloadItems))

	// 同上：单独一 P 走完整解析，多 P 才偷懒
	if extractOption.MetaOnly && len(pages) > 1 {
		dataIndex := 0
		for index, u := range pages {
			if !slices.Contains(needDownloadItems, index+1) {
				continue
			}
			title := u.Part
			if title == "" || title == "Untitled" {
				title = fmt.Sprintf("P%d", u.Page)
			}
			// 单 P 直接用视频标题；多 P 在前面带上总标题，和逐条解析时的命名保持一致
			if len(pages) > 1 {
				title = fmt.Sprintf("%s P%d %s", pageData.VideoData.Title, u.Page, title)
			} else {
				title = pageData.VideoData.Title
			}
			// 多 P 属于同一个视频，全部归到一个目录，用视频标题
			extractedData[dataIndex] = metaOnlyData(
				pageURL(url, u.Page), title, pageData.VideoData.Pic,
				pageData.VideoData.Title, u.Duration, pageData.Aid,
			)
			dataIndex++
		}
		return extractedData, nil
	}

	wgp := utils.NewWaitGroupPool(extractOption.ThreadNumber)
	dataIndex := 0
	for index, u := range pages {
		if !slices.Contains(needDownloadItems, index+1) {
			continue
		}
		wgp.Add()
		// 只有一 P 时不加「P1 分P名」后缀，和上面的单集分支保持一致
		subtitle := u.Part
		if len(pages) == 1 {
			subtitle = ""
		}
		options := bilibiliOptions{
			// 每一 P 用带 ?p=N 的地址，重新解析时才不会落回第一 P
			url:      pageURL(url, u.Page),
			html:     html,
			aid:      pageData.Aid,
			bvid:     pageData.BVid,
			cid:      u.Cid,
			subtitle: subtitle,
			page:     u.Page,
		}
		go func(index int, options bilibiliOptions, extractedData []*extractors.Data) {
			defer wgp.Done()
			extractedData[index] = bilibiliDownload(options, extractOption)
		}(dataIndex, options, extractedData)
		dataIndex++
	}
	wgp.Wait()
	return extractedData, nil
}

type extractor struct{}

// New returns a bilibili extractor.
func New() extractors.Extractor {
	return &extractor{}
}

// Extract is the main function to extract the data.
func (e *extractor) Extract(url string, option extractors.Options) ([]*extractors.Data, error) {
	// set thread number to 1 manually to avoid http 412 error
	option.ThreadNumber = 1

	// 课程走 pugv 接口，不需要先取页面 HTML
	if strings.Contains(url, "cheese") {
		return extractPugv(url, option)
	}

	html, err := request.Get(url, referer, nil)
	if err != nil {
		return nil, errors.WithStack(err)
	}

	if strings.Contains(url, "bangumi") {
		// handle bangumi
		return extractBangumi(url, html, option)
	} else if strings.Contains(url, "festival") {
		return extractFestival(url, html, option)
	} else {
		// handle normal video
		return extractNormalVideo(url, html, option)
	}
}

// bilibiliDownload is the download function for a single URL
func bilibiliDownload(options bilibiliOptions, extractOption extractors.Options) *extractors.Data {
	var (
		err  error
		html string
	)
	if options.html != "" {
		// reuse html string, but this can't be reused in case of playlist
		html = options.html
	} else {
		html, err = request.Get(options.url, referer, nil)
		if err != nil {
			return extractors.EmptyData(options.url, err)
		}
	}

	// Get "accept_quality" and "accept_description"
	// "accept_description":["超高清 8K","超清 4K","高清 1080P+","高清 1080P","高清 720P","清晰 480P","流畅 360P"],
	// "accept_quality":[127，120,112,80,48,32,16],
	api, err := genAPI(options.aid, options.cid, 127, options.bvid, options.bangumi, extractOption.Cookie)
	if err != nil {
		return extractors.EmptyData(options.url, err)
	}
	jsonString, err := request.Get(api, referer, nil)
	if err != nil {
		return extractors.EmptyData(options.url, err)
	}

	var data dash
	err = json.Unmarshal([]byte(jsonString), &data)
	if err != nil {
		return extractors.EmptyData(options.url, err)
	}
	var dashData dashInfo
	if data.Data.Description == nil {
		dashData = data.Result
	} else {
		dashData = data.Data
	}

	audioPart, audioLabel, err := pickAudio(dashData.Streams)
	if err != nil {
		return extractors.EmptyData(options.url, err)
	}

	streams := make(map[string]*extractors.Stream, len(dashData.Quality))
	for _, stream := range dashData.Streams.Video {
		s, err := request.Size(stream.BaseURL, referer)
		if err != nil {
			return extractors.EmptyData(options.url, err)
		}
		parts := make([]*extractors.Part, 0, 2)
		parts = append(parts, &extractors.Part{
			URL:  stream.BaseURL,
			Size: s,
			Ext:  getExtFromMimeType(stream.MimeType),
		})
		if audioPart != nil {
			parts = append(parts, audioPart)
		}
		var size int64
		for _, part := range parts {
			size += part.Size
		}
		id := fmt.Sprintf("%d-%d", stream.ID, stream.Codecid)
		streams[id] = &extractors.Stream{
			Parts:   parts,
			Size:    size,
			Quality: fmt.Sprintf("%s %s", qualityString[stream.ID], stream.Codecs),
			Audio:   audioLabel,
		}
		if audioPart != nil {
			streams[id].NeedMux = true
		}
	}

	for _, durl := range dashData.DURLs {
		var ext string
		switch dashData.DURLFormat {
		case "flv", "flv480":
			ext = "flv"
		case "mp4", "hdmp4": // nolint
			ext = "mp4"
		}

		parts := make([]*extractors.Part, 0, 1)
		parts = append(parts, &extractors.Part{
			URL:  durl.URL,
			Size: durl.Size,
			Ext:  ext,
		})

		streams[strconv.Itoa(dashData.CurQuality)] = &extractors.Stream{
			Parts:   parts,
			Size:    durl.Size,
			Quality: qualityString[dashData.CurQuality],
		}
	}

	// get the title
	doc, err := parser.GetDoc(html)
	if err != nil {
		return extractors.EmptyData(options.url, err)
	}
	title := parser.Title(doc)
	if options.subtitle != "" {
		pageString := ""
		if options.page > 0 {
			pageString = fmt.Sprintf("P%d ", options.page)
		}
		if extractOption.EpisodeTitleOnly {
			title = fmt.Sprintf("%s%s", pageString, options.subtitle)
		} else {
			title = fmt.Sprintf("%s %s%s", title, pageString, options.subtitle)
		}
	}

	return &extractors.Data{
		Site:     "哔哩哔哩 bilibili.com",
		Title:    title,
		Type:     extractors.DataTypeVideo,
		Duration: dashData.Streams.Duration,
		Aid:      options.aid,
		Streams:  streams,
		Captions: map[string]*extractors.CaptionPart{
			"danmaku": {
				Part: extractors.Part{
					URL: fmt.Sprintf("https://comment.bilibili.com/%d.xml", options.cid),
					Ext: "xml",
				},
			},
			"subtitle": getSubTitleCaptionPart(options.aid, options.cid),
		},
		URL: options.url,
	}
}

// preferredAudio 是用户偏好的音轨 id，0 表示不指定、按默认优先级挑。
var preferredAudio atomic.Int64

// SetPreferredAudio 指定优先使用的音轨 id：
// 30216 低 / 30232 中 / 30280 高 / 30250 杜比全景声 / 30251 Hi-Res 无损。
// 传 0 表示恢复默认优先级（无损 > 杜比 > 码率最高）。
func SetPreferredAudio(id int) {
	preferredAudio.Store(int64(id))
}

// findAudioByID 在 DASH 的各路音轨里找指定 id 的那一条。
// 无损与杜比是独立的字段，要单独找。
func findAudioByID(streams dashStreams, id int) *dashStream {
	for index := range streams.Audio {
		if streams.Audio[index].ID == id {
			return &streams.Audio[index]
		}
	}
	if streams.Dolby != nil {
		for index := range streams.Dolby.Audio {
			if streams.Dolby.Audio[index].ID == id {
				return &streams.Dolby.Audio[index]
			}
		}
	}
	if streams.Flac != nil && streams.Flac.Audio != nil && streams.Flac.Audio.ID == id {
		return streams.Flac.Audio
	}
	return nil
}

// pickAudio 按「Hi-Res 无损 > 杜比全景声 > 码率最高」的优先级挑一条音轨。
// 用户在设置里指定了音质时优先用指定的那一条。
// 返回的字符串是音轨描述，用于界面上展示；没有音轨时返回空。
func pickAudio(streams dashStreams) (*extractors.Part, string, error) {
	var chosen *dashStream
	if wanted := int(preferredAudio.Load()); wanted != 0 {
		chosen = findAudioByID(streams, wanted)
	}
	if chosen == nil {
		switch {
		case streams.Flac != nil && streams.Flac.Audio != nil:
			chosen = streams.Flac.Audio
		case streams.Dolby != nil && len(streams.Dolby.Audio) > 0:
			chosen = &streams.Dolby.Audio[0]
		default:
			bandwidth := 0
			for index := range streams.Audio {
				if streams.Audio[index].Bandwidth > bandwidth {
					bandwidth = streams.Audio[index].Bandwidth
					chosen = &streams.Audio[index]
				}
			}
		}
	}
	if chosen == nil {
		return nil, "", nil
	}

	size, err := request.Size(chosen.BaseURL, referer)
	if err != nil {
		return nil, "", err
	}

	ext := "m4a"
	switch chosen.ID {
	case 30251:
		ext = "flac"
	case 30250:
		ext = "ec3"
	}

	label := audioQualityString[chosen.ID]
	if label == "" {
		label = "普通音质"
	}
	return &extractors.Part{URL: chosen.BaseURL, Size: size, Ext: ext, Audio: true}, label, nil
}

func getExtFromMimeType(mimeType string) string {
	exts := strings.Split(mimeType, "/")
	if len(exts) == 2 {
		return exts[1]
	}
	return "mp4"
}

func getSubTitleCaptionPart(aid int, cid int) *extractors.CaptionPart {
	jsonString, err := request.Get(
		fmt.Sprintf("http://api.bilibili.com/x/player/wbi/v2?aid=%d&cid=%d", aid, cid), referer, nil,
	)
	if err != nil {
		return nil
	}
	stu := bilibiliWebInterface{}
	err = json.Unmarshal([]byte(jsonString), &stu)
	if err != nil || len(stu.Data.SubtitleInfo.SubtitleList) == 0 {
		return nil
	}
	return &extractors.CaptionPart{
		Part: extractors.Part{
			URL: fmt.Sprintf("https:%s", stu.Data.SubtitleInfo.SubtitleList[0].SubtitleUrl),
			Ext: "srt",
		},
		Transform: subtitleTransform,
	}
}

func subtitleTransform(body []byte) ([]byte, error) {
	bytes := ""
	captionData := bilibiliSubtitleFormat{}
	err := json.Unmarshal(body, &captionData)
	if err != nil {
		return nil, errors.WithStack(err)
	}

	for i := 0; i < len(captionData.Body); i++ {
		bytes += fmt.Sprintf("%d\n%s --> %s\n%s\n\n",
			i,
			time.Unix(0, int64(captionData.Body[i].From*1000)*int64(time.Millisecond)).UTC().Format("15:04:05.000"),
			time.Unix(0, int64(captionData.Body[i].To*1000)*int64(time.Millisecond)).UTC().Format("15:04:05.000"),
			captionData.Body[i].Content,
		)
	}
	return []byte(bytes), nil
}
