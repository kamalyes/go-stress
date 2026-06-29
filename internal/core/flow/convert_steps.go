/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\core\flow\convert_steps.go
 * @Description: 用例步骤的思考时间、断言、提取、处理器、脚本与钩子转换
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package flow

import (
	consolepb "github.com/kamalyes/go-stress/apis/console"
	"github.com/kamalyes/go-stress/internal/config"
)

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
