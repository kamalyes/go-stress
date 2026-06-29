/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-15 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-15 00:00:00
 * @FilePath: \go-stress\internal\core\testcase\cases_import.go
 * @Description: 用例 ZIP / Git 导入与工作区管理
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package testcase

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	consolepb "github.com/kamalyes/go-stress/apis/console"
	"github.com/kamalyes/go-stress/internal/model"
	repo "github.com/kamalyes/go-stress/internal/repository"
	"gopkg.in/yaml.v3"
)

// ImportZip 导入 zip 包（保留包内相对目录结构，脚本引用因此仍然有效）
func (s *Store) ImportZip(req *consolepb.ImportCasesZipRequest) (*consolepb.ImportCasesResult, error) {
	if s.baseDir == "" {
		return nil, fmt.Errorf("用例目录未配置，无法导入")
	}
	data := req.GetFile()
	if len(data) == 0 {
		return nil, fmt.Errorf("zip 文件为空")
	}
	if int64(len(data)) > CaseMaxUploadBytes {
		return nil, fmt.Errorf("zip 文件过大（上限 %d MB）", CaseMaxUploadBytes>>20)
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("解析 zip 失败: %w", err)
	}

	wsID := newCaseID("ws")
	wsDir := s.workspaceDir(wsID)
	if err := os.MkdirAll(wsDir, 0o755); err != nil {
		return nil, fmt.Errorf("创建工作区失败: %w", err)
	}
	if err := extractZip(zr, wsDir); err != nil {
		_ = os.RemoveAll(wsDir)
		return nil, err
	}
	result, err := s.importWorkspace(wsID, wsDir, req.GetFolder(), req.GetFolderId(), req.GetTags(), "zip")
	if err != nil || len(result.Cases) == 0 {
		_ = os.RemoveAll(wsDir)
		return result, err
	}
	return result, nil
}

// ImportGit 从 Git 仓库导入（浅克隆后按 zip 导入的同一套规则识别配置）
func (s *Store) ImportGit(ctx context.Context, req *consolepb.ImportCasesGitRequest) (*consolepb.ImportCasesResult, error) {
	repoURL := strings.TrimSpace(req.GetUrl())
	if repoURL == "" {
		return nil, fmt.Errorf("仓库地址不能为空")
	}
	if !isSupportedGitURL(repoURL) {
		return nil, fmt.Errorf("仅支持 https:// / http:// / ssh:// / git@ 形式的仓库地址")
	}

	wsID := newCaseID("ws")
	wsDir := s.workspaceDir(wsID)
	if err := os.MkdirAll(filepath.Dir(wsDir), 0o755); err != nil {
		return nil, fmt.Errorf("创建工作区失败: %w", err)
	}

	args := []string{"clone", "--depth", "1"}
	if ref := strings.TrimSpace(req.GetRef()); ref != "" {
		args = append(args, "--branch", ref)
	}
	args = append(args, repoURL, wsDir)

	cmd := exec.CommandContext(ctx, "git", args...)
	// 禁止交互式输入口令：CI / 容器里没人能敲密码，卡住不如立刻失败
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	if output, err := cmd.CombinedOutput(); err != nil {
		_ = os.RemoveAll(wsDir)
		return nil, fmt.Errorf("git clone 失败: %v: %s", err, truncateText(string(output), 400))
	}
	// 克隆下来的 .git 目录对用例没有意义，删掉避免被扫描与占磁盘
	_ = os.RemoveAll(filepath.Join(wsDir, ".git"))

	result, err := s.importWorkspace(wsID, wsDir, req.GetFolder(), req.GetFolderId(), req.GetTags(), "git")
	if err != nil || len(result.Cases) == 0 {
		_ = os.RemoveAll(wsDir)
		return result, err
	}
	return result, nil
}

