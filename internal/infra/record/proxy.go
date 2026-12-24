/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 19:30:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 19:30:00
 * @FilePath: \go-stress\recorder\proxy.go
 * @Description: 流量录制代理：浏览器走该代理访问被测系统，命中的接口被记录下来
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package recorder

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/kamalyes/go-logger"
	consolepb "github.com/kamalyes/go-stress/apis/console"
	"github.com/kamalyes/go-stress/pkg/pbmo"
)

const (
	// DefaultPort 录制代理默认端口
	DefaultPort = 8899
	// DefaultBind 默认只监听回环：录制代理能解密 HTTPS，暴露到公网等于开放中间人
	DefaultBind = "127.0.0.1"

	// maxRecordBody 单个请求/响应体最多记录 1MB，与 HAR 分析侧的解析上限对齐
	maxRecordBody = 1 << 20
	// maxEntries 内存里最多保留的录制条数，超出后丢弃最早的
	maxEntries = 500

	// CertHost 挂上代理后访问该域名即可直接下载根证书，
	// 对齐 chls.pro/ssl（Charles）、mitm.it（mitmproxy）的体验
	CertHost = "root.ca"
)

// hopHeaders 逐跳头，转发时不能照抄
var hopHeaders = map[string]bool{
	"connection":          true,
	"proxy-connection":    true,
	"keep-alive":          true,
	"proxy-authenticate":  true,
	"proxy-authorization": true,
	"te":                  true,
	"trailer":             true,
	"transfer-encoding":   true,
	"upgrade":             true,
}

// staticExtensions 静态资源后缀，命中则只转发不记录
var staticExtensions = map[string]bool{
	".js": true, ".mjs": true, ".css": true, ".map": true,
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true, ".svg": true, ".ico": true,
	".ttf": true, ".woff": true, ".woff2": true, ".eot": true,
	".mp4": true, ".webm": true, ".mp3": true, ".wav": true,
}

// staticContentTypes 响应类型前缀，命中则只转发不记录
var staticContentTypes = []string{
	"image/", "font/", "audio/", "video/",
	"text/css", "text/html", "text/javascript",
	"application/javascript", "application/x-javascript",
	"application/font", "application/wasm",
}

// Entry 一条录制记录
type Entry struct {
	// Seq 全局递增序号：详情/删除按它定位，条目被截断或删除后仍保持稳定
	Seq             int               `json:"seq"`
	Time            time.Time         `json:"time"`
	Method          string            `json:"method"`
	URL             string            `json:"url"`
	Status          int               `json:"status"`
	MimeType        string            `json:"mime_type"`
	RequestHeaders  map[string]string `json:"request_headers"`
	RequestBody     string            `json:"request_body"`
	ResponseHeaders map[string]string `json:"response_headers"`
	ResponseBody    string            `json:"response_body"`
	// ResponseEncoding 响应体为二进制时取 base64（文本为空，分析侧按编码解码）
	ResponseEncoding string `json:"response_encoding,omitempty"`
}

// EntryView 列表展示用的精简记录（不带报文）
type EntryView struct {
	Seq    int       `json:"seq"`
	Time   time.Time `json:"time"`
	Method string    `json:"method"`
	URL    string    `json:"url"`
	Status int       `json:"status"`
}

// Status 录制状态
type Status struct {
	Enabled  bool        `json:"enabled"`
	Addr     string      `json:"addr"`
	Entries  int         `json:"entries"`
	CertPath string      `json:"cert_path"`
	Recent   []EntryView `json:"recent"`
}

// Options 代理配置
type Options struct {
	Bind      string
	Port      int
	CADir     string
	Logger    logger.ILogger
	Transport http.RoundTripper // 测试注入；为空时用独立 Transport，避免走环境代理
}

// Proxy 录制代理
type Proxy struct {
	opts      Options
	ca        *CA
	server    *http.Server
	transport http.RoundTripper
	addr      string

	mu      sync.RWMutex
	enabled bool
	entries []Entry
	// seq 全局递增的录制序号，Clear 后从 1 重新开始
	seq int
}

