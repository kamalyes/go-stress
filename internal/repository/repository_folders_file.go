/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\repository\repository_folders_file.go
 * @Description: 本地文件模式的目录树：单机 / 演示环境无需 PostgreSQL 也能维护目录
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/kamalyes/go-stress/internal/model"
)

// FolderRepository 目录仓库统一接口：PostgreSQL 与本地文件模式共用
type FolderRepository interface {
	List(ctx context.Context) ([]model.FolderModel, error)
	Exists(ctx context.Context, id string) (bool, error)
	PlanCounts(ctx context.Context) (map[string]int, error)
	EnsureChild(ctx context.Context, parentID, name string) (*model.FolderModel, error)
	Create(ctx context.Context, parentID, name string) (*model.FolderModel, error)
	Update(ctx context.Context, id, name string, parentID *string) (*model.FolderModel, error)
	Delete(ctx context.Context, id string) error
}

// FolderCountsProvider 由计划库提供每个目录直接挂载的计划数
type FolderCountsProvider func(ctx context.Context) (map[string]int, error)

// FolderReferenceCounter 统计目录下的计划数与用例数，删除前校验用
type FolderReferenceCounter func(ctx context.Context, folderID string) (plans int, cases int, err error)

// folderDocument 本地文件里保存的目录清单
type folderDocument struct {
	Folders []model.FolderModel `json:"folders"`
}

// FileFolderStore 本地文件目录仓库：整份 JSON 落盘，读写走互斥锁
type FileFolderStore struct {
	doc        Document
	mu         sync.Mutex
	loaded     bool
	items      []model.FolderModel
	planCounts FolderCountsProvider
	refCounter FolderReferenceCounter
}

// NewFileFolderStore 创建本地文件目录仓库
func NewFileFolderStore(doc Document) *FileFolderStore {
	if doc == nil {
		doc = NewFileDocument("")
	}
	return &FileFolderStore{doc: doc}
}

// SetPlanCountsProvider 注入计划数来源（计划库装配好后调用）
func (s *FileFolderStore) SetPlanCountsProvider(fn FolderCountsProvider) {
	s.mu.Lock()
	s.planCounts = fn
	s.mu.Unlock()
}

// SetReferenceCounter 注入删除前的计划/用例引用统计
func (s *FileFolderStore) SetReferenceCounter(fn FolderReferenceCounter) {
	s.mu.Lock()
	s.refCounter = fn
	s.mu.Unlock()
}

// Location 存储位置，展示在控制台
func (s *FileFolderStore) Location() string { return s.doc.Location() }

