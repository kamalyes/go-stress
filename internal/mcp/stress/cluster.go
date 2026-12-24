/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 00:00:00
 * @FilePath: \go-stress\mcp\stress\cluster.go
 * @Description: 分布式集群工具：列节点、指定 Slave 建任务发压、看进度与性能、停止任务
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package stress

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/kamalyes/go-stress/internal/mcp/core"
)

// defaultMasterURL MCP 工具默认连接的 Master 控制台地址
const defaultMasterURL = "http://127.0.0.1:8080"

// registerClusterTools 注册分布式集群相关工具
func registerClusterTools(s *core.Registry) {
	s.Add(&core.Tool{
		Name: "cluster_slaves",
		Description: "列出 Master 上的节点：状态、区域、CPU/内存、在跑任务数、是否被驱逐" +
			"发压前先用它确认有哪些 Slave 可用，再把 id 传给 cluster_run 的 slaves 参数",
		InputSchema: core.Object(map[string]any{
			"master": core.Prop("string", "Master 地址，如 http://127.0.0.1:8080；留空读 GO_STRESS_MASTER_URL"),
			"state":  core.Prop("string", "只看某个状态：idle / busy / overloaded / error / offline"),
			"region": core.Prop("string", "只看某个区域的节点"),
		}),
		Call: core.Bind(s, clusterSlavesTool),
	})

	s.Add(&core.Tool{
		Name: "cluster_run",
		Description: "在 Master 上创建任务并立即开始：可指定 Slave 列表（不传则用全部健康节点），" +
			"返回 task_id；发压后用 cluster_status 看进度和性能",
		InputSchema: core.Object(map[string]any{
			"master": core.Prop("string", "Master 地址，如 http://127.0.0.1:8080；留空读 GO_STRESS_MASTER_URL"),
			"config": core.Prop("string", "压测配置全文（YAML 或 JSON）"),
			"path":   core.Prop("string", "配置文件路径；与 config 二选一"),
			"slaves": core.ArrayProp("string", "指定 Slave ID 列表，如 [\"node-1\",\"node-2\"]；留空用全部健康节点"),
			"region": core.Prop("string", "按区域挑选节点；与 slaves 二选一"),
		}),
		Call: core.Bind(s, clusterRunTool),
	})

	s.Add(&core.Tool{
		Name: "cluster_status",
		Description: "查看任务当前进度与性能：状态、已运行时长、进度百分比、QPS、成功率、P50/P95/P99，" +
			"以及每个 Slave 的 QPS / 请求数 / CPU / 内存",
		InputSchema: core.Object(map[string]any{
			"master":  core.Prop("string", "Master 地址；留空读 GO_STRESS_MASTER_URL"),
			"task_id": core.Prop("string", "cluster_run 返回的任务 ID"),
		}, "task_id"),
		Call: core.Bind(s, clusterStatusTool),
	})

	s.Add(&core.Tool{
		Name:        "cluster_stop",
		Description: "停止指定任务：Master 会通知所有参与 Slave 停止发压并收尾",
		InputSchema: core.Object(map[string]any{
			"master":  core.Prop("string", "Master 地址；留空读 GO_STRESS_MASTER_URL"),
			"task_id": core.Prop("string", "要停止的任务 ID"),
		}, "task_id"),
		Call: core.Bind(s, clusterStopTool),
	})

	s.Add(&core.Tool{
		Name: "cluster_tasks",
		Description: "列出 Master 上的任务（默认最近 10 个）：状态、协议、目标、并发、开始/结束时间" +
			"用户说「刚才那个任务 / 在跑的任务 / 有哪些任务」但没有 task_id 时先用它找 task_id",
		InputSchema: core.Object(map[string]any{
			"master": core.Prop("string", "Master 地址；留空读 GO_STRESS_MASTER_URL"),
			"state":  core.Prop("string", "只看某个状态：pending / running / completed / failed / stopped"),
			"limit":  core.Prop("integer", "返回条数，默认 10，最大 50"),
		}),
		Call: core.Bind(s, clusterTasksTool),
	})

	s.Add(&core.Tool{
		Name: "cluster_retry",
		Description: "重跑一个已完成 / 失败 / 已停止的任务：Master 会复制原配置建新任务，" +
			"默认立即启动；用户说「再跑一次 / 重跑 / 失败重来」时用这个",
		InputSchema: core.Object(map[string]any{
			"master":       core.Prop("string", "Master 地址；留空读 GO_STRESS_MASTER_URL"),
			"task_id":      core.Prop("string", "要重跑的任务 ID"),
			"slaves":       core.ArrayProp("string", "新任务指定 Slave ID；留空用默认调度"),
			"region":       core.Prop("string", "新任务按区域挑节点；与 slaves 二选一"),
			"dry_run":      core.Prop("boolean", "true 只建新任务不启动"),
			"wait_seconds": core.Prop("integer", "启动后回收首段指标的秒数，0-60，默认 5"),
		}, "task_id"),
		Call: core.Bind(s, clusterRetryTool),
	})
}

