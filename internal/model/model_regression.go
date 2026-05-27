/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\model\model_regression.go
 * @Description: 证据回归库领域模型：回归规格、重放结果与证据分级统计
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package model

import "time"

// RegressionSpec 确定性回归规格：一条可重复发送的请求与期望状态码
//
// [EN] Deterministic regression spec: a replayable request with an expected status code.
type RegressionSpec struct {
	ID             string            `json:"id"`
	Name           string            `json:"name"`
	SourceRunID    string            `json:"source_run_id,omitempty"`
	EvidenceLevel  string            `json:"evidence_level"`
	Method         string            `json:"method"`
	URL            string            `json:"url"`
	Headers        map[string]string `json:"headers,omitempty"`
	Body           string            `json:"body,omitempty"`
	ExpectedStatus int               `json:"expected_status"`
	ErrorMsg       string            `json:"error_msg,omitempty"`
	CreatedAt      time.Time         `json:"created_at"`
}

// RegressionReplayResult 一次回归重放结果
//
// [EN] Result of replaying one regression spec.
type RegressionReplayResult struct {
	SpecID         string `json:"spec_id"`
	Passed         bool   `json:"passed"`
	StatusCode     int    `json:"status_code"`
	ExpectedStatus int    `json:"expected_status"`
	ElapsedMS      int64  `json:"elapsed_ms"`
	BodySnippet    string `json:"body_snippet,omitempty"`
	Error          string `json:"error,omitempty"`
	ReplayedAt     string `json:"replayed_at"`
}

// EvidenceLevels 汇总报告的证据分级数量
//
// [EN] Evidence level counts of a report.
type EvidenceLevels struct {
	L1 int `json:"l1"`
	L2 int `json:"l2"`
	L3 int `json:"l3"`
	L4 int `json:"l4"`
}
