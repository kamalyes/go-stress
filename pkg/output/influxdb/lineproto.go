/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 00:00:00
 * @FilePath: \go-stress\output\influxdb\lineproto.go
 * @Description: InfluxDB 行协议编码：窗口、状态码、run 事件与请求明细各编成什么点
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package influxdb

import (
	"sort"
	"strconv"
	"strings"

	"github.com/kamalyes/go-stress/pkg/output"
)

// baseTags 每个点都带的标签：run_id / node / source
func baseTags(rec output.Record, node string) []tag {
	if node == "" {
		node = rec.NodeID
	}
	return []tag{{"run_id", rec.RunID}, {"node", node}, {"source", rec.Source}}
}

func windowLines(rec output.Record, w output.WindowRecord) []string {
	tags := baseTags(rec, w.SlaveID)
	errorRate := 0.0
	if w.Total > 0 {
		errorRate = float64(w.Failed) / float64(w.Total)
	}
	ts := rec.Time.UnixNano()
	lines := []string{encodeLine(MeasurementWindow, tags, []field{
		intField("total", w.Total),
		intField("success", w.Success),
		intField("failed", w.Failed),
		floatField("error_rate", errorRate),
		floatField("qps", w.QPS),
		floatField("p50_ms", w.P50Ms),
		floatField("p90_ms", w.P90Ms),
		floatField("p95_ms", w.P95Ms),
		floatField("p99_ms", w.P99Ms),
	}, ts)}
	codes := make([]int, 0, len(w.StatusCodes))
	for code := range w.StatusCodes {
		codes = append(codes, code)
	}
	sort.Ints(codes)
	for _, code := range codes {
		lines = append(lines, encodeLine(MeasurementStatus,
			append(tags[:len(tags):len(tags)], tag{"code", strconv.Itoa(code)}),
			[]field{intField("count", w.StatusCodes[code])}, ts))
	}
	return lines
}

func runLine(rec output.Record, r output.RunRecord) string {
	event := "started"
	if rec.Type == output.TypeRunFinished {
		event = "finished"
	}
	tags := append(baseTags(rec, ""), tag{"event", event}, tag{"protocol", r.Protocol})
	fields := []field{
		intField("total", int64(r.Total)),
		intField("success", int64(r.Success)),
		intField("failed", int64(r.Failed)),
		floatField("qps", r.QPS),
		floatField("p50_ms", r.P50Ms),
		floatField("p95_ms", r.P95Ms),
		floatField("p99_ms", r.P99Ms),
		intField("concurrency", int64(r.Concurrency)),
	}
	if event == "finished" {
		fields = append(fields, boolField("passed", r.Passed))
	}
	return encodeLine(MeasurementRun, tags, fields, rec.Time.UnixNano())
}

// requestLine 单请求一行；tsNanos 由 Sink 分配，保证互不相同：InfluxDB 把标签与时间戳都相同的点
// 视为同一个点直接覆盖，同一毫秒内的并发请求如果用原始时间戳会大量丢失
func requestLine(rec output.Record, d output.DetailRecord, tsNanos int64) string {
	tags := append(baseTags(rec, d.NodeID),
		tag{"api", d.APIName},
		tag{"method", d.Method},
		tag{"status", strconv.Itoa(d.StatusCode)},
		tag{"success", strconv.FormatBool(d.Success)},
	)
	fields := []field{floatField("duration_ms", d.DurationMs), floatField("size", d.Size)}
	if d.Error != "" {
		fields = append(fields, stringField("error", output.Truncate(d.Error, maxErrorText)))
	}
	return encodeLine(MeasurementRequest, tags, fields, tsNanos)
}

type tag struct{ key, value string }

type field struct {
	key   string
	value string // 已按类型编码好的字段值
}

func intField(key string, v int64) field { return field{key, strconv.FormatInt(v, 10) + "i"} }

func floatField(key string, v float64) field {
	return field{key, strconv.FormatFloat(v, 'f', -1, 64)}
}

func boolField(key string, v bool) field { return field{key, strconv.FormatBool(v)} }

func stringField(key, v string) field {
	return field{key, `"` + fieldStringEscaper.Replace(v) + `"`}
}

var (
	// measurementEscaper 度量名只需转义逗号与空格
	measurementEscaper = strings.NewReplacer(",", `\,`, " ", `\ `, "\n", `\n`)
	// tagEscaper 标签键值与字段名要转义逗号、等号与空格
	tagEscaper = strings.NewReplacer(",", `\,`, "=", `\=`, " ", `\ `, "\n", `\n`)
	// fieldStringEscaper 字符串字段值包在双引号里，只转义双引号与反斜杠
	fieldStringEscaper = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`)
)

// encodeLine 编一行行协议：measurement,tag=v field=v 时间戳；空标签值不写（行协议不允许）
func encodeLine(measurement string, tags []tag, fields []field, tsNanos int64) string {
	var b strings.Builder
	b.WriteString(measurementEscaper.Replace(measurement))
	for _, t := range tags {
		if t.value == "" {
			continue
		}
		b.WriteByte(',')
		b.WriteString(tagEscaper.Replace(t.key))
		b.WriteByte('=')
		b.WriteString(tagEscaper.Replace(t.value))
	}
	b.WriteByte(' ')
	for i, f := range fields {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(tagEscaper.Replace(f.key))
		b.WriteByte('=')
		b.WriteString(f.value)
	}
	b.WriteByte(' ')
	b.WriteString(strconv.FormatInt(tsNanos, 10))
	return b.String()
}
