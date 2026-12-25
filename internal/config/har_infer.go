/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 15:10:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 15:10:00
 * @FilePath: \go-stress\config\har_infer.go
 * @Description: HAR 步骤间变量推断：把「后一步原样携带前一步响应里的值」变成提取器 + 占位符
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strings"

	"github.com/kamalyes/go-logger"
)

const (
	// harMaxInferredVars 全局推断上限，超过后不再加提取器
	harMaxInferredVars = 32
	// harMaxCandidatesPerStep 单步候选值上限，避免解析超大响应时反复扫描后续步骤
	harMaxCandidatesPerStep = 200
	// harMaxJSONBodyBytes 只解析前 1MB 正文：压测配置不需要完整拉取超大响应
	harMaxJSONBodyBytes = 1 << 20
	// harMinVarValueLen 过短的值（"1"、"ok"）到处都能撞上，不当作变量
	harMinVarValueLen = 4
	// harMaxVarValueLen 过长的值（整段 HTML/JSON）不适合当占位符
	harMaxVarValueLen = 512
)

// harNoiseValues 常见字面量：即使出现在响应里，也不值得抽成变量
var harNoiseValues = map[string]bool{
	"true": true, "false": true, "null": true, "none": true, "nil": true,
	"success": true, "succeeded": true, "error": true, "failed": true, "failure": true, "ok": true,
	"active": true, "inactive": true, "enabled": true, "disabled": true,
	"get": true, "post": true, "put": true, "delete": true, "patch": true, "options": true, "head": true,
	"http": true, "https": true, "bearer": true, "unknown": true, "default": true,
	"application/json": true, "text/plain": true, "text/html": true,
}

// harSkipResponseHeaders 不参与变量推断的响应头
//
// set-cookie 的值带 Path/HttpOnly 等属性，与后续请求的 Cookie 头形态不同，
// 字面量替换不成立；其余是各响应都一样的静态头，替换了也不会带来任何关联
var harSkipResponseHeaders = map[string]bool{
	"set-cookie":        true,
	"content-type":      true,
	"content-length":    true,
	"content-encoding":  true,
	"date":              true,
	"server":            true,
	"connection":        true,
	"transfer-encoding": true,
	"cache-control":     true,
	"pragma":            true,
	"expires":           true,
	"vary":              true,
	"keep-alive":        true,
}

// harCandidate 一个可抽取的变量候选
type harCandidate struct {
	name      string
	value     string
	extractor ExtractorConfig
}

// harInferVariables 从各步骤响应中反推后续请求携带的变量
//
// 判定条件是「字面量相等」：某一步响应正文（JSON 叶子字符串）或响应头里出现了
// 后面请求 URL / Header / Body 中的同一段文本，就认为它是步骤间传递的状态，
// 在该步上加提取器，并把后续请求中的字面量换成 {{.步骤名.变量名}}
// 只在响应里出现、后续没人用的值不会加提取器——那只会让运行时多打一行告警
//
// 返回推断出的变量个数
func harInferVariables(steps []harStep, log logger.ILogger) int {
	if len(steps) < 2 {
		return 0
	}

	inferred := 0
	for i := 0; i < len(steps) && inferred < harMaxInferredVars; i++ {
		usedNames := make(map[string]bool)

		for _, cand := range harStepCandidates(steps, i) {
			if inferred >= harMaxInferredVars {
				break
			}

			// 同一响应里可能有两个都叫 token 的字段：名字必须唯一，
			// 否则两个提取器会写进同一个变量 key，后一个覆盖前一个
			name := cand.name
			for n := 2; usedNames[name]; n++ {
				name = fmt.Sprintf("%s_%d", cand.name, n)
			}

			placeholder := "{{." + steps[i].api.Name + "." + name + "}}"
			refs := 0
			for j := i + 1; j < len(steps); j++ {
				if harReplaceValue(&steps[j].api, cand.value, placeholder) {
					refs++
				}
			}
			if refs == 0 {
				continue
			}

			extractor := cand.extractor
			extractor.Name = name
			steps[i].api.Extractors = append(steps[i].api.Extractors, extractor)
			usedNames[name] = true
			inferred++

			// 只记录变量名与引用步数，不记录值本身：token/密码这类内容不该进日志
			if log != nil {
				log.InfoKV("🔗 HAR 推断出步骤间变量",
					"from", steps[i].api.Name,
					"var", name,
					"refs", refs)
			}
		}
	}

	return inferred
}

