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
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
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

// scheduleFlushLocked 合并短时间内的多次召回，只排一个延迟落盘任务
func (s *Store) scheduleFlushLocked() {
	if s.flushScheduled {
		return
	}
	s.flushScheduled = true
	time.AfterFunc(hitsFlushDelay, s.Flush)
}

// snapshot 取一份条目副本；未加载时补一次加载，调用方不必关心加载状态
func (s *Store) snapshot() []Memory {
	s.mu.RLock()
	if s.loaded {
		out := make([]Memory, len(s.items))
		copy(out, s.items)
		s.mu.RUnlock()
		return out
	}
	s.mu.RUnlock()

	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	out := make([]Memory, len(s.items))
	copy(out, s.items)
	return out
}

// loadLocked 首次访问时从磁盘加载
func (s *Store) loadLocked() {
	if s.loaded {
		return
	}
	s.loaded = true
	s.loadScopeHintsLocked()

	path := filepath.Join(s.dir, fileName)
	data, err := os.ReadFile(path)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			s.loadErr = err.Error()
		}
		return
	}

	var records []persistedMemory
	if err := json.Unmarshal(data, &records); err != nil {
		// 文件损坏：先留副本再以空集启动，避免下一次写入把原数据彻底覆盖
		s.quarantineLocked(path, err)
		return
	}

	vectors := s.loadVectorsLocked()
	s.items = make([]Memory, 0, len(records))
	for _, record := range records {
		item := Memory{
			ID:        record.ID,
			Kind:      record.Kind,
			Text:      record.Text,
			Scope:     normalizeScope(record.Scope),
			Source:    record.Source,
			Hits:      record.Hits,
			Trigger:   record.Trigger,
			Rule:      record.Rule,
			Evidence:  record.Evidence,
			Verified:  record.Verified,
			ExpiresAt: record.ExpiresAt,
			Status:    normalizeStatus(record.Status),
			CreatedAt: record.CreatedAt,
			UpdatedAt: record.UpdatedAt,
			Vector:    record.Vector,
		}
		if vector, ok := vectors[item.ID]; ok && len(vector) > 0 {
			item.Vector = vector
		} else if len(record.Vector) > 0 {
			// 老文件内联向量：下次保存时迁到 vectors.json
			s.vectorsDirty = true
		}
		s.items = append(s.items, item)
	}
}

// loadVectorsLocked 读向量文件；缺失或损坏都按「没有向量」处理，自动退化为关键词召回
func (s *Store) loadVectorsLocked() map[string][]float32 {
	data, err := os.ReadFile(filepath.Join(s.dir, vectorFileName))
	if err != nil {
		return nil
	}
	var vectors map[string][]float32
	if err := json.Unmarshal(data, &vectors); err != nil {
		return nil
	}
	return vectors
}

// quarantineLocked 备份损坏的记忆文件，并把原因记到 loadErr 里
func (s *Store) quarantineLocked(path string, cause error) {
	backup := fmt.Sprintf("%s.corrupt-%d", path, time.Now().Unix())
	if err := os.Rename(path, backup); err != nil {
		s.loadErr = fmt.Sprintf("记忆文件损坏且备份失败: %v", cause)
		return
	}
	s.loadErr = fmt.Sprintf("记忆文件损坏，已备份到 %s: %v", filepath.Base(backup), cause)
}

// saveLocked 原子写入：元数据每次必写，向量只在有变更时重写
func (s *Store) saveLocked() error {
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return fmt.Errorf("创建记忆目录失败: %w", err)
	}
	if err := s.saveMetaLocked(); err != nil {
		return err
	}
	if s.vectorsDirty {
		if err := s.saveVectorsLocked(); err != nil {
			return err
		}
		s.vectorsDirty = false
	}
	s.dirty = false
	return nil
}

