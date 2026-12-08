// Package service 是暴露给 Wails 前端的接口层，负责解析、队列编排与事件推送。
//
// 列表模型分三个状态组，对应界面上的三个标签页：
//
//	待下载  -> pending
//	下载中  -> downloading / failed / canceled
//	已下载  -> done
package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/iawia002/lux/extractors"
	"github.com/iawia002/lux/request"
	"github.com/wailsapp/wails/v2/pkg/runtime"

	// 注册解析器。Lux 的解析器靠 init() 自注册，这里不引入的话
	// extractors.Extract 会因为找不到解析器而空指针崩溃。
	_ "github.com/iawia002/lux/extractors/bilibili"
	_ "github.com/iawia002/lux/extractors/universal"

	"bilidowner/backend/bilibili"
	"bilidowner/backend/engine"
	"bilidowner/backend/merger"
	"bilidowner/backend/netx"
	"bilidowner/backend/store"
)

// EventItemUpdate 是条目状态变更事件，前端通过 runtime.EventsOn 订阅。
const EventItemUpdate = "item:update"

// resolveTimeout 是单次解析的超时时间。
// 分 P 视频、番剧整季、课程整季会逐个章节串行解析，条目多时耗时较长。
const resolveTimeout = 180 * time.Second

// historyLimit 是启动时最多回显多少条历史记录。
const historyLimit = 500

// ItemState 表示条目所处状态。
type ItemState string

const (
	// StatePending 已解析，等待下载。
	StatePending ItemState = "pending"
	// StateDownloading 正在下载或合并。
	StateDownloading ItemState = "downloading"
	// StateDone 已下载完成。
	StateDone ItemState = "done"
	// StateFailed 下载失败。
	StateFailed ItemState = "failed"
	// StateCanceled 已被取消。
	StateCanceled ItemState = "canceled"
)

// StreamInfo 是暴露给界面的清晰度信息。
type StreamInfo struct {
	ID      string `json:"id"`
	Quality string `json:"quality"`
	Size    int64  `json:"size"`
	Ext     string `json:"ext"`
	// Audio 是音轨描述，例如「Hi-Res 无损」，可能为空。
	Audio string `json:"audio"`
}

// Content 是「下载内容」的勾选项，勾中的项会在下载时一并产出。
//
// 分两类：画面与声音决定产出哪些媒体文件，其余是跟着视频走的附属素材。
// 视频与音频在 B 站是分开的两路，所以「有声视频 / 无声视频 / 音频」互有取舍。
type Content struct {
	// 附属素材
	Cover       bool `json:"cover"`       // 封面原图
	NFO         bool `json:"nfo"`         // NFO 刮削文件
	DanmakuXML  bool `json:"danmakuXml"`  // 弹幕原始 XML
	DanmakuASS  bool `json:"danmakuAss"`  // 弹幕转 ASS
	SubtitleSRT bool `json:"subtitleSrt"` // 字幕转 SRT

	// 媒体产出
	AudioMP3    bool `json:"audioMp3"`    // 音频，转成 mp3（要重新编码）
	AudioAAC    bool `json:"audioAac"`    // 音频，原编码直接导出
	VideoSilent bool `json:"videoSilent"` // 无声视频，只要画面
	VideoSound  bool `json:"videoSound"`  // 有声视频，画面与声音混流
}

// DefaultContent 是新建条目的默认勾选：封面 + 有声视频。
// 弹幕、字幕这些默认不勾，需要时在「下载内容」面板里加上。
func DefaultContent() Content {
	return Content{Cover: true, VideoSound: true}
}

// IsZero 判断是不是一个都没勾。
// 用来区分「老版本存的配置里没有这些字段」和「用户主动全不勾」。
func (c Content) IsZero() bool {
	return c == Content{}
}

// Outputs 把勾选拆成引擎要的媒体产出与附属素材。
func (c Content) Outputs() engine.Outputs {
	return engine.Outputs{
		VideoSound:  c.VideoSound,
		VideoSilent: c.VideoSilent,
		AudioAAC:    c.AudioAAC,
		AudioMP3:    c.AudioMP3,
	}
}

// Item 是列表中的一个条目，会被序列化后推送给前端。
type Item struct {
	ID    string    `json:"id"`
	State ItemState `json:"state"`
	URL   string    `json:"url"`
	Bvid  string    `json:"bvid"`
	// Aid 是 av 号，界面上用 av 链接进来的也能对上同一集。
	Aid int `json:"aid"`

	// 视频信息
	Title    string       `json:"title"`
	Cover    string       `json:"cover"`
	CoverRaw string       `json:"coverRaw"`
	Owner    string       `json:"owner"`
	Duration int          `json:"duration"`
	PubDate  int64        `json:"pubDate"`
	Desc     string       `json:"desc"`
	Streams  []StreamInfo `json:"streams"`
	StreamID string       `json:"streamId"`
	// Content 是勾选要下载的附属素材。
	Content Content `json:"content"`
	// Folder 是这条下载后放进哪个目录（合集名 / 多 P 视频标题 / 课程名）。
	// 为空表示这条自己一个目录，目录名就用命名规则渲染出来的名字。
	Folder string `json:"folder"`
	// HistoryID 是这条记录在下载历史库里的 id，为空表示还没入库。
	// 历史条目的 ID 与 HistoryID 相同；本次会话新下载的条目只有 HistoryID 是新生成的。
	HistoryID string `json:"-"`

	// 下载进度
	Phase      string  `json:"phase"`
	Percent    float64 `json:"percent"`
	Downloaded int64   `json:"downloaded"`
	Total      int64   `json:"total"`
	Speed      float64 `json:"speed"`
	ETA        int64   `json:"eta"`
	Message    string  `json:"message"`
	FilePath   string  `json:"filePath"`
	Error      string  `json:"error"`
	CreatedAt  int64   `json:"createdAt"`
}

