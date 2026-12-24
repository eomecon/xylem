# CLI

## 一个命令，走完最后一公里

每个 agent 的配置方式不同：有的要改 toml，有的要改 json，有的要改 yaml。换一次模型，要翻好几份文档。

`xylem` 把这些收成一条命令。无参数打印帮助，子命令负责网关与 Agent 配置：

```text
xylem serve [--addr :10178]              前台启动网关，不写状态（开发用，默认 :10178）
xylem gateway [--addr :10178]            后台启动同一个网关；打印地址、pid、日志路径后返回（开发机自用）
xylem gateway start [--addr :10178]      同上
xylem gateway stop                       停止记下的本机网关
xylem gateway reload                     让记下的本机网关重新读取配置，不换进程
xylem gateway restart [--addr :10178]    停止后再启动；未在运行则失败，不会偷偷 start
xylem docker [--port 10178]              用本地镜像 docker run -d 启动网关（开发机自用；xylem gateway docker 相同）
xylem login [--gateway URL]              设备码登录：浏览器确认后 token 存到 ~/.xylem/tui/credentials.json
xylem agent init [--gateway URL] [--model M] [--force] [--timeout 5m] [--no-browser]
                                         superagent 装机：设备码登录后写 ~/.xylem/tui/agent.yaml（只含网关地址 + 令牌）
xylem migrate-data [--apply]             把旧 ~/.xylem 的文件分拣到客户端/服务端两个根（默认 dry-run）
xylem tui [--gateway URL]                交互式：选 Agent → 选模型 → 上下文压缩 → 预览并写入（无 token 时自动登录；--gateway 指定一次会记住，地址框可以粘贴）
xylem status                             网关状态、可用模型、各 Agent 当前配置
xylem agents                             支持的 Agent 与安装检测结果
xylem bili [status|deploy|stop]          上下文压缩（billion-context）的探测 / 部署 / 停止（不内置进二进制）
xylem setup --agent claude,codex \
            --model auto|provider:model \
            [--gateway URL] [--token TOKEN] [--dry-run] [--yes] [--compress auto|off]
xylem lang [zh|en]                       查看 / 设置界面语言
xylem version [--check|--no-check]       打印版本；--check 只检查，不升级也不重启
xylem update [gateway] [2.10.2|v2.10.2]  升级二进制。gateway 和版本号可以任意顺序
xylem upgrade [gateway] [2.10.2|v2.10.2] 同 update
```

## 启动网关

`xylem serve` 在前台跑，不写状态。开发和调试用这条，终端要留着。

`xylem gateway` 启动同一个网关，放到后台。`xylem gateway start` 与它相同。父进程打印监听地址、pid 和日志路径，然后退出。状态文件里的 pid 是正在听端口的那个进程。日志追加到客户端目录的 `gateway.log`。客户端目录按这个顺序决定：`XYLEM_CLIENT_DIR`、`XYLEM_CONFIG_DIR`、`~/.xylem/tui`。

端口已经被占用时，命令会说明是哪个端口并退出。已有进程和容器保持原样。记下的本机网关仍在运行时，再 `start` 会失败，不会起第二个进程。

`xylem gateway stop` / `reload` / `restart` 只动状态文件里记下的本机进程：pid 要活着，命令行要对得上。对不上就报错，不扫端口、不杀别的进程、不动容器。`reload` 向该进程发 `SIGHUP`，网关重读 `config.json` 和模型表，进程号不变；配置坏了就继续用内存里的旧配置。`restart` 先停再拉起，用来换二进制；网关没在跑时失败，不会改成 `start`。前台 `xylem serve` 不写状态文件，要对它热加载就给那个 pid 发 `SIGHUP`。Windows 没有 `SIGHUP`，`reload` 会失败并提示改用 `restart`。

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

