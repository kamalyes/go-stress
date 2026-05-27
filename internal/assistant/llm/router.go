/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-26 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-26 00:00:00
 * @FilePath: \go-stress\internal\assistant\llm\router.go
 * @Description: 多通道模型治理：轮询、优先级、故障转移、熔断与角色路由
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package llm

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	llmx "github.com/kamalyes/go-llmx"
)

// 角色字面量：按用途选择通道
//
// [EN] Role literals used to route channels by purpose.
const (
	RoleMain      = "main"
	RoleAgent     = "agent"
	RoleEmbedding = "embedding"
)

// 熔断默认值
//
// [EN] Circuit breaker defaults.
const (
	defaultFailureThreshold = 3
	defaultCooldownSeconds  = 30
)

// ChatModel 对话模型能力：单通道客户端与多通道路由器都实现同一接口
//
// [EN] Chat model capability shared by a single client and the multi-channel router.
type ChatModel interface {
	GenerateContent(ctx context.Context, messages []llmx.Message, opts ...llmx.Option) (*llmx.Response, error)
	StreamGenerateContent(ctx context.Context, messages []llmx.Message, stream llmx.StreamHandler, opts ...llmx.Option) (*llmx.Response, error)
}

// Channel 一个模型通道配置
//
// Roles 决定通道服务的用途：main 主对话、agent 子 agent、embedding 向量化；
// 留空视为 main。同一优先级内按权重轮询
//
// [EN] One model channel. Roles route by purpose (empty means main); channels of the
// [EN] same priority are rotated by weight.
type Channel struct {
	ID               string   `json:"id"`
	Name             string   `json:"name,omitempty"`
	BaseURL          string   `json:"base_url"`
	APIKey           string   `json:"api_key,omitempty"`
	Model            string   `json:"model"`
	Roles            []string `json:"roles,omitempty"`
	Priority         int      `json:"priority,omitempty"`
	Weight           int      `json:"weight,omitempty"`
	Enabled          bool     `json:"enabled"`
	FailureThreshold int      `json:"failure_threshold,omitempty"`
	CooldownSeconds  int      `json:"cooldown_seconds,omitempty"`
}

// ChannelStats 通道运行统计：排查「为什么切到备用通道」时看这里
//
// [EN] Runtime stats per channel, useful when diagnosing failovers.
type ChannelStats struct {
	ID                  string    `json:"id"`
	Name                string    `json:"name,omitempty"`
	BaseURL             string    `json:"base_url"`
	Model               string    `json:"model"`
	Roles               []string  `json:"roles,omitempty"`
	Priority            int       `json:"priority,omitempty"`
	Weight              int       `json:"weight,omitempty"`
	Enabled             bool      `json:"enabled"`
	Requests            int64     `json:"requests"`
	Failures            int64     `json:"failures"`
	ConsecutiveFailures int       `json:"consecutive_failures"`
	CircuitOpens        int64     `json:"circuit_opens"`
	CircuitOpen         bool      `json:"circuit_open"`
	OpenUntil           time.Time `json:"open_until,omitempty"`
	PromptTokens        int64     `json:"prompt_tokens"`
	CompletionTokens    int64     `json:"completion_tokens"`
	TotalTokens         int64     `json:"total_tokens"`
	LastError           string    `json:"last_error,omitempty"`
	LastUsedAt          time.Time `json:"last_used_at,omitempty"`
}

// channelRuntime 通道运行时状态
//
// [EN] Runtime state of one channel.
type channelRuntime struct {
	channel             Channel
	client              *Client
	consecutiveFailures int
	openUntil           time.Time
	requests            int64
	failures            int64
	circuitOpens        int64
	promptTokens        int64
	completionTokens    int64
	lastError           string
	lastUsedAt          time.Time
}

// Router 多通道路由器：实现 ChatModel，对调用方透明
//
// [EN] Multi-channel router implementing ChatModel transparently.
type Router struct {
	mu       sync.RWMutex
	channels []*channelRuntime
	rr       atomic.Uint64
	now      func() time.Time
}

