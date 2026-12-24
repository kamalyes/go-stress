// Go-Stress 报告脚本
console.log('========== 报告脚本已加载 ==========');
console.log('当前时间:', new Date().toLocaleString());

// ============ 元素ID常量 ============
const ELEMENT_IDS = {
  // 指标卡片
  TOTAL_REQUESTS: 'total-requests',
  SUCCESS_REQUESTS: 'success-requests',
  FAILED_REQUESTS: 'failed-requests',
  SKIPPED_REQUESTS: 'skipped-requests',
  SUCCESS_RATE: 'success-rate',
  QPS: 'qps',
  AVG_DURATION: 'avg-duration',
  MIN_DURATION: 'min-duration',
  MAX_DURATION: 'max-duration',
  P50: 'p50',
  P90: 'p90',
  P95: 'p95',
  P99: 'p99',
  ELAPSED: 'elapsed',
  TEST_DURATION: 'test-duration',
  
  // 目标闸门
  GOAL_BANNER: 'goal-banner',

  // 失败证据链
  EVIDENCE_SECTION: 'evidenceSection',
  EVIDENCE_LIST: 'evidence-list',
  EVIDENCE_FILTER: 'evidenceFilter',
  EVIDENCE_COUNT: 'evidenceCount',

  // 容器元素
  FILE_LOADER: 'fileLoader',
  METRICS_GRID: 'metricsGrid',
  FILE_NAME: 'fileName',
  DETAILS_TBODY: 'details-tbody',
  
  // Tab标签
  TAB_ALL: 'tab-all',
  TAB_SUCCESS: 'tab-success',
  TAB_FAILED: 'tab-failed',
  TAB_SKIPPED: 'tab-skipped',
  COUNT_ALL: 'count-all',
  COUNT_SUCCESS: 'count-success',
  COUNT_FAILED: 'count-failed',
  COUNT_SKIPPED: 'count-skipped',
  
  // 筛选器
  SEARCH_PATH: 'searchPath',
  METHOD_FILTER: 'methodFilter',
  STATUS_FILTER: 'statusFilter',
  DURATION_FILTER: 'durationFilter',
  
  // 分页
  PAGINATION: 'pagination',
  CURRENT_PAGE: 'currentPage',
  TOTAL_PAGES: 'totalPages',
  TOTAL_RECORDS: 'totalRecords',
  PAGE_SIZE_SELECT: 'pageSizeSelect',
  FIRST_BTN: 'firstBtn',
  PREV_BTN: 'prevBtn',
  NEXT_BTN: 'nextBtn',
  LAST_BTN: 'lastBtn',
  
  // 控制按钮（实时模式）
  PAUSE_BTN: 'pauseBtn',
  STOP_BTN: 'stopBtn',
  STATUS_TEXT: 'statusText',
  STATUS_DOT: 'statusDot',
  
  // 图表
  DURATION_CHART: 'durationChart',
  QPS_CHART: 'qpsChart'
};

// ============ Tab名称常量 ============
const TAB_NAMES = {
  ALL: 'all',
  SUCCESS: 'success',
  FAILED: 'failed',
  SKIPPED: 'skipped'
};

// ============ 验证状态常量 ============
const VERIFY_STATUS = {
  SKIPPED: {
    color: '#6c757d',
    bg: '#f8f9fa',
    border: '#dee2e6',
    text: '未执行',
    icon: '⏭',
    class: 'status-warning'
  },
  SUCCESS: {
    color: '#38ef7d',
    bg: '#f0fdf4',
    border: '#86efac',
    text: '验证通过',
    icon: '✓',
    class: 'status-success'
  },
  FAILED: {
    color: '#f45c43',
    bg: '#fff5f5',
    border: '#feb2b2',
    text: '验证失败',
    icon: '✗',
    class: 'status-error'
  }
};

// ============ 协议图标和样式映射 ============
const PROTOCOL_STYLES = {
  http: { icon: '🌐', class: 'protocol-http', name: 'HTTP' },
  https: { icon: '🔒', class: 'protocol-https', name: 'HTTPS' },
  grpc: { icon: '⚡', class: 'protocol-grpc', name: 'gRPC' },
  websocket: { icon: '📡', class: 'protocol-websocket', name: 'WebSocket' },
  ws: { icon: '📡', class: 'protocol-websocket', name: 'WebSocket' },
  wss: { icon: '🔐', class: 'protocol-wss', name: 'WebSocket (Secure)' }
};

// ============ HTTP 方法样式映射 (Swagger风格) ============
const HTTP_METHOD_STYLES = {
  GET: 'http-method-get',
  POST: 'http-method-post',
  PUT: 'http-method-put',
  DELETE: 'http-method-delete',
  PATCH: 'http-method-patch',
  HEAD: 'http-method-head',
  OPTIONS: 'http-method-options'
};

// ============ 控制状态常量 ============
const CONTROL_STATUS = {
  RUNNING: {
    pauseBtn: { text: '⏸ 暂停', bg: '#ffc107', color: '#333' },
    statusText: '实时监控中',
    statusDot: { bg: '#38ef7d', animation: 'pulse 2s infinite' }
  },
  PAUSED: {
    pauseBtn: { text: '▶ 恢复', bg: '#28a745', color: 'white' },
    statusText: '已暂停',
    statusDot: { bg: '#ffc107', animation: 'none' }
  },
  STOPPED: {
    statusText: '已停止',
    statusDot: { bg: '#dc3545', animation: 'none' }
  }
};

// ============ API 端点常量 ============
const API_ENDPOINTS = {
  PAUSE: '/api/pause',
  RESUME: '/api/resume',
  STOP: '/api/stop'
};

// ============ 格式化常量 ============
const FORMAT_CONFIG = {
  DECIMAL_PLACES: 2,           // 小数位数
  BYTES_UNIT: 1024,           // 字节单位换算基数
  MS_TO_NS: 1000000,          // 毫秒转纳秒
  MS_TO_SEC: 1000,            // 毫秒转秒
  RESPONSE_TRUNCATE: 2000,    // 响应内容截断长度
  DEFAULT_PAGE_SIZE: 20       // 默认分页大小
};

// ============ 文件大小单位 ============
const SIZE_UNITS = ['B', 'KB', 'MB', 'GB', 'TB'];

// 格式化 HTTP 方法为带样式的标签
function formatHttpMethod(method) {
  if (!method) return '<span class="http-method http-method-default">N/A</span>';
  const upperMethod = method.toUpperCase();
  const className = HTTP_METHOD_STYLES[upperMethod] || 'http-method-default';
  return '<span class="http-method ' + className + '">' + upperMethod + '</span>';
}

let durationChart;
const isRealtime = (typeof IS_REALTIME_PLACEHOLDER !== 'undefined' && IS_REALTIME_PLACEHOLDER) || false;
const jsonFilename = "JSON_FILENAME_PLACEHOLDER" || "index.json";
let serverTotal = 0; // 服务器返回的真实总数（用于实时模式分页显示）

// 从 URL 获取参数
const urlParams = new URLSearchParams(window.location.search);
const slaveId = urlParams.get('slave_id') || ''; // 分布式模式下的 slave_id
const taskId = urlParams.get('task_id') || ''; // 分布式模式下的 task_id
const realtimeUrl = urlParams.get('realtime_url') || ''; // Slave 实时报告服务器地址（如 http://localhost:8088）

// hasDirectDetails 当前页面所在服务是否直接持有请求明细
//
// 单机与 Slave 的实时服务器自带 /api/details；Master 控制台的聚合视图没有逐条明细，
// 只有带 slave_id 的节点视图才通过 Master 代理或节点 realtime_url 拉到明细
// 不能用「没有 slave_id」反推聚合视图：单机实时页面同样没有 slave_id
const hasDirectDetails =
  (typeof LOCAL_DETAILS_PLACEHOLDER !== 'undefined' && LOCAL_DETAILS_PLACEHOLDER) || false;
const isAggregateRealtime = isRealtime && !hasDirectDetails && !slaveId;
// aggregateHasDetails 聚合视图带了 task_id 时，Master 会向该任务的各节点扇出查询明细
// 只有既无 slave_id 又无 task_id 的聚合页才真的取不到逐条明细
const aggregateHasDetails = isAggregateRealtime && !!taskId;
const aggregateNoDetails = isAggregateRealtime && !taskId;

console.log('运行模式:', isRealtime ? '实时模式' : '静态模式');
if (slaveId) {
  console.log('Slave ID:', slaveId);
}
if (realtimeUrl) {
  console.log('实时报告服务器:', realtimeUrl);
}

// 全局变量存储所有数据
let allDetailsData = [];
// 允许从任务详情页带 ?tab=failed 直达失败明细 | EN ?tab=failed opens the failed tab directly
let currentTab = Object.values(TAB_NAMES).includes(urlParams.get('tab')) ? urlParams.get('tab') : TAB_NAMES.ALL;
let currentPage = 1;
let pageSize = FORMAT_CONFIG.DEFAULT_PAGE_SIZE;
let filteredData = [];
let isPaused = false;

// ============ 全局函数（供HTML内联调用） ============
// 控制函数（暂停/恢复/停止）
window.togglePause = function() {
  const endpoint = isPaused ? API_ENDPOINTS.RESUME : API_ENDPOINTS.PAUSE;
  const pauseBtn = document.getElementById(ELEMENT_IDS.PAUSE_BTN);
  const statusText = document.getElementById(ELEMENT_IDS.STATUS_TEXT);
  const statusDot = document.getElementById(ELEMENT_IDS.STATUS_DOT);
  
  postControl(endpoint)
    .then(data => {
      if (data.success) {
        isPaused = !isPaused;
        const status = isPaused ? CONTROL_STATUS.PAUSED : CONTROL_STATUS.RUNNING;
        
        pauseBtn.textContent = status.pauseBtn.text;
        pauseBtn.style.background = status.pauseBtn.bg;
        pauseBtn.style.color = status.pauseBtn.color;
        statusText.textContent = status.statusText;
        statusDot.style.background = status.statusDot.bg;
        statusDot.style.animation = status.statusDot.animation;
      } else {
        alert(data.message || '操作未生效');
      }
    })
    .catch(err => {
      console.error('控制操作失败:', err);
      alert('控制操作失败: ' + err.message);
    });
};

window.stopMonitoring = function() {
  if (!confirm('确定要停止压测吗？停止后将无法恢复！')) {
    return;
  }
  
  const stopBtn = document.getElementById(ELEMENT_IDS.STOP_BTN);
  const pauseBtn = document.getElementById(ELEMENT_IDS.PAUSE_BTN);
  const statusText = document.getElementById(ELEMENT_IDS.STATUS_TEXT);
  const statusDot = document.getElementById(ELEMENT_IDS.STATUS_DOT);
  
  postControl(API_ENDPOINTS.STOP)
    .then(data => {
      if (data.success) {
        stopBtn.disabled = true;
        pauseBtn.disabled = true;
        stopBtn.style.opacity = '0.5';
        pauseBtn.style.opacity = '0.5';
        statusText.textContent = CONTROL_STATUS.STOPPED.statusText;
        statusDot.style.background = CONTROL_STATUS.STOPPED.statusDot.bg;
        statusDot.style.animation = CONTROL_STATUS.STOPPED.statusDot.animation;
        alert(data.message || '压测已停止');
      } else {
        alert(data.message || '停止未生效');
      }
    })
    .catch(err => {
      console.error('停止失败:', err);
      alert('停止失败: ' + err.message);
    });
};

// postControl 发起一次控制请求并归一化返回值
//
// 原先两处都是 fetch(...).then(r => r.json())，而失败时服务端返回的是
// http.Error 的纯文本，r.json() 直接抛异常落进 catch，catch 里只有
// console.error —— 点下去页面毫无反应，使用者无从知道发生了什么
// 分布式模式下 Master 此前连这三个路由都没注册，必然 404，全程静默
function postControl(endpoint) {
  return fetch(endpoint, { method: 'POST' }).then(function (response) {
    return response
      .json()
      .catch(function () {
        // 非 JSON 响应（404 的纯文本等）转成同样形状，调用方只看 success
        return { success: false, message: 'HTTP ' + response.status + ' ' + response.statusText };
      })
      .then(function (data) {
        if (typeof data.success === 'undefined') {
          data.success = response.ok;
        }
        return data;
      });
  });
}

// 处理文件选择
window.handleFileSelect = function (event) {
  const file = event.target.files[0];
  if (!file) return;

  const fileNameElem = document.getElementById(ELEMENT_IDS.FILE_NAME);
  if (fileNameElem) {
    fileNameElem.textContent = "正在加载: " + file.name;
  }

  const reader = new FileReader();
  reader.onload = function (e) {
    try {
      const data = JSON.parse(e.target.result);
      if (window.loadReportData) {
        window.loadReportData(data);
      }
    } catch (error) {
      console.error("JSON 解析错误:", error);
      alert("文件格式错误,请选择正确的 JSON 文件");
      if (fileNameElem) {
        fileNameElem.textContent = "加载失败: " + error.message;
      }
    }
  };

  reader.onerror = function () {
    console.error("文件读取错误");
    alert("文件读取失败");
    if (fileNameElem) {
      fileNameElem.textContent = "读取失败";
    }
  };

  reader.readAsText(file);
};

// ============ 静态模式专用函数 ============
if (!isRealtime) {
  // 加载数据的统一处理函数
  window.loadReportData = function (data) {
    try {
      document.getElementById(ELEMENT_IDS.FILE_LOADER).style.display = "none";
      const metricsGrid = document.getElementById(ELEMENT_IDS.METRICS_GRID);
      if (metricsGrid) {
        metricsGrid.style.display = "grid";
      }

      staticReportData = data;
      const nav = document.getElementById("reportNav");
      if (nav) nav.style.display = "";
      updateStaticMetrics(data);
      updateChartsFromData(data);
      renderAPIStats(data);

      allDetailsData = data.all_details || data.request_details || [];
      // 报告没带明细时，筛选栏、页签与分页都没有意义，只留说明
      const detailsSection = document.getElementById("detailsSection");
      if (detailsSection) detailsSection.classList.toggle("is-empty", allDetailsData.length === 0);
      updateTabCounts();
      filterDetails();

      syncNav();
      console.log("数据加载成功:", data);
    } catch (error) {
      console.error("数据处理错误:", error);
      alert("数据处理失败: " + error.message);
      document.getElementById(ELEMENT_IDS.FILE_NAME).textContent =
        "加载失败: " + error.message;
    }
  };

  // 自动加载JSON文件
  window.autoLoadJSON = function () {
    const jsonUrl = jsonFilename;
    document.getElementById(ELEMENT_IDS.FILE_NAME).textContent =
      "正在自动加载: " + jsonUrl;

    fetch(jsonUrl)
      .then((response) => {
        if (!response.ok) {
          throw new Error("无法加载文件,请手动选择");
        }
        return response.json();
      })
      .then((data) => {
        loadReportData(data);
      })
      .catch((error) => {
        console.warn("自动加载失败:", error);
        document.getElementById(ELEMENT_IDS.FILE_NAME).textContent =
          "⚠️ 自动加载失败,请手动选择JSON文件";
      });
  };
}

// ============ 图表初始化 ============
function cssVar(name, fallback) {
  const value = getComputedStyle(document.documentElement).getPropertyValue(name);
  return (value || "").trim() || fallback;
}

function chartAxisStyle() {
  const border = cssVar("--border", "#e2e8f0");
  const muted = cssVar("--muted-foreground", "#64748b");
  return {
    axisLine: { lineStyle: { color: border } },
    axisTick: { show: false },
    axisLabel: { color: muted, fontSize: 11 },
    splitLine: { lineStyle: { color: "rgba(148, 163, 184, 0.16)", type: "dashed" } },
  };
}


// setChartEmpty 图表没有数据时给出明确说明，避免只看到空坐标轴
function setChartEmpty(id, empty, text) {
  const host = document.getElementById(id);
  if (!host) return;
  let tip = host.querySelector(".chart-empty");
  if (!empty) {
    if (tip) tip.remove();
    return;
  }
  if (!tip) {
    tip = document.createElement("div");
    tip.className = "chart-empty";
    host.appendChild(tip);
  }
  tip.textContent = text || "暂无数据";
}

// 趋势图配色：分位线用色相区分（蓝/琥珀/红），平均用虚线灰，避免四条线同色系难辨
const SERIES_COLORS = {
  p50: "#3b82f6",
  p95: "#f59e0b",
  p99: "#ef4444",
  avg: "#94a3b8",
};

