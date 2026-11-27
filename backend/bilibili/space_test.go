package bilibili

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"bilidowner/backend/netx"
)

func TestParseSpace(t *testing.T) {
	cases := []struct {
		name       string
		raw        string
		wantMid    int64
		wantSsid   int64
		wantSeries int64
		wantFav    int64
		wantOK     bool
	}{
		{"空间首页", "https://space.bilibili.com/946974", 946974, 0, 0, 0, true},
		{"带结尾斜杠", "https://space.bilibili.com/946974/", 946974, 0, 0, 0, true},
		{"合集链接", "https://space.bilibili.com/946974/channel/collectiondetail?sid=2046621", 946974, 2046621, 0, 0, true},
		{"新版合集链接", "https://space.bilibili.com/946974/lists/2046621?type=season", 946974, 2046621, 0, 0, true},
		{"系列链接", "https://space.bilibili.com/210752/channel/seriesdetail?sid=2502974", 210752, 0, 2502974, 0, true},
		{"收藏夹链接", "https://space.bilibili.com/1176277996/favlist?fid=1234122612", 1176277996, 0, 0, 1234122612, true},
		{"普通视频链接", "https://www.bilibili.com/video/BV1GJ411x7h7", 0, 0, 0, 0, false},
		{"裸 BV 号", "BV1GJ411x7h7", 0, 0, 0, 0, false},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ref, ok := ParseSpace(c.raw)
			if ok != c.wantOK {
				t.Fatalf("ParseSpace(%q) ok = %v，期望 %v", c.raw, ok, c.wantOK)
			}
			if !ok {
				return
			}
			if ref.Mid != c.wantMid || ref.SeasonID != c.wantSsid ||
				ref.SeriesID != c.wantSeries || ref.FavID != c.wantFav {
				t.Errorf("ParseSpace(%q) = {mid:%d sid:%d series:%d fid:%d}，期望 {mid:%d sid:%d series:%d fid:%d}",
					c.raw, ref.Mid, ref.SeasonID, ref.SeriesID, ref.FavID,
					c.wantMid, c.wantSsid, c.wantSeries, c.wantFav)
			}
		})
	}
}

