# CLI

## 一个命令，走完最后一公里

每个 agent 的配置方式不同：有的要改 toml，有的要改 json，有的要改 yaml。换一次模型，要翻好几份文档。

`xylem` 把这些收成一条命令。无参数打印帮助，子命令负责网关与 Agent 配置：

```text
xylem serve [--addr :10178]              前台启动网关，不写状态（开发用，默认 :10178）
xylem gateway [--addr :10178]            后台启动同一个网关；打印地址、pid、日志路径后返回（开发机自用）
xylem docker [--port 10178]              用本地镜像 docker run -d 启动网关（开发机自用；xylem gateway docker 相同）
xylem login [--gateway URL]              设备码登录：浏览器确认后 token 存到 ~/.xylem/tui/credentials.json
xylem agent init [--gateway URL] [--model M] [--force] [--timeout 5m] [--no-browser]
                                         superagent 装机：设备码登录后写 ~/.xylem/tui/agent.yaml（只含网关地址 + 令牌）
xylem migrate-data [--apply]             把旧 ~/.xylem 的文件分拣到客户端/服务端两个根（默认 dry-run）
xylem tui [--gateway URL]                交互式：选 Agent → 选模型 → 预览并写入（无 token 时自动登录；--gateway 指定一次会记住，地址框可以粘贴）
xylem status                             网关状态、可用模型、各 Agent 当前配置
xylem agents                             支持的 Agent 与安装检测结果
xylem setup --agent claude,codex \
            --model auto|provider:model \
            [--gateway URL] [--token TOKEN] [--dry-run] [--yes]
xylem lang [zh|en]                       查看 / 设置界面语言
xylem version [--check|--no-check]       打印版本；--check 只检查，不升级也不重启
xylem update [gateway] [2.10.2|v2.10.2]  升级二进制。gateway 和版本号可以任意顺序
xylem upgrade [gateway] [2.10.2|v2.10.2] 同 update
```

## 启动网关

`xylem serve` 在前台跑，不写状态。开发和调试用这条，终端要留着。

`xylem gateway` 启动同一个网关，放到后台。父进程打印监听地址、pid 和日志路径，然后退出。状态文件里的 pid 是正在听端口的那个进程。日志追加到客户端目录的 `gateway.log`。客户端目录按这个顺序决定：`XYLEM_CLIENT_DIR`、`XYLEM_CONFIG_DIR`、`~/.xylem/tui`。

端口已经被占用时，命令会说明是哪个端口并退出。已有进程和容器保持原样。

`xylem docker` 和 `xylem gateway docker` 用本地镜像执行 `docker run -d`，命令会返回。端口被占，或者容器名已经存在，命令就退出。已有容器保持原样。

这两个子命令的定位是**开发机自用**：它们用宿主 uid 和 `XYLEM_HOME` / `XYLEM_PORT` 起一个本地网关，
不读 `deploy/env/*.env`，也不做正式部署需要的属主 / 端口归属 / 版本一致性校验。
正式环境一律用 `make deploy`（读清单、三条铁律、失败回滚），见 [`docs/dev/deploy.md`](../dev/deploy.md)。

Windows 上可以后台启动。更新时如果读不到进程的命令行，就不会按 pid 去结束进程，只升级二进制，并说明要手动重启。

## login

设备码登录（OAuth device flow 形态）：客户端申请设备码，浏览器打开确认页点「允许」，
网关签发一台设备一个 token，存到 `~/.xylem/tui/credentials.json`（权限 600）。

```bash
xylem login                       # 默认连 http://127.0.0.1:10178，自动打开浏览器
xylem login --gateway http://192.168.1.10:10178
```

终端会打印确认地址和设备码；无人值守机器上没有浏览器时，手动打开打印出的 URL 即可。
token 90 天有效，网关重启不失效（存在配置目录的 `auth_tokens.json`，权限 0600），可在控制台撤销。

**不需要任何人手填密钥**：本机进程（127.0.0.1）直接信任；远程或容器场景跑一次
`xylem login`，之后所有命令自动带上 token。

## agent init

superagent 的装机命令（`xylem agent`，单数；复数 `xylem agents` 管的是第三方编码 agent
的检测与安装，两者不是一回事）。

```bash
xylem agent init                                  # 默认连 http://127.0.0.1:10178
xylem agent init --gateway http://192.168.1.10:10178 --model xylem-auto-1.1
```

