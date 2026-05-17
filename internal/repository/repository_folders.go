/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\distributed\master\pg\folders.go
 * @Description: 目录树的读写：建目录、改名、移动、删除与计划计数
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package repository

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"

	"github.com/kamalyes/go-stress/internal/model"
	"github.com/kamalyes/go-stress/pkg/persist"
)

// 目录相关约束
const (
	folderMaxNameChars = 60 // 单段目录名长度上限
	folderMaxLevel     = 8  // 层级上限，避免树深到界面放不下
	folderIDPrefix     = "fd_"
)

// FolderStore 目录仓库
type FolderStore struct {
	repo  *persist.Repository[model.FolderModel]
	plans *persist.Repository[model.PlanModel]
	cases *persist.Repository[model.CaseModel]
}

// NewFolderStore 创建目录仓库
func NewFolderStore(db *DB) *FolderStore {
	return &FolderStore{
		repo:  persist.NewRepository[model.FolderModel](db.DB),
		plans: persist.NewRepository[model.PlanModel](db.DB),
		cases: persist.NewRepository[model.CaseModel](db.DB),
	}
}

// List 返回全部目录，按层级与排序号排列
//
// [EN] Lists all folders ordered by level, sort and name.
func (s *FolderStore) List(ctx context.Context) ([]model.FolderModel, error) {
	folders, err := s.repo.ListAll(ctx, "level ASC, sort ASC, name ASC")
	if err != nil {
		return nil, fmt.Errorf("查询目录失败: %w", err)
	}
	return folders, nil
}

// Exists 目录是否存在
//
// [EN] Reports whether a folder exists.
func (s *FolderStore) Exists(ctx context.Context, id string) (bool, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return false, nil
	}
	exists, err := s.repo.Exists(ctx, persist.Eq("id", id))
	if err != nil {
		return false, fmt.Errorf("查询目录失败: %w", err)
	}
	return exists, nil
}

// PlanCounts 每个目录下直接挂载的计划数
//
// 只统计直接挂载：子目录的计划由前端按树累加，避免每次移动计划都去刷祖先节点
//
// [EN] Counts plans directly attached to each folder (no recursion; the UI aggregates the tree).
func (s *FolderStore) PlanCounts(ctx context.Context) (map[string]int, error) {
	type row struct {
		FolderID string
		Count    int
	}
	var rows []row
	err := s.plans.DB(ctx).
		Model(&model.PlanModel{}).
		Select("folder_id, count(*) AS count").
		Where("folder_id <> ''").
		Group("folder_id").
		Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("统计目录计划数失败: %w", err)
	}
	out := make(map[string]int, len(rows))
	for _, item := range rows {
		out[item.FolderID] = item.Count
	}
	return out, nil
}

// EnsureChild 在指定父目录下按名称查找目录，不存在则创建；用于导入时自动创建并合并目录
func (s *FolderStore) EnsureChild(ctx context.Context, parentID, name string) (*model.FolderModel, error) {
	parentID = strings.TrimSpace(parentID)
	name, err := normalizeFolderName(name)
	if err != nil {
		return nil, err
	}
	folders, err := s.List(ctx)
	if err != nil {
		return nil, err
	}
	for i := range folders {
		item := folders[i]
		sameParent := (item.ParentID == nil && parentID == "") || (item.ParentID != nil && *item.ParentID == parentID)
		if sameParent && strings.EqualFold(strings.TrimSpace(item.Name), name) {
			return &item, nil
		}
	}
	return s.Create(ctx, parentID, name)
}

