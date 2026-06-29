/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 00:00:00
 * @FilePath: \go-stress\internal\config\postman_types.go
 * @Description: Postman 集合的数据结构与宽松解析
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

type postmanCollection struct {
	Info     postmanInfo       `json:"info"`
	Item     []postmanItem     `json:"item"`
	Variable []postmanVariable `json:"variable"`
	Auth     *postmanAuth      `json:"auth"`
	Event    []postmanEvent    `json:"event"`
}

type postmanInfo struct {
	Name        postmanText `json:"name"`
	Description postmanText `json:"description"`
	Schema      string      `json:"schema"`
	Version     any         `json:"version"`
}

type postmanItem struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Description postmanText       `json:"description"`
	Item        []postmanItem     `json:"item"`
	Request     *postmanRequest   `json:"request"`
	Event       []postmanEvent    `json:"event"`
	Auth        *postmanAuth      `json:"auth"`
	Variable    []postmanVariable `json:"variable"`
}

type postmanRequest struct {
	Method      string       `json:"method"`
	Header      []postmanKV  `json:"header"`
	Body        *postmanBody `json:"body"`
	URL         postmanURL   `json:"url"`
	Auth        *postmanAuth `json:"auth"`
	Description postmanText  `json:"description"`
}

type postmanURL struct {
	Raw      string
	Protocol string
	Host     []string
	Port     string
	Path     []string
	Query    []postmanKV
	Variable []postmanVariable
	Hash     string
}

type postmanKV struct {
	Key         string      `json:"key"`
	Value       postmanText `json:"value"`
	Disabled    bool        `json:"disabled"`
	Type        string      `json:"type"`
	Description postmanText `json:"description"`
}

type postmanVariable struct {
	Key   string      `json:"key"`
	Value postmanText `json:"value"`
	Type  string      `json:"type"`
}

type postmanBody struct {
	Mode       string         `json:"mode"`
	Raw        postmanText    `json:"raw"`
	URLEncoded []postmanKV    `json:"urlencoded"`
	FormData   []postmanKV    `json:"formdata"`
	GraphQL    map[string]any `json:"graphql"`
	File       map[string]any `json:"file"`
	Options    map[string]any `json:"options"`
}

type postmanAuth struct {
	Type   string
	Params map[string]string
}

type postmanEvent struct {
	Listen string `json:"listen"`
	Script struct {
		Exec postmanStringList `json:"exec"`
		Type string            `json:"type"`
	} `json:"script"`
}

// postmanText 兼容 Postman 里「字符串或 {content} 对象」的文本字段
type postmanText string

func (t *postmanText) UnmarshalJSON(data []byte) error {
	if len(data) == 0 || string(data) == "null" {
		*t = ""
		return nil
	}
	var text string
	if err := json.Unmarshal(data, &text); err == nil {
		*t = postmanText(text)
		return nil
	}
	var obj struct {
		Content string `json:"content"`
	}
	if err := json.Unmarshal(data, &obj); err == nil && obj.Content != "" {
		*t = postmanText(obj.Content)
		return nil
	}
	var value any
	if err := json.Unmarshal(data, &value); err == nil {
		*t = postmanText(fmt.Sprint(value))
		return nil
	}
	return fmt.Errorf("无法解析文本字段: %s", string(data))
}

// postmanStringList 兼容字符串或字符串数组
type postmanStringList []string

func (l *postmanStringList) UnmarshalJSON(data []byte) error {
	var text string
	if err := json.Unmarshal(data, &text); err == nil {
		*l = []string{text}
		return nil
	}
	var values []any
	if err := json.Unmarshal(data, &values); err != nil {
		return err
	}
	out := make([]string, 0, len(values))
	for _, value := range values {
		if value == nil {
			continue
		}
		out = append(out, fmt.Sprint(value))
	}
	*l = out
	return nil
}

// UnmarshalJSON 兼容 url 为字符串或对象两种写法
func (u *postmanURL) UnmarshalJSON(data []byte) error {
	var raw string
	if err := json.Unmarshal(data, &raw); err == nil {
		u.Raw = raw
		return nil
	}
	var aux struct {
		Raw      string            `json:"raw"`
		Protocol string            `json:"protocol"`
		Host     postmanStringList `json:"host"`
		Port     string            `json:"port"`
		Path     postmanStringList `json:"path"`
		Query    []postmanKV       `json:"query"`
		Variable []postmanVariable `json:"variable"`
		Hash     string            `json:"hash"`
	}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	u.Raw = aux.Raw
	u.Protocol = aux.Protocol
	u.Host = aux.Host
	u.Port = aux.Port
	u.Path = aux.Path
	u.Query = aux.Query
	u.Variable = aux.Variable
	u.Hash = aux.Hash
	return nil
}

