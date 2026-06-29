/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2025-12-30 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-01-24 00:55:15
 * @FilePath: \go-stress\pkg\statistics\htmlreport\server.go
 * @Description: 实时报告服务器
 *
 * Copyright (c) 2025 by kamalyes, All Rights Reserved.
 */
package htmlreport

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/pkg/statistics"
	"github.com/kamalyes/go-toolbox/pkg/syncx"
)

// RealtimeServer 实时报告服务器
type RealtimeServer struct {
	collector   *statistics.Collector
	builder     *statistics.ReportBuilder // 使用ReportBuilder构建报告
	server      *http.Server
	clients     map[chan []byte]bool
	mu          *syncx.RWLock
	startTime   time.Time
	endTime     time.Time
	isCompleted bool
	isPaused    bool
	isStopped   bool
	port        int
	ctx         context.Context
	cancel      context.CancelFunc
	logger      logger.ILogger
}

// NewRealtimeServer 创建实时报告服务器
func NewRealtimeServer(collector *statistics.Collector, port int, log logger.ILogger) *RealtimeServer {
	ctx, cancel := context.WithCancel(context.Background())
	return &RealtimeServer{
		collector: collector,
		builder:   statistics.NewReportBuilder(collector), // 初始化ReportBuilder
		mu:        syncx.NewRWLock(),
		clients:   make(map[chan []byte]bool),
		startTime: time.Now(),
		port:      port,
		ctx:       ctx,
		cancel:    cancel,
		logger:    log,
	}
}

// GetPort 获取实时报告服务器端口
func (s *RealtimeServer) GetPort() int {
	return s.port
}

// Start 启动服务器
func (s *RealtimeServer) Start() error {
	mux := http.NewServeMux()
	mux.HandleFunc("/", s.handleIndex)
	mux.HandleFunc("/report.css", s.handleCSS)
	mux.HandleFunc("/report.js", s.handleJS)
	mux.HandleFunc("/report_actions.js", s.handleActionsJS)
	mux.HandleFunc("/stream", s.handleStream)
	mux.HandleFunc("/api/data", s.handleData)
	mux.HandleFunc("/api/details", s.handleDetails)
	mux.HandleFunc("/api/pause", s.handlePause)
	mux.HandleFunc("/api/resume", s.handleResume)
	mux.HandleFunc("/api/stop", s.handleStop)
	mux.HandleFunc("/api/status", s.handleStatus)
	// Prometheus 抓取入口：单机压测的实时曲线不必只停留在自研页面上
	mux.HandleFunc("/metrics", s.handleMetrics)

	s.server = &http.Server{
		Addr:    fmt.Sprintf(":%d", s.port),
		Handler: mux,
	}

	// 先同步绑定端口，失败时交给调用方处理，避免打开其他压测进程的旧报告
	listener, err := net.Listen("tcp", s.server.Addr)
	if err != nil {
		return fmt.Errorf("监听实时报告端口 %d 失败: %w；请退出旧压测进程，或修改 advanced.realtime_port", s.port, err)
	}
	s.port = listener.Addr().(*net.TCPAddr).Port
	s.logger.Info("🌐 实时报告服务器启动: http://localhost:%d", s.port)

	go func() {
		if err := s.server.Serve(listener); err != nil && err != http.ErrServerClosed {
			s.logger.Errorf("实时报告服务器错误: %v", err)
		}
	}()

	// 启动数据广播
	go s.broadcastLoop()

	return nil
}

// MarkCompleted 标记测试完成（固定结束时间，避免 QPS 继续变化）
func (s *RealtimeServer) MarkCompleted() {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.isCompleted {
		s.endTime = time.Now()
		s.isCompleted = true
		s.logger.Debug("实时服务器已标记为完成状态")
	}
}

// Stop 停止服务器
func (s *RealtimeServer) Stop() error {
	// 防止重复关闭
	s.mu.Lock()
	if s.isStopped {
		s.mu.Unlock()
		return nil
	}
	s.isStopped = true
	s.logger.Debug("🔒 正在关闭实时报告服务器...")
	s.mu.Unlock()

	// 取消context，停止broadcastLoop和所有SSE连接
	if s.cancel != nil {
		s.cancel()
	}

	// 关闭 HTTP 服务器（这会触发所有handleStream的context取消，由defer清理client channels）
	if s.server != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if err := s.server.Shutdown(ctx); err != nil {
			// 强制关闭
			return s.server.Close()
		}
	}
	return nil
}