let qpsChart;
let distChart;

function initCharts() {
  const primary = cssVar("--primary", "#1e293b");
  const danger = cssVar("--danger", "#c92a2a");
  const card = cssVar("--card", "#ffffff");
  const border = cssVar("--border", "#e2e8f0");
  const foreground = cssVar("--foreground", "#0f172a");
  const muted = cssVar("--muted-foreground", "#64748b");
  const axis = chartAxisStyle();
  const tooltip = {
    trigger: "axis",
    backgroundColor: card,
    borderColor: border,
    borderWidth: 1,
    padding: [8, 10],
    textStyle: { color: foreground, fontSize: 12 },
    extraCssText: "box-shadow: 0 8px 24px rgba(15,23,42,.12); border-radius: 8px;",
  };
  const legend = {
    top: 0,
    right: 8,
    icon: "roundRect",
    itemWidth: 12,
    itemHeight: 3,
    itemGap: 16,
    textStyle: { color: muted, fontSize: 11 },
  };
  const titleStyle = { left: 8, top: 0, textStyle: { color: foreground, fontSize: 12, fontWeight: 600 } };
  const line = (name, color, extra) => ({
    name,
    data: [],
    type: "line",
    smooth: 0.2,
    showSymbol: false,
    lineStyle: { color, width: 2 },
    itemStyle: { color },
    ...(extra || {}),
  });

  // 滚轮缩放需按住 Ctrl：不按时滚轮照常滚动页面，避免鼠标经过图表就「卡住」页面
  const zoomInside = { type: "inside", zoomOnMouseWheel: "ctrl", moveOnMouseWheel: false, moveOnMouseMove: true };

  const qpsDom = document.getElementById(ELEMENT_IDS.QPS_CHART);
  if (qpsDom) {
    qpsChart = echarts.init(qpsDom);
    qpsChart.setOption({
      title: { text: "吞吐与失败", ...titleStyle },
      tooltip,
      legend: { ...legend, data: ["QPS", "失败/秒"] },
      grid: { left: 52, right: 52, top: 36, bottom: 28 },
      dataZoom: [zoomInside],
      xAxis: { type: "category", data: [], boundaryGap: false, ...axis },
      // 轴名省略：图标题与图例已说明含义，轴名会和它们挤在同一行
      yAxis: [
        { type: "value", ...axis },
        { type: "value", minInterval: 1, ...axis, splitLine: { show: false } },
      ],
      series: [
        line("QPS", primary),
        { name: "失败/秒", data: [], type: "bar", yAxisIndex: 1, barMaxWidth: 6, itemStyle: { color: danger } },
      ],
    });
  }

  const durationChartDom = document.getElementById(ELEMENT_IDS.DURATION_CHART);
  if (durationChartDom) {
    durationChart = echarts.init(durationChartDom);
    durationChart.setOption({
      title: { text: "响应时间 (ms)", ...titleStyle },
      // 提示里带上当秒请求数：首尾不满一秒的点样本很少，P99 可能只由一两条请求决定
      tooltip: {
        ...tooltip,
        formatter: (items) => {
          if (!items || !items.length) return "";
          const pts = lastSeriesData && lastSeriesData.timeseries && lastSeriesData.timeseries.points;
          const pt = pts && pts[items[0].dataIndex];
          const head = `${escapeHtml(items[0].axisValue)}${pt ? `　请求 ${Number(pt.req || 0).toLocaleString("zh-CN")}` : ""}`;
          const rows = items.map((it) => `${it.marker}${escapeHtml(it.seriesName)}　<b>${it.value == null ? "-" : it.value + " ms"}</b>`);
          return [head, ...rows].join("<br/>");
        },
      },
      legend: { ...legend, data: ["P50", "P95", "P99", "平均"] },
      grid: { left: 52, right: 52, top: 36, bottom: 64 },
      // 滑块只放在下图；两图同属 trend 组，缩放与提示会同步到上图
      dataZoom: [
        zoomInside,
        {
          type: "slider",
          height: 18,
          bottom: 8,
          borderColor: border,
          fillerColor: "color-mix(in oklab, " + primary + " 12%, transparent)",
          handleStyle: { color: card, borderColor: muted },
          moveHandleSize: 0,
          showDetail: false,
          dataBackground: { lineStyle: { color: muted, opacity: 0.4 }, areaStyle: { opacity: 0 } },
        },
      ],
      xAxis: { type: "category", data: [], boundaryGap: false, ...axis },
      yAxis: [{ type: "value", ...axis }],
      series: [
        line("P50", SERIES_COLORS.p50),
        line("P95", SERIES_COLORS.p95),
        line("P99", SERIES_COLORS.p99),
        line("平均", SERIES_COLORS.avg, { lineStyle: { color: SERIES_COLORS.avg, width: 1.5, type: "dashed" } }),
      ],
    });
  }

  const distDom = document.getElementById("distChart");
  if (distDom) {
    distChart = echarts.init(distDom);
    distChart.setOption({
      tooltip: {
        ...tooltip,
        trigger: "axis",
        axisPointer: { type: "shadow" },
        formatter: (items) => {
          const it = items && items[0];
          const bin = it && lastDistBins[it.dataIndex];
          if (!bin) return "";
          return `${escapeHtml(distRangeLabel(it.dataIndex))}<br/>${it.marker}请求 <b>${fmtInt(bin.count)}</b>　占 ${pct(bin.count, lastDistTotal)}<br/>累计 ${pct(bin.cum, lastDistTotal)}`;
        },
      },
      grid: { left: 52, right: 16, top: 16, bottom: 28 },
      xAxis: { type: "category", data: [], ...axis, axisLabel: { ...(axis.axisLabel || {}), hideOverlap: true } },
      yAxis: [{ type: "value", minInterval: 1, ...axis }],
      series: [{ name: "请求数", type: "bar", data: [], barMaxWidth: 28, itemStyle: { color: primary, borderRadius: [3, 3, 0, 0] } }],
    });
  }

  if (qpsChart && durationChart) {
    qpsChart.group = "trend";
    durationChart.group = "trend";
    echarts.connect("trend");
  }

  if (!chartsResizeBound) {
    chartsResizeBound = true;
    window.addEventListener("resize", () => {
      if (qpsChart) qpsChart.resize();
      if (durationChart) durationChart.resize();
      if (distChart) distChart.resize();
    });
  }
}

let chartsResizeBound = false;
let lastSeriesData = null;

// reinitCharts 切换明暗后重建图表：配色在 init 时从 CSS 变量取值，
// 不重建的话深色下标题与 QPS 线仍是浅色主题的深色，几乎看不见
window.reinitCharts = function () {
  if (qpsChart) qpsChart.dispose();
  if (durationChart) durationChart.dispose();
  if (distChart) distChart.dispose();
  qpsChart = null;
  durationChart = null;
  distChart = null;
  initCharts();
  if (lastSeriesData) updateTimeseriesChart(lastSeriesData);
  if (lastOverviewData) renderDistribution(lastOverviewData, true);
};

// updateQPSHint 在 QPS 下方注明折算分母
//
// QPS 按「实际施压时长」折算（首个上报窗口起点到最后一次上报），不含任务的
// 准备阶段（登录等钩子）与收尾，所以会短于页面上的运行/测试时长；
// 不写明分母，读者会拿总请求数除以测试时长去核对，然后觉得两者对不上
function updateQPSHint(data) {
  const el = document.getElementById("qps-hint");
  if (!el) return;
  const total = Number(data.total_requests || 0);
  const qps = Number(data.qps || 0);
  if (total > 0 && qps > 0) {
    const loadSec = total / qps;
    // 与页面时长相差超过 1 秒才解释差异：单机报告两者本就一致
    const shownSec = data.total_time_ms ? data.total_time_ms / 1000 : Number(data.elapsed_seconds || 0);
    const note = shownSec - loadSec > 1 ? "（不含准备与收尾）" : "";
    el.textContent = `总请求 ÷ 施压时长 ${loadSec.toFixed(1)}s${note}`;
  } else {
    el.textContent = "每秒处理请求数";
  }
}

// ============ 时序趋势图（静态与实时共用） ============
// 用时序数据刷新趋势图；数据不存在（旧版 JSON / 实时未启动记录）返回 false，由调用方降级
function updateTimeseriesChart(data) {
  const ts = data && data.timeseries;
  if (!durationChart || !ts || !ts.points || ts.points.length === 0) {
    return false;
  }
  lastSeriesData = data;
  const labels = ts.points.map((p) => new Date(p.t * 1000).toLocaleTimeString("zh-CN", { hour12: false }));
  durationChart.setOption({
    xAxis: { type: "category", data: labels },
    series: [
      { name: "P50", data: ts.points.map((p) => round2(p.p50)) },
      { name: "P95", data: ts.points.map((p) => round2(p.p95)) },
      { name: "P99", data: ts.points.map((p) => round2(p.p99)) },
      { name: "平均", data: ts.points.map((p) => round2(p.avg)) },
    ],
  });
  if (qpsChart) {
    qpsChart.setOption({
      xAxis: { type: "category", data: labels },
      series: [
        { name: "QPS", data: ts.points.map((p) => round2(p.qps)) },
        { name: "失败/秒", data: ts.points.map((p) => p.err || 0) },
      ],
      // 失败轴上限放大到峰值的 3 倍：柱子只占下方三分之一，不遮挡 QPS 曲线
      yAxis: [{}, { max: Math.max(3, Math.ceil(Math.max(...ts.points.map((p) => p.err || 0)) * 3)) }],
    });
  }
  setChartEmpty(ELEMENT_IDS.QPS_CHART, false);
  return true;
}

// 降级视图：没有时序数据时（旧版报告 JSON）退化为「最近请求耗时」单线图
function showDegradedTrendChart(values) {
  if (!durationChart) return;
  durationChart.setOption({
    title: { text: "最近请求耗时", left: "center" },
    legend: { show: false },
    xAxis: { type: "category", data: values.map((_, i) => i + 1) },
    yAxis: [
      { type: "value", name: "响应时间 (ms)" },
      { type: "value", name: "QPS" },
    ],
    series: [
      {
        name: "耗时",
        data: values,
        type: "line",
        smooth: true,
        showSymbol: false,
        areaStyle: { color: "rgba(102, 126, 234, 0.2)" },
        lineStyle: { color: "#667eea", width: 2 },
      },
      { data: [] },
      { data: [] },
      { data: [] },
    ],
  });
}

// 保留两位小数（避免图表轴标签出现长浮点）
function round2(v) {
  return Math.round((v || 0) * 100) / 100;
}

// ============ API 汇总：Swagger 风格折叠项（静态与实时共用） ============
//
// 原先是一张 11 列平表，窄屏必须横向滚动，而真正要找的是「哪个接口慢、
// 哪个在报错」改成按接口折叠：行首是方法与路径，关键指标压进同一行，
// 明细按需展开

// apiItemsOpen 记住展开状态
//
// 实时模式每秒重渲染一次，若不记住状态，用户刚展开的接口会被立刻合上
const apiItemsOpen = new Set();

// methodOf 取方法名并归一为大写；缺失时按 — 展示而不是留空
function methodOf(s) {
  const m = (s.method || "").toUpperCase();
  return m || "—";
}

// pathOf 只取 URL 的路径与查询部分
//
// 行首展示完整 URL 会被域名占满，同一服务的多个接口看起来几乎一样；
// 完整地址在展开后的 api-url 里给出
function pathOf(s) {
  const raw = s.url || "";
  if (!raw) return escapeHtml(s.name || "-");
  try {
    const u = new URL(raw);
    return escapeHtml(u.pathname + (u.search || "")) || "/";
  } catch (e) {
    // 地址里含未替换的变量占位符时 URL 解析会失败，退回原串
    return escapeHtml(raw);
  }
}

// rateClass 成功率的着色档位
function rateClass(rate, failed) {
  if (failed > 0 && rate < 95) return "bad";
  if (failed > 0) return "warn";
  return "ok";
}

// statusCodeClass 按状态码首位着色
function statusCodeClass(code) {
  const n = parseInt(code, 10);
  if (n >= 200 && n < 300) return "c2xx";
  if (n >= 300 && n < 400) return "c3xx";
  if (n >= 400 && n < 500) return "c4xx";
  if (n >= 500) return "c5xx";
  return "";
}

// renderStatusCodes 状态码分布，按码值升序
//
// 每个码是一个下钻入口：点「404 · 11」就在原地列出这 11 条里的真实请求，
// 只给出一个数字说明不了「怎么个 404 法」
function renderStatusCodes(codes, name, drill) {
  const entries = Object.entries(codes || {});
  if (entries.length === 0) return "";
  const chips = entries
    .sort((a, b) => parseInt(a[0], 10) - parseInt(b[0], 10))
    .map(([code, n]) => {
      const on =
        drill && drill.kind === "code" && String(drill.key) === String(code)
          ? " is-active"
          : "";
      return `<button type="button" class="api-status-chip ${statusCodeClass(code)}${on}"
          data-drill="code" data-key="${escapeAttr(code)}" data-api="${escapeAttr(name)}"
          title="查看这 ${n} 条请求的明细">${escapeHtml(code)} · ${n}</button>`;
    })
    .join("");
  return `<div class="api-block">
      <div class="api-sub-title">状态码分布<span class="api-sub-hint">点任意状态码查看命中的请求</span></div>
      <div class="api-codes">${chips}</div>
    </div>`;
}

// renderAPIErrors 错误归类，按次数降序，最多展示 8 条
function renderAPIErrors(errors, name, drill) {
  const entries = Object.entries(errors || {});
  if (entries.length === 0) return "";
  const sorted = entries.sort((a, b) => b[1] - a[1]);
  const shown = sorted.slice(0, 8);
  const rest = sorted.length - shown.length;
  const rows = shown
    .map(([msg, n]) => {
      const on =
        drill && drill.kind === "error" && drill.key === msg ? " is-active" : "";
      return `<button type="button" class="api-error${on}"
        data-drill="error" data-key="${escapeAttr(msg)}" data-api="${escapeAttr(name)}"
        title="查看这 ${n} 条请求的明细">
        <span class="api-error-count">${n}×</span>
        <span class="api-error-msg">${escapeHtml(msg)}</span>
      </button>`;
    })
    .join("");
  const more = rest > 0 ? `<div class="api-error-msg" style="font-size:11px;color:#6c757d;">另有 ${rest} 类错误，完整列表见请求明细</div>` : "";
  return `<div class="api-block">
      <div class="api-sub-title">错误归类</div>
      <div class="api-errors">${rows}${more}</div>
    </div>`;
}

// ---- 下钻：从「某接口的某个状态码 / 某类错误」落到真实请求 ----

// apiDrillOpen 记住每个接口当前钻取的条件，apiSampleOpen 记住展开到底的样本
//
// 两份状态都必须留在渲染函数之外：实时模式每秒整体重渲染一次，
// 不记住的话用户刚点开的 404 样本下一秒就被合上了
const apiDrillOpen = new Map(); // name -> {kind: "code"|"error", key: string}
const apiSampleOpen = new Set(); // name + "\u0000" + 明细 id

// API_SAMPLE_LIMIT 一次下钻最多列出的样本条数
//
// 命中几万条时全列出来既无意义也会把页面卡住；看清「错成什么样」
// 十几条足够，超出的数量照实写在标题上
const API_SAMPLE_LIMIT = 20;

// errorTextOf 取明细的错误文本，口径与 APIStat.Errors 的聚合键一致
function errorTextOf(req) {
  return req.error || req.error_msg || "";
}

// collectSamples 从已加载的明细里找出命中下钻条件的请求
//
// 返回 total 与 list 两个值：明细本身可能被 -details-limit 截断过，
// 此时 total 会小于状态码分布上的计数，照实显示而不是假装取全了
function collectSamples(name, drill) {
  const out = { list: [], total: 0 };
  if (!drill || !Array.isArray(allDetailsData)) return out;
  for (let i = 0; i < allDetailsData.length; i++) {
    const req = allDetailsData[i];
    if ((req.api_name || "") !== name) continue;
    if (drill.kind === "code") {
      if (String(req.status_code || "") !== String(drill.key)) continue;
    } else if (errorTextOf(req) !== drill.key) {
      continue;
    }
    out.total++;
    if (out.list.length < API_SAMPLE_LIMIT) out.list.push(req);
  }
  return out;
}

