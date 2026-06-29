/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\core\testcase\listing.go
 * @Description: 用例列表的轻量解析：协议、首个接口与定义过期标记
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package testcase

import (
	"net/url"
	"strings"

	"github.com/kamalyes/go-stress/internal/core/apidef"
	"github.com/kamalyes/go-stress/internal/model"
	"gopkg.in/yaml.v3"
)

// caseBriefDoc 轻量解析用的最小结构
//
// [EN] Minimal struct for the lightweight list parsing.
type caseBriefDoc struct {
	Protocol string `yaml:"protocol" json:"protocol"`
	Method   string `yaml:"method" json:"method"`
	URL      string `yaml:"url" json:"url"`
	Path     string `yaml:"path" json:"path"`
	APIs     []struct {
		Method     string `yaml:"method" json:"method"`
		URL        string `yaml:"url" json:"url"`
		Path       string `yaml:"path" json:"path"`
		Ref        string `yaml:"ref" json:"ref"`
		RefVersion int    `yaml:"ref_version" json:"ref_version"`
	} `yaml:"apis" json:"apis"`
}

// ListItems 组装列表项：只解析入口文件顶层结构，不跑完整加载器
//
// [EN] Builds list items by parsing only the top-level entry structure.
func (s *Store) ListItems(defs *apidef.APIDefStore) []model.ListItem {
	if s == nil {
		return nil
	}
	cases := s.List()
	items := make([]model.ListItem, 0, len(cases))
	for _, c := range cases {
		items = append(items, s.listItem(c, defs))
	}
	return items
}

// listItem 组装单条列表项
//
// [EN] Builds one list item.
func (s *Store) listItem(c *model.Case, defs *apidef.APIDefStore) model.ListItem {
	item := model.ListItem{Case: c, Protocol: "http", APICount: 1}
	content := c.Content
	if strings.TrimSpace(content) == "" {
		// 文件模式的元数据不带正文，按需读一次入口文件
		if text, err := s.Content(c.ID); err == nil {
			content = text
		}
	}
	if strings.TrimSpace(content) == "" {
		return item
	}
	var doc caseBriefDoc
	if err := yaml.Unmarshal([]byte(content), &doc); err != nil {
		return item
	}
	if protocol := strings.TrimSpace(doc.Protocol); protocol != "" {
		item.Protocol = protocol
	}
	if len(doc.APIs) > 0 {
		item.APICount = len(doc.APIs)
		item.Method = strings.ToUpper(strings.TrimSpace(doc.APIs[0].Method))
		item.Path = briefPath(firstFilled(doc.APIs[0].Path, doc.APIs[0].URL))
	}
	if item.Method == "" {
		item.Method = strings.ToUpper(strings.TrimSpace(doc.Method))
	}
	if item.Path == "" {
		item.Path = briefPath(firstFilled(doc.Path, doc.URL))
	}
	if defs != nil {
		for _, api := range doc.APIs {
			if api.Ref == "" {
				continue
			}
			_, version, ok := definitionInfo(defs, api.Ref)
			if ok && api.RefVersion < version {
				item.StaleDefs++
			}
		}
	}
	return item
}

// firstFilled 返回第一个非空白字符串
//
// [EN] Returns the first non-blank string.
func firstFilled(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

// briefPath 去掉协议与域名，只留路径部分展示
//
// [EN] Strips scheme and host, keeping only the path for display.
func briefPath(raw string) string {
	text := strings.TrimSpace(raw)
	if text == "" {
		return ""
	}
	if strings.Contains(text, "://") {
		parsed, err := url.Parse(text)
		if err == nil {
			if parsed.Path == "" {
				return "/"
			}
			return parsed.Path
		}
	}
	return text
}
