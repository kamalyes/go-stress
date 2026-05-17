/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\distributed\master\pg\documents.go
 * @Description: 配置文档的 PostgreSQL 存储：一份配置一行
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package repository

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/model"
	"github.com/kamalyes/go-stress/pkg/persist"
)

// DocumentStore 配置文档仓库
type DocumentStore struct {
	repo *persist.Repository[model.DocumentModel]
}

// NewDocumentStore 创建配置文档仓库
func NewDocumentStore(db *DB) *DocumentStore {
	return &DocumentStore{repo: persist.NewRepository[model.DocumentModel](db.DB)}
}

// Get 读取一份配置，不存在时返回空串
//
// [EN] Loads one document, returning an empty string when absent.
func (s *DocumentStore) Get(ctx context.Context, namespace string) (string, error) {
	row, err := s.repo.First(ctx, "namespace = ?", namespace)
	if err != nil {
		return "", fmt.Errorf("读取配置 %s 失败: %w", namespace, err)
	}
	if row == nil {
		return "", nil
	}
	return row.Payload, nil
}

// Put 覆盖写入一份配置
//
// [EN] Replaces one document, inserting when absent.
func (s *DocumentStore) Put(ctx context.Context, namespace, payload string) error {
	row := &model.DocumentModel{Namespace: namespace, Payload: payload, UpdatedAt: time.Now()}
	_, err := s.repo.Upsert(ctx, row, persist.UpsertOptions{
		Target:  []string{"namespace"},
		Updates: persist.UpdateColumns("payload", "updated_at"),
	})
	if err != nil {
		return fmt.Errorf("写入配置 %s 失败: %w", namespace, err)
	}
	return nil
}

// Document 一份整份读写的配置文档
//
// 凭证、通知渠道、公共数据源、接口定义都是这种形态：整份读取、整份覆盖，拆表没有查询收益。
// 接了数据库就落 ops.documents 的一行，单机则是一份 0600 的 JSON 文件；调用方只认这个接口。
//
// [EN] One configuration document read and replaced whole. Credentials, notification channels, data
// [EN] sources and API definitions all take this shape, so a separate table buys nothing: they live in one
// [EN] ops.documents row with a database and in a single 0600 JSON file standalone. Callers see this port only.
type Document interface {
	// Load 读取整份文档，不存在时返回空串
	Load(ctx context.Context) (string, error)
	// Save 覆盖写入整份文档
	Save(ctx context.Context, payload string) error
	// Location 存储位置，展示在控制台
	Location() string
}

// NewFileDocument 单机模式的配置文档：path 为空时只存内存
// [EN] Standalone document store; an empty path keeps it in memory only
func NewFileDocument(path string) Document { return &fileDocument{path: path} }

// NewPGDocument 数据库模式的配置文档
//
// legacyPath 指向旧版本的文件：库里还没有这份配置时先读文件并回写数据库，
// 升级后凭证、通知、数据源不会因为换了存储位置而「消失」。
//
// [EN] Database-backed document store. legacyPath points at the previous file: when the database has no
// [EN] payload it is read once and written back, so existing credentials and settings survive the move.
func NewPGDocument(db *DB, namespace, legacyPath string, log logger.ILogger) Document {
	if log == nil {
		log = logger.NewEmptyLogger()
	}
	return &pgDocument{
		store:      NewDocumentStore(db),
		namespace:  namespace,
		legacyPath: legacyPath,
		logger:     log,
	}
}

// fileDocument 本地文件实现
type fileDocument struct {
	path string
}

// Load 读取文件内容
func (d *fileDocument) Load(context.Context) (string, error) {
	if d.path == "" {
		return "", nil
	}
	data, err := os.ReadFile(d.path)
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", fmt.Errorf("读取配置 %s 失败: %w", d.path, err)
	}
	return string(data), nil
}

// Save 原子写文件；配置里可能带密文，权限按 0600 收紧
func (d *fileDocument) Save(_ context.Context, payload string) error {
	if d.path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(d.path), 0o755); err != nil {
		return fmt.Errorf("创建配置目录失败: %w", err)
	}
	tmp := d.path + ".tmp"
	if err := os.WriteFile(tmp, []byte(payload), 0o600); err != nil {
		return fmt.Errorf("写入配置文件失败: %w", err)
	}
	if err := os.Rename(tmp, d.path); err != nil {
		return fmt.Errorf("保存配置文件失败: %w", err)
	}
	return nil
}

// Location 文件路径
func (d *fileDocument) Location() string {
	if d.path == "" {
		return "memory"
	}
	return d.path
}

// pgDocument 数据库实现
type pgDocument struct {
	store      *DocumentStore
	namespace  string
	legacyPath string
	logger     logger.ILogger
}

// Load 读取整份配置
func (d *pgDocument) Load(ctx context.Context) (string, error) {
	payload, err := d.store.Get(ctx, d.namespace)
	if err != nil {
		return "", err
	}
	if payload != "" {
		return payload, nil
	}

	// 升级路径：库里没有就抬一次旧文件，成功后不再读文件
	legacy := NewFileDocument(d.legacyPath)
	old, err := legacy.Load(ctx)
	if err != nil || old == "" {
		return "", err
	}
	if err := d.Save(ctx, old); err != nil {
		d.logger.WarnKV("旧配置导入数据库失败", "namespace", d.namespace, "error", err)
		return old, nil
	}
	d.logger.InfoKV("旧配置已导入 PostgreSQL", "namespace", d.namespace, "file", d.legacyPath)
	return old, nil
}

// Save 覆盖写入整份配置
func (d *pgDocument) Save(ctx context.Context, payload string) error {
	return d.store.Put(ctx, d.namespace, payload)
}

// Location 存储位置
func (d *pgDocument) Location() string { return "postgres://ops.documents#" + d.namespace }