// sampleTime 样本行的时间戳，精确到毫秒
function sampleTime(req) {
  if (!req.timestamp) return "-";
  const d = new Date(req.timestamp);
  if (isNaN(d.getTime())) return "-";
  const ms = String(d.getMilliseconds()).padStart(3, "0");
  return d.toLocaleTimeString("en-GB", { hour12: false }) + "." + ms;
}

// sampleReason 样本行的一句话原因：优先取没通过的那条验证规则
//
// 验证规则带着 expect / actual，比「验证失败」这个归类文本有用得多
function sampleReason(req) {
  const rules = req.verifications || [];
  for (let i = 0; i < rules.length; i++) {
    const v = rules[i];
    if (v.success || v.skipped) continue;
    const detail = v.message || `期望 ${v.expect}，实际 ${v.actual}`;
    return `${v.type}: ${detail}`;
  }
  return errorTextOf(req);
}

// renderSample 单条样本：一行摘要 + 按需展开的完整明细
function renderSample(name, req, idx) {
  const key = name + "\u0000" + (req.id || idx);
  const isOpen = apiSampleOpen.has(key);
  const code = req.status_code || 0;
  const ms = ((req.duration || 0) / 1e6).toFixed(2);
  const reason = sampleReason(req);
  // 样本行优先显示服务端回带的 ID：拿它去对方日志系统里查最直接，
  // 对方没回带时才退回本工具发出去的那个
  const trace = req.server_trace_id || req.trace_id || "";
  const traceFrom = req.server_trace_id
    ? "服务端 " + (req.server_trace_header || "trace id")
    : "trace_id（本工具发出）";

  return `<div class="api-sample${isOpen ? " is-open" : ""}">
      <button type="button" class="api-sample-head" data-sample="${escapeAttr(req.id || idx)}" data-api="${escapeAttr(name)}">
        <span class="api-sample-idx">#${idx + 1}</span>
        <span class="api-sample-time">${sampleTime(req)}</span>
        <span class="api-sample-dur">${ms}ms</span>
        <span class="api-status-chip ${statusCodeClass(code)}">${code || "-"}</span>
        ${trace ? `<span class="api-sample-trace${req.server_trace_id ? " is-server" : ""}" title="${escapeAttr(traceFrom)}">${escapeHtml(trace)}</span>` : ""}
        ${reason ? `<span class="api-sample-reason">${escapeHtml(reason)}</span>` : ""}
        <span class="api-caret">▶</span>
      </button>
      <div class="api-sample-body">${isOpen ? generateDetailContent(req) : ""}</div>
    </div>`;
}

// drillEmptyHint 下钻取不到样本时的说明
//
// 两种模式的成因完全不同，笼统写一句会把人引到错误的方向：
//   - 静态报告：明细是一次性导出的，取不到多半是被条数上限截断了
//   - 实时模式：只加载了当前这一页，命中的请求可能在别的页上
function drillEmptyHint(noDataAtAll) {
  if (aggregateNoDetails) {
    return "聚合实时视图只汇总各节点指标，不保留逐条明细；请到「节点」页打开具体节点的实时报告查看请求样本";
  }
  if (isRealtime) {
    return noDataAtAll
      ? "明细尚未加载完成，稍候再点一次；实时模式下仅加载当前页，命中的请求可能在其他页"
      : "当前页的明细里没有命中的请求，到下方「请求明细」翻页或切换状态筛选后再试";
  }
  const distributed =
    staticReportData && (staticReportData.run_mode || (staticReportData.execution && staticReportData.execution.mode)) === "master";
  if (noDataAtAll && distributed) {
    return "分布式报告不内嵌逐条明细（明细保存在各节点），无法在此下钻；失败样本见「失败证据」，运行期间可在任务的实时报告里查看";
  }
  return noDataAtAll
    ? "本报告未导出请求明细，无法下钻（--details-limit 设为 0 时不导出明细）"
    : "明细中没有命中的请求，可能已被明细条数上限截断";
}

// renderDrill 下钻面板；未钻取时不占版面
function renderDrill(s) {
  const drill = apiDrillOpen.get(s.name);
  if (!drill) return "";

  const label =
    drill.kind === "code"
      ? `状态码 ${escapeHtml(String(drill.key))}`
      : `错误「${escapeHtml(drill.key)}」`;

  if (!Array.isArray(allDetailsData) || allDetailsData.length === 0) {
    return `<div class="api-drill">
        <div class="api-drill-title">${label} 的请求样本</div>
        <div class="api-drill-empty">${drillEmptyHint(true)}</div>
      </div>`;
  }

  const found = collectSamples(s.name, drill);
  if (found.total === 0) {
    return `<div class="api-drill">
        <div class="api-drill-title">${label} 的请求样本</div>
        <div class="api-drill-empty">${drillEmptyHint(false)}</div>
      </div>`;
  }

  const more =
    found.total > found.list.length
      ? `<span class="api-drill-more">命中 ${found.total} 条，展示前 ${found.list.length} 条</span>`
      : `<span class="api-drill-more">命中 ${found.total} 条</span>`;

  return `<div class="api-drill">
      <div class="api-drill-title">${label} 的请求样本${more}
        <button type="button" class="api-btn api-drill-close" data-drill="close" data-api="${escapeAttr(s.name)}">收起</button>
      </div>
      <div class="api-samples">${found.list.map((r, i) => renderSample(s.name, r, i)).join("")}</div>
    </div>`;
}

// renderAPIItem 渲染单个接口的折叠项
//
// 头部只留「方法 + 名称 + 路径 + 4 个关键指标」，完整指标与状态码、
// 错误归类、下钻样本都收进展开区，避免一行塞 12 个数字看不清主次
function fmtCount(n) {
  const v = Number(n) || 0;
  if (v >= 1e8) return (v / 1e8).toFixed(2) + "亿";
  if (v >= 1e4) return (v / 1e4).toFixed(1) + "万";
  return v.toLocaleString("zh-CN");
}

function fmtMs(v) {
  const n = Number(v) || 0;
  return (n >= 100 ? n.toFixed(0) : n.toFixed(2)) + "ms";
}

function renderAPIItem(s) {
  const method = methodOf(s);
  const failed = s.failed || 0;
  const skipped = s.skipped || 0;
  const rate = s.success_rate || 0;
  const open = apiItemsOpen.has(s.name) ? " is-open" : "";
  const failing = failed > 0 ? " has-failure" : "";
  const drill = apiDrillOpen.get(s.name);

  const headMetrics = [
    ["请求", fmtCount(s.requests)],
    ["成功率", rate.toFixed(2) + "%"],
    ["P95", fmtMs(s.p95_ms)],
    ["QPS", fmtCount(Math.round(s.qps || 0))],
  ]
    .map(
      ([label, value]) =>
        `<span class="api-kv"><i>${label}</i><b>${value}</b></span>`,
    )
    .join("");

  const urlBlock = s.url
    ? `<div class="api-url"><span>完整地址</span><code>${escapeHtml(s.url)}</code></div>`
    : "";

  const extra = [
    ["成功", s.success, "ok"],
    ["失败", failed, failed > 0 ? "bad" : ""],
    ["跳过", skipped, ""],
    ["平均", fmtMs(s.avg_ms), ""],
    ["最小", fmtMs(s.min_ms), ""],
    ["最大", fmtMs(s.max_ms), ""],
    ["P50", fmtMs(s.p50_ms), ""],
    ["P90", fmtMs(s.p90_ms), ""],
    ["P95", fmtMs(s.p95_ms), ""],
    ["P99", fmtMs(s.p99_ms), ""],
  ]
    .map(
      ([label, value, k]) =>
        `<span class="api-kv"><i>${label}</i><b class="${k}">${value}</b></span>`,
    )
    .join("");

  return `<div class="api-item${open}${failing}" data-method="${escapeAttr(method)}" data-api="${escapeAttr(s.name)}">
      <button type="button" class="api-head">
        <span class="api-method">${escapeHtml(method)}</span>
        <span class="api-name">${escapeHtml(s.name)}</span>
        <span class="api-path">${pathOf(s)}</span>
        <span class="api-head-metrics">${headMetrics}</span>
        <span class="api-caret">›</span>
      </button>
      <div class="api-body">
        ${urlBlock}
        <div class="api-metrics">${extra}</div>
        ${renderStatusCodes(s.status_codes, s.name, drill)}
        ${renderAPIErrors(s.errors, s.name, drill)}
        ${renderDrill(s)}
      </div>
    </div>`;
}

// apiStatsCache 供筛选与展开/收起复用，避免重新取数
let apiStatsCache = [];

// applyAPIFilter 按关键字筛选接口（匹配名称、方法、地址）
function applyAPIFilter() {
  const input = document.getElementById("apiFilter");
  const list = document.getElementById("api-list");
  const empty = document.getElementById("apiEmpty");
  if (!list) return;

  const kw = ((input && input.value) || "").trim().toLowerCase();
  const matched = kw
    ? apiStatsCache.filter((s) => {
        const hay = [s.name, s.method, s.url].join(" ").toLowerCase();
        return hay.indexOf(kw) !== -1;
      })
    : apiStatsCache;

  setHTML(list, matched.map(renderAPIItem).join(""));
  if (empty) empty.style.display = matched.length === 0 ? "" : "none";
}

function renderAPIStats(data) {
  const section = document.getElementById("apiSection");
  const list = document.getElementById("api-list");
  if (!section || !list) return;

  const stats = (data && data.api_stats) || [];
  if (stats.length === 0) {
    section.style.display = "none";
    return;
  }

  section.style.display = "";
  apiStatsCache = stats;
  applyAPIFilter();
}

// 事件用委托绑定在容器上
//
// 折叠项每次渲染都会重建，逐个绑定 onclick 会在实时模式下反复失效；
// 委托到不被重建的容器上则一次绑定长期有效
document.addEventListener("click", function (e) {
  if (!e.target.closest) return;

  // 下钻入口：状态码、错误行、收起按钮
  const trigger = e.target.closest("[data-drill]");
  if (trigger) {
    const name = trigger.getAttribute("data-api");
    const kind = trigger.getAttribute("data-drill");
    if (kind === "close") {
      apiDrillOpen.delete(name);
    } else {
      const key = trigger.getAttribute("data-key");
      const cur = apiDrillOpen.get(name);
      // 再点一次同一个入口则收起，省去专门去找收起按钮
      if (cur && cur.kind === kind && cur.key === key) {
        apiDrillOpen.delete(name);
      } else {
        apiDrillOpen.set(name, { kind: kind, key: key });
      }
    }
    applyAPIFilter();
    return;
  }

  // 样本行展开/收起
  const sampleHead = e.target.closest(".api-sample-head");
  if (sampleHead) {
    const key =
      sampleHead.getAttribute("data-api") +
      "\u0000" +
      sampleHead.getAttribute("data-sample");
    if (apiSampleOpen.has(key)) {
      apiSampleOpen.delete(key);
    } else {
      apiSampleOpen.add(key);
    }
    applyAPIFilter();
    return;
  }

  const head = e.target.closest(".api-head");
  if (head) {
    const item = head.parentElement;
    const name = item.getAttribute("data-api");
    if (item.classList.toggle("is-open")) {
      apiItemsOpen.add(name);
    } else {
      apiItemsOpen.delete(name);
    }
    return;
  }

  if (e.target.id === "apiExpandAll") {
    apiStatsCache.forEach((s) => apiItemsOpen.add(s.name));
    applyAPIFilter();
  } else if (e.target.id === "apiCollapseAll") {
    apiItemsOpen.clear();
    applyAPIFilter();
  }
});

let apiFilterTimer = null;
document.addEventListener("input", function (e) {
  if (e.target.id !== "apiFilter") return;
  clearTimeout(apiFilterTimer);
  apiFilterTimer = setTimeout(applyAPIFilter, 200);
});

let detailsFilterTimer = null;
function filterDetailsDebounced() {
  clearTimeout(detailsFilterTimer);
  detailsFilterTimer = setTimeout(function () {
    currentPage = 1;
    filterDetails();
  }, 200);
}

// ============ 总览：结论条、执行环境、状态码与错误归类（静态与实时共用） ============
//
// 读报告的人第一件事是问「过没过、错在哪」：结论条用一句话回答，
// 下面的数字只是佐证。状态码与错误用列表而不是饼图/柱图——
// 200 有 8000 条时 503 的柱子根本看不见，单条错误的环形图也说明不了什么

// setText 按 id 写文本，元素不存在时忽略（静态与实时模板的元素不完全相同）
function setText(id, value) {
  const el = document.getElementById(id);
  if (el) el.textContent = value;
}

// fmtMsExact 毫秒保留两位小数，与顶部指标同精度（fmtMs 对 ≥100ms 取整，只适合紧凑的接口行）
function fmtMsExact(v) {
  return (Number(v) || 0).toFixed(2) + "ms";
}

// fmtInt 精确整数，带千分位：总览里的计数要能和明细逐一核对，不做「万」缩写
function fmtInt(n) {
  return (Number(n) || 0).toLocaleString("zh-CN");
}

// pct 把比例格式化为百分数；极小但非零时给出 <0.01%，避免显示成 0
function pct(part, total) {
  if (!total) return "0%";
  const v = (part / total) * 100;
  if (v > 0 && v < 0.01) return "<0.01%";
  // 统一两位小数，与顶部成功率同精度，便于互相核对
  return v.toFixed(2) + "%";
}

// fmtSec 秒数格式化：超过 1 分钟给出分秒
function fmtSec(sec) {
  const n = Number(sec) || 0;
  if (n >= 60) {
    const m = Math.floor(n / 60);
    const r = Math.round(n - m * 60);
    return r ? `${m} 分 ${r} 秒` : `${m} 分钟`;
  }
  return (n >= 10 ? n.toFixed(0) : n.toFixed(1)) + " 秒";
}

// durationSecOf 本次压测时长：静态报告取 total_time_ms，实时取已运行秒数
function durationSecOf(data) {
  if (data.total_time_ms) return data.total_time_ms / 1000;
  return Number(data.elapsed_seconds || 0);
}

// isRunning 实时视图里任务仍在进行
function isRunning(data) {
  return isRealtime && !data.is_completed && !data.is_stopped;
}

// nonOKCodes 非 2xx 状态码，按次数降序
function nonOKCodes(codes) {
  return Object.entries(codes || {})
    .filter(([code]) => !String(code).startsWith("2"))
    .sort((a, b) => b[1] - a[1]);
}

// slowestAPI 多接口时找出 P95 最高的一个，单接口没有比较意义
function slowestAPI(data) {
  const stats = (data.api_stats || []).filter((s) => s.requests > 0);
  if (stats.length < 2) return null;
  return stats.reduce((a, b) => ((b.p95_ms || 0) > (a.p95_ms || 0) ? b : a));
}

// verdictOf 结论：语气（ok/warn/bad/neutral）、徽标文字与一句话标题
//
// 配置了目标时以目标为准；没配置时按失败率给出客观描述，不替用户下「通过」的判断
function verdictOf(data) {
  const total = data.total_requests || 0;
  const failed = data.failed_requests || 0;
  const goal = data.goal;
  // 熔断优先于其他结论：读者首先要知道「这轮是被保险丝停下来的，没有按计划压完」
  const ab = data.aborted;
  if (ab) {
    const why = (ab.failed || [])
      .map((c) => `${c.metric || ""} ${c.condition || ""}，实际 ${fmtNum(c.actual)}`.trim())
      .join("；");
    return {
      tone: "bad",
      badge: "已熔断",
      title: `第 ${Number(ab.elapsed_seconds || 0).toFixed(0)} 秒触发熔断，压测已中止：${why || ab.reason || "达标线未通过"}`,
    };
  }
  if (isRunning(data)) {
    return { tone: "neutral", badge: data.is_paused ? "已暂停" : "运行中", title: "压测进行中，数据每秒刷新" };
  }
  if (total === 0) {
    return { tone: "neutral", badge: "无数据", title: "本次没有完成任何请求" };
  }
  if (goal && goal.status === "met") {
    return { tone: "ok", badge: "目标达成", title: goal.summary || "全部目标标准通过" };
  }
  if (goal && goal.status === "unmet") {
    const bad = (goal.criteria || []).filter((c) => !c.passed);
    const why = bad
      .map((c) => `${c.metric || ""} 实际 ${fmtNum(c.actual)}，要求 ${c.condition || ""}`.trim())
      .join("；");
    return { tone: "bad", badge: "目标未达成", title: why || goal.summary || "有目标标准未通过" };
  }
  const rate = failed / total;
  if (failed === 0) return { tone: "ok", badge: "全部成功", title: "所有请求均成功" };
  if (rate < 0.01) return { tone: "warn", badge: "少量失败", title: `失败 ${fmtInt(failed)} 次，占 ${pct(failed, total)}` };
  return { tone: "bad", badge: "失败偏多", title: `失败 ${fmtInt(failed)} 次，占 ${pct(failed, total)}` };
}

