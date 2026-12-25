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
	"encoding/json"
	"fmt"
	"hash/fnv"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	llmx "github.com/kamalyes/go-llmx"
	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/assistant/agent"
	"github.com/kamalyes/go-stress/internal/assistant/knowledge"
	"github.com/kamalyes/go-stress/internal/assistant/llm"
	"github.com/kamalyes/go-stress/internal/assistant/memory"
	"github.com/kamalyes/go-stress/internal/assistant/resource"
	"github.com/kamalyes/go-stress/internal/assistant/session"
	"github.com/kamalyes/go-stress/internal/assistant/skill"
	"github.com/kamalyes/go-stress/internal/checkpoint"
	"github.com/kamalyes/go-stress/internal/infra/metrics"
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
	sessions *session.Store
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

// chatRequest 会话请求：前端每次带上完整历史
type chatRequest struct {
	Message  string `json:"message"`
	Messages []Turn `json:"messages"`
	// SessionID 会话 ID；为空时后端新建一个，便于前端首次提问就落盘
	SessionID string `json:"session_id"`
	// Skill 内置技能名（斜杠命令），选中后其规则追加进系统提示词
	Skill string `json:"skill"`
	// Role 显式点名的子 agent 角色：设置后本轮跳过主线模型，直接由该角色执行
	Role string `json:"role"`
	// Mode 会话操作：retry 重试上一条提问 / edit 编辑后重发（先回退旧问答）
	Mode string `json:"mode"`
}

type Turn struct {
	Role    string `json:"role"`
	Content string `json:"content"`
	// Images 图片附件：data URL（data:image/png;base64,...）或公网 URL，最多 4 张
	Images []string `json:"images,omitempty"`
}

const (
	// maxImagesPerTurn 单轮最多带几张图，避免一次请求过大
	maxImagesPerTurn = 4
	// maxImageURLLength 单张图片编码后的上限（约 8MB）
	maxImageURLLength = 8 << 20
)

// buildUserMessage 把提问正文与图片组装成多模态消息
func buildUserMessage(content string, images []string) llmx.Message {
	keptImages := sanitizeTurnImages(images)
	parts := make([]llmx.Part, 0, len(keptImages)+1)
	if strings.TrimSpace(content) != "" {
		parts = append(parts, llmx.TextPart{Text: content})
	}
	for _, image := range keptImages {
		parts = append(parts, llmx.ImagePart{URL: image})
	}
	if len(parts) == 0 {
		parts = append(parts, llmx.TextPart{Text: content})
	}
	return llmx.Message{Role: llmx.RoleUser, Content: parts}
}

// sanitizeTurnImages 过滤附件：只保留 http(s) 与 data:image/，限制数量与单张体积
//
// 模型侧不需要知道用户传了个不认识的东西，但请求体不能因此被撑爆
func sanitizeTurnImages(images []string) []string {
	out := make([]string, 0, len(images))
	for _, image := range images {
		if len(out) >= maxImagesPerTurn {
			break
		}
		trimmed := strings.TrimSpace(image)
		if trimmed == "" || len(trimmed) > maxImageURLLength {
			continue
		}
		if !strings.HasPrefix(trimmed, "http://") &&
			!strings.HasPrefix(trimmed, "https://") &&
			!strings.HasPrefix(trimmed, "data:image/") {
			continue
		}
		out = append(out, trimmed)
	}
	return out
}