流程：申请设备码 → 打印验证 URL 与用户码 → 轮询取 token → 写 `~/.xylem/tui/agent.yaml`（权限 0600）。

| 参数 | 说明 |
|---|---|
| `--gateway` | 网关地址，默认 `http://127.0.0.1:10178` |
| `--model` | 默认模型；留空则交给网关智能选型 |
| `--force` | 覆盖已存在的 `agent.yaml`（默认拒绝覆盖，且在申请设备码之前就拒绝） |
| `--timeout` | 等待授权的最长时间，默认 `5m`，且不超过设备码有效期（10 分钟） |
| `--no-browser` | 不自动打开浏览器 |

写出的文件只有四个字段：

```yaml
gateway: http://127.0.0.1:10178
token: <网关签发的设备 token>
model: xylem-auto-1.1
created_at: 2026-12-10T00:10:30Z
```

**硬约束**：`agent.yaml` 里出现厂商密钥字段（`api_key` / `secret` / `sk-` 前缀的值，含嵌套与列表）
时，加载直接报错退出——agent 只持 gateway token，不持厂商密钥。

## tui

| 参数 | 说明 |
|---|---|
| `--gateway` | 网关地址。指定一次会记住，下次可省略；再指定就修改。地址框可以粘贴 |

`xylem tui` 把记住的地址写在客户端目录的 `tui-gateway`（权限 0600）。客户端目录依次是 `XYLEM_CLIENT_DIR`、`XYLEM_CONFIG_DIR`、`~/.xylem/tui`。这个文件不写进 `config.json`，也不写进 `credentials.json`。客户端目录写不进去时（目录属于别的用户、只读挂载、容器里）只打印一行警告，这次用的地址不算记住，TUI 照常打开——`--gateway` 和地址框里手输的地址都是这样。

没写过 `--gateway`、也没有记住的地址时，用 `XYLEM_GATEWAY_URL`，否则 `http://127.0.0.1:10178`。这两种默认不会写入 `tui-gateway`。环境变量不会改掉已经记住的地址。`http://host:10178` 和 `host:10178` 记成同一个地址。空地址，或规范化之后不是 http/https 的地址，不会写入，TUI 也不会打开。

启动时打印一行正在使用的地址。连接失败时地址框可以输入，也可以粘贴；粘贴里的换行会去掉，不会因此自动连接，仍要按回车。空输入回车还是连默认地址，不把默认地址写入记录。确认了一个新的合法地址才会改记录；连接失败不会抹掉上一次已经记住的合法地址。例如 `http://192.168.1.10:10178`，或直接 `xylem tui --gateway http://host:10178`。

## setup

| 参数 | 说明 |
|---|---|
| `--agent` | `claude`、`codex`、`opencode`、`omp`，可逗号分隔同时处理 |
| `--model` | `auto`、模型名或 `provider:model` |
| `--gateway` | 网关地址，默认 `http://127.0.0.1:10178` |
| `--token` | 设备 token；缺省读 `XYLEM_TOKEN` / `XYLEM_API_KEY` / `~/.xylem/tui/credentials.json`，都没有时自动走设备登录 |
| `--dry-run` | 只打印将要写入的内容 |
| `--yes` | 不询问确认 |

写入位置：

| Agent | 文件 | 写入内容 |
|---|---|---|
| Claude Code | `~/.claude/settings.json` | `ANTHROPIC_BASE_URL`、`ANTHROPIC_MODEL`、`CLAUDE_CODE_MAX_CONTEXT_TOKENS` |
| Codex CLI | `~/.codex/config.toml` | `model_provider`、`model`、`[model_providers.xylem]` |
| OpenCode | `~/.config/opencode/opencode.json(c)` | `model = xylem/<模型>`、`providers.xylem`（package / baseURL / models） |
| omp | `~/.omp/agent/models.yml` + `config.yml` | `providers.xylem`（api / baseUrl / models）、`modelRoles.default = xylem/<模型>` |
| Hermes Agent | `~/.hermes/config.yaml` + `.env` | `providers.xylem`（api / key_env / `extra_headers.User-Agent: hermes-agent`）、`model.provider=xylem`、`base_url`、`default`（key 写 `.env`） |

两者写入前都会备份为 `*.bak-<时间戳>`。写入 Codex 配置后，若检测到 app-server 早于配置修改时间，
会先 SIGTERM 让其重启（否则 TUI 读到的是旧 provider 列表）。

## models

