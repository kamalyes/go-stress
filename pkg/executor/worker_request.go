/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2025-12-30 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-01-26 20:10:56
 * @FilePath: \go-stress\pkg\executor\worker_request.go
 * @Description: 单次请求执行：渲染、发送、令牌刷新与失败记账
 *
 * Copyright (c) 2025 by kamalyes, All Rights Reserved.
 */
package executor

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/pkg/scripting"
	"github.com/kamalyes/go-stress/pkg/types"
)

// executeRequestUnified 统一的请求执行方法（消除重复代码）
//
// apiCfg 与 groupID 由调用方直接传入：此前每请求都要构造请求源对象与
// RequestContext 两个堆对象，而它们只在本函数开头读取一次
// [EN] apiCfg and groupID are passed in directly. Previously each request allocated a request-source
// object and a RequestContext only to read these two fields once at the top of this function.
func (w *Worker) executeRequestUnified(ctx context.Context, apiCfg *APIConfig, groupID uint64) {

	// 检查是否应该跳过
	if w.shouldSkipAPI(apiCfg.Name) {
		w.recordSkippedRequest(apiCfg, groupID)
		return
	}

	// 后台保活任务写入的共享变量：每轮请求前同步一次
	//
	// 共享表没变时只是一次原子读；变了才复制，而它只有保活脚本写过的那几个键
	w.sharedGen = w.shared.Sync(w.depContext.extractedVars, w.sharedGen)

	// 使用统一的变量替换器（同时处理提取变量和动态变量）
	replacer := w.replacer

	// 前置处理器：查表/查缓存/查消息，输出直接进变量表，
	// 因此紧随其后的变量替换立刻就能把这些值用到 URL/请求头/请求体里
	if w.processors.HasPhase(config.ProcessorPhasePre) {
		if procErr := w.processors.Run(ctx, config.ProcessorPhasePre, apiCfg,
			w.depContext.extractedVars, replacer); procErr != nil {
			w.recordProcessorFailure(apiCfg, groupID, procErr)
			return
		}
	}

	// 取本次生效的脚本钩子：API 级配置按字段覆盖顶层
	//
	// 在渲染之前取：脚本配置不参与变量替换，续期重放时复用同一份即可
	hooks, scriptErr := w.scripts.HooksFor(apiCfg)
	if scriptErr != nil {
		w.recordProcessorFailure(apiCfg, groupID, scriptErr)
		return
	}

	// 为本次请求生成 trace 标识，三处同时用上：
	//  1. 放进 ctx —— go-logger 的 *Context* 系列会自动把 trace_id 带进日志，
	//     于是同一请求在本工具里产生的多条日志能串起来
	//  2. 注入 traceparent 请求头 —— 被压服务只要接了链路中间件就会续上同一条
	//     trace，服务端日志因此能与此处的结果对齐框架侧的问题即使当下改不了，
	//     至少能从一条失败请求直查到服务端那次调用
	//  3. 记入 RequestResult —— 报告与存储里留下可检索的线索
	//
	// 重放沿用同一个 trace_id：它就是「同一次业务请求」，换一个反而对不上
	traceID, traceparent := w.trace.next()
	ctx = logger.ContextWithTraceID(ctx, traceID)

	// 发送 + 令牌续期重放
	//
	// 令牌过期后继续用旧令牌只会得到一片 401：命中触发状态码时先重跑令牌链，
	// 再用新令牌把这条请求重放一次重放成功则这条请求按成功记录，
	// 报告里的失败率才反映服务本身，而不是会话寿命
	rawAPI := apiCfg
	var resp *Response
	var err error
	// lateness 最后一次发出比计划时刻晚了多少，随结果交给收集器做协调遗漏校正
	var lateness types.Lateness
	// HTTP 缓存：cached 为本次可用的缓存条目，conditional 表示最终发出的是条件请求
	needBody := w.cache != nil && w.needsBody(rawAPI, hooks)
	var cached *cacheEntry
	var conditional bool
	for attempt := 0; ; attempt++ {
		rendered, renderErr := w.renderRequest(ctx, rawAPI, hooks, traceID, traceparent)
		if renderErr != nil {
			// 与前置处理器失败同一口径：请求没发出去，单独记一条失败
			w.recordProcessorFailure(rawAPI, groupID, renderErr)
			return
		}
		apiCfg = rendered

		// 新鲜期内直接复用，不发请求；过期了带上校验值发条件请求
		if w.cache != nil {
			var fresh bool
			cached, fresh = w.cache.lookup(&w.requestBuf, needBody, time.Now())
			if fresh {
				w.serveFromCache(ctx, rawAPI, apiCfg, cached, groupID)
				return
			}
			conditional = cached != nil && addConditional(&w.requestBuf, cached)
		}

		// 集合点：攒齐一批再同时放行；放在渲染之后，放行瞬间就能发出，令牌续期的重放不再集合
		if attempt == 0 && !w.rendezvous.Arrive(ctx, apiCfg.Name) {
			return
		}

		// 定速压测：等到本请求被允许发出为止
		//
		// 放在真正调用 handler 之前、变量替换之后：等待期间不占用任何连接，
		// 且被限流推迟的时间不会被计入请求耗时；晚于计划时刻的部分单独记在 lateness 里
		var ok bool
		if lateness, ok = w.limiter.Wait(ctx); !ok {
			return
		}

		// 执行请求（通过中间件链）
		resp, err = w.handler(ctx, &w.requestBuf)

		// 轮次结束导致的在途请求取消不应记为失败；请求级超时仍由存活的轮次 context 区分
		if err != nil && ctx.Err() != nil &&
			(errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)) {
			return
		}

		if !w.shouldRefreshToken(apiCfg.Name, resp, attempt) {
			break
		}
		w.refreshTokenChain(ctx, apiCfg.Name, resp.StatusCode, attempt, groupID)
	}
	req := &w.requestBuf

	// 304 沿用缓存内容交给提取、断言与钩子；报告里仍记线上真实的 304 与字节数
	wire, revalidated := resp, false
	if w.cache != nil && err == nil && resp != nil {
		w.cache.recordResponse(apiCfg.Name, conditional)
		switch {
		case resp.StatusCode == http.StatusNotModified && conditional:
			resp, revalidated = w.cache.revalidate(cached, resp, time.Now()), true
			w.cache.ledger.counters(apiCfg.Name).notModified.Add(1)
		case resp.StatusCode == http.StatusOK:
			w.cache.store(req, resp, needBody, time.Now())
		}
	}

	// 先提取变量（无论验证是否通过都提取）
	var extractedVars map[string]string
	if len(apiCfg.Extractors) > 0 && resp != nil {
		extractedVars = w.extractAndStoreVarsLocal(apiCfg, req, resp)
	}

	// 响应钩子：提取器之后、断言之前执行
	//
	// 提取出的变量此时已进入变量表，脚本可以据此改写变量供后续 API 使用；
	// resp 只读，避免脚本悄悄改掉报告里展示的响应内容
	// 轮次结束时的在途响应不跑钩子：取消失败并不代表脚本有问题
	var scriptRespErr error
	if hooks != nil && hooks.Response != nil && resp != nil && ctx.Err() == nil {
		luaReq := scripting.Request{Method: req.Method, URL: req.URL, Headers: req.Headers, Body: req.Body}
		luaResp := scripting.Response{
			StatusCode: resp.StatusCode,
			Headers:    resp.Headers,
			Body:       string(resp.Body),
			Duration:   resp.Duration,
		}
		if hookErr := w.scriptSession(hooks).Run(ctx, hooks.Response, hooks.Timeout,
			w.depContext.extractedVars, &luaReq, &luaResp); hookErr != nil {
			w.logger.Errorf("❌ Worker %d: API [%s] 响应脚本执行失败: %v", w.id, apiCfg.Name, hookErr)
			scriptRespErr = hookErr
		}
	}

	// 验证和错误处理
	//
	// reqErr 是本次请求最终的失败原因：传输层错误或验证失败
	// 它必须传给 BuildRequestResult —— 此前那里只收传输层的 err，于是
	// 「HTTP 200 但验证不通过」被记为成功，成功率 100% 而断言全红
	reqErr := w.handleVerificationAndErrors(apiCfg, resp, err)
	// 脚本失败同样算这次请求失败：签名算不出来，请求本身已不可信
	reqErr = errors.Join(reqErr, scriptRespErr)

	// 后置处理器：把这次响应写回库/缓存/消息队列
	//
	// 放在验证之后、记录结果之前：验证失败也照样执行（压测常要留一份失败现场），
	// 而处理器按 stop 策略失败时要并进本条请求的失败原因
	if w.processors.HasPhase(config.ProcessorPhasePost) {
		restore := w.processors.SeedResponse(w.depContext.extractedVars, resp)
		procErr := w.processors.Run(ctx, config.ProcessorPhasePost, apiCfg,
			w.depContext.extractedVars, replacer)
		restore()
		if procErr != nil {
			w.logger.Errorf("❌ Worker %d: API [%s] 后置处理器失败: %v", w.id, apiCfg.Name, procErr)
			reqErr = errors.Join(reqErr, procErr)
		}
	}

	// 验证失败时提取的变量仍然可用（可能为空或默认值）
	if reqErr != nil && err == nil && len(extractedVars) > 0 {
		w.logger.Warnf("⚠️  Worker %d: API [%s] 验证失败，但已提取 %d 个变量（可能为空或默认值）", w.id, apiCfg.Name, len(extractedVars))
	}

	// 记录结果
	result := BuildRequestResult(resp, reqErr)
	result.ExtractedVars = extractedVars
	result.APIName = apiCfg.Name
	result.GroupID = groupID
	result.TraceID = traceID
	result.Lateness = lateness
	if revalidated {
		result.StatusCode = wire.StatusCode
		result.Size = float64(len(wire.Body))
		result.ResponseHeaders = wire.Headers
		result.ResponseBody = truncateBytes(wire.Body)
	}
	// 回捞服务端自己的追踪 ID：对端没接 W3C 链路、只回带自建 ID 时，
	// 这是唯一能把一次失败请求定位到对方日志的线索
	if resp != nil && w.capture.enabled() {
		result.ServerTraceHeader, result.ServerTraceID = w.capture.find(resp.Headers)
	}
	w.collect(result)

	// 内嵌资源：页面本身成功才拉，失败的页面浏览器也不会继续加载资源
	if res := rawAPI.EmbeddedResources; res != nil && err == nil && resp != nil &&
		resp.StatusCode < 400 && ctx.Err() == nil {
		w.fetchResources(ctx, apiCfg.Name, res, req, resp, groupID)
	}
}