func clusterTasksTool(_ *core.Registry, ctx context.Context, args json.RawMessage) (any, error) {
	var in struct {
		Master string `json:"master"`
		State  string `json:"state"`
		Limit  int    `json:"limit"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, fmt.Errorf("参数解析失败: %w", err)
	}

	base := clusterMasterURL(in.Master)
	raw, err := clusterCall(ctx, http.MethodGet, base+"/api/v1/tasks", nil)
	if err != nil {
		return nil, err
	}

	limit := in.Limit
	if limit <= 0 {
		limit = 10
	}
	if limit > 50 {
		limit = 50
	}

	rows := make([]map[string]any, 0, limit)
	all := clusterSlice(raw, "tasks")
	for _, item := range all {
		task := clusterMap(item)
		if task == nil {
			continue
		}
		state := clusterString(task, "state")
		if in.State != "" && !strings.EqualFold(state, in.State) {
			continue
		}
		rows = append(rows, map[string]any{
			"id":              clusterString(task, "id"),
			"state":           state,
			"protocol":        clusterString(task, "protocol"),
			"target":          clusterString(task, "target"),
			"total_workers":   clusterNumber(task, "total_workers"),
			"duration":        clusterNumber(task, "duration"),
			"assigned_slaves": len(clusterSlice(task, "assigned_slaves")),
			"created_at":      clusterString(task, "created_at"),
			"started_at":      clusterString(task, "started_at"),
			"completed_at":    clusterString(task, "completed_at"),
		})
	}

	// 新的排前面：Master 返回顺序不保证，按开始时间兜底创建时间倒序
	sort.SliceStable(rows, func(i, j int) bool {
		return clusterTaskTime(rows[i]) > clusterTaskTime(rows[j])
	})
	if len(rows) > limit {
		rows = rows[:limit]
	}

	return map[string]any{
		"master":   base,
		"total":    len(all),
		"returned": len(rows),
		"tasks":    rows,
		"hint":     "拿到 id 后用 cluster_status 看进度与性能，cluster_retry 重跑，cluster_stop 停止",
	}, nil
}

// clusterTaskTime 取任务排序时间：优先开始时间，其次创建时间
func clusterTaskTime(task map[string]any) string {
	if started := clusterString(task, "started_at"); started != "" {
		return started
	}
	return clusterString(task, "created_at")
}

func clusterRetryTool(_ *core.Registry, ctx context.Context, args json.RawMessage) (any, error) {
	var in struct {
		Master      string   `json:"master"`
		TaskID      string   `json:"task_id"`
		Slaves      []string `json:"slaves"`
		Region      string   `json:"region"`
		DryRun      bool     `json:"dry_run"`
		WaitSeconds int      `json:"wait_seconds"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, fmt.Errorf("参数解析失败: %w", err)
	}
	taskID := strings.TrimSpace(in.TaskID)
	if taskID == "" {
		return nil, fmt.Errorf("task_id 不能为空")
	}

	base := clusterMasterURL(in.Master)
	created, err := clusterCall(ctx, http.MethodPost,
		base+"/api/v1/tasks/"+taskID+"/retry", nil)
	if err != nil {
		return nil, err
	}
	newTaskID := clusterString(created, "new_task_id")
	if newTaskID == "" {
		return nil, fmt.Errorf("Master 未返回 new_task_id: %v", created)
	}

	result := map[string]any{
		"master":           base,
		"original_task_id": taskID,
		"task_id":          newTaskID,
	}
	if in.DryRun {
		result["note"] = "dry_run=true：新任务已创建但未启动"
		return result, nil
	}

	start, err := startExistingClusterTask(ctx, base, newTaskID, in.Slaves, in.Region)
	if err != nil {
		result["error"] = err.Error()
		result["hint"] = "新任务已创建但启动失败；用 cluster_slaves 确认节点在线后用 cluster_status 查看"
		return result, nil
	}

	wait := in.WaitSeconds
	if wait <= 0 {
		wait = 5
	}
	result["start"] = start
	result["progress"] = waitClusterTask(ctx, base, newTaskID, wait)
	result["hint"] = "已重跑；用 cluster_status(task_id) 对比新旧结果"
	return result, nil
}

