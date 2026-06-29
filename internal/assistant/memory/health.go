/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 05:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 05:00:00
 * @FilePath: \go-stress\internal\assistant\memory\health.go
 * @Description: 记忆体检：过期、重复、冲突与未验证条目的统一盘点与清理
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package memory

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// staleAfter 多久没被召回、且从未命中过，视为陈旧记忆
const staleAfter = 90 * 24 * time.Hour

// HealthIssue 体检发现的一条问题：类型 + 涉及条目 + 说明
type HealthIssue struct {
	Type      string   `json:"type"`
	MemoryIDs []string `json:"memory_ids"`
	Detail    string   `json:"detail"`
}

// HealthReport 记忆质量体检报告：看板与清理入口都基于它
type HealthReport struct {
	CheckedAt  time.Time      `json:"checked_at"`
	Total      int            `json:"total"`
	Active     int            `json:"active"`
	Pending    int            `json:"pending"`
	Expired    int            `json:"expired"`
	Superseded int            `json:"superseded"`
	Unverified int            `json:"unverified"`
	Duplicates int            `json:"duplicates"`
	Conflicts  int            `json:"conflicts"`
	Stale      int            `json:"stale"`
	ByScope    map[string]int `json:"by_scope"`
	ByKind     map[string]int `json:"by_kind"`
	ByStatus   map[string]int `json:"by_status"`
	Issues     []HealthIssue  `json:"issues,omitempty"`
	Healthy    bool           `json:"healthy"`
}

// CleanupResult 清理结果：标记过期 + 合并重复后的数量变化
type CleanupResult struct {
	ExpiredMarked     int      `json:"expired_marked"`
	DuplicatesRemoved int      `json:"duplicates_removed"`
	Remaining         int      `json:"remaining"`
	Details           []string `json:"details,omitempty"`
}

// needsVerification 带规则或偏好的条目才要求验证：普通事实不强制
func (m *Memory) needsVerification() bool {
	if strings.TrimSpace(m.Rule) != "" {
		return true
	}
	return m.Kind == KindPreference || m.Kind == KindExperience || m.Kind == KindReflection
}

// Health 盘点记忆质量：过期 / 重复 / 同触发条件冲突 / 未验证 / 陈旧
func (s *Store) Health() HealthReport {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()

	now := time.Now()
	report := HealthReport{
		CheckedAt: now,
		ByScope:   make(map[string]int, 4),
		ByKind:    make(map[string]int, 5),
		ByStatus:  make(map[string]int, 4),
	}

	active := make([]int, 0, len(s.items))
	expiredIDs := make([]string, 0, 4)
	unverifiedIDs := make([]string, 0, 4)
	for i := range s.items {
		item := &s.items[i]
		report.Total++
		report.ByScope[string(normalizeScope(item.Scope))]++
		report.ByKind[string(item.Kind)]++

		status := normalizeStatus(item.Status)
		if item.expired(now) {
			status = StatusExpired
		}
		report.ByStatus[string(status)]++
		switch status {
		case StatusExpired:
			report.Expired++
			expiredIDs = append(expiredIDs, item.ID)
		case StatusPending:
			report.Pending++
		case StatusSuperseded:
			report.Superseded++
		default:
			report.Active++
			active = append(active, i)
			if item.needsVerification() && !item.Verified {
				report.Unverified++
				unverifiedIDs = append(unverifiedIDs, item.ID)
			}
			if item.Hits == 0 && now.Sub(item.UpdatedAt) > staleAfter {
				report.Stale++
			}
		}
	}

	if len(expiredIDs) > 0 {
		report.Issues = append(report.Issues, HealthIssue{
			Type: "expired", MemoryIDs: expiredIDs,
			Detail: fmt.Sprintf("%d 条记忆已过期，不再参与召回", len(expiredIDs)),
		})
	}

	// 冲突：同一个触发条件对应不同规则，说明前后说法矛盾，交给人工决定保留哪条
	conflictBuckets := make(map[string][]int, 4)
	for _, index := range active {
		item := &s.items[index]
		trigger := strings.ToLower(strings.TrimSpace(item.Trigger))
		if trigger == "" || strings.TrimSpace(item.Rule) == "" {
			continue
		}
		conflictBuckets[trigger] = append(conflictBuckets[trigger], index)
	}
	conflictKeys := make([]string, 0, len(conflictBuckets))
	for key := range conflictBuckets {
		conflictKeys = append(conflictKeys, key)
	}
	sort.Strings(conflictKeys)
	for _, trigger := range conflictKeys {
		indexes := conflictBuckets[trigger]
		if len(indexes) < 2 {
			continue
		}
		rules := make(map[string]bool, len(indexes))
		ids := make([]string, 0, len(indexes))
		for _, index := range indexes {
			rules[strings.TrimSpace(s.items[index].Rule)] = true
			ids = append(ids, s.items[index].ID)
		}
		if len(rules) < 2 {
			continue
		}
		report.Conflicts++
		report.Issues = append(report.Issues, HealthIssue{
			Type: "conflict", MemoryIDs: ids,
			Detail: fmt.Sprintf("触发条件「%s」有 %d 条不同规则，请确认保留哪条", trigger, len(rules)),
		})
	}

	// 重复：同文本完全一致，或同类且分词高度重合
	duplicateGroups := make(map[string][]int, 4)
	exact := make(map[string]int, len(active))
	for _, index := range active {
		item := &s.items[index]
		key := string(item.Kind) + "|" + strings.ToLower(strings.TrimSpace(item.Text))
		if first, ok := exact[key]; ok {
			duplicateGroups[fmt.Sprintf("exact-%d", first)] = []int{first, index}
			continue
		}
		exact[key] = index
	}
	// 近似重复：只在候选量不大时做两两比较，避免 2000 条全量对比拖慢接口
	if len(active) <= 600 {
		for i := 0; i < len(active); i++ {
			for j := i + 1; j < len(active); j++ {
				left, right := &s.items[active[i]], &s.items[active[j]]
				if left.Kind != right.Kind || left.Text == right.Text {
					continue
				}
				if similarity(left.tokenSet(), right.tokenSet()) < nearDuplicateScore {
					continue
				}
				duplicateGroups[fmt.Sprintf("near-%s", left.ID)] = []int{active[i], active[j]}
			}
		}
	}
	dupKeys := make([]string, 0, len(duplicateGroups))
	for key := range duplicateGroups {
		dupKeys = append(dupKeys, key)
	}
	sort.Strings(dupKeys)
	for _, key := range dupKeys {
		indexes := duplicateGroups[key]
		ids := make([]string, 0, len(indexes))
		for _, index := range indexes {
			ids = append(ids, s.items[index].ID)
		}
		report.Duplicates++
		report.Issues = append(report.Issues, HealthIssue{
			Type: "duplicate", MemoryIDs: ids,
			Detail: fmt.Sprintf("%d 条记忆表述重复：%s", len(indexes), firstRunesOf(s.items[indexes[0]].Text, 30)),
		})
	}

	if len(unverifiedIDs) > 0 {
		report.Issues = append(report.Issues, HealthIssue{
			Type: "unverified", MemoryIDs: unverifiedIDs,
			Detail: fmt.Sprintf("%d 条规则/经验尚未标注验证证据", len(unverifiedIDs)),
		})
	}
	if report.Stale > 0 {
		report.Issues = append(report.Issues, HealthIssue{
			Type: "stale", Detail: fmt.Sprintf("%d 条记忆超过 90 天未被召回", report.Stale),
		})
	}
	// 未验证只是提醒，不影响整体健康判定
	report.Healthy = report.Expired == 0 && report.Duplicates == 0 && report.Conflicts == 0
	return report
}