// renderRequest 按当前变量表渲染请求，首次发送与续期后的重放共用
//
// 重放必须重新渲染：请求头里的 {{.login.access_token}} 在上一次渲染时
// 已经展开成旧令牌，直接复用请求对象等于带着过期令牌再打一次
func (w *Worker) renderRequest(ctx context.Context, apiCfg *APIConfig,
	hooks *scriptHooks, traceID, traceparent string) (*APIConfig, error) {
	// 复用 Worker 内的配置缓冲：替换结果只在本轮请求内有效
	w.replacer.ReplaceInto(&w.apiBuf, apiCfg)
	rendered := &w.apiBuf

	// 复用 Worker 内的请求对象：每请求一次小结构分配本身不贵，
	// 但压测里它乘上请求数就是纯 GC 压力
	w.requestBuf = Request{URL: rendered.URL, Method: rendered.Method, Headers: rendered.Headers, Body: rendered.Body,
		Topic: rendered.Topic, Key: rendered.Key, Command: rendered.Command, Args: rendered.Args}
	req := &w.requestBuf

	// 请求钩子：变量替换已完成，脚本看到的 URL/请求头/请求体就是即将发出的内容，
	// 因此可以基于最终内容签名；脚本改写后的字段直接作用在本次请求上
	if hooks != nil && hooks.Request != nil {
		luaReq := scripting.Request{Method: req.Method, URL: req.URL, Headers: req.Headers, Body: req.Body}
		if err := w.scriptSession(hooks).Run(ctx, hooks.Request, hooks.Timeout,
			w.depContext.extractedVars, &luaReq, nil); err != nil {
			return nil, err
		}
		req.Method, req.URL, req.Body, req.Headers = luaReq.Method, luaReq.URL, luaReq.Body, luaReq.Headers
	}

	if w.injectTraceHeader {
		// Headers 来自 ReplaceHeaders 的新 map，就地写入不会污染原始配置；
		// 但配置未声明任何头时它是 nil，需先建出来
		if req.Headers == nil {
			req.Headers = make(map[string]string, 2)
		}
		req.Headers[HeaderTraceparent] = traceparent
		// 请求 ID 头取同一个 trace-id：对端无论记的是哪个头，回头都能
		// 用同一个值在本工具的报告里反查到这一次请求
		if w.requestIDHeader != "" {
			req.Headers[w.requestIDHeader] = traceID
		}
	}
	return rendered, nil
}