// Event SSE 事件
type Event struct {
	Type      string   `json:"type"`
	Delta     string   `json:"delta,omitempty"`
	ID        string   `json:"id,omitempty"`
	Name      string   `json:"name,omitempty"`
	Arguments string   `json:"arguments,omitempty"`
	OK        *bool    `json:"ok,omitempty"`
	Content   string   `json:"content,omitempty"`
	Truncated bool     `json:"truncated,omitempty"`
	ElapsedMS int64    `json:"elapsed_ms,omitempty"`
	Answer    string   `json:"answer,omitempty"`
	Message   string   `json:"message,omitempty"`
	Model     string   `json:"model,omitempty"`
	Steps     int      `json:"steps,omitempty"`
	ToolCalls int      `json:"tool_calls,omitempty"`
	Usage     *Usage   `json:"usage,omitempty"`
	Tools     []string `json:"tools,omitempty"`
	// Tips 底部推荐词：随 meta 事件下发，改了服务端配置下一轮会话就更新
	Tips []string `json:"tips,omitempty"`
	// Difficulty 本轮任务难度：easy / normal / hard，前端据此决定要不要放全屏特效
	Difficulty string `json:"difficulty,omitempty"`
	// DifficultyScore 难度分数，方便排查阈值
	DifficultyScore int `json:"difficulty_score,omitempty"`
	// DifficultyReasons 命中的困难信号
	DifficultyReasons []string `json:"difficulty_reasons,omitempty"`
	// Direct 工具结果已作为答案直出，终端不必再显示「输出 N 行」的摘要
	Direct bool `json:"direct,omitempty"`
	// SessionID / SessionTitle 当前会话；新建或首轮自动定名时下发给前端刷侧边栏
	SessionID    string `json:"session_id,omitempty"`
	SessionTitle string `json:"session_title,omitempty"`
	// Skill 本轮启用的内置技能名，前端据此在顶部显示当前技能
	Skill string `json:"skill,omitempty"`
	// SkillAuto 技能是按提问自动命中的（不是用户手动选的），前端只提示、不常驻
	SkillAuto bool `json:"skill_auto,omitempty"`
	// Approval 授权卡片（type=approval / approval_result）
	Approval *ApprovalPrompt `json:"approval,omitempty"`
	// Scope 授权范围：session / always（仅 approval_result 携带）
	Scope string `json:"scope,omitempty"`
	// AgentID 子 agent 事件归属：前端据此把步骤挂到对应 task 卡片
	AgentID string `json:"agent_id,omitempty"`
	// Role 子 agent 角色名（type=agent_*）
	Role string `json:"role,omitempty"`
	// Kind 子 agent 步骤类型：model / tool
	Kind string `json:"kind,omitempty"`
	// Status 子 agent 步骤状态：start / end
	Status string `json:"status,omitempty"`
	// Step 子 agent 当前第几步模型决策
	Step int `json:"step,omitempty"`
	// Seq 子 agent 步骤序号，前端拿它当列表 key
	Seq int `json:"seq,omitempty"`
	// Detail 子 agent 步骤说明：任务描述、参数摘要或结论
	Detail string `json:"detail,omitempty"`
	// Question 本轮提问：重连恢复时前端据此重建用户消息
	Question string `json:"question,omitempty"`
	// Images 本轮提问带的图片附件，重连恢复时一并还原
	Images []string `json:"images,omitempty"`
	// Running 会话是否有正在执行的轮次（type=run_state / idle）
	Running *bool `json:"running,omitempty"`
	// Pet 宠物情绪指令（type=pet）：服务端按任务进度算好表情与台词，前端只负责演出
	Pet *PetCue `json:"pet,omitempty"`
	// Goal 目标闸门状态（type=goal）：压测工具返回后下发，前端展示达成情况
	// | [EN] goal gate verdict pushed after stress tools return
	Goal *session.Goal `json:"goal,omitempty"`
	// Context 上下文分层信息（type=context）：历史被压缩时下发，前端展示压缩状态
	// | [EN] context layering info pushed when older turns are compacted
	Context *ContextInfo `json:"context,omitempty"`
	// Heal 试跑失败自愈诊断与补丁（type=heal）：前端展示 diff 并等待用户确认
	// | [EN] self-healing diagnosis and patch pushed after a failed dry run
	Heal *HealView `json:"heal,omitempty"`
	// Sandbox 技能沙箱状态与越界提示（type=sandbox）：前端展示当前沙箱限制
	// | [EN] active skill sandbox status or violation pushed to the console
	Sandbox *skill.Sandbox `json:"sandbox,omitempty"`
}

// ContextInfo 上下文分层状态：索引、摘要与原文的划分
//
// [EN] Context layering state: index, summary and raw turns.
type ContextInfo struct {
	TotalTurns     int      `json:"total_turns"`
	RawTurns       int      `json:"raw_turns"`
	CompactedTurns int      `json:"compacted_turns"`
	Summarized     bool     `json:"summarized"`
	Index          []string `json:"index,omitempty"`
	Summary        string   `json:"summary,omitempty"`
}

// Usage token 用量
type Usage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
}

// HandleChat POST /api/v1/assistant/chat：SSE 流式会话
func (s *Service) HandleChat(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "只支持 POST"})
		return
	}
	if !s.Configured() {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{
			"error": "AI 助手未配置模型",
			"hint":  s.Status()["hint"],
		})
		return
	}
	// token 预算闸门：超限直接拒绝，避免长会话把额度打穿
	if err := s.checkBudget(); err != nil {
		writeJSON(w, http.StatusTooManyRequests, map[string]any{"error": err.Error()})
		return
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, maxRequestBody))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "读取请求体失败: " + err.Error()})
		return
	}
	var req chatRequest
	if err := json.Unmarshal(body, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请求体解析失败: " + err.Error()})
		return
	}
	turns := normalizeTurns(req)
	if len(turns) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "消息为空"})
		return
	}

	// 历史以服务端为准：前端只送最后一条提问，避免信任客户端拼出来的上下文
	sess, turns, created := s.prepareSession(req.SessionID, turns, req.Mode)

	// 运行与连接解耦：刷新页面、断线都不再中断这一轮，重连后从缓冲继续
	run := s.beginRun(r.Context(), sess, req, turns, created)
	if run == nil {
		writeJSON(w, http.StatusConflict, map[string]any{
			"error": "这个会话上一轮还在执行，等它结束或先点停止",
		})
		return
	}

	stream, ok := newSSEWriter(w)
	if !ok {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "当前连接不支持流式输出"})
		return
	}
	stopPing := startSSEPing(stream)
	defer stopPing()
	// 只把已缓冲事件与后续增量转发给这条连接；连接断开不影响后台运行
	s.pipeRun(r.Context(), run, stream.sendEvent)
}

// startSSEPing 启动心跳；返回的函数用于收尾，避免压测期间连接被中间层掐断
func startSSEPing(stream *sseWriter) func() {
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		ticker := time.NewTicker(heartbeatInterval)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				stream.ping()
			}
		}
	}()
	return func() {
		close(stop)
		wg.Wait()
	}
}

// RunSession 运行一轮会话（不带技能），终端 chat 走这条
func (s *Service) RunSession(ctx context.Context, turns []Turn, emit func(Event)) error {
	return s.runSession(ctx, turns, "", emit)
}

