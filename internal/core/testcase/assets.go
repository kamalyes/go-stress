/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\core\testcase\assets.go
 * @Description: 用例资产增强：类型/优先级/审核状态/套件维护与 Excel 兼容 CSV 导入导出
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package testcase

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"strings"
	"time"

	consolepb "github.com/kamalyes/go-stress/apis/console"
	"github.com/kamalyes/go-stress/internal/model"
)

// CaseAsset 用例资产属性：类型、优先级、套件、评审状态与维护人
type CaseAsset struct {
	TestType     string   `json:"test_type,omitempty"`
	Priority     string   `json:"priority,omitempty"`
	Suite        string   `json:"suite,omitempty"`
	ReviewStatus string   `json:"review_status,omitempty"`
	Owner        string   `json:"owner,omitempty"`
	Tags         []string `json:"tags,omitempty"`
}

// 允许的用例资产枚举
var (
	validTestTypes = map[string]bool{"": true, "api": true, "functional": true, "performance": true, "integration": true}
	validPriority  = map[string]bool{"": true, "P0": true, "P1": true, "P2": true, "P3": true}
	validReview    = map[string]bool{"": true, "draft": true, "pending": true, "approved": true, "rejected": true}
)

// normalizeAsset 校验并规整资产字段
func normalizeAsset(asset *CaseAsset) error {
	asset.TestType = strings.ToLower(strings.TrimSpace(asset.TestType))
	if !validTestTypes[asset.TestType] {
		return fmt.Errorf("测试类型只支持 api / functional / performance / integration，收到 %q", asset.TestType)
	}
	asset.Priority = strings.ToUpper(strings.TrimSpace(asset.Priority))
	if !validPriority[asset.Priority] {
		return fmt.Errorf("优先级只支持 P0 / P1 / P2 / P3，收到 %q", asset.Priority)
	}
	asset.ReviewStatus = strings.ToLower(strings.TrimSpace(asset.ReviewStatus))
	if !validReview[asset.ReviewStatus] {
		return fmt.Errorf("评审状态只支持 draft / pending / approved / rejected，收到 %q", asset.ReviewStatus)
	}
	asset.Suite = strings.TrimSpace(asset.Suite)
	asset.Owner = strings.TrimSpace(asset.Owner)
	cleanTags := make([]string, 0, len(asset.Tags))
	for _, tag := range asset.Tags {
		tag = strings.TrimSpace(tag)
		if tag != "" {
			cleanTags = append(cleanTags, tag)
		}
	}
	asset.Tags = cleanTags
	return nil
}

// UpdateAsset 更新用例资产属性：只改传入字段，未传字段保持原值
func (s *Store) UpdateAsset(id string, asset CaseAsset) (*model.Case, error) {
	if err := normalizeAsset(&asset); err != nil {
		return nil, err
	}
	c, ok := s.Get(id)
	if !ok {
		return nil, fmt.Errorf("用例不存在: %s", id)
	}
	if asset.TestType != "" {
		c.TestType = asset.TestType
	}
	if asset.Priority != "" {
		c.Priority = asset.Priority
	}
	if asset.Suite != "" {
		c.Suite = asset.Suite
	}
	if asset.ReviewStatus != "" {
		c.ReviewStatus = asset.ReviewStatus
	}
	if asset.Owner != "" {
		c.Owner = asset.Owner
	}
	if asset.Tags != nil {
		c.Tags = asset.Tags
	}
	c.UpdatedAt = time.Now()
	if err := s.save(c); err != nil {
		return nil, err
	}
	return c, nil
}

// ListBySuite 按套件筛选用例；suite 为空返回全部
func (s *Store) ListBySuite(suite string) []*model.Case {
	suite = strings.TrimSpace(suite)
	all := s.List()
	if suite == "" {
		return all
	}
	out := make([]*model.Case, 0, len(all))
	for _, item := range all {
		if item.Suite == suite {
			out = append(out, item)
		}
	}
	return out
}

// 用例资产 CSV 表头：与 Excel 直接互通（UTF-8 BOM）
var caseAssetHeader = []string{"id", "name", "description", "test_type", "priority", "suite", "review_status", "owner", "tags"}

// ExportCasesCSV 导出用例资产清单为 Excel 兼容 CSV（带 BOM）
func ExportCasesCSV(cases []*model.Case) []byte {
	var buf bytes.Buffer
	buf.WriteString("\ufeff")
	writer := csv.NewWriter(&buf)
	_ = writer.Write(caseAssetHeader)
	for _, item := range cases {
		_ = writer.Write([]string{
			item.ID,
			item.Name,
			item.Description,
			item.TestType,
			item.Priority,
			item.Suite,
			item.ReviewStatus,
			item.Owner,
			strings.Join(item.Tags, "|"),
		})
	}
	writer.Flush()
	return buf.Bytes()
}

