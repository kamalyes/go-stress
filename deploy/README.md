# 部署快捷方式

面向两种场景：本机起一套用于自测，以及让其他机器贡献压测能力（跨机 Slave）

## 1. 本机起一套（Master + N 个 Slave）

不用克隆仓库，一条 curl 取到 compose 文件就能跑镜像是公开的 `ghcr.io/kamalyes/go-stress:latest`，拉取无需登录：

```bash
# 1. 取 compose 文件
curl -fsSL https://raw.githubusercontent.com/kamalyes/go-stress/master/deploy/docker-compose.yml -o docker-compose.yml

# 2. 起 Master + 8 个 Slave
docker compose up -d --scale slave=8

# 指定不可变版本：compose 从 stdin 读，镜像版本用环境变量注入
curl -fsSL https://raw.githubusercontent.com/kamalyes/go-stress/master/deploy/docker-compose.yml \
  | GO_STRESS_IMAGE=ghcr.io/kamalyes/go-stress:sha-<短哈希> docker compose -f - up -d --scale slave=4

# 停止（项目名由 compose 里的 name: go-stress 决定，-f - 同样能停）
curl -fsSL https://raw.githubusercontent.com/kamalyes/go-stress/master/deploy/docker-compose.yml \
  | docker compose -f - down
```

控制台：<http://localhost:8080/distributed/>

镜像支持 `linux/amd64` 与 `linux/arm64`，Apple Silicon 与本机 x86 都能直接拉，不需要 `--platform`

只有改了代码要自测时，才需要仓库里的构建脚本：

```bash
docker build -f deploy/Dockerfile -t ghcr.io/kamalyes/go-stress:local .
GO_STRESS_IMAGE=ghcr.io/kamalyes/go-stress:local docker compose up -d --scale slave=8
```

构建不依赖额外的 Dockerfile 前端镜像（BuildKit 内置前端已支持缓存挂载），前提是本机能拉到 `node:22-alpine` 与 `golang:1.27-alpine`；纯离线环境请先预拉这两个基础镜像再构建。

Slave 数量按本机 CPU 来：`sysctl -n hw.ncpu`（macOS）或 `nproc`（Linux）每个容器默认最多同时跑 5 个任务（`GO_STRESS_MAX_CONCURRENCY`），任务内部的并发由任务配置决定

## 镜像标签与版本号

每次构建（`.github/workflows/docker.yml`）会产出以下标签：

| 标签 | 何时生成 | 特性 |
|---|---|---|
| `latest` | 仅默认分支 | 跟随 master 最新，**会被下次构建覆盖，无法回滚** |
| `sha-<短哈希>` | 每次构建 | 不可变，测试环境与回滚都用它 |
| `<版本号>` / `<主>.<次>` | 推送 `v*.*.*` tag | 正式发版 |

镜像内注入的版本号（写进报告 manifest 的 `BinaryVersion`）随触发方式变化：分支推送得到 `master-<短哈希>`，能直接对上 commit；tag 推送得到 tag 名本身（如 `v1.1.0`）本地 `docker build` 未传 `VERSION` 时为 `devel`

测试环境请钉不可变标签：

```bash
# compose：版本号直接注入，不需要改文件；换 sha 会触发容器重建
curl -fsSL https://raw.githubusercontent.com/kamalyes/go-stress/master/deploy/docker-compose.yml \
  | GO_STRESS_IMAGE=ghcr.io/kamalyes/go-stress:sha-<短哈希> docker compose -f - up -d --scale slave=4

# helm：必须同时改拉取策略，否则节点不会重新拉镜像
helm upgrade --install stress ./deploy/helm \
  --set image.tag=sha-<短哈希> --set image.pullPolicy=Always
```

> 用 `latest` 有两个坑：一是 Helm 默认 `pullPolicy: IfNotPresent`，节点已有同名镜像就不会重拉，`helm upgrade` 之后跑的还是旧版本；二是 `latest` 被覆盖后回不到上一版compose 同理，用 `latest` 时要显式 `docker compose up -d --pull always` 或先 `docker compose pull`

## 2. 让其他机器加入（接入方自己启动 Slave）

正常流程是：**接入方在自己机器上启动一个 Slave，Master 自动注册并纳入调度**，你不需要登录接入方机器节点出现在控制台「节点」页后，创建任务时就会按在线节点均分

前置条件：

