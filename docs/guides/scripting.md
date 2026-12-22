# 脚本钩子（Lua / JS / Go / Python 插件）

静态变量替换能拼出 `{{uuid}}`、`{{now}}` 这类值，但拼不出**依赖本次请求内容**的值：签名必须覆盖实际的 URL、请求体与时间戳，换一个请求体签名就得换

`script` 就是补这一块的：在请求发出前、响应回来后各跑一段脚本，直接读写请求与变量表核心只定义引擎接口，语言实现按需注册，Python 这类需要宿主运行时的语言走**外部进程插件**，因此默认构建始终是 `CGO_ENABLED=0` 的静态二进制

| 能力 | 静态变量 / 处理器 | 脚本钩子 |
|:-----|:------------------|:---------|
| 取随机值、时间戳 | ✅ | ✅ |
| 基于**最终请求体**算 HMAC / 签名 | ❌ | ✅ |
| 按响应内容改写变量 | ❌ | ✅ |
| 查库/写缓存 | 处理器 | ❌（脚本不碰外部连接） |

## 选哪个引擎

| `engine` | 实现 | 纯 Go / CGO=0 | 死循环可强制中断 | 适合 |
|:--|:--|:--:|:--:|:--|
| `lua`（默认） | gopher-lua | ✅ | ✅ | 签名、编码、轻量钩子；每请求开销最低 |
| `js` | goja（k6 同款引擎） | ✅ | ✅ | 已熟悉 JS、需要 JSON 原生操作 |
| `go` | yaegi 解释执行 | ✅ | ✅ 检查点 + 禁用阻塞原语 | 团队只会 Go，或要复用 Go 表达式 |
| `exec` | 外部进程 + JSON 行协议 | ✅（进程外） | ✅ 杀进程 | Python / Ruby / Node 等任意语言 |

> 四个引擎的 `vars` / `req` / `resp` 语义完全一致，换语言不用改编排逻辑

## 配置

```yaml
variables:
  app_secret: "demo-secret"        # 密钥走变量，脚本里用 vars.app_secret 读

script:
  engine: lua                      # lua | js | go | exec
  timeout: 50ms                    # 单个钩子执行上限，默认 100ms
  request: |                       # 请求钩子
    req.headers["X-Timestamp"] = tostring(timestamp())
    local payload = req.method .. "\n" .. req.url .. "\n" .. req.body
    req.headers["X-Sign"] = hmacSHA256(vars.app_secret, payload)
  response: |                      # 响应钩子
    vars.last_status = tostring(resp.status)
```

两级作用域，**按字段覆盖**：

- 写在顶层：对所有 API 生效
- 写在 `apis[i].script` 下：只对该 API 生效；没写的字段继续用顶层（例如顶层统一写 `response`，某个 API 只换 `request`）
- 例外：API 显式写了不同的 `engine`，两层的源码属于不同语言，此时**不再回退**到顶层脚本（没写钩子就不执行），避免把 Lua 当 JS 跑

## 执行时机

```text
变量替换 → [request 钩子] → 注入 traceparent → 限流等待 → 发出请求
      → 提取器 → [response 钩子] → 断言校验 → 后置处理器 → 记录结果
```

- **request 钩子**看到的是替换完成后的真实 `method/url/headers/body`，因此签名能盖住真正发出去的内容；脚本改写这几个字段会直接作用在本次请求上
- **response 钩子**在提取器之后执行：提取出来的变量已经在变量表里，脚本可以据此再算派生值（拼接 token、换算状态），后续 API 与断言都能用到

## 通用上下文

| 名称 | 请求钩子 | 响应钩子 | 说明 |
|:-----|:--------:|:--------:|:-----|
| `vars` | 读写 | 读写 | 变量表（静态变量、CSV、提取变量都在里面）；删除用 `nil` / `undefined` / `del` |
| `req.method` / `req.url` / `req.headers` / `req.body` | 读写 | 只读 | 本次请求 |
| `resp.status` / `resp.headers` / `resp.body` / `resp.duration_ms` | — | 只读 | 本次响应 |

变量值统一按字符串读写：数字要转成字符串后再拼进请求体

## 后台保活（on_tick）

