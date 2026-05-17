/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 10:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 10:00:00
 * @FilePath: \go-stress\mcp\ops\cluster.go
 * @Description: k3s / Kubernetes 运维工具：集群概览、资源列表、事件、日志与 describe（只读）
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package ops

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/kamalyes/go-stress/internal/mcp/core"
)

// selectorPattern label selector 允许的字符（= , . _ / -）
var selectorPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9=,._/\-]{0,252}$`)

// k8sKinds 允许查询的资源类型白名单
var k8sKinds = map[string]bool{
	"pods": true, "nodes": true, "deployments": true, "statefulsets": true,
	"daemonsets": true, "replicasets": true, "jobs": true, "cronjobs": true,
	"services": true, "endpoints": true, "ingresses": true, "configmaps": true,
	"persistentvolumes": true, "persistentvolumeclaims": true, "namespaces": true,
}

func registerClusterTools(s *core.Registry) {
	s.Add(&core.Tool{
		Name: "ops_k8s_overview",
		Description: "查看当前 Kubernetes / k3s 集群概览：kubeconfig 上下文、版本、节点列表与就绪状态、" +
			"Pending 与 Failed 的 Pod排查「集群是不是挂了」「节点是否 NotReady」时先用它，只读",
		InputSchema: core.Object(map[string]any{
			"context":   core.Prop("string", "kubeconfig 上下文，留空用当前上下文"),
			"namespace": core.Prop("string", "只统计该命名空间的异常 Pod，留空看全部"),
		}),
		Call: k8sOverviewTool,
	})

	s.Add(&core.Tool{
		Name: "ops_k8s_resources",
		Description: "按类型列出集群资源：pods / nodes / deployments / statefulsets / daemonsets / jobs / " +
			"services / ingresses / configmaps 等，支持命名空间、label selector 与 wide 输出只读",
		InputSchema: core.Object(map[string]any{
			"kind":           core.Prop("string", "资源类型：pods/nodes/deployments/services/... 默认 pods"),
			"namespace":      core.Prop("string", "命名空间，留空用 default；all_namespaces=true 时忽略"),
			"name":           core.Prop("string", "只看某个资源名"),
			"selector":       core.Prop("string", "label selector，如 app=api,tier=web"),
			"all_namespaces": core.Prop("boolean", "跨全部命名空间"),
			"wide":           core.Prop("boolean", "是否输出 wide 列（IP、节点等）"),
			"limit":          core.Prop("integer", "最多返回多少行，默认 100，上限 500"),
		}),
		Call: k8sResourcesTool,
	})

	s.Add(&core.Tool{
		Name: "ops_k8s_events",
		Description: "查看集群事件，默认跨命名空间并按时间倒序，可分页看最近的告警排查 Pod 起不来、" +
			"镜像拉取失败、探针失败时用它只读",
		InputSchema: core.Object(map[string]any{
			"namespace":     core.Prop("string", "命名空间，留空看全部"),
			"warnings_only": core.Prop("boolean", "只看 Warning 事件，默认 true"),
			"limit":         core.Prop("integer", "最多返回多少行，默认 50，上限 200"),
		}),
		Call: k8sEventsTool,
	})

	s.Add(&core.Tool{
		Name: "ops_k8s_logs",
		Description: "拉取 Pod 日志尾部，支持指定容器、上一轮实例、时间窗口与关键字过滤" +
			"Pod 崩溃重启时用 previous=true 看上一次的日志只读",
		InputSchema: core.Object(map[string]any{
			"pod":       core.Prop("string", "Pod 名称"),
			"namespace": core.Prop("string", "命名空间，留空用 default"),
			"container": core.Prop("string", "容器名，留空取 Pod 唯一容器"),
			"tail":      core.Prop("integer", "最多多少行，默认 200，上限 2000"),
			"previous":  core.Prop("boolean", "看上一次容器实例的日志"),
			"since":     core.Prop("string", "时间窗口，如 10m / 1h"),
			"grep":      core.Prop("string", "只保留包含该关键字的行"),
		}, "pod"),
		Call: k8sLogsTool,
	})

	s.Add(&core.Tool{
		Name:        "ops_k8s_describe",
		Description: "describe 单个资源，返回完整状态、事件与配置排查 Pod 调度、Service 端点、PVC 挂载问题时用它只读",
		InputSchema: core.Object(map[string]any{
			"kind":      core.Prop("string", "资源类型，如 pod / deployment / service / node"),
			"name":      core.Prop("string", "资源名称"),
			"namespace": core.Prop("string", "命名空间，集群级资源可留空"),
		}, "kind", "name"),
		Call: k8sDescribeTool,
	})
}

// kubectlCommand 优先 kubectl，其次 k3s 自带的 kubectl 子命令
func kubectlCommand() (string, []string, error) {
	if path, err := exec.LookPath("kubectl"); err == nil {
		return path, nil, nil
	}
	if path, err := exec.LookPath("k3s"); err == nil {
		return path, []string{"kubectl"}, nil
	}
	return "", nil, fmt.Errorf("未找到 kubectl 或 k3s：请先安装 kubectl 并配置 kubeconfig")
}

// k8sArgs 组装带上下文与超时的基础参数
func k8sArgs(prefix []string, kubeContext string) []string {
	args := append([]string{}, prefix...)
	if strings.TrimSpace(kubeContext) != "" {
		args = append(args, "--context", strings.TrimSpace(kubeContext))
	}
	return append(args, "--request-timeout=8s")
}

// runKubectl 执行一条 kubectl 命令
func runKubectl(ctx context.Context, timeout time.Duration, kubeContext string, args ...string) (commandResult, error) {
	binary, prefix, err := kubectlCommand()
	if err != nil {
		return commandResult{}, err
	}
	full := append(k8sArgs(prefix, kubeContext), args...)
	return runCommand(ctx, timeout, binary, full...), nil
}

func k8sOverviewTool(ctx context.Context, args json.RawMessage) (any, error) {
	var in struct {
		Context   string `json:"context"`
		Namespace string `json:"namespace"`
	}
	_ = json.Unmarshal(args, &in)

	current, err := runKubectl(ctx, 8*time.Second, in.Context, "config", "current-context")
	if err != nil {
		return clusterUnavailable(err), nil
	}
	if current.ExitCode != 0 {
		return clusterUnavailable(fmt.Errorf("%s", strings.TrimSpace(current.Stderr))), nil
	}

	report := map[string]any{
		"ok":      true,
		"context": strings.TrimSpace(current.Stdout),
	}

	if version, versionErr := runKubectl(ctx, 10*time.Second, in.Context, "version", "--output=yaml"); versionErr == nil {
		report["version"] = strings.TrimSpace(version.Stdout + version.Stderr)
	}

	if nodes, nodesErr := runKubectl(ctx, 12*time.Second, in.Context,
		"get", "nodes", "-o", "wide", "--no-headers"); nodesErr == nil {
		lines := splitNonEmptyLines(nodes.Stdout)
		report["nodes"] = lines
		report["nodes_total"] = len(lines)
		notReady := make([]string, 0)
		for _, line := range lines {
			fields := strings.Fields(line)
			if len(fields) > 1 && !strings.Contains(fields[1], "Ready") {
				notReady = append(notReady, fields[0]+"（"+fields[1]+"）")
			}
		}
		report["nodes_not_ready"] = notReady
	}

	report["pending_pods"] = abnormalPods(ctx, in.Context, in.Namespace, "Pending")
	report["failed_pods"] = abnormalPods(ctx, in.Context, in.Namespace, "Failed")
	report["summary"] = overviewSummary(report)
	return report, nil
}

// abnormalPods 查询指定阶段的 Pod，最多返回 30 行
func abnormalPods(ctx context.Context, kubeContext, namespace, phase string) []string {
	args := []string{"get", "pods"}
	if strings.TrimSpace(namespace) == "" {
		args = append(args, "-A")
	} else {
		args = append(args, "-n", strings.TrimSpace(namespace))
	}
	args = append(args, "--field-selector=status.phase="+phase, "-o", "wide", "--no-headers")
	result, err := runKubectl(ctx, 12*time.Second, kubeContext, args...)
	if err != nil {
		return nil
	}
	lines := splitNonEmptyLines(result.Stdout)
	if len(lines) > 30 {
		lines = lines[:30]
	}
	return lines
}

// overviewSummary 给模型一句可读结论
func overviewSummary(report map[string]any) string {
	notReady, _ := report["nodes_not_ready"].([]string)
	pending, _ := report["pending_pods"].([]string)
	failed, _ := report["failed_pods"].([]string)
	total, _ := report["nodes_total"].(int)
	if total == 0 {
		return "未读到节点列表，集群可能不可达"
	}
	if len(notReady) == 0 && len(pending) == 0 && len(failed) == 0 {
		return fmt.Sprintf("%d 个节点全部就绪，没有异常 Pod", total)
	}
	return fmt.Sprintf("%d 个节点中 %d 个未就绪，Pending %d 个、Failed %d 个",
		total, len(notReady), len(pending), len(failed))
}

func clusterUnavailable(err error) map[string]any {
	return map[string]any{
		"ok":        false,
		"available": false,
		"error":     err.Error(),
		"hint":      "确认已安装 kubectl（或 k3s）并配置 kubeconfig；集群不可达时先检查网络与证书",
	}
}

func k8sResourcesTool(ctx context.Context, args json.RawMessage) (any, error) {
	var in struct {
		Kind          string `json:"kind"`
		Namespace     string `json:"namespace"`
		Name          string `json:"name"`
		Selector      string `json:"selector"`
		AllNamespaces bool   `json:"all_namespaces"`
		Wide          bool   `json:"wide"`
		Limit         int    `json:"limit"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, fmt.Errorf("参数解析失败: %w", err)
	}

	kind := strings.ToLower(strings.TrimSpace(in.Kind))
	if kind == "" {
		kind = "pods"
	}
	if !k8sKinds[kind] {
		return nil, fmt.Errorf("不支持的资源类型 %q；可用：pods/nodes/deployments/statefulsets/daemonsets/jobs/services/ingresses/configmaps 等", in.Kind)
	}
	namespace, err := sanitizeIdent(in.Namespace, "namespace")
	if err != nil {
		return nil, err
	}
	name, err := sanitizeIdent(in.Name, "name")
	if err != nil {
		return nil, err
	}
	selector := strings.TrimSpace(in.Selector)
	if selector != "" && !selectorPattern.MatchString(selector) {
		return nil, fmt.Errorf("selector 含非法字符: %q", in.Selector)
	}
	limit := clampLimit(in.Limit, 100, 500)

	command := []string{"get", kind}
	if name != "" {
		command = append(command, name)
	}
	switch {
	case in.AllNamespaces:
		command = append(command, "-A")
	case namespace != "":
		command = append(command, "-n", namespace)
	}
	if selector != "" {
		command = append(command, "-l", selector)
	}
	if in.Wide {
		command = append(command, "-o", "wide")
	}
	command = append(command, "--no-headers")

	result, err := runKubectl(ctx, 20*time.Second, "", command...)
	if err != nil {
		return clusterUnavailable(err), nil
	}
	lines := splitNonEmptyLines(result.Stdout)
	total := len(lines)
	if total > limit {
		lines = lines[:limit]
	}
	return map[string]any{
		"ok":        result.ExitCode == 0,
		"kind":      kind,
		"items":     lines,
		"count":     total,
		"truncated": total > limit,
		"stderr":    strings.TrimSpace(result.Stderr),
		"exit_code": result.ExitCode,
	}, nil
}

