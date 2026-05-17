/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\repository\repository_db.go
 * @Description: 控制台资产仓储：连接、连接池与分层 schema
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */

// Package repository 提供控制台资产的持久化仓储（PostgreSQL）
//
// 按数仓的分层思路组织，三层职责不混：
//
//	ops —— 明细层：控制台直接读写的业务实体（目录、用例、计划、运行记录），
//	       一条记录对应一个业务对象，写操作即时生效
//	dw  —— 维度/事实层：运行结束后由 ETL 落库，只追加不修改，
//	       维度存「标签」，事实存「一次压测的度量」，聚合到这层才算数
//	ads —— 应用层：视图形式给控制台出 KPI 与趋势，不落地原始数据
//
// 这样控制台的增删改查不会被报表查询拖慢，报表也不会因为业务表结构调整而重写。
// 表结构在 internal/model，本包只负责读写
//
// [EN] Package repository is the PostgreSQL persistence layer of console assets.
// [EN] It follows the warehouse layering above, while table structures live in
// [EN] internal/model so this package only owns reads and writes.
package repository

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/kamalyes/go-logger"
	gormlogger "gorm.io/gorm/logger"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// DB 控制台数据库句柄
type DB struct {
	*gorm.DB
	logger logger.ILogger
}

// Open 连接 PostgreSQL 并完成迁移
//
// 连接串为空直接报错：配置了 PG 就是硬依赖，不做「连不上就退回文件」的静默降级，
// 否则一半数据进库、一半数据在盘上，排查起来比启动失败难得多
func Open(dsn string, log logger.ILogger) (*DB, error) {
	dsn = strings.TrimSpace(dsn)
	if dsn == "" {
		return nil, fmt.Errorf("数据库连接串为空")
	}
	if log == nil {
		log = logger.NewEmptyLogger()
	}

	gdb, err := gorm.Open(postgres.Open(dsn), &gorm.Config{
		// 只打印慢查询与错误：控制台高频轮询不适合全量 SQL 日志
		Logger:  gormlogger.Default.LogMode(gormlogger.Warn),
		NowFunc: func() time.Time { return time.Now() },
	})
	if err != nil {
		return nil, fmt.Errorf("连接 PostgreSQL 失败: %w", err)
	}

	sqlDB, err := gdb.DB()
	if err != nil {
		return nil, fmt.Errorf("获取数据库连接池失败: %w", err)
	}
	// 控制台是读多写少：连接不必太多，但要能扛住页面轮询
	sqlDB.SetMaxOpenConns(20)
	sqlDB.SetMaxIdleConns(5)
	sqlDB.SetConnMaxLifetime(time.Hour)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := sqlDB.PingContext(ctx); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("PostgreSQL 不可用: %w", err)
	}

	db := &DB{DB: gdb, logger: log}
	if err := db.migrate(); err != nil {
		_ = sqlDB.Close()
		return nil, err
	}
	return db, nil
}

// Ping 健康检查用
func (db *DB) Ping(ctx context.Context) error {
	sqlDB, err := db.DB.DB()
	if err != nil {
		return err
	}
	return sqlDB.PingContext(ctx)
}

// Close 关闭连接池
func (db *DB) Close() error {
	if db == nil || db.DB == nil {
		return nil
	}
	sqlDB, err := db.DB.DB()
	if err != nil {
		return err
	}
	return sqlDB.Close()
}

// Logger 返回绑定的日志器
func (db *DB) Logger() logger.ILogger { return db.logger }