// CaseAssetRow 从 CSV 解析出的一行用例资产
type CaseAssetRow struct {
	Name         string
	Description  string
	TestType     string
	Priority     string
	Suite        string
	ReviewStatus string
	Owner        string
	Tags         []string
}

// ParseCasesCSV 解析 CSV：按表头取列，缺列按空值；非法行返回错误明细
func ParseCasesCSV(data []byte) ([]CaseAssetRow, []string, error) {
	text := strings.TrimPrefix(string(data), "\ufeff")
	reader := csv.NewReader(strings.NewReader(text))
	reader.FieldsPerRecord = -1
	reader.TrimLeadingSpace = true
	records, err := reader.ReadAll()
	if err != nil {
		return nil, nil, fmt.Errorf("解析 CSV 失败: %w", err)
	}
	if len(records) < 2 {
		return nil, nil, fmt.Errorf("CSV 至少需要表头与一行数据")
	}
	index := make(map[string]int, len(records[0]))
	for i, name := range records[0] {
		index[strings.ToLower(strings.TrimSpace(name))] = i
	}
	if _, ok := index["name"]; !ok {
		return nil, nil, fmt.Errorf("CSV 表头缺少 name 列")
	}
	get := func(row []string, key string) string {
		pos, ok := index[key]
		if !ok || pos >= len(row) {
			return ""
		}
		return strings.TrimSpace(row[pos])
	}
	rows := make([]CaseAssetRow, 0, len(records)-1)
	var errs []string
	for i, record := range records[1:] {
		name := get(record, "name")
		if name == "" {
			errs = append(errs, fmt.Sprintf("第 %d 行缺少 name", i+2))
			continue
		}
		row := CaseAssetRow{
			Name:         name,
			Description:  get(record, "description"),
			TestType:     get(record, "test_type"),
			Priority:     get(record, "priority"),
			Suite:        get(record, "suite"),
			ReviewStatus: get(record, "review_status"),
			Owner:        get(record, "owner"),
		}
		if rawTags := get(record, "tags"); rawTags != "" {
			for _, tag := range strings.Split(rawTags, "|") {
				if tag = strings.TrimSpace(tag); tag != "" {
					row.Tags = append(row.Tags, tag)
				}
			}
		}
		asset := CaseAsset{TestType: row.TestType, Priority: row.Priority, ReviewStatus: row.ReviewStatus}
		if err := normalizeAsset(&asset); err != nil {
			errs = append(errs, fmt.Sprintf("第 %d 行 %s: %v", i+2, name, err))
			continue
		}
		rows = append(rows, row)
	}
	return rows, errs, nil
}

// defaultAssetContent 导入 CSV 时新建用例的默认配置正文
const defaultAssetContent = `host: https://api.example.com
concurrency: 1
requests: 1
apis:
  - name: health
    method: GET
    path: /api/health
    verify:
      - type: STATUS_CODE
        expect: 200
`

// ImportAssetsCSV 从 CSV 导入用例：新建用例并写入资产属性
func (s *Store) ImportAssetsCSV(data []byte, folderID string) ([]string, []string, error) {
	rows, rowErrs, err := ParseCasesCSV(data)
	if err != nil {
		return nil, nil, err
	}
	imported := make([]string, 0, len(rows))
	errs := append([]string{}, rowErrs...)
	for _, row := range rows {
		resp, createErr := s.Create(&consolepb.CreateCaseRequest{
			Name:         row.Name,
			Description:  row.Description,
			FolderId:     folderID,
			Tags:         row.Tags,
			Content:      defaultAssetContent,
			ReviewStatus: row.ReviewStatus,
			Owner:        row.Owner,
			Filename:     "config.yaml",
		})
		if createErr != nil {
			errs = append(errs, fmt.Sprintf("创建用例 %s 失败: %v", row.Name, createErr))
			continue
		}
		caseID := resp.GetCase().GetId()
		if _, updateErr := s.UpdateAsset(caseID, CaseAsset{
			TestType:     row.TestType,
			Priority:     row.Priority,
			Suite:        row.Suite,
			ReviewStatus: row.ReviewStatus,
			Owner:        row.Owner,
		}); updateErr != nil {
			errs = append(errs, fmt.Sprintf("更新用例 %s 资产属性失败: %v", row.Name, updateErr))
			continue
		}
		imported = append(imported, caseID)
	}
	return imported, errs, nil
}
