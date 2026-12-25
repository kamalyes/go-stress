/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-12-26 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-12-26 00:00:00
 * @FilePath: \go-stress\pkg\statistics\network_info_test.go
 * @Description: 交付文档里的网络环境一行
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package statistics

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestNetworkLine 限速、时延与出口 IP 各自出现；都没配时为空
func TestNetworkLine(t *testing.T) {
	_, cn := stringsFor(ReportLangZhCN)
	_, en := stringsFor(ReportLangEn)
	_, tw := stringsFor(ReportLangZhTW)

	n := &NetworkInfo{Profile: "3g", DownloadKbps: 1600, UploadKbps: 768, LatencyMs: 300, SourceIPs: 2}
	assert.Equal(t, "3G · 每条连接下行 1.6 Mbps / 上行 768 kbps，往返另加 300ms；延迟含模拟部分，不只是服务端耗时；配置出口 IP 2 个，按连接轮流", networkLine(cn, n))
	assert.Contains(t, networkLine(en, n), "down 1.6 Mbps / up 768 kbps per connection")
	assert.Contains(t, networkLine(tw, n), "按連線輪流")

	assert.Equal(t, "每条连接下行 不限 / 上行 不限，往返另加 50ms；延迟含模拟部分，不只是服务端耗时", networkLine(cn, &NetworkInfo{LatencyMs: 50}))
	assert.Equal(t, "配置出口 IP 3 个，按连接轮流", networkLine(cn, &NetworkInfo{SourceIPs: 3}))
	assert.Empty(t, networkLine(cn, nil))
}
