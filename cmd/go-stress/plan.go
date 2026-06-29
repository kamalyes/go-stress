/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 00:00:00
 * @FilePath: \go-stress\plan.go
 * @Description: 预检（plan）与容量自测（capacity）子命令
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package main

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	neturl "net/url"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/pkg/logger"
	"github.com/kamalyes/go-stress/pkg/types"
)

// runPlan 只做预检，不真正发压
//
// 压测里最贵的成本是「跑起来才发现配错」：目标不通、并发为 0、阈值写错、
// 节点数不够plan 把这些检查提前到发压之前，几十毫秒给出结论
func runPlan() {
	cfg, err := resolveExportConfig()
	if err != nil {
		logger.Default.Errorf("❌ 配置解析失败: %v", err)
		exitCode = 1
		return
	}
	if err := validatePlanConfig(cfg); err != nil {
		logger.Default.Errorf("❌ 配置校验失败: %v", err)
		exitCode = 1
		return
	}

	printPlan(cfg)
	if !checkTargets(cfg) {
		exitCode = 1
	}
}

// validatePlanConfig 校验发压必需项
func validatePlanConfig(cfg *config.Config) error {
	if cfg == nil {
		return fmt.Errorf("配置为空")
	}
	if cfg.Concurrency == 0 {
		return fmt.Errorf("并发数不能为 0")
	}
	if cfg.Duration <= 0 && cfg.Requests == 0 {
		return fmt.Errorf("请求数与时长不能同时为 0（可用 -duration 或配置 duration）")
	}
	// Kafka / Redis 的目标不是 URL：分别校验 topic 与 command，
	// 否则多 API 配置会误报「缺少 path/url」
	switch cfg.Protocol {
	case config.ProtocolKafka:
		if cfg.Kafka == nil || len(cfg.Kafka.Brokers) == 0 {
			return fmt.Errorf("kafka.brokers 不能为空")
		}
		if len(cfg.APIs) == 0 {
			if strings.TrimSpace(cfg.Topic) == "" {
				return fmt.Errorf("kafka 协议需要指定 topic 或 kafka.topic")
			}
			return nil
		}
		for i, api := range cfg.APIs {
			if strings.TrimSpace(api.Topic) == "" {
				return fmt.Errorf("第 %d 个 API 缺少 topic", i+1)
			}
		}
		return nil
	case config.ProtocolMQTT:
		if cfg.MQTT == nil || strings.TrimSpace(cfg.MQTT.Broker) == "" {
			return fmt.Errorf("mqtt.broker 不能为空")
		}
		if len(cfg.APIs) == 0 {
			if strings.TrimSpace(cfg.Topic) == "" {
				return fmt.Errorf("mqtt 协议需要指定 topic 或 mqtt.topic")
			}
			return nil
		}
		for i, api := range cfg.APIs {
			if strings.TrimSpace(api.Topic) == "" {
				return fmt.Errorf("第 %d 个 API 缺少 topic", i+1)
			}
		}
		return nil
	case config.ProtocolRedis:
		if len(cfg.APIs) == 0 {
			if strings.TrimSpace(cfg.Command) == "" {
				return fmt.Errorf("redis 协议需要指定 command")
			}
			return nil
		}
		for i, api := range cfg.APIs {
			if strings.TrimSpace(api.Command) == "" {
				return fmt.Errorf("第 %d 个 API 缺少 command", i+1)
			}
		}
		return nil
	}
	if cfg.URL == "" && len(cfg.APIs) == 0 {
		return fmt.Errorf("目标地址为空")
	}
	for i, api := range cfg.APIs {
		if api.URL == "" && api.Path == "" {
			return fmt.Errorf("第 %d 个 API 缺少 path/url", i+1)
		}
	}
	return nil
}

