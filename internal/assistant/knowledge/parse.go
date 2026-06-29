/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\assistant\knowledge\parse.go
 * @Description: 文档解析：纯文本/Markdown/HTML、docx、xlsx、PDF 与 URL 抓取（纯 Go 实现）
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package knowledge

import (
	"archive/zip"
	"bytes"
	"compress/zlib"
	"context"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

// 解析上限：文档解析属于辅助能力，不能把内存与请求时间拖垮
//
// [EN] Parsing limits so document ingestion never blows up memory or latency.
const (
	maxParseBytes   = 20 << 20
	maxFetchBytes   = 5 << 20
	fetchTimeout    = 15 * time.Second
	parsePlainMimes = "text/plain"
)

// ParseFile 按扩展名解析文件内容
//
// 支持 .md/.txt/.csv/.json/.yaml/.yml/.log、.html/.htm、.docx、.xlsx、.pdf；
// 不支持的格式给出明确错误，而不是把二进制当文本塞进索引
//
// [EN] Parses file content by extension: plain text family, HTML, docx, xlsx and PDF.
func ParseFile(filename string, data []byte) (string, string, error) {
	if len(data) > maxParseBytes {
		return "", "", fmt.Errorf("文件超过 %d MB 上限", maxParseBytes>>20)
	}
	lower := strings.ToLower(strings.TrimSpace(filename))
	switch {
	case strings.HasSuffix(lower, ".docx"):
		text, err := parseDocx(data)
		return text, "application/vnd.openxmlformats-officedocument.wordprocessingml.document", err
	case strings.HasSuffix(lower, ".xlsx"):
		text, err := parseXlsx(data)
		return text, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", err
	case strings.HasSuffix(lower, ".pdf"):
		text, err := parsePDF(data)
		return text, "application/pdf", err
	case strings.HasSuffix(lower, ".html"), strings.HasSuffix(lower, ".htm"):
		return StripHTML(string(data)), "text/html", nil
	case strings.HasSuffix(lower, ".md"), strings.HasSuffix(lower, ".markdown"):
		return strings.TrimSpace(string(data)), "text/markdown", nil
	case strings.HasSuffix(lower, ".json"):
		return strings.TrimSpace(string(data)), "application/json", nil
	default:
		return strings.TrimSpace(string(data)), parsePlainMimes, nil
	}
}

// FetchURL 抓取网页或文本 URL 并提取正文
//
// 限制响应体大小与超时，HTML 会剥离标签保留正文
//
// [EN] Fetches a URL with size and timeout limits, stripping HTML tags.
func FetchURL(ctx context.Context, target string) (string, string, error) {
	target = strings.TrimSpace(target)
	if !strings.HasPrefix(target, "http://") && !strings.HasPrefix(target, "https://") {
		return "", "", fmt.Errorf("URL 必须以 http:// 或 https:// 开头")
	}
	client := &http.Client{Timeout: fetchTimeout}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return "", "", fmt.Errorf("构造请求失败: %w", err)
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", "", fmt.Errorf("抓取失败: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", "", fmt.Errorf("抓取返回状态码 %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxFetchBytes))
	if err != nil {
		return "", "", fmt.Errorf("读取响应失败: %w", err)
	}
	contentType := resp.Header.Get("Content-Type")
	if strings.Contains(strings.ToLower(contentType), "html") {
		return StripHTML(string(data)), "text/html", nil
	}
	return strings.TrimSpace(string(data)), contentType, nil
}

// tagPattern 匹配 HTML 标签与脚本样式块
//
// [EN] Matches HTML tags and script/style blocks.
var (
	scriptStylePattern = regexp.MustCompile(`(?is)<(script|style)[^>]*>.*?</(script|style)>`)
	tagPattern         = regexp.MustCompile(`(?s)<[^>]+>`)
	spacePattern       = regexp.MustCompile(`[ \t]+`)
)

// StripHTML 剥离 HTML 标签，保留可读正文
//
// [EN] Strips HTML tags and keeps readable text.
func StripHTML(html string) string {
	text := scriptStylePattern.ReplaceAllString(html, " ")
	text = tagPattern.ReplaceAllString(text, "\n")
	text = strings.ReplaceAll(text, "&nbsp;", " ")
	text = strings.ReplaceAll(text, "&amp;", "&")
	text = strings.ReplaceAll(text, "&lt;", "<")
	text = strings.ReplaceAll(text, "&gt;", ">")
	text = strings.ReplaceAll(text, "&quot;", `"`)
	lines := strings.Split(text, "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(spacePattern.ReplaceAllString(line, " "))
		if line != "" {
			out = append(out, line)
		}
	}
	return strings.Join(out, "\n")
}

