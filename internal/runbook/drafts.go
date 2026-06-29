/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 05:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 05:00:00
 * @FilePath: \go-stress\internal\runbook\drafts.go
 * @Description: 压测经验 → Runbook 自动草稿：把同类压测经验与反思聚类成待确认 SOP
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package runbook

import (
	"fmt"
	"hash/fnv"
	"sort"
	"strings"
	"time"
)

// MemorySource 生成草稿所需的记忆视图：避免 runbook 包反向依赖 assistant
type MemorySource struct {
	ID        string
	Kind      string
	Text      string
	Trigger   string
	Rule      string
	Evidence  string
	Scope     string
	Verified  bool
	UpdatedAt time.Time
}

// draftMinMemories 同类经验达到条数才起草稿：单条太容易是偶发
const draftMinMemories = 2

// draftMaxSteps 草稿最多保留的步骤数
const draftMaxSteps = 6

// domainTemplate 压测领域模板：给自动草稿一个可读的标题与护栏
type domainTemplate struct {
	Key      string
	Title    string
	Category string
	Keywords []string
	Guard    string
}

var draftDomains = []domainTemplate{
	{Key: "api", Title: "接口压测实践（经验草稿）", Category: "stress", Keywords: []string{"接口", "压测", "并发", "qps", "p95", "p99", "达标", "断言", "试跑"}, Guard: "未校验不试跑；先小流量再放大；结论带真实指标"},
	{Key: "report", Title: "报告归因与调优（经验草稿）", Category: "stress-report", Keywords: []string{"报告", "归因", "成功率", "错误", "状态码", "超时", "长尾", "不达标", "失败"}, Guard: "不编造指标；未定位原因不盲目放大并发"},
	{Key: "cluster", Title: "集群发压实践（经验草稿）", Category: "stress-cluster", Keywords: []string{"集群", "分布式", "slave", "master", "节点", "task_id", "cluster"}, Guard: "节点健康与试跑通过后才集群放量；集群发压先确认"},
	{Key: "data", Title: "参数化与依赖链（经验草稿）", Category: "stress-data", Keywords: []string{"csv", "参数化", "变量", "提取器", "依赖", "token", "登录", "模板"}, Guard: "凭据不落盘明文；变量无未解析占位符"},
	{Key: "import", Title: "资产导入与录制回放（经验草稿）", Category: "stress-asset", Keywords: []string{"curl", "har", "jmeter", "jmx", "swagger", "openapi", "录制", "抓包", "回放"}, Guard: "不静默丢失语义；先小流量回放验证"},
	{Key: "chaos", Title: "容错与混沌演练（经验草稿）", Category: "stress-chaos", Keywords: []string{"混沌", "故障注入", "chaos", "延迟", "抖动", "drop", "error_rate", "容错"}, Guard: "先确认影响面与回滚方式，再注入故障"},
	{Key: "general", Title: "压测通用做法（经验草稿）", Category: "general", Keywords: nil, Guard: "按证据说话，不编造结果"},
}

// GenerateDrafts 把压测经验/反思按领域聚类成草稿 Runbook
//
// 只收 experience 与 reflection：偏好与事实属于规则/信息，不当步骤来源；
// 同一领域至少 draftMinMemories 条才生成草稿，避免噪音
func GenerateDrafts(sources []MemorySource) []Runbook {
	buckets := make(map[string][]MemorySource, len(draftDomains))
	for _, source := range sources {
		if source.Kind != "experience" && source.Kind != "reflection" {
			continue
		}
		if strings.TrimSpace(source.Text) == "" && strings.TrimSpace(source.Rule) == "" {
			continue
		}
		domain := detectDomain(source)
		buckets[domain] = append(buckets[domain], source)
	}

	keys := make([]string, 0, len(buckets))
	for key := range buckets {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	drafts := make([]Runbook, 0, len(keys))
	for _, key := range keys {
		items := buckets[key]
		if len(items) < draftMinMemories {
			continue
		}
		drafts = append(drafts, buildDraft(key, items))
	}
	return drafts
}

// detectDomain 按文案与触发词匹配压测领域，没命中归 general
func detectDomain(source MemorySource) string {
	haystack := strings.ToLower(strings.Join([]string{source.Text, source.Trigger, source.Rule}, " "))
	for _, domain := range draftDomains {
		if domain.Key == "general" {
			continue
		}
		for _, keyword := range domain.Keywords {
			if strings.Contains(haystack, keyword) {
				return domain.Key
			}
		}
	}
	return "general"
}

// buildDraft 把一组同类经验拼成草稿：每条经验一步，反思作为护栏
func buildDraft(domainKey string, items []MemorySource) Runbook {
	template := draftTemplate(domainKey)
	sort.SliceStable(items, func(i, j int) bool { return items[i].UpdatedAt.After(items[j].UpdatedAt) })

	steps := make([]Step, 0, draftMaxSteps)
	guardrails := []string{template.Guard}
	reflections := 0
	for _, item := range items {
		text := firstRunes(strings.TrimSpace(item.Rule), 48)
		if text == "" {
			text = firstRunes(strings.TrimSpace(item.Text), 48)
		}
		if item.Kind == "reflection" {
			reflections++
			if len(guardrails) < 5 {
				guardrails = append(guardrails, firstRunes(item.Text, 80))
			}
		}
		if len(steps) >= draftMaxSteps {
			continue
		}
		steps = append(steps, Step{
			Index:    len(steps) + 1,
			Title:    text,
			Goal:     firstRunes(strings.TrimSpace(item.Text), 200),
			Verify:   "对照原经验确认结果一致；必要时补充新的验证命令",
			Evidence: firstRunes(strings.TrimSpace(item.Evidence), 120),
		})
	}
	if len(steps) == 0 {
		return Runbook{}
	}

	return Runbook{
		ID:            draftID(domainKey, items),
		Title:         template.Title,
		Category:      template.Category,
		Scenario:      fmt.Sprintf("由 %d 条压测经验/反思（其中反思 %d 条）自动聚类，覆盖同类压测场景的可复用做法", len(items), reflections),
		Goal:          "把跑通的做法与踩过的坑固化成可执行 SOP，下次同类接口/场景直接复用",
		Keywords:      template.Keywords,
		Preconditions: []string{"确认草稿步骤适用于当前接口与环境；不适用的步骤可删减后再确认"},
		Steps:         steps,
		Guardrails:    guardrails,
		DoneCriteria:  []string{"每一步都有可复核的证据", "原有失败场景不再复现", "确认后作为正式 Runbook 长期复用"},
		Status:        StatusDraft,
		Source:        "auto:experience",
	}
}

func draftTemplate(key string) domainTemplate {
	for _, domain := range draftDomains {
		if domain.Key == key {
			return domain
		}
	}
	return draftDomains[len(draftDomains)-1]
}

// draftID 按领域 + 记忆 ID 生成稳定 ID：同一批经验重复生成不会产生重复草稿
func draftID(domainKey string, items []MemorySource) string {
	ids := make([]string, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.ID)
	}
	sort.Strings(ids)
	hash := fnv.New32a()
	_, _ = hash.Write([]byte(domainKey + "|" + strings.Join(ids, ",")))
	return fmt.Sprintf("draft-%s-%08x", domainKey, hash.Sum32())
}

func firstRunes(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit]) + "…"
}
