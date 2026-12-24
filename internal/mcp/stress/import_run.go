/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 01:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 01:00:00
 * @FilePath: \go-stress\mcp\stress\import_run.go
 * @Description: 自动识别 HAR / JMeter .jmx / YAML / JSON / curl，转成配置后直接在 Master 建任务并启动
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package stress

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/internal/mcp/core"
)

// registerImportRunTool 注册「识别内容 → 建任务 → 开跑」一体化工具
func registerImportRunTool(s *core.Registry) {
	s.Add(&core.Tool{
		Name: "stress_import_run",
		Description: "自动识别 HAR / JMeter .jmx / YAML / JSON / curl 内容，转换成 go-stress 配置，" +
			"在 Master 上创建任务并立即启动用户贴了 HAR 或 JMX 并说「压一下 / 跑压测」时直接用这个工具；" +
			"只想先看转换结果就传 dry_run=trueJMX 有会改变负载的元素时需 allow_lossy=true",
		InputSchema: core.Object(map[string]any{
			"content": core.Prop("string", "HAR/JMX/YAML/JSON/curl 全文"),
			"path":    core.Prop("string", "文件路径；与 content 二选一"),
			"format":  core.Prop("string", "har / jmx / yaml / json / curl；留空自动识别"),
			"order":   core.ArrayProp("integer", "HAR 执行顺序：元素是录制顺序下标（0 起）；留空沿用文件顺序"),
			"variables": map[string]any{
				"type":        "array",
				"description": "HAR 变量注入配置，结构同 stress_har_build_config 的 variables",
				"items":       map[string]any{"type": "object"},
			},
			"allow_lossy": core.Prop("boolean", "JMX 存在会改变负载模型的元素时，true 表示继续导入"),
			"master":      core.Prop("string", "Master 地址；留空读 GO_STRESS_MASTER_URL"),
			"slaves":      core.ArrayProp("string", "指定 Slave ID 列表；留空用全部健康节点"),
			"region":      core.Prop("string", "按区域挑选节点；与 slaves 二选一"),
			"dry_run":     core.Prop("boolean", "true 时只做识别与转换，不在 Master 建任务"),
			"wait_seconds": core.Prop("integer",
				"启动后等待并回收首段指标（QPS/成功率/P95）的秒数，0-60，默认 0；"+
					"只想快速验证链路是否通时传 5-10"),
		}),
		Call: core.Bind(s, importRunTool),
	})
}

// importRunInput stress_import_run 入参
type importRunInput struct {
	Content     string                     `json:"content"`
	Path        string                     `json:"path"`
	Format      string                     `json:"format"`
	Order       []int                      `json:"order"`
	Variables   []config.HARVariableChoice `json:"variables"`
	AllowLossy  bool                       `json:"allow_lossy"`
	Master      string                     `json:"master"`
	Slaves      []string                   `json:"slaves"`
	Region      string                     `json:"region"`
	DryRun      bool                       `json:"dry_run"`
	WaitSeconds int                        `json:"wait_seconds"`
}

func importRunTool(s *core.Registry, ctx context.Context, args json.RawMessage) (any, error) {
	var in importRunInput
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, fmt.Errorf("参数解析失败: %w", err)
	}
	text, err := s.ReadText(in.Content, in.Path, "content")
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(text) == "" {
		return nil, fmt.Errorf("content 不能为空")
	}

	format := detectImportFormat(text, in.Format)
	cfg, report, err := buildImportedConfig(text, format, in)
	if err != nil {
		return nil, err
	}
	yamlText, err := marshalYAML(cfg)
	if err != nil {
		return nil, err
	}

	result := map[string]any{
		"format":  format,
		"yaml":    yamlText,
		"summary": summarizeConfig(cfg),
	}
	if report != "" {
		result["report"] = report
	}
	if in.DryRun {
		result["note"] = "dry_run=true：只做了识别与转换，未在 Master 建任务"
		return result, nil
	}
	if !hasConfigTarget(cfg) {
		result["error"] = "转换结果没有可用请求目标（apis/url/host/topic/command 均为空），未创建任务"
		return result, nil
	}

	// 复用 cluster_run 的建任务 + 启动链路，保证多条入口行为一致
	base := clusterMasterURL(in.Master)
	taskID, start, err := startClusterTask(ctx, base, yamlText, in.Slaves, in.Region)
	if err != nil {
		if taskID == "" {
			return nil, err
		}
		result["task_id"] = taskID
		result["error"] = err.Error()
		result["hint"] = "任务已创建但启动失败；先用 cluster_slaves 确认节点在线，再用 cluster_status 看任务状态"
		return result, nil
	}

	result["master"] = base
	result["task_id"] = taskID
	result["slaves"] = in.Slaves
	result["region"] = in.Region
	result["start"] = start
	if progress := waitClusterTask(ctx, base, taskID, in.WaitSeconds); progress != nil {
		result["progress"] = progress
	}
	result["hint"] = "已开始发压，用 cluster_status(task_id) 看进度与 QPS，cluster_stop(task_id) 可停止"
	return result, nil
}