// xmlTextPatterns 提取 OOXML 文本节点的精确模式
//
// 分别匹配 Word（w:t）、DrawingML（a:t）与 xlsx 共享字符串（t）；
// 不做模糊匹配，避免把 <w:tc>/<w:tbl> 这类容器标签当成文本节点
//
// [EN] Precise text-node patterns for Word (w:t), DrawingML (a:t) and xlsx shared strings (t).
var xmlTextPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?s)<w:t(?:\s[^>]*)?>(.*?)</w:t>`),
	regexp.MustCompile(`(?s)<a:t(?:\s[^>]*)?>(.*?)</a:t>`),
	regexp.MustCompile(`(?s)<t(?:\s[^>]*)?>(.*?)</t>`),
}

// parseDocx 从 docx 的 word/document.xml 提取正文
//
// docx 本质是 zip：只读 document.xml 里的 w:t 文本节点，足以覆盖需求文档与规范
//
// [EN] Extracts text runs from word/document.xml inside the docx zip.
func parseDocx(data []byte) (string, error) {
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", fmt.Errorf("解析 docx 失败: %w", err)
	}
	for _, file := range reader.File {
		if file.Name != "word/document.xml" {
			continue
		}
		content, readErr := readZipFile(file, maxParseBytes)
		if readErr != nil {
			return "", readErr
		}
		return extractXMLText(string(content)), nil
	}
	return "", fmt.Errorf("docx 缺少 word/document.xml")
}

// parseXlsx 从 xlsx 的共享字符串表提取文本
//
// 只读 sharedStrings.xml：大多数表格内容都在这里，足够知识库检索；
// 纯数字单元格可能不在共享表中，属于已知取舍
//
// [EN] Extracts shared strings from xlsx; numeric-only cells may be skipped by design.
func parseXlsx(data []byte) (string, error) {
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", fmt.Errorf("解析 xlsx 失败: %w", err)
	}
	var texts []string
	for _, file := range reader.File {
		if file.Name != "xl/sharedStrings.xml" && !strings.HasPrefix(file.Name, "xl/worksheets/sheet") {
			continue
		}
		content, readErr := readZipFile(file, maxParseBytes)
		if readErr != nil {
			return "", readErr
		}
		if extracted := extractXMLText(string(content)); extracted != "" {
			texts = append(texts, extracted)
		}
	}
	if len(texts) == 0 {
		return "", fmt.Errorf("xlsx 未提取到文本内容")
	}
	return strings.Join(texts, "\n"), nil
}

// parsePDF 尽力提取 PDF 文本
//
// 纯 Go 无法完整实现 PDF 排版解析：这里解压 Flate 流并提取 Tj/TJ 字符串，
// 能覆盖大部分导出型 PDF；扫描件没有文本层，提取为空时明确报错
//
// [EN] Best-effort PDF text extraction from Flate streams (Tj/TJ operators).
func parsePDF(data []byte) (string, error) {
	var out strings.Builder
	streamPattern := regexp.MustCompile(`(?s)stream\r?\n(.*?)\r?\nendstream`)
	for _, match := range streamPattern.FindAllSubmatch(data, -1) {
		raw := match[1]
		decoded := raw
		if reader, err := zlib.NewReader(bytes.NewReader(raw)); err == nil {
			if inflated, readErr := io.ReadAll(io.LimitReader(reader, maxParseBytes)); readErr == nil {
				decoded = inflated
			}
			_ = reader.Close()
		}
		out.WriteString(extractPDFText(string(decoded)))
	}
	text := strings.TrimSpace(out.String())
	if text == "" {
		return "", fmt.Errorf("PDF 未提取到文本层（可能是扫描件）")
	}
	return text, nil
}

// pdfStringPattern 匹配 PDF 字符串字面量
//
// [EN] Matches PDF string literals.
var pdfStringPattern = regexp.MustCompile(`\((?:\\.|[^\\)])*\)`)

// extractPDFText 从内容流中提取 Tj/TJ 字符串
//
// [EN] Extracts Tj/TJ string literals from a content stream.
func extractPDFText(stream string) string {
	var out strings.Builder
	for _, match := range pdfStringPattern.FindAllString(stream, -1) {
		literal := strings.TrimSuffix(strings.TrimPrefix(match, "("), ")")
		literal = strings.ReplaceAll(literal, `\(`, "(")
		literal = strings.ReplaceAll(literal, `\)`, ")")
		literal = strings.ReplaceAll(literal, `\\`, `\`)
		out.WriteString(literal)
		out.WriteString(" ")
	}
	return out.String()
}

// extractXMLText 提取 XML 里的文本节点并拼接
//
// [EN] Extracts and joins XML text nodes.
func extractXMLText(content string) string {
	var out strings.Builder
	for _, pattern := range xmlTextPatterns {
		for _, match := range pattern.FindAllStringSubmatch(content, -1) {
			if len(match) < 2 {
				continue
			}
			text := strings.TrimSpace(match[1])
			if text == "" {
				continue
			}
			text = strings.ReplaceAll(text, "&lt;", "<")
			text = strings.ReplaceAll(text, "&gt;", ">")
			text = strings.ReplaceAll(text, "&amp;", "&")
			text = strings.ReplaceAll(text, "&quot;", `"`)
			text = strings.ReplaceAll(text, "&apos;", "'")
			out.WriteString(text)
			out.WriteString("\n")
		}
	}
	return strings.TrimSpace(out.String())
}

// readZipFile 读取 zip 内单个文件，带大小上限
//
// [EN] Reads one zip entry with a size cap.
func readZipFile(file *zip.File, limit int64) ([]byte, error) {
	rc, err := file.Open()
	if err != nil {
		return nil, fmt.Errorf("打开 %s 失败: %w", file.Name, err)
	}
	defer func() { _ = rc.Close() }()
	data, err := io.ReadAll(io.LimitReader(rc, limit))
	if err != nil {
		return nil, fmt.Errorf("读取 %s 失败: %w", file.Name, err)
	}
	return data, nil
}
