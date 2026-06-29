/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\core\flow\convert_settings.go
 * @Description: 全局设置、环境、输出、连接与高级配置的转换
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package flow

import (
	"maps"

	consolepb "github.com/kamalyes/go-stress/apis/console"
	"github.com/kamalyes/go-stress/internal/config"
	coreegress "github.com/kamalyes/go-stress/internal/core/egress"
	"github.com/kamalyes/go-stress/internal/model"
	"google.golang.org/protobuf/types/known/structpb"
)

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
		Url:                c.URL,
		Database:           c.Database,
		Org:                c.Org,
		Token:              c.Token,
		FlushInterval:      durOrNil(c.FlushInterval),
		Headers:            maps.Clone(c.Headers),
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
		URL:                c.GetUrl(),
		Database:           c.GetDatabase(),
		Org:                c.GetOrg(),
		Token:              c.GetToken(),
		FlushInterval:      durOf(c.GetFlushInterval()),
		Headers:            maps.Clone(c.GetHeaders()),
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

func functionsFromConfig(items map[string]config.CustomFunctionConfig) map[string]*consolepb.FlowCustomFunctionConfig {
	if len(items) == 0 {
		return nil
	}
	out := make(map[string]*consolepb.FlowCustomFunctionConfig, len(items))
	for name, fn := range items {
		out[name] = &consolepb.FlowCustomFunctionConfig{
			Params:      append([]string(nil), fn.Params...),
			Lang:        fn.Lang,
			Template:    fn.Template,
			Code:        fn.Code,
			Timeout:     fn.Timeout,
			Command:     append([]string(nil), fn.Command...),
			Description: fn.Description,
		}
	}
	return out
}

func functionsToConfig(items map[string]*consolepb.FlowCustomFunctionConfig) map[string]config.CustomFunctionConfig {
	if len(items) == 0 {
		return nil
	}
	out := make(map[string]config.CustomFunctionConfig, len(items))
	for name, fn := range items {
		out[name] = config.CustomFunctionConfig{
			Params:      append([]string(nil), fn.GetParams()...),
			Lang:        fn.GetLang(),
			Template:    fn.GetTemplate(),
			Code:        fn.GetCode(),
			Timeout:     fn.GetTimeout(),
			Command:     append([]string(nil), fn.GetCommand()...),
			Description: fn.GetDescription(),
		}
	}
	return out
}

var egressModes = map[string]consolepb.EgressMode{
	coreegress.ModeDirect: consolepb.EgressMode_EGRESS_MODE_DIRECT,
	coreegress.ModeProxy:  consolepb.EgressMode_EGRESS_MODE_PROXY,
}

var egressStrategies = map[string]consolepb.EgressStrategy{
	coreegress.StrategyRoundRobin: consolepb.EgressStrategy_EGRESS_STRATEGY_ROUND_ROBIN,
	coreegress.StrategyRandom:     consolepb.EgressStrategy_EGRESS_STRATEGY_RANDOM,
}

func egressFromConfig(c *model.EgressConfig) *consolepb.EgressConfig {
	if c == nil {
		return nil
	}
	out := &consolepb.EgressConfig{
		Mode:           egressModes[c.Mode],
		Proxies:        append([]string(nil), c.Proxies...),
		Strategy:       egressStrategies[c.Strategy],
		RequireReceipt: c.RequireReceipt,
	}
	if j := c.SSHJump; j != nil {
		out.SshJump = &consolepb.EgressSSHJump{Host: j.Host, Port: int32(j.Port), User: j.User, KeyPath: j.KeyPath}
	}
	return out
}

func egressToConfig(c *consolepb.EgressConfig) *model.EgressConfig {
	if c == nil {
		return nil
	}
	out := &model.EgressConfig{
		Proxies:        append([]string(nil), c.GetProxies()...),
		RequireReceipt: c.GetRequireReceipt(),
	}
	for literal, mode := range egressModes {
		if mode == c.GetMode() {
			out.Mode = literal
		}
	}
	for literal, strategy := range egressStrategies {
		if strategy == c.GetStrategy() {
			out.Strategy = literal
		}
	}
	if j := c.GetSshJump(); j != nil {
		out.SSHJump = &model.EgressSSHJump{Host: j.GetHost(), Port: int(j.GetPort()), User: j.GetUser(), KeyPath: j.GetKeyPath()}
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
		Mqtt:           mqttFromConfig(cfg.MQTT),
		Socket:         socketFromConfig(cfg.Socket),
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
		Functions:      functionsFromConfig(cfg.Functions),
		Egress:         egressFromConfig(cfg.Egress),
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
	cfg.MQTT = mqttToConfig(s.GetMqtt())
	cfg.Socket = socketToConfig(s.GetSocket())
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
	cfg.Functions = functionsToConfig(s.GetFunctions())
	cfg.Egress = egressToConfig(s.GetEgress())
	return cfg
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
