/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 10:30:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 10:30:00
 * @FilePath: \go-stress\executor\processor.go
 * @Description: 前置/后置处理器执行器（SQL / Redis / Kafka）
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package executor

import (
	"context"
	"crypto/tls"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/redis/go-redis/v9"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/sasl/plain"

	_ "github.com/go-sql-driver/mysql" // MySQL 驱动
	_ "github.com/lib/pq"              // PostgreSQL 驱动
)

// 处理器写入的响应上下文变量名
//
// 后置处理器经常要「把这条响应写进缓存/消息队列」，因此执行前把响应体与状态码
// 以固定变量名注入，配置里写 {{.response_body}} 即可，无需再配一遍提取器
const (
	ProcessorVarResponseBody   = "response_body"
	ProcessorVarResponseStatus = "response_status"
)

// redisForbiddenCommands 禁止执行的 Redis 管理类命令
//
// 处理器跑在压测机上、配置由使用者编写，放开命令是为了覆盖压测数据准备的各种
// 写法；但 FLUSHALL 这类一旦笔误就把被测缓存清空，代价远大于便利
var redisForbiddenCommands = map[string]struct{}{
	"FLUSHALL": {}, "FLUSHDB": {}, "SHUTDOWN": {}, "DEBUG": {},
	"SLAVEOF": {}, "REPLICAOF": {}, "CONFIG": {}, "MODULE": {},
	"SCRIPT": {}, "MIGRATE": {}, "SAVE": {}, "BGSAVE": {},
}

// ProcessorRunner 前后置处理器执行器
//
// 生命周期跟随一次压测：连接按名懒建、全部 Worker 共享，Close 时统一释放
// 未配置任何处理器时 Enabled 为 false，Worker 上的调用是纯函数调用级别的开销
type ProcessorRunner struct {
	cfg    *config.Config
	logger logger.ILogger

	mu           sync.Mutex
	closed       bool
	sqlDBs       map[string]*sql.DB
	redisCons    map[string]*redis.Client
	kafkaClients map[string]*kgo.Client
	total        int

	// injectBody 后置处理器的模板里是否真的引用了 response_body
	//
	// 不再无条件注入：把整个响应体转成字符串是每请求一次的全量拷贝，
	// 大响应下这笔开销比处理器本身还贵，而多数后置处理器只关心状态码或已有变量
	injectBody bool
}

// NewProcessorRunner 创建处理器执行器
func NewProcessorRunner(cfg *config.Config, log logger.ILogger) *ProcessorRunner {
	r := &ProcessorRunner{
		cfg:          cfg,
		logger:       log,
		sqlDBs:       make(map[string]*sql.DB),
		redisCons:    make(map[string]*redis.Client),
		kafkaClients: make(map[string]*kgo.Client),
	}
	if cfg != nil {
		r.total = len(cfg.PreProcessors) + len(cfg.PostProcessors)
		for i := range cfg.APIs {
			r.total += len(cfg.APIs[i].PreProcessors) + len(cfg.APIs[i].PostProcessors)
		}
		r.injectBody = needsResponseBody(cfg.PostProcessors)
		if !r.injectBody {
			for i := range cfg.APIs {
				if needsResponseBody(cfg.APIs[i].PostProcessors) {
					r.injectBody = true
					break
				}
			}
		}
	}
	return r
}

// needsResponseBody 判断这批处理器的模板是否引用了 response_body
func needsResponseBody(processors []config.ProcessorConfig) bool {
	for i := range processors {
		processor := &processors[i]
		if strings.Contains(processor.Query, ProcessorVarResponseBody) ||
			strings.Contains(processor.Value, ProcessorVarResponseBody) ||
			strings.Contains(processor.Key, ProcessorVarResponseBody) ||
			strings.Contains(processor.Topic, ProcessorVarResponseBody) {
			return true
		}
		for _, arg := range processor.Args {
			if strings.Contains(arg, ProcessorVarResponseBody) {
				return true
			}
		}
	}
	return false
}

