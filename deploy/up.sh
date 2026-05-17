#!/usr/bin/env sh
#
# 一键启动 / 扩容本机集群（Master + N 个 Slave）
#
#   SLAVE_SCALE=8 ./deploy/up.sh
#
# 可选环境变量：
#   SLAVE_SCALE    Slave 数量（默认 4）
#   GO_STRESS_IMAGE 镜像地址（默认 ghcr.io/kamalyes/go-stress:latest）
#
# 下行：docker compose -f deploy/docker-compose.yml down
set -eu

cd "$(dirname "$0")/.."

SCALE=${SLAVE_SCALE:-4}
COMPOSE_FILE=deploy/docker-compose.yml

command -v docker >/dev/null 2>&1 || { echo "未找到 docker，请先安装并启动 Docker" >&2; exit 1; }

docker compose -f "$COMPOSE_FILE" up -d --scale slave="$SCALE"

echo
echo "✅ 已启动 Master + $SCALE 个 Slave"
echo "   控制台   : http://localhost:8080/distributed/"
echo "   查看状态 : docker compose -f $COMPOSE_FILE ps"
echo "   停止     : docker compose -f $COMPOSE_FILE down"
echo
echo "提示：任务并发小于 workers-per-slave（默认 100）时，Master 只会选 1 个 Slave；"
echo "     想用满多个节点，请提高任务并发，或在 Master 上减小 --workers-per-slave"
