/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\repository\repository_new_stores_test.go
 * @Description: 新增文件仓储单测：需求评审、回归规格、长稳断点、更新记录与出口回执
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package repository

import (
	"testing"
	"time"

	"github.com/kamalyes/go-stress/internal/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRequirementStoreLifecycle(t *testing.T) {
	dir := t.TempDir()
	store := NewRequirementStore(dir)
	review := &model.RequirementReview{
		ID:          "rv_1",
		Title:       "下单接口",
		Requirement: "GET /api/order",
		TotalScore:  86,
		Grade:       "A",
		Status:      "reviewed",
	}
	require.NoError(t, store.Save(review))
	loaded, err := store.Get("rv_1")
	require.NoError(t, err)
	assert.Equal(t, 86, loaded.TotalScore)

	updated, err := store.MarkConverted("rv_1", []string{"case-1", "case-2"})
	require.NoError(t, err)
	assert.Equal(t, "converted", updated.Status)
	assert.Equal(t, []string{"case-1", "case-2"}, updated.ConvertedCases)

	list, err := store.List(0)
	require.NoError(t, err)
	require.Len(t, list, 1)
	require.NoError(t, store.Delete("rv_1"))
	_, err = store.Get("rv_1")
	assert.Error(t, err)
}

func TestRegressionStoreLifecycle(t *testing.T) {
	store := NewRegressionStore(t.TempDir())
	spec := model.RegressionSpec{ID: "rg_1", Name: "登录失败", URL: "https://api.example.com/login", Method: "POST"}
	saved, err := store.Save(spec)
	require.NoError(t, err)
	assert.Equal(t, 200, saved.ExpectedStatus)

	savedList, err := store.SaveAll([]model.RegressionSpec{
		{ID: "rg_2", Name: "列表", URL: "https://api.example.com/list", Method: "GET"},
	})
	require.NoError(t, err)
	require.Len(t, savedList, 1)

	list, err := store.List()
	require.NoError(t, err)
	assert.Len(t, list, 2)
	got, err := store.Get("rg_1")
	require.NoError(t, err)
	assert.Equal(t, "登录失败", got.Name)
	require.NoError(t, store.Delete("rg_1"))
	_, err = store.Get("rg_1")
	assert.Error(t, err)
}

func TestResilienceCheckpointStore(t *testing.T) {
	store := NewResilienceCheckpointStore(t.TempDir())
	saved, err := store.Save(model.ResilienceCheckpoint{
		TaskID:            "task-1",
		TotalRequests:     1000,
		CompletedRequests: 100,
		Phase:             "running",
		Attempts:          1,
	})
	require.NoError(t, err)
	assert.False(t, saved.StartedAt.IsZero())

	loaded, err := store.Get("task-1")
	require.NoError(t, err)
	assert.Equal(t, uint64(100), loaded.CompletedRequests)

	list, err := store.List()
	require.NoError(t, err)
	require.Len(t, list, 1)
	require.NoError(t, store.Delete("task-1"))
	_, err = store.Get("task-1")
	assert.Error(t, err)
}

func TestUpdateRecordStore(t *testing.T) {
	store := NewUpdateRecordStore(t.TempDir() + "/records.json")
	require.NoError(t, store.Append(model.UpdateRecord{Version: "1.0.1", Status: "applied"}))
	require.NoError(t, store.Append(model.UpdateRecord{Version: "1.0.2", Status: "failed"}))
	records := store.List()
	require.Len(t, records, 2)
	assert.Equal(t, "1.0.2", records[0].Version)
	assert.False(t, records[0].At.IsZero())
}

func TestEgressReceiptStoreRing(t *testing.T) {
	store := NewEgressReceiptStore(5)
	for i := 0; i < 8; i++ {
		store.Record(model.EgressReceipt{Target: "https://api.example.com", At: time.Now()})
	}
	all := store.List(0)
	require.Len(t, all, 5)
	require.NotEmpty(t, all[0].ID)
	assert.Equal(t, "direct", all[0].Mode)
	store.Reset()
	assert.Empty(t, store.List(0))
}
