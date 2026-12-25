package config

import (
	"encoding/json"
	"net/url"
	"regexp"
	"sort"
	"strings"
)

// 边界关联：HTML 隐藏域、页面内嵌脚本、XML 等非 JSON 响应里的动态值
//
// 做法与 LoadRunner 的自动关联一致：先列出后续请求携带的参数值，再到前面步骤的
// 响应原文里找；找到就取值左侧一小段文本作左边界、紧随其后的字符作右边界，
// 生成 BOUNDARY 提取器 JSON 叶子与响应头已经由前两类候选覆盖，这里只补它们够不着的

const (
	harBoundaryMaxLeft = 40 // 左边界最长取多少字符
	harBoundaryMinLeft = 6  // 左边界至少多少字符，太短到处都能撞上
	// harBoundaryPreferLeft 左边界优先从这么长起步：带上字段名等识别信息，页面结构稍有变化也不至于取错
	harBoundaryPreferLeft = 16
)

// harBoundaryNameAttr 左边界里的 name="xxx" / id="xxx" 是最好的变量名来源
var harBoundaryNameAttr = regexp.MustCompile(`(?i)(?:name|id|key)\s*=\s*["']?([A-Za-z_][\w-]*)`)

// harBoundaryWord 退而求其次：左边界里最后一个像标识符的词
var harBoundaryWord = regexp.MustCompile(`[A-Za-z_][\w-]{2,}`)

// harBoundaryStopWords 这些词描述的是「值」而不是「它是什么」，不拿来当变量名
var harBoundaryStopWords = map[string]bool{"value": true, "content": true, "input": true, "type": true, "hidden": true, "meta": true}

// harLaterTokens 第 i 步之后所有请求携带的参数值（已去重、按字典序，保证每次导入结果一致）
func harLaterTokens(steps []harStep, i int) []string {
	seen := map[string]bool{}
	for j := i + 1; j < len(steps); j++ {
		for _, tok := range harRequestTokens(&steps[j].api) {
			seen[tok] = true
		}
	}
	out := make([]string, 0, len(seen))
	for tok := range seen {
		out = append(out, tok)
	}
	sort.Strings(out)
	return out
}

// harRequestTokens 一个请求里可能来自前序响应的值：查询参数、表单字段、JSON 字符串叶子、请求头（按空格拆开）
func harRequestTokens(api *APIConfig) []string {
	var out []string
	add := func(v string) {
		if harUsableVarValue(v) {
			out = append(out, v)
		}
	}
	if u, err := url.Parse(api.URL); err == nil {
		for _, vals := range u.Query() {
			for _, v := range vals {
				add(v)
			}
		}
	}
	for _, h := range api.Headers {
		for _, part := range strings.Fields(h) {
			add(strings.Trim(part, ",;"))
		}
	}
	body := strings.TrimSpace(api.Body)
	var data any
	if body != "" && json.Unmarshal([]byte(body), &data) == nil {
		harJSONStrings(data, add, 0)
	} else if form, err := url.ParseQuery(body); err == nil {
		for _, vals := range form {
			for _, v := range vals {
				add(v)
			}
		}
	}
	return out
}

func harJSONStrings(v any, add func(string), depth int) {
	if depth > 16 {
		return
	}
	switch node := v.(type) {
	case map[string]any:
		for _, item := range node {
			harJSONStrings(item, add, depth+1)
		}
	case []any:
		for _, item := range node {
			harJSONStrings(item, add, depth+1)
		}
	case string:
		add(node)
	}
}

// harCollectBoundaryCandidates 在响应原文里找后续请求携带的值，生成边界提取器
func harCollectBoundaryCandidates(body string, tokens []string, out *[]harCandidate, seen map[string]bool) {
	for _, tok := range tokens {
		if seen[tok] || len(*out) >= harMaxCandidatesPerStep {
			continue
		}
		left, right, ok := harBoundaryFor(body, tok)
		if !ok {
			continue
		}
		harAddCandidate(out, seen, harBoundaryVarName(harBoundaryContext(body, tok)), tok, ExtractorConfig{
			Type:          ExtractorTypeBoundary,
			LeftBoundary:  left,
			RightBoundary: right,
		})
	}
}

// harBoundaryFor 为 value 在 body 中的首次出现求一对边界，并按提取器的取值规则回放校验
//
// 右边界取紧随其后的一个字符，且必须是分隔符：后面紧跟字母数字说明只是撞上了更长的串
// 左边界从 16 个字符（同一行不够就取整行，但至少 6 个）起逐步加长，直到它在正文里的首次出现恰好就在值的前面
func harBoundaryFor(body, value string) (string, string, bool) {
	idx := strings.Index(body, value)
	if idx < harBoundaryMinLeft {
		return "", "", false
	}
	end := idx + len(value)
	if end >= len(body) {
		return "", "", false
	}
	right := body[end : end+1]
	if !strings.ContainsAny(right, "\"'<>&;, \t\r\n)]}") {
		return "", "", false
	}
	if c := body[idx-1]; c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' {
		return "", "", false
	}
	lineStart := strings.LastIndexByte(body[:idx], '\n') + 1
	if idx-lineStart < harBoundaryMinLeft {
		return "", "", false
	}
	for n := min(harBoundaryPreferLeft, idx-lineStart); n <= harBoundaryMaxLeft && idx-n >= lineStart; n++ {
		left := body[idx-n : idx]
		if strings.TrimSpace(left) == "" {
			continue
		}
		if harBoundaryReplay(body, left, right) == value {
			return left, right, true
		}
	}
	return "", "", false
}

// harBoundaryReplay 与运行时的 BOUNDARY 提取器同口径：左边界首次出现之后、到右边界之前
func harBoundaryReplay(body, left, right string) string {
	i := strings.Index(body, left)
	if i < 0 {
		return ""
	}
	rest := body[i+len(left):]
	j := strings.Index(rest, right)
	if j < 0 {
		return ""
	}
	return rest[:j]
}

// harBoundaryContext 值左侧同一行内最多 60 个字符，用来起变量名（边界本身可能只有几个字符）
func harBoundaryContext(body, value string) string {
	idx := strings.Index(body, value)
	if idx < 0 {
		return ""
	}
	start := max(idx-60, strings.LastIndexByte(body[:idx], '\n')+1)
	return body[start:idx]
}

// harBoundaryVarName 从值左侧的上下文推变量名：优先 name/id 属性，其次最后一个有意义的词
func harBoundaryVarName(left string) string {
	if m := harBoundaryNameAttr.FindAllStringSubmatch(left, -1); len(m) > 0 {
		return harSanitizeVarName(strings.ToLower(m[len(m)-1][1]))
	}
	words := harBoundaryWord.FindAllString(left, -1)
	for i := len(words) - 1; i >= 0; i-- {
		if w := strings.ToLower(words[i]); !harBoundaryStopWords[w] {
			return harSanitizeVarName(w)
		}
	}
	return "token"
}
