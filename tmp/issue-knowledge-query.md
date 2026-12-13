## 现象

agent 反复踩同一个坑时，每次都是从零开始想，不知道这个报错在同一个仓库里已经被修过三次。`trajectory-store.md` 已经铺了数据层（`trajectory` / `step_event` / `solved_by`），但数据躺在那里，没人查。

## 期望

- 查询 API：`POST /api/knowledge/query`，返回 `solved_by` 图遍历结果
- 主动注入：请求到达时查知识库，命中则在 messages 前注入 system 消息
- 错误模式提取：从 stderr 里抽关键片段（前 200 字符 + 折叠路径/数字）
- 和熔断协同：熔断硬拦，知识库软劝

## 范围

### 要做的

- P0：`QueryKnowledge` + 错误模式提取
- P1：`HandleChat` 主动注入
- P2：`/api/knowledge/query` 端点
- P3：配置段 + 观测字段
- P4：控制台知识库视图

### 明确不做的

- 不做语义匹配（不调用模型判断"这两个报错是否相似"）—— 只用字符串 `CONTAINS`
- 不做跨用户数据共享 —— `repo_hash` 隔离，不跨机器同步
- 不做实时学习 —— 知识库只读 `trajectory` 表，不自己维护额外状态
- 不做修复验证 —— 注入的提示词不保证模型会采纳，只保证"递过去"
- 不改客户端 —— 提示词走正常 system 消息

## 验收

- [ ] 一次 Claude Code 会话跑完，`trajectory.jsonl` 有轮次链，`solved_by` 边已建
- [ ] 下一次相同报错到来时，`RequestLog.knowledge_injected > 0`
- [ ] 注入的 system 消息里包含"历史上是这样修好的" + 至少一条修复轨迹
- [ ] `min_confidence=0.8` 时，低置信度的不注入
- [ ] `cross_repo=false` 时，只匹配同 `repo_hash` 的修复
- [ ] `/api/knowledge/query` 返回 JSON，包含 `matches` 数组
- [ ] 关掉 `knowledge.enabled` 时，主路径行为与改造前完全一致（回归）

## 设计文档

`docs/design/knowledge-query.md`
