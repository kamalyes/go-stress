/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 10:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 10:00:00
 * @FilePath: \go-stress\assistant\service.go
 * @Description: Web 助手会话：SSE 流式输出 + 工具体循环（写用例 → 试跑 → 读报告归因）
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/assistant/agent"
	"github.com/kamalyes/go-stress/internal/assistant/knowledge"
	"github.com/kamalyes/go-stress/internal/assistant/llm"
	"github.com/kamalyes/go-stress/internal/assistant/memory"
	"github.com/kamalyes/go-stress/internal/assistant/resource"
	"github.com/kamalyes/go-stress/internal/assistant/session"
	"github.com/kamalyes/go-stress/internal/assistant/skill"
	"github.com/kamalyes/go-stress/internal/checkpoint"
	"github.com/kamalyes/go-stress/internal/mcp"
	"github.com/kamalyes/go-stress/internal/model"
	"github.com/kamalyes/go-stress/internal/repository"
	"github.com/kamalyes/go-stress/internal/runbook"
)

const (
	// maxRequestBody 会话请求体上限（只装对话文本）
	maxRequestBody = 1 << 20
	// maxHistoryTurns 保留的历史轮数（user + assistant 各算一条）
	maxHistoryTurns = 40
	// keepRecentTurns 原文保留的最近轮数；更早的压成摘要，而不是直接丢弃
	keepRecentTurns = 12
	// maxSummaryRunes 摘要长度上限（字符）
	maxSummaryRunes = 600
	// maxTurnRunes 单条消息最大字符数
	maxTurnRunes = 8000
	// maxToolOutputForModel 回传给模型的工具结果上限（字符）
	maxToolOutputForModel = 12000
	// maxToolOutputForClient 推给前端的工具结果上限（字符）
	maxToolOutputForClient = 40000
	// maxToolCalls 单次会话工具调用总数的默认上限；0 表示不限制（见 Settings.MaxToolCalls）
	maxToolCalls = 64
	// maxSessionDuration 单轮会话的总时长上限，防止模型反复试探把请求挂太久
	maxSessionDuration = 15 * time.Minute
	// heartbeatInterval SSE 心跳间隔，避免压测期间连接被中间层掐断
	heartbeatInterval = 15 * time.Second
	// toolSubsetLimit 单次注入模型的工具上限：超过后按意图与权重裁剪，控制 token 开销
	// | [EN] max tools injected per model call; larger sets are pruned by intent and weights
	toolSubsetLimit = 18
)

// Settings LLM 配置
type Settings struct {
	BaseURL string
	APIKey  string
	Model   string
	// MaxSteps 工具循环轮数上限
	MaxSteps int
	// MaxToolCalls 一次会话里工具调用总数上限；0 表示不限制
	//
	// 一轮模型回复可能包含多个工具调用，所以它和 MaxSteps 是两道不同的闸门
	MaxToolCalls int
	// Timeout 单次模型调用超时
	Timeout time.Duration
	// ConfigPath 落盘路径；为空时不读写文件（单元测试用）
	ConfigPath string
	// ApprovalMode 工具审批模式：manual（逐次确认）/ auto（自动放行并留痕）/
	// full（不经审批）/ custom（只按配置文件白名单放行）
	ApprovalMode string
	// Models 可选模型列表：输入框模型胶囊按这份清单展示，留空则从端点 /models 拉取
	Models []string
	// DirectRoute 命中明确的只读意图时直接调工具，省掉一次模型决策
	DirectRoute bool
	// DirectSummary 直出结果后再让模型补一段结论
	DirectSummary bool
	// Tips 底部推荐词：服务端配置，前端只负责轮播
	Tips []string
	// Channels 多模型通道：为空时退回 BaseURL/APIKey/Model 的单通道模式
	// | [EN] multi-channel config; empty falls back to the single BaseURL/APIKey/Model mode
	Channels []llm.Channel
	// ActiveChannelID 当前选中的模型通道：路由时优先尝试，失败仍回落到其它通道
	// | [EN] selected provider channel tried first; other channels remain as failover
	ActiveChannelID string
	// DailyTokenLimit 每日 token 上限：0 表示不限制
	// | [EN] daily token budget, 0 means unlimited
	DailyTokenLimit int
	// MonthlyTokenLimit 每月 token 上限：0 表示不限制
	// | [EN] monthly token budget, 0 means unlimited
	MonthlyTokenLimit int
	// SessionTokenLimit 单轮会话 token 上限：0 表示不限制
	// | [EN] per-turn session token budget, 0 means unlimited
	SessionTokenLimit int
	// Language 助手回复语言：zh-CN / zh-TW / en
	// | [EN] assistant reply language: zh-CN / zh-TW / en
	Language string
}