// Service 是前端可调用的接口集合。
type Service struct {
	ctx    context.Context
	client *netx.Client
	// signer 给需要 wbi 签名的接口（UP 主投稿等）生成签名，内部带密钥缓存。
	signer *bilibili.Signer
	// store 保存下载历史，打不开时为 nil，此时历史不落盘。
	store  *store.Store
	merger merger.Merger

	// prefsMu 保护 prefs：扫码登录与保存设置会写它，下载任务会读它。
	prefsMu sync.RWMutex
	prefs   Preferences

	mu    sync.Mutex
	items map[string]*Item
	order []string
	// staged 是刚解析出来、还没被确认加入的条目，见 stagedPick
	staged *stagedPick
	// downloadSlots 限制同时下载的任务数，见 maxParallelTasks。
	downloadSlots chan struct{}
	// resolved 保存条目对应的解析结果，只在内存里，不参与序列化。
	resolved map[string]*extractors.Data
	cancel   map[string]context.CancelFunc
	seq      int64
}

// preferences 返回设置的快照，避免并发读写同一个结构体。
func (s *Service) preferences() Preferences {
	s.prefsMu.RLock()
	defer s.prefsMu.RUnlock()
	return s.prefs
}

// updatePreferences 在锁内修改设置，并返回修改后的完整快照供落盘使用。
func (s *Service) updatePreferences(mutate func(*Preferences)) Preferences {
	s.prefsMu.Lock()
	defer s.prefsMu.Unlock()

	mutate(&s.prefs)
	return s.prefs
}

// maxParallelTasks 是同时下载的任务数上限。
// B 站对短时间内的并发请求有风控，一次加入几百条时不能全部一起开跑；
// 单个任务内部再按设置里的「并发数」开几路分片。
const maxParallelTasks = 3

// New 创建服务。
func New() *Service {
	client := netx.New()
	s := &Service{
		client:        client,
		signer:        bilibili.NewSigner(client),
		merger:        defaultMerger(),
		items:         make(map[string]*Item),
		resolved:      make(map[string]*extractors.Data),
		cancel:        make(map[string]context.CancelFunc),
		downloadSlots: make(chan struct{}, maxParallelTasks),
	}
	s.prefs = loadPreferences()
	s.client.SetCookie(s.prefs.Cookie)
	s.syncRequestOptions()
	s.applyNetworkOptions()

	// 历史记录打不开不影响下载，退化成不落盘就行
	if path, err := historyPath(); err == nil {
		if history, err := store.Open(path); err == nil {
			s.store = history
		}
	}
	return s
}

// Startup 由 Wails 在应用启动时调用。
func (s *Service) Startup(ctx context.Context) {
	s.ctx = ctx
	s.syncRequestOptions()
	// 先还原历史（已下载），再还原待下载队列，这样列表顺序和上次退出时一致
	s.loadHistory()
	s.loadQueue()
}