// roleContextKey 角色上下文键
//
// [EN] Context key for the routing role.
type roleContextKey struct{}

// WithRole 在上下文里指定本次调用使用的通道角色
//
// [EN] Attaches a routing role to the context.
func WithRole(ctx context.Context, role string) context.Context {
	return context.WithValue(ctx, roleContextKey{}, strings.ToLower(strings.TrimSpace(role)))
}

// roleFromContext 取上下文里的角色，默认 main
//
// [EN] Reads the routing role from context, defaulting to main.
func roleFromContext(ctx context.Context) string {
	if role, ok := ctx.Value(roleContextKey{}).(string); ok && role != "" {
		return role
	}
	return RoleMain
}

// NewRouter 创建多通道路由器：只编译启用的通道，全部非法时返回 nil
//
// [EN] Builds a router from enabled channels; returns nil when none is usable.
func NewRouter(channels []Channel) *Router {
	router := &Router{now: time.Now}
	router.SetChannels(channels)
	if len(router.channels) == 0 {
		return nil
	}
	return router
}

// SetChannels 热替换通道列表：保留同 ID 通道的统计与熔断状态
//
// [EN] Hot-replaces channels while preserving stats and breaker state for the same IDs.
func (r *Router) SetChannels(channels []Channel) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	existing := make(map[string]*channelRuntime, len(r.channels))
	for _, item := range r.channels {
		existing[item.channel.ID] = item
	}
	compiled := make([]*channelRuntime, 0, len(channels))
	for _, channel := range channels {
		channel = normalizeChannel(channel)
		if !channel.Enabled {
			continue
		}
		if channel.BaseURL == "" || channel.Model == "" {
			continue
		}
		if old, ok := existing[channel.ID]; ok {
			old.channel = channel
			old.client = New(channel.BaseURL, channel.APIKey, channel.Model)
			compiled = append(compiled, old)
			continue
		}
		compiled = append(compiled, &channelRuntime{
			channel: channel,
			client:  New(channel.BaseURL, channel.APIKey, channel.Model),
		})
	}
	sort.SliceStable(compiled, func(i, j int) bool {
		return compiled[i].channel.Priority > compiled[j].channel.Priority
	})
	r.channels = compiled
}

// normalizeChannel 归一通道配置并补齐默认值
//
// [EN] Normalizes a channel and fills defaults.
func normalizeChannel(channel Channel) Channel {
	channel.ID = strings.TrimSpace(channel.ID)
	channel.Name = strings.TrimSpace(channel.Name)
	channel.BaseURL = strings.TrimRight(strings.TrimSpace(channel.BaseURL), "/")
	channel.APIKey = strings.TrimSpace(channel.APIKey)
	channel.Model = strings.TrimSpace(channel.Model)
	if channel.ID == "" {
		channel.ID = channel.BaseURL + "::" + channel.Model
	}
	if len(channel.Roles) == 0 {
		channel.Roles = []string{RoleMain}
	} else {
		roles := make([]string, 0, len(channel.Roles))
		for _, role := range channel.Roles {
			role = strings.ToLower(strings.TrimSpace(role))
			if role != "" {
				roles = append(roles, role)
			}
		}
		if len(roles) == 0 {
			roles = []string{RoleMain}
		}
		channel.Roles = roles
	}
	if channel.Weight <= 0 {
		channel.Weight = 1
	}
	if channel.FailureThreshold <= 0 {
		channel.FailureThreshold = defaultFailureThreshold
	}
	if channel.CooldownSeconds <= 0 {
		channel.CooldownSeconds = defaultCooldownSeconds
	}
	return channel
}

// Channels 返回当前通道配置副本（含密钥，仅供内部与落盘使用）
//
// [EN] Returns a copy of the configured channels including secrets.
func (r *Router) Channels() []Channel {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Channel, 0, len(r.channels))
	for _, item := range r.channels {
		out = append(out, item.channel)
	}
	return out
}

