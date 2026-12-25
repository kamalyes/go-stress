/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-01-23 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-01-23 10:00:00
 * @FilePath: \go-stress\distributed\master\master.go
 * @Description: Master 主控制器
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package master

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"strconv"
	"sync"
	"time"

	"github.com/kamalyes/go-logger"
	pb "github.com/kamalyes/go-stress/apis"
	consolepb "github.com/kamalyes/go-stress/apis/console"
	controlpb "github.com/kamalyes/go-stress/apis/control"
	configpkg "github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/internal/constants"
	"github.com/kamalyes/go-stress/internal/distributed/common"
	"github.com/kamalyes/go-stress/pkg/output"
	_ "github.com/kamalyes/go-stress/pkg/output/all"
	"github.com/kamalyes/go-toolbox/pkg/errorx"
	"github.com/kamalyes/go-toolbox/pkg/idgen"
	"github.com/kamalyes/go-toolbox/pkg/mathx"
	"github.com/kamalyes/go-toolbox/pkg/syncx"
	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

// MasterStats Master 统计信息（导出结构体）
// Master 只负责分发任务，不维护任务完成/失败状态
type MasterStats struct {
	Running      bool      `json:"running"`       // Master 是否运行中
	SlaveCount   int       `json:"slave_count"`   // Slave 数量
	TaskPending  int       `json:"task_pending"`  // 待执行任务数（来自 TaskQueue）
	TaskRunning  int       `json:"task_running"`  // 运行中任务数（来自 TaskQueue）
	TaskStopped  int       `json:"task_stopped"`  // 已停止任务数（来自 TaskQueue）
	TaskComplete int       `json:"task_complete"` // 已完成任务数（来自 Slave 报告）
	TaskFailed   int       `json:"task_failed"`   // 失败任务数（来自 Slave 报告）
	Timestamp    time.Time `json:"timestamp"`     // 统计时间戳
}

// Master Master 节点主控制器
type Master struct {
	config    *common.MasterConfig
	slavePool *SlavePool
	taskQueue *TaskQueue
	collector *StatsCollector
	// runRecorder 运行记录端口：由装配层注入运行记录领域实现，master 不持有业务存储
	// [EN] Run record port injected by the assembly layer; master owns no business storage
	runRecorder RunRecorder
	// secretApplier 凭证注入端口：由装配层注入凭证领域实现
	// [EN] Secret injection port injected by the assembly layer
	secretApplier SecretApplier
	connKey       []byte // 连接信息加解密密钥（落盘与下发共用）
	outputSink    output.Sink
	grpcServer    *grpc.Server
	// controlService 控制面 RPC 实现，由装配层注入；master 自己不实现任何控制面接口
	// [EN] The control-plane RPC implementation injected by the assembly layer; master implements none itself
	controlService controlpb.ControlServiceServer
	// recordService 录制 RPC 实现，由装配层注入，供 control 边缘统一代理
	// [EN] The recording RPC implementation injected by the assembly layer for the control edge to proxy
	recordService consolepb.RecordServiceServer
	slaveClients  *syncx.Map[string, *slaveConn] // slave_id -> 连接（带拨号地址，地址变化时重建）
	abortJudge    AbortJudge                     // 阈值熔断判定（未注入时不巡检）
	idGenerator   *idgen.SnowflakeGenerator      // ID 生成器
	logger        logger.ILogger
	running       *syncx.Bool // 使用 syncx.Bool
	cancelFunc    context.CancelFunc
	// completionMu 保护多节点任务的完成等待登记：先上报的 Slave 不能代表整个任务结束
	// [EN] Guards multi-slave completion tracking so the first reporting slave cannot end the task alone.
	completionMu sync.Mutex
	completions  map[string]*taskCompletion
}

// taskCompletion 多节点任务的完成等待状态
//
// [EN] Completion barrier state for a multi-slave task.
type taskCompletion struct {
	pending   map[string]struct{} // 尚未上报结果的已派发 Slave | [EN] dispatched slaves not reported yet
	succeeded map[string]struct{} // 已成功完成的 Slave | [EN] slaves that reported success
	failed    bool                // 是否有 Slave 上报失败 | [EN] whether any slave reported failure
}

// expectTaskSlaves 登记任务需要等待完成上报的 Slave 列表
//
// 必须在派发之前登记：短任务可能在派发返回前就上报完成
//
// [EN] Registers the slaves a task must hear from before archiving; call before dispatch.
func (m *Master) expectTaskSlaves(taskID string, slaveIDs []string) {
	m.completionMu.Lock()
	defer m.completionMu.Unlock()
	if m.completions == nil {
		m.completions = make(map[string]*taskCompletion)
	}
	state := &taskCompletion{
		pending:   make(map[string]struct{}, len(slaveIDs)),
		succeeded: make(map[string]struct{}, len(slaveIDs)),
	}
	for _, id := range slaveIDs {
		state.pending[id] = struct{}{}
	}
	m.completions[taskID] = state
}

