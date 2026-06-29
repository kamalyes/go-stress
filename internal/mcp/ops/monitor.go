/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 10:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 10:00:00
 * @FilePath: \go-stress\mcp\ops\monitor.go
 * @Description: 系统监控工具：CPU/内存/负载/磁盘/运行时长、进程排行与只读日志尾部
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package ops

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/kamalyes/go-stress/internal/mcp/core"
	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/load"
	"github.com/shirou/gopsutil/v4/mem"
)

const (
	// maxLogTailBytes 单次日志读取上限，从文件尾部倒着读
	maxLogTailBytes = 512 << 10
	// sensitiveSuffixes 这些文件不通过日志工具读取，避免把密钥带进上下文
	sensitiveSuffixes = ".key .pem .p12 .pfx id_rsa id_ed25519 id_ecdsa"
)

func registerMonitorTools(s *core.Registry) {
	s.Add(&core.Tool{
		Name: "ops_system_metrics",
		Description: "读取本机系统指标：CPU 核数与使用率、负载、内存与 Swap、各挂载点磁盘占用、运行时长" +
			"排查「机器是不是被压满」「磁盘是不是满了」「内存是否泄漏」时先看它",
		InputSchema: core.Object(map[string]any{
			"mounts": core.Prop("boolean", "是否返回全部挂载点，默认只返回根分区与数据盘"),
		}),
		Call: systemMetricsTool,
	})

	s.Add(&core.Tool{
		Name: "ops_process_top",
		Description: "按 CPU 或内存列出占用最高的进程（PID、父 PID、CPU%、内存%、RSS、运行时长、命令）" +
			"定位「谁把机器打满」时用它",
		InputSchema: core.Object(map[string]any{
			"sort":  core.Prop("string", "cpu 或 mem，默认 cpu"),
			"limit": core.Prop("integer", "返回条数，默认 15，上限 50"),
		}),
		Call: processTopTool,
	})

	s.Add(&core.Tool{
		Name: "ops_log_tail",
		Description: "读取日志文件尾部若干行，支持关键字过滤（只读，最多读末尾 512KB）" +
			"查看 systemd / k3s / 应用日志时用它，不要用 shell_run cat 整个文件",
		InputSchema: core.Object(map[string]any{
			"path":  core.Prop("string", "日志文件绝对或相对路径，如 /var/log/syslog"),
			"lines": core.Prop("integer", "返回末尾多少行，默认 100，上限 2000"),
			"grep":  core.Prop("string", "只保留包含该关键字的行"),
		}, "path"),
		Call: core.Bind(s, logTailTool),
	})
}

func systemMetricsTool(_ context.Context, args json.RawMessage) (any, error) {
	var in struct {
		Mounts bool `json:"mounts"`
	}
	_ = json.Unmarshal(args, &in)

	report := map[string]any{"ok": true}

	if logical, err := cpu.Counts(true); err == nil {
		report["cpu_logical"] = logical
	}
	if physical, err := cpu.Counts(false); err == nil {
		report["cpu_physical"] = physical
	}
	if percent, err := cpu.Percent(300*time.Millisecond, false); err == nil && len(percent) > 0 {
		report["cpu_percent"] = round1(percent[0])
	}
	if average, err := load.Avg(); err == nil {
		report["load"] = map[string]any{
			"1m":  round1(average.Load1),
			"5m":  round1(average.Load5),
			"15m": round1(average.Load15),
		}
	}

	if vm, err := mem.VirtualMemory(); err == nil {
		report["memory"] = map[string]any{
			"total_mb":     toMB(vm.Total),
			"used_mb":      toMB(vm.Used),
			"available_mb": toMB(vm.Available),
			"used_percent": round1(vm.UsedPercent),
		}
	}
	if swap, err := mem.SwapMemory(); err == nil && swap.Total > 0 {
		report["swap"] = map[string]any{
			"total_mb":     toMB(swap.Total),
			"used_mb":      toMB(swap.Used),
			"used_percent": round1(swap.UsedPercent),
		}
	}

	report["disks"] = diskUsage(in.Mounts)

	if info, err := host.Info(); err == nil {
		report["host"] = map[string]any{
			"hostname":     info.Hostname,
			"os":           info.Platform + " " + info.PlatformVersion,
			"kernel":       info.KernelVersion,
			"arch":         info.KernelArch,
			"uptime_hours": round1(float64(info.Uptime) / 3600),
		}
	}
	report["summary"] = metricsSummary(report)
	return report, nil
}

// diskUsage 汇总挂载点占用；默认只看真实磁盘
func diskUsage(all bool) []map[string]any {
	partitions, err := disk.Partitions(false)
	if err != nil {
		return nil
	}
	out := make([]map[string]any, 0, len(partitions))
	for _, partition := range partitions {
		switch partition.Fstype {
		case "devfs", "autofs", "overlay", "tmpfs", "squashfs":
			if !all {
				continue
			}
		}
		usage, err := disk.Usage(partition.Mountpoint)
		if err != nil {
			continue
		}
		if !all && usage.Total < 1<<30 {
			// 小分区（引导分区、容器挂载）默认不返回，避免噪音
			continue
		}
		out = append(out, map[string]any{
			"mount":        partition.Mountpoint,
			"device":       partition.Device,
			"fstype":       partition.Fstype,
			"total_gb":     round1(float64(usage.Total) / (1 << 30)),
			"used_gb":      round1(float64(usage.Used) / (1 << 30)),
			"used_percent": round1(usage.UsedPercent),
		})
	}
	return out
}

