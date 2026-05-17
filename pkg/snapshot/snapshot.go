/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-01 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-01 00:00:00
 * @FilePath: \go-stress\snapshot\snapshot.go
 * @Description: 配置目录快照：批量改动前留一份，删错了能对比与回滚
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package snapshot

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	manifestFile = "manifest.json"
	filesDir     = "files"
	// maxFileSize 单个文件上限：快照服务的是配置与脚本，不是压测产物
	maxFileSize = 4 << 20
)

// ignoreDirs 不进入快照的目录：版本库、依赖与产物目录都不属于"可回滚的配置"
var ignoreDirs = map[string]bool{
	".git": true, ".svn": true, ".idea": true, ".vscode": true,
	"node_modules": true, "bin": true, "vendor": true,
	"__pycache__": true, ".venv": true, "venv": true,
	"dist": true, "runs": true, "stress-report": true,
	// 快照仓库自身不能进快照，否则每存一次就把之前所有快照再复制一份
	"snapshots": true, "case-snapshots": true,
}

// ignoreFiles 不进入快照的文件：凭证库已经单独加密落盘，
// 复制进快照等于把密文多扩散一份，且回滚凭证本身也不该走这条路径
var ignoreFiles = map[string]bool{
	"secrets.json": true,
}

// FileEntry 快照里的单个文件
type FileEntry struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// Manifest 一次快照的元数据
type Manifest struct {
	ID        string      `json:"id"`
	Root      string      `json:"root"`
	Note      string      `json:"note,omitempty"`
	CreatedAt time.Time   `json:"created_at"`
	Files     []FileEntry `json:"files"`
	Skipped   []string    `json:"skipped,omitempty"`
}

// Change 快照与当前目录的差异
type Change struct {
	Path string `json:"path"`
	Type string `json:"type"` // added / removed / modified
	Diff string `json:"diff,omitempty"`
}

// RestoreResult 回滚结果
type RestoreResult struct {
	Snapshot   *Manifest `json:"snapshot"`
	Restored   []string  `json:"restored"`
	Extras     []string  `json:"extras,omitempty"`
	SafeBackup string    `json:"safe_backup,omitempty"`
}

// Store 快照仓库
type Store struct {
	dir string
}

// NewStore 创建快照仓库；dir 为空时落到默认目录
func NewStore(dir string) *Store {
	if strings.TrimSpace(dir) == "" {
		dir = DefaultDir()
	}
	return &Store{dir: dir}
}

// DefaultDir 默认仓库目录：与 runs/cases 一起放在产物目录下，
// 备份一个卷就能把报告、用例与配置快照全部带走
func DefaultDir() string {
	base := strings.TrimSpace(os.Getenv("GO_STRESS_ARTIFACT_DIR"))
	if base == "" {
		base = "runs"
	}
	return filepath.Join(base, "snapshots")
}

// Dir 仓库目录
func (s *Store) Dir() string { return s.dir }

// Save 给 root 目录打一份快照
func (s *Store) Save(root, note string) (*Manifest, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("解析目录失败: %w", err)
	}
	info, err := os.Stat(abs)
	if err != nil || !info.IsDir() {
		return nil, fmt.Errorf("不是有效目录: %s", root)
	}

	files, skipped, err := collect(abs)
	if err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("目录里没有可快照的文件: %s", root)
	}

	id := time.Now().Format("20060102-150405") + "-" + randomSuffix()
	manifest := &Manifest{
		ID:        id,
		Root:      abs,
		Note:      strings.TrimSpace(note),
		CreatedAt: time.Now(),
		Files:     files,
		Skipped:   skipped,
	}

	target := filepath.Join(s.dir, id)
	if err := os.MkdirAll(filepath.Join(target, filesDir), 0o755); err != nil {
		return nil, fmt.Errorf("创建快照目录失败: %w", err)
	}
	for _, entry := range files {
		src := filepath.Join(abs, filepath.FromSlash(entry.Path))
		dst := filepath.Join(target, filesDir, filepath.FromSlash(entry.Path))
		if err := copyFile(src, dst); err != nil {
			// 半份快照比没有更危险：失败即整体清理
			_ = os.RemoveAll(target)
			return nil, fmt.Errorf("复制 %s 失败: %w", entry.Path, err)
		}
	}
	if err := writeManifest(target, manifest); err != nil {
		_ = os.RemoveAll(target)
		return nil, err
	}
	return manifest, nil
}