// Enabled 是否存在任何处理器（nil 安全）
func (r *ProcessorRunner) Enabled() bool {
	return r != nil && r.total > 0
}

// Run 执行指定阶段的所有处理器
//
// vars 为本次请求可用的变量表（提取变量 + 处理器输出）；replacer 负责把处理器
// 里写的 {{变量}}/{{函数}} 渲染成实际值返回非 nil 表示有处理器按 stop 策略失败，
// 调用方应终止本次请求
func (r *ProcessorRunner) Run(ctx context.Context, phase config.ProcessorPhase, api *APIConfig,
	vars map[string]string, replacer *VariableReplacer) error {
	if r == nil || r.cfg == nil {
		return nil
	}
	list := r.processorsFor(phase, api)
	if len(list) == 0 {
		return nil
	}

	for i := range list {
		p := &list[i]
		if !p.IsEnabled() {
			continue
		}
		if err := r.runOne(ctx, p, vars, replacer); err != nil {
			// 父 ctx 已结束：本轮压测到点或被人为中断，处理器是被连坐取消的
			// 若当成处理器故障，每轮压测末尾都会凭空多出几条失败请求
			if ctx.Err() != nil {
				return nil
			}
			label := phaseLabel(phase)
			if p.ErrorPolicy() == config.ProcessorErrorStop {
				return fmt.Errorf("%s处理器 [%s] 执行失败: %w", label, p.DisplayName(), err)
			}
			r.logger.Warnf("⚠️  %s处理器 [%s] 执行失败（已按 continue 继续）: %v", label, p.DisplayName(), err)
		}
	}
	return nil
}

// SeedResponse 注入响应上下文变量，返回还原用的函数
//
// 只在存在后置处理器时调用；返回的还原函数把 map 恢复原状，避免一个大响应体
// 被变量表长期持有模板没有引用 response_body 时只注入状态码，不做整串拷贝
func (r *ProcessorRunner) SeedResponse(vars map[string]string, resp *Response) func() {
	if r == nil || vars == nil || resp == nil {
		return func() {}
	}
	prevStatus, hadStatus := vars[ProcessorVarResponseStatus]
	vars[ProcessorVarResponseStatus] = strconv.Itoa(resp.StatusCode)

	if !r.injectBody {
		return func() { restoreVar(vars, ProcessorVarResponseStatus, prevStatus, hadStatus) }
	}

	prevBody, hadBody := vars[ProcessorVarResponseBody]
	vars[ProcessorVarResponseBody] = string(resp.Body)

	return func() {
		restoreVar(vars, ProcessorVarResponseBody, prevBody, hadBody)
		restoreVar(vars, ProcessorVarResponseStatus, prevStatus, hadStatus)
	}
}

func restoreVar(vars map[string]string, key, prev string, existed bool) {
	if existed {
		vars[key] = prev
		return
	}
	delete(vars, key)
}

// HasPhase 指定阶段是否存在处理器（用于跳过不必要的响应注入）
func (r *ProcessorRunner) HasPhase(phase config.ProcessorPhase) bool {
	if r == nil || r.cfg == nil {
		return false
	}
	switch phase {
	case config.ProcessorPhasePre:
		return len(r.cfg.PreProcessors) > 0 || r.hasAPIPhase(phase)
	case config.ProcessorPhasePost:
		return len(r.cfg.PostProcessors) > 0 || r.hasAPIPhase(phase)
	}
	return false
}

func (r *ProcessorRunner) hasAPIPhase(phase config.ProcessorPhase) bool {
	for i := range r.cfg.APIs {
		if phase == config.ProcessorPhasePre && len(r.cfg.APIs[i].PreProcessors) > 0 {
			return true
		}
		if phase == config.ProcessorPhasePost && len(r.cfg.APIs[i].PostProcessors) > 0 {
			return true
		}
	}
	return false
}