// resolveTaskSlave 记录 Slave 离开完成等待集合（完成上报 / 派发失败 / 节点故障）
//
// outcome：1 成功完成，-1 失败，0 未上报结果（派发失败或节点失联，按降级继续处理）。
// 返回终态决策：0 继续等待，1 全部成功可完成，-1 任务应标记失败；
// tracked 表示任务是否登记过等待（未登记时调用方走兼容路径）
//
// [EN] Marks a slave as resolved (success, failure, or dropped). Returns the terminal decision:
// 0 keep waiting, 1 complete, -1 fail; tracked=false when the task was never registered.
func (m *Master) resolveTaskSlave(taskID, slaveID string, outcome int) (decision int, tracked bool) {
	m.completionMu.Lock()
	defer m.completionMu.Unlock()
	state, ok := m.completions[taskID]
	if !ok {
		return 0, false
	}
	delete(state.pending, slaveID)
	switch {
	case outcome < 0:
		state.failed = true
	case outcome > 0:
		state.succeeded[slaveID] = struct{}{}
	}
	if state.failed {
		delete(m.completions, taskID)
		return -1, true
	}
	if len(state.pending) == 0 {
		delete(m.completions, taskID)
		if len(state.succeeded) > 0 {
			return 1, true
		}
		return 0, true
	}
	return 0, true
}

// forgetTaskCompletion 清理任务的完成等待登记，避免停止/失败的任务残留状态
func (m *Master) forgetTaskCompletion(taskID string) {
	m.completionMu.Lock()
	delete(m.completions, taskID)
	m.completionMu.Unlock()
}

// finalizeTaskReport 延迟生成终态报告（RPC 与内部派发路径共用）
func (m *Master) finalizeTaskReport(taskID string) {
	if m.runRecorder == nil {
		return
	}
	m.runRecorder.FinalizeAsync(taskID,
		func(id string) (*pb.Task, bool) { return m.taskQueue.Get(id) },
		func(id string) (*pb.AggregatedStats, bool) {
			return m.collector.GetAggregator().GetAggregation(id)
		})
}

// NewMaster 创建 Master 实例
func NewMaster(config *common.MasterConfig, log logger.ILogger) (*Master, error) {
	if config == nil {
		return nil, fmt.Errorf("config cannot be nil")
	}

	// 使用 mathx 工具函数对配置做兜底处理
	config.HeartbeatInterval = mathx.IfEmpty(config.HeartbeatInterval, 5*time.Second)
	config.HeartbeatTimeout = mathx.IfEmpty(config.HeartbeatTimeout, 15*time.Second)
	config.MaxFailures = mathx.IfNotZero(config.MaxFailures, 3)
	config.Secret = mathx.IfEmpty(config.Secret, "go-stress-secret-key")
	config.TokenExpiration = mathx.IfEmpty(config.TokenExpiration, 24*time.Hour)
	config.TokenIssuer = mathx.IfEmpty(config.TokenIssuer, constants.DefaultTokenIssuer)
	config.WorkersPerSlave = mathx.IfNotZero(config.WorkersPerSlave, 100)
	config.MinSlaveCount = mathx.IfNotZero(config.MinSlaveCount, 1)

	// WorkerID 0 视为未设置兜底为 1（旧版固定值），保持单机部署行为不变；
	// 多 Master 部署时各副本通过该字段区分，避免 Snowflake ID 冲突
	if config.WorkerID == 0 {
		config.WorkerID = 1
	}

	// 报告产物默认落当前工作目录下的 runs/：压缩包里自带报告是「压完能发链接」
	// 的前提，容器里由 GO_STRESS_ARTIFACT_DIR 指到挂载卷
	if config.ArtifactDir == "" {
		config.ArtifactDir = constants.DefaultArtifactDir
	}

	// 创建 Slave 选择器
	selector := GetSelector(common.SelectStrategyLeastLoaded, nil)

	// 创建任务分片器
	splitter := GetSplitter(common.SplitStrategyEqual)

	// 连接信息加密密钥：公共数据源落盘、任务配置下发都以它为密钥
	//
	// 未显式配置时用内置口令，只防明文与顺手 grep；生产环境用
	// GO_STRESS_CONN_KEY 注入，且 Master 与 Slave 必须配置同一个值
	connKey := configpkg.ConnectionKey()
	if !configpkg.ConnectionSecretFromEnv() {
		log.Warn("⚠️  未设置 GO_STRESS_CONN_KEY，连接信息将使用内置口令加密；生产环境请通过环境变量注入（Master 与 Slave 需一致）")
	}

	// 业务存储、数据库与仓储由装配层创建并注入窄端口；master 只负责调度与 gRPC
	// [EN] Business stores, database and repositories are created and injected by the assembly layer;
	// [EN] master owns scheduling and gRPC only.
	master := &Master{
		config:       config,
		connKey:      connKey,
		slavePool:    NewSlavePool(selector, config.HeartbeatInterval, config.HeartbeatTimeout, config.MaxFailures, log),
		taskQueue:    NewTaskQueue(splitter, log),
		collector:    NewStatsCollector(1000, log),
		slaveClients: syncx.NewMap[string, *slaveConn](),
		idGenerator:  idgen.NewSnowflakeGenerator(int64(config.WorkerID), 1),
		running:      syncx.NewBool(false),
		logger:       log,
	}

	// Slave 故障回调：对受影响的运行中任务做失败闭环（详见 failover.go）
	master.slavePool.SetOnSlaveFailure(master.handleSlaveFailure)

	// 结果投递：Master 只投窗口聚合；明细由各 Slave 按任务配置自行投递
	if config.OutputURL != "" {
		oc, err := configpkg.ParseOutputURL(config.OutputURL)
		if err != nil {
			log.WarnKV("忽略无效的结果投递地址", "output", config.OutputURL, "error", err)
		} else if sink, err := output.Open([]configpkg.OutputConfig{*oc}, log); err != nil {
			log.WarnKV("结果投递初始化失败，压测继续", "error", err)
		} else {
			master.outputSink = sink
			log.InfoKV("📤 Master 结果投递已启用", "sink", sink.Name())
		}
	}

	return master, nil
}