// handleIndex 处理首页
func (s *RealtimeServer) handleIndex(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")

	// 使用 HTMLFormatter 格式化实时报告
	formatter := &HTMLFormatter{
		IsRealtime:   true,
		JSONFilename: "", // 实时模式不需要 JSON 文件
	}
	report := s.collectData()
	htmlBytes, err := formatter.Format(report)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	// 注入 Favicon
	html := injectFavicon(string(htmlBytes))

	w.Write([]byte(html))
}

// handleCSS 提供CSS样式文件
func (s *RealtimeServer) handleCSS(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	w.Write([]byte(reportCSS))
}

// handleJS 提供JavaScript脚本文件
func (s *RealtimeServer) handleJS(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	// 占位符替换统一走 RealtimeReportJS，避免两处各写一遍再走散
	w.Write([]byte(RealtimeReportJS()))
}

// handleActionsJS 提供操作功能JavaScript脚本文件
func (s *RealtimeServer) handleActionsJS(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	w.Write([]byte(reportActionsJS))
}

// handleStream 处理SSE流
func (s *RealtimeServer) handleStream(w http.ResponseWriter, r *http.Request) {
	// 设置SSE响应头
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("Access-Control-Allow-Origin", "*")

	// 创建客户端通道
	clientChan := make(chan []byte, 10)
	s.mu.Lock()
	s.clients[clientChan] = true
	s.mu.Unlock()

	// 使用标志记录 channel 是否已关闭
	var closeOnce sync.Once
	closeChannel := func() {
		closeOnce.Do(func() {
			close(clientChan)
		})
	}

	// 客户端断开时清理
	defer func() {
		s.mu.Lock()
		delete(s.clients, clientChan)
		s.mu.Unlock()
		closeChannel()
	}()

	// 发送初始数据
	data := s.collectData()
	jsonData, _ := json.Marshal(data)
	fmt.Fprintf(w, "data: %s\n\n", jsonData)
	w.(http.Flusher).Flush()

	// 持续推送数据
	syncx.NewEventLoop(r.Context()).
		OnChannel(clientChan, func(msg []byte) {
			fmt.Fprintf(w, "data: %s\n\n", msg)
			w.(http.Flusher).Flush()
		}).
		Run()
}

// writeJSON 写出 JSON 响应：统一设置响应头并编码
//
// 六个 JSON 接口原本各自写一遍 Content-Type/CORS 头与 Encoder，漏设一处就会
// 让浏览器端因为 CORS 或内容类型不对而静默失败
//
// [EN] Writes a JSON response with the shared headers. The six JSON handlers used to repeat the content-type, CORS and
// encoder lines, and a missing header would fail silently in the browser.
func writeJSON(w http.ResponseWriter, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	_ = json.NewEncoder(w).Encode(payload)
}

// handleData 处理数据API请求
func (s *RealtimeServer) handleData(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, s.collectData())
}

// collectData 收集当前数据 - 使用ReportBuilder简化逻辑
func (s *RealtimeServer) collectData() *statistics.Report {
	// 读取状态（包括endTime，用于完成后的固定时间计算）
	s.mu.RLock()
	isCompleted := s.isCompleted
	isPaused := s.isPaused
	isStopped := s.isStopped
	endTime := s.endTime
	s.mu.RUnlock()

	// 使用ReportBuilder构建实时报告（传递endTime避免完成后QPS持续变化）
	return s.builder.BuildRealtimeReport(s.startTime, endTime, isCompleted, isPaused, isStopped)
}