有些变量不是「按请求算出来的」，而是「过一段时间就会失效」——最典型的是访问令牌
把这段逻辑放在请求钩子里，等于每条请求都要先登录一次；写成 `on_tick`，它由独立的后台
协程按间隔执行，压测全程只有一个实例：

```yaml
variables:
  base_url: "http://127.0.0.1:8080"

script:
  engine: lua
  timeout: 3s                     # 保活脚本要发真实请求，别沿用签名的 50ms
  tick: 30s                       # 每 30s 执行一次 on_tick；首轮在压测开始前同步执行
  on_tick: |
    local status, body, err = http("POST", vars.base_url .. "/api/login",
      {["Content-Type"] = "application/json"}, '{"user":"loadtest"}')
    if err ~= nil then error(err) end
    if status ~= 200 then error("登录失败: " .. tostring(status)) end
    vars["session.token"] = jsonPath(body, "$.access_token")
```

- **全局一份**：`-c 1000` 也只有一次登录，写回的值进跨 Worker 共享变量表，所有请求都能用 `{{.session.token}}`
- **首轮同步**：压测开跑前就会先执行一次，因此开头不会出现一片 401
- **失败退避**：连续失败按 2 的幂退避（最多 8 个间隔），恢复后立刻回到正常间隔
- **只认顶层**：写在 `apis[i].script` 下会在加载阶段报错，不会被静默忽略
- **可引用文件**：`on_tick_file` 与 `file` 规则一致，按配置文件所在目录读取脚本体
- **不计入压测结论**：`report.script_ticks` / `report.script_tick_failures` 单独记执行与失败次数

保活脚本里可用的网络能力只有一个 `http`：

| 引擎 | 写法 | 返回值 |
|:-----|:-----|:-------|
| Lua | `local status, body, err = http(method, url, headers, body)` | 三值返回，成功时 `err` 为 `nil` |
| JavaScript | `const r = http(method, url, headers, body)` | `{status, body, error}`，`error` 为空串表示成功 |
| Go | `status, body, err := c.HTTP(method, url, headers, body)` | 与 `net/http` 语义一致 |
| exec（Python 等） | 直接用本语言的 HTTP 库（如 `urllib.request`） | 由 runner 自己处理 |

只放行 `http` / `https`，超时与钩子同寿（到点即断），响应体最多读 4MB
`4xx` / `5xx` **不算调用失败**：状态码原样返回，由脚本自己决定是重试还是报错

各引擎的保活入口写法与 `request` / `response` 一致：Lua / JS / exec 直接写要执行的脚本体，
Go 则实现 `func Tick(c *rt.GoContext) error`（没实现时任务会自行停止并告警一次）

## 各引擎写法

### Lua

```lua
-- 请求钩子
local ts = tostring(timestamp())
req.headers["X-Timestamp"] = ts
req.headers["X-Nonce"] = uuid()
req.headers["X-Sign"] = hmacSHA256(vars.app_secret, req.method .. "\n" .. req.url .. "\n" .. req.body .. "\n" .. ts)
vars.last_ts = ts
```

标准库只开放 `base`、`table`、`string`、`math`：`os`、`io`、`require`、`dofile`、`loadfile` 一律不可用

### JavaScript

```js
// 请求钩子
const ts = String(timestamp());
req.headers["X-Timestamp"] = ts;
req.headers["X-Sign"] = hmacSHA256(vars.app_secret, req.method + "\n" + req.url + "\n" + req.body + "\n" + ts);
vars.last_ts = ts;
```

goja 沙箱里没有 `require`/`fs`/`os`；源码在编译期会包一层函数，`let`/`const` 可以放心用

超时由定时器统一触发 `Interrupt`，报「脚本执行超时」；只有上游取消才报「脚本执行被取消」
`Interrupt` 只在 JS 指令边界生效，脚本阻塞在 `http()`、`sleep()` 这类 Go 函数里时不会立刻中断，
引擎会在调用返回后补判上下文终态，仍以超时失败收尾，不会静默成功

### Go

Go 脚本是一个完整的 Go 文件，`package` 名任意，按需实现两个导出函数：

