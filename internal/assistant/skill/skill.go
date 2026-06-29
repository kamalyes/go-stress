/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 13:05:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 13:05:00
 * @FilePath: \go-stress\assistant\skills.go
 * @Description: 内置技能：斜杠命令触发的专家规则，注入系统提示词后行为更聚焦
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package skill

import "strings"

// Skill 内置技能
//
// Name 是斜杠命令（不含 /），Instructions 只在该技能被选中时追加进系统提示词，
// 平时不占 token——这也是它比「把全部规则塞进系统提示词」更强的地方
type Skill struct {
	Name        string `json:"name"`
	Title       string `json:"title"`
	Description string `json:"description"`
	// Tools 该技能优先使用的工具，前端在提示里展示，模型也据此选工具
	Tools []string `json:"tools,omitempty"`
	// Triggers 自动命中关键词：用户没指定技能时，按提问里的词自动启用
	Triggers []string `json:"triggers,omitempty"`
	// Kind 技能分类：general 通用（默认），sql 供查询台 AI SQL 面板使用
	Kind string `json:"kind,omitempty"`
	// Mode SQL 技能默认模式：generate / explain / optimize
	Mode string `json:"mode,omitempty"`
	// Sandbox 技能三层沙箱：路径/命令/网络与输出限制；为空表示不额外限制（内置技能）
	// | [EN] optional three-layer sandbox; nil means unrestricted (built-in skills)
	Sandbox *Sandbox `json:"sandbox,omitempty"`

	instructions string
}

// PromptBlock 生成注入系统提示词的片段
func (s Skill) PromptBlock() string {
	if strings.TrimSpace(s.instructions) == "" {
		return ""
	}
	var b strings.Builder
	b.WriteString("## 当前技能：")
	b.WriteString(s.Title)
	b.WriteString("（/")
	b.WriteString(s.Name)
	b.WriteString("）\n")
	b.WriteString(s.instructions)
	return b.String()
}

func init() {
	// SQL 技能并入内置技能表：斜杠面板、自动触发与查询台 AI 面板共用
	builtinSkills = append(builtinSkills, sqlSkills...)
}

// MatchBuiltin 按触发词从内置技能里挑一个最匹配的；没有命中返回 false
func MatchBuiltin(input string) (Skill, bool) {
	return matchSkills(builtinSkills, input)
}

// matchSkills 按触发词打分：命中词越多越优先，同分时命中词更长者胜出
//
// 只在用户没显式选技能时用来补位，规则要保守：泛词（页面、打开）
// 不能压过具体技能（登录、抓包）
func matchSkills(candidates []Skill, input string) (Skill, bool) {
	text := strings.ToLower(strings.TrimSpace(input))
	if text == "" {
		return Skill{}, false
	}

	best := Skill{}
	bestScore, bestWeight := 0, 0
	for _, candidate := range candidates {
		score, weight := 0, 0
		for _, trigger := range candidate.Triggers {
			keyword := strings.ToLower(strings.TrimSpace(trigger))
			if keyword == "" || !strings.Contains(text, keyword) {
				continue
			}
			score++
			weight += len([]rune(keyword))
		}
		if score == 0 {
			continue
		}
		if score > bestScore || (score == bestScore && weight > bestWeight) {
			best, bestScore, bestWeight = candidate, score, weight
		}
	}
	if bestScore == 0 {
		return Skill{}, false
	}
	return best, true
}

// New 构造一个带规则正文的技能
//
// instructions 不导出（避免被随意序列化），自建技能只能经这个入口写入
func New(name, title, description string, tools, triggers []string, instructions string) Skill {
	return Skill{
		Name:         name,
		Title:        title,
		Description:  description,
		Tools:        tools,
		Triggers:     triggers,
		instructions: instructions,
	}
}

// Builtin 返回内置技能（对外只暴露展示字段）
func Builtin() []Skill {
	out := make([]Skill, 0, len(builtinSkills))
	for _, skill := range builtinSkills {
		out = append(out, skill)
	}
	return out
}

// FindBuiltin 只在内置技能里查（注册表的 Find 会带上 YAML 自定义技能）
func FindBuiltin(name string) (Skill, bool) {
	name = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(name), "/")))
	if name == "" {
		return Skill{}, false
	}
	for _, skill := range builtinSkills {
		if skill.Name == name {
			return skill, true
		}
	}
	return Skill{}, false
}