// loadHistory 把历史记录还原成「已下载」条目。
func (s *Service) loadHistory() {
	if s.store == nil {
		return
	}
	records, err := s.store.List(historyLimit)
	if err != nil {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	// store 按完成时间倒序返回，倒着放进来，这样 ListItems 反转后最新的仍在最前
	for i := len(records) - 1; i >= 0; i-- {
		record := records[i]
		if _, ok := s.items[record.ID]; ok {
			continue
		}
		// 历史库里存的是原图地址，早期记录还是 http://。
		// webview 会拦掉 http 子资源（封面变成空白），所以这里统一转成 https，
		// 顺便换成缩略图——原图动辄几百 KB，列表里没必要全尺寸拉。
		coverRaw := bilibili.ThumbURL(record.Cover, 0, 0)
		s.items[record.ID] = &Item{
			ID:         record.ID,
			HistoryID:  record.ID,
			State:      StateDone,
			Phase:      string(engine.PhaseDone),
			URL:        record.URL,
			Bvid:       record.Bvid,
			Title:      record.Title,
			Cover:      bilibili.ThumbURL(coverRaw, 320, 180),
			CoverRaw:   coverRaw,
			Owner:      record.Owner,
			Duration:   record.Duration,
			FilePath:   record.FilePath,
			Downloaded: record.FileSize,
			Total:      record.FileSize,
			Percent:    100,
			Content:    DefaultContent(),
			Message:    "下载完成",
			CreatedAt:  record.Finished,
		}
		s.order = append(s.order, record.ID)
	}
}

// baseContext 在没有 Wails 注入上下文时（例如测试）也能安全使用。
func (s *Service) baseContext() context.Context {
	if s.ctx != nil {
		return s.ctx
	}
	return context.Background()
}

func (s *Service) emit(item Item) {
	if s.ctx != nil {
		runtime.EventsEmit(s.ctx, EventItemUpdate, item)
	}
}

// syncRequestOptions 把凭证同步给 Lux 的 request 包。
// Lux 用包级全局变量保存请求配置，下载走的是我们自己的客户端，两边都要设置。
func (s *Service) syncRequestOptions() {
	prefs := s.preferences()
	request.SetOptions(request.Options{
		RetryTimes: prefs.RetryTimes,
		Cookie:     prefs.Cookie,
		UserAgent:  netx.DefaultUserAgent,
		Silent:     true,
		Proxy:      prefs.Proxy,
	})
}

/* ---------- 列表操作 ---------- */

// pickStreamID 按设置里的默认画质与编码偏好挑一条流。
//
// 画质是上限：取不高于目标档位里最高的那一条；编码偏好只在该画质下存在对应编码时
// 才生效。两个都没设置时就是最高可用。streams 已经按画质从高到低排好。
func pickStreamID(streams []StreamInfo, quality, codec string) string {
	if len(streams) == 0 {
		return ""
	}

	wantedQN, _ := strconv.Atoi(quality)
	wantedCodec, _ := strconv.Atoi(codec)

	for _, stream := range streams {
		qn, codecid := parseStreamID(stream.ID)
		if wantedQN > 0 && qn > wantedQN {
			continue
		}
		if wantedCodec > 0 && codecid != wantedCodec {
			continue
		}
		return stream.ID
	}

	// 编码偏好把结果筛空了（这个画质下没有那种编码），放宽编码再找一次
	if wantedCodec > 0 {
		for _, stream := range streams {
			qn, _ := parseStreamID(stream.ID)
			if wantedQN == 0 || qn <= wantedQN {
				return stream.ID
			}
		}
	}
	// 要的档位比实际可用的都低，或者压根没匹配上，就给最高的
	return streams[0].ID
}

// parseStreamID 从「画质-编码」形式的流 id 里拆出 qn 与 codecid。
func parseStreamID(id string) (qn, codecid int) {
	before, after, ok := strings.Cut(id, "-")
	if !ok {
		qn, _ = strconv.Atoi(id)
		return qn, 0
	}
	qn, _ = strconv.Atoi(before)
	codecid, _ = strconv.Atoi(after)
	return qn, codecid
}

// streamInfos 把解析出来的流按清晰度从高到低转成可序列化的列表。
func streamInfos(streams map[string]*extractors.Stream) []StreamInfo {
	ids := engine.SortStreams(streams)
	infos := make([]StreamInfo, 0, len(ids))
	for _, id := range ids {
		stream := streams[id]
		infos = append(infos, StreamInfo{
			ID:      id,
			Quality: stream.Quality,
			Size:    stream.Size,
			Ext:     stream.Ext,
			Audio:   stream.Audio,
		})
	}
	return infos
}

// itemMeta 是需要从接口补充的展示信息。
//
// 这里刻意不含标题：解析器给出的标题更精确（分 P 会带上「P2 分P名」这样的后缀），
// 用接口返回的总标题覆盖会把分 P 之间的区别抹掉。
type itemMeta struct {
	Bvid     string
	Cover    string
	CoverRaw string
	Owner    string
	Duration int
	PubDate  int64
	Desc     string
}

// fetchMeta 拉取展示信息。番剧与课程没有 bvid，各走自己的接口。
// 失败时返回 nil，不影响下载。
func (s *Service) fetchMeta(rawURL string) *itemMeta {
	ctx, cancel := context.WithTimeout(s.baseContext(), 15*time.Second)
	defer cancel()

	if epID := bilibili.BangumiEpID(rawURL); epID != 0 {
		meta, err := bilibili.FetchBangumiMeta(ctx, s.client, epID)
		if err != nil {
			return nil
		}
		return &itemMeta{
			Cover: meta.Cover, CoverRaw: meta.CoverRaw, Owner: meta.Owner,
			Duration: meta.Duration, PubDate: meta.PubDate, Desc: meta.Desc,
		}
	}

	if epID := bilibili.PugvEpID(rawURL); epID != 0 {
		meta, err := bilibili.FetchPugvMeta(ctx, s.client, epID)
		if err != nil {
			return nil
		}
		return &itemMeta{
			Cover: meta.Cover, CoverRaw: meta.CoverRaw, Owner: meta.Owner,
			Duration: meta.Duration, PubDate: meta.PubDate, Desc: meta.Desc,
		}
	}

	bvid, aid := bilibili.ID(rawURL)
	if bvid == "" && aid == 0 {
		return nil
	}

	meta, err := bilibili.FetchMeta(ctx, s.client, bvid, aid)
	if err != nil {
		return nil
	}
	return &itemMeta{
		Bvid: meta.Bvid, Cover: meta.Cover, CoverRaw: meta.CoverRaw,
		Owner: meta.Owner, Duration: meta.Duration, PubDate: meta.PubDate, Desc: meta.Desc,
	}
}

// applyMeta 把整条视频的元数据套到条目上，取不到的字段保持原样。
// 传 nil 表示不套（解析出多条时就不套，见 Enqueue）。
func applyMeta(item *Item, meta *itemMeta) {
	if meta == nil {
		return
	}
	if meta.Bvid != "" {
		item.Bvid = meta.Bvid
	}
	if meta.Cover != "" {
		item.Cover = meta.Cover
		item.CoverRaw = meta.CoverRaw
	}
	if meta.Owner != "" {
		item.Owner = meta.Owner
	}
	if meta.Duration > 0 {
		item.Duration = meta.Duration
	}
	if meta.PubDate > 0 {
		item.PubDate = meta.PubDate
	}
	if meta.Desc != "" {
		item.Desc = meta.Desc
	}
}

// fallbackTitle 在解析器没给出标题时兜个底，尽量给一个还能认出来的名字。
func fallbackTitle(item *Item) string {
	if item.Bvid != "" {
		return item.Bvid
	}
	if epID := bilibili.PugvEpID(item.URL); epID != 0 {
		return fmt.Sprintf("课程章节 ep%d", epID)
	}
	if epID := bilibili.BangumiEpID(item.URL); epID != 0 {
		return fmt.Sprintf("番剧剧集 ep%d", epID)
	}
	return item.URL
}

// Enqueue 解析链接，返回供人勾选的条目。
//
// 这一步只是「给人挑」，条目会先放进暂存区，不写进待下载列表：
// 用户点「添加」确认了哪几条，哪几条才真正进列表（见 ConfirmPick）。
//
// 一个链接可能解析出多条内容：多 P 视频、课程整季、番剧多集都会返回多个结果，
// 这里每条生成一个条目，序号由 StartAll 按队列顺序统一分配。
func (s *Service) Enqueue(rawURL string) ([]Item, error) {
	resolved, err := s.resolveData(rawURL, true)
	if err != nil {
		return nil, err
	}
	if len(resolved) == 0 {
		return nil, errors.New("没有解析到可下载的内容")
	}

	// 展开成多条时（合集、分 P、课程整季）这里不查元数据：
	// 一次只能查到第一条的信息，套给所有条目会让整个合集共用同一张封面。
	// 每条的封面、UP 主、简介等，等到真正下载那一条时再查（见 resolveStreams）。
	// 单独一条时 meta 就是它自己的，直接填上，列表里立刻有封面和 UP 主。
	var meta *itemMeta
	if len(resolved) == 1 {
		meta = s.fetchMeta(resolved[0].URL)
	}
	prefs := s.preferences()

	staged := newStagedPick()
	created := make([]Item, 0, len(resolved))
	for _, data := range resolved {
		id := fmt.Sprintf("i%d", atomic.AddInt64(&s.seq, 1))
		item := &Item{
			ID:        id,
			State:     StatePending,
			URL:       data.URL,
			Title:     data.Title,
			Content:   prefs.Content,
			Message:   "等待下载",
			CreatedAt: time.Now().Unix(),
		}
		// BV 号取各自链接里的，不能沿用 meta：否则整个合集都会显示成同一个号
		if bvid, _ := bilibili.ID(data.URL); bvid != "" {
			item.Bvid = bvid
		}
		item.Streams = streamInfos(data.Streams)
		// 按设置里的默认画质与编码偏好选一条，选不出就交给引擎取最高
		item.StreamID = pickStreamID(item.Streams, prefs.Quality, prefs.Codec)
		item.Folder = data.Folder
		item.Aid = data.Aid
		if data.Duration > 0 {
			item.Duration = data.Duration
		}
		applyMeta(item, meta)
		// 封面用这一条自己的：合集里每一集封面都不同，共用一条的就会整批长一样。
		// 单独一条时上面已经用 meta 填过了；解析器没给封面的先留空，
		// 等下载那一条时再补（见 resolveStreams）。
		if item.CoverRaw == "" && data.Cover != "" {
			item.CoverRaw = data.Cover
			item.Cover = bilibili.ThumbURL(data.Cover, 320, 180)
		}
		if item.Title == "" {
			// 解析器没给标题时兜个底，免得列表里是一条空白卡片
			item.Title = fallbackTitle(item)
		}

		// 单个分集解析失败（典型的是付费课程没购买）时，条目照建但直接标为失败，
		// 让用户看到原因；不缓存结果，这样购买之后点重试就能重新解析。
		if data.Err != nil {
			item.State = StateFailed
			item.Error = data.Err.Error()
			item.Message = "解析失败"
		}

		staged.add(item, data)
		created = append(created, *item)
	}

	// 换一批解析结果，上一批没确认的作废
	s.mu.Lock()
	s.staged = staged
	s.mu.Unlock()

	return created, nil
}

// stagedPick 是「解析出来但还没确认」的条目。
// 放在这里而不是 items 里，是为了让解析这一步不动待下载列表，
// 也不落盘——重新打开应用时没确认的东西不该冒出来。
type stagedPick struct {
	items map[string]*Item
	// data 是解析结果，确认后转正，下载时不用再解析一次
	data map[string]*extractors.Data
}

func newStagedPick() *stagedPick {
	return &stagedPick{
		items: map[string]*Item{},
		data:  map[string]*extractors.Data{},
	}
}

func (p *stagedPick) add(item *Item, data *extractors.Data) {
	p.items[item.ID] = item
	// 只缓存真正解析过清晰度的结果。合集展开出来的条目只带了基本信息，
	// 缓存下来后下载时会直接报「没有可用的视频流」——
	// 这种要留给下载时按条目重新解析（见 run 里的 resolveStreams）。
	if data.Err == nil && len(data.Streams) > 0 {
		p.data[item.ID] = data
	}
}

// ConfirmPick 把解析结果里勾中的条目正式加入「待下载」，没勾的丢弃。
// 返回真正加进去的条目。
func (s *Service) ConfirmPick(ids []string) []Item {
	s.mu.Lock()
	staged := s.staged
	s.staged = nil

	var added []Item
	if staged != nil {
		for _, id := range ids {
			item, ok := staged.items[id]
			if !ok {
				continue
			}
			s.items[id] = item
			s.order = append(s.order, id)
			if data, ok := staged.data[id]; ok {
				s.resolved[id] = data
			}
			added = append(added, *item)
		}
		// 确认完立刻落盘，重启后待下载里还有这些条目
		s.saveQueueLocked()
	}
	s.mu.Unlock()

	for _, item := range added {
		s.emit(item)
	}
	return added
}

// saveHistory 把下载完成的条目录入历史库，并记下它在库里的 id，
// 这样之后移除条目时能对应删掉记录。
func (s *Service) saveHistory(id, path string) {
	if s.store == nil {
		return
	}

	s.mu.Lock()
	item, ok := s.items[id]
	var record store.Record
	if ok {
		record = store.Record{
			ID:       fmt.Sprintf("h%d", time.Now().UnixNano()),
			Bvid:     item.Bvid,
			URL:      item.URL,
			Title: item.Title,
			// 统一存 https：B 站接口给的原图地址多是 http://，读历史时会被 webview 拦
			Cover:    bilibili.ThumbURL(item.CoverRaw, 0, 0),
			Owner:    item.Owner,
			Duration: item.Duration,
			FilePath: path,
		}
	}
	s.mu.Unlock()

	if !ok {
		return
	}
	if info, err := os.Stat(path); err == nil {
		record.FileSize = info.Size()
	}

	// 历史落盘失败不影响已经完成的下载，这里不上报
	if err := s.store.Save(record); err != nil {
		return
	}

	s.mu.Lock()
	if item, ok := s.items[id]; ok {
		item.HistoryID = record.ID
	}
	s.mu.Unlock()
}

// DeleteHistory 删除一条历史记录。
func (s *Service) DeleteHistory(id string) error {
	if s.store == nil {
		return nil
	}
	return s.store.Delete(id)
}

// ClearHistory 清空全部历史记录。
func (s *Service) ClearHistory() error {
	if s.store == nil {
		return nil
	}
	return s.store.Clear()
}

// ListItems 返回全部条目，最新的排在前面。
func (s *Service) ListItems() []Item {
	s.mu.Lock()
	defer s.mu.Unlock()

	items := make([]Item, 0, len(s.order))
	for i := len(s.order) - 1; i >= 0; i-- {
		if item, ok := s.items[s.order[i]]; ok {
			items = append(items, *item)
		}
	}
	return items
}

// SetItemStream 切换某个条目要下载的清晰度。
func (s *Service) SetItemStream(id, streamID string) error {
	s.mu.Lock()
	item, ok := s.items[id]
	if !ok {
		s.mu.Unlock()
		return errors.New("条目不存在")
	}
	if item.State != StatePending {
		s.mu.Unlock()
		return errors.New("只有待下载的条目才能切换清晰度")
	}
	item.StreamID = streamID
	snapshot := *item
	s.mu.Unlock()

	s.emit(snapshot)
	s.saveQueue()
	return nil
}

// SetItemContent 修改条目要一并产出的内容。
// 正在下载的改了没有意义，已下载的已经产出过了，这两种都拒绝；其余（含失败的）都可以改。
func (s *Service) SetItemContent(id string, content Content) error {
	s.mu.Lock()
	item, ok := s.items[id]
	if !ok {
		s.mu.Unlock()
		return errors.New("条目不存在")
	}
	if item.State == StateDownloading || item.State == StateDone {
		s.mu.Unlock()
		return errors.New("正在下载和已下载的条目不能修改下载内容")
	}
	item.Content = content
	snapshot := *item
	s.mu.Unlock()

	s.emit(snapshot)
	s.saveQueue()
	return nil
}

// StartDownload 开始下载单个条目。
func (s *Service) StartDownload(id string) error {
	return s.startDownload(id, 1)
}

// startDownload 是 StartDownload 与 StartAll 的公共实现，index 供命名模板当序号用。
func (s *Service) startDownload(id string, index int) error {
	s.mu.Lock()
	item, ok := s.items[id]
	data := s.resolved[id]
	switch {
	case !ok:
		s.mu.Unlock()
		return errors.New("条目不存在")
	case item.State == StateDownloading, item.State == StateDone:
		s.mu.Unlock()
		return nil
	}

	streamID := item.StreamID
	item.State = StateDownloading
	item.Phase = string(engine.PhaseDownloading)
	item.Percent = 0
	item.Downloaded = 0
	item.Speed = 0
	item.ETA = 0
	item.Error = ""
	item.Message = "准备下载…"
	snapshot := *item

	ctx, cancel := context.WithCancel(s.baseContext())
	s.cancel[id] = cancel
	s.mu.Unlock()

	s.emit(snapshot)

	// 先占一个下载位再开跑：一批几百条如果同时开跑，
	// 会瞬间打出几百个连接，B 站很容易风控。任务内部的分片并发由「并发数」设置控制。
	go func() {
		s.downloadSlots <- struct{}{}
		defer func() { <-s.downloadSlots }()
		s.run(ctx, id, data, streamID, index)
	}()
	return nil
}

// StartAll 开始下载全部待下载条目。
func (s *Service) StartAll() int {
	s.mu.Lock()
	var pending []string
	for _, id := range s.order {
		if item, ok := s.items[id]; ok && item.State == StatePending {
			pending = append(pending, id)
		}
	}
	s.mu.Unlock()

	// 逐个「提交」任务，真正的并发由 downloadSlots 控制。
	// 序号按队列顺序分配，供命名模板的 %index% 使用。
	for position, id := range pending {
		if err := s.startDownload(id, position+1); err != nil {
			continue
		}
	}
	return len(pending)
}

// CancelItem 取消正在下载的条目。
func (s *Service) CancelItem(id string) {
	s.mu.Lock()
	cancel, ok := s.cancel[id]
	s.mu.Unlock()
	if ok {
		cancel()
	}
}

// RemoveItem 从列表中移除一个条目。正在下载的会先发取消信号，所以删除和取消是
// 一次调用完成的——拆成两步会有一段窗口期，此时条目还处于下载态，删除会被拒绝。
func (s *Service) RemoveItem(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	// 先取消，正在下载的 goroutine 收到后会自动中止并清理临时文件
	if cancel, ok := s.cancel[id]; ok {
		cancel()
	}

	item, ok := s.items[id]
	if !ok {
		return nil
	}
	delete(s.items, id)
	delete(s.resolved, id)
	for i, existing := range s.order {
		if existing == id {
			s.order = append(s.order[:i], s.order[i+1:]...)
			break
		}
	}

	// 已下载的条目在历史库里也有记录，一并删掉，免得重启后又冒出来
	if item.HistoryID != "" {
		_ = s.DeleteHistory(item.HistoryID)
	}
	s.saveQueueLocked()
	return nil
}

// clearItemsWhere 按条件移除条目，正在下载的一律保留。
// 调用方需要自己持有或获取 s.mu。
func (s *Service) clearItemsWhere(match func(*Item) bool) int {
	kept := make([]string, 0, len(s.order))
	removed := 0
	for _, id := range s.order {
		item, ok := s.items[id]
		if !ok {
			continue
		}
		if item.State == StateDownloading || !match(item) {
			kept = append(kept, id)
			continue
		}
		delete(s.items, id)
		delete(s.resolved, id)
		removed++
	}
	s.order = kept
	return removed
}

// ClearPending 清空「待下载」标签页，解析失败与已取消的条目也算在内。
func (s *Service) ClearPending() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	removed := s.clearItemsWhere(func(item *Item) bool { return item.State != StateDone })
	s.saveQueueLocked()
	return removed
}