// importWorkspace 在工作区里识别压测配置并逐一建成用例
func (s *Store) importWorkspace(wsID, wsDir, folder, folderID string, tags []string, source string) (*consolepb.ImportCasesResult, error) {
	// 一批导入只留一份快照：逐个用例快照会把同一批内容复制几十份
	s.autoSnapshot("导入用例：" + source)
	entries, skipped, scanned := discoverCaseEntries(wsDir)
	result := &consolepb.ImportCasesResult{Workspace: wsID, Skipped: skipped, Scanned: int32(scanned)}
	if len(entries) == 0 {
		return result, fmt.Errorf("压缩包内没有识别到压测配置（需包含 protocol / apis / host / url 等字段）")
	}

	prefix := commonDirPrefix(entries)
	if source == "" {
		source = "zip"
	}

	now := time.Now()
	for _, entry := range entries {
		full := filepath.Join(wsDir, filepath.FromSlash(entry))
		info, statErr := os.Stat(full)
		if statErr != nil || info.IsDir() {
			continue
		}
		sub := path.Dir(entry)
		if prefix != "" {
			sub = strings.TrimPrefix(strings.TrimPrefix(sub, prefix), "/")
		}
		if sub == "." {
			sub = ""
		}
		// 公共前缀被完全剥掉时（例如只有一份配置、或全部配置同目录），
		// 保留原目录的最后一节，否则树里所有用例都会掉到根目录
		if sub == "" {
			if dir := path.Dir(entry); dir != "." && dir != "/" {
				sub = path.Base(dir)
			}
		}
		// 正文同时进一份到用例记录：工作区磁盘保留完整文件树（脚本引用仍按相对路径），
		// 换机器恢复时不必再依赖旧磁盘上的入口文件
		content, _ := os.ReadFile(full)
		c := &model.Case{
			ID:        newCaseID("case"),
			Name:      nameFromFilename(entry),
			Folder:    normalizeCaseFolder(joinCaseFolder(folder, sub)),
			FolderID:  folderID,
			Tags:      normalizeCaseTags(append([]string{source}, tags...)),
			Source:    source,
			Format:    caseFormat(entry, ""),
			Workspace: wsID,
			Entry:     entry,
			Size:      info.Size(),
			CreatedAt: now,
			UpdatedAt: now,
			Content:   string(content),
		}
		if err := s.save(c); err != nil {
			s.logger.WarnKV("写入用例失败，已跳过", "entry", entry, "error", err)
			continue
		}
		result.Cases = append(result.Cases, c.ToItem(nil))
	}
	if len(result.Cases) == 0 {
		return result, fmt.Errorf("没有可导入的用例")
	}
	s.logger.InfoKV("用例导入完成", "workspace", wsID, "imported", len(result.Cases), "scanned", scanned)
	return result, nil
}

// workspaceDir 工作区绝对路径；baseDir 为空时返回空串
func (s *Store) workspaceDir(wsID string) string {
	if s.baseDir == "" || wsID == "" {
		return ""
	}
	if !filepath.IsLocal(wsID) {
		return ""
	}
	return filepath.Join(s.baseDir, repo.CaseWorkspacesDir, wsID)
}

// gcWorkspace 没有用例再引用该工作区时删除它
func (s *Store) gcWorkspace(wsID string) {
	if wsID == "" {
		return
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, c := range s.cases {
		if c.Workspace == wsID {
			return
		}
	}
	if dir := s.workspaceDir(wsID); dir != "" {
		if err := os.RemoveAll(dir); err != nil {
			s.logger.WarnKV("清理用例工作区失败", "workspace", wsID, "error", err)
		}
	}
}

// discoverCaseEntries 扫描工作区里的压测配置
//
// 只按「结构特征」判断而不是强行用 Loader 解析：很多配置的 host 来自环境变量，
// 在 Master 上直接解析会因为 URL 为空而失败，但文件本身完全有效；
// 是否真的能跑由用例预检回答
func discoverCaseEntries(root string) (entries []string, skipped []*consolepb.CaseImportSkip, scanned int) {
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if p == root {
				return nil
			}
			name := d.Name()
			if name == ".git" || name == "node_modules" || name == "__pycache__" ||
				name == ".venv" || name == "venv" || strings.HasPrefix(name, ".") {
				return filepath.SkipDir
			}
			return nil
		}
		// 下划线开头的是公共基线（供 extends 引用），不作为用例导入：
		// 基线通常没有 apis，混进树里只会多出一条必然预检失败的条目
		if strings.HasPrefix(d.Name(), "_") {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(p))
		if ext != ".yaml" && ext != ".yml" && ext != ".json" {
			return nil
		}
		scanned++
		rel, relErr := filepath.Rel(root, p)
		if relErr != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if ok, reason := looksLikeStressConfig(p, ext); !ok {
			if len(skipped) < caseMaxSkipReport {
				skipped = append(skipped, &consolepb.CaseImportSkip{File: rel, Reason: reason})
			}
			return nil
		}
		entries = append(entries, rel)
		return nil
	})
	sort.Strings(entries)
	return entries, skipped, scanned
}