// saveMetaLocked 写元数据文件（不含向量）
func (s *Store) saveMetaLocked() error {
	records := make([]persistedMemory, 0, len(s.items))
	for i := range s.items {
		item := &s.items[i]
		records = append(records, persistedMemory{
			ID:        item.ID,
			Kind:      item.Kind,
			Text:      item.Text,
			Scope:     item.Scope,
			Source:    item.Source,
			Hits:      item.Hits,
			Trigger:   item.Trigger,
			Rule:      item.Rule,
			Evidence:  item.Evidence,
			Verified:  item.Verified,
			ExpiresAt: item.ExpiresAt,
			Status:    item.Status,
			CreatedAt: item.CreatedAt,
			UpdatedAt: item.UpdatedAt,
		})
	}
	data, err := json.MarshalIndent(records, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化记忆失败: %w", err)
	}
	if err := writeAtomicFile(filepath.Join(s.dir, fileName), data); err != nil {
		return fmt.Errorf("保存记忆失败: %w", err)
	}
	return nil
}

// saveVectorsLocked 写向量文件；用紧凑 JSON，缩进只会白白放大体积
func (s *Store) saveVectorsLocked() error {
	vectors := make(map[string][]float32, len(s.items))
	for i := range s.items {
		if len(s.items[i].Vector) > 0 {
			vectors[s.items[i].ID] = s.items[i].Vector
		}
	}
	data, err := json.Marshal(vectors)
	if err != nil {
		return fmt.Errorf("序列化记忆向量失败: %w", err)
	}
	if err := writeAtomicFile(filepath.Join(s.dir, vectorFileName), data); err != nil {
		return fmt.Errorf("保存记忆向量失败: %w", err)
	}
	return nil
}

// writeAtomicFile 先写临时文件再 rename，避免进程中断留下半截文件
func writeAtomicFile(path string, data []byte) error {
	temp := path + ".tmp"
	if err := os.WriteFile(temp, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(temp, path); err != nil {
		_ = os.Remove(temp)
		return err
	}
	return nil
}

// evictLocked 超上限时淘汰：新写入的先保护，其余按命中次数与时间排序
func (s *Store) evictLocked() {
	limit := s.maxItems
	if limit <= 0 {
		limit = maxMemories
	}
	if len(s.items) <= limit {
		return
	}

	now := time.Now()
	fresh := make([]Memory, 0, len(s.items))
	stale := make([]Memory, 0, len(s.items))
	for _, item := range s.items {
		if now.Sub(item.UpdatedAt) < evictGrace {
			fresh = append(fresh, item)
			continue
		}
		stale = append(stale, item)
	}
	sortByValue(fresh)
	sortByValue(stale)

	if len(fresh) >= limit {
		s.items = fresh[:limit]
		return
	}
	keep := limit - len(fresh)
	if keep > len(stale) {
		keep = len(stale)
	}
	s.items = append(fresh, stale[:keep]...)
}

// sortByValue 命中次数高的、更新近的排在前面
func sortByValue(items []Memory) {
	sort.Slice(items, func(i, j int) bool {
		if items[i].Hits != items[j].Hits {
			return items[i].Hits > items[j].Hits
		}
		return items[i].UpdatedAt.After(items[j].UpdatedAt)
	})
}

// tokenSet 返回分词集合，结果缓存在条目上避免重复分词（调用方需持有写锁）
func (m *Memory) tokenSet() map[string]struct{} {
	if m.tokens != nil {
		return m.tokens
	}
	tokens := tokenize(m.Text)
	set := make(map[string]struct{}, len(tokens))
	for _, token := range tokens {
		set[token] = struct{}{}
	}
	m.tokens = set
	return set
}

// similarity 两个分词集合的 Jaccard 相似度，0~1
func similarity(a, b map[string]struct{}) float64 {
	if len(a) < nearDuplicateMinTokens || len(b) < nearDuplicateMinTokens {
		return 0
	}
	shared := 0
	for token := range a {
		if _, ok := b[token]; ok {
			shared++
		}
	}
	union := len(a) + len(b) - shared
	if union == 0 {
		return 0
	}
	return float64(shared) / float64(union)
}

func newID() string {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Sprintf("%x", time.Now().UnixNano())
	}
	return hex.EncodeToString(buf)
}

func clipText(text string) string {
	runes := []rune(text)
	if len(runes) <= maxTextRunes {
		return text
	}
	return string(runes[:maxTextRunes]) + "…"
}

