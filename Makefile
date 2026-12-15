# Xylem Gateway — local shortcuts.
# Recipes clear GOROOT: gvm exports a stale one and Go then reports a version
# mismatch (see AGENTS.md "Known pitfalls").

unexport GOROOT

SHELL   := /bin/bash
BIN     := xylem
PORT    ?= 10178
ADDR    ?= :$(PORT)
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null | sed -e 's/^v//' -e 's/-g[0-9a-f]*$$//')
LDVERSION := github.com/eomecon/xylem/internal/version.Version
LDFLAGS := -X $(LDVERSION)=$(VERSION)


.DEFAULT_GOAL := build
.PHONY: help build dev stable tui status gen fmt vet test vuln e2e check readme \
        snapshot clean install-deps bootstrap-dirs \
        deploy stable-docker stable-docker-down stable-logs stable-shell stable-restart mirror-trigger \
        dev-docker dev-docker-down dev-logs dev-shell

## help: list targets
help:
	@echo "Xylem Gateway  (VERSION=$(VERSION))"
	@echo
	@grep -E '^## ' $(MAKEFILE_LIST) | sed -E 's/^## //' \
	  | awk -F': ' '{printf "  make %-19s %s\n", $$1, $$2}'

## build: compile ./app into ./xylem, version stamped from git
build:
	go build -ldflags "$(LDFLAGS)" -o $(BIN) ./app
	@./$(BIN) version

## dev: local binary, dev data (deploy/env/dev.env), hot-reload on *.go (Ctrl-C to stop)
# 最轻的验证入口：不碰 docker，编译后本地跑，改 *.go 自动重建重启。
# 端口与数据目录都从 deploy/env/dev.env 读，不在 Makefile 里另写默认值。
envval = $(shell sed -n 's/^$1=//p' $(2) | head -n1)
DEV_ENV  := deploy/env/dev.env
PROD_ENV := deploy/env/prod.env
DEV_PORT ?= $(call envval,XYLEM_PORT,$(DEV_ENV))
DEV_HOME ?= $(call envval,XYLEM_HOME,$(DEV_ENV))
STABLE_PORT ?= $(call envval,XYLEM_PORT,$(PROD_ENV))
STABLE_HOME ?= $(call envval,XYLEM_HOME,$(PROD_ENV))

## bootstrap-dirs: create /data/xylem/{prod,dev} owned by the manifest uid (needs sudo, once)
bootstrap-dirs:
	@uid=$$(sed -n 's/^HOST_UID=//p' $(PROD_ENV) | head -n1); \
	 gid=$$(sed -n 's/^HOST_GID=//p' $(PROD_ENV) | head -n1); \
	 for d in $(STABLE_HOME) $(DEV_HOME); do \
	   if [ -d "$$d" ]; then echo "ok  $$d (owner $$(stat -c '%u' $$d))"; \
	   else sudo install -d -o $$uid -g $$gid "$$d" && echo "created $$d (owner $$uid)"; fi; \
	 done

dev:
	@echo "dev: http://localhost:$(DEV_PORT)  data=$(DEV_HOME)  (watching *.go — Ctrl-C to stop)"
	@mkdir -p $(DEV_HOME) 2>/dev/null || { \
	  echo "!! $(DEV_HOME) is missing and cannot be created as $$(id -un)."; \
	  echo "   run once: make bootstrap-dirs"; exit 1; }
	@snap() { find . -name '*.go' -not -path './.git/*' -print0 | xargs -0 -r stat -c '%Y %s %n' | sort; }; \
	run() { XYLEM_HOME=$(DEV_HOME) ./$(BIN) serve --addr :$(DEV_PORT) & echo $$! > .dev.pid; }; \
	last=$$(snap); $(MAKE) --no-print-directory build || exit 1; run; \
	trap 'kill $$(cat .dev.pid 2>/dev/null) 2>/dev/null; rm -f .dev.pid; exit 0' INT TERM; \
	while true; do sleep 1; now=$$(snap); \
	  if [ "$$now" != "$$last" ]; then last=$$now; \
	    if $(MAKE) --no-print-directory build; then \
	      kill $$(cat .dev.pid 2>/dev/null) 2>/dev/null; sleep 0.3; run; echo "reloaded $$(date +%H:%M:%S)"; \
	    else echo "build failed $$(date +%H:%M:%S)"; fi; \
	  fi; \
	done

## stable: local binary, prod data (/data/xylem/prod), :10178 (stop the prod container first)
# 不想用容器时，本地跑正式数据。10178 被正式容器占着，所以先 make stable-docker-down。
stable: build
	@if ss -ltn 2>/dev/null | grep -q ':$(STABLE_PORT) '; then \
	  echo "!! :$(STABLE_PORT) is in use (the prod container?). run 'make stable-docker-down' first, or use 'make dev'."; exit 1; fi
	@mkdir -p $(STABLE_HOME) 2>/dev/null || { \
	  echo "!! $(STABLE_HOME) is missing and cannot be created as $$(id -un)."; \
	  echo "   run once: make bootstrap-dirs"; exit 1; }
	XYLEM_HOME=$(STABLE_HOME) ./$(BIN) serve --addr :$(STABLE_PORT)

## tui: build and open the agent → model → config TUI (dev data dir)
tui: build
	@mkdir -p $(DEV_HOME) 2>/dev/null || true
	XYLEM_HOME=$(DEV_HOME) ./$(BIN) tui

## status: build and print gateway status, models, agent config (dev data dir)
status: build
	@mkdir -p $(DEV_HOME) 2>/dev/null || true
	XYLEM_HOME=$(DEV_HOME) ./$(BIN) status

