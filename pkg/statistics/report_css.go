/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-01-09 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-01-09 11:15:00
 * @FilePath: \go-stress\statistics\report_css.go
 * @Description: 报告样式表模板
 *
 * Copyright (c) 2025 by kamalyes, All Rights Reserved.
 */
package statistics

const reportCSS = `/* Go-Stress 报告页样式：与控制台共用同一套设计令牌与明暗主题 */

/* ============ 设计令牌 ============ */
:root {
    --radius: 14px;

    --app-bg: #f1f5f9;
    --background: #ffffff;
    --foreground: #0f172a;

    --card: #ffffff;
    --muted: #f1f5f9;
    --muted-foreground: #64748b;
    --subtle-foreground: #94a3b8;

    --border: #e2e8f0;
    --border-strong: #cbd5e1;

    --success: #15803d;
    --success-soft: #e9f7ef;
    --warning: #a16207;
    --warning-soft: #fdf6e3;
    --danger: #c92a2a;
    --danger-soft: #fdecec;

    --primary: #1e293b;
    --primary-foreground: #f8fafc;
    --primary-soft: color-mix(in oklab, var(--primary) 9%, var(--background));
    --ring: color-mix(in oklab, var(--primary) 30%, transparent);

    --shadow-sm: 0 1px 2px rgba(15, 23, 42, 0.06);
    --shadow-md: 0 12px 32px rgba(15, 23, 42, 0.12);

    --font-sans: -apple-system, BlinkMacSystemFont, 'Segoe UI', 'PingFang SC', 'Hiragino Sans GB',
        'Microsoft YaHei', system-ui, sans-serif;
    --font-mono: ui-monospace, SFMono-Regular, 'SF Mono', Menlo, Consolas, monospace;
}

.dark {
    --app-bg: oklch(0.11 0.028 264);
    --background: oklch(0.145 0.032 264);
    --foreground: oklch(0.97 0.004 250);

    --card: oklch(0.145 0.032 264);
    --muted: oklch(0.235 0.03 262);
    --muted-foreground: oklch(0.73 0.02 255);
    --subtle-foreground: oklch(0.6 0.02 255);

    --border: color-mix(in oklab, white 11%, transparent);
    --border-strong: color-mix(in oklab, white 20%, transparent);

    --success: #4ade80;
    --success-soft: color-mix(in oklab, #22c55e 18%, transparent);
    --warning: #fbbf24;
    --warning-soft: color-mix(in oklab, #f59e0b 18%, transparent);
    --danger: #f87171;
    --danger-soft: color-mix(in oklab, #ef4444 18%, transparent);

    --primary: oklch(0.93 0.013 255);
    --primary-foreground: oklch(0.2 0.04 265);
    --primary-soft: color-mix(in oklab, var(--primary) 14%, transparent);
    --ring: color-mix(in oklab, var(--primary) 35%, transparent);

    --shadow-sm: 0 1px 2px rgba(0, 0, 0, 0.5);
    --shadow-md: 0 16px 40px rgba(0, 0, 0, 0.55);
}

/* ============ 基础 ============ */
* {
    margin: 0;
    padding: 0;
    box-sizing: border-box;
}

body {
    font-family: var(--font-sans);
    font-size: 0.9375rem;
    line-height: 1.55;
    background: var(--app-bg);
    color: var(--foreground);
    padding: 16px;
    -webkit-font-smoothing: antialiased;
}

a {
    color: var(--primary);
    text-decoration: none;
}

a:hover {
    text-decoration: underline;
}

::-webkit-scrollbar {
    width: 10px;
    height: 10px;
}

::-webkit-scrollbar-thumb {
    background: var(--border-strong);
    border: 2px solid transparent;
    background-clip: content-box;
    border-radius: 999px;
}

.container {
    max-width: 1560px;
    margin: 0 auto;
    background: var(--card);
    border: 1px solid var(--border);
    border-radius: 16px;
    box-shadow: none;
    overflow: hidden;
}

/* ============ 头部 ============ */
.header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 16px;
    flex-wrap: wrap;
    padding: 18px 28px;
    border-bottom: 1px solid var(--border);
    background: var(--card);
}

.brand {
    display: flex;
    align-items: center;
    gap: 12px;
    min-width: 0;
}

.brand-mark {
    display: grid;
    place-items: center;
    width: 32px;
    height: 32px;
    border-radius: 9px;
    background: var(--primary);
    color: var(--primary-foreground);
    font-size: 0.75rem;
    font-weight: 700;
    flex: none;
}

.brand-text h1 {
    font-size: 0.9375rem;
    font-weight: 650;
    letter-spacing: -0.01em;
}

.header-sub {
    font-size: 0.75rem;
    color: var(--muted-foreground);
}

.header-actions {
    display: flex;
    align-items: center;
    gap: 8px;
    flex-wrap: wrap;
}

.status-badge {
    display: inline-flex;
    align-items: center;
    gap: 7px;
    height: 26px;
    padding: 0 10px;
    border-radius: 999px;
    background: var(--success-soft);
    color: var(--success);
    font-size: 0.75rem;
    font-weight: 550;
}

.status-badge.is-idle {
    background: var(--muted);
    color: var(--muted-foreground);
}

.status-dot {
    width: 7px;
    height: 7px;
    border-radius: 50%;
    background: currentColor;
    flex: none;
    animation: pulse 2s infinite;
}

@keyframes pulse {
    0%, 100% { opacity: 1; }
    50% { opacity: 0.4; }
}

/* ============ 按钮 ============ */
.btn {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 6px;
    height: 30px;
    padding: 0 12px;
    border: 1px solid var(--border);
    border-radius: 8px;
    background: var(--background);
    color: var(--foreground);
    font-family: inherit;
    font-size: 0.7812rem;
    font-weight: 550;
    white-space: nowrap;
    cursor: pointer;
    box-shadow: var(--shadow-sm);
    transition: background 0.14s ease, border-color 0.14s ease, color 0.14s ease;
}

.btn:hover {
    background: var(--muted);
    text-decoration: none;
}

.btn:disabled {
    opacity: 0.5;
    cursor: not-allowed;
}

.btn-sm {
    height: 28px;
    padding: 0 10px;
    font-size: 0.75rem;
}

.btn-ghost {
    background: transparent;
    border-color: transparent;
    box-shadow: none;
    color: var(--muted-foreground);
}

.btn-ghost:hover {
    background: var(--muted);
    color: var(--foreground);
}

.btn-warn {
    background: var(--warning-soft);
    border-color: color-mix(in oklab, var(--warning) 30%, var(--border));
    color: var(--warning);
    box-shadow: none;
}

.btn-danger {
    background: var(--danger-soft);
    border-color: color-mix(in oklab, var(--danger) 30%, var(--border));
    color: var(--danger);
    box-shadow: none;
}

/* ============ 表单控件 ============ */
.input,
.select {
    height: 32px;
    padding: 0 10px;
    border: 1px solid var(--border);
    border-radius: 8px;
    background: var(--background);
    color: var(--foreground);
    font-family: inherit;
    font-size: 0.7812rem;
    box-shadow: var(--shadow-sm);
}

.select {
    padding-right: 26px;
    cursor: pointer;
}

.input:focus,
.select:focus {
    outline: none;
    border-color: var(--primary);
    box-shadow: 0 0 0 3px var(--ring);
}

.input::placeholder {
    color: var(--subtle-foreground);
}

/* ============ 文件加载器 ============ */
.file-loader {
    display: flex;
    align-items: center;
    gap: 16px;
    flex-wrap: wrap;
    margin: 16px;
    padding: 16px 18px;
    border: 1px dashed var(--border-strong);
    border-radius: 10px;
    background: var(--muted);
}

.file-loader-text h3 {
    font-size: 0.8125rem;
    font-weight: 600;
}

.file-loader-text p {
    font-size: 0.75rem;
    color: var(--muted-foreground);
}

.file-input-wrapper {
    display: inline-flex;
    align-items: center;
    height: 30px;
    padding: 0 12px;
    border: 1px solid var(--border);
    border-radius: 8px;
    background: var(--background);
    color: var(--foreground);
    font-size: 0.7812rem;
    font-weight: 550;
    cursor: pointer;
    box-shadow: var(--shadow-sm);
}

.file-input-wrapper input {
    display: none;
}

.file-name {
    font-size: 0.75rem;
    color: var(--muted-foreground);
    font-family: var(--font-mono);
}

/* ============ 配置信息 ============ */
.config-info {
    margin: 16px;
    padding: 14px 16px;
    border: 1px solid var(--border);
    border-radius: 10px;
    background: var(--card);
}

.config-grid {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(220px, 1fr));
    gap: 12px;
}

.config-item {
    display: flex;
    align-items: baseline;
    gap: 10px;
    padding: 10px 12px;
    border: 1px solid var(--border);
    border-radius: 8px;
    background: var(--muted);
}

.config-label {
    font-size: 0.7188rem;
    font-weight: 550;
    color: var(--muted-foreground);
    white-space: nowrap;
}

.config-value {
    color: var(--foreground);
    font-family: var(--font-mono);
    font-size: 0.75rem;
    word-break: break-all;
}

.protocol-badge {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    height: 22px;
    padding: 0 9px;
    border-radius: 999px;
    font-size: 0.7188rem;
    font-weight: 600;
}

.protocol-http,
.protocol-https,
.protocol-grpc,
.protocol-websocket,
.protocol-wss {
    background: var(--primary-soft);
    color: var(--primary);
}

/* ============ 指标区 ============ */
.metrics-shell {
    display: grid;
    grid-template-columns: 1fr;
    gap: 14px;
    padding: 24px;
}

.hero {
    position: relative;
    display: grid;
    grid-template-columns: repeat(4, minmax(0, 1fr));
    gap: 0;
    padding: 18px 20px;
    border: 1px solid var(--border);
    border-radius: 12px;
    background:
        radial-gradient(120% 160% at 0% 0%, var(--primary-soft) 0%, transparent 55%),
        var(--card);
    overflow: hidden;
}

.hero::after {
    content: '';
    position: absolute;
    right: -40px;
    top: -60px;
    width: 220px;
    height: 220px;
    border-radius: 50%;
    background: radial-gradient(circle, var(--primary-soft) 0%, transparent 70%);
    pointer-events: none;
}

.hero-cell {
    display: flex;
    flex-direction: column;
    gap: 2px;
    padding: 0 18px;
    min-width: 0;
    border-left: 1px solid color-mix(in oklab, var(--border) 70%, transparent);
}

.hero-cell:first-child {
    padding-left: 0;
    border-left: 0;
}

.hero-label {
    font-size: 0.8125rem;
    font-weight: 550;
    color: var(--muted-foreground);
}

.hero-value {
    font-size: 2.4rem;
    font-weight: 700;
    letter-spacing: -0.035em;
    line-height: 1.15;
    color: var(--foreground);
    font-variant-numeric: tabular-nums;
}

.hero-hint {
    font-size: 0.75rem;
    color: var(--subtle-foreground);
}

.metrics-grid {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(150px, 1fr));
    gap: 10px;
}

.metric-card {
    padding: 12px 14px;
    border: 1px solid var(--border);
    border-radius: 10px;
    background: var(--card);
    transition:
        border-color 0.14s ease,
        box-shadow 0.14s ease;
}

.metric-card:hover {
    border-color: var(--border-strong);
    box-shadow: var(--shadow-sm);
}

.metric-label {
    font-size: 0.8125rem;
    color: var(--muted-foreground);
    margin-bottom: 3px;
}

.metric-value {
    font-size: 1.375rem;
    font-weight: 600;
    letter-spacing: -0.02em;
    line-height: 1.25;
    font-variant-numeric: tabular-nums;
}

.metric-value.success {
    color: var(--success);
}

.metric-value.error {
    color: var(--danger);
}

.metric-value.warn {
    color: var(--warning);
}

/* ============ 区块 ============ */
.content {
    padding: 0 24px 24px;
    display: flex;
    flex-direction: column;
    gap: 16px;
}

.section {
    padding: 20px;
    border: 1px solid var(--border);
    border-radius: 10px;
    background: var(--card);
}

.section-title {
    display: flex;
    align-items: baseline;
    justify-content: space-between;
    gap: 12px;
    flex-wrap: wrap;
    margin-bottom: 12px;
    font-size: 0.8125rem;
    font-weight: 600;
}

.section-title > span:first-child {
    font-size: 0.8125rem;
    font-weight: 600;
}

.section-hint {
    font-size: 0.7188rem;
    font-weight: 400;
    color: var(--muted-foreground);
}

.chart-container {
    border: 1px solid var(--border);
    border-radius: 8px;
    background: var(--card);
    padding: 8px;
}

.chart {
    width: 100%;
    height: 340px;
}

.chart-row {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 12px;
    margin-top: 12px;
}

/* ============ 工具条 / Tab ============ */
.toolbar {
    display: flex;
    align-items: center;
    gap: 8px;
    flex-wrap: wrap;
    margin-bottom: 14px;
    padding: 12px;
    border: 1px solid var(--border);
    border-radius: 9px;
    background: var(--muted);
}

.toolbar .input {
    flex: 1 1 240px;
    max-width: 340px;
}

.toolbar .select {
    min-width: 132px;
}

.tabs {
    display: flex;
    align-items: center;
    gap: 4px;
    margin-bottom: 12px;
    padding: 3px;
    border: 1px solid var(--border);
    border-radius: 9px;
    background: var(--muted);
    width: fit-content;
    max-width: 100%;
    overflow-x: auto;
}

.tab-btn {
    height: 28px;
    padding: 0 12px;
    border: 0;
    border-radius: 6px;
    background: transparent;
    color: var(--muted-foreground);
    font-family: inherit;
    font-size: 0.75rem;
    font-weight: 550;
    white-space: nowrap;
    cursor: pointer;
}

.tab-btn:hover {
    color: var(--foreground);
}

.tab-btn.active {
    background: var(--card);
    color: var(--foreground);
    box-shadow: var(--shadow-sm);
}

/* ============ 表格 ============ */
.table-wrap {
    width: 100%;
    overflow-x: auto;
    border: 1px solid var(--border);
    border-radius: 9px;
}

table {
    width: 100%;
    border-collapse: separate;
    border-spacing: 0;
    font-size: 0.875rem;
}

thead th {
    position: sticky;
    top: 0;
    z-index: 1;
    height: 44px;
    padding: 0 16px;
    background: var(--card);
    border-bottom: 1px solid var(--border);
    color: var(--muted-foreground);
    font-size: 0.875rem;
    font-weight: 550;
    text-align: left;
    white-space: nowrap;
}

th,
td {
    padding: 0 12px;
    text-align: left;
}

td {
    height: 52px;
    border-bottom: 1px solid color-mix(in oklab, var(--border) 65%, transparent);
    color: var(--foreground);
    white-space: nowrap;
}

tbody tr:last-child td {
    border-bottom: 0;
}

tbody tr:nth-child(even) td {
    background: color-mix(in oklab, var(--muted) 35%, transparent);
}

tbody tr:hover td {
    background: var(--muted);
}

.table-empty {
    height: 120px;
    text-align: center;
    color: var(--muted-foreground);
}

.status-success {
    color: var(--success);
    font-weight: 550;
}

.status-error {
    color: var(--danger);
    font-weight: 550;
}

.status-warning {
    color: var(--warning);
    font-weight: 550;
}

.http-method {
    display: inline-flex;
    align-items: center;
    height: 20px;
    padding: 0 7px;
    border-radius: 5px;
    background: var(--muted);
    color: var(--muted-foreground);
    font-family: var(--font-mono);
    font-size: 0.6562rem;
    font-weight: 600;
}

.http-method-get { background: var(--success-soft); color: var(--success); }
.http-method-post { background: var(--primary-soft); color: var(--primary); }
.http-method-put { background: var(--warning-soft); color: var(--warning); }
.http-method-delete { background: var(--danger-soft); color: var(--danger); }
.http-method-patch { background: var(--muted); color: var(--foreground); }
.http-method-head,
.http-method-options,
.http-method-default { background: var(--muted); color: var(--muted-foreground); }

/* ============ API 汇总卡片 ============ */
.api-toolbar {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    flex-wrap: wrap;
    margin-bottom: 12px;
}

.api-filter {
    flex: 1 1 260px;
    max-width: 380px;
}

.api-toolbar-actions {
    display: flex;
    gap: 8px;
}

.api-list {
    display: flex;
    flex-direction: column;
    gap: 8px;
}

.api-item {
    border: 1px solid var(--border);
    border-radius: 9px;
    background: var(--card);
    overflow: hidden;
}

.api-block {
    display: flex;
    flex-direction: column;
}

.api-head {
    position: relative;
    display: flex;
    align-items: center;
    gap: 10px;
    flex-wrap: wrap;
    padding: 10px 12px;
    cursor: pointer;
    transition: background 0.14s ease;
}

.api-head:hover {
    background: var(--muted);
}

.api-name {
    font-size: 0.7812rem;
    font-weight: 600;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
}

.api-path {
    font-family: var(--font-mono);
    font-size: 0.7188rem;
    color: var(--muted-foreground);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    flex: 1 1 auto;
    min-width: 0;
}

.api-method {
    display: inline-flex;
    align-items: center;
    height: 20px;
    padding: 0 7px;
    border-radius: 5px;
    background: var(--muted);
    color: var(--muted-foreground);
    font-family: var(--font-mono);
    font-size: 0.6562rem;
    font-weight: 600;
    flex: none;
}

.api-metrics {
    display: flex;
    align-items: center;
    gap: 14px;
    flex-wrap: wrap;
}

.api-metric {
    display: flex;
    flex-direction: column;
    gap: 1px;
    min-width: 56px;
}

.api-metric-label {
    font-size: 0.6562rem;
    color: var(--subtle-foreground);
}

.api-metric-value {
    font-size: 0.75rem;
    font-weight: 600;
    font-variant-numeric: tabular-nums;
}

.api-chips {
    display: flex;
    align-items: center;
    gap: 6px;
    flex-wrap: wrap;
}

.api-chip {
    display: inline-flex;
    align-items: center;
    height: 20px;
    padding: 0 7px;
    border-radius: 999px;
    background: var(--muted);
    color: var(--muted-foreground);
    font-size: 0.6562rem;
    font-weight: 550;
}

.api-caret {
    color: var(--subtle-foreground);
    transition: transform 0.16s ease;
    flex: none;
}

.api-body {
    display: none;
    border-top: 1px solid var(--border);
    background: var(--muted);
}

.api-item.is-open .api-body {
    display: block;
}

.api-item.is-open .api-caret {
    transform: rotate(90deg);
}

.api-sub-title {
    font-size: 0.7188rem;
    font-weight: 600;
    color: var(--muted-foreground);
    padding: 10px 12px 6px;
}

.api-sub-hint {
    font-size: 0.6875rem;
    font-weight: 400;
    color: var(--subtle-foreground);
}

.api-samples {
    display: flex;
    flex-direction: column;
    gap: 4px;
    padding: 0 12px 12px;
}

.api-sample {
    border: 1px solid var(--border);
    border-radius: 7px;
    background: var(--card);
}

.api-sample-head {
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 7px 10px;
    font-size: 0.7188rem;
    cursor: pointer;
}

.api-sample-idx {
    min-width: 24px;
    color: var(--subtle-foreground);
    font-family: var(--font-mono);
}

.api-sample-time,
.api-sample-dur,
.api-sample-trace {
    font-family: var(--font-mono);
    color: var(--muted-foreground);
}

.api-sample-trace {
    max-width: 180px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
}

.api-sample-trace.is-server {
    color: var(--primary);
    font-weight: 600;
}

.api-sample-reason {
    flex: 1 1 auto;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    color: var(--danger);
}

.api-sample-body {
    display: none;
}

.api-sample.is-open .api-sample-body {
    display: block;
    padding: 10px 12px;
    border-top: 1px solid var(--border);
    background: var(--muted);
}

.api-codes {
    display: flex;
    flex-direction: column;
    gap: 6px;
    padding: 0 12px 12px;
}

.api-code {
    margin: 0;
    padding: 10px 12px;
    border: 1px solid var(--border);
    border-radius: 7px;
    background: var(--muted);
    color: var(--foreground);
    font-family: var(--font-mono);
    font-size: 0.7188rem;
    line-height: 1.6;
    overflow: auto;
    max-height: 240px;
    white-space: pre-wrap;
    word-break: break-word;
}

.api-errors {
    padding: 0 12px 12px;
    display: flex;
    flex-direction: column;
    gap: 6px;
}

.api-error {
    border: 1px solid color-mix(in oklab, var(--danger) 25%, var(--border));
    border-radius: 7px;
    background: var(--danger-soft);
    padding: 8px 10px;
    font-size: 0.7188rem;
    color: var(--danger);
}

.api-error-count {
    font-weight: 700;
    margin-right: 6px;
}

.api-error-msg {
    font-family: var(--font-mono);
    word-break: break-word;
}

.api-hint,
.api-sub-hint {
    color: var(--subtle-foreground);
}

.api-empty,
.api-drill-empty {
    padding: 24px;
    text-align: center;
    font-size: 0.75rem;
    color: var(--muted-foreground);
}

.api-drill {
    padding: 12px;
    border-top: 1px solid var(--border);
    background: var(--card);
}

.api-drill-title {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    margin-bottom: 8px;
    font-size: 0.75rem;
    font-weight: 600;
}

.api-drill-close,
.api-drill-more {
    height: 26px;
    padding: 0 10px;
    border: 1px solid var(--border);
    border-radius: 6px;
    background: var(--background);
    color: var(--muted-foreground);
    font-family: inherit;
    font-size: 0.7188rem;
    cursor: pointer;
}

.api-drill-close:hover,
.api-drill-more:hover {
    background: var(--muted);
    color: var(--foreground);
}

.api-btn {
    height: 28px;
    padding: 0 10px;
    border: 1px solid var(--border);
    border-radius: 7px;
    background: var(--background);
    color: var(--foreground);
    font-family: inherit;
    font-size: 0.75rem;
    cursor: pointer;
}

.api-btn:hover {
    background: var(--muted);
}

/* ============ 请求明细抽屉 ============ */
.detail-tabs-container {
    margin-top: 12px;
    border: 1px solid var(--border);
    border-radius: 9px;
    overflow: hidden;
}

.detail-tabs-header {
    display: flex;
    gap: 4px;
    padding: 8px;
    border-bottom: 1px solid var(--border);
    background: var(--muted);
    overflow-x: auto;
}

.detail-tab-btn {
    height: 26px;
    padding: 0 10px;
    border: 1px solid transparent;
    border-radius: 6px;
    background: transparent;
    color: var(--muted-foreground);
    font-family: inherit;
    font-size: 0.7188rem;
    cursor: pointer;
    white-space: nowrap;
}

.detail-tab-btn.active {
    background: var(--card);
    color: var(--foreground);
    box-shadow: var(--shadow-sm);
}

.detail-tabs-content,
.detail-tab-content {
    padding: 10px 12px;
}

/* 标签页正文默认隐藏，仅当前激活项显示；否则点击切换只会改按钮样式、所有正文堆叠 */
.detail-tab-content {
    display: none;
}

.detail-tab-content.active {
    display: block;
}

.detail-section {
    margin-bottom: 12px;
}

.detail-section-title {
    font-size: 0.7188rem;
    font-weight: 600;
    color: var(--muted-foreground);
    margin-bottom: 6px;
}

tr.detail-row {
    display: none;
}

tr.detail-row.show {
    display: table-row;
}

.detail-content .detail-row {
    display: flex;
    gap: 10px;
    padding: 5px 0;
    border-bottom: 1px solid color-mix(in oklab, var(--border) 60%, transparent);
    font-size: 0.75rem;
}

.detail-content .detail-row:last-child {
    border-bottom: 0;
}

.cell-url {
    max-width: 260px;
    overflow: hidden;
    text-overflow: ellipsis;
}

.detail-code {
    flex: 1;
    min-width: 0;
    font-family: var(--font-mono);
    font-size: 0.7188rem;
    color: var(--foreground);
    white-space: pre-wrap;
    word-break: break-word;
}

.detail-btn {
    height: 26px;
    padding: 0 10px;
    border: 1px solid var(--border);
    border-radius: 6px;
    background: var(--background);
    color: var(--foreground);
    font-family: inherit;
    font-size: 0.7188rem;
    cursor: pointer;
}

.detail-btn:hover {
    background: var(--muted);
}

.detail-content {
    padding: 12px;
}

.detail-table {
    width: 100%;
    font-size: 0.7188rem;
}

/* ============ 下拉菜单 ============ */
.action-dropdown {
    position: relative;
    display: inline-block;
}

.action-dropdown-btn {
    height: 26px;
    padding: 0 9px;
    border: 1px solid var(--border);
    border-radius: 6px;
    background: var(--background);
    color: var(--muted-foreground);
    font-family: inherit;
    font-size: 0.7188rem;
    cursor: pointer;
}

.action-dropdown-btn:hover {
    background: var(--muted);
    color: var(--foreground);
}

.action-dropdown-menu {
    position: absolute;
    right: 0;
    top: calc(100% + 4px);
    z-index: 50;
    min-width: 180px;
    max-height: 280px;
    overflow-y: auto;
    padding: 4px;
    border: 1px solid var(--border);
    border-radius: 8px;
    background: var(--card);
    box-shadow: var(--shadow-md);
    display: none;
}

.action-dropdown.is-open .action-dropdown-menu,
.action-dropdown-menu.show {
    display: block;
}

.action-menu-section {
    padding: 6px 8px 4px;
    font-size: 0.6562rem;
    font-weight: 600;
    color: var(--subtle-foreground);
}

.action-dropdown-menu-item {
    display: block;
    width: 100%;
    padding: 6px 8px;
    border: 0;
    border-radius: 5px;
    background: transparent;
    color: var(--foreground);
    font-family: inherit;
    font-size: 0.75rem;
    text-align: left;
    cursor: pointer;
}

.action-dropdown-menu-item:hover {
    background: var(--muted);
}

/* ============ 分页 ============ */
.pagination {
    display: flex;
    align-items: center;
    gap: 8px;
    flex-wrap: wrap;
    padding: 10px 12px;
    border-top: 1px solid var(--border);
    background: var(--card);
}

.pagination-info {
    font-size: 0.7188rem;
    color: var(--muted-foreground);
    margin: 0 auto;
}

.pagination-info strong {
    color: var(--foreground);
    font-weight: 600;
}

/* ============ 进度条 ============ */
.progress-bar {
    height: 6px;
    border-radius: 3px;
    background: var(--muted);
    overflow: hidden;
}

.progress-fill {
    height: 100%;
    border-radius: 3px;
    background: var(--primary);
    transition: width 0.3s ease;
}

.error-message {
    margin: 16px;
    padding: 12px 14px;
    border: 1px solid color-mix(in oklab, var(--danger) 30%, var(--border));
    border-radius: 8px;
    background: var(--danger-soft);
    color: var(--danger);
    font-size: 0.7812rem;
}

/* ============ 页脚 ============ */
.footer {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    flex-wrap: wrap;
    padding: 14px 22px;
    border-top: 1px solid var(--border);
    color: var(--subtle-foreground);
    font-size: 0.7188rem;
}

@media (max-width: 860px) {
    body {
        padding: 8px;
    }

    .chart {
        height: 260px;
    }

    .hero {
        grid-template-columns: repeat(2, minmax(0, 1fr));
        row-gap: 16px;
    }

    .hero-cell {
        border-left: 0;
        padding: 0;
    }

    .hero-value {
        font-size: 1.55rem;
    }

    .chart-row {
        grid-template-columns: 1fr;
    }

    .header {
        padding: 12px 14px;
    }

    .section {
        padding: 12px;
    }

    .metrics-grid {
        padding: 12px;
    }

    .pagination-info {
        margin: 0;
        flex-basis: 100%;
        order: 3;
    }
}

/* ============ 深色：层次底色替代描边 ============ */
.dark {
    --border: color-mix(in oklab, white 6%, transparent);
    --border-strong: color-mix(in oklab, white 12%, transparent);
    --shadow-sm: none;
}

.dark body {
    background: oklch(0.1 0.025 264);
}

.dark .container {
    background: oklch(0.165 0.03 264);
    border-color: transparent;
    box-shadow: none;
}

.dark .header,
.dark .footer {
    border-color: color-mix(in oklab, white 6%, transparent);
}

.dark .hero,
.dark .metric-card,
.dark .section,
.dark .config-info,
.dark .chart-container {
    background: oklch(0.185 0.028 264);
    border-color: transparent;
    box-shadow: none;
}

.dark .hero {
    background:
        radial-gradient(120% 160% at 0% 0%, var(--primary-soft) 0%, transparent 55%),
        oklch(0.185 0.028 264);
}

.dark .table-wrap,
.dark thead th,
.dark td {
    border-color: color-mix(in oklab, white 5%, transparent);
}

.dark thead th {
    background: transparent;
}

.dark tbody tr:nth-child(even) td {
    background: color-mix(in oklab, white 2%, transparent);
}

.dark .toolbar,
.dark .tabs,
.dark .file-loader,
.dark .config-item {
    background: color-mix(in oklab, white 4%, transparent);
    border-color: transparent;
}

.dark .btn,
.dark .input,
.dark .select {
    background: color-mix(in oklab, white 5%, transparent);
    border-color: transparent;
    box-shadow: none;
}

.dark .btn-warn {
    background: var(--warning-soft);
    color: var(--warning);
}

.dark .btn-danger {
    background: var(--danger-soft);
    color: var(--danger);
}

.dark .api-item,
.dark .api-sample {
    border-color: transparent;
    background: oklch(0.175 0.028 264);
}

.dark .api-body,
.dark .api-code,
.dark .api-sample.is-open .api-sample-body {
    background: color-mix(in oklab, white 4%, transparent);
    border-color: transparent;
}

.dark .api-head:hover {
    background: color-mix(in oklab, white 4%, transparent);
}


/* ============ 宽留白、大字号、去嵌套边框 ============ */
body {
    font-size: 0.9375rem;
    padding: 20px;
}

.container {
    max-width: 1240px;
    border-radius: 16px;
    box-shadow: none;
}

.header {
    padding: 22px 28px;
    align-items: flex-start;
}

.brand {
    gap: 14px;
}

.brand-mark {
    width: 38px;
    height: 38px;
    border-radius: 11px;
    font-size: 0.8125rem;
}

.brand-text h1 {
    font-size: 1.75rem;
    font-weight: 650;
    letter-spacing: -0.02em;
    line-height: 1.2;
}

.header-sub {
    margin-top: 4px;
    font-size: 0.9375rem;
    color: var(--muted-foreground);
}

.header-actions {
    gap: 10px;
    padding-top: 4px;
}

.config-info {
    margin: 0 28px;
    padding: 18px 22px;
    border-radius: 14px;
    background: var(--muted);
    border: 0;
}

.config-item {
    background: var(--card);
    border: 0;
    border-radius: 10px;
    padding: 12px 14px;
}

.metrics-shell {
    padding: 24px 28px;
    gap: 16px;
}

.hero {
    padding: 24px;
    border-radius: 16px;
}

.hero-value {
    font-size: 2.6rem;
}

.hero-label {
    font-size: 0.9375rem;
}

.hero-hint {
    font-size: 0.8125rem;
}

.metric-card {
    padding: 18px 20px;
    border-radius: 12px;
}

.metric-label {
    font-size: 0.875rem;
}

.metric-value {
    font-size: 1.5rem;
}

.content {
    padding: 0 28px 28px;
    gap: 20px;
}

.section {
    padding: 24px;
    border-radius: 16px;
}

.section-title {
    margin-bottom: 18px;
    font-size: 1.25rem;
    font-weight: 600;
}

.section-title > span:first-child {
    font-size: 1.25rem;
    font-weight: 600;
}

.section-hint {
    font-size: 0.875rem;
}

.chart {
    height: 360px;
}

.chart-container {
    border: 0;
    padding: 0;
}

.toolbar {
    background: transparent;
    border: 0;
    padding: 0 0 18px;
    gap: 12px;
}

.toolbar .input,
.toolbar .select {
    height: 38px;
    font-size: 0.9375rem;
}

.tabs {
    padding: 4px;
    border: 0;
    border-radius: 12px;
    background: var(--muted);
    margin-bottom: 16px;
}

.tab-btn {
    height: 32px;
    padding: 0 16px;
    border-radius: 9px;
    font-size: 0.875rem;
}

.table-wrap {
    border: 0;
    border-radius: 0;
}

table {
    font-size: 0.9375rem;
}

thead th {
    height: 46px;
    padding: 0 16px;
    background: transparent;
    font-size: 0.875rem;
    font-weight: 500;
}

td {
    height: 54px;
    padding: 0 16px;
}

/* API 汇总：改成无嵌套边框的列表 */
.api-toolbar {
    margin-bottom: 8px;
}

.api-filter {
    height: 38px;
    font-size: 0.9375rem;
    border: 0;
    background: var(--muted);
    box-shadow: none;
}

.api-list {
    gap: 0;
}

.api-item {
    border: 0;
    border-bottom: 1px solid var(--border);
    border-radius: 0;
    background: transparent;
}

.api-item:last-child {
    border-bottom: 0;
}

.api-head {
    padding: 16px 8px;
    gap: 14px;
}

.api-name {
    font-size: 0.9375rem;
    font-weight: 600;
}

.api-path {
    font-size: 0.875rem;
}

.api-method {
    height: 22px;
    padding: 0 8px;
    font-size: 11px;
    background: var(--muted);
}

.api-metrics {
    gap: 26px;
}

.api-metric {
    min-width: 66px;
    gap: 2px;
}

.api-metric-label {
    font-size: 0.75rem;
    color: var(--muted-foreground);
}

.api-metric-value {
    font-size: 0.9375rem;
    font-weight: 600;
}

.api-chip {
    height: 22px;
    padding: 0 8px;
    font-size: 11.5px;
}

.api-body {
    background: transparent;
    border-top: 1px solid var(--border);
    padding: 8px 8px 18px;
}

.api-sub-title {
    padding: 10px 0 8px;
    font-size: 0.8125rem;
}

.api-samples {
    padding: 0;
    gap: 0;
}

.api-sample {
    border: 0;
    border-bottom: 1px solid var(--border);
    border-radius: 0;
    background: transparent;
}

.api-sample-head {
    padding: 10px 4px;
    font-size: 0.8125rem;
    gap: 12px;
}

.api-sample-body {
    padding: 10px 4px 14px;
    border-top: 0;
    background: transparent;
}

.api-code {
    border: 0;
    border-radius: 10px;
    background: var(--muted);
    font-size: 0.8125rem;
}

.api-codes {
    padding: 0;
    gap: 10px;
}

.api-errors {
    padding: 0;
    gap: 8px;
}

.api-error {
    border: 0;
    border-radius: 10px;
    padding: 10px 12px;
    font-size: 0.8125rem;
}

.api-drill {
    border: 0;
    padding: 8px 0 16px;
    background: transparent;
}

.api-drill-close,
.api-drill-more,
.api-btn {
    height: 32px;
    padding: 0 12px;
    font-size: 0.8125rem;
    border-radius: 8px;
}

.api-empty,
.api-drill-empty {
    padding: 40px 16px;
    font-size: 0.9375rem;
}

.pagination {
    border-top: 1px solid var(--border);
    padding: 12px 4px;
}

.pagination-info {
    font-size: 0.8125rem;
}

.footer {
    padding: 16px 28px;
    font-size: 0.8125rem;
}

@media (max-width: 860px) {
    body { padding: 10px; }
    .header { padding: 16px; }
    .content { padding: 0 16px 16px; }
    .metrics-shell { padding: 16px; }
    .config-info { margin: 0 16px; }
}

/* ============ API 折叠行 & 图表空态 ============ */
.chart-container {
    position: relative;
}

.chart-empty {
    position: absolute;
    inset: 0;
    display: grid;
    place-items: center;
    padding: 0 20px;
    font-size: 0.875rem;
    color: var(--muted-foreground);
    pointer-events: none;
    background: transparent;
}

.api-head {
    align-items: center;
    gap: 12px;
}

.api-head-metrics {
    display: flex;
    align-items: center;
    gap: 28px;
    margin-left: auto;
}

.api-kv {
    display: flex;
    flex-direction: column;
    gap: 1px;
    min-width: 52px;
}

.api-kv i {
    font-style: normal;
    font-size: 0.75rem;
    color: var(--muted-foreground);
}

.api-kv b {
    font-size: 0.9375rem;
    font-weight: 600;
    font-variant-numeric: tabular-nums;
    color: var(--foreground);
}

.api-kv b.ok {
    color: var(--success);
}

.api-kv b.bad {
    color: var(--danger);
}

.api-kv b.warn {
    color: var(--warning);
}

.api-caret {
    font-size: 1.15rem;
    line-height: 1;
    color: var(--subtle-foreground);
}

.api-url {
    display: flex;
    align-items: baseline;
    gap: 10px;
    padding: 2px 0 14px;
    font-size: 0.8125rem;
    color: var(--muted-foreground);
    flex-wrap: wrap;
}

.api-url code {
    font-family: var(--font-mono);
    font-size: 0.8125rem;
    color: var(--foreground);
    background: var(--muted);
    padding: 3px 8px;
    border-radius: 6px;
    word-break: break-all;
}

.api-metrics {
    padding: 2px 0 16px;
    gap: 28px;
}

.api-status-chip {
    display: inline-flex;
    align-items: center;
    height: 24px;
    padding: 0 10px;
    border: 0;
    border-radius: 8px;
    background: var(--muted);
    color: var(--muted-foreground);
    font-family: var(--font-mono);
    font-size: 0.75rem;
    cursor: pointer;
    transition: background 0.14s ease;
}

.api-status-chip:hover {
    background: var(--border);
}

.api-status-chip.c2xx {
    background: var(--success-soft);
    color: var(--success);
}

.api-status-chip.c3xx {
    background: var(--primary-soft);
    color: var(--primary);
}

.api-status-chip.c4xx {
    background: var(--warning-soft);
    color: var(--warning);
}

.api-status-chip.c5xx {
    background: var(--danger-soft);
    color: var(--danger);
}

.api-codes {
    flex-direction: row;
    flex-wrap: wrap;
    gap: 8px;
}

.api-sample .api-status-chip {
    height: 22px;
    padding: 0 8px;
    font-size: 0.6875rem;
}

/* ============ 总览重排：结论条 / 分布条 / 状态码 / 错误归类 ============ */
/* 去掉 hero 右上角的装饰光斑：与数据无关，还会压在「总请求数」上 */
.hero::after {
    display: none;
}

.hero {
    background: var(--card);
}

.hero-value.is-bad {
    color: var(--danger);
}

.hero-value.is-warn {
    color: var(--warning);
}

.hero-hint.is-bad {
    color: var(--danger);
}

/* 结论条：左侧色条与徽标随结论语气变化 */
.verdict {
    --tone: var(--muted-foreground);
    --tone-soft: var(--muted);
    display: flex;
    flex-direction: column;
    gap: 12px;
    padding: 16px 18px;
    border: 1px solid var(--border);
    border-left: 4px solid var(--tone);
    border-radius: 12px;
    background: var(--card);
}

.verdict[data-tone='ok'] {
    --tone: var(--success);
    --tone-soft: var(--success-soft);
}

.verdict[data-tone='warn'] {
    --tone: var(--warning);
    --tone-soft: var(--warning-soft);
}

.verdict[data-tone='bad'] {
    --tone: var(--danger);
    --tone-soft: var(--danger-soft);
}

.verdict-main {
    display: flex;
    align-items: flex-start;
    gap: 14px;
}

.verdict-badge {
    flex: none;
    display: inline-flex;
    align-items: center;
    height: 28px;
    padding: 0 12px;
    border-radius: 999px;
    background: var(--tone-soft);
    color: var(--tone);
    font-size: 0.875rem;
    font-weight: 700;
    white-space: nowrap;
}

.verdict-body {
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 3px;
}

.verdict-title {
    font-size: 1.0625rem;
    font-weight: 650;
    line-height: 1.5;
    color: var(--foreground);
}

.verdict-text {
    font-size: 0.875rem;
    color: var(--muted-foreground);
}

.goal-criteria {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
}

.goal-chip {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    height: 26px;
    padding: 0 10px;
    border-radius: 999px;
    border: 1px solid var(--border);
    font-size: 0.8125rem;
    font-variant-numeric: tabular-nums;
}

.goal-chip b {
    font-weight: 700;
}

.goal-chip em {
    font-style: normal;
    color: var(--muted-foreground);
}

.goal-chip.is-ok {
    color: var(--success);
    background: var(--success-soft);
    border-color: transparent;
}

.goal-chip.is-bad {
    color: var(--danger);
    background: var(--danger-soft);
    border-color: transparent;
}

.run-meta {
    display: flex;
    flex-wrap: wrap;
    gap: 6px 18px;
    padding-top: 10px;
    border-top: 1px dashed var(--border);
    font-size: 0.8125rem;
    color: var(--foreground);
}

.run-meta:empty {
    display: none;
}

.run-meta-item {
    display: inline-flex;
    gap: 6px;
    min-width: 0;
    max-width: 100%;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
}

.run-meta-item i {
    font-style: normal;
    color: var(--muted-foreground);
}

/* 分布条：请求构成 + 响应时间分位，各占一行里的一段 */
.strips {
    display: grid;
    grid-template-columns: minmax(0, 4fr) minmax(0, 7fr);
    gap: 12px;
}

.strip {
    padding: 12px 16px;
    border: 1px solid var(--border);
    border-radius: 12px;
    background: var(--card);
}

.strip-title {
    margin-bottom: 8px;
    font-size: 0.8125rem;
    font-weight: 600;
    color: var(--muted-foreground);
}

.strip-cells {
    display: grid;
    grid-auto-flow: column;
    grid-auto-columns: minmax(0, 1fr);
    gap: 8px;
}

.strip-cell {
    display: flex;
    flex-direction: column;
    gap: 2px;
    min-width: 0;
}

.strip-cell i {
    font-style: normal;
    font-size: 0.75rem;
    color: var(--subtle-foreground);
}

.strip-cell b {
    font-size: 1.125rem;
    font-weight: 650;
    letter-spacing: -0.01em;
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
}

.strip-cell b.success {
    color: var(--success);
}

.strip-cell b.error {
    color: var(--danger);
}

.strip-cell b.warn {
    color: var(--warning);
}

.strip-cell.is-key i {
    color: var(--foreground);
    font-weight: 600;
}

/* 趋势：两张图上下排列，吞吐图矮一些 */
.chart.chart-short {
    height: 240px;
}

.chart-gap {
    margin-top: 12px;
}

/* 图下方的一行汇总 */
.run-trend {
    margin-top: 10px;
}

.rt-title {
    font-size: 0.8125rem;
    font-weight: 600;
    margin-bottom: 6px;
}

.bp-rule {
    margin-top: 6px;
    font-size: 0.75rem;
    color: var(--muted-foreground);
}

.rt-title.is-bad {
    color: var(--danger);
}

.rt-cells {
    display: grid;
    grid-template-columns: repeat(3, minmax(0, 1fr));
    gap: 8px;
}

.rt-cell {
    border: 1px solid var(--border);
    border-radius: 8px;
    padding: 6px 10px;
    font-variant-numeric: tabular-nums;
}

.rt-cell.is-bad {
    border-color: var(--danger);
    background: var(--danger-soft);
}

.rt-cell.is-good {
    border-color: var(--success);
    background: var(--success-soft);
}

.rt-head {
    display: flex;
    justify-content: space-between;
    font-size: 0.75rem;
}

.rt-label {
    color: var(--muted-foreground);
}

.rt-change {
    font-weight: 600;
}

.rt-cell.is-bad .rt-change {
    color: var(--danger);
}

.rt-cell.is-good .rt-change {
    color: var(--success);
}

.rt-spark {
    display: block;
    width: 100%;
    margin: 2px 0;
}

.rt-line {
    fill: none;
    stroke: var(--muted-foreground);
    stroke-width: 1.5;
    vector-effect: non-scaling-stroke;
}

.rt-base {
    stroke: var(--muted-foreground);
    stroke-width: 1;
    vector-effect: non-scaling-stroke;
    stroke-dasharray: 3 3;
    opacity: 0.6;
}

.rt-dot {
    stroke: var(--foreground);
    stroke-width: 7;
    stroke-linecap: round;
    vector-effect: non-scaling-stroke;
}

.rt-dot.is-bad {
    stroke: var(--danger);
}

.rt-dot.is-good {
    stroke: var(--success);
}

.rt-foot {
    font-size: 0.6875rem;
    color: var(--muted-foreground);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
}

.slow-list {
    display: flex;
    flex-direction: column;
    gap: 4px;
}

.slow-row {
    border: 1px solid var(--border);
    border-radius: 8px;
    padding: 6px 10px;
}

.slow-row summary {
    display: grid;
    grid-template-columns: 32px 84px minmax(80px, 1fr) minmax(120px, 1.2fr) auto;
    align-items: center;
    gap: 10px;
    cursor: pointer;
    list-style: none;
    font-size: 0.8125rem;
    font-variant-numeric: tabular-nums;
}

.slow-row summary::-webkit-details-marker {
    display: none;
}

.slow-rank {
    color: var(--muted-foreground);
}

.slow-dur {
    font-weight: 600;
    text-align: right;
}

.slow-dur.is-bad {
    color: var(--danger);
}

.slow-bar .seg-bar {
    margin-bottom: 0;
}

.slow-api {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
}

.slow-meta {
    color: var(--muted-foreground);
    white-space: nowrap;
}

.slow-body {
    padding: 8px 0 4px 42px;
    font-size: 0.75rem;
}

.slow-phases {
    color: var(--muted-foreground);
    margin-bottom: 6px;
}

.slow-block {
    margin-top: 6px;
}

.slow-label {
    font-weight: 600;
    color: var(--muted-foreground);
}

.slow-block pre {
    margin: 2px 0 0;
    padding: 6px 8px;
    border-radius: 6px;
    background: var(--muted);
    white-space: pre-wrap;
    word-break: break-all;
    max-height: 160px;
    overflow: auto;
}

.err-lane-foot {
    display: flex;
    flex-direction: column;
    gap: 4px;
    padding: 6px 8px 2px;
    font-size: 0.75rem;
    font-variant-numeric: tabular-nums;
}

.err-lane-row {
    display: flex;
    align-items: baseline;
    gap: 8px;
    min-width: 0;
}

.err-lane-msg {
    flex: 0 1 auto;
    max-width: 40%;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-family: var(--font-mono, ui-monospace, monospace);
    color: var(--foreground);
}

.err-lane-meta {
    flex: 1 1 auto;
    color: var(--muted-foreground);
}

.chart-foot {
    padding: 4px 8px 2px;
    color: var(--muted-foreground);
    font-size: 0.75rem;
    font-variant-numeric: tabular-nums;
}

/* 断言通过率：区块顶部一行汇总 + 每个接口里逐条断言 */
.api-checks-foot {
    margin: 0 0 10px;
    padding: 8px 12px;
    border-radius: 8px;
    background: var(--muted);
    color: var(--muted-foreground);
    font-size: 0.8125rem;
    font-variant-numeric: tabular-nums;
}

.api-checks-foot a {
    color: var(--primary);
    text-decoration: none;
    border-bottom: 1px dashed currentColor;
}

.api-checks-foot b.ok { color: var(--success); }
.api-checks-foot b.bad { color: var(--danger); }

.api-checks {
    display: flex;
    flex-direction: column;
    gap: 6px;
}

.api-check-row {
    display: grid;
    grid-template-columns: minmax(0, 1fr) 84px 84px 150px;
    align-items: center;
    gap: 10px;
    font-size: 0.8125rem;
    font-variant-numeric: tabular-nums;
}

.api-check-name {
    font-family: var(--font-mono);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
}

.api-check-row .bad { color: var(--danger); font-weight: 600; }
.api-check-row .ok { color: var(--success); }

.api-check-rate {
    display: flex;
    align-items: center;
    gap: 8px;
}

.api-check-bar {
    flex: 1;
    height: 6px;
    border-radius: 3px;
    background: var(--danger-soft);
    overflow: hidden;
}

.api-check-bar i {
    display: block;
    height: 100%;
    background: var(--success);
}

.api-check-head {
    color: var(--subtle-foreground);
    font-size: 0.75rem;
}

/* 图右上角的小下拉：切换同一张图的指标 */
.chart-tool {
    position: absolute;
    top: 4px;
    right: 8px;
    z-index: 2;
    height: 24px;
    padding: 0 22px 0 8px;
    font-size: 0.7rem;
}

/* 状态码 / 错误归类并排 */
.split {
    display: grid;
    grid-template-columns: minmax(0, 2fr) minmax(0, 3fr);
    gap: 28px;
}

.split-cell {
    min-width: 0;
}

.seg-bar {
    display: flex;
    gap: 2px;
    height: 10px;
    margin-bottom: 12px;
    border-radius: 999px;
    overflow: hidden;
    background: var(--muted);
}

.seg {
    flex-basis: 0;
    min-width: 4px;
    background: var(--muted-foreground);
}

.seg.c2xx,
.code-dot.c2xx {
    background: var(--success);
}

.seg.c3xx,
.code-dot.c3xx {
    background: #3b82f6;
}

.seg.c4xx,
.code-dot.c4xx {
    background: var(--warning);
}

.seg.c5xx,
.code-dot.c5xx {
    background: var(--danger);
}

.apdex {
    display: flex;
    flex-direction: column;
    gap: 12px;
}

.apdex-head {
    display: flex;
    align-items: baseline;
    gap: 12px;
}

.apdex-score {
    font-size: 2.25rem;
    font-weight: 700;
    line-height: 1;
    font-variant-numeric: tabular-nums;
}

.apdex-rating {
    padding: 2px 10px;
    border-radius: 999px;
    font-size: 0.8125rem;
    font-weight: 600;
    background: var(--muted);
    color: var(--muted-foreground);
}

.apdex-rating.good { background: var(--success-soft); color: var(--success); }
.apdex-rating.warn { background: var(--warning-soft); color: var(--warning); }
.apdex-rating.bad { background: color-mix(in oklab, var(--danger) 14%, transparent); color: var(--danger); }

.seg.apdex-s, .code-dot.apdex-s { background: var(--success); }
.seg.apdex-t, .code-dot.apdex-t { background: var(--warning); }
.seg.apdex-f, .code-dot.apdex-f { background: var(--danger); }

.phases {
    display: flex;
    flex-direction: column;
    gap: 12px;
}

.phase-verdict.bad {
    color: var(--danger);
}

.phase-verdict.good {
    color: var(--success);
}

.phase-verdict {
    font-size: 0.9375rem;
    font-weight: 600;
}

/* 与顶部结论一字不差的区块结论：顶部已经说了，这里不再重复 */
.phase-verdict.is-repeat {
    display: none !important;
}

.evidence-head {
    cursor: pointer;
    list-style: none;
}

.evidence-head::-webkit-details-marker {
    display: none;
}

.evidence-head::before {
    content: "›";
    display: inline-block;
    width: 12px;
    color: var(--muted-foreground);
    transition: transform 0.15s;
}

details[open] > .evidence-head::before {
    transform: rotate(90deg);
}

td.cell-ms.is-slow {
    color: var(--danger);
    font-weight: 600;
}

td.cell-api {
    max-width: 160px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
}

.api-insights {
    display: flex;
    flex-wrap: wrap;
    gap: 10px;
    margin-bottom: 12px;
}

.api-insights:empty {
    display: none;
}

.api-insight {
    display: flex;
    min-width: 0;
    flex: 1 1 220px;
    flex-direction: column;
    gap: 2px;
    border: 1px solid var(--border);
    border-radius: 10px;
    background: var(--card);
    padding: 10px 12px;
    text-align: left;
    cursor: pointer;
    color: var(--foreground);
}

.api-insight:hover {
    border-color: var(--primary);
}

.api-insight i {
    font-style: normal;
    font-size: 12px;
    color: var(--muted-foreground);
}

.api-insight b {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: 14px;
}

.api-insight span {
    font-size: 13px;
    font-variant-numeric: tabular-nums;
}

.api-insight.bad span {
    color: var(--danger);
}

.api-check {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    font-size: 13px;
    color: var(--muted-foreground);
    white-space: nowrap;
}

.api-share {
    position: absolute;
    left: 0;
    right: 0;
    bottom: 0;
    height: 2px;
    background: transparent;
}

.api-share i {
    display: block;
    height: 100%;
    border-radius: 2px;
    background: var(--primary);
    opacity: 0.55;
}

.api-kv b.bad {
    color: var(--danger);
}

.target-charts {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(360px, 1fr));
    gap: 12px;
    margin-top: 12px;
}

.target-chart {
    height: 170px;
    border: 1px solid var(--border);
    border-radius: 10px;
    padding-top: 8px;
}

.node-box {
    margin-top: 20px;
}

.node-box .phase-verdict {
    margin-bottom: 8px;
}

.target-table td,
.target-table th {
    white-space: nowrap;
}

.corr-high {
    color: var(--danger);
    font-weight: 600;
}

.corr-neg {
    color: var(--primary);
    font-weight: 600;
}

.target-flag {
    border-radius: 999px;
    background: var(--danger-soft);
    padding: 0 6px;
    font-size: 11px;
    color: var(--danger);
}

.knee-note {
    margin: 0 0 12px;
    font-size: 0.875rem;
}

.kv-row.kv-pair {
    grid-template-columns: minmax(0, 1fr) auto;
}

.phases .kv-rows {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(220px, 1fr));
    gap: 6px 24px;
}

.seg.ph-blocked, .code-dot.ph-blocked { background: #a855f7; }
.seg.ph-dns, .code-dot.ph-dns { background: #06b6d4; }
.seg.ph-connect, .code-dot.ph-connect { background: #3b82f6; }
.seg.ph-tls, .code-dot.ph-tls { background: #6366f1; }
.seg.ph-send, .code-dot.ph-send { background: #14b8a6; }
.seg.ph-wait, .code-dot.ph-wait { background: var(--warning); }
.seg.ph-receive, .code-dot.ph-receive { background: var(--success); }

.apdex-note {
    font-size: 0.8125rem;
    color: var(--muted-foreground);
    line-height: 1.6;
}

.kv-rows {
    display: flex;
    flex-direction: column;
}

.kv-row {
    display: grid;
    grid-template-columns: 10px minmax(0, 1fr) auto 64px;
    align-items: center;
    gap: 10px;
    padding: 7px 2px;
    border-bottom: 1px solid var(--border);
    font-size: 0.875rem;
    font-variant-numeric: tabular-nums;
}

.kv-row:last-child {
    border-bottom: 0;
}

.code-dot {
    width: 8px;
    height: 8px;
    border-radius: 50%;
    background: var(--muted-foreground);
}

.kv-key {
    font-family: var(--font-mono);
    font-weight: 600;
}

.kv-val {
    font-weight: 600;
}

.kv-pct {
    text-align: right;
    color: var(--muted-foreground);
}

.error-list {
    display: flex;
    flex-direction: column;
    gap: 10px;
}

.err-row {
    display: flex;
    flex-direction: column;
    gap: 5px;
}

.err-head {
    display: flex;
    align-items: baseline;
    justify-content: space-between;
    gap: 12px;
}

.err-msg {
    min-width: 0;
    font-size: 0.875rem;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
}

.err-count {
    flex: none;
    font-size: 0.875rem;
    font-weight: 650;
    font-variant-numeric: tabular-nums;
    color: var(--danger);
}

.err-count em {
    margin-left: 8px;
    font-style: normal;
    font-weight: 400;
    color: var(--muted-foreground);
}

.err-bar {
    height: 4px;
    border-radius: 999px;
    background: var(--muted);
    overflow: hidden;
}

.err-bar span {
    display: block;
    height: 100%;
    border-radius: inherit;
    background: var(--danger);
}

.list-empty {
    padding: 18px 0;
    font-size: 0.875rem;
    color: var(--muted-foreground);
}

.list-empty.ok {
    color: var(--success);
}

.list-more {
    font-size: 0.8125rem;
    color: var(--muted-foreground);
}

/* API 行的表头是 <button>：不重置会保留浏览器默认的灰底边框，且宽度只包住内容 */
button.api-head {
    width: 100%;
    border: 0;
    background: transparent;
    color: inherit;
    font: inherit;
    text-align: left;
}

.api-item.has-failure .api-method {
    box-shadow: inset 3px 0 0 var(--danger);
}

@media (max-width: 1100px) {
    .strips,
    .split {
        grid-template-columns: 1fr;
    }
}

@media (max-width: 860px) {
    .strip-cells {
        grid-auto-flow: row;
        grid-template-columns: repeat(4, minmax(0, 1fr));
    }

    .verdict-main {
        flex-direction: column;
        gap: 8px;
    }
}

/* 报告未带明细：隐藏筛选、页签与表头，只保留说明文字 */
#detailsSection.is-empty .toolbar,
#detailsSection.is-empty .tabs,
#detailsSection.is-empty thead,
#detailsSection.is-empty .pagination,
#detailsSection.is-empty #details-hint {
    display: none !important;
}

#detailsSection.is-empty .table-empty {
    padding: 14px 0 4px;
    text-align: left;
}

/* ============ 区块导航 / 提示 / 可点击行 ============ */
/* overflow: hidden 会让内部 sticky 失效，改为 clip：仍裁掉圆角外的内容，但不建立滚动容器 */
.container {
    overflow: clip;
}

.report-nav {
    position: sticky;
    top: 0;
    z-index: 20;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    padding: 8px 24px;
    border-bottom: 1px solid var(--border);
    background: color-mix(in oklab, var(--card) 88%, transparent);
    backdrop-filter: saturate(1.4) blur(8px);
}

.report-nav-links {
    display: flex;
    gap: 4px;
    overflow-x: auto;
    scrollbar-width: none;
}

.report-nav-links a {
    flex: none;
    padding: 5px 10px;
    border-radius: 7px;
    font-size: 0.8125rem;
    color: var(--muted-foreground);
    text-decoration: none;
    transition: background 0.14s ease, color 0.14s ease;
}

.report-nav-links a:hover {
    background: var(--muted);
    color: var(--foreground);
    text-decoration: none;
}

.report-nav-links a.is-active {
    background: var(--primary-soft);
    color: var(--foreground);
    font-weight: 600;
}

/* 锚点跳转时给吸顶导航留出位置 */
.metrics-shell,
.section,
.api-item {
    scroll-margin-top: 56px;
}

.is-link {
    cursor: pointer;
    border-radius: 6px;
    transition: background 0.14s ease;
}

.kv-row.is-link:hover,
.err-row.is-link:hover {
    background: var(--muted);
}

.err-row.is-link {
    padding: 6px 6px;
    margin: 0 -6px;
}

.is-link:focus-visible {
    outline: 2px solid var(--ring);
    outline-offset: 1px;
}

.report-toast {
    position: fixed;
    right: 24px;
    bottom: 24px;
    z-index: 50;
    padding: 9px 14px;
    border-radius: 9px;
    background: var(--foreground);
    color: var(--background);
    font-size: 0.875rem;
    box-shadow: var(--shadow-md);
    opacity: 0;
    transform: translateY(6px);
    pointer-events: none;
    transition: opacity 0.18s ease, transform 0.18s ease;
}

.report-toast.show {
    opacity: 1;
    transform: none;
}

.report-toast.is-bad {
    background: var(--danger);
    color: #fff;
}

@media (prefers-reduced-motion: reduce) {
    * {
        scroll-behavior: auto !important;
        transition: none !important;
    }
}

@media (max-width: 860px) {
    .report-nav {
        padding: 6px 12px;
    }
}
`
