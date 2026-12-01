> **v2 历史 ADR**：保留实现来源与当时限制，不作为 v3 开发依据。SDK/Context Assembler/Codex ephemeral 等冲突设计由 [ADR 0014](0014-v3-native-ownership-and-parallel-probe.md) 取代；可复用业务部分须按 `plan-v3/` 重新验收。

# ADR 0010：P1 目标状态、租约与显式调度

- 状态：已采纳（P1 首个纵向切片）
- 日期：2026-12-01

## 背景

P0 Task 是可认领工作项，不具备 Goal 生命周期、持续自治、定时唤醒或运行租约。P1 必须先建立 Go/SQLite 权威状态及用户控制，避免将聊天文本当作任务授权或在副作用未知时自动重放。

## 决策

- Mission 每小组最多一个、可选；Goal 必须携带至少一条验收标准，创建后为 draft，显式 start 后 active。Mission/Goal 更新使用 expected revision，状态迁移由 Go 校验。
- P0 Task 可可选关联同组 Goal。绑定 Goal 的 Task 仅在 Goal（及可选 Mission）active 时可认领；Goal pause 不清理 pending Task，也不会伪称终止在途副作用。若有 claimed/needs_review Task 或活动 Run，pause/cancel 返回冲突，由操作者先安全处理。
- P1 Agent 可通过 Go `create_task` 工具在现有 active Goal 中拆分 bounded Task；Tool 不得创建 Goal/Mission、改变 owner/Group 或绕过 stopped/paused control。Go 绑定创建 Run、校验 Goal/Mission 状态，并复用 Task work fingerprint 和按 Run/call_id 的 tool 幂等日志。
- Agent Drive 的 L0–L3、focus、enabled 有独立 owner-controlled revision；Drive 默认 L0，不因创建 Agent 自动启用自主推理。Drive 配置本身尚不触发周期探索。
- 持久 scheduler job 只能由明确 API 创建，绑定 owner、Group、Group 成员 Agent、Goal/Task 和唯一 event key；数据库事务保证去重。若 Job 只绑定 Task 且该 Task 有 Goal，创建时必须继承 GoalID，ClaimJob 还基于 task 关联 Goal 做防御性 gating；migration 013 回填旧 Job 的 Goal scope，避免升级后 task-only Job 绕过 Goal/Mission pause gating。当前服务 worker 把它转成指定成员的一条可信 mention 消息，消息幂等键固定为 job ID。Run 终态回写 scheduler job；请求内容作为不可信用户上下文，不提升权限。
- Job lease 由本地 Go service 标识，带递增 fence、attempt、deadline、heartbeat。heartbeat/finish 均要求当前 lease owner/fence 且 deadline 尚未到期；即使 Watchdog 尚未将过期租约改为 interrupted，过期持有者也不能完成 Job。进程重启或租约过期后标记 interrupted，不自动重放可能有外部副作用的工作；须未来引入明确核对/重试策略。
- Group execution control 支持 running/paused/stopped 与乐观 revision。服务入口先校验 state/reason 与 owner-scoped revision，再取消任何 Run；同一 Service 内串行化控制变化，持久化时由 Storage 再次校验 revision。Pause/stop 先取消所有组 Run 并等待 Worker 退出，再提交状态；超时则不伪称已停止。暂停/停止后阻止新群聊 Run 和 scheduler job；停止不可由普通 resume 解除。陈旧 revision 或无效状态不能仅因请求而取消活跃 Run。
- 当前尚无周期/自主探索、长租约外部持有者 heartbeat 续租、完整 Watchdog 指标、Codex Runtime 或 Pi/Codex 成员协作。Artifact、审批与 Owner evidence gate 在 [ADR 0011](0011-goal-artifact-review-and-approval-inbox.md) 后续切片增加；普通非 Goal Task completion note 仍是执行者自报。本 ADR 不为后续能力宣称通过。

## 后果

- SQLite 唯一权威；job 消息和 Run 仍经过既有 Inbox、Run、幂等与权限链。
- 外部副作用 exactly-once 无法保证；fencing 只保护数据库业务状态，不控制宿主之外的副作用。
- 群聊暂停不删除历史、不取消 pending Task；重启可恢复状态但不会自动重放过期 lease。
- Group stop 是服务端执行控制，不等价于 OS 沙箱或阻止宿主绕过 GroupBot。
