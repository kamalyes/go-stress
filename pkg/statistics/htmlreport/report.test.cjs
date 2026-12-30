// Run with node --test report.test.cjs. Exercise the embedded script without a browser.
const { test } = require('node:test')
const assert = require('node:assert/strict')
const vm = require('node:vm')
const fs = require('node:fs')
const script = fs.readFileSync(__dirname + '/report.js', 'utf8')

function page(search, local = false) {
  const requests = []
  let stream
  const ctx = {
    IS_REALTIME_PLACEHOLDER: true, LOCAL_DETAILS_PLACEHOLDER: local,
    SSE_STREAM_URL_PLACEHOLDER: '/api/v1/stream?scope=report',
    URLSearchParams, location: { search },
    document: { addEventListener() {}, getElementById() { return null } },
    EventSource: class { constructor(url) { stream = this; this.url = url } },
    fetch(url) {
      return new Promise(resolve => requests.push({
        url, reply: data => resolve({ json: () => data }),
      }))
    },
  }
  ctx.window = ctx
  vm.runInNewContext(script, ctx)
  ctx.updateMetrics = ctx.updateCharts = ctx.updatePaginationControls = ctx.updateTabCounts = () => {}
  ctx.connectSSE()
  ctx.loadDetails()
  return { requests, stream, ctx, frame: task_id =>
    stream.onmessage({ data: JSON.stringify({ task_id, total_requests: 5 }) }) }
}

test('aggregate follows SSE even when totals match and ignores late results', async () => {
  const { requests, frame, ctx, stream } = page('')
  frame('')
  assert.equal(requests.length, 0)
  frame('a')
  frame('b')
  assert.match(requests[0].url, /task_id=a$/)
  assert.match(requests[1].url, /task_id=b$/)
  assert.doesNotMatch(stream.url, /task_id/)
  requests[1].reply({ total_requests: 5 })
  requests[0].reply({ total_requests: 99 })
  await new Promise(setImmediate)
  assert.equal(ctx.realtimeStats.total_requests, 5)
})

test('explicit task, node and local report retain their own scopes', () => {
  const pinned = page('?task_id=pinned')
  pinned.frame('other')
  assert.match(pinned.stream.url, /task_id=pinned$/)
  assert.match(pinned.requests.at(-1).url, /task_id=pinned$/)
  assert.match(page('?slave_id=s1').requests[0].url, /slave_id=s1$/)
  assert.doesNotMatch(page('', true).requests[0].url, /task_id|slave_id/)
})

test('short samples retain millisecond precision and do not request chart libraries', () => {
  const { ctx } = page('')
  assert.equal(ctx.fmtSec(0.007314), '7.314ms')
  const trend = { style: {}, classList: { toggle() {} }, querySelector: () => ({}) }
  ctx.document.getElementById = () => trend
  ctx.ensureCharts({ total_requests: 8, is_completed: true })
  assert.equal(trend.hidden, true)
})

test('node rankings use numeric values, limit visible rows and escape node names', () => {
  const { ctx } = page('')
  const nodes = Array.from({length: 12}, (_, i) => ({ requests: String(i) }))
  const ranked = ctx.rankNodes(nodes, 'requests')
  assert.equal(ranked.length, 6)
  assert.equal(ranked[0].requests, '11')
  assert.equal(nodes[0].requests, '0')
  const bars = ctx.metricBars([{ label: '<tag>', value: 0 }], ctx.fmtInt)
  assert.doesNotMatch(bars, /<tag>|NaN|Infinity/)
})

test('preview uses real series for lines and never treats slowest samples as a timeline', () => {
  const { ctx } = page('')
  const short = ctx.trendPreview({ slow_samples: [{ duration_ms: 0.42, api: '<tag>' }] })
  assert.match(short, /href="#slowSection"/)
  assert.doesNotMatch(short, /polyline|<tag>/)
  const lines = ctx.trendPreview({ timeseries: { points: [{ qps: 0, p95: 0 }, { qps: 5, p95: 12 }] } })
  assert.equal(lines.match(/<polyline/g).length, 2)
  assert.doesNotMatch(lines, /NaN|Infinity/)
})

test('range metrics weight averages by requests and locate window peaks, not averaged percentiles', () => {
  const { ctx } = page('')
  const points = [
    {req: 2, avg: 50, p95: 90, err: 2},
    {req: '3', avg: 2, qps: 3, err: '1', p95: 5, api:[{name:'a', req:3, err:1, p95:5}]},
    {req: 1, avg: 10, qps: 1, err: 1, p95: 10, api:[{name:'a', req:1, err:1, p95:10}]},
    {req: 0, avg: 0, p95: 0},
  ]
  const r = ctx.analyzeRange(points, 1, 3)
  assert.equal(r.avg, 4)
  assert.equal(r.peak, 1)
  assert.equal(r.slow, 2)
  assert.equal(r.longest, 2)
  assert.equal(r.failed, 2)
  assert.equal(r.apis[0].requests, 4)
  assert.equal(r.apis[0].at, 2)
  assert.equal(ctx.analyzeRange(points, 3, 3).avg, null)
  assert.equal(ctx.rangeCSV(points, 1, 2).split('\r\n').length, 3)
})

