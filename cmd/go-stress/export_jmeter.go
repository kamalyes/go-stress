/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2025-12-30 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-01-25 11:57:55
 * @FilePath: \go-stress\export_jmeter.go
 * @Description: JMeter 计划导出与转储
 *
 * Copyright (c) 2025 by kamalyes, All Rights Reserved.
 */
package main

import (
	"fmt"
	"os"

	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/pkg/logger"
	"gopkg.in/yaml.v3"
)

// dumpJMeterPlan 把 .jmx 转换为 go-stress 原生 YAML 写到 jmxDump
//
// 导出的价值不只是省去手写：它让转换结果可读、可审、可改、可纳入版本管理
// 排查「为什么 JMeter 和 go-stress 的数字不一样」时，第一步就是看这份 YAML
func dumpJMeterPlan() error {
	if jmxFile == "" {
		return fmt.Errorf("-jmx-dump 需要同时用 -jmx 指定源脚本")
	}

	cfg, report, err := config.LoadJMeterPlan(jmxFile, jmxLossy)
	// 报告先打，无论转换成功与否
	if report != nil {
		fmt.Println()
		fmt.Print(report)
	}
	if err != nil {
		return err
	}

	data, err := yaml.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("序列化配置失败: %w", err)
	}

	header := fmt.Sprintf("# 由 go-stress 从 JMeter 脚本转换而来: %s\n"+
		"# 转换是有损的，务必对照上面的转换报告确认差异后再用于压测\n", jmxFile)
	if err := os.WriteFile(jmxDump, append([]byte(header), data...), 0o644); err != nil {
		return fmt.Errorf("写入 %s 失败: %w", jmxDump, err)
	}

	fmt.Printf("\n✅ 已导出 go-stress 配置: %s\n", jmxDump)
	return nil
}

// exportJMeterPlan 把当前配置导出为 JMeter .jmx 脚本
//
// 与 -jmx-dump 互为反向：那边是 JMeter → go-stress，这边是 go-stress → JMeter
// 两个方向都是有损的，且丢失的内容不同，故都要把转换报告打出来
//
// 配置来源与压测时完全一致（-config / -curl / -jmx / 命令行参数），
// 这样「导出的脚本」与「真正会发的压力」出自同一份配置，不会各走各的
func exportJMeterPlan() error {
	cfg, err := resolveExportConfig()
	if err != nil {
		return err
	}

	data, report, err := config.ExportJMeterPlan(cfg)
	// 报告先打，无论导出成功与否
	if report != nil {
		fmt.Println()
		fmt.Print(report)
	}
	if err != nil {
		return err
	}
	if report != nil && report.HasFatal() && !jmxLossy {
		return fmt.Errorf("有 %d 处配置在 JMeter 里没有等价物且会改变施加的负载，"+
			"导出的脚本跑出来的不是同一个压力模型；"+
			"确认可接受差异后加 -jmx-allow-lossy 继续", len(report.FatalDrops()))
	}

	if err := os.WriteFile(jmxExport, data, 0o644); err != nil {
		return fmt.Errorf("写入 %s 失败: %w", jmxExport, err)
	}

	fmt.Printf("\n✅ 已导出 JMeter 脚本: %s\n", jmxExport)
	return nil
}

// resolveExportConfig 取要导出的配置
//
// 复用压测时那套来源判定，而不是另起一套：导出与压测读同一份配置，
// 才谈得上「导出的脚本等价于这次压测」
func resolveExportConfig() (*config.Config, error) {
	switch {
	case jmxFile != "":
		cfg, report, err := config.LoadJMeterPlan(jmxFile, jmxLossy)
		if report != nil {
			fmt.Println()
			fmt.Print(report)
		}
		if err != nil {
			return nil, err
		}
		return cfg, nil
	case configFile != "":
		return config.NewLoader().WithLogger(logger.Default).LoadFromFile(configFile)
	case curlFile != "":
		data, err := os.ReadFile(curlFile)
		if err != nil {
			return nil, fmt.Errorf("读取 curl 文件失败: %w", err)
		}
		return config.NewCurlParser(string(data), logger.Default)
	case harFile != "":
		data, err := os.ReadFile(harFile)
		if err != nil {
			return nil, fmt.Errorf("读取 HAR 文件失败: %w", err)
		}
		return config.ParseHAR(data, logger.Default)
	default:
		if url == "" {
			return nil, fmt.Errorf("-jmx-export 需要配置来源：用 -config / -curl / -har / -jmx 指定，或至少给出 -url")
		}
		return buildConfigFromFlags(), nil
	}
}
