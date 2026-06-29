/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2025-12-30 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-01-26 20:10:56
 * @FilePath: \go-stress\pkg\executor\worker_verify.go
 * @Description: 依赖跳过、变量提取与断言校验
 *
 * Copyright (c) 2025 by kamalyes, All Rights Reserved.
 */
package executor

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/kamalyes/go-stress/pkg/verify"
)

// handleVerificationAndErrors 处理验证与错误，返回本次请求最终的失败原因
//
// 返回 nil 表示请求成功返回非 nil 时调用方须据此把结果标记为失败 ——
// 此前这里返回的是一个 bool，而它同时承担了两件事：「验证是否通过」与
// 「是否阻断依赖本 API 的后续请求」两者被 continue_on_failure 搅在一起：
// 该项为真时 bool 仍是 true，于是「验证失败但不阻断依赖」被当成了「请求成功」
//
// 现在拆开：返回值只回答「这次请求算不算失败」，
// 而是否阻断依赖由 markAPIFailedLocal 单独决定
func (w *Worker) handleVerificationAndErrors(apiCfg *APIConfig, resp *Response, err error) error {
	// 请求本身失败
	if err != nil {
		w.markAPIFailedLocal(apiCfg.Name)
		w.logger.Errorf("❌ Worker %d: API [%s] 请求失败: %v，后续依赖的API将被跳过", w.id, apiCfg.Name, err)
		return err
	}

	if len(apiCfg.Verify) == 0 || resp == nil {
		return nil
	}

	verifyErr := w.executeVerifications(apiCfg, resp)
	if verifyErr == nil {
		return nil
	}

	// continue_on_failure 只决定是否阻断依赖，不决定这条请求算不算失败：
	// 字段语义是「验证失败时是否继续执行（不阻断后续API）」，与成功率无关
	if allContinueOnFailure(apiCfg.Verify) {
		w.logger.Warnf("⚠️  Worker %d: API [%s] %v，已设置忽略错误，不阻断后续 API", w.id, apiCfg.Name, verifyErr)
	} else {
		w.markAPIFailedLocal(apiCfg.Name)
		w.logger.Errorf("❌ Worker %d: API [%s] %v，后续依赖的API将被跳过", w.id, apiCfg.Name, verifyErr)
	}
	return verifyErr
}

// allContinueOnFailure 是否所有验证都允许失败后继续
func allContinueOnFailure(rules []VerifyConfig) bool {
	for i := range rules {
		if !rules[i].ContinueOnFailure {
			return false
		}
	}
	return true
}

// executeRequest 执行单次请求（统一方法）
func (w *Worker) executeRequest(ctx context.Context) {
	if w.apiSelector == nil {
		w.logger.Error("Worker 缺少 API选择器")
		return
	}

	apiCfg := w.apiSelector.Next()
	if apiCfg == nil {
		w.logger.Error("API选择器返回空配置")
		w.logger.Errorf("❌ Worker %d: 无法获取请求配置", w.id)
		return
	}
	w.executeRequestUnified(ctx, apiCfg, 0)
}

// executeRequestByName 按名称执行指定的 API（用于依赖链模式）
func (w *Worker) executeRequestByName(ctx context.Context, apiName string, resolver *DependencyResolver, groupID uint64) {
	if resolver == nil {
		w.logger.Errorf("❌ Worker %d: 无法获取请求配置", w.id)
		return
	}
	apiCfg := resolver.GetAPI(apiName)
	if apiCfg == nil {
		w.logger.Errorf("找不到 API [%s]", apiName)
		w.logger.Errorf("❌ Worker %d: 无法获取请求配置", w.id)
		return
	}
	w.executeRequestUnified(ctx, apiCfg, groupID)
}

// markAPIFailedLocal 标记API在本地上下文中失败
func (w *Worker) markAPIFailedLocal(apiName string) {
	w.depContext.failedAPIs[apiName] = true
}

// dependenciesOf 取该 API 声明的依赖列表
//
// 非依赖链模式、解析器缺失或找不到该 API 时返回 nil跳过判定与失败依赖列表
// 原先各写一遍这段前置检查，任何一处改动都要同步另一处
func (w *Worker) dependenciesOf(apiName string) []string {
	if w.apiSelector == nil || !w.apiSelector.HasDependencies() {
		return nil
	}

	resolver := w.apiSelector.GetDependencyResolver()
	if resolver == nil {
		return nil
	}

	api := resolver.GetAPI(apiName)
	if api == nil {
		return nil
	}
	return api.DependsOn
}

