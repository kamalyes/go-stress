/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 10:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 10:00:00
 * @FilePath: \go-stress\config\processor.go
 * @Description: 前置/后置处理器配置（对齐 JMeter 的 Pre/Post Processor 语义）
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"
)

// ProcessorType 处理器类型
type ProcessorType string

const (
	ProcessorTypeSQL   ProcessorType = "sql"   // 关系库：查表/写库
	ProcessorTypeRedis ProcessorType = "redis" // 缓存：取/存键值
	ProcessorTypeKafka ProcessorType = "kafka" // 消息：发消息/取消息
)

// ProcessorPhase 处理器执行阶段
type ProcessorPhase string

const (
	ProcessorPhasePre  ProcessorPhase = "pre"  // 请求发出前执行
	ProcessorPhasePost ProcessorPhase = "post" // 请求（含提取器）结束后执行
)

// ProcessorErrorPolicy 处理器失败后的策略
type ProcessorErrorPolicy string

const (
	// ProcessorErrorContinue 记录告警后继续，本次请求照常发出
	//
	// 默认值：压测链路上的取数失败不应该让压测本身停下来，
	// 否则一个未命中的缓存键就会把整轮压测打成 0 吞吐
	ProcessorErrorContinue ProcessorErrorPolicy = "continue"
	// ProcessorErrorStop 终止本次请求并按失败计
	ProcessorErrorStop ProcessorErrorPolicy = "stop"
)

// KafkaProcessorMode Kafka 处理器的工作模式
type KafkaProcessorMode string

const (
	KafkaModeProduce KafkaProcessorMode = "produce" // 发消息（默认）
	KafkaModeConsume KafkaProcessorMode = "consume" // 取消息写入变量
)

// 处理器默认值
const (
	// DefaultProcessorTimeout 单个处理器的默认超时
	DefaultProcessorTimeout = 3 * time.Second
	// DefaultProcessorMaxRows SQL 默认只取回第一行，避免全表结果撑爆内存
	DefaultProcessorMaxRows = 1
)

// ConnConfig 数据源连接配置
//
// 连接按 type 分派字段，与处理器解耦：同一份 Redis 连接可以被多条
// 前置/后置处理器复用，不必每条处理器都写一遍地址与密码
// 密码等敏感项支持 ${ENV} 引用环境变量，避免明文落在配置里
type ConnConfig struct {
	// Type 连接类型：sql | redis | kafka
	Type string `json:"type" yaml:"type"`

	// SQL（type=sql）
	Driver          string        `json:"driver,omitempty" yaml:"driver,omitempty"`                       // mysql | postgres，留空按 DSN 前缀推断
	DSN             string        `json:"dsn,omitempty" yaml:"dsn,omitempty"`                             // 数据源地址，支持 ${ENV}
	MaxOpenConns    int           `json:"max_open_conns,omitempty" yaml:"max_open_conns,omitempty"`       // 连接池上限，默认 4
	MaxIdleConns    int           `json:"max_idle_conns,omitempty" yaml:"max_idle_conns,omitempty"`       // 空闲连接数，默认 2
	ConnMaxLifetime time.Duration `json:"conn_max_lifetime,omitempty" yaml:"conn_max_lifetime,omitempty"` // 连接最长存活时间

	// Redis（type=redis）
	Addr     string `json:"addr,omitempty" yaml:"addr,omitempty"`         // host:port
	Username string `json:"username,omitempty" yaml:"username,omitempty"` // ACL 用户名（可选）
	Password string `json:"password,omitempty" yaml:"password,omitempty"` // 密码，支持 ${ENV}
	DB       int    `json:"db,omitempty" yaml:"db,omitempty"`             // 库序号
	TLS      bool   `json:"tls,omitempty" yaml:"tls,omitempty"`           // 是否启用 TLS

	// Kafka（type=kafka）
	Brokers       []string `json:"brokers,omitempty" yaml:"brokers,omitempty"`               // broker 列表
	ClientID      string   `json:"client_id,omitempty" yaml:"client_id,omitempty"`           // 客户端标识
	SASLMechanism string   `json:"sasl_mechanism,omitempty" yaml:"sasl_mechanism,omitempty"` // plain
}