// UnmarshalJSON 把 Postman auth 的数组参数摊平成 key → value
func (a *postmanAuth) UnmarshalJSON(data []byte) error {
	if len(data) == 0 || string(data) == "null" {
		return nil
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	a.Params = make(map[string]string)
	for key, value := range raw {
		if key == "type" {
			_ = json.Unmarshal(value, &a.Type)
			continue
		}
		var list []postmanKV
		if err := json.Unmarshal(value, &list); err == nil {
			for _, kv := range list {
				if strings.TrimSpace(kv.Key) == "" || kv.Disabled {
					continue
				}
				a.Params[kv.Key] = string(kv.Value)
			}
			continue
		}
		var text string
		if err := json.Unmarshal(value, &text); err == nil {
			a.Params[key] = text
		}
	}
	return nil
}

// postmanEntry 展平后的一个请求及其继承上下文
type postmanEntry struct {
	name    string
	folder  string
	request *postmanRequest
	auth    *postmanAuth
	events  []postmanEvent
	index   int
	info    PostmanRequestInfo
	api     APIConfig
	ok      bool
	skipWhy string
}

// postmanContext 转换上下文：集合变量、基地址与提示
type postmanContext struct {
	baseURL       string
	variables     map[string]any
	collectionVar map[string]string
	baseVarKeys   []string
	warnings      []string
	urlVariables  map[string]string
}

var (
	postmanVarPattern         = regexp.MustCompile(`\{\{\s*([^{}]+?)\s*\}\}`)
	postmanGoStressVarPattern = regexp.MustCompile(`\{\{\s*\.([A-Za-z0-9_.-]+)\s*\}\}`)
	postmanColonParam         = regexp.MustCompile(`(^|/):([A-Za-z0-9_]+)`)
	postmanBraceParam         = regexp.MustCompile(`\{([A-Za-z0-9_]+)\}`)
	postmanStatusTest         = regexp.MustCompile(`pm\.response\.to\.have\.status\(\s*(\d{3})\s*\)`)
	postmanJSONPathExpect     = regexp.MustCompile(`pm\.expect\(\s*(?:jsonData|pm\.response\.json\(\))((?:\.[A-Za-z0-9_$-]+|\[['"][^'"]+['"]\])+)\s*\)\.to\.(?:be\.)?(eql|equal|deep\.equal|include|contain|above|below|at\.least|at\.most|match)\(\s*([^)]*?)\s*\)`)
	postmanTextInclude        = regexp.MustCompile(`pm\.expect\(\s*pm\.response\.text\(\)\s*\)\.to\.(?:include|contain)\(\s*("(?:[^"\\]|\\.)*"|'(?:[^'\\]|\\.)*')\s*\)`)
	postmanTextMatch          = regexp.MustCompile(`pm\.expect\(\s*pm\.response\.text\(\)\s*\)\.to\.match\(\s*/((?:[^/\\]|\\.)*)/[a-z]*\s*\)`)
	postmanHeaderExpect       = regexp.MustCompile(`pm\.expect\(\s*pm\.response\.headers\.get\(\s*["']([^"']+)["']\s*\)\s*\)\.to\.(?:be\.)?(eql|equal|include|contain)\(\s*([^)]*?)\s*\)`)
	postmanResponseTime       = regexp.MustCompile(`pm\.expect\(\s*pm\.response\.responseTime\s*\)\.to\.be\.(below|above|at\.most|at\.least)\(\s*(\d+)\s*\)`)
	postmanExtractorJSONPath  = regexp.MustCompile(`pm\.(?:environment|collectionVariables|globals|variables)\.set\(\s*["']([^"']+)["']\s*,\s*(?:jsonData|pm\.response\.json\(\))((?:\.[A-Za-z0-9_$-]+|\[['"][^'"]+['"]\])+)\s*\)`)
	postmanExtractorHeader    = regexp.MustCompile(`pm\.(?:environment|collectionVariables|globals|variables)\.set\(\s*["']([^"']+)["']\s*,\s*pm\.response\.headers\.get\(\s*["']([^"']+)["']\s*\)\s*\)`)
	postmanJSONDataAssign     = regexp.MustCompile(`(?:var|let|const)\s+[A-Za-z_$][A-Za-z0-9_$]*\s*=\s*pm\.response\.json\(\)\s*;?`)
	postmanUnmatchedScript    = regexp.MustCompile(`pm\.(?:expect|environment|collectionVariables|globals|variables|response\.to|response\.json)`)
)

// postmanDynamicVars Postman 动态变量 → go-stress 内置函数
var postmanDynamicVars = map[string]string{
	"$guid":               "{{uuid}}",
	"$randomUUID":         "{{uuid}}",
	"$randomInt":          "{{randomInt 0 1000}}",
	"$timestamp":          "{{unix}}",
	"$isoTimestamp":       `{{date "2006-01-02T15:04:05Z07:00"}}`,
	"$randomAlphaNumeric": "{{randomString 1}}",
	"$randomBoolean":      "{{randomBool}}",
	"$randomEmail":        "{{randomEmail}}",
	"$randomFirstName":    "{{randomName}}",
	"$randomLastName":     "{{randomName}}",
	"$randomFullName":     "{{randomName}}",
	"$randomCity":         "{{randomCity}}",
	"$randomCountry":      "{{randomCountry}}",
	"$randomPhoneNumber":  "{{randomPhone}}",
	"$randomIP":           "{{randomIP}}",
	"$randomColor":        "{{randomColor}}",
	"$randomHexColor":     "{{randomHexColor}}",
	"$randomDateRecent":   "{{randomDate}}",
	"$randomTime":         "{{randomTime}}",
	"$randomPrice":        "{{randomPrice 1 100}}",
	"$randomParagraph":    "{{randomString 32}}",
	"$randomWord":         "{{randomAlpha 6}}",
	"$randomStreetName":   "{{randomAlpha 8}}",
	"$randomJobTitle":     "{{randomAlpha 8}}",
}