func clusterSlavesTool(_ *core.Registry, ctx context.Context, args json.RawMessage) (any, error) {
	var in struct {
		Master string `json:"master"`
		State  string `json:"state"`
		Region string `json:"region"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, fmt.Errorf("参数解析失败: %w", err)
	}

	base := clusterMasterURL(in.Master)
	raw, err := clusterCall(ctx, http.MethodGet, base+"/api/v1/slaves", nil)
	if err != nil {
		return nil, err
	}

	rows := make([]map[string]any, 0)
	for _, item := range clusterSlice(raw, "slaves") {
		slave := clusterMap(item)
		if slave == nil {
			continue
		}
		state := clusterString(slave, "state")
		if in.State != "" && !strings.EqualFold(state, in.State) {
			continue
		}
		if in.Region != "" && !strings.EqualFold(clusterString(slave, "region"), in.Region) {
			continue
		}
		rows = append(rows, map[string]any{
			"id":             clusterString(slave, "id"),
			"state":          state,
			"region":         clusterString(slave, "region"),
			"ip":             clusterString(slave, "ip"),
			"draining":       clusterBool(slave, "draining"),
			"running_tasks":  len(clusterSlice(slave, "running_tasks")),
			"cpu_percent":    clusterUsage(slave, "cpu_percent"),
			"memory_percent": clusterUsage(slave, "memory_percent"),
			"last_heartbeat": clusterString(slave, "last_heartbeat"),
		})
	}

	return map[string]any{
		"master":  base,
		"total":   len(rows),
		"slaves":  rows,
		"blocked": raw["blocked"],
	}, nil
}

func clusterRunTool(s *core.Registry, ctx context.Context, args json.RawMessage) (any, error) {
	var in struct {
		Master string   `json:"master"`
		Config string   `json:"config"`
		Path   string   `json:"path"`
		Slaves []string `json:"slaves"`
		Region string   `json:"region"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, fmt.Errorf("参数解析失败: %w", err)
	}

	text, err := s.ReadText(in.Config, in.Path, "config")
	if err != nil {
		return nil, err
	}

	base := clusterMasterURL(in.Master)
	taskID, start, err := startClusterTask(ctx, base, text, in.Slaves, in.Region)
	if err != nil {
		if taskID == "" {
			return nil, err
		}
		return map[string]any{
			"task_id": taskID,
			"error":   err.Error(),
			"hint":    "任务已创建但启动失败，可调用 cluster_status 查看状态，或检查 Slave 是否在线",
		}, nil
	}

	return map[string]any{
		"master":  base,
		"task_id": taskID,
		"slaves":  in.Slaves,
		"region":  in.Region,
		"start":   start,
	}, nil
}

