/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-12-26 10:50:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-12-26 10:50:00
 * @FilePath: \go-stress\pkg\executor\httpcache_test.go
 * @Description: HTTP 缓存：新鲜期复用、条件请求与 304、清空与淘汰、报告记账
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package executor

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/pkg/statistics"
	"github.com/kamalyes/go-stress/pkg/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// cacheServer 记录每个路径收到的全量请求与 304
type cacheServer struct {
	mu          sync.Mutex
	full        map[string]int
	notModified map[string]int
	tokens      []string
	foreign     int // 资源请求带了不属于自己的校验值
}

func (s *cacheServer) count(m map[string]int, path string) {
	s.mu.Lock()
	m[path]++
	s.mu.Unlock()
}

func newCacheServer(t *testing.T) (*cacheServer, string) {
	t.Helper()
	cs := &cacheServer{full: map[string]int{}, notModified: map[string]int{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		etag := `"v1-` + strings.Trim(r.URL.Path, "/") + `"`
		revalidate := func() bool {
			if r.Header.Get("If-None-Match") == etag {
				cs.count(cs.notModified, r.URL.Path)
				w.Header().Set("ETag", etag)
				w.WriteHeader(http.StatusNotModified)
				return true
			}
			cs.count(cs.full, r.URL.Path)
			return false
		}
		switch r.URL.Path {
		case "/page": // 每次都要验证的页面
			w.Header().Set("Cache-Control", "no-cache")
			if revalidate() {
				return
			}
			w.Header().Set("ETag", etag)
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<html><head><link rel="stylesheet" href="/b.css"></head>`+
				`<body data-token="tk-42"><img src="/a.png"><script src="/c.js"></script></body></html>`)
		case "/fresh": // 一小时内可直接复用的页面
			cs.count(cs.full, r.URL.Path)
			w.Header().Set("Cache-Control", "max-age=3600")
			fmt.Fprint(w, `token=tk-77`)
		case "/use":
			cs.mu.Lock()
			cs.tokens = append(cs.tokens, r.URL.Query().Get("t"))
			cs.mu.Unlock()
		case "/a.png", "/b.css":
			if r.Header.Get("If-None-Match") != "" {
				cs.mu.Lock()
				cs.foreign++
				cs.mu.Unlock()
			}
			cs.count(cs.full, r.URL.Path)
			w.Header().Set("Cache-Control", "max-age=3600")
		case "/c.js":
			if revalidate() {
				return
			}
			w.Header().Set("ETag", etag)
		case "/nostore":
			cs.count(cs.full, r.URL.Path)
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("ETag", etag)
		}
	}))
	t.Cleanup(srv.Close)
	return cs, srv.URL
}

func runCached(t *testing.T, apis []config.APIConfig, iterations uint64, cache *config.HTTPCacheConfig) *statistics.Report {
	t.Helper()
	result := RunTask(RunOptions{
		Logger: logger.NewEmptyLogger(), StorageMode: StorageModeMemory,
		NoReport: true, NoPrint: true, NoWait: true,
		ConfigFunc: func() *config.Config {
			cfg := config.DefaultConfig()
			cfg.Concurrency = 1
			cfg.Requests = iterations
			cfg.Timeout = 5 * time.Second
			cfg.Advanced.DisableRealtime = true
			cfg.HTTP.Cache = cache
			cfg.APIs = apis
			return cfg
		},
	})
	require.NoError(t, result.Error)
	require.NotNil(t, result.Report)
	return result.Report
}

func apiStat(r *statistics.Report, name string) statistics.APIStat {
	for _, s := range r.APIStats {
		if s.Name == name {
			return s
		}
	}
	return statistics.APIStat{}
}

func cacheRow(r *statistics.Report, name string) statistics.CacheResult {
	for _, c := range r.Cache {
		if c.API == name {
			return c
		}
	}
	return statistics.CacheResult{}
}

// TestHTTPCacheRevalidatesAndReuses 页面每次验证得到 304，断言仍按缓存内容通过；资源新鲜的直接复用、过期的验证
func TestHTTPCacheRevalidatesAndReuses(t *testing.T) {
	cs, base := newCacheServer(t)
	report := runCached(t, []config.APIConfig{{
		Name: "page", URL: base + "/page", Method: http.MethodGet, Headers: map[string]string{"Cookie": "s=1"},
		Verify:            []config.VerifyConfig{{Type: types.VerifyTypeContains, Expect: "tk-42"}},
		EmbeddedResources: &config.EmbeddedResourcesConfig{Concurrency: 3, Max: 10},
	}}, 5, &config.HTTPCacheConfig{})

	assert.Equal(t, 1, cs.full["/page"])
	assert.Equal(t, 4, cs.notModified["/page"])
	assert.Equal(t, 1, cs.full["/a.png"], "新鲜期内不该再请求")
	assert.Equal(t, 1, cs.full["/b.css"])
	assert.Equal(t, 1, cs.full["/c.js"])
	assert.Equal(t, 4, cs.notModified["/c.js"])
	assert.Zero(t, cs.foreign, "资源请求不能带上页面的校验值")

	page := apiStat(report, "page")
	assert.EqualValues(t, 5, page.Requests)
	assert.EqualValues(t, 0, page.Failed, "304 时断言应按缓存内容判定")
	assert.EqualValues(t, 4, page.StatusCodes[http.StatusNotModified], "报告记线上真实的 304")
	assert.EqualValues(t, 1, page.StatusCodes[http.StatusOK])

	res := apiStat(report, "page"+ResourceAPISuffix)
	assert.EqualValues(t, 7, res.Requests) // a、b 各 1 次，c 1 次全量 + 4 次验证

	assert.Equal(t, statistics.CacheResult{API: "page", Requests: 5, Conditional: 4, NotModified: 4, ReuseRate: 80},
		cacheRow(report, "page"))
	assert.Equal(t, statistics.CacheResult{API: "page" + ResourceAPISuffix, Requests: 7, Hits: 8,
		Conditional: 4, NotModified: 4, HitRate: 53.33, ReuseRate: 80}, cacheRow(report, "page"+ResourceAPISuffix))
}

// TestHTTPCacheFreshHitKeepsExtractedVars 新鲜期内复用不发请求，提取器照常从缓存内容取值
func TestHTTPCacheFreshHitKeepsExtractedVars(t *testing.T) {
	cs, base := newCacheServer(t)
	report := runCached(t, []config.APIConfig{
		{Name: "fresh", URL: base + "/fresh", Method: http.MethodGet,
			Extractors: []config.ExtractorConfig{{Name: "token", Type: types.ExtractorTypeRegex, Regex: `token=(\S+)`}}},
		{Name: "use", URL: base + "/use?t={{.fresh.token}}", Method: http.MethodGet, DependsOn: []string{"fresh"}},
	}, 3, &config.HTTPCacheConfig{})

	assert.Equal(t, 1, cs.full["/fresh"])
	assert.Equal(t, []string{"tk-77", "tk-77", "tk-77"}, cs.tokens)
	assert.EqualValues(t, 1, apiStat(report, "fresh").Requests, "直接复用不记请求")
	assert.Equal(t, statistics.CacheResult{API: "fresh", Requests: 1, Hits: 2, HitRate: 66.67, ReuseRate: 66.67},
		cacheRow(report, "fresh"))
}

// TestHTTPCacheOptions 每轮清空、总是验证、no-store 与未配置时的行为
func TestHTTPCacheOptions(t *testing.T) {
	t.Run("每轮清空：每轮都按首次访问", func(t *testing.T) {
		cs, base := newCacheServer(t)
		runCached(t, []config.APIConfig{{Name: "fresh", URL: base + "/fresh", Method: http.MethodGet}},
			3, &config.HTTPCacheConfig{ClearEachIteration: true})
		assert.Equal(t, 3, cs.full["/fresh"])
	})
	t.Run("总是验证：新鲜期内也发条件请求", func(t *testing.T) {
		cs, base := newCacheServer(t)
		runCached(t, []config.APIConfig{{Name: "c", URL: base + "/c.js", Method: http.MethodGet}},
			3, &config.HTTPCacheConfig{AlwaysRevalidate: true})
		assert.Equal(t, 1, cs.full["/c.js"])
		assert.Equal(t, 2, cs.notModified["/c.js"])
	})
	t.Run("no-store 不缓存", func(t *testing.T) {
		cs, base := newCacheServer(t)
		report := runCached(t, []config.APIConfig{{Name: "n", URL: base + "/nostore", Method: http.MethodGet}},
			3, &config.HTTPCacheConfig{})
		assert.Equal(t, 3, cs.full["/nostore"])
		assert.Empty(t, report.Cache)
	})
	t.Run("未配置不缓存", func(t *testing.T) {
		cs, base := newCacheServer(t)
		report := runCached(t, []config.APIConfig{{Name: "fresh", URL: base + "/fresh", Method: http.MethodGet}}, 3, nil)
		assert.Equal(t, 3, cs.full["/fresh"])
		assert.Nil(t, report.Cache)
	})
}

func TestFreshUntil(t *testing.T) {
	now := time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)
	h := func(kv ...string) map[string]string {
		m := map[string]string{}
		for i := 0; i < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return m
	}
	cases := []struct {
		name    string
		headers map[string]string
		want    time.Duration
	}{
		{"max-age", h("Cache-Control", "public, max-age=60"), time.Minute},
		{"扣掉 Age", h("Cache-Control", "max-age=60", "Age", "20"), 40 * time.Second},
		{"max-age 优先于 Expires", h("Cache-Control", "max-age=10", "Expires", "Sat, 26 Dec 2026 11:00:00 GMT"), 10 * time.Second},
		{"Expires 按服务端 Date 折算", h("Expires", "Sat, 26 Dec 2026 09:05:00 GMT", "Date", "Sat, 26 Dec 2026 09:00:00 GMT"), 5 * time.Minute},
		{"no-cache 不新鲜", h("Cache-Control", "no-cache, max-age=60"), 0},
		{"非法 Expires 不新鲜", h("Expires", "0"), 0},
		{"没有新鲜度信息", h("ETag", `"x"`), 0},
	}
	for _, c := range cases {
		got := freshUntil(parseCacheControl(c.headers["Cache-Control"]), c.headers, now)
		if c.want == 0 {
			assert.True(t, got.IsZero(), c.name)
			continue
		}
		assert.Equal(t, now.Add(c.want), got, c.name)
	}
}

func TestVUCacheVaryAndEviction(t *testing.T) {
	now := time.Now()
	ledger := &HTTPCacheLedger{cfg: &config.HTTPCacheConfig{MaxEntries: 2}}
	c := newVUCache(ledger)
	resp := func(h map[string]string) *Response {
		return &Response{StatusCode: http.StatusOK, Headers: h, Body: []byte("x")}
	}
	fresh := map[string]string{"Cache-Control": "max-age=60", "Vary": "Accept-Language, Accept-Encoding"}

	c.store(&Request{URL: "/v", Headers: map[string]string{"accept-language": "zh"}}, resp(fresh), false, now)
	_, ok := c.lookup(&Request{URL: "/v", Headers: map[string]string{"Accept-Language": "zh"}}, false, now)
	assert.True(t, ok, "Vary 头取值一致时命中，不区分大小写")
	e, _ := c.lookup(&Request{URL: "/v", Headers: map[string]string{"Accept-Language": "en"}}, false, now)
	assert.Nil(t, e, "Vary 头取值不同不能复用")

	c.store(&Request{URL: "/star"}, resp(map[string]string{"Cache-Control": "max-age=60", "Vary": "*"}), false, now)
	e, _ = c.lookup(&Request{URL: "/star"}, false, now)
	assert.Nil(t, e, "Vary: * 不缓存")

	e, _ = c.lookup(&Request{URL: "/v", Method: http.MethodPost, Headers: map[string]string{"Accept-Language": "zh"}}, false, now)
	assert.Nil(t, e, "只缓存 GET")

	c.store(&Request{URL: "/a"}, resp(map[string]string{"Cache-Control": "max-age=60"}), false, now)
	c.store(&Request{URL: "/b"}, resp(map[string]string{"Cache-Control": "max-age=60"}), false, now)
	assert.Equal(t, 2, c.lru.Len(), "超过上限淘汰最久未用的")
	e, _ = c.lookup(&Request{URL: "/v", Headers: map[string]string{"Accept-Language": "zh"}}, false, now)
	assert.Nil(t, e)

	big := &Response{StatusCode: http.StatusOK, Headers: map[string]string{"Cache-Control": "max-age=60"},
		Body: make([]byte, cacheBodyLimit+1)}
	c.store(&Request{URL: "/big"}, big, true, now)
	e, _ = c.lookup(&Request{URL: "/big"}, true, now)
	assert.Nil(t, e, "要用内容但响应体超限的不缓存")

	c.store(&Request{URL: "/meta"}, resp(map[string]string{"ETag": `"m"`}), false, now)
	e, _ = c.lookup(&Request{URL: "/meta"}, true, now)
	assert.Nil(t, e, "没存内容的条目不能给要用内容的接口")
}