// SaveIfChanged 内容有变化才保存，并只保留最近 maxKeep 份
//
// 用例库的自动快照挂在每次写操作前：不去重的话，连续几次「只改个名字」
// 也会堆出一串几乎相同的整库副本；这里按文件路径 + 指纹整体比较，
// 与最新一份一致就直接跳过。maxKeep<=0 表示不限制份数
func (s *Store) SaveIfChanged(root, note string, maxKeep int) (*Manifest, bool, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, false, fmt.Errorf("解析目录失败: %w", err)
	}
	files, _, err := collect(abs)
	if err != nil {
		return nil, false, err
	}
	recent, err := s.List(abs)
	if err == nil && len(recent) > 0 && sameFiles(recent[0].Files, files) {
		return recent[0], false, nil
	}

	manifest, err := s.Save(abs, note)
	if err != nil {
		return nil, false, err
	}
	if maxKeep > 0 {
		s.prune(abs, maxKeep)
	}
	return manifest, true, nil
}

// prune 清理超出保留数量的旧快照
func (s *Store) prune(root string, maxKeep int) {
	items, err := s.List(root)
	if err != nil || len(items) <= maxKeep {
		return
	}
	for _, item := range items[maxKeep:] {
		if err := os.RemoveAll(filepath.Join(s.dir, item.ID)); err != nil {
			continue
		}
	}
}

// sameFiles 判断两份文件清单是否完全一致
func sameFiles(left, right []FileEntry) bool {
	if len(left) != len(right) {
		return false
	}
	index := make(map[string]string, len(left))
	for _, entry := range left {
		index[entry.Path] = entry.SHA256
	}
	for _, entry := range right {
		if index[entry.Path] != entry.SHA256 {
			return false
		}
	}
	return true
}

