/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 09:22:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 09:26:00
 * @FilePath: \go-stress\assistant\difficulty.go
 * @Description: 任务难度识别：从一句话里判断这活硬不硬，前端据此放全屏特效与愤怒表情
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"regexp"
	"strings"
)

// Difficulty 一次难度评估结果
type Difficulty struct {
	// Level easy / normal / hard
	Level string `json:"level"`
	// Score 命中信号的总分，便于调试阈值
	Score int `json:"score"`
	// Reasons 命中的困难信号，前端可在提示里展示
	Reasons []string `json:"reasons,omitempty"`
}

// numberedStep 有序列表行：1. / 2、 / 3)
var numberedStep = regexp.MustCompile(`(?m)^\s*\d+\s*[.、)]\s*\S`)

// difficultySignals 困难信号：词命中一次即可，同一组不重复计分
var difficultySignals = []struct {
	weight int
	reason string
	words  []string
}{
	{2, "多接口依赖链", []string{"多接口", "链路", "依赖", "登录", "下单", "支付", "端到端", "全流程"}},
	{2, "压测编排", []string{"并发", "阶梯", "定速", "压测", "发压", "集群", "分布式", "slave", "worker", "rps", "qps"}},
	{2, "流量导入", []string{"har", "jmx", "录制", "抓包", "curl"}},
	{1, "参数与断言", []string{"参数化", "csv", "提取", "token", "断言", "变量"}},
	{1, "结果归因", []string{"报告", "对比", "回归", "归因", "分析"}},
	{1, "代码与排障", []string{"仓库", "代码", "构建", "测试", "部署", "排查", "定位"}},
	{1, "多步骤", []string{"然后", "接着", "最后", "第一步", "第二步"}},
}

// assessDifficulty 评估任务难度
//
// 只做保守的加权打分：宁可把普通需求判成 normal，也不要把一句问答
// 误判成 hard 天天放全屏爆炸
func assessDifficulty(text string) Difficulty {
	lowered := strings.ToLower(strings.TrimSpace(text))
	result := Difficulty{Level: "easy"}

	runes := len([]rune(lowered))
	switch {
	case runes > 800:
		result.Score += 3
		result.Reasons = append(result.Reasons, "长需求")
	case runes > 240:
		result.Score += 2
		result.Reasons = append(result.Reasons, "需求较长")
	case runes > 80:
		result.Score++
	}

	if steps := len(numberedStep.FindAllString(lowered, -1)); steps >= 3 {
		result.Score += 2
		result.Reasons = append(result.Reasons, "列了多步")
	} else if steps == 2 {
		result.Score++
	}

	for _, signal := range difficultySignals {
		for _, word := range signal.words {
			if strings.Contains(lowered, word) {
				result.Score += signal.weight
				result.Reasons = append(result.Reasons, signal.reason)
				break
			}
		}
	}

	switch {
	case result.Score >= 6:
		result.Level = "hard"
	case result.Score >= 2:
		result.Level = "normal"
	}
	return result
}