// Start 启动 Master 服务
func (m *Master) Start(ctx context.Context) error {
	if !m.running.CAS(false, true) {
		return fmt.Errorf("master is already running")
	}

	// 创建可取消的上下文
	ctx, cancel := context.WithCancel(ctx)
	m.cancelFunc = cancel

	// rollback 启动失败时回滚 running 标志，否则一次失败后
	// Master 实例永远无法再次 Start
	rollback := func() {
		cancel()
		m.running.Store(false)
	}

	// 启动各个组件
	go m.slavePool.StartHealthCheck(ctx)
	go m.collector.Start(ctx)
	go m.taskQueue.StartCleaner(ctx, 10*time.Minute, 1*time.Hour)
	go m.startRunCleanup(ctx)
	go m.startAbortWatch(ctx)

	// 启动 gRPC 服务器
	if err := m.startGRPCServer(); err != nil {
		rollback()
		return fmt.Errorf("failed to start gRPC server: %w", err)
	}

	// HTTP 管理端由装配层启动：master 只管调度与 gRPC，传输层在 internal/app/server
	// [EN] The HTTP console is started by the assembly layer; master owns scheduling and gRPC only.

	m.logger.InfoKV("Master started successfully",
		"grpc_port", m.config.GRPCPort,
		"http_port", m.config.HTTPPort)

	return nil
}

// Stop 停止 Master 服务
func (m *Master) Stop() error {
	if !m.running.CAS(true, false) {
		return fmt.Errorf("master is not running")
	}

	m.logger.Info("Stopping master...")

	// 停止所有组件
	if m.cancelFunc != nil {
		m.cancelFunc()
	}

	// 停止 gRPC 服务器
	if m.grpcServer != nil {
		m.grpcServer.GracefulStop()
	}

	// 排空结果投递，避免关停时丢掉最后的窗口
	if m.outputSink != nil {
		closeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		if err := m.outputSink.Close(closeCtx); err != nil {
			m.logger.WarnKV("排空结果投递失败", "error", err)
		}
		cancel()
	}

	m.logger.Info("Master stopped")
	return nil
}

// SetControlService 注入控制面 RPC 实现
//
// 实现在 internal/control，master 只负责把它注册到 gRPC 服务器；
// 这样控制面业务与分布式调度互不依赖，也不会再把两套代码混在一个包里。
//
// [EN] Injects the control-plane RPC implementation. The implementation lives in internal/control and
// [EN] master only registers it, so the control plane and distributed scheduling no longer mix.
func (m *Master) SetControlService(service controlpb.ControlServiceServer) {
	m.controlService = service
}

// SetRecordService 注入录制 RPC 实现
//
// master 只负责把实现注册到 gRPC 服务器，录制代理本身与领域规则都在装配层注入的服务里。
//
// [EN] Injects the recording RPC implementation; master only registers it on the gRPC server.
func (m *Master) SetRecordService(service consolepb.RecordServiceServer) {
	m.recordService = service
}

// startGRPCServer 启动 gRPC 服务器
func (m *Master) startGRPCServer() error {
	lis, err := net.Listen("tcp", fmt.Sprintf(":%d", m.config.GRPCPort))
	if err != nil {
		return fmt.Errorf("failed to listen: %w", err)
	}

	// 创建 gRPC 服务器
	m.grpcServer = grpc.NewServer(grpc.StatsHandler(otelgrpc.NewServerHandler()))

	// 注册服务
	masterService := NewMasterServiceServer(m, m.logger)
	pb.RegisterMasterServiceServer(m.grpcServer, masterService)

	// control 边缘的调用入口：HTTP/SSE 全部由 control 承担，master 只回 RPC
	// [EN] The entry control calls: HTTP/SSE live in control, master only answers RPC
	if m.controlService != nil {
		controlpb.RegisterControlServiceServer(m.grpcServer, m.controlService)
	}
	if m.recordService != nil {
		consolepb.RegisterRecordServiceServer(m.grpcServer, m.recordService)
	}

	// 启动服务器
	go func() {
		m.logger.InfoKV("gRPC server listening", "port", m.config.GRPCPort)
		if err := m.grpcServer.Serve(lis); err != nil {
			m.logger.ErrorKV("gRPC server error", "error", err)
		}
	}()

	return nil
}

// taskTarget 任务的压测目标：单接口取完整 URL，多接口取公共 Host，都没有时取第一个接口的地址
func taskTarget(cfg *configpkg.Config) string {
	if cfg.URL != "" {
		return cfg.URL
	}
	if cfg.Host != "" {
		return cfg.Host
	}
	for _, api := range cfg.APIs {
		if api.URL != "" {
			return api.URL
		}
	}
	return ""
}

