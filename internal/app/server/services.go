/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\app\server\services.go
 * @Description: 控制台服务装配：装配层负责数据库、仓储、领域与端口接线
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package server

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/kamalyes/go-logger"
	stresspb "github.com/kamalyes/go-stress/apis"
	"github.com/kamalyes/go-stress/internal/assistant"
	configpkg "github.com/kamalyes/go-stress/internal/config"
	coreapidef "github.com/kamalyes/go-stress/internal/core/apidef"
	coreaudit "github.com/kamalyes/go-stress/internal/core/audit"
	coredatasource "github.com/kamalyes/go-stress/internal/core/datasource"
	coreenvironment "github.com/kamalyes/go-stress/internal/core/environment"
	corenotify "github.com/kamalyes/go-stress/internal/core/notify"
	coreplan "github.com/kamalyes/go-stress/internal/core/plan"
	corereport "github.com/kamalyes/go-stress/internal/core/report"
	corerun "github.com/kamalyes/go-stress/internal/core/run"
	coresecret "github.com/kamalyes/go-stress/internal/core/secret"
	coretestcase "github.com/kamalyes/go-stress/internal/core/testcase"
	"github.com/kamalyes/go-stress/internal/distributed/master"
	"github.com/kamalyes/go-stress/internal/mcp"
	"github.com/kamalyes/go-stress/internal/model"
	repo "github.com/kamalyes/go-stress/internal/repository"
	"github.com/kamalyes/go-stress/internal/server/service"
)

// consoleServices 控制台业务服务集合
//
// 这些能力全部属于业务属性：装配层按「是否配置数据库」选择 PostgreSQL 或本地文件实现，
// 再通过 service.Deps 组合成统一的服务层实现，master 不感知用例、计划与 Swagger 的存在。
//
// [EN] Console service set. The assembly layer picks the PostgreSQL or file-backed implementation
// [EN] and composes the unified service layer through service.Deps; master stays unaware of cases,
// [EN] plans and Swagger sync.
type consoleServices struct {
	db         *repo.DB
	runs       *corerun.RunStore
	audit      *coreaudit.AuditLog
	notify     *corenotify.NotifyStore
	svc        *service.Service
	control    *service.ControlService
	planRunner *coreplan.PlanRunner
	assistant  *assistant.Service
	toolbox    *mcp.Server
	record     *service.RecordService
}

// openDatabase 按连接串打开控制台数据库；未配置时退回本地文件存储
//
// [EN] Opens the console database when a DSN is configured; otherwise local file storage is used.
func openDatabase(dsn string, log logger.ILogger) (*repo.DB, error) {
	dsn = strings.TrimSpace(dsn)
	if dsn == "" {
		log.Warn("未配置 GO_STRESS_DATABASE_URL，目录树、用例与计划仍使用本地文件")
		return nil, nil
	}
	db, err := repo.Open(dsn, log)
	if err != nil {
		return nil, fmt.Errorf("初始化控制台数据库失败: %w", err)
	}
	log.InfoKV("控制台资产已切换到 PostgreSQL", "database", model.SchemaOps)
	return db, nil
}