// shouldSkipAPI 检查是否应该跳过该API（基于本地上下文）
func (w *Worker) shouldSkipAPI(apiName string) bool {
	for _, dep := range w.dependenciesOf(apiName) {
		if w.depContext.failedAPIs[dep] {
			return true
		}
	}
	return false
}

// getFailedDependencies 获取失败的依赖API列表
func (w *Worker) getFailedDependencies(apiName string) []string {
	var failedDeps []string
	for _, dep := range w.dependenciesOf(apiName) {
		if w.depContext.failedAPIs[dep] {
			failedDeps = append(failedDeps, dep)
		}
	}
	return failedDeps
}

// buildPlannedVerifications 构建计划的验证规则（虽未执行，但记录配置）
func (w *Worker) buildPlannedVerifications(apiCfg *APIConfig) []VerificationResult {
	if len(apiCfg.Verify) == 0 {
		return nil
	}

	var verifications []VerificationResult
	for _, v := range apiCfg.Verify {
		verifications = append(verifications, VerificationResult{
			Type:    v.Type,
			Success: false, // 未执行
			Skipped: true,  // 标记为跳过
			Message: "未执行（请求被跳过）",
			Expect:  fmt.Sprintf("%v", v.Expect),
			Actual:  "-",
		})
	}
	return verifications
}

// replaceVars 替换字符串中的变量占位符 {{.apiName.varName}}
func replaceVars(text string, vars map[string]string) string {
	result := text
	for key, value := range vars {
		placeholder := "{{." + key + "}}"
		result = strings.ReplaceAll(result, placeholder, value)
	}
	return result
}

// extractAndStoreVarsLocal 提取响应数据并存储到本地上下文，并返回提取的原始变量
func (w *Worker) extractAndStoreVarsLocal(apiCfg *APIConfig, req *Request, resp *Response) map[string]string {
	// 构建默认值映射
	defaultValues := make(map[string]string)
	for _, extCfg := range apiCfg.Extractors {
		if extCfg.Default != "" {
			defaultValues[extCfg.Name] = extCfg.Default
		}
	}

	// 取（或首次构造）该 API 的提取器管理器，详见 extractorCache 的说明
	manager, err := w.extractorManagerFor(apiCfg)
	if err != nil {
		w.logger.Errorf("Worker %d: 创建提取器失败 [%s]: %v", w.id, apiCfg.Name, err)
		return nil
	}

	// 构造提取器上下文（传递请求和响应）
	extractCtx := &ExtractorContext{
		Request:   req,
		Response:  resp,
		Variables: w.depContext.extractedVars,
	}

	// 提取所有变量
	extractedVars := manager.ExtractAll(extractCtx, defaultValues)

	// 存储到本地上下文
	if len(extractedVars) > 0 {
		for k, v := range extractedVars {
			// 使用 apiName.varName 作为key
			key := apiCfg.Name + "." + k
			w.depContext.extractedVars[key] = v
		}
		// 只在首个命中时打一条示例：本条原先每个带提取器的请求都执行一次
		// 字符串格式化，高 QPS 下仅日志参数拼装就是可观的 CPU 与 GC 负担
		if !w.extractLogged {
			w.extractLogged = true
			w.logger.Debugf("📦 Worker %d: API [%s] 提取了 %d 个变量（后续请求不再重复记录）",
				w.id, apiCfg.Name, len(extractedVars))
		}
	}

	return extractedVars
}

// extractorManagerFor 返回该 API 的提取器管理器，首次调用时构造并缓存
func (w *Worker) extractorManagerFor(apiCfg *APIConfig) (*ExtractorManager, error) {
	if manager, ok := w.extractorCache[apiCfg.Name]; ok {
		return manager, nil
	}

	manager, err := NewExtractorManager(apiCfg.Extractors, w.logger)
	if err != nil {
		return nil, err
	}
	w.extractorCache[apiCfg.Name] = manager
	return manager, nil
}

