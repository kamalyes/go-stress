/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 00:16:22
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 03:00:17
 * @FilePath: \go-stress\internal\assistant\memory\persist.go
 * @Description: 记忆的落盘、加载、隔离与淘汰
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package memory

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// scheduleFlushLocked 合并短时间内的多次召回，只排一个延迟落盘任务
func (s *Store) scheduleFlushLocked() {
	if s.flushScheduled {
		return
	}
	s.flushScheduled = true
	time.AfterFunc(hitsFlushDelay, s.Flush)
}

// snapshot 取一份条目副本；未加载时补一次加载，调用方不必关心加载状态
func (s *Store) snapshot() []Memory {
	s.mu.RLock()
	if s.loaded {
		out := make([]Memory, len(s.items))
		copy(out, s.items)
		s.mu.RUnlock()
		return out
	}
	s.mu.RUnlock()

	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	out := make([]Memory, len(s.items))
	copy(out, s.items)
	return out
}

// loadLocked 首次访问时从磁盘加载
func (s *Store) loadLocked() {
	if s.loaded {
		return
	}
	s.loaded = true
	s.loadScopeHintsLocked()

	path := filepath.Join(s.dir, fileName)
	data, err := os.ReadFile(path)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			s.loadErr = err.Error()
		}
		return
	}

	var records []persistedMemory
	if err := json.Unmarshal(data, &records); err != nil {
		// 文件损坏：先留副本再以空集启动，避免下一次写入把原数据彻底覆盖
		s.quarantineLocked(path, err)
		return
	}

	vectors := s.loadVectorsLocked()
	s.items = make([]Memory, 0, len(records))
	for _, record := range records {
		item := Memory{
			ID:        record.ID,
			Kind:      record.Kind,
			Text:      record.Text,
			Scope:     normalizeScope(record.Scope),
			Source:    record.Source,
			Hits:      record.Hits,
			Trigger:   record.Trigger,
			Rule:      record.Rule,
			Evidence:  record.Evidence,
			Verified:  record.Verified,
			ExpiresAt: record.ExpiresAt,
			Status:    normalizeStatus(record.Status),
			CreatedAt: record.CreatedAt,
			UpdatedAt: record.UpdatedAt,
			Vector:    record.Vector,
		}
		if vector, ok := vectors[item.ID]; ok && len(vector) > 0 {
			item.Vector = vector
		} else if len(record.Vector) > 0 {
			// 老文件内联向量：下次保存时迁到 vectors.json
			s.vectorsDirty = true
		}
		s.items = append(s.items, item)
	}
}

// loadVectorsLocked 读向量文件；缺失或损坏都按「没有向量」处理，自动退化为关键词召回
func (s *Store) loadVectorsLocked() map[string][]float32 {
	data, err := os.ReadFile(filepath.Join(s.dir, vectorFileName))
	if err != nil {
		return nil
	}
	var vectors map[string][]float32
	if err := json.Unmarshal(data, &vectors); err != nil {
		return nil
	}
	return vectors
}

// quarantineLocked 备份损坏的记忆文件，并把原因记到 loadErr 里
func (s *Store) quarantineLocked(path string, cause error) {
	backup := fmt.Sprintf("%s.corrupt-%d", path, time.Now().Unix())
	if err := os.Rename(path, backup); err != nil {
		s.loadErr = fmt.Sprintf("记忆文件损坏且备份失败: %v", cause)
		return
	}
	s.loadErr = fmt.Sprintf("记忆文件损坏，已备份到 %s: %v", filepath.Base(backup), cause)
}

// saveLocked 原子写入：元数据每次必写，向量只在有变更时重写
func (s *Store) saveLocked() error {
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return fmt.Errorf("创建记忆目录失败: %w", err)
	}
	if err := s.saveMetaLocked(); err != nil {
		return err
	}
	if s.vectorsDirty {
		if err := s.saveVectorsLocked(); err != nil {
			return err
		}
		s.vectorsDirty = false
	}
	s.dirty = false
	return nil
}

// saveMetaLocked 写元数据文件（不含向量）
func (s *Store) saveMetaLocked() error {
	records := make([]persistedMemory, 0, len(s.items))
	for i := range s.items {
		item := &s.items[i]
		records = append(records, persistedMemory{
			ID:        item.ID,
			Kind:      item.Kind,
			Text:      item.Text,
			Scope:     item.Scope,
			Source:    item.Source,
			Hits:      item.Hits,
			Trigger:   item.Trigger,
			Rule:      item.Rule,
			Evidence:  item.Evidence,
			Verified:  item.Verified,
			ExpiresAt: item.ExpiresAt,
			Status:    item.Status,
			CreatedAt: item.CreatedAt,
			UpdatedAt: item.UpdatedAt,
		})
	}
	data, err := json.MarshalIndent(records, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化记忆失败: %w", err)
	}
	if err := writeAtomicFile(filepath.Join(s.dir, fileName), data); err != nil {
		return fmt.Errorf("保存记忆失败: %w", err)
	}
	return nil
}

// saveVectorsLocked 写向量文件；用紧凑 JSON，缩进只会白白放大体积
func (s *Store) saveVectorsLocked() error {
	vectors := make(map[string][]float32, len(s.items))
	for i := range s.items {
		if len(s.items[i].Vector) > 0 {
			vectors[s.items[i].ID] = s.items[i].Vector
		}
	}
	data, err := json.Marshal(vectors)
	if err != nil {
		return fmt.Errorf("序列化记忆向量失败: %w", err)
	}
	if err := writeAtomicFile(filepath.Join(s.dir, vectorFileName), data); err != nil {
		return fmt.Errorf("保存记忆向量失败: %w", err)
	}
	return nil
}

// writeAtomicFile 先写临时文件再 rename，避免进程中断留下半截文件
func writeAtomicFile(path string, data []byte) error {
	temp := path + ".tmp"
	if err := os.WriteFile(temp, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(temp, path); err != nil {
		_ = os.Remove(temp)
		return err
	}
	return nil
}

// evictLocked 超上限时淘汰：新写入的先保护，其余按命中次数与时间排序
func (s *Store) evictLocked() {
	limit := s.maxItems
	if limit <= 0 {
		limit = maxMemories
	}
	if len(s.items) <= limit {
		return
	}

	now := time.Now()
	fresh := make([]Memory, 0, len(s.items))
	stale := make([]Memory, 0, len(s.items))
	for _, item := range s.items {
		if now.Sub(item.UpdatedAt) < evictGrace {
			fresh = append(fresh, item)
			continue
		}
		stale = append(stale, item)
	}
	sortByValue(fresh)
	sortByValue(stale)

	if len(fresh) >= limit {
		s.items = fresh[:limit]
		return
	}
	keep := limit - len(fresh)
	if keep > len(stale) {
		keep = len(stale)
	}
	s.items = append(fresh, stale[:keep]...)
}

// sortByValue 命中次数高的、更新近的排在前面
func sortByValue(items []Memory) {
	sort.Slice(items, func(i, j int) bool {
		if items[i].Hits != items[j].Hits {
			return items[i].Hits > items[j].Hits
		}
		return items[i].UpdatedAt.After(items[j].UpdatedAt)
	})
}