// EffectiveSettings 与控制台一致的生效配置：环境变量打底，llm.json（Web 设置面板保存的）覆盖
//
// eval / chat 等命令行入口用它，避免「控制台里配好了模型，命令行却说缺少端点」
//
// [EN] Settings as the console sees them: environment defaults overridden by the saved llm.json.
func EffectiveSettings() Settings {
	settings := SettingsFromEnv()
	if stored, found, err := loadStored(settings.ConfigPath); err == nil && found {
		settings = mergeStored(settings, stored)
	}
	return settings
}

// SettingsFromEnv 从环境变量读取配置
//
// 不落配置文件：密钥只走环境变量，避免被误提交
// Web 设置面板保存后会写到 ConfigPath，并优先于这里的环境变量
func SettingsFromEnv() Settings {
	settings := Settings{
		BaseURL:      strings.TrimSpace(os.Getenv("GO_STRESS_LLM_BASE_URL")),
		APIKey:       strings.TrimSpace(os.Getenv("GO_STRESS_LLM_API_KEY")),
		Model:        strings.TrimSpace(os.Getenv("GO_STRESS_LLM_MODEL")),
		MaxSteps:     26,
		MaxToolCalls: maxToolCalls,
		Timeout:      120 * time.Second,
		ConfigPath:   defaultSettingsPath(),
		// 默认逐次确认：首次访问白名单外域名必须由人裁决
		ApprovalMode: ApprovalModeManual,
		// 默认开启：只读意图直出能省一次模型往返，也更快给出确定结果
		DirectRoute:   os.Getenv("GO_STRESS_LLM_DIRECT") != "0",
		DirectSummary: os.Getenv("GO_STRESS_LLM_DIRECT_SUMMARY") != "0",
		Tips:          normalizeTips(nil),
		Language:      normalizeLanguage(os.Getenv("GO_STRESS_ASSISTANT_LANGUAGE")),
	}
	if settings.Model == "" {
		settings.Model = "deepseek-v4.1-flash"
	}
	if v, err := strconv.Atoi(os.Getenv("GO_STRESS_LLM_MAX_STEPS")); err == nil && v > 0 {
		settings.MaxSteps = v
	}
	// 0 = 不限制工具调用总数；负数忽略，回落到默认值
	if v, err := strconv.Atoi(os.Getenv("GO_STRESS_LLM_MAX_TOOL_CALLS")); err == nil && v >= 0 {
		settings.MaxToolCalls = v
	}
	if v, err := strconv.Atoi(os.Getenv("GO_STRESS_LLM_TIMEOUT_SECONDS")); err == nil && v > 0 {
		settings.Timeout = time.Duration(v) * time.Second
	}
	return settings
}