// metricsSummary 给一句话结论，优先报磁盘与内存异常
func metricsSummary(report map[string]any) string {
	parts := make([]string, 0, 3)
	if disks, ok := report["disks"].([]map[string]any); ok {
		for _, item := range disks {
			if percent, ok := item["used_percent"].(float64); ok && percent >= 85 {
				parts = append(parts, fmt.Sprintf("%v 已用 %.0f%%", item["mount"], percent))
			}
		}
	}
	if memory, ok := report["memory"].(map[string]any); ok {
		if percent, ok := memory["used_percent"].(float64); ok && percent >= 85 {
			parts = append(parts, fmt.Sprintf("内存已用 %.0f%%", percent))
		}
	}
	if cpuPercent, ok := report["cpu_percent"].(float64); ok && cpuPercent >= 85 {
		parts = append(parts, fmt.Sprintf("CPU 已用 %.0f%%", cpuPercent))
	}
	if len(parts) == 0 {
		return "CPU、内存与磁盘均处于正常水位"
	}
	return strings.Join(parts, "；")
}

func processTopTool(ctx context.Context, args json.RawMessage) (any, error) {
	var in struct {
		Sort  string `json:"sort"`
		Limit int    `json:"limit"`
	}
	_ = json.Unmarshal(args, &in)
	limit := clampLimit(in.Limit, 15, 50)
	sortBy := strings.ToLower(strings.TrimSpace(in.Sort))

	var psArgs []string
	if runtime.GOOS == "darwin" {
		psArgs = []string{"-Ao", "pid,ppid,pcpu,pmem,rss,etime,comm"}
		if sortBy == "mem" {
			psArgs = append(psArgs, "-m")
		} else {
			psArgs = append(psArgs, "-r")
		}
	} else {
		psArgs = []string{"-eo", "pid,ppid,pcpu,pmem,rss,etime,comm"}
		if sortBy == "mem" {
			psArgs = append(psArgs, "--sort=-pmem")
		} else {
			psArgs = append(psArgs, "--sort=-pcpu")
		}
	}

	result := runCommand(ctx, 10*time.Second, "ps", psArgs...)
	lines := splitNonEmptyLines(result.Stdout)
	if len(lines) > 0 && len(lines) > limit+1 {
		lines = lines[:limit+1]
	}
	return map[string]any{
		"ok":        result.ExitCode == 0,
		"sort":      firstNonEmpty(sortBy, "cpu"),
		"header":    firstLine(lines),
		"processes": dropFirst(lines),
		"count":     len(dropFirst(lines)),
		"error":     strings.TrimSpace(result.Stderr),
	}, nil
}

func logTailTool(s *core.Registry, _ context.Context, args json.RawMessage) (any, error) {
	var in struct {
		Path  string `json:"path"`
		Lines int    `json:"lines"`
		Grep  string `json:"grep"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, fmt.Errorf("参数解析失败: %w", err)
	}
	path := strings.TrimSpace(in.Path)
	if path == "" {
		return nil, fmt.Errorf("path 不能为空")
	}
	if !filepath.IsAbs(path) {
		resolved, err := s.ResolvePath(path)
		if err != nil {
			return nil, fmt.Errorf("解析日志路径失败: %w", err)
		}
		path = resolved
	}
	lower := strings.ToLower(path)
	for _, suffix := range strings.Fields(sensitiveSuffixes) {
		if strings.HasSuffix(lower, suffix) {
			return nil, fmt.Errorf("拒绝读取疑似密钥文件: %s", path)
		}
	}
	limit := clampLimit(in.Lines, 100, 2000)

	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("打开日志失败: %w", err)
	}
	defer func() { _ = file.Close() }()

	info, err := file.Stat()
	if err != nil {
		return nil, fmt.Errorf("读取日志信息失败: %w", err)
	}
	if info.IsDir() {
		return nil, fmt.Errorf("%s 是目录，请指定日志文件", path)
	}

	offset := info.Size() - maxLogTailBytes
	if offset < 0 {
		offset = 0
	}
	if _, err := file.Seek(offset, io.SeekStart); err != nil {
		return nil, fmt.Errorf("定位日志末尾失败: %w", err)
	}
	data, err := io.ReadAll(file)
	if err != nil {
		return nil, fmt.Errorf("读取日志失败: %w", err)
	}

	lines := strings.Split(string(data), "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		// 文件以换行结尾时 Split 会多出一个空串
		lines = lines[:len(lines)-1]
	}
	if offset > 0 && len(lines) > 0 {
		// 从中间读起时首行可能是半行，丢掉
		lines = lines[1:]
	}
	if keyword := strings.TrimSpace(in.Grep); keyword != "" {
		kept := make([]string, 0, len(lines))
		for _, line := range lines {
			if strings.Contains(line, keyword) {
				kept = append(kept, line)
			}
		}
		lines = kept
	}
	if len(lines) > limit {
		lines = lines[len(lines)-limit:]
	}
	return map[string]any{
		"ok":         true,
		"path":       path,
		"lines":      lines,
		"count":      len(lines),
		"size_bytes": info.Size(),
		"truncated":  offset > 0,
	}, nil
}

// 小工具：单位与取整

func toMB(value uint64) float64 { return round1(float64(value) / (1 << 20)) }

func round1(value float64) float64 {
	rounded, _ := strconv.ParseFloat(strconv.FormatFloat(value, 'f', 1, 64), 64)
	return rounded
}

func firstLine(lines []string) string {
	if len(lines) == 0 {
		return ""
	}
	return lines[0]
}

func dropFirst(lines []string) []string {
	if len(lines) <= 1 {
		return []string{}
	}
	return lines[1:]
}