// Validate 校验连接配置
func (c *ConnConfig) Validate(key string) error {
	if c == nil {
		return fmt.Errorf("connections.%s 不能为空", key)
	}
	switch strings.ToLower(c.Type) {
	case string(ProcessorTypeSQL):
		if strings.TrimSpace(c.DSN) == "" {
			return fmt.Errorf("connections.%s.dsn 不能为空", key)
		}
		if driver := strings.ToLower(strings.TrimSpace(c.Driver)); driver != "" &&
			driver != "mysql" && driver != "postgres" {
			return fmt.Errorf("connections.%s.driver 只支持 mysql/postgres，收到 %q", key, c.Driver)
		}
	case string(ProcessorTypeRedis):
		if strings.TrimSpace(c.Addr) == "" {
			return fmt.Errorf("connections.%s.addr 不能为空", key)
		}
	case string(ProcessorTypeKafka):
		if len(c.Brokers) == 0 {
			return fmt.Errorf("connections.%s.brokers 不能为空", key)
		}
	default:
		return fmt.Errorf("connections.%s.type 只支持 sql/redis/kafka，收到 %q", key, c.Type)
	}
	return nil
}

// SQLDriver 返回实际使用的驱动名（未显式指定时按 DSN 前缀推断）
func (c *ConnConfig) SQLDriver() string {
	if d := strings.ToLower(strings.TrimSpace(c.Driver)); d != "" {
		return d
	}
	dsn := strings.ToLower(strings.TrimSpace(c.DSN))
	switch {
	case strings.HasPrefix(dsn, "postgres://"), strings.HasPrefix(dsn, "postgresql://"):
		return "postgres"
	default:
		return "mysql"
	}
}

// SQLDSN 展开环境变量并归一化成驱动认识的连接串
//
// 集中在这里：执行器连库、Master 试连校验走的是同一份转换逻辑，
// 否则「界面上试连通过、压测时连不上」这种事一定会发生
func (c *ConnConfig) SQLDSN() (string, error) {
	dsn, err := ExpandEnv(c.DSN)
	if err != nil {
		return "", err
	}
	return NormalizeSQLDSN(c.SQLDriver(), dsn), nil
}

// NormalizeSQLDSN 把 URL 形态的 DSN 转成驱动认识的写法
//
// mysql://user:pass@host:3306/db 这类写法比 go-sql-driver 原生的
// user:pass@tcp(host:3306)/db 好记，也让「连接串」在界面上与 Redis/Kafka 一致
func NormalizeSQLDSN(driver, dsn string) string {
	if driver != "mysql" || !strings.HasPrefix(strings.ToLower(dsn), "mysql://") {
		return dsn
	}
	u, err := url.Parse(dsn)
	if err != nil {
		return dsn
	}

	auth := ""
	if u.User != nil {
		auth = u.User.Username()
		if password, ok := u.User.Password(); ok {
			auth += ":" + password
		}
		auth += "@"
	}

	host := u.Host
	if host != "" && !strings.Contains(host, ":") {
		host += ":3306"
	}

	normalized := fmt.Sprintf("%stcp(%s)%s", auth, host, u.Path)
	if u.RawQuery != "" {
		normalized += "?" + u.RawQuery
	}
	return normalized
}