// Cleanup 清理可自动处理的脏数据：标记过期、合并重复；冲突保留交给人工
func (s *Store) Cleanup() CleanupResult {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()

	now := time.Now()
	result := CleanupResult{}

	// 第一步：把到期未标记的记忆改成 expired
	for i := range s.items {
		item := &s.items[i]
		if item.Status == StatusExpired {
			continue
		}
		if item.ExpiresAt != nil && !item.ExpiresAt.IsZero() && item.ExpiresAt.Before(now) {
			item.Status = StatusExpired
			result.ExpiredMarked++
			result.Details = append(result.Details, "过期: "+firstRunesOf(item.Text, 30))
		}
	}

	// 第二步：合并重复（含近似重复），保留命中高、更新近的那条
	removed := make(map[int]bool, 4)
	for i := 0; i < len(s.items); i++ {
		if removed[i] {
			continue
		}
		keep := &s.items[i]
		if !keep.recallable(now) {
			continue
		}
		for j := i + 1; j < len(s.items); j++ {
			if removed[j] {
				continue
			}
			other := &s.items[j]
			if !other.recallable(now) || keep.Kind != other.Kind {
				continue
			}
			duplicate := keep.Text == other.Text
			if !duplicate {
				duplicate = similarity(keep.tokenSet(), other.tokenSet()) >= nearDuplicateScore
			}
			if !duplicate {
				continue
			}
			// 优先保留更完整、命中更高、更新近的表述
			if preferMemory(other, keep) {
				mergeMemoryFields(other, *keep)
				*keep = *other
			} else {
				mergeMemoryFields(keep, *other)
			}
			removed[j] = true
			result.DuplicatesRemoved++
			result.Details = append(result.Details, "去重: "+firstRunesOf(keep.Text, 30))
		}
	}
	if len(removed) > 0 {
		kept := make([]Memory, 0, len(s.items)-len(removed))
		for i := range s.items {
			if removed[i] {
				continue
			}
			kept = append(kept, s.items[i])
		}
		s.items = kept
		if len(s.items) > 0 {
			s.vectorsDirty = true
		}
	}

	if result.ExpiredMarked > 0 || result.DuplicatesRemoved > 0 {
		if err := s.saveLocked(); err != nil {
			result.Details = append(result.Details, "保存失败: "+err.Error())
		}
	}
	result.Remaining = len(s.items)
	return result
}

// preferMemory 判断重复组里该保留哪条：表述更完整优先，其次命中更多、更新更近
func preferMemory(candidate, current *Memory) bool {
	candidateRunes := len([]rune(candidate.Text))
	currentRunes := len([]rune(current.Text))
	if candidateRunes != currentRunes {
		return candidateRunes > currentRunes
	}
	if candidate.Hits != current.Hits {
		return candidate.Hits > current.Hits
	}
	return candidate.UpdatedAt.After(current.UpdatedAt)
}

// firstRunesOf 取前 n 个字符用于摘要展示
func firstRunesOf(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit]) + "…"
}