// fmtNum 阈值实际值：整数不带小数，其余保留两位
function fmtNum(v) {
  const n = Number(v) || 0;
  return Number.isInteger(n) ? String(n) : n.toFixed(2);
}

// verdictDetail 结论下方的一句说明：规模、失败构成、最慢接口
function verdictDetail(data) {
  const total = data.total_requests || 0;
  const failed = data.failed_requests || 0;
  const parts = [];
  const dur = durationSecOf(data);
  parts.push(
    `${dur ? fmtSec(dur) + "内" : ""}发出 ${fmtInt(total)} 个请求，平均 ${(data.qps || 0).toFixed(1)} QPS，P95 ${fmtMsExact(data.p95_latency)}`,
  );
  if (failed > 0) {
    const codes = nonOKCodes(data.status_codes)
      .slice(0, 3)
      .map(([code, n]) => `${code} × ${fmtInt(n)}`);
    const errs = Object.entries(data.errors || {}).sort((a, b) => b[1] - a[1]);
    if (codes.length) parts.push(`非 2xx：${codes.join("、")}`);
    else if (errs.length) parts.push(`主要错误：${errs[0][0].slice(0, 60)}`);
  }
  const slow = slowestAPI(data);
  if (slow) parts.push(`最慢接口 ${slow.name}（P95 ${fmtMsExact(slow.p95_ms)}）`);
  return parts.join(" · ");
}

// runMetaItems 执行环境：模式、并发、节点、目标、时间与版本，缺失的字段直接省略
function runMetaItems(data) {
  const ex = data.execution || {};
  const items = [];
  const mode = data.run_mode || ex.mode;
  if (mode === "master") {
    const nodes = ex.node_count || (ex.nodes || []).length;
    items.push(["模式", nodes ? `分布式 · ${nodes} 个节点` : "分布式"]);
  } else if (mode) {
    items.push(["模式", mode === "standalone" ? "单机" : mode]);
  }
  const conc = data.concurrency || ex.worker_count;
  if (conc) items.push(["并发", fmtInt(conc)]);
  if (data.protocol) items.push(["协议", String(data.protocol).toUpperCase()]);
  if (ex.api_count > 1) items.push(["接口", `${ex.api_count} 个`]);
  else if (ex.target) items.push(["目标", ex.target]);
  if (ex.started_at) items.push(["开始", fmtTime(ex.started_at)]);
  const dur = durationSecOf(data);
  if (dur) items.push([isRealtime ? "已运行" : "时长", fmtSec(dur)]);
  if (ex.binary_version) items.push(["版本", String(ex.binary_version).replace(/-0\.\d{14}-/, " ").slice(0, 32)]);
  if (data.run_id) items.push(["任务", data.run_id]);
  return items;
}

// fmtTime 本地时间 yyyy-mm-dd hh:mm:ss
function fmtTime(v) {
  const d = new Date(v);
  if (isNaN(d.getTime())) return String(v);
  const z = (n) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${z(d.getMonth() + 1)}-${z(d.getDate())} ${z(d.getHours())}:${z(d.getMinutes())}:${z(d.getSeconds())}`;
}

function renderVerdict(data) {
  const host = document.getElementById("verdict");
  if (!host) return;
  const v = verdictOf(data);
  host.dataset.tone = v.tone;
  setText("verdict-badge", v.badge);
  setText("verdict-title", v.title);
  setText("verdict-text", verdictDetail(data));
  const meta = document.getElementById("run-meta");
  if (meta) {
    setHTML(
      meta,
      runMetaItems(data)
        .map(([k, val]) => `<span class="run-meta-item"><i>${escapeHtml(k)}</i>${escapeHtml(val)}</span>`)
        .join(""),
    );
  }
}

// renderStatusBreakdown 状态码：一条按占比分段的色条 + 每个码一行
function renderStatusBreakdown(data) {
  const host = document.getElementById("statusBreakdown");
  if (!host) return;
  const entries = Object.entries(data.status_codes || {}).sort((a, b) => parseInt(a[0], 10) - parseInt(b[0], 10));
  const total = entries.reduce((sum, [, n]) => sum + n, 0);
  const bad = nonOKCodes(data.status_codes).reduce((sum, [, n]) => sum + n, 0);
  setText("status-hint", total ? (bad ? `非 2xx 共 ${fmtInt(bad)} 次，占 ${pct(bad, total)}` : "全部为 2xx") : "");
  if (!total) {
    setHTML(host, '<div class="list-empty">暂无状态码数据</div>');
    return;
  }
  const bar = entries
    .map(([code, n]) => `<span class="seg ${statusCodeClass(code)}" style="flex-grow:${n}" title="${escapeAttr(code)}：${n}"></span>`)
    .join("");
  const rows = entries
    .map(
      ([code, n]) => `<div class="kv-row is-link" data-overview-drill="code" data-key="${escapeAttr(code)}" role="button" tabindex="0" title="查看返回 ${escapeAttr(code)} 的接口与样本">
        <span class="code-dot ${statusCodeClass(code)}"></span>
        <span class="kv-key">${escapeHtml(code)}</span>
        <span class="kv-val">${fmtInt(n)}</span>
        <span class="kv-pct">${pct(n, total)}</span>
      </div>`,
    )
    .join("");
  setHTML(host, `<div class="seg-bar">${bar}</div><div class="kv-rows">${rows}</div>`);
}

// renderErrorList 错误归类：按次数降序，每行带占总请求的比例与比例条
function renderErrorList(data) {
  const host = document.getElementById("errorList");
  if (!host) return;
  const total = data.total_requests || 0;
  const errs = Object.entries(data.errors || {}).sort((a, b) => b[1] - a[1]);
  const sum = errs.reduce((acc, [, n]) => acc + n, 0);
  setText("error-hint", errs.length ? `${errs.length} 类，共 ${fmtInt(sum)} 次` : "");
  if (!errs.length) {
    setHTML(host, `<div class="list-empty ok">没有错误</div>`);
    return;
  }
  const max = errs[0][1];
  const shown = errs.slice(0, 8);
  setHTML(
    host,
    shown
      .map(
        ([msg, n]) => `<div class="err-row is-link" data-overview-drill="error" data-key="${escapeAttr(msg)}" role="button" tabindex="0" title="${escapeAttr(msg)}（点击查看命中的接口与样本）">
          <div class="err-head">
            <span class="err-msg">${escapeHtml(msg)}</span>
            <span class="err-count">${fmtInt(n)}<em>${pct(n, total)}</em></span>
          </div>
          <div class="err-bar"><span style="width:${Math.max(2, (n / max) * 100)}%"></span></div>
        </div>`,
      )
      .join("") +
      (errs.length > shown.length ? `<div class="list-more">另有 ${errs.length - shown.length} 类错误，见下方 API 汇总</div>` : ""),
  );
}

// renderHeroHints 关键指标下方的补充说明
function renderHeroHints(data) {
  const failed = data.failed_requests || 0;
  const skipped = data.skipped_requests || 0;
  const hint = document.getElementById("success-hint");
  if (hint) {
    hint.textContent = failed || skipped ? `失败 ${fmtInt(failed)} · 跳过 ${fmtInt(skipped)}` : "无失败请求";
    hint.classList.toggle("is-bad", failed > 0);
  }
  const rateEl = document.getElementById(ELEMENT_IDS.SUCCESS_RATE);
  if (rateEl) {
    const rate = data.success_rate || 0;
    rateEl.classList.toggle("is-bad", failed > 0 && rate < 99);
    rateEl.classList.toggle("is-warn", failed > 0 && rate >= 99);
  }
  setText("p95-strip", fmtMsExact(data.p95_latency));
  const conc = data.concurrency || (data.execution && data.execution.worker_count);
  setText("total-hint", conc ? `并发 ${fmtInt(conc)}` : "累计发出的请求");
}

// numericView 把计数统一转成数字
//
// 分布式实时流经 protojson 编码，int64 字段（请求数、状态码与错误次数）是字符串；
// 直接相加会变成字符串拼接，占比随之算错
function numericView(data) {
  const toNum = (v) => Number(v) || 0;
  const mapNum = (m) => Object.fromEntries(Object.entries(m || {}).map(([k, v]) => [k, toNum(v)]));
  const view = { ...data };
  ["total_requests", "success_requests", "failed_requests", "skipped_requests", "concurrency", "total_time_ms", "elapsed_seconds"].forEach(
    (k) => {
      if (data[k] !== undefined) view[k] = toNum(data[k]);
    },
  );
  view.status_codes = mapNum(data.status_codes);
  view.errors = mapNum(data.errors);
  view.api_stats = (data.api_stats || []).map((s) => ({ ...s, requests: toNum(s.requests), p95_ms: toNum(s.p95_ms) }));
  return view;
}

function renderOverview(raw) {
  if (!raw) return;
  const data = numericView(raw);
  lastOverviewData = data;
  renderVerdict(data);
  renderHeroHints(data);
  renderStatusBreakdown(data);
  renderErrorList(data);
  renderDistribution(data);
}

// ============ 延迟分布与 Apdex ============

let lastDistBins = [];
let lastDistTotal = 0;
let lastDistKey = "";

// fmtEdgeMs 分档刻度：亚毫秒保留一位小数，过千毫秒换成秒
function fmtEdgeMs(ms) {
  if (ms >= 1000) return `${+(ms / 1000).toFixed(3)}s`;
  return `${+ms.toFixed(3)}ms`;
}

// distRangeLabel 第 i 档覆盖的耗时区间
function distRangeLabel(i) {
  const bin = lastDistBins[i];
  if (!bin) return "";
  const prev = i > 0 ? lastDistBins[i - 1] : null;
  if (bin.open) return `> ${prev ? fmtEdgeMs(prev.le_ms) : "最大刻度"}`;
  return prev ? `${fmtEdgeMs(prev.le_ms)} ~ ${fmtEdgeMs(bin.le_ms)}` : `≤ ${fmtEdgeMs(bin.le_ms)}`;
}

// apdexRating Apdex 官方分级
function apdexRating(score) {
  if (score >= 0.94) return { text: "优秀", tone: "good" };
  if (score >= 0.85) return { text: "良好", tone: "good" };
  if (score >= 0.7) return { text: "一般", tone: "warn" };
  if (score >= 0.5) return { text: "较差", tone: "bad" };
  return { text: "不可接受", tone: "bad" };
}

// renderDistribution 延迟分布柱状图 + Apdex 卡片；报告没有直方图时整块隐藏
function renderDistribution(data, force) {
  const section = document.getElementById("distSection");
  if (!section) return;
  const bins = Array.isArray(data.latency_distribution) ? data.latency_distribution : [];
  const apdex = data.apdex;
  const has = bins.length > 0 || !!apdex;
  const shown = section.style.display !== "none";
  if (has !== shown) {
    section.style.display = has ? "" : "none";
    syncNav();
  }
  if (!has) return;

  renderApdex(apdex);

  // 数据没变就不重画：实时模式每秒都会走到这里
  const key = JSON.stringify(bins);
  if (!force && key === lastDistKey) return;
  lastDistKey = key;
  let cum = 0;
  lastDistBins = bins.map((b) => {
    cum += Number(b.count) || 0;
    return { le_ms: Number(b.le_ms) || 0, open: !!b.open, count: Number(b.count) || 0, cum };
  });
  lastDistTotal = cum;
  if (!distChart) return;
  // 首次显示时容器刚从 display:none 变为可见，宽度要重新量
  distChart.resize();
  distChart.setOption({
    xAxis: { data: lastDistBins.map((b, i) => (b.open ? `>${fmtEdgeMs(lastDistBins[i - 1] ? lastDistBins[i - 1].le_ms : 0)}` : fmtEdgeMs(b.le_ms))) },
    series: [{ data: lastDistBins.map((b) => b.count) }],
  });
  setChartEmpty("distChart", lastDistTotal === 0, "暂无延迟分布数据");
}

function renderApdex(apdex) {
  const host = document.getElementById("apdexCard");
  if (!host) return;
  if (!apdex) {
    setText("apdex-hint", "");
    setHTML(host, '<div class="list-empty">暂无 Apdex 数据</div>');
    return;
  }
  const t = Number(apdex.t_ms) || 0;
  const s = Number(apdex.satisfied) || 0;
  const tol = Number(apdex.tolerating) || 0;
  const f = Number(apdex.frustrated) || 0;
  const total = s + tol + f;
  const score = Number(apdex.score) || 0;
  const rating = apdexRating(score);
  setText("apdex-hint", `T = ${fmtEdgeMs(t)}`);
  const row = (cls, name, n, rule) => `<div class="kv-row" title="${escapeAttr(rule)}">
      <span class="code-dot ${cls}"></span>
      <span class="kv-key">${name}</span>
      <span class="kv-val">${fmtInt(n)}</span>
      <span class="kv-pct">${pct(n, total)}</span>
    </div>`;
  const seg = (cls, n, name) => (n > 0 ? `<span class="seg ${cls}" style="flex-grow:${n}" title="${name}：${n}"></span>` : "");
  setHTML(
    host,
    `<div class="apdex-head">
      <span class="apdex-score">${score.toFixed(2)}</span>
      <span class="apdex-rating ${rating.tone}">${rating.text}</span>
    </div>
    <div class="seg-bar">${seg("apdex-s", s, "满意")}${seg("apdex-t", tol, "可容忍")}${seg("apdex-f", f, "不满意")}</div>
    <div class="kv-rows">
      ${row("apdex-s", "满意", s, `耗时 ≤ ${fmtEdgeMs(t)}`)}
      ${row("apdex-t", "可容忍", tol, `${fmtEdgeMs(t)} < 耗时 ≤ ${fmtEdgeMs(4 * t)}`)}
      ${row("apdex-f", "不满意", f, `耗时 > ${fmtEdgeMs(4 * t)}，或请求失败`)}
    </div>
    <div class="apdex-note">得分 = (满意 + 可容忍 ÷ 2) ÷ 总数。失败请求一律计为不满意；≥0.94 优秀，≥0.85 良好，≥0.70 一般，≥0.50 较差。</div>`,
  );
}

// ============ 交互：区块导航、复制结论、总览下钻 ============

// setHTML 内容没变就不动 DOM
//
// 实时模式每秒重渲染：无差别地重写 innerHTML 会让悬停提示闪烁、选中的文字丢失，
// 还要白白重排一次
function setHTML(el, html) {
  if (!el) return;
  if (el.__html === html) return;
  el.__html = html;
  el.innerHTML = html;
}

// lastOverviewData 最近一次总览数据，供「复制结论」使用
let lastOverviewData = null;

// summaryText 拼一段纯文本结论：贴进群聊、工单时不依赖页面也能看懂
function summaryText(data) {
  const v = verdictOf(data);
  const lines = [`【${v.badge}】${v.title}`, verdictDetail(data)];
  lines.push(
    `QPS ${(data.qps || 0).toFixed(2)} · 成功率 ${(data.success_rate || 0).toFixed(2)}% · ` +
      `P50 ${fmtMsExact(data.p50_latency)} · P95 ${fmtMsExact(data.p95_latency)} · P99 ${fmtMsExact(data.p99_latency)} · 最大 ${fmtMsExact(data.max_latency)}`,
  );
  lines.push(
    `请求 ${fmtInt(data.total_requests)}：成功 ${fmtInt(data.success_requests)} / 失败 ${fmtInt(data.failed_requests)} / 跳过 ${fmtInt(data.skipped_requests)}`,
  );
  if (data.apdex) {
    lines.push(`Apdex ${Number(data.apdex.score || 0).toFixed(2)}（${apdexRating(Number(data.apdex.score) || 0).text}，T = ${fmtEdgeMs(Number(data.apdex.t_ms) || 0)}）`);
  }
  const criteria = (data.goal && Array.isArray(data.goal.criteria) && data.goal.criteria) || [];
  criteria.forEach((c) => lines.push(`${c.passed ? "✓" : "✕"} ${c.metric || ""} ${c.condition || ""}（实际 ${fmtNum(c.actual)}）`));
  const errs = Object.entries(data.errors || {}).sort((a, b) => b[1] - a[1]).slice(0, 3);
  errs.forEach(([msg, n]) => lines.push(`错误 ×${fmtInt(n)}：${msg}`));
  const meta = runMetaItems(data).map(([k, val]) => `${k} ${val}`);
  if (meta.length) lines.push(meta.join(" · "));
  lines.push(location.href);
  return lines.join("\n");
}

// copyText 复制到剪贴板；非安全上下文（http 内网地址）没有 clipboard API，退回 execCommand
function copyText(text) {
  if (navigator.clipboard && window.isSecureContext) {
    return navigator.clipboard.writeText(text);
  }
  return new Promise((resolve, reject) => {
    const ta = document.createElement("textarea");
    ta.value = text;
    ta.style.position = "fixed";
    ta.style.opacity = "0";
    document.body.appendChild(ta);
    ta.select();
    const ok = document.execCommand("copy");
    ta.remove();
    ok ? resolve() : reject(new Error("copy failed"));
  });
}

// toast 右下角短暂提示
function toast(text, bad) {
  let el = document.getElementById("reportToast");
  if (!el) {
    el = document.createElement("div");
    el.id = "reportToast";
    el.className = "report-toast";
    document.body.appendChild(el);
  }
  el.textContent = text;
  el.classList.toggle("is-bad", !!bad);
  el.classList.add("show");
  clearTimeout(el.__timer);
  el.__timer = setTimeout(() => el.classList.remove("show"), 1800);
}

// drillIntoAPIs 从总览的状态码 / 错误行跳到 API 汇总，展开命中的接口并打开对应下钻
function drillIntoAPIs(kind, key) {
  const hit = apiStatsCache.filter((s) =>
    kind === "code" ? s.status_codes && s.status_codes[key] !== undefined : s.errors && s.errors[key] !== undefined,
  );
  if (hit.length === 0) {
    toast("没有接口命中这一项", true);
    return;
  }
  const input = document.getElementById("apiFilter");
  if (input) input.value = "";
  hit.forEach((s) => {
    apiItemsOpen.add(s.name);
    apiDrillOpen.set(s.name, { kind, key: String(key) });
  });
  applyAPIFilter();
  const first = document.querySelector(`.api-item[data-api="${CSS.escape(hit[0].name)}"]`);
  (first || document.getElementById("apiSection")).scrollIntoView({ behavior: "smooth", block: "start" });
}

// syncNav 隐藏的区块（无失败证据、无接口统计）不出现在导航里
function syncNav() {
  document.querySelectorAll("#reportNav [data-nav]").forEach((a) => {
    const target = document.getElementById(a.getAttribute("data-nav"));
    a.style.display = target && target.style.display !== "none" ? "" : "none";
  });
}

// 当前所在区块高亮：取视口上部第一个可见区块
function bindNavHighlight() {
  if (!("IntersectionObserver" in window)) return;
  const links = Array.from(document.querySelectorAll("#reportNav [data-nav]"));
  const visible = new Map();
  const io = new IntersectionObserver(
    (entries) => {
      entries.forEach((e) => visible.set(e.target.id, e.isIntersecting));
      const current = links.find((a) => visible.get(a.getAttribute("data-nav")));
      links.forEach((a) => a.classList.toggle("is-active", a === current));
    },
    { rootMargin: "-56px 0px -55% 0px" },
  );
  links.forEach((a) => {
    const el = document.getElementById(a.getAttribute("data-nav"));
    if (el) io.observe(el);
  });
}

document.addEventListener("click", function (e) {
  if (!e.target.closest) return;
  const row = e.target.closest("[data-overview-drill]");
  if (row) {
    drillIntoAPIs(row.getAttribute("data-overview-drill"), row.getAttribute("data-key"));
    return;
  }
  if (e.target.id === "copySummaryBtn") {
    if (!lastOverviewData) return;
    copyText(summaryText(lastOverviewData)).then(
      () => toast("结论已复制"),
      () => toast("复制失败，请手动选择文本", true),
    );
    return;
  }
  // 导航锚点：平滑滚动，且不在地址栏留下 #hash（实时页刷新时 hash 会让页面跳走）
  const link = e.target.closest("#reportNav [data-nav]");
  if (link) {
    e.preventDefault();
    const el = document.getElementById(link.getAttribute("data-nav"));
    if (el) el.scrollIntoView({ behavior: "smooth", block: "start" });
  }
});

document.addEventListener("keydown", function (e) {
  if (e.key === "Enter" || e.key === " ") {
    const row = e.target.closest && e.target.closest("[data-overview-drill]");
    if (row) {
      e.preventDefault();
      row.click();
    }
  }
});

document.addEventListener("DOMContentLoaded", bindNavHighlight);

// ============ 目标闸门展示 ============
// renderGoalBanner 在结论条里列出每条目标标准及实际值；未配置目标（skipped）时隐藏
function renderGoalBanner(goal) {
  const host = document.getElementById(ELEMENT_IDS.GOAL_BANNER);
  if (!host) return;
  const criteria = goal && goal.status && goal.status !== "skipped" && Array.isArray(goal.criteria) ? goal.criteria : [];
  if (criteria.length === 0) {
    host.style.display = "none";
    host.innerHTML = "";
    return;
  }
  host.style.display = "";
  host.innerHTML = criteria
    .map((c) => {
      const ok = !!c.passed;
      return `<span class="goal-chip ${ok ? "is-ok" : "is-bad"}">
          <b>${ok ? "✓" : "✕"}</b>${escapeHtml((c.metric || "") + " " + (c.condition || ""))}
          <em>实际 ${escapeHtml(fmtNum(c.actual))}</em>
        </span>`;
    })
    .join("");
}

// ============ 失败证据链 ============
// renderEvidence 渲染失败样本证据：报文、断言与复现命令，支持正文检索与命中计数
function renderEvidence(data) {
  const section = document.getElementById(ELEMENT_IDS.EVIDENCE_SECTION);
  const list = document.getElementById(ELEMENT_IDS.EVIDENCE_LIST);
  const filter = document.getElementById(ELEMENT_IDS.EVIDENCE_FILTER);
  const counter = document.getElementById(ELEMENT_IDS.EVIDENCE_COUNT);
  if (!section || !list) return;

  const samples = (data && Array.isArray(data.failure_samples)) ? data.failure_samples : [];
  list.textContent = "";
  if (samples.length === 0) {
    section.style.display = "none";
    return;
  }
  section.style.display = "";

  const pretty = (value) => {
    if (value === undefined || value === null || value === "") return "（空）";
    if (typeof value === "string") {
      try {
        return JSON.stringify(JSON.parse(value), null, 2);
      } catch (_) {
        return value;
      }
    }
    try {
      return JSON.stringify(value, null, 2);
    } catch (_) {
      return String(value);
    }
  };

  const makeBlock = (title, content) => {
    const wrap = document.createElement("div");
    wrap.style.marginTop = "8px";
    const label = document.createElement("div");
    label.textContent = title;
    label.style.fontSize = "12px";
    label.style.fontWeight = "600";
    label.style.color = "var(--muted-foreground, #64748b)";
    wrap.appendChild(label);
    const pre = document.createElement("pre");
    pre.textContent = content;
    pre.style.margin = "4px 0 0";
    pre.style.padding = "8px 10px";
    pre.style.borderRadius = "8px";
    pre.style.background = "var(--muted, #f1f5f9)";
    pre.style.fontSize = "12px";
    pre.style.whiteSpace = "pre-wrap";
    pre.style.wordBreak = "break-all";
    pre.style.maxHeight = "220px";
    pre.style.overflow = "auto";
    wrap.appendChild(pre);
    return wrap;
  };

  samples.forEach((sample, index) => {
    const card = document.createElement("div");
    card.className = "api-sample evidence-card";
    card.dataset.index = String(index);
    card.style.marginBottom = "10px";
    card.style.padding = "12px";
    card.style.borderRadius = "10px";
    card.style.border = "1px solid var(--border, #e2e8f0)";

    const head = document.createElement("div");
    head.style.display = "flex";
    head.style.flexWrap = "wrap";
    head.style.gap = "8px";
    head.style.alignItems = "center";
    head.style.fontSize = "13px";
    const title = document.createElement("strong");
    title.textContent = `#${index + 1} ${sample.method || ""} ${sample.url || ""}`.trim();
    head.appendChild(title);
    const status = document.createElement("span");
    status.textContent = `状态 ${sample.status_code || 0}`;
    status.style.color = sample.status_code >= 400 ? "#b91c1c" : "inherit";
    head.appendChild(status);
    const duration = document.createElement("span");
    duration.textContent = `耗时 ${Number(sample.duration || 0) / 1e6} ms`;
    head.appendChild(duration);
    if (sample.trace_id) {
      const trace = document.createElement("span");
      trace.textContent = `trace ${sample.trace_id}`;
      trace.style.color = "var(--muted-foreground, #64748b)";
      head.appendChild(trace);
    }
    if (sample.error) {
      const err = document.createElement("span");
      err.textContent = sample.error;
      err.style.color = "#b91c1c";
      head.appendChild(err);
    }
    card.appendChild(head);

    const failedVerifications = (Array.isArray(sample.verifications) ? sample.verifications : [])
      .filter((item) => !item.success && !item.skipped);
    if (failedVerifications.length > 0) {
      card.appendChild(makeBlock(
        `断言未通过（${failedVerifications.length}）`,
        failedVerifications.map((item) => `${item.type || ""} ${item.field || ""} ${item.message || ""}`.trim()).join("\n")
      ));
    }
    card.appendChild(makeBlock("请求头", pretty(sample.headers)));
    card.appendChild(makeBlock("请求体", pretty(sample.body)));
    card.appendChild(makeBlock("响应头", pretty(sample.response_headers)));
    card.appendChild(makeBlock("响应体", pretty(sample.response_body)));

    if (sample.curl) {
      const curlBlock = makeBlock("复现命令（敏感请求头已脱敏）", sample.curl);
      const copy = document.createElement("button");
      copy.type = "button";
      copy.className = "btn btn-sm";
      copy.textContent = "复制命令";
      copy.style.marginTop = "6px";
      copy.addEventListener("click", () => {
        if (navigator.clipboard && navigator.clipboard.writeText) {
          navigator.clipboard.writeText(sample.curl).then(() => {
            copy.textContent = "已复制";
            setTimeout(() => { copy.textContent = "复制命令"; }, 1500);
          }).catch(() => {});
        }
      });
      curlBlock.appendChild(copy);
      card.appendChild(curlBlock);
    }

    list.appendChild(card);
  });

  const applyFilter = () => {
    const keyword = (filter && filter.value ? filter.value : "").trim().toLowerCase();
    let matched = 0;
    Array.from(list.children).forEach((card) => {
      const hit = !keyword || (card.textContent || "").toLowerCase().includes(keyword);
      card.style.display = hit ? "" : "none";
      if (hit) matched++;
    });
    if (counter) {
      counter.textContent = keyword
        ? `匹配 ${matched} / ${samples.length} 条`
        : `共 ${samples.length} 条失败样本`;
    }
  };
  if (filter) {
    filter.oninput = applyFilter;
  }
  applyFilter();
}

