/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 03:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 03:00:00
 * @FilePath: \go-stress\assistant\cluster_context.go
 * @Description: 系统提示词里的集群现状：在线节点、在跑任务，帮模型不用追问就知道上下文
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"
)

// clusterContextTTL 集群快照缓存时间：一次会话里多轮工具循环不必反复探测
const clusterContextTTL = 10 * time.Second

// clusterProbeTimeout 单次探测超时；拿不到就不注入，绝不能让聊天被拖慢
const clusterProbeTimeout = 800 * time.Millisecond

// clusterContext 返回一段集群现状描述；未连上 Master 时返回空串
func (s *Service) clusterContext(ctx context.Context) string {
	s.clusterMu.Lock()
	if !s.clusterAt.IsZero() && time.Since(s.clusterAt) < clusterContextTTL {
		text := s.clusterText
		s.clusterMu.Unlock()
		return text
	}
	s.clusterMu.Unlock()

	text := fetchClusterSummary(ctx, assistantMasterURL())

	s.clusterMu.Lock()
	s.clusterText = text
	s.clusterAt = time.Now()
	s.clusterMu.Unlock()
	return text
}

// assistantMasterURL Master 地址：环境变量优先，其次本机默认端口
func assistantMasterURL() string {
	base := strings.TrimSpace(os.Getenv("GO_STRESS_MASTER_URL"))
	if base == "" {
		base = "http://127.0.0.1:8080"
	}
	return strings.TrimRight(base, "/")
}

// fetchClusterSummary 拉一次节点与任务状态，拼成一行摘要
func fetchClusterSummary(ctx context.Context, base string) string {
	client := &http.Client{Timeout: clusterProbeTimeout}

	slaves, err := probeJSON(ctx, client, base+"/api/v1/slaves")
	if err != nil {
		return ""
	}

	total, online := 0, 0
	for _, item := range probeSlice(slaves, "slaves") {
		slave, ok := item.(map[string]any)
		if !ok {
			continue
		}
		total++
		if state, _ := slave["state"].(string); state != "offline" {
			online++
		}
	}

	summary := fmt.Sprintf("Master %s，节点在线 %d/%d", base, online, total)
	if tasks, err := probeJSON(ctx, client, base+"/api/v1/tasks"); err == nil {
		running := 0
		ids := make([]string, 0, 3)
		for _, item := range probeSlice(tasks, "tasks") {
			task, ok := item.(map[string]any)
			if !ok {
				continue
			}
			state, _ := task["state"].(string)
			if state != "running" {
				continue
			}
			running++
			if id, _ := task["id"].(string); id != "" && len(ids) < 3 {
				ids = append(ids, id)
			}
		}
		summary += fmt.Sprintf("，运行中任务 %d", running)
		if len(ids) > 0 {
			summary += "（" + strings.Join(ids, ", ") + "）"
		}
	}
	return summary
}

// probeJSON GET 一个 JSON 对象
func probeJSON(ctx context.Context, client *http.Client, url string) (map[string]any, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	// Master 配了管理令牌时，探测请求也要带上，否则拿不到真实状态
	if token := strings.TrimSpace(os.Getenv("GO_STRESS_API_TOKEN")); token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= http.StatusBadRequest {
		return nil, fmt.Errorf("Master 返回 %d", resp.StatusCode)
	}

	var out map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	return out, nil
}

// probeSlice 读数组字段
func probeSlice(m map[string]any, key string) []any {
	if items, ok := m[key].([]any); ok {
		return items
	}
	return nil
}
