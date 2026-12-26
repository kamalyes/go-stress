/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2025-12-30 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-01-26 20:10:56
 * @FilePath: \go-stress\executor\worker.go
 * @Description: Worker实现
 *
 * Copyright (c) 2025 by kamalyes, All Rights Reserved.
 */
package executor

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/pkg/scripting"
	"github.com/kamalyes/go-stress/pkg/statistics"
	"github.com/kamalyes/go-stress/pkg/types"
	"github.com/kamalyes/go-stress/pkg/verify"
	"github.com/kamalyes/go-toolbox/pkg/mathx"
)

// WorkerDependencyContext 每个 worker 的本地依赖上下文
type WorkerDependencyContext struct {
	extractedVars map[string]string // 本地提取的变量
	failedAPIs    map[string]bool   // 本地失败的 API
}

// NewWorkerDependencyContext 创建新的依赖上下文
func NewWorkerDependencyContext() *WorkerDependencyContext {
	return &WorkerDependencyContext{
		extractedVars: make(map[string]string),
		failedAPIs:    make(map[string]bool),
	}
}

// reset 清空上下文以供下一轮请求复用
//
// 原先每轮请求都 new 一个新上下文，等于每请求两次 map 分配；而上下文的生命周期
// 不超过一轮请求（RequestContext 只在 executeRequestUnified 内存活，收集到的结果
// 持有的是 ExtractAll 新建的 map，不与此处的 map 共享底层），因此原地清空即可
func (c *WorkerDependencyContext) reset() {
	clear(c.extractedVars)
	clear(c.failedAPIs)
}

// Worker 工作单元
type Worker struct {
	id          uint64
	client      Client
	handler     RequestHandler
	collector   *statistics.Collector
	reqCount    uint64
	apiSelector APISelector              // API选择器（统一入口）
	varResolver *config.VariableResolver // 动态变量解析器
	controller  Controller               // 控制器
	depContext  *WorkerDependencyContext // 本地依赖上下文
	logger      logger.ILogger

	// trace 本 Worker 专属的 trace 标识生成器（无锁，详见 traceGen）
	trace             *traceGen
	injectTraceHeader bool
	requestIDHeader   string        // 主动带上的请求 ID 头名，空串表示不带
	capture           *traceCapture // 从响应头回捞服务端追踪 ID（全部 Worker 共享，只读）

	// think 思考时间的等待器；thinkTime 为全局默认，可被 APIConfig.ThinkTime 覆盖
	think *thinkTimer
	// 业务事务（一轮依赖链）的记账：本轮是否有步骤没成功、思考时间共等了多久
	iterFailed bool
	iterThink  time.Duration
	thinkTime  *config.ThinkTimeConfig

	// csv CSV 数据源的本地取数游标，未配置数据源时为 nil
	csv *csvCursor

	// row 当前使用的数据行（未配置数据源时为 nil）
	row []string
	// rowSeq 本 Worker 已取过的行号，仅用于日志
	rowSeq uint64
	// rowBound 当前行已绑定给本 Worker，后续轮次直接复用
	rowBound bool
	// bindRow 序列跑完后是否绑定当前行（来自 csv_data.bind_row）
	bindRow bool
	// rotateRows 入口 API 失败时最多换几行重试（来自 csv_data.rotate_rows）
	rotateRows int

	// limiter 全局共享的速率限流器，未配置目标速率时为 nil
	limiter *RateLimiter
	// rendezvous 全局共享的集合点，未配置时为 nil
	rendezvous *Rendezvous
	// cache 本虚拟用户的私有 HTTP 缓存，未配置 http.cache 时为 nil
	cache *vuCache

	// processors 前后置处理器执行器（全部 Worker 共享，未配置时为 nil）
	processors *ProcessorRunner

	// scripts Lua/JS/Go 等脚本钩子（编译结果全部 Worker 共享，未配置时为 nil）
	scripts *ScriptRunner

	// token 令牌续期配置（未配置时为 nil）
	token *config.TokenConfig

	// shared 跨 Worker 共享的变量表（后台保活任务写入，未配置时为 nil）
	shared *SharedVars
	// sharedGen 本 Worker 已同步到的共享代数：相等就跳过合并
	//
	// 只有本 Worker 的协程读写，无需加锁
	sharedGen uint64
	// tokenRefreshing 续期链执行中：链上的请求命中 401 时不再触发续期
	//
	// 只有本 Worker 的协程读写，无需加锁
	tokenRefreshing bool
	// tokenRefreshed 已输出过续期日志，避免 401 风暴里每个请求刷一行
	tokenRefreshed bool
	// scriptSessions 本 Worker 各引擎的运行态（按引擎 + 启动命令区分，首次用到时创建）
	scriptSessions map[string]scripting.Session

	// replacer 变量替换器（每 Worker 复用；变量表引用在整个 Worker 生命周期内不变）
	replacer *VariableReplacer

	// extractLogged 是否已输出过提取变量的示例日志（仅 Worker 自身协程访问）
	extractLogged bool

	// apiBuf 变量替换结果的复用缓冲（Worker 单协程使用，无需加锁）
	apiBuf APIConfig
	// requestBuf 请求对象的复用缓冲
	requestBuf Request

	// onceDone 记录「仅一次控制器」已经执行过的步骤名
	//
	// 只在依赖链（场景）模式下有意义：一个 Worker 就是一条虚拟用户，
	// once 步骤在本 Worker 整个生命周期只跑一次。只有 Worker 自身协程访问
	onceDone map[string]bool

	// extractorCache 按 API 名缓存提取器管理器
	//
	// NewExtractorManager 的构造成本很高：内部 NewVariableResolver 要建一张近百项的
	// template.FuncMap（近百个闭包分配），正则型提取器还要 regexp.Compile而提取器
	// 配置不参与变量替换（ReplaceInAPIConfig 原样透传 Extractors），同一 API 名的配置
	// 恒定不变，因此可按名缓存，把每请求一次的构造降为每 API 一次
	//
	// 缓存按 Worker 持有而非全局共享：各 Worker 在自己的 goroutine 上读写，
	// 无需加锁，也不会让提取器内部状态跨 goroutine
	extractorCache map[string]*ExtractorManager
}

