/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-01-09 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-01-09 11:15:00
 * @FilePath: \go-stress\statistics\report_html.go
 * @Description: 简化的HTML报告模板
 *
 * Copyright (c) 2025 by kamalyes, All Rights Reserved.
 */
package statistics

const reportHTML = `<!DOCTYPE html>
<html lang="zh-CN">
<head>
    <meta charset="UTF-8">
    <meta name="viewport" content="width=device-width, initial-scale=1.0">
    <title>Go-Stress {{if .IsRealtime}}实时{{end}}性能测试报告</title>
    <script>
        // 与控制台共用同一份外观配置：明暗、主色与全局字号保持一致
        ;(function () {
            var PRESETS = {
                ink: '#1E293B', blue: '#2389FF', cyan: '#0891B2', teal: '#0D9488', green: '#16A34A',
                violet: '#7C3AED', magenta: '#DB2777', indigo: '#4F46E5', slate: '#475569'
            }

            var TOKENS = {
                '#1E293B': { light: ['#1E293B', '#F8FAFC'], dark: ['#E2E8F0', '#0B1220'] },
                '#2389FF': { light: ['#2389FF', '#FFFFFF'], dark: ['#5AA9FF', '#06131F'] },
                '#0891B2': { light: ['#0891B2', '#FFFFFF'], dark: ['#38BDF8', '#04141A'] },
                '#0D9488': { light: ['#0D9488', '#FFFFFF'], dark: ['#2DD4BF', '#04140F'] },
                '#16A34A': { light: ['#16A34A', '#FFFFFF'], dark: ['#4ADE80', '#04140A'] },
                '#7C3AED': { light: ['#7C3AED', '#FFFFFF'], dark: ['#A78BFA', '#120A24'] },
                '#DB2777': { light: ['#DB2777', '#FFFFFF'], dark: ['#F472B6', '#1F0713'] },
                '#4F46E5': { light: ['#4F46E5', '#FFFFFF'], dark: ['#818CF8', '#0B0A1F'] },
                '#475569': { light: ['#475569', '#FFFFFF'], dark: ['#94A3B8', '#0B1220'] }
            }

            function hexToHsl(hex) {
                var v = String(hex || '').replace('#', '')
                if (v.length === 3) v = v[0] + v[0] + v[1] + v[1] + v[2] + v[2]
                var r = parseInt(v.slice(0, 2), 16) / 255
                var g = parseInt(v.slice(2, 4), 16) / 255
                var b = parseInt(v.slice(4, 6), 16) / 255
                var max = Math.max(r, g, b), min = Math.min(r, g, b)
                var d = max - min, l = (max + min) / 2
                if (!d) return { h: 0, s: 0, l: l }
                var s = d / (1 - Math.abs(2 * l - 1)), h
                if (max === r) h = ((g - b) / d) % 6
                else if (max === g) h = (b - r) / d + 2
                else h = (r - g) / d + 4
                return { h: (h * 60 + 360) % 360, s: s, l: l }
            }

            function hslToHex(h, s, l) {
                var c = (1 - Math.abs(2 * l - 1)) * s
                var x = c * (1 - Math.abs(((h / 60) % 2) - 1))
                var m = l - c / 2, rgb
                if (h < 60) rgb = [c, x, 0]
                else if (h < 120) rgb = [x, c, 0]
                else if (h < 180) rgb = [0, c, x]
                else if (h < 240) rgb = [0, x, c]
                else if (h < 300) rgb = [x, 0, c]
                else rgb = [c, 0, x]
                return '#' + rgb.map(function (channel) {
                    var part = Math.round((channel + m) * 255).toString(16)
                    return part.length < 2 ? '0' + part : part
                }).join('').toUpperCase()
            }

            function luminance(hex) {
                var v = String(hex || '').replace('#', '')
                var channels = [0, 2, 4].map(function (offset) {
                    var channel = parseInt(v.slice(offset, offset + 2), 16) / 255
                    return channel <= 0.03928 ? channel / 12.92 : Math.pow((channel + 0.055) / 1.055, 2.4)
                })
                return 0.2126 * channels[0] + 0.7152 * channels[1] + 0.0722 * channels[2]
            }

            function derivePrimary(hex, dark) {
                var base = hexToHsl(hex)
                if (base.s <= 0.16) {
                    return dark
                        ? { primary: '#E2E8F0', foreground: '#0B1220' }
                        : { primary: '#1E293B', foreground: '#F8FAFC' }
                }
                var lightness = dark
                    ? Math.min(0.8, Math.max(0.6, base.l))
                    : Math.min(0.62, Math.max(0.34, base.l))
                var primary = hslToHex(base.h, base.s, lightness)
                var foreground = luminance(primary) > 0.42
                    ? hslToHex(base.h, Math.min(base.s, 0.4), 0.12)
                    : '#FFFFFF'
                return { primary: primary, foreground: foreground }
            }

            function loadSaved() {
                try {
                    return JSON.parse(localStorage.getItem('go-stress.appearance') || '{}')
                } catch (error) {
                    return {}
                }
            }

            window.__applyReportAppearance = function () {
                var saved = loadSaved()
                var mode = saved.mode || 'system'
                var dark = mode === 'dark' || (mode === 'system' && matchMedia('(prefers-color-scheme: dark)').matches)
                var hex = saved.primaryColor || PRESETS[saved.primary] || '#1E293B'
                var preset = TOKENS[hex]
            var tokens = preset
                ? { primary: preset[dark ? 'dark' : 'light'][0], foreground: preset[dark ? 'dark' : 'light'][1] }
                : derivePrimary(hex, dark)
                var root = document.documentElement

                root.classList.toggle('dark', dark)
                root.style.colorScheme = dark ? 'dark' : 'light'
                root.style.fontSize = (saved.fontSizePx || 15) + 'px'
                root.style.setProperty('--primary', tokens.primary)
                root.style.setProperty('--primary-foreground', tokens.foreground)
                root.style.setProperty('--ring', 'color-mix(in oklab, ' + tokens.primary + ' 32%, transparent)')
                root.style.setProperty('--primary-soft', 'color-mix(in oklab, ' + tokens.primary + ' 9%, var(--background))')
                root.dataset.primary = hex
            }

            window.__applyReportAppearance()
        })()

        function toggleReportTheme() {
            var saved = {}
            try {
                saved = JSON.parse(localStorage.getItem('go-stress.appearance') || '{}')
            } catch (error) {}
            saved.mode = document.documentElement.classList.contains('dark') ? 'light' : 'dark'
            try {
                localStorage.setItem('go-stress.appearance', JSON.stringify(saved))
            } catch (error) {}
            window.__applyReportAppearance()
            if (window.reinitCharts) window.reinitCharts()
        }
    </script>
    <script src="https://cdn.jsdelivr.net/npm/echarts@5.4.3/dist/echarts.min.js"></script>
    <link rel="stylesheet" href="report.css">
</head>
<body>
    <div class="container">
        <header class="header">
            <div class="brand">
                <span class="brand-mark">GS</span>
                <div class="brand-text">
                    <h1>Go-Stress {{if .IsRealtime}}实时{{end}}性能测试报告</h1>
                    <p class="header-sub">{{if .IsRealtime}}实时监控 · 指标每秒刷新{{else}}离线报告 · 选择同目录 JSON 即可回放{{end}}</p>
                </div>
            </div>
            <div class="header-actions">
                {{if .IsRealtime}}
                <div class="status-badge">
                    <span class="status-dot" id="statusDot"></span>
                    <span id="statusText">实时监控中</span>
                </div>
                <button class="btn btn-warn" id="pauseBtn" onclick="togglePause()">暂停</button>
                <button class="btn btn-danger" id="stopBtn" onclick="stopMonitoring()">停止</button>
                {{else}}
                <div class="status-badge is-idle">
                    <span class="status-dot"></span>
                    <span>离线报告</span>
                </div>
                {{end}}
                <button class="btn btn-ghost" id="themeToggle" onclick="toggleReportTheme()" title="切换深浅色">◐</button>
                <a class="btn btn-ghost" href="/distributed/" target="_blank" rel="noopener">返回控制台</a>
            </div>
        </header>

        <!-- 区块导航：长报告里快速跳转；右侧复制一段可直接贴进群聊/工单的结论 -->
        <nav class="report-nav" id="reportNav" {{if not .IsRealtime}}style="display: none;"{{end}}>
            <div class="report-nav-links">
                <a href="#metricsGrid" data-nav="metricsGrid">概览</a>
                <a href="#trendSection" data-nav="trendSection">趋势</a>
                <a href="#targetSection" data-nav="targetSection">服务端指标</a>
                <a href="#distSection" data-nav="distSection">延迟分布</a>
                <a href="#phaseSection" data-nav="phaseSection">耗时拆解</a>
                <a href="#slowSection" data-nav="slowSection">最慢请求</a>
                <a href="#pacingSection" data-nav="pacingSection">定速发压</a>
                <a href="#generatorSection" data-nav="generatorSection">压测机</a>
                <a href="#codesSection" data-nav="codesSection">状态码与错误</a>
                <a href="#scenarioSection" data-nav="scenarioSection">场景</a>
                <a href="#rendezvousSection" data-nav="rendezvousSection">集合点</a>
                <a href="#cacheSection" data-nav="cacheSection">HTTP 缓存</a>
                <a href="#apiSection" data-nav="apiSection">接口</a>
                <a href="#evidenceSection" data-nav="evidenceSection">失败证据</a>
                <a href="#detailsSection" data-nav="detailsSection">请求明细</a>
            </div>
            <button type="button" class="btn btn-sm" id="copySummaryBtn" title="复制结论与关键指标，便于粘贴到群聊或工单">复制结论</button>
        </nav>

        {{if not .IsRealtime}}
        <!-- 文件加载器 -->
        <div class="file-loader" id="fileLoader">
            <div class="file-loader-text">
                <h3>加载测试报告数据</h3>
                <p>选择同目录下的 <strong>{{.JSONFilename}}</strong> 即可回放本次压测</p>
            </div>
            <label class="file-input-wrapper">
                <input type="file" id="jsonFileInput" accept=".json" onchange="handleFileSelect(event)">
                选择 JSON 文件
            </label>
            <div class="file-name" id="fileName"></div>
        </div>
        {{end}}

        <!-- 配置信息区域 -->
        <div class="config-info" id="configInfo" style="display: none;">
            <div class="config-grid">
                <div class="config-item">
                    <span class="config-label">协议</span>
                    <span class="config-value" id="config-protocol">-</span>
                </div>
                <div class="config-item">
                    <span class="config-label">并发数</span>
                    <span class="config-value" id="config-concurrency">-</span>
                </div>
                <div class="config-item">
                    <span class="config-label">计划请求数</span>
                    <span class="config-value" id="config-total-reqs">-</span>
                </div>
            </div>
        </div>

        <!-- 指标区：先给结论，再给关键数字，最后是分布 -->
        <div class="metrics-shell" id="metricsGrid" {{if not .IsRealtime}}style="display: none;"{{end}}>
            <!-- 结论条：一句话说明这次压测的结果与主要问题，下方是执行环境 -->
            <div class="verdict" id="verdict" data-tone="neutral">
                <div class="verdict-main">
                    <span class="verdict-badge" id="verdict-badge">{{if .IsRealtime}}运行中{{else}}加载中{{end}}</span>
                    <div class="verdict-body">
                        <div class="verdict-title" id="verdict-title">-</div>
                        <div class="verdict-text" id="verdict-text"></div>
                    </div>
                </div>
                <!-- 目标闸门：由 goal 字段驱动，未配置目标时隐藏 -->
                <div id="goal-banner" class="goal-criteria" style="display: none;"></div>
                <!-- 同配置历次运行：本次与前几次的中位数比，退化一眼可见（控制台运行才有） -->
                <div id="run-trend" class="run-trend" style="display: none;"></div>
                <!-- 破坏点测试：撑不住时、最后健康负载、最高健康吞吐（配置了 breakpoint 才有） -->
                <div id="breakpoint" class="run-trend" style="display: none;"></div>
                <div class="run-meta" id="run-meta"></div>
            </div>

            <div class="hero">
                <div class="hero-cell">
                    <span class="hero-label">QPS</span>
                    <div class="hero-value" id="qps">0</div>
                    <span class="hero-hint" id="qps-hint">每秒处理请求数</span>
                </div>
                <div class="hero-cell">
                    <span class="hero-label">成功率</span>
                    <div class="hero-value" id="success-rate">0%</div>
                    <span class="hero-hint" id="success-hint">成功请求 / 总请求</span>
                </div>
                <div class="hero-cell">
                    <span class="hero-label">P95 响应时间</span>
                    <div class="hero-value" id="p95">0ms</div>
                    <span class="hero-hint">95% 的请求在此耗时内</span>
                </div>
                <div class="hero-cell">
                    <span class="hero-label">总请求数</span>
                    <div class="hero-value" id="total-requests">0</div>
                    <span class="hero-hint" id="total-hint">累计发出的请求</span>
                </div>
            </div>

            <div class="strips">
                <div class="strip">
                    <div class="strip-title">请求构成</div>
                    <div class="strip-cells">
                        <div class="strip-cell"><i>成功</i><b class="success" id="success-requests">0</b></div>
                        <div class="strip-cell"><i>失败</i><b class="error" id="failed-requests">0</b></div>
                        <div class="strip-cell"><i>跳过</i><b class="warn" id="skipped-requests">0</b></div>
                        {{if .IsRealtime}}
                        <div class="strip-cell"><i>运行时间</i><b id="elapsed">0s</b></div>
                        {{else}}
                        <div class="strip-cell"><i>测试时长</i><b id="test-duration">0s</b></div>
                        {{end}}
                    </div>
                </div>
                <div class="strip strip-wide">
                    <div class="strip-title">响应时间分布</div>
                    <div class="strip-cells">
                        <div class="strip-cell"><i>最小</i><b id="min-duration">0ms</b></div>
                        <div class="strip-cell"><i>平均</i><b id="avg-duration">0ms</b></div>
                        <div class="strip-cell"><i>P50</i><b id="p50">0ms</b></div>
                        <div class="strip-cell"><i>P90</i><b id="p90">0ms</b></div>
                        <div class="strip-cell is-key"><i>P95</i><b id="p95-strip">0ms</b></div>
                        <div class="strip-cell"><i>P99</i><b id="p99">0ms</b></div>
                        <div class="strip-cell"><i>最大</i><b id="max-duration">0ms</b></div>
                    </div>
                </div>
            </div>
        </div>

        <div class="content">
            <section class="section" id="trendSection">
                <div class="section-title">
                    <span>趋势</span>
                    <span class="section-hint">每秒一个点，两图联动；拖动下方滑块或按住 Ctrl 滚轮缩放时间段</span>
                </div>
                <div class="phase-verdict knee-note" id="knee-note" style="display: none;"></div>
                <div class="phase-verdict knee-note" id="drift-note" style="display: none;"></div>
                <div class="chart-container">
                    <div id="qpsChart" class="chart chart-short"></div>
                    <div class="chart-foot" id="txn-foot" style="display: none;"></div>
                </div>
                <div class="chart-container chart-gap">
                    <div id="durationChart" class="chart"></div>
                </div>
                <!-- 延迟热力图：每秒一列的延迟分布，双峰与长尾在分位线上看不出来 -->
                <div class="chart-container chart-gap" id="heatBox" style="display: none;">
                    <div id="heatChart" class="chart"></div>
                    <div class="chart-foot" id="heat-foot"></div>
                </div>
                <!-- 状态码分布：每秒各状态码的响应数，出现两种以上状态码才显示 -->
                <div class="chart-container chart-gap" id="codesBox" style="display: none;">
                    <div id="codesChart" class="chart chart-short"></div>
                    <div class="chart-foot" id="codes-foot"></div>
                </div>
                <!-- 错误时间线：每类错误一条泳道，看得出是突发、持续还是压到某个并发才开始 -->
                <div class="chart-container chart-gap" id="errLaneBox" style="display: none;">
                    <div id="errLaneChart" class="chart"></div>
                    <div class="err-lane-foot" id="err-lane-foot"></div>
                </div>
                <!-- 网络吞吐：连接层收发字节，HTTP / WebSocket 才有；带宽打满时 QPS 卡住的原因在这里 -->
                <div class="chart-container chart-gap" id="netBox" style="display: none;">
                    <div id="netChart" class="chart chart-short"></div>
                    <div class="chart-foot" id="net-foot"></div>
                </div>
                <!-- 各接口趋势：多接口压测才出现，拐点出现时看得出是哪个接口先变慢 -->
                <div class="chart-container chart-gap" id="apiTrendBox" style="display: none;">
                    <select id="apiTrendMetric" class="select chart-tool" aria-label="各接口趋势指标">
                        <option value="p95">P95</option>
                        <option value="avg">平均耗时</option>
                        <option value="err">失败/秒</option>
                    </select>
                    <div id="apiTrendChart" class="chart"></div>
                </div>
                <!-- 容量曲线：逐步加压时按并发拟合 USL，给出最佳并发与理论峰值；横轴是并发，不与时间轴联动 -->
                <div class="chart-container chart-gap" id="capBox" style="display: none;">
                    <div id="capChart" class="chart"></div>
                    <div class="chart-foot" id="cap-foot"></div>
                </div>
            </section>

            <!-- 被测服务指标：配置了 monitor 时从 Prometheus 拉取，与吞吐、延迟同一时间轴 -->
            <section class="section" id="targetSection" style="display: none;">
                <div class="section-title">
                    <span>被测服务指标</span>
                    <span class="section-hint" id="target-hint"></span>
                </div>
                <div class="phase-verdict" id="target-verdict"></div>
                <div class="table-wrap">
                    <table class="target-table">
                        <thead>
                            <tr>
                                <th>指标</th>
                                <th>平均</th>
                                <th>峰值</th>
                                <th title="与每秒 P95 的皮尔逊相关系数：越接近 1 越说明它和延迟一起涨落">与 P95 相关</th>
                                <th title="与每秒 QPS 的相关系数">与 QPS 相关</th>
                                <th title="拐点之后的平均值相对拐点之前的变化">拐点后变化</th>
                            </tr>
                        </thead>
                        <tbody id="target-tbody"></tbody>
                    </table>
                </div>
                <div class="target-charts" id="target-charts"></div>
            </section>

            <!-- 延迟分布与 Apdex：报告带累计直方图时显示（旧版报告与分布式实时流没有） -->
            <section class="section" id="distSection" style="display: none;">
                <div class="split">
                    <div class="split-cell">
                        <div class="section-title">
                            <span>Apdex 满意度</span>
                            <span class="section-hint" id="apdex-hint"></span>
                        </div>
                        <div id="apdexCard" class="apdex"></div>
                    </div>
                    <div class="split-cell">
                        <div class="section-title">
                            <span>延迟分布</span>
                            <span class="section-hint" id="dist-hint">每根柱子是落在该耗时区间的请求数，对数分档</span>
                        </div>
                        <div class="chart-container">
                            <div id="distChart" class="chart chart-short"></div>
                        </div>
                    </div>
                </div>
            </section>

            <!-- HTTP 分阶段耗时：只有 HTTP 请求采得到 -->
            <section class="section" id="phaseSection" style="display: none;">
                <div class="section-title">
                    <span>耗时拆解</span>
                    <span class="section-hint" id="phase-hint"></span>
                </div>
                <div id="phaseCard" class="phases"></div>
            </section>

            <!-- 最慢请求：整场耗时最长的几条，带分阶段耗时、追踪 ID 与复现命令 -->
            <section class="section" id="slowSection" style="display: none;">
                <div class="section-title">
                    <span>最慢请求</span>
                    <span class="section-hint" id="slow-hint"></span>
                </div>
                <div class="phase-verdict" id="slow-verdict" style="display: none;"></div>
                <div id="slowList" class="slow-list"></div>
            </section>

            <!-- 定速发压：只有配置了 target_qps 或 stages 时才有 -->
            <section class="section" id="pacingSection" style="display: none;">
                <div class="section-title">
                    <span>定速发压</span>
                    <span class="section-hint" id="pacing-hint"></span>
                </div>
                <div id="pacingCard" class="phases"></div>
            </section>

            <!-- 压测机负载：发压端整机 CPU / 内存；过载时延迟被压测机自身拉高 -->
            <section class="section" id="generatorSection" style="display: none;">
                <div class="section-title">
                    <span>压测机负载</span>
                    <span class="section-hint" id="generator-hint"></span>
                </div>
                <div id="generatorCard" class="phases"></div>
                <!-- 分布式各节点对比：某台压测机慢、错多、过载或分到的量太少时点名 -->
                <div id="nodeBox" class="node-box" style="display: none;">
                    <div class="phase-verdict" id="node-verdict"></div>
                    <div class="table-wrap">
                        <table class="target-table">
                            <thead>
                                <tr>
                                    <th>节点</th>
                                    <th title="该节点发出的请求数与占全部请求的比例">请求（占比）</th>
                                    <th>QPS</th>
                                    <th>失败率</th>
                                    <th>平均</th>
                                    <th>P95</th>
                                    <th>P99</th>
                                    <th title="压测机整机 CPU 的平均值 / 峰值">CPU 均/峰</th>
                                    <th>内存峰值</th>
                                    <th>状态</th>
                                </tr>
                            </thead>
                            <tbody id="node-body"></tbody>
                        </table>
                    </div>
                </div>
            </section>

            <section class="section" id="codesSection">
                <div class="split">
                    <div class="split-cell">
                        <div class="section-title">
                            <span>状态码</span>
                            <span class="section-hint" id="status-hint"></span>
                        </div>
                        <div id="statusBreakdown" class="breakdown"></div>
                    </div>
                    <div class="split-cell">
                        <div class="section-title">
                            <span>错误归类</span>
                            <span class="section-hint" id="error-hint"></span>
                        </div>
                        <div id="errorList" class="error-list"></div>
                    </div>
                </div>
            </section>

            <!-- 多场景：每个场景独立控速，按场景对照目标与实际（配置了 scenarios 才有） -->
            <section class="section" id="scenarioSection" style="display: none;">
                <div class="section-title">
                    <span>场景</span>
                    <span class="section-hint" id="scenario-hint"></span>
                </div>
                <div class="phase-verdict" id="scenario-verdict"></div>
                <div class="table-wrap">
                    <table class="target-table">
                        <thead>
                            <tr>
                                <th>场景</th>
                                <th>接口</th>
                                <th>并发</th>
                                <th title="起压后第几秒开始、实际施压多少秒">时段</th>
                                <th title="固定速率；分阶段时为峰值">目标 QPS</th>
                                <th title="场景请求数 ÷ 场景实际施压秒数">实际 QPS</th>
                                <th>请求</th>
                                <th>失败率</th>
                                <th title="场景内 P95 最高的接口">最慢接口 P95</th>
                            </tr>
                        </thead>
                        <tbody id="scenario-body"></tbody>
                    </table>
                </div>
            </section>

            <!-- 集合点：攒齐一批再同时放行，看每批是否到齐、集合等了多久（配置了 rendezvous 才有） -->
            <section class="section" id="rendezvousSection" style="display: none;">
                <div class="section-title">
                    <span>集合点</span>
                    <span class="section-hint" id="rendezvous-hint"></span>
                </div>
                <div class="phase-verdict" id="rendezvous-verdict"></div>
                <div class="table-wrap">
                    <table class="target-table">
                        <thead>
                            <tr>
                                <th>接口</th>
                                <th title="配置的每批人数；分布式下按节点份额分到各节点">每批人数</th>
                                <th>放行批数</th>
                                <th title="凑齐人数放行的批次占比">到齐率</th>
                                <th title="等到超时才放行的批数">超时批数</th>
                                <th title="分布式下为单个节点的一批">每批平均</th>
                                <th title="一批里第一个到达到放行的时长">平均集合</th>
                                <th>最长集合</th>
                                <th title="该接口整场的 P95，尖峰下的响应">接口 P95</th>
                            </tr>
                        </thead>
                        <tbody id="rendezvous-body"></tbody>
                    </table>
                </div>
            </section>

            <!-- HTTP 缓存：每个虚拟用户像浏览器一样缓存，看省掉了多少请求、条件请求有多少得到 304（配置了 http.cache 才有） -->
            <section class="section" id="cacheSection" style="display: none;">
                <div class="section-title">
                    <span>HTTP 缓存</span>
                    <span class="section-hint" id="cache-hint"></span>
                </div>
                <div class="phase-verdict" id="cache-verdict"></div>
                <div class="table-wrap">
                    <table class="target-table">
                        <thead>
                            <tr>
                                <th>接口</th>
                                <th title="实际发出的请求，含条件请求">实际请求</th>
                                <th title="新鲜期内直接复用、没有发出的次数">直接复用</th>
                                <th title="带 If-None-Match / If-Modified-Since 发出的请求">条件请求</th>
                                <th title="条件请求得到 304、沿用缓存内容的次数">304</th>
                                <th title="直接复用 ÷（直接复用 + 实际请求）">复用率</th>
                                <th title="（直接复用 + 304）÷（直接复用 + 实际请求）：没有重新下载内容的占比">免下载率</th>
                            </tr>
                        </thead>
                        <tbody id="cache-body"></tbody>
                    </table>
                </div>
            </section>

            <section class="section" id="apiSection" style="display: none;">
                <div class="section-title">
                    <span>API 汇总</span>
                    <span class="section-hint">点击任意接口展开明细；耗时占比 = 请求数 × 平均耗时 / 全部接口之和</span>
                </div>
                <div class="api-insights" id="apiInsights"></div>
                <div class="api-checks-foot" id="apiChecksFoot" style="display: none;"></div>
                <div class="api-toolbar">
                    <input type="text" id="apiFilter" class="input api-filter" placeholder="按名称、方法或路径筛选接口">
                    <div class="api-toolbar-actions">
                        <label class="api-check"><input type="checkbox" id="apiOnlyFailed"> 只看有失败</label>
                        <select id="apiSort" class="select">
                            <option value="share">按耗时占比</option>
                            <option value="p95">按 P95</option>
                            <option value="fail">按失败率</option>
                            <option value="requests">按请求数</option>
                            <option value="">按配置顺序</option>
                        </select>
                        <button type="button" class="btn btn-sm" id="apiExportCSV">导出 CSV</button>
                        <button type="button" class="btn btn-sm" id="apiExpandAll">全部展开</button>
                        <button type="button" class="btn btn-sm" id="apiCollapseAll">全部收起</button>
                    </div>
                </div>
                <div class="api-list" id="api-list"></div>
                <div class="api-empty" id="apiEmpty" style="display: none;">没有匹配的接口</div>
            </section>

            <!-- 失败证据链：请求/响应报文、断言详情与可复现命令 -->
            <section class="section" id="evidenceSection" style="display: none;">
                <div class="section-title">
                    <span>失败证据链</span>
                    <span class="section-hint">请求/响应报文、断言详情与复现命令</span>
                </div>
                <div class="api-toolbar">
                    <input type="text" id="evidenceFilter" class="input api-filter" placeholder="在证据正文中检索（URL、错误、报文）">
                    <span id="evidenceCount" class="section-hint"></span>
                </div>
                <div id="evidence-list" class="api-list"></div>
            </section>

            <section class="section" id="detailsSection">
                <div class="section-title">
                    <span>请求明细</span>
                    <span class="section-hint" id="details-hint">支持按路径、方法、状态码与耗时筛选</span>
                </div>

                <div class="toolbar">
                    <input type="text" id="searchPath" class="input" placeholder="搜索 URL 路径…" oninput="filterDetailsDebounced()">
                    <select id="detailApiFilter" class="select" onchange="filterDetails()" style="display: none;">
                        <option value="">所有接口</option>
                    </select>
                    <select id="methodFilter" class="select" onchange="filterDetails()">
                        <option value="">所有方法</option>
                        <option value="GET">GET</option>
                        <option value="POST">POST</option>
                        <option value="PUT">PUT</option>
                        <option value="DELETE">DELETE</option>
                        <option value="PATCH">PATCH</option>
                    </select>
                    <select id="statusFilter" class="select" onchange="filterDetails()">
                        <option value="">所有状态码</option>
                        <option value="2xx">2xx 成功</option>
                        <option value="3xx">3xx 重定向</option>
                        <option value="4xx">4xx 客户端错误</option>
                        <option value="5xx">5xx 服务端错误</option>
                    </select>
                    <select id="durationFilter" class="select" onchange="filterDetails()">
                        <option value="">所有响应时间</option>
                        <option value="slow">慢于整体 P95</option>
                        <option value="<100">&lt; 100ms</option>
                        <option value="100-500">100-500ms</option>
                        <option value="500-1000">500-1000ms</option>
                        <option value=">1000">&gt; 1000ms</option>
                    </select>
                    <select id="detailsSort" class="select" onchange="filterDetails()">
                        <option value="">记录顺序</option>
                        <option value="ms-desc">响应时间从慢到快</option>
                        <option value="ms-asc">响应时间从快到慢</option>
                        <option value="time-desc">最新在前</option>
                        <option value="size-desc">响应最大在前</option>
                    </select>
                    <button type="button" class="btn btn-sm" onclick="clearFilters()">清除筛选</button>
                </div>

                <div class="tabs" role="tablist">
                    <button type="button" class="tab-btn active" onclick="switchTab('all')" id="tab-all">全部 <span id="count-all">0</span></button>
                    <button type="button" class="tab-btn" onclick="switchTab('success')" id="tab-success">成功 <span id="count-success">0</span></button>
                    <button type="button" class="tab-btn" onclick="switchTab('failed')" id="tab-failed">失败 <span id="count-failed">0</span></button>
                    <button type="button" class="tab-btn" onclick="switchTab('skipped')" id="tab-skipped">跳过 <span id="count-skipped">0</span></button>
                </div>

                <div class="table-wrap">
                    <table>
                        <thead>
                            <tr>
                                <th>ID</th>
                                <th>时间</th>
                                <th>接口</th>
                                <th>URL</th>
                                <th>方法</th>
                                <th>响应时间</th>
                                <th>状态码</th>
                                <th>状态</th>
                                <th>验证</th>
                                <th>大小</th>
                                <th>操作</th>
                            </tr>
                        </thead>
                        <tbody id="details-tbody">
                            <tr><td colspan="11" class="table-empty">加载中…</td></tr>
                        </tbody>
                    </table>

                    <div class="pagination" id="pagination" style="display: none;">
                        <button type="button" class="btn btn-sm" onclick="goToFirstPage()" id="firstBtn">首页</button>
                        <button type="button" class="btn btn-sm" onclick="previousPage()" id="prevBtn">上一页</button>
                        <span class="pagination-info">
                            第 <strong id="currentPage">1</strong> 页 / 共 <strong id="totalPages">1</strong> 页
                            （共 <strong id="totalRecords">0</strong> 条）
                        </span>
                        <button type="button" class="btn btn-sm" onclick="nextPage()" id="nextBtn">下一页</button>
                        <button type="button" class="btn btn-sm" onclick="goToLastPage()" id="lastBtn">末页</button>
                        <select id="pageSizeSelect" class="select" onchange="changePageSize()">
                            <option value="10">10 条/页</option>
                            <option value="20" selected>20 条/页</option>
                            <option value="50">50 条/页</option>
                            <option value="100">100 条/页</option>
                            <option value="200">200 条/页</option>
                        </select>
                    </div>
                </div>
            </section>
        </div>

        <footer class="footer">
            <span>由 Go-Stress 高性能压测工具生成</span>
            <span>© 2025 Kamalyes</span>
        </footer>
    </div>

    <script src="report_actions.js"></script>
    <script src="report.js"></script>
</body>
</html>
`