// RunSessionWithSkill 带内置技能运行：技能规则会追加进系统提示词
func (s *Service) RunSessionWithSkill(ctx context.Context, turns []Turn, skillName string, emit func(Event)) error {
	return s.runSession(ctx, turns, skillName, emit)
}

func (s *Service) runSession(ctx context.Context, turns []Turn, skillName string, emit func(Event)) error {
	settings, model := s.snapshot()
	if model == nil {
		return fmt.Errorf("模型未配置")
	}
	// 工具执行时可能需要人工授权，把本轮 emit 带进 context
	ctx = withEmit(ctx, emit)
	// 用户原话进 context：审批前的可执行门禁据此判断「用户是否明确要求 push / 强推 / 删 CI」
	ctx = withUserRequest(ctx, lastUserInput(turns))

	prompt := buildSystemPromptForLanguage(s.toolNames(), s.tools.RunsDir(), s.now(), s.clusterContext(ctx), settings.Language)
	// 内置门禁默认生效：把通用约束固化进每轮提示词
	prompt += "\n\n" + gateBlock() + "\n"
	// 用户没指定技能时按提问自动选一个：省掉「先 /技能 再提问」这一步
	if strings.TrimSpace(skillName) == "" {
		if matched, ok := s.skills.Match(lastUserInput(turns)); ok {
			skillName = matched.Name
			emit(Event{Type: "meta", Skill: matched.Name, SkillAuto: true})
		}
	}
	// 技能规则按需注入：只有选中时才占 token；声明了沙箱的技能同时进入沙箱上下文
	if sk, ok := s.skills.Find(skillName); ok {
		ctx = skill.WithActive(ctx, sk)
		if block := sk.PromptBlock(); block != "" {
			prompt += "\n\n" + block + "\n"
		}
		if sk.Sandbox != nil {
			emit(Event{Type: "sandbox", Skill: sk.Name, Sandbox: sk.Sandbox})
		}
	}
	// 长期记忆按相关性召回；检索失败就当作没有记忆，不阻塞对话
	if block := s.recallBlock(ctx, recallQuery(turns)); block != "" {
		prompt += "\n\n" + block + "\n"
	}
	// 知识库按相关性召回：团队文档优先于模型臆测，回答里要求标注来源
	if block := s.knowledgeBlock(ctx, recallQuery(turns)); block != "" {
		prompt += "\n\n" + block + "\n"
	}
	// 资源库按相关性召回：模板、样例与排查清单直接可用，引用时标注 [资源:路径]
	if block := s.resourceBlock(recallQuery(turns)); block != "" {
		prompt += "\n\n" + block + "\n"
	}
	// 未完成任务检查点：新会话自动续接上次进度
	if block := s.checkpointBlock(ctx); block != "" {
		prompt += "\n\n" + block + "\n"
	}

	// 只读意图直出：命中规则就跳过「模型选工具」这一步，
	// 先给确定结果，再决定要不要模型补一句结论
	if settings.DirectRoute {
		if route, ok := matchDirectRoute(lastUserInput(turns)); ok {
			return s.runDirect(ctx, settings, model, prompt, turns, route, emit)
		}
	}

	messages, err := s.buildMessages(ctx, settings, model, prompt, turns)
	if err != nil {
		return err
	}
	// 历史被压缩时下发分层状态：前端据此展示「摘要 + 原文」的上下文占用
	if info := s.contextInfo(ctx, turns); info.CompactedTurns > 0 {
		emit(Event{Type: "context", Context: &info})
	}

	defs := make([]llmx.ToolDef, 0, 24)
	// 工具路由裁剪：按当前意图与技能选择子集，工具不多时保持全量
	specs := s.tools.Specs()
	allNames := make([]string, 0, len(specs))
	for _, spec := range specs {
		allNames = append(allNames, spec.Name)
	}
	var skillTools []string
	if active, ok := skill.ActiveFromContext(ctx); ok {
		skillTools = active.Tools
	}
	selected := s.toolRouter.Select(allNames, lastUserInput(turns), skillTools, toolSubsetLimit)
	selectedSet := make(map[string]bool, len(selected))
	for _, name := range selected {
		selectedSet[name] = true
	}
	for _, spec := range specs {
		if !selectedSet[spec.Name] {
			continue
		}
		defs = append(defs, llmx.ToolDef{
			Name:        spec.Name,
			Description: spec.Description,
			Parameters:  spec.InputSchema,
		})
	}
	// 子 agent：模型可用 task 把独立子任务派出去，避免主线被细节拖长
	if s.agents != nil {
		defs = append(defs, s.taskToolDef())
	}

	var totalUsage Usage
	totalCalls := 0
	steps := settings.MaxSteps
	if steps <= 0 {
		steps = 8
	}

	stepStarted := time.Now()
	for step := 0; step < steps; step++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		// 轮数放宽后要防呆：总时长兜底，避免一轮会话无限试探
		if time.Since(stepStarted) > maxSessionDuration {
			emit(Event{Type: "error", Message: "本轮会话超过 15 分钟，已停止；可以继续追问或缩小范围"})
			return nil
		}

		// 中途插话：用户在这一轮跑着时补的要求，下一步之前并进上下文
		for _, text := range steerFromContext(ctx) {
			messages = append(messages, buildUserMessage(text, nil))
			emit(Event{Type: "steer", Message: text})
		}

		modelStarted := time.Now()
		resp, err := model.StreamGenerateContent(ctx, messages, func(chunk *llmx.Chunk) error {
			if chunk.Content != "" {
				emit(Event{Type: "text", Delta: chunk.Content})
			}
			if chunk.Reasoning != "" {
				emit(Event{Type: "reasoning", Delta: chunk.Reasoning})
			}
			return nil
		}, llmx.WithTools(defs...), llmx.WithTemperature(0.3), llmx.WithTimeout(settings.Timeout))
		observeModelCall(settings, modelStarted, resp, err)
		if err != nil {
			return err
		}
		if len(resp.Choices) == 0 {
			return fmt.Errorf("模型没有返回内容")
		}

		choice := resp.Choices[0]
		totalUsage.PromptTokens += resp.Usage.PromptTokens
		totalUsage.CompletionTokens += resp.Usage.CompletionTokens
		totalUsage.TotalTokens += resp.Usage.TotalTokens
		// 单轮预算：超过上限立刻收口，不再继续下一轮工具调用
		if settings.SessionTokenLimit > 0 && totalUsage.TotalTokens > settings.SessionTokenLimit {
			emit(Event{Type: "error", Message: fmt.Sprintf(
				"本轮 token 用量超过上限（%d/%d），已停止", totalUsage.TotalTokens, settings.SessionTokenLimit)})
			emit(Event{Type: "done", Answer: choice.Text(), Model: settings.Model,
				Steps: step + 1, ToolCalls: totalCalls, Usage: &totalUsage})
			return nil
		}
		messages = append(messages, llmx.Message{Role: llmx.RoleAssistant, Content: choice.Content})

		calls := choice.ToolCalls()
		if len(calls) == 0 {
			usage := totalUsage
			emit(Event{
				Type:      "done",
				Answer:    choice.Text(),
				Model:     settings.Model,
				Steps:     step + 1,
				ToolCalls: totalCalls,
				Usage:     &usage,
			})
			return nil
		}

		// 一轮里的工具调用：多个 task 并发跑（子 agent 本就是为并行准备的），其余保持串行
		prepared := make([]pendingCall, 0, len(calls))
		for _, call := range calls {
			if settings.MaxToolCalls > 0 && totalCalls >= settings.MaxToolCalls {
				// 本轮模型发起的调用都要有结果，否则下一次请求的消息序列不合法
				for _, pending := range calls {
					messages = append(messages, llmx.ToolResult(pending.ID, "未执行：本轮工具调用次数已达上限"))
				}
				return s.concludeWithoutTools(ctx, model, settings, messages, emit, step+1, totalCalls, &totalUsage,
					fmt.Sprintf("工具调用已达 %d 次上限（GO_STRESS_LLM_MAX_TOOL_CALLS 可调）", settings.MaxToolCalls))
			}
			totalCalls++

			id := call.ID
			if id == "" {
				id = fmt.Sprintf("call_%d", s.toolSeq.Add(1))
			}
			arguments := strings.TrimSpace(call.Arguments)
			if arguments == "" {
				arguments = "{}"
			}
			prepared = append(prepared, pendingCall{id: id, name: call.Name, arguments: arguments})
		}

		if parallelTasks(prepared) {
			results := make([]toolCallResult, len(prepared))
			var wg sync.WaitGroup
			var emitMu sync.Mutex
			guarded := func(event Event) {
				emitMu.Lock()
				defer emitMu.Unlock()
				emit(event)
			}
			for index, item := range prepared {
				wg.Add(1)
				go func(index int, item pendingCall) {
					defer wg.Done()
					guarded(Event{Type: "tool_start", ID: item.id, Name: item.name, Arguments: item.arguments})
					started := time.Now()
					content, isErr, callErr := s.callTool(ctx, item.id, item.name, item.arguments)
					results[index] = s.collectToolResult(item.id, item.name, content, isErr, callErr,
						time.Since(started).Milliseconds())
					guarded(results[index].event)
				}(index, item)
			}
			wg.Wait()
			// 回填给模型时按模型给出的调用顺序排，避免结果与 tool_call_id 错位
			for _, result := range results {
				messages = append(messages, result.message)
			}
			continue
		}

		for _, item := range prepared {
			emit(Event{Type: "tool_start", ID: item.id, Name: item.name, Arguments: item.arguments})
			started := time.Now()
			content, isErr, callErr := s.callTool(ctx, item.id, item.name, item.arguments)
			result := s.collectToolResult(item.id, item.name, content, isErr, callErr,
				time.Since(started).Milliseconds())
			emit(result.event)
			messages = append(messages, result.message)
		}
	}

	return s.concludeWithoutTools(ctx, model, settings, messages, emit, steps, totalCalls, &totalUsage,
		fmt.Sprintf("工具循环已达 %d 轮上限", steps))
}

