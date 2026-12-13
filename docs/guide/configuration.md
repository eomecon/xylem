# 配置

## 写一次，以后不用改

每个 agent 的配置文件位置、字段名、格式都不一样。手改容易漏一项，漏了要到报错才知道。

`xylem tui` 把配置收成两个选择：用哪个 agent、用哪个模型。剩下的它写进去，写之前先备份。

如果更喜欢手写，配置文件在 `~/.xylem/config.json`（保存时统一两空格缩进）：

- 目录权限 `0700`，文件权限 `0600`
- 环境变量 `AI_GATEWAY_CONFIG` 可指定其他路径
- 网关**不会自动创建**配置，缺失时启动报错

## 示例

见 [`config/example.json`](../../config/example.json)：

```json
{
  "api_key": "sk-<平台 key：客户端 → 网关>",
  "language": "zh",
  "providers": [
    {
      "name": "opencode",
      "api_type": "openai",
      "base_url": "https://opencode.ai/inference/go/v1",
      "api_key": "<厂商 key>",
      "timeout_ms": 120000,
      "models": [
        { "name": "deepseek-v4.1-flash", "display": "DeepSeek V4.1 Flash",
          "quality": 0.8, "cost": 0.02, "latency_ms": 900, "max_context": 128000 }
      ]
    }
  ],
  "routing": {
    "intent": {
      "chat": { "quality_band": 0.55, "cost_weight": 0.75, "latency_weight": 0.25 }
    }
  },
  "cache": { "mode": "auto", "ttl": "5m" },
  "trajectory": { "enable": true, "retention_days": 14 },
  "knowledge": { "enabled": true, "min_confidence": 0.5, "max_injects": 3, "cross_repo": false },
  "storage": {
    "surrealdb": {
      "enable": true,
      "endpoint": "ws://127.0.0.1:20202",
      "namespace": "xylem",
      "database": "gateway"
    }
  }
}
```

`providers` 数组的顺序就是优先级与兜底顺序；`routing` 只用于按意图覆盖评分权重（可整段省略）。
旧配置里的 `preference` / `strategy` / `preference_order` / `fallback_chain` 不再生效，
其中 `preference_order` 会被读取一次做迁移，保存时丢弃。

## 统计文件

请求统计单独存放在 `~/.xylem/stats.jsonl`，每行一条请求记录（时间、来源、客户端、请求模型、实际路由、状态、耗时、tokens）。重启后从该文件恢复计数与最近 200 条记录；超过 5000 行时自动截断到最近 2000 行。删除该文件即可清零。

## 字段

**顶层**

| 字段 | 说明 |
|---|---|
| `api_key` | **已废弃**：不再用于认证。客户端改用设备 token（`xylem login`），本机/内网免登录 |
| `language` | 界面语言 `zh` / `en`；留空则跟随系统 |
| `providers[]` | 厂商列表；数组顺序 = 厂商优先级 = 失败兜底顺序 |
| `routing.intent` | 按意图覆盖质量带/成本/延迟权重，缺省用内置值（见 `docs/design/routing.md`） |

**provider**

| 字段 | 说明 |
|---|---|
| `name` | 厂商名，也是 `provider:model` 的前缀 |
| `api_type` | `openai` 或 `anthropic` |
| `base_url` | 上游地址，需包含版本段，如 `.../v1` |
| `api_key` | 厂商 key |
| `timeout_ms` | 单次请求超时 |
| `enabled` | 缺省启用，`false` 停用 |
| `models[]` | 该厂商可用模型 |

**model**

| 字段 | 说明 |
|---|---|
| `name` | 上游真实模型名 |
| `display` | 控制台显示名，留空用 `name` |
| `quality` / `cost` / `latency_ms` | 选型权重，0–1 / 相对成本 / 毫秒 |
| `max_context` | 上下文窗口，供 `auto` 过滤 |
| `enabled` | 缺省启用，`false` 停用 |

## 语言

- 解析顺序：`--lang` > `XYLEM_LANG` > 配置里的 `language` > 系统语言（`LC_ALL` / `LC_MESSAGES` / `LANG`）
- 系统语言不是中文时使用英文
- `xylem lang <zh|en>` 会把选择写回本文件；控制台右上角的切换按钮同样写入

## 认证与密钥处理

推理入口（`/v1/*`）的认证有两种方式：

