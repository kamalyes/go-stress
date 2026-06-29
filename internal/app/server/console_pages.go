/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\app\server\console_pages.go
 * @Description: 控制台页面与报告产物路由：SPA 入口、实时报告与报告操作按钮
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	pb "github.com/kamalyes/go-stress/apis"
	"github.com/kamalyes/go-stress/pkg/statistics"
	"github.com/kamalyes/go-stress/pkg/statistics/htmlreport"
	"github.com/kamalyes/go-stress/web"
)

// handleIndex 处理首页：统一跳到控制台
//
// [EN] Redirects the root path to the console SPA.
func (hs *consoleServer) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	http.Redirect(w, r, "/distributed/", http.StatusFound)
}

// handleConsoleIndex 补齐 SPA 入口的结尾斜杠
//
// 前端以 /distributed/ 为路由 base，少了斜杠会让相对资源解析到根路径
// [EN] Adds the trailing slash expected by the SPA base path.
func (hs *consoleServer) handleConsoleIndex(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, "/distributed/", http.StatusFound)
}

// consoleHandler 托管 web/dist 构建产物
//
// 命中真实文件时直接下发，带内容哈希的 assets 长缓存；
// 其余路径（/distributed/tasks/xxx 这类前端路由）回退到 index.html，
// 保证刷新详情页不会 404
// [EN] Serves the built console SPA with long-lived hashed assets and index.html fallback.
func (hs *consoleServer) consoleHandler() http.Handler {
	dist := web.Dist()
	if dist == nil {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "控制台产物缺失：请先在 web/ 下执行 pnpm build", http.StatusNotFound)
		})
	}

	fileServer := http.StripPrefix("/distributed/", http.FileServer(http.FS(dist)))
	index, readErr := fs.ReadFile(dist, "index.html")

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !hs.requireMethod(w, r, http.MethodGet, http.MethodHead) {
			return
		}

		rel := strings.TrimPrefix(r.URL.Path, "/distributed/")
		if rel != "" && rel != "index.html" {
			if info, err := fs.Stat(dist, rel); err == nil && !info.IsDir() {
				if strings.HasPrefix(rel, "assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				fileServer.ServeHTTP(w, r)
				return
			}
		}

		if readErr != nil {
			http.Error(w, "控制台入口缺失：请先在 web/ 下执行 pnpm build", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(index)
	})
}

// handleRealtime 处理实时报告页面
//
// [EN] Serves the live report HTML shell whose data comes from control RPCs.
func (hs *consoleServer) handleRealtime(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")

	// 创建空的 Report 用于生成 HTML 模板；实际数据通过 /api/realtime/stats 动态加载
	emptyReport := &statistics.Report{}
	formatter := &htmlreport.HTMLFormatter{
		IsRealtime:   true,
		JSONFilename: "",
	}

	htmlBytes, err := formatter.Format(emptyReport)
	if err != nil {
		hs.logger.ErrorKV("Failed to generate realtime HTML", "error", err)
		http.Error(w, "Failed to generate report", http.StatusInternalServerError)
		return
	}

	w.Write([]byte(htmlreport.WithFavicon(string(htmlBytes))))
}

// handleReportStop 报告页「停止」按钮：停掉当前任务
//
// 前端只按 data.success 判断成败，所以无论成功失败都回 JSON 并带上 message
// [EN] Stops the current task for the report page; always replies JSON with success/message.
func (hs *consoleServer) handleReportStop(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		hs.writeJSON(w, http.StatusMethodNotAllowed, map[string]interface{}{
			"success": false,
			"message": "请用 POST",
		})
		return
	}

	taskID := r.URL.Query().Get("task_id")
	if taskID == "" {
		// 报告页是以 ?task_id= 打开的，但 fetch 时没带上查询串，
		// 故兜底取「当前正在运行的那个任务」，单任务场景下即为用户所指
		if running := hs.master.GetTaskQueue().GetRunning(); len(running) == 1 {
			taskID = running[0].Id
		}
	}
	if taskID == "" {
		hs.writeJSON(w, http.StatusBadRequest, map[string]interface{}{
			"success": false,
			"message": "无法确定要停止哪个任务，请在分布式面板的任务列表里操作",
		})
		return
	}

	if err := hs.master.StopTask(taskID); err != nil {
		hs.writeJSON(w, http.StatusInternalServerError, map[string]interface{}{
			"success": false,
			"message": fmt.Sprintf("停止任务失败: %v", err),
		})
		return
	}

	hs.logger.InfoKV("Task stopped from report page", "task_id", taskID)
	hs.writeJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"message": "任务已停止",
		"task_id": taskID,
	})
}

// handleReportPauseUnsupported 暂停/恢复在 master 侧没有对应能力
//
// [EN] Pause/resume is unsupported in distributed mode and always replies 501 JSON.
func (hs *consoleServer) handleReportPauseUnsupported(w http.ResponseWriter, r *http.Request) {
	hs.writeJSON(w, http.StatusNotImplemented, map[string]interface{}{
		"success": false,
		"message": "分布式模式下不支持暂停，master.Master 只能停止整个任务；" +
			"如需暂停单个节点，请打开该 Slave 自己的实时报告页",
	})
}

