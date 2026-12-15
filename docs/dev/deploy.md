# 部署

正式和验证环境都只有一条部署路径：`make deploy`。
默认值只有一处——`deploy/env/<env>.env`；compose 缺变量就拒绝渲染，启动时再核三条铁律，不满足就退出。

## 一份清单

| 键 | prod（`deploy/env/prod.env`） | dev（`deploy/env/dev.env`） |
|---|---|---|
| `HOST_UID` / `HOST_GID` | `1001` / `1001` | `1001` / `1001` |
| `XYLEM_PORT` | `10178` | `10179` |
| `XYLEM_HOME` | `/data/xylem/prod` | `/data/xylem/dev` |
| `XYLEM_IMAGE` | `xylem-gateway:stable` | `xylem-gateway:dev` |
| `COMPOSE_PROJECT_NAME` | `xylem-gateway` | `xylem-verify` |

换机器、换目录、换 uid 只改这张表。Makefile 的 `dev` / `stable` / `tui` / `status`
也从同一份文件读端口和数据目录，不再各自维护默认值。
`XYLEM_VERSION` 和 `XYLEM_GIT_SHA` 不写在清单里：它们由 `make deploy` 在构建时从 git 算出来，
写进容器的 label，并参与下面的铁律校验。

首次在一台机器上部署，先建数据目录（要 root，一次即可）：

```bash
make bootstrap-dirs
# 等价于：
# sudo install -d -o 1001 -g 1001 /data/xylem/prod /data/xylem/dev
```

## `make deploy`

```bash
make deploy                 # 读 deploy/env/prod.env，走完整流程
make deploy FRESH=1         # 首次安装：失败时不回滚（路径相同）
make deploy SKIP_BUILD=1    # 不构建，直接起清单里的 tag（排障用）
ENV_FILE=deploy/env/dev.env make deploy   # 同一个流程，验证环境
```

流程固定为：

1. 读清单，算版本（`git describe`）与 git sha；
2. 预检：数据目录存在且属主等于 `HOST_UID`；端口占用者的 compose project 必须等于本环境 project；
3. `docker compose build`，打上 `xylem-gateway:<version>` 和清单里的 tag；
4. `docker compose up -d`；
5. 等 `:PORT/health` 返回 200（最多 60 秒，容器 exited 立即失败）；
6. 核三条铁律（见下）；
7. 成功：把本次镜像写进 `<XYLEM_HOME>/.last-good`，打印 version / sha / 数据目录 / 属主；
8. 失败：自动用 `.last-good` 里那次镜像重新 `up -d`，并说明失败原因；`.last-good` 只在成功时写。

`make stable-docker` / `make dev-docker` 是退役的旧名字，现在执行的就是同一条路径
（分别读 prod / dev 清单），保留只为不打断已有习惯。

## 三条铁律

启动即校验，不满足就退出，不许静默降级。

1. **属主**：挂载的数据目录 owner 必须等于 `HOST_UID`。
   容器里的 `deploy/entrypoint.sh` 会 `stat` 挂载点，不等就打印两者的 uid 和目录并退出；
   宿主侧的 `make deploy` 在起之前和起来之后各核一次。
   容器里不再有 `chown … || true`——chown 失败必须让容器起不来，而不是留下一堆别人的文件。
2. **归属**：端口已被占用时，占用者的 compose project 必须等于本环境的 `COMPOSE_PROJECT_NAME`，
   否则拒绝启动并说明被谁占用。别的项目（或非容器进程）占着端口时不会去抢。
3. **一致**：容器内 `xylem version` == 镜像 tag 的版本段 == 容器 label `xylem.version`；
   label `xylem.git-sha` 还要等于构建时的 HEAD。任何一项对不上都算失败。

## 回滚

- `make deploy` 成功时写 `<XYLEM_HOME>/.last-good`：`image=`、`version=`、`sha=`、`port=`、`data=`、`at=`。
- 任何一步失败（构建、up、健康、三条铁律）都会自动回到 `.last-good` 的镜像并等健康，然后以非 0 退出。
- 失败不会污染 `.last-good`：它只在全部校验通过后原子替换（先写临时文件再 `mv`）。
- `FRESH=1` 跳过自动回滚，供首次安装使用；路径和校验不变。