// ClearDone 清空「已下载」标签页，同时把历史记录一并清掉。
func (s *Service) ClearDone() int {
	s.mu.Lock()
	removed := s.clearItemsWhere(func(item *Item) bool { return item.State == StateDone })
	s.mu.Unlock()

	_ = s.ClearHistory()
	return removed
}

/* ---------- 下载执行 ---------- */

func (s *Service) run(
	ctx context.Context, id string, data *extractors.Data, streamID string, index int,
) {
	// 批量加入的条目只带了基础信息，真正开始下载前补一次解析。
	if data == nil {
		resolved, err := s.resolveStreams(id)
		if err != nil {
			s.failItem(id, "解析失败", err)
			return
		}
		data = resolved
		// 解析后条目上已经有了默认清晰度；为空时引擎会自动选最高清晰度。
		streamID = s.itemStreamID(id)
	}

	prefs := s.preferences()
	assets, outputs := s.buildAssets(id, data)

	eng := engine.New(engine.Options{
		OutputDir:  prefs.OutputDir,
		Folder:     s.itemFolder(id),
		Threads:    prefs.Threads,
		RetryTimes: prefs.RetryTimes,
		Client:     s.client,
		Merger:     s.merger,
		Assets:     assets,
		Outputs:    outputs,
		Naming:     s.buildNaming(id, index, prefs.NameTemplate),
		OnProgress: func(p engine.Progress) {
			s.updateItem(id, func(item *Item) {
				item.Phase = string(p.Phase)
				item.Percent = p.Percent
				item.Downloaded = p.Downloaded
				item.Total = p.Total
				item.Speed = p.Speed
				item.ETA = p.ETA
				item.Message = p.Message
			})
		},
	})

	path, err := eng.Download(ctx, data, streamID)

	s.updateItem(id, func(item *Item) {
		item.Speed = 0
		item.ETA = 0
		switch {
		case err == nil:
			item.State = StateDone
			item.Phase = string(engine.PhaseDone)
			item.Percent = 100
			item.FilePath = path
			item.Message = "下载完成"
		case errors.Is(err, context.Canceled):
			item.State = StateCanceled
			item.Message = "已取消"
		default:
			item.State = StateFailed
			item.Error = err.Error()
			item.Message = "下载失败"
		}
	})

	if err == nil {
		s.saveHistory(id, path)
	}

	s.mu.Lock()
	delete(s.cancel, id)
	s.mu.Unlock()

	// 下载结束后条目要么进了历史库、要么停在失败/取消态，两种都要反映到队列文件里
	s.saveQueue()
}