// ProcessorConfig 前置/后置处理器配置
type ProcessorConfig struct {
	Name    string        `json:"name,omitempty" yaml:"name,omitempty"`       // 处理器名称（日志用）
	Type    ProcessorType `json:"type" yaml:"type"`                           // sql | redis | kafka
	Enabled *bool         `json:"enabled,omitempty" yaml:"enabled,omitempty"` // 是否启用，留空为启用
	// Connection 引用顶层 connections 的键
	Connection string `json:"connection" yaml:"connection"`
	// Timeout 单次执行超时，留空取 DefaultProcessorTimeout
	Timeout time.Duration `json:"timeout,omitempty" yaml:"timeout,omitempty"`
	// OnError 失败策略：continue（默认）| stop
	OnError ProcessorErrorPolicy `json:"on_error,omitempty" yaml:"on_error,omitempty"`
	// Output 结果写入的变量名
	//
	// SQL 为「全部返回行」的 JSON；Redis 为命令返回值；Kafka 取回的消息内容
	Output string `json:"output,omitempty" yaml:"output,omitempty"`
	// OutputVariables SQL 专用：按列名取值写入同名变量（只取第一行）
	//
	// 对应 JMeter JDBC Request 的 Variable Names，写法一致
	OutputVariables []string `json:"output_variables,omitempty" yaml:"output_variables,omitempty"`
	// MaxRows SQL 最多取回的行数，默认 1，负数表示不限
	MaxRows int `json:"max_rows,omitempty" yaml:"max_rows,omitempty"`

	// SQL（type=sql）
	Query string `json:"query,omitempty" yaml:"query,omitempty"` // 支持 {{变量}} 与 {{函数}} 模板

	// Redis（type=redis）
	Command string   `json:"command,omitempty" yaml:"command,omitempty"` // GET/SET/HGETALL/LPUSH...
	Args    []string `json:"args,omitempty" yaml:"args,omitempty"`       // 命令参数，支持模板

	// Kafka（type=kafka）
	Mode      KafkaProcessorMode `json:"mode,omitempty" yaml:"mode,omitempty"`             // produce（默认）| consume
	Topic     string             `json:"topic,omitempty" yaml:"topic,omitempty"`           // 目标/来源 Topic，支持模板
	Key       string             `json:"key,omitempty" yaml:"key,omitempty"`               // 消息 Key（produce）
	Value     string             `json:"value,omitempty" yaml:"value,omitempty"`           // 消息体（produce），支持模板
	ReadCount int                `json:"read_count,omitempty" yaml:"read_count,omitempty"` // 取消息条数（consume），默认 1
}

// IsEnabled 是否启用（留空视为启用）
func (p *ProcessorConfig) IsEnabled() bool {
	return p != nil && (p.Enabled == nil || *p.Enabled)
}

// DisplayName 日志与报错里用的名字
func (p *ProcessorConfig) DisplayName() string {
	if p == nil {
		return ""
	}
	if strings.TrimSpace(p.Name) != "" {
		return p.Name
	}
	if p.Command != "" {
		return strings.ToUpper(p.Command)
	}
	return string(p.Type)
}

// ErrorPolicy 失败策略，留空按 continue
func (p *ProcessorConfig) ErrorPolicy() ProcessorErrorPolicy {
	if p == nil || p.OnError == "" {
		return ProcessorErrorContinue
	}
	return p.OnError
}

// EffortTimeout 实际生效的超时
func (p *ProcessorConfig) EffortTimeout() time.Duration {
	if p == nil || p.Timeout <= 0 {
		return DefaultProcessorTimeout
	}
	return p.Timeout
}

// RowsLimit 实际生效的取行上限
func (p *ProcessorConfig) RowsLimit() int {
	if p == nil || p.MaxRows == 0 {
		return DefaultProcessorMaxRows
	}
	return p.MaxRows
}

// Normalize 补齐默认值（Loader 在解析后统一调用）
func (p *ProcessorConfig) Normalize() {
	if p == nil {
		return
	}
	if p.Timeout <= 0 {
		p.Timeout = DefaultProcessorTimeout
	}
	if p.OnError == "" {
		p.OnError = ProcessorErrorContinue
	}
	if p.Type == ProcessorTypeKafka {
		if p.Mode == "" {
			p.Mode = KafkaModeProduce
		}
		if p.Mode == KafkaModeConsume && p.ReadCount <= 0 {
			p.ReadCount = 1
		}
	}
	if p.Type == ProcessorTypeSQL && p.MaxRows == 0 {
		p.MaxRows = DefaultProcessorMaxRows
	}
}