// concludeTimeout 预算用完后收尾回答的超时：只是总结已有信息，不该比一轮正常回答更久
const concludeTimeout = 90 * time.Second

// concludeWithoutTools 工具预算用完时让模型不带工具再答一轮
//
// 以前只发一条「达到上限」的错误，用户看到的是查了一堆资料却没有结论；
// 现在明确告诉模型不能再调工具，基于已拿到的信息给结论，信息不全就说清缺什么、下一步做什么
func (s *Service) concludeWithoutTools(ctx context.Context, model llmx.Model, settings Settings, messages []llmx.Message,
	emit func(Event), steps, toolCalls int, usage *Usage, reason string) error {
	emit(Event{Type: "meta", Message: reason + "，基于已获得的信息直接给出结论"})
	messages = append(messages, llmx.User("（系统提示）"+reason+"：不要再调用任何工具，"+
		"直接基于上面已经获得的信息回答用户；信息不全时说明还缺什么、建议的下一步是什么。"))
	timeout := settings.Timeout
	if timeout <= 0 || timeout > concludeTimeout {
		timeout = concludeTimeout
	}
	resp, err := model.StreamGenerateContent(ctx, messages, func(chunk *llmx.Chunk) error {
		if chunk.Content != "" {
			emit(Event{Type: "text", Delta: chunk.Content})
		}
		return nil
	}, llmx.WithTemperature(0.3), llmx.WithTimeout(timeout))
	if err != nil {
		emit(Event{Type: "error", Message: reason + "，收尾回答失败：" + err.Error()})
		return nil
	}
	answer := ""
	if resp != nil {
		usage.PromptTokens += resp.Usage.PromptTokens
		usage.CompletionTokens += resp.Usage.CompletionTokens
		usage.TotalTokens += resp.Usage.TotalTokens
		if len(resp.Choices) > 0 {
			answer = resp.Choices[0].Text()
		}
	}
	final := *usage
	emit(Event{Type: "done", Answer: answer, Model: settings.Model, Steps: steps + 1, ToolCalls: toolCalls, Usage: &final})
	return nil
}

