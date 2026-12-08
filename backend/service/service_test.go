package service

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"bilidowner/backend/bilibili"
	"bilidowner/backend/merger"
	"bilidowner/backend/store"
)

const testVideoURL = "https://www.bilibili.com/video/BV1GJ411x7h7"

// testMultiPageURL 是一个纯分 P 的视频（没有挂进任何合辑）。
// 注意别选那种「既分 P 又在合辑里」的视频：解析时会先走合辑分支，测不到多 P。
const testMultiPageURL = "https://www.bilibili.com/video/BV1cQap6UEr2"

// TestMultiPageExpands 验证多 P 视频会展开成多条。
// 之前 Enqueue 只取了解析结果的第一条，分 P 视频其实只下了第一集，这里守住这个行为。
//
//	LUX_E2E=1 go test ./backend/service -run TestMultiPageExpands -v
func TestMultiPageExpands(t *testing.T) {
	if os.Getenv("LUX_E2E") == "" {
		t.Skip("需要联网，设置 LUX_E2E=1 后运行")
	}

	svc := New()
	items, err := svc.Enqueue(testMultiPageURL)
	if err != nil {
		t.Fatalf("解析分 P 视频失败：%v", err)
	}
	// 这个测试视频是别人维护的，分 P 数会变，这里只守住「展开成多条」和下面的不变量
	if len(items) < 2 {
		t.Fatalf("该视频应当展开成多条，实际 %d 条", len(items))
	}

	// 作者随时可能把它挂进合辑，那样就会改走合辑分支、目录变成多级。
	// 这种情况属于测试数据变了，跳过而不是报失败。
	for _, item := range items {
		if strings.Contains(item.Folder, "/") {
			t.Skipf("该视频现在已被作者挂进合辑（目录 %q），跳过纯分 P 的校验", item.Folder)
		}
	}

	// 展开成多条时按需解析：条目只带基本信息，清晰度等到下载那一条时再解析
	for _, item := range items {
		if len(item.Streams) != 0 {
			t.Errorf("条目 %q 不该在解析阶段就解析清晰度", item.Title)
		}
	}
	for _, item := range items[:min(3, len(items))] {
		t.Logf("  - %s｜%s", item.Title, item.URL)
	}
	t.Logf("共展开 %d 条", len(items))

	// 标题应当区分出不同的分集
	if items[0].Title == items[1].Title {
		t.Errorf("不同分集的标题不应当相同：%q", items[0].Title)
	}

	// 每条要有各自的链接。之前所有条目共用同一个链接，
	// 下载时按条目重新解析会全部落到第一集。
	seen := make(map[string]string, len(items))
	folder := ""
	for _, item := range items {
		if item.URL == "" {
			t.Errorf("条目 %q 没有链接", item.Title)
		}
		if first, ok := seen[item.URL]; ok {
			t.Errorf("链接重复：%s（%q 与 %q）", item.URL, first, item.Title)
		}
		seen[item.URL] = item.Title
		// av 号也要带上，界面上粘贴 av 链接时靠它认出是哪一 P
		if item.Aid == 0 {
			t.Errorf("条目 %q 没有带上 av 号", item.Title)
		}

		// 同一个视频的多 P 要归到同一个目录
		if folder == "" {
			folder = item.Folder
		} else if item.Folder != folder {
			t.Errorf("多 P 应当归到同一个目录，出现两个：%q 与 %q", folder, item.Folder)
		}
	}
	if folder == "" {
		t.Error("多 P 条目应当带上所属目录")
	}
}

// testUgcSeasonURL 是一个属于 13 集合辑的视频。
// 页面里的 sections 是空的，章节信息只能从 view 接口的 ugc_season 拿到。
const testUgcSeasonURL = "https://www.bilibili.com/video/BV1NNKt6KET2"

