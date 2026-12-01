package config

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"time"
)

// PingResultItem 延迟测速结果中的单条 IP 记录。
type PingResultItem struct {
	IP       string  `json:"ip"`
	DelayMs  float64 `json:"delayMs"`
	LossRate float64 `json:"lossRate"`
	Sended   int     `json:"sended"`
	Received int     `json:"received"`
	Colo     string  `json:"colo"`
}

// PingResult 一次延迟测速的完整结果（已按延迟排序），可保存供后续「真实测速」使用。
type PingResult struct {
	ID         string           `json:"id"`
	Name       string           `json:"name"`
	ConfigID   string           `json:"configId"`
	ConfigName string           `json:"configName"`
	CreatedAt  time.Time        `json:"createdAt"`
	Items      []PingResultItem `json:"items"`
}

// PingResultStore 延迟结果的 SQLite 存储。
type PingResultStore struct {
	db *sql.DB
}

// NewPingResultStore 创建延迟结果存储，db 为已初始化的 SQLite 连接。
func NewPingResultStore(db *sql.DB) *PingResultStore {
	return &PingResultStore{db: db}
}

// DB 返回底层数据库连接。
func (s *PingResultStore) DB() *sql.DB {
	return s.db
}

// Load 读取全部延迟结果，按创建时间升序排列。
func (s *PingResultStore) Load() ([]PingResult, error) {
	dataList, err := listJSON(s.db, "ping_results")
	if err != nil {
		return nil, err
	}
	list := make([]PingResult, 0, len(dataList))
	for _, data := range dataList {
		var pr PingResult
		if err := json.Unmarshal(data, &pr); err != nil {
			continue
		}
		list = append(list, pr)
	}
	return list, nil
}

// Add 保存一条延迟结果，自动补全 ID 与创建时间。
func (s *PingResultStore) Add(pr *PingResult) (*PingResult, error) {
	if pr.ID == "" {
		pr.ID = fmt.Sprintf("ping_%d", time.Now().UnixNano())
	}
	if pr.CreatedAt.IsZero() {
		pr.CreatedAt = time.Now()
	}
	if err := insertJSON(s.db, "ping_results", pr.ID, pr, pr.CreatedAt); err != nil {
		return nil, err
	}
	return pr, nil
}

// Get 按 ID 读取一条延迟结果。
func (s *PingResultStore) Get(id string) (*PingResult, error) {
	var data string
	err := s.db.QueryRow(`SELECT data FROM ping_results WHERE id = ?`, id).Scan(&data)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("延迟结果不存在: %s", id)
		}
		return nil, err
	}
	var pr PingResult
	if err := json.Unmarshal([]byte(data), &pr); err != nil {
		return nil, fmt.Errorf("解析延迟结果失败: %w", err)
	}
	return &pr, nil
}

// Delete 按 ID 删除一条延迟结果。
func (s *PingResultStore) Delete(id string) error {
	return deleteJSON(s.db, "ping_results", id)
}

// Latest 返回最新保存的一条延迟结果。
func (s *PingResultStore) Latest() (*PingResult, error) {
	var data string
	err := s.db.QueryRow(`SELECT data FROM ping_results ORDER BY created_at DESC, rowid DESC LIMIT 1`).Scan(&data)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("暂无延迟测速结果，请先执行「单测延迟」或「一键测速」")
		}
		return nil, err
	}
	var pr PingResult
	if err := json.Unmarshal([]byte(data), &pr); err != nil {
		return nil, fmt.Errorf("解析延迟结果失败: %w", err)
	}
	return &pr, nil
}

// AllIPs 返回所有历史延迟结果的 IP 并集（去重），用于叠加到后续延迟测速中，
// 让历史优选节点持续参与延迟测试、不被丢弃。
func (s *PingResultStore) AllIPs() []string {
	list, err := s.Load()
	if err != nil {
		return nil
	}
	seen := make(map[string]bool)
	ips := make([]string, 0)
	for _, pr := range list {
		for _, item := range pr.Items {
			if item.IP != "" && !seen[item.IP] {
				seen[item.IP] = true
				ips = append(ips, item.IP)
			}
		}
	}
	return ips
}
