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
  "cache": { "mode": "auto", "ttl": "5m" }
}
```

`providers` 数组的顺序就是优先级与兜底顺序；`routing` 只用于按意图覆盖评分权重（可整段省略）。
旧配置里的 `preference` / `strategy` / `preference_order` / `fallback_chain` 不再生效，
其中 `preference_order` 会被读取一次做迁移，保存时丢弃。
`trajectory` 和 `knowledge` 段在读取时忽略，下次保存时丢掉，不会因此启动失败。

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

- token 只存 SHA-256 哈希，写在配置目录的 `auth_tokens.json`（权限 0600）；原始值只在签发时返回一次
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