// Service 助手服务
type Service struct {
	mu       sync.RWMutex
	settings Settings
	model    llm.ChatModel
	// router 多通道运行时；单通道模式下为 nil
	// | [EN] multi-channel runtime; nil in single-channel mode
	router *llm.Router
	// source 当前配置来源：file（Web 保存）/ env / none
	source string
	tools  *mcp.Server
	log    logger.ILogger
	now    func() time.Time
	// sessions 会话存储：左侧会话列表与历史都由它落盘
	sessions      *session.Store
	reportFlights sync.Map // 仅合并相同报告版本的并发复盘请求
	// sqlSessionMu 保证并发首次写入时只创建一个「SQL 工作台 · 默认」会话
	sqlSessionMu sync.Mutex
	// skills 技能注册表：内置 + ~/.go-stress/skills/*.yaml（按 mtime 热加载）
	skills *skill.Registry
	// memory 长期记忆与向量化客户端；GO_STRESS_MEMORY=false 时两者均为 nil
	memory   *memory.Store
	embedder *memory.Embedder
	// checkpoints 任务检查点：上下文压缩前落盘，新会话注入续接提示
	checkpoints *checkpoint.Store
	// runbooks Runbook 存储：内置 SOP + 经验自动草稿，与 MCP 工具共享同一份
	runbooks *runbook.Store
	// knowledge 文档级知识库：团队文档与压测规范，与长期记忆分离
	// | [EN] document knowledge base separated from session memory
	knowledge *knowledge.Store
	// resources 结构化压测资源库：内置模板、样例、指引与排查清单，按自然语言检索引用
	// | [EN] structured stress resource library with natural-language retrieval
	resources *resource.Store
	// toolRouter 工具路由：统计调用成功率与耗时，按意图裁剪注入模型的工具子集
	// | [EN] tool router: records call stats and selects tool subsets by intent
	toolRouter *ToolRouter
	// memStats 记忆侧指标：向量化失败与自动提炼产出，召回降级时靠它定位
	memStats memoryCounters
	// agents 子 agent 角色存储与执行器（task 工具）；支持自定义角色落盘热生效
	// | [EN] role store and runner for sub-agents; custom roles persist and hot-reload
	agents *agent.RoleStore
	runner *agent.Runner

	// approvals 挂起的授权请求（id → 等待裁决的通道），见 approval.go
	approvals  map[string]*approvalWaiter
	approvalMu sync.Mutex
	// approvalSeq 授权 ID 自增序号
	approvalSeq atomic.Int64
	// policies 规则化审批策略存储：先按策略裁决，未命中再按审批模式兜底
	// | [EN] rule-based approval policies evaluated before falling back to the approval mode
	policies *policyStore
	// approvalAudit 审批审计钩子：装配层接到统一审计日志
	// | [EN] approval audit hook wired by the assembly layer
	approvalAudit func(model.AuditEntry)
	// heals 试跑失败自愈记录：用户确认后应用补丁并复跑，原配置快照保留可回滚
	// | [EN] pending self-healing fixes with original config snapshots for rollback
	heals map[string]*healState

	// toolCancels 正在执行的工具调用（id → cancel），供控制台停止单条命令
	toolCancelMu sync.Mutex
	toolCancels  map[string]context.CancelFunc
	// toolSeq 生成工具调用 ID 的自增序号（模型没给 ID 时用）
	toolSeq atomic.Int64

	// 历史摘要缓存：key 为被摘要内容指纹，避免每轮重复调用模型
	summaryMu   sync.Mutex
	summaryKey  string
	summaryText string

	// 集群快照缓存：给系统提示词注入「现在有几个节点、哪些任务在跑」
	clusterMu   sync.Mutex
	clusterText string
	clusterAt   time.Time

	// runs 正在执行的会话轮次：与连接解耦，刷新后仍继续跑，重连时可重放
	runMu sync.Mutex
	runs  map[string]*sessionRun

	// watchers 会话级观察者：多端打开同一会话时，任一端发起新一轮就通知所有挂起的连接
	watchMu  sync.Mutex
	watchers map[string]map[int64]chan Event
	watchSeq int64

	// hubToken 今日 token 聚合缓存：Agent Hub 轮询时不必每次重读会话文件
	hubTokenMu  sync.Mutex
	hubTokenAt  time.Time
	hubTokenSum int

	// automations 定时任务存储与调度循环；见 automation.go
	automations       *automationStore
	automationMu      sync.Mutex
	automationRunning map[string]bool
	automationStop    chan struct{}
}