// taskDurationSeconds 估算任务时长（秒），供面板展示与容量规划读取
//
// 优先取配置里的 duration；只给了请求数时按「每并发每请求约 1 秒」粗估，
// 仍为 0 时退回 60 秒真正的停止条件由下发给 Slave 的那份配置决定，
// 此处只求「面板上的数字与实际量级一致」
func taskDurationSeconds(cfg *configpkg.Config) int {
	if cfg == nil {
		return 0
	}
	if seconds := int(cfg.Duration.Seconds()); seconds > 0 {
		return seconds
	}
	// 只配置 advanced.stages 时，总时长取各有效阶段之和，与执行器口径一致
	// [EN] With only advanced.stages configured, total duration is the sum of valid stages.
	if cfg.Advanced != nil {
		if seconds := int(cfg.Advanced.StagesDuration().Seconds()); seconds > 0 {
			return seconds
		}
	}
	if cfg.Requests == 0 {
		return 0
	}
	if cfg.Concurrency == 0 {
		return 60
	}
	if seconds := int(cfg.Requests / cfg.Concurrency); seconds > 0 {
		return seconds
	}
	return 60
}

// SubmitConfig 提交配置（推荐使用，直接接受 config.Config）
func (m *Master) SubmitConfig(cfg *configpkg.Config) (string, error) {
	// 下发前先加密连接信息里的密码/DSN：
	// 配置会经 gRPC 明文通道送到各 Slave，并在任务队列里驻留，
	// 明文密码等于把数据源账号摊在网络上
	if err := configpkg.SealConfigConnections(cfg, m.connKey); err != nil {
		return "", errorx.WrapError("failed to encrypt connection secrets", err)
	}

	// 序列化配置
	configData, err := json.Marshal(cfg)
	if err != nil {
		return "", errorx.WrapError("failed to marshal config", err)
	}

	// 转换为 Task
	task := &pb.Task{
		Id:           m.idGenerator.GenerateRequestID(),
		Protocol:     string(cfg.Protocol),
		Target:       taskTarget(cfg),
		TotalWorkers: int32(cfg.Concurrency),
		// 此前这里填的是 cfg.Requests —— 把「请求数」当成「时长（秒）」，
		// 面板与容量规划读到的时长于是完全对不上
		Duration:   int32(taskDurationSeconds(cfg)),
		ConfigData: configData,
	}

	if err := m.SubmitTask(task); err != nil {
		return "", err
	}

	return task.Id, nil
}

// SubmitTask 提交任务（不立即执行,等待手动启动）
func (m *Master) SubmitTask(task *pb.Task) error {
	return m.SubmitTaskWithOptions(task, false)
}

// SubmitTaskWithOptions 提交任务并指定是否自动执行
func (m *Master) SubmitTaskWithOptions(task *pb.Task, autoStart bool) error {
	// 使用 mathx.IfEmpty 确保有 task.ID
	task.Id = mathx.IfEmpty(task.Id, m.idGenerator.GenerateRequestID())

	// 提交到任务队列
	if err := m.taskQueue.Submit(task); err != nil {
		return errorx.WrapError("failed to submit task", err)
	}

	// 根据参数决定是否立即执行
	if autoStart {
		go m.processTask(task)
	} else {
		m.logger.InfoKV("Task submitted, waiting for manual start",
			"task_id", task.Id,
			"required_slaves", m.getRequiredSlaveCount(task),
			"available_slaves", m.slavePool.Count())
	}

	return nil
}

// GenerateTaskID 生成任务ID（对外暴露）
func (m *Master) GenerateTaskID() string {
	return m.idGenerator.GenerateRequestID()
}

// BuildTask 由配置构建可下发的任务
//
// 控制台试跑与计划执行共用同一份构造逻辑：凭证注入、连接信息加密、
// 时长估算与目标速率元数据都在这里完成，两条入口因此不会给出不同的任务
func (m *Master) BuildTask(cfg *configpkg.Config) (*pb.Task, error) {
	if cfg == nil {
		return nil, fmt.Errorf("config cannot be nil")
	}

	// 凭证注入：把 {{env "X"}} / {{.Env.X}} 换成控制台凭证库里的实际值
	//
	// 必须在加密连接信息之前完成：凭证可能正是 connections.password 的来源，
	// 替换之后再 seal，密文里才是最终值
	if m.secretApplier != nil {
		if applied := m.secretApplier.Apply(cfg); len(applied) > 0 {
			m.logger.DebugKV("已注入控制台凭证", "keys", applied)
		}
	}

	// 下发前加密连接信息里的密码/DSN
	//
	// 任务配置会经 gRPC 明文通道送到各 Slave，并在任务队列里驻留；
	// Slave 用同一把密钥解开再连库，网络与内存里都不出现明文
	if err := configpkg.SealConfigConnections(cfg, m.connKey); err != nil {
		return nil, fmt.Errorf("failed to encrypt connection secrets: %w", err)
	}

	configData, err := json.Marshal(cfg)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal config: %w", err)
	}

	task := &pb.Task{
		Id:           m.idGenerator.GenerateRequestID(),
		Protocol:     string(cfg.Protocol),
		Target:       taskTarget(cfg),
		TotalWorkers: int32(cfg.Concurrency),
		Duration:     int32(taskDurationSeconds(cfg)),
		ConfigData:   configData,
		Metadata:     map[string]string{},
	}
	if cfg.Advanced != nil {
		task.RampUp = int32(cfg.Advanced.RampUp.Seconds())
		// 目标速率写进元数据：/metrics 的 expected_qps 与容量规划都要读它
		// （分阶段负载取峰值，固定速率取 target_qps）
		target := cfg.Advanced.TargetQPS
		if peak := cfg.Advanced.StagesPeakQPS(); peak > target {
			target = peak
		}
		if target > 0 {
			task.Metadata["target_qps"] = strconv.FormatFloat(target, 'f', -1, 64)
		}
	}

	return task, nil
}