// looksLikeStressConfig 判断文件是否像一份压测配置
func looksLikeStressConfig(p, ext string) (bool, string) {
	data, err := os.ReadFile(p)
	if err != nil {
		return false, "无法读取"
	}
	if len(data) == 0 {
		return false, "空文件"
	}

	var raw map[string]any
	switch ext {
	case ".json":
		if err := json.Unmarshal(data, &raw); err != nil {
			return false, "不是合法的 JSON 对象"
		}
	default:
		if err := yaml.Unmarshal(data, &raw); err != nil {
			return false, "不是合法的 YAML"
		}
	}
	if len(raw) == 0 {
		return false, "内容为空"
	}

	hits := 0
	for _, key := range []string{"protocol", "apis", "host", "url", "concurrency"} {
		if _, ok := raw[key]; ok {
			hits++
		}
	}
	if hits < 2 {
		return false, "缺少压测配置特征字段"
	}
	return true, ""
}

// extractZip 安全解压：拒绝越界路径、符号链接，并限制文件数与总大小
func extractZip(zr *zip.Reader, dest string) error {
	var total int64
	var count int
	for _, f := range zr.File {
		name := filepath.ToSlash(f.Name)
		if name == "" || strings.HasPrefix(name, "__MACOSX/") || strings.HasSuffix(name, "/.DS_Store") {
			continue
		}
		if hasBlockedSegment(name) {
			continue
		}
		rel := strings.TrimPrefix(path.Clean("/"+name), "/")
		if rel == "" || rel == "." {
			continue
		}
		// filepath.IsLocal 会拒绝 .. 与绝对路径，是防 zip slip 的第一道闸
		if !filepath.IsLocal(filepath.FromSlash(rel)) {
			continue
		}

		mode := f.FileInfo().Mode()
		if mode&os.ModeSymlink != 0 {
			continue
		}
		target := filepath.Join(dest, filepath.FromSlash(rel))
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return fmt.Errorf("创建目录失败: %w", err)
			}
			continue
		}

		count++
		if count > caseMaxFileCount {
			return fmt.Errorf("zip 文件数超过上限 %d", caseMaxFileCount)
		}
		total += int64(f.UncompressedSize64)
		if total > caseMaxExtractBytes {
			return fmt.Errorf("zip 解压后大小超过上限 %d MB", caseMaxExtractBytes>>20)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return fmt.Errorf("创建目录失败: %w", err)
		}
		if err := writeZipFile(f, target); err != nil {
			return err
		}
	}
	return nil
}

// writeZipFile 解出单个文件
func writeZipFile(f *zip.File, target string) error {
	rc, err := f.Open()
	if err != nil {
		return fmt.Errorf("读取 %s 失败: %w", f.Name, err)
	}
	defer rc.Close()

	out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return fmt.Errorf("写入 %s 失败: %w", target, err)
	}
	defer out.Close()
	if _, err := io.Copy(out, io.LimitReader(rc, caseMaxExtractBytes)); err != nil {
		return fmt.Errorf("解压 %s 失败: %w", f.Name, err)
	}
	return nil
}

// hasBlockedSegment 版本库 / 依赖目录整段跳过
func hasBlockedSegment(name string) bool {
	for _, seg := range strings.Split(name, "/") {
		switch seg {
		case ".git", "node_modules", "__pycache__", ".venv", "venv":
			return true
		}
	}
	return false
}

// commonDirPrefix 求所有入口文件的公共目录前缀
//
// 上传整个仓库时包内通常还有一层仓库名，直接把它当目录会让树多出一级
// 「linmi-stress」；这里剥掉公共前缀，目录树从配置真正所在的分类开始
func commonDirPrefix(entries []string) string {
	prefix := ""
	for _, entry := range entries {
		dir := path.Dir(entry)
		if dir == "." {
			return ""
		}
		if prefix == "" {
			prefix = dir
			continue
		}
		prefixSegs := strings.Split(prefix, "/")
		segs := strings.Split(dir, "/")
		n := 0
		for n < len(prefixSegs) && n < len(segs) && prefixSegs[n] == segs[n] {
			n++
		}
		prefix = strings.Join(prefixSegs[:n], "/")
		if prefix == "" {
			return ""
		}
	}
	return prefix
}

// isSupportedGitURL 限制仓库协议，避免被当作本地路径或任意命令参数
func isSupportedGitURL(raw string) bool {
	if strings.HasPrefix(raw, "-") {
		return false
	}
	for _, prefix := range []string{"https://", "http://", "ssh://", "git@"} {
		if strings.HasPrefix(raw, prefix) {
			return true
		}
	}
	return false
}