// processorsFor 组合顶层与 API 级处理器（顶层在前，与 JMeter 的作用域一致）
func (r *ProcessorRunner) processorsFor(phase config.ProcessorPhase, api *APIConfig) []config.ProcessorConfig {
	global := r.cfg.PreProcessors
	var own []config.ProcessorConfig
	if api != nil {
		if phase == config.ProcessorPhasePost {
			global, own = r.cfg.PostProcessors, api.PostProcessors
		} else {
			own = api.PreProcessors
		}
	} else if phase == config.ProcessorPhasePost {
		global = r.cfg.PostProcessors
	}

	switch {
	case len(own) == 0:
		return global
	case len(global) == 0:
		return own
	}
	merged := make([]config.ProcessorConfig, 0, len(global)+len(own))
	merged = append(merged, global...)
	return append(merged, own...)
}

func phaseLabel(phase config.ProcessorPhase) string {
	if phase == config.ProcessorPhasePost {
		return "后置"
	}
	return "前置"
}

// runOne 执行单条处理器
func (r *ProcessorRunner) runOne(ctx context.Context, p *config.ProcessorConfig,
	vars map[string]string, replacer *VariableReplacer) error {
	runCtx, cancel := context.WithTimeout(ctx, p.EffortTimeout())
	defer cancel()

	conn, ok := r.cfg.Connections[p.Connection]
	if !ok {
		return fmt.Errorf("连接 %q 不存在", p.Connection)
	}

	switch p.Type {
	case config.ProcessorTypeSQL:
		return r.runSQL(runCtx, p, conn, vars, replacer)
	case config.ProcessorTypeRedis:
		return r.runRedis(runCtx, p, conn, vars, replacer)
	case config.ProcessorTypeKafka:
		return r.runKafka(runCtx, p, conn, vars, replacer)
	}
	return fmt.Errorf("不支持的处理器类型 %q", p.Type)
}