// Stats 返回全部通道的运行统计
//
// [EN] Returns runtime stats for all channels.
func (r *Router) Stats() []ChannelStats {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	now := r.now()
	out := make([]ChannelStats, 0, len(r.channels))
	for _, item := range r.channels {
		out = append(out, ChannelStats{
			ID:                  item.channel.ID,
			Name:                item.channel.Name,
			BaseURL:             item.channel.BaseURL,
			Model:               item.channel.Model,
			Roles:               append([]string(nil), item.channel.Roles...),
			Priority:            item.channel.Priority,
			Weight:              item.channel.Weight,
			Enabled:             item.channel.Enabled,
			Requests:            item.requests,
			Failures:            item.failures,
			ConsecutiveFailures: item.consecutiveFailures,
			CircuitOpens:        item.circuitOpens,
			CircuitOpen:         now.Before(item.openUntil),
			OpenUntil:           item.openUntil,
			PromptTokens:        item.promptTokens,
			CompletionTokens:    item.completionTokens,
			TotalTokens:         item.promptTokens + item.completionTokens,
			LastError:           item.lastError,
			LastUsedAt:          item.lastUsedAt,
		})
	}
	return out
}

// candidates 按角色挑候选通道：优先级降序，同优先级按权重轮询
//
// 角色没有专属通道时回落到 main，再回落到全部通道，保证总能尝试到可用通道
//
// [EN] Selects candidates for a role: priority descending, weighted rotation within a priority.
// [EN] Falls back to main channels and then all channels so a request is never stranded.
func (r *Router) candidates(role string) []*channelRuntime {
	r.mu.RLock()
	defer r.mu.RUnlock()

	pick := func(match func(*channelRuntime) bool) []*channelRuntime {
		out := make([]*channelRuntime, 0, len(r.channels))
		for _, item := range r.channels {
			if match(item) {
				out = append(out, item)
			}
		}
		return out
	}
	hasRole := func(item *channelRuntime, role string) bool {
		for _, itemRole := range item.channel.Roles {
			if itemRole == role {
				return true
			}
		}
		return false
	}

	result := pick(func(item *channelRuntime) bool { return hasRole(item, role) })
	if len(result) == 0 && role != RoleMain {
		result = pick(func(item *channelRuntime) bool { return hasRole(item, RoleMain) })
	}
	if len(result) == 0 {
		result = append(result, r.channels...)
	}
	// 同优先级按权重轮询：把结果切成优先级分组，组内按轮转偏移取顺序
	ordered := make([]*channelRuntime, 0, len(result))
	index := 0
	for index < len(result) {
		priority := result[index].channel.Priority
		end := index
		for end < len(result) && result[end].channel.Priority == priority {
			end++
		}
		group := result[index:end]
		ordered = append(ordered, rotateByWeight(group, r.rr.Add(1))...)
		index = end
	}
	return ordered
}

// rotateByWeight 按权重展开后轮询取起点，保证低权重通道也有机会被选中
//
// [EN] Expands channels by weight and rotates the start position.
func rotateByWeight(group []*channelRuntime, seq uint64) []*channelRuntime {
	if len(group) <= 1 {
		return group
	}
	expanded := make([]*channelRuntime, 0, len(group))
	for _, item := range group {
		weight := item.channel.Weight
		if weight <= 0 {
			weight = 1
		}
		for i := 0; i < weight; i++ {
			expanded = append(expanded, item)
		}
	}
	offset := int(seq % uint64(len(expanded)))
	out := make([]*channelRuntime, 0, len(group))
	seen := make(map[string]bool, len(group))
	for i := 0; i < len(expanded); i++ {
		item := expanded[(offset+i)%len(expanded)]
		if seen[item.channel.ID] {
			continue
		}
		seen[item.channel.ID] = true
		out = append(out, item)
	}
	return out
}

// circuitOpen 判断通道是否处于熔断期
//
// [EN] Reports whether a channel's circuit is open.
func (r *Router) circuitOpen(item *channelRuntime) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.now().Before(item.openUntil)
}