// ============ 静态模式数据更新 ============
function updateStaticMetrics(data) {
  renderGoalBanner(data && data.goal);
  renderOverview(data);
  renderEvidence(data);
  const setTextContent = (id, value) => {
    const elem = document.getElementById(id);
    if (elem) elem.textContent = value;
  };

  // 使用与实时报告相同的元素ID
  setTextContent(ELEMENT_IDS.TOTAL_REQUESTS, data.total_requests || 0);
  setTextContent(ELEMENT_IDS.SUCCESS_REQUESTS, data.success_requests || 0);
  setTextContent(ELEMENT_IDS.FAILED_REQUESTS, data.failed_requests || 0);
  setTextContent(ELEMENT_IDS.SKIPPED_REQUESTS, data.skipped_requests || 0);
  setTextContent(ELEMENT_IDS.SUCCESS_RATE, (data.success_rate || 0).toFixed(2) + "%");
  setTextContent(ELEMENT_IDS.QPS, (data.qps || 0).toFixed(2));
  updateQPSHint(data);
  setTextContent(ELEMENT_IDS.AVG_DURATION, (data.avg_latency || 0).toFixed(2) + "ms");
  
  // 响应时间统计
  setTextContent(ELEMENT_IDS.MIN_DURATION, (data.min_latency || 0).toFixed(2) + "ms");
  setTextContent(ELEMENT_IDS.MAX_DURATION, (data.max_latency || 0).toFixed(2) + "ms");
  
  // 百分位统计
  setTextContent(ELEMENT_IDS.P50, (data.p50_latency || 0).toFixed(2) + "ms");
  setTextContent(ELEMENT_IDS.P90, (data.p90_latency || 0).toFixed(2) + "ms");
  setTextContent(ELEMENT_IDS.P95, (data.p95_latency || 0).toFixed(2) + "ms");
  setTextContent(ELEMENT_IDS.P99, (data.p99_latency || 0).toFixed(2) + "ms");
  
  // 静态报告特有的：测试时长（使用total_time）
  const totalTimeSec = data.total_time_ms ? (data.total_time_ms / 1000).toFixed(2) : 0;
  setTextContent(ELEMENT_IDS.TEST_DURATION, totalTimeSec + "s");
}

function updateChartsFromData(data) {
  // 先画时序：分布式报告没有逐条明细，但带聚合时序，不能以明细为前提
  const hasSeries = updateTimeseriesChart(data);
  if (!hasSeries && data.request_details && data.request_details.length > 0 && durationChart) {
    // 旧版 JSON 没有时序数据：退化为「最后 1000 条请求耗时」
    const recentDetails = data.request_details.slice(-1000);
    const durations = recentDetails.map((d) => d.duration / 1000000);

    showDegradedTrendChart(durations);
  }

  setChartEmpty(ELEMENT_IDS.DURATION_CHART, !hasSeries && !(data.request_details && data.request_details.length), "报告没有时序数据");
  setChartEmpty(ELEMENT_IDS.QPS_CHART, !hasSeries, "报告没有时序数据");
}

// ============ 明细渲染 ============
// emptyDetailsText 明细为空时说明原因：分布式最终报告不内嵌逐条明细，
// 与「本次没有请求」不是一回事，只写「无请求数据」会被误读成数据丢失
let staticReportData = null;
function emptyDetailsText() {
  const d = staticReportData;
  if (d && (d.total_requests || 0) > 0 && !(allDetailsData && allDetailsData.length)) {
    if ((d.run_mode || (d.execution && d.execution.mode)) === "master") {
      return "分布式报告不内嵌逐条明细（明细保存在各节点）。任务运行期间可从任务详情页的「实时报告」查看；失败样本见上方 API 汇总与失败证据链";
    }
    return "报告未包含逐条明细（生成时关闭了明细或超出保存上限）；失败样本见上方 API 汇总";
  }
  return "没有符合条件的请求";
}

