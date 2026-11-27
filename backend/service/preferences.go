package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	luxbilibili "github.com/iawia002/lux/extractors/bilibili"

	"bilidowner/backend/bilibili"
	"bilidowner/backend/naming"
)

// Preferences 是可持久化的应用设置。
//
// Cookie 与 Account 只由扫码登录维护：界面既读不到 Cookie，也改不了这两个字段。
// Cookie 目前以明文存放在配置目录里（个人自用场景），后续可换成钥匙串存储。
type Preferences struct {
	OutputDir  string `json:"outputDir"`
	Threads    int    `json:"threads"`
	RetryTimes int    `json:"retryTimes"`
	// NameTemplate 是输出文件名的命名模板，见 backend/naming。
	NameTemplate string `json:"nameTemplate"`
	// Quality 是默认画质档位，取 B 站的 qn；空或 "0" 表示取最高可用。
	Quality string `json:"quality"`
	// Audio 是默认音质档位，取 B 站的音轨 id；空或 "0" 表示自动（优先无损）。
	Audio string `json:"audio"`
	// Codec 是编码偏好，取 DASH 的 codecid；空或 "0" 表示不限。
	Codec string `json:"codec"`
	// Content 是新建条目默认要下载的附属素材。
	Content Content `json:"content"`
	// Proxy 是代理地址，例如 http://127.0.0.1:7890 或 socks5://127.0.0.1:1080。
	Proxy   string           `json:"proxy"`
	Cookie  string           `json:"cookie"`
	Account bilibili.Account `json:"account"`
}

// FormOption 是设置页上的一个候选项。
type FormOption struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// FormOptions 是设置页需要的全部候选项，放在后端定义避免两边各写一份。
type FormOptions struct {
	Qualities []FormOption `json:"qualities"`
	Audios    []FormOption `json:"audios"`
	Codecs    []FormOption `json:"codecs"`
	Contents  []FormOption `json:"contents"`
}

// qualityLevels 是画质档位：显示名 -> B 站的 qn。
var qualityLevels = []FormOption{
	{"最高可用", "0"},
	{"8K", "127"},
	{"杜比视界", "126"},
	{"HDR 真彩", "125"},
	{"4K", "120"},
	{"1080P 60帧", "116"},
	{"1080P 高码率", "112"},
	{"1080P 高清", "80"},
	{"720P", "64"},
	{"480P", "32"},
	{"360P", "16"},
}

// audioLevels 是音质档位：显示名 -> B 站的音轨 id。
var audioLevels = []FormOption{
	{"自动（优先无损）", "0"},
	{"Hi-Res 无损", "30251"},
	{"杜比全景声", "30250"},
	{"192K 高质量", "30280"},
	{"132K 中质量", "30232"},
	{"64K 低质量", "30216"},
}

// codecLevels 是编码偏好：显示名 -> DASH 里的 codecid。
var codecLevels = []FormOption{
	{"不限", "0"},
	{"AVC (H.264)", "7"},
	{"HEVC (H.265)", "12"},
	{"AV1", "13"},
}

// contentLevels 是「下载内容」的可选项，值分别是 Content 里的字段名。
// 顺序就是界面上从上到下的顺序：先附属素材，再媒体产出。
var contentLevels = []FormOption{
	{"封面", "cover"},
	{"NFO 刮削", "nfo"},
	{"XML 弹幕", "danmakuXml"},
	{"ASS 弹幕", "danmakuAss"},
	{"SRT 字幕", "subtitleSrt"},
	{"音频（mp3 格式｜需转换耗时）", "audioMp3"},
	{"音频（aac 格式｜默认不耗时）", "audioAac"},
	{"无声视频", "videoSilent"},
	{"有声视频", "videoSound"},
}

// GetFormOptions 返回设置页要用的候选项。
func (s *Service) GetFormOptions() FormOptions {
	return FormOptions{
		Qualities: qualityLevels,
		Audios:    audioLevels,
		Codecs:    codecLevels,
		Contents:  contentLevels,
	}
}

// GetPreferences 返回当前设置。登录凭证不会回传给界面，这里会先清掉。
func (s *Service) GetPreferences() Preferences {
	prefs := s.prefs
	prefs.Cookie = ""
	return prefs
}

// SavePreferences 保存界面可编辑的设置。
// 登录凭证与账号信息由扫码登录维护，这里不会覆盖它们。
func (s *Service) SavePreferences(p Preferences) error {
	if p.OutputDir == "" {
		p.OutputDir = defaultOutputDir()
	}
	info, err := os.Stat(p.OutputDir)
	if err != nil {
		return fmt.Errorf("下载目录不可用：%w", err)
	}
	if !info.IsDir() {
		return fmt.Errorf("%s 不是目录", p.OutputDir)
	}

	proxy := strings.TrimSpace(p.Proxy)
	if proxy != "" {
		parsed, err := url.Parse(proxy)
		if err != nil || parsed.Host == "" {
			return errors.New("代理地址不合法，请填写 http://主机:端口 或 socks5://主机:端口")
		}
	}

	prefs := s.updatePreferences(func(current *Preferences) {
		current.OutputDir = p.OutputDir
		current.Threads = clamp(p.Threads, 1, 8, 3)
		current.RetryTimes = clamp(p.RetryTimes, 1, 20, 5)
		current.NameTemplate = strings.TrimSpace(p.NameTemplate)
		if current.NameTemplate == "" {
			current.NameTemplate = naming.DefaultTemplate
		}
		current.Quality = p.Quality
		current.Audio = p.Audio
		current.Codec = p.Codec
		current.Content = p.Content
		current.Proxy = proxy
	})
	s.applyNetworkOptions()

	return writePreferences(prefs)
}