// buildAssets 根据条目的「下载内容」勾选与解析结果，组装要一并产出的素材与媒体。
func (s *Service) buildAssets(id string, data *extractors.Data) (engine.Assets, engine.Outputs) {
	s.mu.Lock()
	var content Content
	var coverRaw, title, plot, up, date, bvid string
	if item, ok := s.items[id]; ok {
		content = item.Content
		coverRaw = item.CoverRaw
		title = item.Title
		plot = item.Desc
		up = item.Owner
		bvid = item.Bvid
		if item.PubDate > 0 {
			date = time.Unix(item.PubDate, 0).Format("2006-01-02")
		}
	}
	s.mu.Unlock()

	var assets engine.Assets
	if content.DanmakuASS || content.DanmakuXML {
		// 弹幕的地址在解析阶段就已经拿到了，这里直接用。
		if caption := data.Captions["danmaku"]; caption != nil {
			assets.DanmakuXML = caption.URL
			assets.DanmakuASS = content.DanmakuASS
			assets.DanmakuRawXML = content.DanmakuXML
		}
	}
	if content.SubtitleSRT {
		if caption := data.Captions["subtitle"]; caption != nil {
			assets.SubtitleURL = caption.URL
			// Lux 已经把「B 站字幕 JSON 转 SRT」挂在这个转换函数上
			assets.SubtitleTransform = caption.Transform
		}
	}
	if content.Cover {
		assets.Cover = coverRaw
	}
	if content.NFO {
		assets.NFO = &engine.NFO{
			Title: title, Plot: plot, Up: up, Date: date, Bvid: bvid, Cover: coverRaw,
		}
	}
	return assets, content.Outputs()
}

