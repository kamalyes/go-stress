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
	"strings"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/pkg/scripting"
	"github.com/kamalyes/go-stress/pkg/statistics"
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
	if w.client.Type().PerConnection() {
		ctx = withWorkerClient(ctx, w.client)
	}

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
