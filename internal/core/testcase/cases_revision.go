/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-15 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-15 00:00:00
 * @FilePath: \go-stress\internal\core\testcase\cases_revision.go
 * @Description: 用例版本提交、回滚与差异对比
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package testcase

import (
	"fmt"
	"strings"
	"time"

	consolepb "github.com/kamalyes/go-stress/apis/console"
	"github.com/kamalyes/go-stress/internal/model"
)

// Commit 提交用例：落库内容与元数据，并追加一个版本
func (s *Store) Commit(req *consolepb.CommitCaseRequest) (*consolepb.CommitCaseResponse, error) {
	c, revision, err := s.commit(req, 0)
	if err != nil {
		return nil, err
	}
	return &consolepb.CommitCaseResponse{Case: c.ToItem(nil), Revision: revision.ToPB()}, nil
}

func (s *Store) commit(req *consolepb.CommitCaseRequest, revertOf int) (*model.Case, *model.CaseRevision, error) {
	id := req.GetCaseId()
	c, ok := s.Get(id)
	if !ok {
		return nil, nil, fmt.Errorf("用例不存在: %s", id)
	}
	// 目录留空表示移出目录（未分组）：控制台把当前目录一起提交，
	// 只有回滚这类内部调用需要显式带上原目录，见 Revert
	folderID, err := s.normalizeFolderID(req.GetFolderId())
	if err != nil {
		return nil, nil, err
	}
	s.autoSnapshot("提交用例：" + c.Name)

	content := req.GetContent()
	if strings.TrimSpace(content) == "" {
		// 只提元数据时沿用当前正文，快照仍然是完整的
		current, readErr := s.Content(id)
		if readErr != nil {
			return nil, nil, fmt.Errorf("读取用例内容失败: %w", readErr)
		}
		content = current
	}
	c.Content = content
	c.FolderID = folderID

	if name := strings.TrimSpace(req.GetName()); name != "" {
		c.Name = name
	}
	// 目录留空表示「不改动」：只改内容时不该把用例挪回根目录
	if strings.TrimSpace(req.GetFolder()) != "" {
		c.Folder = normalizeCaseFolder(req.GetFolder())
	}
	if req.GetTags() != nil {
		c.Tags = normalizeCaseTags(req.GetTags())
	}
	if req.GetDescription() != "" {
		c.Description = strings.TrimSpace(req.GetDescription())
	}
	// 用例属性：留空表示不改，避免只改正文时把等级、评审状态清空
	if level := normalizeCaseLevel(req.GetLevel()); level != "" {
		c.Level = level
	}
	if status := strings.TrimSpace(req.GetReviewStatus()); status != "" {
		c.ReviewStatus = status
	}
	if editType := strings.TrimSpace(req.GetEditType()); editType != "" {
		c.EditType = editType
	}
	if req.GetPrerequisite() != "" {
		c.Prerequisite = strings.TrimSpace(req.GetPrerequisite())
	}
	if owner := strings.TrimSpace(req.GetOwner()); owner != "" {
		c.Owner = owner
	}
	c.Size = int64(len(content))
	c.UpdatedAt = time.Now()

	message := strings.TrimSpace(req.GetMessage())
	if message == "" {
		message = "更新用例"
	}
	revision, err := s.appendRevision(c, content, message, revertOf)
	if err != nil {
		return nil, nil, err
	}
	if err := s.save(c); err != nil {
		return nil, nil, err
	}
	return c, revision, nil
}

// Revisions 返回用例的版本列表（旧 → 新）
func (s *Store) Revisions(id string) ([]model.CaseRevision, error) {
	if _, ok := s.Get(id); !ok {
		return nil, fmt.Errorf("用例不存在: %s", id)
	}
	return s.loadRevisions(id), nil
}

// RevisionContent 读取某个版本的完整内容
func (s *Store) RevisionContent(id string, seq int) (string, error) {
	if _, ok := s.Get(id); !ok {
		return "", fmt.Errorf("用例不存在: %s", id)
	}
	if seq <= 0 {
		return "", fmt.Errorf("版本号非法: %d", seq)
	}
	content, err := s.repo.RevisionContent(id, seq)
	if err != nil {
		return "", fmt.Errorf("读取版本 v%d 失败: %w", seq, err)
	}
	return content, nil
}

// Revert 回滚到指定版本：把旧内容写成一次新提交，历史保持线性可追溯
func (s *Store) Revert(req *consolepb.RevertCaseRequest) (*consolepb.RevertCaseResponse, error) {
	id := req.GetCaseId()
	seq := int(req.GetSeq())
	c, ok := s.Get(id)
	if !ok {
		return nil, fmt.Errorf("用例不存在: %s", id)
	}
	s.autoSnapshot("回滚用例：" + id)
	content, err := s.RevisionContent(id, seq)
	if err != nil {
		return nil, err
	}
	message := strings.TrimSpace(req.GetMessage())
	if message == "" {
		message = fmt.Sprintf("回滚到 v%d", seq)
	}
	// 回滚只换正文，目录归属沿用当前值（提交入参里空串表示移出目录）
	updated, revision, err := s.commit(&consolepb.CommitCaseRequest{
		CaseId:   id,
		Message:  message,
		Folder:   c.Folder,
		FolderId: c.FolderID,
		Content:  content,
	}, seq)
	if err != nil {
		return nil, err
	}
	return &consolepb.RevertCaseResponse{Case: updated.ToItem(nil), Revision: revision.ToPB()}, nil
}