// recordRequest 记录一次发往该通道的请求
//
// [EN] Records one request sent to a channel.
func (r *Router) recordRequest(item *channelRuntime) {
	r.mu.Lock()
	item.requests++
	r.mu.Unlock()
}

// recordSuccess 成功调用：重置连续失败计数
//
// [EN] Records a successful call and resets consecutive failures.
func (r *Router) recordSuccess(item *channelRuntime, usage *llmx.Usage) {
	r.mu.Lock()
	defer r.mu.Unlock()
	item.consecutiveFailures = 0
	item.lastUsedAt = r.now()
	if usage != nil {
		item.promptTokens += int64(usage.PromptTokens)
		item.completionTokens += int64(usage.CompletionTokens)
	}
}

// recordFailure 失败调用：达到阈值后打开熔断，冷却期内跳过该通道
//
// [EN] Records a failed call and opens the circuit once the failure threshold is reached.
func (r *Router) recordFailure(item *channelRuntime, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	item.failures++
	item.consecutiveFailures++
	item.lastError = err.Error()
	item.lastUsedAt = r.now()
	if item.consecutiveFailures >= item.channel.FailureThreshold {
		item.openUntil = r.now().Add(time.Duration(item.channel.CooldownSeconds) * time.Second)
		item.circuitOpens++
	}
}

// ErrNoChannel 没有可用模型通道
//
// [EN] No usable model channel.
var ErrNoChannel = errors.New("没有可用的模型通道")

// GenerateContent 非流式调用：按候选顺序尝试，失败自动切到下一个通道
//
// [EN] Non-streaming call with failover across candidate channels.
func (r *Router) GenerateContent(ctx context.Context, messages []llmx.Message, opts ...llmx.Option) (*llmx.Response, error) {
	if r == nil {
		return nil, ErrNoChannel
	}
	var lastErr error
	for _, item := range r.candidates(roleFromContext(ctx)) {
		if r.circuitOpen(item) {
			continue
		}
		r.recordRequest(item)
		resp, err := item.client.GenerateContent(ctx, messages, opts...)
		if err == nil {
			r.recordSuccess(item, usageOf(resp))
			return resp, nil
		}
		r.recordFailure(item, err)
		lastErr = err
		if ctx.Err() != nil {
			return nil, err
		}
	}
	if lastErr == nil {
		lastErr = ErrNoChannel
	}
	return nil, lastErr
}

// StreamGenerateContent 流式调用：未输出任何增量前失败可安全切换通道
//
// 已经向调用方吐出内容后再切换会导致文本重复或错乱，因此这种情况直接返回错误
//
// [EN] Streaming call with failover only while nothing has been emitted yet.
func (r *Router) StreamGenerateContent(ctx context.Context, messages []llmx.Message, stream llmx.StreamHandler, opts ...llmx.Option) (*llmx.Response, error) {
	if r == nil {
		return nil, ErrNoChannel
	}
	var lastErr error
	for _, item := range r.candidates(roleFromContext(ctx)) {
		if r.circuitOpen(item) {
			continue
		}
		emitted := false
		wrapped := func(chunk *llmx.Chunk) error {
			if chunk != nil && (chunk.Content != "" || chunk.Reasoning != "") {
				emitted = true
			}
			if stream == nil {
				return nil
			}
			return stream(chunk)
		}
		r.recordRequest(item)
		resp, err := item.client.StreamGenerateContent(ctx, messages, wrapped, opts...)
		if err == nil {
			r.recordSuccess(item, usageOf(resp))
			return resp, nil
		}
		r.recordFailure(item, err)
		lastErr = err
		if emitted || ctx.Err() != nil {
			return nil, err
		}
	}
	if lastErr == nil {
		lastErr = ErrNoChannel
	}
	return nil, fmt.Errorf("全部模型通道不可用: %w", lastErr)
}

// usageOf 安全读取响应里的用量
//
// [EN] Safely reads usage from a response.
func usageOf(resp *llmx.Response) *llmx.Usage {
	if resp == nil {
		return nil
	}
	return &resp.Usage
}