// runSQL 执行查询并把结果写入变量
func (r *ProcessorRunner) runSQL(ctx context.Context, p *config.ProcessorConfig,
	conn config.ConnConfig, vars map[string]string, replacer *VariableReplacer) error {
	db, err := r.sqlDB(conn, p.Connection)
	if err != nil {
		return err
	}

	query := strings.TrimSpace(replacer.ReplaceString(p.Query))
	if query == "" {
		return fmt.Errorf("SQL 语句为空")
	}

	rows, err := db.QueryContext(ctx, query)
	if err != nil {
		return fmt.Errorf("执行 SQL 失败: %w", err)
	}
	defer rows.Close()

	cols, err := rows.Columns()
	if err != nil {
		return fmt.Errorf("读取结果列失败: %w", err)
	}

	limit := p.RowsLimit()
	records := make([]map[string]any, 0, 1)
	for rows.Next() {
		if limit > 0 && len(records) >= limit {
			break
		}
		values := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range values {
			ptrs[i] = &values[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return fmt.Errorf("读取结果行失败: %w", err)
		}
		record := make(map[string]any, len(cols))
		for i, col := range cols {
			record[col] = normalizeSQLValue(values[i])
		}
		records = append(records, record)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("遍历结果集失败: %w", err)
	}

	if len(records) == 0 {
		// 查不到数据本身不算故障：压测脚本经常用「查不到就走默认值」的写法，
		// 这里只把变量置空并留一条线索，是否算失败交给 on_error 与断言去判断
		if p.Output != "" {
			vars[p.Output] = ""
		}
		r.logger.Debugf("SQL 处理器 [%s] 未返回数据", p.DisplayName())
		return nil
	}

	if p.Output != "" {
		vars[p.Output] = sqlResultString(records)
	}
	for _, col := range p.OutputVariables {
		col = strings.TrimSpace(col)
		if col == "" {
			continue
		}
		value, ok := records[0][col]
		if !ok {
			r.logger.Warnf("⚠️  SQL 处理器 [%s] 结果中没有列 %q（可用列: %s）",
				p.DisplayName(), col, strings.Join(cols, ", "))
			continue
		}
		vars[col] = stringifyValue(value)
	}
	return nil
}

// runRedis 执行 Redis 命令并把返回值写入变量
func (r *ProcessorRunner) runRedis(ctx context.Context, p *config.ProcessorConfig,
	conn config.ConnConfig, vars map[string]string, replacer *VariableReplacer) error {
	command := strings.ToUpper(strings.TrimSpace(p.Command))
	if command == "" {
		return fmt.Errorf("redis 命令为空")
	}
	if _, forbidden := redisForbiddenCommands[command]; forbidden {
		return fmt.Errorf("禁止执行管理类 redis 命令 %s", command)
	}

	client, err := r.redisClient(conn, p.Connection)
	if err != nil {
		return err
	}

	args := make([]any, 0, len(p.Args)+1)
	args = append(args, command)
	for _, arg := range p.Args {
		args = append(args, replacer.ReplaceString(arg))
	}

	value, err := client.Do(ctx, args...).Result()
	if errors.Is(err, redis.Nil) {
		// 键不存在：与 JMeter 的 Redis 取值一致，视为空值而不是失败
		if p.Output != "" {
			vars[p.Output] = ""
		}
		r.logger.Debugf("Redis 处理器 [%s] 未命中", p.DisplayName())
		return nil
	}
	if err != nil {
		return fmt.Errorf("执行 Redis 命令 %s 失败: %w", command, err)
	}

	if p.Output != "" {
		vars[p.Output] = stringifyValue(value)
	}
	return nil
}

// runKafka 发送或取回 Kafka 消息
func (r *ProcessorRunner) runKafka(ctx context.Context, p *config.ProcessorConfig,
	conn config.ConnConfig, vars map[string]string, replacer *VariableReplacer) error {
	topic := strings.TrimSpace(replacer.ReplaceString(p.Topic))
	if topic == "" {
		return fmt.Errorf("kafka topic 为空")
	}

	if p.Mode == config.KafkaModeConsume {
		return r.consumeKafka(ctx, p, conn, topic, vars)
	}
	return r.produceKafka(ctx, p, conn, topic, replacer)
}

func (r *ProcessorRunner) produceKafka(ctx context.Context, p *config.ProcessorConfig,
	conn config.ConnConfig, topic string, replacer *VariableReplacer) error {
	client, err := r.kafkaProducer(conn, p.Connection)
	if err != nil {
		return err
	}

	record := &kgo.Record{Topic: topic, Value: []byte(replacer.ReplaceString(p.Value))}
	if p.Key != "" {
		record.Key = []byte(replacer.ReplaceString(p.Key))
	}

	// ProduceSync 会等到 broker 确认（含重试），后置处理器写入失败要能被感知，
	// 否则「以为投递成功、实际全丢」在压测报告里毫无痕迹
	if err := client.ProduceSync(ctx, record).FirstErr(); err != nil {
		return fmt.Errorf("发送 Kafka 消息失败: %w", err)
	}
	return nil
}

func (r *ProcessorRunner) consumeKafka(ctx context.Context, p *config.ProcessorConfig,
	conn config.ConnConfig, topic string, vars map[string]string) error {
	client, err := r.kafkaConsumer(conn, p.Connection, topic)
	if err != nil {
		return err
	}

	want := p.ReadCount
	if want <= 0 {
		want = 1
	}
	messages := make([]string, 0, want)
	for len(messages) < want {
		fetches := client.PollFetches(ctx)
		if errs := fetches.Errors(); len(errs) > 0 {
			if ctx.Err() == nil {
				return fmt.Errorf("拉取 Kafka 消息失败: %v", errs[0].Err)
			}
		}
		fetches.EachRecord(func(record *kgo.Record) {
			if len(messages) < want {
				messages = append(messages, string(record.Value))
			}
		})
		if ctx.Err() != nil {
			// 超时前已拿到部分消息就按可用条数返回，一条都没拿到才算失败
			if len(messages) == 0 {
				return fmt.Errorf("在 %s 内未取到 Kafka 消息", p.EffortTimeout())
			}
			break
		}
	}

	if p.Output != "" {
		if len(messages) == 1 {
			vars[p.Output] = messages[0]
		} else {
			payload, err := json.Marshal(messages)
			if err != nil {
				return fmt.Errorf("序列化 Kafka 消息失败: %w", err)
			}
			vars[p.Output] = string(payload)
		}
	}
	return nil
}

// getOrCreate 按 key 取缓存的连接，未命中时在锁内建一次并写回
//
// 建连必须在锁内完成：两个分片同时首次用到同一个 key 时只应建一个客户端，另一个直接复用；
// 执行器关闭后不再新建，避免 Close 之后又冒出没人释放的连接
//
// [EN] Returns the cached connection for key, building it once under the lock on a miss. Building under the lock matters:
// when two shards first use one key at once only one client is built and the other reuses it. A closed runner builds
// nothing, so no connection appears after Close and goes unreleased.
func getOrCreate[T any](r *ProcessorRunner, cache map[string]T, key string, build func() (T, error)) (T, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if existing, ok := cache[key]; ok {
		return existing, nil
	}
	var zero T
	if r.closed {
		return zero, fmt.Errorf("处理器执行器已关闭")
	}
	created, err := build()
	if err != nil {
		return zero, err
	}
	cache[key] = created
	return created, nil
}

// sqlDB 按名取（或懒建）数据库连接池
func (r *ProcessorRunner) sqlDB(conn config.ConnConfig, key string) (*sql.DB, error) {
	return getOrCreate(r, r.sqlDBs, key, func() (*sql.DB, error) {
		dsn, err := conn.SQLDSN()
		if err != nil {
			return nil, fmt.Errorf("连接 %q 的 dsn 解析失败: %w", key, err)
		}

		db, err := sql.Open(conn.SQLDriver(), dsn)
		if err != nil {
			return nil, fmt.Errorf("打开数据库连接 %q 失败: %w", key, err)
		}
		db.SetMaxOpenConns(conn.MaxOpenConns)
		db.SetMaxIdleConns(conn.MaxIdleConns)
		if conn.ConnMaxLifetime > 0 {
			db.SetConnMaxLifetime(conn.ConnMaxLifetime)
		}
		return db, nil
	})
}

// redisClient 按名取（或懒建）Redis 客户端
func (r *ProcessorRunner) redisClient(conn config.ConnConfig, key string) (*redis.Client, error) {
	return getOrCreate(r, r.redisCons, key, func() (*redis.Client, error) {
		addr, err := config.ExpandEnv(conn.Addr)
		if err != nil {
			return nil, fmt.Errorf("连接 %q 的 addr 解析失败: %w", key, err)
		}
		password, err := config.ExpandEnv(conn.Password)
		if err != nil {
			return nil, fmt.Errorf("连接 %q 的 password 解析失败: %w", key, err)
		}

		options := &redis.Options{
			Addr:     addr,
			Username: conn.Username,
			Password: password,
			DB:       conn.DB,
		}
		if conn.TLS {
			options.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12}
		}
		return redis.NewClient(options), nil
	})
}