```go
package script

import (
    "fmt"

    rt "github.com/kamalyes/go-stress/pkg/scripting"
)

func Request(c *rt.GoContext) error {
    sign := rt.HMACSHA256(c.Get("app_secret"),
        c.Req.Method+"\n"+c.Req.URL+"\n"+c.Req.Body)
    c.SetHeader("X-Sign", sign)
    c.Set("last_ts", fmt.Sprint(rt.Timestamp()))
    return nil
}

func Response(c *rt.GoContext) error {
    c.Set("code", fmt.Sprint(c.Resp.StatusCode))
    return nil
}
```

- 变量用 `c.Get` / `c.Set` / `c.Del`；请求头用 `c.SetHeader`（`Headers` 为 nil 时自动建表）
- 可 import 白名单标准库（`fmt`、`strings`、`strconv`、`bytes`、`sort`、`errors`、`time`、`math`、`encoding/*`、`crypto/*`、`net/url`），`os`/`exec`/`net`/`io` 不可用
- 没有实现的阶段函数表示该阶段不执行

> **中断机制**：yaegi 本身无法从外部打断解释执行，因此引擎在编译脚本时会做两件事，一是**拒绝阻塞原语**（`time.Sleep`、`time.After` / `Tick`、通道、`select`、`go` 语句），二是向每个函数入口与循环体注入 `rt.CheckAbort(key)` 检查点，超时/取消时只置位中断信号，脚本在下一次经过检查点时执行 `runtime.Goexit` 退出，`recover()` 拦不住也吞不掉，协程随之回收（不再出现「无限循环把 Worker 烧死」），代价是每次循环多读一次原子信号，签名类脚本可忽略
>
> 因为阻塞原语在启动阶段就被拒绝，Go 脚本不会出现「卡住又打不断」的情况，需要等待请用 `think_time`，需要外部依赖请用前后置处理器，完整设计与取舍见 **[Go 中断机制修复方案](../architecture/scripting-go-abort.md)**
>
> 超时后该脚本的解释器会被丢弃，下一次执行重新求值，脚本持续超时会反复付这笔解释成本，应该优先修脚本而不是调大 `timeout`

### Python / 其他语言（`engine: exec`）

核心不嵌入 CPython（那会引入 cgo、破坏静态构建与交叉编译），而是把脚本交给外部进程执行，同一份协议任何语言都能实现：

```yaml
script:
  engine: exec
  timeout: 200ms
  exec:
    command: ["python3", "pkg/scripting/execscript/python/runner.py"]
    env:
      APP_SECRET: "${APP_SECRET}"
  request: |
    ts = str(timestamp())
    req["headers"]["X-Timestamp"] = ts
    req["headers"]["X-Sign"] = hmacSHA256(vars["app_secret"], req["method"] + "\n" + req["url"] + "\n" + req["body"] + "\n" + ts)
    vars["last_ts"] = ts
  response: |
    vars["code"] = str(resp["status"])
```

仓库自带 `pkg/scripting/execscript/python/runner.py`（仅用标准库），直接可用；也可以换成自己实现的 runner

协议（stdin/stdout 每行一个 JSON）：

```json
// go-stress → runner
{"phase":"request","source":"...","vars":{},"req":{"method":"GET","url":"http://x","headers":{},"body":""},"resp":null}
// runner → go-stress
{"vars":{},"req":{"method":"GET","url":"http://x","headers":{},"body":""},"logs":[],"error":""}
```

- `req` 省略/null 表示不改请求；`error` 非空表示本条钩子失败
- Python runner 提供与模板同名的 79 个函数，以及 `log` / `hmacSHA256` / `jsonPath`，并允许脚本 import 标准库
- 每个并发（Worker）各起一个 runner 进程，懒启动、Worker 结束关闭；`-c` 很大时注意进程数，必要时用 `-c` 控制或改用内置引擎

## 内置函数：与模板函数完全对齐

脚本里可用的函数与 [变量函数](variables.md) 的 79 个模板函数**同名同集合**（模板里的 `var` 除外，脚本直接读 `vars` 表），不另设别名：

