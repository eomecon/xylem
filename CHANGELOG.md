# Changelog

<p align="right">
  <img alt="简体中文" src="https://img.shields.io/badge/%E7%AE%80%E4%BD%93%E4%B8%AD%E6%96%87-%E2%9C%93-2f81f7?style=flat-square">
  <a href="docs/en/CHANGELOG.md"><img alt="English" src="https://img.shields.io/badge/English-%E2%86%92-6e7781?style=flat-square"></a>
</p>

本文件记录对外可见的变更。格式参考 [Keep a Changelog](https://keepachangelog.com/zh-CN/1.1.0/)。
版本号自 2.6.0 起是三段式 `MAJOR.MINOR.PATCH`，遵循 [SemVer](https://semver.org/lang/zh-CN/)；
值得单独成版的改动才发版本（依赖升级、CI、文档、代码整理这类攒进下一个版本）。
详见 [`docs/dev/release.md`](docs/dev/release.md)。

## [2.10.4] - 2026-12-24

### 新增
- **本机网关支持 `start` / `stop` / `reload` / `restart`。** `xylem gateway` 无子命令仍后台启动；`start` 与它相同。`stop` / `reload` / `restart` 只动 `gateway-run.json` 里记下的本机进程，命令行对不上就不发信号。`reload` 发 `SIGHUP`，网关重读 `config.json` 和模型表，进程不换；坏配置保持旧内存。`restart` 先停再拉起，未在运行则失败。前台 `xylem serve` 收到 `SIGHUP` 同样热加载。Windows 上 `reload` 失败并提示改用 `restart`。`xylem docker` 与 `make deploy` 不变。

### 修复
- **添加模型后控制台和接口不再整站卡住。** 原先请求在整个上游调用（含流式）期间一直握着注册表读锁，同时又二次申请同一把读锁；这时 `AddModel` 去拿写锁，写锁一排队，后续读锁全部堵住，形成死锁。现在路由只在短锁内做快照，上游 I/O 期间不再持锁，进行中的请求不会挡住配置写入。

## [2.10.3] - 2026-12-23

### 新增
- **`xylem bili status|deploy|stop`**：上下文压缩（billion-context，命令 `bili`）的探测、部署与停止。`status` 只读探测 `127.0.0.1:8787`（共享实例）与 `127.0.0.1:18790`（xylem 自建），报 `reuse`/`own`/`absent` 加版本。`deploy` 在共享实例已在运行时直接复用、不写任何文件；否则用独立配置 `~/.config/billion-context/xylem.json` 在 18790 注册 `xylem-bili`（Linux `systemd --user`、macOS launchd、Windows 只打印手动命令），并在自建实例的配置里声明 `providers["http://127.0.0.1:10178"].models["xylem-auto-1.1"].context`（取自动选型下最小的已知窗口）。`stop` 只停 `xylem-bili`，绝不触碰 8787 的共享实例。`deploy` 与 `stop` 都支持 `--dry-run`（只打印不执行）；`deploy --own` 强制部署自建实例；`stop --purge` 额外删除单元文件与自建配置。
- **`xylem tui` 新增「上下文压缩」阶段**：选完模型后显示 bili 是否已部署（`已复用 8787` / `已自建 18790` / `未部署`，带版本与 endpoint），已部署即让本次写入走压缩链路；未部署且有 `node` + `bili` 时可按 `d` 触发 `xylem bili deploy --own` 并重新探测，否则只提示并直连。自建实例在跑时还会顺带刷新窗口声明，结果以 `window: declared …` / `window: unchanged` / 一行 warn 显示，失败不阻断继续。
- **`xylem setup --compress off|auto`**：默认 `off`，与以前完全一致；`auto` 在探测到已部署的压缩代理时把写入给 Agent 的 base URL 换成 `/bili/` 前缀，探测不到就按直连写入并提示。
- **`xylem bili deploy --window N`**：直接声明这个上下文窗口，跳过 `/v1/models` 探测与本地模型表。网关和模型表都不认识所选模型时的兜底。
- **控制台按最近请求判缓存，命中接不上时直接告警**：统计原来只给累计 `hit_rate`，累计值被修复之前的流量稀释，看不出现状。现在每个厂商/模型多给一份内存滚动窗口：`recent_requests` / `recent_prompt_tokens` / `recent_cached_in` / `recent_cache_write` / `recent_hit_rate`，以及带会话头的请求占比 `header_rate`；累计字段照旧。窗口里请求数 ≥ 20、prompt 累计 ≥ 10 万 token，且确实有缓存计数时才判：OpenCode 中继（provider 名或 base URL 落在 `opencode.ai`）命中率 < 90% 且无会话头的请求占一半以上 → `warning: session_header`；其余厂商命中率 < 60% → `warning: low_hit`。控制台把告警、告警文字和每条请求的 `session_header` 一起显示，不用再猜命中率为什么是 0。

### 变更
- **`setup --dry-run` 预览对凭据值脱敏**（安全）：预览会把目标配置整份打印，其中可能包含上次写入的 `ANTHROPIC_AUTH_TOKEN` / `api_key` 等明文。现在键名像凭据的字段（`*token`、`*_key`、`*secret`、`*password`、`authorization` 等，忽略大小写与 `-`/`_`）的值一律替换为 `***`，并在末尾说明隐藏了几处；长度不足 6 的值（如 `key: "on"`）保持原样，`Authorization: Bearer <token>` 只遮 token 保留 scheme。**只影响预览，实际写入保留原值。**
- **部署只有一条路径 `make deploy`**：读 `deploy/env/<env>.env` → 构建 → 打 `<version>` 与 `stable` 两个 tag → `compose up -d` → 等 `/health` → 核三条铁律 → 成功把本次镜像写进 `<XYLEM_HOME>/.last-good`，任一步失败自动用 `.last-good` 回滚并说明原因。`FRESH=1` 供首次安装跳过回滚，`SKIP_BUILD=1` 供排障，路径与校验都不变。`make stable-docker` / `make dev-docker` 保留为旧名字，内部走同一条路径。
- **一份清单 `deploy/env/prod.env` 与 `deploy/env/dev.env`**：写死 `HOST_UID`、`HOST_GID`、`XYLEM_PORT`、`XYLEM_HOME`、`XYLEM_IMAGE`、`COMPOSE_PROJECT_NAME`（prod 1001/1001/10178/`/data/xylem/prod`/`xylem-gateway:stable`/`xylem-gateway`，dev 1001/1001/10179/`/data/xylem/dev`/`xylem-gateway:dev`/`xylem-verify`）。compose 与 Makefile 都从这里取，缺一项就失败。新增 `make bootstrap-dirs` 一次性建目录并设属主。
- **启动即校验三条铁律**：容器 entrypoint 校验挂载目录属主等于 `HOST_UID`、容器内 `xylem version` 等于构建时写入的版本，不满足就打印两者的 uid/版本并退出；`make deploy` 另外校验端口占用者的 compose project 属于本环境，以及容器内版本 == 版本 tag == `xylem.version` label、`xylem.git-sha` label == 构建时的 HEAD。
- **客户端与服务端分成两个数据根**：`ClientDir()` 默认 `~/.xylem/tui`（`XYLEM_CLIENT_DIR` 覆盖，旧的 `XYLEM_CONFIG_DIR` 只作用于它），放 `credentials.json`、`tui-gateway`、`agent.yaml`、`models.json`；`ServerDir()` 取部署清单的 `XYLEM_HOME`（`XYLEM_SERVER_DIR` 可覆盖），放 `config.json`、`stats.jsonl`、`cooldown.json`、`auth_tokens.json`。客户端目录不可写不影响服务端；服务端目录不可写时只读命令照常能跑。
- **`xylem migrate-data [--apply]`**：默认 dry-run，打印 源 → 目标 → 动作 对照表；`--apply` 才动磁盘。同名文件不覆盖，`trajectory.jsonl`、`config.json.bak-*` 等遗留文件只列出。幂等，可重复跑。
- **旧布局仍可读**：新位置没有时回退读 `~/.xylem` 根下的旧文件（只读），写入只写新位置；启动时打一行提示运行 `xylem migrate-data`。
- **正式数据不再挂在别人 home 下**：prod 用 `/data/xylem/prod`，dev 用 `/data/xylem/dev`；`make dev` / `make tui` / `make status` / `make stable` 都跟着改，端口仍在 10179 / 10178。
- **`xylem gateway` / `xylem docker` 标为开发机自用**：`--help`、`cmd.long` 与 `docs/guide/cli.md` 写明正式部署用 `make deploy`；两个命令本身仍按宿主 uid 与 `XYLEM_HOME`/`XYLEM_PORT` 工作。
- **镜像版本号写对**：Dockerfile 的 `-ldflags` 指向 `internal/version.Version`（原来指向不存在的符号），容器内 `xylem version` 与 tag 版本一致。
- **容器显式两个根**：`XYLEM_HOME`（服务端根）与 `XYLEM_CLIENT_DIR` 都写进 compose 和 `xylem docker`，客户端根不再落在挂载目录里。
- **`make deploy` 自证**：结束打印 env 文件、镜像 tag、git sha、数据目录与属主；部署只认发布镜像与清单，工作目录里的 compose/代码版本不参与。
- **分发只走 GitHub Releases**：两个安装脚本删掉 `--repo` 参数与按地区自动选源的整段（原来 `ipinfo.io` 判定 `CN` 时默认走 Gitee），只从 `https://github.com/eomecon/xylem/releases` 下载；`XYLEM_VERSION` 固定版本、`XYLEM_INSTALL_DIR` 改目录、`XYLEM_BASE_URL` 覆盖下载根（离线/本地源，需带版本）都保留。官网 `https://eomecon.com/xylem/install.sh` 仍是唯一对外入口。
- **`/api/providers/:name/test` 可以指定模型**：可选 `?model=` 指定探测该 provider 上哪个模型（禁用中的也能测），不带时仍是第一个启用的模型；名字不在这个 provider 上返回 400。控制台的「测试模型」下拉与 curl 预览跟着选中的模型走。
- **`xylem hermes` 给 xylem provider 写 `session_affinity_header = x-opencode-session`**：Hermes 每轮带同一个 `x-opencode-session`，网关原样转给上游，OpenCode 的前缀缓存在多轮之间才接得上；不写时网关每个请求现生成随机值，上游当成新会话。改完需重启 hermes-gateway，`xylem hermes` 的提示里也加了这句。

### 移除
- **裸 `docker compose up` 退役**：compose 里不再有 `${HOST_UID:-1000}`、`${XYLEM_HOME:-${HOME}/.xylem}` 这类回退默认值，缺 env 文件就直接报错。`.env.example`、`docker-compose.verify.yml` 删除。
- **`chown … || true` 退役**：属主不对时容器不再改属主也不再继续启动，直接退出。
- **SurrealDB 残留清干净**：`XYLEM_SURREAL_*` 说明、`xylem-gateway-surrealdb-1` 这个受保护容器名，以及依赖 SurrealDB 的已退役设计稿 `docs/design/superagent-kb.md` 都删掉。统计投影 2.10.1 已退役；要重新启用必须单独起库并显式配置，没有默认 endpoint。
- **Gitee / GitCode 镜像机制删除**：`.github/workflows/mirror.yml`、`scripts/sync-code.sh`、`scripts/publish-readme.sh`、`scripts/sync-repo-secrets.sh`、`scripts/upload-release.sh`，以及 `docs/readme/platforms/{gitee,gitcode}.json` 与 `docs/readme/out/` 下的两份平台 README 全部删除；`readme.py` 只剩 GitHub 一份清单，不再做跨站提及检查。`--repo github|gitee|gitcode` 这一参数随之消失，带 `--repo` 的旧命令行会以「未知选项」退出。官网仓里的脚本副本原由 `upload-release.sh` 顺带推送，现在改由新的 `scripts/sync-install-to-website.sh`（`make sync-website`）负责。

### 修复
- **`xylem bili status` 能看到自建实例**：以前只报 reuse 优先的结论，18790 起来了也显示 `mode: reuse`。现在每次探两个端口，分两行报 `shared:` / `own:`（各自 `absent` / `up <版本>`），再用 `routing:` 说明实际走哪个；`mode:` / `origin:` / `version:` 保持原取值不变。`window:` 一行同时报自建配置的窗口声明，缺声明时直接说「未声明」。
- **自建实例不再与 8787 共享会话库**：`xylem.json` 现在写 `sessions.dir = ~/.local/share/billion-context/sessions-xylem`（遵循 `XDG_DATA_HOME`）。此前两个实例共用 `~/.local/share/billion-context/sessions/index.db`，bili 自己会警告两个进程分别走同一批 session alarm，日志里也出现了 `live foreign writer pid …`。已有的自建配置在下次 `deploy` 时补上这个键，其余键原样保留；8787 的配置与服务完全不动。
- **窗口声明不再被静默跳过，且与 `xylem models` 的 `auto` 行一致**：真实部署里网关的 `/v1/models` 每个条目都没有 `context_length`，`WindowFor` 解不出窗口，`DeclareModelWindow` 拿到 `ctx<=0` 直接返回，声明没写进配置——bili 于是按兜底窗口跑，压缩触发点错位。现在先用本地模型表（`xylem models` 那份）补上网关没给的窗口；解析不出窗口的可路由模型（如网关别名 `gemini-helium`）不会被静默排除后让最小值变大，`auto` 的下界取「模型列表最小已知窗口」与「模型表 `auto` 行」的较小值，本机因此是 128000 而不是 1000000；这类模型会单独列出并提示「声明的数字是可能偏高的下界」。完全解不出时（或网关读不到）打一行明确警告并提示 `xylem bili deploy --own --window N`，不再沉默。
- **设备登录链接在反向代理后面用回 https**：`xylem tui --gateway https://…` 打印的确认页地址原来一律是 `http://`，因为 `verificationURI()` 只看 `r.TLS`，而 TLS 在反向代理处就终止了，到网关这里始终是 nil。现在 scheme 由一处实现（`internal/httpx.Scheme`）决定：`X-Forwarded-Proto` 的第一个值（去空白、转小写）是 `http`/`https` 就用它，否则回退到 `r.TLS`，再否则 `http`；`ftp`、`ws`、空串这类值不会被拼进 URL。`gatewayOrigin()`（`/install` 脚本的地址）改用同一处实现，原来的两套写法删掉。
- **客户端目录写不进去时，`xylem tui` 不再退出**：把网关地址记到客户端目录的 `tui-gateway` 失败（目录属于别的用户、只读挂载、容器里）原来会让命令直接报 `permission denied` 退出，`--gateway` 和在地址框里手输地址两条路都一样。现在只打一行警告，本次照样用这个地址；空地址、非 http/https 的地址仍然拒绝、不写文件。
- **`/v1/chat/completions` 的 usage 补 OpenAI 口径的缓存字段**：非流式原来只把缓存命中写在顶层 `cached_tokens`，而 OpenAI 口径在 `prompt_tokens_details.cached_tokens`，只认后者的下游（billion-context 的缓存命中率就是它）因此一直显示 null。现在两种口径同时给：顶层 `cached_tokens` 保留，`prompt_tokens_details.cached_tokens` 按实际值写出，`cache_write_tokens` 有值时一并放进 `prompt_tokens_details`；`ChatResponse` 与流式 chunk 共用同一份序列化（`core.Usage.MarshalJSON`）。
- **流式的 `/v1/chat/completions` 按 `stream_options.include_usage` 补 usage 帧**：流式路径原来完全不带 usage，上游最后那帧（delta 为空、只带计数）的 usage 也被丢掉。现在客户端请求带 `stream_options.include_usage=true` 时，在带 `finish_reason` 的那一帧之后、`[DONE]` 之前补一帧 `choices: []` 的 usage（`prompt_tokens` / `completion_tokens` / `total_tokens` / `prompt_tokens_details.cached_tokens`），不带就不发；网关向上游始终带 `stream_options.include_usage=true`，与客户端意向无关，上游的计数按 `core.MergeUsage` 累积后统一写出。一次性回放（`streamFallback`）把整份答案的计数交给 `Finish`，不再丢。Anthropic `/v1/messages` 的 usage 形状保持不变。
- **Responses 流式的 `response.completed` 补 `input_tokens_details.cached_tokens`**：与非流式 `/v1/responses` 对齐，缓存命中写进 OpenAI 口径的 `input_tokens_details`，不串进 Anthropic 的 `cache_read_input_tokens`。统计 `stats.jsonl` 的 `cached_in` / `cache_write` 取值不变。

## [2.10.2] - 2026-12-15

### 新增
- **命令行可以在后台启动网关**：`xylem gateway [--addr :10178]` 启动和 `xylem serve` 相同的网关，放到后台后打印监听地址、子进程 pid 和日志路径并返回。这次拉起的进程记在配置目录的 `gateway-run.json`，日志追加到 `gateway.log`（权限 0600）。端口已被占用就报错退出，不向别的进程发信号。`xylem serve` 仍在前台跑，不写这份状态。
- **`xylem docker` 用本地镜像启动**：`xylem docker` 与 `xylem gateway docker` 执行 `docker run -d` 后返回。容器名 `xylem-gateway`，带标签 `xylem.gateway=1`。端口被占用或同名容器已在就退出，不停止、不删除已有容器。`xylem-gateway-gateway-1`、`xylem-gateway-surrealdb-1`、`xylem-kq-db` 这三个名字会被拒绝。
- **`xylem update` 可以指定版本，并重启已记录的网关**：`update` 和 `upgrade` 相同。不带参数时，有更新才下载替换，并重启状态里仍在运行的那一个网关；已经是最新则不下载、不重启。`xylem update gateway` 把二进制升到最新（已是最新就不再下载），然后仍重启那个网关。版本只接受 `2.10.2` 或 `v2.10.2` 这种三段形式，可以和 `gateway` 换顺序；比当前旧就拒绝，不下载、不重启。没有状态、对不上或没在跑时只处理二进制，不把网关拉起来，也不动别的容器。本机重启只结束这次对得上的进程；容器只重建带 `xylem.gateway=1` 的那个。Windows 读不到进程命令行，不按 pid 结束进程。
- **TUI 记住网关地址，地址框可以粘贴**：`xylem tui --gateway` 指定一次，就把合法的 http/https 地址规范化后写到配置目录的 `tui-gateway`（权限 0600），不进 `config.json` 或 `credentials.json`。启动时打印正在使用的地址。下次省略 `--gateway` 就读这个文件，再指定就覆盖。地址框接受粘贴，换行和控制字符去掉后显示出来，按回车才连接；回车确认的新合法地址同样记住。空着回车仍连当前默认地址，不把默认写进记录。没指定过仍用 `XYLEM_GATEWAY_URL` 或 `http://127.0.0.1:10178`，也不写入。空地址或不是 http/https 的地址拒绝写入，TUI 不打开。连接失败不抹掉上一次合法地址。环境变量不改已记住的地址。`login`、`setup`、`status` 不使用这份记录。

### 变更
- **安装脚本的 `gateway` 改为后台返回，并接受 `update`**（`scripts/install.sh`、`scripts/install.ps1`）：`gateway` 安装后执行 `xylem gateway`，命令返回，不再占住终端。`docker` 改为执行 `xylem docker`。新增位置词 `update`，可以和版本号、`gateway` 组合；装好对应版本的 CLI 之后执行 `xylem update gateway`，指定了版本就把版本传进去。`update` 不能和 `docker` 一起用。不带 `gateway`、`docker`、`update` 时仍只安装 CLI。`XYLEM_INSTALL_DRY_RUN=1` 仍在下载和 docker 之前退出。

### 修复
- **发到 Gitee 时能建出发行版**：`scripts/upload-release.sh` 创建 Gitee release 时带上 `target_commitish`。发行说明按 CHANGELOG 里的 `## [版本]` 提取。镜像流程先把代码和 tag 同步过去，再上传制品。

## [2.10.1] - 2026-12-15

### 新增
- **安装脚本可以直接拉起网关**（`scripts/install.sh`、`scripts/install.ps1`）：位置词 `gateway` 和 `docker` 可以和 `--repo`、版本号 `vX.Y.Z` 任意顺序组合。两个都不写时仍只安装 CLI，并打印 `xylem serve` / `tui` / `status`。`gateway` 安装后在前台执行 `xylem serve`（宿主端口 `XYLEM_PORT`，默认 10178；数据目录 `XYLEM_HOME`，默认 `~/.xylem`）。`docker` 或 `gateway docker` 同样先安装宿主机 CLI，再下载对应架构的 Linux 发布包，用只复制该二进制的 Alpine 镜像在本机 `docker build` 后 `docker run -d`（容器内 10178，数据目录挂到 `/home/xylem/.xylem`，`HOME` 与 `XYLEM_CONFIG_DIR` 指到那里；Linux / macOS 以宿主 uid:gid 运行）。默认本地标签 `xylem-gateway:stable`（`XYLEM_IMAGE` 可改），不克隆仓库、不编译、不推送镜像。端口被占用时说明端口并退出，不停止、不删除已有容器。Windows 拿不到 uid/gid 时会直接说明，不以伪造的 uid 运行。`XYLEM_INSTALL_DRY_RUN=1` 解析完参数就退出。

### 移除
- **去掉执行轨迹和知识库**：不再写入 `trajectory.jsonl`，不再回填 `step_event`，启动时也不再按 `retention_days` 修剪。`POST /api/knowledge/query` 以及请求发出前把历史修法注入对话的逻辑一并去掉。旧配置里的 `trajectory` 和 `knowledge` 段在读取时忽略，下次保存时丢掉，不会因此启动失败。
- **去掉 SurrealDB**：配置、请求账本和熔断冷却都以本地文件为唯一存储（`config.json`、`stats.jsonl`、cooldown）。旧配置里的 `storage.surrealdb` 段在读取时忽略，下次保存时丢掉，不会因此启动失败。设备登录令牌改写到配置目录的 `auth_tokens.json`（权限 0600），重启后控制台仍能列出并撤销。
- **去掉工具包**：`/api/toolkit`、`/api/toolkit/upload`、`/api/toolkit/sync`、`/api/toolkit/{name}`、`/api/route` 和 CLI `xylem toolkit` 不再提供。控制台设置页不再显示工具包区块。

## [2.10.0] - 2026-12-13

### 新增
- **上游请求带上项目标识，进厂商归因池**：所有发往厂商的请求（OpenAI 兼容、Anthropic、两种流式）都带 `HTTP-Referer: https://github.com/eomecon/xylem`、`X-OpenRouter-Title: xylem`（现行头名，`X-Title` 同时保留作兼容）、`X-OpenRouter-Categories: cli-agent,programming-app`，不发送 `X-OpenRouter-App-Visibility`，因此 OpenRouter 会为 xylem 建**公开** app 页并计入排行榜。这些头由网关**覆盖**客户端传值：网关才是发起调用的那个 app，客户端不能把流量记到自己名下（非归因头照常透传）。
- **`User-Agent` 带上版本**：`xylem-gateway/<version>`（版本经新增的 `internal/version` 在链接期注入），厂商侧排障与用量面板都按 UA 识别集成方。
- **缓存命中按厂商与模型细分**：`/api/stats` 新增 `cache_by_provider` / `cache_by_model`——每个厂商与模型各自的请求数、命中请求、缓存读入、缓存写入、prompt 总量与命中率；控制台点「缓存命中」概览卡即弹窗，按厂商 / 按模型两个页签列出，命中率低于 30% 标红、低于 60% 标黄。
- **「最近 tokens」明细弹窗**：点概览的 tokens 卡，按厂商与按模型两个页签看输入 / 输出 / 合计与占比，不再只是一个数字。

### 变更
- **统计页收成一体化大盘**：原来一墙卡片合并成一块面板，分节只靠留白——KPI 六格无边框无线条，表格只保留表头一条细线，厂商页与设置页同一套（≤1200 / ≤700 依次收列），小屏与大屏同一副样子。
- **侧边栏默认折叠**：任何宽度（含大屏）首次访问都是 64px 图标栏，点按钮展开到 240px 并记住选择（`localStorage.xylem.sidebar`），折叠时菜单项用 `title` 补回文字。

### 修复
- **流式回答被渲染成两遍**：三种流式帧格式（`ChatStream` / `AnthropicStream` / `ResponsesStream`）的收尾改为幂等——终止帧（`[DONE]` / `message_stop` / `response.completed`）只发一次；`ErrNotStreamable` 回退在已经有分块送达客户端时只收尾、不再重放整条答案。
- **数据刷新时卡片还在一条条重建**：概览卡片、近期请求、意图与客户端芯片改为就地更新——只在值变化时写 DOM，行与芯片按 key 复用，轮询不再整块 `innerHTML` 重建。
- **刷新页面先跳到第一个菜单再跳回**：首帧的内联脚本同时点亮内容视图与侧栏高亮，去掉初始化的 `setTimeout` 与模板里硬编码的 `active`。
- **英文模式下轮询后标签回落中文**：卡片标签、副标题改走 `tr()`，组合文案（最近 N 条合计、输入缓存 X / Y）按当前语言拼接。
- **死循环熔断器误杀正常回合**：修复四个导致正常对话被合成回复顶掉的问题——① `extractToolCalls` 不再回溯跳过无工具调用的 assistant 消息，普通正文回合正确重置计数器；② 冷却期内只拦截相同签名的请求，不同内容的请求正常放行；③ feature hash 改用完整首条用户消息（不再截断 200 字），减少不同会话的计数器碰撞；④ 新增重试检测：逐字节相同的请求体不推进循环计数，避免客户端重发被误判为死循环。

## [2.9.0] - 2026-12-13

### 变更
- **2.9.0 的能力默认开启**：Prompt 缓存、死循环熔断、执行轨迹沉淀、知识库主动注入与 SurrealDB 投影都不再需要手动打开——要关掉某个，显式写 `false`（`trajectory.enable`、`storage.surrealdb.enable`、`cache.mode: "off"` 等）。省略 `enable` 表示开；显式 `false` 会原样保留在 `GET`/`PUT /api/config` 与配置文件中，不再被默认值抹平。
- **SurrealDB 缺失或连不上时降级而不是启动失败**：网关只记一条警告，继续用文件账本服务。认证失败**只有**在配置文件里显式写了 `storage.surrealdb.enable: true` 时才算致命（那是运维写错了，要报出来）；默认开启的网关（文件里没有 `enable`）只警告并回退，从未要求过数据库的机器照样能起来。
- **`trajectory.retention_days` 真正生效**：`~/.xylem/trajectory.jsonl` 在启动时裁剪——超出窗口（默认 14 天）的行与无法解析的行被丢弃，超过 64 MiB 时先丢最旧的。重写是原子的（临时文件 + rename），重复启动不会重写任何东西。

## [2.8.0] - 2026-12-12

### 变更
- **控制台改为左侧栏管理后台**：顶栏导航换成左侧栏，配置与数据分离为三个视图——厂商与模型（配置）、请求统计（数据）、设置（平台密钥、工具包）。窄屏左侧栏收成图标。
- **请求统计改两列布局**：概览 6 卡满宽在上，下方左列统计明细、右列「最近请求」加宽并随滚动固定（sticky），不必滚到底才看到。
- **改道与失败原因精简**：外层大卡去掉，4 个汇总卡裸露一排（说明文字收进 hover tooltip，去掉问号光标）；失败原因、最近改道、额度估算明细保留在独立的「改道明细」卡片。
- **亮/暗主题切换**：左下角太阳/月亮切换，`localStorage` 持久化，首次访问跟随系统偏好；整套浅色调色板。左下角加 GitHub 图标。
- **安装脚本按 mink 用法重写**（`scripts/install.sh`）：POSIX `sh`（`| sh` / `| bash` 均可），支持位置参数 `sh -s -- vX.Y.Z`，环境变量 `XYLEM_VERSION` / `XYLEM_INSTALL_DIR` / `XYLEM_BASE_URL`（镜像，需带版本）/ `XYLEM_REPO`；默认装 `/usr/local/bin`（不可写退 `~/.local/bin`），latest 走 `/releases/latest` 重定向取 tag；保留 checksums 校验。
- **官网落地页加一键安装块**：`/ui/` hero 直接给出 `curl | sh` 命令与固定版本 / 自定义目录 / Windows 提示。
- **落地页与控制台拆分**：`/ui/` 为落地页，控制台移到 `/ui/console/`。
- **Make 收口为 2×2 入口**：dev/stable × 本地/docker；正式 compose 只认镜像、不再构建。

### 修复
- **XYLEM_HOME 优先级修正**：`ConfigDir()` / `modelspec.LocalPath()` 把 `XYLEM_HOME` 提到 `UserHomeDir()` 之前，`make dev` 的隔离目录（`~/.xylem-verify`）真正生效，不再读到正式 `~/.xylem`（权限拒绝）。
- **暗色下按钮灰白蒙尘**：补齐 app.js 动态按钮的旧类名 `.small`/`.ghost`/`.danger`/`.primary`，`.btn` 基底背景归零，去掉浏览器默认浅灰底。

## [2.7.0] - 2026-12-12
- **控制台支持编辑厂商与连接测试**：新增 `PUT /api/providers/{name}` 整体替换厂商配置，`POST /api/providers/{name}/test` 发送最小请求验证连通性（不污染健康度/冷却统计）。控制台厂商卡片增加「编辑」按钮，编辑表单底部增加「测试连接」按钮。

### 修复
- **401/403 现在触发改道**：新增 `auth_failed` 失败类别，401/403（不含额度类文案）不再归入
  `client_error` 直接返回，而是换到下一个 key 不同的厂商继续尝试（#40）

## [2.6.0] - 2026-12-11

### 变更
- **正式 compose 只认镜像、不再构建**：`docker-compose.yml` 的 gateway 从 `build:` 改为
  `image: ${XYLEM_IMAGE:-xylem-gateway:${VERSION:-dev}}`，`docker compose up` 不会重建镜像；
  构建挪到 `docker-compose.build.yml` 覆盖层，`make docker` 仍是本地构建 + 启动，新增
  `make docker-build` 只构建不启动（#33 第一步）
- **端口与容器名参数化**：网关端口 `XYLEM_PORT`（默认 10178）、SurrealDB 端口
  `XYLEM_SURREAL_PORT`（默认 20202），两个服务去掉固定 `container_name`（固定名全局唯一，
  两个 compose 项目会撞）
- **`.env.example` 补环境变量**：`VERSION`、`XYLEM_IMAGE`、`XYLEM_PORT`、`XYLEM_SURREAL_PORT`、
  `XYLEM_HOME`，各带一行「正式 / 验证」取值说明

### 新增
- **失败感知改道**：上游拒绝服务时同一次请求内换到下一家，而不是把通用错误丢给客户端。错误分类收在
  `internal/core/fallback.go` 一个函数里（429 限流、402/`insufficient_quota` 额度耗尽、503/529
  `at capacity`/`overloaded`、其它 5xx、连接与超时都改道；400/401/403/404/413/422 这类请求自身的问题
  原样返回）。一次请求最多改道 2 次（`routing.fallback.max_reroutes` 可配），同一上游只试一次，
  全部失败时返回**最后一个上游的原始状态码与错误体**（不再一律变成 500）。流式请求只在还没向客户端
  写出第一个块之前改道——已经开始推流就交出错误，不重放。`stats.jsonl` 每条记录新增 `fallback`
  字段（尝试过的上游、失败原因枚举、最终命中），`GET /api/fallback` 汇总，控制台「请求统计」页新增
  「改道与失败原因」卡片
- **额度上限（估算，可选）**：`providers[]` / `models[]` 可设 `daily_token_limit`、
  `monthly_token_limit`。配置后候选排序把「按账本估算是否已超」作为第一约束（超额只降序、不剔除）。
  这是估算，不查询厂商真实余额——各家都没有该接口，代码注释、i18n 文案与控制台都这样写
- **`GET /api/fallback`**：按失败原因与目标上游汇总改道次数，附最近若干条改道记录与额度估算
- **`make verify` 一条命令跑完验收**：构建 → 起验证实例（端口 10179/20203，独立项目名
  `xylem-verify`）→ 等健康（最多 60s，10 次 curl）→ 冒烟（`/health` + `/v1/models`）→
  清理（`down` 不加 `-v`）。任何一步失败都 `exit 1` 且通过 `trap` 保证验证实例被 down 掉；
  健康检查失败时打印网关日志尾 30 行方便排查
- **`docs/dev/environments.md`**：三档环境（开发 / 验证 / 正式）的实战手册——命令、端口、
  数据目录、镜像 tag 来源、什么时候用，以及验收通过后怎么晋升到正式
- **`xylem agent init`**：superagent P0 的第一个切片。设备码流程（`POST /api/auth/device` → 浏览器确认
  → 轮询 `POST /api/auth/device/token`）跑完后，把网关地址与网关签发的设备 token 写进
  `~/.xylem/agent.yaml`（0600，原子写）。文件已存在时不覆盖，需 `--force`，且在申请设备码之前就拒绝；
  轮询有超时（默认 5m，且不超过设备码有效期），不会无限等待
- **加载即校验厂商密钥**：`agent.yaml` 里出现 `api_key` / `secret` 这类字段名或 `sk-` 前缀的值
  （含嵌套 map 与列表）时直接报错退出——agent 只持 gateway token，不持厂商密钥
- `xylem agent`（单数，superagent 自己）与 `xylem agents`（复数，第三方编码 agent 的检测与安装）
  是两条命令，后者行为不变

### 修复
- **冷却中的模型不再每个请求都先试一遍**：选型时「整个厂商的模型都在冷却」的候选组移到
  就绪厂商之后（`preferHealthy` 四路顺序改为 healthy+就绪 → degraded+就绪 → healthy+冷却 →
  degraded+冷却），`HandleWithFallback` / `StreamWithFallback` 的厂商尝试顺序也按冷却重排；
  此前冷却只影响同厂商内部排序，跨厂商失效，被 429 冷却的厂商每个请求仍先打一次、又把冷却
  时间刷回 2 小时，等于冷却永不结束。全部厂商都在冷却时仍按原优先级尝试第一个，把真实上游
  错误交回客户端，不会变成「no available models」

## [v2.5.1.0] - 2026-12-10

### 新增
- **工具包格式迁移至 .xskill**：设计 xylem-skill v1 格式（JSON 头 + 围栏小节，每节独立
  哈希），`toolkit/` 整体迁移：8 个技能从 `catalog.json` + `<name>/SKILL.md` 转为
  `<name>.xskill`。规范：`docs/design/toolkit-format.md`，实现：`internal/skillfile`
- **跨仓 include**：语法 `[source!]skill#section`，只展开一层不递归，取内容走
  `Resolver` 接口（格式层无网络代码）
- **设备码登录**：device code flow，token 只存 SHA-256 于 `auth_token` 表，90 天过期
- **数据库为权威**：`toolkit_skill` 表存正文，按需加载；文件作导入源/降级读路径
- **sync 在只读挂载下仍导入**：git 失败降级为 warning，随后照样把本地 `.xskill` 导入
  数据库
- **单条端点补 If-None-Match → 304**：7 KB 的技能每次任务都重下不值
- **CLI 迁移入口**：`xylem toolkit convert <dir> [--write] [--prune]`，默认干跑

### 变更
- sha256 语义统一为「服务内容（正文）」的哈希，不是容器文件的哈希（只有这个值在
  数据库路径和文件路径下都能复现）
- `POST /api/toolkit/sync` 在 git 失败时仍导入（只读挂载是正常部署形态）
- toolkit 子命令加 `DisableFlagParsing`，否则 cobra 在 `RunToolkit` 之前就把 `--write`
  当未知 flag 拒掉

## [v2.5.0.0] - 2026-12-09

### 新增
- **TUI 支持远程网关**：`xylem tui --gateway http://host:10178` 显式指定远程网关；默认连
  `127.0.0.1:10178` 连不上时弹输入框让用户填地址（不退出）。`ConnectError` 类型区分连接
  失败（dial/timeout）与 HTTP 错误（401/500），前者进输入框，后者走原有路径
- **SurrealDB 投影骨架**：`internal/store` 包，Sink 接口（Ping/UpsertBatch/Close）+
  SurrealDB 实现 + Fake 测试替身。`storage.surrealdb` 配置段（enable/endpoint/namespace/
  database/retention_days 等），凭据只从 `XYLEM_SURREAL_USER/PASS` 环境变量读，配置文件
  永远没有密码字段。`store.Open()` 三种返回：`(nil, nil)` = 关着或 DB 不可达（降级）；
  `(nil, err)` = 认证失败（配置错误不会自己修好，必须启动就炸）。recordID 用内容哈希，
  重推幂等。设计文档：`docs/design/surrealdb-integration.md`，启动指南：
  `docs/guide/surrealdb.md`
- **`/api/route` 确定性打分排序**：不再对任何输入都返回全量 catalog。按 trigger(3.0) /
  name(2.0) / domain(1.5) / action(1.5) / tag(1.0) / description 长词(0.5) 打分，命中项按分降序返回，
  全不命中时返回全量兜底；每个候选带 `score` 与 `reason`（如 `trigger:调试`）可复核；
  请求体支持 `top_n` 截断；同分按 name 排序，同一输入的候选顺序不漂移。
  ASCII 关键词整词匹配（`fix` 不命中 `fixture`），CJK 退化为子串。实测 12 条典型输入
  top-1 命中 9/10，p50 延迟 0.8ms，零 token 成本
- **工具包系统**：`/api/toolkit` 服务技能 catalog（ETag 缓存，304 不重复下载），
  `/api/toolkit/{name}` 按需拉取 SKILL.md 并在响应前校验 sha256，
  `POST /api/toolkit/upload` 离线导入（catalog.json 或单个 SKILL.md），
  `POST /api/toolkit/sync` 从 xylem-toolkit 仓库克隆/拉取最新技能
- **控制台「工具包」视图**：技能列表卡片（名称/描述/领域/触发词）、GitHub 同步与离线导入按钮；
  顺带把 1871 行的单文件 index.html 拆成 style.css / app.js / index.html
- **CLI `xylem toolkit`**：`list` / `sync` / `import <file>` / `show <name>`，经网关 API 操作

### 修复
- **`Retry-After` 从未生效**：`extractRetryAfter` 是个只有 TODO 的空壳，恒返回 0，
  429 只能走冷却阶梯而不能用上游给的恢复时间。同时 `upstreamError()` 构造 `UpstreamError` 时
  只保留 status 与 body、丢掉了 `resp.Header`，即使实现该函数也拿不到数据。
  现 `UpstreamError` 携带 `Header`，`extractRetryAfter` 先读 HTTP 头（delta-seconds 与
  HTTP-date 两种 wire 形式），再回退错误体里的 `retry_after` / `resets_in` / `reset_after` /
  `reset_at` 字段；取值上限钳到 1 小时，避免故障上游的 `Retry-After: 86400` 把模型停一整天
- **全局 `registry` 指针存在数据竞争**：`InitRegistry` / `CurrentRegistry` 无锁读写包级指针，
  `stats.go` 另有一处直接读取该变量。现加 `sync.RWMutex` 保护，懒加载移出锁外（它要读磁盘，
  持写锁会让所有读者排队等一次磁盘 IO），装回时先到先得以免竞态懒加载覆盖 `InitRegistry`；
  统计快照改用不触发懒加载的 `loadRegistry()`，保持原语义
- **误提交的嵌入式仓库**：`xylem toolkit sync` 会把 xylem-toolkit 克隆到 `./toolkit`，
  曾作为 gitlink 被误提交；已从索引移除并加入 `.gitignore`

## [2.4.0.1] - 2026-12-08

### 修复
- **`/v1/responses` 流式下 `response.completed.output` 为空**：`ResponsesStream.Finish()` 硬编码空数组，
  文本 delta 只发 `output_text.delta` 事件但不累积，done 事件和 completed.output 永远为空。
  Codex CLI 从 completed.output 取最终文本，流式路径下显示空回复
- **工具调用未收尾**：`function_call_arguments.done` 事件缺失，`completed.output` 不含 function_call 项。
  v2.1.0 的 `writeResponsesSSE` 有这两个事件，v2.3.0 改真流式时丢失

## [2.4.0.0] - 2026-12-08

### 新增
- **模型级阶梯式冷却**：连续失败的模型暂时排到候选末尾，阶梯 1m / 5m / 10m / 30m / 60m / 90m /
  120m，连续恢复时逐级降回——避免「一直在重试的坏模型」拖慢每个请求。冷却中的模型**不剔除**，
  全灭时错误穿透
- 连续失败 3 次升档，连续恢复 3 次降档；401 / 403 / 429 / 402 这类硬错误不等样本直接升档
- 冷却状态存 `~/.xylem/cooldown.json`（原子写），重启后仍在——不会因为重启就把刚标记的模型
  立刻再试一遍
- 控制台「模型健康度」新增「冷却」列，显示档位和剩余时间
- `routing.cooldown` 配置段可调阶梯与阈值，不填走默认

## [2.3.0.0] - 2026-12-07

### 新增
- 三个入口都支持**真流式**：`stream: true` 时网关向上游请求 SSE，逐块解析后按客户端协议重新组帧
  并立即 flush。此前 `/v1/chat/completions` 是拿到完整回答后再自己分片、`/v1/messages` 干脆整包返回，
  首字延迟等于整个回答的时间——长回答尤其明显
- 上游侧支持两种方言（OpenAI 的 `data:` 帧与 Anthropic 的具名事件），都先解析成协议无关的
  `core.Chunk`；客户端侧输出三种帧格式（`chat.completion.chunk`、Anthropic 事件序列、
  Responses 事件序列）
- 工具调用的 arguments 分片原样透传（上游把 JSON 拆成多段，客户端按 index 拼接）

### 修复
- `/v1/messages` 现在解析客户端传来的 `stream`：Claude Code 一直要流式，此前网关整包返回，
  客户端虽然接受，但拿不到首字延迟
- 流式请求体现在会带上 `tools` 与 `tool_choice`，工具调用在流式下也能发出去

### 变更
- 上游不支持流式时回落成一次性调用再回放分片：客户端拿到的仍是合法流式响应，只是首字延迟回到
  完整回答的时间
- 第一块送达之后不再切换 provider 重试（客户端已看到部分内容，重放会重复文本）；第一块之前失败
  仍按 provider 顺序 failover

## [2.2.0.0] - 2026-12-07

清掉已知技术债：统计账本不再无限增长、下载产物校验和、工具链钉住修复版本；版本号改四段式；
补齐协议与配置的回归测试。

### 新增
- 版本号改四段式 `MAJOR.MINOR.PATCH.BUILD`（如 `v2.2.0.0`）：前三段按 SemVer，第四段是「构建段」，
  留给依赖升级、CI、文档这类不值得单独发版的改动。三段时一次「改依赖 + 修 CI」也得占一个 PATCH，
  真正的修复反而挤不进去。规则见 `docs/dev/release.md`

### 修复
- `POST /v1/messages` 的回包补上 Anthropic Messages 形状要求的 `type: "message"` 与 `role: "assistant"`。
  Claude Code 容忍缺这两个字段，严格的 Anthropic SDK 客户端则会拒绝——现在回包是合法的 Messages 对象
- `PUT /api/config` 收到坏 JSON 时返回 400（原来 500），控制台写坏配置不再读起来像「服务端坏了」；
  该入口的请求体加上 16MB 上限（此前是裸 `io.ReadAll`，一个客户端就能撑爆进程内存）
- 安装脚本与 `xylem upgrade` 现在校验下载的产物：`scripts/install.sh`、`scripts/install.ps1` 与自更新
  都会先取 release 的 `checksums.txt` 逐字节比对，不一致就中止安装。自更新要覆盖正在运行的二进制，
  这一步以前是完全没有的
- `~/.xylem/stats.jsonl` 改为运行期轮转：追加的行数超过 5000 就用尾部重写文件（原子写），
  启动时也只读文件尾部而不是整份读进内存。长跑进程不再留下无限长的账本

### 变更
- `go.mod` 钉住 `toolchain go1.27.4`：govulncheck 报的 12 条标准库漏洞（net/http、http2、crypto/tls、
  crypto/x509、mime/multipart）在这个版本修复。旧工具链的机器会用 `GOTOOLCHAIN=auto` 自动下载对应版本
- CI 增加 `govulncheck` 步骤，标准库漏洞不再只靠人工记得跑

### 测试
- 补齐协议与配置的回归网：`internal/httpapi` 从 14% 覆盖到 70%（三套协议入口、鉴权、模型清单形状、
  配置增删改），`internal/protocol` 68% → 87%（Responses 入口、SSE 事件序列、工具转发），
  `internal/core` 78% → 87%（错误码映射、上游模型列表、配置损坏时的保全），
  `internal/i18n`、`internal/install`、`internal/web` 从 0% 覆盖到 80–91%
- 新增中英文词条一致性检查：两份词表必须同键、同占位符，缺一个就红

## [2.1.0] - 2026-12-07

实现迁回标准 Go，模型清单改用 OpenAI/Anthropic 双形状，落盘与解码路径统一加固。

### 变更
- 实现语言从 XGo 迁回标准 Go：36 个 `.xgo`（8,213 行）改名即可编译，只有 1 处无类型列表、1 个未用
  import 和 11 处 `${}` 字符串插值需要手改；路由从 17 个 `.yap` Classfile 换成 `http.ServeMux`
  （Go 1.22 的 `{param}` 模式 + `r.PathValue`），`app/routes_gen.go` 由 `routes/routes.json` 生成
- 删除 `xgo_autogen.go`（约 11k 行生成代码）与 `goplus/cobra`、`goplus/yap` 依赖；构建不再需要 xgo
  工具链，`make fmt` 改为 gofmt，CI 去掉「生成物存在」检查、加上 gofmt 门禁
- 收益：改常量后不必再跑 autogen（此前漏跑会让 `go vet` 在测试里报 undefined）、调试行号不再被
  `//line` 指令改写、二进制小约 400KB；对最终用户没有接口变化
- 内部去重：原子写（`internal/fsx`）、SSE 组帧（`internal/sse`）、User-Agent 识别表三处各写多份的
  实现收口为单一来源；上游响应解码改为「整包读取 + 解析」，同负载比流式解码快约 4 倍

### 修复
- `GET /v1/models` 改为 OpenAI/Anthropic 双形状：`{"object":"list","data":[…],"has_more":false}`，
  每项带 `id`、`display_name`、`type` 与 `context_length`（等于 `max_context`），并列出 `auto` 与
  `xylem-auto-1.1` 两条别名，窗口取已启用模型里的最小值（任何选型都不会超）。修复 Hermes 这类按接口
  探测上下文的客户端把 auto 当成默认 256K 的问题；OpenAI 与 Anthropic SDK 解析同一份清单
- 上游成功响应解码加上 64MB 上限（此前无上限），超限返回明确错误；一个响应里夹带第二份 JSON 不再被
  静默接受
- 配置、agent 配置与 `xylem update` 的写入统一为「临时文件 + rename」：进程在写入中途被杀不再留下
  半写文件，配置目录权限统一为 0700、文件 0600

## [2.0.0] - 2026-12-07

意图选型取代路由规则：同一组候选按意图给不同权重，厂商顺序在厂商页拖，每次选型的评分写进账本。

### 新增
- 实时模型健康度（从 0.6.0 恢复）：网关按 `厂商/模型` 记录进程内的请求数、错误数与延迟估计，
  样本达到 5 次且错误率高于 15% 的模型在候选排序中排到**同厂商**健康模型之后——只重排、不剔除，
  整体故障仍会走到上游错误，而不是变成误导性的「没有可用模型」；延迟不参与健康判定。
  控制台「请求统计」页新增「模型健康度」表格，`GET /api/stats` 增加 `health` 字段
  （`requests` / `errors` / `error_rate` / `latency_ms` / `healthy`）。计数在进程内，重启清零。
- 缓存命中统计（从 0.6.0 恢复）：上游返回的缓存命中 tokens 现在贯穿协议层——OpenAI 兼容的
  `prompt_tokens_details.cached_tokens`、Anthropic 的 `cache_read_input_tokens`、DeepSeek 的
  `prompt_cache_hit_tokens` 都归一到 `usage.cached_tokens`，每次请求写进统计留痕（`cached_in`）。
  Anthropic 入口回包补 `usage.cache_read_input_tokens` / `cache_creation_input_tokens`（Claude Code
  据此显示缓存节省），Responses 入口补 `usage.input_tokens_details.cached_tokens`。控制台概览新增
  「缓存命中」卡片：最近请求的输入缓存占比，上游不报缓存时显示「–」。
  Anthropic 上游的 `input_tokens` 本身不含缓存读取/写入，网关内部统一按「prompt 总量」归一
  （input + cache_read + cache_creation），回包再拆成 `input_tokens`（未命中部分）+ `cache_read`，
  避免 Claude Code 把同一批 token 记两遍，命中率也不会超过 100%。

### 变更
- 智能选型改为**意图驱动**：每条请求先判成 `chat` / `code` / `reasoning` / `long`（带 `tools`
  的回合、代码类措辞、分析类措辞、200KB 以上长文档），再按「质量带 + 成本/延迟权重」打分；
  质量带保证便宜模型不会把明显更强的候选挤掉，带宽和权重可用 `routing.intent` 按意图覆盖。
  分类结果写入请求留痕（`intent`）与统计（`by_intent`），控制台「请求统计」页新增「按意图分布」。
- **移除路由规则**：`routing.preference`、`routing.strategy`、`routing.fallback_chain` 与控制台
  「路由规则」页不再存在。厂商优先级就是配置里 `providers` 数组的顺序，也是失败兜底顺序；
  厂商页可拖动卡片或点 `↑` `↓` 调整，模型顺序同样可拖动（评分相同时才决定先后）。
  旧配置的 `routing.preference_order` 仍被读取一次用于迁移，保存时丢弃。
- 上下文估算改为按 tokens（字符数/4）与 `max_context` 比较；之前误用字符数，128k 的模型会拒绝
  只有约 30k tokens 的请求。候选全部超窗时放开限制重试一次，而不是直接报错。
- 控制台「厂商与模型」页新增「调度说明」卡片，列出四种意图的默认质量带与权重。
- 评分可追踪：每次请求的留痕带命中模型的评分拆解（`score` 里的 `band_base` / `cost_term` /
  `latency_term` / `health_penalty`，相加即总分），`/api/stats` 新增 `intent_stats`，按意图汇总
  请求数、错误、输入/输出 tokens、缓存命中与平均分——比率的分子与分母在同一行。控制台「请求统计」
  页的意图卡片改为表格，最近请求的路由列显示总分，悬停展开完整拆解，用来核对「为什么选这个模型」。

## [1.0.0] - 2026-12-07

1.0 的界线只有一条：**经网关的协议桥不再丢东西**。Anthropic `/v1/messages` 与 OpenAI 兼容入口都能收发工具调用，
思考内容在两种上游之间都能回流；智能选型对外只有一个用户看得懂的别名 `xylem-auto-1.1`，窗口由网关按可路由
模型给出，不再借原生模型 ID 伪造。以下是 0.6.0 以来的全部对外变更。

### 变更
- 修复 Anthropic 入口（`POST /v1/messages`）不转发工具：请求里的 `tools` / `tool_choice` 之前被整段丢掉，
  上游模型收不到工具定义，只能把调用当正文写出来——DeepSeek 这类会吐自家的 `<|DSML|>` 标记，
  客户端就把它当文字显示（Claude Code 下表现为“模型把 Bash 命令打成了文本”）。现在
  `tools` 按 OpenAI function 结构透传、`tool_choice`（`auto`/`any`/`tool`/`none`）对应转换，
  assistant 的 `tool_use` 与 user 的 `tool_result` 分块分别还原成 `tool_calls` 与 `role=tool` 消息，
  回程把上游 `tool_calls` 转成 `tool_use` 分块并把 `stop_reason` 置为 `tool_use`。
  实测：Claude Code 经网关执行 `echo XY-TOOL-OK` 拿到真实 stdout
- 修复推理模型的思考内容被整体丢弃：`reasoning_content`（OpenAI 兼容上游）与 `thinking` 分块（Anthropic 上游）
  之前既不入库也不透传，导致两个后果——多轮工具调用时上游拿不到上一轮的思考（DeepSeek 推理模型要求回传），
  以及 `max_tokens` 偏小时思考吃满额度、正文为空，客户端只看到一条空回答（实测 `max_tokens=60` 返回 `content:[]`）。
  现在思考进入内部 `Message.ReasoningContent` 并在上游请求中原样回传；正文为空且没有工具调用时把思考作为
  text 分块返回（`stop_reason` 仍是 `max_tokens`，如实说明被截断），有正文时思考不混进 `content`
- 修复 `api_type: anthropic` 的上游不透传工具：网关只调 `Chat(ctx, model, messages, ...)`，发出去的只有
  role+content，`tools` / `tool_calls` 在这一跳整个消失——同一个工具在 OpenAI 兼容上游能用、换到 Anthropic 上游
  模型就只能把调用写成正文。现在两种上游都实现 `ChatWithTools`：`tools` 反解成 `{name, description, input_schema}`，
  `tool_choice` 反向映射，assistant `tool_calls` → `tool_use` 分块、`role=tool` → `tool_result` 分块
  （与相邻 user 轮合并并置于首位，Anthropic 要求），回程 `tool_use` → `tool_calls`、
  `stop_reason` 归一为 `stop` / `length` / `tool_calls`，带签名的 `thinking` 分块原样回传
- 智能选型别名由 `xylem-v1` 改为 `xylem-auto-1.1`（`cli.AutoAlias`）：`xylem setup` / `xylem tui`
  写入的就是这个名字，`xylem status` 显示的名字和用户选的一致。`xylem setup --agent claude`
  不再把 `ANTHROPIC_MODEL` 借写成原生模型 ID 再靠 `modelOverrides` 改名，而是直接写别名，窗口由
  `CLAUDE_CODE_MAX_CONTEXT_TOKENS` 显式给出（auto 取可用模型里最小的窗口，任何选型都不会超）；
  旧配置里的 `modelOverrides` 别名映射会被清掉。
  **不破坏兼容**：网关对未知模型名一律按 `auto` 处理，老配置不改也能用
- 模型表不再由仓库手工维护：`xylem models sync` 改为从 [models.dev](https://models.dev/api.json) 拉取，
  每个模型取一条权威值（厂商条目优先，否则取多数中转站一致的值）后写入 `~/.xylem/models.json`；
  新增模型只需同步一次，不改代码、不重新打包。`--from URL|路径` 仍可指定自建分发或固定快照，
  无网且未同步时不写窗口参数
- 控制台“添加模型”只需填模型名称：窗口、输出、图像能力与显示名由模型表按名称补全，
  质量 / 成本 / 延迟收进“高级选项”；重复添加与空名称会被拒绝
- 修复删除带 `/` 的模型（如 `coding-zhipu/glm-5.3`）报 `not_found`：删除接口改为
  `DELETE /api/models?provider=&name=`，控制台按名称原样提交，不再把 `provider/name` 拼成一串再拆
- 厂商列表固定按名称排序：`GET /api/config` 之前直接遍历内部 map，每次刷新顺序都不一样；
  现在排序后再输出，控制台和落盘配置的顺序都稳定了
- 路由生成器改用 Go 重写（`tools/genroutes`，仅标准库），仓库里不再有 Python 代码：
  行为与用法不变（`make gen` / `--check`），CI 与本地都只依赖 Go 工具链
- 生成器开始校验清单（`routes/routes.json`）：`file` 必须是 `app/` 内的裸文件名且以 `.yap` 结尾
  （`../x.yap` 这类路径会被拒绝，不再写到应用目录外）、同名 `file` 与生成后重名 handler 类型
  直接报错、`handler` 必须是导出的 Go 标识符；`--check` 也会先跑这层校验，问题在 CI 就暴露，
  不必等到 `xgo build` 报在生成物里。查找仓库根改为认 `go.mod`，不再有 12 层上限
- 修复全新安装（`~/.xylem/config.json` 还不存在）时控制台添加厂商必然失败：
  兜底的空注册表没有绑定配置文件路径，写入时报 `rename .tmp: no such file or directory`；
  现在空注册表带路径，首次添加即可落盘，缺文件也不再打印告警

### 弃用
- **0.6.0 已弃用（2026-12-07）**：主线从 `v0.6.0` 硬回滚到 `v0.5.0`，0.6.0 的发布已标记为弃用，
  请勿安装或升级到该版本。此版本撤回的内容包括智能选型（`routing.preference: "intent"`）、
  实时模型健康度、上下文守卫、`/v1/models` 窗口字段、缓存命中统计，以及控制台对应的前端改动

## [0.5.0] - 2026-12-06

### 新增
- Agent 安装状态与一键安装：TUI 列表显示 `✗ 未安装` / `↑ vX.Y.Z 可更新`，按 Enter 执行官方安装脚本，
  完成后自动回到列表继续选模型；`xylem agents` 输出同样状态，`xylem agents --install <id> [--dry-run]` 供脚本调用
- 接入 Hermes Agent：`xylem setup --agent hermes` 通过 `hermes config set` 注册 `providers.xylem`
  （含 `extra_headers.User-Agent: hermes-agent`），key 存 `$HERMES_HOME/.env`
- Windows 支持：发布 `xylem_windows_amd64/arm64.tar.gz`，新增 `scripts/install.ps1`
  （装到 `%LOCALAPPDATA%\xylem\bin` 并写入用户 PATH）；CI 增加 Windows 交叉编译检查
- `xylem version` 检测到新版本时提示：终端下按 Enter 直接更新（旧版本保留为 `.bak-时间戳`）；
  新增 `xylem upgrade`、`--check` / `--no-check` / `XYLEM_NO_UPDATE_CHECK`
- 控制台新增厂商抽屉：「获取密钥 ↗」链接随预设切换（OpenAI / Anthropic / OpenCode），自定义时不显示

### 变更
- TUI 升级到 Bubble Tea v2（`charm.land/bubbletea/v2` v2.2.0）与 Lip Gloss v2（`charm.land/lipgloss/v2` v2.1.1）：
  `View()` 返回 `tea.View`、按键改用 `tea.KeyPressMsg`
- 客户端识别新增 Hermes Agent / OpenCode / omp（此前落到 UA 首词或 OpenAI SDK）
- 自更新在 Windows 上改为「移走旧二进制再写入」，结束 codex app-server 改用 `taskkill`

### 修复
- Hermes Agent 请求在统计里显示为 `OpenAI SDK`：改为注册带 UA 覆盖的 `providers.xylem` 命名 provider

## [0.4.0] - 2026-12-06

### 新增
- `xylem setup --agent opencode`：写入 OpenCode v2 的 `opencode.json(c)`（`providers.xylem` + `model`），TUI 同步支持
- `xylem setup --agent omp`：写入 omp 的 `models.yml`（`providers.xylem`）与 `config.yml`（`modelRoles.default`）
- `/v1/chat/completions` 支持 `stream: true`：非流式调用上游后包装为 OpenAI SSE（含工具调用与 `[DONE]`），opencode 可直接接入
- `message.content` 支持分块数组（`[{"type":"text","text":...}]`），omp 等客户端可直接接入

## [0.3.0] - 2026-12-06

### 新增
- 中英双语：CLI 提示、控制台页面与网关日志支持 `zh` / `en`，默认跟随系统语言
- `xylem lang [zh|en]` 与全局 `--lang` 覆盖；选择写入 `~/.xylem/config.json` 的 `language`
- 控制台语言切换移到侧栏左下，前端默认中文并关闭浏览器自动翻译提示
- 新增模型时可直接从厂商 `/models` 下拉选择（`GET /api/providers/:name/models`），取不到时仍可手动输入
- 请求统计持久化到 `~/.xylem/stats.jsonl`：重启不清零，超过 5000 行自动截断到最近 2000 行

### 变更
- 配置文件写盘统一两空格缩进，方便手改与 diff
- 「保存配置」按钮只在路由页出现，改动后显示未保存标记
- README / CHANGELOG 双语，文档按用途拆到 docs/{guide,design,dev,en}
- 源码注释统一英文；清理未引用的脚本、函数与文案键

## [0.2.0] - 2026-12-06

### 破坏性变更
- **网关与 CLI 合并为单二进制 `xylem`**：不再产出 `ai-gateway`
  - 启动网关：`xylem serve [--addr :10178]`
  - 交互界面：`xylem tui`；`xylem` 无参数时打印帮助
  - Release 制品只剩 `xylem_<os>_<arch>.tar.gz`
- **Go module 路径**改为 `github.com/eomecon/xylem`

### 新增
- 控制台静态资源用 `go:embed` 打包进二进制，`/ui/` 不再依赖运行目录
- 配置文件迁移到 `~/.xylem/config.json`（目录 0700 / 文件 0600，首次加载自动迁移旧 `config.json`）
- 请求统计页展示客户端类型（Claude Code / Codex CLI / curl…）、入口协议、命中模型与耗时
- CLI 子命令改由 cobra 组织（`serve` / `tui` / `setup` / `status` / `agents` / `version`）

### 变更
- 代码分层：`internal/{core,protocol,httpapi,install,web,cli}`，实现代码全部为 `.xgo`
- yap 应用统一到 `app/` 包，根目录不再有 `.yap` 与手写 `.go`
- 路由统一由 `routes/routes.json` 生成（`scripts/gen_routes.py`，CI 校验一致性）
- 新增 `AGENTS.md` / `CLAUDE.md` 与 CI 工作流；README 重写

## [0.1.2] - 2026-12-06

### Fixed
- `xylem version` 恒为 0.1.0：改为构建时用 `-ldflags "-X main.cliVersion=${tag}"` 注入

## [0.1.1] - 2026-12-06

### Added
- Release 同时发布网关二进制 `ai-gateway`（darwin/linux × amd64/arm64）
- README：安装、运行、发布与配置说明

## [0.1.0] - 2026-12-06

### Added
- `xylem` CLI（bubbletea TUI）：选择 Agent（Claude Code / Codex CLI）与模型并写入配置
- `POST /v1/responses`：OpenAI Responses ↔ Chat 桥接，支持 tools / function call 与 SSE 事件
- GitHub Releases 制品（4 平台 CLI）+ `curl -fsSL .../install.sh | bash` 一键安装
