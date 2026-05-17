#!/usr/bin/env sh
#
# 从本机通过 SSH 把 Slave 部署到接入方机器（接入方无需 clone 仓库、无需发脚本文件）
#
#   ./deploy/join-slave-remote.sh alice@192.168.1.20
#   ./deploy/join-slave-remote.sh alice@mac-mini bob@10.0.0.8
#
# 可选环境变量：
#   MASTER_ADDR     Master gRPC 地址（默认自动探测本机内网 IP + 9090）
#   SLAVE_IP        目标机器注册给 Master 的 IP（默认在目标机器上自动探测）
#   SLAVE_PORT      目标机器暴露给 Master 回连的端口（默认 19090）
#   REGION / MAX_CONCURRENCY / IMAGE / CONTAINER
#   GO_STRESS_CONN_KEY  与 Master 一致的连接信息密钥（可选）
#   PLATFORM        docker --platform；Apple Silicon 拉不到 arm64 镜像时用 linux/amd64
#   DOCKER_BIN      目标机器上的 docker 命令，如需要 sudo：DOCKER_BIN="sudo docker"
#   SSH_OPTS        额外 ssh 参数，如 "-p 2222 -i ~/.ssh/id_ed25519"
#
# 目标机器可以是 Linux，也可以是 macOS：
#   - macOS 需要 Docker Desktop 已启动、系统设置里开启「远程登录」
#   - macOS 只暴露映射端口，Master 通过宿主机内网 IP 回连，行为与 Linux 一致
set -eu

IMAGE=${IMAGE:-ghcr.io/kamalyes/go-stress:latest}
MASTER_ADDR=${MASTER_ADDR:-}
SLAVE_IP=${SLAVE_IP:-}
SLAVE_PORT=${SLAVE_PORT:-19090}
REGION=${REGION:-default}
MAX_CONCURRENCY=${MAX_CONCURRENCY:-5}
CONTAINER=${CONTAINER:-go-stress-slave}
PLATFORM=${PLATFORM:-}
DOCKER_BIN=${DOCKER_BIN:-docker}
CONN_KEY=${GO_STRESS_CONN_KEY:-}
SSH_OPTS=${SSH_OPTS:-}

die() {
  echo "$*" >&2
  exit 1
}

[ $# -gt 0 ] || die "用法：$0 <user@host> [user@host...]（可配合 MASTER_ADDR=... 使用）"
command -v ssh >/dev/null 2>&1 || die "未找到 ssh 客户端"

# 单引号安全包裹，供远端 env 赋值使用
quote() {
  printf "'%s'" "$(printf '%s' "$1" | sed "s/'/'\\\\''/g")"
}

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

if [ -z "$MASTER_ADDR" ]; then
  local_ip=$(detect_ip || true)
  [ -n "$local_ip" ] || die "无法识别本机内网 IP，请显式指定：MASTER_ADDR=<Master IP>:9090 $0 ..."
  MASTER_ADDR="$local_ip:9090"
fi

failed=0
for target in "$@"; do
  echo "==> 通过 SSH 部署 Slave 到 $target"

  if ssh $SSH_OPTS "$target" "env MASTER_ADDR=$(quote "$MASTER_ADDR") SLAVE_IP=$(quote "$SLAVE_IP") SLAVE_PORT=$(quote "$SLAVE_PORT") REGION=$(quote "$REGION") MAX_CONCURRENCY=$(quote "$MAX_CONCURRENCY") IMAGE=$(quote "$IMAGE") CONTAINER=$(quote "$CONTAINER") PLATFORM=$(quote "$PLATFORM") DOCKER_BIN=$(quote "$DOCKER_BIN") GO_STRESS_CONN_KEY=$(quote "$CONN_KEY") sh -s" <<'REMOTE'
set -eu

: "${MASTER_ADDR:?缺少 MASTER_ADDR}"
SLAVE_PORT=${SLAVE_PORT:-19090}
REGION=${REGION:-default}
MAX_CONCURRENCY=${MAX_CONCURRENCY:-5}
CONTAINER=${CONTAINER:-go-stress-slave}
DOCKER_BIN=${DOCKER_BIN:-docker}
CONN_KEY=${GO_STRESS_CONN_KEY:-}

$DOCKER_BIN version >/dev/null 2>&1 || {
  echo "目标机器无法执行 dockermacOS 请先启动 Docker Desktop；Linux 可能需要 DOCKER_BIN='sudo docker'" >&2
  exit 1
}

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

if [ -z "${SLAVE_IP:-}" ]; then
  SLAVE_IP=$(detect_ip || true)
fi
[ -n "${SLAVE_IP:-}" ] || {
  echo "无法在目标机器上识别内网 IP，请从本机显式指定 SLAVE_IP=<目标机器 IP>" >&2
  exit 1
}

arch=$(uname -m)
if [ -z "${PLATFORM:-}" ] && [ "$arch" = "arm64" ]; then
  echo "提示：目标机器是 arm64（Apple Silicon）若镜像缺少 arm64 版本，可加 PLATFORM=linux/amd64 重试" >&2
fi

echo "==> 清理同名容器（若存在）"
$DOCKER_BIN rm -f "$CONTAINER" >/dev/null 2>&1 || true

set -- run
if [ -n "${PLATFORM:-}" ]; then
  set -- "$@" --platform "$PLATFORM"
fi
set -- "$@" -d --name "$CONTAINER" --restart unless-stopped \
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
  "$IMAGE"

$DOCKER_BIN "$@" >/dev/null

echo "✅ 已在 $(hostname) 启动 $CONTAINER"
echo "   Master        : $MASTER_ADDR"
echo "   注册地址      : ${SLAVE_IP}:${SLAVE_PORT}（Master 必须能访问）"
echo "   查看日志      : $DOCKER_BIN logs -f $CONTAINER"
REMOTE
  then
    echo "✅ $target 部署完成"
  else
    echo "❌ $target 部署失败（检查 SSH 登录、Docker 是否启动、防火墙是否放行 ${SLAVE_PORT}）" >&2
    failed=1
  fi
done

exit "$failed"