// handleDetails 处理请求明细API
func (s *RealtimeServer) handleDetails(w http.ResponseWriter, r *http.Request) {
	// 解析查询参数
	query := r.URL.Query()
	offset := 0
	limit := 100
	nodeId := ""
	taskId := ""
	// 支持 status 参数：all | success | failed | skipped
	statusParam := query.Get("status")
	statusFilter := statistics.ParseStatusFilter(statusParam) // 使用枚举

	if o := query.Get("offset"); o != "" {
		fmt.Sscanf(o, "%d", &offset)
	}
	if l := query.Get("limit"); l != "" {
		fmt.Sscanf(l, "%d", &limit)
	}

	// 直接取字符串而非 Sscanf("%d")：nodeId/taskId 都是字符串（如 "node-1"），
	// 用 %d 扫进 *string 会得到 "bad verb '%d' for string" 并保持空值，
	// 于是这两个过滤条件一直静默失效
	nodeId = query.Get("nodeId")
	taskId = query.Get("taskId")

	// 限制每次最多返回1000条
	//
	// limit 传 0 或负数此前会原样进入 SQL：SQLite 里负 LIMIT 表示「不设上限」，
	// 一个 ?limit=-1 就能把整库明细一次性吐出来；offset 为负也同样无意义
	if offset < 0 {
		offset = 0
	}
	if limit <= 0 {
		limit = 100
	}
	if limit > 1000 {
		limit = 1000
	}

	details := s.collector.GetRequestDetails(offset, limit, statusFilter, nodeId, taskId)
	detailsCount := s.collector.GetRequestDetailsCount(statusFilter, nodeId, taskId)

	// 计数直接取原子计数器（O(1)、无锁）
	counts := s.collector.GetMetrics()
	response := map[string]interface{}{
		"total":          detailsCount, // 已保存的详情记录数
		"offset":         offset,
		"limit":          limit,
		"details":        details,
		"total_requests": counts.TotalRequests,   // 真实总请求数
		"success_count":  counts.SuccessRequests, // 真实成功数
		"failed_count":   counts.FailedRequests,  // 真实失败数
		"skipped_count":  counts.SkippedRequests, // 真实跳过数
	}

	writeJSON(w, response)
}

// handlePause 处理暂停请求
func (s *RealtimeServer) handlePause(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	if !s.isPaused && !s.isStopped {
		s.isPaused = true
		s.logger.Warn("⏸  压测已暂停")
	}
	s.mu.Unlock()

	writeJSON(w, map[string]interface{}{
		"success": true,
		"message": "已暂停",
		"status":  "paused",
	})
}

// handleResume 处理恢复请求
func (s *RealtimeServer) handleResume(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	if s.isPaused && !s.isStopped {
		s.isPaused = false
		s.logger.Info("▶️  压测已恢复")
	}
	s.mu.Unlock()

	writeJSON(w, map[string]interface{}{
		"success": true,
		"message": "已恢复",
		"status":  "running",
	})
}

// handleStop 处理停止请求
func (s *RealtimeServer) handleStop(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.isStopped = true
	s.isPaused = false
	if s.cancel != nil {
		s.cancel()
	}
	s.mu.Unlock()

	s.logger.Warn("⏹  压测已停止")

	writeJSON(w, map[string]interface{}{
		"success": true,
		"message": "已停止",
		"status":  "stopped",
	})
}

// handleStatus 处理状态查询请求
func (s *RealtimeServer) handleStatus(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	status := "running"
	if s.isStopped {
		status = "stopped"
	} else if s.isPaused {
		status = "paused"
	} else if s.isCompleted {
		status = "completed"
	}

	writeJSON(w, map[string]interface{}{
		"status":       status,
		"is_paused":    s.isPaused,
		"is_stopped":   s.isStopped,
		"is_completed": s.isCompleted,
	})
}

// IsPaused 检查是否暂停
func (s *RealtimeServer) IsPaused() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.isPaused
}

// IsStopped 检查是否停止
func (s *RealtimeServer) IsStopped() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.isStopped
}

// handleMetrics 输出 Prometheus 文本指标
//
// 单机压测的曲线此前只能在本页面看；暴露标准出口后，Prometheus/Grafana
// 可以直接抓，和被测服务的监控放在同一张图上对齐时间轴
func (s *RealtimeServer) handleMetrics(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	end := s.endTime
	completed := s.isCompleted
	s.mu.RUnlock()

	endTime := time.Now()
	if completed && !end.IsZero() {
		endTime = end
	}
	elapsed := endTime.Sub(s.startTime)
	if elapsed < 0 {
		elapsed = 0
	}

	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	_, _ = w.Write([]byte(RenderReportMetrics(s.builder.BuildSummary(elapsed))))
}

// broadcastLoop 广播循环 - 使用 EventLoop
func (s *RealtimeServer) broadcastLoop() {
	// 使用 EventLoop 统一管理定时广播
	syncx.NewEventLoop(s.ctx).
		OnTicker(1*time.Second, func() {
			s.mu.RLock()
			if len(s.clients) == 0 {
				s.mu.RUnlock()
				return
			}
			s.mu.RUnlock()

			data := s.collectData()
			jsonData, err := json.Marshal(data)
			if err != nil {
				return
			}

			s.mu.RLock()
			for clientChan := range s.clients {
				select {
				case clientChan <- jsonData:
				default:
					// 通道已满，跳过
				}
			}
			s.mu.RUnlock()
		}).
		Run()
}