// WorkerConfig Worker配置
type WorkerConfig struct {
	ID          uint64
	Client      Client
	Handler     RequestHandler
	Collector   *statistics.Collector
	ReqCount    uint64
	APISelector APISelector // API选择器（必需）
	Controller  Controller  // 控制器（可选）
	Logger      logger.ILogger

	InjectTraceHeader bool          // 是否向请求注入 traceparent 头
	RequestIDHeader   string        // 请求 ID 头名，空串表示不带
	TraceCapture      *traceCapture // 响应头追踪 ID 回捞器（可选）

	ThinkTime *config.ThinkTimeConfig // 全局思考时间（可选）
	CSVSource *CSVSource              // CSV 数据源（可选，全部 Worker 共享）
	Limiter   *RateLimiter            // 速率限流器（可选，全部 Worker 共享）
	// Rendezvous 集合点（可选，全部 Worker 共享）
	Rendezvous *Rendezvous
	// HTTPCache 缓存记账（可选，全部 Worker 共享；每个 Worker 各自持有缓存内容）
	HTTPCache *HTTPCacheLedger
	// Processors 前后置处理器执行器（可选，全部 Worker 共享）
	Processors *ProcessorRunner
	// Scripts 脚本钩子执行器（可选，编译结果全部 Worker 共享）
	Scripts *ScriptRunner

	// Token 令牌续期配置（可选，全部 Worker 共用）
	Token *config.TokenConfig

	// Shared 跨 Worker 共享的变量表（可选，后台保活任务写入）
	Shared *SharedVars
}

