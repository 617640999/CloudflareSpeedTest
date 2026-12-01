package config

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	// 纯 Go 实现的 SQLite 驱动，无需 cgo，开箱即用。
	_ "modernc.org/sqlite"
)

// OpenDB 打开（不存在则创建）SQLite 数据库文件，并初始化表结构。
// 返回的 *sql.DB 应在程序退出前调用 Close 关闭。
//
// SQLite 是单文件、便携式的关系型数据库，符合「对用户透明、便于导入导出（迁移）」
// 的诉求：迁移时只需复制这一个 .db 文件即可。
func OpenDB(path string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("打开数据库失败: %w", err)
	}
	// SQLite 同一时刻只允许一个写者，串行化连接可避免 database is locked。
	db.SetMaxOpenConns(1)
	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("连接数据库失败: %w", err)
	}
	if err := migrate(db); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

// migrate 创建所有表（幂等）。
func migrate(db *sql.DB) error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS configs (
			id TEXT PRIMARY KEY,
			data TEXT NOT NULL,
			created_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS ping_results (
			id TEXT PRIMARY KEY,
			data TEXT NOT NULL,
			created_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS speed_results (
			id TEXT PRIMARY KEY,
			data TEXT NOT NULL,
			created_at TEXT NOT NULL
		)`,
	}
	for _, stmt := range stmts {
		if _, err := db.Exec(stmt); err != nil {
			return fmt.Errorf("初始化数据库表失败: %w", err)
		}
	}
	return nil
}

// insertJSON 把 v 序列化为 JSON 后写入指定表（INSERT OR REPLACE）。
// table 为内部常量表名，不接收外部输入，无注入风险。
func insertJSON(db *sql.DB, table, id string, v interface{}, createdAt time.Time) error {
	data, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("序列化失败: %w", err)
	}
	_, err = db.Exec(
		`INSERT OR REPLACE INTO `+table+` (id, data, created_at) VALUES (?, ?, ?)`,
		id, string(data), createdAt.UTC().Format(time.RFC3339Nano),
	)
	if err != nil {
		return fmt.Errorf("写入 %s 失败: %w", table, err)
	}
	return nil
}

// deleteJSON 按 ID 删除指定表中的一条记录。
func deleteJSON(db *sql.DB, table, id string) error {
	res, err := db.Exec(`DELETE FROM `+table+` WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("删除失败: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("记录不存在: %s", id)
	}
	return nil
}

// listJSON 读取指定表的全部 data 列（JSON 原文），按创建时间升序排列。
func listJSON(db *sql.DB, table string) ([][]byte, error) {
	rows, err := db.Query(`SELECT data FROM ` + table + ` ORDER BY created_at, rowid`)
	if err != nil {
		return nil, fmt.Errorf("查询失败: %w", err)
	}
	defer rows.Close()

	out := make([][]byte, 0)
	for rows.Next() {
		var data string
		if err := rows.Scan(&data); err != nil {
			return nil, err
		}
		out = append(out, []byte(data))
	}
	return out, rows.Err()
}
