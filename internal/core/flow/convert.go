/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\core\flow\convert.go
 * @Description: 流程 IR 与 config 结构之间的显式类型转换：无反射、无桥接
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package flow

import (
	"fmt"
	"maps"
	"math"
	"sort"
	"strings"
	"time"

	consolepb "github.com/kamalyes/go-stress/apis/console"
	"github.com/kamalyes/go-stress/internal/config"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/structpb"
)

// parsePresence 记录 YAML 里显式写出的字段：区分「没写走默认」与「显式写 false」
//
// [EN] Records fields explicitly present in YAML to distinguish "unset uses default" from "explicit false".
type parsePresence struct {
	httpKeepAlive       bool
	httpFollowRedirects bool
}

func durOrNil(d time.Duration) *durationpb.Duration {
	if d == 0 {
		return nil
	}
	return durationpb.New(d)
}

func durOf(d *durationpb.Duration) time.Duration {
	if d == nil {
		return 0
	}
	return d.AsDuration()
}

func copyStringMap(m map[string]string) map[string]string {
	if len(m) == 0 {
		return nil
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func copyBoolPtr(v *bool) *bool {
	if v == nil {
		return nil
	}
	c := *v
	return &c
}

// normalizeValue 把 YAML 解码出的任意值归一化为 structpb 可接受的形态
//
// [EN] Normalizes YAML-decoded arbitrary values into forms accepted by structpb.
func normalizeValue(v any) any {
	switch val := v.(type) {
	case nil:
		return nil
	case map[string]any:
		out := make(map[string]any, len(val))
		for k, item := range val {
			out[k] = normalizeValue(item)
		}
		return out
	case map[any]any:
		out := make(map[string]any, len(val))
		for k, item := range val {
			out[fmt.Sprint(k)] = normalizeValue(item)
		}
		return out
	case []any:
		out := make([]any, len(val))
		for i, item := range val {
			out[i] = normalizeValue(item)
		}
		return out
	case time.Duration:
		return val.String()
	default:
		return v
	}
}

func toValue(v any) *structpb.Value {
	if v == nil {
		return nil
	}
	pv, err := structpb.NewValue(normalizeValue(v))
	if err != nil {
		return structpb.NewStringValue(fmt.Sprint(v))
	}
	return pv
}

func fromValue(v *structpb.Value) any {
	if v == nil || v.GetKind() == nil {
		return nil
	}
	switch kind := v.GetKind().(type) {
	case *structpb.Value_NullValue:
		return nil
	case *structpb.Value_BoolValue:
		return kind.BoolValue
	case *structpb.Value_NumberValue:
		n := kind.NumberValue
		if math.Trunc(n) == n && n >= math.MinInt64 && n <= math.MaxInt64 {
			return int64(n)
		}
		return n
	case *structpb.Value_StringValue:
		return kind.StringValue
	case *structpb.Value_ListValue:
		items := kind.ListValue.GetValues()
		out := make([]any, 0, len(items))
		for _, item := range items {
			out = append(out, fromValue(item))
		}
		return out
	case *structpb.Value_StructValue:
		fields := kind.StructValue.GetFields()
		out := make(map[string]any, len(fields))
		for key, item := range fields {
			out[key] = fromValue(item)
		}
		return out
	default:
		return nil
	}
}

func valueMapFromStruct(s *structpb.Struct) map[string]any {
	if s == nil {
		return nil
	}
	out := make(map[string]any, len(s.GetFields()))
	for key, item := range s.GetFields() {
		out[key] = fromValue(item)
	}
	return out
}

func structFromValueMap(m map[string]any) *structpb.Struct {
	if len(m) == 0 {
		return nil
	}
	out := make(map[string]*structpb.Value, len(m))
	for key, item := range m {
		out[key] = toValue(item)
	}
	return &structpb.Struct{Fields: out}
}

func variablesFromMap(m map[string]any) []*consolepb.FlowVariable {
	if len(m) == 0 {
		return nil
	}
	names := make([]string, 0, len(m))
	for name := range m {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]*consolepb.FlowVariable, 0, len(names))
	for _, name := range names {
		out = append(out, &consolepb.FlowVariable{Name: name, Value: toValue(m[name])})
	}
	return out
}

func mapFromVariables(vars []*consolepb.FlowVariable) (map[string]any, error) {
	if len(vars) == 0 {
		return nil, nil
	}
	out := make(map[string]any, len(vars))
	for _, item := range vars {
		name := strings.TrimSpace(item.GetName())
		if name == "" {
			return nil, fmt.Errorf("变量名不能为空")
		}
		if _, dup := out[name]; dup {
			return nil, fmt.Errorf("变量 %s 重复定义", name)
		}
		out[name] = fromValue(item.GetValue())
	}
	return out, nil
}

// ThinkTimeFromConfig / ThinkTimeToConfig 等导出给接口定义等服务复用，
// 避免在别处重新写一份思考时间 / 处理器 / 脚本配置的协议转换。

// ThinkTimeFromConfig 思考时间转协议
func ThinkTimeFromConfig(c *config.ThinkTimeConfig) *consolepb.FlowThinkTimeConfig {
	return thinkTimeFromConfig(c)
}

// ThinkTimeToConfig 协议转思考时间
func ThinkTimeToConfig(c *consolepb.FlowThinkTimeConfig) *config.ThinkTimeConfig {
	return thinkTimeToConfig(c)
}

// ProcessorsFromConfig 处理器列表转协议
func ProcessorsFromConfig(items []config.ProcessorConfig) []*consolepb.FlowProcessorConfig {
	return processorsFromConfig(items)
}

// ProcessorsToConfig 协议转处理器列表
func ProcessorsToConfig(items []*consolepb.FlowProcessorConfig) []config.ProcessorConfig {
	return processorsToConfig(items)
}

// ScriptFromConfig 脚本钩子转协议
func ScriptFromConfig(c *config.ScriptConfig) *consolepb.FlowScriptConfig {
	return scriptFromConfig(c)
}

// ScriptToConfig 协议转脚本钩子
func ScriptToConfig(c *consolepb.FlowScriptConfig) *config.ScriptConfig {
	return scriptToConfig(c)
}

func thinkTimeFromConfig(c *config.ThinkTimeConfig) *consolepb.FlowThinkTimeConfig {
	if c == nil {
		return nil
	}
	return &consolepb.FlowThinkTimeConfig{
		Type:      string(c.Type),
		Delay:     durOrNil(c.Delay),
		Range:     durOrNil(c.Range),
		Deviation: durOrNil(c.Deviation),
	}
}

func thinkTimeToConfig(c *consolepb.FlowThinkTimeConfig) *config.ThinkTimeConfig {
	if c == nil {
		return nil
	}
	return &config.ThinkTimeConfig{
		Type:      config.ThinkTimeType(c.GetType()),
		Delay:     durOf(c.GetDelay()),
		Range:     durOf(c.GetRange()),
		Deviation: durOf(c.GetDeviation()),
	}
}

func verifyFromConfig(c config.VerifyConfig) *consolepb.FlowVerifyConfig {
	return &consolepb.FlowVerifyConfig{
		Type:              string(c.Type),
		Jsonpath:          c.JSONPath,
		Custom:            c.Custom,
		Operator:          string(c.Operator),
		Expect:            toValue(c.Expect),
		Regex:             c.Regex,
		Description:       c.Description,
		ContinueOnFailure: c.ContinueOnFailure,
	}
}

func verifyToConfig(c *consolepb.FlowVerifyConfig) config.VerifyConfig {
	if c == nil {
		return config.VerifyConfig{}
	}
	return config.VerifyConfig{
		Type:              config.VerifyType(c.GetType()),
		JSONPath:          c.GetJsonpath(),
		Custom:            c.GetCustom(),
		Operator:          config.ExpectOperator(c.GetOperator()),
		Expect:            fromValue(c.GetExpect()),
		Regex:             c.GetRegex(),
		Description:       c.GetDescription(),
		ContinueOnFailure: c.GetContinueOnFailure(),
	}
}

func verifiesFromConfig(items []config.VerifyConfig) []*consolepb.FlowVerifyConfig {
	if len(items) == 0 {
		return nil
	}
	out := make([]*consolepb.FlowVerifyConfig, 0, len(items))
	for _, item := range items {
		out = append(out, verifyFromConfig(item))
	}
	return out
}

func verifiesToConfig(items []*consolepb.FlowVerifyConfig) []config.VerifyConfig {
	if len(items) == 0 {
		return nil
	}
	out := make([]config.VerifyConfig, 0, len(items))
	for _, item := range items {
		out = append(out, verifyToConfig(item))
	}
	return out
}

func transformsFromConfig(items []config.TransformConfig) []*consolepb.FlowTransformConfig {
	if len(items) == 0 {
		return nil
	}
	out := make([]*consolepb.FlowTransformConfig, 0, len(items))
	for _, item := range items {
		tc := &consolepb.FlowTransformConfig{Function: item.Function, Template: item.Template}
		for _, arg := range item.Args {
			tc.Args = append(tc.Args, toValue(arg))
		}
		out = append(out, tc)
	}
	return out
}

func transformsToConfig(items []*consolepb.FlowTransformConfig) []config.TransformConfig {
	if len(items) == 0 {
		return nil
	}
	out := make([]config.TransformConfig, 0, len(items))
	for _, item := range items {
		tc := config.TransformConfig{Function: item.GetFunction(), Template: item.GetTemplate()}
		for _, arg := range item.GetArgs() {
			tc.Args = append(tc.Args, fromValue(arg))
		}
		out = append(out, tc)
	}
	return out
}

func extractorFromConfig(c config.ExtractorConfig) *consolepb.FlowExtractorConfig {
	return &consolepb.FlowExtractorConfig{
		Name:          c.Name,
		Source:        string(c.Source),
		Type:          string(c.Type),
		Jsonpath:      c.JSONPath,
		Regex:         c.Regex,
		LeftBoundary:  c.LeftBoundary,
		RightBoundary: c.RightBoundary,
		MatchNumber:   int32(c.MatchNumber),
		Header:        c.Header,
		Expression:    c.Expression,
		Selector:      c.Selector,
		Attribute:     c.Attribute,
		Transforms:    transformsFromConfig(c.Transforms),
		Default:       c.Default,
	}
}

func extractorToConfig(c *consolepb.FlowExtractorConfig) config.ExtractorConfig {
	if c == nil {
		return config.ExtractorConfig{}
	}
	return config.ExtractorConfig{
		Name:          c.GetName(),
		Source:        config.ExtractorSource(c.GetSource()),
		Type:          config.ExtractorType(c.GetType()),
		JSONPath:      c.GetJsonpath(),
		Regex:         c.GetRegex(),
		LeftBoundary:  c.GetLeftBoundary(),
		RightBoundary: c.GetRightBoundary(),
		MatchNumber:   int(c.GetMatchNumber()),
		Header:        c.GetHeader(),
		Expression:    c.GetExpression(),
		Selector:      c.GetSelector(),
		Attribute:     c.GetAttribute(),
		Transforms:    transformsToConfig(c.GetTransforms()),
		Default:       c.GetDefault(),
	}
}

func extractorsFromConfig(items []config.ExtractorConfig) []*consolepb.FlowExtractorConfig {
	if len(items) == 0 {
		return nil
	}
	out := make([]*consolepb.FlowExtractorConfig, 0, len(items))
	for _, item := range items {
		out = append(out, extractorFromConfig(item))
	}
	return out
}

func extractorsToConfig(items []*consolepb.FlowExtractorConfig) []config.ExtractorConfig {
	if len(items) == 0 {
		return nil
	}
	out := make([]config.ExtractorConfig, 0, len(items))
	for _, item := range items {
		out = append(out, extractorToConfig(item))
	}
	return out
}

func processorFromConfig(c config.ProcessorConfig) *consolepb.FlowProcessorConfig {
	return &consolepb.FlowProcessorConfig{
		Name:            c.Name,
		Type:            string(c.Type),
		Enabled:         copyBoolPtr(c.Enabled),
		Connection:      c.Connection,
		Timeout:         durOrNil(c.Timeout),
		OnError:         string(c.OnError),
		Output:          c.Output,
		OutputVariables: append([]string(nil), c.OutputVariables...),
		MaxRows:         int32(c.MaxRows),
		Query:           c.Query,
		Command:         c.Command,
		Args:            append([]string(nil), c.Args...),
		Mode:            string(c.Mode),
		Topic:           c.Topic,
		Key:             c.Key,
		Value:           c.Value,
		ReadCount:       int32(c.ReadCount),
	}
}

func processorToConfig(c *consolepb.FlowProcessorConfig) config.ProcessorConfig {
	if c == nil {
		return config.ProcessorConfig{}
	}
	return config.ProcessorConfig{
		Name:            c.GetName(),
		Type:            config.ProcessorType(c.GetType()),
		Enabled:         copyBoolPtr(c.Enabled),
		Connection:      c.GetConnection(),
		Timeout:         durOf(c.GetTimeout()),
		OnError:         config.ProcessorErrorPolicy(c.GetOnError()),
		Output:          c.GetOutput(),
		OutputVariables: append([]string(nil), c.GetOutputVariables()...),
		MaxRows:         int(c.GetMaxRows()),
		Query:           c.GetQuery(),
		Command:         c.GetCommand(),
		Args:            append([]string(nil), c.GetArgs()...),
		Mode:            config.KafkaProcessorMode(c.GetMode()),
		Topic:           c.GetTopic(),
		Key:             c.GetKey(),
		Value:           c.GetValue(),
		ReadCount:       int(c.GetReadCount()),
	}
}

func processorsFromConfig(items []config.ProcessorConfig) []*consolepb.FlowProcessorConfig {
	if len(items) == 0 {
		return nil
	}
	out := make([]*consolepb.FlowProcessorConfig, 0, len(items))
	for _, item := range items {
		out = append(out, processorFromConfig(item))
	}
	return out
}

func processorsToConfig(items []*consolepb.FlowProcessorConfig) []config.ProcessorConfig {
	if len(items) == 0 {
		return nil
	}
	out := make([]config.ProcessorConfig, 0, len(items))
	for _, item := range items {
		out = append(out, processorToConfig(item))
	}
	return out
}

func scriptFromConfig(c *config.ScriptConfig) *consolepb.FlowScriptConfig {
	if c == nil {
		return nil
	}
	out := &consolepb.FlowScriptConfig{
		Engine:       c.Engine,
		Timeout:      durOrNil(c.Timeout),
		Request:      c.Request,
		Response:     c.Response,
		File:         c.File,
		ResponseFile: c.ResponseFile,
		Tick:         durOrNil(c.Tick),
		OnTick:       c.OnTick,
		OnTickFile:   c.OnTickFile,
	}
	if c.Exec != nil {
		out.Exec = &consolepb.FlowExecScriptConfig{
			Command: append([]string(nil), c.Exec.Command...),
			Env:     copyStringMap(c.Exec.Env),
		}
	}
	return out
}

func scriptToConfig(c *consolepb.FlowScriptConfig) *config.ScriptConfig {
	if c == nil {
		return nil
	}
	out := &config.ScriptConfig{
		Engine:       c.GetEngine(),
		Timeout:      durOf(c.GetTimeout()),
		Request:      c.GetRequest(),
		Response:     c.GetResponse(),
		File:         c.GetFile(),
		ResponseFile: c.GetResponseFile(),
		Tick:         durOf(c.GetTick()),
		OnTick:       c.GetOnTick(),
		OnTickFile:   c.GetOnTickFile(),
	}
	if c.GetExec() != nil {
		out.Exec = &config.ExecScriptConfig{
			Command: append([]string(nil), c.GetExec().GetCommand()...),
			Env:     copyStringMap(c.GetExec().GetEnv()),
		}
	}
	return out
}

func httpFromConfig(c *config.HTTPConfig, presence parsePresence) *consolepb.FlowHTTPConfig {
	if c == nil {
		return nil
	}
	out := &consolepb.FlowHTTPConfig{
		Http2:           c.HTTP2,
		MaxConnsPerHost: int32(c.MaxConnsPerHost),
		MaxIdleConns:    int32(c.MaxIdleConns),
		IdleConnTimeout: durOrNil(c.IdleConnTimeout),
		Network:         networkFromConfig(c.Network),
		Tls:             tlsFromConfig(c.TLS),
		Cache:           httpCacheFromConfig(c.Cache),
	}
	if presence.httpKeepAlive {
		v := c.KeepAlive
		out.Keepalive = &v
	}
	if presence.httpFollowRedirects {
		v := c.FollowRedirects
		out.FollowRedirects = &v
	}
	return out
}

func httpToConfig(c *consolepb.FlowHTTPConfig) *config.HTTPConfig {
	if c == nil {
		return nil
	}
	return &config.HTTPConfig{
		HTTP2:           c.GetHttp2(),
		KeepAlive:       c.GetKeepalive(),
		FollowRedirects: c.GetFollowRedirects(),
		MaxConnsPerHost: int(c.GetMaxConnsPerHost()),
		MaxIdleConns:    int(c.GetMaxIdleConns()),
		IdleConnTimeout: durOf(c.GetIdleConnTimeout()),
		Network:         networkToConfig(c.GetNetwork()),
		TLS:             tlsToConfig(c.GetTls()),
		Cache:           httpCacheToConfig(c.GetCache()),
	}
}

func httpCacheFromConfig(c *config.HTTPCacheConfig) *consolepb.FlowHTTPCacheConfig {
	if c == nil {
		return nil
	}
	return &consolepb.FlowHTTPCacheConfig{
		AlwaysRevalidate:   c.AlwaysRevalidate,
		ClearEachIteration: c.ClearEachIteration,
		MaxEntries:         int32(c.MaxEntries),
	}
}

func httpCacheToConfig(c *consolepb.FlowHTTPCacheConfig) *config.HTTPCacheConfig {
	if c == nil {
		return nil
	}
	return &config.HTTPCacheConfig{
		AlwaysRevalidate:   c.GetAlwaysRevalidate(),
		ClearEachIteration: c.GetClearEachIteration(),
		MaxEntries:         int(c.GetMaxEntries()),
	}
}

func networkFromConfig(n *config.NetworkConfig) *consolepb.FlowNetworkConfig {
	if n == nil {
		return nil
	}
	return &consolepb.FlowNetworkConfig{
		SourceIps:    append([]string(nil), n.SourceIPs...),
		Profile:      n.Profile,
		DownloadKbps: int32(n.DownloadKbps),
		UploadKbps:   int32(n.UploadKbps),
		Latency:      durOrNil(n.Latency),
	}
}

func networkToConfig(n *consolepb.FlowNetworkConfig) *config.NetworkConfig {
	if n == nil {
		return nil
	}
	return &config.NetworkConfig{
		SourceIPs:    append([]string(nil), n.GetSourceIps()...),
		Profile:      n.GetProfile(),
		DownloadKbps: int(n.GetDownloadKbps()),
		UploadKbps:   int(n.GetUploadKbps()),
		Latency:      durOf(n.GetLatency()),
	}
}

func tlsFromConfig(c *config.TLSConfig) *consolepb.FlowTLSConfig {
	if c == nil {
		return nil
	}
	return &consolepb.FlowTLSConfig{
		Enabled:            c.Enabled,
		CertFile:           c.CertFile,
		KeyFile:            c.KeyFile,
		CaFile:             c.CAFile,
		InsecureSkipVerify: c.InsecureSkipVerify,
	}
}

func tlsToConfig(c *consolepb.FlowTLSConfig) *config.TLSConfig {
	if c == nil {
		return nil
	}
	return &config.TLSConfig{
		Enabled:            c.GetEnabled(),
		CertFile:           c.GetCertFile(),
		KeyFile:            c.GetKeyFile(),
		CAFile:             c.GetCaFile(),
		InsecureSkipVerify: c.GetInsecureSkipVerify(),
	}
}

func grpcStreamFromConfig(c *config.GRPCStreamConfig) *consolepb.FlowGRPCStreamConfig {
	if c == nil {
		return nil
	}
	return &consolepb.FlowGRPCStreamConfig{
		Messages: int32(c.Messages),
		Interval: durOrNil(c.Interval),
	}
}

func grpcStreamToConfig(c *consolepb.FlowGRPCStreamConfig) *config.GRPCStreamConfig {
	if c == nil {
		return nil
	}
	return &config.GRPCStreamConfig{
		Messages: int(c.GetMessages()),
		Interval: durOf(c.GetInterval()),
	}
}

func grpcFromConfig(c *config.GRPCConfig) *consolepb.FlowGRPCConfig {
	if c == nil {
		return nil
	}
	return &consolepb.FlowGRPCConfig{
		UseReflection: c.UseReflection,
		Service:       c.Service,
		Method:        c.Method,
		ProtoFile:     c.ProtoFile,
		Metadata:      copyStringMap(c.Metadata),
		Tls:           tlsFromConfig(c.TLS),
		Codec:         c.Codec,
		Stream:        grpcStreamFromConfig(c.Stream),
	}
}

func grpcToConfig(c *consolepb.FlowGRPCConfig) *config.GRPCConfig {
	if c == nil {
		return nil
	}
	return &config.GRPCConfig{
		UseReflection: c.GetUseReflection(),
		Service:       c.GetService(),
		Method:        c.GetMethod(),
		ProtoFile:     c.GetProtoFile(),
		Metadata:      copyStringMap(c.GetMetadata()),
		TLS:           tlsToConfig(c.GetTls()),
		Codec:         c.GetCodec(),
		Stream:        grpcStreamToConfig(c.GetStream()),
	}
}

func wsFromConfig(c *config.WebSocketConfig) *consolepb.FlowWebSocketConfig {
	if c == nil {
		return nil
	}
	return &consolepb.FlowWebSocketConfig{
		PingInterval: durOrNil(c.PingInterval),
		PingTimeout:  durOrNil(c.PingTimeout),
	}
}

func wsToConfig(c *consolepb.FlowWebSocketConfig) *config.WebSocketConfig {
	if c == nil {
		return nil
	}
	return &config.WebSocketConfig{
		PingInterval: durOf(c.GetPingInterval()),
		PingTimeout:  durOf(c.GetPingTimeout()),
	}
}

func kafkaFromConfig(c *config.KafkaConfig) *consolepb.FlowKafkaConfig {
	if c == nil {
		return nil
	}
	return &consolepb.FlowKafkaConfig{
		Brokers:            append([]string(nil), c.Brokers...),
		DialHosts:          copyStringMap(c.DialHosts),
		ClientId:           c.ClientID,
		Tls:                tlsFromConfig(c.TLS),
		SaslMechanism:      c.SASLMechanism,
		Username:           c.Username,
		Password:           c.Password,
		Topic:              c.Topic,
		Key:                c.Key,
		Codec:              c.Codec,
		ProtoFile:          c.ProtoFile,
		MessageType:        c.MessageType,
		Compression:        c.Compression,
		Acks:               c.Acks,
		Idempotent:         copyBoolPtr(c.Idempotent),
		Linger:             durOrNil(c.Linger),
		BatchBytes:         c.BatchBytes,
		MaxBufferedRecords: int32(c.MaxBufferedRecords),
		Partitioner:        c.Partitioner,
		HotKeyRatio:        c.HotKeyRatio,
		HotKeys:            append([]string(nil), c.HotKeys...),
		AllowedTopics:      append([]string(nil), c.AllowedTopics...),
		DryRun:             c.DryRun,
	}
}

func kafkaToConfig(c *consolepb.FlowKafkaConfig) *config.KafkaConfig {
	if c == nil {
		return nil
	}
	return &config.KafkaConfig{
		Brokers:            append([]string(nil), c.GetBrokers()...),
		DialHosts:          copyStringMap(c.GetDialHosts()),
		ClientID:           c.GetClientId(),
		TLS:                tlsToConfig(c.GetTls()),
		SASLMechanism:      c.GetSaslMechanism(),
		Username:           c.GetUsername(),
		Password:           c.GetPassword(),
		Topic:              c.GetTopic(),
		Key:                c.GetKey(),
		Codec:              c.GetCodec(),
		ProtoFile:          c.GetProtoFile(),
		MessageType:        c.GetMessageType(),
		Compression:        c.GetCompression(),
		Acks:               c.GetAcks(),
		Idempotent:         copyBoolPtr(c.Idempotent),
		Linger:             durOf(c.GetLinger()),
		BatchBytes:         c.GetBatchBytes(),
		MaxBufferedRecords: int(c.GetMaxBufferedRecords()),
		Partitioner:        c.GetPartitioner(),
		HotKeyRatio:        c.GetHotKeyRatio(),
		HotKeys:            append([]string(nil), c.GetHotKeys()...),
		AllowedTopics:      append([]string(nil), c.GetAllowedTopics()...),
		DryRun:             c.GetDryRun(),
	}
}

func redisFromConfig(c *config.RedisConfig) *consolepb.FlowRedisConfig {
	if c == nil {
		return nil
	}
	return &consolepb.FlowRedisConfig{
		Addr:         c.Addr,
		Username:     c.Username,
		Password:     c.Password,
		Db:           int32(c.DB),
		ClientName:   c.ClientName,
		Tls:          tlsFromConfig(c.TLS),
		PoolSize:     int32(c.PoolSize),
		MinIdleConns: int32(c.MinIdleConns),
		DialTimeout:  durOrNil(c.DialTimeout),
		ReadTimeout:  durOrNil(c.ReadTimeout),
		WriteTimeout: durOrNil(c.WriteTimeout),
		MaxRetries:   int32(c.MaxRetries),
		DryRun:       c.DryRun,
	}
}

func redisToConfig(c *consolepb.FlowRedisConfig) *config.RedisConfig {
	if c == nil {
		return nil
	}
	return &config.RedisConfig{
		Addr:         c.GetAddr(),
		Username:     c.GetUsername(),
		Password:     c.GetPassword(),
		DB:           int(c.GetDb()),
		ClientName:   c.GetClientName(),
		TLS:          tlsToConfig(c.GetTls()),
		PoolSize:     int(c.GetPoolSize()),
		MinIdleConns: int(c.GetMinIdleConns()),
		DialTimeout:  durOf(c.GetDialTimeout()),
		ReadTimeout:  durOf(c.GetReadTimeout()),
		WriteTimeout: durOf(c.GetWriteTimeout()),
		MaxRetries:   int(c.GetMaxRetries()),
		DryRun:       c.GetDryRun(),
	}
}

func chaosFromConfig(c *config.ChaosConfig) *consolepb.FlowChaosConfig {
	if c == nil {
		return nil
	}
	return &consolepb.FlowChaosConfig{
		Enabled:      c.Enabled,
		Latency:      durOrNil(c.Latency),
		Jitter:       durOrNil(c.Jitter),
		ErrorRate:    c.ErrorRate,
		DropRate:     c.DropRate,
		ErrorMessage: c.ErrorMessage,
	}
}

func chaosToConfig(c *consolepb.FlowChaosConfig) *config.ChaosConfig {
	if c == nil {
		return nil
	}
	return &config.ChaosConfig{
		Enabled:      c.GetEnabled(),
		Latency:      durOf(c.GetLatency()),
		Jitter:       durOf(c.GetJitter()),
		ErrorRate:    c.GetErrorRate(),
		DropRate:     c.GetDropRate(),
		ErrorMessage: c.GetErrorMessage(),
	}
}

func advancedFromConfig(c *config.AdvancedConfig) *consolepb.FlowAdvancedConfig {
	if c == nil {
		return nil
	}
	out := &consolepb.FlowAdvancedConfig{
		EnableBreaker:       c.EnableBreaker,
		MaxFailures:         c.MaxFailures,
		ResetTimeout:        durOrNil(c.ResetTimeout),
		EnableRetry:         c.EnableRetry,
		MaxRetries:          int32(c.MaxRetries),
		RetryInterval:       durOrNil(c.RetryInterval),
		RampUp:              durOrNil(c.RampUp),
		RealtimePort:        int32(c.RealtimePort),
		DisableRealtime:     c.DisableRealtime,
		TargetQps:           c.TargetQPS,
		MaxConcurrency:      c.MaxConcurrency,
		DisableTraceHeader:  c.DisableTraceHeader,
		RequestIdHeader:     c.RequestIDHeader,
		TraceCaptureHeaders: append([]string(nil), c.TraceCaptureHeaders...),
	}
	out.Stages = stagesFromConfig(c.Stages)
	return out
}

func stagesFromConfig(stages []config.Stage) []*consolepb.FlowStage {
	var out []*consolepb.FlowStage
	for _, stage := range stages {
		out = append(out, &consolepb.FlowStage{Duration: durOrNil(stage.Duration), TargetQps: stage.TargetQPS, Mode: stage.Mode})
	}
	return out
}

func stagesToConfig(stages []*consolepb.FlowStage) []config.Stage {
	var out []config.Stage
	for _, stage := range stages {
		out = append(out, config.Stage{Duration: durOf(stage.GetDuration()), TargetQPS: stage.GetTargetQps(), Mode: stage.GetMode()})
	}
	return out
}

func advancedToConfig(c *consolepb.FlowAdvancedConfig) *config.AdvancedConfig {
	if c == nil {
		return nil
	}
	out := &config.AdvancedConfig{
		EnableBreaker:       c.GetEnableBreaker(),
		MaxFailures:         c.GetMaxFailures(),
		ResetTimeout:        durOf(c.GetResetTimeout()),
		EnableRetry:         c.GetEnableRetry(),
		MaxRetries:          int(c.GetMaxRetries()),
		RetryInterval:       durOf(c.GetRetryInterval()),
		RampUp:              durOf(c.GetRampUp()),
		RealtimePort:        int(c.GetRealtimePort()),
		DisableRealtime:     c.GetDisableRealtime(),
		TargetQPS:           c.GetTargetQps(),
		MaxConcurrency:      c.GetMaxConcurrency(),
		DisableTraceHeader:  c.GetDisableTraceHeader(),
		RequestIDHeader:     c.GetRequestIdHeader(),
		TraceCaptureHeaders: append([]string(nil), c.GetTraceCaptureHeaders()...),
	}
	out.Stages = stagesToConfig(c.GetStages())
	return out
}

func csvFromConfig(c *config.CSVDataConfig) *consolepb.FlowCSVDataConfig {
	if c == nil {
		return nil
	}
	return &consolepb.FlowCSVDataConfig{
		Path:            c.Path,
		Variables:       append([]string(nil), c.Variables...),
		Delimiter:       c.Delimiter,
		Recycle:         copyBoolPtr(c.Recycle),
		IgnoreFirstLine: c.IgnoreFirstLine,
		Sharing:         string(c.Sharing),
		ShardIndex:      int32(c.ShardIndex),
		ShardCount:      int32(c.ShardCount),
		BindRow:         c.BindRow,
		RotateRows:      int32(c.RotateRows),
	}
}

func csvToConfig(c *consolepb.FlowCSVDataConfig) *config.CSVDataConfig {
	if c == nil {
		return nil
	}
	return &config.CSVDataConfig{
		Path:            c.GetPath(),
		Variables:       append([]string(nil), c.GetVariables()...),
		Delimiter:       c.GetDelimiter(),
		Recycle:         copyBoolPtr(c.Recycle),
		IgnoreFirstLine: c.GetIgnoreFirstLine(),
		Sharing:         config.CSVSharing(c.GetSharing()),
		ShardIndex:      int(c.GetShardIndex()),
		ShardCount:      int(c.GetShardCount()),
		BindRow:         c.GetBindRow(),
		RotateRows:      int(c.GetRotateRows()),
	}
}

func environmentFromConfig(c config.EnvironmentConfig) *consolepb.FlowEnvironmentConfig {
	return &consolepb.FlowEnvironmentConfig{
		Host:      c.Host,
		Headers:   copyStringMap(c.Headers),
		Variables: structFromValueMap(c.Variables).GetFields(),
		Secrets:   copyStringMap(c.Secrets),
	}
}

func environmentToConfig(c *consolepb.FlowEnvironmentConfig) config.EnvironmentConfig {
	if c == nil {
		return config.EnvironmentConfig{}
	}
	return config.EnvironmentConfig{
		Host:      c.GetHost(),
		Headers:   copyStringMap(c.GetHeaders()),
		Variables: valueMapFromStruct(&structpb.Struct{Fields: c.GetVariables()}),
		Secrets:   copyStringMap(c.GetSecrets()),
	}
}

func environmentsFromConfig(items map[string]config.EnvironmentConfig) map[string]*consolepb.FlowEnvironmentConfig {
	if len(items) == 0 {
		return nil
	}
	out := make(map[string]*consolepb.FlowEnvironmentConfig, len(items))
	for key, item := range items {
		out[key] = environmentFromConfig(item)
	}
	return out
}

func environmentsToConfig(items map[string]*consolepb.FlowEnvironmentConfig) map[string]config.EnvironmentConfig {
	if len(items) == 0 {
		return nil
	}
	out := make(map[string]config.EnvironmentConfig, len(items))
	for key, item := range items {
		out[key] = environmentToConfig(item)
	}
	return out
}

func outputFromConfig(c config.OutputConfig) *consolepb.FlowOutputConfig {
	return &consolepb.FlowOutputConfig{
		Type:               c.Type,
		Brokers:            append([]string(nil), c.Brokers...),
		Topic:              c.Topic,
		ClientId:           c.ClientID,
		Detail:             c.Detail,
		SampleRate:         c.SampleRate,
		MaxBodyBytes:       int32(c.MaxBodyBytes),
		QueueSize:          int32(c.QueueSize),
		Tls:                c.TLS,
		InsecureSkipVerify: c.InsecureSkipVerify,
		SaslMechanism:      c.SASLMechanism,
		Username:           c.Username,
		Password:           c.Password,
	}
}

func outputToConfig(c *consolepb.FlowOutputConfig) config.OutputConfig {
	if c == nil {
		return config.OutputConfig{}
	}
	return config.OutputConfig{
		Type:               c.GetType(),
		Brokers:            append([]string(nil), c.GetBrokers()...),
		Topic:              c.GetTopic(),
		ClientID:           c.GetClientId(),
		Detail:             c.GetDetail(),
		SampleRate:         c.GetSampleRate(),
		MaxBodyBytes:       int(c.GetMaxBodyBytes()),
		QueueSize:          int(c.GetQueueSize()),
		TLS:                c.GetTls(),
		InsecureSkipVerify: c.GetInsecureSkipVerify(),
		SASLMechanism:      c.GetSaslMechanism(),
		Username:           c.GetUsername(),
		Password:           c.GetPassword(),
	}
}

func outputsFromConfig(items []config.OutputConfig) []*consolepb.FlowOutputConfig {
	if len(items) == 0 {
		return nil
	}
	out := make([]*consolepb.FlowOutputConfig, 0, len(items))
	for _, item := range items {
		out = append(out, outputFromConfig(item))
	}
	return out
}

func outputsToConfig(items []*consolepb.FlowOutputConfig) []config.OutputConfig {
	if len(items) == 0 {
		return nil
	}
	out := make([]config.OutputConfig, 0, len(items))
	for _, item := range items {
		out = append(out, outputToConfig(item))
	}
	return out
}

func notifyFromConfig(c *config.NotifyConfig) *consolepb.FlowNotifyConfig {
	if c == nil {
		return nil
	}
	return &consolepb.FlowNotifyConfig{
		Kind:    c.Kind,
		Url:     c.URL,
		On:      c.On,
		Timeout: durOrNil(c.Timeout),
	}
}

func notifyToConfig(c *consolepb.FlowNotifyConfig) *config.NotifyConfig {
	if c == nil {
		return nil
	}
	return &config.NotifyConfig{
		Kind:    c.GetKind(),
		URL:     c.GetUrl(),
		On:      c.GetOn(),
		Timeout: durOf(c.GetTimeout()),
	}
}

func connectionFromConfig(c config.ConnConfig) *consolepb.FlowConnectionConfig {
	return &consolepb.FlowConnectionConfig{
		Type:            c.Type,
		Driver:          c.Driver,
		Dsn:             c.DSN,
		MaxOpenConns:    int32(c.MaxOpenConns),
		MaxIdleConns:    int32(c.MaxIdleConns),
		ConnMaxLifetime: durOrNil(c.ConnMaxLifetime),
		Addr:            c.Addr,
		Username:        c.Username,
		Password:        c.Password,
		Db:              int32(c.DB),
		Tls:             c.TLS,
		Brokers:         append([]string(nil), c.Brokers...),
		ClientId:        c.ClientID,
		SaslMechanism:   c.SASLMechanism,
	}
}

func connectionToConfig(c *consolepb.FlowConnectionConfig) config.ConnConfig {
	if c == nil {
		return config.ConnConfig{}
	}
	return config.ConnConfig{
		Type:            c.GetType(),
		Driver:          c.GetDriver(),
		DSN:             c.GetDsn(),
		MaxOpenConns:    int(c.GetMaxOpenConns()),
		MaxIdleConns:    int(c.GetMaxIdleConns()),
		ConnMaxLifetime: durOf(c.GetConnMaxLifetime()),
		Addr:            c.GetAddr(),
		Username:        c.GetUsername(),
		Password:        c.GetPassword(),
		DB:              int(c.GetDb()),
		TLS:             c.GetTls(),
		Brokers:         append([]string(nil), c.GetBrokers()...),
		ClientID:        c.GetClientId(),
		SASLMechanism:   c.GetSaslMechanism(),
	}
}

func connectionsFromConfig(items map[string]config.ConnConfig) map[string]*consolepb.FlowConnectionConfig {
	if len(items) == 0 {
		return nil
	}
	out := make(map[string]*consolepb.FlowConnectionConfig, len(items))
	for key, item := range items {
		out[key] = connectionFromConfig(item)
	}
	return out
}

func connectionsToConfig(items map[string]*consolepb.FlowConnectionConfig) map[string]config.ConnConfig {
	if len(items) == 0 {
		return nil
	}
	out := make(map[string]config.ConnConfig, len(items))
	for key, item := range items {
		out[key] = connectionToConfig(item)
	}
	return out
}

func tokenFromConfig(c *config.TokenConfig) *consolepb.FlowTokenConfig {
	if c == nil {
		return nil
	}
	out := &consolepb.FlowTokenConfig{
		Apis:       append([]string(nil), c.APIs...),
		MaxRefresh: int32(c.MaxRefresh),
	}
	for _, status := range c.TriggerStatus {
		out.TriggerStatus = append(out.TriggerStatus, int32(status))
	}
	return out
}

func tokenToConfig(c *consolepb.FlowTokenConfig) *config.TokenConfig {
	if c == nil {
		return nil
	}
	out := &config.TokenConfig{
		APIs:       append([]string(nil), c.GetApis()...),
		MaxRefresh: int(c.GetMaxRefresh()),
	}
	for _, status := range c.GetTriggerStatus() {
		out.TriggerStatus = append(out.TriggerStatus, int(status))
	}
	return out
}

func requestFromAPI(api config.APIConfig) *consolepb.FlowRequestConfig {
	return &consolepb.FlowRequestConfig{
		Host:              api.Host,
		Path:              api.Path,
		Url:               api.URL,
		Method:            api.Method,
		Headers:           copyStringMap(api.Headers),
		Body:              api.Body,
		Weight:            int32(api.Weight),
		Repeat:            int32(api.Repeat),
		Verify:            verifiesFromConfig(api.Verify),
		Extractors:        extractorsFromConfig(api.Extractors),
		PreProcessors:     processorsFromConfig(api.PreProcessors),
		PostProcessors:    processorsFromConfig(api.PostProcessors),
		Script:            scriptFromConfig(api.Script),
		Ref:               api.Ref,
		RefVersion:        int32(api.RefVersion),
		Once:              api.Once,
		Topic:             api.Topic,
		Key:               api.Key,
		Command:           api.Command,
		Args:              append([]string(nil), api.Args...),
		Rendezvous:        rendezvousFromConfig(api.Rendezvous),
		EmbeddedResources: resourcesFromConfig(api.EmbeddedResources),
	}
}

func resourcesFromConfig(r *config.EmbeddedResourcesConfig) *consolepb.FlowEmbeddedResourcesConfig {
	if r == nil {
		return nil
	}
	return &consolepb.FlowEmbeddedResourcesConfig{Concurrency: int32(r.Concurrency), Max: int32(r.Max),
		AllHosts: r.AllHosts, Include: r.Include, Exclude: r.Exclude}
}

func resourcesToConfig(r *consolepb.FlowEmbeddedResourcesConfig) *config.EmbeddedResourcesConfig {
	if r == nil {
		return nil
	}
	return &config.EmbeddedResourcesConfig{Concurrency: int(r.GetConcurrency()), Max: int(r.GetMax()),
		AllHosts: r.GetAllHosts(), Include: r.GetInclude(), Exclude: r.GetExclude()}
}

func rendezvousFromConfig(r *config.RendezvousConfig) *consolepb.FlowRendezvousConfig {
	if r == nil {
		return nil
	}
	return &consolepb.FlowRendezvousConfig{Size: int32(r.Size), Timeout: durOrNil(r.Timeout)}
}

func rendezvousToConfig(r *consolepb.FlowRendezvousConfig) *config.RendezvousConfig {
	if r == nil || r.GetSize() <= 0 {
		return nil
	}
	return &config.RendezvousConfig{Size: int(r.GetSize()), Timeout: r.GetTimeout().AsDuration()}
}

func requestToAPI(name string, req *consolepb.FlowRequestConfig, condition string, thinkTime *consolepb.FlowThinkTimeConfig, deps []string) config.APIConfig {
	api := config.APIConfig{
		Name:      name,
		DependsOn: append([]string(nil), deps...),
		ThinkTime: thinkTimeToConfig(thinkTime),
		Condition: condition,
	}
	if req == nil {
		return api
	}
	api.Host = req.GetHost()
	api.Path = req.GetPath()
	api.URL = req.GetUrl()
	api.Method = req.GetMethod()
	api.Headers = copyStringMap(req.GetHeaders())
	api.Body = req.GetBody()
	api.Weight = int(req.GetWeight())
	api.Repeat = int(req.GetRepeat())
	api.Verify = verifiesToConfig(req.GetVerify())
	api.Extractors = extractorsToConfig(req.GetExtractors())
	api.PreProcessors = processorsToConfig(req.GetPreProcessors())
	api.PostProcessors = processorsToConfig(req.GetPostProcessors())
	api.Script = scriptToConfig(req.GetScript())
	api.Ref = req.GetRef()
	api.RefVersion = int(req.GetRefVersion())
	api.Once = req.GetOnce()
	api.Topic = req.GetTopic()
	api.Key = req.GetKey()
	api.Command = req.GetCommand()
	api.Args = append([]string(nil), req.GetArgs()...)
	api.Rendezvous = rendezvousToConfig(req.GetRendezvous())
	api.EmbeddedResources = resourcesToConfig(req.GetEmbeddedResources())
	return api
}

func apiConfigFromConfig(api config.APIConfig) *consolepb.FlowAPIConfig {
	return &consolepb.FlowAPIConfig{
		Name:      api.Name,
		Request:   requestFromAPI(api),
		DependsOn: append([]string(nil), api.DependsOn...),
		ThinkTime: thinkTimeFromConfig(api.ThinkTime),
		Condition: api.Condition,
	}
}

func apiConfigToConfig(api *consolepb.FlowAPIConfig) config.APIConfig {
	if api == nil {
		return config.APIConfig{}
	}
	return requestToAPI(api.GetName(), api.GetRequest(), api.GetCondition(), api.GetThinkTime(), api.GetDependsOn())
}

func hookFromConfig(c *config.HookConfig) *consolepb.FlowHookConfig {
	if c == nil {
		return nil
	}
	out := &consolepb.FlowHookConfig{Timeout: durOrNil(c.Timeout)}
	for _, api := range c.APIs {
		out.Apis = append(out.Apis, apiConfigFromConfig(api))
	}
	return out
}

func hookToConfig(c *consolepb.FlowHookConfig) *config.HookConfig {
	if c == nil {
		return nil
	}
	out := &config.HookConfig{Timeout: durOf(c.GetTimeout())}
	for _, api := range c.GetApis() {
		out.APIs = append(out.APIs, apiConfigToConfig(api))
	}
	return out
}

func setupFromConfig(c *config.SetupConfig) *consolepb.FlowSetupConfig {
	if c == nil {
		return nil
	}
	out := &consolepb.FlowSetupConfig{
		Timeout:         durOrNil(c.Timeout),
		Rounds:          c.Rounds,
		ContinueOnError: c.ContinueOnError,
	}
	for _, api := range c.APIs {
		out.Apis = append(out.Apis, apiConfigFromConfig(api))
	}
	return out
}

func setupToConfig(c *consolepb.FlowSetupConfig) *config.SetupConfig {
	if c == nil {
		return nil
	}
	out := &config.SetupConfig{
		Timeout:         durOf(c.GetTimeout()),
		Rounds:          c.GetRounds(),
		ContinueOnError: c.GetContinueOnError(),
	}
	for _, api := range c.GetApis() {
		out.APIs = append(out.APIs, apiConfigToConfig(api))
	}
	return out
}

func settingsFromConfig(cfg *config.Config, presence parsePresence) *consolepb.FlowSettings {
	if cfg == nil {
		return nil
	}
	s := &consolepb.FlowSettings{
		Protocol:       string(cfg.Protocol),
		Concurrency:    cfg.Concurrency,
		Requests:       cfg.Requests,
		Duration:       durOrNil(cfg.Duration),
		Timeout:        durOrNil(cfg.Timeout),
		Host:           cfg.Host,
		Url:            cfg.URL,
		Method:         cfg.Method,
		Headers:        copyStringMap(cfg.Headers),
		Body:           cfg.Body,
		ThinkTime:      thinkTimeFromConfig(cfg.ThinkTime),
		CsvData:        csvFromConfig(cfg.CSVData),
		Environment:    cfg.Environment,
		Environments:   environmentsFromConfig(cfg.Environments),
		Http:           httpFromConfig(cfg.HTTP, presence),
		Grpc:           grpcFromConfig(cfg.GRPC),
		Websocket:      wsFromConfig(cfg.WebSocket),
		Kafka:          kafkaFromConfig(cfg.Kafka),
		Redis:          redisFromConfig(cfg.Redis),
		Topic:          cfg.Topic,
		Key:            cfg.Key,
		Command:        cfg.Command,
		Args:           append([]string(nil), cfg.Args...),
		Advanced:       advancedFromConfig(cfg.Advanced),
		AbortOnFail:    abortFromConfig(cfg.AbortOnFail),
		Breakpoint:     breakpointFromConfig(cfg.Breakpoint),
		Scenarios:      scenariosFromConfig(cfg.Scenarios),
		ApdexT:         durOrNil(cfg.ApdexT),
		Monitor:        monitorFromConfig(cfg.Monitor),
		Chaos:          chaosFromConfig(cfg.Chaos),
		Storage:        string(cfg.Storage),
		RunMode:        string(cfg.RunMode),
		Connections:    connectionsFromConfig(cfg.Connections),
		PreProcessors:  processorsFromConfig(cfg.PreProcessors),
		PostProcessors: processorsFromConfig(cfg.PostProcessors),
		Script:         scriptFromConfig(cfg.Script),
		Token:          tokenFromConfig(cfg.Token),
		Hook:           hookFromConfig(cfg.Hook),
		Setup:          setupFromConfig(cfg.Setup),
	}
	if cfg.Verify != nil {
		s.Verify = verifyFromConfig(*cfg.Verify)
	}
	if len(cfg.Thresholds) > 0 {
		s.Thresholds = make(map[string]*consolepb.StringList, len(cfg.Thresholds))
		for key, values := range cfg.Thresholds {
			s.Thresholds[key] = &consolepb.StringList{Values: append([]string(nil), values...)}
		}
	}
	s.Outputs = outputsFromConfig(cfg.Outputs)
	s.Notify = notifyFromConfig(cfg.Notify)
	return s
}

func settingsToConfig(s *consolepb.FlowSettings) *config.Config {
	cfg := &config.Config{}
	if s == nil {
		return cfg
	}
	cfg.Protocol = config.ProtocolType(s.GetProtocol())
	cfg.Concurrency = s.GetConcurrency()
	cfg.Requests = s.GetRequests()
	cfg.Duration = durOf(s.GetDuration())
	cfg.Timeout = durOf(s.GetTimeout())
	cfg.Host = s.GetHost()
	cfg.URL = s.GetUrl()
	cfg.Method = s.GetMethod()
	cfg.Headers = copyStringMap(s.GetHeaders())
	cfg.Body = s.GetBody()
	cfg.ThinkTime = thinkTimeToConfig(s.GetThinkTime())
	cfg.CSVData = csvToConfig(s.GetCsvData())
	cfg.Environment = s.GetEnvironment()
	cfg.Environments = environmentsToConfig(s.GetEnvironments())
	cfg.HTTP = httpToConfig(s.GetHttp())
	cfg.GRPC = grpcToConfig(s.GetGrpc())
	cfg.WebSocket = wsToConfig(s.GetWebsocket())
	cfg.Kafka = kafkaToConfig(s.GetKafka())
	cfg.Redis = redisToConfig(s.GetRedis())
	cfg.Topic = s.GetTopic()
	cfg.Key = s.GetKey()
	cfg.Command = s.GetCommand()
	cfg.Args = append([]string(nil), s.GetArgs()...)
	cfg.Advanced = advancedToConfig(s.GetAdvanced())
	cfg.AbortOnFail = abortToConfig(s.GetAbortOnFail())
	cfg.Breakpoint = breakpointToConfig(s.GetBreakpoint())
	cfg.Scenarios = scenariosToConfig(s.GetScenarios())
	cfg.ApdexT = durOf(s.GetApdexT())
	cfg.Monitor = monitorToConfig(s.GetMonitor())
	cfg.Chaos = chaosToConfig(s.GetChaos())
	if s.GetVerify() != nil {
		v := verifyToConfig(s.GetVerify())
		cfg.Verify = &v
	}
	if len(s.GetThresholds()) > 0 {
		cfg.Thresholds = make(map[string][]string, len(s.GetThresholds()))
		for key, values := range s.GetThresholds() {
			cfg.Thresholds[key] = append([]string(nil), values.GetValues()...)
		}
	}
	cfg.Outputs = outputsToConfig(s.GetOutputs())
	cfg.Notify = notifyToConfig(s.GetNotify())
	cfg.Storage = config.StorageMode(s.GetStorage())
	cfg.RunMode = config.RunMode(s.GetRunMode())
	cfg.Connections = connectionsToConfig(s.GetConnections())
	cfg.PreProcessors = processorsToConfig(s.GetPreProcessors())
	cfg.PostProcessors = processorsToConfig(s.GetPostProcessors())
	cfg.Script = scriptToConfig(s.GetScript())
	cfg.Token = tokenToConfig(s.GetToken())
	cfg.Hook = hookToConfig(s.GetHook())
	cfg.Setup = setupToConfig(s.GetSetup())
	return cfg
}

// isRequestType 是否为请求类节点
func isRequestType(t consolepb.FlowNodeType) bool {
	return t == consolepb.FlowNodeType_FLOW_NODE_TYPE_HTTP_REQUEST ||
		t == consolepb.FlowNodeType_FLOW_NODE_TYPE_GRPC_REQUEST ||
		t == consolepb.FlowNodeType_FLOW_NODE_TYPE_WS_SESSION ||
		t == consolepb.FlowNodeType_FLOW_NODE_TYPE_KAFKA_REQUEST ||
		t == consolepb.FlowNodeType_FLOW_NODE_TYPE_REDIS_COMMAND
}

// nodeTypeForProtocol 按协议选择请求节点类型
func nodeTypeForProtocol(protocol string) consolepb.FlowNodeType {
	switch strings.ToLower(strings.TrimSpace(protocol)) {
	case "grpc":
		return consolepb.FlowNodeType_FLOW_NODE_TYPE_GRPC_REQUEST
	case "websocket", "ws":
		return consolepb.FlowNodeType_FLOW_NODE_TYPE_WS_SESSION
	case "kafka":
		return consolepb.FlowNodeType_FLOW_NODE_TYPE_KAFKA_REQUEST
	case "redis":
		return consolepb.FlowNodeType_FLOW_NODE_TYPE_REDIS_COMMAND
	default:
		return consolepb.FlowNodeType_FLOW_NODE_TYPE_HTTP_REQUEST
	}
}

var shortNodeTypes = map[consolepb.FlowNodeType]string{
	consolepb.FlowNodeType_FLOW_NODE_TYPE_HTTP_REQUEST:  "HTTP_REQUEST",
	consolepb.FlowNodeType_FLOW_NODE_TYPE_GRPC_REQUEST:  "GRPC_REQUEST",
	consolepb.FlowNodeType_FLOW_NODE_TYPE_WS_SESSION:    "WS_SESSION",
	consolepb.FlowNodeType_FLOW_NODE_TYPE_KAFKA_REQUEST: "KAFKA_REQUEST",
	consolepb.FlowNodeType_FLOW_NODE_TYPE_REDIS_COMMAND: "REDIS_COMMAND",
	consolepb.FlowNodeType_FLOW_NODE_TYPE_WAIT:          "WAIT",
	consolepb.FlowNodeType_FLOW_NODE_TYPE_SCRIPT:        "SCRIPT",
	consolepb.FlowNodeType_FLOW_NODE_TYPE_EXTRACT:       "EXTRACT",
	consolepb.FlowNodeType_FLOW_NODE_TYPE_ASSERT:        "ASSERT",
	consolepb.FlowNodeType_FLOW_NODE_TYPE_SET_VARIABLE:  "SET_VARIABLE",
	consolepb.FlowNodeType_FLOW_NODE_TYPE_LOOP:          "LOOP",
	consolepb.FlowNodeType_FLOW_NODE_TYPE_BRANCH:        "BRANCH",
	consolepb.FlowNodeType_FLOW_NODE_TYPE_PARALLEL:      "PARALLEL",
	consolepb.FlowNodeType_FLOW_NODE_TYPE_ONCE:          "ONCE",
	consolepb.FlowNodeType_FLOW_NODE_TYPE_SUBFLOW:       "SUBFLOW",
	consolepb.FlowNodeType_FLOW_NODE_TYPE_CHAOS_INJECT:  "CHAOS_INJECT",
}

func nodeTypeShort(t consolepb.FlowNodeType) string {
	if name, ok := shortNodeTypes[t]; ok {
		return name
	}
	return strings.TrimPrefix(t.String(), "FLOW_NODE_TYPE_")
}

func nodeTypeFromShort(raw string) consolepb.FlowNodeType {
	key := strings.ToUpper(strings.TrimSpace(raw))
	key = strings.TrimPrefix(key, "FLOW_NODE_TYPE_")
	for t, name := range shortNodeTypes {
		if name == key {
			return t
		}
	}
	return consolepb.FlowNodeType_FLOW_NODE_TYPE_UNSPECIFIED
}

func abortFromConfig(c *config.AbortOnFailConfig) *consolepb.FlowAbortOnFailConfig {
	if c == nil {
		return nil
	}
	return &consolepb.FlowAbortOnFailConfig{Enabled: c.Enabled, Delay: durOrNil(c.Delay), MinRequests: c.MinRequests}
}

func abortToConfig(c *consolepb.FlowAbortOnFailConfig) *config.AbortOnFailConfig {
	if c == nil {
		return nil
	}
	return &config.AbortOnFailConfig{Enabled: c.GetEnabled(), Delay: durOf(c.GetDelay()), MinRequests: c.GetMinRequests()}
}

func monitorFromConfig(c *config.MonitorConfig) *consolepb.FlowMonitorConfig {
	if c == nil {
		return nil
	}
	out := &consolepb.FlowMonitorConfig{Prometheus: c.Prometheus, Headers: maps.Clone(c.Headers)}
	for _, m := range c.Metrics {
		out.Metrics = append(out.Metrics, &consolepb.FlowMonitorMetric{Name: m.Name, Query: m.Query, Unit: m.Unit})
	}
	return out
}

// monitorToConfig 地址与指标都没填视为未配置：表单里展开又清空不应变成一份校验必败的空配置
func monitorToConfig(c *consolepb.FlowMonitorConfig) *config.MonitorConfig {
	if c == nil || (c.GetPrometheus() == "" && len(c.GetMetrics()) == 0) {
		return nil
	}
	out := &config.MonitorConfig{Prometheus: c.GetPrometheus(), Headers: maps.Clone(c.GetHeaders())}
	for _, m := range c.GetMetrics() {
		out.Metrics = append(out.Metrics, config.MonitorMetric{Name: m.GetName(), Query: m.GetQuery(), Unit: m.GetUnit()})
	}
	return out
}

func breakpointFromConfig(c *config.BreakpointConfig) *consolepb.FlowBreakpointConfig {
	if c == nil {
		return nil
	}
	return &consolepb.FlowBreakpointConfig{Enabled: c.Enabled, P95: durOrNil(c.P95), ErrorRate: c.ErrorRate,
		Sustain: durOrNil(c.Sustain), Delay: durOrNil(c.Delay)}
}

func breakpointToConfig(c *consolepb.FlowBreakpointConfig) *config.BreakpointConfig {
	if c == nil {
		return nil
	}
	return &config.BreakpointConfig{Enabled: c.GetEnabled(), P95: durOf(c.GetP95()), ErrorRate: c.GetErrorRate(),
		Sustain: durOf(c.GetSustain()), Delay: durOf(c.GetDelay())}
}

func scenariosFromConfig(list []config.ScenarioConfig) []*consolepb.FlowScenarioConfig {
	var out []*consolepb.FlowScenarioConfig
	for _, sc := range list {
		out = append(out, &consolepb.FlowScenarioConfig{
			Name: sc.Name, Apis: append([]string(nil), sc.APIs...), Concurrency: sc.Concurrency,
			TargetQps: sc.TargetQPS, Stages: stagesFromConfig(sc.Stages), RampUp: durOrNil(sc.RampUp),
			StartTime: durOrNil(sc.StartTime), Duration: durOrNil(sc.Duration),
		})
	}
	return out
}

func scenariosToConfig(list []*consolepb.FlowScenarioConfig) []config.ScenarioConfig {
	var out []config.ScenarioConfig
	for _, sc := range list {
		out = append(out, config.ScenarioConfig{
			Name: sc.GetName(), APIs: append([]string(nil), sc.GetApis()...), Concurrency: sc.GetConcurrency(),
			TargetQPS: sc.GetTargetQps(), Stages: stagesToConfig(sc.GetStages()), RampUp: durOf(sc.GetRampUp()),
			StartTime: durOf(sc.GetStartTime()), Duration: durOf(sc.GetDuration()),
		})
	}
	return out
}
