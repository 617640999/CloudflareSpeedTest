package config

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"time"
)

// SpeedResultItem 测速结果中的单条 IP 记录（含下载速度）。
type SpeedResultItem struct {
	IP            string  `json:"ip"`
	Sended        int     `json:"sended"`
	Received      int     `json:"received"`
	LossRate      float64 `json:"lossRate"`
	DelayMs       float64 `json:"delayMs"`
	DownloadSpeed float64 `json:"downloadSpeed"`
	Colo          string  `json:"colo"`
}

// SpeedResult 一次完整测速（延迟 + 下载）的结果。
type SpeedResult struct {
	ID         string            `json:"id"`
	ConfigID   string            `json:"configId"`
	ConfigName string            `json:"configName"`
	Mode       string            `json:"mode"`
	StartTime  time.Time         `json:"startTime"`
	EndTime    time.Time         `json:"endTime"`
	Duration   string            `json:"duration"`
	Items      []SpeedResultItem `json:"items"`
	Error      string            `json:"error"`
	CreatedAt  time.Time         `json:"createdAt"`
}

// SpeedResultStore 测速结果的 SQLite 存储（替代 CSV 文件输出）。
type SpeedResultStore struct {
	db *sql.DB
}

// NewSpeedResultStore 创建测速结果存储，db 为已初始化的 SQLite 连接。
func NewSpeedResultStore(db *sql.DB) *SpeedResultStore {
	return &SpeedResultStore{db: db}
}

// DB 返回底层数据库连接。
func (s *SpeedResultStore) DB() *sql.DB {
	return s.db
}

// Add 保存一次测速结果，自动补全 ID 与创建时间。
func (s *SpeedResultStore) Add(sr *SpeedResult) (*SpeedResult, error) {
	if sr.ID == "" {
		sr.ID = fmt.Sprintf("speed_%d", time.Now().UnixNano())
	}
	if sr.CreatedAt.IsZero() {
		sr.CreatedAt = time.Now()
	}
	if err := insertJSON(s.db, "speed_results", sr.ID, sr, sr.CreatedAt); err != nil {
		return nil, err
	}
	return sr, nil
}

// Load 读取全部测速结果，按创建时间升序排列。
func (s *SpeedResultStore) Load() ([]SpeedResult, error) {
	dataList, err := listJSON(s.db, "speed_results")
	if err != nil {
		return nil, err
	}
	list := make([]SpeedResult, 0, len(dataList))
	for _, data := range dataList {
		var sr SpeedResult
		if err := json.Unmarshal(data, &sr); err != nil {
			continue
		}
		list = append(list, sr)
	}
	return list, nil
}

// Get 按 ID 读取一条测速结果。
func (s *SpeedResultStore) Get(id string) (*SpeedResult, error) {
	var data string
	err := s.db.QueryRow(`SELECT data FROM speed_results WHERE id = ?`, id).Scan(&data)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("测速结果不存在: %s", id)
		}
		return nil, err
	}
	var sr SpeedResult
	if err := json.Unmarshal([]byte(data), &sr); err != nil {
		return nil, fmt.Errorf("解析测速结果失败: %w", err)
	}
	return &sr, nil
}

// Delete 按 ID 删除一条测速结果。
func (s *SpeedResultStore) Delete(id string) error {
	return deleteJSON(s.db, "speed_results", id)
}
