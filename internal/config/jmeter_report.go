/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-02-10 17:03:36
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-02-10 17:18:05
 * @FilePath: \go-stress\internal\config\jmeter_report.go
 * @Description: JMX 导入报告：已映射与丢弃元素记录
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"encoding/json"
	"fmt"
	"strings"
)

// JMXDropSeverity 未能导入的元素的严重程度
type JMXDropSeverity int

const (
	// JMXDropInfo 忽略它不影响施加的负载（如监听器、结果树）
	JMXDropInfo JMXDropSeverity = iota
	// JMXDropWarn 丢失了断言或提取等语义，负载模型不变但校验强度下降
	JMXDropWarn
	// JMXDropFatal 会改变施加的负载本身，静默忽略必然得出错误结论
	JMXDropFatal
)

func (s JMXDropSeverity) String() string {
	switch s {
	case JMXDropFatal:
		return "FATAL"
	case JMXDropWarn:
		return "WARN"
	default:
		return "INFO"
	}
}

// MarshalJSON 严重程度按名称输出，前端直接展示 INFO/WARN/FATAL
func (s JMXDropSeverity) MarshalJSON() ([]byte, error) {
	return json.Marshal(s.String())
}

// UnmarshalJSON 按名称或枚举值还原严重程度
func (s *JMXDropSeverity) UnmarshalJSON(data []byte) error {
	var name string
	if err := json.Unmarshal(data, &name); err == nil {
		switch strings.ToUpper(name) {
		case "FATAL":
			*s = JMXDropFatal
		case "WARN":
			*s = JMXDropWarn
		default:
			*s = JMXDropInfo
		}
		return nil
	}
	var value int
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	*s = JMXDropSeverity(value)
	return nil
}

// JMXDrop 一条未能导入的记录
type JMXDrop struct {
	Element  string          `json:"element"`  // 元素标签，如 ConstantThroughputTimer
	Name     string          `json:"name"`     // 元素的 testname
	Reason   string          `json:"reason"`   // 为什么导不了
	Severity JMXDropSeverity `json:"severity"` // 严重程度
}

// JMXReport .jmx 转换报告
//
// 这份报告是导入功能的主体而非附属品：压测工具最坏的失败模式不是报错，
// 而是静默产出一个「不是你要的那个测试」，数字却煞有介事凡是没能原样
// 搬过来的东西都必须逐条说清
type JMXReport struct {
	Source        string    // 源文件
	JMeterVersion string    // 脚本声明的 JMeter 版本
	Mapped        []string  // 已映射的条目
	Drops         []JMXDrop // 未能导入的条目
}

// HasFatal 是否存在会改变负载模型的丢失项
func (r *JMXReport) HasFatal() bool {
	for _, d := range r.Drops {
		if d.Severity == JMXDropFatal {
			return true
		}
	}
	return false
}

// FatalDrops 返回全部致命丢失项
func (r *JMXReport) FatalDrops() []JMXDrop {
	var out []JMXDrop
	for _, d := range r.Drops {
		if d.Severity == JMXDropFatal {
			out = append(out, d)
		}
	}
	return out
}

// String 渲染为可直接打印的报告文本
func (r *JMXReport) String() string {
	var b strings.Builder
	fmt.Fprintf(&b, "JMeter 脚本转换报告: %s", r.Source)
	if r.JMeterVersion != "" {
		fmt.Fprintf(&b, " (JMeter %s)", r.JMeterVersion)
	}
	b.WriteString("\n")
	b.WriteString(strings.Repeat("─", 60))
	b.WriteString("\n")

	for _, m := range r.Mapped {
		fmt.Fprintf(&b, "  ✓ %s\n", m)
	}

	if len(r.Drops) > 0 {
		b.WriteString("\n  未能导入:\n")
		for _, d := range r.Drops {
			name := d.Name
			if name != "" && name != d.Element {
				name = fmt.Sprintf(" 「%s」", name)
			} else {
				name = ""
			}
			fmt.Fprintf(&b, "  ✗ [%s] %s%s\n      %s\n",
				d.Severity, d.Element, name, d.Reason)
		}
	}
	return b.String()
}

// addMapped 记录一条成功映射
func (r *JMXReport) addMapped(format string, args ...any) {
	r.Mapped = append(r.Mapped, fmt.Sprintf(format, args...))
}

// drop 记录一条丢失
func (r *JMXReport) drop(sev JMXDropSeverity, element, name, reason string) {
	r.Drops = append(r.Drops, JMXDrop{
		Element: element, Name: name, Reason: reason, Severity: sev,
	})
}