// pendingCall 本轮待执行的一条工具调用：ID 在派发前就定好，并发时也不会串号
type pendingCall struct {
	id        string
	name      string
	arguments string
}

// toolCallResult 一条工具调用的两种表示：推给前端的事件与回填给模型的消息
type toolCallResult struct {
	event   Event
	message llmx.Message
}

// parallelTasks 只有整轮都是 task 时才并发：其他工具可能互相影响（改文件、跑命令）
func parallelTasks(calls []pendingCall) bool {
	if len(calls) < 2 {
		return false
	}
	for _, call := range calls {
		if call.name != taskToolName {
			return false
		}
	}
	return true
}

// collectToolResult 统一做空输出兜底与两档截断，串行/并发两条路径共用
func (s *Service) collectToolResult(
	id, name, content string,
	isErr bool,
	callErr error,
	elapsed int64,
) toolCallResult {
	ok := !isErr && callErr == nil
	if callErr != nil {
		content = callErr.Error()
	}
	if strings.TrimSpace(content) == "" {
		content = "（无输出）"
	}

	// 记录工具调用结果，供路由权重与工具裁剪使用
	s.toolRouter.Record(name, ok, elapsed)
	var metricErr error
	if callErr != nil {
		metricErr = callErr
	} else if isErr {
		metricErr = fmt.Errorf("工具返回错误")
	}
	metrics.DefaultRegistry().RecordToolCall(name, time.Duration(elapsed)*time.Millisecond, metricErr)
	forClient, clientTruncated := truncateRunes(content, maxToolOutputForClient)
	forModel, modelTruncated := truncateRunes(content, maxToolOutputForModel)
	if modelTruncated {
		forModel += "\n（结果过长已截断；完整内容已展示给用户）"
	}
	return toolCallResult{
		event: Event{
			Type:      "tool_end",
			ID:        id,
			Name:      name,
			OK:        &ok,
			Content:   forClient,
			Truncated: clientTruncated,
			ElapsedMS: elapsed,
		},
		message: llmx.ToolResult(id, forModel),
	}
}

// buildMessages 组装发给模型的消息：历史过长时把更早的轮次压成摘要
//
// 上下文按三层装配：Index（索引）→ Summary（摘要）→ Raw（最近原文）；
// 只保留最近 keepRecentTurns 条原文，其余交给 summarize；
// 摘要失败就退化成一句「已省略」，而不是让整个会话失败
func (s *Service) buildMessages(ctx context.Context, settings Settings, model llm.ChatModel, prompt string, turns []Turn) ([]llmx.Message, error) {
	messages := make([]llmx.Message, 0, len(turns)+3)
	messages = append(messages, llmx.System(prompt))
	if referenced := s.referencedSessionBlock(turns); referenced != "" {
		messages = append(messages, llmx.System(referenced))
	}
	// 索引层：把用户意图压成短列表，压缩后仍能看清「这轮对话在做什么」
	if index := buildContextIndex(turns); len(index) > 0 {
		messages = append(messages, llmx.System("【会话索引】\n- "+strings.Join(index, "\n- ")))
	}

	start := 0
	if len(turns) > keepRecentTurns {
		start = len(turns) - keepRecentTurns
		// 上下文即将压缩：先把当前进度落成检查点，后续会话或断线后可续接
		s.saveCompactionCheckpoint(ctx, turns[:start])
		summary := s.summarize(ctx, settings, model, turns[:start])
		if summary == "" {
			summary = s.persistedSummary(ctx, turns[:start])
		}
		if summary != "" {
			messages = append(messages, llmx.System("【更早的对话摘要】\n"+summary))
		} else {
			messages = append(messages, llmx.System(fmt.Sprintf("【更早的 %d 条对话因篇幅已省略】", start)))
		}
	}

	for _, turn := range turns[start:] {
		if turn.Role == string(llmx.RoleAssistant) {
			messages = append(messages, llmx.Assistant(turn.Content))
			continue
		}
		messages = append(messages, buildUserMessage(turn.Content, turn.Images))
	}
	return messages, nil
}