test('local fallback uses the full report and excludes unrelated URL parameters', () => {
  const {ctx} = page('?token=secret&task_id=task1')
  Object.assign(ctx.location, {protocol:'https:', origin:'https://example.org', pathname:'/realtime'})
  const data = {is_completed:true, run_id:'r1', total_requests:10, success_requests:10,
    success_rate:100, failed_requests:0, qps:50, node_stats:[{id:'a|b', requests:10}],
    timeseries:{points:[{t:1,req:6,p95:2,avg:1},{t:2,req:4,p95:5,avg:3}]}}
  const summary = ctx.localSummary(data)
  assert.match(summary, /短时折算/)
  assert.match(summary, /未设置验收标准/)
  assert.match(summary, /a\\\|b/)
  assert.match(summary, /task_id=task1/)
  assert.doesNotMatch(summary, /secret|目标达成/)
  assert.match(summary, /10 次请求/)
})

test('local conclusion distinguishes no samples, failed thresholds and request errors', () => {
  const {ctx} = page('')
  const empty = ctx.localSummary({is_completed:true,total_requests:0})
  assert.match(empty,/没有完成任何请求/)
  assert.doesNotMatch(empty,/成功率|复测建议/)
  const summary = ctx.localSummary({is_completed:true,total_requests:120,failed_requests:2,
    errors:{timeout:2},p95_latency:0.831,
    thresholds:[{metric:'P95',condition:'<0.8',passed:false,actual:0.831}]})
  assert.match(summary,/1 项指标未达标/)
  assert.match(summary,/实际 0\.831/)
  assert.match(summary,/0\.831ms/)
  assert.match(summary,/2 次错误 · timeout/)
  assert.doesNotMatch(summary,/未设置验收标准/)
})

test('MCP summaries only use the matching completed server report', () => {
  const {ctx} = page('')
  const data = {run_id:'run-1', is_completed:true}
  const url = {protocol:'https:', pathname:'/runs/run-1/index.html'}
  assert.equal(ctx.reportSummaryRun(data,url),'run-1')
  assert.equal(ctx.reportSummaryRun({...data,run_id:'run-2'},url),'')
  assert.equal(ctx.reportSummaryRun({...data,is_completed:false},url),'')
  assert.equal(ctx.reportSummaryRun(data,{...url,protocol:'file:'}),'')
})

test('Markdown preview renders report tables and keeps raw HTML inert', () => {
  const {ctx} = page('')
  const html = ctx.summaryMarkdownHTML([
    '## 复盘', '> **验收**', '- `P95`', '', '| 节点 | 请求 |',
    '| --- | ---: |', '| a\\|b | 123 |', '<img src=x onerror=alert(1)>',
    '```html', '<script>alert(1)</script>', '```'
  ].join('\n'))
  assert.match(html, /<h2>复盘<\/h2>/)
  assert.match(html, /<blockquote><strong>验收/)
  assert.match(html, /<li><code>P95/)
  assert.match(html, /<table>.*a\|b.*text-align:right">123/)
  assert.doesNotMatch(html, /<img|<script/)
})

test('one review per report keeps edits without format or selection modes', () => {
  const {ctx} = page('')
  const report = {}
  const record = ctx.summaryRecord(report)
  record.draft = '已修改'
  assert.equal(ctx.summaryRecord(report).draft,'已修改')
  assert.equal(ctx.summaryRecord({}).draft,null)
  const html = fs.readFileSync(__dirname + '/report.html','utf8')
  const dialog = html.split('id="summaryDialog"')[1].split('</dialog>')[0]
  assert.doesNotMatch(dialog, /<select|群聊|纯文本|Markdown/)
  assert.match(dialog,/id="summaryConfirm"/)
})

test('peak review ignores idle windows, preserves neighbors and identifies the highest API P95', () => {
  const {ctx} = page('')
  const points = [
    {t:10,req:0,p95:99},
    {t:11,req:7,p95:1.23},
    {t:12,req:8,p95:5,api:[{name:'a',req:4,p95:2},{name:'b',req:4,p95:5}]},
    {t:13,req:8,p95:0.81},
  ]
  const peak = ctx.reviewPeak(points)
  assert.equal(peak.index,2)
  assert.equal(peak.time,'+2 秒')
  assert.equal(peak.api.name,'b')
  assert.equal(peak.nearby.length,3)
  assert.equal(ctx.reviewPeak(points.slice(0,3)),null)
  const summary = ctx.localSummary({total_requests:23,is_completed:true,timeseries:{points}})
  assert.match(summary,/前一窗口 P95 为 1.23ms，后一窗口为 0.81ms/)
  assert.match(summary,/P95 最高的接口为 b/)
  assert.doesNotMatch(summary,/99ms/)
})

test('short tests disclose estimated percentiles above the measured maximum', () => {
  const {ctx} = page('')
  const summary = ctx.localSummary({total_requests:8,is_completed:true,qps:8000,p95_latency:0.631,max_latency:0.62825})
  assert.match(summary,/分位数为估算值/)
  assert.match(summary,/延长持续施压时间/)
  assert.doesNotMatch(summary,/延迟峰值/)
})

test('local review stays selected across page reloads until retry or report revision', () => {
  const {ctx} = page('')
  const storage = new Map()
  ctx.localStorage = {getItem:k=>storage.get(k),setItem:(k,v)=>storage.set(k,v),removeItem:k=>storage.delete(k)}
  const data = {total_requests:600, errors:{private:'data'}}
  const marker = ctx.localReviewMarker('run1', data, 'v1')
  assert.equal(marker.active(),false)
  marker.set(true)
  assert.equal(ctx.localReviewMarker('run1', {...data}, 'v1').active(),true)
  assert.equal(ctx.localReviewMarker('run2', data, 'v1').active(),false)
  assert.equal(ctx.localReviewMarker('run1', data, 'v2').active(),false)
  assert.doesNotMatch([...storage.values()][0],/private/)
  marker.set(false)
  assert.equal(marker.active(),false)
})