// shouldRefreshToken 本次响应是否该触发令牌续期
//
// 四个条件缺一不可：配了续期、响应命中触发码、当前不是续期链自身、
// 本请求还有重放额度续期链自身不再续期，否则链里的 401 会把自己套进去
func (w *Worker) shouldRefreshToken(apiName string, resp *Response, attempt int) bool {
	if resp == nil || !w.token.Enabled() || w.tokenRefreshing {
		return false
	}
	if attempt >= w.token.MaxRefreshOrDefault() || w.token.IsChainAPI(apiName) {
		return false
	}
	return w.token.Triggered(resp.StatusCode)
}

// refreshTokenChain 按序重跑续期链
//
// 链上的请求走同一条执行路径：断言、提取器、签名脚本全部复用，
// 续出来的新令牌经共享表广播给所有 Worker，紧随其后的重放立刻可用
//
// 整条链挂在 SharedVars.SingleFlight 上：-c 500 同时收到 401 时只有第一个
// Worker 真的去换令牌，其余等它结束复用同一份结果refresh_token 一次性的
// 服务上，各自刷新会互相作废，刚续上的请求立刻又 401
//
// 续期请求本身也是真实流量（会打到令牌接口），照常计入统计与 API 汇总；
// 这样「为了续上凭证多打了多少续期请求」在报告里看得见，而不是被悄悄抹掉
func (w *Worker) refreshTokenChain(ctx context.Context, apiName string, status, attempt int, groupID uint64) {
	resolver := w.apiSelector.GetDependencyResolver()
	if resolver == nil {
		// 续期依赖「按名字取 API」，没有依赖链就无从执行
		w.logger.Warnf("⚠️  Worker %d: API [%s] 返回 %d，但当前配置没有依赖链，无法续期令牌", w.id, apiName, status)
		return
	}

	// 首次续期打一行日志；后续不再重复，避免令牌长期失效时刷满日志
	if !w.tokenRefreshed {
		w.tokenRefreshed = true
		w.logger.Warnf("🔁 Worker %d: API [%s] 返回 %d，令牌已过期，重跑令牌链 %v 后续上（第 %d 次重放）",
			w.id, apiName, status, w.token.APIs, attempt+1)
	}

	// 以本 Worker 上次合并到的代数作为观察值：若别的 Worker 已经续过，
	// 共享表代数必然前进，此时无需再跑一遍链，只需把新令牌合并进来重放
	executed, err := w.shared.SingleFlight(ctx, w.sharedGen, func(callCtx context.Context) error {
		w.tokenRefreshing = true
		defer func() { w.tokenRefreshing = false }()

		// 在共享表副本上叠加本次链上取到的变量：整表替换会顺手丢掉
		// 种子变量与保活任务写入的值，而它们同样要对其他 Worker 可见
		base := w.shared.Snapshot()
		for _, name := range w.token.APIs {
			if callCtx.Err() != nil {
				return callCtx.Err()
			}
			w.executeRequestByName(callCtx, name, resolver, groupID)
			// 链上任一环失败（参数失效、验证不通过）就没有可用的新令牌，
			// 返回错误让代数停在原地，下一次 401 还能再试一次
			if w.depContext.failedAPIs[name] {
				return fmt.Errorf("续期链 [%s] 执行失败", name)
			}
		}
		for key, value := range w.depContext.extractedVars {
			base[key] = value
		}
		w.shared.Commit(base)
		return nil
	})

	// 无论本次是否由自己执行，都把共享表里最新的值并进本地变量表，
	// 紧随其后的重放才拿得到别人续出来的新令牌
	w.sharedGen = w.shared.Sync(w.depContext.extractedVars, w.sharedGen)

	// 续期次数进报告：失败率不该替会话寿命背锅，但「续了几次」必须可查
	// 只统计真正跑了链的那次，等待别人结果的 Worker 不重复计数
	if executed {
		w.collector.AddTokenRefresh()
	}

	if err != nil {
		if ctx.Err() == nil {
			w.logger.Errorf("❌ Worker %d: API [%s] 令牌续期失败: %v", w.id, apiName, err)
		}
		return
	}
	if !executed {
		w.logger.Debugf("🔁 Worker %d: API [%s] 令牌已由其他 Worker 续期，直接重放", w.id, apiName)
	}
}