func k8sEventsTool(ctx context.Context, args json.RawMessage) (any, error) {
	var in struct {
		Namespace    string `json:"namespace"`
		WarningsOnly *bool  `json:"warnings_only"`
		Limit        int    `json:"limit"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, fmt.Errorf("参数解析失败: %w", err)
	}
	namespace, err := sanitizeIdent(in.Namespace, "namespace")
	if err != nil {
		return nil, err
	}
	if in.WarningsOnly == nil {
		enabled := true
		in.WarningsOnly = &enabled
	}
	limit := clampLimit(in.Limit, 50, 200)

	command := []string{"get", "events"}
	if namespace == "" {
		command = append(command, "-A")
	} else {
		command = append(command, "-n", namespace)
	}
	command = append(command, "--sort-by=.lastTimestamp", "--no-headers")

	result, err := runKubectl(ctx, 20*time.Second, "", command...)
	if err != nil {
		return clusterUnavailable(err), nil
	}

	lines := splitNonEmptyLines(result.Stdout)
	filtered := make([]string, 0, len(lines))
	for _, line := range lines {
		if *in.WarningsOnly && !strings.Contains(line, "Warning") {
			continue
		}
		filtered = append(filtered, line)
	}
	// 倒序取最近的 limit 条
	if len(filtered) > limit {
		filtered = filtered[len(filtered)-limit:]
	}
	return map[string]any{
		"ok":            result.ExitCode == 0,
		"events":        filtered,
		"count":         len(filtered),
		"warnings_only": *in.WarningsOnly,
		"stderr":        strings.TrimSpace(result.Stderr),
	}, nil
}

func k8sLogsTool(ctx context.Context, args json.RawMessage) (any, error) {
	var in struct {
		Pod       string `json:"pod"`
		Namespace string `json:"namespace"`
		Container string `json:"container"`
		Tail      int    `json:"tail"`
		Previous  bool   `json:"previous"`
		Since     string `json:"since"`
		Grep      string `json:"grep"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, fmt.Errorf("参数解析失败: %w", err)
	}
	pod, err := sanitizeIdent(in.Pod, "pod")
	if err != nil {
		return nil, err
	}
	if pod == "" {
		return nil, fmt.Errorf("pod 不能为空")
	}
	namespace, err := sanitizeIdent(in.Namespace, "namespace")
	if err != nil {
		return nil, err
	}
	container, err := sanitizeIdent(in.Container, "container")
	if err != nil {
		return nil, err
	}
	command := []string{"logs", pod}
	if namespace != "" {
		command = append(command, "-n", namespace)
	}
	if container != "" {
		command = append(command, "--container", container)
	}
	command = append(command, "--tail="+strconv.Itoa(clampLimit(in.Tail, 200, 2000)))
	if in.Previous {
		command = append(command, "--previous")
	}
	if since := strings.TrimSpace(in.Since); since != "" {
		if !regexp.MustCompile(`^[0-9]+(s|m|h)$`).MatchString(since) {
			return nil, fmt.Errorf("since 只支持 30s / 10m / 2h 这种写法")
		}
		command = append(command, "--since="+since)
	}

	result, err := runKubectl(ctx, 20*time.Second, "", command...)
	if err != nil {
		return clusterUnavailable(err), nil
	}

	lines := splitNonEmptyLines(result.Stdout)
	if keyword := strings.TrimSpace(in.Grep); keyword != "" {
		kept := make([]string, 0, len(lines))
		for _, line := range lines {
			if strings.Contains(line, keyword) {
				kept = append(kept, line)
			}
		}
		lines = kept
	}
	return map[string]any{
		"ok":        result.ExitCode == 0,
		"pod":       pod,
		"lines":     lines,
		"count":     len(lines),
		"stderr":    strings.TrimSpace(result.Stderr),
		"exit_code": result.ExitCode,
	}, nil
}