- 接入方机器能访问 Master 的 `9090`（gRPC）和 `8080`（控制台）
- Master 能反向访问接入方机器的注册端口（二进制默认 `9090`；Docker 映射端口默认 `19090`）
- 使用 SQL / Redis / Kafka 连接型任务时，双方 `GO_STRESS_CONN_KEY` 一致

### 方式 A：二进制（最轻，不需要 Docker）

```bash
# 接入方机器上执行
curl -fsSL https://raw.githubusercontent.com/kamalyes/go-stress/master/install.sh | sh

# 192.168.1.10 换成 Master 内网 IP，192.168.1.20 换成接入方本机内网 IP
go-stress -mode slave -master 192.168.1.10:9090 -slave-ip 192.168.1.20
```

需要放行本机 `9090/tcp`（或给 `-grpc-port` 换一个端口，Master 会按注册端口回连）

#### 方式 A+：批量上 20 台（SSH 二进制）

一次性给整批机器装 Slave，适合机房 20 台同网段机器前提是本机能免密 SSH 到目标机（`BatchMode=yes` 下可直接登录），目标机放行 `9090/tcp`

```bash
# 1. 目标机清单：一行一台；NET 换成你的实际网段，别照抄示例
NET=192.168.3
for i in $(seq 21 40); do echo "root@$NET.$i"; done > hosts.txt

# 先确认本机能免密登录其中一台，失败就先配 ssh key / ssh-copy-id
ssh -o BatchMode=yes root@$NET.21 true

# 2. 一条命令并行部署：装到 ~/.local/bin（不需要 sudo）、重启旧进程、自检
bash deploy/join-slaves.sh -m 192.168.3.105:9090 hosts.txt
```

输出会按 `[user@host]` 前缀分行，单台失败只影响它自己，并打印该机日志末尾重复执行等于重启；默认并发 8 台，用 `-P` 调整：

```bash
# 20 台一次铺完；SSH 非 22 端口或需要指定私钥时
bash deploy/join-slaves.sh -m 192.168.3.105:9090 -P 20 -p 2222 -i ~/.ssh/id_ed25519 hosts.txt

# 目标机 gRPC 9090 被占用时换端口，Master 会按注册端口回连
bash deploy/join-slaves.sh -m 192.168.3.105:9090 -g 19090 hosts.txt
```

不要把上面的部署逻辑直接粘进 zsh 当函数跑：zsh 不支持 bash 的 `export -f`，`xargs bash -c` 里会报 `deploy_one: command not found`；脚本方式没有这个问题

目标机多网卡、自动探测的 IP 不对时，用 `-s` 指定所有机器统一的注册 IP；每台 IP 不同就别用 `-s`，改用下面的单机方式逐台指定 `-slave-ip`

验证 20 台都注册上来（Master 面板「节点」页也会同步出现）：

```bash
MASTER_HTTP=http://192.168.3.105:8080
for i in $(seq 1 30); do
  total=$(curl -s "$MASTER_HTTP/api/v1/slaves" | jq '.total')
  echo "已注册 ${total} 台"
  [ "${total:-0}" -ge 20 ] && break
  sleep 2
done
```

整批停止：

```bash
xargs -P 8 -I{} ssh -o BatchMode=yes {} "pkill -f 'go-stress -mode slave'" < hosts.txt
```

用 SQL / Redis / Kafka 这类连接型任务时，批量启动前先导出与 Master 一致的密钥，脚本会自动带到远端：

```bash
GO_STRESS_CONN_KEY='和 Master 相同的值' bash deploy/join-slaves.sh -m 192.168.3.105:9090 hosts.txt
```

#### 方式 A++：一台机器跑多个 Slave（不用 SSH）

没有 20 台机器、又想看多节点调度效果时，同机起 N 个 Slave 实例即可每个实例有自己的 `-slave-id` 与 `-grpc-port`，Master 会当成 N 个节点：

```bash
# 10 个实例：gRPC 端口 9090~9099，ID 为 slave-default-<hostname>-1..10
bash deploy/local-slaves.sh -m 192.168.3.105:9090 -n 10
```

启动结束会打印并落盘一份清单，20 个实例也能直接 `cat`：

```text
SLAVE ID                                       PORT     PID      STATUS
slave-default-macmini-1                        9090     74132    RUN
slave-default-macmini-2                        9091     74134    RUN
……
完成：10 个运行中，0 个失败
清单：~/.go-stress/local-slaves/slaves.list
```