## 历史入口退役

| 入口 / 默认值 | 状态 | 替代 |
|---|---|---|
| 裸 `docker compose up` | **退役**。没有 env 文件时 compose 直接报缺 `COMPOSE_PROJECT_NAME` / `HOST_UID` 等，不再有任何回退默认值 | `make deploy` |
| `~/.xylem` 作为正式数据目录 | **退役**。正式数据在 `/data/xylem/prod`，验证在 `/data/xylem/dev` | `deploy/env/*.env` 的 `XYLEM_HOME` |
| `HOST_UID` / `HOST_GID` 的 `1000` 默认值 | **退役**。缺就失败，不再把文件写给别人 | `deploy/env/*.env` 的 `HOST_UID` / `HOST_GID` |
| `.env.example` / `.env` 作为第二份默认值 | **退役**（文件已删除） | `deploy/env/*.env` |
| `docker-compose.verify.yml`（空覆盖层） | **退役**（文件已删除） | `--env-file deploy/env/dev.env` |
| `make stable-docker` / `make dev-docker` | 保留为旧名字，内部走 `make deploy` 同一条路径 | `make deploy` |
| SurrealDB 统计投影 | **退役**（2.10.1）。网关只认文件账本；需要重新启用必须单独起库并显式配置，没有默认 endpoint，也没有 `XYLEM_SURREAL_*` 变量 | 文件账本（`stats.jsonl` / `cooldown.json`） |

`xylem gateway` 和 `xylem docker` 仍在，但只定位为**开发机自用**：它们用宿主 uid 和
`XYLEM_HOME`/`XYLEM_PORT` 起一个本地网关，不读 `deploy/env/*.env`，也不做本项目部署需要的
端口归属检查。`--help` 与 `docs/guide/cli.md` 已写明。正式部署一律 `make deploy`。

## 两个数据根

客户端与服务端按「归属主体」分成两个根，互不读写对方的文件：

| 根 | 位置 | 属主 | 文件 |
|---|---|---|---|
| 客户端 | `~/.xylem/tui`（`XYLEM_CLIENT_DIR` 可改） | 使用者本人 | `credentials.json`、`tui-gateway`、`agent.yaml`、`models.json` |
| 服务端 | 清单里的 `XYLEM_HOME`（`XYLEM_SERVER_DIR` 可改） | `HOST_UID` | `config.json`、`stats.jsonl`、`cooldown.json`、`auth_tokens.json` |

- 客户端目录不可写不影响服务端；服务端目录不可写时，CLI 的只读命令照常能跑。
- 旧文件还留在 `~/.xylem` 根下时，读取会回退到旧位置（只读），写入一律写新位置；
  启动时打一行「数据在旧位置，运行 `xylem migrate-data` 迁移」。

### 割接顺序

```bash
xylem migrate-data            # dry-run：打印 源 → 目标 → 动作 对照表，不动磁盘
xylem migrate-data --apply    # 真正搬移；同名文件不覆盖，遗留文件只列出
make deploy                   # 部署（见下）
```

迁移命令幂等：重跑只会列出仍然存在的同名冲突和遗留文件。`trajectory.jsonl`、
`config.json.bak-*` 这类旧文件不搬，确认后可删。

## 部署只认镜像和清单

**部署只认发布镜像 + 清单；工作目录里的 compose/代码版本不参与。** 报告里的 git sha
就是证据：`make deploy` 在构建时把 sha 与版本写进容器 label，起来后逐项核对，
打印的 `git sha` / `image` / `env` 就是这次真正跑起来的东西。

## 排障

```bash
make stable-logs                  # 正式栈日志（entrypoint 的拒绝原因也在这里）
make stable-shell                 # 进容器
make stable-docker-down           # 停掉（数据保留）
docker compose --env-file deploy/env/prod.env config   # 看最终渲染结果
```

- 端口被别的东西占着：`ss -ltn | grep :10178`，再 `docker ps --filter publish=10178` 看归属。
- entrypoint 报属主不符：`sudo chown -R 1001:1001 /data/xylem/prod`（只做一次，别让容器自己 chown）。
- 版本对不上：镜像不是这次构建出来的，重跑 `make deploy`，不要绕过入口手工 `up`。
