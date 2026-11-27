package bilibili

// {"code":0,"message":"0","ttl":1,"data":{"token":"aaa"}}
// {"code":-101,"message":"账号未登录","ttl":1}
type tokenData struct {
	Token string `json:"token"`
}

type token struct {
	Code    int       `json:"code"`
	Message string    `json:"message"`
	Data    tokenData `json:"data"`
}

type bangumiEpData struct {
	Aid         int    `json:"aid"`
	Cid         int    `json:"cid"`
	BVid        string `json:"bvid"`
	ID          int    `json:"id"`
	EpID        int    `json:"ep_id"`
	TitleFormat string `json:"titleFormat"`
	LongTitle   string `json:"long_title"`
}

type bangumiData struct {
	EpInfo bangumiEpData   `json:"epInfo"`
	EpList []bangumiEpData `json:"epList"`
}

type videoPagesData struct {
	Cid      int    `json:"cid"`
	Part     string `json:"part"`
	Page     int    `json:"page"`
	Duration int    `json:"duration"`
}

type multiPageVideoData struct {
	Title string           `json:"title"`
	Pic   string           `json:"pic"`
	Pages []videoPagesData `json:"pages"`
}

type episode struct {
	Aid   int    `json:"aid"`
	Cid   int    `json:"cid"`
	Title string `json:"title"`
	BVid  string `json:"bvid"`
	// Arc 里带着这一集自己的信息，合辑接口才有
	Arc struct {
		Duration int    `json:"duration"`
		Pic      string `json:"pic"`
	} `json:"arc"`
}

type multiEpisodeData struct {
	Seasionid int `json:"season_id"`
	// Title 是这一章的名字（子合集）。一个合集下面可以分好几章。
	Title string `json:"title"`
	// SeasonTitle 是所属大合集的名字。
	// 页面数据里只有章节名，没有大合集名；从 view 接口补查章节时才拿得到。
	SeasonTitle string    `json:"-"`
	Episodes    []episode `json:"episodes"`
}

type multiPage struct {
	Aid       int                `json:"aid"`
	BVid      string             `json:"bvid"`
	Sections  []multiEpisodeData `json:"sections"`
	VideoData multiPageVideoData `json:"videoData"`
}

type dashStream struct {
	ID        int    `json:"id"`
	BaseURL   string `json:"baseUrl"`
	Bandwidth int    `json:"bandwidth"`
	MimeType  string `json:"mimeType"`
	Codecid   int    `json:"codecid"`
	Codecs    string `json:"codecs"`
}

type dashStreams struct {
	// Duration 是这条流的总时长（秒），播放地址接口顺带给出来的
	Duration int          `json:"duration"`
	Video    []dashStream `json:"video"`
	Audio    []dashStream `json:"audio"`
	// Dolby 是杜比全景声音轨，audio 字段是数组
	Dolby *dolbyStreams `json:"dolby"`
	// Flac 是 Hi-Res 无损音轨，audio 字段是单个对象而不是数组
	Flac *flacStreams `json:"flac"`
}

type dolbyStreams struct {
	Audio []dashStream `json:"audio"`
}

type flacStreams struct {
	Audio *dashStream `json:"audio"`
}

type dashInfo struct {
	CurQuality  int         `json:"quality"`
	Description []string    `json:"accept_description"`
	Quality     []int       `json:"accept_quality"`
	Streams     dashStreams `json:"dash"`
	DURLFormat  string      `json:"format"`
	DURLs       []dURL      `json:"durl"`
}

type dURL struct {
	URL  string `json:"url"`
	Size int64  `json:"size"`
}

type dash struct {
	Code    int      `json:"code"`
	Message string   `json:"message"`
	Data    dashInfo `json:"data"`
	Result  dashInfo `json:"result"`
}

var qualityString = map[int]string{
	127: "超高清 8K",
	126: "杜比视界",
	125: "真彩 HDR",
	120: "超清 4K",
	116: "高清 1080P60",
	112: "高清 1080P+",
	80:  "高清 1080P",
	74:  "高清 720P60",
	64:  "高清 720P",
	48:  "高清 720P",
	32:  "清晰 480P",
	16:  "流畅 360P",
	15:  "流畅 360P",
	6:   "极速 240P",
}

// audioQualityString 是音轨 id 对应的名称。
var audioQualityString = map[int]string{
	30216: "低质量",
	30232: "中质量",
	30280: "高质量",
	30250: "杜比全景声",
	30251: "Hi-Res 无损",
}

type subtitleData struct {
	From     float32 `json:"from"`
	To       float32 `json:"to"`
	Location int     `json:"location"`
	Content  string  `json:"content"`
}

type bilibiliSubtitleFormat struct {
	FontSize        float32        `json:"font_size"`
	FontColor       string         `json:"font_color"`
	BackgroundAlpha float32        `json:"background_alpha"`
	BackgroundColor string         `json:"background_color"`
	Stroke          string         `json:"Stroke"`
	Body            []subtitleData `json:"body"`
}

type subtitleProperty struct {
	ID          int64  `json:"id"`
	Lan         string `json:"lan"`
	LanDoc      string `json:"lan_doc"`
	SubtitleUrl string `json:"subtitle_url"`
}

type subtitleInfo struct {
	AllowSubmit  bool               `json:"allow_submit"`
	SubtitleList []subtitleProperty `json:"subtitles"`
}

type bilibiliWebInterfaceData struct {
	Bvid         string       `json:"bvid"`
	SubtitleInfo subtitleInfo `json:"subtitle"`
}

type bilibiliWebInterface struct {
	Code int                      `json:"code"`
	Data bilibiliWebInterfaceData `json:"data"`
}

type festival struct {
	VideoSections []struct {
		Id    int64  `json:"id"`
		Title string `json:"title"`
		Type  int    `json:"type"`
	} `json:"videoSections"`
	Episodes  []episode `json:"episodes"`
	VideoInfo struct {
		Aid   int    `json:"aid"`
		BVid  string `json:"bvid"`
		Cid   int    `json:"cid"`
		Title string `json:"title"`
		Desc  string `json:"desc"`
		Pages []struct {
			Cid       int    `json:"cid"`
			Duration  int    `json:"duration"`
			Page      int    `json:"page"`
			Part      string `json:"part"`
			Dimension struct {
				Width  int `json:"width"`
				Height int `json:"height"`
				Rotate int `json:"rotate"`
			} `json:"dimension"`
		} `json:"pages"`
	} `json:"videoInfo"`
}
