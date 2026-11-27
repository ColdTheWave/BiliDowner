package bilibili

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"bilidowner/backend/netx"
)

// mixinKeyEncTab 是 B 站用来打乱 imgKey+subKey 的固定索引表，共 64 个下标。
var mixinKeyEncTab = []int{
	46, 47, 18, 2, 53, 8, 23, 32, 15, 50, 10, 31, 58, 3, 45, 35,
	27, 43, 5, 49, 33, 9, 42, 19, 29, 28, 14, 39, 12, 38, 41, 13,
	37, 48, 7, 16, 24, 55, 40, 61, 26, 17, 0, 1, 60, 51, 30, 4,
	22, 25, 54, 21, 56, 59, 6, 63, 57, 62, 11, 36, 20, 34, 44, 52,
}

// wbiKeyTTL 是 wbi 密钥的缓存时长。B 站的密钥每天轮换，缓存 12 小时比较稳妥。
const wbiKeyTTL = 12 * time.Hour

// signDropChars 是参与签名前必须从参数值里剔除的字符。
const signDropChars = "!'()*"

// Signer 给需要 wbi 签名的接口生成 wts 与 w_rid。
// 密钥取自 nav 接口，带缓存，可以并发使用。
type Signer struct {
	client *netx.Client

	mu        sync.Mutex
	mixinKey  string
	fetchedAt time.Time
}

// NewSigner 创建签名器。
func NewSigner(client *netx.Client) *Signer {
	return &Signer{client: client}
}

// MixinKey 按 B 站的固定索引表把 imgKey 与 subKey 重排成 mixin key。
// imgKey 与 subKey 各 32 位，拼接后重排取前 32 位。
func MixinKey(imgKey, subKey string) string {
	origin := imgKey + subKey
	var builder strings.Builder
	for _, index := range mixinKeyEncTab {
		builder.WriteByte(origin[index])
	}
	return builder.String()[:32]
}

// signQuery 给参数补上 wts 与 w_rid，返回最终的查询串。
//
// 签名串是「按 key 升序排列、值里剔除 !'()* 后的 urlencode 结果」加上 mixinKey，
// 取 MD5 小写。w_rid 本身不参与签名计算。
func signQuery(params map[string]string, wts int64, mixinKey string) string {
	values := make(url.Values, len(params)+2)
	for key, value := range params {
		values.Set(key, strings.Map(dropSignChar, value))
	}
	values.Set("wts", strconv.FormatInt(wts, 10))

	// url.Values.Encode 内部按 key 升序拼接，正好满足签名要求。
	sum := md5.Sum([]byte(values.Encode() + mixinKey))
	values.Set("w_rid", hex.EncodeToString(sum[:]))

	return values.Encode()
}

// Sign 给参数补上 wts 与 w_rid，返回可直接拼进 URL 的查询串。
func (s *Signer) Sign(ctx context.Context, params map[string]string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	mixinKey, err := s.mixinKeyLocked(ctx)
	if err != nil {
		return "", err
	}
	return signQuery(params, time.Now().Unix(), mixinKey), nil
}

// dropSignChar 剔除签名前要忽略的字符。
func dropSignChar(r rune) rune {
	if strings.ContainsRune(signDropChars, r) {
		return -1
	}
	return r
}

// mixinKeyLocked 返回缓存里的 mixin key，过期或缺失时重新拉取。调用方需持有锁。
func (s *Signer) mixinKeyLocked(ctx context.Context) (string, error) {
	if s.mixinKey != "" && time.Since(s.fetchedAt) < wbiKeyTTL {
		return s.mixinKey, nil
	}

	body, err := s.client.GetBytes(ctx, navAPI, referer)
	if err != nil {
		return "", err
	}

	var response navResponse
	if err := json.Unmarshal(body, &response); err != nil {
		return "", err
	}

	imgKey := fileNameWithoutExt(response.Data.WbiImg.ImgURL)
	subKey := fileNameWithoutExt(response.Data.WbiImg.SubURL)
	if len(imgKey) < 32 || len(subKey) < 32 {
		return "", errors.New("nav 接口没有返回可用的 wbi 密钥")
	}

	s.mixinKey = MixinKey(imgKey, subKey)
	s.fetchedAt = time.Now()
	return s.mixinKey, nil
}

// fileNameWithoutExt 从 https://i0.hdslb.com/bfs/wbi/7cd08494....png 里取出文件名。
func fileNameWithoutExt(rawURL string) string {
	name := rawURL
	if idx := strings.LastIndex(rawURL, "/"); idx >= 0 {
		name = rawURL[idx+1:]
	}
	if idx := strings.Index(name, "."); idx >= 0 {
		name = name[:idx]
	}
	return name
}
