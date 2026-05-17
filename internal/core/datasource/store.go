/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 12:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 12:00:00
 * @FilePath: \go-stress\distributed\master\datasources.go
 * @Description: 公共数据源（SQL / Redis / Kafka）的集中存储与连通性校验
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package datasource

import (
	"context"
	"crypto/tls"
	"database/sql"
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/config"
	repo "github.com/kamalyes/go-stress/internal/repository"
	"github.com/redis/go-redis/v9"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/sasl/plain"

	_ "github.com/go-sql-driver/mysql" // MySQL 驱动
	_ "github.com/lib/pq"              // PostgreSQL 驱动
)

// DefaultDataSourceTestTimeout 试连默认超时
const DefaultDataSourceTestTimeout = 5 * time.Second

// DataSource 公共数据源
//
// 连接参数集中保存在 Master，创建任务时按需装配进任务的 connections 段
// 任务配置仍然内联连接信息：Slave 只需按任务配置连库，不必回连 Master 取配置，
// 任务被删除、Master 重启都不会让正在跑的压测失去数据源
type DataSource struct {
	Name string `json:"name"`
	config.ConnConfig
	UpdatedAt time.Time `json:"updated_at"`
}

// DataSourceTestResult 连通性测试结果
type DataSourceTestResult struct {
	OK        bool    `json:"ok"`
	Message   string  `json:"message"`
	LatencyMs float64 `json:"latency_ms"`
}

// DataSourceStore 公共数据源存储
//
// 整份读写：接数据库时落 ops.documents，单机时是一份 0600 的 JSON；
// 密码与 DSN 在保存前用 AES-GCM 加密，库里与文件里都不会出现明文
type DataSourceStore struct {
	mu     sync.RWMutex
	docs   repo.Document
	key    []byte
	items  map[string]DataSource
	logger logger.ILogger
}

// NewDataSourceStore 创建文件存储的数据源库（单机与单测用）
//
// baseDir 为空时只存内存，进程重启即丢（只读容器或临时调试场景）
func NewDataSourceStore(baseDir string, key []byte, log logger.ILogger) *DataSourceStore {
	path := ""
	if baseDir != "" {
		path = filepath.Join(baseDir, "datasources.json")
	}
	return newDataSourceStore(repo.NewFileDocument(path), key, log)
}

// NewDocumentStore 由具体存储实现构造数据源库（装配层按是否配置数据库选择文档实现）
//
// [EN] Builds the data source store from a document implementation chosen by the assembly layer.
func NewDocumentStore(docs repo.Document, key []byte, log logger.ILogger) *DataSourceStore {
	return newDataSourceStore(docs, key, log)
}

// newDataSourceStore 由具体存储实现构造数据源库
func newDataSourceStore(docs repo.Document, key []byte, log logger.ILogger) *DataSourceStore {
	if log == nil {
		log = logger.NewEmptyLogger()
	}
	store := &DataSourceStore{
		items:  make(map[string]DataSource),
		docs:   docs,
		key:    key,
		logger: log,
	}
	store.load()
	return store
}

// load 读取已保存的数据源，不存在视为空清单
func (s *DataSourceStore) load() {
	data, err := s.docs.Load(context.Background())
	if err != nil {
		s.logger.WarnKV("读取公共数据源失败", "location", s.docs.Location(), "error", err)
		return
	}
	if data == "" {
		return
	}

	var items []DataSource
	if err := json.Unmarshal([]byte(data), &items); err != nil {
		s.logger.WarnKV("解析公共数据源失败", "location", s.docs.Location(), "error", err)
		return
	}
	for _, item := range items {
		if item.Name == "" {
			continue
		}
		// 内存里始终保留明文：试连、编辑、装配都要用真实连接参数
		if err := config.OpenConnFields(&item.ConnConfig, s.key); err != nil {
			s.logger.WarnKV("公共数据源解密失败，已跳过", "name", item.Name, "error", err)
			continue
		}
		s.items[item.Name] = item
	}
}

// persistLocked 保存，调用方需持锁
//
// 保存前逐条加密：库里与文件里都不会出现明文密码与 DSN
func (s *DataSourceStore) persistLocked() error {
	items := s.snapshotLocked()
	for i := range items {
		if err := config.SealConnFields(&items[i].ConnConfig, s.key); err != nil {
			return fmt.Errorf("加密数据源 %q 失败: %w", items[i].Name, err)
		}
	}
	data, err := json.MarshalIndent(items, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化数据源失败: %w", err)
	}
	if err := s.docs.Save(context.Background(), string(data)); err != nil {
		return fmt.Errorf("保存公共数据源失败: %w", err)
	}
	return nil
}

