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
const hasDirectDetails =
  (typeof LOCAL_DETAILS_PLACEHOLDER !== 'undefined' && LOCAL_DETAILS_PLACEHOLDER) || false;
const isAggregateRealtime = isRealtime && !hasDirectDetails && !slaveId;
// /realtime 未指定任务时，跟随 Master 在每帧中选择的任务。订阅本身保持未指定。
const followTask = isAggregateRealtime && !taskId;
let detailTaskId = taskId;
const waitingForTask = () => isAggregateRealtime && !detailTaskId;
const waitingHint = "等待 Master 返回任务信息，收到后将自动加载请求明细";

console.log('运行模式:', isRealtime ? '实时模式' : '静态模式');
if (slaveId) {
  console.log('Slave ID:', slaveId);
}
if (realtimeUrl) {
  console.log('实时报告服务器:', realtimeUrl);
}

// 全局变量存储所有数据
let allDetailsData = [];
// detailSlowLine 整体 P95（毫秒）：明细里慢于它的请求标红，并可一键筛出
let detailSlowLine = 0;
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
  window.loadReportData = function (data, fromServer = false, version = "") {
    summaryVersion = version;
    summaryRun = fromServer ? reportSummaryRun(data, location) : "";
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
      prepareDetailFilters(data);
      // 报告没带明细时，筛选栏、页签与分页都没有意义，只留说明
      const detailsSection = document.getElementById("detailsSection");
      if (detailsSection) detailsSection.classList.toggle("is-empty", allDetailsData.length === 0);
      updateTabCounts();
      filterDetails();

      syncNav();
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
        const version = response.headers.get("ETag") || response.headers.get("Last-Modified") || "";
        return response.json().then(data => ({data, version}));
      })
      .then(({data, version}) => {
        loadReportData(data, true, version);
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
// VU_SERIES 响应时间图右轴的活跃并发序列名
const VU_SERIES = "活跃并发";
// TPS_SERIES 吞吐图里的业务事务序列名
const TPS_SERIES = "事务/秒";
// apiTrendChart 各接口趋势图（多接口压测才显示）
let apiTrendChart;
// netChart 网络吞吐图（连接层有字节计数才显示）
let netChart;
// codesChart 每秒状态码分布图（出现两种以上状态码才显示）
let codesChart;
// heatChart 延迟热力图（时序带延迟分档才显示）
let heatChart;
// errLaneChart 错误时间线：每类错误一条泳道（报告带 error_timeline 才显示）
let errLaneChart;
let errLaneCells = {};
// capChart 容量曲线（逐步加压且拟合成立才显示）
let capChart;
// heatCells 热力图当前格子的明细，供提示框取请求数
let heatCells = {};

// 附加图表仅在相应序列首次出现、容器已显示时创建。
function initCharts(kind = "trend") {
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
  if (kind === "trend" && qpsDom) {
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
        // 多步依赖链才有：每秒走完整条链路的笔数，和 QPS 同轴对照
        line(TPS_SERIES, SERIES_COLORS.p95, { lineStyle: { color: SERIES_COLORS.p95, width: 1.5, type: "dashed" } }),
      ],
    });
  }

  const durationChartDom = document.getElementById(ELEMENT_IDS.DURATION_CHART);
  if (kind === "trend" && durationChartDom) {
    durationChart = echarts.init(durationChartDom);
    durationChart.on("datazoom", onTrendZoom);
    restoreRange = true;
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
          const unit = (it) => (it.seriesName === VU_SERIES ? "" : " ms");
          const rows = items.map((it) => `${it.marker}${escapeHtml(it.seriesName)}　<b>${it.value == null ? "-" : it.value + unit(it)}</b>`);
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
      // 右轴是活跃并发：延迟上涨时一眼看出并发是否同时在涨（ramp-up、阶梯、自动加并发）
      yAxis: [{ type: "value", ...axis }, { type: "value", minInterval: 1, ...axis, splitLine: { show: false } }],
      series: [
        line("P50", SERIES_COLORS.p50),
        line("P95", SERIES_COLORS.p95),
        line("P99", SERIES_COLORS.p99),
        line("平均", SERIES_COLORS.avg, { lineStyle: { color: SERIES_COLORS.avg, width: 1.5, type: "dashed" } }),
        line(VU_SERIES, muted, { yAxisIndex: 1, step: "end", smooth: false, lineStyle: { color: muted, width: 1.5, type: "dotted" } }),
      ],
    });
  }

  const netDom = document.getElementById("netChart");
  if (kind === "net" && netDom) {
    netChart = echarts.init(netDom);
    const rate = (v) => `${formatBytes(Number(v) || 0)}/s`;
    // 坐标轴用紧凑写法：两位小数的完整单位在窄边距里会被裁掉
    const axisRate = (v) => {
      const n = Number(v) || 0;
      const units = ["B", "K", "M", "G"];
      let i = 0;
      let x = n;
      while (x >= 1024 && i < units.length - 1) {
        x /= 1024;
        i++;
      }
      return `${x >= 10 || i === 0 ? Math.round(x) : x.toFixed(1)}${units[i]}/s`;
    };
    netChart.setOption({
      title: { text: "网络吞吐", ...titleStyle },
      tooltip: {
        ...tooltip,
        formatter: (items) => {
          if (!items || !items.length) return "";
          const rows = items.map((it) => `${it.marker}${escapeHtml(it.seriesName)}　<b>${rate(it.value)}</b>`);
          return [escapeHtml(items[0].axisValue), ...rows].join("<br/>");
        },
      },
      legend: { ...legend, data: ["接收", "发送"] },
      grid: { left: 52, right: 52, top: 36, bottom: 28 },
      dataZoom: [zoomInside],
      xAxis: { type: "category", data: [], boundaryGap: false, ...axis },
      yAxis: [{ type: "value", ...axis, axisLabel: { ...(axis.axisLabel || {}), formatter: axisRate } }],
      series: [line("接收", SERIES_COLORS.p50), line("发送", SERIES_COLORS.p95)],
    });
  }

  const heatDom = document.getElementById("heatChart");
  if (kind === "heat" && heatDom) {
    heatChart = echarts.init(heatDom);
    heatChart.setOption({
      title: { text: "延迟热力图（每秒各区间请求占比）", ...titleStyle },
      tooltip: {
        ...tooltip,
        trigger: "item",
        formatter: (it) => {
          const cell = heatCells[it.data[0] + ":" + it.data[1]];
          if (!cell) return "";
          return `${escapeHtml(cell.time)}<br/>${escapeHtml(cell.range)}<br/>请求 <b>${fmtCount(cell.count)}</b>　占当秒 <b>${cell.share.toFixed(1)}%</b>`;
        },
      },
      grid: { left: 84, right: 72, top: 36, bottom: 28 },
      dataZoom: [zoomInside],
      xAxis: { type: "category", data: [], ...axis, splitArea: { show: false } },
      yAxis: { type: "category", data: [], ...axis, splitArea: { show: false } },
      visualMap: {
        min: 0,
        max: 50,
        calculable: false,
        orient: "vertical",
        right: 8,
        top: 40,
        itemHeight: 120,
        itemWidth: 10,
        text: ["≥50%", "0"],
        textStyle: { color: muted, fontSize: 10 },
        inRange: { color: ["#dbeafe", "#60a5fa", "#2563eb", "#1e3a8a"] },
      },
      series: [{ name: "延迟分布", type: "heatmap", data: [], emphasis: { itemStyle: { borderColor: foreground, borderWidth: 1 } } }],
    });
  }

  const errLaneDom = document.getElementById("errLaneChart");
  if (kind === "errLane" && errLaneDom) {
    errLaneChart = echarts.init(errLaneDom);
    errLaneChart.setOption({
      title: { text: "错误时间线（每类一条，颜色越深当秒越多）", ...titleStyle },
      tooltip: {
        ...tooltip,
        trigger: "item",
        formatter: (it) => {
          const cell = errLaneCells[it.data[0] + ":" + it.data[1]];
          if (!cell) return "";
          return `${escapeHtml(cell.time)}<br/>${escapeHtml(cell.pattern)}<br/>当秒 <b>${fmtCount(cell.count)}</b> 次`;
        },
      },
      grid: { left: 200, right: 24, top: 36, bottom: 28 },
      dataZoom: [zoomInside],
      xAxis: { type: "category", data: [], ...axis, splitArea: { show: false } },
      yAxis: { type: "category", data: [], inverse: true, ...axis, splitArea: { show: false }, axisLabel: { ...(axis.axisLabel || {}), width: 184, overflow: "truncate" } },
      visualMap: { show: false, min: 0, max: 1, inRange: { color: ["#fecaca", "#f87171", "#dc2626", "#7f1d1d"] } },
      series: [{ name: "错误", type: "heatmap", data: [], emphasis: { itemStyle: { borderColor: foreground, borderWidth: 1 } } }],
    });
  }

  const capDom = document.getElementById("capChart");
  if (kind === "cap" && capDom && !capChart) {
    capChart = echarts.init(capDom);
    capChart.setOption({
      title: { text: "容量曲线（并发 → 吞吐）", ...titleStyle },
      tooltip: { ...tooltip, trigger: "axis" },
      legend: { ...legend, data: ["实测 QPS", "USL 拟合", "P95 ms（右轴）"] },
      grid: { left: 52, right: 52, top: 36, bottom: 40 },
      xAxis: { type: "value", name: "并发", nameLocation: "middle", nameGap: 26, minInterval: 1, ...axis },
      yAxis: [
        { type: "value", ...axis },
        { type: "value", ...axis, splitLine: { show: false } },
      ],
      series: [
        { name: "实测 QPS", type: "scatter", symbolSize: 9, itemStyle: { color: SERIES_COLORS.p50 }, data: [] },
        { name: "USL 拟合", type: "line", smooth: true, showSymbol: false, lineStyle: { color: primary, width: 2 }, data: [] },
        { name: "P95 ms（右轴）", type: "scatter", yAxisIndex: 1, symbol: "diamond", symbolSize: 7, itemStyle: { color: SERIES_COLORS.p95 }, data: [] },
      ],
    });
  }

  const codesDom = document.getElementById("codesChart");
  if (kind === "codes" && codesDom) {
    codesChart = echarts.init(codesDom);
    codesChart.setOption({
      title: { text: "状态码 /秒", ...titleStyle },
      tooltip: {
        ...tooltip,
        // 数量多的排前面，0 的不列
        formatter: (items) => {
          if (!items || !items.length) return "";
          const rows = items
            .filter((it) => it.value > 0)
            .sort((a, b) => b.value - a.value)
            .map((it) => `${it.marker}${escapeHtml(it.seriesName)}　<b>${it.value}</b>`);
          return [escapeHtml(items[0].axisValue), ...rows].join("<br/>");
        },
      },
      legend: { ...legend, type: "scroll", left: 120, right: 16 },
      grid: { left: 52, right: 52, top: 36, bottom: 28 },
      dataZoom: [zoomInside],
      xAxis: { type: "category", data: [], ...axis },
      yAxis: [{ type: "value", ...axis }],
      series: [],
    });
  }

  const apiTrendDom = document.getElementById("apiTrendChart");
  if (kind === "apiTrend" && apiTrendDom) {
    apiTrendChart = echarts.init(apiTrendDom);
    apiTrendChart.setOption({
      title: { text: "各接口", ...titleStyle },
      tooltip: {
        ...tooltip,
        // 按数值从高到低列出：先看到的就是最慢（或失败最多）的接口
        formatter: (items) => {
          if (!items || !items.length) return "";
          const unit = apiTrendMetric() === "err" ? "" : " ms";
          const rows = items
            .filter((it) => it.value != null)
            .sort((a, b) => b.value - a.value)
            .map((it) => `${it.marker}${escapeHtml(it.seriesName)}　<b>${it.value}${unit}</b>`);
          return [escapeHtml(items[0].axisValue), ...rows].join("<br/>");
        },
      },
      legend: { ...legend, type: "scroll", left: 170, right: 110 },
      grid: { left: 52, right: 52, top: 36, bottom: 28 },
      dataZoom: [zoomInside],
      xAxis: { type: "category", data: [], boundaryGap: false, ...axis },
      yAxis: [{ type: "value", ...axis }],
      series: [],
    });
  }

  if (qpsChart && durationChart) {
    qpsChart.group = "trend";
    durationChart.group = "trend";
    if (apiTrendChart) apiTrendChart.group = "trend";
    if (netChart) netChart.group = "trend";
    if (codesChart) codesChart.group = "trend";
    if (heatChart) heatChart.group = "trend";
    if (errLaneChart) errLaneChart.group = "trend";
    echarts.connect("trend");
  }

  if (!chartsResizeBound) {
    chartsResizeBound = true;
    window.addEventListener("resize", () => {
      if (qpsChart) qpsChart.resize();
      if (durationChart) durationChart.resize();
      if (apiTrendChart) apiTrendChart.resize();
      if (netChart) netChart.resize();
      if (codesChart) codesChart.resize();
      if (heatChart) heatChart.resize();
      if (errLaneChart) errLaneChart.resize();
      if (capChart) capChart.resize();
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
  if (apiTrendChart) apiTrendChart.dispose();
  if (netChart) netChart.dispose();
  if (codesChart) codesChart.dispose();
  if (heatChart) heatChart.dispose();
  if (errLaneChart) errLaneChart.dispose();
  if (capChart) capChart.dispose();
  capChart = null;
  netChart = null;
  codesChart = null;
  heatChart = null;
  errLaneChart = null;
  qpsChart = null;
  durationChart = null;
  apiTrendChart = null;
  if (typeof echarts !== "undefined" && lastOverviewData) ensureCharts(lastOverviewData);
  if (lastOverviewData && durationChart) {
    if (isRealtime) window.updateCharts(lastOverviewData);
    else updateChartsFromData(lastOverviewData);
  }
  if (lastOverviewData) renderDistribution(lastOverviewData, true);
  if (lastOverviewData) renderTargetMetrics(lastOverviewData, true);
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
    el.textContent = `折算窗口 ${fmtSec(loadSec)}${loadSec < 1 ? " · 不代表持续吞吐" : note}`;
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
  const clock = new Intl.DateTimeFormat("zh-CN", { hour12: false, hour: "2-digit", minute: "2-digit", second: "2-digit" });
  const labels = ts.points.map(p => Number.isFinite(Number(p.t)) ? clock.format(p.t * 1000) : "—");
  const kneeMark = kneeMarkLine(data.knee, ts.points, labels, data.breakpoint);
  // 旧报告没有并发数据：整条序列为空，图例里也不出现
  const hasVU = ts.points.some((p) => Number(p.vu) > 0);
  // 与复盘一致，耗时精确到微秒，缺失的采样值保留为空。
  const latencySeries = key => ts.points.map(p =>
    p[key] == null || !Number.isFinite(+p[key]) ? null : Math.round(p[key] * 1000) / 1000);
  durationChart.setOption({
    xAxis: { type: "category", data: labels },
    legend: { data: hasVU ? ["P50", "P95", "P99", "平均", VU_SERIES] : ["P50", "P95", "P99", "平均"] },
    yAxis: [{}, { show: hasVU }],
    series: [
      { name: "P50", data: latencySeries("p50") },
      { name: "P95", data: latencySeries("p95"), markLine: kneeMark },
      { name: "P99", data: latencySeries("p99") },
      { name: "平均", data: latencySeries("avg") },
      { name: VU_SERIES, data: hasVU ? ts.points.map((p) => Number(p.vu) || 0) : [] },
    ],
  });
  if (qpsChart) {
    const hasTxn = ts.points.some((p) => Number(p.txn) > 0);
    // 事务/秒与 QPS 同一个分母：窗口实际施压时长
    const interval = Math.max(1, Number(ts.interval_sec) || 1);
    const secOf = (p) => (Number(p.req) > 0 && Number(p.qps) > 0 ? Number(p.req) / Number(p.qps) : interval);
    qpsChart.setOption({
      xAxis: { type: "category", data: labels },
      legend: { data: hasTxn ? ["QPS", TPS_SERIES, "失败/秒"] : ["QPS", "失败/秒"] },
      series: [
        { name: "QPS", data: ts.points.map((p) => round2(p.qps)), markLine: kneeMark },
        { name: "失败/秒", data: ts.points.map((p) => p.err || 0) },
        { name: TPS_SERIES, data: hasTxn ? ts.points.map((p) => round2((Number(p.txn) || 0) / secOf(p))) : [] },
      ],
      // 失败轴上限放大到峰值的 3 倍：柱子只占下方三分之一，不遮挡 QPS 曲线
      yAxis: [{}, { max: Math.max(3, Math.ceil(ts.points.reduce((peak, p) => Math.max(peak, Number(p.err) || 0), 0) * 3)) }],
    });
  }
  renderApiTrend(data, labels);
  renderNet(data, labels);
  renderCodes(data, labels);
  renderHeat(data, labels);
  renderErrLanes(data, labels);
  renderCapacity(data);
  renderTxn(data);
  if (restoreRange) {
    restoreRange = false;
    durationChart.dispatchAction({ type: "dataZoom", start: trendRange[0], end: trendRange[1] });
  }
  setChartEmpty(ELEMENT_IDS.DURATION_CHART, false);
  setChartEmpty(ELEMENT_IDS.QPS_CHART, false);
  return true;
}

// renderTxn 在吞吐图下汇总业务事务；单步场景没有事务时隐藏
function renderTxn(data) {
  const foot = document.getElementById("txn-foot");
  const t = data && data.transactions;
  if (!foot) return;
  foot.style.display = t ? "" : "none";
  if (!t) return;
  const rate = Number(t.success_rate) || 0;
  foot.textContent =
    `业务事务（${fmtInt(t.steps)} 步一笔）：完成 ${fmtInt(t.total)} 笔，成功率 ${rate.toFixed(2)}%（失败 ${fmtInt(t.failed)}），` +
    `${fmtNum(t.tps)} 笔/秒；耗时 平均 ${fmtMs(t.avg_ms)} · P50 ${fmtMs(t.p50_ms)} · P95 ${fmtMs(t.p95_ms)} · P99 ${fmtMs(t.p99_ms)}（不含思考时间）`;
}

// renderNet 画每秒收发字节并在图下汇总；全程没计到字节（非 HTTP / WebSocket）时整块隐藏
function renderNet(data, labels) {
  const box = document.getElementById("netBox");
  const ts = data && data.timeseries;
  const has = ts && ts.points && ts.points.some((p) => Number(p.rx) > 0 || Number(p.tx) > 0);
  if (box) box.style.display = has ? "" : "none";
  if (!has) return;
  if (!netChart) initCharts("net");
  if (!netChart) return;
  // 每个点按窗口实际施压时长折算，与 QPS 曲线同一个分母，首尾不满一秒的点不会假装掉下去
  const interval = Math.max(1, Number(ts.interval_sec) || 1);
  const secOf = (p) => (Number(p.req) > 0 && Number(p.qps) > 0 ? Number(p.req) / Number(p.qps) : interval);
  netChart.setOption({
    xAxis: { data: labels },
    series: [
      { name: "接收", data: ts.points.map((p) => Math.round((Number(p.rx) || 0) / secOf(p))) },
      { name: "发送", data: ts.points.map((p) => Math.round((Number(p.tx) || 0) / secOf(p))) },
    ],
  });
  netChart.resize();
  const foot = document.getElementById("net-foot");
  const n = data.net;
  if (!foot) return;
  if (!n) {
    foot.textContent = "";
    return;
  }
  // 峰值同时给出 Mbps：网卡与带宽套餐都按比特标称，换算后能直接对照上限
  const mbps = (bps) => ((Number(bps) || 0) * 8 / 1e6).toFixed(1);
  const part = (label, total, avg, peak, perReq) =>
    `${label} ${formatBytes(Number(total) || 0)}（平均 ${formatBytes(Number(avg) || 0)}/s，峰值 ${formatBytes(Number(peak) || 0)}/s ≈ ${mbps(peak)} Mbps，每请求 ${formatBytes(Math.round(Number(perReq) || 0))}）`;
  foot.textContent = [
    part("接收", n.rx_bytes, n.rx_bps, n.peak_rx_bps, n.avg_rx_per_req),
    part("发送", n.tx_bytes, n.tx_bps, n.peak_tx_bps, n.avg_tx_per_req),
  ].join("　·　");
}

// renderCapacity 容量曲线：实测散点 + USL 拟合线 + 每档 P95，峰值处画竖线
function renderCapacity(data) {
  const box = document.getElementById("capBox");
  const c = data && data.capacity;
  const has = !!(c && c.points && c.points.length);
  if (box) box.style.display = has ? "" : "none";
  if (!has) return;
  if (!capChart) initCharts("cap");
  if (!capChart) return;
  const usl = (n) => (c.lambda * n) / (1 + c.sigma * (n - 1) + c.kappa * n * (n - 1));
  // 拟合线画到实测最高并发与峰值并发中较大者的 1.2 倍，看得到曲线在哪里拐头
  const xMax = Math.ceil(Math.max(Number(c.max_vu), Number(c.peak_vu) > 0 && !c.extrapolated ? Number(c.peak_vu) : 0) * 1.2);
  const step = Math.max(1, Math.round(xMax / 80));
  const fit = [];
  for (let n = 1; n <= xMax; n += step) fit.push([n, round2(usl(n))]);
  const peak = Number(c.peak_vu) > 0 ? { symbol: "none", label: { formatter: `峰值 ${Math.round(c.peak_vu)} 并发` }, lineStyle: { type: "dashed" }, data: [{ xAxis: round2(c.peak_vu) }] } : undefined;
  capChart.setOption({
    xAxis: { max: xMax },
    series: [
      { data: c.points.map((p) => [Number(p.vu), round2(p.qps)]) },
      { data: fit, markLine: peak },
      { data: c.points.map((p) => [Number(p.vu), round2(p.p95)]) },
    ],
  });
  capChart.resize();
  const foot = document.getElementById("cap-foot");
  if (foot) foot.textContent = capacityText(c);
}

// capacityText 容量结论，口径与交付文档、MCP 一致
function capacityText(c) {
  const fit = `拟合优度 R² ${Number(c.r2).toFixed(2)}；争用 σ=${Number(c.sigma).toFixed(4)}，一致性 κ=${Number(c.kappa).toFixed(5)}`;
  if (c.retrograde) {
    return `已越过容量峰值：约 ${Math.round(c.peak_vu)} 并发时吞吐最高（约 ${fmtNum(Math.round(c.peak_qps))} QPS），实测加到 ${c.max_vu} 并发后吞吐反而下降，再加并发只会更慢。${fit}`;
  }
  if (c.extrapolated) {
    return `实测最高 ${c.max_vu} 并发、${fmtNum(Math.round(c.max_qps))} QPS 仍在上升段；按拟合外推，吞吐上限约 ${fmtNum(Math.round(c.peak_qps))} QPS${Number(c.peak_vu) > 0 ? `（约 ${Math.round(c.peak_vu)} 并发）` : ""}，超出实测范围仅供参考，继续加压可验证。${fit}`;
  }
  return `约 ${Math.round(c.peak_vu)} 并发时吞吐到顶（约 ${fmtNum(Math.round(c.peak_qps))} QPS），实测已接近峰值，再加并发收益很小。${fit}`;
}

// heatRangeLabel 热力图第 i 档的区间文字；edges 为各档上界（毫秒），下标等于长度的是兜底档
function heatRangeLabel(edges, i) {
  const ms = (v) => (v >= 1000 ? `${round2(v / 1000)}s` : `${v}ms`);
  if (i >= edges.length) return `>${ms(edges[edges.length - 1])}`;
  if (i === 0) return `≤${ms(edges[0])}`;
  const lo = edges[i - 1];
  const hi = edges[i];
  // 同一单位只写一次：100~200ms、1~2s；跨单位时两边都写：500ms~1s
  if (hi < 1000) return `${lo}~${hi}ms`;
  if (lo >= 1000) return `${round2(lo / 1000)}~${round2(hi / 1000)}s`;
  return `${ms(lo)}~${ms(hi)}`;
}

// renderHeat 延迟热力图：每秒一列，格子颜色是该延迟区间占当秒请求的比例
//
// 用占比而不是请求数上色：QPS 起伏时颜色不会跟着整体变深变浅，看到的是分布形状本身；
// 一列里出现两块深色就是双峰（比如一部分命中缓存、一部分打到数据库）
function renderHeat(data, labels) {
  const box = document.getElementById("heatBox");
  const ts = data && data.timeseries;
  const edges = (ts && (ts.heat_edges || ts.heatEdges)) || [];
  let lo = Infinity;
  let hi = -1;
  if (ts && ts.points && edges.length) {
    for (const p of ts.points) {
      for (const k of Object.keys(p.heat || {})) {
        const i = Number(k);
        lo = Math.min(lo, i);
        hi = Math.max(hi, i);
      }
    }
  }
  const has = hi >= 0;
  if (box) box.style.display = has ? "" : "none";
  if (!has) return;
  if (!heatChart) initCharts("heat");
  if (!heatChart) return;
  // 上下各留一档空白，最快和最慢的请求不贴边
  lo = Math.max(0, lo - 1);
  hi = Math.min(edges.length, hi + 1);
  const rows = [];
  for (let i = lo; i <= hi; i++) rows.push(heatRangeLabel(edges, i));
  heatCells = {};
  const cells = [];
  ts.points.forEach((p, x) => {
    const heat = p.heat || {};
    const total = Object.values(heat).reduce((s, v) => s + (Number(v) || 0), 0);
    if (!total) return;
    for (const [k, v] of Object.entries(heat)) {
      const n = Number(v) || 0;
      if (!n) continue;
      const y = Number(k) - lo;
      const share = (n / total) * 100;
      heatCells[x + ":" + y] = { time: labels[x], range: rows[y], count: n, share };
      cells.push([x, y, round2(share)]);
    }
  });
  heatChart.setOption({
    xAxis: { data: labels },
    yAxis: { data: rows },
    series: [{ data: cells }],
  });
  heatChart.resize();
  const foot = document.getElementById("heat-foot");
  if (foot) foot.textContent = bimodalText(data.bimodal);
}

// ERR_KIND_LABELS 错误形态的说法，与 statistics.ErrorTimelineKind 一一对应
const ERR_KIND_LABELS = {
  continuous: ["持续出现", "大部分时间都在出，多是容量或配置问题"],
  startup: ["只在开头", "多是预热、冷启动或连接建立阶段的问题"],
  late: ["中途出现后持续", "压力超过某个点后服务撑不住"],
  burst: ["集中突发", "瞬时故障、限流窗口或上游抖动"],
  intermittent: ["断续出现", "偶发问题，留意是否与特定请求有关"],
};

// errLaneName 泳道名：消息里带 HTTP 状态码的把状态码提到最前，截断后也分得清是哪一种
function errLaneName(l) {
  const name = l.example || l.pattern;
  const m = /\bHTTP [1-5]\d\d\b/.exec(name);
  return m ? `${m[0]}｜${name}` : name;
}

// renderErrLanes 错误时间线：每类错误一条泳道，格子深浅是当秒次数占该类峰值的比例
//
// 泳道数据（error_timeline.series）与时序点一一对应，横轴和上面几张图同一套时刻，联动缩放
function renderErrLanes(data, labels) {
  const box = document.getElementById("errLaneBox");
  const ts = data && data.timeseries;
  const lanes = ((data && data.error_timeline) || []).filter((l) => l.series && ts && l.series.length === ts.points.length);
  if (box) box.style.display = lanes.length ? "" : "none";
  if (!lanes.length) return;
  if (!errLaneChart) initCharts("errLane");
  if (!errLaneChart) return;
  const dom = document.getElementById("errLaneChart");
  if (dom) dom.style.height = `${Math.max(140, 64 + lanes.length * 30)}px`;
  errLaneCells = {};
  const cells = [];
  lanes.forEach((l, y) => {
    const peak = Math.max(1, ...l.series.map((v) => Number(v) || 0));
    l.series.forEach((v, x) => {
      const n = Number(v) || 0;
      if (!n) return;
      errLaneCells[x + ":" + y] = { time: labels[x], pattern: l.example || l.pattern, count: n };
      // 最浅也留三成色深：零星一两次的错误不至于看不见
      cells.push([x, y, round2(0.3 + 0.7 * (n / peak))]);
    });
  });
  errLaneChart.setOption({
    xAxis: { data: labels },
    yAxis: { data: lanes.map(errLaneName) },
    series: [{ data: cells }],
  });
  errLaneChart.resize();
  const foot = document.getElementById("err-lane-foot");
  if (foot) {
    setHTML(
      foot,
      lanes
        .map((l) => {
          const kind = ERR_KIND_LABELS[l.kind];
          const span = l.first_sec === l.last_sec ? `第 ${l.first_sec} 秒` : `第 ${l.first_sec}～${l.last_sec} 秒`;
          const vu = l.kind === "late" && Number(l.first_vu) > 0 ? `，首次出现时并发 ${fmtInt(l.first_vu)}` : "";
          return `<div class="err-lane-row" title="${escapeAttr(l.example || l.pattern)}">
            ${kind ? `<span class="target-flag">${kind[0]}</span>` : ""}
            <span class="err-lane-msg">${escapeHtml(l.example || l.pattern)}</span>
            <span class="err-lane-meta">${span}，有错的 ${fmtInt(l.active_sec)} 秒，共 ${fmtCount(l.count)} 次，峰值 ${Number(l.peak_per_sec).toFixed(1)}/秒${vu}${kind ? `。${kind[1]}` : ""}</span>
          </div>`;
        })
        .join(""),
    );
  }
}

// bimodalText 延迟双峰的结论，口径与 statistics.BimodalRange 一致
function bimodalText(bm) {
  if (!bm) return "";
  const ms = (v) => (v >= 1000 ? `${v / 1000}s` : `${v}ms`);
  const range = (from, to) => (to > 0 ? `${ms(from)}~${ms(to)}` : `> ${ms(from)}`);
  return `延迟呈双峰：${Number(bm.low_share).toFixed(1)}% 的请求在 ${range(bm.low_from_ms, bm.low_to_ms)}，${Number(bm.high_share).toFixed(1)}% 在 ${range(bm.high_from_ms, bm.high_to_ms)}。平均值与 P95 落在两峰之间，不代表任何一群请求；按接口拆开看是谁独占慢峰`;
}

// codeColor 状态码配色：2xx 绿、3xx 蓝、4xx 琥珀、5xx 红；同一类里按出现顺序逐级变浅
function codeColor(code, rank) {
  const base = code >= 500 ? [239, 68, 68] : code >= 400 ? [245, 158, 11] : code >= 300 ? [59, 130, 246] : [34, 197, 94];
  const alpha = Math.max(0.35, 1 - rank * 0.2);
  return `rgba(${base[0]},${base[1]},${base[2]},${alpha})`;
}

// renderCodes 每秒各状态码的响应数（参照 JMeter Response Codes per Second）
//
// 只有一种状态码时这张图就是 QPS 曲线，不重复显示
function renderCodes(data, labels) {
  const box = document.getElementById("codesBox");
  const ts = data && data.timeseries;
  const codes = [];
  if (ts && ts.points) {
    for (const p of ts.points) {
      for (const k of Object.keys(p.codes || {})) if (!codes.includes(k)) codes.push(k);
    }
  }
  codes.sort((a, b) => Number(a) - Number(b));
  if (box) box.style.display = codes.length >= 2 ? "" : "none";
  if (codes.length < 2) return;
  if (!codesChart) initCharts("codes");
  if (!codesChart) return;
  // 与 QPS 同一个分母：窗口实际施压时长，首尾不满一秒的点不会假装掉下去
  const interval = Math.max(1, Number(ts.interval_sec) || 1);
  const secOf = (p) => (Number(p.req) > 0 && Number(p.qps) > 0 ? Number(p.req) / Number(p.qps) : interval);
  const rank = {};
  const perClass = {};
  codes.forEach((c) => {
    const cls = Math.floor(Number(c) / 100);
    rank[c] = perClass[cls] || 0;
    perClass[cls] = rank[c] + 1;
  });
  codesChart.setOption(
    {
      legend: { data: codes },
      xAxis: { data: labels },
      series: codes.map((c) => ({
        name: c,
        type: "bar",
        stack: "codes",
        barMaxWidth: 18,
        itemStyle: { color: codeColor(Number(c), rank[c]) },
        emphasis: { focus: "series" },
        data: ts.points.map((p) => round2((Number((p.codes || {})[c]) || 0) / secOf(p))),
      })),
    },
    { replaceMerge: ["series"] },
  );
  codesChart.resize();
  renderCodesFoot(ts, secOf);
}

// renderCodesFoot 图下一行：每个 4xx/5xx 从第几秒开始出现，口径与 statistics.CodeOnsets 一致
function renderCodesFoot(ts, secOf) {
  const foot = document.getElementById("codes-foot");
  if (!foot) return;
  const first = ts.points[0].t;
  const byCode = {};
  const order = [];
  for (const p of ts.points) {
    for (const [code, v] of Object.entries(p.codes || {})) {
      const n = Number(v) || 0;
      if (Number(code) < 400 || n <= 0) continue;
      if (!byCode[code]) {
        byCode[code] = { code, at: p.t - first, total: 0, peak: 0 };
        order.push(byCode[code]);
      }
      byCode[code].total += n;
      byCode[code].peak = Math.max(byCode[code].peak, n / secOf(p));
    }
  }
  order.sort((a, b) => a.at - b.at || Number(a.code) - Number(b.code));
  foot.textContent = order.length
    ? order
        .slice(0, 5)
        .map((o) => `${o.code} 自第 ${o.at} 秒起出现，共 ${fmtCount(o.total)} 次，峰值 ${o.peak.toFixed(1)}/秒`)
        .join("　·　")
    : "";
}

// apiTrendMetric 各接口趋势图当前选中的指标
function apiTrendMetric() {
  const el = document.getElementById("apiTrendMetric");
  return el ? el.value : "p95";
}

// renderApiTrend 画各接口随时间的变化；时序里不足两个接口时整块隐藏
//
// 拐点里劣化最明显的接口加粗并画拐点竖线，其余接口细线，一眼看出是谁先变慢
function renderApiTrend(data, labels) {
  const box = document.getElementById("apiTrendBox");
  const ts = data && data.timeseries;
  const names = [];
  if (ts && ts.points) {
    for (const p of ts.points) {
      for (const a of p.api || []) if (!names.includes(a.name)) names.push(a.name);
    }
  }
  if (box) box.style.display = names.length >= 2 ? "" : "none";
  if (names.length < 2) return;
  if (!apiTrendChart) initCharts("apiTrend");
  if (!apiTrendChart) return;

  labels = labels || ts.points.map((p) => new Date(p.t * 1000).toLocaleTimeString("zh-CN", { hour12: false }));
  const metric = apiTrendMetric();
  const sec = Math.max(1, Number(ts.interval_sec) || 1);
  const value = (a) => {
    if (!a) return null;
    if (metric === "err") return round2((Number(a.err) || 0) / sec);
    return Number(a.req) > 0 ? round2(metric === "avg" ? a.avg : a.p95) : null;
  };
  const worst = data.knee && data.knee.found ? data.knee.api : "";
  const kneeMark = kneeMarkLine(data.knee, ts.points, labels);
  const titles = { p95: "各接口 P95 (ms)", avg: "各接口平均耗时 (ms)", err: "各接口失败/秒" };
  apiTrendChart.setOption(
    {
      title: { text: titles[metric] },
      legend: { data: names },
      xAxis: { data: labels },
      series: names.map((name) => ({
        name,
        type: "line",
        smooth: 0.2,
        showSymbol: false,
        connectNulls: false,
        lineStyle: { width: name === worst ? 3 : 1.5 },
        emphasis: { focus: "series" },
        markLine: name === worst ? kneeMark : undefined,
        data: ts.points.map((p) => value((p.api || []).find((a) => a.name === name))),
      })),
    },
    { replaceMerge: ["series"] },
  );
  apiTrendChart.resize();
}

// kneeMarkLine 在拐点、破坏点所在的那一秒各画一条竖线；都没有时清空
function kneeMarkLine(knee, points, labels, bp) {
  const items = [];
  const kneeIdx = knee && knee.found ? points.findIndex((p) => p.t === knee.at) : -1;
  if (kneeIdx >= 0) items.push({ xAxis: labels[kneeIdx] });
  const bpIdx = bp && bp.broke && bp.at && points.length ? points.findIndex((p) => p.t === points[0].t + Number(bp.at.sec)) : -1;
  if (bpIdx >= 0) {
    const danger = cssVar("--danger", "#b91c1c");
    items.push({ xAxis: labels[bpIdx], label: { formatter: "破坏点", color: danger }, lineStyle: { type: "solid", color: danger, width: 1.5 } });
  }
  return {
    silent: true,
    symbol: "none",
    data: items,
    label: { formatter: "拐点", color: cssVar("--warning", "#a16207") },
    lineStyle: { type: "dashed", color: cssVar("--warning", "#a16207"), width: 1.5 },
  };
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
// toNum 把 JSON 里可能是字符串的 int64 计数转成数字
function toNum(v) {
  return Number(v) || 0;
}

// checkLabel 断言的可读名称，口径与 statistics.CheckLabel 一致
function checkLabel(c) {
  if (c.description) return c.description;
  return [c.type, c.field, c.operator].filter(Boolean).join(" ");
}

// renderAPIChecks 接口内逐条断言的通过与失败次数（参照 k6 checks）
function renderAPIChecks(checks) {
  if (!checks || checks.length === 0) return "";
  const rows = checks
    .map((c) => {
      const pass = toNum(c.pass);
      const fail = toNum(c.fail);
      const rate = pass + fail > 0 ? (pass / (pass + fail)) * 100 : 0;
      return `<div class="api-check-row">
        <span class="api-check-name" title="${escapeAttr(checkLabel(c))}">${escapeHtml(checkLabel(c))}</span>
        <span class="ok">${fmtCount(pass)}</span>
        <span class="${fail > 0 ? "bad" : ""}">${fmtCount(fail)}</span>
        <span class="api-check-rate"><span class="api-check-bar"><i style="width:${rate.toFixed(2)}%"></i></span><b class="${fail > 0 ? "bad" : "ok"}">${fmtRate(rate)}</b></span>
      </div>`;
    })
    .join("");
  return `<div class="api-block">
      <div class="api-sub-title">断言</div>
      <div class="api-checks">
        <div class="api-check-row api-check-head"><span>规则</span><span>通过</span><span>失败</span><span>通过率</span></div>
        ${rows}
      </div>
    </div>`;
}

// fmtRate 通过率：不足 100% 时至少保留两位小数，免得 99.996% 被四舍五入成 100%
function fmtRate(rate) {
  if (rate >= 100) return "100%";
  return Math.min(rate, 99.99).toFixed(2) + "%";
}

// summarizeChecks 汇总全部接口的断言，口径与 statistics.SummarizeChecks 一致
function summarizeChecks(stats) {
  let pass = 0;
  let fail = 0;
  let rules = 0;
  const failed = [];
  stats.forEach((s) =>
    (s.checks || []).forEach((c) => {
      const p = toNum(c.pass);
      const f = toNum(c.fail);
      pass += p;
      fail += f;
      rules++;
      if (f > 0) failed.push({ api: s.name, check: c, fail: f });
    }),
  );
  if (pass + fail === 0) return null;
  failed.sort((a, b) => b.fail - a.fail);
  return { pass, fail, rules, rate: (pass / (pass + fail)) * 100, failed };
}

// renderChecksFoot 区块顶部的断言汇总行；失败最多的断言可点击直接展开对应接口
function renderChecksFoot(stats) {
  const box = document.getElementById("apiChecksFoot");
  if (!box) return;
  const sum = summarizeChecks(stats);
  if (!sum) {
    box.style.display = "none";
    return;
  }
  box.style.display = "";
  let text = `断言：${sum.rules} 条规则共执行 ${fmtCount(sum.pass + sum.fail)} 次，通过 ${fmtCount(sum.pass)}，通过率 <b class="${sum.fail > 0 ? "bad" : "ok"}">${fmtRate(sum.rate)}</b>`;
  if (sum.failed.length > 0) {
    const top = sum.failed
      .slice(0, 3)
      .map(
        (f) =>
          `<a href="javascript:void(0)" data-api-open="${escapeAttr(f.api)}">${escapeHtml(f.api)} · ${escapeHtml(checkLabel(f.check))}</a>（失败 ${fmtCount(f.fail)} 次）`,
      )
      .join("、");
    text += `；失败最多：${top}`;
  }
  setHTML(box, text);
}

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
  if (waitingForTask()) {
    return waitingHint;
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

  const share = apiTimeShare(s);
  const failRate = s.requests ? (failed / s.requests) * 100 : 0;
  const headMetrics = [
    ["请求", fmtCount(s.requests), ""],
    ["失败率", failRate.toFixed(2) + "%", failed > 0 ? "bad" : ""],
    ["平均", fmtMs(s.avg_ms), ""],
    ["P95", fmtMs(s.p95_ms), ""],
    ["P99", fmtMs(s.p99_ms), ""],
    ["QPS", fmtNum(Math.round((s.qps || 0) * 10) / 10), ""],
    ["耗时占比", share.toFixed(1) + "%", ""],
  ]
    .map(
      ([label, value, k]) =>
        `<span class="api-kv"><i>${label}</i><b class="${k}">${value}</b></span>`,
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
        <span class="api-share" title="耗时占比：该接口请求数 × 平均耗时 / 全部接口之和"><i style="width:${share.toFixed(2)}%"></i></span>
      </button>
      <div class="api-body">
        ${urlBlock}
        <div class="api-metrics">${extra}</div>
        ${renderStatusCodes(s.status_codes, s.name, drill)}
        ${renderAPIChecks(s.checks)}
        ${renderAPIErrors(s.errors, s.name, drill)}
        ${renderDrill(s)}
      </div>
    </div>`;
}

// apiStatsCache 供筛选与展开/收起复用，避免重新取数
let apiStatsCache = [];
// apiTimeTotal 全部接口的累计耗时（请求数 × 平均耗时之和），耗时占比的分母
let apiTimeTotal = 0;

// apiTimeShare 接口耗时占比：哪个接口吃掉了最多的总耗时，优化它收益最大
function apiTimeShare(s) {
  return apiTimeTotal > 0 ? (((s.requests || 0) * (s.avg_ms || 0)) / apiTimeTotal) * 100 : 0;
}

// apiCheckRate 接口全部断言的通过率；没有断言时留空
function apiCheckRate(s) {
  const sum = summarizeChecks([s]);
  return sum ? sum.rate.toFixed(2) : "";
}

function apiFailRate(s) {
  return s.requests ? ((s.failed || 0) / s.requests) * 100 : 0;
}

const API_SORTS = {
  share: (a, b) => apiTimeShare(b) - apiTimeShare(a),
  p95: (a, b) => (b.p95_ms || 0) - (a.p95_ms || 0),
  fail: (a, b) => apiFailRate(b) - apiFailRate(a) || (b.failed || 0) - (a.failed || 0),
  requests: (a, b) => (b.requests || 0) - (a.requests || 0),
};

// renderAPIInsights 列表上方的三个热点：耗时占比最高、最慢、失败最多；点击直接展开该接口
function renderAPIInsights(stats) {
  const box = document.getElementById("apiInsights");
  if (!box) return;
  if (stats.length < 2) {
    setHTML(box, "");
    return;
  }
  const top = (cmp) => [...stats].sort(cmp)[0];
  const chips = [];
  const hot = top(API_SORTS.share);
  chips.push(["耗时占比最高", hot, `${apiTimeShare(hot).toFixed(1)}%`, ""]);
  const slow = top(API_SORTS.p95);
  chips.push(["最慢", slow, `P95 ${fmtMs(slow.p95_ms)}`, ""]);
  const bad = top(API_SORTS.fail);
  if ((bad.failed || 0) > 0) chips.push(["失败最多", bad, `失败率 ${apiFailRate(bad).toFixed(2)}%`, "bad"]);
  setHTML(
    box,
    chips
      .map(
        ([label, s, val, tone]) =>
          `<button type="button" class="api-insight ${tone}" data-api-open="${escapeAttr(s.name)}"><i>${label}</i><b>${escapeHtml(s.name)}</b><span>${val}</span></button>`,
      )
      .join(""),
  );
}

// exportAPICSV 导出接口汇总，口径与 JMeter 聚合报告一致，方便贴进周报或对比表
function exportAPICSV() {
  const head = ["接口", "方法", "地址", "请求", "成功", "失败", "失败率%", "平均ms", "最小ms", "P50ms", "P90ms", "P95ms", "P99ms", "最大ms", "QPS", "耗时占比%", "断言通过率%"];
  const cell = (v) => {
    const t = String(v === undefined || v === null ? "" : v);
    return /[",\n]/.test(t) ? `"${t.replace(/"/g, '""')}"` : t;
  };
  const rows = apiStatsCache.map((s) => [
    s.name, methodOf(s), s.url || "", s.requests || 0, s.success || 0, s.failed || 0,
    apiFailRate(s).toFixed(2), round2(s.avg_ms), round2(s.min_ms), round2(s.p50_ms), round2(s.p90_ms),
    round2(s.p95_ms), round2(s.p99_ms), round2(s.max_ms), round2(s.qps), apiTimeShare(s).toFixed(2),
    apiCheckRate(s),
  ]);
  const csv = "\ufeff" + [head, ...rows].map((r) => r.map(cell).join(",")).join("\n");
  const a = document.createElement("a");
  a.href = URL.createObjectURL(new Blob([csv], { type: "text/csv;charset=utf-8" }));
  a.download = "api-summary.csv";
  a.click();
  setTimeout(() => URL.revokeObjectURL(a.href), 1000);
}

// applyAPIFilter 按关键字筛选接口（匹配名称、方法、地址）
function applyAPIFilter() {
  const input = document.getElementById("apiFilter");
  const list = document.getElementById("api-list");
  const empty = document.getElementById("apiEmpty");
  if (!list) return;

  const kw = ((input && input.value) || "").trim().toLowerCase();
  const onlyFailed = !!(document.getElementById("apiOnlyFailed") || {}).checked;
  const sortBy = API_SORTS[(document.getElementById("apiSort") || {}).value];
  let matched = apiStatsCache.filter((s) => {
    if (onlyFailed && !(s.failed > 0)) return false;
    if (!kw) return true;
    return [s.name, s.method, s.url].join(" ").toLowerCase().indexOf(kw) !== -1;
  });
  if (sortBy) matched = [...matched].sort(sortBy);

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
  apiTimeTotal = stats.reduce((sum, s) => sum + (s.requests || 0) * (s.avg_ms || 0), 0);
  renderAPIInsights(stats);
  renderChecksFoot(stats);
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

  const insight = e.target.closest("[data-api-open]");
  if (insight) {
    const name = insight.getAttribute("data-api-open");
    apiItemsOpen.add(name);
    applyAPIFilter();
    const item = [...document.querySelectorAll("#api-list .api-item")].find((el) => el.getAttribute("data-api") === name);
    if (item) item.scrollIntoView({ behavior: "smooth", block: "center" });
    return;
  }

  if (e.target.id === "apiExportCSV") {
    exportAPICSV();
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
document.addEventListener("change", function (e) {
  if (e.target.id === "apiSort" || e.target.id === "apiOnlyFailed") applyAPIFilter();
});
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
  if (n > 0 && n < 1) return fmtEdgeMs(n * 1000);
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
  // 破坏点测试的目的就是压到崩：崩了是结论而不是失败，用提醒色给出崩在哪
  const bp = data.breakpoint;
  if (bp && bp.broke) {
    return { tone: "warn", badge: "已到破坏点", title: breakpointHeadline(bp) };
  }
  if (isRunning(data)) {
    return { tone: "neutral", badge: data.is_paused ? "已暂停" : "运行中", title: "压测进行中，数据每秒刷新" };
  }
  if (total === 0) {
    return { tone: "neutral", badge: "无数据", title: "本次没有完成任何请求" };
  }
  if (goal && goal.status === "unmet") {
    const bad = (goal.criteria || []).filter((c) => !c.passed);
    const why = bad
      .map((c) => `${c.metric || ""} 实际 ${fmtNum(c.actual)}，要求 ${c.condition || ""}`.trim())
      .join("；");
    return { tone: "bad", badge: "目标未达成", title: why || goal.summary || "有目标标准未通过" };
  }
  // 发压不足时「达成」「全部成功」都不可信：延迟是在没压到目标速率的情况下测的
  if (data.pacing && data.pacing.insufficient) {
    return { tone: "warn", badge: "发压不足", title: pacingVerdict(data.pacing).text };
  }
  // 压测机自己打满了：排队发生在本机，测到的延迟里混着压测机的等待
  if (data.generator && data.generator.overloaded) {
    return { tone: "warn", badge: "压测机过载", title: generatorVerdict(data.generator).text };
  }
  if (goal && goal.status === "met") {
    return { tone: "ok", badge: "目标达成", title: goal.summary || "全部目标标准通过" };
  }
  const rate = failed / total;
  if (failed === 0) return { tone: "ok", badge: "已完成", title: "所有请求均成功" };
  if (rate < 0.01) return { tone: "warn", badge: "少量失败", title: `失败 ${fmtInt(failed)} 次，占 ${pct(failed, total)}` };
  return { tone: "bad", badge: "失败偏多", title: `失败 ${fmtInt(failed)} 次，占 ${pct(failed, total)}` };
}

// fmtNum 阈值实际值：整数不带小数，其余保留两位
function fmtNum(v) {
  const n = Number(v) || 0;
  return Number.isInteger(n) ? String(n) : n.toFixed(2);
}

// verdictDetail 结论下方的一句说明：规模、失败构成、最慢接口
//
// 请求数、QPS、P95 在指标卡上，时长在执行信息里，最慢接口在 API 汇总里，这里只补它们看不出来的
function verdictDetail(data) {
  const failed = data.failed_requests || 0;
  const parts = [];
  if (failed > 0) {
    const codes = nonOKCodes(data.status_codes)
      .slice(0, 3)
      .map(([code, n]) => `${code} × ${fmtInt(n)}`);
    const errs = Object.entries(data.errors || {}).sort((a, b) => b[1] - a[1]);
    if (codes.length) parts.push(`非 2xx：${codes.join("、")}`);
    else if (errs.length) parts.push(`主要错误：${errs[0][0].slice(0, 60)}`);
  }
  if (networkLabel((data.execution || {}).network)) parts.push("延迟含网络模拟");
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
  const net = networkLabel(ex.network);
  if (net) items.push(["网络", net]);
  if (ex.network && ex.network.source_ips) items.push(["出口 IP", `配置 ${ex.network.source_ips} 个，按连接轮流`]);
  if (ex.binary_version) items.push(["版本", String(ex.binary_version).replace(/-0\.\d{14}-/, " ").slice(0, 32)]);
  if (data.run_id) items.push(["任务", data.run_id]);
  return items;
}

// networkLabel 网络环境模拟的一句话描述：档位、每连接上下行带宽与附加往返时延；未限速时为空
function networkLabel(n) {
  if (!n || !(n.download_kbps || n.upload_kbps || n.latency_ms)) return "";
  const kbps = (v) => (v ? (v >= 1000 ? `${(v / 1000).toFixed(v % 1000 ? 1 : 0)} Mbps` : `${v} kbps`) : "不限");
  const parts = [`下行 ${kbps(n.download_kbps)} / 上行 ${kbps(n.upload_kbps)}`];
  if (n.latency_ms) parts.push(`往返 +${fmtEdgeMs(n.latency_ms)}`);
  return `${n.profile ? n.profile.toUpperCase() + " · " : ""}${parts.join(" · ")}`;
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
  const detail = verdictDetail(data);
  setText("verdict-text", detail);
  const detailEl = document.getElementById("verdict-text");
  if (detailEl) detailEl.style.display = detail ? "" : "none";
  const meta = document.getElementById("run-meta");
  if (meta) {
    setHTML(
      meta,
      runMetaItems(data)
        .filter(([k]) => !["时长", "已运行", "并发"].includes(k))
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
  const hint = document.getElementById("success-hint");
  if (hint) {
    hint.textContent = "成功请求 / 总请求";
    hint.classList.toggle("is-bad", failed > 0);
  }
  const rateEl = document.getElementById(ELEMENT_IDS.SUCCESS_RATE);
  if (rateEl) {
    const rate = data.success_rate || 0;
    rateEl.classList.toggle("is-bad", failed > 0 && rate < 99);
    rateEl.classList.toggle("is-warn", failed > 0 && rate >= 99);
  }
  const conc = data.concurrency || (data.execution && data.execution.worker_count);
  setText("hero-concurrency", conc ? fmtInt(conc) : "—");
}

// numericView 把计数统一转成数字
//
// 分布式实时流经 protojson 编码，int64 字段（请求数、状态码与错误次数）是字符串；
// 直接相加会变成字符串拼接，占比随之算错
function numericView(data) {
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

// 无需下载图表库即可阅读短任务。只保留屏幕上需要的节点排行。
function rankNodes(nodes, key) {
  return nodes.filter(n => n && n[key] != null && Number.isFinite(+n[key]) && +n[key] >= 0)
    .sort((a, b) => b[key] - a[key]).slice(0, 6);
}

function metricBars(rows, format) {
  const max = Math.max(0, ...rows.map(row => row.value));
  return rows.map(({label, value}) => {
    const name = escapeAttr(String(label));
    const width = max ? value / max * 100 : 0;
    return `<div class="profile-row"><span title="${name}">${name}</span>
      <i aria-hidden="true"><b style="width:${width}%"></b></i><strong>${format(value)}</strong></div>`;
  }).join("");
}

function renderProfile(data) {
  const host = document.getElementById("loadProfile");
  if (!host) return;
  const rows = ["p50", "p90", "p95", "p99"].filter(k => data[k+"_latency"] != null)
    .map(k => ({label: k.toUpperCase(), value: Number(data[k+"_latency"])}))
    .filter(r => Number.isFinite(r.value) && r.value >= 0);
  const nodes = Array.isArray(data.node_stats) ? data.node_stats : [];
  const showLatency = data.total_requests > 0 && rows.length > 0;
  host.hidden = !showLatency && !nodes.length;
  document.getElementById("latencyProfile").hidden = !showLatency;
  document.getElementById("nodeProfile").hidden = !nodes.length;
  if (showLatency) {
    setHTML(document.getElementById("latencyBars"), metricBars(rows, fmtEdgeMs));
    const ratio = Number(data.p95_latency) / Number(data.p50_latency);
    const note = Number.isFinite(ratio) && ratio > 0 ? `P95 是中位数的 ${ratio.toFixed(2)} 倍` : "按耗时从低到高统计";
    setText("tailNote", note + (data.total_requests < 100 ? " · 样本不足 100，P99 仅供参考" : ""));
  }
  if (!nodes.length) return;
  const key = document.getElementById("nodeMetric").value;
  const ranked = rankNodes(nodes, key);
  const format = key === "p95_ms" ? fmtEdgeMs : fmtInt;
  setHTML(document.getElementById("nodeBars"), metricBars(ranked.map(n => ({
    label: n.id, value: Number(n[key]),
  })), format));
  const note = ranked.length ? `显示 ${ranked.length} / ${nodes.length} 个节点 · 按所选指标降序` : "节点未上报该指标";
  setText("nodeNote", note);
}

function drawHistogram() {
  const el = document.getElementById("distChart");
  if (!el) return;
  const cumulative = document.getElementById("distMode").value === "cum";
  const peak = cumulative ? lastDistTotal : lastDistBins.reduce((v,b) => Math.max(v,b.count), 0);
  setHTML(el, lastDistBins.map((b,i) => {
    const label = distRangeLabel(i);
    const value = cumulative ? b.cum : b.count;
    return `<div class="bucket" title="${escapeAttr(label)} · ${fmtInt(b.count)} 次 · 累计 ${escapeAttr(pct(b.cum,lastDistTotal))}">
      <strong>${cumulative ? escapeHtml(pct(value,lastDistTotal)) : fmtInt(value)}</strong>
      <i><b style="height:${peak ? 100 * value / peak : 0}%"></b></i>
      <span>${escapeHtml(label)}</span></div>`;
  }).join("") || '<span class="list-empty">未记录延迟分桶</span>');
}

document.addEventListener("change", e => {
  if (e.target.id === "nodeMetric" && lastOverviewData) renderProfile(lastOverviewData);
  if (e.target.id === "distMode") drawHistogram();
});

// 先渲染指标，只有时序或服务端监控需要 ECharts。加载时收到多个帧只回放最新一帧。
let chartLoading = false;
let chartFailed = false;
// 只使用有时间顺序的点画线。慢样本按耗时排序，不能冒充秒级趋势。
function trendPreview(data) {
  const points = data.timeseries?.points || [];
  if (points.length) {
    const curves = [["qps", "吞吐量", " QPS"], ["p95", "P95 响应时间", " ms"]];
    return curves.map(([key, label, unit]) => {
      const values = points.map(p => Number(p[key]));
      if (!values.every(v => Number.isFinite(v) && v >= 0)) return "";
      const peak = values.reduce((a, b) => Math.max(a, b), 0);
      const coords = values.map((v, i) =>
        `${(600 * i / Math.max(1, values.length - 1)).toFixed(2)},${(96 - 92 * v / (peak || 1)).toFixed(2)}`
      ).join(" ");
      return `<div><strong>${label}</strong> · 峰值 ${fmtNum(peak)}${unit}
        <svg viewBox="0 0 600 100" preserveAspectRatio="none" role="img" aria-label="${label}，按采样顺序">
          <polyline points="${coords}" fill="none" stroke="currentColor" stroke-width="2" vector-effect="non-scaling-stroke"/>
        </svg>首个采样 → 最后采样 · ${values.length} 个点</div>`;
    }).join("");
  }
  return data.slow_samples?.length ? '<a href="#slowSection">查看最慢请求与耗时拆解 ↓</a>' : "";
}

// 采样窗口的平均耗时按请求量加权。分位数只取窗口峰值，不能由每秒 P95 推算区间 P95。
function analyzeRange(points, start, end) {
  const apis = new Map();
  let requests = 0, failed = 0, failedWindows = 0, streak = 0, longest = 0;
  let peak = -1, slow = -1, worst = -1, latency = 0, measured = 0;
  for (let i = start; i <= end; i++) {
    const p = points[i];
    const n = Number(p.req) || 0;
    const errors = Number(p.err) || 0;
    requests += n;
    failed += errors;
    if (errors > 0) {
      failedWindows++;
      longest = Math.max(longest, ++streak);
      if (worst < 0 || errors > Number(points[worst].err)) worst = i;
    } else streak = 0;
    if (!n) continue;
    if (p.avg != null && Number.isFinite(+p.avg)) {
      latency += n * Number(p.avg);
      measured += n;
    }
    if (p.qps != null && Number.isFinite(+p.qps) && (peak < 0 || +p.qps > +points[peak].qps)) peak = i;
    if (p.p95 != null && Number.isFinite(+p.p95) && (slow < 0 || +p.p95 > +points[slow].p95)) slow = i;
    for (const a of p.api || []) {
      if (!(Number(a.req) > 0)) continue;
      const row = apis.get(a.name) || { name: a.name, requests: 0, failed: 0, p95: null, at: -1 };
      row.requests += Number(a.req);
      row.failed += Number(a.err) || 0;
      if (a.p95 != null && Number.isFinite(+a.p95) && (row.p95 === null || +a.p95 > row.p95)) {
        row.at = i;
        row.p95 = +a.p95;
      }
      apis.set(a.name, row);
    }
  }
  return { requests, failed, failedWindows, longest, peak, slow, worst,
    avg: measured && measured === requests ? latency / measured : null,
    apis: Array.from(apis.values()).sort((a,b) => b.failed - a.failed || b.p95 - a.p95) };
}

function rangeCSV(points, start, end) {
  const keys = ["t","req","err","qps","avg","p50","p95","p99","vu","rx","tx","txn"];
  const lines = ["采样起点Unix秒,请求,失败,QPS,平均ms,P50ms,P95ms,P99ms,活跃并发,接收字节,发送字节,事务"];
  for (let i = start; i <= end; i++) {
    lines.push(keys.map(k => {
      const value = points[i][k];
      return value != null && Number.isFinite(+value) ? Number(value) : "";
    }).join(","));
  }
  return "\ufeff" + lines.join("\r\n");
}

let trendRange = [0, 100];
let restoreRange = false;
let rangeFrame = 0;
function selectedIndices(points) {
  return trendRange.map(v => Math.round((points.length - 1) * v / 100));
}

function onTrendZoom(event) {
  const zoom = event.batch?.[0] || event;
  if (!Number.isFinite(zoom.start) || !Number.isFinite(zoom.end)) return;
  trendRange = [zoom.start, zoom.end];
  if (!rangeFrame) rangeFrame = requestAnimationFrame(() => {
    rangeFrame = 0;
    renderRange();
  });
}

function renderRange() {
  const host = document.getElementById("rangePanel");
  if (!host) return;
  const points = lastOverviewData?.timeseries?.points;
  host.hidden = !points?.length;
  const button = document.getElementById("copySummaryBtn");
  button.title = summaryRun ? "通过 MCP 分析全程数据，预览并复制结论" : "根据全程数据生成本地结论";
  if (host.hidden) return;
  const [start, end] = selectedIndices(points);
  const r = analyzeRange(points, start, end);
  const time = i => fmtTime(Number(points[i].t) * 1000).slice(-8);
  const full = start === 0 && end === points.length - 1;
  const label = full ? "全程" : "选区";
  setText("rangeLabel", `${label} · ${time(start)} – ${time(end)} · ${end-start+1} 个采样点`);
  const focus = (i, key, format) => {
    if (i < 0) return "—";
    const p = points[i];
    const value = format(Number(p[key]));
    const interval = Number(lastOverviewData.timeseries.interval_sec) || 1;
    const seconds = Number(p.req) / Number(p.qps);
    const partial = key === "qps" && seconds > 0 && seconds < interval * 0.99;
    const text = `${value}<small>${time(i)} · ${fmtInt(p.req)} 次请求${partial ? " · 按 " + fmtSec(seconds) + " 折算" : ""}</small>`;
    return durationChart ? `<button type="button" data-focus-point="${i}" title="查看峰值前后各两个采样点">${text}</button>` : text;
  };
  const card = (title, value) => `<div><span>${title}</span><strong>${value}</strong></div>`;
  setHTML(document.getElementById("rangeMetrics"), [
    card("请求加权平均耗时", (r.avg === null ? "—" : fmtEdgeMs(r.avg)) + `<small>共 ${fmtInt(r.requests)} 次请求</small>`),
    card("单窗口最高 QPS", focus(r.peak, "qps", fmtNum)),
    card("单窗口最高 P95", focus(r.slow, "p95", fmtEdgeMs)),
    card("失败窗口", `${r.failedWindows} / ${end-start+1}<small>失败 ${fmtInt(r.failed)} 次 · 最长连续 ${r.longest} 个窗口</small>`),
    r.worst < 0 ? "" : card("单窗口最多失败", focus(r.worst, "err", fmtInt)),
  ].join(""));
  document.getElementById("rangeReset").disabled = full;
  document.getElementById("rangeAPIs").hidden = !r.apis.length;
  setText("rangeCount", r.apis.length);
  if (!document.getElementById("rangeAPIs").open) return;
  setHTML(document.getElementById("rangeRows"), r.apis.map(a =>
    `<tr><td>${escapeAttr(a.name)}</td><td>${fmtInt(a.requests)}</td><td>${fmtInt(a.failed)}</td><td>${pct(a.failed,a.requests)}</td>
      <td>${a.p95 === null ? "—" : fmtEdgeMs(a.p95)}</td><td>${a.at < 0 ? "—" : time(a.at)}</td></tr>`
  ).join(""));
}

document.addEventListener("toggle", event => {
  if (event.target.id === "rangeAPIs" && event.target.open) renderRange();
}, true);

document.addEventListener("click", event => {
  const button = event.target.closest("#rangePanel button");
  const points = lastOverviewData?.timeseries?.points;
  if (!button || !points?.length) return;
  if (button.id === "rangeDownload") {
    const link = document.createElement("a");
    const [start, end] = selectedIndices(points);
    link.href = URL.createObjectURL(new Blob([rangeCSV(points, start, end)], {type:"text/csv;charset=utf-8"}));
    link.download = `trend-${points[start].t}-${points[end].t}.csv`;
    link.click();
    setTimeout(() => URL.revokeObjectURL(link.href), 1000);
    return;
  }
  focusTrendWindow(Number(button.dataset.focusPoint), points);
});

function focusTrendWindow(index, points) {
  if (points.length < 2) return;
  const last = points.length - 1;
  const [start, end] = Number.isInteger(index)
    ? [Math.max(0, index - 2) * 100 / last, Math.min(last, index + 2) * 100 / last] : [0,100];
  if (durationChart) durationChart.dispatchAction({ type: "dataZoom", start, end });
  else {
    trendRange = [start, end];
    restoreRange = true;
    renderRange();
  }
}

function ensureCharts(data) {
  const trend = document.getElementById("trendSection");
  if (!trend) return;
  const hint = trend.querySelector(".section-hint");
  const preview = document.getElementById("trendPreview");
  const series = !!data.timeseries?.points?.length;
  const details = !!(data.request_details?.length || data.recent_durations?.length);
  const capacity = !!data.capacity?.points?.length;
  const ready = typeof echarts !== "undefined";
  const hasTrend = series || details;
  const interactive = ready && (hasTrend || capacity);
  trend.classList.toggle("trend-compact", !interactive);
  trend.classList.toggle("trend-no-series", !series);
  trend.classList.toggle("trend-no-details", !hasTrend);
  if (!series) {
    lastSeriesData = null;
    if (!capacity) document.getElementById("capBox").style.display = "none";
  }
  const message = series
    ? ready ? `每 ${Number(data.timeseries.interval_sec) || 1} 秒一个点 · 拖动滑块或按住 Ctrl 滚轮缩放`
      : chartFailed ? "交互图表加载失败，显示基础曲线" : "正在加载交互图表…"
    : details ? "按请求顺序展示最近的耗时样本"
      : isRunning(data) ? "正在等待秒级采样"
        : "本次未记录秒级数据。延长压测并跨越多个采样窗口，可查看吞吐量、延迟和热力图。";
  if (hint.textContent !== message) hint.textContent = message;
  preview.hidden = (ready && hasTrend) || (!series && (details || !data.slow_samples?.length));
  if (!preview.hidden) setHTML(preview, trendPreview(data));
  if (!hasTrend && !capacity && !data.target_metrics?.series?.length) return;
  if (ready) {
    if (hasTrend && !durationChart) initCharts();
    if (!series && capacity) renderCapacity(data);
    return;
  }
  if (chartLoading || chartFailed) return;
  chartLoading = true;
  const script = document.createElement("script");
  script.src = "https://cdn.jsdelivr.net/npm/echarts@5.4.3/dist/echarts.min.js";
  script.onload = () => {
    chartLoading = false;
    const latest = lastOverviewData;
    if (!latest) return;
    ensureCharts(latest);
    renderRange();
    renderTargetMetrics(latest, true);
    if (isRealtime) window.updateCharts(latest);
    else updateChartsFromData(latest);
  };
  script.onerror = () => {
    chartFailed = true;
    chartLoading = false;
    if (lastOverviewData) ensureCharts(lastOverviewData);
  };
  document.head.appendChild(script);
}

function renderOverview(raw) {
  if (!raw) return;
  const data = numericView(raw);
  if (data.run_id !== lastOverviewData?.run_id || !isRealtime) {
    trendRange = [0, 100];
    restoreRange = true;
  }
  lastOverviewData = data;
  ensureCharts(data);
  renderRange();
  renderProfile(data);
  renderVerdict(data);
  renderHeroHints(data);
  renderStatusBreakdown(data);
  renderErrorList(data);
  renderDistribution(data);
  renderPhases(data);
  renderSlow(data);
  renderScenarios(data);
  renderRendezvous(data);
  renderCache(data);
  renderPacing(data);
  renderKnee(data);
  renderGenerator(data);
  renderTargetMetrics(data);
  hideRepeatedVerdicts();
}

// hideRepeatedVerdicts 区块里与顶部结论一字不差的那句不再重复显示（顶部已经说了）
function hideRepeatedVerdicts() {
  const head = (document.getElementById("verdict-title") || {}).textContent || "";
  const sections = new Set();
  document.querySelectorAll("section .phase-verdict").forEach((el) => {
    el.classList.toggle("is-repeat", !!head && el.textContent.trim() === head.trim());
    if (el.matches(".good:not(.is-repeat)") && el.style.display !== "none" && el.textContent.trim()) {
      sections.add(el.closest("section"));
    }
  });
  document.querySelectorAll(".verdict-help").forEach(btn => {
    if (!sections.has(btn.closest("section"))) {
      btn.closest("section").classList.remove("notes-open");
      btn.remove();
    }
  });
  for (const section of sections) {
    const title = section.querySelector(".section-title > span:first-child");
    if (!title || title.querySelector(".verdict-help")) continue;
    const btn = document.createElement("button");
    btn.type = "button";
    btn.className = "verdict-help";
    btn.textContent = "?";
    btn.title = title.textContent.trim() + " · 正常状态说明";
    btn.setAttribute("aria-label", btn.title);
    btn.setAttribute("aria-expanded", "false");
    btn.onclick = () => btn.setAttribute("aria-expanded", String(section.classList.toggle("notes-open")));
    title.append(btn);
  }
}

// ============ 被测服务指标 ============

let targetCharts = [];
let targetKey = "";

function fmtMetric(v, unit) {
  const n = Number(v) || 0;
  const abs = Math.abs(n);
  const text = abs >= 1000 ? n.toFixed(0) : abs >= 10 ? n.toFixed(1) : n.toFixed(3).replace(/\.?0+$/, "");
  return unit ? `${text} ${unit}` : text;
}

function fmtCorr(v) {
  if (v === undefined || v === null) return `<span class="cell-muted">—</span>`;
  const n = Number(v);
  const cls = n >= 0.7 ? "corr-high" : n <= -0.7 ? "corr-neg" : "";
  return `<span class="${cls}">${n.toFixed(2)}</span>`;
}

function targetVerdict(tm, knee) {
  const ok = (tm.series || []).filter((s) => !s.error);
  if (ok.length === 0) return { tone: "bad", text: "所有指标都没有查到数据，检查 Prometheus 地址、鉴权与 PromQL" };
  if (tm.suspect) {
    const s = ok.find((x) => x.name === tm.suspect);
    const change = s && s.knee_change !== undefined && knee && knee.found ? `，拐点后变化 ${s.knee_change > 0 ? "+" : ""}${Number(s.knee_change).toFixed(1)}%` : "";
    return { tone: "bad", text: `「${tm.suspect}」与延迟同涨同落（相关度 ${Number(s.corr_p95).toFixed(2)}${change}），优先排查它` };
  }
  return { tone: "good", text: "没有指标与延迟明显同步变化（相关度均低于 0.7）：瓶颈可能不在这些指标覆盖的资源上" };
}

function renderTargetMetrics(data, force) {
  const section = document.getElementById("targetSection");
  if (!section) return;
  const tm = data.target_metrics;
  const has = !!tm && Array.isArray(tm.series) && tm.series.length > 0;
  const shown = section.style.display !== "none";
  if (has !== shown) {
    section.style.display = has ? "" : "none";
    syncNav();
  }
  if (!has) return;
  const key = JSON.stringify([tm.from, tm.to, tm.series.length, tm.suspect]);
  if (!force && key === targetKey) return;
  targetKey = key;

  setText("target-hint", `来源 ${tm.source} · 步长 ${tm.step_sec}s · ${fmtTime(tm.from * 1000)} → ${fmtTime(tm.to * 1000)}`);
  const v = targetVerdict(tm, data.knee);
  const verdict = document.getElementById("target-verdict");
  verdict.className = `phase-verdict ${v.tone}`;
  setHTML(verdict, escapeHtml(v.text));

  setHTML(
    document.getElementById("target-tbody"),
    tm.series
      .map((s) => {
        const name = `<span title="${escapeAttr(s.query)}">${escapeHtml(s.name)}</span>${s.name === tm.suspect ? ' <span class="target-flag">嫌疑</span>' : ""}`;
        if (s.error) return `<tr><td>${name}</td><td colspan="5" class="status-error">${escapeHtml(s.error)}</td></tr>`;
        const change = s.knee_change === undefined || s.knee_change === null ? "—" : `${s.knee_change > 0 ? "+" : ""}${Number(s.knee_change).toFixed(1)}%`;
        return `<tr><td>${name}</td><td>${fmtMetric(s.avg, s.unit)}</td><td>${fmtMetric(s.max, s.unit)}</td><td>${fmtCorr(s.corr_p95)}</td><td>${fmtCorr(s.corr_qps)}</td><td>${change}</td></tr>`;
      })
      .join(""),
  );

  targetCharts.forEach((c) => c.dispose());
  targetCharts = [];
  const box = document.getElementById("target-charts");
  box.textContent = "";
  if (typeof echarts === "undefined") return;
  const axis = chartAxisStyle();
  const primary = cssVar("--primary", "#1e293b");
  const foreground = cssVar("--foreground", "#0f172a");
  tm.series
    .filter((s) => !s.error && s.points && s.points.length > 0)
    .forEach((s) => {
      const el = document.createElement("div");
      el.className = "chart target-chart";
      box.appendChild(el);
      const labels = s.points.map((p) => new Date(p[0] * 1000).toLocaleTimeString("zh-CN", { hour12: false }));
      const kneeIdx = data.knee && data.knee.found ? s.points.findIndex((p) => p[0] >= data.knee.at) : -1;
      const chart = echarts.init(el);
      chart.setOption({
        title: { text: s.unit ? `${s.name}（${s.unit}）` : s.name, left: 8, top: 0, textStyle: { color: foreground, fontSize: 12, fontWeight: 600 } },
        tooltip: { trigger: "axis" },
        grid: { left: 52, right: 16, top: 30, bottom: 24 },
        xAxis: { type: "category", data: labels, boundaryGap: false, ...axis },
        yAxis: { type: "value", scale: true, ...axis },
        series: [
          {
            type: "line",
            data: s.points.map((p) => p[1]),
            smooth: 0.2,
            showSymbol: false,
            lineStyle: { color: s.name === tm.suspect ? cssVar("--danger", "#c92a2a") : primary, width: 2 },
            itemStyle: { color: primary },
            markLine: {
              silent: true,
              symbol: "none",
              data: kneeIdx >= 0 ? [{ xAxis: labels[kneeIdx] }] : [],
              label: { formatter: "拐点", color: cssVar("--warning", "#a16207") },
              lineStyle: { type: "dashed", color: cssVar("--warning", "#a16207"), width: 1.5 },
            },
          },
        ],
      });
      targetCharts.push(chart);
    });
}

// ============ 压测机负载 ============

// generatorVerdict 压测机过载时的结论；不过载时返回 null（数字就在下面，不再复述一遍）
function generatorVerdict(g) {
  if (!g.overloaded) return null;
  const why = Number(g.mem_max) >= 92
    ? `内存峰值 ${(Number(g.mem_max) || 0).toFixed(1)}%`
    : `${(Number(g.hot_rate) || 0).toFixed(1)}% 的时间 CPU 高于 85%`;
  return {
    tone: "bad",
    text: `压测机过载（${why}）：请求在压测机上排队，测得的延迟偏高、吞吐偏低；请降低单机并发或增加压测节点后重测`,
  };
}

function renderGenerator(data) {
  const section = document.getElementById("generatorSection");
  if (!section) return;
  const g = data.generator;
  const has = !!g && Number(g.samples) > 0;
  const nodes = data.node_stats || [];
  const shown = section.style.display !== "none";
  if ((has || nodes.length > 0) !== shown) {
    section.style.display = has || nodes.length > 0 ? "" : "none";
    syncNav();
  }
  renderNodes(nodes);
  const card = document.getElementById("generatorCard");
  if (card) card.style.display = has ? "" : "none";
  if (!has) return;
  setText("generator-hint", `每秒采样一次，共 ${fmtInt(g.samples)} 次（分布式为各节点之和）`);
  const v = generatorVerdict(g);
  const row = (name, val, rule) => `<div class="kv-row kv-pair" title="${escapeAttr(rule)}">
      <span class="kv-key">${name}</span>
      <span class="kv-val">${val}</span>
    </div>`;
  const pctText = (x) => `${(Number(x) || 0).toFixed(1)}%`;
  setHTML(
    document.getElementById("generatorCard"),
    `${v ? `<div class="phase-verdict ${v.tone}">${escapeHtml(v.text)}</div>` : ""}
    <div class="kv-rows">${[
      row("平均 CPU", pctText(g.cpu_avg), "压测机整机 CPU 使用率的平均值"),
      row("CPU 峰值", pctText(g.cpu_max), "单秒最高的整机 CPU 使用率"),
      row("CPU ≥ 85% 的时间", `${fmtInt(g.hot_samples)} 秒（${pctText(g.hot_rate)}）`, "占比达到 20% 即判过载"),
      row("内存峰值", pctText(g.mem_max), "高于 92% 直接判过载"),
    ].join("")}</div>`,
  );
}

// NODE_ISSUES 节点异常类别的文字，键与 statistics.NodeIssue* 一致
const NODE_ISSUES = {
  slow: "延迟偏高",
  errors: "失败偏多",
  overloaded: "压测机过载",
  light: "发压偏少",
};

// NODE_ISSUE_CAUSES 各类节点异常的常见原因，结论句只解释本次出现的类别
const NODE_ISSUE_CAUSES = {
  slow: "延迟偏高多是该机网络或负载问题",
  errors: "失败偏多多是该机到目标的网络不通或被限流",
  overloaded: "压测机过载时请求在本机排队，延迟偏高",
  light: "发压偏少多是该机 Worker 卡住或掉线重连",
};

// renderNodes 分布式各节点对比；异常节点的对应格子标红，表头上方一句话点名
function renderNodes(nodes) {
  const box = document.getElementById("nodeBox");
  if (!box) return;
  box.style.display = nodes.length > 0 ? "" : "none";
  if (nodes.length === 0) return;
  const pct = (x) => `${(Number(x) || 0).toFixed(1)}%`;
  const bad = (n, issue, html) => ((n.issues || []).includes(issue) ? `<span class="corr-high">${html}</span>` : html);
  // 异常节点排在最前：几十个节点时不用逐行找，结论句也就不必再逐个点名
  const sorted = [...nodes].sort((a, b) => ((b.issues || []).length > 0) - ((a.issues || []).length > 0));
  const rows = sorted.map((n) => {
    const fail = 100 - (Number(n.success_rate) || 0);
    const cpu = Number(n.cpu_max) > 0 ? `${pct(n.cpu_avg)} / ${pct(n.cpu_max)}` : "-";
    const mem = Number(n.mem_max) > 0 ? pct(n.mem_max) : "-";
    const tags = (n.issues || []).map((i) => `<span class="target-flag">${escapeHtml(NODE_ISSUES[i] || i)}</span>`).join(" ");
    return `<tr>
      <td>${escapeHtml(n.id)}</td>
      <td>${bad(n, "light", `${fmtCount(Number(n.requests) || 0)}（${pct(n.share)}）`)}</td>
      <td>${fmtNum(Math.round((Number(n.qps) || 0) * 10) / 10)}</td>
      <td>${bad(n, "errors", pct(fail))}</td>
      <td>${fmtMs(n.avg_ms)}</td>
      <td>${bad(n, "slow", fmtMs(n.p95_ms))}</td>
      <td>${fmtMs(n.p99_ms)}</td>
      <td>${bad(n, "overloaded", cpu)}</td>
      <td>${bad(n, "overloaded", mem)}</td>
      <td>${tags || '<span class="status-success">正常</span>'}</td>
    </tr>`;
  });
  setHTML(document.getElementById("node-body"), rows.join(""));
  const verdict = document.getElementById("node-verdict");
  const issues = nodes.filter((n) => (n.issues || []).length > 0);
  if (verdict) {
    // 全部正常时不写结论句：表格最后一列已是「正常」
    verdict.style.display = issues.length ? "" : "none";
    const kinds = [...new Set(issues.flatMap((n) => n.issues))];
    verdict.className = "phase-verdict bad";
    verdict.textContent = issues.length
      ? `${issues.length} 个节点异常（已排在表格最前），会把整体结果拉偏：` +
        kinds.map((k) => NODE_ISSUE_CAUSES[k]).filter(Boolean).join("；")
      : "";
  }
}

// ============ 性能拐点 ============

function kneeText(k) {
  if (!k) return null;
  if (!k.found) {
    return {
      tone: "good",
      text: `全程没有出现拐点：P95 稳定在 ${fmtMs(k.baseline_p95)} 附近，三秒平均峰值吞吐 ${fmtNum(k.peak_qps)} QPS`,
    };
  }
  const at = `第 ${fmtInt(k.at_sec)} 秒${Number(k.vu) > 0 ? `（${fmtInt(k.vu)} 并发）` : ""}`;
  const cause =
    k.reason === "errors"
      ? `错误率升到 ${(Number(k.err_rate) || 0).toFixed(2)}%`
      : `P95 从 ${fmtMs(k.baseline_p95)} 升到 ${fmtMs(k.p95)}`;
  let worst = "";
  if (k.api) {
    worst =
      k.reason === "errors"
        ? `劣化最明显的接口是 ${k.api}（错误率 ${(Number(k.api_from) || 0).toFixed(2)}% → ${(Number(k.api_to) || 0).toFixed(2)}%）。`
        : `劣化最明显的接口是 ${k.api}（P95 ${fmtMs(k.api_from)} → ${fmtMs(k.api_to)}）。`;
  }
  return {
    tone: "bad",
    text: `${at}出现拐点：${cause}。${worst}拐点前稳定承载约 ${fmtNum(k.qps)} QPS（逐步加压时即为容量上限；恒定负载下出现说明服务随时间退化）`,
  };
}

function renderKnee(data) {
  const el = document.getElementById("knee-note");
  if (el) {
    const v = kneeText(data.knee);
    el.style.display = v ? "" : "none";
    if (v) {
      el.className = `phase-verdict knee-note ${v.tone}`;
      setHTML(el, escapeHtml(v.text));
    }
  }
  const drift = document.getElementById("drift-note");
  if (drift) {
    const v = driftText(data.drift);
    drift.style.display = v ? "" : "none";
    if (v) {
      drift.className = `phase-verdict knee-note ${v.tone}`;
      drift.textContent = v.text;
    }
  }
}

// DRIFT_STABLE_SEC 恒定负载段至少这么长，没有漂移才值得专门说一句「稳定」
const DRIFT_STABLE_SEC = 300;

// driftText 稳定性漂移的结论，口径与交付文档、MCP 一致
function driftText(d) {
  if (!d) return null;
  const span = Number(d.to_sec) - Number(d.from_sec);
  const mins = Math.round(span / 60);
  if (!d.findings || d.findings.length === 0) {
    if (span < DRIFT_STABLE_SEC) return null;
    return { tone: "good", text: `恒定负载 ${mins} 分钟内延迟、吞吐、错误率都没有持续漂移，服务运行平稳` };
  }
  const parts = d.findings.map((f) => {
    const sign = (v) => (v > 0 ? "+" : "") + v;
    if (f.metric === "p95") return `P95 从 ${fmtMs(f.from)} 爬到 ${fmtMs(f.to)}（${sign(Math.round(f.change_pct))}%，每小时 ${sign(Math.round(f.per_hour))}ms）`;
    if (f.metric === "qps") return `QPS 从 ${fmtNum(Math.round(f.from))} 降到 ${fmtNum(Math.round(f.to))}（${Math.round(f.change_pct)}%）`;
    return `错误率从 ${Number(f.from).toFixed(2)}% 升到 ${Number(f.to).toFixed(2)}%`;
  });
  return {
    tone: "bad",
    text: `恒定负载下出现持续漂移（第 ${d.from_sec}～${d.to_sec} 秒，趋势检验 p<0.01）：${parts.join("；")}。负载不变而指标单调变差，常见于内存泄漏、连接或队列堆积、缓存膨胀，建议延长压测并对照服务端内存与 GC`,
  };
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
  drawHistogram();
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

// ============ HTTP 分阶段耗时 ============

// PHASES 各阶段：字段名、名称、含义、占大头时的判断
const PHASES = [
  { key: "blocked_ms", cls: "ph-blocked", name: "等连接", rule: "从要连接到拿到连接（新建连接时含握手）", hot: "大部分时间在等可用连接：连接池偏小或并发超出了连接上限" },
  { key: "dns_ms", cls: "ph-dns", name: "DNS 解析", rule: "新建连接时的域名解析", hot: "大部分时间在 DNS 解析：解析慢或没有复用连接" },
  { key: "connect_ms", cls: "ph-connect", name: "TCP 建连", rule: "新建连接时的三次握手", hot: "大部分时间在建 TCP 连接：连接没有复用，检查 keep-alive" },
  { key: "tls_ms", cls: "ph-tls", name: "TLS 握手", rule: "新建连接时的 TLS 握手", hot: "大部分时间在 TLS 握手：连接没有复用，检查 keep-alive" },
  { key: "send_ms", cls: "ph-send", name: "发送请求", rule: "拿到连接到请求写完", hot: "大部分时间在发送请求：请求体过大或上行带宽不足" },
  { key: "wait_ms", cls: "ph-wait", name: "等待首字节", rule: "请求写完到收到首字节，即服务端处理加一次往返（TTFB）", hot: "等待首字节耗时最长，可结合服务端处理时间和网络往返时间排查" },
  { key: "receive_ms", cls: "ph-receive", name: "接收响应", rule: "首字节到响应体读完", hot: "大部分时间在下载响应体：响应过大或下行带宽不足" },
];

// 等连接包含新建连接的握手，三段握手只用于明细，不再叠进总长条
const PHASE_BAR = ["blocked_ms", "send_ms", "wait_ms", "receive_ms"];

// phaseHot 占比最大的一段及其判断
function phaseHot(ph) {
  let best = null;
  PHASES.filter((p) => PHASE_BAR.includes(p.key)).forEach((p) => {
    const v = Number(ph[p.key]) || 0;
    if (!best || v > best.v) best = { p, v };
  });
  if (best && best.p.key === "blocked_ms") {
    // 等连接里握手占大头时，说的是没复用连接，不是池子小
    const hs = (Number(ph.dns_ms) || 0) + (Number(ph.connect_ms) || 0) + (Number(ph.tls_ms) || 0);
    if (hs > best.v / 2) {
      const sub = PHASES.slice(1, 4).reduce((a, p) => ((Number(ph[p.key]) || 0) > (Number(ph[a.key]) || 0) ? p : a), PHASES[1]);
      return { p: sub, v: best.v };
    }
  }
  return best;
}

function renderPhases(data) {
  const section = document.getElementById("phaseSection");
  if (!section) return;
  const ph = data.phases;
  const has = !!ph && Number(ph.samples) > 0;
  const shown = section.style.display !== "none";
  if (has !== shown) {
    section.style.display = has ? "" : "none";
    syncNav();
  }
  if (!has) return;

  const barTotal = PHASE_BAR.reduce((a, k) => a + (Number(ph[k]) || 0), 0);
  const reuse = Number(ph.conn_reuse_rate) || 0;
  const hint = [`${fmtInt(ph.samples)} 个 HTTP 请求的平均值`, `连接复用率 ${reuse.toFixed(1)}%`];
  if (Number(ph.new_conns) > 0) hint.push(`新建连接 ${fmtInt(ph.new_conns)} 次，每次握手 ${fmtEdgeMs(Number(ph.handshake_ms) || 0)}`);
  setText("phase-hint", hint.join(" · "));

  const hot = phaseHot(ph);
  const seg = (p) => {
    const v = Number(ph[p.key]) || 0;
    return v > 0 ? `<span class="seg ${p.cls}" style="flex-grow:${v / barTotal}" title="${p.name}：${fmtEdgeMs(v)}"></span>` : "";
  };
  const row = (p) => {
    const v = Number(ph[p.key]) || 0;
    const share = PHASE_BAR.includes(p.key) && barTotal > 0 ? `${((v / barTotal) * 100).toFixed(1)}%` : "";
    return `<div class="kv-row" title="${escapeAttr(p.rule)}">
      <span class="code-dot ${p.cls}"></span>
      <span class="kv-key">${p.name}</span>
      <span class="kv-val">${fmtEdgeMs(v)}</span>
      <span class="kv-pct">${share}</span>
    </div>`;
  };
  setHTML(
    document.getElementById("phaseCard"),
    `${hot && hot.v > 0 ? `<div class="phase-verdict">${escapeHtml(hot.p.hot)}</div>` : ""}
    <div class="seg-bar">${PHASES.filter((p) => PHASE_BAR.includes(p.key)).map(seg).join("")}</div>
    <div class="kv-rows">${PHASES.map(row).join("")}</div>
    <div class="apdex-note">长条按等连接、发送、等待首字节、接收四段叠加，约等于平均延迟；DNS、TCP 建连、TLS 握手是新建连接时等连接里的组成部分，按全部请求平均。</div>`,
  );
}

// ============ 最慢请求 ============

// SLOW_PHASE_TEXT 慢请求主耗阶段的说法，键与 statistics.SlowPhase 一致
const SLOW_PHASE_TEXT = {
  blocked: ["等连接", "连接池偏小或并发超出了连接上限"],
  dns: ["DNS 解析", "解析慢或没有复用连接"],
  connect: ["TCP 建连", "连接没有复用或网络建连慢，检查 keep-alive"],
  tls: ["TLS 握手", "连接没有复用，检查 keep-alive 与证书链"],
  send: ["发送请求", "请求体过大或上行带宽不足"],
  wait: ["等待首字节", "可用追踪 ID 核对服务端耗时，再检查网络往返延迟"],
  receive: ["接收响应", "响应体过大或下行带宽不足"],
};

// slowVerdictText 最慢几条请求的共性，口径与 statistics.SlowVerdictOf 一致
function slowVerdictText(v) {
  if (!v) return "";
  const parts = [];
  if (v.phase && SLOW_PHASE_TEXT[v.phase]) {
    const [name, why] = SLOW_PHASE_TEXT[v.phase];
    parts.push(`${v.phase_count}/${v.total} 条主要耗在${name}：${why}`);
  }
  if (v.api) parts.push(`${v.api_count}/${v.total} 条来自接口 ${v.api}`);
  if (v.failed) parts.push(`${v.failed} 条以失败告终（多为超时）`);
  return parts.length ? `最慢的 ${v.total} 条请求里，${parts.join("；")}` : "";
}

// scenarioShort 固定速率场景实际不到目标的九成算没压到
const SCENARIO_SHORT_PCT = 90;

// scenarioQps 场景速率：百以上取整，以下留一位小数
function scenarioQps(v) {
  const n = Number(v) || 0;
  return n >= 100 ? fmtInt(Math.round(n)) : n.toFixed(1);
}

// renderScenarios 多场景：每个场景一行，固定速率的场景对照达成率，没压到目标的标红
function renderScenarios(data) {
  const section = document.getElementById("scenarioSection");
  if (!section) return;
  const list = (data && Array.isArray(data.scenarios)) ? data.scenarios : [];
  const has = list.length > 0;
  if (has !== (section.style.display !== "none")) {
    section.style.display = has ? "" : "none";
    syncNav();
  }
  if (!has) return;
  setText("scenario-hint", `${list.length} 个场景并行，各自独立控速`);
  const short = (s) => Number(s.achieved) > 0 && Number(s.achieved) < SCENARIO_SHORT_PCT;
  const rows = list.map((s) => {
    const start = Number(s.start_sec) || 0;
    const target = Number(s.target_qps) > 0 ? `${scenarioQps(s.target_qps)}${s.staged ? "（分阶段峰值）" : ""}` : "不限速";
    const actual = `${scenarioQps(s.qps)}${Number(s.achieved) > 0 ? `（${Number(s.achieved).toFixed(0)}%）` : ""}`;
    const slow = s.slow_api ? `${fmtMs(s.slow_p95_ms)}${(s.apis || []).length > 1 ? ` · ${escapeHtml(s.slow_api)}` : ""}` : "-";
    return `<tr>
      <td>${escapeHtml(s.name)}</td>
      <td>${escapeHtml((s.apis || []).join("、"))}</td>
      <td>${fmtCount(Number(s.concurrency) || 0)}</td>
      <td>第 ${start.toFixed(0)} 秒起 · ${(Number(s.active_sec) || 0).toFixed(0)} 秒</td>
      <td>${target}</td>
      <td>${short(s) ? `<span class="corr-high">${actual}</span>` : actual}</td>
      <td>${fmtCount(Number(s.requests) || 0)}</td>
      <td>${Number(s.err_pct) > 0 ? `<span class="corr-high">${Number(s.err_pct).toFixed(2)}%</span>` : "0%"}</td>
      <td>${slow}</td>
    </tr>`;
  });
  setHTML(document.getElementById("scenario-body"), rows.join(""));
  const verdict = document.getElementById("scenario-verdict");
  if (verdict) {
    const missed = list.filter(short);
    const fixed = list.filter((s) => Number(s.achieved) > 0);
    verdict.style.display = fixed.length ? "" : "none";
    verdict.className = "phase-verdict " + (missed.length ? "bad" : "good");
    verdict.textContent = missed.length
      ? `${missed.map((s) => `${s.name}（${Number(s.achieved).toFixed(0)}%）`).join("、")} 没压到目标速率：该场景并发不够或被测接口变慢，调大它的并发或看下方接口延迟`
      : `固定速率的 ${fixed.length} 个场景都达到了目标速率`;
  }
}

// rendezvousVerdict 集合点结论：多数批次凑不满时尖峰没压到配置的人数
function rendezvousVerdict(list) {
  const weak = list.filter((r) => r.weak);
  if (weak.length) {
    return {
      tone: "bad",
      text: `${weak.map((r) => `${r.api}（到齐 ${Number(r.full_rate).toFixed(0)}%）`).join("、")} 多数批次没凑齐就超时放行：并发不够或前面的接口太慢，尖峰没压到配置的人数，调大并发或调小每批人数`,
    };
  }
  return { tone: "good", text: `${list.length} 个集合点每批都按配置人数凑齐后同时放行` };
}

// renderRendezvous 各接口集合点：每批是否到齐、集合等了多久，旁边对照该接口尖峰下的 P95
function renderRendezvous(data) {
  const section = document.getElementById("rendezvousSection");
  if (!section) return;
  const list = (data && Array.isArray(data.rendezvous)) ? data.rendezvous : [];
  const has = list.length > 0;
  if (has !== (section.style.display !== "none")) {
    section.style.display = has ? "" : "none";
    syncNav();
  }
  if (!has) return;
  const p95 = new Map((data.api_stats || []).map((s) => [s.name, Number(s.p95_ms) || 0]));
  setText("rendezvous-hint", (data.run_mode || (data.execution && data.execution.mode)) === "master" ? "分布式下各节点按并发份额各自集合，节点之间不同步" : `${list.length} 个接口发出前集合`);
  const rows = list.map((r) => `<tr>
      <td>${escapeHtml(r.api)}</td>
      <td>${fmtCount(Number(r.size) || 0)}</td>
      <td>${fmtCount(Number(r.batches) || 0)}</td>
      <td>${r.weak ? `<span class="corr-high">${Number(r.full_rate).toFixed(1)}%</span>` : `${Number(r.full_rate).toFixed(1)}%`}</td>
      <td>${fmtCount(Number(r.timed_out) || 0)}</td>
      <td>${+Number(r.avg_batch || 0).toFixed(1)}</td>
      <td>${fmtEdgeMs(Number(r.avg_gather_ms) || 0)}</td>
      <td>${fmtEdgeMs(Number(r.max_gather_ms) || 0)}</td>
      <td>${p95.has(r.api) ? fmtMs(p95.get(r.api)) : "-"}</td>
    </tr>`);
  setHTML(document.getElementById("rendezvous-body"), rows.join(""));
  const verdict = document.getElementById("rendezvous-verdict");
  if (verdict) {
    const v = rendezvousVerdict(list);
    verdict.className = "phase-verdict " + v.tone;
    verdict.textContent = v.text;
  }
}

// cacheVerdict HTTP 缓存结论：整场省掉了多少请求、多少内容没有重新下载
function cacheVerdict(list) {
  const sum = (k) => list.reduce((acc, r) => acc + (Number(r[k]) || 0), 0);
  const hits = sum("hits"), reqs = sum("requests"), nm = sum("not_modified");
  const visits = hits + reqs;
  if (!visits) return { tone: "good", text: "" };
  const pct = (v) => `${(v / visits * 100).toFixed(1)}%`;
  return {
    tone: "good",
    text: `共 ${fmtCount(visits)} 次访问：${fmtCount(hits)} 次直接用缓存没有发出（${pct(hits)}），${fmtCount(nm)} 次条件请求得到 304 没有重新下载；报告的请求数与 QPS 只算实际发出的`,
  };
}

// renderCache 各接口的 HTTP 缓存表现
function renderCache(data) {
  const section = document.getElementById("cacheSection");
  if (!section) return;
  const list = (data && Array.isArray(data.cache)) ? data.cache : [];
  const has = list.length > 0;
  if (has !== (section.style.display !== "none")) {
    section.style.display = has ? "" : "none";
    syncNav();
  }
  if (!has) return;
  setText("cache-hint", "每个虚拟用户一份私有缓存，新鲜期内直接复用，过期后带校验值验证");
  const rows = list.map((r) => `<tr>
      <td>${escapeHtml(r.api)}</td>
      <td>${fmtCount(Number(r.requests) || 0)}</td>
      <td>${fmtCount(Number(r.hits) || 0)}</td>
      <td>${fmtCount(Number(r.conditional) || 0)}</td>
      <td>${fmtCount(Number(r.not_modified) || 0)}</td>
      <td>${Number(r.hit_rate || 0).toFixed(1)}%</td>
      <td>${Number(r.reuse_rate || 0).toFixed(1)}%</td>
    </tr>`);
  setHTML(document.getElementById("cache-body"), rows.join(""));
  const verdict = document.getElementById("cache-verdict");
  if (verdict) {
    const v = cacheVerdict(list);
    verdict.className = "phase-verdict " + v.tone;
    verdict.textContent = v.text;
  }
}

// renderSlow 整场最慢的几条请求：每条一行，分阶段长条与耗时拆解同一套配色，点开看报文与复现命令
function renderSlow(data) {
  const section = document.getElementById("slowSection");
  if (!section) return;
  const samples = (data && Array.isArray(data.slow_samples)) ? data.slow_samples : [];
  const has = samples.length > 0;
  if (has !== (section.style.display !== "none")) {
    section.style.display = has ? "" : "none";
    syncNav();
  }
  if (!has) return;
  const p95 = Number(data.p95_latency) || 0;
  setText("slow-hint", `整场耗时最长的 ${samples.length} 条`);
  const verdict = document.getElementById("slow-verdict");
  const vt = slowVerdictText(data.slow_verdict);
  if (verdict) {
    verdict.style.display = vt ? "" : "none";
    verdict.textContent = vt;
  }
  const start = data.timeseries && data.timeseries.points && data.timeseries.points.length ? Number(data.timeseries.points[0].t) * 1000 : 0;
  const max = samples.reduce((peak, s) => Math.max(peak, Number(s.duration_ms) || 0), 0) || 1;
  const bar = (s) => {
    if (!s.traced) return `<span class="seg ph-wait" style="flex-grow:1" title="该协议没有分阶段耗时"></span>`;
    const sampleTotal = PHASE_BAR.reduce((sum, k) => sum + (Number(s[k]) || 0), 0);
    return PHASES.filter((p) => PHASE_BAR.includes(p.key))
      .map((p) => {
        const v = Number(s[p.key]) || 0;
        return v > 0 ? `<span class="seg ${p.cls}" style="flex-grow:${v / sampleTotal}" title="${p.name}：${fmtEdgeMs(v)}"></span>` : "";
      })
      .join("");
  };
  const when = (s) => {
    const at = Number(s.at_ms) || 0;
    if (!at) return "";
    const sec = start ? Math.max(0, Math.round((at - start) / 1000)) : null;
    return sec !== null ? `第 ${sec} 秒` : new Date(at).toLocaleTimeString();
  };
  const block = (title, body) => (body ? `<div class="slow-block"><div class="slow-label">${title}</div><pre>${escapeHtml(body)}</pre></div>` : "");
  setHTML(
    document.getElementById("slowList"),
    samples
      .map((s, i) => {
        const phases = s.traced
          ? PHASES.map((p) => (Number(s[p.key]) > 0 ? `${p.name} ${fmtEdgeMs(Number(s[p.key]))}` : "")).filter(Boolean).join(" · ") + (s.reused ? " · 复用连接" : " · 新建连接")
          : "该协议没有分阶段耗时";
        const status = s.status ? `<span class="code-dot ${statusCodeClass(String(s.status))}"></span>${s.status}` : "";
        return `<details class="slow-row">
          <summary>
            <span class="slow-rank">#${i + 1}</span>
            <span class="slow-dur${s.success ? "" : " is-bad"}">${fmtMsExact(Number(s.duration_ms) || 0)}</span>
            <span class="slow-bar" style="width:${Math.max(4, ((Number(s.duration_ms) || 0) / max) * 100)}%"><span class="seg-bar">${bar(s)}</span></span>
            <span class="slow-api">${escapeHtml(s.api || s.url || "")}</span>
            <span class="slow-meta">${status}${s.node ? ` · ${escapeHtml(s.node)}` : ""}${when(s) ? ` · ${when(s)}` : ""}</span>
          </summary>
          <div class="slow-body">
            <div class="slow-phases">${escapeHtml(phases)}</div>
            ${block("请求", `${s.method || ""} ${s.url || ""}`.trim())}
            ${block("追踪 ID", [s.trace_id, s.server_trace_id && s.server_trace_id !== s.trace_id ? `服务端 ${s.server_trace_id}` : ""].filter(Boolean).join("　"))}
            ${block("错误", s.error || "")}
            ${block("响应开头", s.response || "")}
            ${block("复现命令", s.curl || "")}
          </div>
        </details>`;
      })
      .join(""),
  );
}

// ============ 定速发压 ============

// pacingVerdict 发压结论：并发跟不上时请求被推迟发出，测得的延迟偏乐观
function pacingVerdict(p) {
  const scaled = Number(p.scaled) || 0;
  if (!p.insufficient) {
    return {
      tone: "good",
      text: scaled > 0
        ? `自动加并发 ${fmtInt(scaled)} 个后追上了目标速率，之后按计划时刻发出请求，速率与延迟都可信`
        : "按计划时刻发出了请求，速率与延迟都可信",
    };
  }
  const parts = [];
  const dropped = (Number(p.dropped) || 0) - (Number(p.warm_dropped) || 0);
  if (dropped > 0) parts.push(`少发 ${fmtInt(dropped)} 个请求`);
  const rate = Number(p.steady_late_rate) || 0;
  if (rate > 0) parts.push(`${rate.toFixed(1)}% 的请求晚于计划发出`);
  const advice = scaled > 0
    ? `已自动加并发 ${fmtInt(scaled)} 个仍未追上，请调高 advanced.max_concurrency 或增加节点`
    : "请加大并发，或设置 advanced.max_concurrency 让它自动加";
  return {
    tone: "bad",
    text: `并发不足，没能按目标速率发压（${parts.join("，")}）：请求在客户端排队，测得的延迟偏低。${advice}`,
  };
}

// omissionVerdict 协调遗漏校正的结论：按计划发出时刻计延迟，与实测比较
function omissionVerdict(p, measuredP99) {
  const intended = Number(p.intended_p99_ms) || 0;
  if (p.omission) {
    return {
      tone: "bad",
      text: `按计划发出时刻计，P99 是 ${fmtEdgeMs(intended)}，比实测的 ${fmtEdgeMs(measuredP99)} 高 ${fmtEdgeMs(Number(p.hidden_p99_ms) || 0)}：请求排队等着发出的时间没算进实测延迟，应以校正后的为准`,
    };
  }
  return { tone: "good", text: `按计划发出时刻计，P99 是 ${fmtEdgeMs(intended)}，与实测基本一致，实测延迟可信` };
}

function renderPacing(data) {
  const section = document.getElementById("pacingSection");
  if (!section) return;
  const p = data.pacing;
  const has = !!p && Number(p.issued) > 0;
  const shown = section.style.display !== "none";
  if (has !== shown) {
    section.style.display = has ? "" : "none";
    syncNav();
  }
  if (!has) return;

  const target = Number(p.target_qps) || 0;
  const achieved = Number(p.achieved_qps) || 0;
  setText("pacing-hint", p.staged ? `分阶段爬坡，峰值 ${fmtNum(target)} QPS` : `目标 ${fmtNum(target)} QPS`);
  const v = pacingVerdict(p);
  const row = (name, val, rule) => `<div class="kv-row kv-pair" title="${escapeAttr(rule)}">
      <span class="kv-key">${name}</span>
      <span class="kv-val">${val}</span>
    </div>`;
  const rows = [
    row(p.staged ? "峰值目标" : "目标速率", `${fmtNum(target)} QPS`, "配置的 target_qps；分阶段时取各阶段最高值"),
    row("实际速率", `${fmtNum(achieved)} QPS${p.staged ? "" : `（${(Number(p.achievement) || 0).toFixed(1)}%）`}`, "整场平均，含预热与收尾，只作参考"),
    row("按计划放行", fmtInt(p.issued), "限流器放行的请求数"),
    row("迟发", `${fmtInt(p.late)}（${(Number(p.late_rate) || 0).toFixed(2)}%）`, "晚于计划时刻超过一个发送间隔（至少 2ms）才放行的请求"),
    row("少发", fmtInt(p.dropped), "落后太多时限流器跳过、不再补发的计划请求"),
    row("平均晚到", fmtEdgeMs(Number(p.avg_lag_ms) || 0), "迟发请求比计划时刻晚了多久"),
    row("最大晚到", fmtEdgeMs(Number(p.max_lag_ms) || 0), "单个请求最晚晚了多久"),
  ];
  if (Number(p.scaled) > 0) {
    rows.push(
      row("自动加并发", `+${fmtInt(p.scaled)}`, "发现迟发或少发后自动追加的 worker 数，上限为 advanced.max_concurrency"),
      row("追赶期迟发", `${fmtInt(p.warm_late)}（少发 ${fmtInt(p.warm_dropped)}）`, "最后一次加并发之前的迟发与少发，不参与判定"),
      row("稳定期迟发占比", `${(Number(p.steady_late_rate) || 0).toFixed(2)}%`, "最后一次加并发之后的迟发占比，超过 1% 判发压不足"),
    );
  }
  // 协调遗漏校正：校正后的百分位与实测并排，差多少一眼可见
  let omission = "";
  if (Number(p.intended_p99_ms) > 0) {
    const measured = { 50: data.p50_latency, 90: data.p90_latency, 95: data.p95_latency, 99: data.p99_latency };
    for (const q of [50, 90, 95, 99]) {
      rows.push(row(`校正后 P${q}`, `${fmtEdgeMs(Number(p[`intended_p${q}_ms`]) || 0)}（实测 ${fmtEdgeMs(Number(measured[q]) || 0)}）`,
        "从计划发出时刻算起的耗时：实测耗时加上请求晚于计划时刻的那段"));
    }
    const o = omissionVerdict(p, Number(data.p99_latency) || 0);
    omission = `<div class="phase-verdict ${o.tone}">${escapeHtml(o.text)}</div>`;
  }
  setHTML(
    document.getElementById("pacingCard"),
    `<div class="phase-verdict ${v.tone}">${escapeHtml(v.text)}</div>${omission}
    <div class="kv-rows">${rows.join("")}</div>
    <div class="apdex-note">定速压测按计划时刻逐个放行请求。并发不够时，请求要等前一个返回才能发出，排队的时间不算进实测响应时间，测出来的延迟比真实用户感受到的低（即 coordinated omission）。「校正后」从计划发出时刻开始计时，把这段排队加回来，口径同 wrk2 与 Gatling。</div>`,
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
// 只复制报告路径，保留实时任务范围，避免把临时令牌、锚点或本地文件路径发出去。
function reportLink() {
  if (!/^https?:$/.test(location.protocol)) return "";
  const params = new URLSearchParams();
  const query = new URLSearchParams(location.search);
  for (const key of ["task_id", "slave_id"]) if (query.has(key)) params.set(key, query.get(key));
  return location.origin + location.pathname + (params.size ? "?" + params : "");
}

// P95 按采样窗口比较，忽略空窗口，不从局部分位数推算全程分位数。
function reviewPeak(points = []) {
  let index = -1, count = 0;
  const measured = p => p?.req > 0 && Number.isFinite(p.p95) && p.p95 >= 0;
  for (let i = 0; i < points.length; i++) {
    if (!measured(points[i])) continue;
    count++;
    if (index < 0 || points[i].p95 > points[index].p95) index = i;
  }
  if (count < 3 || points[index].p95 <= 0) return null;
  const point = points[index];
  const offset = point.t - points[0].t;
  const time = Number.isFinite(offset) && offset >= 0 ? `+${fmtNum(offset)} 秒` : `第 ${index+1} 个窗口`;
  const nearby = [];
  for (let i = Math.max(0,index-2); i <= Math.min(points.length-1,index+2); i++) {
    if (measured(points[i])) nearby.push({i, value:points[i].p95});
  }
  const api = (point.api || []).reduce((top, item) =>
    measured(item) && item.name && (!top || item.p95 > top.p95) ? item : top, null);
  return {index, point, time, nearby, api};
}

function renderReviewPeak(data, peak, dialog) {
  const box = document.getElementById("summaryPeak");
  box.hidden = !peak;
  if (!peak) return;
  const {index, point, time, nearby} = peak;
  setText("summaryPeakValue", fmtEdgeMs(point.p95));
  setText("summaryPeakTime", time + " · " + fmtInt(point.req) + " 次请求");
  const bars = document.getElementById("summaryPeakBars");
  bars.replaceChildren();
  for (const {i,value} of nearby) {
    const bar = document.createElement("i");
    bar.style.height = Math.max(6, value / point.p95 * 100) + "%";
    if (i === index) bar.className = "peak";
    bar.title = fmtEdgeMs(value);
    bars.appendChild(bar);
  }
  const jump = document.getElementById("summaryPeakJump");
  jump.hidden = isRealtime || data.timeseries.points.length < 6;
  jump.onclick = () => {
    if (lastOverviewData !== data) return;
    dialog.close();
    focusTrendWindow(index, data.timeseries.points);
    const target = document.getElementById(durationChart ? "durationChart" : "rangePanel");
    target.scrollIntoView({block:"center", behavior: matchMedia("(prefers-reduced-motion: reduce)").matches ? "auto" : "smooth"});
  };
}

// 无法连接助手时，直接从当前报告提取验收结果、性能证据和复测建议。
function localSummary(data, peak = reviewPeak(data.timeseries?.points)) {
  const escape = value => String(value).replace(/[\r\n]+/g, " ").replace(/([\\|`*_<>\[\]#])/g, "\\$1");
  const ms = v => v == null ? "—" : fmtEdgeMs(Number(v));
  const verdict = verdictOf(data);
  const criteria = data.goal?.criteria?.length ? data.goal.criteria : data.thresholds || [];
  const failed = criteria.filter(c => !c.passed);
  const gated = criteria.length || ["met", "unmet"].includes(data.goal?.status);
  let headline = verdict.title;
  if (isRunning(data)) headline = data.is_paused ? "压测已暂停" : "压测进行中";
  else if (!data.aborted && data.total_requests && failed.length) headline = `有 ${failed.length} 项指标未达标`;
  else if (verdict.badge === "已完成" && data.skipped_requests) headline = "已执行的请求均成功，部分请求已跳过";
  const lines = ["## " + escape(headline)];
  if (!data.total_requests) return lines[0];
  if (!gated) lines.push("", "> 未设置验收标准，本次结果仅反映当前负载下的表现。");
  const meta = runMetaItems(data).filter(([k]) => ["模式", "并发", "时长", "已运行", "协议"].includes(k));
  if (meta.length) lines.push("", meta.map(([k,v]) => escape(["模式", "协议"].includes(k) ? v : k + " " + v)).join(" · "));
  const add = line => lines.push("- " + escape(line));
  lines.push("", "### 性能概况");
  add([`${fmtInt(data.total_requests)} 次请求`,
    data.success_rate != null && `成功率 ${fmtRate(+data.success_rate)}`,
    data.failed_requests != null && `失败 ${fmtInt(data.failed_requests)} 次`,
    data.skipped_requests > 0 && `跳过 ${fmtInt(data.skipped_requests)} 次`,
    data.qps != null && `吞吐 ${fmtNum(data.qps)} QPS`].filter(Boolean).join(" · "));
  const latency = [["P50",data.p50_latency],["P95",data.p95_latency],["P99",data.p99_latency],["最大",data.max_latency]]
    .filter(([,v]) => v != null).map(([k,v]) => k + " " + ms(v));
  if (latency.length) add(latency.join(" · "));
  const shortRun = data.total_requests / data.qps < 1;
  if (shortRun) add("施压不足 1 秒，QPS 仅为短时折算值。");
  if (data.max_latency != null && [data.p95_latency, data.p99_latency, peak?.point.p95].some(v => v > data.max_latency)) {
    add("分位数为估算值，取直方图区间上界，可能略高于单次请求的实测最大值。");
  }
  if (data.total_requests < 100 && data.p99_latency != null) add("样本不足 100，P99 仅供参考。");
  if (criteria.length) {
    lines.push("", "### 验收明细");
    for (const c of criteria) add(`${c.passed ? "通过" : "未通过"} · ${c.metric} ${c.condition}（实际 ${c.actual}）`);
  }
  if (peak) {
    const {index, point, time, nearby, api} = peak;
    lines.push("", "### 延迟峰值");
    const when = time.startsWith("+") ? "采样开始后 " + time.slice(1) : time;
    add(`${when}，窗口 P95 达到 ${ms(point.p95)}，共 ${fmtInt(point.req)} 次请求。`);
    const before = nearby.find(v => v.i === index-1);
    const after = nearby.find(v => v.i === index+1);
    if (before && after) add(`前一窗口 P95 为 ${ms(before.value)}，后一窗口为 ${ms(after.value)}。`);
    if (api && point.api.length > 1) {
      const value = api.p95 === point.p95 ? "" : `（${ms(api.p95)}）`;
      add(`窗口内 P95 最高的接口为 ${api.name}${value}，共 ${fmtInt(api.req)} 次请求。`);
    }
  }
  const observations = [];
  if (data.phases?.samples > 0) {
    const hot = PHASES.filter(p => PHASE_BAR.includes(p.key) && data.phases[p.key] > 0)
      .sort((a,b) => data.phases[b.key] - data.phases[a.key])[0];
    if (hot) observations.push(`耗时最高的阶段为${hot.name}，平均 ${ms(data.phases[hot.key])}。`);
  }
  if (data.apdex?.score != null) observations.push(`Apdex ${data.apdex.score}，满意阈值 ${ms(data.apdex.t_ms)}。`);
  if (data.pacing?.insufficient && verdict.badge !== "发压不足") observations.push(pacingVerdict(data.pacing).text);
  if (data.generator?.overloaded && verdict.badge !== "压测机过载") observations.push(generatorVerdict(data.generator).text);
  if (networkLabel(data.execution?.network)) observations.push("延迟包含模拟网络耗时，不能直接视为服务端处理时间。");
  if (data.knee?.found) observations.push(kneeText(data.knee).text);
  else if (data.knee?.windows > 0) observations.push("当前负载下未检测到容量拐点，尚无法确定吞吐上限。");
  for (const [msg,n] of Object.entries(data.errors || {}).sort((a,b) => b[1]-a[1]).slice(0,3)) {
    observations.push(`${fmtInt(n)} 次错误 · ${msg.slice(0,160)}`);
  }
  if (observations.length) {
    lines.push("", "### 性能观察");
    observations.forEach(add);
  }
  if (data.node_stats?.length) {
    lines.push("", "### 执行节点", "", "| 节点 | 请求 | 失败 | P95 | P99 |", "| --- | ---: | ---: | ---: | ---: |");
    for (const n of data.node_stats) lines.push(`| ${escape(n.id)} | ${fmtInt(n.requests)} | ${fmtInt(n.failed)} | ${ms(n.p95_ms)} | ${ms(n.p99_ms)} |`);
  }
  lines.push("", "### 复测建议");
  if (peak?.api && peak.point.api.length > 1 && peak.nearby.length > 1 &&
      peak.point.p95 > data.p95_latency * 2 && !shortRun) {
    add(`对照 ${peak.api.name} 在峰值窗口与相邻窗口的请求明细，核查首字节等待时间和服务端日志，确认延迟是否可复现。`);
  }
  if (data.generator?.overloaded || data.pacing?.insufficient) add("先核对压测机资源和实际发压速率，确认达到计划负载后再比较延迟。");
  else if (data.failed_requests) add("按接口和错误类型定位失败请求，修复后以相同并发与时长对比失败率和 P95。");
  else if (failed.length || data.goal?.status === "unmet" || data.aborted) add("按未达标指标定位异常窗口，保持负载一致，复测并逐项核对实际值。");
  else if (shortRun || data.total_requests < 100) add("延长持续施压时间，覆盖多个采样窗口，待吞吐稳定后再评估尾延迟。");
  else if (!gated) add("按业务要求设置最低成功率和 P95 延迟上限，再以同等负载复测。");
  else add("保持请求分布不变，逐级增加负载，对比各阶段的吞吐量、P95 和失败率。");
  const link = reportLink();
  if (link) lines.push("", link);
  return lines.join("\n");
}

// 同页重复打开直接还原结论和编辑内容，切换报告后不共用草稿。
const summaryRecords = new WeakMap();
function summaryRecord(data) {
  if (!summaryRecords.has(data)) summaryRecords.set(data, { source: "", original: "", draft: null });
  return summaryRecords.get(data);
}

// 仅分析服务端当前运行。手动加载的文件、实时帧和选区不自动关联历史任务。
let summaryRun = "";
let summaryVersion = "";

// 浏览器只记住本次使用了本地分析，不持久化复盘正文、接口名或用户草稿。
function localReviewMarker(run, data, version) {
  const key = "go-stress.local-review." + run;
  const stamp = JSON.stringify([version, data.total_requests, data.failed_requests, data.total_time_ms, data.p95_latency]);
  return {
    active() {
      try { return !!run && localStorage.getItem(key) === stamp; }
      catch { return false; }
    },
    set(enabled) {
      if (!run) return;
      try {
        if (enabled) localStorage.setItem(key, stamp);
        else localStorage.removeItem(key);
      } catch { /* 受限浏览器仍可使用页内记录 */ }
    },
  };
}
function reportSummaryRun(data, url) {
  const id = data.run_id;
  if (!data.is_completed || !id || !/^https?:$/.test(url.protocol)) return "";
  return url.pathname.match(/\/runs\/([^/]+)\/(?:index\.html)?$/)?.[1] === id ? id : "";
}

// 离线报告也可预览。只生成固定标签，外部链接、图片和原始 HTML 均按文本显示。
function summaryMarkdownHTML(source) {
  const escape = s => s.replaceAll("&", "&amp;").replaceAll("<", "&lt;").replaceAll(">", "&gt;");
  const inline = s => escape(s).replace(/\\(.)|`([^`]+)`|\*\*([^*]+)\*\*|\*([^*]+)\*/g,
    (_, literal, code, bold, italic) => literal ?? (code ? "<code>" + code + "</code>" :
      bold ? "<strong>" + bold + "</strong>" : "<em>" + italic + "</em>"));
  const cells = line => line.slice(1, -1).split(/(?<!\\)\|/).map(cell => cell.trim());
  const lines = source.replace(/\r\n?/g, "\n").split("\n");
  const html = [];
  for (let i = 0; i < lines.length; i++) {
    const line = lines[i].trim();
    if (!line) continue;
    if (line.startsWith("```")) {
      const start = ++i;
      while (i < lines.length && !lines[i].trim().startsWith("```")) i++;
      html.push("<pre><code>" + escape(lines.slice(start, i).join("\n")) + "</code></pre>");
      continue;
    }
    const title = /^(#{1,6})\s+(.+)$/.exec(line);
    if (title) {
      const tag = "h" + title[1].length;
      html.push("<" + tag + ">" + inline(title[2]) + "</" + tag + ">");
      continue;
    }
    const separator = lines[i + 1]?.trim();
    if (/^\|.*\|$/.test(line) && /^\|(?:\s*:?-+:?\s*\|)+$/.test(separator)) {
      const align = cells(separator).map(s => s.endsWith(":") ? (s.startsWith(":") ? "center" : "right") : "left");
      const row = (s, tag) => "<tr>" + cells(s).map((v, j) =>
        '<' + tag + ' style="text-align:' + (align[j] || "left") + '">' + inline(v) + '</' + tag + '>'
      ).join("") + "</tr>";
      html.push('<div class="summary-table"><table><thead>', row(line, "th"), "</thead><tbody>");
      i++;
      while (/^\|.*\|$/.test(lines[i + 1]?.trim())) html.push(row(lines[++i].trim(), "td"));
      html.push("</tbody></table></div>");
      continue;
    }
    const list = /^\d+\.\s+/.test(line) ? "ol" : "ul";
    const marker = list === "ol" ? /^\d+\.\s+/ : /^[-+*]\s+/;
    if (marker.test(line)) {
      html.push("<" + list + ">");
      do {
        html.push("<li>" + inline(lines[i].trim().replace(marker, "")) + "</li>");
        i++;
      } while (marker.test(lines[i]?.trim()));
      i--;
      html.push("</" + list + ">");
    } else if (line.startsWith("> ")) {
      html.push("<blockquote>" + inline(line.slice(2)) + "</blockquote>");
    } else {
      html.push("<p>" + inline(line) + "</p>");
    }
  }
  return html.join("");
}

// 同源控制台提供助手会话组件。独立报告不加载 React 资源。
function loadSummaryChat(frame) {
  if (frame.contentWindow.reportChat) return Promise.resolve(frame.contentWindow.reportChat);
  return new Promise(resolve => {
    const finish = () => {
      clearTimeout(timer);
      frame.onload = frame.onerror = null;
      resolve(frame.contentWindow?.reportChat);
    };
    const timer = setTimeout(finish, 8000);
    frame.onload = frame.onerror = finish;
    frame.src = "/distributed/report-chat.html";
  });
}

function showSummary(data) {
  const dialog = document.getElementById("summaryDialog");
  const source = document.getElementById("summarySource");
  const text = document.getElementById("summaryPreview");
  const feedback = document.getElementById("summaryFeedback");
  const run = summaryRun;
  const record = summaryRecord(data);
  const local = localReviewMarker(run, data, summaryVersion);
  const peak = reviewPeak(data.timeseries?.points);
  renderReviewPeak(data, peak, dialog);
  const retry = document.getElementById("summaryRetry");
  const confirm = document.getElementById("summaryConfirm");
  const rendered = document.getElementById("summaryRendered");
  const chat = document.getElementById("summaryChat");
  const stop = document.getElementById("summaryCancel");
  const views = document.getElementById("summaryViews");
  let assistant = chat.contentWindow?.reportChat;
  const read = document.getElementById("summaryRead");
  const edit = document.getElementById("summaryEdit");
  const reset = document.getElementById("summaryReset");
  const shortcut = /Mac|iPhone|iPad/.test(navigator.platform) ? "⌘ Enter" : "Ctrl + Enter";
  confirm.title = shortcut + " 复制";
  let undo = null;
  let copying = false;
  let pending;
  function updateStatus() {
    const changed = text.value !== record.original;
    retry.hidden = !run || changed || undo !== null || !text.hidden;
    retry.title = "重新调用 MCP 与模型，成功后替换当前结论";
    reset.hidden = !changed && undo === null;
    reset.textContent = undo === null ? "恢复原文" : "撤销恢复";
    confirm.disabled = copying || !text.value.trim();
    feedback.textContent = changed ? "草稿已保留" : undo !== null ? "" : text.hidden
      ? record.note || "全程指标与验收结果"
      : fmtInt(Array.from(text.value).length) + " 字符";
  }
  text.oninput = () => {
    undo = null;
    record.draft = text.value === record.original ? null : text.value;
    updateStatus();
  };
  reset.onclick = () => {
    const previous = text.value;
    text.value = undo ?? record.original;
    undo = undo === null ? previous : null;
    record.draft = text.value === record.original ? null : text.value;
    view(!text.hidden);
  };
  text.onkeydown = e => {
    if (!e.isComposing && e.key === "Enter" && (e.ctrlKey || e.metaKey)) {
      e.preventDefault();
      if (!e.repeat) confirm.click();
    }
  };
  function view(editing) {
    document.getElementById("summaryPeak").hidden = editing || !peak;
    text.hidden = !editing;
    const useChat = record.source === "mcp" && assistant && !editing;
    chat.hidden = !useChat;
    rendered.hidden = editing || !!useChat;
    read.setAttribute("aria-pressed", String(!editing));
    edit.setAttribute("aria-pressed", String(editing));
    if (editing) {
      text.focus();
    } else if (useChat) {
      assistant.preview(text.value, document.documentElement.classList.contains("dark"));
    } else {
      rendered.innerHTML = summaryMarkdownHTML(text.value);
      rendered.scrollTop = 0;
    }
    updateStatus();
  }
  read.onclick = () => view(false);
  edit.onclick = () => view(true);
  function cancel() {
    pending?.abort();
    pending = null;
    chat.hidden = stop.hidden = true;
    views.hidden = confirm.hidden = false;
    rendered.removeAttribute("aria-busy");
  }
  function showResult() {
    cancel();
    undo = null;
    source.textContent = record.source === "mcp" ? "MCP 分析" : "本地分析";
    text.value = record.draft ?? record.original;
    view(false);
  }
  function fallback(note) {
    if (record.source === "mcp") {
      record.note = "已保留上次复盘";
      showResult();
      return;
    }
    local.set(true);
    record.original = localSummary(data, peak);
    record.source = "local";
    record.note = note;
    showResult();
  }
  async function generate(refresh = false) {
    if (pending) return;
    source.textContent = refresh ? "MCP 分析中" : "读取复盘";
    chat.hidden = true;
    document.getElementById("summaryPeak").hidden = true;
    feedback.textContent = "";
    retry.hidden = true;
    const controller = new AbortController();
    pending = controller;
    views.hidden = confirm.hidden = text.hidden = reset.hidden = true;
    stop.hidden = false;
    rendered.setAttribute("aria-busy", "true");
    rendered.hidden = false;
    rendered.textContent = refresh ? "正在重新分析…" : "正在读取本次复盘…";
    const timer = setTimeout(() => controller.abort(), 80000);
    try {
      assistant = await loadSummaryChat(chat);
      if (controller !== pending || !dialog.open) return;
      const headers = { "Content-Type": "application/json", Accept: assistant ? "text/event-stream" : "application/json" };
      try {
        const token = localStorage.getItem("go-stress-token");
        if (token) headers.Authorization = "Bearer " + token;
      } catch { /* 使用同源 Cookie */ }
      const response = await fetch("/api/v1/assistant/report-summary", {
        method: "POST", mode: "same-origin", credentials: "same-origin", redirect: "error", headers,
        signal: controller.signal, body: JSON.stringify({ run_id: run, refresh: refresh || undefined }),
      });
      const streamed = assistant && response.ok && response.headers.get("content-type")?.includes("text/event-stream");
      if (controller !== pending || !dialog.open) return;
      if (streamed) {
        source.textContent = "MCP 分析中";
        assistant.start(document.documentElement.classList.contains("dark"));
        chat.hidden = false;
        rendered.hidden = true;
      }
      const result = streamed ? await assistant.consume(response.body, controller.signal) : await response.json().catch(() => null);
      if (controller !== pending || !dialog.open) return;
      if (!response.ok || !result?.text?.trim()) {
        fallback(response.status === 401 ? "登录后可重试" : "MCP 暂不可用");
        return;
      }
      record.source = "mcp";
      record.original = result.text;
      record.draft = null;
      record.note = result.cached ? "已加载上次复盘" : null;
      local.set(false);
      showResult();
    } catch {
      if (controller === pending) fallback(controller.signal.aborted ? "MCP 响应超时" : "MCP 连接中断");
    } finally {
      clearTimeout(timer);
      if (controller === pending) cancel();
    }
  }
  retry.onclick = () => generate(true);
  stop.onclick = () => {
    fallback("已停止生成");
    read.focus();
  };
  dialog.onclose = () => {
    if (pending && !record.source) local.set(true);
    cancel();
  };
  if (record.source) showResult();
  else if (local.active()) fallback("已保留本地结论");
  else if (run) generate();
  else fallback(isRunning(data) ? "截至打开时的采样数据" : "基于全程数据");
  confirm.onclick = async () => {
    if (pending || copying || !text.value.trim()) return;
    const content = text.value;
    const active = () => dialog.open && confirm.onclick === handler && content === text.value && !pending;
    const handler = confirm.onclick;
    copying = confirm.disabled = true;
    try {
      await copyText(content);
      if (!active()) return;
      dialog.close();
      toast("复盘结论已复制");
    } catch {
      if (!active()) return;
      view(true);
      text.select();
      feedback.textContent = "已选中文本，请手动复制。";
    } finally {
      copying = false;
      if (confirm.onclick === handler) confirm.disabled = !text.value.trim();
    }
  };
  dialog.showModal();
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
    (document.querySelector("dialog[open]") || document.body).appendChild(ta);
    ta.select();
    let ok;
    try { ok = document.execCommand("copy"); } finally { ta.remove(); }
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
    if (!lastOverviewData) return toast("请等待报告数据加载", true);
    return showSummary(lastOverviewData);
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
document.addEventListener("DOMContentLoaded", () => {
  const sel = document.getElementById("apiTrendMetric");
  if (sel) sel.addEventListener("change", () => lastSeriesData && renderApiTrend(lastSeriesData));
});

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
    // 同类失败往往几十条报文一模一样：只展开第一条，其余折叠成一行标题，点开再看
    const card = document.createElement("details");
    card.open = index === 0;
    card.className = "api-sample evidence-card";
    card.dataset.index = String(index);
    card.style.marginBottom = "10px";
    card.style.padding = "12px";
    card.style.borderRadius = "10px";
    card.style.border = "1px solid var(--border, #e2e8f0)";

    const head = document.createElement("summary");
    head.className = "evidence-head";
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
    duration.textContent = `耗时 ${fmtMs(Number(sample.duration || 0) / 1e6)}`;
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
      // 检索命中的样本展开，方便直接看到命中的报文
      if (keyword && hit) card.open = true;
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

// ============ 同配置历次运行 ============

// RUN_TREND_METRICS 历次对比的三项指标：取值、写法、越大越好还是越小越好
const RUN_TREND_METRICS = [
  { key: "p95", label: "P95", val: (p) => Number(p.p95_ms) || 0, fmt: (v) => fmtMsExact(v), higherBetter: false },
  { key: "qps", label: "QPS", val: (p) => Number(p.qps) || 0, fmt: (v) => fmtNum(v), higherBetter: true },
  { key: "err", label: "失败率", val: (p) => Number(p.err_pct) || 0, fmt: (v) => `${v.toFixed(2)}%`, higherBetter: false },
];

// runTrendSpark 一条迷你折线：历次运行一个点，最后一个点是本次，虚线是基线
//
// 横向拉伸铺满卡片，线宽与末点用不随缩放变形的描边，末点画成零长度的圆头线段才不会被拉成椭圆
function runTrendSpark(values, baseline, tone) {
  const w = 120;
  const h = 28;
  const lo = Math.min(...values, baseline ?? Infinity);
  const hi = Math.max(...values, baseline ?? -Infinity);
  const span = hi - lo || 1;
  const x = (i) => (values.length === 1 ? w : (i / (values.length - 1)) * (w - 4) + 2);
  const y = (v) => h - 3 - ((v - lo) / span) * (h - 6);
  const pts = values.map((v, i) => `${x(i).toFixed(1)},${y(v).toFixed(1)}`).join(" ");
  const last = values.length - 1;
  const base = baseline !== null && baseline !== undefined ? `<line x1="0" x2="${w}" y1="${y(baseline).toFixed(1)}" y2="${y(baseline).toFixed(1)}" class="rt-base"/>` : "";
  return `<svg class="rt-spark" viewBox="0 0 ${w} ${h}" width="${w}" height="${h}" preserveAspectRatio="none" aria-hidden="true">${base}<polyline points="${pts}" class="rt-line"/><line x1="${x(last).toFixed(1)}" x2="${x(last).toFixed(1)}" y1="${y(values[last]).toFixed(1)}" y2="${y(values[last]).toFixed(1)}" class="rt-dot is-${tone}"/></svg>`;
}

// renderRunTrend 本次放在同一份配置的历次运行里看：退化标红、改善标绿，口径与 statistics.BuildRunTrend 一致
function renderRunTrend(tr) {
  const host = document.getElementById("run-trend");
  if (!host) return;
  const points = (tr && tr.points) || [];
  if (points.length < 2) {
    host.style.display = "none";
    return;
  }
  host.style.display = "";
  const findings = {};
  (tr.findings || []).forEach((f) => (findings[f.metric] = f));
  const judged = Number(tr.baseline_runs) >= 3;
  const cells = RUN_TREND_METRICS.map((m) => {
    const values = points.map(m.val);
    const f = findings[m.key];
    const tone = f ? (f.worse ? "bad" : "good") : "flat";
    const change = f
      ? m.key === "err"
        ? `${f.change_pct > 0 ? "+" : ""}${f.change_pct.toFixed(2)} 个百分点`
        : `${f.change_pct > 0 ? "+" : ""}${f.change_pct.toFixed(0)}%`
      : judged
        ? "持平"
        : "";
    const baseText = f ? `近 ${tr.baseline_runs} 次中位数 ${m.fmt(f.baseline)}` : "";
    return `<div class="rt-cell is-${tone}" title="${escapeAttr(baseText)}">
      <div class="rt-head"><span class="rt-label">${m.label}</span><span class="rt-change">${change}</span></div>
      ${runTrendSpark(values, f ? f.baseline : null, tone)}
      <div class="rt-foot">本次 ${m.fmt(values[values.length - 1])}${baseText ? ` · ${baseText}` : ""}</div>
    </div>`;
  }).join("");
  const worse = (tr.findings || []).filter((f) => f.worse).length;
  const title = !judged
    ? `同配置历次运行 ${points.length - 1} 次，满 3 次后开始判断退化`
    : worse
      ? `与同配置近 ${tr.baseline_runs} 次运行相比有 ${worse} 项退化`
      : `与同配置近 ${tr.baseline_runs} 次运行相比没有退化`;
  setHTML(host, `<div class="rt-title${worse ? " is-bad" : ""}">${title}</div><div class="rt-cells">${cells}</div>`);
}

// bpMs 破坏点里的毫秒值：整数毫秒，过千换成秒
function bpMs(v) {
  const n = Number(v) || 0;
  return n >= 1000 ? `${(n / 1000).toFixed(2)}s` : `${Math.round(n)}ms`;
}

// breakpointLoad 一个窗口的负载：并发、QPS 与当时的 P95 / 错误率
function breakpointLoad(p) {
  if (!p) return "—";
  const err = Number(p.err_rate) > 0 ? ` · 错误 ${(Number(p.err_rate) * 100).toFixed(1)}%` : "";
  return `并发 ${fmtInt(p.vu)} · ${fmtInt(Math.round(Number(p.qps)))} QPS · P95 ${bpMs(p.p95)}${err}`;
}

// breakpointLimits 判定口径：哪条线、持续多久
function breakpointLimits(bp) {
  const parts = [];
  if (Number(bp.limit_p95_ms) > 0) parts.push(`P95 > ${bpMs(bp.limit_p95_ms)}`);
  if (Number(bp.limit_error_rate) > 0) parts.push(`错误率 > ${(Number(bp.limit_error_rate) * 100).toFixed(1)}%`);
  return `${parts.join(" 或 ")} 持续 ${Number(bp.sustain_sec || 0).toFixed(0)} 秒`;
}

// breakpointHeadline 一句话结论：崩在多大负载，或者压到最后也没崩
function breakpointHeadline(bp) {
  if (!bp.broke) {
    const peak = bp.peak_good ? `，最高健康吞吐 ${fmtInt(Math.round(Number(bp.peak_good.qps)))} QPS（并发 ${fmtInt(bp.peak_good.vu)}）` : "";
    return `破坏点测试：压到结束也没有撑不住${peak}，可继续加大负载`;
  }
  const at = bp.at || {};
  const what =
    bp.metric === "error"
      ? `错误率升到 ${(Number(at.err_rate) * 100).toFixed(1)}%`
      : bp.metric === "p95"
        ? `P95 升到 ${bpMs(at.p95)}`
        : "有并发但没有请求完成";
  const good = bp.last_good ? `；此前最后健康负载：并发 ${fmtInt(bp.last_good.vu)}、${fmtInt(Math.round(Number(bp.last_good.qps)))} QPS` : "";
  return `第 ${Number(at.sec || 0).toFixed(0)} 秒、并发 ${fmtInt(at.vu)} 时撑不住：${what}${good}${bp.stopped ? "，已自动停止" : ""}`;
}

// breakpointPeakNote 崩了之后的补充：吞吐是否早就到顶（之后加并发只换来更长的延迟）
function breakpointPeakNote(bp) {
  const peak = bp.peak_good;
  const at = bp.at || {};
  if (peak && Number(peak.qps) > Number(at.qps) * 1.2 && Number(peak.vu) < Number(at.vu)) {
    return `吞吐在第 ${Number(peak.sec).toFixed(0)} 秒、并发 ${fmtInt(peak.vu)} 时就到顶（${fmtInt(Math.round(Number(peak.qps)))} QPS），之后加并发只让延迟变长，容量看这个点`;
  }
  return "破坏点测试";
}

// renderBreakpoint 破坏点测试三张卡：撑不住时、最后健康负载、全程最高健康吞吐
function renderBreakpoint(bp) {
  const host = document.getElementById("breakpoint");
  if (!host) return;
  if (!bp) {
    host.style.display = "none";
    return;
  }
  host.style.display = "";
  const cell = (label, p, tone) => `<div class="rt-cell is-${tone}">
      <div class="rt-head"><span class="rt-label">${label}</span><span class="rt-change">${p ? `第 ${Number(p.sec || 0).toFixed(0)} 秒` : ""}</span></div>
      <div class="rt-foot">${breakpointLoad(p)}</div>
    </div>`;
  const cells = [
    cell("撑不住时", bp.broke ? bp.at : null, bp.broke ? "bad" : "flat"),
    cell("最后健康负载", bp.broke ? bp.last_good : null, "flat"),
    cell("最高健康吞吐", bp.peak_good, "good"),
  ].join("");
  // 崩了时结论条已经写了崩点，这里不重复；吞吐早早到顶的情况单独点出来
  setHTML(
    host,
    `<div class="rt-title">${escapeAttr(bp.broke ? breakpointPeakNote(bp) : breakpointHeadline(bp))}</div><div class="rt-cells">${cells}</div><div class="bp-rule">判定：窗口 ${escapeAttr(breakpointLimits(bp))}</div>`,
  );
}

// ============ 静态模式数据更新 ============
function updateStaticMetrics(data) {
  renderGoalBanner(data && data.goal);
  renderRunTrend(data && data.run_trend);
  renderBreakpoint(data && data.breakpoint);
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
  
  // 静态报告特有的：测试时长（使用total_time）
  setTextContent(ELEMENT_IDS.TEST_DURATION, fmtSec(durationSecOf(data)));
}

function updateChartsFromData(data) {
  // 先画时序：分布式报告没有逐条明细，但带聚合时序，不能以明细为前提
  const hasSeries = updateTimeseriesChart(data);
  if (!hasSeries && data.request_details && data.request_details.length > 0 && durationChart) {
    // 旧版 JSON 没有时序数据：退化为「最后 1000 条请求耗时」
    const recentDetails = data.request_details.slice(-1000);
    const durations = recentDetails.map((d) => d.duration / 1000000);

    showDegradedTrendChart(durations);
  } else if (!hasSeries && data.recent_durations?.length && durationChart) {
    showDegradedTrendChart(data.recent_durations);
  }

  setChartEmpty(ELEMENT_IDS.DURATION_CHART, !hasSeries && !data.request_details?.length && !data.recent_durations?.length, "报告没有时序数据");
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

// DETAIL_COLS 明细表列数：表头、数据行、展开行与空状态都以它为准
const DETAIL_COLS = 11;

function detailEmptyRow(text) {
  return `<tr><td colspan="${DETAIL_COLS}" class="table-empty">${escapeHtml(text)}</td></tr>`;
}

// verifyCell 验证列：全部跳过 / 全部通过 / 有未通过
function verifyCell(verifications) {
  if (!verifications || verifications.length === 0) return { text: "-", cls: "" };
  const v = verifications.every((x) => x.skipped)
    ? VERIFY_STATUS.SKIPPED
    : verifications.every((x) => x.success || x.skipped)
      ? VERIFY_STATUS.SUCCESS
      : VERIFY_STATUS.FAILED;
  return { text: v.icon + " " + v.text, cls: v.class };
}

function detailDurationMs(req) {
  return req.duration_ms || (req.duration ? req.duration / 1e6 : 0) || 0;
}

// detailMainRow 明细表的一行：静态报告与实时模式共用，列顺序与表头一致
function detailMainRow(req, no, toggle) {
  const statusClass = req.skipped ? "status-warning" : req.success ? "status-success" : "status-error";
  const statusText = req.skipped ? "⏭ 跳过" : req.success ? "✓ 成功" : "✗ 失败";
  const verify = verifyCell(req.verifications);
  const url = req.url || req.request_url || "-";
  const ms = detailDurationMs(req);
  const slow = detailSlowLine > 0 && ms >= detailSlowLine ? " is-slow" : "";
  return (
    `<tr class="is-clickable" onclick="${toggle}">` +
    `<td>${escapeHtml(String(no))}</td>` +
    `<td>${req.timestamp ? new Date(req.timestamp).toLocaleTimeString("zh-CN", { hour12: false }) : "-"}</td>` +
    `<td class="cell-api" title="${escapeAttr(req.api_name || "")}">${escapeHtml(req.api_name || "-")}</td>` +
    `<td class="cell-url" title="${escapeAttr(url)}">${escapeHtml(url)}</td>` +
    `<td>${formatHttpMethod(req.method || req.request_method)}</td>` +
    `<td class="cell-ms${slow}">${fmtMs(ms)}</td>` +
    `<td>${req.skipped ? "-" : req.status_code || "-"}</td>` +
    `<td class="${statusClass}">${statusText}</td>` +
    `<td class="${verify.cls}">${verify.text}</td>` +
    `<td>${formatBytes(req.size || 0)}</td>` +
    `<td onclick="event.stopPropagation();"><button type="button" class="detail-btn" onclick="${toggle}">查看详情</button></td>` +
    "</tr>"
  );
}

function renderStaticDetails(details) {
  const tbody = document.getElementById(ELEMENT_IDS.DETAILS_TBODY);
  if (!details || details.length === 0) {
    tbody.innerHTML = detailEmptyRow(emptyDetailsText());
    return;
  }
  const offset = (currentPage - 1) * pageSize;
  tbody.innerHTML = details
    .map((req, index) => {
      const detailsId = "details-" + index;
      return (
        detailMainRow(req, offset + index + 1, `toggleDetails('${detailsId}')`) +
        `<tr id="${detailsId}" class="detail-row" style="display:none;"><td colspan="${DETAIL_COLS}"><div class="detail-content">` +
        generateDetailContent(req) +
        "</div></td></tr>"
      );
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

// prepareDetailFilters 按报告数据填充接口下拉、慢请求阈值与样本说明
function prepareDetailFilters(data) {
  detailSlowLine = Number(data.p95_latency) || 0;
  const slowOpt = document.querySelector('#durationFilter option[value="slow"]');
  if (slowOpt) {
    slowOpt.textContent = detailSlowLine > 0 ? `慢于整体 P95（≥ ${fmtMs(detailSlowLine)}）` : "慢于整体 P95";
    slowOpt.disabled = detailSlowLine <= 0;
  }
  const apiSelect = document.getElementById("detailApiFilter");
  if (apiSelect) {
    const names = [...new Set(allDetailsData.map((d) => d.api_name).filter(Boolean))].sort();
    apiSelect.innerHTML =
      `<option value="">所有接口</option>` + names.map((n) => `<option value="${escapeAttr(n)}">${escapeHtml(n)}</option>`).join("");
    apiSelect.style.display = names.length > 1 ? "" : "none";
  }
  const total = Number(data.total_requests) || 0;
  const hint = document.getElementById("details-hint");
  if (hint && allDetailsData.length > 0 && total > allDetailsData.length) {
    hint.textContent = `报告保留了 ${fmtInt(allDetailsData.length)} 条明细样本（共 ${fmtInt(total)} 次请求），汇总指标按全部请求计算`;
  }
}

// sortDetails 按所选方式排序；默认保持记录顺序
function sortDetails(rows) {
  const mode = (document.getElementById("detailsSort") || {}).value || "";
  if (!mode) return rows;
  const time = (d) => new Date(d.timestamp || 0).getTime() || 0;
  const by = {
    "ms-desc": (a, b) => detailDurationMs(b) - detailDurationMs(a),
    "ms-asc": (a, b) => detailDurationMs(a) - detailDurationMs(b),
    "time-desc": (a, b) => time(b) - time(a),
    "size-desc": (a, b) => (b.size || 0) - (a.size || 0),
  }[mode];
  return by ? [...rows].sort(by) : rows;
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

  const apiFilter = (document.getElementById("detailApiFilter") || {}).value || "";
  if (apiFilter) {
    filteredData = filteredData.filter((d) => d.api_name === apiFilter);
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
      if (durationFilter === "slow") return detailSlowLine > 0 && durationMs >= detailSlowLine;
      return true;
    });
  }

  filteredData = sortDetails(filteredData);

  updateTabCounts();
  currentPage = 1;
  renderPage();
}

function clearFilters() {
  document.getElementById(ELEMENT_IDS.SEARCH_PATH).value = "";
  document.getElementById(ELEMENT_IDS.METHOD_FILTER).value = "";
  document.getElementById(ELEMENT_IDS.STATUS_FILTER).value = "";
  document.getElementById(ELEMENT_IDS.DURATION_FILTER).value = "";
  ["detailApiFilter", "detailsSort"].forEach((id) => {
    const el = document.getElementById(id);
    if (el) el.value = "";
  });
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
    // Tab 计数随 SSE 指标同步，无需等待明细请求返回。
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
    if (waitingForTask()) {
      const tbody = document.getElementById("details-tbody");
      if (tbody) tbody.innerHTML = detailEmptyRow(waitingHint);
      return;
    }

    const requestedTask = detailTaskId;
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
    } else if (isAggregateRealtime) {
      params.append('task_id', requestedTask);
    }
    
    // 构建 API 地址：优先使用 realtime_url（分布式模式），否则使用相对路径（单机模式）
    const apiUrl = realtimeUrl 
      ? `${realtimeUrl}/api/details?${params.toString()}`
      : `/api/details?${params.toString()}`;
    
    fetch(apiUrl)
      .then((res) => res.json())
      .then((data) => {
        if (requestedTask !== detailTaskId) return; // 忽略上一个任务的迟到响应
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
      tbody.innerHTML = detailEmptyRow("暂无数据");
      return;
    }

    const rows = new Array(details.length * 2);
    details.forEach((detail, idx) => {
      rows[idx * 2] = detailMainRow(detail, detail.id, `toggleRealtimeDetail(${idx})`);
      rows[idx * 2 + 1] =
        `<tr id="realtime-detail-${idx}" class="detail-row"><td colspan="${DETAIL_COLS}"><div class="detail-content">明细内容...</div></td></tr>`;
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
      const frameTask = data.task_id || "";
      if (followTask && detailTaskId !== frameTask) {
        detailTaskId = frameTask;
        currentPage = 1;
        allDetailsData = [];
        openDetails.clear();
        window.__lastDetailsSignature = null;
        window.realtimeStats = {};
        renderRealtimeDetails([]);
        if (!detailTaskId) loadDetails();
        force = true;
      }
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
        const detailsInterval = isAggregateRealtime ? 5000 : 2000;
        if (!waitingForTask() && currentPage === 1 && (force || now - lastDetailsAt >= detailsInterval)) {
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
      if (!followTask && (data.is_completed || data.is_stopped) && !closeTimer) {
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
    connectSSE();
    syncInitialTab();
    loadDetails();
    updateTabCounts();
  });
} else {
  // 静态模式初始化
  document.addEventListener("DOMContentLoaded", function () {
    updateTabCounts();
    autoLoadJSON();
  });
}
