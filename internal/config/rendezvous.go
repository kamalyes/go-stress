/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-12-26 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-12-26 00:00:00
 * @FilePath: \go-stress\config\rendezvous.go
 * @Description: 集合点：一批虚拟用户在某个接口前攒齐再同一瞬间放行，口径同 LoadRunner 的 Rendezvous 与 JMeter 的 Synchronizing Timer
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"fmt"
	"time"

	"github.com/kamalyes/go-stress/pkg/statistics"
)

// RendezvousConfig 接口前的集合点
//
// 每到齐 Size 个虚拟用户放行一批；等了 Timeout 还没到齐，已到的先放行，不让整轮卡死
// 分布式下每个节点按并发份额各自集合，Size 跟着同比例分到各节点
//
// [EN] Rendezvous before an API: release a batch once Size VUs arrive, or after Timeout.
type RendezvousConfig struct {
	// Size 每批集合的虚拟用户数 | [EN] VUs per batch
	Size int `json:"size" yaml:"size"`
	// Timeout 一批最多等多久，默认 10s | [EN] max wait for a batch, defaults to 10s
	Timeout time.Duration `json:"timeout,omitempty" yaml:"timeout,omitempty"`
}

// rendezvousDefaultTimeout 不写超时的默认值：按请求数压测时最后一批凑不满，没有超时会一直等下去
const rendezvousDefaultTimeout = 10 * time.Second

// ApplyRendezvous 校验各接口的集合点并补齐默认超时
//
// 集合点靠并发齐发制造尖峰，与定速（target_qps / stages）互斥；
// 每批人数不能超过所在场景（或整轮）的并发，否则每批都只能等到超时
func (c *Config) ApplyRendezvous() error {
	lane := c.apiLanes()
	for i := range c.APIs {
		api := &c.APIs[i]
		r := api.Rendezvous
		if r == nil {
			continue
		}
		if r.Size <= 0 {
			return fmt.Errorf("接口 %s 的集合点人数必须大于 0", api.Name)
		}
		if r.Timeout < 0 {
			return fmt.Errorf("接口 %s 的集合点超时不能为负", api.Name)
		}
		if r.Timeout == 0 {
			r.Timeout = rendezvousDefaultTimeout
		}
		l := lane(api.Name)
		if l.paced {
			return fmt.Errorf("接口 %s 配了集合点：集合点靠并发齐发制造尖峰，不能与定速（target_qps / stages）同时使用", api.Name)
		}
		if l.concurrency > 0 && uint64(r.Size) > l.concurrency {
			return fmt.Errorf("接口 %s 的集合点人数 %d 超过并发 %d：凑不齐人，每批都只能等到超时", api.Name, r.Size, l.concurrency)
		}
	}
	return nil
}

// apiLane 接口所在发压通道的并发与是否定速
type apiLane struct {
	concurrency uint64
	paced       bool
}

// apiLanes 按接口名查所在通道：属于某个场景时取场景的，否则取整轮的
func (c *Config) apiLanes() func(name string) apiLane {
	global := apiLane{concurrency: c.Concurrency}
	if c.Advanced != nil {
		global.paced = c.Advanced.TargetQPS > 0 || len(c.Advanced.Stages) > 0
	}
	byAPI := make(map[string]apiLane)
	for _, s := range c.Scenarios {
		l := apiLane{concurrency: s.Concurrency, paced: s.TargetQPS > 0 || len(s.Stages) > 0}
		for _, name := range s.APIs {
			byAPI[name] = l
		}
	}
	return func(name string) apiLane {
		if l, ok := byAPI[name]; ok {
			return l
		}
		return global
	}
}

// RendezvousSizes 给各节点累加来的集合点记账填上配置的每批人数（人数不随上报传输）
func (c *Config) RendezvousSizes(sums []statistics.RendezvousSums) []statistics.RendezvousSums {
	size := make(map[string]int, len(c.APIs))
	for _, api := range c.APIs {
		if api.Rendezvous != nil {
			size[api.Name] = api.Rendezvous.Size
		}
	}
	out := make([]statistics.RendezvousSums, len(sums))
	for i, s := range sums {
		s.Size = size[s.API]
		out[i] = s
	}
	return out
}