// TaskStartOptions 任务启动选项
type TaskStartOptions struct {
	SlaveIDs    []string // 指定 Slave ID 列表（可选）
	SlaveRegion string   // 指定区域（可选）
}

// StartTaskWithOptions 启动指定任务（支持 Slave 过滤）
func (m *Master) StartTaskWithOptions(taskID string, options *TaskStartOptions) error {
	task, exists := m.taskQueue.Get(taskID)
	if !exists {
		return fmt.Errorf("task %s not found", taskID)
	}

	if task.State != pb.TaskState_TASK_STATE_PENDING {
		return fmt.Errorf("task %s is not in pending state (current: %s)", taskID, task.State)
	}

	// 根据选项过滤 Slave
	var slaves []*pb.SlaveInfo
	if options != nil {
		slaves = m.filterSlaves(options)
		if len(slaves) == 0 {
			return fmt.Errorf("no slaves match the filter criteria")
		}
	} else {
		// 使用默认策略选择 Slave
		required := m.getRequiredSlaveCount(task)
		slaves = m.slavePool.Select(required)
		if len(slaves) == 0 {
			return fmt.Errorf("no available slaves")
		}
	}

	m.logger.InfoKV("Task starting",
		"task_id", taskID,
		"slave_count", len(slaves),
		"slave_ids", m.getSlaveIDs(slaves))

	// 异步执行任务（传入过滤后的 Slave 列表）
	go m.processTaskWithSlaves(task, slaves)

	// 建档：此时任务已进入 running，Run 记录从这一刻开始可查
	if m.runRecorder != nil {
		m.runRecorder.Observe(task)
	}

	return nil
}

// filterSlaves 根据选项过滤 Slave
func (m *Master) filterSlaves(options *TaskStartOptions) []*pb.SlaveInfo {
	// 被驱逐的节点连手工指定也不能分配：否则「驱逐」在指定 ID 的入口直接失效
	allSlaves := make([]*pb.SlaveInfo, 0)
	for _, slave := range m.slavePool.GetAllSlaves() {
		if slave.Draining {
			continue
		}
		allSlaves = append(allSlaves, slave)
	}
	var filtered []*pb.SlaveInfo

	m.logger.DebugKV("Filtering slaves",
		"total_slaves", len(allSlaves),
		"requested_ids", options.SlaveIDs,
		"requested_region", options.SlaveRegion)

	// 如果指定了 Slave ID 列表
	if len(options.SlaveIDs) > 0 {
		slaveIDSet := make(map[string]bool)
		for _, id := range options.SlaveIDs {
			slaveIDSet[id] = true
		}

		for _, slave := range allSlaves {
			m.logger.DebugKV("Checking slave",
				"slave_id", slave.Id,
				"state", slave.State,
				"requested", slaveIDSet[slave.Id])

			if slaveIDSet[slave.Id] && slave.State == pb.AgentState_AGENT_STATE_IDLE {
				filtered = append(filtered, slave)
			}
		}

		m.logger.DebugKV("Filtered slaves by ID",
			"requested_count", len(options.SlaveIDs),
			"matched_count", len(filtered))
		return filtered
	}

	// 如果指定了区域
	if options.SlaveRegion != "" {
		for _, slave := range allSlaves {
			if slave.Region == options.SlaveRegion && slave.State == pb.AgentState_AGENT_STATE_IDLE {
				filtered = append(filtered, slave)
			}
		}
		return filtered
	}

	// 没有过滤条件，返回所有空闲 Slave
	for _, slave := range allSlaves {
		if slave.State == pb.AgentState_AGENT_STATE_IDLE {
			filtered = append(filtered, slave)
		}
	}
	return filtered
}

// getSlaveIDs 提取 Slave ID 列表
func (m *Master) getSlaveIDs(slaves []*pb.SlaveInfo) []string {
	ids := make([]string, len(slaves))
	for i, slave := range slaves {
		ids[i] = slave.Id
	}
	return ids
}

// StartAllPendingTasks 启动所有待执行的任务
func (m *Master) StartAllPendingTasks() (started []string, failed map[string]string) {
	pendingTasks := m.taskQueue.GetPending()
	started = make([]string, 0)
	failed = make(map[string]string)

	for _, task := range pendingTasks {
		if err := m.StartTaskWithOptions(task.Id, nil); err != nil {
			failed[task.Id] = err.Error()
			m.logger.WarnKV("Failed to start task", "task_id", task.Id, "error", err)
		} else {
			started = append(started, task.Id)
		}
	}

	return started, failed
}

// processTask 处理任务（使用默认 Slave 选择策略）
func (m *Master) processTask(task *pb.Task) {
	requiredCount := m.getRequiredSlaveCount(task)
	slaves := m.slavePool.Select(requiredCount)
	m.processTaskWithSlaves(task, slaves)
}

