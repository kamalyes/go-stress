/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 00:00:00
 * @FilePath: \go-stress\output\influxdb\sink.go
 * @Description: InfluxDB 输出适配器：行协议批量写入 InfluxDB v1 / v2 与 VictoriaMetrics，供 Grafana 实时看压测
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package influxdb

import (
	"bytes"
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/pkg/output"
	"github.com/kamalyes/go-stress/pkg/statistics"
)

const (
	defaultFlushInterval = time.Second
	defaultQueueSize     = 16384
	// maxBatchLines 单次写入的行数上限：InfluxDB 官方建议 5000 行一批
	maxBatchLines = 5000
	writeTimeout  = 10 * time.Second
	// maxErrorText 明细里错误文本的截断长度：字段值进时序库，太长只会拖慢查询
	maxErrorText = 256
)

// 写入的度量名
const (
	MeasurementWindow  = "go_stress_window"
	MeasurementStatus  = "go_stress_status"
	MeasurementRun     = "go_stress_run"
	MeasurementRequest = "go_stress_request"
)

func init() {
	output.Register(config.OutputTypeInfluxDB, func(cfg config.OutputConfig, log logger.ILogger) (output.Sink, error) {
		return New(cfg, log)
	})
}

// Sink InfluxDB 输出适配器
//
// Emit 只负责编码成行协议并入队，满了直接丢弃计数，从不阻塞发压；
// 后台协程按 flush_interval 或攒满 5000 行批量写入
type Sink struct {
	endpoint string
	auth     func(*http.Request)
	client   *http.Client

	detail string
	sample float64

	queue chan string
	stop  chan struct{}
	done  chan struct{}
	flush time.Duration

	closeOnce sync.Once
	closed    atomic.Bool
	produced  atomic.Int64
	failed    atomic.Int64
	dropped   atomic.Int64
	lastNanos atomic.Int64 // 最近分配的明细时间戳

	logger logger.ILogger
}