// Create 在指定父目录下新建目录；parentID 为空表示建在根上
//
// [EN] Creates a folder under parentID, or at root when parentID is empty.
func (s *FolderStore) Create(ctx context.Context, parentID, name string) (*model.FolderModel, error) {
	name, err := normalizeFolderName(name)
	if err != nil {
		return nil, err
	}

	parentID = strings.TrimSpace(parentID)
	path := name
	level := 1
	if parentID != "" {
		parent, err := s.get(ctx, parentID)
		if err != nil {
			return nil, err
		}
		if parent.Level >= folderMaxLevel {
			return nil, fmt.Errorf("目录层级最多 %d 层", folderMaxLevel)
		}
		path = parent.Path + "/" + name
		level = parent.Level + 1
	}

	exists, err := s.repo.Exists(ctx, persist.Eq("path", path))
	if err != nil {
		return nil, fmt.Errorf("查询目录失败: %w", err)
	}
	if exists {
		return nil, fmt.Errorf("同级下已存在目录「%s」", name)
	}

	folder := model.FolderModel{
		ID:    newFolderID(),
		Name:  name,
		Path:  path,
		Level: level,
		Sort:  s.nextSort(ctx, parentID),
	}
	if parentID != "" {
		folder.ParentID = &parentID
	}
	if _, err := s.repo.Create(ctx, &folder); err != nil {
		return nil, fmt.Errorf("创建目录失败: %w", err)
	}
	return &folder, nil
}