// buildContextIndex 从历史里抽取用户意图索引（最多 8 条、每条 60 字）
//
// 索引只描述「问过什么」，不复述答案：它用于压缩后快速定位上下文，
// 细节仍然由摘要与原文承担
//
// [EN] Extracts a short user-intent index (max 8 lines) used after compaction.
func buildContextIndex(turns []Turn) []string {
	const maxLines = 8
	const maxRunes = 60
	index := make([]string, 0, maxLines)
	for _, turn := range turns {
		if turn.Role == string(llmx.RoleAssistant) {
			continue
		}
		text := strings.TrimSpace(strings.ReplaceAll(turn.Content, "\n", " "))
		if text == "" {
			continue
		}
		text, _ = truncateRunes(text, maxRunes)
		index = append(index, text)
		if len(index) >= maxLines {
			break
		}
	}
	return index
}

// contextInfo 汇总当前上下文分层状态，供 SSE 下发
//
// [EN] Summarizes the current context layering for SSE events.
func (s *Service) contextInfo(ctx context.Context, turns []Turn) ContextInfo {
	info := ContextInfo{TotalTurns: len(turns), RawTurns: len(turns)}
	info.Index = buildContextIndex(turns)
	if len(turns) > keepRecentTurns {
		info.CompactedTurns = len(turns) - keepRecentTurns
		info.RawTurns = keepRecentTurns
		if id := sessionIDFromContext(ctx); id != "" {
			if summary := s.sessions.GetSummary(id); summary != nil && summary.Text != "" {
				info.Summarized = true
				info.Summary = summary.Text
				if len(summary.Index) > 0 {
					info.Index = summary.Index
				}
			}
		}
	}
	return info
}

// persistedSummary 读取落盘摘要：模型临时不可用时仍能续接上下文
//
// [EN] Falls back to the persisted summary when the model cannot summarize right now.
func (s *Service) persistedSummary(ctx context.Context, older []Turn) string {
	id := sessionIDFromContext(ctx)
	if id == "" {
		return ""
	}
	summary := s.sessions.GetSummary(id)
	if summary == nil || summary.Text == "" {
		return ""
	}
	if summary.Key != "" && summary.Key != summaryKey(older) {
		return ""
	}
	return summary.Text
}

// sessionRefPattern 输入中的会话引用：@session:<会话 ID>
var sessionRefPattern = regexp.MustCompile(`@session:([0-9a-fA-F]{6,64})`)

// referencedSessionBlock 把 @session 引用的历史会话拼成一段上下文
//
// 只取最近 20 轮、每轮截断：引用会话是为了「接着上次的结论说」，
// 不需要把整段历史原样塞进这一轮的请求
func (s *Service) referencedSessionBlock(turns []Turn) string {
	if s.sessions == nil || len(turns) == 0 {
		return ""
	}
	matches := sessionRefPattern.FindAllStringSubmatch(lastUserTurn(turns).Content, -1)
	if len(matches) == 0 {
		return ""
	}

	var builder strings.Builder
	seen := make(map[string]bool)
	for _, match := range matches {
		id := match[1]
		if seen[id] {
			continue
		}
		seen[id] = true
		sess, err := s.sessions.Get(id)
		if err != nil {
			continue
		}
		fmt.Fprintf(&builder, "【引用会话 %s】%s\n", sess.ID, sess.Title)
		start := 0
		if len(sess.Turns) > 20 {
			start = len(sess.Turns) - 20
		}
		for _, turn := range sess.Turns[start:] {
			role := "用户"
			if turn.Role == "assistant" {
				role = "助手"
			}
			content, _ := truncateRunes(turn.Content, 400)
			fmt.Fprintf(&builder, "%s：%s\n", role, content)
		}
		builder.WriteString("\n")
	}
	return strings.TrimSpace(builder.String())
}

