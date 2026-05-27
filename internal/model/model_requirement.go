/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\model\model_requirement.go
 * @Description: 需求评审领域模型：六维评分、测试点与用例草稿
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package model

import "time"

// RequirementDimension 单个维度的评分与改进建议
//
// [EN] Score and suggestion of one requirement review dimension.
type RequirementDimension struct {
	Key        string `json:"key"`
	Name       string `json:"name"`
	Score      int    `json:"score"` // 0-100
	Reason     string `json:"reason"`
	Suggestion string `json:"suggestion,omitempty"`
}

// RequirementTestPoint 从需求提取的测试点
//
// [EN] Test point extracted from a requirement.
type RequirementTestPoint struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Type     string `json:"type"`
	Priority string `json:"priority"` // P0-P3
	Expected string `json:"expected"`
	Source   string `json:"source,omitempty"`
}

// RequirementDraftStep 用例草稿步骤
//
// [EN] One step of a case draft.
type RequirementDraftStep struct {
	Action   string `json:"action"`
	Expected string `json:"expected"`
}

// RequirementCaseDraft 由测试点生成的用例草稿
//
// [EN] Case draft generated from a test point.
type RequirementCaseDraft struct {
	ID           string                 `json:"id"`
	TestPointID  string                 `json:"test_point_id"`
	Name         string                 `json:"name"`
	Description  string                 `json:"description"`
	TestType     string                 `json:"test_type"` // api / functional / performance / integration
	Priority     string                 `json:"priority"`
	Suite        string                 `json:"suite"`
	ReviewStatus string                 `json:"review_status"`
	Steps        []RequirementDraftStep `json:"steps"`
	Config       string                 `json:"config,omitempty"`
}

// RequirementReview 一次需求评审结果
//
// [EN] One requirement review record.
type RequirementReview struct {
	ID             string                 `json:"id"`
	Title          string                 `json:"title"`
	Requirement    string                 `json:"requirement"`
	Dimensions     []RequirementDimension `json:"dimensions"`
	TotalScore     int                    `json:"total_score"`
	Grade          string                 `json:"grade"` // A/B/C/D
	TestPoints     []RequirementTestPoint `json:"test_points"`
	Drafts         []RequirementCaseDraft `json:"drafts"`
	Status         string                 `json:"status"` // reviewed / converted
	ConvertedCases []string               `json:"converted_cases,omitempty"`
	CreatedAt      time.Time              `json:"created_at"`
	UpdatedAt      time.Time              `json:"updated_at"`
}