func k8sDescribeTool(ctx context.Context, args json.RawMessage) (any, error) {
	var in struct {
		Kind      string `json:"kind"`
		Name      string `json:"name"`
		Namespace string `json:"namespace"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, fmt.Errorf("参数解析失败: %w", err)
	}
	kind, err := sanitizeIdent(strings.ToLower(in.Kind), "kind")
	if err != nil {
		return nil, err
	}
	name, err := sanitizeIdent(in.Name, "name")
	if err != nil {
		return nil, err
	}
	namespace, err := sanitizeIdent(in.Namespace, "namespace")
	if err != nil {
		return nil, err
	}
	if kind == "" || name == "" {
		return nil, fmt.Errorf("kind 与 name 都不能为空")
	}

	command := []string{"describe", kind + "/" + name}
	if namespace != "" {
		command = append(command, "-n", namespace)
	}
	result, err := runKubectl(ctx, 25*time.Second, "", command...)
	if err != nil {
		return clusterUnavailable(err), nil
	}
	return map[string]any{
		"ok":        result.ExitCode == 0,
		"output":    result.Stdout,
		"stderr":    strings.TrimSpace(result.Stderr),
		"exit_code": result.ExitCode,
	}, nil
}

// clampLimit 夹取返回条数
func clampLimit(value, fallback, max int) int {
	if value <= 0 {
		return fallback
	}
	if value > max {
		return max
	}
	return value
}