// harStepCandidates 汇总单个步骤可抽取的候选变量：先 JSON 正文，再响应头，最后是正文里的边界匹配
func harStepCandidates(steps []harStep, i int) []harCandidate {
	entry := steps[i].entry
	if entry == nil {
		return nil
	}

	out := make([]harCandidate, 0, 8)
	seen := make(map[string]bool)

	body := harDecodeContent(entry.Response.Content)
	if len(body) > 0 {
		harCollectJSONCandidates(body, &out, seen, 0)
	}
	harCollectHeaderCandidates(&entry.Response, &out, seen)
	// 边界候选放最后：同一个值已被 JSONPath / 响应头认领时，那两种更稳，不再重复
	if len(body) > 0 {
		harCollectBoundaryCandidates(string(body), harLaterTokens(steps, i), &out, seen)
	}

	return out
}

// harDecodeContent 取响应正文，base64 编码的按 base64 解码
func harDecodeContent(content *harContent) []byte {
	if content == nil || content.Text == "" {
		return nil
	}

	text := content.Text
	if strings.EqualFold(content.Encoding, "base64") {
		raw, err := base64.StdEncoding.DecodeString(text)
		if err != nil {
			return nil
		}
		text = string(raw)
	}
	if len(text) > harMaxJSONBodyBytes {
		text = text[:harMaxJSONBodyBytes]
	}
	return []byte(text)
}

// harCollectJSONCandidates 遍历 JSON 正文，把叶子字符串收成候选
//
// 只收字符串叶子：数字太容易误命中（时间戳、长度、分页参数），
// 布尔与 null 没有传递意义
func harCollectJSONCandidates(body []byte, out *[]harCandidate, seen map[string]bool, depth int) {
	var data any
	if err := json.Unmarshal(body, &data); err != nil {
		return
	}
	harWalkJSON(data, "$", out, seen, depth)
}

func harWalkJSON(value any, path string, out *[]harCandidate, seen map[string]bool, depth int) {
	if len(*out) >= harMaxCandidatesPerStep || depth > 16 {
		return
	}

	switch node := value.(type) {
	case map[string]any:
		// 排序后再遍历：同一份 HAR 每次导入生成的配置应当一致，便于比对与测试
		keys := make([]string, 0, len(node))
		for key := range node {
			keys = append(keys, key)
		}
		sort.Strings(keys)

		for _, key := range keys {
			// JSONPath 里的点、方括号是分隔符，这类键没法用简单路径定位
			if strings.ContainsAny(key, ".[]'\"\\ ") {
				continue
			}
			harWalkJSON(node[key], path+"."+key, out, seen, depth+1)
		}

	case []any:
		for idx, item := range node {
			if idx >= 50 {
				break
			}
			harWalkJSON(item, fmt.Sprintf("%s[%d]", path, idx), out, seen, depth+1)
		}

	case string:
		harAddCandidate(out, seen, harJSONVarName(path), node, ExtractorConfig{
			Type:     ExtractorTypeJSONPath,
			JSONPath: path,
		})
	}
}

// harCollectHeaderCandidates 把响应头收成候选
//
// 常见的 Authorization / X-Token / X-Session-Id 都走这条路径：值是完整响应头
// 内容，后续请求里通常原样出现，字面量替换成立
func harCollectHeaderCandidates(resp *harResponse, out *[]harCandidate, seen map[string]bool) {
	if resp == nil || len(resp.Headers) == 0 {
		return
	}

	headers := make([]harNamePair, len(resp.Headers))
	copy(headers, resp.Headers)
	sort.Slice(headers, func(i, j int) bool { return headers[i].Name < headers[j].Name })

	for _, h := range headers {
		name := strings.TrimSpace(h.Name)
		if name == "" || strings.HasPrefix(name, ":") {
			continue
		}
		if harSkipResponseHeaders[strings.ToLower(name)] {
			continue
		}
		harAddCandidate(out, seen, harSanitizeVarName(strings.ToLower(name)), h.Value, ExtractorConfig{
			Type:   ExtractorTypeHeader,
			Header: name,
		})
	}
}

