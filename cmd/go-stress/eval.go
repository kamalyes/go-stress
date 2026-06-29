/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\cmd\go-stress\eval.go
 * @Description: eval 子命令：列出评测场景、跑分落盘并与基线做 A/B 对比
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/assistant"
	"github.com/kamalyes/go-stress/internal/assistant/eval"
	"github.com/kamalyes/go-stress/internal/assistant/llm"
	"github.com/kamalyes/go-stress/internal/mcp"
)

// evalOptions eval 子命令参数
type evalOptions struct {
	dir           string
	model         string
	baseURL       string
	apiKey        string
	category      string
	out           string
	baseline      string
	candidate     string
	promptVersion string
	timeout       time.Duration
}

// runEval 执行评测子命令
//
//	go-stress eval list
//	go-stress eval run  [-category config_gen] [-baseline latest] [-out report.md]
//	go-stress eval compare -baseline eval_a -candidate eval_b
func runEval() {
	args := os.Args[1:]
	action := "run"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		action = args[0]
		args = args[1:]
	}
	switch action {
	case "list":
		runEvalList(args)
	case "run":
		runEvalRun(args)
	case "compare":
		runEvalCompare(args)
	default:
		fmt.Fprintf(os.Stderr, "未知动作: %s（支持 list / run / compare）\n", action)
		exitCode = 1
	}
}

// parseEvalOptions 解析子命令参数
func parseEvalOptions(args []string) (evalOptions, error) {
	opts := evalOptions{}
	fs := flag.NewFlagSet("eval", flag.ContinueOnError)
	fs.StringVar(&opts.dir, "dir", "", "评测结果目录（默认 ~/.go-stress/evals）")
	fs.StringVar(&opts.model, "model", "", "模型名（默认读取 GO_STRESS_LLM_MODEL）")
	fs.StringVar(&opts.baseURL, "base-url", "", "模型端点（默认读取 GO_STRESS_LLM_BASE_URL）")
	fs.StringVar(&opts.apiKey, "api-key", "", "模型密钥（默认读取 GO_STRESS_LLM_API_KEY）")
	fs.StringVar(&opts.category, "category", "", "只跑指定分类或场景 ID")
	fs.StringVar(&opts.out, "out", "", "把对比/评测报告写入指定路径")
	fs.StringVar(&opts.baseline, "baseline", "", "基线评测 ID，latest 表示最近一次")
	fs.StringVar(&opts.candidate, "candidate", "", "候选评测 ID（compare 用）")
	fs.StringVar(&opts.promptVersion, "prompt-version", "", "提示词版本标识（默认场景指纹）")
	fs.DurationVar(&opts.timeout, "timeout", 180*time.Second, "单场景超时（含多轮工具调用）")
	if err := fs.Parse(args); err != nil {
		return opts, err
	}
	return opts, nil
}

// runEvalList 列出内置评测场景
func runEvalList(args []string) {
	if _, err := parseEvalOptions(args); err != nil {
		fmt.Fprintf(os.Stderr, "参数错误: %v\n", err)
		exitCode = 1
		return
	}
	scenarios := eval.BuiltinScenarios()
	fmt.Printf("内置评测场景（%d 个，指纹 %s）：\n\n", len(scenarios), eval.Fingerprint(scenarios))
	for _, item := range scenarios {
		fmt.Printf("- %-24s [%s] %s · 断言 %d 条 · 满分 %d\n",
			item.ID, item.Category, item.Name, len(item.Assertions), item.MaxScore)
	}
}