func clusterStatusTool(_ *core.Registry, ctx context.Context, args json.RawMessage) (any, error) {
	var in struct {
		Master string `json:"master"`
		TaskID string `json:"task_id"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, fmt.Errorf("参数解析失败: %w", err)
	}
	if strings.TrimSpace(in.TaskID) == "" {
		return nil, fmt.Errorf("task_id 不能为空")
	}

	base := clusterMasterURL(in.Master)
	rawTask, err := clusterCall(ctx, http.MethodGet, base+"/api/v1/tasks/"+in.TaskID, nil)
	if err != nil {
		return nil, err
	}
	// Master 的单任务接口返回 {"task": {...}}，兼容直接返回任务字段的实现
	task := clusterTaskPayload(rawTask)

	// 实时指标拿不到不影响任务状态展示：任务可能已经结束，聚合器被清空
	live, _ := clusterCall(ctx, http.MethodGet,
		base+"/api/realtime/stats?task_id="+in.TaskID, nil)

	duration := int(clusterNumber(task, "duration"))
	elapsed, percent := clusterProgress(task, duration)

	rows := make([]map[string]any, 0)
	bySlave := clusterMap(live["by_slave"])
	resources := clusterSlaveResources(ctx, base)
	for slaveID, item := range bySlave {
		stats := clusterMap(item)
		if stats == nil {
			continue
		}
		row := map[string]any{
			"slave_id":       slaveID,
			"qps":            clusterNumber(stats, "qps"),
			"total_requests": clusterNumber(stats, "total_requests"),
			"success_rate":   clusterNumber(stats, "success_rate"),
			"p95_latency":    clusterNumber(stats, "p95_latency"),
		}
		if res, ok := resources[slaveID]; ok {
			row["state"] = res["state"]
			row["cpu_percent"] = res["cpu_percent"]
			row["memory_percent"] = res["memory_percent"]
			row["running_tasks"] = res["running_tasks"]
		}
		rows = append(rows, row)
	}
	sort.Slice(rows, func(i, j int) bool {
		return rows[i]["qps"].(float64) > rows[j]["qps"].(float64)
	})

	return map[string]any{
		"master": base,
		"task": map[string]any{
			"id":              clusterString(task, "id"),
			"state":           clusterString(task, "state"),
			"protocol":        clusterString(task, "protocol"),
			"target":          clusterString(task, "target"),
			"total_workers":   clusterNumber(task, "total_workers"),
			"assigned_slaves": task["assigned_slaves"],
			"started_at":      clusterString(task, "started_at"),
			"completed_at":    clusterString(task, "completed_at"),
			// metadata 里有 retry_from 等线索，失败归因时会用到
			"metadata": task["metadata"],
		},
		"progress": map[string]any{
			"elapsed_seconds":  elapsed,
			"duration_seconds": duration,
			"percent":          percent,
		},
		"overall": map[string]any{
			"qps":              clusterNumber(live, "qps"),
			"total_requests":   clusterNumber(live, "total_requests"),
			"success_requests": clusterNumber(live, "success_requests"),
			"failed_requests":  clusterNumber(live, "failed_requests"),
			"success_rate":     clusterNumber(live, "success_rate"),
			"p50_latency":      clusterNumber(live, "p50_latency"),
			"p95_latency":      clusterNumber(live, "p95_latency"),
			"p99_latency":      clusterNumber(live, "p99_latency"),
			"status_codes":     live["status_codes"],
			"errors":           live["errors"],
		},
		"by_slave": rows,
		"note":     "指标按节点聚合上报；单个 worker 的明细当前协议未采集",
	}, nil
}

func clusterStopTool(_ *core.Registry, ctx context.Context, args json.RawMessage) (any, error) {
	var in struct {
		Master string `json:"master"`
		TaskID string `json:"task_id"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, fmt.Errorf("参数解析失败: %w", err)
	}
	if strings.TrimSpace(in.TaskID) == "" {
		return nil, fmt.Errorf("task_id 不能为空")
	}

	base := clusterMasterURL(in.Master)
	result, err := clusterCall(ctx, http.MethodDelete, base+"/api/v1/tasks/"+in.TaskID, nil)
	if err != nil {
		return nil, err
	}
	return map[string]any{"master": base, "task_id": in.TaskID, "result": result}, nil
}

