/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\assistant\knowledge_api.go
 * @Description: 知识库接口：文档上传/导入、列表、检索测试与删除
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/kamalyes/go-stress/internal/assistant/knowledge"
)

const (
	// knowledgeMaxBody JSON 导入请求体上限
	knowledgeMaxBody = 4 << 20
	// knowledgeMaxUpload 上传文件上限
	knowledgeMaxUpload = 20 << 20
	// knowledgeRecallTopK 注入提示词的命中条数
	knowledgeRecallTopK = 4
	// knowledgeRecallMaxRunes 知识库片段注入上限（字符）
	knowledgeRecallMaxRunes = 1800
	// knowledgeEmbedTimeout 文档向量化超时
	knowledgeEmbedTimeout = 20 * time.Second
)

// defaultKnowledgeDir 知识库目录：GO_STRESS_KNOWLEDGE_DIR 可覆盖
//
// [EN] Knowledge directory, overridable via GO_STRESS_KNOWLEDGE_DIR.
func defaultKnowledgeDir() string {
	if dir := strings.TrimSpace(os.Getenv("GO_STRESS_KNOWLEDGE_DIR")); dir != "" {
		return dir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".go-stress", "knowledge")
}

// knowledgeBlock 召回知识库片段并拼成提示词块
//
// 片段带来源标题与分块序号，模型回答时可以引用；检索失败就当没有知识库，不阻塞对话
//
// [EN] Recalls knowledge chunks into a prompt block with citations; failures degrade silently.
func (s *Service) knowledgeBlock(ctx context.Context, query string) string {
	if s.knowledge == nil || strings.TrimSpace(query) == "" {
		return ""
	}
	var queryVec []float32
	if s.embedder != nil {
		if vectors := s.embedTexts(ctx, recallTimeout, []string{query}); len(vectors) == 1 {
			queryVec = vectors[0]
		}
	}
	hits := s.knowledge.Search(knowledge.SearchOptions{
		Query: query, QueryVector: queryVec, Scope: "global", TopK: knowledgeRecallTopK,
	})
	if len(hits) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("## 知识库（与本次问题相关的团队文档片段，引用时标注《标题》#序号；与文档冲突时以用户当前说法为准）\n")
	used := 0
	for _, hit := range hits {
		length := len([]rune(hit.Text))
		if used > 0 && used+length > knowledgeRecallMaxRunes {
			break
		}
		fmt.Fprintf(&b, "- [《%s》#%d] %s\n", hit.Title, hit.ChunkIndex+1, hit.Text)
		used += length
	}
	return b.String()
}

// HandleKnowledge GET 列表/检索、POST 新增文档、DELETE 删除文档
//
// [EN] Lists/searches documents, ingests a new document, or deletes one.
func (s *Service) HandleKnowledge(w http.ResponseWriter, r *http.Request) {
	if s.knowledge == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "知识库未启用"})
		return
	}
	switch r.Method {
	case http.MethodGet:
		query := strings.TrimSpace(r.URL.Query().Get("q"))
		if query == "" {
			writeJSON(w, http.StatusOK, map[string]any{
				"documents": s.knowledge.List(),
				"stats":     s.knowledge.Stats(),
				"dir":       s.knowledge.Dir(),
			})
			return
		}
		var queryVec []float32
		if s.embedder != nil {
			if vectors := s.embedTexts(r.Context(), recallTimeout, []string{query}); len(vectors) == 1 {
				queryVec = vectors[0]
			}
		}
		hits := s.knowledge.Search(knowledge.SearchOptions{
			Query: query, QueryVector: queryVec,
			Scope: strings.TrimSpace(r.URL.Query().Get("scope")),
			TopK:  8,
		})
		// 与资源库共用同一个检索入口：一次查询同时返回团队文档与内置资源命中
		resourceHits := s.resources.Search(query, resourceRecallTopK)
		writeJSON(w, http.StatusOK, map[string]any{"hits": hits, "resources": resourceHits, "query": query})
	case http.MethodPost:
		s.uploadKnowledge(w, r)
	case http.MethodDelete:
		id := strings.TrimSpace(r.URL.Query().Get("id"))
		if id == "" {
			body, _ := io.ReadAll(io.LimitReader(r.Body, 4096))
			var input struct {
				ID string `json:"id"`
			}
			if json.Unmarshal(body, &input) == nil {
				id = strings.TrimSpace(input.ID)
			}
		}
		if err := s.knowledge.Delete(id); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	default:
		w.Header().Set("Allow", "GET, POST, DELETE")
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "只支持 GET / POST / DELETE"})
	}
}