// New 创建助手服务；未配置端点时 Configured() 为 false，接口返回 503
//
// ConfigPath 非空时会读取落盘配置（Web 面板保存过的那份），文件优先于环境变量
func New(settings Settings, tools *mcp.Server, log logger.ILogger) *Service {
	if log == nil {
		log = logger.NewEmptyLogger()
	}
	// 调用方没给推荐词时用内置文案，避免 /status 与 meta 事件里是空的
	settings.Tips = normalizeTips(settings.Tips)
	service := &Service{
		settings:    settings,
		tools:       tools,
		log:         log,
		now:         time.Now,
		source:      "env",
		sessions:    session.NewStore(""),
		skills:      skill.NewRegistry(""),
		toolCancels: make(map[string]context.CancelFunc),
		runner:      agent.NewRunner(0),
	}
	routerPath := ""
	if settings.ConfigPath != "" {
		routerPath = repository.DefaultToolRouterPath()
	}
	service.toolRouter = NewToolRouter(routerPath)
	// 角色配置目录：单测（未配置落盘路径）时只驻留内存，不碰用户主目录
	rolePath := ""
	if settings.ConfigPath != "" {
		rolePath = agent.DefaultRolesPath()
	}
	service.agents = agent.NewRoleStore(rolePath)
	// 资源库初始化：首次启动把内置模板/样例/排查清单落到用户目录，后续直接读落盘目录
	if settings.ConfigPath != "" {
		dir := resource.DefaultDir()
		if err := resource.Seed(dir); err != nil {
			log.WarnKV("初始化压测资源库失败", "error", err)
		}
		service.resources = resource.NewStore(dir)
	} else {
		service.resources = resource.NewStore("")
	}
	// 未配置落盘路径（单测场景）时策略仍可用，只是不读写文件
	policyPath := ""
	if settings.ConfigPath != "" {
		policyPath = defaultPolicyPath()
	}
	service.policies = newPolicyStore(policyPath)
	if settings.ConfigPath != "" {
		stored, found, err := loadStored(settings.ConfigPath)
		switch {
		case err != nil:
			log.WarnKV("读取模型配置失败，改用环境变量", "error", err)
		case found:
			service.settings = mergeStored(service.settings, stored)
			service.source = "file"
		}
	}
	// 知识库目录：单测（未配置落盘路径）时只驻留内存，不碰用户主目录
	knowledgeDir := ""
	if settings.ConfigPath != "" {
		knowledgeDir = defaultKnowledgeDir()
	}
	service.knowledge = knowledge.NewStore(knowledgeDir)
	// 定时任务目录：单测（未配置落盘路径）时只驻留内存
	automationPath := ""
	if settings.ConfigPath != "" {
		automationPath = defaultAutomationPath()
	}
	service.automations = newAutomationStore(automationPath)
	service.checkpoints = checkpoint.SharedStore()
	service.runbooks = runbook.SharedStore()
	if memoryEnabled() {
		// 与 MCP memory_search / memory_upsert 共用同一份共享存储，读写不会互相覆盖
		service.memory = memory.SharedStore("")
		// 学习当前项目名：后续记忆按文案自动归到 project 作用域
		if tools != nil {
			if workDir := strings.TrimSpace(tools.WorkDir()); workDir != "" {
				service.memory.LearnProject(filepath.Base(workDir))
			}
		}
		// embedding 端点/密钥可独立配置：不少中转站对话与 embedding 分开计费
		service.embedder = memory.NewEmbedder(
			envOr("GO_STRESS_EMBED_BASE_URL", settings.BaseURL),
			envOr("GO_STRESS_EMBED_API_KEY", settings.APIKey),
			os.Getenv("GO_STRESS_EMBED_MODEL"),
		)
	}

	service.applyModel()
	if service.model == nil {
		service.source = "none"
	}
	return service
}

// Configured 是否已配置可用模型
func (s *Service) Configured() bool {
	_, model := s.snapshot()
	return model != nil
}

// snapshot 取一次一致的配置与模型（热更新期间不会读到半套）
func (s *Service) snapshot() (Settings, llm.ChatModel) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.settings, s.model
}