// startClusterTask 在 Master 建任务并启动，返回 task_id 与启动结果
//
// cluster_run / stress_import_run / stress_record 共用同一条链路，
// 保证不同入口建出来的任务行为一致（谁先建成谁启动，选节点规则也相同）
func startClusterTask(ctx context.Context, base, yamlText string, slaves []string, region string) (string, map[string]any, error) {
	created, err := clusterCall(ctx, http.MethodPost, base+"/api/v1/tasks",
		map[string]any{"config_file": yamlText})
	if err != nil {
		return "", nil, err
	}
	taskID := clusterString(created, "task_id")
	if taskID == "" {
		return "", nil, fmt.Errorf("Master 未返回 task_id: %v", created)
	}

	start, err := startExistingClusterTask(ctx, base, taskID, slaves, region)
	if err != nil {
		return taskID, nil, err
	}
	return taskID, start, nil
}

// clusterTaskPayload 解包 Master 单任务接口的 {"task": {...}}，兼容直接平铺字段的返回
func clusterTaskPayload(raw map[string]any) map[string]any {
	if nested := clusterMap(raw["task"]); nested != nil {
		return nested
	}
	return raw
}

// startExistingClusterTask 启动一个已存在的任务（重跑场景用）
func startExistingClusterTask(ctx context.Context, base, taskID string, slaves []string, region string) (map[string]any, error) {
	startBody := map[string]any{}
	if len(slaves) > 0 {
		startBody["slave_ids"] = slaves
	}
	if region != "" {
		startBody["slave_region"] = region
	}
	return clusterCall(ctx, http.MethodPost,
		fmt.Sprintf("%s/api/v1/tasks/%s/start", base, taskID), startBody)
}

// waitClusterTask 启动后盯一段时间，把首段指标带回来，省掉用户再问一次「跑得怎么样」
//
// seconds<=0 直接返回 nil；上限 60 秒，避免工具调用把连接挂到超时
func waitClusterTask(ctx context.Context, base, taskID string, seconds int) map[string]any {
	if seconds <= 0 {
		return nil
	}
	if seconds > 60 {
		seconds = 60
	}

	deadline := time.Now().Add(time.Duration(seconds) * time.Second)
	last := map[string]any{}
	for {
		task, err := clusterCall(ctx, http.MethodGet, base+"/api/v1/tasks/"+taskID, nil)
		if err != nil {
			last["error"] = err.Error()
			return last
		}
		task = clusterTaskPayload(task)
		live, _ := clusterCall(ctx, http.MethodGet,
			base+"/api/realtime/stats?task_id="+taskID, nil)

		state := clusterString(task, "state")
		last = map[string]any{
			"state":          state,
			"qps":            clusterNumber(live, "qps"),
			"total_requests": clusterNumber(live, "total_requests"),
			"success_rate":   clusterNumber(live, "success_rate"),
			"p95_latency":    clusterNumber(live, "p95_latency"),
			"status_codes":   live["status_codes"],
			"errors":         live["errors"],
		}
		switch state {
		case "completed", "failed", "stopped":
			return last
		}
		if time.Now().After(deadline) {
			return last
		}
		select {
		case <-ctx.Done():
			return last
		case <-time.After(2 * time.Second):
		}
	}
}

// clusterCallRaw 取原始响应体（HAR 导出等非统一结构接口用）
func clusterCallRaw(ctx context.Context, method, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, url, nil)
	if err != nil {
		return nil, fmt.Errorf("构造请求失败: %w", err)
	}
	clusterAuth(req)

	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("连接 Master 失败（%s）: %w", url, err)
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, fmt.Errorf("读取 Master 响应失败: %w", err)
	}
	if resp.StatusCode >= http.StatusBadRequest {
		return nil, fmt.Errorf("Master 返回 %d: %s", resp.StatusCode, strings.TrimSpace(string(data)))
	}
	return data, nil
}

// clusterAuth 给请求带上管理令牌：Master 配了 GO_STRESS_API_TOKEN 时必需
func clusterAuth(req *http.Request) {
	token := strings.TrimSpace(os.Getenv("GO_STRESS_API_TOKEN"))
	if token == "" {
		return
	}
	req.Header.Set("Authorization", "Bearer "+token)
}