```bash
bash deploy/local-slaves.sh status            # 按清单查看运行状态
bash deploy/local-slaves.sh stop              # 全部停止：SIGTERM 会先从 Master 注销
bash deploy/local-slaves.sh stop -d /tmp/x    # 指定过 -d 启动时，停止也要带同一个目录
```

注意：

- 同机实例共享 CPU / 内存；单实例默认最多 5 个任务（`GO_STRESS_MAX_CONCURRENCY` 可调），总并发约为 N × 5，别把本机打满
- 和 Master 同机时起始端口避开 Master 的 9090：`-g 19090`
- 二进制不在 PATH 时用 `-b /path/to/go-stress`；先 `bash deploy/local-slaves.sh -h` 看全部参数

### 方式 B：Docker 一行命令

```bash
docker run -d --name go-stress-slave --restart unless-stopped \
  -p 19090:9090 \
  -e GO_STRESS_MODE=slave \
  -e GO_STRESS_MASTER_ADDR=192.168.1.10:9090 \
  -e GO_STRESS_SLAVE_IP=192.168.1.20 \
  -e GO_STRESS_SLAVE_ADVERTISE_PORT=19090 \
  ghcr.io/kamalyes/go-stress:latest
```

`SLAVE_IP` 必须是宿主机内网 IP（容器里自动探测到的是容器 IP），`SLAVE_ADVERTISE_PORT` 是宿主机映射端口Apple Silicon 拉不到 arm64 镜像时加 `--platform linux/amd64`

### 方式 C：脚本（自动探测本机 IP）

```bash
# 192.168.1.10 换成你 Master 的内网 IP（macOS: ipconfig getifaddr en0 / Linux: hostname -I）
curl -fsSL https://raw.githubusercontent.com/kamalyes/go-stress/master/deploy/join-slave.sh \
  | MASTER_ADDR=192.168.1.10:9090 sh
```

### 方式 D：compose

```bash
cp deploy/join-slave.env.example deploy/join-slave.env
vi deploy/join-slave.env
docker compose --env-file deploy/join-slave.env -f deploy/join-slave.compose.yml up -d
```

验证：

```bash
curl -s http://<Master-IP>:8080/api/v1/slaves | jq '.total'
docker logs -f go-stress-slave
```

控制台「节点」页出现新节点即接入成功

### 可选：你通过 SSH 帮他部署

只在批量或临时机器上使用，日常不需要（接入方自己启动更简单）：

```bash
./deploy/join-slave-remote.sh alice@192.168.1.20

# 目标机器需要 sudo、或 SSH 非默认端口
DOCKER_BIN="sudo docker" SSH_OPTS="-p 2222" ./deploy/join-slave-remote.sh alice@192.168.1.20

# Apple Silicon 拉不到 arm64 镜像时
PLATFORM=linux/amd64 ./deploy/join-slave-remote.sh alice@mac-mini.local
```

macOS 作为目标机：需要 Docker Desktop 已启动，并在「系统设置 → 通用 → 共享」开启「远程登录」；首次映射端口时允许防火墙放行

## 3. 为什么 Slave 起了却没被用满

Master 按 `任务并发 / workers-per-slave`（默认 `100`）计算要选几个 Slave：

- 并发 `100` → 只用 1 个 Slave
- 并发 `1000` → 用 10 个（前提是有 10 个在线）

想让多个节点参与同一个任务：提高任务并发，或启动 Master 时减小 `-workers-per-slave`

## 4. 常见问题

- `MASTER_ADDR` 不能写 `127.0.0.1`：那是接入方机器自己；必须写 Master 的内网 IP
- 容器自动探测到的是容器 IP，跨机必须用 `GO_STRESS_SLAVE_IP` 指定宿主机内网 IP
- 宿主机映射端口不是 `9090` 时，必须同时设置 `GO_STRESS_SLAVE_ADVERTISE_PORT`（脚本与 compose 已处理）
- 公司网络 / 防火墙需放行 Master 的 `9090`、`8080` 和 Slave 的 `SLAVE_PORT`
- macOS 作为目标机：开启「远程登录」并启动 Docker Desktop；Apple Silicon 注意镜像架构（必要时 `PLATFORM=linux/amd64`）
- gRPC 目前是明文传输，跨机接入请走内网或 VPN，不要直接暴露公网
