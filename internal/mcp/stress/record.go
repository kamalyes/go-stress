/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 02:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 02:00:00
 * @FilePath: \go-stress\mcp\stress\record.go
 * @Description: 流量录制代理工具：查看/开关录制、分析已录流量、把录制结果一键发压
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package stress

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/internal/mcp/core"
)

// registerRecordTools 注册录制代理相关工具
//
// 合成一个 action 入口而不是拆成 6 个工具：工具列表越长模型选错概率越高，
// 用户说的「录制/抓包/代理」都能落到同一个工具上
func registerRecordTools(s *core.Registry) {
	s.Add(&core.Tool{
		Name: "stress_record",
		Description: "流量录制代理：action 取 status（状态与最近请求）/ start / stop / clear / " +
			"analyze（分析已录流量，给出步骤链与变量候选）/ run（把录制结果转成配置并直接发压）/ ca（根证书下载与安装）" +
			"用户说「录制、抓包、代理、把刚才录的接口压一下」时直接用本工具，不要让用户去控制台点",
		InputSchema: core.Object(map[string]any{
			"action": core.Prop("string",
				"status（默认）/ start / stop / clear / analyze / run / ca"),
			"master": core.Prop("string", "Master 地址；留空读 GO_STRESS_MASTER_URL"),
			"order":  core.ArrayProp("integer", "analyze/run 的执行顺序（录制下标，0 起）；留空沿用录制顺序"),
			"variables": map[string]any{
				"type":        "array",
				"description": "run 时的变量注入配置，结构同 stress_har_build_config 的 variables",
				"items":       map[string]any{"type": "object"},
			},
			"concurrency":  core.Prop("integer", "run 时覆盖并发数；留空用转换默认值"),
			"duration":     core.Prop("string", "run 时覆盖压测时长，如 30s / 2m；留空用转换默认值"),
			"slaves":       core.ArrayProp("string", "run 时指定 Slave ID；留空用全部健康节点"),
			"region":       core.Prop("string", "run 时按区域挑节点；与 slaves 二选一"),
			"wait_seconds": core.Prop("integer", "run 后等待并回收首段指标（QPS/成功率/P95）的秒数，0-60，默认 8"),
			"dry_run":      core.Prop("boolean", "run 时 true 只返回转换结果，不建任务"),
		}),
		Call: core.Bind(s, recordTool),
	})
}

// recordInput stress_record 入参
type recordInput struct {
	Action      string                     `json:"action"`
	Master      string                     `json:"master"`
	Order       []int                      `json:"order"`
	Variables   []config.HARVariableChoice `json:"variables"`
	Concurrency uint64                     `json:"concurrency"`
	Duration    string                     `json:"duration"`
	Slaves      []string                   `json:"slaves"`
	Region      string                     `json:"region"`
	WaitSeconds int                        `json:"wait_seconds"`
	DryRun      bool                       `json:"dry_run"`
}

func recordTool(_ *core.Registry, ctx context.Context, args json.RawMessage) (any, error) {
	var in recordInput
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, fmt.Errorf("参数解析失败: %w", err)
	}

	base := clusterMasterURL(in.Master)
	action := strings.ToLower(strings.TrimSpace(in.Action))
	if action == "" {
		action = "status"
	}

	switch action {
	case "status":
		return recordStatus(ctx, base)
	case "start", "stop", "clear":
		return recordControl(ctx, base, action)
	case "ca":
		return recordCA(ctx, base)
	case "analyze":
		return recordAnalyze(ctx, base, in)
	case "run", "import_run":
		return recordRun(ctx, base, in)
	default:
		return nil, fmt.Errorf("未知 action %q：支持 status / start / stop / clear / analyze / run / ca", in.Action)
	}
}

// recordEnvelope 解包 Master 录制接口的 {"status": {...}}，兼容直接平铺字段的返回
func recordEnvelope(raw map[string]any) map[string]any {
	if nested := clusterMap(raw["status"]); nested != nil {
		return nested
	}
	return raw
}

