## 现象

Claude Code 经网关打模型时，每一轮都在全量计费。客户端明明发了 `cache_control`，网关收到就丢了，上游从没见过它。

## 期望

- Anthropic 入口 → Anthropic 上游：透传 `cache_control`，第二轮起 `cache_read_input_tokens > 0`
- OpenAI/Responses 入口 → Anthropic 上游：auto 模式注入顶层 `cache_control`
- 百炼：content 数组化 + 透传 `cache_control`
- 豆包/腾讯：剥离 `cache_control`，注入 `prompt_cache_key`
- OpenAI/DeepSeek：剥离 `cache_control`，靠上游自动缓存

## 范围

### 要做的

- P0：Anthropic 入口 → Anthropic 上游透传
- P1：OpenAI/Responses 入口 → Anthropic 上游 auto 注入
- P2：百炼 content 数组化 + 透传
- P3：豆包/腾讯 `prompt_cache_key` 注入
- P4：OpenCode Go session header + 控制台命中率

### 明确不做的

- 不改 `Message.Content` 为 parts 结构（块级极小粒度断点收益低，改动面大）
- 不做缓存内容的管理（预热、失效、跨用户共享）—— 各家语义不同，超出网关职责
- 不代理显式 Context API（豆包的按存储计费那一套）—— 是另一套计费模型
- 不改客户端 —— Claude Code 等自己会发标记，网关只负责不丢

## 验收

- [ ] Claude Code 经网关打 Anthropic 上游，第二轮起 `cache_read_input_tokens > 0`
- [ ] `mode=off` 下不带任何缓存字段（回归）
- [ ] 打 OpenAI/DeepSeek 时请求体里没有 `cache_control`（剥离生效）
- [ ] 百炼上游收到数组 content，且 `cache_control` 保留
- [ ] `mode=passthrough` 下客户端没给标记就不注入
- [ ] `stats.jsonl` 能区分「未命中」与「上游不支持」

## 设计文档

`docs/design/prompt-caching.md`