// New 创建录制代理（此时还未监听端口）
func New(opts Options) (*Proxy, error) {
	if opts.Logger == nil {
		opts.Logger = logger.NewEmptyLogger()
	}
	if opts.Bind == "" {
		opts.Bind = DefaultBind
	}
	if opts.Port == 0 {
		opts.Port = DefaultPort
	}

	ca, err := LoadOrCreateCA(opts.CADir)
	if err != nil {
		return nil, err
	}

	p := &Proxy{
		opts:      opts,
		ca:        ca,
		transport: opts.Transport,
		addr:      net.JoinHostPort(opts.Bind, fmt.Sprintf("%d", opts.Port)),
	}
	if p.transport == nil {
		p.transport = &http.Transport{
			// 显式禁用环境代理：否则代理会把请求再交给别的代理，绕成环路
			Proxy:                 nil,
			MaxIdleConns:          100,
			IdleConnTimeout:       90 * time.Second,
			TLSHandshakeTimeout:   10 * time.Second,
			ExpectContinueTimeout: time.Second,
		}
	}

	p.server = &http.Server{
		Addr:              p.addr,
		Handler:           p,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	return p, nil
}

// Start 开始监听代理端口
func (p *Proxy) Start() error {
	if p == nil {
		return fmt.Errorf("录制代理未初始化")
	}
	ln, err := net.Listen("tcp", p.addr)
	if err != nil {
		return fmt.Errorf("录制代理监听 %s 失败: %w", p.addr, err)
	}
	p.addr = ln.Addr().String()
	go func() {
		if err := p.server.Serve(ln); err != nil && err != http.ErrServerClosed {
			p.opts.Logger.ErrorKV("录制代理异常退出", "error", err)
		}
	}()
	p.opts.Logger.InfoKV("🎥 录制代理已启动",
		"addr", p.addr,
		"ca", p.ca.CertPath())
	return nil
}

// Stop 关闭代理
func (p *Proxy) Stop(ctx context.Context) error {
	if p == nil || p.server == nil {
		return nil
	}
	return p.server.Shutdown(ctx)
}

// Addr 代理监听地址
func (p *Proxy) Addr() string {
	if p == nil {
		return ""
	}
	return p.addr
}

// CertPath 根证书落盘路径
func (p *Proxy) CertPath() string {
	if p == nil {
		return ""
	}
	return p.ca.CertPath()
}

// CertPEM 根证书 PEM
func (p *Proxy) CertPEM() []byte {
	if p == nil {
		return nil
	}
	return p.ca.CertPEM()
}

// SetEnabled 开关录制（关闭时仍然代理，只是不记录）
func (p *Proxy) SetEnabled(enabled bool) {
	if p == nil {
		return
	}
	p.mu.Lock()
	p.enabled = enabled
	p.mu.Unlock()
}

// Clear 清空已录制的条目
func (p *Proxy) Clear() {
	if p == nil {
		return
	}
	p.mu.Lock()
	p.entries = nil
	p.seq = 0
	p.mu.Unlock()
}

// Status 返回当前录制状态与最近条目
func (p *Proxy) Status(recent int) Status {
	if p == nil {
		return Status{}
	}

	p.mu.RLock()
	defer p.mu.RUnlock()

	if recent <= 0 || recent > len(p.entries) {
		recent = len(p.entries)
	}
	start := len(p.entries) - recent
	views := make([]EntryView, 0, recent)
	for _, entry := range p.entries[start:] {
		views = append(views, EntryView{Seq: entry.Seq, Time: entry.Time, Method: entry.Method, URL: entry.URL, Status: entry.Status})
	}

	return Status{
		Enabled:  p.enabled,
		Addr:     p.addr,
		Entries:  len(p.entries),
		CertPath: p.ca.CertPath(),
		Recent:   views,
	}
}

// ServeHTTP 代理入口：CONNECT 走中间人解密，其余按普通 HTTP 转发
func (p *Proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodConnect {
		p.handleConnect(w, r)
		return
	}
	p.forward(w, r, "")
}

// handleConnect 处理 HTTPS：与浏览器完成握手后解密出其中的 HTTP 请求
func (p *Proxy) handleConnect(w http.ResponseWriter, r *http.Request) {
	host := r.Host
	hijacker, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "当前连接不支持劫持", http.StatusInternalServerError)
		return
	}

	clientConn, _, err := hijacker.Hijack()
	if err != nil {
		return
	}
	defer clientConn.Close()

	if _, err := clientConn.Write([]byte("HTTP/1.1 200 Connection Established\r\n\r\n")); err != nil {
		return
	}

	tlsConfig, err := p.ca.TLSConfig(host)
	if err != nil {
		p.opts.Logger.WarnKV("为站点签发证书失败", "host", host, "error", err)
		return
	}

	tlsConn := tls.Server(clientConn, tlsConfig)
	if err := tlsConn.Handshake(); err != nil {
		p.opts.Logger.DebugKV("HTTPS 握手失败", "host", host, "error", err)
		return
	}

	// 每个 CONNECT 只处理一个请求，响应以 Connection: close 定界：
	// 自己实现 keep-alive 需要正确处理 Content-Length / chunked / 无正文状态码，
	// 出错时会表现成响应截断或串包，录制工具不值得冒这个险
	req, err := http.ReadRequest(bufio.NewReader(tlsConn))
	if err != nil {
		return
	}
	defer req.Body.Close()

	writer := &connResponseWriter{conn: tlsConn, header: make(http.Header)}
	p.forward(writer, req, "https://"+host)
}