// List 返回全部目录，按层级、排序号与名称排列
func (s *FileFolderStore) List(ctx context.Context) ([]model.FolderModel, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.loadLocked(ctx); err != nil {
		return nil, err
	}
	out := make([]model.FolderModel, len(s.items))
	for i := range s.items {
		out[i] = cloneFolder(s.items[i])
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Level != out[j].Level {
			return out[i].Level < out[j].Level
		}
		if out[i].Sort != out[j].Sort {
			return out[i].Sort < out[j].Sort
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

// Exists 目录是否存在
func (s *FileFolderStore) Exists(ctx context.Context, id string) (bool, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return false, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.loadLocked(ctx); err != nil {
		return false, err
	}
	return s.indexOfLocked(id) >= 0, nil
}

// PlanCounts 每个目录下直接挂载的计划数
func (s *FileFolderStore) PlanCounts(ctx context.Context) (map[string]int, error) {
	s.mu.Lock()
	provider := s.planCounts
	s.mu.Unlock()
	if provider == nil {
		return map[string]int{}, nil
	}
	return provider(ctx)
}

// EnsureChild 在指定父目录下按名称查找目录，不存在则创建；用于导入时自动创建并合并目录
func (s *FileFolderStore) EnsureChild(ctx context.Context, parentID, name string) (*model.FolderModel, error) {
	parentID = strings.TrimSpace(parentID)
	cleaned, err := normalizeFolderName(name)
	if err != nil {
		return nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.loadLocked(ctx); err != nil {
		return nil, err
	}
	for i := range s.items {
		item := s.items[i]
		sameParent := (item.ParentID == nil && parentID == "") || (item.ParentID != nil && *item.ParentID == parentID)
		if sameParent && strings.EqualFold(strings.TrimSpace(item.Name), cleaned) {
			out := cloneFolder(item)
			return &out, nil
		}
	}
	return s.createLocked(ctx, parentID, cleaned)
}

// Create 在指定父目录下新建目录；parentID 为空表示建在根上
func (s *FileFolderStore) Create(ctx context.Context, parentID, name string) (*model.FolderModel, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.loadLocked(ctx); err != nil {
		return nil, err
	}
	return s.createLocked(ctx, strings.TrimSpace(parentID), name)
}

func (s *FileFolderStore) createLocked(ctx context.Context, parentID, name string) (*model.FolderModel, error) {
	cleaned, err := normalizeFolderName(name)
	if err != nil {
		return nil, err
	}

	path := cleaned
	level := 1
	if parentID != "" {
		idx := s.indexOfLocked(parentID)
		if idx < 0 {
			return nil, fmt.Errorf("目录不存在: %s", parentID)
		}
		parent := s.items[idx]
		if parent.Level >= folderMaxLevel {
			return nil, fmt.Errorf("目录层级最多 %d 层", folderMaxLevel)
		}
		path = parent.Path + "/" + cleaned
		level = parent.Level + 1
	}
	for i := range s.items {
		if s.items[i].Path == path {
			return nil, fmt.Errorf("同级下已存在目录「%s」", cleaned)
		}
	}

	now := time.Now()
	folder := model.FolderModel{
		ID:    newFolderID(),
		Name:  cleaned,
		Path:  path,
		Level: level,
		Sort:  s.nextSortLocked(parentID),
	}
	if parentID != "" {
		parent := parentID
		folder.ParentID = &parent
	}
	folder.CreatedAt = now
	folder.UpdatedAt = now

	backup := s.cloneItemsLocked()
	s.items = append(s.items, folder)
	if err := s.saveLocked(ctx); err != nil {
		s.items = backup
		return nil, err
	}
	out := cloneFolder(folder)
	return &out, nil
}

// Update 改名或移动目录；name 为空表示只移动，parentID 为 nil 表示不改父级
func (s *FileFolderStore) Update(ctx context.Context, id string, name string, parentID *string) (*model.FolderModel, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, fmt.Errorf("目录 ID 不能为空")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.loadLocked(ctx); err != nil {
		return nil, err
	}
	idx := s.indexOfLocked(id)
	if idx < 0 {
		return nil, fmt.Errorf("目录不存在: %s", id)
	}

	node := s.items[idx]
	newName := node.Name
	if strings.TrimSpace(name) != "" && strings.TrimSpace(name) != node.Name {
		cleaned, err := normalizeFolderName(name)
		if err != nil {
			return nil, err
		}
		newName = cleaned
	}

	oldPath := node.Path
	oldLevel := node.Level

	newParentID := node.ParentID
	newLevel := node.Level
	newParentPath := ""
	if parentID != nil {
		target := strings.TrimSpace(*parentID)
		if target == id {
			return nil, fmt.Errorf("不能把目录移动到自身下")
		}
		if target == "" {
			newParentID = nil
			newLevel = 1
		} else {
			pidx := s.indexOfLocked(target)
			if pidx < 0 {
				return nil, fmt.Errorf("查询父目录失败: 目录不存在: %s", target)
			}
			parent := s.items[pidx]
			if parent.Path == node.Path || strings.HasPrefix(parent.Path, node.Path+"/") {
				return nil, fmt.Errorf("不能把目录移动到自己的子目录下")
			}
			parentRef := target
			newParentID = &parentRef
			newLevel = parent.Level + 1
			newParentPath = parent.Path
		}
	} else if newParentID != nil {
		pidx := s.indexOfLocked(*newParentID)
		if pidx < 0 {
			return nil, fmt.Errorf("查询父目录失败: 目录不存在: %s", *newParentID)
		}
		newParentPath = s.items[pidx].Path
	}

	newPath := newName
	if newParentID != nil {
		newPath = newParentPath + "/" + newName
	}
	if newPath != node.Path {
		for i := range s.items {
			if s.items[i].ID != id && s.items[i].Path == newPath {
				return nil, fmt.Errorf("同级下已存在目录「%s」", newName)
			}
		}
	}

	backup := s.cloneItemsLocked()
	now := time.Now()
	node.Name = newName
	node.Path = newPath
	node.ParentID = newParentID
	node.Level = newLevel
	node.UpdatedAt = now
	s.items[idx] = node

	// 子树跟着改：path 换前缀，level 平移层级差
	oldPrefix := oldPath + "/"
	delta := newLevel - oldLevel
	for i := range s.items {
		if s.items[i].ID == id || !strings.HasPrefix(s.items[i].Path, oldPrefix) {
			continue
		}
		s.items[i].Path = newPath + strings.TrimPrefix(s.items[i].Path, oldPath)
		s.items[i].Level += delta
		s.items[i].UpdatedAt = now
	}

	if err := s.saveLocked(ctx); err != nil {
		s.items = backup
		return nil, err
	}
	out := cloneFolder(s.items[idx])
	return &out, nil
}

// Delete 删除目录：只允许删空目录
func (s *FileFolderStore) Delete(ctx context.Context, id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return fmt.Errorf("目录 ID 不能为空")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.loadLocked(ctx); err != nil {
		return err
	}
	idx := s.indexOfLocked(id)
	if idx < 0 {
		return fmt.Errorf("目录不存在: %s", id)
	}

	children := 0
	for i := range s.items {
		if s.items[i].ParentID != nil && *s.items[i].ParentID == id {
			children++
		}
	}
	if children > 0 {
		return fmt.Errorf("目录下还有 %d 个子目录，先删空再试", children)
	}

	if s.refCounter != nil {
		plans, cases, err := s.refCounter(ctx, id)
		if err != nil {
			return fmt.Errorf("查询目录引用失败: %w", err)
		}
		if plans > 0 {
			return fmt.Errorf("目录下还有 %d 个计划，先把计划移到其他目录", plans)
		}
		if cases > 0 {
			return fmt.Errorf("目录下还有 %d 个用例，先把用例移到其他目录", cases)
		}
	}

	backup := s.cloneItemsLocked()
	s.items = append(s.items[:idx], s.items[idx+1:]...)
	if err := s.saveLocked(ctx); err != nil {
		s.items = backup
		return err
	}
	return nil
}

func (s *FileFolderStore) loadLocked(ctx context.Context) error {
	if s.loaded {
		return nil
	}
	payload, err := s.doc.Load(ctx)
	if err != nil {
		return err
	}
	if strings.TrimSpace(payload) != "" {
		var doc folderDocument
		if err := json.Unmarshal([]byte(payload), &doc); err != nil {
			return fmt.Errorf("解析目录文件失败: %w", err)
		}
		s.items = doc.Folders
	}
	s.loaded = true
	return nil
}

func (s *FileFolderStore) saveLocked(ctx context.Context) error {
	payload, err := json.MarshalIndent(folderDocument{Folders: s.items}, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化目录失败: %w", err)
	}
	return s.doc.Save(ctx, string(payload))
}

func (s *FileFolderStore) indexOfLocked(id string) int {
	for i := range s.items {
		if s.items[i].ID == id {
			return i
		}
	}
	return -1
}

func (s *FileFolderStore) nextSortLocked(parentID string) int {
	maxSort := -1
	for i := range s.items {
		item := s.items[i]
		sameParent := (item.ParentID == nil && parentID == "") || (item.ParentID != nil && *item.ParentID == parentID)
		if sameParent && item.Sort > maxSort {
			maxSort = item.Sort
		}
	}
	return maxSort + 1
}

func (s *FileFolderStore) cloneItemsLocked() []model.FolderModel {
	out := make([]model.FolderModel, len(s.items))
	for i := range s.items {
		out[i] = cloneFolder(s.items[i])
	}
	return out
}

func cloneFolder(in model.FolderModel) model.FolderModel {
	out := in
	if in.ParentID != nil {
		parent := *in.ParentID
		out.ParentID = &parent
	}
	return out
}
