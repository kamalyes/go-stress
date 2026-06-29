/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 00:16:22
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 03:00:17
 * @FilePath: \go-stress\assistant\memory\store.go
 * @Description: 长期记忆：JSON 落盘 + 向量/关键词混合召回
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package memory

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// dirName 记忆目录名，与 llm.json 同放在 ~/.go-stress/ 下
	dirName = "memory"
	// fileName 记忆元数据文件：纯文本可直接编辑
	fileName = "memories.json"
	// vectorFileName 向量单独落盘：命中计数刷新时不必重写整份向量
	// vectorFileName keeps vectors apart so hit-counter flushes stay cheap
	vectorFileName = "vectors.json"
	// maxMemories 记忆总量上限，超出后淘汰命中次数最低且最旧的
	maxMemories = 2000
	// maxTextRunes 单条记忆长度上限
	maxTextRunes = 600

	// minKeywordScore 关键词召回的最低加权覆盖率：低于它视为噪音，不拼进提示词
	// minKeywordScore is the lowest IDF-weighted token coverage accepted as a keyword hit
	minKeywordScore = 0.2
	// minVectorScore 向量召回的最低余弦相似度
	// minVectorScore is the lowest cosine similarity accepted as a vector hit
	minVectorScore = 0.3

	// nearDuplicateScore 近似重复的 Jaccard 阈值：同一事实换种说法只留一条
	nearDuplicateScore = 0.9
	// nearDuplicateMinTokens 参与近似去重的最少分词数，过短的句子不合并
	nearDuplicateMinTokens = 3

	// evictGrace 新写入记忆的保护期：保护期内不因命中次数为 0 被淘汰
	evictGrace = 24 * time.Hour

	// hitsFlushDelay 命中计数的延迟落盘窗口：召回在对话主链路上，不能被写盘拖住
	hitsFlushDelay = 2 * time.Second
)

// Kind 记忆类别：事实 / 偏好 / 结论
type Kind string

const (
	KindFact       Kind = "fact"
	KindPreference Kind = "preference"
	KindConclusion Kind = "conclusion"
	// KindExperience 可复用经验：跑通的做法、参数与排查路径
	KindExperience Kind = "experience"
	// KindReflection 反思：失败原因、未达标教训与下次改进
	KindReflection Kind = "reflection"
)

// Scope 记忆作用域：全局 / 项目 / 环境 / 会话
type Scope string

const (
	// ScopeGlobal 跨项目通用约定
	ScopeGlobal Scope = "global"
	// ScopeProject 只对当前项目/仓库有效
	ScopeProject Scope = "project"
	// ScopeEnv 只对某个环境有效（local-100 / 预发 / 生产）
	ScopeEnv Scope = "env"
	// ScopeSession 只在某个会话里有效
	ScopeSession Scope = "session"
)

// Status 记忆状态：生效 / 待确认 / 已替代 / 已过期
type Status string

const (
	StatusActive     Status = "active"
	StatusPending    Status = "pending"
	StatusSuperseded Status = "superseded"
	StatusExpired    Status = "expired"
)

