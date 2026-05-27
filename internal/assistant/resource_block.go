/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\assistant\resource_block.go
 * @Description: 资源库召回注入：把与当前问题相关的模板、样例与排查清单拼成带引用的提示词块
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"strings"

	"github.com/kamalyes/go-stress/internal/assistant/resource"
)

const (
	// resourceRecallTopK 注入提示词的资源命中条数
	resourceRecallTopK = 3
	// resourceRecallMaxRunes 资源块注入上限（字符）
	resourceRecallMaxRunes = 1200
)

// resourceBlock 按自然语言召回资源库并拼成提示词块；资源库为空时返回空串
func (s *Service) resourceBlock(query string) string {
	if s.resources == nil || strings.TrimSpace(query) == "" {
		return ""
	}
	hits := s.resources.Search(query, resourceRecallTopK)
	if len(hits) == 0 {
		return ""
	}
	return resource.Block(hits, resourceRecallMaxRunes)
}
