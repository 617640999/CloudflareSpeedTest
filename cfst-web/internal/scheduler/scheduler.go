// Package scheduler 基于 robfig/cron 实现定时任务调度。
// 每个启用了 CronEnabled 且配置了合法 CronExpr 的配置会被注册为一条定时任务。
package scheduler

import (
	"context"
	"log"
	"sync"

	"github.com/robfig/cron/v3"

	"cfst-web/internal/config"
	"cfst-web/internal/runner"
)

// Scheduler 定时任务调度器。
type Scheduler struct {
	mu     sync.Mutex
	cron   *cron.Cron
	parser cron.Parser
	store  *config.Store
	runner *runner.Runner
	// entries 记录 configID -> cron.EntryID 的映射，便于更新/删除。
	entries map[string]cron.EntryID
}

// NewScheduler 创建调度器并启动 cron 引擎。
func NewScheduler(store *config.Store, r *runner.Runner) *Scheduler {
	// 使用秒级 parser，与前端 CronEditor 生成的 6 段式表达式保持一致
	parser := cron.NewParser(cron.Second | cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow | cron.Descriptor)
	s := &Scheduler{
		cron:    cron.New(cron.WithParser(parser)),
		parser:  parser,
		store:   store,
		runner:  r,
		entries: make(map[string]cron.EntryID),
	}
	s.cron.Start()
	return s
}

// Reload 从配置库重新加载所有定时任务。配置变更后调用。
func (s *Scheduler) Reload() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	// 清除所有旧任务
	for id, entryID := range s.entries {
		s.cron.Remove(entryID)
		delete(s.entries, id)
	}

	list, err := s.store.Load()
	if err != nil {
		return err
	}
	for i := range list {
		cfg := list[i]
		if !cfg.CronEnabled || cfg.CronExpr == "" {
			continue
		}
		if _, err := s.parser.Parse(cfg.CronExpr); err != nil {
			log.Printf("[scheduler] 配置 %q (%s) 的 cron 表达式无效: %v，已跳过", cfg.Name, cfg.ID, err)
			continue
		}
		// 注意：闭包捕获，避免循环变量复用问题
		c := cfg
		entryID, err := s.cron.AddFunc(c.CronExpr, func() {
			log.Printf("[scheduler] 定时任务触发: %s (%s)", c.Name, c.ID)
			s.runner.Run(context.Background(), &c, nil)
		})
		if err != nil {
			log.Printf("[scheduler] 注册定时任务失败 %s: %v", c.ID, err)
			continue
		}
		s.entries[c.ID] = entryID
	}
	log.Printf("[scheduler] 已加载 %d 条定时任务", len(s.entries))
	return nil
}

// Stop 停止 cron 引擎。
func (s *Scheduler) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cron != nil {
		s.cron.Stop()
	}
}
