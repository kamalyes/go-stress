/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:20:10
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:20:10
 * @FilePath: \go-stress\internal\distributed\slave\stats_utf8_test.go
 * @Description: 上报前 UTF-8 修复测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package slave

import (
	"testing"
	"unicode/utf8"

	pb "github.com/kamalyes/go-stress/apis"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

// halfRune 「商」的前两个字节：按字节截断中文时得到的半个字符
var halfRune = string([]byte("商")[:2])

// TestSanitizeUTF8Valid 合法消息不改动，也不报字段
func TestSanitizeUTF8Valid(t *testing.T) {
	req := &pb.ReportStatsRequest{SlaveId: "node-1", ErrorTypes: map[string]int64{"超时": 1}}
	assert.Empty(t, sanitizeUTF8(req))
	assert.Equal(t, "node-1", req.SlaveId)
	assert.Equal(t, int64(1), req.ErrorTypes["超时"])
}

// TestSanitizeUTF8FixesNestedAndMapKeys 嵌套 repeated 消息、普通字段与 map 键都被修好，修后能序列化
func TestSanitizeUTF8FixesNestedAndMapKeys(t *testing.T) {
	req := &pb.ReportStatsRequest{
		TaskId:      "task-" + halfRune,
		SlowSamples: []*pb.SlowSample{{Api: "提交订单", Response: `{"name":"` + halfRune}},
		ErrorTypes:  map[string]int64{"验证失败" + halfRune: 3},
	}
	_, err := proto.Marshal(req)
	require.Error(t, err, "修复前应序列化失败")

	fixed := sanitizeUTF8(req)
	assert.ElementsMatch(t, []string{
		"ReportStatsRequest.task_id",
		"ReportStatsRequest.slow_samples[].response",
		"ReportStatsRequest.error_types{key}",
	}, fixed)

	assert.True(t, utf8.ValidString(req.TaskId))
	assert.True(t, utf8.ValidString(req.SlowSamples[0].Response))
	assert.Equal(t, "提交订单", req.SlowSamples[0].Api)
	assert.Equal(t, int64(3), req.ErrorTypes["验证失败"+invalidUTF8Replacement])
	_, err = proto.Marshal(req)
	assert.NoError(t, err)
}

// TestSanitizeUTF8Nil 空消息安全返回
func TestSanitizeUTF8Nil(t *testing.T) {
	assert.Nil(t, sanitizeUTF8(nil))
}
