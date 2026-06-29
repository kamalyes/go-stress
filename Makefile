# 协议代码生成：pb/ 是源文件，apis/ 是生成物，产出什么、用哪个插件全在 buf.gen.yaml
# 依赖的 commit 由 buf.lock 钉住，升级时一起提交
#
# [EN] Protocol generation: pb/ holds the sources and apis/ the output; what is generated and by
# [EN] which plugin lives in buf.gen.yaml. Dependency commits are pinned in buf.lock and committed with upgrades.
BUF                    ?= buf
CLANG_FORMAT           ?= clang-format
PROTOC_GO_INJECT_TAG   ?= protoc-go-inject-tag

.PHONY: proto proto-format proto-lint swagger-export web-api

## proto: 由 pb/ 生成 apis/ 与 swagger | generate apis/ and swagger from pb/
##
## apis/ 整个是生成物，先清空；pb/ 里的 swagger 也是产物，一起删掉。
## 只走 gRPC 的协议没有 HTTP 路由，生成的文档是空壳，删掉，避免「看起来有接口」
## [EN] apis/ is wholly generated, so it is cleared first, and the swagger documents inside pb/ are
## [EN] products as well. gRPC-only protos have no routes, their document is an empty shell and is removed.
proto:
	[ ! -d apis ] || find apis -mindepth 1 -name '*.go' -delete
	find pb \( -name '*.swagger.yaml' -o -name '*.openapi.yaml' -o -name '*.swagger.json' \) -delete
	$(BUF) dep update
	$(BUF) generate --template buf.gen.yaml
	$(PROTOC_GO_INJECT_TAG) -i "apis/*/*.pb.go"
	@find pb -name '*.swagger.yaml' -exec sh -c 'grep -q "^  /" "$$1" || rm -f "$$1"' _ {} \;

## proto-format: 用 clang-format 格式化 pb/ 下的 proto，保留行尾注释对齐
## [EN] Format the protos under pb/ with clang-format, keeping trailing comments aligned
##
## buf format 会把行尾注释压成一个空格、并移动 package；这里用 clang-format 的
## AlignTrailingComments，规则在仓库根目录的 .clang-format
## [EN] buf format collapses trailing comments to one space and moves package; clang-format keeps them
## [EN] aligned, configured by .clang-format at the repository root
proto-format:
	@command -v $(CLANG_FORMAT) >/dev/null || { echo "需要 clang-format：brew install clang-format / apt-get install clang-format"; exit 1; }
	@find pb -name '*.proto' -print0 | xargs -0 $(CLANG_FORMAT) -i

## proto-lint: buf lint；给了 BASE=<git 引用> 再对它跑 buf breaking
## [EN] buf lint, plus buf breaking against BASE when BASE=<git ref> is given
proto-lint:
	$(BUF) lint
	@if [ -z "$(BASE)" ]; then exit 0; fi; \
	if ! git cat-file -e "$(BASE):pb" 2>/dev/null; then echo "ℹ️  $(BASE) 里没有 pb/，跳过 breaking | skipped"; exit 0; fi; \
	base="$$(mktemp -d)"; trap 'rm -rf "$$base"' EXIT; \
	git archive "$(BASE)" pb | tar -x -C "$$base"; \
	cp -R buf.yaml buf.lock "$$base"/; \
	$(BUF) breaking --against "$$base"

## web-api: 由 pb/ 下的 swagger 生成前端类型与 typed client | regenerate frontend types from swagger
##
## 链路只有一条：control / business swagger → OpenAPI 3 → web/src/lib/api/schema/*.d.ts 与
## generated/*.ts，手写 interface 不再是接口定义的来源；先执行 make proto 更新 swagger
## [EN] One pipeline only: control / business swagger → OpenAPI 3 → per-domain schema/*.d.ts and
## [EN] generated typed clients. Run make proto first to refresh swagger.
web-api:
	cd web && pnpm generate:api