// recordStatus 录制状态与最近请求
func recordStatus(ctx context.Context, base string) (any, error) {
	rawStatus, err := clusterCall(ctx, http.MethodGet, base+"/api/v1/record/status", nil)
	if err != nil {
		return nil, recordHint(err)
	}
	status := recordEnvelope(rawStatus)

	result := map[string]any{
		"master":    base,
		"status":    rawStatus,
		"proxy":     status["addr"],
		"ca_url":    base + "/api/v1/record/ca",
		"recent":    status["recent"],
		"entries":   status["entries"],
		"enabled":   status["enabled"],
		"cert_path": status["cert_path"],
	}
	if count := clusterNumber(status, "entries"); count == 0 {
		result["hint"] = "还没有录到请求：把浏览器/客户端的 HTTP(S) 代理指向 " + clusterString(status, "addr") +
			"，并安装根证书 " + base + "/api/v1/record/ca（或 cert_path 里的文件），再操作一遍要压的业务"
	} else if enabled, ok := status["enabled"].(bool); ok && !enabled {
		result["hint"] = fmt.Sprintf("已录到 %d 条但录制当前是关闭的：action=start 继续录，或 action=analyze / run 直接使用已录内容",
			int(count))
	}
	return result, nil
}

// recordControl 开关录制与清空
func recordControl(ctx context.Context, base, action string) (any, error) {
	rawStatus, err := clusterCall(ctx, http.MethodPost, base+"/api/v1/record/"+action, nil)
	if err != nil {
		return nil, recordHint(err)
	}
	status := recordEnvelope(rawStatus)
	out := map[string]any{
		"master":  base,
		"action":  action,
		"status":  rawStatus,
		"entries": status["entries"],
	}
	switch action {
	case "start":
		out["hint"] = "录制已开启：浏览器代理指向 " + clusterString(status, "addr") +
			"，操作完业务后 action=analyze 看接口链，action=run 直接发压"
	case "stop":
		out["hint"] = "录制已停止（代理仍在转发）；已录内容保留，可用 action=analyze / run"
	case "clear":
		out["hint"] = "已清空录制内容"
	}
	return out, nil
}

// recordCA 返回根证书下载地址与安装步骤
func recordCA(ctx context.Context, base string) (any, error) {
	rawStatus, err := clusterCall(ctx, http.MethodGet, base+"/api/v1/record/status", nil)
	if err != nil {
		return nil, recordHint(err)
	}
	status := recordEnvelope(rawStatus)
	caURL := base + "/api/v1/record/ca"
	return map[string]any{
		"master":    base,
		"proxy":     status["addr"],
		"ca_url":    caURL,
		"cert_path": status["cert_path"],
		"steps": []string{
			"下载根证书：" + caURL,
			"macOS 双击证书导入「钥匙串 → 系统」并设为始终信任；Windows 导入「受信任的根证书颁发机构」",
			"浏览器/系统 HTTP(S) 代理指向 " + clusterString(status, "addr") + "（容器部署时用宿主机 IP）",
			"操作要压的业务，完成后 action=analyze 或 action=run",
		},
		"hint": "HTTPS 需要解密才能录制，必须安装根证书；仅内网使用",
	}, nil
}

// recordHAR 从 Master 导出已录流量为 HAR
func recordHAR(ctx context.Context, base string) ([]byte, error) {
	data, err := clusterCallRaw(ctx, http.MethodGet, base+"/api/v1/record/snapshot")
	if err != nil {
		return nil, recordHint(err)
	}
	// Master 返回 {"har":"<HAR JSON 字符串>"} 或 {"har":{...}}：解包成纯 HAR，
	// 否则下游按 log.entries 解析会永远读到 0 条，analyze/run 会把已录流量当空
	var envelope struct {
		HAR json.RawMessage `json:"har"`
	}
	if err := json.Unmarshal(data, &envelope); err == nil && len(envelope.HAR) > 0 {
		var harText string
		if err := json.Unmarshal(envelope.HAR, &harText); err == nil && harText != "" {
			return []byte(harText), nil
		}
		return envelope.HAR, nil
	}
	return data, nil
}

// harEntryCount 数一下 HAR 里录到了几条，0 条时给引导而不是让 AnalyzeHAR 报错
func harEntryCount(data []byte) int {
	var probe struct {
		Log struct {
			Entries []json.RawMessage `json:"entries"`
		} `json:"log"`
	}
	if err := json.Unmarshal(data, &probe); err != nil {
		return -1
	}
	return len(probe.Log.Entries)
}

