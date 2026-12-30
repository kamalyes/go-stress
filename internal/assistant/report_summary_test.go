package assistant

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	llmx "github.com/kamalyes/go-llmx"
	"github.com/stretchr/testify/require"
)

func TestReportSummaryMCP(t *testing.T) {
	calls := 0
	model := &scriptedModel{reply: func(_ int, m []llmx.Message) (*llmx.Response, error) {
		calls++
		require.Len(t, m, 2)
		data := m[1].String()
		for _, want := range []string{"0.831", "unmet", "offset_sec", "nearby", "highest_api_p95_ms", "接口1", "600", "超时"} {
			require.Contains(t, data, want)
		}
		require.NotContains(t, data, "private")
		return textResponse("尾延迟超出标准。", 1), nil
	}}
	s := newScriptedService(t, Settings{}, model)
	dir := filepath.Join(s.tools.RunsDir(), "r1")
	require.NoError(t, os.MkdirAll(dir, 0700))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "report.json"), []byte(`{"is_completed":true,"total_requests":600,"errors":{"private timeout":2},"p95_latency":0.831,"thresholds":[{"metric":"p95","condition":"<0.8","actual":0.831,"passed":false}],"target":"private","api_stats":[{"name":"private-api","url":"private"}],"timeseries":{"points":[{"req":1,"t":1,"p95":1.32,"api":[{"name":"private-peak","p95":1.32,"req":1}]},{"req":2,"t":2,"p95":0.7}]}}`), 0600))
	for body, status := range map[string]int{`{}`: 400, `{"run_id":"../r1"}`: 400, `{"run_id":"r1","dir":"/"}`: 400, `{"run_id":"r2"}`: 422, `{"run_id":"r1"}`: 200} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/api/v1/assistant/report-summary", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		s.HandleReportSummary(rec, req)
		require.Equal(t, status, rec.Code, rec.Body.String())
		if status == 200 {
			require.Contains(t, rec.Body.String(), "1/1 项目标未达成")
			require.Contains(t, rec.Body.String(), "private-api")
		}
	}
	require.Equal(t, 1, calls)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/v1/assistant/report-summary", strings.NewReader(`{"run_id":"r1","refresh":true}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	s.HandleReportSummary(rec, req)
	require.Contains(t, rec.Header().Get("Content-Type"), "text/event-stream")
	body := rec.Body.String()
	require.Equal(t, 2, strings.Count(body, "event: tool_start"))
	require.Equal(t, 2, strings.Count(body, "event: tool_end"))
	require.Contains(t, body, "event: text")
	require.Contains(t, body, "event: done")
	require.Contains(t, body, "1/1 项目标未达成")
	require.NotContains(t, body, "private timeout")
}

func TestReportReuseAcrossRequests(t *testing.T) {
	model := &scriptedModel{reply: func(i int, _ []llmx.Message) (*llmx.Response, error) {
		if i == 1 {
			return nil, os.ErrInvalid
		}
		return textResponse("已生成", 1), nil
	}}
	s := newScriptedService(t, Settings{}, model)
	dir := filepath.Join(s.tools.RunsDir(), "r1")
	require.NoError(t, os.MkdirAll(dir, 0700))
	path := filepath.Join(dir, "report.json")
	require.NoError(t, os.WriteFile(path, []byte(`{"is_completed":true,"total_requests":16}`), 0600))
	post := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		s.HandleReportSummary(rec, req)
		return rec
	}
	const normal = `{"run_id":"r1"}`
	require.Equal(t, 200, post(normal).Code)
	second := post(normal)
	require.Contains(t, second.Body.String(), `"cached":true`)
	require.Equal(t, 1, model.callCount())
	require.Equal(t, 502, post(`{"run_id":"r1","refresh":true}`).Code)
	require.Contains(t, post(normal).Body.String(), "已生成")
	require.Equal(t, 2, model.callCount())
	require.NoError(t, os.WriteFile(filepath.Join(dir, "manifest.json"), []byte("{}"), 0600))
	require.Equal(t, 200, post(normal).Code)
	require.Equal(t, 3, model.callCount())
	require.NoError(t, os.WriteFile(path, []byte(`{"is_completed":true,"total_requests":1600}`), 0600))
	require.Equal(t, 200, post(normal).Code)
	require.Equal(t, 4, model.callCount())
	require.NoError(t, os.Remove(path))
	require.Equal(t, 422, post(normal).Code)
}

func TestReportConcurrentReads(t *testing.T) {
	entered := make(chan struct{}, 1)
	release := make(chan struct{})
	model := &scriptedModel{reply: func(i int, _ []llmx.Message) (*llmx.Response, error) {
		if i == 0 {
			entered <- struct{}{}
		}
		<-release
		return textResponse("复盘正文", 1), nil
	}}
	s := newScriptedService(t, Settings{}, model)
	dir := filepath.Join(s.tools.RunsDir(), "r2")
	require.NoError(t, os.MkdirAll(dir, 0700))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "report.json"), []byte(`{"is_completed":true,"total_requests":10}`), 0600))
	results := make(chan *httptest.ResponseRecorder, 8)
	post := func() {
		req := httptest.NewRequest("POST", "/", strings.NewReader(`{"run_id":"r2"}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		s.HandleReportSummary(rec, req)
		results <- rec
	}
	go post()
	<-entered
	for i := 0; i < 7; i++ {
		go post()
	}
	close(release)
	for i := 0; i < 8; i++ {
		rec := <-results
		require.Equal(t, 200, rec.Code)
		require.Contains(t, rec.Body.String(), "复盘正文")
	}
	require.Equal(t, 1, model.callCount())
}
