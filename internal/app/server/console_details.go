/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 00:00:00
 * @FilePath: \go-stress\internal\app\server\console_details.go
 * @Description: 聚合实时视图的请求明细：按任务向各节点扇出查询并拼接分页
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package server

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"time"

	pb "github.com/kamalyes/go-stress/apis"
)

// slaveDetailsFetcher 向单个节点查询一页明细
//
// 抽成函数是为了让扇出与分页拼接能脱离 gRPC 单测
//
// [EN] Fetches one page of request details from a single slave.
type slaveDetailsFetcher func(ctx context.Context, slaveID string, offset, limit int32, status string) (*pb.GetRequestDetailsResponse, error)

// detailSegment 全局分页落到某个节点上的一段
type detailSegment struct {
	index  int // 节点在 slaves 中的下标
	offset int
	limit  int
}

// planDetailSegments 把全局 [offset, offset+limit) 映射到各节点
//
// 各节点的明细按 slaves 顺序首尾相接组成一个虚拟列表：节点 A 的全部明细之后
// 紧跟节点 B 的这样分页是精确的（总数等于各节点之和、翻页不重不漏），
// 每页也只需从命中的一两个节点取恰好 limit 条，而不是把每个节点的前
// offset+limit 条全拉回来再归并
//
// [EN] Maps the global page onto per-slave segments of a virtual list that
// concatenates every slave's details in order.
func planDetailSegments(totals []int, offset, limit int) []detailSegment {
	if limit <= 0 {
		return nil
	}
	if offset < 0 {
		offset = 0
	}
	var segments []detailSegment
	start := 0 // 当前节点在虚拟列表中的起点
	for i, total := range totals {
		if total <= 0 {
			continue
		}
		end := start + total
		if offset < end {
			local := offset - start
			if local < 0 {
				local = 0
			}
			take := total - local
			if take > limit {
				take = limit
			}
			segments = append(segments, detailSegment{index: i, offset: local, limit: take})
			offset += take
			limit -= take
			if limit == 0 {
				break
			}
		}
		start = end
	}
	return segments
}

// detailSlavesForTask 返回仍保留着该任务明细的节点，以及已被后续任务覆盖的节点
//
// 节点只保留最近一次任务的明细（记录里也不带任务 ID，无法按任务过滤）
// 某个节点在本任务之后又参与了别的任务，它手里的明细就属于那个新任务，
// 混进来会把别的任务的请求冒充成本任务的，所以宁可跳过并告知前端
//
// [EN] Returns slaves that still hold this task's details and those whose
// details were overwritten by a later task.
func detailSlavesForTask(task *pb.Task, all []*pb.Task) (kept, overwritten []string) {
	since := taskStartTime(task)
	later := make(map[string]bool)
	for _, other := range all {
		if other == nil || other.Id == task.Id {
			continue
		}
		if !taskStartTime(other).After(since) {
			continue
		}
		for _, id := range other.AssignedSlaves {
			later[id] = true
		}
	}
	for _, id := range task.AssignedSlaves {
		if later[id] {
			overwritten = append(overwritten, id)
			continue
		}
		kept = append(kept, id)
	}
	return kept, overwritten
}

// taskStartTime 任务开始时间，未开始时退回创建时间
func taskStartTime(t *pb.Task) time.Time {
	if t.StartedAt != nil && t.StartedAt.IsValid() {
		return t.StartedAt.AsTime()
	}
	if t.CreatedAt != nil && t.CreatedAt.IsValid() {
		return t.CreatedAt.AsTime()
	}
	return time.Time{}
}

// slaveDetailsResult 一个节点的查询结果
type slaveDetailsResult struct {
	resp *pb.GetRequestDetailsResponse
	err  error
}

