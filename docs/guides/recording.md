# 流量录制

在浏览器里正常操作一遍被测系统，把命中的接口原样抓下来，直接生成 HAR 或压测配置适合「接口太多、文档不全、只能靠点页面梳理请求」的场景

## 链路组成

```mermaid
flowchart LR
    B[浏览器] -->|HTTP/HTTPS 代理 127.0.0.1:8899| R[Master 录制代理]
    R -->|解密并转发| S[被测系统]
    R -->|命中接口写入内存| E[录制条目]
    E --> O[生成 HAR / 压测配置]
```

Master 启动时通过 `-record-port`（默认 `8899`）拉起代理，HTTPS 由本地 CA 做中间人解密；图片、脚本、字体、CSS 等静态资源只转发不记录

## 前置条件

1. Master 的录制代理可用：`GET /api/v1/record/status` 返回 `status.available: true`
2. 浏览器能访问 Master 主机：Docker 部署时 `8899` 必须已映射到宿主机
3. 浏览器信任录制代理的根证书（首次使用装一次，CA 更换后需重装）

## 使用步骤

### 1. 确认代理可用

```bash
curl -s http://127.0.0.1:8080/api/v1/record/status
# {"status":{"available":true,"enabled":false,"addr":"[::]:8899","entries":0,...}}
```

`status.addr` 是服务端监听地址，**浏览器里要填 `127.0.0.1:8899`**，不要直接粘贴 `[::]:8899`

Docker 部署需要保证端口映射存在：

```yaml
ports:
  - "8080:8080"
  - "9090:9090"
  - "8899:8899"   # 录制代理
```

容器内还必须监听 `0.0.0.0`，否则宿主机映射进来的连接会被拒：旧镜像不识别 `GO_STRESS_RECORD_BIND` 时，用命令行参数兜底

```yaml
command: ["-record-bind", "0.0.0.0"]
```

### 2. 安装并信任根证书

在控制台「流量录制」页点「下载证书」，或直接下载：

```bash
curl -o go-stress-record-ca.pem http://127.0.0.1:8080/api/v1/record/ca
```

macOS 安装到系统钥匙串：

```bash
sudo security add-trusted-cert -d -r trustRoot \
  -k /Library/Keychains/System.keychain \
  go-stress-record-ca.pem
```

Windows：双击 `.pem` 导入「受信任的根证书颁发机构」
Linux：把证书放进 `/usr/local/share/ca-certificates/` 后执行 `update-ca-certificates`；Firefox 还需在浏览器证书库里单独导入

查看当前生效的 CA 指纹，确认装的是最新那份：

```bash
curl -s http://127.0.0.1:8080/api/v1/record/ca | openssl x509 -noout -fingerprint -sha256
security find-certificate -a -c "go-stress" -Z /Library/Keychains/System.keychain | grep SHA-256
```

### 3. 给浏览器配置代理

**不要给 Docker 部署的 go-stress 设置 macOS 系统代理** Docker Desktop 会跟随系统代理，容器出站流量也会被交给该代理，录制代理自己的上游请求会回环到自己，HTTPS 全部报 `x509: certificate signed by unknown authority`

推荐把代理只配在浏览器里：

**Chrome（独立实例，不影响日常浏览器）**

```bash
open -na "Google Chrome" --args \
  --user-data-dir="$HOME/.go-stress/chrome-record" \
  --proxy-server="http://127.0.0.1:8899"
```

独立用户目录没有原登录态，首次需要在被测系统里重新登录

**Chrome（日常实例 + SwitchyOmega）**：新建 `go-stress` 情景模式，代理填 `127.0.0.1:8899`，录制时切过去

**Firefox**：设置 → 网络设置 → 手动配置代理，HTTP/HTTPS 都填 `127.0.0.1:8899`Firefox 使用自己的代理配置，不受系统代理影响

如果之前已经打开过系统代理，先关掉：

```bash
networksetup -setwebproxystate "Ethernet" off
networksetup -setsecurewebproxystate "Ethernet" off
```

### 4. 开始录制

1. 控制台点「开始录制」
2. 在浏览器里完整操作一遍被测流程（登录、查询、提交都算）
3. 回到控制台确认条目数在增长，点「停止录制」
4. 点「生成压测配置」，进入导入向导

## 验证链路

不依赖浏览器，先用命令行确认代理与上游都正常：

```bash
# 期望返回 200/403 等真实状态码；返回 502 说明代理上游有问题
curl -x http://127.0.0.1:8899 -o /dev/null -w "%{http_code}\n" https://api.github.com/zen

# 录制状态里的 status.entries 应随之增加
curl -s http://127.0.0.1:8080/api/v1/record/status
```

## 常见问题

| 现象 | 原因 | 处理 |
|---|---|---|
| 开关已开，`status.entries` 一直 0 | 浏览器没走代理 | 用上面的浏览器级代理方式；`scutil --proxy` 查看系统代理是否生效 |
| 经代理访问 HTTPS 返回 502 `x509: certificate signed by unknown authority` | macOS 系统代理指向了录制代理，Docker Desktop 跟随系统代理，容器出站回环到录制代理自身 | 关闭系统代理，只给浏览器配代理；必要时重启 Docker Desktop 让其代理配置复位 |
| 代理正常但目标站点打不开，提示证书错误 | CA 没装或装的不是当前 CA | 重新下载并信任；对比 `sha256` 指纹 |
| 录制不到 localhost / 127.0.0.1 的站点 | Chrome 对回环地址有隐式代理绕过 | 换局域网 IP 或域名访问；确实要录回环时加 `--proxy-bypass-list="<-loopback>"` |
| 页面能打开，但列表里没有 HTML/JS/图片 | 静态资源按设计过滤 | 属于预期，只记录接口类响应 |
| 状态接口 `status.available: false` | 端口被占用、未映射，或容器内 CA 目录不可写 | 查看 Master 日志；Docker 下确认 `/var/lib/go-stress/record-ca` 属主为运行用户 |
| 宿主机 8899 连不上 | 端口映射缺失，或容器内只监听了 `127.0.0.1` | 确认映射存在，并用 `-record-bind 0.0.0.0` 启动 |
| HTTPS 录制后回放失败 | 客户端不信任录制 CA | 压测机同样安装该 CA，或在配置里允许跳过证书校验 |

## 安全注意

1. 录制代理会解密 HTTPS，默认只监听 `127.0.0.1`；改成 `0.0.0.0` 前确认网络隔离
2. CA 私钥存放在 CA 目录（默认 `~/.go-stress/record-ca/`，Docker 下为卷内目录），权限 `0600`，不要外传
3. 录制内容可能包含 Cookie、Token 等敏感信息，导出 HAR 后按需脱敏
4. 只在自己有权限的系统上做中间人录制

## 相关参数

| 参数 / 环境变量 | 默认值 | 说明 |
|---|---|---|
| `-record-port` / `GO_STRESS_RECORD_PORT` | `8899` | 录制代理端口，`0` 关闭 |
| `-record-bind` / `GO_STRESS_RECORD_BIND` | `127.0.0.1` | 监听地址；容器内需为 `0.0.0.0` |
| `GO_STRESS_RECORD_CA_DIR` | `~/.go-stress/record-ca` | CA 证书与私钥目录 |

完整接口与命令行参数见 [命令行参考](cli.md)