function renderStaticDetails(details) {
  const tbody = document.getElementById(ELEMENT_IDS.DETAILS_TBODY);
  if (!details || details.length === 0) {
    tbody.innerHTML =
      `<tr><td colspan="12" class="table-empty">${escapeHtml(emptyDetailsText())}</td></tr>`;
    return;
  }

  tbody.innerHTML = details
    .map((req, index) => {
      const statusClass = req.skipped ? "status-warning" : (req.success ? "status-success" : "status-error");
      const statusText = req.skipped ? "⏭ 跳过" : (req.success ? "✓ 成功" : "✗ 失败");
      const detailsId = "details-" + index;
      
      // 验证状态：考虑跳过、成功、失败三种情况
      let verifyStatus = "-";
      let verifyClass = "";
      if (req.verifications && req.verifications.length > 0) {
        const allSkipped = req.verifications.every((v) => v.skipped);
        const allSuccess = req.verifications.every((v) => v.success || v.skipped);
        
        if (allSkipped) {
          verifyStatus = VERIFY_STATUS.SKIPPED.icon + " " + VERIFY_STATUS.SKIPPED.text;
          verifyClass = VERIFY_STATUS.SKIPPED.class;
        } else if (allSuccess) {
          verifyStatus = VERIFY_STATUS.SUCCESS.icon + " " + VERIFY_STATUS.SUCCESS.text;
          verifyClass = VERIFY_STATUS.SUCCESS.class;
        } else {
          verifyStatus = VERIFY_STATUS.FAILED.icon + " " + VERIFY_STATUS.FAILED.text;
          verifyClass = VERIFY_STATUS.FAILED.class;
        }
      }

      let html = '<tr style="cursor:pointer;" onclick="toggleDetails(\'' + detailsId + '\')">';
      html += "<td>" + (index + 1) + "</td>";
      
      // 根据运行模式决定是否显示GroupID和APIName
      if (window.reportData && window.reportData.run_mode != 'cli') {
        html += "<td>" + (req.group_id || "-") + "</td>";
        html += "<td>" + (req.api_name || "-") + "</td>";
      }
      
      html += "<td>" + (req.timestamp ? new Date(req.timestamp).toLocaleTimeString() : "-") + "</td>";
      html +=
        '<td style="max-width:300px;overflow:hidden;text-overflow:ellipsis;" title="' +
        (req.url || req.request_url || "") +
        '">' +
        (req.url || req.request_url || "") +
        "</td>";
      html += "<td>" + formatHttpMethod(req.method || req.request_method) + "</td>";
      html += "<td>" + ((req.duration ? req.duration / 1000000 : req.duration_ms) || 0).toFixed(2) + "ms</td>";
      html += "<td>" + (req.skipped ? '-' : (req.status_code || 0)) + "</td>";
      html +=
        '<td class="' +
        statusClass +
        '">' +
        statusText +
        "</td>";
      html += '<td class="' + verifyClass + '">' + verifyStatus + "</td>";
      html += "<td>" + formatBytes(req.size || 0) + "</td>";
      html +=
        '<td onclick="event.stopPropagation();"><button class="detail-btn" onclick="toggleDetails(\'' +
        detailsId +
        "')\">查看详情</button></td>";
      html += "</tr>";
      html +=
        '<tr id="' + detailsId + '" class="detail-row" style="display:none;">';
      html += '<td colspan="12"><div class="detail-content">';
      html += generateDetailContent(req);
      html += "</div></td></tr>";
      return html;
    })
    .join("");
}

// ============ Tab和筛选 ============
// syncInitialTab 让 URL 指定的初始 Tab 与按钮高亮一致 | EN Highlights the tab chosen by the URL
function syncInitialTab() {
  const target = document.getElementById('tab-' + currentTab);
  if (!target) return;
  document.querySelectorAll(".tab-btn").forEach((btn) => btn.classList.remove("active"));
  target.classList.add("active");
}

function switchTab(tab) {
  currentTab = tab;
  document
    .querySelectorAll(".tab-btn")
    .forEach((btn) => btn.classList.remove("active"));
  document.getElementById('tab-' + tab).classList.add("active");
  
  // 收起所有展开的详情行
  const detailRows = document.querySelectorAll('.detail-row');
  detailRows.forEach(row => {
    row.style.display = 'none';
    row.classList.remove('show');
  });
  
  // 清空实时模式的展开记录
  if (typeof openDetails !== 'undefined') {
    openDetails.clear();
  }
  
  // 重置到第一页
  currentPage = 1;
  
  // 实时模式：直接从服务器加载新Tab的数据
  if (isRealtime) {
    loadRealtimePageData();
  } else {
    // 静态模式：客户端筛选
    filterDetails();
  }
}

function filterDetails() {
  const searchValue = document.getElementById(ELEMENT_IDS.SEARCH_PATH).value.toLowerCase();
  const methodFilter = document.getElementById(ELEMENT_IDS.METHOD_FILTER).value;
  const statusFilter = document.getElementById(ELEMENT_IDS.STATUS_FILTER).value;
  const durationFilter = document.getElementById(ELEMENT_IDS.DURATION_FILTER).value;

  filteredData = allDetailsData;

  if (currentTab === TAB_NAMES.SUCCESS) {
    filteredData = filteredData.filter((d) => d.success && !d.skipped);
  } else if (currentTab === TAB_NAMES.FAILED) {
    filteredData = filteredData.filter((d) => !d.success && !d.skipped);
  } else if (currentTab === TAB_NAMES.SKIPPED) {
    filteredData = filteredData.filter((d) => d.skipped);
  }

  if (searchValue) {
    filteredData = filteredData.filter(
      (d) =>
        (d.url || "").toLowerCase().includes(searchValue) ||
        (d.request_url || "").toLowerCase().includes(searchValue)
    );
  }

  if (methodFilter) {
    filteredData = filteredData.filter(
      (d) => (d.method || d.request_method || "").toUpperCase() === methodFilter
    );
  }

  if (statusFilter) {
    filteredData = filteredData.filter((d) => {
      const code = d.status_code || 0;
      if (statusFilter === "2xx") return code >= 200 && code < 300;
      if (statusFilter === "3xx") return code >= 300 && code < 400;
      if (statusFilter === "4xx") return code >= 400 && code < 500;
      if (statusFilter === "5xx") return code >= 500 && code < 600;
      return true;
    });
  }

  if (durationFilter) {
    filteredData = filteredData.filter((d) => {
      const durationMs =
        d.duration_ms || (d.duration ? d.duration / 1000000 : 0);
      if (durationFilter === "<100") return durationMs < 100;
      if (durationFilter === "100-500")
        return durationMs >= 100 && durationMs < 500;
      if (durationFilter === "500-1000")
        return durationMs >= 500 && durationMs < 1000;
      if (durationFilter === ">1000") return durationMs >= 1000;
      return true;
    });
  }

  updateTabCounts();
  currentPage = 1;
  renderPage();
}

function clearFilters() {
  document.getElementById(ELEMENT_IDS.SEARCH_PATH).value = "";
  document.getElementById(ELEMENT_IDS.METHOD_FILTER).value = "";
  document.getElementById(ELEMENT_IDS.STATUS_FILTER).value = "";
  document.getElementById(ELEMENT_IDS.DURATION_FILTER).value = "";
  filterDetails();
}

function updateTabCounts() {
  // 实时模式使用服务器返回的真实统计数据，静态模式使用客户端数据
  if (isRealtime && window.realtimeStats) {
    // 使用从 /api/details 接口获取的真实统计数据
    document.getElementById(ELEMENT_IDS.COUNT_ALL).textContent = window.realtimeStats.total_requests || 0;
    document.getElementById(ELEMENT_IDS.COUNT_SUCCESS).textContent = window.realtimeStats.success_count || 0;
    document.getElementById(ELEMENT_IDS.COUNT_FAILED).textContent = window.realtimeStats.failed_count || 0;
    document.getElementById(ELEMENT_IDS.COUNT_SKIPPED).textContent = window.realtimeStats.skipped_count || 0;
  } else {
    // 静态模式使用客户端加载的详情数据计算
    const total = allDetailsData.length;
    const skipped = allDetailsData.filter((d) => d.skipped).length;
    const success = allDetailsData.filter((d) => d.success && !d.skipped).length;
    const failed = allDetailsData.filter((d) => !d.success && !d.skipped).length;

    document.getElementById(ELEMENT_IDS.COUNT_ALL).textContent = total;
    document.getElementById(ELEMENT_IDS.COUNT_SUCCESS).textContent = success;
    document.getElementById(ELEMENT_IDS.COUNT_FAILED).textContent = failed;
    document.getElementById(ELEMENT_IDS.COUNT_SKIPPED).textContent = skipped;
  }
}

// ============ 分页 ============
function renderPage() {
  // 实时模式：从服务器加载数据（支持真正的分页）
  if (isRealtime) {
    loadRealtimePageData();
  } else {
    // 静态模式：使用客户端内存分页
    const start = (currentPage - 1) * pageSize;
    const end = start + pageSize;
    const pageData = filteredData.slice(start, end);
    renderStaticDetails(pageData);
    updatePaginationControls();
    
    const paginationEl = document.getElementById(ELEMENT_IDS.PAGINATION);
    if (paginationEl && filteredData.length > pageSize) {
      paginationEl.style.display = "flex";
    } else if (paginationEl) {
      paginationEl.style.display = "none";
    }
  }
}

function updatePaginationControls() {
  // 实时模式使用服务器返回的真实总数和计数器总数
  let displayTotal;
  if (isRealtime && window.realtimeStats) {
    // 根据当前 tab 显示对应的总数
    switch (currentTab) {
      case TAB_NAMES.SUCCESS:
        displayTotal = window.realtimeStats.success_count || 0;
        break;
      case TAB_NAMES.FAILED:
        displayTotal = window.realtimeStats.failed_count || 0;
        break;
      case TAB_NAMES.SKIPPED:
        displayTotal = window.realtimeStats.skipped_count || 0;
        break;
      default:
        displayTotal = window.realtimeStats.total_requests || 0;
    }
  } else {
    // 静态模式使用客户端筛选后的总数
    displayTotal = filteredData.length;
  }
  
  const totalPages = Math.ceil(displayTotal / pageSize) || 1;

  document.getElementById(ELEMENT_IDS.CURRENT_PAGE).textContent = currentPage;
  document.getElementById(ELEMENT_IDS.TOTAL_PAGES).textContent = totalPages;
  document.getElementById(ELEMENT_IDS.TOTAL_RECORDS).textContent = displayTotal;

  document.getElementById(ELEMENT_IDS.FIRST_BTN).disabled = currentPage === 1;
  document.getElementById(ELEMENT_IDS.PREV_BTN).disabled = currentPage === 1;
  document.getElementById(ELEMENT_IDS.NEXT_BTN).disabled = currentPage >= totalPages;
  document.getElementById(ELEMENT_IDS.LAST_BTN).disabled = currentPage >= totalPages;
  
  // 显示分页控件
  const paginationEl = document.getElementById(ELEMENT_IDS.PAGINATION);
  if (paginationEl && displayTotal > pageSize) {
    paginationEl.style.display = "flex";
  } else if (paginationEl) {
    paginationEl.style.display = "none";
  }
}

function goToFirstPage() {
  currentPage = 1;
  renderPage();
}

function previousPage() {
  if (currentPage > 1) {
    currentPage--;
    renderPage();
  }
}

function nextPage() {
  // 实时模式：使用服务器总数，静态模式：使用客户端筛选后的总数
  let displayTotal;
  if (isRealtime && window.realtimeStats) {
    switch (currentTab) {
      case TAB_NAMES.SUCCESS:
        displayTotal = window.realtimeStats.success_count || 0;
        break;
      case TAB_NAMES.FAILED:
        displayTotal = window.realtimeStats.failed_count || 0;
        break;
      case TAB_NAMES.SKIPPED:
        displayTotal = window.realtimeStats.skipped_count || 0;
        break;
      default:
        displayTotal = window.realtimeStats.total_requests || 0;
    }
  } else {
    displayTotal = filteredData.length;
  }
  
  const totalPages = Math.ceil(displayTotal / pageSize);
  if (currentPage < totalPages) {
    currentPage++;
    renderPage();
  }
}

function goToLastPage() {
  // 实时模式：使用服务器总数，静态模式：使用客户端筛选后的总数
  let displayTotal;
  if (isRealtime && window.realtimeStats) {
    switch (currentTab) {
      case TAB_NAMES.SUCCESS:
        displayTotal = window.realtimeStats.success_count || 0;
        break;
      case TAB_NAMES.FAILED:
        displayTotal = window.realtimeStats.failed_count || 0;
        break;
      case TAB_NAMES.SKIPPED:
        displayTotal = window.realtimeStats.skipped_count || 0;
        break;
      default:
        displayTotal = window.realtimeStats.total_requests || 0;
    }
  } else {
    displayTotal = filteredData.length;
  }
  
  const totalPages = Math.ceil(displayTotal / pageSize) || 1;
  currentPage = totalPages;
  renderPage();
}

function changePageSize() {
  pageSize = parseInt(document.getElementById(ELEMENT_IDS.PAGE_SIZE_SELECT).value);
  currentPage = 1;
  renderPage();
}

// ============ 工具函数 ============
function escapeHtml(text) {
  if (!text) return "";
  const div = document.createElement("div");
  div.textContent = text;
  return div.innerHTML;
}

