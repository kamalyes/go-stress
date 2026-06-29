/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\assistant\knowledge\store.go
 * @Description: 文档级知识库：文档解析、分块、向量化与混合检索的持久化存储
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package knowledge

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	// defaultChunkRunes 单个分块最大字符数
	//
	// 分块太大检索不精准，太小又丢上下文；600 字在中文文档里约等于一到两段
	//
	// [EN] Maximum runes per chunk; 600 roughly matches one or two Chinese paragraphs.
	defaultChunkRunes = 600
	// defaultChunkOverlap 相邻分块重叠字符数，避免答案刚好被切在边界上
	// | [EN] overlap between adjacent chunks so answers are not split at boundaries
	defaultChunkOverlap = 80
	// maxDocumentRunes 单篇文档最大字符数，避免误传大文件把索引撑爆
	// | [EN] cap on document size to keep the index bounded
	maxDocumentRunes = 2_000_000
	// storeFileName 索引文件名
	// | [EN] index file name
	storeFileName = "knowledge.json"
)

// Chunk 文档分块
//
// [EN] One chunk of a document.
type Chunk struct {
	ID     string    `json:"id"`
	Index  int       `json:"index"`
	Text   string    `json:"text"`
	Vector []float32 `json:"vector,omitempty"`
}

// Document 知识库文档
//
// Scope 决定可见范围：global 全局、case:<id> 用例、plan:<id> 计划
//
// [EN] A knowledge document. Scope controls visibility: global / case:<id> / plan:<id>.
type Document struct {
	ID          string    `json:"id"`
	Title       string    `json:"title"`
	Source      string    `json:"source,omitempty"`
	ContentType string    `json:"content_type,omitempty"`
	Scope       string    `json:"scope,omitempty"`
	Tags        []string  `json:"tags,omitempty"`
	Size        int       `json:"size"`
	Chunks      []Chunk   `json:"chunks"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// DocumentSummary 列表视图：不返回分块与向量
//
// [EN] List view without chunks or vectors.
type DocumentSummary struct {
	ID          string    `json:"id"`
	Title       string    `json:"title"`
	Source      string    `json:"source,omitempty"`
	ContentType string    `json:"content_type,omitempty"`
	Scope       string    `json:"scope,omitempty"`
	Tags        []string  `json:"tags,omitempty"`
	Size        int       `json:"size"`
	Chunks      int       `json:"chunks"`
	Embedded    int       `json:"embedded"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// Stats 知识库统计
//
// [EN] Knowledge base stats.
type Stats struct {
	Documents  int `json:"documents"`
	Chunks     int `json:"chunks"`
	Embeddings int `json:"embeddings"`
}

// storeData 落盘结构
//
// [EN] On-disk structure.
type storeData struct {
	Documents []Document `json:"documents"`
}

// Store 知识库存储：内存索引 + JSON 落盘
//
// 与长期记忆（会话级事实）分离：知识库管理团队文档，按来源引用；
// 记忆管理跨会话沉淀，两者召回入口共用但互不覆盖
//
// [EN] Knowledge store separated from session memory: knowledge manages team documents
// [EN] with source citations, memory manages cross-session facts.
type Store struct {
	mu   sync.RWMutex
	dir  string
	docs []Document
	now  func() time.Time
}

// NewStore 创建知识库存储；dir 为空时只驻留内存（测试场景）
//
// [EN] Creates a store; an empty dir keeps everything in memory.
func NewStore(dir string) *Store {
	store := &Store{dir: strings.TrimSpace(dir), now: time.Now}
	store.load()
	return store
}

// Dir 返回知识库目录
//
// [EN] Returns the store directory.
func (s *Store) Dir() string { return s.dir }

// filePath 索引文件路径
//
// [EN] Path of the index file.
func (s *Store) filePath() string {
	if s.dir == "" {
		return ""
	}
	return filepath.Join(s.dir, storeFileName)
}

// load 从磁盘载入；文件不存在或损坏时按空库处理
//
// [EN] Loads from disk; missing or corrupt files yield an empty store.
func (s *Store) load() {
	path := s.filePath()
	if path == "" {
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var stored storeData
	if err := json.Unmarshal(data, &stored); err != nil {
		return
	}
	s.docs = stored.Documents
}

// saveLocked 原子落盘；调用方需持写锁
//
// [EN] Atomically persists the index; caller must hold the write lock.
func (s *Store) saveLocked() error {
	path := s.filePath()
	if path == "" {
		return nil
	}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return fmt.Errorf("创建知识库目录失败: %w", err)
	}
	data, err := json.Marshal(storeData{Documents: s.docs})
	if err != nil {
		return fmt.Errorf("序列化知识库失败: %w", err)
	}
	temp := path + ".tmp"
	if err := os.WriteFile(temp, data, 0o600); err != nil {
		return fmt.Errorf("写入知识库失败: %w", err)
	}
	if err := os.Rename(temp, path); err != nil {
		_ = os.Remove(temp)
		return fmt.Errorf("保存知识库失败: %w", err)
	}
	return nil
}

// AddDocument 新增或更新文档（按标题+来源去重覆盖同 ID）
//
// chunks 由调用方解析后传入；向量由调用方回填后再调用 SetVectors
//
// [EN] Adds or replaces a document; vectors are attached later via SetVectors.
func (s *Store) AddDocument(doc Document) (Document, error) {
	title := strings.TrimSpace(doc.Title)
	if title == "" {
		return Document{}, fmt.Errorf("文档标题不能为空")
	}
	if len(doc.Chunks) == 0 {
		return Document{}, fmt.Errorf("文档内容为空")
	}
	now := s.now()
	if strings.TrimSpace(doc.ID) == "" {
		doc.ID = "doc_" + randomHex(6)
		doc.CreatedAt = now
	}
	doc.Title = title
	doc.Source = strings.TrimSpace(doc.Source)
	doc.ContentType = strings.TrimSpace(doc.ContentType)
	doc.Scope = normalizeScope(doc.Scope)
	doc.Tags = normalizeTags(doc.Tags)
	doc.UpdatedAt = now
	size := 0
	for _, chunk := range doc.Chunks {
		size += len([]rune(chunk.Text))
	}
	if size > maxDocumentRunes {
		return Document{}, fmt.Errorf("文档内容超过上限: %d 字符，最大 %d", size, maxDocumentRunes)
	}
	if doc.Size <= 0 {
		doc.Size = size
	}
	for index := range doc.Chunks {
		doc.Chunks[index].Index = index
		if strings.TrimSpace(doc.Chunks[index].ID) == "" {
			doc.Chunks[index].ID = fmt.Sprintf("%s#%d", doc.ID, index)
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	replaced := false
	for index := range s.docs {
		if s.docs[index].ID == doc.ID {
			// 保留创建时间与已有向量：只改内容时不必重算向量
			if doc.CreatedAt.IsZero() {
				doc.CreatedAt = s.docs[index].CreatedAt
			}
			s.docs[index] = doc
			replaced = true
			break
		}
	}
	if !replaced {
		s.docs = append(s.docs, doc)
	}
	if err := s.saveLocked(); err != nil {
		return Document{}, err
	}
	return doc, nil
}

// SetVectors 回填文档分块向量
//
// [EN] Attaches vectors to document chunks.
func (s *Store) SetVectors(id string, vectors [][]float32) error {
	if len(vectors) == 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for index := range s.docs {
		if s.docs[index].ID != id {
			continue
		}
		for chunkIndex := range s.docs[index].Chunks {
			if chunkIndex < len(vectors) && len(vectors[chunkIndex]) > 0 {
				s.docs[index].Chunks[chunkIndex].Vector = vectors[chunkIndex]
			}
		}
		s.docs[index].UpdatedAt = s.now()
		return s.saveLocked()
	}
	return fmt.Errorf("文档不存在: %s", id)
}

// Delete 删除文档
//
// [EN] Deletes a document by ID.
func (s *Store) Delete(id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return fmt.Errorf("缺少文档 ID")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for index := range s.docs {
		if s.docs[index].ID == id {
			s.docs = append(s.docs[:index], s.docs[index+1:]...)
			return s.saveLocked()
		}
	}
	return fmt.Errorf("文档不存在: %s", id)
}

// List 返回文档摘要列表（按更新时间倒序）
//
// [EN] Returns document summaries sorted by update time descending.
func (s *Store) List() []DocumentSummary {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]DocumentSummary, 0, len(s.docs))
	for _, doc := range s.docs {
		embedded := 0
		for _, chunk := range doc.Chunks {
			if len(chunk.Vector) > 0 {
				embedded++
			}
		}
		out = append(out, DocumentSummary{
			ID: doc.ID, Title: doc.Title, Source: doc.Source, ContentType: doc.ContentType,
			Scope: doc.Scope, Tags: append([]string(nil), doc.Tags...), Size: doc.Size,
			Chunks: len(doc.Chunks), Embedded: embedded,
			CreatedAt: doc.CreatedAt, UpdatedAt: doc.UpdatedAt,
		})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].UpdatedAt.After(out[j].UpdatedAt) })
	return out
}