选完 Agent 与模型后还有一个「上下文压缩」阶段，只显示本机是否已部署 billion-context，并根据结果决定这次写入走压缩还是直连；详见[上下文压缩（billion-context）](#上下文压缩billion-context)。

## setup

| 参数 | 说明 |
|---|---|
| `--agent` | `claude`、`codex`、`opencode`、`omp`，可逗号分隔同时处理 |
| `--model` | `auto`、模型名或 `provider:model` |
| `--gateway` | 网关地址，默认 `http://127.0.0.1:10178` |
| `--token` | 设备 token；缺省读 `XYLEM_TOKEN` / `XYLEM_API_KEY` / `~/.xylem/tui/credentials.json`，都没有时自动走设备登录 |
| `--dry-run` | 只打印将要写入的内容；凭据值会脱敏成 `***` |
| `--yes` | 不询问确认 |
| `--compress` | `off`（默认）或 `auto`；`auto` 探测到已部署的压缩代理时改走压缩链路 |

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

**`--compress off|auto`**（默认 `off`，行为与以前完全一致）：`auto` 会先探测上下文压缩代理
（见下一节），探到已部署就把写入给 Agent 的 base URL 换成压缩链路，探测不到就按直连写入并打一行提示。
`--dry-run` 预览里会多一行，写明这次走的是压缩还是直连。

## 上下文压缩（billion-context）

上下文压缩由外部运行时 [billion-context](https://github.com/ranxianglei/billion-context)（命令名 `bili`）提供，
**不内置进 xylem 二进制，也不在网关启动时部署**。它只在 `xylem tui` 与 `xylem bili` 里以外部进程方式
探测和部署。

为什么放在这里做：压缩发生在**网关路由之前**。Agent 的 base URL 指向 bili 的 `/bili/` 前缀，
形如 `http://127.0.0.1:8787/bili/http://127.0.0.1:10178`，bili 把压缩后的请求转给网关；
厂商凭据仍然只交给网关，bili 不解析也不替换它。

### `xylem tui` 的新阶段

选完模型后会多一个「上下文压缩」阶段，它**只显示探测结果**，不让你选开或关：

| 显示 | 含义 | 接下来的行为 |
|---|---|---|
| `已复用 8787` + 版本 + endpoint | 本机已有共享 bili 实例（`127.0.0.1:8787`） | 本次写入走压缩 |
| `已自建 18790` + 版本 + endpoint | xylem 自管的实例（`127.0.0.1:18790`）在跑 | 本次写入走压缩 |
| `未部署` | 两个端口都没有实例 | 直连；若 `bili` 与 `node` 都在 PATH 上，底部出现 `d 部署`，按 `d` 会执行 `xylem bili deploy --own`，回来后重新探测 |

`Enter` 继续（直连或压缩按探测结果决定），`Esc` 也继续并明确走直连。运行时缺失时只提示、不提供部署动作。
任何探测失败（超时、端口不通）都按 `未部署` 处理，不会卡住界面。

**设计约束：`tui-gateway` 里永远只记直连地址。** 代理地址只在写入 Agent 配置时由
`ProxyGatewayURL` 派生一次，绝不落盘到 `tui-gateway`，也不参与 `Health()` / `Models()` 探测。
下一次 `xylem tui` 仍然连网关本身，而不是连 bili。改这条之前先想清楚：一旦把代理地址写进记录，
再想从压缩回退直连就要手改文件。

### `xylem bili status|deploy|stop`

```bash
xylem bili status                      # 只读：mode（reuse/own/absent）、origin、version，以及两个端口各自状态
xylem bili deploy [--dry-run] [--own] [--gateway URL] [--window N]
xylem bili stop [--dry-run] [--purge]
```

- `status`：只探测，不启动、不停止、不写文件。每次都探两个端口，分两行报 `shared:`（`127.0.0.1:8787`）与
  `own:`（`127.0.0.1:18790`），各自 `absent` 或 `up <版本>`——因为复用优先的路由下，只看 `mode: reuse`
  会看不见正在跑的自建实例。随后一行 `routing:` 说明 Agent 实际会走哪一个（reuse 优先）。自建配置存在时再报
  一行 `window:`，写明已声明的 `context`，或者明确说「未声明」。`mode:` / `origin:` / `version:` 三行保持
  原取值，给解析输出的脚本用。
- `deploy`：先探测 8787；**只要共享实例在跑就直接报「复用」并退出 0，不写任何文件、不启停任何东西**。
  没有共享实例时才写自建实例的配置并注册服务（见下）。`--own` 跳过 8787 探测，强制部署自建的 18790 实例，
  用来在共享实例存在的机器上仍要一份独立配置的场景。`--gateway` 指定 Agent 要连的网关，其 origin 会成为
  窗口声明的 key；默认取 `XYLEM_GATEWAY_URL`，否则 `http://127.0.0.1:10178`。`--window N` 直接声明
  这个上下文窗口，跳过 `/v1/models` 探测与本地模型表——网关和模型表都不认识所选模型时的兜底。
- `stop`：只停 xylem 自管的 `xylem-bili` 服务（Linux `systemctl --user stop` + `disable`；macOS `launchctl bootout`）。
  **绝不出现指向 8787 或 `billion-context.service` 的启停命令。** `--purge` 额外删除单元文件与自建实例的配置。
- `--dry-run`：`deploy` 与 `stop` 支持。只打印将要写入的文件内容与将要执行的命令，不落盘、不执行。
  `status` 本身只读，带上它也不会有任何写入。

**会改状态的命令**：`deploy`（无 `--dry-run`）与 `stop`（无 `--dry-run`）会写文件、注册服务、启停进程。

### 自建实例的落点

| 平台 | 服务 | 配置文件 |
|---|---|---|
| Linux | `systemd --user` 单元 `xylem-bili`（`~/.config/systemd/user/xylem-bili.service`） | `~/.config/billion-context/xylem.json`（端口 18790） |
| macOS | `~/Library/LaunchAgents/com.xylem.bili.plist` | 同上 |
| Windows | **不自动部署**，只打印手动命令并以退出码 1 结束 | 同上 |

单元里的 `ExecStart` 是找到的 `bili` 绝对路径加 `start -c xylem`；`Environment=PATH` 只放
`dir(node)`、`dir(bili)` 与 `/usr/local/bin:/usr/bin:/bin`，**不收编调用者的整条 PATH**——否则 nvm 换版本后单元即废。

自建实例会往自己的配置里写窗口声明：

```json
{ "providers": { "http://127.0.0.1:10178": { "models": { "xylem-auto-1.1": { "context": 131072 } } } } }
```

- `providers` 的键是**上游** URL，也就是网关，不是 bili 自己的端口。写成 `:8787` / `:18790` 会匹配不到任何请求，
  属于 route-miss，声明静默失效。
- `context` 取「网关模型列表里最小的已知窗口」与「模型表 `auto` 行（`xylem models` 里那条）」两者的较小值。
  网关没给 `context_length` 的条目先用本地模型表补上，否则只按名字注册的 provider 会让声明静默消失。
  之所以还要和模型表 `auto` 行取较小值：某个可路由模型如果两边都查不到窗口（例如网关别名
  `gemini-helium`），它会被排除在最小值之外，单看模型列表的 min 就会**偏高**；模型表 `auto` 行正是对这个
  下界的保守声明，取较小值才和 `xylem models` 显示的数字一致。`--window N` 优先于两者。
- 解析不到窗口的可路由模型不会被悄悄丢掉：`deploy` 会列出它们并说明「声明的数字是可能偏高的下界」。
  这类模型无法证明满足任何上界，所以宁可警告也不假装下界精确。
- 完全解不出窗口时，`deploy` 会打一行明确警告并提示 `--window N`，不再静默跳过：否则 bili 会退回自己的
  兜底窗口，压缩触发点就错位了。
- **复用 8787 时一律不写声明**：那是别的进程的共享配置，改它会影响到使用者之外的会话。

自建实例用独立会话库：配置里写 `sessions.dir = ~/.local/share/billion-context/sessions-xylem`
（遵循 `XDG_DATA_HOME`）。与 8787 共用 `sessions` 目录是 bili 支持的行为，但它自己的文档警告两个进程
分别走同一批 session alarm（split-brain contest），真实部署里也确实出现了 `live foreign writer pid …`。
已有的自建配置会在下次 `deploy` 时补上这个键，其余键原样保留；`~/.config/billion-context/billion-context.json`
（8787 的配置）永远不动。

### 其他 Agent 怎么接

xylem 只接管它自己的 5 个 Agent（Claude Code / Codex CLI / OpenCode / omp / Hermes Agent），方式是改写它们的
base URL。其他 Agent 有两种接入方式，都由 bili 自带能力或用户手动完成，xylem 不做：

1. **能改 base URL 的**（OpenAI / Anthropic 兼容客户端）：把 base URL 指向
   `http://127.0.0.1:8787/bili/<原来的上游 URL>`，前缀里嵌完整绝对 URL。
2. **不能改 base URL 的**（部分 IDE 类客户端）：用 bili 的 launcher（`bili <client>`），它会设置 `HTTPS_PROXY`
   并让客户端信任 bili 的 CA（Linux/macOS 为 `~/.local/share/billion-context/ca/root-ca.pem`）。
   这种模式下只有写进 `mitm.domains` 白名单的域名会被压缩，其余流量盲透传。

通用原理与各客户端细节见 bili 自己的文档；xylem 只管上面那 5 个。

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