// Package config 定义测速配置模型，并基于 JSON 文件实现简单的文件数据库。
// 所有配置以数组形式存储于一个 JSON 文件中，便于导出与迁移。
// 该数据库仅供单用户使用，不考虑并发访问。
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Config 表示一次 CF 节点测速任务的完整参数，字段与 cfst 命令行参数一一对应。
type Config struct {
	ID          string    `json:"id"`          // 配置唯一标识
	Name        string    `json:"name"`        // 配置名称（用户自定义）
	Description string    `json:"description"` // 配置描述
	CreatedAt   time.Time `json:"createdAt"`   // 创建时间
	UpdatedAt   time.Time `json:"updatedAt"`   // 更新时间

	// ---- 延迟测速参数 ----
	Routines     int `json:"routines"`     // -n 延迟测速线程（默认 200）
	PingTimes    int `json:"pingTimes"`    // -t 延迟测速次数（默认 4）
	TestCount    int `json:"testCount"`    // -dn 下载测速数量（默认 10）
	DownloadTime int `json:"downloadTime"` // -dt 下载测速时间，秒（默认 10）
	TCPPort      int `json:"tcpPort"`      // -tp 指定测速端口（默认 443）
	URL          string `json:"url"`       // -url 测速地址

	// ---- HTTPing 模式参数 ----
	Httping           bool   `json:"httping"`           // -httping 切换测速模式
	HttpingStatusCode int    `json:"httpingStatusCode"` // -httping-code 有效状态码（0 表示默认 200/301/302）
	HttpingCFColo     string `json:"httpingCFColo"`     // -cfcolo 匹配指定地区

	// ---- 过滤条件 ----
	MaxDelay    int     `json:"maxDelay"`    // -tl 平均延迟上限 ms（默认 9999）
	MinDelay    int     `json:"minDelay"`    // -tll 平均延迟下限 ms（默认 0）
	MaxLossRate float64 `json:"maxLossRate"` // -tlr 丢包率上限（默认 1.00）
	MinSpeed    float64 `json:"minSpeed"`    // -sl 下载速度下限 MB/s（默认 0）

	// ---- 输出参数 ----
	PrintNum int    `json:"printNum"` // -p 显示结果数量（默认 10，0 表示不显示）
	IPFile   string `json:"ipFile"`   // -f IP 段数据文件（默认 ip.txt）
	IPText   string `json:"ipText"`   // -ip 直接指定 IP 段数据
	Output   string `json:"output"`   // -o 输出结果文件（默认 result.csv）

	// ---- 开关 ----
	Disable bool `json:"disable"` // -dd 禁用下载测速
	TestAll bool `json:"testAll"` // -allip 测速全部 IP
	Debug   bool `json:"debug"`   // -debug 调试输出模式

	// ---- 定时任务 ----
	CronExpr    string `json:"cronExpr"`    // cron 表达式；为空表示不启用定时任务
	CronEnabled bool   `json:"cronEnabled"` // 是否启用定时任务
}

// Default 返回一份带默认值的配置，默认值与 cfst 命令行默认值保持一致。
func Default() *Config {
	now := time.Now()
	return &Config{
		ID:                newID(),
		Name:              "默认配置",
		CreatedAt:         now,
		UpdatedAt:         now,
		Routines:          200,
		PingTimes:         4,
		TestCount:         10,
		DownloadTime:      10,
		TCPPort:           443,
		URL:               "https://cf.xiu2.xyz/url",
		HttpingStatusCode: 0,
		MaxDelay:          9999,
		MinDelay:          0,
		MaxLossRate:       1.0,
		MinSpeed:          0.0,
		PrintNum:          10,
		IPFile:            "ip.txt",
		Output:            "result.csv",
	}
}

// newID 生成一个简单的唯一 ID（基于时间戳），避免引入额外依赖。
func newID() string {
	return fmt.Sprintf("cfg_%d", time.Now().UnixNano())
}

// Store 是基于 JSON 文件的配置数据库。
type Store struct {
	mu   sync.RWMutex
	path string
}

// NewStore 创建配置存储，dataFile 为 JSON 文件路径。
func NewStore(dataFile string) *Store {
	return &Store{path: dataFile}
}

// Path 返回数据库文件路径。
func (s *Store) Path() string {
	return s.path
}

// Load 从磁盘读取配置列表；文件不存在时返回空列表。
func (s *Store) Load() ([]Config, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	data, err := os.ReadFile(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []Config{}, nil
		}
		return nil, fmt.Errorf("读取配置文件失败: %w", err)
	}
	if len(data) == 0 {
		return []Config{}, nil
	}
	var list []Config
	if err := json.Unmarshal(data, &list); err != nil {
		return nil, fmt.Errorf("解析配置文件失败: %w", err)
	}
	return list, nil
}

// Save 将配置列表写入磁盘（原子写入：先写临时文件再重命名）。
func (s *Store) Save(list []Config) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化配置失败: %w", err)
	}
	// 确保父目录存在
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return fmt.Errorf("创建配置目录失败: %w", err)
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return fmt.Errorf("写入配置文件失败: %w", err)
	}
	if err := os.Rename(tmp, s.path); err != nil {
		return fmt.Errorf("替换配置文件失败: %w", err)
	}
	return nil
}

// Get 按 ID 查找配置。
func (s *Store) Get(id string) (*Config, error) {
	list, err := s.Load()
	if err != nil {
		return nil, err
	}
	for i := range list {
		if list[i].ID == id {
			return &list[i], nil
		}
	}
	return nil, fmt.Errorf("配置不存在: %s", id)
}

// Upsert 新增或更新配置。cfg.ID 为空时视为新增。
func (s *Store) Upsert(cfg *Config) error {
	list, err := s.Load()
	if err != nil {
		return err
	}
	now := time.Now()
	if cfg.ID == "" {
		cfg.ID = newID()
		cfg.CreatedAt = now
		cfg.UpdatedAt = now
		list = append(list, *cfg)
		return s.Save(list)
	}
	// 更新已有配置
	found := false
	for i := range list {
		if list[i].ID == cfg.ID {
			cfg.CreatedAt = list[i].CreatedAt
			cfg.UpdatedAt = now
			list[i] = *cfg
			found = true
			break
		}
	}
	if !found {
		cfg.CreatedAt = now
		cfg.UpdatedAt = now
		list = append(list, *cfg)
	}
	return s.Save(list)
}

// Delete 按 ID 删除配置。
func (s *Store) Delete(id string) error {
	list, err := s.Load()
	if err != nil {
		return err
	}
	for i := range list {
		if list[i].ID == id {
			list = append(list[:i], list[i+1:]...)
			return s.Save(list)
		}
	}
	return fmt.Errorf("配置不存在: %s", id)
}