// buildNaming 组装命名模板的取值。取不到的字段留空，渲染时会变成空串。
func (s *Service) buildNaming(id string, index int, template string) engine.Naming {
	s.mu.Lock()
	defer s.mu.Unlock()

	spec := engine.Naming{
		Template: template,
		Index:    index,
	}
	if item, ok := s.items[id]; ok {
		spec.Up = item.Owner
		spec.Bvid = item.Bvid
		if item.PubDate > 0 {
			spec.Date = time.Unix(item.PubDate, 0).Format("2006-01-02")
		}
	}
	return spec
}

// itemFolder 读取条目要放进哪个目录，读不到时返回空串（表示自己一个目录）。
func (s *Service) itemFolder(id string) string {
	s.mu.Lock()
	defer s.mu.Unlock()

	if item, ok := s.items[id]; ok {
		return item.Folder
	}
	return ""
}

// itemStreamID 读取条目当前选中的清晰度，读不到时返回空串（引擎会选最高清晰度）。
func (s *Service) itemStreamID(id string) string {
	s.mu.Lock()
	defer s.mu.Unlock()

	if item, ok := s.items[id]; ok {
		return item.StreamID
	}
	return ""
}

// failItem 把条目标记为失败。用于解析失败这类还没进入下载流程的错误。
func (s *Service) failItem(id, message string, err error) {
	s.updateItem(id, func(item *Item) {
		item.State = StateFailed
		item.Speed = 0
		item.ETA = 0
		item.Error = err.Error()
		item.Message = message
	})

	s.mu.Lock()
	delete(s.cancel, id)
	s.mu.Unlock()
}