// escapeAttr 供双引号属性值使用
//
// escapeHtml 走的是 textContent -> innerHTML，这条路径不转义引号：
// 错误文本里只要出现一个 " 就能把属性提前闭合，整段标记就歪了
function escapeAttr(text) {
  if (text === null || text === undefined) return "";
  return String(text)
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;")
    .replace(/'/g, "&#39;");
}

function toggleDetails(detailsId) {
  const row = document.getElementById(detailsId);
  if (row) {
    row.style.display = row.style.display === "none" ? "table-row" : "none";
  }
}

function formatBytes(bytes) {
  if (bytes === 0) return "0B";
  const k = FORMAT_CONFIG.BYTES_UNIT;
  const i = Math.floor(Math.log(bytes) / Math.log(k));
  return (bytes / Math.pow(k, i)).toFixed(FORMAT_CONFIG.DECIMAL_PLACES) + SIZE_UNITS[i];
}

function copyToClipboard(elementId, btnElement) {
  const element = document.getElementById(elementId);
  if (element) {
    const text = element.textContent;
    navigator.clipboard.writeText(text).then(() => {
      if (btnElement) {
        const originalText = btnElement.textContent;
        btnElement.textContent = '✓ 已复制';
        btnElement.style.background = '#38ef7d';
        setTimeout(() => {
          btnElement.textContent = originalText;
          btnElement.style.background = '#667eea';
        }, 2000);
      }
    }).catch(err => {
      console.error('复制失败:', err);
      alert('复制失败,请手动复制');
    });
  }
}

function formatCodeBlock(content, label) {
  if (!content) return '';
  
  const trimmed = content.trim();
  let isJson = false;
  let formatted = content;
  
  // 尝试解析为JSON
  if (trimmed.startsWith('{') || trimmed.startsWith('[')) {
    try {
      const parsed = JSON.parse(content);
      formatted = JSON.stringify(parsed);
      isJson = true;
    } catch (e) {
      // 不是有效的JSON,保持原样
    }
  }
  
  const blockId = 'code-' + Math.random().toString(36).substr(2, 9);
  return '<div class="detail-section"><strong>' + label + (isJson ? ' (JSON)' : '') + ':</strong>' +
    '<div style="position:relative;">' +
    '<button onclick="copyToClipboard(\'' + blockId + '\', this)" ' +
    'style="position:absolute;right:8px;top:8px;padding:6px 12px;background:#667eea;color:white;border:none;border-radius:4px;cursor:pointer;font-size:12px;z-index:10;">' +
    '📋 复制</button>' +
    '<pre id="' + blockId + '" style="background:#f8f9fa;padding:12px;border-radius:4px;border:1px solid #e9ecef;margin-top:8px;max-height:400px;overflow-y:auto;overflow-x:hidden;white-space:pre-wrap;word-wrap:break-word;word-break:break-all;">' +
    escapeHtml(formatted) +
    '</pre></div></div>';
}

// REQUEST_STORE_LIMIT 请求数据暂存的条数上限
//
// 这份暂存只服务于「复制为 curl」「重放」这类按钮，而按钮只可能作用在
// 当前看得见的行上，几百条绰绰有余
const REQUEST_STORE_LIMIT = 500;
const requestStoreOrder = [];

// rememberRequest 暂存一条请求数据，超出上限时淘汰最旧的
//
// 原先是直接 window.requestDataStore[reqId] = req，键是每次渲染新取的随机串，
// 且从不删除实时模式每秒重渲染一整页明细，一页 20 行就是每秒 20 条新条目，
// 每条还挂着完整的响应体 —— 跑一小时攒下七万多条，页面越开越卡
function rememberRequest(reqId, req) {
  if (!window.requestDataStore) {
    window.requestDataStore = {};
  }
  if (!(reqId in window.requestDataStore)) {
    requestStoreOrder.push(reqId);
  }
  window.requestDataStore[reqId] = req;
  while (requestStoreOrder.length > REQUEST_STORE_LIMIT) {
    delete window.requestDataStore[requestStoreOrder.shift()];
  }
}

function generateDetailContent(req) {
  const tabId = 'tab-' + Math.random().toString(36).substr(2, 9);
  const reqId = 'req-' + Math.random().toString(36).substr(2, 9);
  const menuId = 'menu-' + reqId;
  
  // 将请求数据保存到全局变量供按钮使用（在生成HTML之前）
  rememberRequest(reqId, req);
  
  let html = '<div class="detail-tabs-container">';
  
  // 跳过提示
  if (req.skipped) {
    html += '<div style="padding:12px;background:#fff3cd;border-left:4px solid #ffc107;color:#856404;margin-bottom:15px;border-radius:4px;">';
    html += '<strong>⚠️ 此请求已跳过:</strong> ' + escapeHtml(req.skip_reason || '依赖的API失败');
    html += '<div style="margin-top:5px;font-size:13px;">下方显示的是配置的请求信息和验证规则（未实际执行）</div>';
    html += '</div>';
  }
  
  // Tab按钮和更多操作在同一行
  html += '<div style="display:flex;justify-content:space-between;align-items:center;border-bottom:2px solid #e9ecef;background:white;margin-bottom:20px;">';
  
  // 左侧：Tab按钮
  html += '<div class="detail-tabs-header" style="border-bottom:none;flex:1;">';
  html += '<button class="detail-tab-btn active" onclick="switchDetailTab(event, \'' + tabId + '-url\')">请求信息</button>';
  
  if (req.headers || req.request_headers) {
    html += '<button class="detail-tab-btn" onclick="switchDetailTab(event, \'' + tabId + '-headers\')">Headers</button>';
  }
  
  if (req.body || req.request_body) {
    html += '<button class="detail-tab-btn" onclick="switchDetailTab(event, \'' + tabId + '-reqbody\')">请求Body</button>';
  }
  
  // 只有非跳过请求才显示响应Body
  if (!req.skipped && req.response_body) {
    html += '<button class="detail-tab-btn" onclick="switchDetailTab(event, \'' + tabId + '-respbody\')">响应Body</button>';
  }
  
  if (req.extracted_vars && Object.keys(req.extracted_vars).length > 0) {
    html += '<button class="detail-tab-btn" onclick="switchDetailTab(event, \'' + tabId + '-extracted\')" style="color:#667eea;">📦 提取变量</button>';
  }
  
  if (req.verifications && req.verifications.length > 0) {
    // 判断验证状态：跳过、全部通过、有失败
    const allSkipped = req.verifications.every(v => v.skipped);
    const allPassed = req.verifications.every(v => v.success || v.skipped);
    
    let statusConfig;
    if (allSkipped) {
      statusConfig = VERIFY_STATUS.SKIPPED;
    } else if (allPassed) {
      statusConfig = VERIFY_STATUS.SUCCESS;
    } else {
      statusConfig = VERIFY_STATUS.FAILED;
    }
    
    html += '<button class="detail-tab-btn" onclick="switchDetailTab(event, \'' + tabId + '-verify\')" style="color:' + statusConfig.color + ';">' + 
      statusConfig.icon + ' ' + statusConfig.text + '</button>';
  }
  
  if (req.error) {
    html += '<button class="detail-tab-btn" onclick="switchDetailTab(event, \'' + tabId + '-error\')">错误</button>';
  }
  
  html += '</div>'; // 结束 detail-tabs-header
  
  // 右侧：更多操作下拉菜单
  html += '<div class="action-dropdown" style="margin:0 10px;">';
  html += '  <button class="action-dropdown-btn" onclick="toggleActionMenu(\''+menuId+'\', event)">';
  html += '    <span>⚙️</span> 更多操作 <span style="margin-left:auto;">▼</span>';
  html += '  </button>';
  html += '  <div id="'+menuId+'" class="action-dropdown-menu">';
  html += '    <div class="action-dropdown-menu-item" onclick="copyAs(window.requestDataStore[\''+reqId+'\'], \'full-request\', this)" style="font-weight:600;color:#667eea;">';
  html += '      <span>📄</span> 复制完整请求';
  html += '    </div>';
  html += '    <div class="action-menu-section">复制为代码</div>';
  html += '    <div class="action-dropdown-menu-item" onclick="copyAs(window.requestDataStore[\''+reqId+'\'], \'go-stress\', this)" style="font-weight:600;color:#10b981;">';
  html += '      <span>🚀</span> go-stress';
  html += '    </div>';
  html += '    <div class="action-dropdown-menu-item" onclick="copyAs(window.requestDataStore[\''+reqId+'\'], \'curl-bash\', this)">';
  html += '      <span>📋</span> curl (bash)';
  html += '    </div>';
  html += '    <div class="action-dropdown-menu-item" onclick="copyAs(window.requestDataStore[\''+reqId+'\'], \'curl-cmd\', this)">';
  html += '      <span>📋</span> curl (cmd)';
  html += '    </div>';
  html += '    <div class="action-dropdown-menu-item" onclick="copyAs(window.requestDataStore[\''+reqId+'\'], \'powershell\', this)">';
  html += '      <span>💻</span> PowerShell';
  html += '    </div>';
  html += '    <div class="action-menu-section">操作</div>';
  html += '    <div class="action-dropdown-menu-item" onclick="replayRequest(window.requestDataStore[\''+reqId+'\'], this)">';
  html += '      <span>🔄</span> 重放请求';
  html += '    </div>';
  html += '  </div>';
  html += '</div>';
  
  html += '</div>'; // 结束 flex 容器
  
  // Tab内容
  html += '<div class="detail-tabs-content">';
  
  // 请求信息Tab
  html += '<div id="' + tabId + '-url" class="detail-tab-content active">';
  html += '<div class="detail-section"><strong>请求URL:</strong><pre>' + escapeHtml(req.url || req.request_url || "") + '</pre></div>';
  if (req.query || req.request_query) {
    html += '<div class="detail-section"><strong>请求Query:</strong><pre>' + escapeHtml(req.query || req.request_query) + '</pre></div>';
  }
  html += '<div class="detail-section"><strong>请求方法:</strong> ' + formatHttpMethod(req.method || req.request_method) + '</div>';
  html += '<div class="detail-section"><strong>响应时间:</strong><pre>' + ((req.duration ? req.duration / 1000000 : req.duration_ms) || 0).toFixed(2) + 'ms</pre></div>';
  html += '<div class="detail-section"><strong>状态码:</strong><pre>' + (req.status_code || 0) + '</pre></div>';
  // 两个追踪 ID 分开列：trace_id 是本工具发出去的，server_trace_id 是对端回带的，
  // 查对方日志时该拿哪一个取决于对方有没有接 W3C 链路
  if (req.trace_id) {
    html += '<div class="detail-section"><strong>Trace ID (本工具发出):</strong><pre>' + escapeHtml(req.trace_id) + '</pre></div>';
  }
  if (req.server_trace_id) {
    const from = req.server_trace_header ? ' · 来自响应头 ' + escapeHtml(req.server_trace_header) : '';
    html += '<div class="detail-section"><strong>服务端 Trace ID' + from + ':</strong><pre>' + escapeHtml(req.server_trace_id) + '</pre></div>';
  }
  html += '</div>';
  
  // Headers Tab
  if (req.headers || req.request_headers) {
    const headers = req.headers || req.request_headers;
    const headerId = 'headers-' + Math.random().toString(36).substr(2, 9);
    let headersText = '';
    
    if (typeof headers === 'object' && headers !== null) {
      headersText = Object.entries(headers)
        .map(([key, value]) => `${key}: ${value}`)
        .join('\n');
    } else {
      headersText = headers;
    }
    
    html += '<div id="' + tabId + '-headers" class="detail-tab-content">';
    html += '<div style="position:relative;">';
    html += '<button onclick="copyToClipboard(\'' + headerId + '\', this)" ' +
      'style="position:absolute;right:8px;top:8px;padding:6px 12px;background:#667eea;color:white;border:none;border-radius:4px;cursor:pointer;font-size:12px;z-index:10;">' +
      '📋 复制</button>';
    html += '<pre id="' + headerId + '" style="background:#f8f9fa;padding:12px;border-radius:4px;border:1px solid #e9ecef;margin-top:8px;max-height:500px;overflow-y:auto;overflow-x:hidden;white-space:pre-wrap;word-wrap:break-word;word-break:break-all;">' +
      escapeHtml(headersText) + '</pre></div></div>';
  }
  
  // 请求Body Tab
  if (req.body || req.request_body) {
    html += '<div id="' + tabId + '-reqbody" class="detail-tab-content">';
    html += formatCodeBlock(req.body || req.request_body, '请求Body').replace('<div class="detail-section"><strong>请求Body', '<div style="margin:0"><strong>请求Body');
    html += '</div>';
  }
  
  // 响应Body Tab
  if (req.response_body) {
    const responseBody = req.response_body;
    const trimmed = responseBody.trim();
    const isHtml = trimmed.toLowerCase().startsWith('<!doctype html') || trimmed.toLowerCase().startsWith('<html');
    
    html += '<div id="' + tabId + '-respbody" class="detail-tab-content">';
    
    if (isHtml) {
      const htmlId = 'html-' + Math.random().toString(36).substr(2, 9);
      html += '<iframe srcdoc="' + escapeHtml(responseBody).replace(/"/g, '&quot;') + '" ' +
        'style="width:100%;height:450px;border:1px solid #ddd;border-radius:4px;background:white;margin-bottom:10px;"></iframe>';
      html += '<details><summary style="cursor:pointer;color:#667eea;user-select:none;">📄 查看HTML源码</summary>';
      html += '<div style="position:relative;margin-top:10px;">';
      html += '<button onclick="copyToClipboard(\'' + htmlId + '\', this)" ' +
        'style="position:absolute;right:8px;top:8px;padding:6px 12px;background:#667eea;color:white;border:none;border-radius:4px;cursor:pointer;font-size:12px;z-index:10;">' +
        '📋 复制</button>';
      html += '<pre id="' + htmlId + '" style="background:#f8f9fa;padding:12px;border-radius:4px;border:1px solid #e9ecef;max-height:400px;overflow:auto;">' +
        escapeHtml(responseBody) + '</pre></div></details>';
    } else {
      html += formatCodeBlock(responseBody, '响应Body').replace('<div class="detail-section"><strong>响应Body', '<div style="margin:0"><strong>响应Body');
    }
    
    html += '</div>';
  }
  
  // 提取变量Tab
  if (req.extracted_vars && Object.keys(req.extracted_vars).length > 0) {
    html += '<div id="' + tabId + '-extracted" class="detail-tab-content">';
    html += '<div style="background:#f8f9fa;padding:15px;border-radius:8px;">';
    html += '<div style="margin-bottom:15px;color:#667eea;font-weight:bold;font-size:14px;">📦 提取的变量 (' + Object.keys(req.extracted_vars).length + ' 个)</div>';
    
    Object.entries(req.extracted_vars).forEach(([key, value]) => {
      html += '<div style="background:white;padding:12px;border-radius:6px;margin-bottom:10px;border:1px solid #e9ecef;">';
      html += '<div style="display:flex;align-items:center;justify-content:space-between;margin-bottom:8px;">';
      html += '<strong style="color:#667eea;font-size:13px;">🔑 ' + escapeHtml(key) + '</strong>';
      html += '<button onclick="copyToClipboard(\'extracted-' + tabId + '-' + key.replace(/[^a-zA-Z0-9]/g, '_') + '\', this)" ' +
        'style="padding:4px 10px;background:#667eea;color:white;border:none;border-radius:3px;cursor:pointer;font-size:11px;">复制</button>';
      html += '</div>';
      html += '<pre id="extracted-' + tabId + '-' + key.replace(/[^a-zA-Z0-9]/g, '_') + '" style="background:#f8f9fa;padding:10px;border-radius:4px;margin:0;font-size:13px;word-break:break-all;white-space:pre-wrap;">' +
        escapeHtml(String(value)) + '</pre>';
      html += '</div>';
    });
    
    html += '</div></div>';
  }
  
  // 验证结果Tab
  if (req.verifications && req.verifications.length > 0) {
    html += '<div id="' + tabId + '-verify" class="detail-tab-content">';
    html += '<div style="background:#f8f9fa;padding:15px;border-radius:8px;">';
    
    req.verifications.forEach((verify, idx) => {
      // 根据验证状态获取样式配置
      let statusConfig;
      if (verify.skipped) {
        statusConfig = VERIFY_STATUS.SKIPPED;
      } else if (verify.success) {
        statusConfig = VERIFY_STATUS.SUCCESS;
      } else {
        statusConfig = VERIFY_STATUS.FAILED;
      }
      
      html += '<div style="background:white;padding:15px;border-radius:8px;margin-bottom:10px;border:2px solid ' + statusConfig.border + ';">';
      html += '<div style="display:flex;align-items:center;gap:10px;margin-bottom:10px;">';
      html += '<span style="font-size:20px;">' + statusConfig.icon + '</span>';
      html += '<strong style="color:' + statusConfig.color + ';">' + statusConfig.text + '</strong>';
      html += '</div>';
      
      if (verify.description) {
        html += '<div style="margin-bottom:8px;"><strong>📝 描述:</strong> ' + escapeHtml(verify.description) + '</div>';
      }
      
      if (verify.type) {
        html += '<div style="margin-bottom:8px;"><strong>🔍 验证类型:</strong> ' + escapeHtml(verify.type) + '</div>';
      }
      
      if (verify.field) {
        let fieldLabel = '字段';
        if (verify.type === 'JSONPATH') {
          fieldLabel = 'JSONPath';
        } else if (verify.type === 'HEADER') {
          fieldLabel = 'Header';
        } else if (verify.type === 'REGEX') {
          fieldLabel = '正则表达式';
        }
        html += '<div style="margin-bottom:8px;"><strong>📍 ' + fieldLabel + ':</strong> <code style="background:#f8f9fa;padding:2px 6px;border-radius:3px;">' + 
          escapeHtml(verify.field) + '</code></div>';
      }
      
      if (verify.operator) {
        const operatorMap = {
          'eq': '等于 (=)',
          'ne': '不等于 (≠)',
          'gt': '大于 (>)',
          'lt': '小于 (<)',
          'gte': '大于等于 (≥)',
          'lte': '小于等于 (≤)',
          'contains': '包含',
          'regex': '正则匹配',
          'hasPrefix': '前缀匹配',
          'hasSuffix': '后缀匹配'
        };
        const operatorText = operatorMap[verify.operator] || verify.operator;
        html += '<div style="margin-bottom:8px;"><strong>⚙️ 操作符:</strong> ' + escapeHtml(operatorText) + '</div>';
      }
      
      // 后端 VerifyResult 的字段名是 expect，不是 expected
      if (verify.expect !== undefined && verify.expect !== null) {
        html += '<div style="margin-bottom:8px;"><strong>✓ 期望值:</strong> <code style="background:#f8f9fa;padding:2px 6px;border-radius:3px;">' +
          escapeHtml(String(verify.expect)) + '</code></div>';
      }
      
      if (verify.actual !== undefined && verify.actual !== null) {
        html += '<div style="margin-bottom:8px;"><strong>📊 实际值:</strong> <code style="background:#f8f9fa;padding:2px 6px;border-radius:3px;">' + 
          escapeHtml(String(verify.actual)) + '</code></div>';
      }
      
      if (verify.message) {
        html += '<div style="margin-top:10px;padding:10px;background:' + statusConfig.bg + ';border-radius:4px;color:' + statusConfig.color + ';">' + 
          escapeHtml(verify.message) + '</div>';
      }
      
      html += '</div>';
    });
    
    html += '</div></div>';
  }
  
  // 错误Tab
  if (req.error) {
    html += '<div id="' + tabId + '-error" class="detail-tab-content">';
    html += '<pre style="color:red;background:#fff5f5;padding:12px;border-radius:4px;border:1px solid #feb2b2;white-space:pre-wrap;word-wrap:break-word;">' +
      escapeHtml(req.error) + '</pre>';
    html += '</div>';
  }
  
  html += '</div></div>';
  
  return html;
}

window.switchDetailTab = function(event, tabId) {
  const btn = event.currentTarget;
  const container = btn.closest('.detail-tabs-container');
  
  if (!container) {
    console.error('未找到容器元素');
    return;
  }
  
  // 移除所有active类
  const allBtns = container.querySelectorAll('.detail-tab-btn');
  const allContents = container.querySelectorAll('.detail-tab-content');
  
  console.log('找到按钮数:', allBtns.length, '找到内容数:', allContents.length);
  
  allBtns.forEach(b => b.classList.remove('active'));
  allContents.forEach(c => c.classList.remove('active'));
  
  // 添加active类
  btn.classList.add('active');
  const tabContent = document.getElementById(tabId);
  if (tabContent) {
    tabContent.classList.add('active');
    console.log('激活标签:', tabId);
  } else {
    console.error('未找到标签内容元素:', tabId);
  }
};

// ============ 实时模式专用函数 ============
if (isRealtime) {
  // 实时模式 - 更新指标
  window.updateMetrics = function (data) {
    renderGoalBanner(data && data.goal);
    renderOverview(data);
    if (data && Array.isArray(data.failure_samples)) {
      renderEvidence(data);
    }
    // Tab 计数随 SSE 指标同步：聚合实时视图没有明细接口可拉取，
    // 此前只在明细响应里写入 realtimeStats，导致聚合页标签始终显示 0
    window.realtimeStats = window.realtimeStats || {};
    window.realtimeStats.total_requests = data.total_requests || 0;
    window.realtimeStats.success_count = data.success_requests || 0;
    window.realtimeStats.failed_count = data.failed_requests || 0;
    if (typeof data.skipped_requests !== 'undefined') {
      window.realtimeStats.skipped_count = data.skipped_requests || 0;
    }
    updateTabCounts();
    document.getElementById(ELEMENT_IDS.TOTAL_REQUESTS).textContent = data.total_requests || 0;
    document.getElementById(ELEMENT_IDS.SUCCESS_REQUESTS).textContent =
      data.success_requests || 0;
    document.getElementById(ELEMENT_IDS.FAILED_REQUESTS).textContent =
      data.failed_requests || 0;
    document.getElementById(ELEMENT_IDS.SKIPPED_REQUESTS).textContent =
      data.skipped_requests || 0;
    document.getElementById(ELEMENT_IDS.SUCCESS_RATE).textContent =
      (data.success_rate || 0).toFixed(2) + "%";
    document.getElementById(ELEMENT_IDS.QPS).textContent = (data.qps || 0).toFixed(2);
    updateQPSHint(data);
    document.getElementById(ELEMENT_IDS.AVG_DURATION).textContent =
      (data.avg_latency || 0).toFixed(2) + "ms";
    
    // 响应时间统计
    document.getElementById(ELEMENT_IDS.MIN_DURATION).textContent =
      (data.min_latency || 0).toFixed(2) + "ms";
    document.getElementById(ELEMENT_IDS.MAX_DURATION).textContent =
      (data.max_latency || 0).toFixed(2) + "ms";
    
    // 百分位统计
    document.getElementById(ELEMENT_IDS.P50).textContent = (data.p50_latency || 0).toFixed(2) + "ms";
    document.getElementById(ELEMENT_IDS.P90).textContent = (data.p90_latency || 0).toFixed(2) + "ms";
    document.getElementById(ELEMENT_IDS.P95).textContent = (data.p95_latency || 0).toFixed(2) + "ms";
    document.getElementById(ELEMENT_IDS.P99).textContent = (data.p99_latency || 0).toFixed(2) + "ms";
    
    document.getElementById(ELEMENT_IDS.ELAPSED).textContent = (data.elapsed_seconds || 0) + "s";
    
    // 检查任务状态并更新按钮
    const pauseBtn = document.getElementById(ELEMENT_IDS.PAUSE_BTN);
    const stopBtn = document.getElementById(ELEMENT_IDS.STOP_BTN);
    const statusText = document.getElementById(ELEMENT_IDS.STATUS_TEXT);
    const statusDot = document.getElementById(ELEMENT_IDS.STATUS_DOT);
    
    if (data.is_completed) {
      // 任务已完成 - 隐藏控制按钮
      if (pauseBtn) pauseBtn.style.display = 'none';
      if (stopBtn) stopBtn.style.display = 'none';
      if (statusText) statusText.textContent = '已完成';
      if (statusDot) {
        statusDot.style.background = '#28a745';
        statusDot.style.animation = 'none';
      }
    } else if (data.is_stopped) {
      // 已停止 - 隐藏控制按钮
      if (pauseBtn) pauseBtn.style.display = 'none';
      if (stopBtn) stopBtn.style.display = 'none';
      if (statusText) statusText.textContent = '已停止';
      if (statusDot) {
        statusDot.style.background = '#dc3545';
        statusDot.style.animation = 'none';
      }
    } else if (data.is_paused) {
      // 已暂停
      if (pauseBtn) {
        pauseBtn.textContent = '▶ 恢复';
        pauseBtn.style.background = '#28a745';
        pauseBtn.style.color = 'white';
      }
      if (statusText) statusText.textContent = '已暂停';
      if (statusDot) {
        statusDot.style.background = '#ffc107';
        statusDot.style.animation = 'none';
      }
      isPaused = true;
    } else {
      // 运行中
      if (pauseBtn && !pauseBtn.disabled) {
        pauseBtn.textContent = '⏸ 暂停';
        pauseBtn.style.background = '#ffc107';
        pauseBtn.style.color = '#333';
      }
      if (statusText) statusText.textContent = '实时监控中';
      if (statusDot) {
        statusDot.style.background = '#38ef7d';
        statusDot.style.animation = 'pulse 2s infinite';
      }
      isPaused = false;
    }
  };

  // 更新实时图表
  window.updateCharts = function (data) {
    // 时序趋势图；Master 每秒采样，点数不足时给出提示而不是空轴
    const hasSeries = !!updateTimeseriesChart(data);
    const hasTrend =
      hasSeries ||
      !!(data.recent_durations && data.recent_durations.length > 0 && durationChart && (showDegradedTrendChart(data.recent_durations), true));
    setChartEmpty(ELEMENT_IDS.DURATION_CHART, !hasTrend, "正在采样，约 2 秒后出现趋势曲线");
    setChartEmpty(ELEMENT_IDS.QPS_CHART, !hasSeries, "正在采样，约 2 秒后出现趋势曲线");

    renderAPIStats(data);
    syncNav();
  };

  let lastDetailsCount = 0;
  const openDetails = new Set();

  // 实时模式：从服务器加载分页数据
  window.loadRealtimePageData = function() {
    // 聚合实时视图（Master /realtime）自身不保存逐条明细：带 task_id 时由 Master
    // 向各节点扇出查询后拼接分页；连 task_id 都没有时无从定位节点
    if (aggregateNoDetails) {
      const tbody = document.getElementById("details-tbody");
      if (tbody) {
        tbody.innerHTML =
          '<tr><td colspan="12" class="table-empty">聚合实时模式缺少 task_id，无法定位节点明细；请从任务详情页进入，或在「节点」页打开具体节点的实时报告</td></tr>';
      }
      return;
    }

    const offset = (currentPage - 1) * pageSize;
    const status = currentTab === TAB_NAMES.ALL ? TAB_NAMES.ALL : currentTab; // all/success/failed/skipped
    
    // 构建查询参数
    const params = new URLSearchParams({
      status: status,
      offset: offset,
      limit: pageSize
    });
    
    // 如果有 slave_id，添加到查询参数
    if (slaveId) {
      params.append('slave_id', slaveId);
    } else if (aggregateHasDetails) {
      params.append('task_id', taskId);
    }
    
    // 构建 API 地址：优先使用 realtime_url（分布式模式），否则使用相对路径（单机模式）
    const apiUrl = realtimeUrl 
      ? `${realtimeUrl}/api/details?${params.toString()}`
      : `/api/details?${params.toString()}`;
    
    fetch(apiUrl)
      .then((res) => res.json())
      .then((data) => {
        // 更新全局统计计数器（用于Tab标签显示和分页计算）
        if (!window.realtimeStats) {
          window.realtimeStats = {};
        }
        window.realtimeStats.total_requests = data.total_requests || 0;
        window.realtimeStats.success_count = data.success_count || 0;
        window.realtimeStats.failed_count = data.failed_count || 0;
        window.realtimeStats.skipped_count = data.skipped_count || 0;
        
        // 保存当前页的详细数据，供"查看详情"按钮使用
        const details = data.details || [];

        // 同一页数据没变化就不重建表格（实时场景下这能省掉绝大部分 DOM 操作）
        const signature = [
          data.total_requests || 0,
          data.success_count || 0,
          data.failed_count || 0,
          details.length,
          details[0] ? details[0].id : "",
          details.length ? details[details.length - 1].id : "",
        ].join("|");
        if (signature === window.__lastDetailsSignature) {
          updatePaginationControls();
          updateTabCounts();
          return;
        }
        window.__lastDetailsSignature = signature;

        allDetailsData = details;
        
        // 渲染当前页数据
        renderRealtimeDetails(details);
        
        // 更新分页控件
        updatePaginationControls();
        
        // 更新Tab标签的计数显示
        updateTabCounts();
      })
      .catch((err) => {
        console.error('加载分页数据失败:', err);
      });
  };

  // 加载详情数据（初始加载时使用）
  window.loadDetails = function () {
    loadRealtimePageData();
  };

  // 渲染实时明细：一次性拼好 HTML 再写入，避免逐行 insertRow 造成大量重排
  window.renderRealtimeDetails = function (details) {
    const tbody = document.getElementById("details-tbody");
    if (!tbody) return;

    if (!details || details.length === 0) {
      tbody.innerHTML = '<tr><td colspan="12" class="table-empty">暂无数据</td></tr>';
      return;
    }

    const rows = new Array(details.length * 2);
    details.forEach((detail, idx) => {
      // 验证状态：考虑跳过、成功、失败三种情况
      let verifyStatus = "-";
      let verifyClass = "";
      if (detail.verifications && detail.verifications.length > 0) {
        const allSkipped = detail.verifications.every((v) => v.skipped);
        const allSuccess = detail.verifications.every((v) => v.success || v.skipped);

        if (allSkipped) {
          verifyStatus = VERIFY_STATUS.SKIPPED.icon + " " + VERIFY_STATUS.SKIPPED.text;
          verifyClass = VERIFY_STATUS.SKIPPED.class;
        } else if (allSuccess) {
          verifyStatus = VERIFY_STATUS.SUCCESS.icon + " " + VERIFY_STATUS.SUCCESS.text;
          verifyClass = VERIFY_STATUS.SUCCESS.class;
        } else {
          verifyStatus = VERIFY_STATUS.FAILED.icon + " " + VERIFY_STATUS.FAILED.text;
          verifyClass = VERIFY_STATUS.FAILED.class;
        }
      }

      const statusClass = detail.skipped ? "status-warning" : detail.success ? "status-success" : "status-error";
      const statusText = detail.skipped ? "跳过" : detail.success ? "成功" : "失败";
      const url = detail.url || "-";

      rows[idx * 2] =
        '<tr class="is-clickable" onclick="toggleRealtimeDetail(' + idx + ')">' +
        "<td>" + detail.id + "</td>" +
        "<td>" + (detail.group_id || "-") + "</td>" +
        "<td>" + (detail.api_name || "-") + "</td>" +
        "<td>" + (detail.timestamp ? new Date(detail.timestamp).toLocaleTimeString() : "-") + "</td>" +
        '<td class="cell-url" title="' + escapeAttr(url) + '">' + escapeHtml(url) + "</td>" +
        "<td>" + formatHttpMethod(detail.method) + "</td>" +
        "<td>" + ((detail.duration ? detail.duration / 1000000 : 0) || 0).toFixed(2) + "ms</td>" +
        "<td>" + (detail.skipped ? "-" : detail.status_code || "-") + "</td>" +
        '<td class="' + statusClass + '">' + statusText + "</td>" +
        '<td class="' + verifyClass + '">' + verifyStatus + "</td>" +
        "<td>" + formatBytes(detail.size || 0) + "</td>" +
        '<td onclick="event.stopPropagation();"><button type="button" class="detail-btn" onclick="toggleRealtimeDetail(' +
        idx +
        ')">查看详情</button></td>' +
        "</tr>";

      rows[idx * 2 + 1] =
        '<tr id="realtime-detail-' + idx + '" class="detail-row"><td colspan="12"><div class="detail-content">明细内容...</div></td></tr>';
    });

    tbody.innerHTML = rows.join("");
  };

  window.toggleRealtimeDetail = function (idx) {
    const detailRow = document.getElementById("realtime-detail-" + idx);
    if (detailRow) {
      const wasOpen = detailRow.classList.contains("show");
      detailRow.classList.toggle("show");

      if (!wasOpen) {
        openDetails.add(idx);
        // 加载详细内容
        if (allDetailsData && allDetailsData[idx]) {
          const detail = allDetailsData[idx];
          const detailContent = detailRow.querySelector('.detail-content');
          detailContent.innerHTML = generateDetailContent(detail);
        }
      } else {
        openDetails.delete(idx);
      }
    }
  };

  // SSE连接：指标每秒更新，图表与明细最多每 2 秒重绘一次
  window.connectSSE = function () {
    // 取数地址由服务端注入：单机 / Slave 实时服务器仍是 /stream，
    // 分布式控制台走 /api/v1/stream?scope=report
    const base =
      (typeof SSE_STREAM_URL_PLACEHOLDER !== "undefined" && SSE_STREAM_URL_PLACEHOLDER) || "/stream";
    // 把页面上的节点/任务带进订阅：后端据此返回该节点或该任务的数据，
    // 否则节点报告页拿到的仍是集群聚合值
    const params = new URLSearchParams();
    if (slaveId) params.set("slave_id", slaveId);
    if (taskId) params.set("task_id", taskId);
    const query = params.toString();
    const streamURL = query ? base + (base.indexOf("?") === -1 ? "?" : "&") + query : base;
    const eventSource = new EventSource(streamURL);
    let lastTotalRequests = 0;
    let lastChartsAt = 0;
    let lastDetailsAt = 0;

    // renderFrame 处理一帧：指标每帧刷新，图表与明细节流
    const renderFrame = function (data, force) {
      updateMetrics(data);

      const now = Date.now();
      if (force || now - lastChartsAt >= 2000) {
        lastChartsAt = now;
        updateCharts(data);
      }

      // 只有总请求数变化且距上次拉取超过 2 秒才重载明细，避免每秒重建表格
      if (force || data.total_requests !== lastTotalRequests) {
        lastTotalRequests = data.total_requests;
        // 聚合视图每次重载要向全部节点扇出两轮，节流放宽到 5 秒
        const detailsInterval = aggregateHasDetails ? 5000 : 2000;
        if (!aggregateNoDetails && currentPage === 1 && (force || now - lastDetailsAt >= detailsInterval)) {
          lastDetailsAt = now;
          loadDetails();
        }
      }
    };

    eventSource.onmessage = function (event) {
      sseRetryDelay = 1000;
      const data = JSON.parse(event.data);
      // 标签页在后台时只记下最新一帧：不重绘、也不向节点扇出拉明细，
      // 切回前台时一次补齐；多开几个实时页时 Master 与浏览器的负担都小得多
      if (document.hidden) {
        hiddenFrame = data;
        return;
      }
      renderFrame(data, false);

      // 任务结束后再收几秒（等最后的上报窗口与时序封口），然后断开订阅
      if ((data.is_completed || data.is_stopped) && !closeTimer) {
        closeTimer = setTimeout(function () {
          eventSource.close();
          sseClosedForGood = true;
          const statusText = document.getElementById(ELEMENT_IDS.STATUS_TEXT);
          if (statusText) statusText.textContent = data.is_completed ? "已完成" : "已停止";
        }, 6000);
      }
    };
    let closeTimer = null;
    currentRenderFrame = renderFrame;

    eventSource.onerror = function () {
      eventSource.close();
      if (sseClosedForGood) return;
      // 指数退避重连：Master 重启期间不至于每 5 秒打一次，恢复后又能很快连上
      console.warn("SSE 连接中断，" + sseRetryDelay / 1000 + " 秒后重连");
      setTimeout(connectSSE, sseRetryDelay);
      sseRetryDelay = Math.min(sseRetryDelay * 2, 30000);
    };
  };

  let sseRetryDelay = 1000;
  let sseClosedForGood = false;
  let hiddenFrame = null;
  let currentRenderFrame = null;
  document.addEventListener("visibilitychange", function () {
    if (!document.hidden && hiddenFrame && currentRenderFrame) {
      const frame = hiddenFrame;
      hiddenFrame = null;
      currentRenderFrame(frame, true);
    }
  });

  // 实时模式初始化
  document.addEventListener("DOMContentLoaded", function () {
    initCharts();
    connectSSE();
    syncInitialTab();
    loadDetails();
    updateTabCounts();
  });
} else {
  // 静态模式初始化
  document.addEventListener("DOMContentLoaded", function () {
    initCharts();
    updateTabCounts();
    autoLoadJSON();
  });
}