// kafkaProducer 按名取（或懒建）生产者
func (r *ProcessorRunner) kafkaProducer(conn config.ConnConfig, key string) (*kgo.Client, error) {
	return r.kafkaClient(conn, "produce:"+key)
}

// kafkaConsumer 按连接 + topic 取消费者
//
// 消费者带订阅状态，不同 topic 不能共用一个客户端，故键里带上 topic
func (r *ProcessorRunner) kafkaConsumer(conn config.ConnConfig, key, topic string) (*kgo.Client, error) {
	return r.kafkaClient(conn, "consume:"+key+":"+topic, kgo.ConsumeTopics(topic))
}

func (r *ProcessorRunner) kafkaClient(conn config.ConnConfig, key string, opts ...kgo.Opt) (*kgo.Client, error) {
	return getOrCreate(r, r.kafkaClients, key, func() (*kgo.Client, error) {
		options := []kgo.Opt{kgo.SeedBrokers(conn.Brokers...)}
		if conn.ClientID != "" {
			options = append(options, kgo.ClientID(conn.ClientID))
		}
		if conn.TLS {
			options = append(options, kgo.DialTLSConfig(&tls.Config{MinVersion: tls.VersionTLS12}))
		}
		if strings.EqualFold(conn.SASLMechanism, "plain") && conn.Username != "" {
			password, err := config.ExpandEnv(conn.Password)
			if err != nil {
				return nil, fmt.Errorf("连接 %q 的 password 解析失败: %w", key, err)
			}
			options = append(options, kgo.SASL(plain.Auth{
				User: conn.Username,
				Pass: password,
			}.AsMechanism()))
		}
		options = append(options, opts...)

		client, err := kgo.NewClient(options...)
		if err != nil {
			return nil, fmt.Errorf("创建 Kafka 客户端失败: %w", err)
		}
		return client, nil
	})
}

