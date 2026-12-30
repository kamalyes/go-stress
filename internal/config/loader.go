/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2025-11-20 12:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-01-22 17:15:11
 * @FilePath: \go-stress\config\loader.go
 * @Description: 配置加载器
 *
 * Copyright (c) 2025 by kamalyes, All Rights Reserved.
 */
package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/pkg/cssselect"
	"github.com/kamalyes/go-toolbox/pkg/mathx"
	"gopkg.in/yaml.v3"
)

// Loader 配置加载器
type Loader struct {
	varResolver *VariableResolver
	logger      logger.ILogger
	environment string // environment 命令行指定的环境名，优先于配置里的 environment
}

// WithEnvironment 指定要应用的环境（命令行 -env）
func (l *Loader) WithEnvironment(name string) *Loader {
	l.environment = name
	return l
}

// WithLogger 注入日志器
//
// 加载过程原先用 fmt.Printf 直接写 stdout：那些输出绕过日志级别，-quiet 下照样
// 刷屏，还会和报告表格混在一起默认为空实现，调用方不注入即完全静默
func (l *Loader) WithLogger(log logger.ILogger) *Loader {
	if log != nil {
		l.logger = log
	}
	return l
}

// NewLoader 创建配置加载器
func NewLoader() *Loader {
	return &Loader{
		logger:      logger.NewEmptyLogger(),
		varResolver: NewVariableResolver(),
	}
}

// LoadFromFile 从文件加载配置
//
// 支持 extends 继承：先展开基线（可多级），子配置只写差异；
// 环境地址、默认并发/时长这类每份配置都一样的字段可以收敛到一份基线里
func (l *Loader) LoadFromFile(path string) (*Config, error) {
	data, err := loadConfigDocument(path)
	if err != nil {
		return nil, err
	}

	// 合并后的文档统一是 YAML：JSON 与 YAML 的键值语义一致，
	// 这样多份格式混合的继承链也能落在同一条解码路径上
	config, err := l.LoadFromBytes(data, "yaml")
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	// 脚本文件按配置文件所在目录解析：同一份配置从仓库根目录或配置目录
	// 调起来都必须读到同一段脚本
	//
	// 继承链里的脚本路径已在合并前改成绝对路径，这里主要覆盖子配置自己的引用
	if err := ResolveScriptFiles(config, filepath.Dir(path)); err != nil {
		return nil, err
	}
	return config, nil
}

// LoadFromBytes 从字节数据加载配置（支持 YAML 和 JSON）
func (l *Loader) LoadFromBytes(data []byte, format string) (*Config, error) {
	config := DefaultConfig()

	// 解析配置（支持 yaml/yml/json 格式）
	//
	// 两种格式都开启「拒绝未知字段」：此前未知键被静默丢弃，于是把 max_retries
	// 写成 max_retry、或照着过时文档写一个根本不存在的 storage 段，配置都会
	// 悄无声息地不生效压测跑完了才发现用的不是自己以为的那套参数，
	// 结果已经白跑一轮——宁可启动时就报错
	switch format {
	case "yaml", "yml":
		dec := yaml.NewDecoder(bytes.NewReader(data))
		dec.KnownFields(true)
		if err := dec.Decode(config); err != nil && !errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("解析YAML配置失败: %w", err)
		}
	case "json":
		dec := json.NewDecoder(bytes.NewReader(data))
		dec.DisallowUnknownFields()
		if err := dec.Decode(config); err != nil && !errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("解析JSON配置失败: %w", err)
		}
	default:
		return nil, fmt.Errorf("不支持的配置格式: %s (仅支持yaml/yml/json)", format)
	}

	// gRPC 没有 HTTP 状态码：DefaultConfig 预置的 STATUS_CODE=200 会让每个 gRPC 请求都判失败
	// 没写 verify 时这里清掉；显式写了 STATUS_CODE 同样无意义，一并清掉，其余断言保留
	// [EN] gRPC has no HTTP status, so DefaultConfig's STATUS_CODE=200 would fail every request. Clear it when
	// unset, and also when written explicitly since it means nothing on gRPC; other assertions stay.
	if (config.Protocol == ProtocolGRPC || config.Protocol == ProtocolKafka || config.Protocol == ProtocolRedis || config.Protocol == ProtocolMQTT) &&
		config.Verify != nil && config.Verify.Type == VerifyTypeStatusCode {
		config.Verify = nil
	}

	return l.processConfig(config)
}