// Update 改名或移动目录；name 为空表示只移动，parentID 为 nil 表示不改父级
//
// 改名与移动都会带动整棵子树的 path 与 level，两件事放同一个事务里做，
// 中途失败不会留下「父目录已改、子目录还是旧路径」的脏数据
func (s *FolderStore) Update(ctx context.Context, id string, name string, parentID *string) (*model.FolderModel, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, fmt.Errorf("目录 ID 不能为空")
	}

	var updated model.FolderModel
	err := s.repo.WithTx(ctx, func(ctx context.Context) error {
		node, err := s.get(ctx, id)
		if err != nil {
			return err
		}

		newName := node.Name
		if strings.TrimSpace(name) != "" && strings.TrimSpace(name) != node.Name {
			cleaned, err := normalizeFolderName(name)
			if err != nil {
				return err
			}
			newName = cleaned
		}

		// 改名/移动前先把旧路径与旧层级留好：后面刷子树要按旧前缀算
		oldPath := node.Path
		oldLevel := node.Level

		newParentID := node.ParentID
		newLevel := node.Level
		newParentPath := ""
		if parentID != nil {
			target := strings.TrimSpace(*parentID)
			if target == id {
				return fmt.Errorf("不能把目录移动到自身下")
			}
			if target == "" {
				newParentID = nil
				newLevel = 1
			} else {
				parent, err := s.get(ctx, target)
				if err != nil {
					return err
				}
				if parent.Path == node.Path || strings.HasPrefix(parent.Path, node.Path+"/") {
					return fmt.Errorf("不能把目录移动到自己的子目录下")
				}
				newParentID = &target
				newLevel = parent.Level + 1
				newParentPath = parent.Path
			}
		} else if newParentID != nil {
			parent, err := s.get(ctx, *newParentID)
			if err != nil {
				return fmt.Errorf("查询父目录失败: %w", err)
			}
			newParentPath = parent.Path
		}

		newPath := newName
		if newParentID != nil {
			newPath = newParentPath + "/" + newName
		}

		if newPath != node.Path {
			conflict, err := s.repo.Exists(ctx, persist.Eq("path", newPath), persist.Ne("id", id))
			if err != nil {
				return fmt.Errorf("查询目录失败: %w", err)
			}
			if conflict {
				return fmt.Errorf("同级下已存在目录「%s」", newName)
			}
		}

		node.Name = newName
		node.Path = newPath
		node.ParentID = newParentID
		node.Level = newLevel
		if _, err := s.repo.UpdateWhere(ctx, map[string]any{
			"name":       node.Name,
			"path":       node.Path,
			"parent_id":  node.ParentID,
			"level":      node.Level,
			"updated_at": gorm.Expr("now()"),
		}, persist.Eq("id", id)); err != nil {
			return fmt.Errorf("更新目录失败: %w", err)
		}

		// 子树跟着改：path 换前缀，level 平移层级差
		// 用 left/char_length 而不是 LIKE：目录名里可能有 % 或 _，LIKE 会当通配符；
		// 长度也交给数据库按字符算，避免中文目录名在 Go 里按字节数切片
		oldPrefix := oldPath + "/"
		if err := s.repo.DB(ctx).Exec(
			`UPDATE ops.folders
			    SET path = ? || '/' || substring(path from char_length(?) + 1),
			        level = level + ?,
			        updated_at = now()
			  WHERE left(path, char_length(?)) = ? AND id <> ?`,
			newPath, oldPrefix, newLevel-oldLevel, oldPrefix, oldPrefix, id,
		).Error; err != nil {
			return fmt.Errorf("更新子目录失败: %w", err)
		}

		row, err := s.repo.Take(ctx, persist.Eq("id", id))
		if err != nil {
			return fmt.Errorf("查询目录失败: %w", err)
		}
		updated = *row
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

// Delete 删除目录：只允许删空目录
//
// 自动把子目录和计划一起删掉在控制台里太危险（一次误点丢一堆计划），
// 所以这里要求先清空；前端会提示还有多少内容没搬走
//
// [EN] Deletes an empty folder; children, plans and cases must be moved out first.
func (s *FolderStore) Delete(ctx context.Context, id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return fmt.Errorf("目录 ID 不能为空")
	}

	return s.repo.WithTx(ctx, func(ctx context.Context) error {
		if _, err := s.get(ctx, id); err != nil {
			return err
		}

		children, err := s.repo.CountWhere(ctx, persist.Eq("parent_id", id))
		if err != nil {
			return fmt.Errorf("查询子目录失败: %w", err)
		}
		if children > 0 {
			return fmt.Errorf("目录下还有 %d 个子目录，先删空再试", children)
		}

		plans, err := s.plans.CountWhere(ctx, persist.Eq("folder_id", id))
		if err != nil {
			return fmt.Errorf("查询目录下的计划失败: %w", err)
		}
		if plans > 0 {
			return fmt.Errorf("目录下还有 %d 个计划，先把计划移到其他目录", plans)
		}

		// 用例与计划共用目录树，删目录前两边的引用都要清空
		cases, err := s.cases.CountWhere(ctx, persist.Eq("folder_id", id))
		if err != nil {
			return fmt.Errorf("查询目录下的用例失败: %w", err)
		}
		if cases > 0 {
			return fmt.Errorf("目录下还有 %d 个用例，先把用例移到其他目录", cases)
		}

		if _, err := s.repo.DeleteWhere(ctx, persist.Eq("id", id)); err != nil {
			return fmt.Errorf("删除目录失败: %w", err)
		}
		return nil
	})
}

// get 查询单个目录
//
// [EN] Loads one folder, mapping not-found to a domain error.
func (s *FolderStore) get(ctx context.Context, id string) (*model.FolderModel, error) {
	folder, err := s.repo.Take(ctx, persist.Eq("id", id))
	if err != nil {
		if persist.IsNotFound(err) {
			return nil, fmt.Errorf("目录不存在: %s", id)
		}
		return nil, fmt.Errorf("查询目录失败: %w", err)
	}
	return folder, nil
}

// nextSort 同级目录的排序号：取当前最大值 +1
//
// [EN] Computes the next sort order among sibling folders.
func (s *FolderStore) nextSort(ctx context.Context, parentID string) int {
	var maxSort *int
	query := s.repo.DB(ctx).Model(&model.FolderModel{}).Select("max(sort)")
	if parentID == "" {
		query = query.Where("parent_id IS NULL")
	} else {
		query = query.Where("parent_id = ?", parentID)
	}
	if err := query.Scan(&maxSort).Error; err != nil || maxSort == nil {
		return 0
	}
	return *maxSort + 1
}

// normalizeFolderName 校验目录名
func normalizeFolderName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", fmt.Errorf("目录名称不能为空")
	}
	if strings.ContainsAny(name, "/\\") {
		return "", fmt.Errorf("目录名称不能包含斜杠")
	}
	if utf8.RuneCountInString(name) > folderMaxNameChars {
		return "", fmt.Errorf("目录名称最多 %d 个字符", folderMaxNameChars)
	}
	return name, nil
}

// newFolderID 目录 ID：前缀 + 随机串，便于日志里一眼认出是目录
func newFolderID() string {
	buf := make([]byte, 6)
	if _, err := rand.Read(buf); err != nil {
		return folderIDPrefix + strconv.FormatInt(time.Now().UnixNano(), 36)
	}
	return folderIDPrefix + hex.EncodeToString(buf)
}