// New 创建 InfluxDB 输出适配器
func New(cfg config.OutputConfig, log logger.ILogger) (*Sink, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	endpoint, auth, err := writeEndpoint(cfg)
	if err != nil {
		return nil, err
	}
	queueSize := cfg.QueueSize
	if queueSize <= 0 {
		queueSize = defaultQueueSize
	}
	flush := cfg.FlushInterval
	if flush <= 0 {
		flush = defaultFlushInterval
	}
	detail := strings.ToLower(cfg.Detail)
	if detail == "" {
		// 每条请求一个点会把时序库写爆：默认只写窗口与 run，需要明细时显式配置
		detail = "none"
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	if cfg.InsecureSkipVerify {
		transport.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // 由用户显式开启
	}
	s := &Sink{
		endpoint: endpoint,
		auth:     auth,
		client:   &http.Client{Timeout: writeTimeout, Transport: transport},
		detail:   detail,
		sample:   cfg.SampleRate,
		queue:    make(chan string, queueSize),
		stop:     make(chan struct{}),
		done:     make(chan struct{}),
		flush:    flush,
		logger:   log,
	}
	go s.loop()
	return s, nil
}

// writeEndpoint 组装写入地址与鉴权：配了 token 走 v2，否则走 v1
func writeEndpoint(cfg config.OutputConfig) (string, func(*http.Request), error) {
	base, err := config.ExpandEnv(strings.TrimSpace(cfg.URL))
	if err != nil {
		return "", nil, fmt.Errorf("outputs.url 解析失败: %w", err)
	}
	token, err := config.ExpandEnv(strings.TrimSpace(cfg.Token))
	if err != nil {
		return "", nil, fmt.Errorf("outputs.token 解析失败: %w", err)
	}
	password, err := config.ExpandEnv(cfg.Password)
	if err != nil {
		return "", nil, fmt.Errorf("outputs.password 解析失败: %w", err)
	}
	base = strings.TrimRight(base, "/")
	q := url.Values{}
	q.Set("precision", "ns")
	if token != "" {
		q.Set("org", cfg.Org)
		q.Set("bucket", cfg.Database)
		return base + "/api/v2/write?" + q.Encode(), func(r *http.Request) {
			r.Header.Set("Authorization", "Token "+token)
		}, nil
	}
	q.Set("db", cfg.Database)
	username := cfg.Username
	return base + "/write?" + q.Encode(), func(r *http.Request) {
		if username != "" {
			r.SetBasicAuth(username, password)
		}
	}, nil
}

// Name 适配器名
func (s *Sink) Name() string { return config.OutputTypeInfluxDB }

// ShouldDetail 这条请求要不要写明细点
func (s *Sink) ShouldDetail(r *statistics.RequestResult) bool {
	if s == nil || s.closed.Load() || r == nil {
		return false
	}
	return output.DetailWanted(s.detail, s.sample, r.Success, r.Skipped)
}

// Emit 编码成行协议入队
func (s *Sink) Emit(_ context.Context, rec output.Record) error {
	if s == nil || s.closed.Load() {
		return nil
	}
	var lines []string
	switch data := rec.Data.(type) {
	case output.WindowRecord:
		lines = windowLines(rec, data)
	case output.RunRecord:
		lines = []string{runLine(rec, data)}
	case output.DetailRecord:
		if !output.DetailWanted(s.detail, s.sample, data.Success, data.Skipped) {
			return nil
		}
		ts := data.Timestamp
		if ts.IsZero() {
			ts = rec.Time
		}
		lines = []string{requestLine(rec, data, s.uniqueNanos(ts))}
	default:
		return nil
	}
	for _, line := range lines {
		select {
		case s.queue <- line:
		default:
			s.dropped.Add(1)
		}
	}
	return nil
}

// loop 后台批量写入：到点或攒满即写，停止时把队列排空
func (s *Sink) loop() {
	defer close(s.done)
	ticker := time.NewTicker(s.flush)
	defer ticker.Stop()
	batch := make([]string, 0, maxBatchLines)
	for {
		select {
		case line := <-s.queue:
			batch = append(batch, line)
			if len(batch) >= maxBatchLines {
				batch = s.write(batch)
			}
		case <-ticker.C:
			batch = s.write(batch)
		case <-s.stop:
			for {
				select {
				case line := <-s.queue:
					batch = append(batch, line)
					if len(batch) >= maxBatchLines {
						batch = s.write(batch)
					}
				default:
					s.write(batch)
					return
				}
			}
		}
	}
}

// write 写一批，返回清空后的切片以复用底层数组
func (s *Sink) write(batch []string) []string {
	if len(batch) == 0 {
		return batch
	}
	n := int64(len(batch))
	body := strings.Join(batch, "\n")
	req, err := http.NewRequest(http.MethodPost, s.endpoint, strings.NewReader(body))
	if err != nil {
		s.failed.Add(n)
		s.logger.WarnKV("InfluxDB 写入请求构造失败", "error", err)
		return batch[:0]
	}
	req.Header.Set("Content-Type", "text/plain; charset=utf-8")
	s.auth(req)
	resp, err := s.client.Do(req)
	if err != nil {
		s.failed.Add(n)
		s.logger.WarnKV("InfluxDB 写入失败", "lines", n, "error", err)
		return batch[:0]
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		s.failed.Add(n)
		s.logger.WarnKV("InfluxDB 拒绝写入", "status", resp.StatusCode, "lines", n, "body", string(bytes.TrimSpace(msg)))
		return batch[:0]
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	s.produced.Add(n)
	return batch[:0]
}

// Stats 投递计数（按行）
func (s *Sink) Stats() output.Stats {
	if s == nil {
		return output.Stats{}
	}
	return output.Stats{Produced: s.produced.Load(), Failed: s.failed.Load(), Dropped: s.dropped.Load()}
}

// Close 停止接收并把队列里剩下的点写完
func (s *Sink) Close(ctx context.Context) error {
	if s == nil {
		return nil
	}
	s.closeOnce.Do(func() {
		s.closed.Store(true)
		close(s.stop)
	})
	select {
	case <-s.done:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("排空 InfluxDB 写入队列超时: %w", ctx.Err())
	}
}

// uniqueNanos 给明细分配严格递增的纳秒时间戳：比上一个大才用原值，否则顺延 1ns，
// 偏差最多是同一时刻并发数个纳秒，换来每条请求都单独落库
func (s *Sink) uniqueNanos(t time.Time) int64 {
	want := t.UnixNano()
	for {
		last := s.lastNanos.Load()
		next := max(want, last+1)
		if s.lastNanos.CompareAndSwap(last, next) {
			return next
		}
	}
}