// processConfig 处理配置（变量解析、API合并、验证）
func (l *Loader) processConfig(config *Config) (*Config, error) {
	// 只展开一次，避免分布式下发、再次加载时重复执行公共步骤。
	if len(config.PrependAPIs) > 0 {
		names := make(map[string]struct{}, len(config.PrependAPIs))
		for _, api := range config.PrependAPIs {
			if strings.TrimSpace(api.Name) == "" {
				return nil, fmt.Errorf("prepend_apis 中的步骤必须有名称")
			}
			if _, ok := names[api.Name]; ok {
				return nil, fmt.Errorf("prepend_apis 中的步骤名称重复: %s", api.Name)
			}
			names[api.Name] = struct{}{}
		}
		for _, api := range config.APIs {
			if _, ok := names[api.Name]; ok {
				return nil, fmt.Errorf("apis 与 prepend_apis 中的步骤名称重复: %s", api.Name)
			}
		}
		config.APIs = append(config.PrependAPIs, config.APIs...)
		config.PrependAPIs = nil
	}
	// duration 优先于 requests，与 Config.Duration 的字段语义一致
	//
	// DefaultConfig 会给 Requests 一个非零默认值，而 YAML 里只写 duration 时
	// 该默认值仍在，于是「按时长压测」会退化成「按默认请求数压测」——
	// 配置文件写 duration: 30s，实际只发了每并发一个请求
	if config.Duration > 0 {
		config.Requests = 0
	}

	// 环境层：命令行 -env 优先，其次配置里的 environment
	//
	// 必须在 SetVariables 与合并 API 之前完成：地址与变量都要先落定，
	// 否则 API 的 URL 会按配置级 host 拼好，环境里的 host 再改也来不及了
	envName := l.environment
	if envName == "" {
		envName = config.Environment
	}
	if err := ApplyEnvironment(config, envName); err != nil {
		return nil, err
	}
	if envName != "" {
		l.logger.InfoKV("🌐 已应用环境", "environment", envName, "host", config.Host)
	}

	// 设置变量解析器
	//
	// 每次加载都用全新解析器：避免上一次加载的自定义函数残留在同一个 Loader 上；
	// 自定义函数必须先于 SetVariables 注册，变量值里才能调用它们
	l.varResolver = NewVariableResolver()
	if len(config.Functions) > 0 {
		if err := l.varResolver.SetFunctions(config.Functions); err != nil {
			return nil, fmt.Errorf("自定义函数配置错误: %w", err)
		}
	}
	// SetVariables 会在 resolver 内部展开变量值里的模板（{{env "TOKEN"}} 等），
	// config.Variables 本身保持原样：任务配置要序列化下发，展开后的密钥不能进 ConfigData
	l.varResolver.SetVariables(config.Variables)
	config.VarResolver = l.varResolver

	// 连接与前后置处理器补默认值（超时、失败策略、取行上限等）
	NormalizeConnections(config.Connections)
	NormalizeProcessors(config.PreProcessors)
	NormalizeProcessors(config.PostProcessors)
	for i := range config.APIs {
		NormalizeProcessors(config.APIs[i].PreProcessors)
		NormalizeProcessors(config.APIs[i].PostProcessors)
	}

	// 从任务配置里复制出来的连接信息是密文，这里按需解开
	//
	// 分布式下发由 Slave 负责解密；单机想直接跑一份任务配置时走这条路径，
	// 缺少密钥就明确报错，而不是带着 enc:v1: 去连库
	if HasSealedConnections(config) {
		if err := OpenConfigConnections(config, ConnectionKey()); err != nil {
			return nil, fmt.Errorf("连接信息已加密，请配置环境变量 %s（需与 Master 一致）: %w",
				EnvConnectionKey, err)
		}
	}

	// Kafka 协议：kafka.topic / kafka.key 是顶层 topic / key 的等价写法，
	// 统一落到公共字段，后续才能继承到每个 API 并参与变量渲染
	if config.Protocol == ProtocolKafka && config.Kafka != nil {
		if strings.TrimSpace(config.Topic) == "" {
			config.Topic = config.Kafka.Topic
		}
		if strings.TrimSpace(config.Key) == "" {
			config.Key = config.Kafka.Key
		}
	}
	// MQTT 协议：mqtt.topic 同样是顶层 topic 的等价写法
	if config.Protocol == ProtocolMQTT && config.MQTT != nil && strings.TrimSpace(config.Topic) == "" {
		config.Topic = config.MQTT.Topic
	}

	// 合并API配置
	if err := l.mergeAPIsWithCommon(config); err != nil {
		return nil, fmt.Errorf("合并API配置失败: %w", err)
	}

	// gRPC 没有 HTTP 状态码：APIs / hook / setup 上显式写的 STATUS_CODE 断言同样恒失败，统一清掉
	// [EN] gRPC has no HTTP status: drop STATUS_CODE assertions on APIs/hook/setup as well.
	if config.Protocol == ProtocolGRPC {
		clearStatusCodeVerifies(config.APIs)
		if config.Hook != nil {
			clearStatusCodeVerifies(config.Hook.APIs)
		}
		if config.Setup != nil {
			clearStatusCodeVerifies(config.Setup.APIs)
		}
	}

	for i, api := range config.APIs {
		l.logger.DebugKV("已加载 API", "index", i+1, "name", api.Name,
			"method", api.Method, "url", api.URL)
	}

	// 多场景：并发与时长落到顶层，后面的校验与分布式切分都按整轮口径
	if err := config.ApplyScenarios(); err != nil {
		return nil, fmt.Errorf("配置验证失败: %w", err)
	}
	if err := config.ApplyRendezvous(); err != nil {
		return nil, fmt.Errorf("配置验证失败: %w", err)
	}
	if err := config.ApplyNetwork(); err != nil {
		return nil, fmt.Errorf("配置验证失败: %w", err)
	}
	if err := config.ApplyResources(); err != nil {
		return nil, fmt.Errorf("配置验证失败: %w", err)
	}
	if err := config.ApplyHTTPCache(); err != nil {
		return nil, fmt.Errorf("配置验证失败: %w", err)
	}

	// 验证配置
	if err := normalizeAndValidateVerifies(config); err != nil {
		return nil, fmt.Errorf("配置验证失败: %w", err)
	}
	if err := l.validate(config); err != nil {
		return nil, fmt.Errorf("配置验证失败: %w", err)
	}

	return config, nil
}

