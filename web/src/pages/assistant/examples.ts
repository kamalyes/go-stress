/** 开局示例：点一下就知道这个会话能干什么 */
export const EXAMPLES: Array<{ title: string; hint: string; prompt: string }> = [
  {
    title: '压一下 GET 接口',
    hint: '写用例 → 小流量试跑 → 放大',
    prompt:
      '用 https://httpbin.org/get 写一个最小用例：50 并发跑 10 秒，带 p95<800ms 的达标线先用 concurrency=1 试跑确认，再放大并给我结论',
  },
  {
    title: '把 curl 变成用例',
    hint: '解析 → 校验 → 试跑',
    prompt:
      '把这条 curl 转成 go-stress 用例并试跑，跑完告诉我成功率与耗时：curl -X POST https://httpbin.org/post -H "Content-Type: application/json" -d \'{"a":1}\'',
  },
  {
    title: '分析最近一次压测',
    hint: '读 runs/ 产物做归因',
    prompt: '分析最近一次压测报告：失败集中在哪、最慢接口是哪个、达标线过没过、下一步该怎么调',
  },
  {
    title: '登录后下单的依赖链',
    hint: '提取器 + 变量传参',
    prompt:
      '帮我写一个「登录 → 下单」的依赖链用例：登录返回 token，下单时用 {{.login.token}} 带上；写完校验并小流量试跑',
  },
]