// Diff 生成统一 diff；to 为 0 表示与当前工作副本比较
func (s *Store) Diff(id string, from, to int) (string, error) {
	if _, ok := s.Get(id); !ok {
		return "", fmt.Errorf("用例不存在: %s", id)
	}
	before := ""
	if from > 0 {
		content, err := s.RevisionContent(id, from)
		if err != nil {
			return "", err
		}
		before = content
	}
	after := ""
	if to > 0 {
		content, err := s.RevisionContent(id, to)
		if err != nil {
			return "", err
		}
		after = content
	} else {
		content, err := s.Content(id)
		if err != nil {
			return "", err
		}
		after = content
	}

	beforeLabel, afterLabel := "空", "工作副本"
	if from > 0 {
		beforeLabel = fmt.Sprintf("v%d", from)
	}
	if to > 0 {
		afterLabel = fmt.Sprintf("v%d", to)
	}
	return UnifiedDiff(before, after, beforeLabel, afterLabel), nil
}

// appendRevision 落库一个版本快照
func (s *Store) appendRevision(c *model.Case, content, message string, revertOf int) (*model.CaseRevision, error) {
	revisions := s.loadRevisions(c.ID)
	seq := 1
	if len(revisions) > 0 {
		seq = revisions[len(revisions)-1].Seq + 1
	}

	revision := model.CaseRevision{
		Seq:       seq,
		Message:   message,
		CreatedAt: time.Now(),
		Size:      int64(len(content)),
		RevertOf:  revertOf,
	}
	if err := s.repo.AppendRevision(c.ID, revision, content); err != nil {
		return nil, err
	}
	return &revision, nil
}

// loadRevisions 读取版本列表；不存在时返回空列表
func (s *Store) loadRevisions(id string) []model.CaseRevision {
	revisions, err := s.repo.Revisions(id)
	if err != nil {
		s.logger.WarnKV("载入用例版本失败", "case_id", id, "error", err)
		return nil
	}
	return revisions
}

// diffOp 一行 diff 结果：' ' 相同、'-' 删除、'+' 新增
type diffOp struct {
	kind byte
	text string
}

// unifiedDiff 生成统一 diff（带 3 行上下文）
//
// 不引入第三方 diff 库：用例配置通常只有几百行，LCS 足够，
// 也避免为一个展示功能扩大依赖面
func UnifiedDiff(before, after, beforeLabel, afterLabel string) string {
	a := splitDiffLines(before)
	b := splitDiffLines(after)
	if len(a) > caseDiffMaxLines || len(b) > caseDiffMaxLines {
		return fmt.Sprintf("变更行数过多（%d → %d 行），已跳过逐行 diff", len(a), len(b))
	}
	ops := lcsDiff(a, b)

	changed := make([]int, 0, len(ops))
	for index, op := range ops {
		if op.kind != ' ' {
			changed = append(changed, index)
		}
	}
	if len(changed) == 0 {
		return fmt.Sprintf("--- %s\n+++ %s\n（内容一致）\n", beforeLabel, afterLabel)
	}

	const context = 3
	type span struct{ start, end int }
	spans := make([]span, 0, len(changed))
	for _, index := range changed {
		start, end := index-context, index+context
		if start < 0 {
			start = 0
		}
		if end >= len(ops) {
			end = len(ops) - 1
		}
		if len(spans) > 0 && start <= spans[len(spans)-1].end+1 {
			if end > spans[len(spans)-1].end {
				spans[len(spans)-1].end = end
			}
			continue
		}
		spans = append(spans, span{start: start, end: end})
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "--- %s\n+++ %s\n", beforeLabel, afterLabel)
	for _, sp := range spans {
		aStart, bStart := 1, 1
		for i := 0; i < sp.start; i++ {
			if ops[i].kind != '+' {
				aStart++
			}
			if ops[i].kind != '-' {
				bStart++
			}
		}
		aCount, bCount := 0, 0
		for i := sp.start; i <= sp.end; i++ {
			if ops[i].kind != '+' {
				aCount++
			}
			if ops[i].kind != '-' {
				bCount++
			}
		}
		fmt.Fprintf(&sb, "@@ -%d,%d +%d,%d @@\n", aStart, aCount, bStart, bCount)
		for i := sp.start; i <= sp.end; i++ {
			sb.WriteByte(ops[i].kind)
			sb.WriteString(ops[i].text)
			sb.WriteByte('\n')
		}
	}
	return sb.String()
}

// lcsDiff 用最长公共子序列逐行比较
func lcsDiff(a, b []string) []diffOp {
	n, m := len(a), len(b)
	dp := make([][]int32, n+1)
	for i := range dp {
		dp[i] = make([]int32, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			switch {
			case a[i] == b[j]:
				dp[i][j] = dp[i+1][j+1] + 1
			case dp[i+1][j] >= dp[i][j+1]:
				dp[i][j] = dp[i+1][j]
			default:
				dp[i][j] = dp[i][j+1]
			}
		}
	}

	ops := make([]diffOp, 0, n+m)
	i, j := 0, 0
	for i < n && j < m {
		switch {
		case a[i] == b[j]:
			ops = append(ops, diffOp{' ', a[i]})
			i++
			j++
		case dp[i+1][j] >= dp[i][j+1]:
			ops = append(ops, diffOp{'-', a[i]})
			i++
		default:
			ops = append(ops, diffOp{'+', b[j]})
			j++
		}
	}
	for ; i < n; i++ {
		ops = append(ops, diffOp{'-', a[i]})
	}
	for ; j < m; j++ {
		ops = append(ops, diffOp{'+', b[j]})
	}
	return ops
}

// splitDiffLines 按行切分并去掉末尾的空行
func splitDiffLines(text string) []string {
	if text == "" {
		return nil
	}
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}
