/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-03-12 09:19:27
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-03-12 09:56:55
 * @FilePath: \go-stress\config\jmeter_extractor_extensions_test.go
 * @Description: JMeter 边界提取与第 N 次匹配的双向转换测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kamalyes/go-stress/pkg/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func extractorExtensionConfig(ex ExtractorConfig) *Config {
	return &Config{Protocol: types.ProtocolHTTP, Concurrency: 1, Requests: 1,
		APIs: []APIConfig{{Name: "extract", URL: "https://example.test/", Method: "GET", Extractors: []ExtractorConfig{ex}}}}
}

func TestJMeterBoundaryAndRegexMatchRoundTrip(t *testing.T) {
	for _, kind := range []types.ExtractorType{types.ExtractorTypeBoundary, types.ExtractorTypeRegex} {
		for _, number := range []int{0, 1, 3} {
			t.Run(fmt.Sprintf("%s/%d", kind, number), func(t *testing.T) {
				ex := ExtractorConfig{Name: "token", Type: kind, MatchNumber: number,
					Regex: ` ([^]]*) `, LeftBoundary: " [\r\n", RightBoundary: "\n] ", Default: "  missing  "}
				cfg := extractorExtensionConfig(ex)
				back, exported, imported := roundTrip(t, cfg)
				require.Empty(t, exported.Drops)
				require.Empty(t, imported.Drops)
				require.Len(t, back.APIs[0].Extractors, 1)
				got := back.APIs[0].Extractors[0]
				assert.Equal(t, kind, got.Type)
				assert.Equal(t, ex.Name, got.Name)
				assert.Equal(t, max(number, 1), got.MatchNumber)
				assert.Equal(t, ex.Default, got.Default)
				if kind == types.ExtractorTypeBoundary {
					assert.Equal(t, ex.LeftBoundary, got.LeftBoundary)
					assert.Equal(t, ex.RightBoundary, got.RightBoundary)
				} else {
					assert.Equal(t, ex.Regex, got.Regex)
				}
			})
		}
	}
}

func TestJMeterExtractorUnsupportedModesReported(t *testing.T) {
	for _, kind := range []types.ExtractorType{types.ExtractorTypeBoundary, types.ExtractorTypeRegex} {
		cfg := extractorExtensionConfig(ExtractorConfig{Name: "token", Type: kind,
			LeftBoundary: "[", RightBoundary: "]", Regex: `\[([^]]*)\]`, MatchNumber: 1})
		data, _, err := ExportJMeterPlan(cfg)
		require.NoError(t, err)
		tag := "BoundaryExtractor"
		if kind == types.ExtractorTypeRegex {
			tag = "RegexExtractor"
		}
		for _, tc := range []struct{ name, from, to, reason string }{
			{"random match", tag + `.match_number">1<`, tag + `.match_number">0<`, "match_number"},
			{"all matches", tag + `.match_number">1<`, tag + `.match_number">-1<`, "match_number"},
			{"dynamic match", tag + `.match_number">1<`, tag + `.match_number">${number}<`, "match_number"},
			{"headers", tag + `.useHeaders">false<`, tag + `.useHeaders">true<`, "useHeaders"},
			{"variable scope", "</" + tag + ">", `<stringProp name="Sample.scope">variable</stringProp></` + tag + ">", "作用域"},
		} {
			t.Run(string(kind)+"/"+tc.name, func(t *testing.T) {
				body := strings.Replace(string(data), tc.from, tc.to, 1)
				require.NotEqual(t, string(data), body)
				path := filepath.Join(t.TempDir(), "unsupported.jmx")
				require.NoError(t, os.WriteFile(path, []byte(body), 0o600))
				back, report, err := LoadJMeterPlan(path, false)
				require.NoError(t, err)
				normalizeAPIs(back)
				assert.Empty(t, back.APIs[0].Extractors, "不应默默改成第一组或响应体提取")
				assert.Contains(t, report.String(), tc.reason)
				assert.Contains(t, report.String(), "WARN")
			})
		}
	}
}