func (s *Service) updateItem(id string, mutate func(*Item)) {
	s.mu.Lock()
	item, ok := s.items[id]
	if !ok {
		s.mu.Unlock()
		return
	}
	mutate(item)
	snapshot := *item
	s.mu.Unlock()

	s.emit(snapshot)
}

/* ---------- 环境与设置 ---------- */

// SelectOutputDir 弹出系统目录选择框，返回用户选择的路径。
func (s *Service) SelectOutputDir() (string, error) {
	dir, err := runtime.OpenDirectoryDialog(s.ctx, runtime.OpenDialogOptions{
		Title:                "选择下载目录",
		DefaultDirectory:     s.prefs.OutputDir,
		CanCreateDirectories: true,
	})
	if err != nil {
		return "", err
	}
	return dir, nil
}

// FFmpegStatus 是 ffmpeg 的检测结果。
//
// 刻意做成结构体而不是「可用返回空串、失败返回错误文本」：后者太容易在界面上
// 理解反（有值当成版本号、空值当成不可用），这类约定必须显式写出来。
type FFmpegStatus struct {
	// OK 为真表示可以正常调用。
	OK bool `json:"ok"`
	// Version 是 ffmpeg 的版本行，仅在 OK 为真时有意义。
	Version string `json:"version"`
	// Message 是不可用时的原因。
	Message string `json:"message"`
}

