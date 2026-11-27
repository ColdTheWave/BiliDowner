package store

import (
	"path/filepath"
	"testing"
)

func openTemp(t *testing.T) *Store {
	t.Helper()

	s, err := Open(filepath.Join(t.TempDir(), "history.db"))
	if err != nil {
		t.Fatalf("打开数据库失败：%v", err)
	}
	t.Cleanup(func() {
		_ = s.Close()
	})
	return s
}

func TestSaveAndList(t *testing.T) {
	s := openTemp(t)

	records := []Record{
		{ID: "h1", Bvid: "BV1GJ411x7h7", Title: "第一个", FilePath: "/tmp/a.mp4", FileSize: 100, Finished: 1000},
		{ID: "h2", Bvid: "BV1xx411c7mD", Title: "第二个", FilePath: "/tmp/b.mp4", FileSize: 200, Finished: 2000},
		{ID: "h3", Bvid: "BV17x411w7KC", Title: "第三个", FilePath: "/tmp/c.mp4", FileSize: 300, Finished: 3000},
	}
	for _, record := range records {
		if err := s.Save(record); err != nil {
			t.Fatalf("保存 %s 失败：%v", record.ID, err)
		}
	}

	got, err := s.List(10)
	if err != nil {
		t.Fatalf("读取失败：%v", err)
	}
	if len(got) != 3 {
		t.Fatalf("应当有 3 条记录，实际 %d 条", len(got))
	}
	// 按完成时间倒序
	if got[0].ID != "h3" || got[2].ID != "h1" {
		t.Errorf("排序不对：%v", []string{got[0].ID, got[1].ID, got[2].ID})
	}
	if got[0].Title != "第三个" || got[0].FileSize != 300 || got[0].FilePath != "/tmp/c.mp4" {
		t.Errorf("字段没有正确回读：%+v", got[0])
	}
}

func TestSaveOverwritesSameID(t *testing.T) {
	s := openTemp(t)

	if err := s.Save(Record{ID: "h1", Title: "旧标题"}); err != nil {
		t.Fatalf("保存失败：%v", err)
	}
	if err := s.Save(Record{ID: "h1", Title: "新标题"}); err != nil {
		t.Fatalf("覆盖失败：%v", err)
	}

	got, err := s.List(10)
	if err != nil {
		t.Fatalf("读取失败：%v", err)
	}
	if len(got) != 1 {
		t.Fatalf("同一个 id 应当只留一条，实际 %d 条", len(got))
	}
	if got[0].Title != "新标题" {
		t.Errorf("期望被覆盖成「新标题」，实际 %q", got[0].Title)
	}
}

func TestDeleteAndClear(t *testing.T) {
	s := openTemp(t)

	for _, id := range []string{"h1", "h2", "h3"} {
		if err := s.Save(Record{ID: id, Title: id}); err != nil {
			t.Fatalf("保存失败：%v", err)
		}
	}

	// 删不存在的 id 不应报错
	if err := s.Delete("nope"); err != nil {
		t.Errorf("删除不存在的记录报错了：%v", err)
	}
	if err := s.Delete("h2"); err != nil {
		t.Fatalf("删除失败：%v", err)
	}

	got, err := s.List(10)
	if err != nil {
		t.Fatalf("读取失败：%v", err)
	}
	if len(got) != 2 {
		t.Fatalf("删除后应当剩 2 条，实际 %d 条", len(got))
	}

	if err := s.Clear(); err != nil {
		t.Fatalf("清空失败：%v", err)
	}
	got, err = s.List(10)
	if err != nil {
		t.Fatalf("读取失败：%v", err)
	}
	if len(got) != 0 {
		t.Errorf("清空后应当没有记录，实际 %d 条", len(got))
	}
}

func TestSaveRejectsEmptyID(t *testing.T) {
	s := openTemp(t)
	if err := s.Save(Record{Title: "没有 id"}); err == nil {
		t.Error("缺少 id 时应当报错")
	}
}

func TestReopenKeepsData(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.db")

	first, err := Open(path)
	if err != nil {
		t.Fatalf("打开失败：%v", err)
	}
	if err := first.Save(Record{ID: "h1", Title: "持久化", Finished: 123}); err != nil {
		t.Fatalf("保存失败：%v", err)
	}
	if err := first.Close(); err != nil {
		t.Fatalf("关闭失败：%v", err)
	}

	second, err := Open(path)
	if err != nil {
		t.Fatalf("重新打开失败：%v", err)
	}
	defer second.Close() // nolint

	got, err := second.List(10)
	if err != nil {
		t.Fatalf("读取失败：%v", err)
	}
	if len(got) != 1 || got[0].Title != "持久化" {
		t.Errorf("重新打开后数据丢了：%+v", got)
	}
}