// applyModel 按当前配置构造模型客户端（调用方需持有写锁）
//
// 配置了多通道时优先使用路由器；通道全部不可用时退回单通道，
// 保证升级过程中「只填了 base_url/model」的老配置仍然可用
//
// [EN] Builds the model client. Configured channels take precedence; unusable channels
// [EN] fall back to the single-channel settings so legacy configs keep working.
func (s *Service) applyModel() {
	if len(s.settings.Channels) > 0 {
		channels := s.settings.Channels
		if active := strings.TrimSpace(s.settings.ActiveChannelID); active != "" {
			channels = preferActiveChannel(channels, active, s.settings.Model)
		}
		if router := llm.NewRouter(channels); router != nil {
			s.router = router
			s.model = router
			return
		}
	}
	s.router = nil
	if strings.TrimSpace(s.settings.BaseURL) != "" && strings.TrimSpace(s.settings.Model) != "" {
		s.model = llm.New(s.settings.BaseURL, s.settings.APIKey, s.settings.Model)
		return
	}
	// 未显式配置端点时按模型目录解析：显式模型/别名优先，否则按 GO_STRESS_LLM_ROLE 角色回退链建通道
	if channels := catalogChannels(s.settings); len(channels) > 0 {
		if router := llm.NewRouter(channels); router != nil {
			s.router = router
			s.model = router
			return
		}
	}
	s.model = nil
}

// preferActiveChannel 把当前选中的通道提到最高优先级
//
// 只在通道启用且模型与当前模型一致时提权，避免配置漂移后仍强制走旧通道；
// 其余通道保持原优先级，主通道不可用时依旧自动故障转移。
//
// [EN] Boosts the selected channel to the highest priority when it matches the current
// [EN] enabled model; other channels keep their priorities as failover candidates.
func preferActiveChannel(channels []llm.Channel, activeID, model string) []llm.Channel {
	activeID = strings.TrimSpace(activeID)
	model = strings.TrimSpace(model)
	if activeID == "" {
		return channels
	}
	maxPriority := 0
	found := -1
	for i, channel := range channels {
		if channel.Priority > maxPriority {
			maxPriority = channel.Priority
		}
		if channel.ID == activeID && channel.Enabled && (model == "" || channel.Model == model) {
			found = i
		}
	}
	if found < 0 {
		return channels
	}
	out := append([]llm.Channel(nil), channels...)
	out[found].Priority = maxPriority + 1
	return out
}

// Status 返回配置状态与工具清单（前端据此提示怎么开启）
func (s *Service) Status() map[string]any {
	settings, model := s.snapshot()

	s.mu.RLock()
	source := s.source
	s.mu.RUnlock()

	names := make([]string, 0, 16)
	for _, spec := range s.tools.Specs() {
		names = append(names, spec.Name)
	}
	status := map[string]any{
		"configured":      model != nil,
		"model":           settings.Model,
		"base_url":        settings.BaseURL,
		"runs_dir":        s.tools.RunsDir(),
		"tools":           names,
		"source":          source,
		"api_key_set":     strings.TrimSpace(settings.APIKey) != "",
		"max_steps":       settings.MaxSteps,
		"max_tool_calls":  settings.MaxToolCalls,
		"timeout_seconds": int(settings.Timeout / time.Second),
		"tips":            settings.Tips,
		// 小宠物台词由服务端下发，Web 与 CLI 用同一份
		"pet_lines": DefaultPetLines(),
		// 页面人设：后台放 ~/.go-stress/internal/pet-personas.json 就能改，前端只负责渲染
		"pet_personas": LoadPetPersonas(),
		// 作息时间同样下发，前端按点提醒吃饭下班
		"pet_clock": PetClockFromEnv(),
		// 用户随口记的提醒：到点由小宠物带特效弹出
		"pet_reminders": loadPetReminders(),
		// 多通道运行状态与 token 预算：设置页与用量面板展示
		"channels":            s.channelStats(),
		"active_channel_id":   settings.ActiveChannelID,
		"daily_token_limit":   settings.DailyTokenLimit,
		"monthly_token_limit": settings.MonthlyTokenLimit,
		"session_token_limit": settings.SessionTokenLimit,
	}
	if model == nil {
		status["hint"] = "点右上角「模型设置」填端点与密钥，或设置 GO_STRESS_LLM_BASE_URL、" +
			"GO_STRESS_LLM_API_KEY、GO_STRESS_LLM_MODEL 后重启 Master"
	}
	return status
}
