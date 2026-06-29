/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\assistant\knowledge\knowledge_test.go
 * @Description: 知识库单测：分块、解析、混合检索、作用域与持久化
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package knowledge

import (
	"archive/zip"
	"bytes"
	"compress/zlib"
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestChunkText 分块：空文本返回 nil、短文本单块、长段落按重叠切分
func TestChunkText(t *testing.T) {
	assert.Nil(t, ChunkText("   \n\n ", 0, 0))

	single := ChunkText("第一段\n\n第二段", 200, 20)
	require.Len(t, single, 1)
	assert.Contains(t, single[0], "第一段")
	assert.Contains(t, single[0], "第二段")

	long := strings.Repeat("压", 1300)
	chunks := ChunkText(long, 500, 50)
	require.GreaterOrEqual(t, len(chunks), 3)
	for _, chunk := range chunks {
		assert.LessOrEqual(t, len([]rune(chunk)), 500)
	}
	// 相邻块重叠 50 字
	firstTail := string([]rune(chunks[0])[450:])
	secondHead := string([]rune(chunks[1])[:50])
	assert.Equal(t, firstTail, secondHead)
}

// TestTokenize 中英文混合分词：英文小写成词、中文切二元组
func TestTokenize(t *testing.T) {
	tokens := tokenize("压测报告 HTTP_QPS")
	assert.Contains(t, tokens, "压测")
	assert.Contains(t, tokens, "测报")
	assert.Contains(t, tokens, "报告")
	assert.Contains(t, tokens, "http")
	assert.Contains(t, tokens, "qps")

	single := tokenize("压")
	assert.Equal(t, []string{"压"}, single)
	assert.Nil(t, tokenize("   "))
}

// TestStripHTML 剥离脚本、样式与标签，保留正文
func TestStripHTML(t *testing.T) {
	html := `<html><head><style>.a{color:red}</style><script>alert(1)</script></head>
	<body><h1>压测规范</h1><p>接口 &amp; 场景</p></body></html>`
	text := StripHTML(html)
	assert.Contains(t, text, "压测规范")
	assert.Contains(t, text, "接口 & 场景")
	assert.NotContains(t, text, "alert")
	assert.NotContains(t, text, "color:red")
}

// buildZip 构造测试用 zip 字节
func buildZip(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	writer := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := writer.Create(name)
		require.NoError(t, err)
		_, err = w.Write([]byte(content))
		require.NoError(t, err)
	}
	require.NoError(t, writer.Close())
	return buf.Bytes()
}

// TestParseFileFormats 覆盖文本、Markdown、HTML、docx、xlsx 与 PDF 解析
func TestParseFileFormats(t *testing.T) {
	text, mime, err := ParseFile("spec.md", []byte("# 规范\n压测前检查环境"))
	require.NoError(t, err)
	assert.Contains(t, text, "压测前检查环境")
	assert.Equal(t, "text/markdown", mime)

	text, _, err = ParseFile("page.html", []byte(`<p>hello <b>world</b></p>`))
	require.NoError(t, err)
	assert.Contains(t, text, "hello")
	assert.Contains(t, text, "world")

	docx := buildZip(t, map[string]string{
		"word/document.xml": `<w:document><w:body><w:p><w:r><w:t>压测需求说明</w:t></w:r></w:p>` +
			`<w:p><w:r><w:t>P95 小于 300ms &amp; 失败率低于 1%</w:t></w:r></w:p></w:body></w:document>`,
	})
	text, mime, err = ParseFile("需求.docx", docx)
	require.NoError(t, err)
	assert.Contains(t, text, "压测需求说明")
	assert.Contains(t, text, "P95 小于 300ms & 失败率低于 1%")
	assert.Contains(t, mime, "wordprocessingml")

	xlsx := buildZip(t, map[string]string{
		"xl/sharedStrings.xml": `<sst><si><t>接口名称</t></si><si><t>下单接口</t></si></sst>`,
	})
	text, mime, err = ParseFile("cases.xlsx", xlsx)
	require.NoError(t, err)
	assert.Contains(t, text, "下单接口")
	assert.Contains(t, mime, "spreadsheetml")

	// PDF：Flate 流中的 Tj 文本
	var compressed bytes.Buffer
	zw := zlib.NewWriter(&compressed)
	_, err = zw.Write([]byte("BT (Load Test Spec) Tj ET"))
	require.NoError(t, err)
	require.NoError(t, zw.Close())
	pdf := append([]byte("%PDF-1.4\nstream\n"), compressed.Bytes()...)
	pdf = append(pdf, []byte("\nendstream\n%%EOF")...)
	text, mime, err = ParseFile("spec.pdf", pdf)
	require.NoError(t, err)
	assert.Contains(t, text, "Load Test Spec")
	assert.Equal(t, "application/pdf", mime)

	// 损坏的 docx / 无文本 PDF 返回错误
	_, _, err = ParseFile("bad.docx", []byte("not a zip"))
	assert.Error(t, err)
	_, _, err = ParseFile("scan.pdf", []byte("%PDF-1.4\nno streams"))
	assert.Error(t, err)
}