// NewWorker 创建Worker
func NewWorker(cfg WorkerConfig, varResolver *config.VariableResolver) *Worker {
	ctrl := cfg.Controller
	if ctrl == nil {
		ctrl = &NoOpController{}
	}

	// 回捞器由调度器统一构造并共享；单独构造 Worker 时（测试、嵌入式调用）
	// 兜底成默认列表，而不是留个 nil 指针等着解引用
	capture := cfg.TraceCapture
	if capture == nil {
		capture = newTraceCapture(nil)
	}

	// 替换器每 Worker 建一次：它只持有变量表引用与解析器，
	// 而变量表由 depContext.reset() 原地清空、引用不变，可以跨请求复用
	depContext := NewWorkerDependencyContext()

	// 数据行绑定/换行行为取自 CSV 数据源配置：没有数据源就没有行可换，
	// 两个开关保持零值即可让整段逻辑在热路径上空转
	var bindRow bool
	var rotateRows int
	if cfg.CSVSource != nil {
		bindRow = cfg.CSVSource.BindRow()
		rotateRows = cfg.CSVSource.RotateRows()
	}

	return &Worker{
		id:          cfg.ID,
		client:      cfg.Client,
		handler:     cfg.Handler,
		collector:   cfg.Collector,
		reqCount:    cfg.ReqCount,
		apiSelector: cfg.APISelector,
		varResolver: varResolver,
		controller:  ctrl,
		depContext:  depContext,
		logger:      cfg.Logger,
		replacer:    NewVariableReplacer(varResolver, depContext.extractedVars, cfg.Logger),

		trace:             newTraceGen(),
		injectTraceHeader: cfg.InjectTraceHeader,
		requestIDHeader:   cfg.RequestIDHeader,
		capture:           capture,

		think:      newThinkTimer(),
		thinkTime:  cfg.ThinkTime.Normalize(),
		csv:        newCSVCursor(cfg.CSVSource),
		limiter:    cfg.Limiter,
		rendezvous: cfg.Rendezvous,
		cache:      newVUCache(cfg.HTTPCache),

		bindRow:    bindRow,
		rotateRows: rotateRows,

		processors: cfg.Processors,
		scripts:    cfg.Scripts,
		token:      cfg.Token,
		shared:     cfg.Shared,

		extractorCache: make(map[string]*ExtractorManager),
	}
}

// Vars 返回本 Worker 当前的变量表（含 CSV 参数行与提取结果）
//
// 只读约定：调用方拿到的是内部 map 本身，不得修改或长期持有 ——
// 准备阶段用它把产物交给共享变量表，下一轮序列开始时这张表会被原地清空
func (w *Worker) Vars() map[string]string {
	return w.depContext.extractedVars
}