// printPlan 打印压测计划
func printPlan(cfg *config.Config) {
	line := func(label, value string) {
		fmt.Printf("  %-14s %s\n", label, value)
	}

	fmt.Println("\n📋 压测计划")
	line("协议", string(cfg.Protocol))
	line("目标", planTarget(cfg))
	if len(cfg.APIs) > 0 {
		line("API 数", fmt.Sprintf("%d", len(cfg.APIs)))
	}
	line("并发", fmt.Sprintf("%d", cfg.Concurrency))

	// 负载形态：阶段 > 定速 > 请求数
	switch {
	case cfg.Advanced != nil && len(cfg.Advanced.Stages) > 0:
		line("负载", fmt.Sprintf("分阶段 %d 段，共 %s，峰值 %s QPS",
			len(cfg.Advanced.Stages), cfg.Advanced.StagesDuration(), trimFloat(cfg.Advanced.StagesPeakQPS())))
		line("预计请求", fmt.Sprintf("约 %.0f（按阶段均值估算）", estimateStageRequests(cfg)))
	case cfg.Advanced != nil && cfg.Advanced.TargetQPS > 0:
		line("负载", fmt.Sprintf("定速 %s QPS", trimFloat(cfg.Advanced.TargetQPS)))
		line("时长", cfg.Duration.String())
		line("预计请求", fmt.Sprintf("约 %.0f", cfg.Advanced.TargetQPS*cfg.Duration.Seconds()))
	case cfg.Duration > 0:
		line("负载", "全速发压（到达率随系统响应波动）")
		line("时长", cfg.Duration.String())
		line("预计请求", "按系统上限决定，无法预估")
	default:
		line("负载", "按请求数")
		line("预计请求", fmt.Sprintf("%d（%d 并发 × %d）", cfg.Concurrency*cfg.Requests, cfg.Concurrency, cfg.Requests))
	}

	line("超时", cfg.Timeout.String())
	if len(cfg.Thresholds) > 0 {
		line("达标线", fmt.Sprintf("%d 条", countThresholds(cfg.Thresholds)))
		for _, metric := range sortedKeys(cfg.Thresholds) {
			line("", fmt.Sprintf("%s: %s", metric, strings.Join(cfg.Thresholds[metric], ", ")))
		}
	} else {
		line("达标线", "未配置（跑完不会给出通过/不通过结论）")
	}

	// 令牌续期：长跑时会话过期不该变成一片 401，提前把「谁来续、续几次」说清楚
	if cfg.Token.Enabled() {
		codes := cfg.Token.TriggerStatus
		if len(codes) == 0 {
			codes = []int{config.DefaultTokenTriggerStatus}
		}
		line("令牌续期", fmt.Sprintf("命中 %v 时重跑 %s，最多重放 %d 次",
			codes, strings.Join(cfg.Token.APIs, " → "), cfg.Token.MaxRefreshOrDefault()))
	}

	// 后台保活：会话在过期之前就被换掉，压测期间不必等 401 才知道
	if cfg.Script != nil && cfg.Script.Tick > 0 {
		line("后台保活", fmt.Sprintf("每 %s 执行一次 on_tick（引擎 %s）",
			cfg.Script.Tick, cfg.Script.EngineName()))
	}

	// 收尾清理写在计划里：跑之前就知道「会造数据、也会清数据」，而不是跑完才发现
	if cfg.Hook.Enabled() {
		names := make([]string, 0, len(cfg.Hook.APIs))
		for _, api := range cfg.Hook.APIs {
			if api.Name != "" {
				names = append(names, api.Name)
			}
		}
		timeout := cfg.Hook.Timeout
		if timeout <= 0 {
			timeout = 30 * time.Second
		}
		line("收尾清理", fmt.Sprintf("%d 个 API（%s），超时 %s",
			len(cfg.Hook.APIs), strings.Join(names, " → "), timeout))
	}

	// Slave 数量与 Master 的分配逻辑保持一致：并发 / 每节点并发
	perSlave := workersPerSlave
	if perSlave <= 0 {
		perSlave = 100
	}
	need := int(math.Ceil(float64(cfg.Concurrency) / float64(perSlave)))
	if need < 1 {
		need = 1
	}
	if need < minSlaveCount {
		need = minSlaveCount
	}

	line("分布式建议", fmt.Sprintf("≥ %d 个 Slave（每节点 %d 并发，-workers-per-slave 可调）", need, perSlave))
	line("报告产物", fmt.Sprintf("%s/<run_id>/index.html", envStrOr("GO_STRESS_ARTIFACT_DIR", "runs")))

	fmt.Println("\n💡 预检通过后执行: go-stress -config <文件> -no-wait")
	fmt.Println("💡 需要 Prometheus 指标: Master 模式访问 /metrics")
}

// checkTargets 连通性检查，返回是否全部可达
func checkTargets(cfg *config.Config) bool {
	targets := collectTargets(cfg)
	if len(targets) == 0 {
		logger.Default.Warn("⚠️  没有可检查的目标地址")
		return true
	}

	fmt.Println("\n🔌 连通性检查")
	allOK := true
	for _, t := range targets {
		// UDP 无连接，建连成功说明不了对端在听，只提示不判失败
		if strings.HasPrefix(strings.ToLower(t), "udp://") {
			fmt.Printf("  ➖ %-48s UDP 无连接，跳过建连检查，以试跑结果为准\n", t)
			continue
		}
		addr, useTLS, err := targetAddr(t, cfg.Protocol)
		if err != nil {
			fmt.Printf("  ❌ %-48s %v\n", t, err)
			allOK = false
			continue
		}
		start := time.Now()
		conn, err := dialTarget(addr, useTLS)
		if err != nil {
			fmt.Printf("  ❌ %-48s %v\n", t, err)
			allOK = false
			continue
		}
		_ = conn.Close()
		fmt.Printf("  ✅ %-48s 建连 %s\n", t, time.Since(start).Round(time.Millisecond))
	}
	return allOK
}

