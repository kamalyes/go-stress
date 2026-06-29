/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\core\requirement\review.go
 * @Description: 需求评审与用例草稿流水线：六维评分、测试点提取与草稿生成
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package requirement

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/kamalyes/go-stress/internal/model"
)

// 六维评分维度键
//
// [EN] Six review dimension keys.
const (
	DimClarity     = "clarity"     // 清晰度
	DimTestability = "testability" // 可测性
	DimBoundary    = "boundary"    // 边界条件
	DimDependency  = "dependency"  // 依赖与数据
	DimPerformance = "performance" // 性能与容量
	DimSecurity    = "security"    // 安全与权限
)

// 测试点类型
const (
	PointPositive    = "positive"
	PointNegative    = "negative"
	PointBoundary    = "boundary"
	PointPerformance = "performance"
	PointSecurity    = "security"
)

// 用例评审状态
const (
	ReviewDraft    = "draft"
	ReviewPending  = "pending"
	ReviewApproved = "approved"
	ReviewRejected = "rejected"
)

// 需求文本里的信号词
var (
	pathPattern   = regexp.MustCompile(`(?:GET|POST|PUT|DELETE|PATCH)\s+(/[A-Za-z0-9_\-/{}.]+)`)
	numberPattern = regexp.MustCompile(`\d+(?:\.\d+)?\s*(?:ms|s|秒|分钟|次|个|条|%|QPS|qps|MB|GB)`)
	sentenceSplit = regexp.MustCompile(`[\n。；;]+`)
)