// handleDetails 处理请求详情查询（从 Slave 节点获取）
//
// [EN] Proxies request detail queries to the owning slave.
func (hs *consoleServer) handleDetails(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Access-Control-Allow-Origin", "*")

	query := r.URL.Query()
	slaveID := query.Get("slave_id")
	offset := 0
	limit := 100
	status := query.Get("status") // all | success | failed | skipped

	if o := query.Get("offset"); o != "" {
		fmt.Sscanf(o, "%d", &offset)
	}
	if l := query.Get("limit"); l != "" {
		fmt.Sscanf(l, "%d", &limit)
	}

	// 限制每次最多返回 1000 条，且不允许 0/负数
	if offset < 0 {
		offset = 0
	}
	if limit <= 0 {
		limit = 100
	}
	if limit > 1000 {
		limit = 1000
	}

	if slaveID == "" {
		// 聚合实时视图只知道任务：向该任务的各节点扇出查询后拼接分页
		if taskID := query.Get("task_id"); taskID != "" {
			hs.serveTaskDetails(w, r, taskID, offset, limit, status)
			return
		}
		http.Error(w, "slave_id or task_id parameter is required", http.StatusBadRequest)
		return
	}

	client, err := hs.master.GetSlaveClient(slaveID)
	if err != nil {
		http.Error(w, fmt.Sprintf("Slave %s not found", slaveID), http.StatusNotFound)
		return
	}

	hs.logger.InfoKV("Calling slave GetRequestDetails",
		"slave_id", slaveID,
		"offset", offset,
		"limit", limit,
		"status", status)

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	resp, err := client.GetRequestDetails(ctx, &pb.GetRequestDetailsRequest{
		SlaveId: slaveID,
		Offset:  int32(offset),
		Limit:   int32(limit),
		Status:  status,
	})
	if err != nil {
		hs.logger.ErrorKV("Failed to get details from slave", "slave_id", slaveID, "error", err)
		http.Error(w, fmt.Sprintf("Failed to get details: %v", err), http.StatusInternalServerError)
		return
	}

	hs.logger.InfoKV("Received details from slave",
		"slave_id", slaveID,
		"total", resp.Total,
		"details_count", len(resp.Details))

	response := map[string]interface{}{
		"total":          resp.Total,
		"offset":         resp.Offset,
		"limit":          resp.Limit,
		"details":        resp.Details,
		"total_requests": resp.TotalRequests,
		"success_count":  resp.SuccessCount,
		"failed_count":   resp.FailedCount,
		"skipped_count":  resp.SkippedCount,
	}
	json.NewEncoder(w).Encode(response)
}

// handleReportCSS 提供实时报告的 CSS 文件
//
// [EN] Serves the live report stylesheet.
func (hs *consoleServer) handleReportCSS(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	w.Write([]byte(htmlreport.GetReportCSS()))
}

// handleReportJS 提供实时报告的 JS 文件
//
// [EN] Serves the live report script pointing to the unified stream route.
func (hs *consoleServer) handleReportJS(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	w.Write([]byte(htmlreport.RealtimeReportJSWithStream("/api/v1/stream?scope=report")))
}

// handleReportActionsJS 提供实时报告的操作 JS 文件
//
// [EN] Serves the live report action script.
func (hs *consoleServer) handleReportActionsJS(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	w.Write([]byte(htmlreport.GetReportActionsJS()))
}

// runFilesHandler 提供报告产物静态文件
//
// [EN] Serves report artifacts under /runs/.
func (hs *consoleServer) runFilesHandler() http.Handler {
	base := hs.runsDir
	if base == "" {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "报告产物未启用（未配置 artifact_dir）", http.StatusNotFound)
		})
	}
	fs := http.FileServer(http.Dir(base))
	return http.StripPrefix("/runs/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !hs.requireMethod(w, r, http.MethodGet, http.MethodHead) {
			return
		}
		// 报告页统一换成 GS 图标：产物是任务完成时写死的，历史文件里还是旧图标
		if strings.HasSuffix(r.URL.Path, ".html") || strings.HasSuffix(r.URL.Path, "/") || r.URL.Path == "" {
			if hs.serveReportHTML(w, r, base) {
				return
			}
		}
		// http.FileServer 自带路径穿越防护；这里只限制方法
		fs.ServeHTTP(w, r)
	}))
}

// serveReportHTML 读取报告 HTML 并注入统一图标；文件不存在时返回 false 交回 FileServer
//
// [EN] Reads a report HTML file, injects the unified favicon, and returns false when missing.
func (hs *consoleServer) serveReportHTML(w http.ResponseWriter, r *http.Request, base string) bool {
	rel := filepath.Clean("/" + r.URL.Path)
	if rel == "/" || strings.HasSuffix(r.URL.Path, "/") {
		rel = filepath.Join(rel, "index.html")
	}
	data, err := os.ReadFile(filepath.Join(base, rel))
	if err != nil {
		return false
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if r.Method == http.MethodHead {
		return true
	}
	_, _ = w.Write([]byte(htmlreport.WithFavicon(string(data))))
	return true
}