// mergeAPIsWithCommon 将公共配置合并到各个API配置中
func (l *Loader) mergeAPIsWithCommon(config *Config) error {
	// 如果没有定义APIs，则使用单个配置模式（向后兼容）
	if len(config.APIs) == 0 {
		return nil
	}

	// 遍历每个API配置，合并公共配置
	if err := mergeAPIList(config.APIs, config); err != nil {
		return err
	}

	// 收尾钩子的清理链同样继承公共 Host/Headers/Body
	//
	// 不合并的话清理请求拿不到 Authorization 与签名脚本，只能靠配置里逐个手写，
	// 清理链就变成了「复制粘贴独立配置」，与主流程的口径很容易走偏
	if config.Hook != nil && len(config.Hook.APIs) > 0 {
		if err := mergeAPIList(config.Hook.APIs, config); err != nil {
			return fmt.Errorf("hook: %w", err)
		}
	}

	return nil
}

// clearStatusCodeVerifies 移除列表里所有 STATUS_CODE 断言（gRPC 无 HTTP 状态码）
//
// [EN] Removes STATUS_CODE assertions, which can never pass on gRPC.
func clearStatusCodeVerifies(apis []APIConfig) {
	for i := range apis {
		if len(apis[i].Verify) == 0 {
			continue
		}
		kept := apis[i].Verify[:0]
		for _, rule := range apis[i].Verify {
			if normalized, ok := NormalizeVerifyType(rule.Type); ok && normalized == VerifyTypeStatusCode {
				continue
			}
			kept = append(kept, rule)
		}
		apis[i].Verify = kept
	}
}

