/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\assistant\tool_router.go
 * @Description: 工具路由与裁剪：按意图与技能选择工具子集，记录调用成功率/耗时并形成路由权重
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/kamalyes/go-stress/internal/model"
	"github.com/kamalyes/go-stress/internal/repository"
)

// successRate 成功率；没有调用记录时返回 0
func successRate(stat model.ToolStat) float64 {
	if stat.Calls <= 0 {
		return 0
	}
	return float64(stat.Success) / float64(stat.Calls)
}

// avgMS 平均耗时毫秒
func avgMS(stat model.ToolStat) float64 {
	if stat.Calls <= 0 {
		return 0
	}
	return float64(stat.TotalMS) / float64(stat.Calls)
}

// ToolRouter 工具路由器：维护调用统计与路由权重，并按意图裁剪注入模型的工具子集
//
// [EN] Tool router maintaining call stats and routing weights, trimming the tool subset by intent.
type ToolRouter struct {
	mu    sync.RWMutex
	store *repository.ToolRouterStore
	stats map[string]*model.ToolStat
}

// NewToolRouter 创建工具路由器并加载已有统计；path 为空时只保存在内存
//
// [EN] Creates a tool router and loads persisted stats; empty path keeps stats in memory.
func NewToolRouter(path string) *ToolRouter {
	store := repository.NewToolRouterStore(path)
	return &ToolRouter{store: store, stats: store.Load()}
}

// Record 记录一次工具调用结果
//
// [EN] Records one tool invocation result and refreshes weights.
func (r *ToolRouter) Record(name string, ok bool, elapsedMS int64) {
	name = strings.TrimSpace(name)
	if r == nil || name == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	stat := r.stats[name]
	if stat == nil {
		stat = &model.ToolStat{Name: name}
		r.stats[name] = stat
	}
	stat.Calls++
	if ok {
		stat.Success++
	} else {
		stat.Failures++
	}
	if elapsedMS > 0 {
		stat.TotalMS += elapsedMS
	}
	stat.LastUsedAt = time.Now()
	r.store.Save(r.stats)
}