// snapshotLocked 拷贝一份按名称排序的快照，调用方需持锁
func (s *DataSourceStore) snapshotLocked() []DataSource {
	items := make([]DataSource, 0, len(s.items))
	for _, item := range s.items {
		items = append(items, item)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	return items
}

// List 返回全部数据源（按名称排序）
func (s *DataSourceStore) List() []DataSource {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.snapshotLocked()
}

// Get 按名称取一个数据源
func (s *DataSourceStore) Get(name string) (DataSource, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	item, ok := s.items[name]
	return item, ok
}

// Upsert 新增或覆盖一个数据源
func (s *DataSourceStore) Upsert(item DataSource) (DataSource, error) {
	item.Name = strings.TrimSpace(item.Name)
	if item.Name == "" {
		return DataSource{}, fmt.Errorf("数据源名称不能为空")
	}
	if len(item.Name) > 64 {
		return DataSource{}, fmt.Errorf("数据源名称不能超过 64 个字符")
	}
	item.Type = strings.ToLower(strings.TrimSpace(item.Type))
	if err := item.Validate(item.Name); err != nil {
		return DataSource{}, err
	}
	item.UpdatedAt = time.Now()

	s.mu.Lock()
	defer s.mu.Unlock()
	s.items[item.Name] = item
	if err := s.persistLocked(); err != nil {
		return DataSource{}, err
	}
	return item, nil
}

// Delete 删除数据源
func (s *DataSourceStore) Delete(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.items[name]; !ok {
		return fmt.Errorf("数据源 %q 不存在", name)
	}
	delete(s.items, name)
	return s.persistLocked()
}

// TestDataSource 试连一个数据源
//
// 返回结果而不是 error：试连失败是预期内的操作结果（地址写错、密码没配），
// 界面要展示原因，不该变成 500
func TestDataSource(ctx context.Context, item DataSource) DataSourceTestResult {
	start := time.Now()
	if err := testDataSource(ctx, item); err != nil {
		return DataSourceTestResult{
			OK:        false,
			Message:   err.Error(),
			LatencyMs: float64(time.Since(start).Microseconds()) / 1000,
		}
	}
	return DataSourceTestResult{
		OK:        true,
		Message:   "连接成功",
		LatencyMs: float64(time.Since(start).Microseconds()) / 1000,
	}
}

func testDataSource(ctx context.Context, item DataSource) error {
	ctx, cancel := context.WithTimeout(ctx, DefaultDataSourceTestTimeout)
	defer cancel()

	switch strings.ToLower(strings.TrimSpace(item.Type)) {
	case string(config.ProcessorTypeSQL):
		return testSQL(ctx, item)
	case string(config.ProcessorTypeRedis):
		return testRedis(ctx, item)
	case string(config.ProcessorTypeKafka):
		return testKafka(ctx, item)
	default:
		return fmt.Errorf("不支持的数据源类型 %q（支持 sql/redis/kafka）", item.Type)
	}
}

func testSQL(ctx context.Context, item DataSource) error {
	dsn, err := item.SQLDSN()
	if err != nil {
		return err
	}
	db, err := sql.Open(item.SQLDriver(), dsn)
	if err != nil {
		return fmt.Errorf("打开数据库失败: %w", err)
	}
	defer db.Close()

	if err := db.PingContext(ctx); err != nil {
		return fmt.Errorf("连接数据库失败: %w", err)
	}

	// Ping 只验证握手，查询才能验证账号有读权限、库真的存在
	var probe int
	if err := db.QueryRowContext(ctx, "SELECT 1").Scan(&probe); err != nil {
		return fmt.Errorf("执行 SELECT 1 失败: %w", err)
	}
	if probe != 1 {
		return fmt.Errorf("SELECT 1 返回值异常: %d", probe)
	}
	return nil
}

func testRedis(ctx context.Context, item DataSource) error {
	addr, err := config.ExpandEnv(item.Addr)
	if err != nil {
		return fmt.Errorf("addr 解析失败: %w", err)
	}
	password, err := config.ExpandEnv(item.Password)
	if err != nil {
		return fmt.Errorf("password 解析失败: %w", err)
	}

	options := &redis.Options{Addr: addr, Username: item.Username, Password: password, DB: item.DB}
	if item.TLS {
		options.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	}
	client := redis.NewClient(options)
	defer client.Close()

	if err := client.Ping(ctx).Err(); err != nil {
		return fmt.Errorf("redis PING 失败: %w", err)
	}
	return nil
}

func testKafka(ctx context.Context, item DataSource) error {
	if len(item.Brokers) == 0 {
		return fmt.Errorf("brokers 不能为空")
	}
	options := []kgo.Opt{kgo.SeedBrokers(item.Brokers...)}
	if item.ClientID != "" {
		options = append(options, kgo.ClientID(item.ClientID))
	}
	if item.TLS {
		options = append(options, kgo.DialTLSConfig(&tls.Config{MinVersion: tls.VersionTLS12}))
	}
	if strings.EqualFold(item.SASLMechanism, "plain") && item.Username != "" {
		password, err := config.ExpandEnv(item.Password)
		if err != nil {
			return fmt.Errorf("password 解析失败: %w", err)
		}
		options = append(options, kgo.SASL(plain.Auth{User: item.Username, Pass: password}.AsMechanism()))
	}

	client, err := kgo.NewClient(options...)
	if err != nil {
		return fmt.Errorf("创建 kafka 客户端失败: %w", err)
	}
	defer client.Close()

	// Ping 会真正拉到 broker 元数据，能覆盖「地址通但集群名不对」这类问题
	if err := client.Ping(ctx); err != nil {
		return fmt.Errorf("kafka 元数据请求失败: %w", err)
	}
	return nil
}