// harAddCandidate 校验并收集候选；同一个值只保留第一次出现的来源
func harAddCandidate(out *[]harCandidate, seen map[string]bool, name, value string, extractor ExtractorConfig) {
	if len(*out) >= harMaxCandidatesPerStep {
		return
	}
	if !harUsableVarValue(value) || seen[value] {
		return
	}
	seen[value] = true
	*out = append(*out, harCandidate{name: name, value: value, extractor: extractor})
}

// harUsableVarValue 判断一个响应值是否值得当作步骤间变量
func harUsableVarValue(value string) bool {
	if len(value) < harMinVarValueLen || len(value) > harMaxVarValueLen {
		return false
	}
	if harNoiseValues[strings.ToLower(value)] {
		return false
	}

	hasLetter := false
	for _, r := range value {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z':
			hasLetter = true
		case r >= '0' && r <= '9':
		case r == '.', r == '_', r == '-', r == '~', r == '+', r == '/', r == '=', r == ':', r == '@':
		default:
			// 空格、引号、花括号、中文等一律排除：替换进 JSON/URL 会破坏报文
			return false
		}
	}

	// 纯数字（时间戳、自增 ID 之外的长度/分页值）误命中概率太高
	return hasLetter
}

// harReplaceValue 把 API 配置里的字面量换成占位符，返回是否发生了替换
func harReplaceValue(api *APIConfig, value, placeholder string) bool {
	if api == nil || value == "" {
		return false
	}

	changed := false
	if replaced, ok := harReplaceURLValue(api.URL, value, placeholder); ok {
		api.URL = replaced
		changed = true
	}
	for name, header := range api.Headers {
		if replaced, ok := harReplaceOutsideVars(header, value, placeholder); ok {
			api.Headers[name] = replaced
			changed = true
		}
	}
	if replaced, ok := harReplaceOutsideVars(api.Body, value, placeholder); ok {
		api.Body = replaced
		changed = true
	}

	return changed
}

// harReplaceURLValue 只替换 URL 中 host 之后的部分
//
// 响应里恰好带着域名（"api.example.com"）时，替换到 host 上虽然运行时也能还原，
// 但配置读起来像把域名当成变量，徒增困惑；路径与查询串才是状态该出现的位置
func harReplaceURLValue(rawURL, value, placeholder string) (string, bool) {
	if rawURL == "" || value == "" {
		return rawURL, false
	}

	if u, err := url.Parse(rawURL); err == nil && u.Host != "" {
		prefix := u.Scheme + "://" + u.Host
		if strings.HasPrefix(rawURL, prefix) {
			tail := rawURL[len(prefix):]
			if replaced, ok := harReplaceOutsideVars(tail, value, placeholder); ok {
				return prefix + replaced, true
			}
			return rawURL, false
		}
	}

	return harReplaceOutsideVars(rawURL, value, placeholder)
}

// harReplaceOutsideVars 替换字面量，但跳过已有的 {{...}} 占位符
//
// 变量值本身可能包含 "step01" 这类文本；若连占位符内部一起替换，会把刚生成的
// {{.step01_..._token}} 改成一段无法解析的串
func harReplaceOutsideVars(text, value, placeholder string) (string, bool) {
	if text == "" || value == "" || !strings.Contains(text, value) {
		return text, false
	}

	var b strings.Builder
	b.Grow(len(text))

	changed := false
	for i := 0; i < len(text); {
		if strings.HasPrefix(text[i:], "{{") {
			end := strings.Index(text[i:], "}}")
			if end < 0 {
				b.WriteString(text[i:])
				break
			}
			b.WriteString(text[i : i+end+2])
			i += end + 2
			continue
		}
		if strings.HasPrefix(text[i:], value) {
			b.WriteString(placeholder)
			i += len(value)
			changed = true
			continue
		}
		b.WriteByte(text[i])
		i++
	}

	if !changed {
		return text, false
	}
	return b.String(), true
}

