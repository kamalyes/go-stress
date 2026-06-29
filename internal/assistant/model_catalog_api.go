/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\assistant\model_catalog_api.go
 * @Description: 模型目录接口：返回内置与覆盖合并后的目录及按角色解析出的候选模型
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"net/http"

	"github.com/kamalyes/go-stress/internal/assistant/modelcatalog"
)

// HandleModelCatalog GET /api/v1/assistant/model-catalog：模型目录与角色解析结果
//
// [EN] HandleModelCatalog returns the merged model catalog and resolved role candidates.
func (s *Service) HandleModelCatalog(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "只支持 GET"})
		return
	}

	catalog, err := modelcatalog.Load("")
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	if err := catalog.Validate(); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}

	resolved := make(map[string][]modelcatalog.ResolvedModel, len(catalog.Roles))
	for role := range catalog.Roles {
		candidates, err := catalog.Resolve(role)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		resolved[role] = candidates
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"catalog":        catalog,
		"resolved_roles": resolved,
	})
}