// processTaskWithSlaves 处理任务（使用指定的 Slave 列表）
func (m *Master) processTaskWithSlaves(task *pb.Task, slaves []*pb.SlaveInfo) {
	m.logger.InfoKV("Processing task",
		"task_id", task.Id,
		"slave_count", len(slaves),
		"total_workers", task.TotalWorkers)

	// 检查 Slave 列表
	if len(slaves) == 0 {
		m.logger.ErrorKV("No available slaves", "task_id", task.Id)
		m.taskQueue.MoveToFailed(task.Id, "no available slaves")
		return
	}

	// 分片任务
	subTasks, err := m.taskQueue.Split(task, slaves)
	if err != nil {
		errMsg := errorx.WrapError("failed to split task", err).Error()
		m.logger.ErrorKV(errMsg, "task_id", task.Id)
		m.taskQueue.MoveToFailed(task.Id, errMsg)
		return
	}

	// 记录任务分配的 Slave 列表（走队列锁写，避免与 Cancel/查询协程
	// 裸读 task.AssignedSlaves 产生数据竞争）
	slaveIDs := make([]string, len(slaves))
	for i, slave := range slaves {
		slaveIDs[i] = slave.Id
	}
	if err := m.taskQueue.AssignSlaves(task.Id, slaveIDs); err != nil {
		m.logger.ErrorKV("Failed to assign slaves", "task_id", task.Id, "error", err)
		m.taskQueue.MoveToFailed(task.Id, err.Error())
		return
	}

	m.logger.InfoKV("Task assigned slaves updated",
		"task_id", task.Id,
		"assigned_slaves", slaveIDs)

	if err := m.taskQueue.MoveToRunning(task.Id); err != nil {
		// 任务在派发前被停止或已不在 pending：不能再下发到 Slave，否则会留下无人追踪的运行任务
		// [EN] The task was stopped or is no longer pending before dispatch; do not send it to slaves.
		m.logger.ErrorKV("Failed to move task to running", "task_id", task.Id, "error", err)
		return
	}

	// 登记完成等待集合：多节点任务必须等全部已派发 Slave 上报后再归档，
	// 且要在派发前登记，短任务可能在派发返回前就上报完成
	// [EN] Register the completion barrier before dispatch so every dispatched slave is awaited.
	waitSlaves := make([]string, 0, len(subTasks))
	for _, st := range subTasks {
		waitSlaves = append(waitSlaves, st.SlaveId)
	}
	m.expectTaskSlaves(task.Id, waitSlaves)

	// 使用 syncx.Parallel 并发分发子任务到各个 Slave
	successCount := syncx.NewInt32(0)

	syncx.NewParallelSliceExecutor[*pb.SubTask, bool](subTasks).
		OnSuccess(func(idx int, st *pb.SubTask, result bool) {
			successCount.Add(1)
		}).
		OnError(func(idx int, st *pb.SubTask, err error) {
			m.logger.ErrorKV("Failed to dispatch subtask",
				"task_id", st.TaskId,
				"subtask_id", st.SubTaskId,
				"slave_id", st.SlaveId,
				"error", err)
		}).
		Execute(func(idx int, st *pb.SubTask) (bool, error) {
			// 先登记运行队列再派发：短任务可能在派发返回前就完成并上报完成，
			// 若等派发成功后才 AddTask，完成清理会先执行，节点上留下永不释放的任务
			// [EN] Register before dispatch: a fast task may report completion before dispatch returns,
			// and registering afterwards would leave a stale running task on the slave.
			if err := m.slavePool.AddTask(st.SlaveId, st.TaskId); err != nil {
				m.resolveDispatchFailure(st.TaskId, st.SlaveId)
				return false, fmt.Errorf("failed to register task on slave: %w", err)
			}
			if err := m.dispatchSubTask(st); err != nil {
				if rmErr := m.slavePool.RemoveTask(st.SlaveId, st.TaskId); rmErr != nil {
					m.logger.WarnKV("Failed to rollback task from slave",
						"task_id", st.TaskId,
						"slave_id", st.SlaveId,
						"error", rmErr)
				}
				m.resolveDispatchFailure(st.TaskId, st.SlaveId)
				return false, err
			}
			return true, nil
		})

	success := int(successCount.Load())
	if success == 0 {
		m.logger.ErrorKV("All subtasks failed", "task_id", task.Id)
		m.taskQueue.MoveToFailed(task.Id, "all subtasks failed")
	} else if success < len(subTasks) {
		m.logger.WarnKV("Some subtasks failed",
			"task_id", task.Id,
			"success", success,
			"total", len(subTasks))
	}

	m.logger.InfoKV("Task distributed",
		"task_id", task.Id,
		"slave_count", len(slaves),
		"subtask_count", len(subTasks),
		"success", success)
}

// getRequiredSlaveCount 计算所需的 Slave 数量
func (m *Master) getRequiredSlaveCount(task *pb.Task) int {
	// 配置值已在 NewMaster 中使用 mathx 工具函数做了兜底处理,直接使用
	count := mathx.Max(int(task.TotalWorkers)/m.config.WorkersPerSlave, m.config.MinSlaveCount) // 最多使用所有可用的 Slave
	available := m.slavePool.Count()
	if count > available {
		count = available
	}

	return count
}

// GetSlavePool 获取 Slave 池
func (m *Master) GetSlavePool() *SlavePool {
	return m.slavePool
}

// GetTaskQueue 获取任务队列
func (m *Master) GetTaskQueue() *TaskQueue {
	return m.taskQueue
}

// FailCompletedTask 汇总达标线未通过时把已完成任务改判失败
func (m *Master) FailCompletedTask(taskID, reason string) (*pb.Task, bool) {
	return m.taskQueue.FailCompleted(taskID, reason)
}

// GetCollector 获取统计收集器
func (m *Master) GetCollector() *StatsCollector {
	return m.collector
}