// Run 运行Worker
func (w *Worker) Run(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	// 脚本运行态随 Worker 生命周期释放：VM/解释器/插件进程都不该常驻，
	// 不在结束时关闭，-c 1000 就是上千份遗留资源
	defer w.closeScripts()
	// 建立连接
	if err := w.client.Connect(ctx); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		w.logger.Errorf("❌ Worker %d: 连接失败: %v", w.id, err)
		return err
	}
	defer w.client.Close()

	// 判断是否是依赖链模式
	isDependencyMode := w.apiSelector != nil && w.apiSelector.HasDependencies()
	var executionOrder []string
	var resolver *DependencyResolver

	if isDependencyMode {
		// 获取依赖链的执行顺序
		resolver = w.apiSelector.GetDependencyResolver()
		if resolver != nil {
			executionOrder = resolver.GetExecutionOrder()
		}
	}

	// 执行请求
	//
	// reqCount 为 0 表示按时长压测（config.duration），此时不设请求上限，
	// 由 ctx 的截止时间决定何时停止
	byDuration := w.reqCount == 0
	for i := uint64(0); byDuration || i < w.reqCount; i++ {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		// 检查控制状态
		if w.checkControlState(ctx) {
			return ctx.Err()
		}
		w.cache.startIteration()

		// 数据行绑定与换行：本轮请求序列用哪一行
		//
		// 入口 API 失败通常说明这一行数据本身不可用（凭证失效、被占用、额度耗尽），
		// 后面只会被连带跳过；换一行重跑整条序列比空转有意义，
		// 而某一轮跑通后就把该行绑定下来，后续轮次沿用同一个身份（见 injectRow）
		for rowAttempt := 0; ; rowAttempt++ {
			// 每次新的请求序列，重置本地依赖上下文（原地清空，不重新分配）
			w.depContext.reset()
			// 变量表已清空，共享变量要重新铺一次
			w.sharedGen = 0

			// 取一行 CSV 数据注入变量表
			//
			// 按「请求序列」而非「单个请求」推进，与 JMeter 的 CSVDataSet 一致：
			// 一行数据代表一个虚拟用户，整条依赖链理应共用同一行
			if !w.injectRow() {
				// 数据用尽且配置了不回绕：JMeter 此时停止该线程，这里同样结束本 Worker
				w.logger.InfoKV("CSV 数据已取完，Worker 结束", "worker_id", w.id, "completed", i)
				return nil
			}

			// 计算分组ID（(Worker ID + 1) * 100000 + 请求序号，确保全局唯一）
			groupID := (w.id+1)*100000 + i + 1

			// 在依赖链模式下，按顺序执行完整的依赖链
			if isDependencyMode && len(executionOrder) > 0 {
				iterStart := time.Now()
				w.iterFailed, w.iterThink = false, 0
				for _, apiName := range executionOrder {
					// 检查控制状态
					if w.checkControlState(ctx) {
						return ctx.Err()
					}

					// 获取 API 配置以检查重复次数
					api := resolver.GetAPI(apiName)
					if api == nil {
						w.logger.Errorf("Worker %d: 找不到 API [%s]", w.id, apiName)
						continue
					}

					// 仅一次控制器：本 Worker 已经跑过这套准备步骤，后面每轮都跳过
					if api.Once && w.onceDone[apiName] {
						continue
					}
					// 条件控制器：条件不成立时整步跳过，不计入请求数也不记失败
					if !w.conditionMet(api) {
						continue
					}

					// 确定重复次数（默认为1）
					repeatCount := mathx.IfNotZero(api.Repeat, 1)

					// 标记 once 步骤已执行：放在真正发请求之前，避免 repeat 期间被判成未执行
					if api.Once {
						if w.onceDone == nil {
							w.onceDone = make(map[string]bool, 4)
						}
						w.onceDone[apiName] = true
					}

					// 执行指定次数
					for r := 0; r < repeatCount; r++ {
						// 检查控制状态
						if w.checkControlState(ctx) {
							return ctx.Err()
						}

						// 每次执行使用不同的 groupID（对于重复执行的API）
						currentGroupID := groupID
						if r > 0 {
							// 如果是重复执行，在原groupID基础上增加一个小的偏移
							currentGroupID = groupID + uint64(r)*100
						}

						// 直接按顺序执行指定的 API
						w.executeRequestByName(ctx, apiName, resolver, currentGroupID)

						// 思考时间：API 级配置优先，否则取全局
						if !w.pause(ctx, w.thinkTimeFor(api)) {
							return ctx.Err()
						}
					}
				}
				// 整条链路走完才算一笔事务；中途被取消的不记，那不是服务的表现
				if len(executionOrder) > 1 && ctx.Err() == nil {
					w.collector.RecordTransaction(time.Since(iterStart)-w.iterThink, !w.iterFailed, len(executionOrder))
				}
			} else {
				// 单API模式或其他模式，执行一次
				w.executeRequest(ctx)

				if !w.think.wait(ctx, w.thinkTime) {
					return ctx.Err()
				}
			}

			// 序列入口 API 失败＝这一行数据不可用：能换就换一行重跑整条序列
			if !isDependencyMode || len(executionOrder) == 0 || !w.depContext.failedAPIs[executionOrder[0]] {
				w.pinRow()
				break
			}
			if !w.canRotateRow(rowAttempt) {
				break
			}
			w.rowBound = false
			w.logger.Warnf("⚠️  Worker %d: 第 %d 行数据在 [%s] 上失败，换下一行重试（第 %d 次）",
				w.id, w.rowSeq, executionOrder[0], rowAttempt+1)
		}
	}

	return nil
}

// collect 记录一条请求结果，并记下本轮事务是否有步骤没成功（失败与被跳过都算）
func (w *Worker) collect(result *RequestResult) {
	if !result.Success {
		w.iterFailed = true
	}
	w.collector.Collect(result)
}

// pause 等待思考时间并计入本轮事务的思考时长：事务耗时要扣掉它，口径同 LoadRunner 默认
func (w *Worker) pause(ctx context.Context, cfg *config.ThinkTimeConfig) bool {
	start := time.Now()
	ok := w.think.wait(ctx, cfg)
	w.iterThink += time.Since(start)
	return ok
}

