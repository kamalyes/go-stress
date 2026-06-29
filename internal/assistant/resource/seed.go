/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\assistant\resource\seed.go
 * @Description: 资源库初始化：内置资源首次启动写入用户目录，已有文件不覆盖用户修改
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package resource

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/kamalyes/go-stress/resources"
)

// dirName 默认资源目录名，与 llm.json 同放在 ~/.go-stress/ 下
const dirName = "resources"

// DefaultDir 默认资源目录：GO_STRESS_RESOURCES_DIR 可覆盖
func DefaultDir() string {
	if dir := strings.TrimSpace(os.Getenv("GO_STRESS_RESOURCES_DIR")); dir != "" {
		return dir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return dirName
	}
	return filepath.Join(home, ".go-stress", dirName)
}

// Store 资源库存储：优先读落盘目录，目录不可用时退回内置资源
type Store struct {
	dir  string
	once sync.Once
	list []Resource
	errs []error
}

// NewStore 创建资源库存储；dir 为空时用默认目录
func NewStore(dir string) *Store {
	if strings.TrimSpace(dir) == "" {
		dir = DefaultDir()
	}
	return &Store{dir: dir}
}

// Dir 资源库目录
func (s *Store) Dir() string { return s.dir }

// Seed 初始化 / 迁移：把内置资源写入目录，已存在的文件保留用户修改
//
// [EN] Seeds built-in resources into dir on first start; existing files are preserved.
func Seed(dir string) error {
	if strings.TrimSpace(dir) == "" {
		return nil
	}
	return fs.WalkDir(resources.FS, ".", func(entryPath string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		if strings.HasSuffix(entryPath, ".go") {
			return nil
		}
		target := filepath.Join(dir, filepath.FromSlash(entryPath))
		if _, statErr := os.Stat(target); statErr == nil {
			return nil
		}
		data, readErr := resources.FS.ReadFile(entryPath)
		if readErr != nil {
			return readErr
		}
		if mkErr := os.MkdirAll(filepath.Dir(target), 0o700); mkErr != nil {
			return mkErr
		}
		return os.WriteFile(target, data, 0o600)
	})
}

// load 加载资源：先尝试落盘目录，再退回内置资源
func (s *Store) load() ([]Resource, []error) {
	s.once.Do(func() {
		if s.dir != "" {
			if _, err := os.Stat(filepath.Join(s.dir, "skills", "_meta.yaml")); err == nil {
				list, errs := Load(os.DirFS(s.dir))
				if len(errs) == 0 && len(list) > 0 {
					s.list, s.errs = list, errs
					return
				}
				// 目录存在但损坏：仍返回错误，便于前端提示，同时不丢掉内置兜底
				s.errs = errs
			}
		}
		embedded, errs := Load(resources.FS)
		s.list = embedded
		if len(s.errs) == 0 {
			s.errs = errs
		}
	})
	return s.list, s.errs
}

// List 返回全部资源
func (s *Store) List() ([]Resource, []error) {
	if s == nil {
		return nil, nil
	}
	list, errs := s.load()
	return append([]Resource(nil), list...), errs
}

// Search 按自然语言检索资源
func (s *Store) Search(query string, topK int) []Resource {
	if s == nil {
		return nil
	}
	list, _ := s.load()
	return Search(list, query, topK)
}

// Find 按资源 ID（category/name）读取单个资源
func (s *Store) Find(id string) (Resource, bool) {
	if s == nil {
		return Resource{}, false
	}
	list, _ := s.load()
	for _, item := range list {
		if item.ID == id || item.Path == id {
			return item, true
		}
	}
	return Resource{}, false
}