// forward 转发请求并在需要时记录
func (p *Proxy) forward(w http.ResponseWriter, r *http.Request, base string) {
	// 证书域名拦截在录制判断之前：取证书的请求不该进录制列表，
	// 且 HTTPS 场景下浏览器还未信任 CA，只有代理能把它应答下来
	if isCertHost(r.Host) {
		p.serveCert(w)
		return
	}

	target := r.URL.String()
	if !r.URL.IsAbs() {
		if base == "" {
			base = "http://" + r.Host
		}
		target = base + r.URL.RequestURI()
	}

	recording := p.recording() && recordableRequest(r, target)

	// 请求体：只有在需要录制且长度可控时才读进内存，其余情况下直接流式转发
	var requestBody []byte
	body := r.Body
	if recording && r.ContentLength >= 0 && r.ContentLength <= maxRecordBody {
		data, err := io.ReadAll(r.Body)
		if err == nil {
			requestBody = data
			body = io.NopCloser(bytes.NewReader(data))
		}
	}

	outReq, err := http.NewRequestWithContext(r.Context(), r.Method, target, body)
	if err != nil {
		http.Error(w, "构造转发请求失败", http.StatusBadGateway)
		return
	}
	outReq.ContentLength = r.ContentLength
	copyHeaders(outReq.Header, r.Header)
	outReq.Header.Del("Proxy-Connection")
	outReq.Header.Del("Accept-Encoding")

	resp, err := p.transport.RoundTrip(outReq)
	if err != nil {
		http.Error(w, "转发请求失败: "+err.Error(), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()

	mimeType := resp.Header.Get("Content-Type")
	record := recording && recordableResponse(mimeType)
	copyHeaders(w.Header(), resp.Header)

	if !record {
		w.WriteHeader(resp.StatusCode)
		_, _ = io.Copy(w, resp.Body)
		return
	}

	data, readErr := io.ReadAll(io.LimitReader(resp.Body, maxRecordBody+1))
	if readErr != nil || len(data) > maxRecordBody {
		// 响应过大或读取失败：已读部分照常写出，剩余继续流式转发，不记录
		w.WriteHeader(resp.StatusCode)
		_, _ = w.Write(data)
		_, _ = io.Copy(w, resp.Body)
		return
	}

	// 先记录再回写：客户端收到响应时这条记录已经可查
	p.appendEntry(r, target, resp, requestBody, data, mimeType)
	w.WriteHeader(resp.StatusCode)
	_, _ = w.Write(data)
}

// recording 当前是否在录制
func (p *Proxy) recording() bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.enabled
}

// isCertHost 判断 Host 是否指向证书下载域名（大小写/末尾点号/端口都容忍）
func isCertHost(host string) bool {
	host = strings.ToLower(strings.TrimSpace(host))
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.TrimSuffix(host, ".")
	return host == CertHost || host == "www."+CertHost
}

// serveCert 直接把根证书作为附件下发，浏览器访问 root.ca 即触发下载
func (p *Proxy) serveCert(w http.ResponseWriter) {
	body := p.ca.CertPEM()
	w.Header().Set("Content-Type", "application/x-x509-ca-cert")
	w.Header().Set("Content-Disposition", `attachment; filename="go-stress-record-ca.pem"`)
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

// appendEntry 把一条请求/响应写入内存
func (p *Proxy) appendEntry(r *http.Request, target string, resp *http.Response, requestBody, responseBody []byte, mimeType string) {
	entry := Entry{
		Time:            time.Now(),
		Method:          r.Method,
		URL:             target,
		Status:          resp.StatusCode,
		MimeType:        mimeType,
		RequestHeaders:  flattenHeaders(r.Header),
		ResponseHeaders: flattenHeaders(resp.Header),
	}
	if utf8.Valid(requestBody) {
		entry.RequestBody = string(requestBody)
	}
	if utf8.Valid(responseBody) {
		entry.ResponseBody = string(responseBody)
	} else {
		entry.ResponseBody = base64.StdEncoding.EncodeToString(responseBody)
		entry.ResponseEncoding = "base64"
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	p.seq++
	entry.Seq = p.seq
	p.entries = append(p.entries, entry)
	if len(p.entries) > maxEntries {
		p.entries = p.entries[len(p.entries)-maxEntries:]
	}
}

// EntryAt 按全局序号取一条完整录制记录（含请求/响应报文）
func (p *Proxy) EntryAt(seq int) (Entry, bool) {
	if p == nil {
		return Entry{}, false
	}

	p.mu.RLock()
	defer p.mu.RUnlock()
	for _, entry := range p.entries {
		if entry.Seq == seq {
			return entry, true
		}
	}
	return Entry{}, false
}

// Delete 按全局序号删除一条录制记录；条目不存在时返回 false
func (p *Proxy) Delete(seq int) bool {
	if p == nil {
		return false
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	for i, entry := range p.entries {
		if entry.Seq == seq {
			p.entries = append(p.entries[:i], p.entries[i+1:]...)
			return true
		}
	}
	return false
}

// recordableRequest 判断请求是否值得记录
func recordableRequest(r *http.Request, target string) bool {
	if r.Method == http.MethodOptions {
		return false
	}

	u, err := url.Parse(target)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	// 录制接口自身与静态资源不进列表，避免把控制台自己的流量录进去
	if strings.HasPrefix(u.Path, "/api/v1/record") {
		return false
	}
	return !staticExtensions[strings.ToLower(path.Ext(u.Path))]
}

// recordableResponse 判断响应内容是否值得记录
func recordableResponse(contentType string) bool {
	if contentType == "" {
		return true
	}
	lower := strings.ToLower(contentType)
	for _, prefix := range staticContentTypes {
		if strings.HasPrefix(lower, prefix) {
			return false
		}
	}
	return true
}

// copyHeaders 复制请求/响应头，跳过逐跳头
func copyHeaders(dst, src http.Header) {
	for name, values := range src {
		if hopHeaders[strings.ToLower(name)] {
			continue
		}
		for _, value := range values {
			dst.Add(name, value)
		}
	}
}

// flattenHeaders 转成 HAR 需要的单值 map（同名多值以逗号合并）
func flattenHeaders(headers http.Header) map[string]string {
	out := make(map[string]string, len(headers))
	for name, values := range headers {
		if hopHeaders[strings.ToLower(name)] {
			continue
		}
		out[name] = strings.Join(values, ", ")
	}
	return out
}

// connResponseWriter 把响应直接写到已劫持的连接上
//
// 固定以 Connection: close 结束响应，由连接关闭界定正文边界，因此不需要
// 处理 chunked 编码；代价是每个请求一条连接，录制场景可以接受
type connResponseWriter struct {
	conn   net.Conn
	header http.Header
	status int
	wrote  bool
}

func (w *connResponseWriter) Header() http.Header { return w.header }

func (w *connResponseWriter) WriteHeader(status int) {
	if w.wrote {
		return
	}
	w.wrote = true
	w.status = status

	headers := w.header.Clone()
	headers.Set("Connection", "close")

	if _, err := fmt.Fprintf(w.conn, "HTTP/1.1 %d %s\r\n", status, http.StatusText(status)); err != nil {
		return
	}
	for name, values := range headers {
		for _, value := range values {
			if _, err := fmt.Fprintf(w.conn, "%s: %s\r\n", name, value); err != nil {
				return
			}
		}
	}
	_, _ = io.WriteString(w.conn, "\r\n")
}

func (w *connResponseWriter) Write(data []byte) (int, error) {
	if !w.wrote {
		w.WriteHeader(http.StatusOK)
	}
	return w.conn.Write(data)
}

// ===== 协议转换 =====

// ToPB 列表项转协议
// [EN] Converts a list item to its proto message
func (v *EntryView) ToPB() (*consolepb.RecordEntryView, error) {
	return pbmo.ToPB[EntryView, consolepb.RecordEntryView](v)
}

// EntryViewsToPB 批量列表项转协议
// [EN] Converts list items to proto messages in order
func EntryViewsToPB(views []EntryView) ([]*consolepb.RecordEntryView, error) {
	rows := make([]*EntryView, len(views))
	for i := range views {
		rows[i] = &views[i]
	}
	return pbmo.ToPBs[EntryView, consolepb.RecordEntryView](rows)
}

// ToPB 完整报文转协议
// [EN] Converts a full entry to its proto message
func (e *Entry) ToPB() (*consolepb.RecordEntry, error) {
	return pbmo.ToPB[Entry, consolepb.RecordEntry](e)
}

// ToDetail 完整报文转详情响应
// [EN] Wraps a full entry into the detail response
func (e *Entry) ToDetail() (*consolepb.RecordEntryResponse, error) {
	out, err := e.ToPB()
	if err != nil {
		return nil, err
	}
	return &consolepb.RecordEntryResponse{Entry: out}, nil
}
