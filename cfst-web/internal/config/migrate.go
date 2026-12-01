package config

import (
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// MigrateLegacy 在启动时把旧格式的文件数据一次性导入 SQLite。
// 仅在对应表为空时才迁移，避免每次启动重复导入；失败的项记录日志但不阻断启动。
func MigrateLegacy(db *sql.DB, configFile, pingDir string) {
	migrateConfigs(db, configFile)
	migratePingResults(db, pingDir)
	migrateCSVs(db, ".")
}

func tableEmpty(db *sql.DB, table string) bool {
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&n); err != nil {
		return false
	}
	return n == 0
}

// migrateConfigs 把旧的 config.json（数组）导入 configs 表。
func migrateConfigs(db *sql.DB, path string) {
	if !tableEmpty(db, "configs") {
		return
	}
	data, err := os.ReadFile(path)
	if err != nil || len(strings.TrimSpace(string(data))) == 0 {
		return
	}
	var list []Config
	if err := json.Unmarshal(data, &list); err != nil || len(list) == 0 {
		return
	}
	for _, cfg := range list {
		if cfg.ID == "" {
			cfg.ID = newID()
		}
		if cfg.CreatedAt.IsZero() {
			cfg.CreatedAt = time.Now()
		}
		if err := insertJSON(db, "configs", cfg.ID, cfg, cfg.CreatedAt); err != nil {
			log.Printf("[migrate] 导入配置 %s 失败: %v", cfg.ID, err)
		}
	}
	log.Printf("[migrate] 已从 %s 导入 %d 条配置", path, len(list))
}

// migratePingResults 把旧 ping-results/*.json 导入 ping_results 表。
func migratePingResults(db *sql.DB, dir string) {
	if !tableEmpty(db, "ping_results") {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	count := 0
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		var pr PingResult
		if err := json.Unmarshal(data, &pr); err != nil {
			continue
		}
		if pr.ID == "" {
			pr.ID = strings.TrimSuffix(e.Name(), ".json")
		}
		if pr.CreatedAt.IsZero() {
			pr.CreatedAt = time.Now()
		}
		if err := insertJSON(db, "ping_results", pr.ID, pr, pr.CreatedAt); err != nil {
			log.Printf("[migrate] 导入延迟结果 %s 失败: %v", pr.ID, err)
			continue
		}
		count++
	}
	if count > 0 {
		log.Printf("[migrate] 已从 %s 导入 %d 条延迟结果", dir, count)
	}
}

// migrateCSVs 把当前目录下旧的测速结果 CSV 导入 speed_results 表。
func migrateCSVs(db *sql.DB, dir string) {
	if !tableEmpty(db, "speed_results") {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".csv") {
			continue
		}
		path := filepath.Join(dir, e.Name())
		f, err := os.Open(path)
		if err != nil {
			continue
		}
		rows, err := csv.NewReader(f).ReadAll()
		_ = f.Close()
		if err != nil || len(rows) < 2 {
			continue
		}
		items := make([]SpeedResultItem, 0, len(rows)-1)
		for _, row := range rows[1:] {
			if len(row) < 7 {
				continue
			}
			item := SpeedResultItem{
				IP:            strings.TrimSpace(row[0]),
				Sended:        atoi(row[1]),
				Received:      atoi(row[2]),
				LossRate:      atof(row[3]),
				DelayMs:       atof(row[4]),
				DownloadSpeed: atof(row[5]),
				Colo:          strings.TrimSpace(row[6]),
			}
			items = append(items, item)
		}
		info, _ := os.Stat(path)
		created := time.Now()
		if info != nil {
			created = info.ModTime()
		}
		sr := &SpeedResult{
			ID:         fmt.Sprintf("speed_%d", created.UnixNano()),
			ConfigName: "历史 CSV（" + e.Name() + "）",
			Mode:       "full",
			Duration:   "-",
			Items:      items,
			StartTime:  created,
			EndTime:    created,
			CreatedAt:  created,
		}
		if err := insertJSON(db, "speed_results", sr.ID, sr, sr.CreatedAt); err != nil {
			log.Printf("[migrate] 导入 CSV %s 失败: %v", e.Name(), err)
			continue
		}
		log.Printf("[migrate] 已从 %s 导入 %d 条测速结果", e.Name(), len(items))
	}
}

func atoi(s string) int {
	n, _ := strconv.Atoi(strings.TrimSpace(s))
	return n
}

func atof(s string) float64 {
	f, _ := strconv.ParseFloat(strings.TrimSpace(s), 64)
	return f
}