// fanOutDetails 并发向 slaves 中的若干节点发起查询
func fanOutDetails(ctx context.Context, fetch slaveDetailsFetcher, slaves []string, calls []detailSegment, status string) []slaveDetailsResult {
	results := make([]slaveDetailsResult, len(calls))
	var wg sync.WaitGroup
	for i, call := range calls {
		wg.Add(1)
		go func(i int, call detailSegment) {
			defer wg.Done()
			resp, err := fetch(ctx, slaves[call.index], int32(call.offset), int32(call.limit), status)
			results[i] = slaveDetailsResult{resp: resp, err: err}
		}(i, call)
	}
	wg.Wait()
	return results
}

// aggregateTaskDetails 汇总一个任务在各节点上的明细，返回与单节点接口同构的响应
//
// 两轮扇出：第一轮每个节点取 1 条拿到总数与计数器，第二轮按 planDetailSegments
// 只向命中的节点取需要的那一段
//
// [EN] Aggregates a task's details across slaves in two fan-out rounds.
func aggregateTaskDetails(ctx context.Context, fetch slaveDetailsFetcher, slaves []string, offset, limit int, status string) map[string]any {
	probes := make([]detailSegment, len(slaves))
	for i := range slaves {
		probes[i] = detailSegment{index: i, offset: 0, limit: 1}
	}
	probeResults := fanOutDetails(ctx, fetch, slaves, probes, status)

	totals := make([]int, len(slaves))
	var total, totalRequests, success, failed, skipped int64
	unavailable := []string{}
	for i, res := range probeResults {
		if res.err != nil || res.resp == nil {
			unavailable = append(unavailable, slaves[i])
			continue
		}
		totals[i] = int(res.resp.Total)
		total += int64(res.resp.Total)
		totalRequests += res.resp.TotalRequests
		success += res.resp.SuccessCount
		failed += res.resp.FailedCount
		skipped += res.resp.SkippedCount
	}

	details := []*pb.RequestDetail{}
	segments := planDetailSegments(totals, offset, limit)
	for i, res := range fanOutDetails(ctx, fetch, slaves, segments, status) {
		slaveID := slaves[segments[i].index]
		if res.err != nil || res.resp == nil {
			unavailable = append(unavailable, slaveID)
			continue
		}
		for _, d := range res.resp.Details {
			// 节点侧不填 slave_id；聚合视图里混着多个节点，必须标明出处
			if d.SlaveId == "" {
				d.SlaveId = slaveID
			}
			details = append(details, d)
		}
	}

	return map[string]any{
		"total":          total,
		"offset":         offset,
		"limit":          limit,
		"details":        details,
		"total_requests": totalRequests,
		"success_count":  success,
		"failed_count":   failed,
		"skipped_count":  skipped,
		"slaves":         slaves,
		"unavailable":    unavailable,
	}
}

// serveTaskDetails 聚合实时视图的明细接口：/api/details?task_id=xxx
//
// [EN] Serves aggregated request details for a distributed task.
func (hs *consoleServer) serveTaskDetails(w http.ResponseWriter, r *http.Request, taskID string, offset, limit int, status string) {
	queue := hs.master.GetTaskQueue()
	task, ok := queue.Get(taskID)
	if !ok {
		http.Error(w, "task "+taskID+" not found", http.StatusNotFound)
		return
	}
	slaves, overwritten := detailSlavesForTask(task, queue.GetAllTasks())

	fetch := func(ctx context.Context, slaveID string, offset, limit int32, status string) (*pb.GetRequestDetailsResponse, error) {
		client, err := hs.master.GetSlaveClient(slaveID)
		if err != nil {
			return nil, err
		}
		return client.GetRequestDetails(ctx, &pb.GetRequestDetailsRequest{
			SlaveId: slaveID,
			Offset:  offset,
			Limit:   limit,
			Status:  status,
		})
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	response := aggregateTaskDetails(ctx, fetch, slaves, offset, limit, status)
	if overwritten == nil {
		overwritten = []string{}
	}
	response["task_id"] = taskID
	response["overwritten"] = overwritten
	json.NewEncoder(w).Encode(response)
}