| 分类 | 函数 |
|:--|:--|
| 时间/序列 | `now` `unix` `unixTime` `unixNano` `timestamp` `date` `dateAdd` `dateFormat` `seq` |
| 随机 | `randomInt` `randomFloat` `randomString` `randomAlpha` `randomNumber` `randomUUID` `uuid` `randomBool` `randomEmail` `randomPhone` `randomIP` `randomMAC` `randomName` `randomCity` `randomCountry` `randomColor` `randomHexColor` `randomDate` `randomTime` `randomDateTime` `randomPrice` `randomIDCard` `randomUserAgent` |
| 字符串 | `upper` `lower` `title` `trim` `trimPrefix` `trimSuffix` `substr` `replace` `split` `join` `contains` `hasPrefix` `hasSuffix` `repeat` `reverse` |
| 哈希/编码 | `md5` `sha1` `sha256` `base64` `base64Decode` `urlEncode` `urlDecode` `hexEncode` `hexDecode` `hmacSHA256Base64` `rsaOAEPEncrypt` |
| 数学 | `add` `sub` `mul` `div` `mod` `max` `min` `abs` `pow` `sqrt` `ceil` `floor` `round` |
| 环境/条件 | `env` `hostname` `localIP` `ternary` `default` `toString` `toInt` `toFloat` |

脚本专用补充：`log` / `print`（写日志）、`hmacSHA256(key, data)`、`jsonPath(body, path)`（模板侧不注册，Go 模板自带 `print`）

命名规则：

- Lua / JS / exec：函数名与模板完全一致，如 `randomInt(1, 100)`、`dateFormat(now(), "2006-01-02")`
- Go：导出名遵循 Go 规范，`randomInt` → `rt.RandomInt`、`md5` → `rt.MD5`、`localIP` → `rt.LocalIP`，映射见 `pkg/scripting/golang/goexport.go`
- 时间参数：Lua / JS / exec 用 `now()` 返回的 RFC3339 字符串；Go 直接传 `time.Time`
- 模板以后新增函数，四个引擎自动获得同名能力，不需要改脚本引擎代码

## 失败如何计入报告

| 钩子 | 失败表现 |
|:-----|:---------|
| `request` | 请求**不会发出**，按一条失败记录计入报告（与前置处理器 `on_error: stop` 同一口径） |
| `response` | 该请求记为失败，原因带脚本错误；`resp` 与已提取变量仍会入库 |

脚本里抛错、访问空值、调用不存在的函数都会变成失败原因，钩子被 `timeout` 打断同样如此，死循环与无限递归会被 Go 引擎的检查点中断，阻塞原语（`time.Sleep`、通道、`select`、`go`）在启动阶段即被拒绝，Lua/JS/Go 的语法错误在**启动时**就会报出（带 `script.request` / `apis[i].script.request` 作用域），`exec` 引擎的语法只有外部运行时知道，错误在首次执行时回传

## 性能与分布式

- 内置引擎的脚本只在启动时编译一次；每个并发（Worker）各持一份运行态，请求之间不重复编译
- 钩子跑在请求热路径上，`timeout` 默认 `100ms`，正常签名只有微秒级；不要在里面写长循环
- 脚本是**内联在配置里**的：分布式压测时配置随任务下发到各 Slave，不依赖本地文件；`exec` 引擎的 runner 需要在 Slave 上存在（随镜像分发）
- 脚本沙箱不提供数据库/缓存访问；需要取数/写数请配合[前后置处理器](config.md#前后置处理器与数据源)

## 完整示例

可直接对仓库自带的测试服务跑（Lua / JS 示例开箱可用）：

```bash
go run ./internal/testutil/testserver     # 另开一个终端，监听 :3000
go run ./cmd/go-stress -config internal/testutil/testserver/examples/lua-sign.yaml
go run ./cmd/go-stress -config internal/testutil/testserver/examples/js-sign.yaml
```

Go 与 Python 示例同样位于 `internal/testutil/testserver/examples/{go,python}-sign.yaml`，使用前需把其中的 import / runner 路径改成上文当前路径 `pkg/scripting/...`

## 相关文档

- [脚本引擎实现](../../pkg/scripting/README.md)：接口契约、四个引擎内部实现、中断机制、扩展新语言
- [变量函数](variables.md)：模板函数清单（脚本共用同一套）
- [配置文件](config.md#前后置处理器与数据源)：SQL / Redis / Kafka 处理器
- [负载形态](load-profile.md)：定速、思考时间、CSV 数据驱动