// harJSONVarName 从 JSONPath 推出变量名：$.data.access_token → access_token，$.items[0] → items_0
func harJSONVarName(path string) string {
	segments := strings.FieldsFunc(strings.TrimPrefix(path, "$"), func(r rune) bool {
		return r == '.'
	})
	last := ""
	if len(segments) > 0 {
		last = segments[len(segments)-1]
	}
	last = strings.ReplaceAll(last, "[", "_")
	last = strings.ReplaceAll(last, "]", "")
	return harSanitizeVarName(last)
}

// harSanitizeVarName 压成可安全用于 {{.步骤.变量}} 的标识符
func harSanitizeVarName(raw string) string {
	var b strings.Builder
	for _, r := range raw {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}

	name := strings.Trim(b.String(), "_")
	if name == "" {
		return "var"
	}
	if name[0] >= '0' && name[0] <= '9' {
		name = "v_" + name
	}
	if len(name) > 32 {
		name = name[:32]
	}
	return name
}

// harOccurrences 找出某一步的响应值在后继步骤中被携带的所有位置
//
// 控制台向导要让用户逐个确认「这个值要不要注入」，所以这里返回的不是布尔值，
// 而是可勾选的位置列表；位置口径必须与 harReplaceValue 的替换范围一致
// （URL 只看 host 之后、Header 逐个字段、Body 整体）
func harOccurrences(steps []harStep, source int, value string) []HAROccurrence {
	const maxOccurrences = 20

	out := make([]HAROccurrence, 0, 4)
	for j := source + 1; j < len(steps) && len(out) < maxOccurrences; j++ {
		api := &steps[j].api

		if tail, ok := harURLTail(api.URL); ok && strings.Contains(tail, value) {
			out = append(out, HAROccurrence{
				StepIndex: j + 1,
				StepName:  api.Name,
				Location:  harOccurrenceURL,
				Preview:   harMaskPreview(tail, value, 120),
			})
		}

		names := make([]string, 0, len(api.Headers))
		for name := range api.Headers {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			if !strings.Contains(api.Headers[name], value) {
				continue
			}
			out = append(out, HAROccurrence{
				StepIndex: j + 1,
				StepName:  api.Name,
				Location:  harOccurrenceHeader,
				Field:     name,
				Preview:   harMaskPreview(api.Headers[name], value, 160),
			})
		}

		if strings.Contains(api.Body, value) {
			out = append(out, HAROccurrence{
				StepIndex: j + 1,
				StepName:  api.Name,
				Location:  harOccurrenceBody,
				Preview:   harBodyPreview(api.Body, value),
			})
		}
	}

	return out
}

// harURLTail 取 URL 中 host 之后的部分（替换与展示都只看这一段）
func harURLTail(rawURL string) (string, bool) {
	if u, err := url.Parse(rawURL); err == nil && u.Host != "" {
		prefix := u.Scheme + "://" + u.Host
		if strings.HasPrefix(rawURL, prefix) {
			return rawURL[len(prefix):], true
		}
	}
	return rawURL, rawURL != ""
}

// harBodyPreview 截取命中值前后各一段作为预览，避免把整段报文塞进接口响应
func harBodyPreview(body, value string) string {
	idx := strings.Index(body, value)
	if idx < 0 {
		return ""
	}

	start := idx - 40
	if start < 0 {
		start = 0
	}
	end := idx + len(value) + 40
	if end > len(body) {
		end = len(body)
	}

	preview := body[start:end]
	if start > 0 {
		preview = "…" + preview
	}
	if end < len(body) {
		preview += "…"
	}
	// 按字节截取可能切在多字节字符中间，修正成合法 UTF-8 再进 JSON
	preview = strings.ToValidUTF8(preview, "")
	return harMaskPreview(preview, value, 160)
}

// harMaskPreview 把预览中的真实值遮掉
//
// 分析接口返回的是用户自己的流量，但 token 这类内容没有必要完整回显到页面上；
// 保留前几位足够辨认「是不是同一个值」
func harMaskPreview(text, value string, limit int) string {
	masked := "…"
	if len(value) > 4 {
		masked = value[:4] + "…"
	} else if len(value) > 0 {
		masked = value[:1] + "…"
	}

	preview := strings.ReplaceAll(text, value, masked)
	if len(preview) > limit {
		preview = strings.ToValidUTF8(preview[:limit], "") + "…"
	}
	return preview
}
