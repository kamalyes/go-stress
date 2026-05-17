#!/usr/bin/env sh
#
# 在接入方自己的机器上启动一个 Slave，Master 会自动注册并纳入调度
#
# 直接执行：
#   curl -fsSL https://raw.githubusercontent.com/kamalyes/go-stress/master/deploy/join-slave.sh \
#     | MASTER_ADDR=192.168.1.10:9090 sh
#
# 或本地执行：
#   MASTER_ADDR=192.168.1.10:9090 ./deploy/join-slave.sh
#
# 可选参数（环境变量）：
#   SLAVE_IP         本机内网 IP，Master 需要能访问到（默认自动探测）
#   SLAVE_PORT       宿主机暴露给 Master 回连 gRPC 的端口（默认 19090）
#   REGION           区域标签（默认 default）
#   MAX_CONCURRENCY  单节点同时承载的任务数上限（默认 5）
#   IMAGE            镜像地址（默认 ghcr.io/kamalyes/go-stress:latest）
#   CONTAINER        容器名（默认 go-stress-slave）
#   GO_STRESS_CONN_KEY 与 Master 一致的连接信息密钥（可选）
#
# 为什么需要 SLAVE_PORT：Master 会反向拨号 Slave 的 gRPC 端口（IP:GRPCPort），
# 容器内的 9090 必须映射到宿主机，并把映射后的端口通过
# GO_STRESS_SLAVE_ADVERTISE_PORT 注册给 Master，否则 Master 会去拨一个不存在的 9090
set -eu

IMAGE=${IMAGE:-ghcr.io/kamalyes/go-stress:latest}
MASTER_ADDR=${MASTER_ADDR:-}
SLAVE_IP=${SLAVE_IP:-}
SLAVE_PORT=${SLAVE_PORT:-19090}
CONTAINER=${CONTAINER:-go-stress-slave}
REGION=${REGION:-default}
MAX_CONCURRENCY=${MAX_CONCURRENCY:-5}
CONN_KEY=${GO_STRESS_CONN_KEY:-}

die() {
  echo "$*" >&2
  exit 1
}

[ -n "$MASTER_ADDR" ] || die "缺少 MASTER_ADDR，例如：curl -fsSL .../join-slave.sh | MASTER_ADDR=192.168.1.10:9090 sh"

command -v docker >/dev/null 2>&1 || die "未找到 docker，请先安装并启动 Docker"

detect_ip() {
  if command -v ipconfig >/dev/null 2>&1; then
    for iface in en0 en1 en2; do
      ip=$(ipconfig getifaddr "$iface" 2>/dev/null || true)
      [ -n "$ip" ] && { echo "$ip"; return 0; }
    done
  fi
  if command -v hostname >/dev/null 2>&1; then
    ip=$(hostname -I 2>/dev/null | awk '{print $1}')
    [ -n "$ip" ] && { echo "$ip"; return 0; }
  fi
  if command -v ip >/dev/null 2>&1; then
    ip=$(ip route get 1.1.1.1 2>/dev/null | awk '{print $7; exit}')
    [ -n "$ip" ] && { echo "$ip"; return 0; }
  fi
  return 1
}

if [ -z "$SLAVE_IP" ]; then
  SLAVE_IP=$(detect_ip || true)
fi
[ -n "$SLAVE_IP" ] || die "无法自动识别本机 IP，请显式指定：SLAVE_IP=192.168.1.20 ..."

echo "==> 清理同名容器（若存在）"
docker rm -f "$CONTAINER" >/dev/null 2>&1 || true

echo "==> 启动 Slave 容器"
docker run -d --name "$CONTAINER" --restart unless-stopped \
  -p "${SLAVE_PORT}:9090" \
  -e GO_STRESS_MODE=slave \
  -e GO_STRESS_MASTER_ADDR="$MASTER_ADDR" \
  -e GO_STRESS_GRPC_PORT=9090 \
  -e GO_STRESS_SLAVE_IP="$SLAVE_IP" \
  -e GO_STRESS_SLAVE_ADVERTISE_PORT="$SLAVE_PORT" \
  -e GO_STRESS_REGION="$REGION" \
  -e GO_STRESS_MAX_CONCURRENCY="$MAX_CONCURRENCY" \
  -e GO_STRESS_CONN_KEY="$CONN_KEY" \
  -e GO_STRESS_ABORT_ON_MASTER_LOST=true \
  "$IMAGE" >/dev/null

cat <<EOF

✅ 已启动：$CONTAINER
   Master 地址    : $MASTER_ADDR
   本机注册地址   : ${SLAVE_IP}:${SLAVE_PORT}（Master 必须能访问该地址）
   查看启动日志   : docker logs -f $CONTAINER
   控制台节点页   : http://<Master-IP>:8080/distributed/nodes

跨机接入检查清单：
   1. 本机防火墙放行 $SLAVE_PORT/tcp
   2. 能访问 Master 的 gRPC 端口（默认 9090）与 HTTP 端口（默认 8080）
   3. Master 与所有 Slave 的 GO_STRESS_CONN_KEY 保持一致（使用连接型任务时必需）
EOF