// newFailedResult 构造一条“请求没有真正发出”的失败记录
//
// 跳过与前置处理器失败共用同一组基础字段：成功标记、接口信息、计划中的验证项都与这条请求相关，
// 差异只在失败原因与是否标记为跳过，由调用方补齐
//
// [EN] Builds the result of a request that never went out. A skip and a pre-processor failure share the same base
// fields: the success flag, the API identity and the planned verifications all belong to this request, and the caller
// only adds the reason and the skip flag.
func (w *Worker) newFailedResult(apiCfg *APIConfig, groupID uint64) *RequestResult {
	return &RequestResult{
		Success:       false,
		GroupID:       groupID,
		APIName:       apiCfg.Name,
		URL:           apiCfg.URL,
		Method:        apiCfg.Method,
		Timestamp:     time.Now(),
		Verifications: w.buildPlannedVerifications(apiCfg),
	}
}

// recordProcessorFailure 记录前置处理器失败（本次请求未发出）
//
// 与 recordSkippedRequest 区分开：跳过是依赖链上游失败导致的「没轮到」，
// 这里是「轮到它了但取数失败」，在报告里要能一眼看出差别
func (w *Worker) recordProcessorFailure(apiCfg *APIConfig, groupID uint64, err error) {
	w.markAPIFailedLocal(apiCfg.Name)
	w.logger.Errorf("❌ Worker %d: API [%s] 前置处理器失败，本次请求未发出: %v", w.id, apiCfg.Name, err)

	result := w.newFailedResult(apiCfg, groupID)
	result.Error = err
	w.collect(result)
}

// recordSkippedRequest 记录跳过的请求
func (w *Worker) recordSkippedRequest(apiCfg *APIConfig, groupID uint64) {
	// 使用统一的变量替换器
	replacer := w.replacer
	replacer.ReplaceInto(&w.apiBuf, apiCfg)
	apiCfg = &w.apiBuf

	// 找出具体失败的依赖API
	failedDeps := w.getFailedDependencies(apiCfg.Name)
	skipReason := fmt.Sprintf("依赖的API失败: %s", strings.Join(failedDeps, ", "))

	// 跳过该API，记录完整配置但标记为跳过
	result := w.newFailedResult(apiCfg, groupID)
	result.Skipped = true
	result.SkipReason = skipReason
	result.Error = errors.New(skipReason)
	result.Headers = apiCfg.Headers
	result.Body = apiCfg.Body
	w.collect(result)
	w.logger.Warnf("⏭️  Worker %d: 跳过 API [%s]，%s", w.id, apiCfg.Name, skipReason)
}
