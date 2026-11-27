// Package store 用 SQLite 持久化下载历史，让「已下载」列表在重启后仍然存在。
//
// 用的是 modernc.org/sqlite：纯 Go 实现，不需要 CGO，交叉编译和签名都省事。
package store

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite" // 注册 sqlite 驱动
)

// Record 是一条下载记录。
type Record struct {
	ID       string
	Bvid     string
	URL      string
	Title    string
	Cover    string
	Owner    string
	Duration int
	FilePath string
	FileSize int64
	Finished int64
}

// Store 是历史记录的存储。
type Store struct {
	db *sql.DB
}

const schema = `
CREATE TABLE IF NOT EXISTS history (
	id        TEXT PRIMARY KEY,
	bvid      TEXT    NOT NULL DEFAULT '',
	url       TEXT    NOT NULL DEFAULT '',
	title     TEXT    NOT NULL DEFAULT '',
	cover     TEXT    NOT NULL DEFAULT '',
	owner     TEXT    NOT NULL DEFAULT '',
	duration  INTEGER NOT NULL DEFAULT 0,
	file_path TEXT    NOT NULL DEFAULT '',
	file_size INTEGER NOT NULL DEFAULT 0,
	finished  INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_history_finished ON history(finished DESC);
`

// Open 打开（必要时创建）指定路径的数据库。
func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("创建数据目录失败：%w", err)
	}

	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, err
	}
	if _, err := db.Exec(schema); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("初始化历史表失败：%w", err)
	}
	return &Store{db: db}, nil
}

// Save 写入一条记录，同 id 覆盖。
func (s *Store) Save(record Record) error {
	if record.ID == "" {
		return errors.New("记录缺少 id")
	}
	if record.Finished == 0 {
		record.Finished = time.Now().Unix()
	}

	_, err := s.db.Exec(`
INSERT INTO history (id, bvid, url, title, cover, owner, duration, file_path, file_size, finished)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
	title     = excluded.title,
	cover     = excluded.cover,
	file_path = excluded.file_path,
	file_size = excluded.file_size,
	finished  = excluded.finished`,
		record.ID, record.Bvid, record.URL, record.Title, record.Cover, record.Owner,
		record.Duration, record.FilePath, record.FileSize, record.Finished)
	return err
}

// List 按完成时间倒序返回最近 limit 条记录。
func (s *Store) List(limit int) ([]Record, error) {
	if limit <= 0 {
		limit = 500
	}

	rows, err := s.db.Query(`
SELECT id, bvid, url, title, cover, owner, duration, file_path, file_size, finished
FROM history ORDER BY finished DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var records []Record
	for rows.Next() {
		var record Record
		if err := rows.Scan(&record.ID, &record.Bvid, &record.URL, &record.Title,
			&record.Cover, &record.Owner, &record.Duration, &record.FilePath,
			&record.FileSize, &record.Finished); err != nil {
			return nil, err
		}
		records = append(records, record)
	}
	return records, rows.Err()
}

// Delete 删除一条记录，id 不存在时什么也不做。
func (s *Store) Delete(id string) error {
	_, err := s.db.Exec("DELETE FROM history WHERE id = ?", id)
	return err
}

// Clear 清空全部记录。
func (s *Store) Clear() error {
	_, err := s.db.Exec("DELETE FROM history")
	return err
}

// Close 关闭数据库。
func (s *Store) Close() error {
	return s.db.Close()
}
