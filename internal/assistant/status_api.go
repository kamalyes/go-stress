/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\assistant\status_api.go
 * @Description: AI 助手配置状态接口：模型是否配置、可用工具与人设
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import "net/http"

// HandleStatus 返回模型配置状态与可用工具
func (s *Service) HandleStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, http.StatusOK, s.Status())
}
