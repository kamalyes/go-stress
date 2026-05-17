/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 10:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 10:00:00
 * @FilePath: \go-stress\mcp\ops\network.go
 * @Description: 网络诊断工具：连通性探测（TCP/HTTP/ICMP）与 DNS 解析
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package ops

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/kamalyes/go-stress/internal/mcp/core"
)

var (
	// lossPattern ping 输出里的丢包率
	lossPattern = regexp.MustCompile(`([0-9.]+)%\s*packet loss`)
	// rttPattern ping 输出里的平均往返时延
	rttPattern = regexp.MustCompile(`(?:rtt|round-trip|time)[^=]*=\s*([0-9.]+)\s*ms`)
)

func registerNetworkTools(s *core.Registry) {
	s.Add(&core.Tool{
		Name: "ops_net_probe",
		Description: "探测目标连通性：mode=tcp 测端口是否可连、mode=http 发一次请求看状态码与耗时、" +
			"mode=icmp 用 ping 看丢包与延迟排查「服务连不上」「端口没开」「延迟高」时用它；" +
			"抓网页或前端 bundle 也用它：mode=http 配 save_path 直接把响应完整落盘" +
			"执行环境没有 curl/wget，不要绕去用外部命令",
		InputSchema: core.Object(map[string]any{
			"target":    core.Prop("string", "主机名或地址，可带 URL，如 api.example.com 或 https://api.example.com/health"),
			"port":      core.Prop("integer", "TCP 端口；给出端口时 auto 模式走 tcp"),
			"mode":      core.Prop("string", "auto / tcp / http / icmp，默认 auto"),
			"method":    core.Prop("string", "HTTP 方法，默认 GET"),
			"path":      core.Prop("string", "HTTP 路径，如 /healthz 或 /assets/app.js"),
			"save_path": core.Prop("string", "把完整响应体保存到工作目录内的这个路径，如 tmp/app.js；不填只返回前 1KB"),
			"timeout":   core.Prop("integer", "超时秒数，默认 5，上限 30"),
		}, "target"),
		Call: core.Bind(s, netProbeTool),
	})

	s.Add(&core.Tool{
		Name: "ops_dns_lookup",
		Description: "解析域名记录：A / AAAA / CNAME / MX / TXT / NS，可指定 DNS 服务器" +
			"排查「解析到错误 IP」「DNS 污染」「内网域名不生效」时用它",
		InputSchema: core.Object(map[string]any{
			"name":   core.Prop("string", "域名，如 api.example.com"),
			"type":   core.Prop("string", "记录类型：A/AAAA/CNAME/MX/TXT/NS，默认 A"),
			"server": core.Prop("string", "DNS 服务器，如 8.8.8.8 或 8.8.8.8:53，留空用系统配置"),
		}, "name"),
		Call: dnsLookupTool,
	})
}