// clusterMasterURL 解析 Master 地址：入参 > 环境变量 > 本机默认端口
func clusterMasterURL(raw string) string {
	base := strings.TrimSpace(raw)
	if base == "" {
		base = strings.TrimSpace(os.Getenv("GO_STRESS_MASTER_URL"))
	}
	if base == "" {
		base = defaultMasterURL
	}
	return strings.TrimRight(base, "/")
}

// clusterCall 调 Master 的 HTTP API，409/400 等错误带出响应体方便定位
func clusterCall(ctx context.Context, method, url string, body any) (map[string]any, error) {
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("序列化请求失败: %w", err)
		}
		reader = bytes.NewReader(data)
	}

	req, err := http.NewRequestWithContext(ctx, method, url, reader)
	if err != nil {
		return nil, fmt.Errorf("构造请求失败: %w", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	clusterAuth(req)

	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("连接 Master 失败（%s）: %w", url, err)
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, fmt.Errorf("读取 Master 响应失败: %w", err)
	}
	if resp.StatusCode >= http.StatusBadRequest {
		return nil, fmt.Errorf("Master 返回 %d: %s", resp.StatusCode, strings.TrimSpace(string(data)))
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return map[string]any{}, nil
	}

	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("解析 Master 响应失败: %w", err)
	}
	return out, nil
}

// clusterProgress 计算已运行时长与进度；按请求数跑的任务没有总时长，percent 返回 -1
func clusterProgress(task map[string]any, duration int) (int, float64) {
	startedAt := clusterString(task, "started_at")
	if startedAt == "" {
		return 0, -1
	}
	started, err := time.Parse(time.RFC3339, startedAt)
	if err != nil || started.Year() <= 1 {
		return 0, -1
	}

	elapsed := int(time.Since(started).Seconds())
	if elapsed < 0 {
		elapsed = 0
	}
	if duration <= 0 {
		return elapsed, -1
	}
	// 已收尾的任务按 100% 展示，避免结束后进度条继续往 100 以上跑
	if state := clusterString(task, "state"); state == "completed" || state == "failed" {
		return elapsed, 100
	}
	percent := float64(elapsed) / float64(duration) * 100
	if percent > 100 {
		percent = 100
	}
	return elapsed, percent
}

// clusterSlaveResources 取节点资源快照，失败时返回空表（状态接口仍可用）
func clusterSlaveResources(ctx context.Context, base string) map[string]map[string]any {
	out := make(map[string]map[string]any)
	raw, err := clusterCall(ctx, http.MethodGet, base+"/api/v1/slaves", nil)
	if err != nil {
		return out
	}
	for _, item := range clusterSlice(raw, "slaves") {
		slave := clusterMap(item)
		if slave == nil {
			continue
		}
		out[clusterString(slave, "id")] = map[string]any{
			"state":          clusterString(slave, "state"),
			"cpu_percent":    clusterUsage(slave, "cpu_percent"),
			"memory_percent": clusterUsage(slave, "memory_percent"),
			"running_tasks":  len(clusterSlice(slave, "running_tasks")),
		}
	}
	return out
}

func clusterMap(value any) map[string]any {
	if mapped, ok := value.(map[string]any); ok {
		return mapped
	}
	return nil
}

func clusterSlice(m map[string]any, key string) []any {
	if items, ok := m[key].([]any); ok {
		return items
	}
	return nil
}

func clusterString(m map[string]any, key string) string {
	if value, ok := m[key].(string); ok {
		return value
	}
	return ""
}

func clusterNumber(m map[string]any, key string) float64 {
	if value, ok := m[key].(float64); ok {
		return value
	}
	return 0
}

func clusterBool(m map[string]any, key string) bool {
	if value, ok := m[key].(bool); ok {
		return value
	}
	return false
}

// clusterUsage 读 resource_usage 里的字段；节点未上报时返回 0
func clusterUsage(slave map[string]any, key string) float64 {
	usage := clusterMap(slave["resource_usage"])
	if usage == nil {
		return 0
	}
	return clusterNumber(usage, key)
}