// 缓存很关键：长会话里每一轮都会带上同一段历史，不缓存就变成
// 每轮额外一次模型调用，延迟和成本都翻倍
func (s *Service) summarize(ctx context.Context, settings Settings, model llm.ChatModel, turns []Turn) string {
	if len(turns) == 0 {
		return ""
	}

	key := summaryKey(turns)
	s.summaryMu.Lock()
	if key == s.summaryKey && s.summaryText != "" {
		cached := s.summaryText
		s.summaryMu.Unlock()
		return cached
	}
	s.summaryMu.Unlock()
	// 落盘摘要指纹一致时直接复用：重启后不必重新调模型压缩同一段历史
	if id := sessionIDFromContext(ctx); id != "" {
		if persisted := s.sessions.GetSummary(id); persisted != nil && persisted.Key == key && persisted.Text != "" {
			s.summaryMu.Lock()
			s.summaryKey, s.summaryText = key, persisted.Text
			s.summaryMu.Unlock()
			return persisted.Text
		}
	}

	var transcript strings.Builder
	for _, turn := range turns {
		role := "用户"
		if turn.Role == string(llmx.RoleAssistant) {
			role = "助手"
		}
		content, _ := truncateRunes(turn.Content, 800)
		fmt.Fprintf(&transcript, "%s：%s\n", role, content)
	}

	timeout := settings.Timeout
	if timeout <= 0 || timeout > 30*time.Second {
		timeout = 30 * time.Second
	}
	modelStarted := time.Now()
	resp, err := model.StreamGenerateContent(ctx,
		[]llmx.Message{
			llmx.System("把下面的对话压缩成不超过 200 字的中文摘要，保留目标、约束、已确认的结论和未完成事项只输出摘要正文，不要客套话"),
			llmx.User(transcript.String()),
		},
		func(*llmx.Chunk) error { return nil },
		llmx.WithTemperature(0),
		llmx.WithTimeout(timeout),
	)
	observeModelCall(settings, modelStarted, resp, err)
	if err != nil || resp == nil || len(resp.Choices) == 0 {
		return ""
	}
	summary, _ := truncateRunes(strings.TrimSpace(resp.Choices[0].Text()), maxSummaryRunes)
	if summary == "" {
		return ""
	}

	s.summaryMu.Lock()
	s.summaryKey, s.summaryText = key, summary
	s.summaryMu.Unlock()
	// 摘要层落盘：刷新或重启后仍能按同一指纹复用
	if id := sessionIDFromContext(ctx); id != "" {
		if err := s.sessions.SetSummary(id, &session.ContextSummary{
			Key:          key,
			Text:         summary,
			Index:        buildContextIndex(turns),
			CoveredTurns: len(turns),
			UpdatedAt:    s.now(),
		}); err != nil {
			s.log.WarnKV("写入上下文摘要失败", "session_id", id, "error", err)
		}
	}
	return summary
}

// summaryKey 用历史内容算指纹，内容没变就不重新摘要
func summaryKey(turns []Turn) string {
	hash := fnv.New64a()
	for _, turn := range turns {
		_, _ = hash.Write([]byte(turn.Role))
		_, _ = hash.Write([]byte{0})
		_, _ = hash.Write([]byte(turn.Content))
		_, _ = hash.Write([]byte{0})
	}
	return strconv.FormatUint(hash.Sum64(), 16)
}

// lastUserInput 取最后一条用户输入，供路由匹配
func lastUserInput(turns []Turn) string {
	for index := len(turns) - 1; index >= 0; index-- {
		if turns[index].Role != string(llmx.RoleAssistant) {
			return turns[index].Content
		}
	}
	return ""
}

// runDirect 直出路径：执行工具 → 原样展示结果 → 可选让模型补结论
func (s *Service) runDirect(ctx context.Context, settings Settings, model llm.ChatModel, prompt string, turns []Turn, route Route, emit func(Event)) error {
	arguments := route.Arguments
	if strings.TrimSpace(arguments) == "" {
		arguments = "{}"
	}
	id := "direct_" + route.Tool
	emit(Event{Type: "tool_start", ID: id, Name: route.Tool, Arguments: arguments})

	started := time.Now()
	content, isErr, callErr := s.callTool(ctx, id, route.Tool, arguments)
	elapsed := time.Since(started).Milliseconds()

	ok := !isErr && callErr == nil
	if callErr != nil {
		content = callErr.Error()
	}
	if strings.TrimSpace(content) == "" {
		content = "（无输出）"
	}

	forClient, clientTruncated := truncateRunes(content, maxToolOutputForClient)
	emit(Event{
		Type: "tool_end", ID: id, Name: route.Tool, OK: &ok,
		Content: forClient, Truncated: clientTruncated,
		ElapsedMS: elapsed, Direct: true,
	})

	// 直出：工具结果本身就是答案，先完整给出来
	// 身份类工具返回的是结构化信息，直接贴 JSON 很难读，这里换成排版好的说明
	direct := formatDirectContent(content)
	if route.Tool == "stress_about" {
		direct = formatAboutContent(content)
	}

	streamDirectText(ctx, direct, emit)

	if !settings.DirectSummary {
		// Direct=true：这一轮没走模型，前端据此把消耗显示成 0，而不是留空白
		emit(Event{Type: "done", Answer: content, Steps: 1, ToolCalls: 1, Direct: true})
		return nil
	}

	messages, err := s.buildMessages(ctx, settings, model, prompt, turns)
	if err != nil {
		emit(Event{Type: "error", Message: "补充结论失败：" + err.Error()})
		emit(Event{Type: "done", Answer: content, Model: settings.Model, Steps: 1, ToolCalls: 1})
		return nil
	}
	// 结果放进用户消息，并明确禁止再调工具：这一轮只是让模型「读结果说话」
	messages = append(messages, llmx.User(fmt.Sprintf(
		"我已经直接调用了工具 %s，结果如下：\n\n%s\n\n请基于以上结果用中文给出结论和下一步建议，3-5 句；"+
			"不要重复原始数据，不要再调用工具", route.Tool, truncateRunesText(content, maxToolOutputForModel))))

	var usage Usage
	modelStarted := time.Now()
	resp, err := model.StreamGenerateContent(ctx, messages, func(chunk *llmx.Chunk) error {
		if chunk.Content != "" {
			emit(Event{Type: "text", Delta: chunk.Content})
		}
		return nil
	}, llmx.WithTemperature(0.3), llmx.WithTimeout(settings.Timeout))
	observeModelCall(settings, modelStarted, resp, err)
	if err != nil {
		emit(Event{Type: "error", Message: "补充结论失败：" + err.Error()})
		emit(Event{Type: "done", Answer: content, Model: settings.Model, Steps: 1, ToolCalls: 1})
		return nil
	}
	usage.PromptTokens = resp.Usage.PromptTokens
	usage.CompletionTokens = resp.Usage.CompletionTokens
	usage.TotalTokens = resp.Usage.TotalTokens

	answer := content
	if len(resp.Choices) > 0 {
		if text := strings.TrimSpace(resp.Choices[0].Text()); text != "" {
			answer = text
		}
	}
	emit(Event{Type: "done", Answer: answer, Model: settings.Model, Steps: 1, ToolCalls: 1, Usage: &usage})
	return nil
}