// TestUgcSeasonExpands 验证「合辑」里的视频会展开成整个合辑。
//
//	LUX_E2E=1 go test ./backend/service -run TestUgcSeasonExpands -v
func TestUgcSeasonExpands(t *testing.T) {
	if os.Getenv("LUX_E2E") == "" {
		t.Skip("需要联网，设置 LUX_E2E=1 后运行")
	}

	svc := New()
	items, err := svc.Enqueue(testUgcSeasonURL)
	if err != nil {
		t.Fatalf("解析合辑视频失败：%v", err)
	}
	if len(items) < 2 {
		t.Fatalf("该视频属于一个多集合辑，应当展开成多条，实际 %d 条", len(items))
	}

	for _, item := range items[:min(3, len(items))] {
		t.Logf("  - %s｜%s｜%d 秒", item.Title, item.Bvid, item.Duration)
	}
	t.Logf("合辑共展开 %d 条", len(items))

	// 每条都要有自己的 BV 号、链接和封面。
	// 之前这里沿用了第一条的元数据，整个合辑全是同一个 BV 号、同一张封面，
	// 命名规则里用 %bvid% 会撞名，按条目重新解析也全会落到同一个视频。
	seenBV := make(map[string]string, len(items))
	seenCover := make(map[string]string, len(items))
	folder := ""
	for _, item := range items {
		if item.Bvid == "" {
			t.Errorf("条目 %q 没有 BV 号", item.Title)
		}
		if item.URL == "" {
			t.Errorf("条目 %q 没有链接", item.Title)
		}
		if item.CoverRaw == "" {
			t.Errorf("条目 %q 没有封面", item.Title)
		}
		if first, ok := seenBV[item.Bvid]; ok {
			t.Errorf("BV 号重复：%s（%q 与 %q）", item.Bvid, first, item.Title)
		}
		if first, ok := seenCover[item.CoverRaw]; ok {
			t.Errorf("封面重复：%q 与 %q 共用同一张", first, item.Title)
		}
		seenBV[item.Bvid] = item.Title
		seenCover[item.CoverRaw] = item.Title

		// 目录按「大合集/子合集/单集」分层，同一个合集的第一级必须是一致的
		if item.Folder == "" {
			t.Errorf("条目 %q 应当带上所属目录", item.Title)
			continue
		}
		parts := strings.Split(item.Folder, "/")
		if len(parts) < 2 {
			t.Errorf("条目 %q 的目录层级太少：%q", item.Title, item.Folder)
		}
		if folder == "" {
			folder = parts[0]
		} else if parts[0] != folder {
			t.Errorf("同属一个合集，大合集名应当一致，出现两个：%q 与 %q", folder, parts[0])
		}
	}
	t.Logf("大合集目录：%s", folder)
}

// testMultiSectionSeasonURL 是一条属于「大合集分成好几个子合集」的视频。
// 它所在的合集有 5 个子合集共 16 集，而它自己在第 4 个子合集里，
// 用来守住「只解析第一个子合集」这个回归。
const testMultiSectionSeasonURL = "https://www.bilibili.com/video/BV1t8aT6mEJg"

// TestUgcSeasonMultiSection 验证多子合集的合集会把每一章都摊平展开。
//
//	LUX_E2E=1 go test ./backend/service -run TestUgcSeasonMultiSection -v
func TestUgcSeasonMultiSection(t *testing.T) {
	if os.Getenv("LUX_E2E") == "" {
		t.Skip("需要联网，设置 LUX_E2E=1 后运行")
	}

	svc := New()
	items, err := svc.Enqueue(testMultiSectionSeasonURL)
	if err != nil {
		t.Fatalf("解析合集失败：%v", err)
	}
	if len(items) < 2 {
		t.Fatalf("该视频属于一个多集合辑，应当展开成多条，实际 %d 条", len(items))
	}

	season := ""
	sections := make(map[string]bool)
	hasTarget := false
	for _, item := range items {
		parts := strings.Split(item.Folder, "/")
		if len(parts) != 3 {
			t.Errorf("条目 %q 的目录应当是「大合集/子合集/单集」三级，实际 %q", item.Title, item.Folder)
			continue
		}
		if season == "" {
			season = parts[0]
		} else if parts[0] != season {
			t.Errorf("同属一个合集，大合集名应当一致，出现两个：%q 与 %q", season, parts[0])
		}
		sections[parts[1]] = true
		// av 号也要带上：界面上粘贴 av 链接进来时靠它认出是哪一集
		if item.Aid == 0 {
			t.Errorf("条目 %q 没有带上 av 号", item.Title)
		}
		if item.Bvid == "BV1t8aT6mEJg" {
			hasTarget = true
			if item.Aid == 0 {
				t.Error("链接指向的那条视频没有带上 av 号")
			}
		}
	}

	// 回归点：这条视频在第 4 个子合集里，只取 Sections[0] 时它根本不会出现
	if !hasTarget {
		t.Error("链接指向的那条视频没有出现在展开结果里")
	}
	if len(sections) < 2 {
		t.Errorf("该合集有多个子合集，实际只展开出 %d 个：%v", len(sections), sections)
	}
	t.Logf("大合集 %s：展开 %d 条，子合集 %d 个", season, len(items), len(sections))
}

// testBigSeasonURL 是一个超过一页的合集（165 条），用来验证列表会翻页取完。
const testBigSeasonURL = "https://space.bilibili.com/527233131/collectiondetail?sid=5051824"

