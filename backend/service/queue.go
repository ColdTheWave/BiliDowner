package service

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// queueRecord 是待下载队列的落盘形式。
// 只保留下次还能接着下载所需的信息，进度、速度这些运行期字段不落盘。
type queueRecord struct {
	ID        string       `json:"id"`
	State     ItemState    `json:"state"`
	URL       string       `json:"url"`
	Bvid      string       `json:"bvid"`
	Title     string       `json:"title"`
	Cover     string       `json:"cover"`
	CoverRaw  string       `json:"coverRaw"`
	Owner     string       `json:"owner"`
	Duration  int          `json:"duration"`
	PubDate   int64        `json:"pubDate"`
	Desc      string       `json:"desc"`
	Streams   []StreamInfo `json:"streams"`
	StreamID  string       `json:"streamId"`
	Content   Content      `json:"content"`
	Folder    string       `json:"folder"`
	Error     string       `json:"error"`
	CreatedAt int64        `json:"createdAt"`
}

// queuePath 返回待下载队列的落盘位置。
func queuePath() (string, error) {
	dir, err := configDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "queue.json"), nil
}

// saveQueue 把待下载队列写到磁盘。
func (s *Service) saveQueue() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.saveQueueLocked()
}

// saveQueueLocked 在已持有 s.mu 的情况下收集并落盘。
// 队列就几十条，写一个小文件很快，直接在锁里写完即可，
// 省得为了落盘把各处临界区都拆成「先解锁再写」。
//
// 已下载的条目不写进来：它们已经进历史库了，两处都存会出现两份。
func (s *Service) saveQueueLocked() {
	records := make([]queueRecord, 0, len(s.order))
	for _, id := range s.order {
		item, ok := s.items[id]
		if !ok || item.State == StateDone {
			continue
		}
		records = append(records, queueRecord{
			ID:        item.ID,
			State:     item.State,
			URL:       item.URL,
			Bvid:      item.Bvid,
			Title:     item.Title,
			Cover:     item.Cover,
			CoverRaw:  item.CoverRaw,
			Owner:     item.Owner,
			Duration:  item.Duration,
			PubDate:   item.PubDate,
			Desc:      item.Desc,
			Streams:   item.Streams,
			StreamID:  item.StreamID,
			Content:   item.Content,
			Folder:    item.Folder,
			Error:     item.Error,
			CreatedAt: item.CreatedAt,
		})
	}

	path, err := queuePath()
	if err != nil {
		return
	}
	body, err := json.MarshalIndent(records, "", "  ")
	if err != nil {
		return
	}
	// 队列里没有敏感信息，但和其它配置放在同一个目录，权限保持一致
	_ = os.WriteFile(path, body, 0o600)
}

// loadQueue 还原上次没下完的条目。
// 保存时是什么顺序，还原后就还是什么顺序，列表看起来和退出前一样。
func (s *Service) loadQueue() {
	path, err := queuePath()
	if err != nil {
		return
	}
	body, err := os.ReadFile(path)
	if err != nil {
		return
	}

	var records []queueRecord
	if err := json.Unmarshal(body, &records); err != nil {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	for _, record := range records {
		if record.ID == "" || record.URL == "" {
			continue
		}
		if _, ok := s.items[record.ID]; ok {
			continue
		}

		state, message := restoreState(record.State)

		content := record.Content
		if content.IsZero() {
			content = DefaultContent()
		}

		s.items[record.ID] = &Item{
			ID:        record.ID,
			State:     state,
			Phase:     "",
			URL:       record.URL,
			Bvid:      record.Bvid,
			Title:     record.Title,
			Cover:     record.Cover,
			CoverRaw:  record.CoverRaw,
			Owner:     record.Owner,
			Duration:  record.Duration,
			PubDate:   record.PubDate,
			Desc:      record.Desc,
			Streams:   record.Streams,
			StreamID:  record.StreamID,
			Content:   content,
			Folder:    record.Folder,
			Error:     record.Error,
			Message:   message,
			CreatedAt: record.CreatedAt,
		}
		s.order = append(s.order, record.ID)
		s.bumpSeq(record.ID)
	}
}

// restoreState 决定还原后的状态与卡片上的提示文案。
// 上次退出时还在下载的任务没法接着下（临时分片已经丢了），落成已取消让人重试，
// 而不是继续显示「下载中」骗人。
func restoreState(state ItemState) (ItemState, string) {
	switch state {
	case StateFailed:
		return StateFailed, "下载失败"
	case StateCanceled:
		return StateCanceled, "已取消"
	case StateDownloading:
		return StateCanceled, "上次下载被中断"
	default:
		return StatePending, "等待下载"
	}
}

// bumpSeq 把自增序号推到已用过的编号之后。
// 条目 id 是 i1、i2 这样递增的，重启后序号从头开始会和还原出来的条目撞 id。
func (s *Service) bumpSeq(id string) {
	n, err := strconv.Atoi(strings.TrimPrefix(id, "i"))
	if err != nil {
		return
	}
	if int64(n) > s.seq {
		s.seq = int64(n)
	}
}