// OutputSink 返回结果投递适配器，未启用时为 nil
func (m *Master) OutputSink() output.Sink {
	return m.outputSink
}

// ConnKey 返回连接信息加解密密钥
func (m *Master) ConnKey() []byte {
	return m.connKey
}

// Config 返回 Master 配置（HTTP 层用于鉴权 / CORS 判定）
func (m *Master) Config() *common.MasterConfig {
	return m.config
}

// GetStats 获取系统状态
// 任务队列状态（Pending/Running/Stopped）来自 TaskQueue
// 任务完成/失败状态来自 StatsCollector（Slave 报告）
func (m *Master) GetStats() *MasterStats {
	queueStats := m.taskQueue.Stats()
	collectorStats := m.collector.GetStats() // 获取收集器的统计信息

	return &MasterStats{
		Running:      m.running.Load(),
		SlaveCount:   m.slavePool.Count(),
		TaskPending:  queueStats.Pending,
		TaskRunning:  queueStats.Running,
		TaskStopped:  queueStats.Stopped,
		TaskComplete: collectorStats.Complete, // 从收集器获取完成数
		TaskFailed:   collectorStats.Failed,   // 从收集器获取失败数
		Timestamp:    time.Now(),
	}
}

// dispatchSubTask 分发子任务到指定 Slave
func (m *Master) dispatchSubTask(subTask *pb.SubTask) error {
	// 获取 Slave 客户端
	client, err := m.GetSlaveClient(subTask.SlaveId)
	if err != nil {
		return fmt.Errorf("failed to get slave client: %w", err)
	}

	// 构建任务配置
	taskConfig := &pb.ExecuteTaskRequest{
		TaskId:         subTask.TaskId,
		WorkerCount:    int32(subTask.WorkerCount),
		ConfigData:     subTask.Config,
		ReportInterval: 1, // 默认 1 秒上报一次
	}

	// 调用 Slave 的 ExecuteTask 方法
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	resp, err := client.ExecuteTask(ctx, taskConfig)
	if err != nil {
		return fmt.Errorf("failed to execute task on slave: %w", err)
	}

	if !resp.Accepted {
		return fmt.Errorf("task rejected by slave: %s", resp.Message)
	}

	m.logger.InfoKV("Subtask dispatched",
		"task_id", subTask.TaskId,
		"subtask_id", subTask.SubTaskId,
		"slave_id", subTask.SlaveId,
		"workers", subTask.WorkerCount)

	return nil
}

// slaveConn 缓存的 Slave 连接：记住拨号地址，才能发现 Slave 换了地址
type slaveConn struct {
	addr   string
	conn   *grpc.ClientConn
	client pb.SlaveServiceClient
}

// GetSlaveClient 获取或创建 Slave 客户端
//
// 连接按 slave_id 缓存。此前缓存永不失效：Slave 重启后换了 IP/端口（容器重建、
// 端口冲突后换端口）重新注册，Master 仍向旧地址派发，任务一直失败，旧连接也一直不释放
// 现在每次取用都核对注册信息里的当前地址，不一致就关掉旧连接重新拨号
//
// [EN] Returns a cached client per slave, redialing when the slave's registered address changed.
func (m *Master) GetSlaveClient(slaveID string) (pb.SlaveServiceClient, error) {
	slave, exists := m.slavePool.Get(slaveID)
	if !exists {
		m.DropSlaveClient(slaveID)
		return nil, fmt.Errorf("slave %s not found", slaveID)
	}
	addr := fmt.Sprintf("%s:%d", slave.Ip, slave.GrpcPort)

	if cached, ok := m.slaveClients.Load(slaveID); ok {
		if cached.addr == addr {
			return cached.client, nil
		}
		m.logger.InfoKV("Slave 地址已变化，重建连接", "slave_id", slaveID, "old", cached.addr, "new", addr)
		if m.slaveClients.CompareAndDelete(slaveID, cached) {
			_ = cached.conn.Close()
		}
	}

	conn, err := grpc.NewClient(
		addr,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithStatsHandler(otelgrpc.NewClientHandler()),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to create slave client: %w", err)
	}
	fresh := &slaveConn{addr: addr, conn: conn, client: pb.NewSlaveServiceClient(conn)}

	// 使用 LoadOrStore 避免并发创建
	actual, loaded := m.slaveClients.LoadOrStore(slaveID, fresh)
	if loaded {
		// 并发首建时被丢弃的那一份连接必须关掉：
		// grpc.NewClient 已经起了连接与后台协程，不关就是每次并发只建留一条泄漏
		_ = conn.Close()
	}
	return actual.client, nil
}

// DropSlaveClient 关闭并移除某个 Slave 的缓存连接（注销、下线时调用）
func (m *Master) DropSlaveClient(slaveID string) {
	if cached, ok := m.slaveClients.LoadAndDelete(slaveID); ok {
		_ = cached.conn.Close()
	}
}

// resolveDispatchFailure 子任务派发失败时从完成等待集合移除该 Slave
//
// 其余 Slave 若已全部成功完成，需要在这里补上归档，否则任务会一直停在 Running
// [EN] Drops a slave whose dispatch failed; if that was the last awaited slave and others already
// succeeded, completes the task here so it does not stay Running forever.
func (m *Master) resolveDispatchFailure(taskID, slaveID string) {
	decision, tracked := m.resolveTaskSlave(taskID, slaveID, 0)
	if !tracked || decision != 1 {
		return
	}
	if err := m.taskQueue.MoveToComplete(taskID); err != nil {
		m.logger.WarnKV("Failed to complete task after dispatch failure",
			"task_id", taskID, "slave_id", slaveID, "error", err)
		return
	}
	m.finalizeTaskReport(taskID)
}

