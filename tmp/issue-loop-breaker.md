## 现象

coding agent 卡住后会反复做同一件事 —— 同样的工具调用、同样的参数、同样的失败。每轮都完整走一遍模型，几万 token 一轮，十轮就是几十万。请求日志里每条都是 200、都有正常 usage，从统计页完全看不出「这个会话已经空转了十分钟」。

## 期望

- 网关在内存中维护轻量 SessionState（按请求头或特征哈希识别会话）
- 检测到连续 N 轮（默认 4 轮）高度相似的 Tool Call 参数或连续工具报错时，拦截请求
- 返回 HTTP 200 的结构化提示词（不是 4xx），强制模型停止重试或切换思路
- 提示词末尾注明「This message was produced by the gateway, not by the model」

## 范围

### 要做的

- P0：`ToolError` 保留 + 签名计算 + `loop` 规则 + 非流式拦截
- P1：流式拦截（复用 `streamFallback`）+ `error` 规则
- P2：配置段 + `X-Xylem-Breaker: off` + 观测字段
- P3：控制台标记 + 退出码解析增强

### 明确不做的

- 不做语义判断（不读代码内容、不判断「它在修什么」）—— 只看工具调用签名
- 不自动换模型或换 prompt 重发 —— 那是路由和客户端的事
- 不落盘会话状态 —— 内存态，重启丢失可接受
- 不跨机器共享 —— 单机网关，多实例部署时各判各的
- 不改客户端 —— 提示词走正常 assistant 消息

## 验收

- [ ] 构造 4 轮相同 tool call 的请求序列，第 4 轮收到 200 + 熔断提示词
- [ ] 第 4 轮换成不同参数 → 不拦，正常转发
- [ ] 连续 4 轮 `is_error: true` 的 tool_result → 按 `error` 规则拦下
- [ ] 没有 tool 的普通对话，重复 10 次 → 一次都不拦
- [ ] 流式请求命中时，客户端收到合法 SSE（含 `[DONE]`）
- [ ] `X-Xylem-Breaker: off` 时同序列一拦都不拦
- [ ] `stats.jsonl` 被拦的记录 `breaker` 有值、`tokens_in` 接近 0
- [ ] 60 分钟后 map 里没有残留会话（idle 回收生效）

## 设计文档

`docs/design/loop-breaker.md`