## swagger-export: 把带 HTTP 路由的 swagger 汇总到 docs/swagger/（先 make proto）
## [EN] Collect routed swagger documents into docs/swagger/ (run make proto first)
##
## 只有 control 的接口有路由；东西向的 MasterService / SlaveService 不导出。
## 目录整份替换，删掉的服务不留孤儿
## [EN] Only control endpoints carry routes; the east-west MasterService / SlaveService stay out.
## [EN] The directory is replaced whole so removed services leave no orphans.
swagger-export:
	mkdir -p docs/swagger
	find docs/swagger \( -name '*.swagger.yaml' -o -name '*.openapi.yaml' \) -delete
	@find pb -name '*.swagger.yaml' | while read -r f; do if grep -q '^  /' "$$f"; then cp "$$f" docs/swagger/; fi; done
	@echo "✅ 已导出 $$(ls docs/swagger/*.swagger.yaml 2>/dev/null | wc -l | tr -d ' ') 份到 docs/swagger | exported"

# ---------------------------------------------------------------------------
# 构建：Web 与终端分离
# ---------------------------------------------------------------------------

.PHONY: build-web build-tui build-slim install

# macOS 上 Go 链接器只给 a.out 标识的 adhoc 签名，Finder 打开或带 quarantine 时
# 会被 Gatekeeper 拦截；对齐 ransom-guard：显式 adhoc 签名并绑定稳定 Identifier
# [EN] Go's linker only emits an a.out adhoc signature; re-sign explicitly with a stable
# [EN] identifier like ransom-guard does so local builds have a proper code identity.
CODESIGN ?= codesign
INSTALL_DIR ?= $(HOME)/go/bin

## build-web: 全量二进制（内嵌 web/dist 与 resources） | full binary with embedded web console
build-web:
	mkdir -p bin
	CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o bin/go-stress ./cmd/go-stress
	@if [ "$$(uname -s)" = "Darwin" ]; then \
		$(CODESIGN) --force --sign - --identifier com.kamalyes.go-stress bin/go-stress; \
		$(CODESIGN) --verify --strict bin/go-stress; \
	fi

## build-tui: 终端精简二进制（-tags slim 不内嵌 web/dist） | terminal-only slim binary without embedded web assets
build-tui:
	mkdir -p bin
	CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o bin/go-stress-tui ./cmd/go-stress-tui
	@if [ "$$(uname -s)" = "Darwin" ]; then \
		$(CODESIGN) --force --sign - --identifier com.kamalyes.go-stress-tui bin/go-stress-tui; \
		$(CODESIGN) --verify --strict bin/go-stress-tui; \
	fi

## build-slim: 不内嵌 web/dist 的完整二进制（终端部署 / 磁盘自带前端产物） | slim full binary without embedded web assets
build-slim:
	mkdir -p bin
	CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -tags slim -o bin/go-stress-slim ./cmd/go-stress
	@if [ "$$(uname -s)" = "Darwin" ]; then \
		$(CODESIGN) --force --sign - --identifier com.kamalyes.go-stress bin/go-stress-slim; \
		$(CODESIGN) --verify --strict bin/go-stress-slim; \
	fi

## install: 本地安装签名后的二进制，并清除 macOS quarantine 隔离标记 | install locally and clear quarantine
install: build-web build-tui
	mkdir -p "$(INSTALL_DIR)"
	cp bin/go-stress bin/go-stress-tui "$(INSTALL_DIR)/"
	chmod +x "$(INSTALL_DIR)/go-stress" "$(INSTALL_DIR)/go-stress-tui"
	@if [ "$$(uname -s)" = "Darwin" ]; then \
		xattr -d com.apple.quarantine "$(INSTALL_DIR)/go-stress" 2>/dev/null || true; \
		xattr -d com.apple.quarantine "$(INSTALL_DIR)/go-stress-tui" 2>/dev/null || true; \
	fi