// runEvalRun 跑一轮评测并落盘，带 baseline 时输出 A/B 对比
func runEvalRun(args []string) {
	opts, err := parseEvalOptions(args)
	if err != nil {
		fmt.Fprintf(os.Stderr, "参数错误: %v\n", err)
		exitCode = 1
		return
	}
	settings := assistant.EffectiveSettings()
	baseURL := firstNonEmptyString(opts.baseURL, settings.BaseURL)
	apiKey := firstNonEmptyString(opts.apiKey, settings.APIKey)
	modelName := firstNonEmptyString(opts.model, settings.Model)
	if strings.TrimSpace(baseURL) == "" {
		fmt.Fprintln(os.Stderr, "缺少模型端点：在控制台「助手设置」里配置模型，或设置 GO_STRESS_LLM_BASE_URL / 传入 -base-url")
		exitCode = 1
		return
	}
	if strings.TrimSpace(modelName) == "" {
		fmt.Fprintln(os.Stderr, "缺少模型名：请设置 GO_STRESS_LLM_MODEL 或传入 -model")
		exitCode = 1
		return
	}

	toolbox := mcp.NewServer(logger.NewEmptyLogger(), "eval")
	toolNames := make([]string, 0, len(toolbox.Specs()))
	for _, spec := range toolbox.Specs() {
		toolNames = append(toolNames, spec.Name)
	}
	// 评测线上同一份系统提示词；指纹用固定时间算，否则每次运行都不同、无法分组对比
	runner := &eval.Runner{
		Model:        llm.New(baseURL, apiKey, modelName),
		Tools:        toolbox,
		SystemPrompt: assistant.EvalSystemPrompt(toolNames, toolbox.RunsDir(), time.Now()),
	}
	promptVersion := opts.promptVersion
	if promptVersion == "" {
		promptVersion = eval.PromptFingerprint(nil, assistant.EvalSystemPrompt(toolNames, toolbox.RunsDir(), time.Time{}))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	run, err := runner.Run(ctx, eval.Options{
		Category:       opts.category,
		Model:          modelName,
		PromptVersion:  promptVersion,
		ToolSetVersion: evalToolSetVersion(toolbox),
		Timeout:        opts.timeout,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "评测失败: %v\n", err)
		exitCode = 1
		return
	}
	store := eval.NewStore(opts.dir)
	if err := store.Save(run); err != nil {
		fmt.Fprintf(os.Stderr, "保存评测结果失败: %v\n", err)
		exitCode = 1
		return
	}
	printEvalRun(run)

	report := fmt.Sprintf("# 助手评测结果 %s\n\n- 模型：%s\n- 通过：%d/%d（%.1f%%）\n- 得分：%d/%d\n- 耗时：%dms\n\n",
		run.ID, run.Model, run.Passed, run.Total, run.PassRate, run.TotalScore, run.MaxScore, run.ElapsedMS)
	for _, item := range run.Results {
		status := "✅"
		if !item.Passed {
			status = "❌"
		}
		report += fmt.Sprintf("- %s %s (%s) 得分 %d/%d", status, item.ID, item.Category, item.Score, item.MaxScore)
		if item.Error != "" {
			report += " 错误：" + item.Error
		}
		report += "\n"
		for _, assertion := range item.Assertions {
			if !assertion.Passed && assertion.Hint != "" {
				report += "  - 未通过：" + assertion.Hint + "\n"
			}
		}
	}

	regressions := 0
	if opts.baseline != "" {
		baseline := loadEvalRun(store, opts.baseline)
		if baseline == nil {
			fmt.Fprintf(os.Stderr, "找不到基线评测: %s\n", opts.baseline)
			exitCode = 1
			return
		}
		comparison := eval.Compare(baseline, run)
		markdown := comparison.RenderMarkdown()
		fmt.Println()
		fmt.Print(markdown)
		report += "\n" + markdown
		regressions = len(comparison.Regressions)
	}
	if opts.out != "" {
		if err := os.WriteFile(opts.out, []byte(report), 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "写入报告失败: %v\n", err)
			exitCode = 1
			return
		}
		fmt.Printf("\n报告已写入: %s\n", opts.out)
	}
	if run.Passed < run.Total || regressions > 0 {
		exitCode = 1
	}
}

// runEvalCompare 对比两次已落盘的评测结果
func runEvalCompare(args []string) {
	opts, err := parseEvalOptions(args)
	if err != nil {
		fmt.Fprintf(os.Stderr, "参数错误: %v\n", err)
		exitCode = 1
		return
	}
	if opts.baseline == "" || opts.candidate == "" {
		fmt.Fprintln(os.Stderr, "compare 需要同时指定 -baseline 与 -candidate")
		exitCode = 1
		return
	}
	store := eval.NewStore(opts.dir)
	baseline := loadEvalRun(store, opts.baseline)
	candidate := loadEvalRun(store, opts.candidate)
	if baseline == nil || candidate == nil {
		fmt.Fprintln(os.Stderr, "找不到指定的评测结果，可用 eval run 的产物 ID 查看")
		exitCode = 1
		return
	}
	comparison := eval.Compare(baseline, candidate)
	markdown := comparison.RenderMarkdown()
	fmt.Print(markdown)
	if opts.out != "" {
		if err := os.WriteFile(opts.out, []byte(markdown), 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "写入报告失败: %v\n", err)
			exitCode = 1
			return
		}
	}
	if len(comparison.Regressions) > 0 {
		exitCode = 1
	}
}

// loadEvalRun 读取评测结果，支持 latest 简写
func loadEvalRun(store *eval.Store, id string) *eval.Run {
	if strings.EqualFold(strings.TrimSpace(id), "latest") {
		return store.Latest()
	}
	run, err := store.Get(id)
	if err != nil {
		return nil
	}
	return run
}

// printEvalRun 打印单轮评测摘要
func printEvalRun(run *eval.Run) {
	fmt.Printf("评测 %s · 模型 %s · 通过 %d/%d（%.1f%%）· 得分 %d/%d · 耗时 %dms\n",
		run.ID, run.Model, run.Passed, run.Total, run.PassRate, run.TotalScore, run.MaxScore, run.ElapsedMS)
	for _, item := range run.Results {
		status := "✅"
		if !item.Passed {
			status = "❌"
		}
		fmt.Printf("  %s %-24s [%s] %d/%d", status, item.ID, item.Category, item.Score, item.MaxScore)
		if item.Error != "" {
			fmt.Printf(" 错误: %s", item.Error)
		}
		fmt.Println()
	}
}

// evalToolSetVersion 用工具名集合算一个短指纹，用于对比工具集是否变化
func evalToolSetVersion(toolbox *mcp.Server) string {
	specs := toolbox.Specs()
	names := make([]string, 0, len(specs))
	for _, spec := range specs {
		names = append(names, spec.Name)
	}
	data, _ := json.Marshal(names)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:6])
}

// firstNonEmptyString 取第一个非空字符串
func firstNonEmptyString(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}
