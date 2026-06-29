/*
 * @Author: kamalyes 501893067@qq.com
 * @Description: 按路径直接扫描 JSON 字节取值，避免每次断言都把整个响应反序列化成 map
 */
package verify

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"
	"unicode/utf8"
)

// lookupJSONPath 按 go-argus 的路径语法（$.a.b[0].c）在原始 JSON 中取值
//
// 语义与 validate.LookupJSONPath(json.Unmarshal(body)) 完全一致：
// 同名键取最后一个，下标越界或类型不符视为不存在，叶子值按 encoding/json 规则解码。
// ok=false 时调用方应退回 go-argus 的实现以拿到一致的错误文案（JSON 非法、路径不存在都走这里）。
//
// [EN] Resolves a go-argus style JSON path by scanning raw bytes instead of unmarshalling the whole body.
// Semantics match validate.LookupJSONPath on a fully decoded value; callers fall back to go-argus when ok is false.
func lookupJSONPath(body []byte, path string) (any, bool) {
	raw, ok := lookupJSONRaw(body, path)
	if !ok {
		return nil, false
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil, false
	}
	return value, true
}

// lookupJSONRaw 返回路径命中的原始 JSON 片段
func lookupJSONRaw(body []byte, path string) ([]byte, bool) {
	if !json.Valid(body) {
		return nil, false
	}
	path = strings.TrimSpace(path)
	path = strings.TrimPrefix(path, "$.")
	path = strings.TrimPrefix(path, "$")
	cur := bytes.TrimSpace(body)
	for path != "" {
		var part string
		if i := strings.IndexByte(path, '.'); i >= 0 {
			part, path = path[:i], path[i+1:]
		} else {
			part, path = path, ""
		}
		if part == "" {
			continue
		}
		name, rest := part, ""
		if i := strings.IndexByte(part, '['); i >= 0 {
			name, rest = part[:i], part[i:]
		}
		if name != "" {
			next, found := jsonObjectField(cur, name)
			if !found {
				return nil, false
			}
			cur = next
		}
		// 与 go-argus parsePathPart 一致：遇到无法解析的下标就停止解析剩余下标
		for strings.HasPrefix(rest, "[") {
			end := strings.IndexByte(rest, ']')
			if end <= 1 {
				break
			}
			idx, err := strconv.Atoi(rest[1:end])
			if err != nil {
				break
			}
			next, found := jsonArrayIndex(cur, idx)
			if !found {
				return nil, false
			}
			cur = next
			rest = rest[end+1:]
		}
	}
	return cur, true
}

// jsonObjectField 在一个（已校验合法的）JSON 对象中找字段，同名键取最后一个
func jsonObjectField(b []byte, name string) ([]byte, bool) {
	if len(b) == 0 || b[0] != '{' {
		return nil, false
	}
	var hit []byte
	found := false
	i := skipJSONSpace(b, 1)
	if i < len(b) && b[i] == '}' {
		return nil, false
	}
	for i < len(b) {
		keyEnd := skipJSONString(b, i)
		key := b[i+1 : keyEnd-1]
		i = skipJSONSpace(b, keyEnd)
		i = skipJSONSpace(b, i+1) // 跳过冒号
		valEnd := skipJSONValue(b, i)
		if jsonKeyEquals(key, name) {
			hit, found = b[i:valEnd], true
		}
		i = skipJSONSpace(b, valEnd)
		if i >= len(b) || b[i] == '}' {
			break
		}
		i = skipJSONSpace(b, i+1) // 跳过逗号
	}
	return hit, found
}

// jsonArrayIndex 取（已校验合法的）JSON 数组的第 idx 个元素
func jsonArrayIndex(b []byte, idx int) ([]byte, bool) {
	if idx < 0 || len(b) == 0 || b[0] != '[' {
		return nil, false
	}
	i := skipJSONSpace(b, 1)
	if i < len(b) && b[i] == ']' {
		return nil, false
	}
	for n := 0; i < len(b); n++ {
		end := skipJSONValue(b, i)
		if n == idx {
			return b[i:end], true
		}
		i = skipJSONSpace(b, end)
		if i >= len(b) || b[i] == ']' {
			break
		}
		i = skipJSONSpace(b, i+1)
	}
	return nil, false
}

// jsonKeyEquals 比较原始键与目标名；含转义或非法 UTF-8（解码时会被替换成 U+FFFD）时按 JSON 规则解码后再比
func jsonKeyEquals(raw []byte, name string) bool {
	if bytes.IndexByte(raw, '\\') < 0 && utf8.Valid(raw) {
		return string(raw) == name
	}
	quoted := make([]byte, 0, len(raw)+2)
	quoted = append(quoted, '"')
	quoted = append(quoted, raw...)
	quoted = append(quoted, '"')
	var key string
	if err := json.Unmarshal(quoted, &key); err != nil {
		return false
	}
	return key == name
}

func skipJSONSpace(b []byte, i int) int {
	for i < len(b) {
		switch b[i] {
		case ' ', '\t', '\r', '\n':
			i++
		default:
			return i
		}
	}
	return i
}

// skipJSONString 从开引号位置跳到闭引号之后
func skipJSONString(b []byte, i int) int {
	for i++; i < len(b); i++ {
		switch b[i] {
		case '\\':
			i++
		case '"':
			return i + 1
		}
	}
	return len(b)
}

// skipJSONValue 跳过一个完整的 JSON 值，返回其后的位置
func skipJSONValue(b []byte, i int) int {
	if i >= len(b) {
		return i
	}
	switch b[i] {
	case '"':
		return skipJSONString(b, i)
	case '{', '[':
		depth := 0
		for i < len(b) {
			switch b[i] {
			case '"':
				i = skipJSONString(b, i)
				continue
			case '{', '[':
				depth++
			case '}', ']':
				depth--
				if depth == 0 {
					return i + 1
				}
			}
			i++
		}
		return i
	default:
		for i < len(b) {
			switch b[i] {
			case ',', '}', ']', ' ', '\t', '\r', '\n':
				return i
			}
			i++
		}
		return i
	}
}