// mergeAPIList 把公共配置合并到一组 API 上
func mergeAPIList(apis []APIConfig, config *Config) error {
	for i := range apis {
		api := &apis[i]

		// Kafka 协议的目标是 topic 而不是 URL：topic / key 支持顶层继承
		api.Topic = mathx.IfEmpty(api.Topic, config.Topic)
		api.Key = mathx.IfEmpty(api.Key, config.Key)
		// Redis 协议的目标是命令：command / args 支持顶层继承
		api.Command = mathx.IfEmpty(api.Command, config.Command)
		if len(api.Args) == 0 && len(config.Args) > 0 {
			api.Args = append([]string(nil), config.Args...)
		}
		switch config.Protocol {
		case ProtocolKafka:
			if api.Topic == "" && (config.Kafka == nil || config.Kafka.Topic == "") {
				return fmt.Errorf("第%d个API [%s] 的topic不能为空（需要topic或kafka.topic）", i+1, api.Name)
			}
		case ProtocolMQTT:
			if api.Topic == "" {
				return fmt.Errorf("第%d个API [%s] 的topic不能为空（需要topic或mqtt.topic）", i+1, api.Name)
			}
		case ProtocolRedis:
			if api.Command == "" {
				return fmt.Errorf("第%d个API [%s] 的command不能为空（需要command或顶层command）", i+1, api.Name)
			}
		default:
			// 构建完整URL - 优先级：api.URL > api.Host+api.Path > config.Host+api.Path > config.URL
			api.URL = mathx.IfEmpty(api.URL, buildAPIURL(api, config))
			if api.URL == "" {
				return fmt.Errorf("第%d个API [%s] 的URL不能为空（需要URL或Host+Path）", i+1, api.Name)
			}
		}

		// 继承公共配置
		api.Method = mathx.IfEmpty(api.Method, mathx.IfEmpty(config.Method, "GET"))
		api.Body = mathx.IfEmpty(api.Body, config.Body)

		// 合并Headers（公共headers + API特定headers，API的优先）
		api.Headers = mergeHeaders(config.Headers, api.Headers)

		// 公共 Verify 的下发统一由 executor.inheritCommonVerify 负责
		// （那里是全部配置来源的汇合点），此处不再重复

		// 设置默认权重
		api.Weight = mathx.IfNotZero(api.Weight, 1)
	}
	return nil
}

// buildAPIURL 构建API完整URL
func buildAPIURL(api *APIConfig, config *Config) string {
	// 继承Host
	host := mathx.IfEmpty(api.Host, config.Host)

	// 如果有Host和Path，组合成完整URL
	if host != "" && api.Path != "" {
		return host + api.Path
	}
	if host != "" {
		return host
	}
	if api.Path != "" {
		return api.Path
	}
	return config.URL
}

// mergeHeaders 合并Headers（公共headers + API特定headers，API的优先）
func mergeHeaders(common, specific map[string]string) map[string]string {
	if specific == nil {
		specific = make(map[string]string)
	}
	// 先复制公共headers
	for k, v := range common {
		if _, exists := specific[k]; !exists {
			specific[k] = v
		}
	}
	return specific
}