// recordAnalyze 分析已录流量：步骤链 + 变量候选
func recordAnalyze(ctx context.Context, base string, in recordInput) (any, error) {
	har, err := recordHAR(ctx, base)
	if err != nil {
		return nil, err
	}
	if harEntryCount(har) == 0 {
		return map[string]any{
			"master": base,
			"steps":  0,
			"hint":   "录制内容里没有可压的接口：先 action=start，把代理指向录制地址后再操作业务",
			"ca_url": base + "/api/v1/record/ca",
		}, nil
	}

	analysis, err := config.AnalyzeHAR(har, in.Order, logger.NewEmptyLogger())
	if err != nil {
		return nil, fmt.Errorf("分析录制流量失败: %w", err)
	}
	if analysis == nil || len(analysis.Steps) == 0 {
		return map[string]any{
			"master": base,
			"steps":  0,
			"hint":   "录到的都是静态资源，没有可压的接口；换一个带接口请求的页面再录",
		}, nil
	}

	return map[string]any{
		"master":   base,
		"steps":    len(analysis.Steps),
		"analysis": analysis,
		"next":     "确认顺序与变量后 action=run 可直接建任务发压；要手工调 YAML 用 stress_import_run(dry_run=true)",
	}, nil
}

// recordRun 把录制结果转成配置并在 Master 建任务启动
func recordRun(ctx context.Context, base string, in recordInput) (any, error) {
	har, err := recordHAR(ctx, base)
	if err != nil {
		return nil, err
	}
	if harEntryCount(har) == 0 {
		return map[string]any{
			"master": base,
			"steps":  0,
			"error":  "录制内容里没有可压的接口，未创建任务",
			"hint":   "先 action=start 录一段业务请求，再回来 action=run",
			"ca_url": base + "/api/v1/record/ca",
		}, nil
	}

	cfg, err := config.BuildHARConfig(har, in.Order, in.Variables)
	if err != nil {
		return nil, fmt.Errorf("把录制流量转成配置失败: %w", err)
	}
	if in.Concurrency > 0 {
		cfg.Concurrency = in.Concurrency
	}
	if raw := strings.TrimSpace(in.Duration); raw != "" {
		duration, err := time.ParseDuration(raw)
		if err != nil {
			return nil, fmt.Errorf("duration 格式不对（示例 30s / 2m）: %w", err)
		}
		cfg.Duration = duration
	}

	yamlText, err := marshalYAML(cfg)
	if err != nil {
		return nil, err
	}

	result := map[string]any{
		"master":  base,
		"steps":   len(cfg.APIs),
		"yaml":    yamlText,
		"summary": summarizeConfig(cfg),
	}
	if len(cfg.APIs) == 0 {
		result["error"] = "录制内容里没有可压的接口，未创建任务"
		result["hint"] = "先 action=start 录一段业务请求，再回来 action=run"
		return result, nil
	}
	if in.DryRun {
		result["note"] = "dry_run=true：只做了转换，未在 Master 建任务"
		return result, nil
	}

	taskID, start, err := startClusterTask(ctx, base, yamlText, in.Slaves, in.Region)
	if err != nil {
		if taskID == "" {
			return nil, recordHint(err)
		}
		result["task_id"] = taskID
		result["error"] = err.Error()
		result["hint"] = "任务已创建但启动失败；用 cluster_slaves 确认节点在线，再用 cluster_status 看状态"
		return result, nil
	}

	wait := in.WaitSeconds
	if wait <= 0 {
		wait = 8
	}
	result["task_id"] = taskID
	result["slaves"] = in.Slaves
	result["region"] = in.Region
	result["start"] = start
	result["progress"] = waitClusterTask(ctx, base, taskID, wait)
	result["hint"] = "已把录制流量转成压测任务并启动；用 cluster_status(task_id) 看完整进度，cluster_stop(task_id) 可停止"
	return result, nil
}

// recordHint 给录制代理不可用的错误补上开启方式，避免用户只看到 503
func recordHint(err error) error {
	if err == nil {
		return nil
	}
	if strings.Contains(err.Error(), "503") {
		return fmt.Errorf("%w（录制代理未启用：Master 启动时加 -record-port 8899，"+
			"或设置 GO_STRESS_RECORD_PORT=8899 / GO_STRESS_RECORD_BIND 后重启）", err)
	}
	return err
}
