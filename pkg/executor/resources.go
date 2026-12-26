/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-12-26 02:10:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-12-26 02:10:00
 * @FilePath: \go-stress\executor\resources.go
 * @Description: 页面内嵌资源发现与并发下载
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package executor

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/pkg/cssselect"
	"golang.org/x/net/html"
)

// ResourceAPISuffix 内嵌资源在报告里归属的接口名后缀
const ResourceAPISuffix = " [resources]"

// resourceRefs 浏览器打开页面时会自动下载的引用：元素名 → 承载地址的属性
//
// link 只认样式、图标与预加载，canonical、alternate 等关系浏览器不会下载
var resourceRefs = map[string][]string{
	"img": {"src"}, "script": {"src"}, "iframe": {"src"}, "frame": {"src"},
	"embed": {"src"}, "object": {"data"}, "source": {"src"}, "audio": {"src"},
	"video": {"src", "poster"}, "track": {"src"}, "body": {"background"},
}

// resourceLinkRels 会被下载的 link rel 取值
var resourceLinkRels = map[string]bool{
	"stylesheet": true, "icon": true, "apple-touch-icon": true, "preload": true, "modulepreload": true,
}

// resourcePatterns 正则按原文缓存：每个页面响应都要过滤，不能每次重新编译
var resourcePatterns sync.Map

func resourcePattern(expr string) *regexp.Regexp {
	if expr == "" {
		return nil
	}
	if v, ok := resourcePatterns.Load(expr); ok {
		return v.(*regexp.Regexp)
	}
	re := regexp.MustCompile(expr) // 加载配置时已校验
	resourcePatterns.Store(expr, re)
	return re
}

// isHTMLResponse 只有 HTML 文档才有内嵌资源；没写 Content-Type 时按正文开头判断
func isHTMLResponse(resp *Response) bool {
	for k, v := range resp.Headers {
		if strings.EqualFold(k, "Content-Type") {
			return strings.Contains(strings.ToLower(v), "html")
		}
	}
	return bytes.HasPrefix(bytes.TrimSpace(resp.Body), []byte("<"))
}

// discoverResources 从页面里找出要下载的资源绝对地址，按出现顺序去重
func discoverResources(body []byte, pageURL string, cfg *config.EmbeddedResourcesConfig) []string {
	base, err := url.Parse(pageURL)
	if err != nil {
		return nil
	}
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return nil
	}
	include, exclude := resourcePattern(cfg.Include), resourcePattern(cfg.Exclude)
	var refs []string
	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			switch n.Data {
			case "base":
				// <base href> 改变后续相对地址的基准，只认第一个
				if href, ok := cssselect.Attr(n, "href"); ok && refs == nil {
					if u, err := base.Parse(strings.TrimSpace(href)); err == nil {
						base = u
					}
				}
			case "link":
				if rel, _ := cssselect.Attr(n, "rel"); linkDownloads(rel) {
					if href, ok := cssselect.Attr(n, "href"); ok {
						refs = append(refs, href)
					}
				}
			case "input":
				if t, _ := cssselect.Attr(n, "type"); strings.EqualFold(t, "image") {
					if src, ok := cssselect.Attr(n, "src"); ok {
						refs = append(refs, src)
					}
				}
			default:
				for _, attr := range resourceRefs[n.Data] {
					if v, ok := cssselect.Attr(n, attr); ok {
						refs = append(refs, v)
					}
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)

	seen := make(map[string]bool, len(refs))
	out := make([]string, 0, len(refs))
	for _, ref := range refs {
		ref = strings.TrimSpace(ref)
		if ref == "" || strings.HasPrefix(ref, "#") {
			continue
		}
		u, err := base.Parse(ref)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
			continue // data:、javascript:、blob: 等不走网络
		}
		u.Fragment = ""
		abs := u.String()
		if seen[abs] || abs == pageURL {
			continue
		}
		if !cfg.AllHosts && !strings.EqualFold(u.Host, base.Host) {
			continue
		}
		if include != nil && !include.MatchString(abs) {
			continue
		}
		if exclude != nil && exclude.MatchString(abs) {
			continue
		}
		seen[abs] = true
		out = append(out, abs)
		if len(out) >= cfg.Max {
			break
		}
	}
	return out
}

func linkDownloads(rel string) bool {
	for _, r := range strings.Fields(strings.ToLower(rel)) {
		if resourceLinkRels[r] {
			return true
		}
	}
	return false
}

// fetchResources 并发下载页面的内嵌资源，每个资源记一条请求
//
// 下载期间这个虚拟用户不发下一个请求，与浏览器「页面加载完才算打开」一致；
// 结果等全部下载完再按顺序记录，收集器与本轮事务状态都只在 Worker 自己的协程里写
func (w *Worker) fetchResources(ctx context.Context, apiName string, cfg *config.EmbeddedResourcesConfig,
	page *Request, resp *Response, groupID uint64) {
	if !isHTMLResponse(resp) {
		return
	}
	pageURL := resp.RequestURL
	if pageURL == "" {
		pageURL = page.URL
	}
	urls := discoverResources(resp.Body, pageURL, cfg)
	if len(urls) == 0 {
		return
	}

	results := make([]*RequestResult, len(urls))
	sem := make(chan struct{}, cfg.Concurrency)
	var wg sync.WaitGroup
	for i, u := range urls {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int, u string) {
			defer func() { <-sem; wg.Done() }()
			req := &Request{URL: u, Method: "GET", Headers: resourceHeaders(page.Headers, pageURL)}
			name := apiName + ResourceAPISuffix
			// 浏览器缓存：新鲜就不发，过期就带校验值去问
			cached, fresh := w.cache.lookup(req, false, time.Now())
			if fresh {
				w.cache.ledger.counters(name).hits.Add(1)
				return
			}
			conditional := cached != nil && addConditional(req, cached)
			r, err := w.handler(ctx, req)
			if err != nil && ctx.Err() != nil &&
				(errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)) {
				return // 轮次结束时在途的下载不记失败，与主请求同一口径
			}
			if w.cache != nil && err == nil && r != nil {
				w.cache.recordResponse(name, conditional)
				switch {
				case r.StatusCode == http.StatusNotModified && conditional:
					w.cache.revalidate(cached, r, time.Now())
					w.cache.ledger.counters(name).notModified.Add(1)
				case r.StatusCode == http.StatusOK:
					w.cache.store(req, r, false, time.Now())
				}
			}
			res := BuildRequestResult(r, err)
			if err == nil && r != nil && r.StatusCode >= 400 {
				res.Success = false
				res.Error = fmt.Errorf("资源 HTTP %d", r.StatusCode)
			}
			res.APIName = name
			res.GroupID = groupID
			results[i] = res
		}(i, u)
	}
	wg.Wait()
	for _, res := range results {
		if res != nil {
			w.collect(res)
		}
	}
}

// resourceHeaders 资源请求沿用页面请求的头（Cookie、鉴权、UA），带上 Referer
//
// 去掉只属于页面本身的：请求体相关的头，以及缓存验证页面时加的条件头（那是页面的校验值，不是资源的）
func resourceHeaders(page map[string]string, pageURL string) map[string]string {
	out := make(map[string]string, len(page)+2)
	for k, v := range page {
		switch strings.ToLower(k) {
		case "content-type", "content-length", "accept",
			"if-none-match", "if-modified-since", "if-match", "if-unmodified-since", "if-range", "range":
			continue
		}
		out[k] = v
	}
	out["Referer"] = pageURL
	out["Accept"] = "*/*"
	return out
}
