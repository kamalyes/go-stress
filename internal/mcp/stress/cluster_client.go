/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 00:00:00
 * @FilePath: \go-stress\internal\mcp\stress\cluster_client.go
 * @Description: 集群接口调用与返回值取值工具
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
	"strings"
	"time"
)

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
