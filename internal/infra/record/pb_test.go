/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\infra\record\pb_test.go
 * @Description: 录制记录与 proto 的转换契约测试：字段对齐、时间换算、请求头映射与批量顺序
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package recorder

import (
	"testing"
	"time"

	consolepb "github.com/kamalyes/go-stress/apis/console"
	"github.com/kamalyes/go-stress/pkg/pbmo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEntryToPBContract(t *testing.T) {
	pbmo.Register[Entry, consolepb.RecordEntry]()
	pbmo.Register[EntryView, consolepb.RecordEntryView]()

	at := time.Date(2026, 12, 16, 10, 30, 0, 123456789, time.UTC)
	entry := &Entry{
		Seq:              3,
		Time:             at,
		Method:           "POST",
		URL:              "https://example.test/api/ping",
		Status:           201,
		MimeType:         "application/json",
		RequestHeaders:   map[string]string{"Content-Type": "application/json"},
		RequestBody:      `{"ok":true}`,
		ResponseHeaders:  map[string]string{"X-Trace": "abc"},
		ResponseBody:     `{"id":1}`,
		ResponseEncoding: "base64",
	}

	out, err := entry.ToPB()
	require.NoError(t, err)
	assert.Equal(t, int32(3), out.GetSeq())
	assert.Equal(t, "POST", out.GetMethod())
	assert.Equal(t, "https://example.test/api/ping", out.GetUrl())
	assert.Equal(t, int32(201), out.GetStatus())
	assert.Equal(t, "application/json", out.GetMimeType())
	assert.Equal(t, map[string]string{"Content-Type": "application/json"}, out.GetRequestHeaders())
	assert.Equal(t, `{"ok":true}`, out.GetRequestBody())
	assert.Equal(t, map[string]string{"X-Trace": "abc"}, out.GetResponseHeaders())
	assert.Equal(t, `{"id":1}`, out.GetResponseBody())
	assert.Equal(t, "base64", out.GetResponseEncoding())
	require.NotNil(t, out.GetTime())
	assert.True(t, out.GetTime().AsTime().Equal(at))

	detail, err := entry.ToDetail()
	require.NoError(t, err)
	assert.Equal(t, out.GetSeq(), detail.GetEntry().GetSeq())
	assert.Equal(t, out.GetUrl(), detail.GetEntry().GetUrl())

	views, err := EntryViewsToPB([]EntryView{
		{Seq: 1, Time: at, Method: "GET", URL: "https://example.test/a", Status: 200},
		{Seq: 2, Time: at.Add(time.Second), Method: "GET", URL: "https://example.test/b", Status: 404},
	})
	require.NoError(t, err)
	require.Len(t, views, 2)
	assert.Equal(t, int32(1), views[0].GetSeq())
	assert.Equal(t, int32(404), views[1].GetStatus())
	assert.True(t, views[1].GetTime().AsTime().Equal(at.Add(time.Second)))

	// 零值时间在协议里保持缺省
	zero, err := (&EntryView{Seq: 9}).ToPB()
	require.NoError(t, err)
	assert.Nil(t, zero.GetTime())
}
