# 不固定 syntax 前端镜像：BuildKit 内置前端已支持 RUN --mount=type=cache，
# 而拉取 docker/dockerfile 需要访问 Docker Hub；离线或宿主机时钟异常时
# 会卡在「证书尚未生效」上，构建直接失败
#
# go-stress 单镜像多角色：master / slave 共用同一份产物，靠 GO_STRESS_MODE 切换
# 本地构建：docker build -f deploy/Dockerfile -t ghcr.io/kamalyes/go-stress:local .
# 默认关闭 CGO：memory / badger 存储均可运行；需要 sqlite 时自行改 CGO_ENABLED=1
#
# 构建阶段跑在原生 amd64（BUILDPLATFORM）上交叉编译：
# 多架构构建时 arm64 不再走 QEMU 模拟编译，只让最后的 alpine 层落地 arm64
# 前端构建阶段：控制台产物由源码现场构建
#
# 仓库里提交 web/dist 是为了让 `go build` / `go install` 不装 Node 也能内嵌控制台；
# 镜像则不再信任这份静态产物，每次构建都从 web/src 重新打包，避免忘记重建导致
# 镜像里的界面落后于后端接口
FROM --platform=$BUILDPLATFORM node:22-alpine AS web

RUN npm install -g pnpm@10

WORKDIR /web

# 先只拷贝依赖清单，命中缓存时不必重复安装
COPY web/package.json web/pnpm-lock.yaml ./
RUN --mount=type=cache,target=/root/.local/share/pnpm/store \
    pnpm install --frozen-lockfile

COPY web/ ./
RUN pnpm build

FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS builder

# 目标平台由 buildx 注入，配合下面的 GOOS / GOARCH 做交叉编译
ARG TARGETOS
ARG TARGETARCH
ARG VERSION=devel

WORKDIR /src

# 先只拷贝依赖清单，命中缓存时不必重复下载
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod \
    go mod download

COPY . .

# 用现场构建的控制台产物覆盖上下文里的任何旧 dist（.dockerignore 已排除 web/dist）
COPY --from=web /web/dist ./web/dist

# 模块缓存与编译缓存都挂 cache mount：同一台 builder 上重复构建不再从头编译
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} go build \
    -trimpath \
    -ldflags "-s -w -X main.version=${VERSION}" \
    -o /out/go-stress ./cmd/go-stress

FROM alpine:3.20

RUN apk add --no-cache ca-certificates tzdata wget && \
    adduser -D -u 10001 stress && \
    mkdir -p /var/lib/go-stress/runs /var/lib/go-stress/record-ca /home/stress/.go-stress && \
    chown -R stress:stress /var/lib/go-stress /home/stress

COPY --from=builder /out/go-stress /usr/local/bin/go-stress

USER stress
WORKDIR /home/stress

# Master 用 8080(HTTP)/9090(gRPC)；Slave 用 9090(gRPC)/8088(实时报告)
EXPOSE 8080 9090 8088

ENV GO_STRESS_ARTIFACT_DIR=/var/lib/go-stress/runs

ENTRYPOINT ["go-stress"]