// Analyze 对需求做六维评审并生成测试点与用例草稿
//
// 规则化评分不依赖模型：同一份需求得到稳定分数，便于在流水线里对比与追溯
//
// [EN] Reviews a requirement across six dimensions and derives test points and case drafts.
func Analyze(title, text string) *model.RequirementReview {
	text = strings.TrimSpace(text)
	title = strings.TrimSpace(title)
	if title == "" {
		title = firstLine(text)
	}
	if title == "" {
		title = "未命名需求"
	}
	now := time.Now()
	review := &model.RequirementReview{
		ID:          fmt.Sprintf("req_%d", now.UnixNano()),
		Title:       title,
		Requirement: text,
		Status:      "reviewed",
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	review.Dimensions = scoreDimensions(text)
	total := 0
	for _, dim := range review.Dimensions {
		total += dim.Score
	}
	if len(review.Dimensions) > 0 {
		review.TotalScore = total / len(review.Dimensions)
	}
	review.Grade = gradeOf(review.TotalScore)
	review.TestPoints = extractTestPoints(title, text)
	review.Drafts = buildDrafts(review.TestPoints, title, text)
	return review
}

// scoreDimensions 按信号词与文本质量给六维打分
func scoreDimensions(text string) []model.RequirementDimension {
	lower := strings.ToLower(text)
	length := len([]rune(text))
	hasNumber := numberPattern.MatchString(text)
	hasPath := pathPattern.MatchString(text)

	score := func(base int, checks ...bool) int {
		value := base
		for _, ok := range checks {
			if ok {
				value += 12
			}
		}
		if value > 100 {
			value = 100
		}
		if value < 0 {
			value = 0
		}
		return value
	}

	clarity := score(45, length >= 30, length >= 80, strings.ContainsAny(text, "：:1.2.3."), strings.Count(text, "\n") >= 1 || strings.Contains(text, "；"))
	if length < 20 {
		clarity = 30
	}
	testability := score(40, hasNumber, hasPath, strings.ContainsAny(lower, "返回 响应 状态码 期望 应该 必须 字段 校验 断言"), hasNumber && hasPath)
	boundary := score(40, strings.ContainsAny(lower, "边界 最大 最小 为空 空值 超长 超时 重复 并发 极限 上限 下限 异常 失败"))
	dependency := score(40, strings.ContainsAny(lower, "依赖 前置 登录 token 数据 数据库 接口 调用 上下游 关联 缓存"), hasPath, strings.ContainsAny(lower, "先 再 然后 之后"))
	performance := score(40, strings.ContainsAny(lower, "并发 qps tps 耗时 延迟 p95 p99 吞吐 响应时间 性能 压测 负载"), hasNumber, strings.ContainsAny(lower, "压测 并发 qps"))
	security := score(40, strings.ContainsAny(lower, "权限 角色 登录 鉴权 认证 越权 加密 脱敏 安全 token"), strings.ContainsAny(lower, "越权 未授权 角色 权限"))

	return []model.RequirementDimension{
		dimResult(DimClarity, "清晰度", clarity, "需求描述的结构、背景与目标是否清楚", "补充背景、目标与验收口径，按条列出"),
		dimResult(DimTestability, "可测性", testability, "是否给出可验证的输入输出与断言依据", "补充接口路径、字段、状态码与期望结果，便于生成断言"),
		dimResult(DimBoundary, "边界条件", boundary, "是否覆盖边界、异常与极端场景", "补充边界值、空值、超长、重复提交与失败回退场景"),
		dimResult(DimDependency, "依赖与数据", dependency, "是否说明前置依赖、数据准备与调用顺序", "说明前置登录/数据准备与依赖接口，必要时画调用顺序"),
		dimResult(DimPerformance, "性能与容量", performance, "是否给出性能目标与容量口径", "补充目标 QPS、并发、p95/p99 与成功率达标线"),
		dimResult(DimSecurity, "安全与权限", security, "是否覆盖鉴权、权限与敏感数据要求", "补充角色权限、越权与未授权访问场景及敏感数据约束"),
	}
}

// dimResult 组装单个维度结果：低分时给建议
func dimResult(key, name string, score int, reason, suggestion string) model.RequirementDimension {
	item := model.RequirementDimension{Key: key, Name: name, Score: score, Reason: reason}
	if score < 70 {
		item.Suggestion = suggestion
	}
	return item
}

// gradeOf 分数转等级
func gradeOf(score int) string {
	switch {
	case score >= 85:
		return "A"
	case score >= 70:
		return "B"
	case score >= 55:
		return "C"
	default:
		return "D"
	}
}

// extractTestPoints 从需求文本提取测试点：按句子拆，叠加正向/负向/边界/性能/安全维度
func extractTestPoints(title, text string) []model.RequirementTestPoint {
	lower := strings.ToLower(text)
	points := make([]model.RequirementTestPoint, 0, 8)
	add := func(pointType, priority, title, expected string) {
		id := fmt.Sprintf("tp_%d", len(points)+1)
		points = append(points, model.RequirementTestPoint{
			ID:       id,
			Title:    title,
			Type:     pointType,
			Priority: priority,
			Expected: expected,
		})
	}
	// 主流程正向测试点：取需求里最像主流程的句子
	primary := firstSentence(text)
	if primary == "" {
		primary = title
	}
	add(PointPositive, "P0", "主流程："+clipText(primary, 40), "按需求描述返回成功结果")
	if pathPattern.MatchString(text) {
		add(PointPositive, "P1", "接口契约：状态码与关键字段", "返回 200 且关键字段存在、类型正确")
	}
	// 负向与边界
	add(PointNegative, "P1", "异常输入：缺少必填参数或非法值", "返回 4xx 且错误信息明确，不产生脏数据")
	add(PointBoundary, "P1", "边界值：空值、超长、重复提交", "边界输入被正确处理，不出现 5xx 或重复数据")
	if strings.ContainsAny(lower, "依赖 前置 登录 token 数据 数据库 接口 调用 上下游 关联 缓存") {
		add(PointNegative, "P1", "依赖失败：前置接口不可用或超时", "主流程失败可回退，错误可定位")
	}
	if strings.ContainsAny(lower, "并发 qps tps 耗时 延迟 p95 p99 吞吐 响应时间 性能 压测 负载") {
		add(PointPerformance, "P0", "性能目标：并发与响应时间达标", "达到目标 QPS 且 p95/p99 与成功率满足达标线")
	} else {
		add(PointPerformance, "P2", "容量基线：并发下的响应时间与成功率", "给出基线 p95 与成功率，后续按目标收紧")
	}
	if strings.ContainsAny(lower, "权限 角色 登录 鉴权 认证 越权 加密 脱敏 安全 token") {
		add(PointSecurity, "P0", "权限校验：未授权与越权访问被拒绝", "未携带凭证返回 401，越权返回 403")
	} else {
		add(PointSecurity, "P2", "权限兜底：未授权访问应被拒绝", "确认未授权访问被拒绝且不泄露敏感信息")
	}
	return points
}

// buildDrafts 按测试点生成用例草稿：带类型、优先级、套件与步骤
func buildDrafts(points []model.RequirementTestPoint, title, text string) []model.RequirementCaseDraft {
	drafts := make([]model.RequirementCaseDraft, 0, len(points))
	for index, point := range points {
		testType := "functional"
		suite := "功能回归"
		switch point.Type {
		case PointPerformance:
			testType = "performance"
			suite = "性能基线"
		case PointSecurity:
			suite = "安全与权限"
		case PointPositive, PointNegative, PointBoundary:
			if pathPattern.MatchString(text) {
				testType = "api"
			}
			suite = "接口回归"
		}
		priority := point.Priority
		draft := model.RequirementCaseDraft{
			ID:           fmt.Sprintf("draft_%d", index+1),
			TestPointID:  point.ID,
			Name:         fmt.Sprintf("%s - %s", title, point.Title),
			Description:  point.Expected,
			TestType:     testType,
			Priority:     priority,
			Suite:        suite,
			ReviewStatus: ReviewDraft,
			Steps: []model.RequirementDraftStep{
				{Action: "准备测试数据与前置条件（" + point.Title + "）", Expected: "前置条件就绪"},
				{Action: "执行场景：" + point.Title, Expected: point.Expected},
				{Action: "校验响应与数据状态", Expected: point.Expected},
			},
		}
		if testType == "performance" || testType == "api" {
			draft.Config = draftConfig(text)
		}
		drafts = append(drafts, draft)
	}
	return drafts
}

// draftConfig 从需求里识别接口生成最小配置骨架；识别不到就返回空
func draftConfig(text string) string {
	match := pathPattern.FindStringSubmatch(text)
	path := "/api/health"
	method := "GET"
	if len(match) >= 2 {
		path = match[1]
	}
	if upper := strings.ToUpper(text); strings.Contains(upper, "POST "+path) {
		method = "POST"
	} else if strings.Contains(upper, "PUT "+path) {
		method = "PUT"
	} else if strings.Contains(upper, "DELETE "+path) {
		method = "DELETE"
	}
	return fmt.Sprintf("host: https://api.example.com\nconcurrency: 1\nrequests: 1\napis:\n  - name: main\n    method: %s\n    path: %s\n    verify:\n      - type: STATUS_CODE\n        expect: 200\n", method, path)
}

// firstSentence 取第一句非空文本
func firstSentence(text string) string {
	for _, item := range sentenceSplit.Split(text, -1) {
		item = strings.TrimSpace(item)
		if item != "" {
			return item
		}
	}
	return ""
}

// firstLine 取首个非空行
func firstLine(text string) string {
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			return clipText(line, 40)
		}
	}
	return ""
}

// clipText 按字符截断
func clipText(text string, max int) string {
	runes := []rune(strings.TrimSpace(text))
	if len(runes) <= max {
		return string(runes)
	}
	return string(runes[:max]) + "…"
}

// ValidReviewStatus 校验用例评审状态
func ValidReviewStatus(status string) bool {
	switch status {
	case ReviewDraft, ReviewPending, ReviewApproved, ReviewRejected:
		return true
	}
	return false
}