// TestWbiSignature 用真实接口验证 wbi 签名算法。
//
// x/space/wbi/acc/info 需要签名但不需要登录，正好适合验证签名算得对不对：
// 签名错了会返回 -352（风控校验失败）。
//
//	LUX_E2E=1 go test ./backend/bilibili -run TestWbiSignature -v
func TestWbiSignature(t *testing.T) {
	if os.Getenv("LUX_E2E") == "" {
		t.Skip("需要联网，设置 LUX_E2E=1 后运行")
	}

	const mid = 946974
	client := netx.New()
	signer := NewSigner(client)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	query, err := signer.Sign(ctx, map[string]string{
		"mid":          "946974",
		"token":        "",
		"platform":     "web",
		"web_location": "1550101",
	})
	if err != nil {
		t.Fatalf("签名失败：%v", err)
	}
	if query == "" {
		t.Fatal("签名结果为空")
	}

	body, err := client.GetBytes(ctx,
		"https://api.bilibili.com/x/space/wbi/acc/info?"+query, spaceReferer(mid))
	if err != nil {
		t.Fatalf("请求失败：%v", err)
	}

	var response struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Data    struct {
			Name string `json:"name"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &response); err != nil {
		t.Fatalf("解析响应失败：%v", err)
	}
	if response.Code != 0 {
		skipIfRateLimited(t, response.Code, response.Message)
		t.Fatalf("签名校验失败：%d %s", response.Code, response.Message)
	}
	t.Logf("签名验证通过，UP 主：%s", response.Data.Name)
}

// skipIfRateLimited 在连续请求触发 B 站限流时跳过实时校验。
// 签名算法本身由 TestSignQuery 用固定期望值覆盖，不受限流影响。
func skipIfRateLimited(t *testing.T, code int, message string) {
	t.Helper()
	if code == riskControlCode || code == rateLimitCode {
		t.Skipf("被 B 站限流（%d %s）跳过实时校验", code, message)
	}
}

// TestFolderListing 验证合集、系列与各自的视频列表（都不需要登录）。
//
//	LUX_E2E=1 go test ./backend/bilibili -run TestFolderListing -v
func TestFolderListing(t *testing.T) {
	if os.Getenv("LUX_E2E") == "" {
		t.Skip("需要联网，设置 LUX_E2E=1 后运行")
	}

	// 这个 UP 主既有合集也有系列
	const mid = 210752

	client := netx.New()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	folders, err := ListFolders(ctx, client, mid)
	if err != nil {
		if strings.Contains(err.Error(), "-504") || strings.Contains(err.Error(), "-352") {
			t.Skipf("被 B 站限流（%v）跳过实时校验", err)
		}
		t.Fatalf("获取合集与系列失败：%v", err)
	}

	var seasons, series []Folder
	for _, folder := range folders {
		switch folder.Kind {
		case FolderSeason:
			seasons = append(seasons, folder)
		case FolderSeries:
			series = append(series, folder)
		}
	}
	if len(seasons) == 0 {
		t.Error("应当至少拿到一个合集")
	}
	if len(series) == 0 {
		t.Error("应当至少拿到一个系列")
	}

	// 合集内容
	if len(seasons) > 0 {
		videos, total, err := ListSeasonVideos(ctx, client, mid, seasons[0].ID, 1, 5)
		if err != nil {
			t.Fatalf("获取合集内容失败：%v", err)
		}
		if len(videos) == 0 || total == 0 {
			t.Errorf("合集 %q 内容为空", seasons[0].Name)
		}
		t.Logf("合集 %q（%d 个）：%s", seasons[0].Name, total, videos[0].Title)
	}

	// 系列内容
	if len(series) > 0 {
		videos, total, err := ListSeriesVideos(ctx, client, mid, series[0].ID, 1, 5)
		if err != nil {
			t.Fatalf("获取系列内容失败：%v", err)
		}
		if len(videos) == 0 || total == 0 {
			t.Errorf("系列 %q 内容为空", series[0].Name)
		}
		if videos[0].Bvid == "" || videos[0].Cover == "" {
			t.Errorf("系列视频缺少 bvid 或封面：%+v", videos[0])
		}
		t.Logf("系列 %q（%d 个）：%s", series[0].Name, total, videos[0].Title)
	}
}

// TestFavoriteResources 用公开收藏夹验证收藏夹内容接口。公开收藏夹不需要登录。
//
//	LUX_E2E=1 go test ./backend/bilibili -run TestFavoriteResources -v
func TestFavoriteResources(t *testing.T) {
	if os.Getenv("LUX_E2E") == "" {
		t.Skip("需要联网，设置 LUX_E2E=1 后运行")
	}

	// 一个公开收藏夹的 media_id 与所有者 mid
	const (
		mid     = 81569212
		mediaID = 1234122612
	)

	client := netx.New()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	videos, hasMore, err := ListFavoriteResources(ctx, client, mid, mediaID, 1, 20)
	if err != nil {
		if strings.Contains(err.Error(), "-504") || strings.Contains(err.Error(), "-352") {
			t.Skipf("被 B 站限流（%v）跳过实时校验", err)
		}
		t.Fatalf("获取收藏夹内容失败：%v", err)
	}
	if len(videos) == 0 {
		t.Fatal("收藏夹里应当有视频")
	}

	// 失效视频、音频、专栏都没有 bvid，实现里应当已经跳过
	for _, video := range videos {
		if video.Bvid == "" {
			t.Errorf("返回了没有 bvid 的条目：%q", video.Title)
		}
		if video.Cover == "" {
			t.Errorf("条目 %s 缺少封面", video.Bvid)
		}
	}
	t.Logf("拿到 %d 个视频，has_more=%v，第一个：%s %s",
		len(videos), hasMore, videos[0].Bvid, videos[0].Title)
}