// Close 释放全部连接
func (r *ProcessorRunner) Close() error {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.closed {
		return nil
	}
	r.closed = true

	var errs []error
	for key, db := range r.sqlDBs {
		if err := db.Close(); err != nil {
			errs = append(errs, fmt.Errorf("关闭数据库连接 %q: %w", key, err))
		}
	}
	for key, client := range r.redisCons {
		if err := client.Close(); err != nil {
			errs = append(errs, fmt.Errorf("关闭 Redis 连接 %q: %w", key, err))
		}
	}
	for _, client := range r.kafkaClients {
		client.Close()
	}
	clear(r.sqlDBs)
	clear(r.redisCons)
	clear(r.kafkaClients)

	return errors.Join(errs...)
}

// normalizeSQLValue 把驱动返回的原始值整理成可序列化的类型
func normalizeSQLValue(value any) any {
	switch v := value.(type) {
	case nil:
		return ""
	case []byte:
		return string(v)
	case time.Time:
		return v.Format(time.RFC3339Nano)
	default:
		return v
	}
}

// sqlResultString 把结果行序列化成变量值
//
// 单行单列的查询压测里最常见（取一个 token / 一个 id），此时直接给标量，
// 变量拼进 URL 时才不会带上一层 JSON 引号；单行多列给对象，多行给数组
func sqlResultString(records []map[string]any) string {
	if len(records) == 1 {
		if len(records[0]) == 1 {
			for _, value := range records[0] {
				return stringifyValue(value)
			}
		}
		payload, err := json.Marshal(records[0])
		if err != nil {
			return ""
		}
		return string(payload)
	}
	payload, err := json.Marshal(records)
	if err != nil {
		return ""
	}
	return string(payload)
}

// stringifyValue 把任意值转成变量表里的字符串
func stringifyValue(value any) string {
	switch v := value.(type) {
	case nil:
		return ""
	case string:
		return v
	case []byte:
		return string(v)
	case int:
		return strconv.Itoa(v)
	case int64:
		return strconv.FormatInt(v, 10)
	case uint64:
		return strconv.FormatUint(v, 10)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(v)
	case time.Time:
		return v.Format(time.RFC3339Nano)
	case []any, []string, map[string]any:
		payload, err := json.Marshal(v)
		if err != nil {
			return fmt.Sprint(v)
		}
		return string(payload)
	default:
		return fmt.Sprint(v)
	}
}