// applyNetworkOptions 把代理与音质偏好同步给 HTTP 客户端与解析器。
// 代理在保存后立即生效，不需要重启。
func (s *Service) applyNetworkOptions() {
	prefs := s.preferences()
	// 保存时已经校验过代理地址，这里失败也不影响其它设置生效
	_ = s.client.SetProxy(prefs.Proxy)

	// 音质偏好是解析器内部的开关，转换失败时回退成自动
	audio, _ := strconv.Atoi(prefs.Audio)
	luxbilibili.SetPreferredAudio(audio)
}

func clamp(value, min, max, fallback int) int {
	if value < min {
		if fallback >= min && fallback <= max {
			return fallback
		}
		return min
	}
	if value > max {
		return max
	}
	return value
}

func defaultOutputDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return "."
	}
	return filepath.Join(home, "Downloads")
}

func defaultPreferences() Preferences {
	return Preferences{
		OutputDir:    defaultOutputDir(),
		Threads:      3,
		RetryTimes:   5,
		NameTemplate: naming.DefaultTemplate,
		Content:      DefaultContent(),
	}
}

// configDir 返回配置目录（macOS 是 ~/Library/Application Support/bilidowner，
// Windows 是 %AppData%\bilidowner），不存在时创建。
func configDir() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	dir = filepath.Join(dir, "bilidowner")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return dir, nil
}

// preferencesPath 返回配置文件路径。
func preferencesPath() (string, error) {
	dir, err := configDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "preferences.json"), nil
}

// historyPath 返回下载历史数据库的位置。
func historyPath() (string, error) {
	dir, err := configDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "history.db"), nil
}

// loadPreferences 读取设置，任何异常都回落到默认值，保证应用总能启动。
func loadPreferences() Preferences {
	prefs := defaultPreferences()

	path, err := preferencesPath()
	if err != nil {
		return prefs
	}
	body, err := os.ReadFile(path)
	if err != nil {
		return prefs
	}

	var saved Preferences
	if err := json.Unmarshal(body, &saved); err != nil {
		return prefs
	}
	if saved.OutputDir != "" {
		prefs.OutputDir = saved.OutputDir
	}
	if saved.Threads > 0 {
		prefs.Threads = saved.Threads
	}
	if saved.RetryTimes > 0 {
		prefs.RetryTimes = saved.RetryTimes
	}
	if saved.NameTemplate != "" {
		prefs.NameTemplate = saved.NameTemplate
	}
	prefs.Quality = saved.Quality
	prefs.Audio = saved.Audio
	prefs.Codec = saved.Codec
	prefs.Proxy = strings.TrimSpace(saved.Proxy)

	// 一个都没勾时回落到默认值。旧版本的下载内容只有 danmaku / subtitle / cover
	// 三个字段，升级上来新字段全是 false，这里按老值迁移一下，
	// 免得用户一升级就发现勾选被清空了。
	if saved.Content.IsZero() {
		prefs.Content = migrateContent(body)
	} else {
		prefs.Content = saved.Content
	}
	prefs.Cookie = saved.Cookie
	prefs.Account = saved.Account

	// 目录可能已经被删掉，回落到默认目录，避免下载直接失败。
	if info, err := os.Stat(prefs.OutputDir); err != nil || !info.IsDir() {
		prefs.OutputDir = defaultOutputDir()
	}
	return prefs
}

// legacyContent 是旧版「下载内容」的字段，只在升级迁移时用。
type legacyContent struct {
	Danmaku  bool `json:"danmaku"`
	Subtitle bool `json:"subtitle"`
	Cover    bool `json:"cover"`
}

// migrateContent 把旧版配置里的下载内容迁移成新的九个字段。
// 没有旧字段（从没配过）时用默认值。
func migrateContent(body []byte) Content {
	var raw struct {
		Content legacyContent `json:"content"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return DefaultContent()
	}

	legacy := raw.Content
	if legacy == (legacyContent{}) {
		return DefaultContent()
	}
	// 老版本下的就是「有声音的视频」，这里补上，
	// 否则迁移完会只剩素材、没有媒体产出
	return Content{
		Cover:       legacy.Cover,
		DanmakuASS:  legacy.Danmaku,
		SubtitleSRT: legacy.Subtitle,
		VideoSound:  true,
	}
}

func writePreferences(p Preferences) error {
	path, err := preferencesPath()
	if err != nil {
		return err
	}
	body, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	// 配置里有登录凭证，权限收紧到仅本人可读写。
	return os.WriteFile(path, body, 0o600)
}