func TestJMeterBoundaryExportLossReported(t *testing.T) {
	t.Run("request body has no equivalent postprocessor", func(t *testing.T) {
		data, report, err := ExportJMeterPlan(extractorExtensionConfig(ExtractorConfig{
			Name: "token", Type: types.ExtractorTypeBoundary, Source: ExtractorSourceRequest,
			LeftBoundary: "[", RightBoundary: "]",
		}))
		require.NoError(t, err)
		assert.NotContains(t, string(data), "<BoundaryExtractor")
		assert.Contains(t, report.String(), "source")
	})
	t.Run("transform pipeline is reported", func(t *testing.T) {
		data, report, err := ExportJMeterPlan(extractorExtensionConfig(ExtractorConfig{
			Name: "token", Type: types.ExtractorTypeBoundary, LeftBoundary: "[", RightBoundary: "]",
			Transforms: []TransformConfig{{Function: "upper"}},
		}))
		require.NoError(t, err)
		assert.Contains(t, string(data), "<BoundaryExtractor")
		assert.Contains(t, report.String(), "transforms")
	})
}

func TestJMeterCSSExtractorRoundTrip(t *testing.T) {
	for _, number := range []int{0, 2} {
		t.Run(fmt.Sprint(number), func(t *testing.T) {
			ex := ExtractorConfig{Name: "csrf", Type: types.ExtractorTypeCSS, MatchNumber: number,
				Selector: `form#login input[name="csrf_token"]`, Attribute: "value", Default: "none"}
			back, exported, imported := roundTrip(t, extractorExtensionConfig(ex))
			require.Empty(t, exported.Drops)
			require.Empty(t, imported.Drops)
			require.Len(t, back.APIs[0].Extractors, 1)
			got := back.APIs[0].Extractors[0]
			assert.Equal(t, types.ExtractorTypeCSS, got.Type)
			assert.Equal(t, ex.Selector, got.Selector)
			assert.Equal(t, ex.Attribute, got.Attribute)
			assert.Equal(t, ex.Default, got.Default)
			assert.Equal(t, max(number, 1), got.MatchNumber)
		})
	}
}

func TestJMeterCSSExtractorUnsupportedReported(t *testing.T) {
	cfg := extractorExtensionConfig(ExtractorConfig{Name: "csrf", Type: types.ExtractorTypeCSS,
		Selector: "input[name=csrf]", Attribute: "value", MatchNumber: 1})
	data, _, err := ExportJMeterPlan(cfg)
	require.NoError(t, err)
	for _, tc := range []struct{ name, from, to, reason string }{
		{"pseudo class", `input[name=csrf]`, `input:first-child`, "伪类"},
		{"dynamic selector", `input[name=csrf]`, `input[name=${field}]`, "动态选择器"},
		{"random match", `HtmlExtractor.match_number">1<`, `HtmlExtractor.match_number">0<`, "match_number"},
		{"missing name", `HtmlExtractor.refname">csrf<`, `HtmlExtractor.refname"><`, "缺少变量名"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := strings.Replace(string(data), tc.from, tc.to, 1)
			require.NotEqual(t, string(data), body)
			path := filepath.Join(t.TempDir(), "css.jmx")
			require.NoError(t, os.WriteFile(path, []byte(body), 0o600))
			back, report, err := LoadJMeterPlan(path, false)
			require.NoError(t, err)
			normalizeAPIs(back)
			assert.Empty(t, back.APIs[0].Extractors)
			assert.Contains(t, report.String(), tc.reason)
		})
	}
}

func TestValidateCSSExtractor(t *testing.T) {
	ok := []ExtractorConfig{{Name: "csrf", Type: "css", Selector: "input[name=csrf]", Attribute: "value"}}
	require.NoError(t, validateExtractors(ok, "apis[1].extractors"))
	for _, sel := range []string{"", "a:hover", "li + li"} {
		err := validateExtractors([]ExtractorConfig{{Name: "csrf", Type: "CSS", Selector: sel}}, "apis[1].extractors")
		require.Error(t, err, sel)
		assert.Contains(t, err.Error(), "selector")
	}
}

func TestApplyResources(t *testing.T) {
	cfg := &Config{APIs: []APIConfig{{Name: "home", EmbeddedResources: &EmbeddedResourcesConfig{}}}}
	require.NoError(t, cfg.ApplyResources())
	assert.Equal(t, 6, cfg.APIs[0].EmbeddedResources.Concurrency)
	assert.Equal(t, 100, cfg.APIs[0].EmbeddedResources.Max)
	for _, bad := range []EmbeddedResourcesConfig{{Concurrency: -1}, {Max: -1}, {Include: "("}, {Exclude: "["}} {
		r := bad
		cfg := &Config{APIs: []APIConfig{{Name: "home", EmbeddedResources: &r}}}
		assert.Error(t, cfg.ApplyResources())
	}
}