// validate 验证配置
func (l *Loader) validate(config *Config) error {
	// 多 API 模式下每个 URL 已在 mergeAPIsWithCommon 中校验；单 API 模式校验顶层 URL
	// Kafka / Redis / MQTT 协议不需要 URL：分别校验 topic（顶层或 kafka.topic / mqtt.topic）与 command
	if len(config.APIs) == 0 {
		switch config.Protocol {
		case ProtocolKafka:
			if config.Topic == "" && (config.Kafka == nil || config.Kafka.Topic == "") {
				return fmt.Errorf("kafka 协议需要指定 topic 或 kafka.topic")
			}
		case ProtocolRedis:
			if strings.TrimSpace(config.Command) == "" {
				return fmt.Errorf("redis 协议需要指定 command")
			}
		case ProtocolMQTT:
			if strings.TrimSpace(config.Topic) == "" {
				return fmt.Errorf("mqtt 协议需要指定 topic 或 mqtt.topic")
			}
		default:
			if config.URL == "" {
				return fmt.Errorf("URL不能为空")
			}
		}
	}

	if config.Concurrency == 0 {
		return fmt.Errorf("并发数必须大于0")
	}

	// 分阶段负载的总时长由 advanced.stages 各阶段之和决定，允许只写 stages
	// [EN] Staged load derives its total duration from advanced.stages, so stages alone are valid.
	staged := config.Advanced != nil && len(config.Advanced.Stages) > 0
	if config.Requests == 0 && config.Duration == 0 && !staged {
		return fmt.Errorf("请求数和持续时间至少要设置一个")
	}

	// 时间类字段的符号校验
	//
	// timeout 为负时每个请求都会立刻拿到 DeadlineExceeded，报告里是 100% 失败；
	// duration 为负则既不当作「按时长压测」，又不会报错，实际按默认请求数跑完 ——
	// 两者都属「配置写错、结果却是另一场压测」，必须在启动时拦下
	if config.Timeout < 0 {
		return fmt.Errorf("timeout 不能为负数: %v", config.Timeout)
	}
	if config.Duration < 0 {
		return fmt.Errorf("duration 不能为负数: %v", config.Duration)
	}

	// 多 API 的次数与权重
	//
	// repeat 为负时依赖链里的循环一次都不执行（for r := 0; r < repeatCount），
	// 接口从此静默消失，报告里连一行都没有
	for i := range config.APIs {
		if config.APIs[i].Repeat < 0 {
			return fmt.Errorf("第%d个API [%s] 的 repeat 不能为负数: %d",
				i+1, config.APIs[i].Name, config.APIs[i].Repeat)
		}
		if config.APIs[i].Weight < 0 {
			return fmt.Errorf("第%d个API [%s] 的 weight 不能为负数: %d",
				i+1, config.APIs[i].Name, config.APIs[i].Weight)
		}
	}

	// 分阶段负载的曲线模式
	if config.Advanced != nil {
		for i, stage := range config.Advanced.Stages {
			switch strings.ToLower(strings.TrimSpace(stage.Mode)) {
			case "", StageModeLinear, StageModeStep:
			default:
				return fmt.Errorf("advanced.stages[%d].mode 仅支持 linear / step: %s", i+1, stage.Mode)
			}
		}
		if m := config.Advanced.MaxConcurrency; m > 0 {
			if m < config.Concurrency {
				return fmt.Errorf("advanced.max_concurrency (%d) 不能小于 concurrency (%d)", m, config.Concurrency)
			}
			if rate, _ := config.PacingTarget(); rate <= 0 {
				return fmt.Errorf("advanced.max_concurrency 只在定速压测（target_qps 或 stages）时生效")
			}
		}
	}

	// 协议特定验证
	switch config.Protocol {
	case ProtocolKafka:
		if config.Kafka == nil {
			return fmt.Errorf("kafka 配置不能为空")
		}
		if err := config.Kafka.Validate(); err != nil {
			return err
		}
	case ProtocolRedis:
		if config.Redis == nil {
			return fmt.Errorf("redis 配置不能为空")
		}
		if err := config.Redis.Validate(); err != nil {
			return err
		}
	case ProtocolMQTT:
		if config.MQTT == nil {
			return fmt.Errorf("mqtt 配置不能为空")
		}
		if err := config.MQTT.Validate(); err != nil {
			return err
		}
	case ProtocolSocket:
		if err := validateSocketTargets(config); err != nil {
			return err
		}
	case ProtocolGRPC:
		if config.GRPC == nil {
			return fmt.Errorf("gRPC配置不能为空")
		}
		if !config.GRPC.UseReflection && config.GRPC.ProtoFile == "" {
			return fmt.Errorf("未启用反射时必须指定proto文件")
		}
		if config.GRPC.Service == "" || config.GRPC.Method == "" {
			return fmt.Errorf("gRPC服务名和方法名不能为空")
		}
		switch strings.ToLower(strings.TrimSpace(config.GRPC.Codec)) {
		case "", "json", "binary":
		default:
			return fmt.Errorf("grpc.codec 仅支持 json / binary: %s", config.GRPC.Codec)
		}
		if config.GRPC.Stream != nil {
			if config.GRPC.Stream.Messages < 0 {
				return fmt.Errorf("grpc.stream.messages 不能为负数: %d", config.GRPC.Stream.Messages)
			}
			if config.GRPC.Stream.Interval < 0 {
				return fmt.Errorf("grpc.stream.interval 不能为负数: %v", config.GRPC.Stream.Interval)
			}
		}
	}

	// 通知配置：地址或取值写错要在启动时报出，而不是压完一轮才发现推不出去
	if config.Notify != nil {
		if err := config.Notify.Validate(); err != nil {
			return err
		}
	}

	// 被测服务监控：地址与 PromQL 写错要在启动时报出，而不是压完才发现图是空的
	if err := config.Monitor.Validate(); err != nil {
		return err
	}
	if err := config.validateServerThresholds(); err != nil {
		return err
	}

	// 前后置处理器与数据源连接
	for key, conn := range config.Connections {
		if err := conn.Validate(key); err != nil {
			return err
		}
	}
	if err := ValidateProcessors(config.Connections, config.PreProcessors, "pre_processors"); err != nil {
		return err
	}
	if err := ValidateProcessors(config.Connections, config.PostProcessors, "post_processors"); err != nil {
		return err
	}
	if err := config.Script.Validate("script"); err != nil {
		return err
	}
	for i := range config.APIs {
		scope := fmt.Sprintf("apis[%d]", i+1)
		if name := config.APIs[i].Name; name != "" {
			scope = fmt.Sprintf("apis[%d](%s)", i+1, name)
		}
		if err := validateExtractors(config.APIs[i].Extractors, scope+".extractors"); err != nil {
			return err
		}
		if err := ValidateProcessors(config.Connections, config.APIs[i].PreProcessors, scope+".pre_processors"); err != nil {
			return err
		}
		if err := ValidateProcessors(config.Connections, config.APIs[i].PostProcessors, scope+".post_processors"); err != nil {
			return err
		}
		if err := config.APIs[i].Script.Validate(scope + ".script"); err != nil {
			return err
		}
		// 保活任务是全局唯一的后台任务，写在 API 上不会被执行：
		// 与其静默忽略，不如让配置在启动阶段就报错
		if config.APIs[i].Script.HasTick() {
			return fmt.Errorf("%s.script: 后台保活（tick / on_tick）只支持顶层 script 配置", scope)
		}
	}

	// 令牌续期链：名字必须落在 apis[].name 上，否则过期后「续期」找不到目标
	if err := config.Token.Validate(config.APIs); err != nil {
		return err
	}

	// 收尾钩子的清理链：脚本、提取器、处理器都要过一遍同样的校验，
	// 否则「主配置全绿、跑完清理阶段才报错」会把脏数据留在测试环境
	if config.Hook != nil {
		if config.Hook.Timeout < 0 {
			return fmt.Errorf("hook.timeout 不能为负数")
		}
		for i := range config.Hook.APIs {
			scope := fmt.Sprintf("hook.apis[%d]", i+1)
			if name := config.Hook.APIs[i].Name; name != "" {
				scope = fmt.Sprintf("hook.apis[%s]", name)
			}
			if err := config.Hook.APIs[i].Script.Validate(scope + ".script"); err != nil {
				return err
			}
			if config.Hook.APIs[i].Script.HasTick() {
				return fmt.Errorf("%s.script: 后台保活（tick / on_tick）只支持顶层 script 配置", scope)
			}
			if err := validateExtractors(config.Hook.APIs[i].Extractors, scope+".extractors"); err != nil {
				return err
			}
			if err := ValidateProcessors(config.Connections, config.Hook.APIs[i].PreProcessors, scope+".pre_processors"); err != nil {
				return err
			}
			if err := ValidateProcessors(config.Connections, config.Hook.APIs[i].PostProcessors, scope+".post_processors"); err != nil {
				return err
			}
		}
	}

	return nil
}