// TestSpaceSeasonPaginates 验证合集内容会一直翻页取完，而不是只拿第一页。
//
//	LUX_E2E=1 go test ./backend/service -run TestSpaceSeasonPaginates -v
func TestSpaceSeasonPaginates(t *testing.T) {
	if os.Getenv("LUX_E2E") == "" {
		t.Skip("需要联网，设置 LUX_E2E=1 后运行")
	}

	svc := New()
	target, err := svc.ResolveSpace(testBigSeasonURL)
	if err != nil {
		t.Fatalf("解析合集失败：%v", err)
	}
	if target.Total <= 100 {
		t.Fatalf("这个合集应当超过一页，实际总数 %d", target.Total)
	}
	if len(target.Videos) != target.Total {
		t.Fatalf("应当翻页取完，实际 %d / %d 条", len(target.Videos), target.Total)
	}

	seen := make(map[string]bool, len(target.Videos))
	for _, video := range target.Videos {
		if video.Bvid == "" {
			t.Errorf("条目 %q 没有 BV 号", video.Title)
		}
		if seen[video.Bvid] {
			t.Errorf("翻页出现重复条目：%s", video.Bvid)
		}
		seen[video.Bvid] = true
	}
	t.Logf("合集共 %d 条，已全部取回", len(target.Videos))
}

// testCourseURL 是一门课程的单章链接，该章是免费试看的。
const testCourseURL = "https://www.bilibili.com/cheese/play/ep1136527"

// TestCourseParse 验证课程（cheese）链接能被解析。
// 课程走的是 pugv 系列接口，数据在 data 字段且流用 snake_case 的 base_url。
//
//	LUX_E2E=1 go test ./backend/service -run TestCourseParse -v
func TestCourseParse(t *testing.T) {
	if os.Getenv("LUX_E2E") == "" {
		t.Skip("需要联网，设置 LUX_E2E=1 后运行")
	}

	svc := New()
	items, err := svc.Enqueue(testCourseURL)
	if err != nil {
		t.Fatalf("解析课程失败：%v", err)
	}
	if len(items) == 0 {
		t.Fatal("没有解析出任何章节")
	}
	if len(items) != 1 {
		t.Fatalf("单章链接应当只解析出 1 条，实际 %d 条", len(items))
	}

	item := items[0]
	if item.State != StatePending {
		t.Fatalf("免费试看章节应当解析成功，实际状态 %s：%s", item.State, item.Error)
	}
	if len(item.Streams) == 0 {
		t.Fatal("没有解析到任何清晰度")
	}
	if item.Cover == "" {
		t.Error("应当补充上课程封面")
	}
	if item.Owner == "" {
		t.Error("应当补充上课程讲师")
	}
	t.Logf("课程章节：%s", item.Title)
	t.Logf("讲师 %s，时长 %d 秒", item.Owner, item.Duration)

	// 最高清晰度应当包含 HEVC / AV1 这类编码，说明 fnval=4048 生效了
	t.Logf("可用清晰度 %d 个，最高：%s", len(item.Streams), item.Streams[0].Quality)
	for _, stream := range item.Streams {
		if stream.Audio == "" {
			t.Errorf("清晰度 %s 缺少音轨描述", stream.Quality)
		}
	}
}

// testCourseSeasonURL 是整季课程链接，用来验证多章节展开。
const testCourseSeasonURL = "https://www.bilibili.com/cheese/play/ss34837"

// TestCourseSeasonExpands 验证整季课程会展开成多个条目。
// 付费章节拿不到播放地址，会被标成失败，但不应该让整个解析失败。
//
//	LUX_E2E=1 go test ./backend/service -run TestCourseSeasonExpands -v
func TestCourseSeasonExpands(t *testing.T) {
	if os.Getenv("LUX_E2E") == "" {
		t.Skip("需要联网，设置 LUX_E2E=1 后运行")
	}

	svc := New()
	items, err := svc.Enqueue(testCourseSeasonURL)
	if err != nil {
		t.Fatalf("解析整季课程失败：%v", err)
	}
	if len(items) < 2 {
		t.Fatalf("整季课程应当展开成多个章节，实际 %d 条", len(items))
	}

	pending, failed := 0, 0
	for _, item := range items {
		if item.State == StatePending {
			pending++
		} else {
			failed++
		}
	}
	t.Logf("共 %d 章：可下载 %d 章，需要购买 %d 章", len(items), pending, failed)
	if pending == 0 {
		t.Error("至少应当有免费试看的章节可以下载")
	}

	// 每个条目的标题都应当带上课程名
	for _, item := range items[:min(2, len(items))] {
		t.Logf("  - [%s] %s", item.State, item.Title)
	}
}

