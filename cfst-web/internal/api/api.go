// Package api 提供基于 Gin 的 HTTP 服务：配置 CRUD、配置导入导出、测速执行、
// 任务状态、WebSocket 实时进度推送，以及前端静态资源服务。
package api

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"

	"cfst-web/internal/config"
	"cfst-web/internal/runner"
	"cfst-web/internal/scheduler"
)

// Server 封装 HTTP 服务依赖。
type Server struct {
	store     *config.Store
	runner    *runner.Runner
	scheduler *scheduler.Scheduler

	// hub 用于广播进度信息给所有 WebSocket 客户端
	hub *wsHub
}

// wsHub 维护所有 WebSocket 连接并广播消息。
type wsHub struct {
	mu      sync.RWMutex
	clients map[*websocket.Conn]bool
}

func newWSHub() *wsHub {
	return &wsHub{clients: make(map[*websocket.Conn]bool)}
}

// broadcast 向所有客户端广播一条 JSON 消息。
func (h *wsHub) broadcast(v interface{}) {
	data, err := json.Marshal(v)
	if err != nil {
		return
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	for conn := range h.clients {
		_ = conn.WriteMessage(websocket.TextMessage, data)
	}
}

// NewServer 创建 HTTP 服务实例。
func NewServer(store *config.Store, r *runner.Runner, sch *scheduler.Scheduler) *Server {
	s := &Server{
		store:     store,
		runner:    r,
		scheduler: sch,
		hub:       newWSHub(),
	}
	// 将 runner 的进度与任务完成事件接入 hub
	r.SetOnJobDone(func(result *runner.Result) {
		s.hub.broadcast(map[string]interface{}{
			"type":   "job_done",
			"result": result,
		})
	})
	return s
}

// SetupRouter 注册所有路由。
func (s *Server) SetupRouter(staticFS http.FileSystem) *gin.Engine {
	gin.SetMode(gin.ReleaseMode)
	router := gin.New()
	router.Use(gin.Recovery())

	api := router.Group("/api")
	{
		// 配置管理
		api.GET("/configs", s.listConfigs)
		api.POST("/configs", s.createConfig)
		api.GET("/configs/:id", s.getConfig)
		api.PUT("/configs/:id", s.updateConfig)
		api.DELETE("/configs/:id", s.deleteConfig)

		// 配置导入导出
		api.GET("/export", s.exportConfigs)
		api.POST("/import", s.importConfigs)

		// 测速执行
		api.POST("/run", s.runSpeedTest)
		api.GET("/status", s.getStatus)

		// 定时任务
		api.POST("/scheduler/reload", s.reloadScheduler)

		// WebSocket 实时进度
		api.GET("/ws", s.wsHandler)
	}

	// 健康检查
	router.GET("/healthz", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})

	// 前端静态资源
	if staticFS != nil {
		fileServer := http.FileServer(staticFS)
		router.NoRoute(func(c *gin.Context) {
			// 尝试直接服务静态文件
			if c.Request.Method == http.MethodGet {
				if f, err := staticFS.Open(c.Request.URL.Path); err == nil {
					_ = f.Close()
					fileServer.ServeHTTP(c.Writer, c.Request)
					return
				}
				// SPA 路由回退到 index.html
				if f, err := staticFS.Open("/index.html"); err == nil {
					_ = f.Close()
					c.Request.URL.Path = "/"
					fileServer.ServeHTTP(c.Writer, c.Request)
					return
				}
			}
			c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
		})
	}

	return router
}

// ---- 配置 CRUD ----

func (s *Server) listConfigs(c *gin.Context) {
	list, err := s.store.Load()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": list})
}

func (s *Server) getConfig(c *gin.Context) {
	cfg, err := s.store.Get(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": cfg})
}

func (s *Server) createConfig(c *gin.Context) {
	// 以默认配置为基础，覆盖用户提供的字段（避免未传字段被置零）
	cfg := *config.Default()
	if err := c.ShouldBindJSON(&cfg); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请求体格式错误: " + err.Error()})
		return
	}
	// 新配置强制清空 ID，由 store 生成
	cfg.ID = ""
	if err := s.store.Upsert(&cfg); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	_ = s.scheduler.Reload()
	c.JSON(http.StatusOK, gin.H{"data": cfg})
}

func (s *Server) updateConfig(c *gin.Context) {
	id := c.Param("id")
	var cfg config.Config
	if err := c.ShouldBindJSON(&cfg); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请求体格式错误: " + err.Error()})
		return
	}
	cfg.ID = id
	if err := s.store.Upsert(&cfg); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	_ = s.scheduler.Reload()
	c.JSON(http.StatusOK, gin.H{"data": cfg})
}