| 来源 | 说明 |
|---|---|
| 本机 / 内网 | 回环与 RFC1918 私网直接放行（docker 端口映射的来源是网桥私网地址，也在这里）|
| 设备 token | 远程客户端跑一次 `xylem login`，浏览器确认后签发，存 `~/.xylem/credentials.json` |

- token 只存 SHA-256 哈希（SurrealDB 的 `auth_token` 表），原始值只在签发时返回一次
- 默认 90 天有效，网关重启不失效；控制台可查看并撤销
- `XYLEM_AUTH_TRUST_CIDRS` 覆盖默认信任网段；`XYLEM_AUTH_REQUIRE_LOCAL=1` 连本机也要 token
- `config.json` 的 `api_key` 已废弃，不再参与认证
- `GET /api/config` 返回时对厂商 `api_key` 打掩码；保存时掩码值保留原值
- 厂商 key 不要提交、不要打印、不要写进日志

## Prompt 缓存

`cache` 段决定网关对 **Anthropic 协议**上游（`api_type: anthropic`）的 `/messages` 出站请求带不带
prompt cache 标记。它只管「网关照客户端的意思发什么」，不改入站请求。非 Anthropic 上游完全不受影响。
不写这一段就是 `auto`。

| 字段 | 说明 |
|---|---|
| `mode` | `auto` / `passthrough` / `off`；**留空和写错的值都折成 `auto`**，所以 `auto` 就是默认 |
| `ttl` | `5m` / `1h` / 留空（留空 = 用上游自己的默认）。网关发出的标记用它；客户端自己写了 `ttl` 的，留客户端的 |

- `auto`：客户端**没带** `cache_control` 时，网关在出站请求上加**请求级** `cache_control: {"type":"ephemeral"}`
  （Anthropic 的自动缓存：一个字段覆盖整个前缀，随轮次移动）；客户端**带了**标记就原样保留，只在客户端没写
  `ttl` 的地方补上配置里的 `ttl`
- `passthrough`：完全照客户端写的发，网关一个标记都不加
- `off`：一个缓存标记都不加，出站 body 与升级前逐字节相同

⚠️ `auto` 会**改写 Anthropic 出站 payload**：升级后即使配置文件里根本没有 `cache` 段，没带标记的客户端
也会收到网关补上的请求级 `cache_control`。这不是纯增量。想保住升级前的字节，写 `"mode": "off"`；
想只跟随客户端、网关绝不自己补，写 `"mode": "passthrough"`。

## 执行轨迹

`trajectory` 段把「agent 到底做了什么、哪条命令报错、后来怎么修好」记成过程账本
（`~/.xylem/trajectory.jsonl`），和 `stats.jsonl` 的请求账本并列。**默认开启**。

默认开就等于默认落盘，所以先说清写了什么：每条请求一行，含客户端 / 模型 / repo_hash、本轮助手回复的
**前 200 字符**、工具调用的名字与参数哈希、执行的命令、退出码、stderr 摘要（前 500 字符，`sk-…` 打码、
home 目录折成 `~`）、token 数与时间戳。完整对话不落盘。

| 字段 | 说明 |
|---|---|
| `enable` | 总开关，默认 `true`；显式写 `false` 才关 |
| `enable_repos` | 仓库白名单；非空时只有命中的仓库才记录 |
| `exclude_repos` | 仓库黑名单；命中即不记录，优先于白名单 |
| `retention_days` | WAL 保留天数，默认 `14`；`<= 0` 或不写都按 14 天处理，没有关闭清理的写法 |

仓库列表的每一项可以是 repo_hash、`remote.origin.url`，或工作目录的 base name（大小写不敏感）。

写入是严格旁路：磁盘写失败只打一条警告，转发的请求不会因此失败或被阻塞。不想让它落盘就显式写
`"trajectory": { "enable": false }`；关掉后不再新增行，已有文件可手工删除。

## 知识库注入

上一条工具结果**失败**时，网关去查历史上同样报错的修复记录，把最可信的几条做成一条 system 消息插到
对话最前面（标记 `[XYLEM_KNOWLEDGE]`），让模型先看历史修复再动手。开关关着、或没有可注入的匹配时，
这一步是 no-op。默认开启。