// List 列出快照；root 非空时只列该目录的快照
func (s *Store) List(root string) ([]*Manifest, error) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("读取快照目录失败: %w", err)
	}

	absRoot := ""
	if strings.TrimSpace(root) != "" {
		if abs, err := filepath.Abs(root); err == nil {
			absRoot = abs
		}
	}

	out := make([]*Manifest, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		manifest, err := readManifest(filepath.Join(s.dir, entry.Name()))
		if err != nil {
			continue
		}
		if absRoot != "" && manifest.Root != absRoot {
			continue
		}
		out = append(out, manifest)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

// Load 读取单个快照
func (s *Store) Load(id string) (*Manifest, error) {
	if !validID(id) {
		return nil, fmt.Errorf("快照 ID 不合法: %s", id)
	}
	return readManifest(filepath.Join(s.dir, id))
}

// Diff 对比快照与当前目录
func (s *Store) Diff(id string) ([]Change, error) {
	manifest, err := s.Load(id)
	if err != nil {
		return nil, err
	}
	files, _, err := collect(manifest.Root)
	if err != nil {
		return nil, err
	}

	current := make(map[string]FileEntry, len(files))
	for _, entry := range files {
		current[entry.Path] = entry
	}
	recorded := make(map[string]FileEntry, len(manifest.Files))
	for _, entry := range manifest.Files {
		recorded[entry.Path] = entry
	}

	changes := make([]Change, 0)
	for _, entry := range manifest.Files {
		now, ok := current[entry.Path]
		if !ok {
			changes = append(changes, Change{Path: entry.Path, Type: "removed"})
			continue
		}
		if now.SHA256 == entry.SHA256 {
			continue
		}
		diff, err := diffFiles(
			filepath.Join(s.dir, id, filesDir, filepath.FromSlash(entry.Path)),
			filepath.Join(manifest.Root, filepath.FromSlash(entry.Path)),
		)
		if err != nil {
			diff = ""
		}
		changes = append(changes, Change{Path: entry.Path, Type: "modified", Diff: diff})
	}
	for path := range current {
		if _, ok := recorded[path]; !ok {
			changes = append(changes, Change{Path: path, Type: "added"})
		}
	}
	sort.Slice(changes, func(i, j int) bool { return changes[i].Path < changes[j].Path })
	return changes, nil
}

// Restore 回滚到快照：先给当前状态再打一份快照，避免回滚本身成为不可逆操作
//
// prune 为 true 时删除快照里没有的文件；默认只恢复与覆盖，
// 多余的当前文件以 extras 返回，由调用方决定是否删除
func (s *Store) Restore(id string, prune bool) (*RestoreResult, error) {
	manifest, err := s.Load(id)
	if err != nil {
		return nil, err
	}

	result := &RestoreResult{Snapshot: manifest}
	if backup, err := s.Save(manifest.Root, "restore "+id+" 前自动快照"); err == nil {
		result.SafeBackup = backup.ID
	}

	for _, entry := range manifest.Files {
		src := filepath.Join(s.dir, id, filesDir, filepath.FromSlash(entry.Path))
		dst := filepath.Join(manifest.Root, filepath.FromSlash(entry.Path))
		if err := copyFile(src, dst); err != nil {
			return result, fmt.Errorf("恢复 %s 失败: %w", entry.Path, err)
		}
		result.Restored = append(result.Restored, entry.Path)
	}

	current, _, err := collect(manifest.Root)
	if err != nil {
		return result, err
	}
	recorded := make(map[string]bool, len(manifest.Files))
	for _, entry := range manifest.Files {
		recorded[entry.Path] = true
	}
	for _, entry := range current {
		if recorded[entry.Path] {
			continue
		}
		if prune {
			if err := os.Remove(filepath.Join(manifest.Root, filepath.FromSlash(entry.Path))); err != nil {
				return result, fmt.Errorf("删除多余文件 %s 失败: %w", entry.Path, err)
			}
			continue
		}
		result.Extras = append(result.Extras, entry.Path)
	}
	return result, nil
}

// collect 收集目录里的文件与指纹
func collect(root string) ([]FileEntry, []string, error) {
	files := make([]FileEntry, 0, 32)
	skipped := make([]string, 0)

	err := filepath.WalkDir(root, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if path == root {
				return nil
			}
			if ignoreDirs[name] || strings.HasPrefix(name, ".") {
				return filepath.SkipDir
			}
			return nil
		}
		// 编辑器与渲染留下的临时文件不属于配置本身
		if name == ".DS_Store" || strings.HasPrefix(name, ".stress-") || strings.HasSuffix(name, ".tmp") {
			return nil
		}
		if ignoreFiles[name] {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if info.Size() > maxFileSize {
			skipped = append(skipped, rel+"（超过 4MB）")
			return nil
		}
		digest, err := hashFile(path)
		if err != nil {
			skipped = append(skipped, rel+"（读取失败）")
			return nil
		}
		files = append(files, FileEntry{Path: rel, Size: info.Size(), SHA256: digest})
		return nil
	})
	if err != nil {
		return nil, nil, fmt.Errorf("扫描目录失败: %w", err)
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return files, skipped, nil
}

// hashFile 计算文件指纹
func hashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

// copyFile 复制文件并保留权限位
func copyFile(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, info.Mode().Perm())
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// writeManifest 写入元数据
func writeManifest(dir string, manifest *Manifest) error {
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化快照元数据失败: %w", err)
	}
	if err := os.WriteFile(filepath.Join(dir, manifestFile), data, 0o644); err != nil {
		return fmt.Errorf("写入快照元数据失败: %w", err)
	}
	return nil
}

// readManifest 读取元数据
func readManifest(dir string) (*Manifest, error) {
	data, err := os.ReadFile(filepath.Join(dir, manifestFile))
	if err != nil {
		return nil, fmt.Errorf("快照不存在或已损坏: %w", err)
	}
	var manifest Manifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return nil, fmt.Errorf("解析快照元数据失败: %w", err)
	}
	return &manifest, nil
}

// validID 快照 ID 只允许时间戳与后缀，避免路径穿越
func validID(id string) bool {
	if id == "" || strings.ContainsAny(id, `/\`) || strings.Contains(id, "..") {
		return false
	}
	return true
}

// randomSuffix 生成 4 位随机后缀，避免同一秒内多份快照互相覆盖
func randomSuffix() string {
	const alphabet = "abcdefghijklmnopqrstuvwxyz0123456789"
	buf := make([]byte, 4)
	seed := time.Now().UnixNano()
	for i := range buf {
		buf[i] = alphabet[int(seed>>(i*5))%len(alphabet)]
	}
	return string(buf)
}
