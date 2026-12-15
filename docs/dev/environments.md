# 两档环境 × 两种跑法

xylem-gateway 本机只分两档数据环境：**验证**（dev）和**正式**（prod）。每档都有两种跑法：
**本地二进制**（`make dev` / `make stable`，不碰 docker）和 **docker**（`make deploy` / `make dev-docker`）。
端口、数据目录、compose 项目名、镜像 tag 全部写在一处：`deploy/env/prod.env` 与 `deploy/env/dev.env`，
Makefile 和 compose 都从那里读，不再各自维护默认值。部署流程本身见 [`deploy.md`](deploy.md)。

一张表记住全部（数值就是清单里的值）：

|              | 本地二进制（不用镜像） | Docker（用镜像） |
|--------------|------------------------|------------------|
| **验证**     | `make dev`             | `ENV_FILE=deploy/env/dev.env make deploy`（旧名 `make dev-docker`） |
| **正式**     | `make stable`          | `make deploy`（旧名 `make stable-docker`） |

| 目标 | 跑法 | 端口 | 数据目录 | 镜像 tag / 项目名 |
|------|------|------|----------|-------------------|
| `make dev` | 本地 `./xylem serve`，改 `*.go` 自动重建重启 | gateway `10179` | `/data/xylem/dev` | — |
| `make dev-docker` | compose 验证栈（与 `make deploy` 同一条路径） | gateway `10179` | `/data/xylem/dev` | `xylem-gateway:dev`，项目 `xylem-verify` |
| `make stable` | 本地 `./xylem serve` | gateway `10178` | `/data/xylem/prod` | — |
| `make deploy` | compose 正式栈（与 `make stable-docker` 同一条路径） | gateway `10178` | `/data/xylem/prod` | `xylem-gateway:stable`，项目 `xylem-gateway` |

首次使用先建目录（要 root，一次即可）：`make bootstrap-dirs`。

---

## 验证（dev）——日常写代码、调试、验收

### `make dev`（最快，推荐日常用）

编译后本地跑，改 `*.go` 自动重建并重启进程。数据目录和端口从 `deploy/env/dev.env` 读。

```bash
make dev
# dev: http://localhost:10179  data=/data/xylem/dev  (watching *.go — Ctrl-C to stop)
```

- 打开 `http://localhost:10179/ui/`（落地页）/ `http://localhost:10179/ui/console/`（控制台）
- `Ctrl-C` 停。
- 数据目录靠 `XYLEM_HOME=/data/xylem/dev` 注入（`XYLEM_CONFIG_DIR` 仍然优先级最高）。
- `make tui` / `make status` 也走这个数据目录。

### `make dev-docker`（验证容器化产物）

构建 `xylem-gateway:dev` 镜像并起验证栈（端口 `10179`，独立 compose 项目 `xylem-verify`）。
它和 `make deploy` 走同一条路径（`ENV_FILE=deploy/env/dev.env make deploy`），同样跑三条铁律、同样记
`/data/xylem/dev/.last-good`。

```bash
make dev-docker
# 或：ENV_FILE=deploy/env/dev.env make deploy
```

配套：

```bash
make dev-logs            # 跟验证栈日志
make dev-shell           # 进验证栈容器
make dev-docker-down     # 停掉（数据保留）
```

---

## 正式（prod）

### `make deploy`（正式部署，唯一入口）

读 `deploy/env/prod.env`，构建并起正式栈（端口 `10178`，项目 `xylem-gateway`），
等健康后核三条铁律，成功记 `.last-good`，失败自动回滚。完整流程、回滚与历史入口退役表见
[`deploy.md`](deploy.md)。

```bash
make deploy
```

配套：

```bash
make stable-logs         # 跟正式日志
make stable-shell        # 进正式容器
make stable-restart      # 只重启进程，不重建镜像
make stable-docker-down  # 停掉（数据保留）
```

### `make stable`（不用容器时，本地跑正式数据）

本地二进制跑正式数据 `/data/xylem/prod`、端口 `10178`。因为 `10178` 平时被正式容器占着，
它会先检查端口：被占用就提示先 `make stable-docker-down`。

```bash
make stable
```

---

## 数据隔离要点

- **验证**用 `/data/xylem/dev`，**正式**用 `/data/xylem/prod`，两个目录互不重叠，都不在任何人的 home 下。
- 这两个目录只是**服务端根**（`config.json`、`stats.jsonl`、`cooldown.json`、`auth_tokens.json`）；
  客户端文件（`credentials.json`、`tui-gateway`、`agent.yaml`、`models.json`）在 `~/.xylem/tui`，
  见 [`deploy.md`](deploy.md)「两个数据根」。
- ⚠️ 不要把正式的配置、数据库或 token 复制进验证目录。
- 验证栈的 compose 项目名是 `xylem-verify`，正式是 `xylem-gateway`；
  两套容器、网络各自独立，可同时运行（`10179` 与 `10178` 并存）。
- 数据目录的属主必须是清单里的 `HOST_UID`（`1001`）；容器启动前会校验，不等就退出。
- 镜像是本机构建、本机使用，**不推 registry**。

---

## 常用工具目标（与运行无关）

```bash
make build           # 编译 ./app -> ./xylem
make check           # pre-commit 门禁（genroutes --check + build + vet + test）
make test            # 单测
make bootstrap-dirs  # 建 /data/xylem/{prod,dev}，属主取清单里的 HOST_UID
make e2e             # 容器化端到端（mock upstream，按需本地跑）
make vuln            # govulncheck 依赖扫描（按需本地跑）
make snapshot        # 交叉编译发布包到 dist/
make help            # 列出全部目标
```