// TestFetchURL 抓取 HTML 与纯文本，非 2xx 报错
func TestFetchURL(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/page":
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(`<html><body><p>压测文档正文</p></body></html>`))
		case "/text":
			w.Header().Set("Content-Type", "text/plain")
			_, _ = w.Write([]byte("plain content"))
		default:
			http.Error(w, "not found", http.StatusNotFound)
		}
	}))
	defer server.Close()

	text, mime, err := FetchURL(context.Background(), server.URL+"/page")
	require.NoError(t, err)
	assert.Contains(t, text, "压测文档正文")
	assert.Equal(t, "text/html", mime)

	text, _, err = FetchURL(context.Background(), server.URL+"/text")
	require.NoError(t, err)
	assert.Equal(t, "plain content", text)

	_, _, err = FetchURL(context.Background(), server.URL+"/missing")
	assert.Error(t, err)
	_, _, err = FetchURL(context.Background(), "ftp://example.com")
	assert.Error(t, err)
}

// TestStoreAddSearchDelete 入库、关键词检索、作用域过滤、向量检索与持久化
func TestStoreAddSearchDelete(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "knowledge")
	store := NewStore(dir)

	doc, err := store.AddDocument(Document{
		Title: "压测规范", Scope: "global", Tags: []string{"规范", "规范", " "},
		Chunks: []Chunk{
			{Text: "压测前必须确认环境隔离与数据准备"},
			{Text: "报告里要包含 P95 延迟与失败率"},
		},
	})
	require.NoError(t, err)
	assert.NotEmpty(t, doc.ID)
	assert.Equal(t, 2, len(doc.Chunks))
	assert.Equal(t, []string{"规范"}, doc.Tags)

	caseDoc, err := store.AddDocument(Document{
		Title: "下单用例", Scope: "case:c1",
		Chunks: []Chunk{{Text: "下单接口需要压测 P95 延迟"}},
	})
	require.NoError(t, err)

	// 非法入参
	_, err = store.AddDocument(Document{Title: "", Chunks: []Chunk{{Text: "x"}}})
	assert.Error(t, err)
	_, err = store.AddDocument(Document{Title: "空内容"})
	assert.Error(t, err)

	// 关键词检索：global 作用域只能看到全局文档
	hits := store.Search(SearchOptions{Query: "P95 延迟", Scope: "global", TopK: 5})
	require.NotEmpty(t, hits)
	assert.Equal(t, "压测规范", hits[0].Title)
	assert.Equal(t, "global", hits[0].Scope)

	// case 作用域可见全局 + 自身
	hits = store.Search(SearchOptions{Query: "下单接口 P95", Scope: "case:c1", TopK: 5})
	require.NotEmpty(t, hits)
	seen := map[string]bool{}
	for _, hit := range hits {
		seen[hit.Title] = true
	}
	assert.True(t, seen["下单用例"])
	assert.True(t, seen["压测规范"])

	// 向量检索：把查询向量指向第一个分块
	require.NoError(t, store.SetVectors(doc.ID, [][]float32{{1, 0, 0}, {0, 1, 0}}))
	assert.Error(t, store.SetVectors("missing", [][]float32{{1}}))
	hits = store.Search(SearchOptions{QueryVector: []float32{1, 0, 0}, Scope: "global", TopK: 1})
	require.Len(t, hits, 1)
	assert.Equal(t, 0, hits[0].ChunkIndex)
	assert.Greater(t, hits[0].VectorScore, 0.9)

	// 空查询返回 nil
	assert.Nil(t, store.Search(SearchOptions{}))

	// 统计与列表
	stats := store.Stats()
	assert.Equal(t, 2, stats.Documents)
	assert.Equal(t, 3, stats.Chunks)
	assert.Equal(t, 2, stats.Embeddings)
	summaries := store.List()
	require.Len(t, summaries, 2)

	// 重新打开持久化
	reloaded := NewStore(dir)
	assert.Equal(t, 2, reloaded.Stats().Documents)
	got, ok := reloaded.Get(doc.ID)
	require.True(t, ok)
	assert.Equal(t, "压测规范", got.Title)

	// 删除
	require.NoError(t, store.Delete(caseDoc.ID))
	assert.Equal(t, 1, store.Stats().Documents)
	assert.Error(t, store.Delete(caseDoc.ID))
	assert.Error(t, store.Delete(""))
}