// injectRow 取本轮要用的数据行并铺进变量表，false 表示数据已用尽
//
// 已绑定的行直接复用，不再从池里取：同一个虚拟用户在服务端留下的会话、
// 额度、脏数据都应该延续，每轮换行等于让「同一用户」反复换身份
func (w *Worker) injectRow() bool {
	if w.csv == nil {
		return true
	}
	vars := w.depContext.extractedVars
	if w.rowBound && w.row != nil {
		w.csv.injectRow(vars, w.row)
		return true
	}
	row := w.csv.next()
	if row == nil {
		return false
	}
	w.row = row
	w.rowSeq++
	w.csv.injectRow(vars, row)
	return true
}

// pinRow 序列跑通后把当前行绑定给本 Worker
func (w *Worker) pinRow() {
	if !w.bindRow || w.rowBound || w.row == nil {
		return
	}
	w.rowBound = true
	w.logger.InfoKV("📌 数据行已绑定到 Worker", "worker_id", w.id, "row", w.rowSeq)
}

// canRotateRow 数据行失败后还能不能再换一行
//
// 只认配置：rotate_rows 为 0 表示使用者要的是「一行数据从头跑到尾」，
// 此时失败就失败，不该悄悄改用别的行
func (w *Worker) canRotateRow(used int) bool {
	return w.csv != nil && w.rotateRows > 0 && used < w.rotateRows
}

// conditionMet 判断条件控制器是否放行
//
// 条件写法与请求体一致，先做变量渲染再判真假：空串、false、0、no、off、null
// 都视为不执行，其余值执行。这样 "{{.need_check}}" 这种写法可以直接拿上一步
// 提取出来的变量当开关用
func (w *Worker) conditionMet(api *APIConfig) bool {
	if api == nil || strings.TrimSpace(api.Condition) == "" {
		return true
	}
	expr := strings.TrimSpace(api.Condition)
	if w.replacer != nil {
		expr = strings.TrimSpace(w.replacer.ReplaceString(expr))
	}
	// 渲染后还留着 {{ ：说明变量没取到（上一步失败或名字写错），按「不执行」处理。
	// 否则字面量非空会被当成真，条件控制器形同虚设
	if strings.Contains(expr, "{{") {
		return false
	}
	switch strings.ToLower(expr) {
	// "<no value>" 是 Go 模板对「字段不存在」的默认输出，与空值同义
	case "", "false", "0", "no", "off", "null", "<nil>", "<no value>":
		return false
	}
	return true
}

// thinkTimeFor 返回该 API 应使用的思考时间：API 级配置优先，未配置则取全局
func (w *Worker) thinkTimeFor(api *APIConfig) *config.ThinkTimeConfig {
	if api != nil && !api.ThinkTime.IsZero() {
		return api.ThinkTime.Normalize()
	}
	return w.thinkTime
}

// scriptSession 返回本 Worker 在该引擎上的运行态，首次用到时创建
//
// 懒创建：多数压测没有脚本，为每个 Worker 预先建 VM/解释器/进程纯属浪费
func (w *Worker) scriptSession(hooks *scriptHooks) scripting.Session {
	key := sessionKeyOf(hooks)
	if session, ok := w.scriptSessions[key]; ok {
		return session
	}
	if w.scriptSessions == nil {
		w.scriptSessions = make(map[string]scripting.Session, 2)
	}
	session := hooks.Engine.NewSession(scripting.SessionOptions{
		Logger:  w.logger,
		Statics: w.scripts.Statics(),
		Command: hooks.Command,
		Env:     hooks.Env,
	})
	w.scriptSessions[key] = session
	return session
}

// closeScripts 释放全部脚本运行态（nil 安全）
func (w *Worker) closeScripts() {
	for key, session := range w.scriptSessions {
		session.Close()
		delete(w.scriptSessions, key)
	}
}

// checkControlState 检查控制状态（停止/暂停）返回 true 表示应该退出
func (w *Worker) checkControlState(ctx context.Context) bool {
	if w.controller.IsStopped() {
		return true
	}
	return WaitWhilePausedContext(ctx, w.controller)
}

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