// validateExtractors 校验提取器配置
//
// 提取器在运行期才构造，类型写错或必填字段缺失的表现是「每个请求一条
// 构造失败日志 + 依赖变量恒为空」——压测照跑，报告全红，却看不出根因
// 这些错误在解析配置时就能确定，必须在启动前拦下
//
// 类型比较不区分大小写：jsonpath 是文档与示例里最自然的写法
func validateExtractors(list []ExtractorConfig, field string) error {
	for i := range list {
		ex := &list[i]
		label := fmt.Sprintf("%s[%d]", field, i+1)
		if strings.TrimSpace(ex.Name) == "" {
			return fmt.Errorf("%s.name 不能为空（提取结果要写进哪个变量）", label)
		}
		label = fmt.Sprintf("%s（%s）", label, ex.Name)

		switch strings.ToUpper(strings.TrimSpace(string(ex.Type))) {
		case "", "JSONPATH":
			if strings.TrimSpace(ex.JSONPath) == "" {
				return fmt.Errorf("%s.jsonpath 不能为空", label)
			}
		case "REGEX":
			if strings.TrimSpace(ex.Regex) == "" {
				return fmt.Errorf("%s.regex 不能为空", label)
			}
		case "BOUNDARY":
			// 左右边界都可为空（从头/到尾），无需额外校验
		case "HEADER":
			if strings.TrimSpace(ex.Header) == "" {
				return fmt.Errorf("%s.header 不能为空", label)
			}
		case "EXPRESSION":
			if strings.TrimSpace(ex.Expression) == "" {
				return fmt.Errorf("%s.expression 不能为空", label)
			}
		case "CSS":
			if _, err := cssselect.Parse(ex.Selector); err != nil {
				return fmt.Errorf("%s.selector：%w", label, err)
			}
		default:
			return fmt.Errorf("%s.type 不支持 %q（可选 jsonpath | regex | boundary | css | header | expression）",
				label, ex.Type)
		}
	}
	return nil
}

// GetVariableResolver 获取变量解析器
func (l *Loader) GetVariableResolver() *VariableResolver {
	return l.varResolver
}