// uploadKnowledge 处理 JSON 导入与 multipart 文件上传
//
// [EN] Handles JSON ingestion and multipart file uploads.
func (s *Service) uploadKnowledge(w http.ResponseWriter, r *http.Request) {
	contentType := strings.ToLower(r.Header.Get("Content-Type"))
	if strings.HasPrefix(contentType, "multipart/form-data") {
		if err := r.ParseMultipartForm(knowledgeMaxUpload); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "解析上传失败: " + err.Error()})
			return
		}
		file, header, err := r.FormFile("file")
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "缺少文件字段 file"})
			return
		}
		defer func() { _ = file.Close() }()
		data, err := io.ReadAll(io.LimitReader(file, knowledgeMaxUpload))
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "读取文件失败: " + err.Error()})
			return
		}
		text, mime, err := knowledge.ParseFile(header.Filename, data)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		title := strings.TrimSpace(r.FormValue("title"))
		if title == "" {
			title = header.Filename
		}
		scope := strings.TrimSpace(r.FormValue("scope"))
		tags := splitTags(r.FormValue("tags"))
		doc, err := s.ingestKnowledge(r.Context(), knowledgeInput{
			Title: title, Source: header.Filename, Content: text, ContentType: mime,
			Scope: scope, Tags: tags,
		})
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"document": doc})
		return
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, knowledgeMaxBody))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "读取请求体失败: " + err.Error()})
		return
	}
	var input knowledgeInput
	if err := json.Unmarshal(body, &input); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请求体解析失败: " + err.Error()})
		return
	}
	if strings.TrimSpace(input.URL) != "" {
		text, mime, fetchErr := knowledge.FetchURL(r.Context(), input.URL)
		if fetchErr != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": fetchErr.Error()})
			return
		}
		input.Content = text
		input.ContentType = mime
		if strings.TrimSpace(input.Title) == "" {
			input.Title = input.URL
		}
		if strings.TrimSpace(input.Source) == "" {
			input.Source = input.URL
		}
	}
	doc, err := s.ingestKnowledge(r.Context(), input)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"document": doc})
}

// knowledgeInput 知识库导入入参
//
// [EN] Knowledge ingestion input.
type knowledgeInput struct {
	Title       string   `json:"title"`
	Source      string   `json:"source"`
	Content     string   `json:"content"`
	ContentType string   `json:"content_type"`
	URL         string   `json:"url"`
	Scope       string   `json:"scope"`
	Tags        []string `json:"tags"`
}

// ingestKnowledge 分块、入库并尽力向量化
//
// [EN] Chunks, stores and best-effort embeds a document.
func (s *Service) ingestKnowledge(ctx context.Context, input knowledgeInput) (knowledge.Document, error) {
	text := strings.TrimSpace(input.Content)
	if text == "" {
		return knowledge.Document{}, fmt.Errorf("文档内容为空")
	}
	chunks := knowledge.ChunkText(text, 0, 0)
	if len(chunks) == 0 {
		return knowledge.Document{}, fmt.Errorf("文档内容为空")
	}
	items := make([]knowledge.Chunk, len(chunks))
	for index, chunk := range chunks {
		items[index] = knowledge.Chunk{Index: index, Text: chunk}
	}
	doc, err := s.knowledge.AddDocument(knowledge.Document{
		Title: input.Title, Source: input.Source, ContentType: input.ContentType,
		Scope: input.Scope, Tags: input.Tags, Chunks: items,
	})
	if err != nil {
		return knowledge.Document{}, err
	}
	if s.embedder != nil {
		// 向量化失败不阻断入库：关键词检索仍可用
		if vectors := s.embedTexts(ctx, knowledgeEmbedTimeout, chunks); len(vectors) == len(chunks) {
			if err := s.knowledge.SetVectors(doc.ID, vectors); err == nil {
				doc, _ = s.knowledge.Get(doc.ID)
			}
		} else {
			s.log.WarnKV("知识库向量化失败，仅启用关键词检索", "doc_id", doc.ID, "chunks", len(chunks))
		}
	}
	return doc, nil
}

// splitTags 把逗号分隔的标签串拆成列表
//
// [EN] Splits a comma-separated tag string.
func splitTags(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == '，' || r == ';' || r == '；'
	})
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}
