/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 02:10:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 02:10:00
 * @FilePath: \go-stress\internal\config\resources.go
 * @Description: 页面内嵌资源下载：像浏览器一样拉取 HTML 里的图片、样式与脚本
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"fmt"
	"regexp"
)

// EmbeddedResourcesConfig 页面请求成功后按浏览器的方式并发拉取页面引用的资源
//
// 对应 JMeter 的 Retrieve All Embedded Resources、Gatling 的 inferHtmlResources：
// 只压 HTML 文档会严重低估真实用户打开页面时的请求数与带宽。
// 每个资源单独记一条请求，报告里归在「接口名 [resources]」下
//
// [EN] Fetches the images, styles and scripts an HTML page references, the way a browser does.
type EmbeddedResourcesConfig struct {
	// Concurrency 同时下载的资源数，默认 6（浏览器对同一主机的连接上限）| [EN] parallel downloads, defaults to 6
	Concurrency int `json:"concurrency,omitempty" yaml:"concurrency,omitempty"`
	// Max 每个页面最多拉几个资源，默认 100 | [EN] cap per page, defaults to 100
	Max int `json:"max,omitempty" yaml:"max,omitempty"`
	// AllHosts 为 true 时也拉第三方域名（CDN、统计脚本）；默认只拉与页面同主机的 | [EN] also fetch other hosts
	AllHosts bool `json:"all_hosts,omitempty" yaml:"all_hosts,omitempty"`
	// Include 只拉绝对地址匹配该正则的资源 | [EN] regex the absolute URL must match
	Include string `json:"include,omitempty" yaml:"include,omitempty"`
	// Exclude 绝对地址匹配该正则的资源不拉 | [EN] regex that excludes a URL
	Exclude string `json:"exclude,omitempty" yaml:"exclude,omitempty"`
}

const (
	resourcesDefaultConcurrency = 6
	resourcesDefaultMax         = 100
)

// ApplyResources 校验各接口的内嵌资源配置并补齐默认值
func (c *Config) ApplyResources() error {
	for i := range c.APIs {
		api := &c.APIs[i]
		r := api.EmbeddedResources
		if r == nil {
			continue
		}
		if r.Concurrency < 0 || r.Max < 0 {
			return fmt.Errorf("接口 %s 的 embedded_resources.concurrency / max 不能为负", api.Name)
		}
		if r.Concurrency == 0 {
			r.Concurrency = resourcesDefaultConcurrency
		}
		if r.Max == 0 {
			r.Max = resourcesDefaultMax
		}
		for field, expr := range map[string]string{"include": r.Include, "exclude": r.Exclude} {
			if expr == "" {
				continue
			}
			if _, err := regexp.Compile(expr); err != nil {
				return fmt.Errorf("接口 %s 的 embedded_resources.%s 不是合法正则: %w", api.Name, field, err)
			}
		}
	}
	return nil
}