// CheckFFmpeg 检测合并所需的 ffmpeg。
func (s *Service) CheckFFmpeg() FFmpegStatus {
	ff, ok := s.merger.(*merger.FFmpeg)
	if !ok {
		return FFmpegStatus{Message: "当前的合并实现不支持检测"}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	version, err := ff.Version(ctx)
	if err != nil {
		return FFmpegStatus{Message: err.Error()}
	}
	return FFmpegStatus{OK: true, Version: version}
}

// RevealInFinder 在系统文件管理器（访达 / 资源管理器）中定位下载好的文件。
// 具体用哪条命令由各平台的 reveal*.go 决定。
func (s *Service) RevealInFinder(path string) error {
	if path == "" {
		return errors.New("文件路径为空")
	}
	if _, err := os.Stat(path); err != nil {
		return fmt.Errorf("文件不存在：%w", err)
	}
	return revealInFileManager(path)
}

/* ---------- 解析 ---------- */

// resolveData 调用 Lux 的解析层。Lux 的接口不支持 context，
// 因此用 goroutine + 超时兜底，避免界面被卡死。
//
// expand 为真：把链接里的整份内容都展开（分 P、合集、课程整季），并且只取基本信息——
// 一次展开几十条，逐条解析清晰度要上百次请求，既慢又容易被风控。
//
// expand 为假：只解析链接指向的那一条，而且完整解析清晰度。
// 按条目重新解析时必须走这条路：合集成员的链接如果还去展开合集，
// 拿回来的第一条并不是要下的那一条。
func (s *Service) resolveData(rawURL string, expand bool) ([]*extractors.Data, error) {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return nil, errors.New("请输入视频链接")
	}

	type result struct {
		data []*extractors.Data
		err  error
	}
	cookie := s.preferences().Cookie
	done := make(chan result, 1)
	go func() {
		// 线程数固定为 1：B 站对并发解析有风控，并发过高会返回 HTTP 412。
		// Playlist 打开是为了让分 P、番剧整季、课程整季都展开成多条，
		// 单独指向某一集或某一 P 的链接仍然只解析那一集（见各自的解析器）。
		data, err := extractors.Extract(rawURL, extractors.Options{
			ThreadNumber: 1,
			Cookie:       cookie,
			Playlist:     expand,
			MetaOnly:     expand,
		})
		done <- result{data: data, err: err}
	}()

	select {
	case r := <-done:
		if r.err != nil {
			return nil, r.err
		}
		if len(r.data) == 0 {
			return nil, errors.New("没有解析到任何内容")
		}
		if r.data[0].Err != nil {
			return nil, r.data[0].Err
		}
		return r.data, nil
	case <-time.After(resolveTimeout):
		return nil, errors.New("解析超时，请检查网络或链接是否有效")
	}
}

// defaultMerger 定位 ffmpeg：优先用环境变量指定（启动时释放内置副本后就会设上），
// 其次找可执行文件同目录下的 ffmpeg，最后回退到工作目录与 PATH。
func defaultMerger() merger.Merger {
	if path := os.Getenv("BILIDOWNER_FFMPEG"); path != "" {
		return &merger.FFmpeg{Path: path}
	}
	if exe, err := os.Executable(); err == nil {
		// Windows 上的可执行文件带 .exe 后缀，两种名字都试一下
		for _, name := range []string{"ffmpeg", "ffmpeg.exe"} {
			candidate := filepath.Join(filepath.Dir(exe), name)
			if _, err := os.Stat(candidate); err == nil {
				return &merger.FFmpeg{Path: candidate}
			}
		}
	}
	// 开发模式（wails dev）下工作目录是项目根目录。
	for _, name := range []string{"ffmpeg", "ffmpeg.exe"} {
		candidate := filepath.Join("bin", name)
		if _, err := os.Stat(candidate); err == nil {
			return &merger.FFmpeg{Path: candidate}
		}
	}
	return &merger.FFmpeg{}
}