// detectImportFormat 识别内容格式：显式指定优先，否则按内容特征判断
func detectImportFormat(text, requested string) string {
	if format := strings.ToLower(strings.TrimSpace(requested)); format != "" && format != "auto" {
		return format
	}

	trimmed := strings.TrimSpace(text)
	lower := strings.ToLower(trimmed)
	switch {
	case strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "["):
		var probe struct {
			Log struct {
				Entries []json.RawMessage `json:"entries"`
			} `json:"log"`
		}
		if json.Unmarshal([]byte(trimmed), &probe) == nil && len(probe.Log.Entries) > 0 {
			return "har"
		}
		return "json"
	case strings.HasPrefix(trimmed, "<"):
		if strings.Contains(lower, "jmeter") {
			return "jmx"
		}
		return "xml"
	case strings.HasPrefix(lower, "curl "):
		return "curl"
	default:
		return "yaml"
	}
}

// applyConfigDefaults 给导入得到的裸配置补齐最小可运行负载参数：
// 不加的话 curl/HAR 等转换结果并发与请求数都是 0，直接建任务会被配置校验拒绝。
func applyConfigDefaults(cfg *config.Config) {
	if cfg == nil {
		return
	}
	def := config.DefaultConfig()
	if strings.TrimSpace(string(cfg.Protocol)) == "" {
		cfg.Protocol = def.Protocol
	}
	if cfg.Concurrency == 0 {
		cfg.Concurrency = def.Concurrency
	}
	if cfg.Requests == 0 && cfg.Duration <= 0 {
		cfg.Requests = def.Requests
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = def.Timeout
	}
	if cfg.Protocol == config.ProtocolHTTP && strings.TrimSpace(cfg.Method) == "" && strings.TrimSpace(cfg.URL) != "" {
		cfg.Method = def.Method
	}
}

// hasConfigTarget 判断配置是否存在可跑的请求目标（单请求或 apis 至少一个）
func hasConfigTarget(cfg *config.Config) bool {
	if cfg == nil {
		return false
	}
	if len(cfg.APIs) > 0 {
		return true
	}
	return strings.TrimSpace(cfg.URL) != "" ||
		strings.TrimSpace(cfg.Host) != "" ||
		strings.TrimSpace(cfg.Topic) != "" ||
		strings.TrimSpace(cfg.Command) != ""
}

// buildImportedConfig 按格式转成 go-stress 配置，并带回转换报告
func buildImportedConfig(text, format string, in importRunInput) (*config.Config, string, error) {
	switch format {
	case "har":
		cfg, err := config.BuildHARConfig([]byte(text), in.Order, in.Variables)
		if err != nil {
			return nil, "", fmt.Errorf("解析 HAR 失败: %w", err)
		}
		applyConfigDefaults(cfg)
		return cfg, "", nil
	case "jmx":
		cfg, report, err := config.LoadJMeterPlanBytes([]byte(text), "inline", in.AllowLossy)
		if err != nil {
			return nil, "", err
		}
		applyConfigDefaults(cfg)
		reportText := ""
		if report != nil {
			reportText = report.String()
		}
		return cfg, reportText, nil
	case "curl":
		cfg, err := config.NewCurlParser(text, logger.NewEmptyLogger())
		if err != nil {
			return nil, "", fmt.Errorf("解析 curl 失败: %w", err)
		}
		applyConfigDefaults(cfg)
		return cfg, "", nil
	case "yaml", "yml", "json":
		cfg, err := loadConfigText(text, formatForLoader(format))
		if err != nil {
			return nil, "", err
		}
		applyConfigDefaults(cfg)
		return cfg, "", nil
	default:
		return nil, "", fmt.Errorf("不支持的内容格式 %q：请传 har / jmx / yaml / json / curl", format)
	}
}

// formatForLoader 归一化加载器支持的格式名
func formatForLoader(format string) string {
	if format == "yml" {
		return "yaml"
	}
	return format
}
