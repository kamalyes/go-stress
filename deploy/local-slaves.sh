#!/usr/bin/env bash
#
# 在一台机器上启动多个 Slave 实例（每个实例独立 gRPC 端口与 Slave ID）
#
# 用法：
#   bash deploy/local-slaves.sh -m 192.168.3.105:9090 -n 10
#   bash deploy/local-slaves.sh status
#   bash deploy/local-slaves.sh stop
#
# 选项：
#   -m MASTER   Master 的「内网IP:gRPC端口」（启动时必填）
#   -n N        实例数量，默认 5
#   -g PORT     起始 gRPC 端口，默认 9090；实例依次占用 PORT ~ PORT+N-1
#   -r REGION   区域标签，默认 default
#   -b BIN      二进制路径，默认从 PATH / ~/.local/bin 查找
#   -i PREFIX   Slave ID 前缀，默认 slave-<region>-<hostname>，最终 ID 为 PREFIX-1..N
#   -d DIR      pid 与日志目录，默认 ~/.go-stress/local-slaves
#   -h          帮助
#
# 说明：
#   1. 同机实例共享 CPU / 内存；单实例默认最多跑 5 个任务
#      （GO_STRESS_MAX_CONCURRENCY 可调），总并发约为 N × 5
#   2. Master 与 Slave 同机时，起始端口别用 Master 的 9090，例如 -g 19090
#   3. stop 走 SIGTERM，Slave 会先从 Master 注销再退出，重启可继续用同一 ID
set -euo pipefail

MASTER=""
COUNT=5
BASE_PORT=9090
REGION=default
BIN=""
PREFIX=""
DIR="$HOME/.go-stress/local-slaves"

usage() {
  cat <<'EOF'
在一台机器上启动多个 Slave 实例（每个实例独立 gRPC 端口与 Slave ID）

用法：
  bash deploy/local-slaves.sh -m 192.168.3.105:9090 -n 10
  bash deploy/local-slaves.sh status
  bash deploy/local-slaves.sh stop

选项：
  -m MASTER   Master 的「内网IP:gRPC端口」（启动时必填）
  -n N        实例数量，默认 5
  -g PORT     起始 gRPC 端口，默认 9090
  -r REGION   区域标签，默认 default
  -b BIN      二进制路径，默认从 PATH / ~/.local/bin 查找
  -i PREFIX   Slave ID 前缀，默认 slave-<region>-<hostname>
  -d DIR      pid 与日志目录，默认 ~/.go-stress/local-slaves
  -h          帮助
EOF
}

resolve_bin() {
  if [ -n "$BIN" ]; then
    [ -x "$BIN" ] || { echo "二进制不可执行：$BIN" >&2; exit 2; }
    return
  fi
  if command -v go-stress >/dev/null 2>&1; then
    BIN=$(command -v go-stress)
  elif [ -x "$HOME/.local/bin/go-stress" ]; then
    BIN="$HOME/.local/bin/go-stress"
  elif [ -x "./go-stress" ]; then
    BIN="$PWD/go-stress"
  else
    echo "找不到 go-stress：用 -b 指定路径，或先执行 install.sh" >&2
    exit 2
  fi
}

pid_running() {
  [ -n "${1:-}" ] && kill -0 "$1" 2>/dev/null
}

