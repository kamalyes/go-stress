/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-01-26 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-01-26 23:00:00
 * @FilePath: \go-stress\executor\variable_replacer.go
 * @Description: 变量替换器 - 统一变量解析逻辑
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package executor

import (
	"strings"
	"sync/atomic"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/config"
)

// VariableReplacer 变量替换器（统一处理动态变量和提取变量）
type VariableReplacer struct {
	resolver      *config.VariableResolver // 动态变量解析器（如 {{$timestamp}}）
	extractedVars map[string]string        // 提取的变量（如从上一个API响应中提取的）
	logger        logger.ILogger           // 解析失败告警用，可为 nil

	// warnCount 解析失败次数，仅用于限频告警
	//
	// 模板里写错一个函数名会让「每个请求」都解析失败：逐条 Warn 在压测规模下
	// 会把日志刷成一片，反而看不到真正的原因
	warnCount atomic.Uint64
}

// NewVariableReplacer 创建变量替换器
func NewVariableReplacer(resolver *config.VariableResolver, extractedVars map[string]string, log logger.ILogger) *VariableReplacer {
	if extractedVars == nil {
		extractedVars = make(map[string]string)
	}
	return &VariableReplacer{
		resolver:      resolver,
		extractedVars: extractedVars,
		logger:        log,
	}
}

// ReplaceInAPIConfig 替换 API 配置中的所有变量
func (vr *VariableReplacer) ReplaceInAPIConfig(apiCfg *APIConfig) *APIConfig {
	if apiCfg == nil {
		return nil
	}
	out := new(APIConfig)
	vr.ReplaceInto(out, apiCfg)
	return out
}

// ReplaceInto 把替换结果写进调用方提供的对象
//
// 热路径上每次请求复制一份 APIConfig 是二十多个字段的搬移，而结果只用一次；
// Worker 复用同一个缓冲对象后，这部分堆分配降为零（profile 里约占 3%）
func (vr *VariableReplacer) ReplaceInto(dst, src *APIConfig) {
	if dst == nil || src == nil {
		return
	}

	// 整体复制再覆盖需替换的字段，而非逐字段列举：
	// 逐字段写法漏掉了 Host/Path/Weight/Repeat/DependsOn，APIConfig 以后新增字段
	// 同样会被静默丢成零值——这类缺失不会报错，只会让行为莫名其妙
	*dst = *src
	dst.URL = vr.ReplaceString(src.URL)
	dst.Headers = vr.ReplaceHeaders(src.Headers)
	dst.Body = vr.ReplaceString(src.Body)
	dst.Topic = vr.ReplaceString(src.Topic)
	dst.Key = vr.ReplaceString(src.Key)
	dst.Command = vr.ReplaceString(src.Command)
	if len(src.Args) > 0 {
		args := make([]string, len(src.Args))
		for i, arg := range src.Args {
			args[i] = vr.ReplaceString(arg)
		}
		dst.Args = args
	} else {
		dst.Args = nil
	}
}

// ReplaceString 替换字符串中的变量（两步：1.提取变量 2.动态变量）
func (vr *VariableReplacer) ReplaceString(s string) string {
	if s == "" {
		return s
	}

	// 第一步：替换提取的变量（如 {{.token}}）
	//
	// 先做一次廉价的存在性判断：replaceVars 会对每个变量各做一次全串替换，
	// 变量多、模板长时是 O(变量数 × 串长)；而多数请求的 URL / 头部里并没有
	// 变量占位符，没必要为此遍历整张变量表
	if len(vr.extractedVars) > 0 && strings.Contains(s, "{{.") {
		s = replaceVars(s, vr.extractedVars)
	}

	// 第二步：替换动态变量（如 {{$timestamp}}）
	if vr.resolver != nil {
		resolved, err := vr.resolver.Resolve(s)
		if err != nil {
			// 解析失败时保留原文继续发，但必须留下线索此前静默吞错：
			// 模板里一个未注册的函数就会让整个模板原样发出（占位符全在），
			// 比如发给 WebSocket/JSON 接口的 body 因此变成非法 JSON，
			// 报告里只看得到一堆莫名其妙的连接错误
			//
			// 告警限频：同一份模板会随每个请求反复失败，逐条输出等于刷屏
			if vr.logger != nil {
				if n := vr.warnCount.Add(1); n <= 3 || n%1000 == 0 {
					vr.logger.Warnf("⚠️  变量解析失败，将保留原文发送（累计 %d 次）: %v", n, err)
				}
			}
		} else {
			s = resolved
		}
	}

	return s
}

// ReplaceHeaders 替换 Headers 中的变量（返回新的 map）
func (vr *VariableReplacer) ReplaceHeaders(headers map[string]string) map[string]string {
	if headers == nil {
		return nil
	}

	// 容量多留两个：Worker 随后还要往这份副本里写 traceparent 与请求 ID 头，
	// 按 len 分配会让每请求多触发一次 map 扩容
	newHeaders := make(map[string]string, len(headers)+2)
	for k, v := range headers {
		newHeaders[k] = vr.ReplaceString(v)
	}

	return newHeaders
}

// UpdateExtractedVars 更新提取的变量
func (vr *VariableReplacer) UpdateExtractedVars(vars map[string]string) {
	if vars == nil {
		return
	}
	for k, v := range vars {
		vr.extractedVars[k] = v
	}
}

// GetExtractedVars 获取所有提取的变量
func (vr *VariableReplacer) GetExtractedVars() map[string]string {
	return vr.extractedVars
}
