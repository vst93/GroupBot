> **v2 历史 ADR**：保留实现来源与当时限制，不作为 v3 开发依据。SDK/Context Assembler/Codex ephemeral 等冲突设计由 [ADR 0014](0014-v3-native-ownership-and-parallel-probe.md) 取代；可复用业务部分须按 `plan-v3/` 重新验收。

# ADR 0011：Goal 成果 Artifact 与审批收件箱

- 状态：已采纳（P1 后续纵向切片）
- 日期：2026-12-01

## 背景

P0 Task 的 `result_note` 是执行者自报，不足以作为 Goal 完成证据；请求人也不能通过文本提及或模型工具直接取得额外权限。P1 需要可审计成果记录、明确的 Owner 决定与 Web 控制面。

## 决策

- `register_artifact` 只允许当前活动 Run 的 Agent 为自己已认领的同组 Task 提交 Artifact。记录类型、标题、摘要、URI/版本/hash、来源 Run/Task、revision 和 review status。模型提供的 URI、hash、summary 都是未验证声明；系统不读取任意路径、不声称已运行所述测试。
- 已关联 Goal 的 Task 在 Agent 请求完成前必须先提交本 Run 的 Artifact。任务完成时记录 `completion_run_id`；Goal 仅允许显式 Owner `complete`，并且至少有一个 Task、所有 Task 均 completed、每项至少有一个来自其当前完成 Run 且 approved 的 Artifact、无关联未完成 Scheduler Job/Run、关联 Mission active。Owner reset 会清除 `completion_run_id`，使前一次尝试的批准 Artifact 不能满足新尝试。迁移 011 将既有 completed Task 的最后 claim Run 回填为完成 Run，以兼容升级并仍拒绝来源不匹配的旧 Artifact。全部状态在 SQLite 与乐观 revision 内验证。
- Owner 可批准或退回 `submitted` Artifact。Goal Task 已完成但 Artifact 被拒绝时，Owner 可通过 reset 让 Task 回到 pending，擦除旧 result note 并重新认领；已批准 Artifact 状态不可二次改写。
- Agent `request_approval` 创建只读提案，参数 JSON 规范化后计算包含 action 的 SHA-256，Run 内相同 action+参数拒绝重复；敏感键（password/secret/token/API key/authorization/cookie）拒绝存储。Owner 决策依赖 expected revision，拒绝陈旧或重复决定。
- **批准只表示 Owner 对所列 action/arguments 的决定记录，不会执行动作、不授予工具权限、不替代独立授权检查。** 当前不提供提案执行器或过期策略；未来执行端必须复核当前请求、参数 hash、权限与状态。
- Owner Web 控制面管理 Mission/Goal、显式入队一次 Run、pause/resume、Group pause/不可逆 stop，以及 Artifact/审批收件箱。PWA 不显示凭证；普通审批不会重试 Run 或执行副作用。

## 后果与限制

- Artifact approval 是 Owner 的人工采纳，并不等于自动化测试、独立 Agent 评审、CI 证明或来源 URI 的真实性。
- Goal 没有持续探索、周期心跳和自动调度；入队 API 明确触发单次工作。Mission/Goal 的完成只能由 Owner 显式发起。
- Approval 请求尚无过期策略与执行绑定；一项通过记录不构成安全授权 token。真实模型质量、费用和工具选择仍按专用额度实测。
- 状态、tool calls、审计事件与控制 API 保留 SQLite 事务边界；模型输出和 Artifact 内容仍按不可信数据呈现。