// stopwords 召回时忽略的高频虚词：它们几乎出现在每条记忆里，只会稀释得分
var stopwords = map[string]struct{}{
	// 中文单字虚词
	"的": {}, "了": {}, "是": {}, "在": {}, "和": {}, "与": {}, "就": {}, "都": {}, "也": {},
	"还": {}, "要": {}, "有": {}, "不": {}, "这": {}, "那": {}, "个": {}, "上": {}, "下": {},
	"中": {}, "里": {}, "会": {}, "能": {}, "把": {}, "被": {}, "让": {}, "给": {}, "对": {},
	"从": {}, "到": {}, "为": {}, "以": {}, "及": {}, "或": {}, "但": {}, "而": {}, "等": {},
	"之": {}, "其": {}, "此": {}, "我": {}, "你": {}, "他": {}, "她": {}, "它": {}, "们": {},
	"吗": {}, "呢": {}, "啊": {}, "吧": {}, "呀": {}, "么": {}, "着": {}, "过": {}, "很": {},
	"再": {}, "又": {}, "并": {}, "才": {}, "只": {}, "更": {}, "最": {}, "多": {}, "少": {},
	// 中文高频词（按二元组切分会出现的组合）
	"怎么": {}, "如何": {}, "什么": {}, "为什": {}, "么样": {}, "可以": {}, "能否": {},
	"请问": {}, "帮我": {}, "一下": {}, "现在": {}, "然后": {}, "如果": {}, "因为": {},
	"所以": {}, "但是": {}, "以及": {}, "还有": {}, "这个": {}, "那个": {}, "我们": {},
	// 英文虚词
	"the": {}, "a": {}, "an": {}, "is": {}, "are": {}, "was": {}, "were": {}, "be": {},
	"to": {}, "of": {}, "and": {}, "or": {}, "in": {}, "on": {}, "at": {}, "for": {},
	"with": {}, "this": {}, "that": {}, "it": {}, "can": {}, "could": {}, "how": {},
	"what": {}, "why": {}, "do": {}, "does": {}, "i": {}, "you": {}, "we": {}, "my": {},
	"me": {}, "please": {}, "there": {}, "here": {},
}

// tokenize 分词：中文取二元组、英文数字取整词，过滤停用词并去重
//
// 不再按单字切中文：单字命中率极高，「的」「是」会让任何一条记忆都得分
// tokenize keeps CJK bigrams and whole latin words, dropping stopwords and duplicates
func tokenize(text string) []string {
	tokens := make([]string, 0, 16)
	seen := make(map[string]struct{}, 16)
	add := func(token string) {
		if token == "" {
			return
		}
		if _, ok := stopwords[token]; ok {
			return
		}
		if _, ok := seen[token]; ok {
			return
		}
		seen[token] = struct{}{}
		tokens = append(tokens, token)
	}

	var latin strings.Builder
	cjk := make([]rune, 0, 8)
	flushLatin := func() {
		if latin.Len() > 0 {
			add(latin.String())
			latin.Reset()
		}
	}
	flushCJK := func() {
		switch len(cjk) {
		case 0:
		case 1:
			add(string(cjk[0]))
		default:
			for i := 0; i+1 < len(cjk); i++ {
				add(string(cjk[i : i+2]))
			}
		}
		cjk = cjk[:0]
	}

	for _, ch := range strings.ToLower(text) {
		switch {
		case ch >= 'a' && ch <= 'z', ch >= '0' && ch <= '9':
			flushCJK()
			latin.WriteRune(ch)
		case ch > 127 && unicode.IsLetter(ch):
			// 只有汉字/假名这类文字按二元组切分；全角标点必须当分隔符，
			// 否则「压测，上不去」会切出「，上」这种永远匹配不上的词
			flushLatin()
			cjk = append(cjk, ch)
		default:
			flushLatin()
			flushCJK()
		}
	}
	flushLatin()
	flushCJK()
	return tokens
}

// cosine 余弦相似度
func cosine(a, b []float32) float64 {
	var dot, na, nb float64
	for i := range a {
		dot += float64(a[i]) * float64(b[i])
		na += float64(a[i]) * float64(a[i])
		nb += float64(b[i]) * float64(b[i])
	}
	if na == 0 || nb == 0 {
		return 0
	}
	return dot / (math.Sqrt(na) * math.Sqrt(nb))
}