## gen: regenerate app/routes_gen.go from routes/routes.json
gen:
	go run ./tools/genroutes

## fmt: gofmt the tree (commit first — this rewrites files)
fmt:
	gofmt -w $$(find . -name '*.go' -not -path './.git/*')

## vet: go vet across the module
vet:
	go vet ./...

## test: unit tests across the module
test:
	go test ./...

## vuln: scan the module for known vulnerabilities (govulncheck)
#
# Runs locally, not in CI: govulncheck pulls its toolchain from the
# network on every run, so it fails for reasons that have nothing to do with
# the change under test.
#
# The GOTOOLCHAIN pinning matters. With the default "auto", go downloads
# the oldest toolchain that can build govulncheck (1.26.x) and then
# analyses the project with that older one, which fails with "package
# requires newer Go version go1.27". Pinning to the toolchain the project
# is actually built with keeps the analysis on the right Go.
vuln:
	@GOTOOLCHAIN="go$$(go env GOVERSION | sed 's/^go//')" \
		go run golang.org/x/vuln/cmd/govulncheck@latest ./...

## e2e: containerised end-to-end tests (mock upstream, no quota, no network)
#
# Needs podman or docker. The script picks whichever is actually usable —
# podman without aardvark-dns cannot resolve container names, so it falls
# back to docker. CONTAINER_RUNTIME forces one. Against a real upstream:
#
#   E2E_MODE=real E2E_UPSTREAM_URL=... E2E_UPSTREAM_KEY=... \
#   E2E_UPSTREAM_MODEL=... make e2e
e2e:
	@./scripts/e2e.sh

## check: pre-commit gate, same failures as CI
check:
	go run ./tools/genroutes --check
	python3 scripts/readme.py --check
	go build ./...
	go vet ./...
	go test ./...

## readme: regenerate the per-host READMEs (docs/readme/src + platforms → README.md, README.zh-CN.md, docs/readme/out/*)
readme:
	python3 scripts/readme.py

## mirror-trigger: let GitHub CI sync code, artifacts and READMEs to gitee and gitcode
mirror-trigger:
	gh workflow run mirror.yml

## snapshot: cross-compile release tarballs + checksums into dist/ (no publish)
snapshot:
	rm -rf dist && mkdir -p dist
	@set -e; for target in darwin/arm64 darwin/amd64 linux/amd64 linux/arm64 windows/amd64 windows/arm64; do \
	  os=$${target%/*}; arch=$${target#*/}; echo "==> $$os/$$arch"; \
	  if [ "$$os" = windows ]; then out=dist/$(BIN).exe; else out=dist/$(BIN); fi; \
	  CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch \
	    go build -trimpath -ldflags "-s -w $(LDFLAGS)" -o "$$out" ./app; \
	  tar -czf "dist/$(BIN)_$${os}_$${arch}.tar.gz" -C dist $$(basename "$$out"); \
	  rm -f "$$out"; \
	done
	@cd dist && sha256sum *.tar.gz > checksums.txt && cat checksums.txt

## clean: remove the binary and dist/
clean:
	rm -rf $(BIN) $(BIN).exe dist

## install-deps: verify go is on PATH
install-deps:
	@go version

# ── 部署（唯一入口）───────────────────────────────────────────────────
# 默认值全部来自 deploy/env/<env>.env；compose 缺变量就拒绝渲染。
# 流程见 scripts/deploy.sh：build → tag → up → /health → 三条铁律
# → 成功记 <XYLEM_HOME>/.last-good，失败自动回滚到它。
# 细节与退役表：docs/dev/deploy.md。
ENV_FILE   ?= deploy/env/prod.env
FRESH      ?= 0
SKIP_BUILD ?= 0
COMPOSE_PROD := docker compose --env-file deploy/env/prod.env -f docker-compose.yml
COMPOSE_DEV  := docker compose --env-file deploy/env/dev.env -f docker-compose.yml

## deploy: build + deploy prod from deploy/env/prod.env (FRESH=1 skips rollback)
deploy:
	@ENV_FILE=$(ENV_FILE) FRESH=$(FRESH) SKIP_BUILD=$(SKIP_BUILD) ./scripts/deploy.sh

## stable-docker: retired name — same path as make deploy (deploy/env/prod.env)
stable-docker:
	@ENV_FILE=deploy/env/prod.env FRESH=$(FRESH) ./scripts/deploy.sh

## stable-docker-down: stop the prod stack (volumes kept)
stable-docker-down:
	$(COMPOSE_PROD) down

## stable-logs: follow the production gateway logs
stable-logs:
	$(COMPOSE_PROD) logs -f gateway

## stable-shell: exec into the production gateway container
stable-shell:
	$(COMPOSE_PROD) exec gateway sh

## stable-restart: restart the production gateway process (no rebuild)
stable-restart:
	$(COMPOSE_PROD) restart gateway

# ── 验证实例（docker）──────────────────────────────────────────────────
# 与正式完全错开：数据 /data/xylem/dev、端口 10179、项目 xylem-verify、镜像 :dev。
# 与 make deploy 同一条路径，只是 env 文件不同。
## dev-docker: retired name — same path as make deploy with deploy/env/dev.env
dev-docker:
	@ENV_FILE=deploy/env/dev.env FRESH=$(FRESH) ./scripts/deploy.sh

## dev-docker-down: stop the verify stack (volumes kept)
dev-docker-down:
	$(COMPOSE_DEV) down

## dev-logs: follow the verify gateway logs
dev-logs:
	$(COMPOSE_DEV) logs -f gateway

## dev-shell: exec into the verify gateway container
dev-shell:
	$(COMPOSE_DEV) exec gateway sh