窗口、输出上限与图像能力不在这里维护，而是从 [models.dev](https://models.dev/api.json) 同步：
上游按厂商/中转站分别列了同一模型的限制，同步时每个模型取一条权威值——有厂商自己的条目就用厂商的，
否则取多数中转站一致的值（单个异常值不会带偏）。仓库里不再存这张表：

```bash
xylem models                    # 列出本地表（空则自动拉一次）
xylem models sync               # 从 models.dev 拉取 → ~/.xylem/tui/models.json
xylem models sync --from URL    # 指定其他来源（自建分发 / 固定快照）
```

- 新增模型是上游数据变化：`xylem models sync` 一次即可，无需改代码或重新打包
- 查找顺序：精确名优先；带厂商前缀的名字（`coding-zhipu/glm-5.3`）按最后一段匹配，网关里怎么标都能命中
- 只取众多个模型的家族名（厂商前缀、`:free`/`@eu` 之类的尾巴会被剥掉），单家中转站独有的别名不收，避免表里塞满噪声
- 上游带 `name` 时会写进 `display`：`setup` / 网关目录为空时自动补进配置，不用手写人类可读名
- `setup` 取窗口值时：网关目录中该模型的值 > 本地表；本地表只补充未知的模型
- 没网又没同步过：不写窗口参数（不乱猜），联网后 `xylem models sync` 即可补齐
- `--model auto` 一律不写窗口（Claude Code 会移除 `CLAUDE_CODE_MAX_CONTEXT_TOKENS`，omp 不写 `contextWindow`），
  交给网关按请求决定，避免选了别的模型后还带着旧窗口

## Agent 安装与更新

`xylem agents` 会同时比较本机版本与上游最新版本（Claude Code / Codex 查 npm registry，
OpenCode / omp 查 GitHub Releases）：

```text
claude   Claude Code  ✓ 2.1.337
opencode OpenCode     ↑ 可更新 → 2.4.5
```

- TUI 中在 Agent 列表按 `Enter`：未安装或可更新时先执行安装脚本，完成后自动回到列表并继续选模型
- 无提示安装：`xylem agents --install opencode`；加 `--dry-run` 只打印将执行的命令

| Agent | Linux / macOS / WSL | Windows |
|---|---|---|
| Claude Code | `curl -fsSL https://claude.ai/install.sh \| bash` | `irm https://claude.ai/install.ps1 \| iex` |
| Codex CLI | `curl -fsSL https://chatgpt.com/codex/install.sh \| sh` | `powershell -ExecutionPolicy ByPass -c "irm https://chatgpt.com/codex/install.ps1 \| iex"` |
| OpenCode | `curl -fsSL https://opencode.ai/v2/install \| bash` | 桌面版：`https://opencode.ai/docs/#desktop` |
| omp | `curl -fsSL https://omp.sh/install \| sh` | `irm https://omp.sh/install.ps1 \| iex` |
| Hermes Agent | `curl -fsSL https://hermes-agent.nousresearch.com/install.sh \| bash` | `iex (irm https://hermes-agent.nousresearch.com/install.ps1)` |

## 更新

```bash
xylem version              # 终端里发现新版本：按 Enter 更新，其他输入跳过
xylem version --check      # 只检查，不升级，也不重启
xylem version --no-check   # 跳过检查
xylem update               # 有更新才换二进制，并重启已记录且仍在运行的网关。已是最新则停止，不重启
xylem upgrade              # 同 update
xylem update gateway       # 二进制升到最新（已是最新就不再下载），然后重启仍在运行的已记录网关
xylem update 2.10.2        # 只接受这种三段版本。比当前新才下载。比当前旧就拒绝，不下载，不重启
xylem update v2.10.2       # 与 2.10.2 相同
xylem update gateway v2.10.2   # gateway 和版本号可以换顺序。目标就是当前版本时不下载，仍重启
```

- 只在 stdin 与 stdout 都是终端时提示；管道/CI 不会触发更新
- 升级方式：下载对应平台 `xylem_<os>_<arch>.tar.gz`，解包后覆盖当前可执行文件，旧版本保留为 `xylem.bak-<时间戳>`
- `xylem update` 和 `xylem upgrade` 做同一件事。不带参数时，有更新才换二进制并重启。升级成功后，若配置目录里的状态对得上一个仍在运行的网关，就只重启那一个：本机进程（包括 `xylem gateway` 放到后台的那个）换成新的后台进程，状态文件里的 pid 是新的监听进程；容器则用新的 Linux 二进制重建本地镜像，只重建记下的那个容器，而且那个容器要带 `xylem.gateway=1`。挂载、端口和用户不变
- `xylem update gateway` 先把二进制升到最新。已经是最新就不再下载，然后仍然重启状态文件里那个仍在运行的网关，让它用上当前二进制。本机走后台启动；容器重建本地镜像，只替换带 `xylem.gateway=1` 的那个容器
- 版本号只接受 `2.10.2` 或 `v2.10.2` 这种三段版本，可以和 `gateway` 换顺序。比当前新才下载替换。比当前旧就拒绝，不下载，不重启。指定了 `gateway` 且目标就是当前版本时，不下载，仍重启已记录且仍在运行的网关
- 没有状态，对不上，或没在跑：只处理二进制，不动网关，并说明需要手动重启。不会为了升级把没在跑的网关拉起来，也不会停止或删除别的容器
- 这两个名字会被拒绝：`xylem-gateway-gateway-1`、`xylem-kq-db`
- Windows 上读不到进程命令行，就不能确认 pid 是不是这个网关，所以不按 pid 结束进程。本机网关只升级二进制，并说明要手动重启。后台启动本身在 Windows 上仍然会做
- `xylem version --check` 不升级，也不重启
- 未知参数直接失败
- `XYLEM_NO_UPDATE_CHECK=1` 可完全关闭 `xylem version` 的检查
- 安装脚本的位置词 `update`（`scripts/install.sh`、`scripts/install.ps1`）可以和版本号、`gateway` 组合，例如 `update`、`update v2.10.2`、`update gateway`。不带 `gateway`、`docker`、`update` 时仍只装 CLI。`update` 表示装好对应版本的 CLI 之后执行 `xylem update gateway`；已经指定版本就把版本传进去。脚本自己不停止容器。`update` 不能和 `docker` 一起用。`XYLEM_INSTALL_DRY_RUN=1` 仍在下载和 docker 之前退出，并打印模式

## 数据目录与 migrate-data

CLI 写两类文件，按归属分成两个根，互不读对方的文件：

| 根 | 位置 | 文件 |
|---|---|---|
| 客户端 | `~/.xylem/tui`（`XYLEM_CLIENT_DIR`；旧覆盖 `XYLEM_CONFIG_DIR` 仍作用于它） | `credentials.json`、`tui-gateway`、`agent.yaml`、`models.json` |
| 服务端 | 部署清单的 `XYLEM_HOME`（`XYLEM_SERVER_DIR` 可覆盖） | `config.json`、`stats.jsonl`、`cooldown.json`、`auth_tokens.json` |

- 客户端目录不可写不影响服务端；服务端目录不可写时，只读命令照常能跑。
- 旧布局（文件都在 `~/.xylem` 根下）仍可读：新位置没有时回退读旧位置（只读），写入只写新位置；
  启动时会提示运行 `xylem migrate-data`。

```bash
xylem migrate-data            # dry-run：打印 源 → 目标 → 动作 对照表，不动磁盘
xylem migrate-data --apply    # 实际搬移；同名不覆盖，trajectory.jsonl / config.json.bak-* 只列出
```

迁移幂等，可重复跑。割接顺序（迁移 → 部署）见 [`docs/dev/deploy.md`](../dev/deploy.md)。

## 语言

```bash
xylem lang          # 显示当前语言与来源
xylem lang en       # 写入服务端配置目录的 config.json（清单的 XYLEM_HOME）
xylem --lang en status   # 只对本次命令生效
```

优先级：`--lang` > `XYLEM_LANG` > `config.language` > 系统语言。

## 参数优先级

网关地址：`--gateway` > `XYLEM_GATEWAY_URL` > `http://127.0.0.1:10178`

`xylem tui` 例外：`--gateway` > 已记住的地址（客户端目录里的 `tui-gateway`）> `XYLEM_GATEWAY_URL` > `http://127.0.0.1:10178`。指定一次会记住，下次可省略，再指定就修改。环境变量不覆盖已记住的地址。地址框可以粘贴。

设备 token：`--token` > `XYLEM_TOKEN` > `XYLEM_API_KEY` > `~/.xylem/tui/credentials.json`

本机（`127.0.0.1`）访问网关不需要 token；`XYLEM_AUTH_REQUIRE_LOCAL=1` 可强制本机也校验。