## 现象

`stats.jsonl` 和 SurrealDB 里的 `stats` 表记录的是每次请求的账单，回答不了：同一个 `go test` 失败过几次？最后是哪一版改动让它过的？这个仓库里 `nil pointer` 这类报错通常要几轮才能修好？

## 期望

- 通过回调旁路（不是 `io.TeeReader`）零阻塞累积 chunk，写入 `~/.xylem/trajectory.jsonl`
- SurrealDB 投影三张表：`trajectory`（会话链）、`step_event`（工具调用）、`rule`（提炼规则）
- 用 `solved_by` 图边连接失败 step 和修复 trajectory
- 延迟回填：响应时写 `outcome=pending`，下一轮请求到达时用 `tool_call_id` 配对回填 `exit_code`

## 范围

### 要做的

- P0：`trajectory.jsonl` 写入 + `step_event` 配对回填
- P1：两张表 + `TrajectorySink` 投影
- P2：`solved_by` 边 + 判定规则
- P3：`rule` 表 + 从多次修复里聚合
- P4：控制台轨迹视图 + `LIVE SELECT` 实时看

### 明确不做的

- 不做实时阻塞写入 —— 旁路的定义就是不进主路径的关键路径
- 不在网关里跑 LLM 提炼规则 —— `rule` 只由结构聚合产出
- 不存原始 SSE 字节（除 `debug.raw_sse` 调试开关）
- 不替代 `stats` —— 一个记账单，一个记过程
- 不做跨用户数据共享 —— `repo_hash` 隔离，不跨机器同步

## 验收

- [ ] 一次 Claude Code 会话跑完，`trajectory.jsonl` 有轮次链，`stats` 表不受影响
- [ ] 关掉 `trajectory.enable` 时，主路径行为与改造前完全一致（回归）
- [ ] 失败的 `go test` step 在下一轮请求到达后 `outcome=failed` 且 `exit_code` 有值
- [ ] 修好之后，`SELECT * FROM step_event WHERE outcome='failed' FETCH ->solved_by` 能返回修复它的轨迹
- [ ] 同一份 WAL 重放两次，不产生重复行（幂等）
- [ ] `stderr_summary` 里没有绝对路径中的用户名、没有 `sk-` 开头的令牌
- [ ] 写文件失败（磁盘满）时，转发不受影响，只有一条 warn 日志

## 设计文档

`docs/design/trajectory-store.md`