// executeVerifications 执行API级别的验证
func (w *Worker) executeVerifications(apiCfg *APIConfig, resp *Response) error {
	// failed 记录未通过的规则类型
	var failed []string

	for _, verifyCfg := range apiCfg.Verify {
		// 复制验证配置，以便修改而不影响原配置
		verifyConfig := verifyCfg

		// 解析验证配置中的变量与函数
		//
		// 期望值可能是字符串，也可能是 JSON_SUBSET 那种嵌套对象，两层都要递归解析；
		// 只处理 string 时 expect: {trace: "{{.trace_id}}"} 会原样参与比对，永远不等
		verifyConfig.Expect = w.resolveTemplateValue(verifyConfig.Expect)

		// 解析 JSONPath 中的变量（顺序同理：依赖变量先行）
		if verifyConfig.JSONPath != "" {
			verifyConfig.JSONPath = replaceVars(verifyConfig.JSONPath, w.depContext.extractedVars)
			if w.varResolver != nil {
				if resolved, err := w.varResolver.Resolve(verifyConfig.JSONPath); err == nil {
					verifyConfig.JSONPath = resolved
				}
			}
		}

		// 直接创建HTTP验证器（使用 verify 模块）
		httpVerifier := verify.NewHTTPVerifier(&verifyConfig)

		// 执行验证
		//
		// 不在首个失败处返回：那样后续规则根本不会执行，它们的结果也就不会
		// 进入 resp.Verifications，报告里的验证条目会比配置声明的少 ——
		// 使用者会以为那些规则通过了，其实从未跑过
		before := len(resp.Verifications)
		isValid, verifyErr := httpVerifier.Verify(resp)
		labelVerifications(resp.Verifications[before:], &verifyCfg)
		if !isValid {
			failed = append(failed, string(verifyConfig.Type))
			w.logger.Debugf("Worker %d: API [%s] 验证 %s 未通过: %v",
				w.id, apiCfg.Name, verifyConfig.Type, verifyErr)
		}
	}

	if len(failed) == 0 {
		return nil
	}

	// 错误文本只含规则类型，不含实际响应内容
	//
	// 统计里的错误表以错误文本为键做聚合：把响应体拼进来会让每个不同的响应
	// 各占一行，既看不出规律，也让错误表随请求数无界增长
	// 逐条的实际值记在 RequestResult.Verifications 里，报告明细可查
	//
	// 状态码断言没过时带上实际状态码：状态码只有寥寥几种，不会让错误表膨胀，
	// 而 503、429、500 各自出现的时段和原因完全不同，混成一行就分不清
	if slices.Contains(failed, string(verify.VerifyTypeStatusCode)) && resp.StatusCode > 0 {
		return fmt.Errorf("验证失败: %s（HTTP %d，共 %d/%d 条未通过）",
			strings.Join(failed, ", "), resp.StatusCode, len(failed), len(apiCfg.Verify))
	}
	return fmt.Errorf("验证失败: %s（共 %d/%d 条未通过）",
		strings.Join(failed, ", "), len(failed), len(apiCfg.Verify))
}

// labelVerifications 给本条规则产出的结果补上字段、操作符与描述
//
// 断言通过率按这几项区分规则：验证器只在部分类型里填字段，不补的话
// 同一接口上两条 JSONPATH 规则会被并成一行；字段取配置原文，
// 不取变量渲染后的值，免得同一条规则随变量取值裂成多行
func labelVerifications(results []VerificationResult, cfg *VerifyConfig) {
	for i := range results {
		r := &results[i]
		if r.Field == "" {
			r.Field = cfg.JSONPath
		}
		if r.Operator == "" {
			r.Operator = string(cfg.Operator)
		}
		if r.Description == "" {
			r.Description = cfg.Description
		}
	}
}

// resolveTemplateValue 递归解析期望值里的占位符
//
// 顺序必须是「先依赖变量、后动态模板」，与 body 路径的 ReplaceString 一致：
// 反过来 {{.create_ticket.session_id}} 会先被模板引擎渲染成 <no value>，
// 之后的 replaceVars 再也匹配不到原占位符，交叉校验的期望值就永久失真
func (w *Worker) resolveTemplateValue(value any) any {
	switch typed := value.(type) {
	case string:
		if !strings.Contains(typed, "{{") {
			return typed
		}
		resolved := replaceVars(typed, w.depContext.extractedVars)
		if w.varResolver != nil {
			if out, err := w.varResolver.Resolve(resolved); err == nil {
				resolved = out
			}
		}
		return resolved

	case map[string]any:
		out := make(map[string]any, len(typed))
		for key, item := range typed {
			out[key] = w.resolveTemplateValue(item)
		}
		return out

	case []any:
		out := make([]any, len(typed))
		for i, item := range typed {
			out[i] = w.resolveTemplateValue(item)
		}
		return out

	default:
		return value
	}
}