func netProbeTool(s *core.Registry, ctx context.Context, args json.RawMessage) (any, error) {
	var in struct {
		Target   string `json:"target"`
		Port     int    `json:"port"`
		Mode     string `json:"mode"`
		Method   string `json:"method"`
		Path     string `json:"path"`
		SavePath string `json:"save_path"`
		Timeout  int    `json:"timeout"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, fmt.Errorf("参数解析失败: %w", err)
	}
	target := strings.TrimSpace(in.Target)
	if target == "" {
		return nil, fmt.Errorf("target 不能为空")
	}
	if in.Port < 0 || in.Port > 65535 {
		return nil, fmt.Errorf("port 必须在 1-65535 之间")
	}
	timeout := time.Duration(clampLimit(in.Timeout, 5, 30)) * time.Second

	// 落盘路径限制在工作目录内：下载下来的 bundle 还要用 workspace_grep 搜
	saveLabel := strings.TrimSpace(in.SavePath)
	saveAbs := ""
	if saveLabel != "" {
		resolved, err := s.ResolvePath(saveLabel)
		if err != nil {
			return nil, err
		}
		saveAbs = resolved
	}

	mode := strings.ToLower(strings.TrimSpace(in.Mode))
	if mode == "" || mode == "auto" {
		switch {
		case in.Port > 0:
			mode = "tcp"
		case strings.Contains(target, "://"):
			mode = "http"
		default:
			mode = "icmp"
		}
	}

	switch mode {
	case "tcp":
		return probeTCP(ctx, target, in.Port, timeout)
	case "http":
		return probeHTTP(ctx, target, in.Method, in.Path, timeout, saveAbs, saveLabel)
	case "icmp":
		return probeICMP(ctx, target, timeout)
	default:
		return nil, fmt.Errorf("mode 只支持 auto / tcp / http / icmp")
	}
}

// probeTCP 测 TCP 连接耗时
func probeTCP(ctx context.Context, target string, port int, timeout time.Duration) (any, error) {
	if port == 0 {
		return nil, fmt.Errorf("tcp 模式需要 port")
	}
	host := strings.TrimSpace(target)
	if strings.Contains(host, "://") {
		host = strings.TrimPrefix(strings.TrimPrefix(host, "http://"), "https://")
	}
	if idx := strings.IndexAny(host, "/"); idx >= 0 {
		host = host[:idx]
	}
	address := net.JoinHostPort(strings.Trim(host, "[]"), strconv.Itoa(port))

	dialer := &net.Dialer{Timeout: timeout}
	started := time.Now()
	conn, err := dialer.DialContext(ctx, "tcp", address)
	elapsed := time.Since(started).Milliseconds()
	if err != nil {
		return map[string]any{
			"ok":         false,
			"mode":       "tcp",
			"address":    address,
			"reachable":  false,
			"error":      err.Error(),
			"elapsed_ms": elapsed,
		}, nil
	}
	_ = conn.Close()
	return map[string]any{
		"ok":         true,
		"mode":       "tcp",
		"address":    address,
		"reachable":  true,
		"elapsed_ms": elapsed,
	}, nil
}

// maxFetchBytes 单次落盘上限：前端 bundle 一般几 MB，给足余量
const maxFetchBytes = 32 << 20

// probeHTTP 发一次请求；默认只读前 1KB，saveAbs 非空时把完整响应落盘供后续分析
func probeHTTP(ctx context.Context, target, method, path string, timeout time.Duration, saveAbs, saveLabel string) (any, error) {
	url := target
	if !strings.Contains(url, "://") {
		url = "http://" + url
	}
	if trimmed := strings.TrimSpace(path); trimmed != "" {
		url = strings.TrimRight(url, "/") + "/" + strings.TrimLeft(trimmed, "/")
	}
	if strings.TrimSpace(method) == "" {
		method = http.MethodGet
	}

	client := &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			TLSClientConfig:     &tls.Config{InsecureSkipVerify: true}, // 内网自签证书也要能探活
			TLSHandshakeTimeout: timeout,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	req, err := http.NewRequestWithContext(ctx, strings.ToUpper(method), url, nil)
	if err != nil {
		return nil, fmt.Errorf("构造请求失败: %w", err)
	}
	req.Header.Set("User-Agent", "go-stress-ops/1.0")

	started := time.Now()
	resp, err := client.Do(req)
	elapsed := time.Since(started).Milliseconds()
	if err != nil {
		return map[string]any{
			"ok":         false,
			"mode":       "http",
			"url":        url,
			"reachable":  false,
			"error":      err.Error(),
			"elapsed_ms": elapsed,
		}, nil
	}
	defer func() { _ = resp.Body.Close() }()

	result := map[string]any{
		"ok":          resp.StatusCode < 500,
		"mode":        "http",
		"url":         url,
		"reachable":   true,
		"status":      resp.StatusCode,
		"status_text": resp.Status,
		"server":      resp.Header.Get("Server"),
		"tls":         resp.TLS != nil,
		"elapsed_ms":  elapsed,
	}
	// 不落盘：只回前 1KB，避免把大响应拉进上下文
	if saveAbs == "" {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		result["body_head"] = strings.TrimSpace(string(body))
		return result, nil
	}

	if err := os.MkdirAll(filepath.Dir(saveAbs), 0o755); err != nil {
		return nil, fmt.Errorf("创建目录失败: %w", err)
	}
	file, err := os.Create(saveAbs)
	if err != nil {
		return nil, fmt.Errorf("创建文件失败: %w", err)
	}
	size, copyErr := io.Copy(file, io.LimitReader(resp.Body, maxFetchBytes))
	closeErr := file.Close()
	if copyErr != nil {
		return nil, fmt.Errorf("保存响应失败: %w", copyErr)
	}
	if closeErr != nil {
		return nil, fmt.Errorf("保存响应失败: %w", closeErr)
	}
	if head, err := os.Open(saveAbs); err == nil {
		buf := make([]byte, 1024)
		n, _ := head.Read(buf)
		_ = head.Close()
		result["body_head"] = strings.TrimSpace(string(buf[:n]))
	}
	result["saved_path"] = saveLabel
	result["saved_bytes"] = size
	return result, nil
}

// probeICMP 用系统 ping 探测，参数按平台适配
func probeICMP(ctx context.Context, target string, timeout time.Duration) (any, error) {
	host := target
	if strings.Contains(host, "://") {
		host = strings.TrimPrefix(strings.TrimPrefix(host, "http://"), "https://")
	}
	if idx := strings.IndexAny(host, "/"); idx >= 0 {
		host = host[:idx]
	}
	if idx := strings.LastIndex(host, ":"); idx > 0 && !strings.Contains(host, "]") {
		host = host[:idx]
	}

	args := []string{"-c", "3"}
	if runtime.GOOS == "darwin" {
		// macOS 的 -W 单位是毫秒
		args = append(args, "-W", strconv.Itoa(int(timeout/time.Millisecond)))
	} else {
		args = append(args, "-W", strconv.Itoa(int(timeout/time.Second)+1))
	}
	args = append(args, host)

	result := runCommand(ctx, timeout+3*time.Second, "ping", args...)
	output := result.Stdout + result.Stderr
	loss := -1.0
	if match := lossPattern.FindStringSubmatch(output); len(match) == 2 {
		if parsed, err := strconv.ParseFloat(match[1], 64); err == nil {
			loss = parsed
		}
	}
	avg := -1.0
	if match := rttPattern.FindStringSubmatch(output); len(match) == 2 {
		if parsed, err := strconv.ParseFloat(match[1], 64); err == nil {
			avg = parsed
		}
	}
	return map[string]any{
		"ok":          result.ExitCode == 0 && loss != 100,
		"mode":        "icmp",
		"host":        host,
		"packet_loss": loss,
		"avg_rtt_ms":  avg,
		"timed_out":   result.TimedOut,
		"exit_code":   result.ExitCode,
		"output":      strings.TrimSpace(output),
		"error":       strings.TrimSpace(result.Stderr),
	}, nil
}

func dnsLookupTool(ctx context.Context, args json.RawMessage) (any, error) {
	var in struct {
		Name   string `json:"name"`
		Type   string `json:"type"`
		Server string `json:"server"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, fmt.Errorf("参数解析失败: %w", err)
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return nil, fmt.Errorf("name 不能为空")
	}
	recordType := strings.ToUpper(strings.TrimSpace(in.Type))
	if recordType == "" {
		recordType = "A"
	}

	resolver := net.DefaultResolver
	server := strings.TrimSpace(in.Server)
	if server != "" {
		address := server
		if _, _, err := net.SplitHostPort(address); err != nil {
			address = net.JoinHostPort(strings.Trim(address, "[]"), "53")
		}
		dialer := &net.Dialer{Timeout: 5 * time.Second}
		resolver = &net.Resolver{
			PreferGo: true,
			Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return dialer.DialContext(ctx, "udp", address)
			},
		}
	}

	lookupCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	started := time.Now()
	records := make([]string, 0, 8)
	var err error
	switch recordType {
	case "A", "AAAA":
		var ips []string
		ips, err = resolver.LookupHost(lookupCtx, name)
		for _, ip := range ips {
			isV4 := strings.Count(ip, ":") == 0
			if (recordType == "A") == isV4 {
				records = append(records, ip)
			}
		}
	case "CNAME":
		var cname string
		cname, err = resolver.LookupCNAME(lookupCtx, name)
		if cname != "" {
			records = append(records, cname)
		}
	case "NS":
		var nss []*net.NS
		nss, err = resolver.LookupNS(lookupCtx, name)
		for _, ns := range nss {
			records = append(records, ns.Host)
		}
	case "MX":
		var mxs []*net.MX
		mxs, err = resolver.LookupMX(lookupCtx, name)
		for _, mx := range mxs {
			records = append(records, fmt.Sprintf("%d %s", mx.Pref, mx.Host))
		}
	case "TXT":
		var txts []string
		txts, err = resolver.LookupTXT(lookupCtx, name)
		records = append(records, txts...)
	default:
		return nil, fmt.Errorf("type 只支持 A / AAAA / CNAME / MX / TXT / NS")
	}

	elapsed := time.Since(started).Milliseconds()
	if err != nil {
		return map[string]any{
			"ok":         false,
			"name":       name,
			"type":       recordType,
			"server":     firstNonEmpty(server, "系统默认"),
			"records":    records,
			"error":      err.Error(),
			"elapsed_ms": elapsed,
		}, nil
	}
	return map[string]any{
		"ok":         true,
		"name":       name,
		"type":       recordType,
		"server":     firstNonEmpty(server, "系统默认"),
		"records":    records,
		"count":      len(records),
		"elapsed_ms": elapsed,
	}, nil
}

// firstNonEmpty 取第一个非空字符串
func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}