// StopTask 停止任务 - 使用 syncx.Parallel
func (m *Master) StopTask(taskID string) error {
	task, exists := m.taskQueue.Get(taskID)
	if !exists {
		return fmt.Errorf("task %s not found", taskID)
	}

	// 仅运行中的任务需要通知 Slave 停止；
	// pending 任务的 AssignedSlaves 为空，走队列状态机直接取消
	assignedSlaves := append([]string(nil), task.AssignedSlaves...)
	if len(assignedSlaves) > 0 {
		// 使用 syncx.Parallel 并发向所有分配的 Slave 发送停止指令
		syncx.NewParallelSliceExecutor[string, bool](assignedSlaves).
			OnError(func(idx int, slaveID string, err error) {
				m.logger.ErrorKV("Failed to stop task on slave", "slave_id", slaveID, "error", err)
			}).
			Execute(func(idx int, slaveID string) (bool, error) {
				client, err := m.GetSlaveClient(slaveID)
				if err != nil {
					return false, err
				}

				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()

				_, err = client.StopTask(ctx, &pb.SlaveServiceStopTaskRequest{
					SlaveId: slaveID,
					TaskId:  taskID,
					Force:   false,
				})
				return err == nil, err
			})
	}

	// 更新任务状态；取消失败（如任务已终态）必须把错误抛给调用方，
	// 旧实现直接吞掉，调用方以为停止成功实际任务还在跑
	if err := m.taskQueue.Cancel(taskID); err != nil {
		return fmt.Errorf("failed to cancel task %s: %w", taskID, err)
	}
	// 被停止的 Slave 不会上报完成通知，必须主动把这些任务从节点运行队列移除：
	// 否则节点一直占用 RunningTasks 处于 BUSY，之后指定节点的重跑/新任务会被过滤掉
	for _, slaveID := range assignedSlaves {
		if err := m.slavePool.RemoveTask(slaveID, taskID); err != nil {
			m.logger.WarnKV("Failed to release stopped task from slave",
				"slave_id", slaveID, "task_id", taskID, "error", err)
		}
	}
	// 任务已停止，清理完成等待登记；被停止的 Slave 不会再上报完成
	m.forgetTaskCompletion(taskID)

	// 停止的任务同样要留下报告：已产生的数据是排查「为什么停」的唯一证据
	if latest, ok := m.taskQueue.Get(taskID); ok && latest != nil && m.runRecorder != nil {
		m.runRecorder.Observe(latest)
		m.runRecorder.FinalizeAsync(taskID,
			func(id string) (*pb.Task, bool) { return m.taskQueue.Get(id) },
			func(id string) (*pb.AggregatedStats, bool) {
				return m.collector.GetAggregator().GetAggregation(id)
			})
	}

	return nil
}

// abortWatchInterval 熔断巡检间隔
var abortWatchInterval = time.Second

// startAbortWatch 每秒巡检运行中的任务，达标线未通过且开启了熔断时停止任务
//
// 停止走与人工停止相同的路径（通知全部 Slave、取消队列状态、生成终态报告），
// 报告里额外写明熔断原因
func (m *Master) startAbortWatch(ctx context.Context) {
	if m.abortJudge == nil {
		return
	}
	ticker := time.NewTicker(abortWatchInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m.checkAbort()
		}
	}
}

// checkAbort 对每个运行中的任务做一次熔断判定
func (m *Master) checkAbort() {
	for _, task := range m.taskQueue.GetRunning() {
		stats, ok := m.collector.GetAggregator().GetAggregation(task.Id)
		if !ok {
			continue
		}
		reason, abort := m.abortJudge(task, stats)
		if !abort {
			continue
		}
		m.logger.WarnKV("🧯 运行中判定停止任务", "task_id", task.Id, "reason", reason)
		if err := m.StopTask(task.Id); err != nil {
			m.logger.ErrorKV("判定后停止任务失败", "task_id", task.Id, "error", err)
		}
	}
}

// startRunCleanup 周期性清理过期报告产物
//
// 报告是幂等的静态文件，但无限累积会吃满磁盘；按保留期回收即可，
// 历史 Run 的对比需求由保留期覆盖
func (m *Master) startRunCleanup(ctx context.Context) {
	ticker := time.NewTicker(30 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if m.runRecorder != nil {
				m.runRecorder.Cleanup()
			}
			// 聚合数据与报告产物同周期回收：只删产物不清内存，
			// Master 常驻时聚合 map 会随任务数一直涨
			if removed := m.collector.GetAggregator().Cleanup(time.Now().Add(-m.aggregationRetention())); removed > 0 {
				m.logger.InfoKV("已清理过期任务聚合", "count", removed, "retention", m.aggregationRetention())
			}
		}
	}
}

// aggregationRetention 聚合数据的保留期
//
// 与报告产物保持一致；retention 未配置时按 24h 兜底，避免完全不回收
func (m *Master) aggregationRetention() time.Duration {
	retention := m.config.ReportRetention
	if retention <= 0 {
		retention = 24 * time.Hour
	}
	return retention
}
