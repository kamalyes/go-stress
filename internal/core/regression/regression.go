/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\core\regression\regression.go
 * @Description: 证据回归库与重放：证据分级 L1-L4，失败样本转确定性回归规格并可单条重放
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package regression

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/kamalyes/go-stress/internal/model"
	"github.com/kamalyes/go-stress/pkg/statistics"
)

// 证据分级：L1 指标摘要，L2 错误聚合，L3 失败样本报文，L4 可重放请求
const (
	LevelL1 = "L1"
	LevelL2 = "L2"
	LevelL3 = "L3"
	LevelL4 = "L4"
)

// ClassifyEvidence 对报告做证据分级统计
//
// 指标摘要恒为 L1；错误聚合存在即 L2；失败样本为 L3；样本带完整请求地址可重放则 L4
//
// [EN] Classifies report evidence into levels L1-L4.
func ClassifyEvidence(report *statistics.Report) model.EvidenceLevels {
	if report == nil {
		return model.EvidenceLevels{}
	}
	levels := model.EvidenceLevels{L1: 1}
	if len(report.Errors) > 0 || len(report.ErrorGroups) > 0 {
		levels.L2 = 1
	}
	for _, sample := range report.FailureSamples {
		if sample == nil {
			continue
		}
		levels.L3++
		if strings.TrimSpace(sample.URL) != "" {
			levels.L4++
		}
	}
	return levels
}

// FromReport 从报告失败样本生成回归规格：可重放样本为 L4，否则 L3 仅记录不重放
//
// [EN] Builds regression specs from report failure samples; replayable ones are level L4.
func FromReport(report *statistics.Report, runID string) []model.RegressionSpec {
	if report == nil {
		return nil
	}
	seen := map[string]bool{}
	specs := make([]model.RegressionSpec, 0, len(report.FailureSamples))
	for _, sample := range report.FailureSamples {
		if sample == nil {
			continue
		}
		url := strings.TrimSpace(sample.URL)
		if url == "" {
			continue
		}
		if query := strings.TrimSpace(sample.Query); query != "" && !strings.Contains(url, "?") {
			url += "?" + query
		}
		method := strings.ToUpper(strings.TrimSpace(sample.Method))
		if method == "" {
			method = http.MethodGet
		}
		key := method + " " + url + " " + sample.ErrorMsg
		if seen[key] {
			continue
		}
		seen[key] = true
		specs = append(specs, model.RegressionSpec{
			ID:             specID(method, url, sample.ErrorMsg),
			Name:           fmt.Sprintf("%s %s", method, shortURL(url)),
			SourceRunID:    runID,
			EvidenceLevel:  LevelL4,
			Method:         method,
			URL:            url,
			Headers:        copyHeaders(sample.Headers),
			Body:           sample.Body,
			ExpectedStatus: http.StatusOK,
			ErrorMsg:       sample.ErrorMsg,
			CreatedAt:      time.Now(),
		})
	}
	return specs
}

// specID 用请求特征生成稳定 ID：同一失败重复构建得到同一个 ID，避免回归库膨胀
func specID(method, url, errMsg string) string {
	sum := sha1.Sum([]byte(method + "|" + url + "|" + errMsg))
	return "reg_" + hex.EncodeToString(sum[:6])
}

// shortURL 截断 URL 便于展示
func shortURL(raw string) string {
	runes := []rune(raw)
	if len(runes) <= 60 {
		return raw
	}
	return string(runes[:60]) + "…"
}

// copyHeaders 复制请求头
func copyHeaders(headers map[string]string) map[string]string {
	if len(headers) == 0 {
		return nil
	}
	out := make(map[string]string, len(headers))
	for key, value := range headers {
		out[key] = value
	}
	return out
}

// Replay 按规格重放一次请求并判定是否通过
//
// [EN] Replays a spec and checks whether the status matches the expectation.
func Replay(ctx context.Context, spec model.RegressionSpec, timeout time.Duration) model.RegressionReplayResult {
	result := model.RegressionReplayResult{
		SpecID:         spec.ID,
		ExpectedStatus: spec.ExpectedStatus,
		ReplayedAt:     time.Now().Format(time.RFC3339),
	}
	expected := spec.ExpectedStatus
	if expected <= 0 {
		expected = http.StatusOK
		result.ExpectedStatus = expected
	}
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	started := time.Now()
	var bodyReader io.Reader
	if strings.TrimSpace(spec.Body) != "" {
		bodyReader = strings.NewReader(spec.Body)
	}
	req, err := http.NewRequestWithContext(ctx, spec.Method, spec.URL, bodyReader)
	if err != nil {
		result.Error = "构造请求失败: " + err.Error()
		result.ElapsedMS = time.Since(started).Milliseconds()
		return result
	}
	for key, value := range spec.Headers {
		req.Header.Set(key, value)
	}
	client := &http.Client{Timeout: timeout}
	resp, err := client.Do(req)
	result.ElapsedMS = time.Since(started).Milliseconds()
	if err != nil {
		result.Error = "请求失败: " + err.Error()
		return result
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	result.StatusCode = resp.StatusCode
	result.BodySnippet = string(data)
	result.Passed = resp.StatusCode == expected
	return result
}