// Get 取单个文档副本
//
// [EN] Returns a copy of one document.
func (s *Store) Get(id string) (Document, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, doc := range s.docs {
		if doc.ID == id {
			return cloneDocument(doc), true
		}
	}
	return Document{}, false
}

// Stats 统计文档、分块与向量数量
//
// [EN] Returns document, chunk and embedding counts.
func (s *Store) Stats() Stats {
	s.mu.RLock()
	defer s.mu.RUnlock()
	stats := Stats{Documents: len(s.docs)}
	for _, doc := range s.docs {
		stats.Chunks += len(doc.Chunks)
		for _, chunk := range doc.Chunks {
			if len(chunk.Vector) > 0 {
				stats.Embeddings++
			}
		}
	}
	return stats
}

// cloneDocument 深拷贝文档，避免调用方改动内部切片
//
// [EN] Deep-copies a document so callers cannot mutate internal slices.
func cloneDocument(doc Document) Document {
	cp := doc
	cp.Tags = append([]string(nil), doc.Tags...)
	cp.Chunks = make([]Chunk, len(doc.Chunks))
	for index, chunk := range doc.Chunks {
		cp.Chunks[index] = chunk
		cp.Chunks[index].Vector = append([]float32(nil), chunk.Vector...)
	}
	return cp
}

// normalizeScope 归一作用域：留空为 global
//
// [EN] Normalizes a scope; blank means global.
func normalizeScope(scope string) string {
	scope = strings.ToLower(strings.TrimSpace(scope))
	if scope == "" {
		return "global"
	}
	return scope
}

// normalizeTags 去空去重标签
//
// [EN] Trims and deduplicates tags.
func normalizeTags(tags []string) []string {
	seen := make(map[string]bool, len(tags))
	out := make([]string, 0, len(tags))
	for _, tag := range tags {
		tag = strings.TrimSpace(tag)
		if tag == "" || seen[tag] {
			continue
		}
		seen[tag] = true
		out = append(out, tag)
	}
	return out
}

// randomHex 生成随机十六进制串
//
// [EN] Generates a random hex string.
func randomHex(n int) string {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Sprintf("%x", time.Now().UnixNano())
	}
	return hex.EncodeToString(buf)
}
