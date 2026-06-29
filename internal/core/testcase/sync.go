/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\core\testcase\sync.go
 * @Description: 用例内接口与接口定义的差异预览与同步
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package testcase

import (
	"encoding/json"
	"fmt"
	"strings"

	consolepb "github.com/kamalyes/go-stress/apis/console"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/internal/core/apidef"
	"github.com/kamalyes/go-stress/internal/model"
	"gopkg.in/yaml.v3"
)

// PreviewSyncAPI 预览用例内指定接口与定义当前版本的差异（不改数据）
//
// [EN] Previews the diff between a case API and its current definition without writing.
func (s *Store) PreviewSyncAPI(req *consolepb.PreviewCaseSyncRequest, defs *apidef.APIDefStore) (*consolepb.PreviewCaseSyncResponse, error) {
	id := req.GetCaseId()
	c, ok := s.Get(id)
	if !ok {
		return nil, fmt.Errorf("用例不存在: %s", id)
	}
	content, err := s.Content(id)
	if err != nil {
		return nil, err
	}
	_, defName, defVersion, diff, err := syncCaseAPIFromDef(c, content, req.GetApi(), defs)
	if err != nil {
		return nil, err
	}
	return &consolepb.PreviewCaseSyncResponse{
		Diff:              diff,
		Api:               strings.TrimSpace(req.GetApi()),
		DefinitionName:    defName,
		DefinitionVersion: int32(defVersion),
	}, nil
}

// SyncAPI 把用例内指定接口同步为定义当前版本，并生成一个新版本
//
// 只覆盖定义管理的字段，用例自己的编排字段保持不变。
//
// [EN] Syncs the named case API to the current definition version and creates a new revision.
// [EN] Orchestration fields owned by the case stay intact.
func (s *Store) SyncAPI(req *consolepb.SyncCaseAPIRequest, defs *apidef.APIDefStore) (*consolepb.SyncCaseAPIResponse, error) {
	id := req.GetCaseId()
	c, ok := s.Get(id)
	if !ok {
		return nil, fmt.Errorf("用例不存在: %s", id)
	}
	content, err := s.Content(id)
	if err != nil {
		return nil, err
	}
	next, defName, defVersion, diff, err := syncCaseAPIFromDef(c, content, req.GetApi(), defs)
	if err != nil {
		return nil, err
	}
	out, err := s.Commit(&consolepb.CommitCaseRequest{
		CaseId:      id,
		Message:     fmt.Sprintf("同步接口定义：%s → v%d", defName, defVersion),
		Name:        c.Name,
		Folder:      c.Folder,
		FolderId:    c.FolderID,
		Tags:        c.Tags,
		Description: c.Description,
		Content:     next,
	})
	if err != nil {
		return nil, err
	}
	return &consolepb.SyncCaseAPIResponse{Case: out.GetCase(), Diff: diff}, nil
}

// syncCaseAPIFromDef 把用例里指定接口的请求参数换成定义当前版本
//
// 只覆盖「定义管的字段」（方法 / 地址 / 请求头 / 请求体 / 断言 / 提取器）并刷新 ref_version；
// 用例自己的编排字段（权重、重复、依赖、思考时间、脚本）保持不变。
//
// [EN] Replaces the definition-managed fields of the named case API with the current definition
// [EN] version and refreshes ref_version, keeping case-owned orchestration fields intact.
func syncCaseAPIFromDef(c *model.Case, content, apiName string, defs *apidef.APIDefStore) (string, string, int, string, error) {
	if defs == nil {
		return "", "", 0, "", fmt.Errorf("接口定义存储不可用")
	}
	var cfg config.Config
	if err := yaml.Unmarshal([]byte(content), &cfg); err != nil {
		return "", "", 0, "", fmt.Errorf("用例正文解析失败: %w", err)
	}
	index := -1
	for i := range cfg.APIs {
		if cfg.APIs[i].Name == apiName && cfg.APIs[i].Ref != "" {
			index = i
			break
		}
	}
	if index < 0 {
		return "", "", 0, "", fmt.Errorf("用例里没有名为 %s 且引用定义的接口", apiName)
	}
	current := cfg.APIs[index]
	next, ok := definitionAPIConfig(defs, current.Ref)
	if !ok {
		return "", "", 0, "", fmt.Errorf("接口定义已删除: %s", current.Ref)
	}
	defName, defVersion, ok := definitionInfo(defs, current.Ref)
	if !ok {
		return "", "", 0, "", fmt.Errorf("接口定义已删除: %s", current.Ref)
	}

	// 用例侧保留的字段：编排相关一律不动
	next.Weight = current.Weight
	next.Repeat = current.Repeat
	next.DependsOn = current.DependsOn
	next.ThinkTime = current.ThinkTime
	next.Script = current.Script
	next.PreProcessors = current.PreProcessors
	next.PostProcessors = current.PostProcessors
	next.Host = current.Host
	// 断言与提取跟随定义：定义是接口的唯一来源，用例侧手写的会被覆盖并在 diff 里体现
	cfg.APIs[index] = next

	var newContent string
	if c.Format == "json" {
		data, err := json.MarshalIndent(cfg, "", "  ")
		if err != nil {
			return "", "", 0, "", err
		}
		newContent = string(data)
	} else {
		text, err := yaml.Marshal(cfg)
		if err != nil {
			return "", "", 0, "", err
		}
		newContent = string(text)
	}
	diff := UnifiedDiff(content, newContent, "用例当前", fmt.Sprintf("定义 v%d", defVersion))
	return newContent, defName, defVersion, diff, nil
}