// splitRunes 按字符数切块，避免一次性 emit 巨量文本
func splitRunes(text string, size int) []string {
	if size <= 0 || text == "" {
		return []string{text}
	}
	runes := []rune(text)
	chunks := make([]string, 0, len(runes)/size+1)
	for start := 0; start < len(runes); start += size {
		end := start + size
		if end > len(runes) {
			end = len(runes)
		}
		chunks = append(chunks, string(runes[start:end]))
	}
	return chunks
}

func (s *Service) toolNames() []string {
	specs := s.tools.Specs()
	names := make([]string, 0, len(specs))
	for _, spec := range specs {
		names = append(names, spec.Name)
	}
	return names
}

// normalizeTurns 过滤历史消息并做长度裁剪
func normalizeTurns(req chatRequest) []Turn {
	turns := req.Messages
	if len(turns) == 0 && strings.TrimSpace(req.Message) != "" {
		turns = []Turn{{Role: "user", Content: req.Message}}
	}

	out := make([]Turn, 0, len(turns))
	for _, turn := range turns {
		content := strings.TrimSpace(turn.Content)
		images := sanitizeTurnImages(turn.Images)
		if content == "" && len(images) == 0 {
			continue
		}
		role := "user"
		if turn.Role == "assistant" {
			role = "assistant"
		}
		content, _ = truncateRunes(content, maxTurnRunes)
		if role == "assistant" {
			// 助手回复不带附件，避免前端回传脏数据
			images = nil
		}
		out = append(out, Turn{Role: role, Content: content, Images: images})
	}

	// 最后一条必须是用户输入，否则模型没有可回答的问题
	for len(out) > 0 && out[len(out)-1].Role != "user" {
		out = out[:len(out)-1]
	}
	if len(out) > maxHistoryTurns {
		out = out[len(out)-maxHistoryTurns:]
	}
	return out
}

func truncateRunes(text string, max int) (string, bool) {
	runes := []rune(text)
	if len(runes) <= max {
		return text, false
	}
	return string(runes[:max]) + "\n…", true
}

const (
	// maxSavedTools 单轮最多落盘多少条工具记录；够回看一整轮，又不至于失控
	maxSavedTools = 30
	// maxSavedArgsRunes 工具入参落盘上限
	maxSavedArgsRunes = 600
	// maxSavedPlanArgsRunes task_plan 入参必须完整落盘：会话回看要解析背景/前置/步骤，截断会破坏 JSON
	maxSavedPlanArgsRunes = 16000
	// maxSavedToolRunes 工具结果落盘上限
	maxSavedToolRunes = 1200
)

// collectToolRecord 把工具事件收进可落盘的记录
//
// 只在 tool_end 落一条：tool_start 先把入参记在 pending 里，
// 这样即使中途没有结束事件，也不会出现只有名字没有结果的半条记录
func collectToolRecord(records *[]session.ToolRecord, pending map[string]string, event Event) {
	switch event.Type {
	case "tool_start":
		key := event.ID
		if key == "" {
			key = event.Name
		}
		pending[key] = event.Arguments
	case "tool_end":
		if len(*records) >= maxSavedTools {
			return
		}
		key := event.ID
		if key == "" {
			key = event.Name
		}
		argsLimit := maxSavedArgsRunes
		if event.Name == "task_plan" {
			argsLimit = maxSavedPlanArgsRunes
		}
		args, _ := truncateRunes(pending[key], argsLimit)
		content, cut := truncateRunes(event.Content, maxSavedToolRunes)
		// 没带 ok 视为失败：宁可让人点开确认，也不要假装成功
		ok := event.OK != nil && *event.OK
		*records = append(*records, session.ToolRecord{
			ID:        event.ID,
			Name:      event.Name,
			Arguments: args,
			OK:        ok,
			Content:   content,
			Truncated: event.Truncated || cut,
			ElapsedMS: event.ElapsedMS,
		})
		delete(pending, key)
	}
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

// sseWriter 串行化 SSE 写出的封装（业务协程与心跳协程都会写）
type sseWriter struct {
	w  http.ResponseWriter
	f  http.Flusher
	mu sync.Mutex
}

func newSSEWriter(w http.ResponseWriter) (*sseWriter, bool) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		return nil, false
	}
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	// 关闭 Nginx/网关的响应缓冲，否则流会攒到最后一次性下发
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()
	return &sseWriter{w: w, f: flusher}, true
}

func (s *sseWriter) sendEvent(event string, payload Event) {
	s.send(event, payload)
}

func (s *sseWriter) send(event string, payload any) {
	data, err := json.Marshal(payload)
	if err != nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	fmt.Fprintf(s.w, "event: %s\ndata: %s\n\n", event, data)
	s.f.Flush()
}

func (s *sseWriter) ping() {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, _ = io.WriteString(s.w, ": ping\n\n")
	s.f.Flush()
}