// collectTargets 收集所有需要检查的地址
func collectTargets(cfg *config.Config) []string {
	set := make(map[string]bool)
	// Kafka / Redis 的目标是 broker 列表或 addr，同样做 TCP 建连检查
	switch cfg.Protocol {
	case config.ProtocolKafka:
		if cfg.Kafka != nil {
			for _, broker := range cfg.Kafka.Brokers {
				if resolved, err := config.ExpandEnv(broker); err == nil {
					set[resolved] = true
				}
			}
		}
	case config.ProtocolRedis:
		if cfg.Redis != nil {
			if resolved, err := config.ExpandEnv(cfg.Redis.Addr); err == nil && resolved != "" {
				set[resolved] = true
			}
		}
	case config.ProtocolMQTT:
		if cfg.MQTT != nil {
			if resolved, err := config.ExpandEnv(cfg.MQTT.Broker); err == nil && resolved != "" {
				set[resolved] = true
			}
		}
	}
	if cfg.URL != "" {
		set[cfg.URL] = true
	}
	for _, api := range cfg.APIs {
		if api.URL != "" {
			set[api.URL] = true
		} else if cfg.Host != "" && api.Path != "" {
			set[strings.TrimRight(cfg.Host, "/")+"/"+strings.TrimLeft(api.Path, "/")] = true
		}
	}
	out := make([]string, 0, len(set))
	for t := range set {
		out = append(out, t)
	}
	sort.Strings(out)
	return out
}

// targetAddr 从目标地址解析出 host:port
func targetAddr(raw string, protocol types.ProtocolType) (string, bool, error) {
	if (protocol == types.ProtocolGRPC || protocol == types.ProtocolKafka || protocol == types.ProtocolRedis) &&
		!strings.Contains(raw, "://") {
		if _, _, err := net.SplitHostPort(raw); err != nil {
			return "", false, fmt.Errorf("%s 目标应为 host:port", protocol)
		}
		return raw, false, nil
	}

	u, err := neturl.Parse(raw)
	if err != nil {
		return "", false, err
	}
	host := u.Host
	if host == "" {
		// 无 scheme 的写法（如 localhost:3000/api）补一个默认 scheme 再解析
		u2, err := neturl.Parse("http://" + raw)
		if err != nil {
			return "", false, err
		}
		host = u2.Host
	}
	if host == "" {
		return "", false, fmt.Errorf("无法解析主机")
	}
	if _, _, err := net.SplitHostPort(host); err != nil {
		if strings.Contains(err.Error(), "missing port") {
			switch u.Scheme {
			case "https", "wss":
				host = net.JoinHostPort(host, "443")
			case "tcp", "mqtt":
				host = net.JoinHostPort(host, "1883")
			case "ssl", "tls", "mqtts":
				host = net.JoinHostPort(host, "8883")
			default:
				host = net.JoinHostPort(host, "80")
			}
		} else {
			return "", false, err
		}
	}
	useTLS := u.Scheme == "https" || u.Scheme == "wss" || u.Scheme == "ssl" || u.Scheme == "tls" || u.Scheme == "mqtts"
	return host, useTLS, nil
}

// dialTarget 建连，HTTPS 场景顺带完成 TLS 握手
func dialTarget(addr string, useTLS bool) (net.Conn, error) {
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	if !useTLS {
		return dialer.Dial("tcp", addr)
	}
	return tls.DialWithDialer(dialer, "tcp", addr, &tls.Config{ServerName: hostOnly(addr)})
}

// hostOnly 去掉端口，TLS SNI 只需要主机名
func hostOnly(addr string) string {
	if host, _, err := net.SplitHostPort(addr); err == nil {
		return host
	}
	return addr
}

// estimateStageRequests 阶段负载的请求总量估算（梯形积分）
func estimateStageRequests(cfg *config.Config) float64 {
	if cfg.Advanced == nil || len(cfg.Advanced.Stages) == 0 {
		return 0
	}
	prev := 0.0
	var total float64
	for _, s := range cfg.Advanced.Stages {
		total += (prev + s.TargetQPS) / 2 * s.Duration.Seconds()
		prev = s.TargetQPS
	}
	return total
}