// Memory 一条长期记忆
type Memory struct {
	ID     string `json:"id"`
	Kind   Kind   `json:"kind"`
	Text   string `json:"text"`
	Scope  Scope  `json:"scope,omitempty"`
	Source string `json:"source,omitempty"`
	Hits   int    `json:"hits"`
	// Trigger 召回触发条件：用户提到的场景/关键词，命中时优先注入
	Trigger string `json:"trigger,omitempty"`
	// Rule 可执行规则：一句话告诉助手「该怎么做 / 不该怎么做」
	Rule string `json:"rule,omitempty"`
	// Evidence 验证证据：命令、结果或链接，证明这条规则真的被验证过
	Evidence string `json:"evidence,omitempty"`
	// Verified 是否经过真实验证：未验证的规则不作为硬约束
	Verified bool `json:"verified,omitempty"`
	// ExpiresAt 过期时间：nil 表示长期有效
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	// Status 状态：active 参与召回，其它状态只做审计展示
	Status Status `json:"status,omitempty"`

	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`

	// Vector 检索用向量：只走内存与 vectors.json，不参与接口序列化
	// Vector is only used for recall and never serialized to API responses
	Vector []float32 `json:"-"`
	// tokens 分词缓存：避免每次召回重复分词，不落盘也不下发
	tokens map[string]struct{}
}

// Filter 列表与召回的过滤条件；空字段表示不过滤
type Filter struct {
	Kind   Kind
	Scope  Scope
	Status Status
}

// match 判断一条记忆是否满足过滤条件
func (f Filter) match(item *Memory) bool {
	if f.Kind != "" && item.Kind != f.Kind {
		return false
	}
	if f.Scope != "" && item.Scope != f.Scope {
		return false
	}
	if f.Status != "" && item.Status != f.Status {
		return false
	}
	return true
}

// normalizeScope 未知作用域一律按全局处理
func normalizeScope(scope Scope) Scope {
	switch Scope(strings.ToLower(strings.TrimSpace(string(scope)))) {
	case ScopeProject:
		return ScopeProject
	case ScopeEnv:
		return ScopeEnv
	case ScopeSession:
		return ScopeSession
	default:
		return ScopeGlobal
	}
}

// normalizeStatus 未知状态一律按生效处理
func normalizeStatus(status Status) Status {
	switch Status(strings.ToLower(strings.TrimSpace(string(status)))) {
	case StatusPending:
		return StatusPending
	case StatusSuperseded:
		return StatusSuperseded
	case StatusExpired:
		return StatusExpired
	default:
		return StatusActive
	}
}

// expired 是否已过期：显式标 expired 或到期时间早于当前
func (m *Memory) expired(now time.Time) bool {
	if m.Status == StatusExpired {
		return true
	}
	return m.ExpiresAt != nil && !m.ExpiresAt.IsZero() && m.ExpiresAt.Before(now)
}

// recallable 是否参与召回：只有生效且未过期的记忆才会注入提示词
func (m *Memory) recallable(now time.Time) bool {
	if normalizeStatus(m.Status) != StatusActive {
		return false
	}
	return !m.expired(now)
}

// Hit 召回结果
type Hit struct {
	Memory
	// Score 余弦相似度或关键词加权得分，用于排序与展示
	Score float64 `json:"score"`
}

// persistedMemory 落盘结构：向量单独存 vectors.json，命中计数刷新时只重写文本
// persistedMemory is the on-disk shape without vectors, keeping hit flushes small
type persistedMemory struct {
	ID        string     `json:"id"`
	Kind      Kind       `json:"kind"`
	Text      string     `json:"text"`
	Scope     Scope      `json:"scope,omitempty"`
	Source    string     `json:"source,omitempty"`
	Hits      int        `json:"hits"`
	Trigger   string     `json:"trigger,omitempty"`
	Rule      string     `json:"rule,omitempty"`
	Evidence  string     `json:"evidence,omitempty"`
	Verified  bool       `json:"verified,omitempty"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	Status    Status     `json:"status,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
	// Vector 仅用于兼容老文件：旧版本把向量内联在 memories.json 里，读到后迁移到 vectors.json
	Vector []float32 `json:"vector,omitempty"`
}

// Stats 记忆运行指标：排查「为什么没召回」先看这里
type Stats struct {
	Total        int    `json:"total"`
	Max          int    `json:"max"`
	Searches     int64  `json:"searches"`
	HitSearches  int64  `json:"hit_searches"`
	MissSearches int64  `json:"miss_searches"`
	KeywordOnly  int64  `json:"keyword_only"`
	Flushes      int64  `json:"flushes"`
	FlushErrors  int64  `json:"flush_errors"`
	LoadError    string `json:"load_error,omitempty"`
}

// Store 记忆存储
type Store struct {
	dir string

	mu     sync.RWMutex
	items  []Memory
	loaded bool

	// dirty 命中计数有未落盘变更，等 Flush 补齐
	dirty bool
	// flushScheduled 已有延迟落盘任务在等待，避免每次召回都新起定时器
	flushScheduled bool
	// vectorsDirty 向量有变更，下次保存需要重写 vectors.json
	vectorsDirty bool
	// maxItems 条数上限，默认 maxMemories，测试可调小
	maxItems int
	// loadErr 加载失败的原始原因，供 /memory 指标展示
	loadErr string

	// scopeProjects / scopeEnvs 自我学习到的作用域词：项目名与环境名，落盘在 scope_hints.json
	scopeProjects map[string]bool
	scopeEnvs     map[string]bool
	scopeDirty    bool

	searches    atomic.Int64
	hitSearches atomic.Int64
	keywordOnly atomic.Int64
	flushCount  atomic.Int64
	flushErrors atomic.Int64
}

// defaultDir 记忆目录：GO_STRESS_MEMORY_DIR 可覆盖
func defaultDir() string {
	if dir := strings.TrimSpace(os.Getenv("GO_STRESS_MEMORY_DIR")); dir != "" {
		return dir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return dirName
	}
	return filepath.Join(home, ".go-stress", dirName)
}

// NewStore 创建记忆存储；dir 为空时用默认目录
//
// 构造时就把已有记忆读进内存：列表接口随后可以走读锁，避免与召回互相排队
func NewStore(dir string) *Store {
	if strings.TrimSpace(dir) == "" {
		dir = defaultDir()
	}
	store := &Store{dir: dir, maxItems: maxMemories}
	store.loadLocked()
	return store
}

// Dir 记忆目录
func (s *Store) Dir() string { return s.dir }

// Stats 返回运行时指标快照
func (s *Store) Stats() Stats {
	s.mu.RLock()
	stats := Stats{
		Total:     len(s.items),
		Max:       s.maxItems,
		LoadError: s.loadErr,
	}
	s.mu.RUnlock()

	stats.Searches = s.searches.Load()
	stats.HitSearches = s.hitSearches.Load()
	stats.MissSearches = stats.Searches - stats.HitSearches
	stats.KeywordOnly = s.keywordOnly.Load()
	stats.Flushes = s.flushCount.Load()
	stats.FlushErrors = s.flushErrors.Load()
	return stats
}

// Add 写入一条记忆
//
// 完全相同或分词高度重合的文本只保留一条：自动提炼很容易产出同义变体，
// 不去重会很快把上限槽位占满；结构化字段（作用域/规则/证据/状态）按「非空覆盖」合并
func (s *Store) Add(item Memory) (Memory, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()

	item.Text = clipText(strings.TrimSpace(item.Text))
	if item.Text == "" {
		return Memory{}, fmt.Errorf("记忆内容不能为空")
	}
	if item.Kind == "" {
		item.Kind = KindFact
	}
	item.Status = normalizeStatus(item.Status)
	item.Trigger = clipText(strings.TrimSpace(item.Trigger))
	item.Rule = clipText(strings.TrimSpace(item.Rule))
	item.Evidence = clipText(strings.TrimSpace(item.Evidence))
	// 作用域自我学习：不传或传 auto 时按文案 + 已学项目/环境词自动归类
	item.Scope = s.resolveScopeLocked(item.Scope, item.Text+" "+item.Trigger+" "+item.Rule)
	item.tokens = nil

	now := time.Now()
	if len(item.Vector) > 0 {
		s.vectorsDirty = true
	}

	// 完全相同的文本：只刷新向量、结构化字段与时间
	for i := range s.items {
		existing := &s.items[i]
		if existing.Text != item.Text {
			continue
		}
		mergeMemoryFields(existing, item)
		existing.UpdatedAt = now
		existing.tokens = nil
		if err := s.saveLocked(); err != nil {
			return Memory{}, err
		}
		return *existing, nil
	}

	// 近似重复：分词集合高度重合视为同一条，保留更完整的表述
	for i := range s.items {
		existing := &s.items[i]
		if existing.Kind != item.Kind {
			continue
		}
		if similarity(item.tokenSet(), existing.tokenSet()) < nearDuplicateScore {
			continue
		}
		if len([]rune(item.Text)) > len([]rune(existing.Text)) {
			existing.Text = item.Text
			existing.tokens = nil
		}
		mergeMemoryFields(existing, item)
		existing.UpdatedAt = now
		if err := s.saveLocked(); err != nil {
			return Memory{}, err
		}
		return *existing, nil
	}

	item.ID = newID()
	item.CreatedAt = now
	item.UpdatedAt = now
	s.items = append(s.items, item)
	s.evictLocked()

	if err := s.saveLocked(); err != nil {
		return Memory{}, err
	}
	return item, nil
}

// mergeMemoryFields 合并结构化字段：新值非空就覆盖，避免重写一条记忆时把触发条件/证据清掉
func mergeMemoryFields(existing *Memory, incoming Memory) {
	if incoming.Kind != "" {
		existing.Kind = incoming.Kind
	}
	if incoming.Scope != "" {
		existing.Scope = incoming.Scope
	}
	if incoming.Source != "" {
		existing.Source = incoming.Source
	}
	if incoming.Trigger != "" {
		existing.Trigger = incoming.Trigger
	}
	if incoming.Rule != "" {
		existing.Rule = incoming.Rule
	}
	if incoming.Evidence != "" {
		existing.Evidence = incoming.Evidence
	}
	if incoming.Verified {
		existing.Verified = true
	}
	if incoming.ExpiresAt != nil {
		existing.ExpiresAt = incoming.ExpiresAt
	}
	if incoming.Status != "" {
		existing.Status = incoming.Status
	}
	if len(incoming.Vector) > 0 {
		existing.Vector = incoming.Vector
	}
}

// List 全量列出，最近更新的在前
//
// 向量只服务召回，这里清空后再返回，避免接口把几十 MB 的浮点数组发给前端
func (s *Store) List() []Memory {
	return s.ListFiltered(Filter{})
}

// ListFiltered 按类别/作用域/状态筛选，最近更新的在前
func (s *Store) ListFiltered(filter Filter) []Memory {
	out := s.snapshot()
	items := make([]Memory, 0, len(out))
	for i := range out {
		out[i].Vector = nil
		if !filter.match(&out[i]) {
			continue
		}
		items = append(items, out[i])
	}
	sort.Slice(items, func(i, j int) bool { return items[i].UpdatedAt.After(items[j].UpdatedAt) })
	return items
}

// Delete 删除一条记忆
func (s *Store) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()

	for i := range s.items {
		if s.items[i].ID != id {
			continue
		}
		s.items = append(s.items[:i], s.items[i+1:]...)
		s.vectorsDirty = true
		return s.saveLocked()
	}
	return fmt.Errorf("记忆不存在")
}

// Flush 立即落盘命中计数；进程退出前与测试中可直接调用
func (s *Store) Flush() {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.flushScheduled = false
	if !s.dirty {
		return
	}
	if err := s.saveLocked(); err != nil {
		// 失败保留 dirty，下次召回会重新排一次落盘
		s.flushErrors.Add(1)
		return
	}
	s.flushCount.Add(1)
}

// Search 召回：有向量走余弦相似度，否则用 IDF 加权的分词命中
//
// 查询向量为空（embedding 未配置或调用失败）时不影响使用，只是精度下降
func (s *Store) Search(queryVec []float32, queryText string, topK int) []Hit {
	return s.Query(queryVec, queryText, topK, Filter{})
}

// Query 带过滤条件的召回：已过期/非生效状态不参与，作用域与类别可按需收窄
func (s *Store) Query(queryVec []float32, queryText string, topK int, filter Filter) []Hit {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()

	if topK <= 0 {
		topK = 5
	}
	s.searches.Add(1)

	queryTokens := tokenize(queryText)
	if len(queryVec) == 0 && len(queryTokens) > 0 {
		s.keywordOnly.Add(1)
	}

	now := time.Now()
	candidates := make([]int, 0, len(s.items))
	for i := range s.items {
		item := &s.items[i]
		if !item.recallable(now) || !filter.match(item) {
			continue
		}
		candidates = append(candidates, i)
	}

	// 文档频率：越少见的词越能区分记忆，避免「的」「是」这类字把噪音顶上来
	docs := make(map[int]map[string]struct{}, len(candidates))
	df := make(map[string]int, len(queryTokens))
	for _, index := range candidates {
		doc := s.items[index].tokenSet()
		docs[index] = doc
		for _, token := range queryTokens {
			if _, ok := doc[token]; ok {
				df[token]++
			}
		}
	}
	docCount := float64(len(candidates))
	weights := make(map[string]float64, len(queryTokens))
	weightSum := 0.0
	for _, token := range queryTokens {
		weight := math.Log(1 + docCount/(1+float64(df[token])))
		weights[token] = weight
		weightSum += weight
	}

	hits := make([]Hit, 0, len(candidates))
	for _, index := range candidates {
		item := &s.items[index]

		vectorScore := 0.0
		if len(queryVec) > 0 && len(item.Vector) == len(queryVec) {
			vectorScore = cosine(queryVec, item.Vector)
		}
		keywordScore := 0.0
		if weightSum > 0 {
			matched := 0.0
			for token := range docs[index] {
				if weight, ok := weights[token]; ok {
					matched += weight
				}
			}
			keywordScore = matched / weightSum
		}
		// 两条路径都不到阈值就丢弃：低分记忆拼进提示词只会干扰回答
		if vectorScore < minVectorScore && keywordScore < minKeywordScore {
			continue
		}
		hits = append(hits, Hit{Memory: *item, Score: math.Max(vectorScore, keywordScore)})
	}

	sort.Slice(hits, func(i, j int) bool { return hits[i].Score > hits[j].Score })
	if len(hits) > topK {
		hits = hits[:topK]
	}
	if len(hits) == 0 {
		return nil
	}

	// 命中的记忆累计次数，用于淘汰策略；只改内存，落盘交给延迟任务
	for _, hit := range hits {
		for i := range s.items {
			if s.items[i].ID == hit.ID {
				s.items[i].Hits++
				s.dirty = true
				break
			}
		}
	}
	s.hitSearches.Add(1)
	s.scheduleFlushLocked()
	return hits
}