// Stats 返回全部工具统计，按调用次数倒序
func (r *ToolRouter) Stats() []model.ToolStat {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]model.ToolStat, 0, len(r.stats))
	for _, stat := range r.stats {
		out = append(out, *stat)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Calls != out[j].Calls {
			return out[i].Calls > out[j].Calls
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// Weights 返回工具路由权重，按权重倒序
//
// 权重 = 成功率 * 0.7 + 速度分 * 0.3，速度分按平均耗时从 0 到 1 线性衰减（5s 归零）
//
// [EN] Derives routing weights from success rate and average latency.
func (r *ToolRouter) Weights() []model.ToolWeight {
	if r == nil {
		return nil
	}
	stats := r.Stats()
	out := make([]model.ToolWeight, 0, len(stats))
	for _, stat := range stats {
		rate := successRate(stat)
		speed := 1.0
		if avg := avgMS(stat); avg > 0 {
			speed = 1 - avg/5000
			if speed < 0 {
				speed = 0
			}
		}
		out = append(out, model.ToolWeight{
			Name:        stat.Name,
			Weight:      rate*0.7 + speed*0.3,
			SuccessRate: rate,
			AvgMS:       avgMS(stat),
			Calls:       stat.Calls,
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Weight != out[j].Weight {
			return out[i].Weight > out[j].Weight
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// Reset 清空统计
func (r *ToolRouter) Reset() {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.stats = map[string]*model.ToolStat{}
	r.store.Save(r.stats)
}

// coreToolNames 始终保留的核心工具：没有它们模型无法完成基本闭环
var coreToolNames = []string{
	"stress_about", "stress_capabilities", "stress_config_schema",
	"stress_validate_config", "stress_run", "stress_report_analyze",
	"stress_report_list", "stress_quick_config",
}

// intentTools 意图关键词到工具名前缀/名称的映射
//
// 关键词命中后对应工具进入候选；未命中任何关键词时不裁剪，避免把有用工具误杀
var intentTools = []struct {
	keywords []string
	tools    []string
}{
	{[]string{"压测", "跑一下", "测一下", "试跑", "运行", "压一下"}, []string{"stress_", "cluster_run", "cluster_tasks"}},
	{[]string{"报告", "结果", "分析", "指标", "p95", "qps", "成功率"}, []string{"stress_report_", "cluster_runs"}},
	{[]string{"录制", "抓包", "回放"}, []string{"stress_record"}},
	{[]string{"浏览器", "打开网页", "点击", "截图", "登录页"}, []string{"browser_"}},
	{[]string{"知识", "文档", "检索", "资料"}, []string{"knowledge_", "stress_resource_"}},
	{[]string{"需求", "评审", "测试点", "用例"}, []string{"requirement_", "testcase_", "stress_validate_config"}},
	{[]string{"配置", "yaml", "json", "模板"}, []string{"stress_config_schema", "stress_examples", "stress_quick_config"}},
	{[]string{"节点", "集群", "任务"}, []string{"cluster_", "slave_"}},
	{[]string{"技能", "工具", "能力"}, []string{"stress_capabilities", "stress_about", "skill_"}},
}

// Select 按意图与技能裁剪工具子集；返回顺序与 all 保持一致
//
// 当工具总数不超过 limit 时直接返回全部；超过时保留核心工具、意图命中工具、技能工具，
// 再用路由权重补齐到 limit，减少注入模型的 token
//
// [EN] Selects the tool subset for a model call based on intent, skill and routing weights.
func (r *ToolRouter) Select(all []string, query string, skillTools []string, limit int) []string {
	if len(all) == 0 {
		return nil
	}
	if limit <= 0 || len(all) <= limit {
		return append([]string(nil), all...)
	}
	lower := strings.ToLower(query)
	keep := map[string]bool{}
	for _, name := range coreToolNames {
		keep[name] = true
	}
	for _, name := range skillTools {
		keep[name] = true
	}
	matched := false
	for _, rule := range intentTools {
		for _, keyword := range rule.keywords {
			if strings.Contains(lower, strings.ToLower(keyword)) {
				matched = true
				for _, name := range all {
					for _, prefix := range rule.tools {
						if name == prefix || strings.HasPrefix(name, prefix) {
							keep[name] = true
						}
					}
				}
				break
			}
		}
	}
	if !matched && len(skillTools) == 0 {
		// 没有任何意图信号：不做裁剪，保持行为可预期
		return append([]string(nil), all...)
	}
	// 用路由权重补齐：权重高的工具优先进入子集
	weights := map[string]float64{}
	for _, item := range r.Weights() {
		weights[item.Name] = item.Weight
	}
	rest := make([]string, 0, len(all))
	for _, name := range all {
		if !keep[name] {
			rest = append(rest, name)
		}
	}
	sort.SliceStable(rest, func(i, j int) bool {
		if weights[rest[i]] != weights[rest[j]] {
			return weights[rest[i]] > weights[rest[j]]
		}
		return rest[i] < rest[j]
	})
	for _, name := range rest {
		if len(keep) >= limit {
			break
		}
		keep[name] = true
	}
	out := make([]string, 0, limit)
	for _, name := range all {
		if keep[name] {
			out = append(out, name)
		}
	}
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

// HandleToolRouter GET /api/v1/assistant/tool-router 查看统计与权重；DELETE 重置
//
// [EN] Exposes tool routing stats/weights and supports reset.
func (s *Service) HandleToolRouter(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]any{
			"stats":   s.toolRouter.Stats(),
			"weights": s.toolRouter.Weights(),
		})
	case http.MethodDelete:
		s.toolRouter.Reset()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	default:
		w.Header().Set("Allow", "GET, DELETE")
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": fmt.Sprintf("不支持的请求方法: %s", r.Method)})
	}
}
