#!/usr/bin/env bash
#
# 批量给多台机器安装并启动 Slave（二进制 + SSH，不需要 Docker）
#
# 用法：
#   bash deploy/join-slaves.sh -m 192.168.3.105:9090 hosts.txt
#   bash deploy/join-slaves.sh -m 192.168.3.105:9090 root@192.168.3.21 root@192.168.3.22
#
# 选项：
#   -m MASTER   Master 的「内网IP:gRPC端口」（必填）
#   -P N        并发数，默认 8
#   -g PORT     目标机 gRPC 端口，默认 9090（Master 按该端口回连，需放行）
#   -r REGION   节点区域标签，默认 default
#   -s IP       目标机注册给 Master 的 IP（多网卡时用；所有目标共用，一般不填）
#   -i KEY      SSH 私钥路径
#   -p PORT     SSH 端口
#   -h          帮助
#
# hosts 文件：一行一个 user@host，# 之后为注释
#
# 环境变量：
#   GO_STRESS_CONN_KEY  与 Master 一致的连接信息密钥（SQL / Redis / Kafka 任务需要）
#
# 说明：
#   1. 本机需要能免密 SSH 到目标机（BatchMode=yes），目标机需要能访问 GitHub Release
#   2. 重复执行视为重启：远端会先停掉旧的 Slave 进程再拉起
#   3. macOS 自带 bash 3.2 也能跑，不依赖 wait -n 等新特性
set -euo pipefail

usage() {
  sed -n '3,26p' "$0" | sed 's/^# \{0,1\}//'
}

# 单引号安全包裹，供远端 env 赋值使用
quote() {
  printf "'%s'" "$(printf '%s' "$1" | sed "s/'/'\\\\''/g")"
}

# ---------- worker 模式：由 xargs 回调，负责单台机器 ----------
# 参数：--worker MASTER GRPC_PORT REGION SLAVE_IP CONN_KEY target
if [ "${1:-}" = "--worker" ]; then
  MASTER=$2
  GRPC_PORT=$3
  REGION=$4
  SLAVE_IP=$5
  CONN_KEY=$6
  target=$7
  SSH_OPTS_STR=${SSH_OPTS_STR:-}

  ssh $SSH_OPTS_STR -o BatchMode=yes -o ConnectTimeout=8 "$target" \
    "env MASTER=$(quote "$MASTER") GRPC_PORT=$(quote "$GRPC_PORT") REGION=$(quote "$REGION") SLAVE_IP=$(quote "$SLAVE_IP") GO_STRESS_CONN_KEY=$(quote "$CONN_KEY") sh -s" <<'REMOTE' 2>&1 | sed "s/^/[$target] /"
set -eu

BIN="$HOME/.local/bin/go-stress"
LOG="$HOME/go-stress-slave.log"

# 固定装到 ~/.local/bin：管道执行时 install.sh 不会去要 sudo 密码
curl -fsSL https://raw.githubusercontent.com/kamalyes/go-stress/master/install.sh \
  | INSTALL_DIR="$HOME/.local/bin" sh

# 重复执行视为重启，先停旧进程，避免 gRPC 端口冲突
pkill -f 'go-stress -mode slave' 2>/dev/null || true
sleep 1

SET_IP=""
if [ -n "${SLAVE_IP:-}" ]; then
  SET_IP="-slave-ip $SLAVE_IP"
fi

nohup "$BIN" -mode slave -master "$MASTER" -grpc-port "$GRPC_PORT" -region "$REGION" $SET_IP \
  >"$LOG" 2>&1 </dev/null &
pid=$!
sleep 2

# 端口被占用等问题会让进程立刻退出，直接失败并带出日志末尾
if ! kill -0 "$pid" 2>/dev/null; then
  echo "启动失败：$(tail -n 5 "$LOG")"
  exit 1
fi

echo "OK pid=$pid port=$GRPC_PORT log=$LOG"
REMOTE
  exit $?
fi

# ---------- 主流程 ----------
MASTER=""
PARALLEL=8
GRPC_PORT=9090
REGION=default
SLAVE_IP=""
SSH_OPTS_STR=""
CONN_KEY=${GO_STRESS_CONN_KEY:-}
TARGETS=()

while getopts ":m:P:g:r:s:i:p:h" opt; do
  case $opt in
    m) MASTER=$OPTARG ;;
    P) PARALLEL=$OPTARG ;;
    g) GRPC_PORT=$OPTARG ;;
    r) REGION=$OPTARG ;;
    s) SLAVE_IP=$OPTARG ;;
    i) SSH_OPTS_STR="$SSH_OPTS_STR -i $OPTARG" ;;
    p) SSH_OPTS_STR="$SSH_OPTS_STR -p $OPTARG" ;;
    h) usage; exit 0 ;;
    :) echo "选项 -$OPTARG 缺少参数" >&2; exit 2 ;;
    \?) echo "未知选项 -$OPTARG" >&2; usage >&2; exit 2 ;;
  esac
done
shift $((OPTIND - 1))

# 目标既可以是文件，也可以直接写在命令行上
for arg in "$@"; do
  if [ -f "$arg" ]; then
    while IFS= read -r line || [ -n "$line" ]; do
      line=${line%%#*}
      line=$(printf '%s' "$line" | tr -d '\r' | sed 's/^[[:space:]]*//;s/[[:space:]]*$//')
      [ -n "$line" ] && TARGETS+=("$line")
    done < "$arg"
  else
    TARGETS+=("$arg")
  fi
done

if [ -z "$MASTER" ]; then
  echo "缺少 -m：例如 -m 192.168.3.105:9090" >&2
  exit 2
fi

if [ ${#TARGETS[@]} -eq 0 ]; then
  echo "没有目标机器：传一个 hosts 文件或 user@host 列表" >&2
  exit 2
fi

echo "Master: $MASTER"
echo "目标: ${#TARGETS[@]} 台，并发 $PARALLEL，gRPC 端口 $GRPC_PORT"

export SSH_OPTS_STR

set +e
printf '%s\n' "${TARGETS[@]}" \
  | xargs -P "$PARALLEL" -n 1 bash "$0" --worker "$MASTER" "$GRPC_PORT" "$REGION" "$SLAVE_IP" "$CONN_KEY"
status=$?
set -e

if [ "$status" -eq 0 ]; then
  echo "✅ 全部完成"
else
  echo "⚠️ 有机器失败（xargs 退出码 $status），往上翻对应 [user@host] 的日志"
fi
exit "$status"
