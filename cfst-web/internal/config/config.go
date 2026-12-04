// Package config 定义测速配置模型，并基于 SQLite 实现数据存储。
// 所有数据（配置、延迟结果、测速结果）统一存放于一个 SQLite 数据库文件中，
// 对用户透明，便于导出/导入（迁移）——迁移时只需复制这一个 .db 文件。
package config

import (
	"database/sql"
	"encoding/json"
	"fmt"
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
	Routines     int    `json:"routines"`     // -n 延迟测速线程（默认 200）
	RandomIPNum  int    `json:"randomIpNum"`  // -random-ip-num 每个 /24 随机抽取的 IP 数（默认 1，最大 100）
	PingTimes    int    `json:"pingTimes"`    // -t 延迟测速次数（默认 10）
	TestCount    int    `json:"testCount"`    // -dn 下载测速数量（默认 10）
	DownloadTime int    `json:"downloadTime"` // -dt 下载测速时间，秒（默认 10）
	TCPPort      int    `json:"tcpPort"`      // -tp 指定测速端口（默认 443）
	URL          string `json:"url"`          // -url 测速地址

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
	PrintNum  int    `json:"printNum"`  // -p 显示结果数量（默认 10，0 表示不显示）
	ClashTopN int    `json:"clashTopN"` // 测速完成后生成 Clash 配置的节点数量（默认 10）
	IPFile    string `json:"ipFile"`    // -f IP 段数据文件（默认 ip.txt）
	IPText    string `json:"ipText"`    // -ip 直接指定 IP 段数据
	Output    string `json:"output"`    // -o 输出结果文件（已废弃：结果现直接写入 SQLite，不再输出 CSV）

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
		RandomIPNum:       1,
		PingTimes:         10,
		TestCount:         10,
		DownloadTime:      10,
		TCPPort:           443,
		URL:               "https://cf.xiu2.xyz/url",
		HttpingStatusCode: 0,
		HttpingCFColo:     "HKG,SIN,TPE,KHH,NRT,KIX,ICN",
		MaxDelay:          9999,
		MinDelay:          0,
		MaxLossRate:       1.0,
		MinSpeed:          0.0,
		PrintNum:          10,
		ClashTopN:         10,
		IPFile:            "ip.txt",
		Output:            "",
	}
}

// newID 生成一个简单的唯一 ID（基于时间戳），避免引入额外依赖。
func newID() string {
	return fmt.Sprintf("cfg_%d", time.Now().UnixNano())
}

// Store 是基于 SQLite 的配置存储。
type Store struct {
	db *sql.DB
}

// NewStore 创建配置存储，db 为已初始化的 SQLite 连接。
func NewStore(db *sql.DB) *Store {
	return &Store{db: db}
}

// DB 返回底层数据库连接（供导入/导出等操作使用）。
func (s *Store) DB() *sql.DB {
	return s.db
}

// Load 读取全部配置，按创建时间升序排列。
func (s *Store) Load() ([]Config, error) {
	rows, err := s.db.Query(`SELECT data FROM configs ORDER BY created_at, rowid`)
	if err != nil {
		return nil, fmt.Errorf("读取配置失败: %w", err)
	}
	defer rows.Close()

	list := make([]Config, 0)
	for rows.Next() {
		var data string
		if err := rows.Scan(&data); err != nil {
			return nil, err
		}
		var cfg Config
		if err := json.Unmarshal([]byte(data), &cfg); err != nil {
			return nil, fmt.Errorf("解析配置失败: %w", err)
		}
		cfg.normalize()
		list = append(list, cfg)
	}
	return list, rows.Err()
}

// Save 全量保存配置列表（清空后写入）。
func (s *Store) Save(list []Config) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.Exec(`DELETE FROM configs`); err != nil {
		return fmt.Errorf("清空配置失败: %w", err)
	}
	for i := range list {
		cfg := list[i]
		data, err := json.Marshal(cfg)
		if err != nil {
			return fmt.Errorf("序列化配置失败: %w", err)
		}
		if _, err := tx.Exec(
			`INSERT INTO configs (id, data, created_at) VALUES (?, ?, ?)`,
			cfg.ID, string(data), cfg.CreatedAt.UTC().Format(time.RFC3339Nano),
		); err != nil {
			return fmt.Errorf("写入配置失败: %w", err)
		}
	}
	return tx.Commit()
}

// Get 按 ID 查找配置。
func (s *Store) Get(id string) (*Config, error) {
	var data string
	err := s.db.QueryRow(`SELECT data FROM configs WHERE id = ?`, id).Scan(&data)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("配置不存在: %s", id)
		}
		return nil, err
	}
	var cfg Config
	if err := json.Unmarshal([]byte(data), &cfg); err != nil {
		return nil, fmt.Errorf("解析配置失败: %w", err)
	}
	cfg.normalize()
	return &cfg, nil
}

// normalize 为旧版本配置补齐新增字段的默认值，避免历史数据因缺字段被校验拒绝。
func (c *Config) normalize() {
	if c.RandomIPNum < 1 {
		c.RandomIPNum = 1
	}
	if c.ClashTopN < 1 {
		c.ClashTopN = 10
	}
}

// Upsert 新增或更新配置。cfg.ID 为空时视为新增。
func (s *Store) Upsert(cfg *Config) error {
	now := time.Now()
	if cfg.ID == "" {
		cfg.ID = newID()
		cfg.CreatedAt = now
		cfg.UpdatedAt = now
	} else {
		// 更新时保留原创建时间
		if old, err := s.Get(cfg.ID); err == nil {
			cfg.CreatedAt = old.CreatedAt
		} else {
			cfg.CreatedAt = now
		}
		cfg.UpdatedAt = now
	}
	return insertJSON(s.db, "configs", cfg.ID, cfg, cfg.CreatedAt)
}

// Delete 按 ID 删除配置。
func (s *Store) Delete(id string) error {
	return deleteJSON(s.db, "configs", id)
}