// Validate 校验单条处理器配置
func (p *ProcessorConfig) Validate(connections map[string]ConnConfig, field string) error {
	if p == nil {
		return fmt.Errorf("%s 不能为空", field)
	}
	label := fmt.Sprintf("%s（%s）", field, p.DisplayName())

	if strings.TrimSpace(p.Connection) == "" {
		return fmt.Errorf("%s.connection 不能为空", label)
	}
	conn, ok := connections[p.Connection]
	if !ok {
		return fmt.Errorf("%s.connection 引用了不存在的连接 %q", label, p.Connection)
	}
	if err := conn.Validate(p.Connection); err != nil {
		return fmt.Errorf("%s 引用的连接不合法: %w", label, err)
	}

	connType := ProcessorType(strings.ToLower(conn.Type))
	if connType != p.Type {
		return fmt.Errorf("%s.type 与连接 %q 的类型 %s 不一致", label, p.Connection, conn.Type)
	}

	switch p.OnError {
	case "", ProcessorErrorContinue, ProcessorErrorStop:
	default:
		return fmt.Errorf("%s.on_error 只支持 continue/stop，收到 %q", label, p.OnError)
	}

	switch p.Type {
	case ProcessorTypeSQL:
		if strings.TrimSpace(p.Query) == "" {
			return fmt.Errorf("%s.query 不能为空", label)
		}
		if p.Output == "" && len(p.OutputVariables) == 0 {
			return fmt.Errorf("%s 需要 output 或 output_variables 之一，否则取回的数据无处安放", label)
		}
	case ProcessorTypeRedis:
		if strings.TrimSpace(p.Command) == "" {
			return fmt.Errorf("%s.command 不能为空", label)
		}
	case ProcessorTypeKafka:
		if strings.TrimSpace(p.Topic) == "" {
			return fmt.Errorf("%s.topic 不能为空", label)
		}
		switch p.Mode {
		case "", KafkaModeProduce:
			if strings.TrimSpace(p.Value) == "" {
				return fmt.Errorf("%s.value 不能为空（produce 模式必须给出消息体）", label)
			}
		case KafkaModeConsume:
			if strings.TrimSpace(p.Output) == "" {
				return fmt.Errorf("%s.output 不能为空（consume 模式必须指定写入的变量）", label)
			}
		default:
			return fmt.Errorf("%s.mode 只支持 produce/consume，收到 %q", label, p.Mode)
		}
	default:
		return fmt.Errorf("%s.type 只支持 sql/redis/kafka，收到 %q", label, p.Type)
	}
	return nil
}

// NormalizeConnections 连接配置归一化（补池默认值）
func NormalizeConnections(connections map[string]ConnConfig) {
	for key, conn := range connections {
		conn.Type = strings.ToLower(strings.TrimSpace(conn.Type))
		if conn.Type == string(ProcessorTypeSQL) {
			if conn.MaxOpenConns <= 0 {
				conn.MaxOpenConns = 4
			}
			if conn.MaxIdleConns <= 0 {
				conn.MaxIdleConns = 2
			}
		}
		connections[key] = conn
	}
}

// NormalizeProcessors 批量补齐默认值
func NormalizeProcessors(list []ProcessorConfig) {
	for i := range list {
		list[i].Normalize()
	}
}

// ValidateProcessors 校验一组处理器
func ValidateProcessors(connections map[string]ConnConfig, list []ProcessorConfig, field string) error {
	for i := range list {
		if err := list[i].Validate(connections, fmt.Sprintf("%s[%d]", field, i+1)); err != nil {
			return err
		}
	}
	return nil
}

// ExpandEnv 展开 ${ENV} 占位符
//
// 只接受 os.Expand 的两种写法；引用到未定义变量时返回错误而不是静默替换成空串，
// 否则「密码变量名写错」会变成「用空密码连库」，排查时只会看到认证失败
func ExpandEnv(value string) (string, error) {
	if value == "" || !strings.Contains(value, "$") {
		return value, nil
	}
	var missing []string
	expanded := os.Expand(value, func(key string) string {
		v, ok := os.LookupEnv(key)
		if !ok {
			missing = append(missing, key)
			return ""
		}
		return v
	})
	if len(missing) > 0 {
		return "", fmt.Errorf("环境变量未定义: %s", strings.Join(missing, ", "))
	}
	return expanded, nil
}