| 字段 | 说明 |
|---|---|
| `enabled` | 总开关，默认 `true`（缺省即开，写 `false` 才关） |
| `min_confidence` | 置信度下限，默认 `0.5`；低于它的匹配不注入 |
| `max_injects` | 单次最多注入几条，默认 `3` |
| `cross_repo` | 是否允许跨仓库匹配（repo_hash 为空的通用修复），默认 `false` |

数据从哪来：注入依赖 SurrealDB 里已有的历史修复——数据库可用时查投影；数据库不可用时退回扫本地
trajectory WAL（所以只要 `trajectory` 开着、本机有历史，注入仍能工作）。两边都没有数据时查询返回空、
一条都不注入、也不会报错 —— 注入失败永远是 no-op，不会让请求失败。

不写这一段行为和默认值一致（开）；要关掉写 `"knowledge": { "enabled": false }`。

## SurrealDB 投影

`storage.surrealdb` 决定运行时状态（请求历史、执行轨迹、修复知识）是否投影到 SurrealDB 以获得结构化查询。
**默认开启**；显式写 `false` 才关，关掉后只用本地文件账本（`stats.jsonl` / `trajectory.jsonl`）。
起库与接线的完整步骤见 [SurrealDB 集成](surrealdb.md)。

| 字段 | 说明 |
|---|---|
| `enable` | 总开关，默认 `true`；显式写 `false` 关闭 |
| `endpoint` | WebSocket 地址，默认 `ws://127.0.0.1:20202`；compose 内是 `ws://surrealdb:20202` |
| `namespace` | 默认 `xylem` |
| `database` | 默认 `gateway` |
| `allow_raw_sql` | 是否放行 `/api/stats/query` 的裸 SurrealQL，默认 `false`；只在监听 loopback 时建议开 |
| `batch_size` | 投影泵单批条数，默认 `200` |
| `flush_interval_ms` | 投影泵刷写间隔，默认 `1000` |
| `retention_days` | 历史保留天数，默认 `14`，超期由定时 `DELETE` 清扫（不是原生 TTL） |
| `sweep_interval_ms` | 清扫间隔，默认 `3600000`（1 小时） |

**数据库不可用时会降级，不会拖垮网关**：

- 默认开启（或显式 `true`）但**连不上**数据库（地址不通、实例没起）：启动打一条警告，自动退回文件账本，
  网关照常服务；数据库起来后投影自动接上
- **认证失败**（数据库在、凭据错）：只有**显式写了** `"enable": true` 时才启动失败退出 —— 配置写错不该被
  静默吞掉；默认开启（没写 `enable`）时认证失败也降级回文件账本，只打一条警告
- `knowledge` 注入的可查数据来自数据库或本地 trajectory WAL：数据库不可用时退回扫 WAL，本地也没有历史时
  查询返回空、不注入、不报错
- 显式写 `"enable": false` 则完全不连数据库，只用文件账本

**凭据不在配置文件里**：只从环境变量 `XYLEM_SURREAL_USER` / `XYLEM_SURREAL_PASS` 读。`config.json`
会被备份、会被 `GET /api/config` 返回、会被贴进 issue，密码写进去就等于泄漏。无认证实例
（`surreal start --unauthenticated`）两个变量留空即可。

## 死循环熔断

同一会话连续 4 轮发出完全相同的工具调用时，网关直接返回一条合成回复（正文含
`XYLEM_LOOP_BREAKER`），提示模型换思路，不再请求上游。

- 会话识别顺序：`X-Session-Id` / `X-Opencode-Session` / `X-Conversation-Id` /
  `X-Claude-Code-Session-Id` / `X-Claude-Session-Id` 头 → 客户端特征哈希（客户端 + 工具 + 首条用户消息）→ 识别不出就不熔断
- 客户端可用 `X-Xylem-Breaker: off` 对单次请求关闭
- 部署侧用 `XYLEM_BREAKER_ENABLED=false`（`0` / `off` / `no` 同义）整体关闭；不设即默认开启
- 熔断后进入 90 秒冷却期，期间继续拦截；冷却结束先放行一次，窗口重新计数
- 会话状态存在内存里，闲置 10 分钟后由后台清理

## 迁移

旧版本把 `config.json` 放在仓库根目录。启动时若发现旧文件且 `~/.xylem/config.json` 不存在，
会自动迁移并在终端提示；旧文件保留不动。