stop_all() {
  local stopped=0 pidfile name pid
  if [ -d "$DIR" ]; then
    for pidfile in "$DIR"/*.pid; do
      [ -e "$pidfile" ] || continue
      name=$(basename "$pidfile" .pid)
      pid=$(cat "$pidfile" 2>/dev/null || true)
      if pid_running "$pid"; then
        # SIGTERM 会触发 Slave 的优雅退出，先从 Master 注销
        kill "$pid" 2>/dev/null || true
        echo "已停止 $name (pid $pid)"
        stopped=$((stopped + 1))
      else
        echo "跳过 $name：进程已不在"
      fi
      rm -f "$pidfile"
    done
  fi
  [ "$stopped" -gt 0 ] || echo "没有在运行的实例"
}

show_status() {
  local pidfile name pid alive=0
  if [ ! -d "$DIR" ]; then
    echo "没有实例记录：$DIR"
    return
  fi
  printf '%-46s %-8s %s\n' "SLAVE ID" "PID" "STATUS"
  for pidfile in "$DIR"/*.pid; do
    [ -e "$pidfile" ] || continue
    name=$(basename "$pidfile" .pid)
    pid=$(cat "$pidfile" 2>/dev/null || true)
    if pid_running "$pid"; then
      alive=$((alive + 1))
      printf '%-46s %-8s %s\n' "$name" "$pid" "RUN"
    else
      printf '%-46s %-8s %s\n' "$name" "${pid:-—}" "DEAD（可执行 stop 清理）"
    fi
  done
  [ "$alive" -gt 0 ] || echo "没有在运行的实例"
}

COMMAND=""
case "${1:-}" in
  stop|status) COMMAND=$1; shift ;;
  -h|--help|help) usage; exit 0 ;;
esac

while getopts ":m:n:g:r:b:i:d:h" opt; do
  case $opt in
    m) MASTER=$OPTARG ;;
    n) COUNT=$OPTARG ;;
    g) BASE_PORT=$OPTARG ;;
    r) REGION=$OPTARG ;;
    b) BIN=$OPTARG ;;
    i) PREFIX=$OPTARG ;;
    d) DIR=$OPTARG ;;
    h) usage; exit 0 ;;
    :) echo "选项 -$OPTARG 缺少参数" >&2; exit 2 ;;
    \?) echo "未知选项 -$OPTARG" >&2; usage >&2; exit 2 ;;
  esac
done

if [ "$COMMAND" = "stop" ]; then stop_all; exit 0; fi
if [ "$COMMAND" = "status" ]; then show_status; exit 0; fi

if [ -z "$MASTER" ]; then
  echo "缺少 -m：例如 -m 192.168.3.105:9090" >&2
  exit 2
fi

case "$COUNT" in
  ''|*[!0-9]*) echo "-n 必须是正整数" >&2; exit 2 ;;
esac

resolve_bin
mkdir -p "$DIR"

PREFIX=${PREFIX:-slave-$REGION-$(hostname -s)}

# 先探一下 Master，探不通也继续拉起：Slave 自己会重连
MASTER_HOST=${MASTER%:*}
MASTER_PORT=${MASTER##*:}
if command -v nc >/dev/null 2>&1; then
  if ! nc -z -w 2 "$MASTER_HOST" "$MASTER_PORT" >/dev/null 2>&1; then
    echo "⚠️ 连不上 Master $MASTER，Slave 会持续重试"
  fi
fi

echo "二进制: $BIN"
echo "Master: $MASTER"
echo "实例: $COUNT 个，端口 $BASE_PORT ~ $((BASE_PORT + COUNT - 1))"
echo "目录: $DIR"

i=1
while [ "$i" -le "$COUNT" ]; do
  port=$((BASE_PORT + i - 1))
  id="$PREFIX-$i"
  pidfile="$DIR/$id.pid"
  logfile="$DIR/$id.log"

  if [ -f "$pidfile" ] && pid_running "$(cat "$pidfile" 2>/dev/null || true)"; then
    echo "跳过 $id：已在运行 (pid $(cat "$pidfile"))"
    i=$((i + 1))
    continue
  fi

  # 实时报告端口不用指定：Slave 会从 8088 起自动找空闲端口
  nohup "$BIN" -mode slave -master "$MASTER" -grpc-port "$port" \
    -slave-id "$id" -region "$REGION" >>"$logfile" 2>&1 </dev/null &
  echo $! > "$pidfile"
  sleep 0.4
  i=$((i + 1))
done

sleep 2

# 最终清单同时落盘：20 个实例时终端一眼看不完，可以直接 cat 或贴到工单里
manifest="$DIR/slaves.list"
printf '%-46s %-8s %-8s %s\n' "SLAVE ID" "PORT" "PID" "STATUS" > "$manifest"

ok=0
failed=0
i=1
while [ "$i" -le "$COUNT" ]; do
  port=$((BASE_PORT + i - 1))
  id="$PREFIX-$i"
  pidfile="$DIR/$id.pid"
  pid=$(cat "$pidfile" 2>/dev/null || true)
  if pid_running "$pid"; then
    status="RUN"
    ok=$((ok + 1))
  else
    status="FAIL"
    failed=$((failed + 1))
  fi
  printf '%-46s %-8s %-8s %s\n' "$id" "$port" "${pid:-—}" "$status" | tee -a "$manifest"
  if [ "$status" = "FAIL" ]; then
    echo "  失败日志：$(tail -n 3 "$DIR/$id.log" 2>/dev/null | tr '\n' ' ')"
  fi
  i=$((i + 1))
done

echo "完成：$ok 个运行中，$failed 个失败"
echo "清单：$manifest"
echo "日志：$DIR/<id>.log；停止：bash $0 stop"

[ "$failed" -eq 0 ] || exit 1