// TestLazyItemDownloads 合集条目在解析阶段只拿到基本信息，点下载要能正常开始。
//
// 之前这里把「只带基本信息」的结果当成解析结果缓存了下来，
// 点下载直接报「没有可用的视频流」。
//
//	LUX_E2E=1 go test ./backend/service -run TestLazyItemDownloads -v
func TestLazyItemDownloads(t *testing.T) {
	if os.Getenv("LUX_E2E") == "" {
		t.Skip("需要联网，设置 LUX_E2E=1 后运行")
	}

	svc := New()
	svc.prefs.OutputDir = t.TempDir()

	items, err := svc.Enqueue(testUgcSeasonURL)
	if err != nil {
		t.Fatalf("解析失败：%v", err)
	}
	target := items[len(items)-1]
	if added := svc.ConfirmPick([]string{target.ID}); len(added) != 1 {
		t.Fatal("确认条目失败")
	}

	if err := svc.StartDownload(target.ID); err != nil {
		t.Fatalf("启动下载失败：%v", err)
	}

	// 只验到「清晰度解析出来了、下载能开始」为止，解析出来就取消，
	// 不真下完整条视频，省得测试被 CDN 速度拖住。
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		svc.mu.Lock()
		item := svc.items[target.ID]
		streams, errText := len(item.Streams), item.Error
		svc.mu.Unlock()

		if errText != "" {
			t.Fatalf("下载失败：%s", errText)
		}
		if streams > 0 {
			svc.CancelItem(target.ID)
			t.Logf("解析出 %d 个清晰度，下载可以正常开始", streams)
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
	t.Fatal("等待解析清晰度超时")
}

// TestContentPersists 下载内容的勾选要能落盘，并在「重启」后原样读回来。
// 用临时 HOME 骗过 os.UserConfigDir，不去动真实配置目录。
func TestContentPersists(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	svc := New()
	want := Content{Cover: true, DanmakuASS: true, AudioMP3: true, VideoSound: true}
	prefs := svc.GetPreferences()
	prefs.OutputDir = t.TempDir()
	prefs.Content = want
	if err := svc.SavePreferences(prefs); err != nil {
		t.Fatalf("保存设置失败：%v", err)
	}

	// 重新读一次，等价于重启应用
	if got := loadPreferences().Content; got != want {
		t.Fatalf("下载内容没有原样读回来：\n期望 %+v\n实际 %+v", want, got)
	}
}

// TestLegacyContentMigrates 旧版本的三字段配置升级后不能变成「什么都没勾」。
func TestLegacyContentMigrates(t *testing.T) {
	got := migrateContent([]byte(`{"content":{"danmaku":true,"subtitle":false,"cover":true}}`))
	want := Content{Cover: true, DanmakuASS: true, VideoSound: true}
	if got != want {
		t.Fatalf("迁移结果不对：\n期望 %+v\n实际 %+v", want, got)
	}

	if got := migrateContent([]byte(`{}`)); got != DefaultContent() {
		t.Fatalf("没有这一段时应当用默认值，实际 %+v", got)
	}
}

// TestEnqueueKeepsItemsStaged 解析只是给人挑，不该动待下载列表。
//
//	LUX_E2E=1 go test ./backend/service -run TestEnqueueKeepsItemsStaged -v
func TestEnqueueKeepsItemsStaged(t *testing.T) {
	if os.Getenv("LUX_E2E") == "" {
		t.Skip("需要联网，设置 LUX_E2E=1 后运行")
	}

	svc := New()
	items, err := svc.Enqueue(testUgcSeasonURL)
	if err != nil {
		t.Fatalf("解析失败：%v", err)
	}
	if len(items) == 0 {
		t.Fatal("应当解析出条目")
	}
	if got := len(svc.ListItems()); got != 0 {
		t.Fatalf("解析阶段不该有待下载条目，实际 %d 条", got)
	}

	// 只确认其中两条，其余的应当被丢掉
	ids := []string{items[0].ID, items[2].ID}
	added := svc.ConfirmPick(ids)
	if len(added) != 2 {
		t.Fatalf("确认两条应当加入两条，实际 %d 条", len(added))
	}
	if got := len(svc.ListItems()); got != 2 {
		t.Fatalf("待下载里应当只有确认过的两条，实际 %d 条", got)
	}

	// 再确认一次不会重复加：暂存区已经清空了
	if got := svc.ConfirmPick(ids); len(got) != 0 {
		t.Fatalf("重复确认不该再加条目，实际 %d 条", len(got))
	}

	// 合集条目这份解析结果只带了基本信息，不能缓存进 resolved：
	// 缓存下来下载时会直接报「没有可用的视频流」，要留给下载时按条目重新解析。
	svc.mu.Lock()
	_, cached := svc.resolved[items[0].ID]
	svc.mu.Unlock()
	if cached {
		t.Error("只带基本信息的解析结果不该被缓存，否则点下载会报没有可用的视频流")
	}
}

// TestResolveStreamsStaysOnSingleItem 按条目重新解析时只能解析这一条。
//
// 合集成员的链接如果还去展开整个合集，拿回来的第一条并不是要下的那一条，
// 结果就是「下 A 得到 B」。这里挑合集的最后一条来守这个行为。
//
//	LUX_E2E=1 go test ./backend/service -run TestResolveStreamsStaysOnSingleItem -v
func TestResolveStreamsStaysOnSingleItem(t *testing.T) {
	if os.Getenv("LUX_E2E") == "" {
		t.Skip("需要联网，设置 LUX_E2E=1 后运行")
	}

	svc := New()
	items, err := svc.Enqueue(testUgcSeasonURL)
	if err != nil {
		t.Fatalf("解析合辑失败：%v", err)
	}
	if len(items) < 2 {
		t.Fatalf("需要多条才能验证，实际 %d 条", len(items))
	}

	// 最后一条的链接和第一条不同，正好能验出「解析串台」
	target := items[len(items)-1]
	if added := svc.ConfirmPick([]string{target.ID}); len(added) != 1 {
		t.Fatal("确认条目失败")
	}

	data, err := svc.resolveStreams(target.ID)
	if err != nil {
		t.Fatalf("重新解析失败：%v", err)
	}
	if len(data.Streams) == 0 {
		t.Fatal("按条目重新解析应当拿到清晰度")
	}

	got, _ := bilibili.ID(data.URL)
	if got != target.Bvid {
		t.Errorf("解析到了 %s，期望 %s（应只解析被点的那一条）", got, target.Bvid)
	}

	// 解析阶段没查的元数据要在这时候补上，
	// 否则「封面」这个产出和下载记录里的封面都会是空的
	svc.mu.Lock()
	cover := svc.items[target.ID].CoverRaw
	svc.mu.Unlock()
	if cover == "" {
		t.Error("重新解析后条目应当补上自己的封面")
	}
}

// TestHistoryRoundTrip 验证下载历史能落库、并在「重启」后回到已下载列表。
// 用临时目录里的数据库，不依赖应用的真实配置目录。
func TestHistoryRoundTrip(t *testing.T) {
	dir := t.TempDir()
	history, err := store.Open(filepath.Join(dir, "history.db"))
	if err != nil {
		t.Fatalf("打开历史库失败：%v", err)
	}
	defer history.Close() // nolint

	svc := New()
	svc.store = history

	// 造一个刚下载完的条目
	videoPath := filepath.Join(dir, "视频.mp4")
	if err := os.WriteFile(videoPath, []byte("0123456789"), 0o644); err != nil {
		t.Fatal(err)
	}
	svc.mu.Lock()
	svc.items["i1"] = &Item{
		ID:       "i1",
		State:    StateDone,
		URL:      testVideoURL,
		Bvid:     "BV1GJ411x7h7",
		Title: "测试视频",
		// B 站接口给的原图地址多是 http://，webview 会拦掉，历史里必须转成 https
		CoverRaw: "http://i0.hdslb.com/bfs/archive/cover.jpg",
		Owner:    "测试 UP",
		Duration: 213,
	}
	svc.order = append(svc.order, "i1")
	svc.mu.Unlock()

	svc.saveHistory("i1", videoPath)

	svc.mu.Lock()
	historyID := svc.items["i1"].HistoryID
	svc.mu.Unlock()
	if historyID == "" {
		t.Fatal("保存历史后条目上应当记下 HistoryID")
	}

	records, err := history.List(10)
	if err != nil {
		t.Fatalf("读取历史失败：%v", err)
	}
	if len(records) != 1 {
		t.Fatalf("历史里应当有 1 条，实际 %d 条", len(records))
	}
	if records[0].Title != "测试视频" || records[0].FilePath != videoPath {
		t.Errorf("历史字段不对：%+v", records[0])
	}
	if records[0].FileSize != 10 {
		t.Errorf("应当记录文件大小 10，实际 %d", records[0].FileSize)
	}
	if !strings.HasPrefix(records[0].Cover, "https://") {
		t.Errorf("历史里应当存 https 封面，实际 %q", records[0].Cover)
	}

	// 模拟重启：新建服务并加载历史
	fresh := New()
	fresh.store = history
	fresh.loadHistory()

	items := fresh.ListItems()
	if len(items) != 1 {
		t.Fatalf("重启后应当回显 1 条，实际 %d 条", len(items))
	}
	if items[0].State != StateDone || items[0].Title != "测试视频" || items[0].FilePath != videoPath {
		t.Errorf("回显的条目不对：%+v", items[0])
	}
	if items[0].HistoryID != historyID {
		t.Errorf("回显条目的 HistoryID 应当是 %q，实际 %q", historyID, items[0].HistoryID)
	}
	// 历史回显的封面必须是 https 缩略图，否则 webview 拦 http 会显示空白
	if !strings.HasPrefix(items[0].Cover, "https://") || !strings.Contains(items[0].Cover, "@320w_180h_1c.webp") {
		t.Errorf("回显的封面应当是 https 缩略图，实际 %q", items[0].Cover)
	}
	if !strings.HasPrefix(items[0].CoverRaw, "https://") {
		t.Errorf("回显的原图地址也应当是 https，实际 %q", items[0].CoverRaw)
	}

	// 移除条目时应当连历史一起删掉
	if err := fresh.RemoveItem(items[0].ID); err != nil {
		t.Fatalf("移除条目失败：%v", err)
	}
	records, err = history.List(10)
	if err != nil {
		t.Fatalf("读取历史失败：%v", err)
	}
	if len(records) != 0 {
		t.Errorf("移除条目后历史应当为空，实际还剩 %d 条", len(records))
	}
}

// TestExtractAudioFormats 验证分离音频的三种输出格式都能产出对应容器。
// m4a 与 aac 是流拷贝，mp3 是重新编码；找不到 ffmpeg 时跳过。
func TestExtractAudioFormats(t *testing.T) {
	ffmpegPath, err := filepath.Abs(filepath.Join("..", "..", "bin", "ffmpeg"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(ffmpegPath); err != nil {
		t.Skipf("找不到 ffmpeg：%s", ffmpegPath)
	}

	dir := t.TempDir()
	source := filepath.Join(dir, "source.m4a")
	// 先造一段 1 秒的 AAC 音轨当源文件
	out, err := exec.Command(ffmpegPath, "-y", "-v", "error",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=1",
		"-c:a", "aac", source).CombinedOutput()
	if err != nil {
		t.Fatalf("生成测试音频失败：%v\n%s", err, out)
	}

	svc := New()
	svc.merger = &merger.FFmpeg{Path: ffmpegPath}

	for _, format := range []string{"m4a", "aac", "mp3"} {
		result, err := svc.ExtractAudio(source, format)
		if err != nil {
			t.Fatalf("分离 %s 失败：%v", format, err)
		}
		if got := filepath.Ext(result.OutputPath); got != "."+format {
			t.Errorf("输出后缀不对：%s", result.OutputPath)
		}
		info, err := os.Stat(result.OutputPath)
		if err != nil || info.Size() == 0 {
			t.Errorf("%s 没有产出文件", format)
			continue
		}

		head := make([]byte, 8)
		file, err := os.Open(result.OutputPath)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = file.Read(head)
		_ = file.Close()

		switch format {
		case "m4a":
			if string(head[4:8]) != "ftyp" {
				t.Errorf("m4a 文件头不对：% x", head)
			}
		case "aac":
			if head[0] != 0xFF || head[1]&0xF0 != 0xF0 {
				t.Errorf("aac 应当是 ADTS 流：% x", head)
			}
		case "mp3":
			isID3 := string(head[:3]) == "ID3"
			isFrame := head[0] == 0xFF && head[1]&0xE0 == 0xE0
			if !isID3 && !isFrame {
				t.Errorf("mp3 文件头不对：% x", head)
			}
		}
		t.Logf("%s：%s（%d 字节）", format, filepath.Base(result.OutputPath), info.Size())
	}

	// 源不是 AAC（这里用 FLAC）时流拷贝会失败，应当自动重编码兜底
	flacSource := filepath.Join(dir, "source.flac")
	out, err = exec.Command(ffmpegPath, "-y", "-v", "error",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=1",
		"-c:a", "flac", flacSource).CombinedOutput()
	if err != nil {
		t.Fatalf("生成 FLAC 测试音频失败：%v\n%s", err, out)
	}
	fallback, err := svc.ExtractAudio(flacSource, "m4a")
	if err != nil {
		t.Fatalf("非 AAC 源应当自动重编码，实际失败：%v", err)
	}
	if !strings.Contains(fallback.Message, "重新编码") {
		t.Errorf("走兜底后应当提示用户，实际：%s", fallback.Message)
	}
	if info, statErr := os.Stat(fallback.OutputPath); statErr != nil || info.Size() == 0 {
		t.Error("兜底重编码没有产出文件")
	} else {
		t.Logf("FLAC 源兜底：%s（%d 字节）", filepath.Base(fallback.OutputPath), info.Size())
	}

	// 不认识的格式要直接拒绝，不能落一个错后缀的文件
	if _, err := svc.ExtractAudio(source, "flac"); err == nil {
		t.Error("不支持的格式应当报错")
	}
}

// TestDownloadPipeline 跑通「入队 → 下载 → 合并 → 落盘」的完整链路。
// 需要联网与 ffmpeg，默认跳过：
//
//	LUX_E2E=1 go test ./backend/service -run TestDownloadPipeline -v
func TestDownloadPipeline(t *testing.T) {
	if os.Getenv("LUX_E2E") == "" {
		t.Skip("需要联网，设置 LUX_E2E=1 后运行")
	}

	ffmpegPath, err := filepath.Abs(filepath.Join("..", "..", "bin", "ffmpeg"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(ffmpegPath); err != nil {
		t.Fatalf("找不到 ffmpeg：%s", ffmpegPath)
	}

	svc := New()
	// 测试的工作目录是包目录，因此显式指定 ffmpeg 路径。
	svc.merger = &merger.FFmpeg{Path: ffmpegPath}
	svc.prefs.OutputDir = t.TempDir()
	// 用自定义命名模板验证文件名生成：序号补零 + 标题 + 画质（不带编码串）
	svc.prefs.NameTemplate = "%index:2%_%title%_%quality%"

	items, err := svc.Enqueue(testVideoURL)
	if err != nil {
		t.Fatalf("入队失败：%v", err)
	}
	if len(items) != 1 {
		t.Fatalf("单个视频链接应当解析出 1 条，实际 %d 条", len(items))
	}
	item := items[0]
	if item.State != StatePending {
		t.Fatalf("入队后状态应为 pending，实际为 %s", item.State)
	}
	if len(item.Streams) == 0 {
		t.Fatal("没有解析到任何清晰度")
	}
	// 解析完还要确认才会进待下载，这里模拟用户点「添加」
	if added := svc.ConfirmPick([]string{item.ID}); len(added) != 1 {
		t.Fatalf("确认条目失败，实际加入 %d 条", len(added))
	}
	t.Logf("解析成功：%s", item.Title)
	t.Logf("UP 主 %s，时长 %d 秒，封面 %s", item.Owner, item.Duration, item.Cover)

	// 选体积最小的流，保证测试尽快结束。
	smallest := item.Streams[0]
	for _, stream := range item.Streams {
		if stream.Size < smallest.Size {
			smallest = stream
		}
	}
	if err := svc.SetItemStream(item.ID, smallest.ID); err != nil {
		t.Fatalf("切换清晰度失败：%v", err)
	}
	t.Logf("选用清晰度：%s｜音轨：%s（%d 字节）", smallest.Quality, smallest.Audio, smallest.Size)
	if smallest.Audio == "" {
		t.Error("每一条流都应当带上音轨描述，实际为空")
	}

	// 默认勾选只有封面和有声视频，这里显式把弹幕、字幕也打开，
	// 好在一次下载里把三类素材都验到。
	if err := svc.SetItemContent(item.ID, Content{
		Cover: true, DanmakuASS: true, SubtitleSRT: true, VideoSound: true,
	}); err != nil {
		t.Fatalf("设置下载内容失败：%v", err)
	}

	if err := svc.StartDownload(item.ID); err != nil {
		t.Fatalf("启动下载失败：%v", err)
	}

	deadline := time.Now().Add(5 * time.Minute)
	for time.Now().Before(deadline) {
		current := svc.ListItems()[0]
		if current.State == StateDownloading {
			time.Sleep(time.Second)
			continue
		}
		if current.State != StateDone {
			t.Fatalf("任务未完成：%s / %s", current.State, current.Error)
		}

		info, err := os.Stat(current.FilePath)
		if err != nil {
			t.Fatalf("产物不存在：%v", err)
		}
		if info.Size() == 0 {
			t.Fatal("产物是空文件")
		}
		t.Logf("产物：%s（%d 字节）", filepath.Base(current.FilePath), info.Size())

		checkNaming(t, current.FilePath)

		// 用 ffmpeg 完整解复用一遍，确认合并结果真的可用。
		output, err := exec.Command(
			ffmpegPath, "-v", "error", "-i", current.FilePath, "-f", "null", "-",
		).CombinedOutput()
		if err != nil {
			t.Fatalf("产物校验失败：%v\n%s", err, output)
		}
		t.Log("产物校验通过")

		checkAssets(t, current.FilePath)
		return
	}
	t.Fatal("任务超时")
}

// checkNaming 校验命名模板的渲染结果，以及「一个视频一个目录」。
func checkNaming(t *testing.T, videoPath string) {
	t.Helper()

	name := filepath.Base(videoPath)
	if !strings.HasPrefix(name, "01_") {
		t.Errorf("模板 %%index:2%% 应当渲染成 01_ 开头，实际文件名 %s", name)
	}
	for _, codec := range []string{"avc1", "hev1", "av01"} {
		if strings.Contains(name, codec) {
			t.Errorf("模板 %%quality%% 不应包含编码串 %s，实际文件名 %s", codec, name)
		}
	}
	if !strings.HasSuffix(name, ".mp4") {
		t.Errorf("产物扩展名应当保留，实际文件名 %s", name)
	}

	// 单独一条没有容器，目录名就用命名规则渲染出来的名字，和文件同名
	dir := filepath.Dir(videoPath)
	if want := strings.TrimSuffix(name, filepath.Ext(name)); filepath.Base(dir) != want {
		t.Errorf("目录名应当和文件名一致（%s），实际目录 %s", want, dir)
	}
	t.Logf("命名校验通过：%s", filepath.Join(filepath.Base(dir), name))
}

// checkAssets 校验弹幕与封面这两个必产素材。
func checkAssets(t *testing.T, videoPath string) {
	t.Helper()
	base := strings.TrimSuffix(videoPath, filepath.Ext(videoPath))

	assBody, err := os.ReadFile(base + ".ass")
	if err != nil {
		t.Fatalf("弹幕文件不存在：%v", err)
	}
	if !bytes.Contains(assBody, []byte("[V4+ Styles]")) {
		t.Fatal("弹幕 ASS 缺少样式定义")
	}
	dialogues := bytes.Count(assBody, []byte("Dialogue:"))
	if dialogues == 0 {
		t.Fatal("弹幕 ASS 没有任何弹幕")
	}
	t.Logf("弹幕：%s（%d 条）", filepath.Base(base)+".ass", dialogues)

	// 封面与视频同名（只差扩展名），扩展名按响应类型决定
	covers, err := filepath.Glob(base + ".*")
	if err != nil {
		t.Fatal(err)
	}
	var cover string
	for _, path := range covers {
		switch strings.ToLower(filepath.Ext(path)) {
		case ".jpg", ".jpeg", ".png", ".webp":
			cover = path
		}
	}
	if cover == "" {
		t.Fatalf("封面文件不存在，目录下的文件：%v", covers)
	}
	info, err := os.Stat(cover)
	if err != nil || info.Size() == 0 {
		t.Fatalf("封面文件无效：%v", err)
	}
	t.Logf("封面：%s（%d 字节）", filepath.Base(cover), info.Size())
}

// TestDefaultContent 默认勾选只有封面和有声视频。
func TestDefaultContent(t *testing.T) {
	got := DefaultContent()
	want := Content{Cover: true, VideoSound: true}
	if got != want {
		t.Fatalf("默认勾选应为 %+v，实际 %+v", want, got)
	}
}

// TestRestoreStateRestoresInterruptedDownload 上次没下完的任务不能还原成「下载中」，
// 否则界面上会挂着一个永远不会动的进度条。
func TestRestoreStateRestoresInterruptedDownload(t *testing.T) {
	cases := []struct {
		saved     ItemState
		wantState ItemState
	}{
		{StateDownloading, StateCanceled},
		{StatePending, StatePending},
		{StateFailed, StateFailed},
		{StateCanceled, StateCanceled},
		{"", StatePending},
	}
	for _, c := range cases {
		state, message := restoreState(c.saved)
		if state != c.wantState {
			t.Errorf("%q 应还原成 %q，实际 %q", c.saved, c.wantState, state)
		}
		if message == "" {
			t.Errorf("%q 还原后应当带上提示文案", c.saved)
		}
	}
}

// TestBumpSeq 重启后新条目不能和还原出来的条目撞 id。
func TestBumpSeq(t *testing.T) {
	svc := &Service{}
	svc.bumpSeq("i7")
	svc.bumpSeq("i3")
	svc.bumpSeq("not-a-number")
	svc.bumpSeq("")
	if svc.seq != 7 {
		t.Fatalf("序号应当推到 7，实际 %d", svc.seq)
	}
}