// initServices 装配数据库、仓储、领域与控制台 RPC 服务
//
// [EN] Wires the database, repositories, domain stores and console RPC services.
func initServices(m *master.Master, artifactDir string, db *repo.DB, log logger.ILogger) (*consoleServices, error) {
	cfg := m.Config()
	connKey := m.ConnKey()

	// 用例库、凭证库、计划库与 Swagger 定时任务同根目录：一次挂载卷就能带走全部可复用资产
	casesDir := filepath.Join(artifactDir, "cases")
	plansDir := filepath.Join(artifactDir, "plans")

	// 配置文档：接了数据库落 ops.documents，否则沿用本地 JSON 文件
	docFor := func(namespace, path string) repo.Document {
		if db == nil {
			return repo.NewFileDocument(path)
		}
		return repo.NewPGDocument(db, namespace, path, log)
	}

	// 目录树：数据库模式走 ops.folders；单机/演示模式同样可用，落 cases/folders.json
	var folders repo.FolderRepository
	if db != nil {
		folders = repo.NewRepositories(db).Folders
	} else {
		folders = repo.NewFileFolderStore(docFor("folders", filepath.Join(casesDir, "folders.json")))
	}

	// 运行记录：配了数据库就入库（重启后历史仍在），否则只在内存里
	var runStore *corerun.RunStore
	if db != nil {
		runStore = corerun.NewPGRunStore(db, artifactDir, cfg.ReportRetention, log)
	} else {
		runStore = corerun.NewRunStore(artifactDir, cfg.ReportRetention, log)
	}
	// 交付报告需要写明当前 Master 配置（监听端口、Worker 分配策略等）
	runStore.SetMasterConfig(&corerun.MasterRuntimeConfig{
		HTTPPort:          cfg.HTTPPort,
		GRPCPort:          cfg.GRPCPort,
		WorkersPerSlave:   cfg.WorkersPerSlave,
		MinSlaveCount:     cfg.MinSlaveCount,
		WorkerID:          cfg.WorkerID,
		HeartbeatInterval: cfg.HeartbeatInterval,
		HeartbeatTimeout:  cfg.HeartbeatTimeout,
		MaxFailures:       cfg.MaxFailures,
	})
	// 终态结果入仓（dw 层）由装配层串起来：运行结束 → 加工成维度与事实
	if db != nil {
		runStore.SetFactSink(corereport.NewIngest(db, log).Ingest)
	}
	// 终态报告的趋势图取聚合器按秒累加的时序
	runStore.SetSeriesSource(func(taskID string) *stresspb.TimeSeriesData {
		return m.GetCollector().GetAggregator().GetTimeSeries(taskID, "")
	})
	// 延迟分布与 Apdex 取各节点合并后的累计直方图
	runStore.SetHistogramSource(m.GetCollector().GetAggregator().GetLatencyHistogram)
	runStore.SetApdexSource(m.GetCollector().GetAggregator().GetApdexCounts)
	runStore.SetPhaseSource(m.GetCollector().GetAggregator().GetPhaseSums)
	runStore.SetPacingSource(m.GetCollector().GetAggregator().GetPacingSums)
	runStore.SetRendezvousSource(m.GetCollector().GetAggregator().GetRendezvousSums)
	runStore.SetCacheSource(m.GetCollector().GetAggregator().GetCacheSums)
	runStore.SetGeneratorSource(m.GetCollector().GetAggregator().GetGeneratorSums)
	runStore.SetTxnSource(m.GetCollector().GetAggregator().GetTxnSums)
	runStore.SetSlowSource(m.GetCollector().GetAggregator().GetSlowSamples)
	runStore.SetVerdictSink(m.FailCompletedTask)
	m.SetRunRecorder(runStore)
	// 阈值熔断：Master 巡检运行中任务，判定口径在运行记录层
	m.SetAbortJudge(runStore.JudgeAbort)

	// 审计：接了数据库就入库，否则只在内存里留最近 200 条
	var auditLog *coreaudit.AuditLog
	if db != nil {
		auditLog = coreaudit.NewPGAuditLog(db, 200)
	} else {
		auditLog = coreaudit.NewAuditLog(200)
	}

	// 公共数据源、接口定义、凭证与通知：整体读写的配置文档
	dataSources := coredatasource.NewDocumentStore(
		docFor("datasources", filepath.Join(artifactDir, "datasources.json")), connKey, log)
	apiDefs := coreapidef.NewAPIDefStore(docFor("api-defs", filepath.Join(casesDir, "api-defs.json")), log)
	secrets := coresecret.NewDocumentStore(
		docFor("secrets", filepath.Join(casesDir, coresecret.DefaultFileName)), connKey, log)
	m.SetSecretApplier(secrets)
	// 全局环境配置：用例/任务里写 environment 名称即可复用，构建时按配置回退查找
	environments := coreenvironment.NewDocumentStore(
		docFor("environments", filepath.Join(casesDir, coreenvironment.DefaultFileName)), log)
	configpkg.SetEnvironmentProvider(environments)
	notifyStore := corenotify.NewDocumentStore(
		docFor("notify", filepath.Join(artifactDir, corenotify.DefaultFileName)), log)

	var caseStore *coretestcase.Store
	var planStore *coreplan.PlanStore
	folderExists := folderChecker(folders, log)
	if db != nil {
		caseStore = coretestcase.NewPGStore(db, casesDir, log)
		caseStore.SetFolderChecker(folderExists)
		// 升级路径：库里还没有用例时，把旧的 cases/*/meta.json 搬进来
		coretestcase.ImportLegacyCases(caseStore, casesDir, log)

		planStore = coreplan.NewPGPlanStore(db, caseStore, log)
		planStore.SetFolderChecker(folderExists)
		// 升级路径：库里还没有计划时，把旧的 plans/*.json 搬进来
		coreplan.ImportLegacyPlans(planStore, plansDir, log)
	} else {
		caseStore = coretestcase.NewStore(casesDir, log)
		caseStore.SetFolderChecker(folderExists)
		planStore = coreplan.NewPlanStore(plansDir, caseStore, log)
		planStore.SetFolderChecker(folderExists)
	}
	if folders != nil && caseStore != nil {
		caseStore.SetFolderEnsurer(func(parentID, name string) (string, error) {
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			folder, err := folders.EnsureChild(ctx, parentID, name)
			if err != nil {
				return "", err
			}
			return folder.ID, nil
		})
	}
	if fileFolders, ok := folders.(*repo.FileFolderStore); ok && caseStore != nil && planStore != nil {
		fileFolders.SetPlanCountsProvider(func(context.Context) (map[string]int, error) {
			counts := map[string]int{}
			for _, p := range planStore.List() {
				if p != nil && p.FolderID != "" {
					counts[p.FolderID]++
				}
			}
			return counts, nil
		})
		fileFolders.SetReferenceCounter(func(_ context.Context, folderID string) (int, int, error) {
			plans := 0
			for _, p := range planStore.List() {
				if p != nil && p.FolderID == folderID {
					plans++
				}
			}
			cases := 0
			for _, c := range caseStore.List() {
				if c != nil && c.FolderID == folderID {
					cases++
				}
			}
			return plans, cases, nil
		})
	}

	// 录制代理的生命周期归装配层：内置控制台与 gRPC/control 边缘共用同一个实例
	// [EN] The recording proxy is owned by the assembly layer: the built-in console and the
	// [EN] gRPC / control edge share one instance
	recordSvc := service.NewRecord(service.RecordSettings{
		Bind:  cfg.RecordBind,
		Port:  cfg.RecordPort,
		CADir: os.Getenv("GO_STRESS_RECORD_CA_DIR"),
	}, log)
	m.SetRecordService(recordSvc)

	// 装配层调度适配：核心域只看到窄端口，master 只看到端口注入
	runtime := masterRuntime{m: m, runs: runStore}

	// 计划调度通过调度端口启动任务
	runner := coreplan.NewPlanRunner(runtime, planStore, log)
	// Swagger 定时导入：任务与用例库同目录，重启后仍按原频率同步
	schedules := service.NewSwaggerScheduleStore(service.SwaggerStorePath(casesDir), log)

	// AI 助手与 MCP 工具集同时供助手 HTTP 接口与 SQL 生成 RPC 使用
	toolbox := mcp.NewServer(log, master.BuildVersion())
	toolbox.SetRunsDir(runStore.BaseDir())
	assistantSvc := assistant.New(assistant.SettingsFromEnv(), toolbox, log)
	// 控制台有授权入口：白名单外域名先问用户，而不是直接拒绝
	assistantSvc.EnableApprovals()
	// 审批结论进统一审计：策略放行、策略拒绝与人工裁决都可回溯
	if auditLog != nil {
		assistantSvc.SetApprovalAudit(func(entry model.AuditEntry) {
			auditLog.Add(entry)
		})
	}

	// 控制面 RPC 实现在服务层，通过窄端口读取调度状态与领域存储
	controlSvc := service.NewControl(service.ControlSettings{
		Scheduling:   runtime,
		Runs:         runStore,
		Folders:      folders,
		Secrets:      secrets,
		Environments: environments,
		Notify:       notifyStore,
		Logger:       log,
	})

	// 控制台服务层：录制、用例、接口定义、计划、数据源与导入工具箱统一组合
	consoleSvc := service.New(service.Deps{
		Logger:           log,
		Record:           recordSvc,
		Cases:            caseStore,
		ApiDefs:          apiDefs,
		DataSources:      dataSources,
		Secrets:          secrets,
		Runs:             runStore,
		Tasks:            runtime,
		Runtime:          runtime,
		PlanRuntime:      runtime,
		SwaggerSchedules: schedules,
		Plans:            planStore,
		PlanRunner:       runner,
		Assistant:        assistantSvc,
		Audit:            auditLog,
		Database:         db != nil,
		RunsDir:          runStore.BaseDir(),
		APIToken:         cfg.APIToken,
		Version:          master.BuildVersion(),
		Requirements:     repo.NewRequirementStore(repo.DefaultRequirementDir()),
		Regressions:      repo.NewRegressionStore(repo.DefaultRegressionDir()),
		Checkpoints:      repo.NewResilienceCheckpointStore(repo.DefaultCheckpointDir()),
		EgressReceipts:   repo.DefaultEgressReceiptStore(),
		UpdateRecords:    repo.NewUpdateRecordStore(repo.DefaultUpdateRecordsPath()),
	})
	return &consoleServices{
		db:         db,
		runs:       runStore,
		audit:      auditLog,
		notify:     notifyStore,
		svc:        consoleSvc,
		control:    controlSvc,
		planRunner: runner,
		assistant:  assistantSvc,
		toolbox:    toolbox,
		record:     recordSvc,
	}, nil
}

// folderChecker 计划与用例共用同一棵目录树：写入前校验一次 folder_id 是否存在
//
// [EN] Shared folder-tree check for cases and plans before persisting a folder reference.
func folderChecker(folders repo.FolderRepository, log logger.ILogger) func(string) bool {
	if folders == nil {
		return nil
	}
	return func(id string) bool {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		ok, err := folders.Exists(ctx, id)
		if err != nil {
			log.WarnKV("校验目录失败", "folder_id", id, "error", err)
			return false
		}
		return ok
	}
}