func (s *Server) deleteConfig(c *gin.Context) {
	if err := s.store.Delete(c.Param("id")); err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		return
	}
	_ = s.scheduler.Reload()
	c.JSON(http.StatusOK, gin.H{"message": "已删除"})
}

// ---- 配置导入导出 ----

// exportConfigs 将当前所有配置以 JSON 文件形式下载。
func (s *Server) exportConfigs(c *gin.Context) {
	list, err := s.store.Load()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.Header("Content-Disposition", "attachment; filename=cfst-configs.json")
	c.Header("Content-Type", "application/json")
	c.JSON(http.StatusOK, list)
}

// importConfigs 导入 JSON 配置（数组形式）。默认以「追加」方式合并，
// 若请求携带 ?replace=1 则先清空再导入。
func (s *Server) importConfigs(c *gin.Context) {
	var list []config.Config
	if err := c.ShouldBindJSON(&list); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请求体格式错误: " + err.Error()})
		return
	}

	if c.Query("replace") == "1" {
		// 清空后导入
		for _, cfg := range list {
			cfg.ID = "" // 重新分配 ID，避免冲突
			if err := s.store.Upsert(&cfg); err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
				return
			}
		}
		_ = s.scheduler.Reload()
		c.JSON(http.StatusOK, gin.H{"message": "已导入", "count": len(list)})
		return
	}

	// 追加导入
	for _, cfg := range list {
		cfg.ID = ""
		if err := s.store.Upsert(&cfg); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
	}
	_ = s.scheduler.Reload()
	c.JSON(http.StatusOK, gin.H{"message": "已导入", "count": len(list)})
}

// ---- 测速执行 ----

// runSpeedTest 请求体可选携带 configId；不携带则使用默认配置。
func (s *Server) runSpeedTest(c *gin.Context) {
	var req struct {
		ConfigID string `json:"configId"`
	}
	_ = c.ShouldBindJSON(&req)

	var cfg *config.Config
	if req.ConfigID != "" {
		var err error
		cfg, err = s.store.Get(req.ConfigID)
		if err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
			return
		}
	} else {
		cfg = config.Default()
	}

	// 提交任务（进度通过 WebSocket 广播）
	done := s.runner.Run(context.Background(), cfg, func(p runner.Progress) {
		s.hub.broadcast(map[string]interface{}{
			"type":     "progress",
			"configId": cfg.ID,
			"progress": p,
		})
	})

	// 立即返回受理成功，结果异步返回
	c.JSON(http.StatusAccepted, gin.H{
		"message":  "测速任务已提交",
		"configId": cfg.ID,
		"queued":   s.runner.QueueLen() > 0,
	})

	// 后台等待结果并通过 WebSocket 广播（避免阻塞请求）
	go func() {
		result := <-done
		s.hub.broadcast(map[string]interface{}{
			"type":     "result",
			"configId": cfg.ID,
			"result":   result,
		})
	}()
}

func (s *Server) getStatus(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"running":  s.runner.IsRunning(),
		"queueLen": s.runner.QueueLen(),
	})
}

func (s *Server) reloadScheduler(c *gin.Context) {
	if err := s.scheduler.Reload(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "定时任务已重新加载"})
}

// ---- WebSocket ----

var upgrader = websocket.Upgrader{
	CheckOrigin:     func(r *http.Request) bool { return true }, // 允许跨域（内网服务）
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
}

func (s *Server) wsHandler(c *gin.Context) {
	conn, err := upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		return
	}
	s.hub.mu.Lock()
	s.hub.clients[conn] = true
	s.hub.mu.Unlock()

	// 连接建立后，立即推送当前状态
	_ = conn.WriteJSON(map[string]interface{}{
		"type":    "status",
		"running": s.runner.IsRunning(),
		"queueLen": s.runner.QueueLen(),
	})

	// 读循环：用于检测客户端断开，并支持 ping/pong 保活
	go func() {
		defer func() {
			s.hub.mu.Lock()
			delete(s.hub.clients, conn)
			s.hub.mu.Unlock()
			_ = conn.Close()
		}()
		conn.SetReadDeadline(time.Now().Add(60 * time.Second))
		conn.SetPongHandler(func(string) error {
			_ = conn.SetReadDeadline(time.Now().Add(60 * time.Second))
			return nil
		})
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}()

	// 心跳
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			s.hub.mu.RLock()
			_, ok := s.hub.clients[conn]
			s.hub.mu.RUnlock()
			if !ok {
				return
			}
			if err := conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}()
}