// runCapacity 自测本机单进程可达的请求速率
//
// 压测节点数量不该靠拍脑袋：先量出单节点能力，再用目标 QPS 反推节点数，
// 扩容才有依据测量对象是进程内回环服务，因此结果代表「工具与机器的上限」，
// 真实业务还要乘以请求复杂度带来的折损
func runCapacity() {
	dur := duration
	if dur <= 0 {
		dur = 3 * time.Second
	}
	conc := int(concurrency)
	if conc <= 1 {
		conc = 50
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	client := &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{
			MaxIdleConns:        conc * 2,
			MaxIdleConnsPerHost: conc * 2,
			MaxConnsPerHost:     conc * 2,
		},
	}

	fmt.Printf("\n🧪 容量自测：%d 并发，持续 %s（目标为本机回环服务）\n", conc, dur)
	ctx, cancel := context.WithTimeout(context.Background(), dur)
	defer cancel()

	var okCount, errCount int64
	var wg sync.WaitGroup
	for i := 0; i < conc; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for ctx.Err() == nil {
				req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL, nil)
				if err != nil {
					atomic.AddInt64(&errCount, 1)
					continue
				}
				resp, err := client.Do(req)
				if err != nil {
					// 到点取消导致的中断不是失败：每个并发在截止时刻都有一条在途请求，
					// 照实计入的话「失败请求」恒等于并发数，看着像服务坏了
					if ctx.Err() == nil {
						atomic.AddInt64(&errCount, 1)
					}
					continue
				}
				_, _ = io.Copy(io.Discard, resp.Body)
				_ = resp.Body.Close()
				atomic.AddInt64(&okCount, 1)
			}
		}()
	}
	wg.Wait()

	qps := float64(okCount) / dur.Seconds()
	cpu := runtime.NumCPU()

	fmt.Println("\n📈 测量结果")
	fmt.Printf("  %-16s %d\n", "成功请求", okCount)
	fmt.Printf("  %-16s %d\n", "失败请求", errCount)
	fmt.Printf("  %-16s %.0f req/s\n", "单进程吞吐", qps)
	fmt.Printf("  %-16s %d\n", "CPU 核数", cpu)
	if cpu > 0 {
		fmt.Printf("  %-16s %.0f req/s/core（按 70%% 水位建议 %.0f）\n", "单核折算", qps/float64(cpu), qps/float64(cpu)*0.7)
	}

	if targetQPS > 0 {
		effective := qps * 0.7
		need := int(math.Ceil(targetQPS / effective))
		if need < 1 {
			need = 1
		}
		fmt.Printf("\n🎯 目标 %s QPS：建议至少 %d 个压测节点（按 70%% 水位）\n", trimFloat(targetQPS), need)
	}
	fmt.Println("\n💡 真实业务建议先跑一轮小流量，再用实测 QPS 反推节点数")
}

// trimFloat 去掉浮点数无意义的小数位
func trimFloat(v float64) string {
	return strings.TrimSuffix(strings.TrimRight(fmt.Sprintf("%.2f", v), "0"), ".")
}

// countThresholds 统计达标线条数
func countThresholds(m map[string][]string) int {
	n := 0
	for _, v := range m {
		n += len(v)
	}
	return n
}

// sortedKeys 按字典序返回 map 的键
func sortedKeys(m map[string][]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// planTarget 目标地址展示（多 API 时给出首个地址 + 数量）
func planTarget(cfg *config.Config) string {
	// Kafka / Redis 没有 URL：Kafka 展示 broker 与 topic 数，Redis 展示 addr
	switch cfg.Protocol {
	case config.ProtocolKafka:
		if cfg.Kafka == nil {
			return "kafka"
		}
		brokers := make([]string, 0, len(cfg.Kafka.Brokers))
		for _, broker := range cfg.Kafka.Brokers {
			if resolved, err := config.ExpandEnv(broker); err == nil {
				brokers = append(brokers, resolved)
			} else {
				brokers = append(brokers, broker)
			}
		}
		target := strings.Join(brokers, ",")
		if len(cfg.APIs) > 0 {
			return fmt.Sprintf("%s（%d 个 topic）", target, len(cfg.APIs))
		}
		return target
	case config.ProtocolRedis:
		if cfg.Redis == nil {
			return "redis"
		}
		if resolved, err := config.ExpandEnv(cfg.Redis.Addr); err == nil {
			return resolved
		}
		return cfg.Redis.Addr
	case config.ProtocolMQTT:
		if cfg.MQTT == nil {
			return "mqtt"
		}
		target := cfg.MQTT.Broker
		if resolved, err := config.ExpandEnv(target); err == nil {
			target = resolved
		}
		if len(cfg.APIs) > 0 {
			return fmt.Sprintf("%s（%d 个 topic）", target, len(cfg.APIs))
		}
		return target
	}
	if len(cfg.APIs) == 0 {
		return cfg.URL
	}
	if cfg.URL != "" {
		return fmt.Sprintf("%s 等 %d 个", cfg.URL, len(cfg.APIs))
	}
	if len(cfg.APIs) == 1 {
		return cfg.APIs[0].URL
	}
	return fmt.Sprintf("%d 个 API", len(cfg.APIs))
}