func TestJMeterEmbeddedResourcesRoundTrip(t *testing.T) {
	cfg := extractorExtensionConfig(ExtractorConfig{Name: "t", JSONPath: "$.t"})
	cfg.APIs[0].Extractors = nil
	cfg.APIs[0].EmbeddedResources = &EmbeddedResourcesConfig{Concurrency: 4, AllHosts: true, Include: `\.(css|js)$`, Exclude: `ads`}
	back, exported, imported := roundTrip(t, cfg)
	require.Empty(t, exported.Drops)
	require.Empty(t, imported.Drops)
	require.NotNil(t, back.APIs[0].EmbeddedResources)
	assert.Equal(t, EmbeddedResourcesConfig{Concurrency: 4, AllHosts: true, Include: `\.(css|js)$`, Exclude: `ads`},
		*back.APIs[0].EmbeddedResources)

	// 只拉同主机：主机写进 URL 正则，导回后按正则过滤，效果一致
	cfg.APIs[0].EmbeddedResources = &EmbeddedResourcesConfig{Concurrency: 1}
	data, report, err := ExportJMeterPlan(cfg)
	require.NoError(t, err)
	require.Empty(t, report.Drops)
	assert.Contains(t, string(data), `HTTPSampler.embedded_url_re">https?://example\.test(:\d+)?/.*<`)
	assert.Contains(t, string(data), `HTTPSampler.concurrentDwn">false<`)

	cfg.APIs[0].EmbeddedResources = &EmbeddedResourcesConfig{Include: `\.css$`}
	_, report, err = ExportJMeterPlan(cfg)
	require.NoError(t, err)
	assert.Contains(t, report.String(), "只拉同主机")
}

// TestJMeterCacheManagerRoundTrip http.cache 与 JMeter HTTP 缓存管理器来回转换不丢设置
func TestJMeterCacheManagerRoundTrip(t *testing.T) {
	cfg := extractorExtensionConfig(ExtractorConfig{Name: "t", JSONPath: "$.t"})
	cfg.APIs[0].Extractors = nil
	if cfg.HTTP == nil {
		cfg.HTTP = &HTTPConfig{}
	}
	cfg.HTTP.Cache = &HTTPCacheConfig{AlwaysRevalidate: true, ClearEachIteration: true, MaxEntries: 300}
	back, exported, imported := roundTrip(t, cfg)
	require.Empty(t, exported.Drops)
	require.Empty(t, imported.Drops)
	require.NotNil(t, back.HTTP)
	require.NotNil(t, back.HTTP.Cache)
	assert.Equal(t, *cfg.HTTP.Cache, *back.HTTP.Cache)

	// JMeter 默认设置（按过期时间复用、不清空）导入后同样启用缓存
	jmx := `<?xml version="1.0" encoding="UTF-8"?>
<jmeterTestPlan version="1.2"><hashTree>
<TestPlan testname="p" enabled="true"/><hashTree>
<ThreadGroup testname="g" enabled="true"><intProp name="ThreadGroup.num_threads">2</intProp></ThreadGroup><hashTree>
<CacheManager guiclass="CacheManagerGui" testclass="CacheManager" testname="cache" enabled="true">
<boolProp name="clearEachIteration">false</boolProp><boolProp name="useExpires">true</boolProp></CacheManager><hashTree/>
<HTTPSamplerProxy testname="home" enabled="true"><stringProp name="HTTPSampler.domain">example.test</stringProp><stringProp name="HTTPSampler.path">/</stringProp><stringProp name="HTTPSampler.method">GET</stringProp></HTTPSamplerProxy><hashTree/>
</hashTree></hashTree></hashTree></jmeterTestPlan>`
	got, rep, err := LoadJMeterPlanBytes([]byte(jmx), "cache.jmx", true)
	require.NoError(t, err)
	for _, d := range rep.Drops {
		assert.NotEqual(t, "CacheManager", d.Element)
	}
	require.NotNil(t, got.HTTP)
	assert.Equal(t, HTTPCacheConfig{}, *got.HTTP.Cache)
}
