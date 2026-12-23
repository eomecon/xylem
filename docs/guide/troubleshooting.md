# 排错

## 遇到问题，先看这里

报错信息看不懂、配置改了没生效、agent 连不上 —— 这些问题通常有固定的解法。按场景分类，找到你的问题，照着做就行。

## 网关起不来

**`config not found`**：网关不会自动创建配置。

```bash
mkdir -p ~/.xylem && cp config/example.json ~/.xylem/config.json && chmod 600 ~/.xylem/config.json
```

**端口占用**：`xylem serve --addr :8080` 换端口，或 `lsof -i :10178` 找占用进程。

## 构建

**`compile version mismatch` / GOROOT 报错**：本机 gvm 残留旧 GOROOT。

```bash
unset GOROOT
```

**`build output "app" already exists and is a directory`**：`go build ./app` 漏了 `-o xylem`。

**新增路由 404**：没跑 `make gen`，`app/routes_gen.go` 里没有这条路由；`make check` 会直接报出来。

## Agent 接入

**Codex TUI 报 `model provider "xylem" is no longer configured`**
常驻的 `codex app-server` 缓存了改配置前的 provider 列表。

```bash
pkill -f 'codex app-server'   # 然后重开 codex
```

`xylem setup --agent codex` 已会自动处理（检测到 app-server 早于配置修改时间就 SIGTERM）。

**Claude Code 提示模型未知**
`ANTHROPIC_MODEL` 直接写别名（`xylem-auto-1.1`），窗口用 `CLAUDE_CODE_MAX_CONTEXT_TOKENS` 显式给，
不要借一个原生模型 ID 再拿 `modelOverrides` 改名——那样 `xylem status` 看到的是别的名字，
Claude Code 也只会按默认窗口算。`xylem setup --agent claude` 会自动写好这两项，并清掉旧版留下的
`modelOverrides: { "claude-sonnet-4-6": "xylem-v1" }`。

```json
{
  "env": {
    "ANTHROPIC_MODEL": "xylem-auto-1.1",
    "CLAUDE_CODE_MAX_CONTEXT_TOKENS": "128000"
  }
}
```

网关对未知模型名按 `auto` 处理，所以别名可以随便写。

**请求 401**：客户端没带设备 token。检查 `Authorization: Bearer <token>` 或 `X-Api-Key`，
token 来自 `xylem login`（`~/.xylem/credentials.json`）；本机 / 私网地址默认放行。

## 压缩没生效 / 首 token 变慢

**先确认请求到底走没走 bili**

```bash
curl -s 127.0.0.1:8787/__bili/health     # 共享实例活着才有响应；自建实例把端口换成 18790
curl -s 127.0.0.1:8787/__bili/stats      # 看有没有请求经过
```

`/__bili/stats` 里 `blindTunnels` 不为 0 说明有流量但是**盲隧道**（bili 只转发、不压缩）。这种情况通常是：
上游不在 `mitm.domains` 白名单里（MITM 模式），或者客户端其实没指向 `/bili/` 前缀，而是直连了网关。
另外看一眼 Agent 配置里的 base URL：开了压缩时它应形如
`http://127.0.0.1:8787/bili/http://127.0.0.1:10178`，没开则是 `http://127.0.0.1:10178`。

**日志里的 `[route]` route-miss 警告**

`providers` 的键是**上游** URL，不是 bili 自己的端口。让 Agent 走
`<bili>/bili/http://127.0.0.1:10178/v1` 时，请求的上游是网关，所以窗口声明必须写在
`providers["http://127.0.0.1:10178"]` 下；写成 `:8787` / `:18790` 匹配不到任何请求，
声明被静默忽略，bili 只能按兜底窗口运行并打 `[route]` route-miss 警告。
键的匹配规则（最长前缀、`key + "/"` 边界）见 billion-context 自己的
`docs/configuration.md` 的 Providers 一节。

**8787 / 18790 / 10178 是哪个**

| 端口 | 归属 |
|---|---|
| `8787` | 本机**共享**的 bili 用户区守护，可能是别人启动的，xylem 只读探测、复用，绝不改它的配置 |
| `18790` | `xylem bili deploy` 起的 **xylem 自建**实例，配置在 `~/.config/billion-context/xylem.json` |
| `10178` | xylem 网关本身，与压缩无关 |

`xylem bili status` 一眼能看出现在是哪种：`mode: reuse`（8787 共享）/ `mode: own`（18790 自建）/
`mode: absent`（都没有）。`origin` 给出实际端点，`version` 是 bili 版本。

**回退到直连**

```bash
xylem setup --agent claude         # 不带 --compress，默认直连；按需对每个 Agent 跑一次
xylem bili stop                    # 只停 xylem 自建的 xylem-bili，绝不动 8787 的共享实例
xylem bili stop --purge            # 同时删掉单元文件与自建实例的配置
```

`stop` 会改机器状态。只想让某个 Agent 先回直连、保留实例继续给别的 Agent 用，就只跑 `xylem setup --agent <id>`。

## 其它

**统计页数字不增长**：确认请求打到的是当前进程的端口；统计追加到 `~/.xylem/stats.jsonl`，重启后从该文件恢复。

**Release 装到旧版本**：`releases/latest` 有新版本 CDN 延迟，用 `XYLEM_VERSION=vX.Y.Z` 指定。

**控制台改了配置但没生效**：`PUT /api/config` 会整体覆盖；若页面加载的是旧数据，
刷新后重试，避免用过期快照覆盖新配置。
