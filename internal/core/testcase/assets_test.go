/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\core\testcase\assets_test.go
 * @Description: 用例资产增强测试：类型/优先级/套件更新、校验与 CSV 导入导出
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package testcase

import (
	"strings"
	"testing"

	"github.com/kamalyes/go-logger"
	consolepb "github.com/kamalyes/go-stress/apis/console"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUpdateAssetAndListBySuite(t *testing.T) {
	store := NewStore(t.TempDir(), logger.NewEmptyLogger())
	created, err := store.createCase(&consolepb.CreateCaseRequest{Name: "ping", Content: testCaseConfig})
	require.NoError(t, err)

	updated, err := store.UpdateAsset(created.ID, CaseAsset{
		TestType:     "API",
		Priority:     "p0",
		Suite:        "接口回归",
		ReviewStatus: "approved",
		Owner:        "qa",
		Tags:         []string{"hot", " "},
	})
	require.NoError(t, err)
	assert.Equal(t, "api", updated.TestType)
	assert.Equal(t, "P0", updated.Priority)
	assert.Equal(t, "接口回归", updated.Suite)
	assert.Equal(t, "approved", updated.ReviewStatus)
	assert.Equal(t, "qa", updated.Owner)
	assert.Equal(t, []string{"hot"}, updated.Tags)

	require.Len(t, store.ListBySuite("接口回归"), 1)
	require.Empty(t, store.ListBySuite("其它套件"))

	// 非法枚举被拒绝
	_, err = store.UpdateAsset(created.ID, CaseAsset{TestType: "unknown"})
	require.ErrorContains(t, err, "测试类型")
	_, err = store.UpdateAsset(created.ID, CaseAsset{Priority: "P9"})
	require.ErrorContains(t, err, "优先级")
	_, err = store.UpdateAsset(created.ID, CaseAsset{ReviewStatus: "weird"})
	require.ErrorContains(t, err, "评审状态")
	_, err = store.UpdateAsset("missing", CaseAsset{Priority: "P1"})
	require.ErrorContains(t, err, "用例不存在")
}

func TestExportParseCSVRoundTrip(t *testing.T) {
	store := NewStore(t.TempDir(), logger.NewEmptyLogger())
	created, err := store.createCase(&consolepb.CreateCaseRequest{Name: "查询订单", Description: "登录后查询", Content: testCaseConfig})
	require.NoError(t, err)
	_, err = store.UpdateAsset(created.ID, CaseAsset{
		TestType: "performance", Priority: "P1", Suite: "性能基线", ReviewStatus: "pending", Owner: "linmi", Tags: []string{"order", "api"},
	})
	require.NoError(t, err)

	csvData := ExportCasesCSV(store.List())
	assert.True(t, strings.HasPrefix(string(csvData), "\ufeff"))
	assert.Contains(t, string(csvData), "查询订单")

	rows, errs, err := ParseCasesCSV(csvData)
	require.NoError(t, err)
	assert.Empty(t, errs)
	require.Len(t, rows, 1)
	assert.Equal(t, "查询订单", rows[0].Name)
	assert.Equal(t, "performance", rows[0].TestType)
	assert.Equal(t, "P1", rows[0].Priority)
	assert.Equal(t, []string{"order", "api"}, rows[0].Tags)

	// 导入新建用例并写入资产属性
	importCSV := "\ufeffname,description,test_type,priority,suite,review_status,owner,tags\n" +
		"下单接口,创建订单,api,P0,接口回归,draft,tester,order|write\n" +
		"坏行,,api,P9,,draft,,,\n"
	imported, importErrs, err := store.ImportAssetsCSV([]byte(importCSV), "")
	require.NoError(t, err)
	require.Len(t, imported, 1)
	require.Len(t, importErrs, 1)
	assert.Contains(t, importErrs[0], "P9")
	importedCase, ok := store.Get(imported[0])
	require.True(t, ok)
	assert.Equal(t, "api", importedCase.TestType)
	assert.Equal(t, "P0", importedCase.Priority)
	assert.Equal(t, "接口回归", importedCase.Suite)
}

func TestParseCasesCSVRejectsBadInput(t *testing.T) {
	_, _, err := ParseCasesCSV([]byte(""))
	require.Error(t, err)
	_, _, err = ParseCasesCSV([]byte("id,description\n1,2\n"))
	require.ErrorContains(t, err, "name")
}
