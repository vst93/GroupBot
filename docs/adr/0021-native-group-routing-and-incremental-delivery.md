# ADR 0021：原生群聊路由与逐事件投递基础

- 状态：accepted for bounded engineering slice; delivery contract remains open
- 日期：2026-12-01
- 关联：ADR 0017–0020、plan-v3/CONTEXT.md、COLLABORATION.md、NATIVE_INTEGRATION.md、SECURITY.md

## 背景

已交付的 native runtime 仅支持可信本地手动私聊。旧群聊会通过 legacy runtime 路径创建 Run，不能将 native Agent 混入该路径；而完全拒绝群聊会使核心 Group-first 产品无法推进。

## 决策

1. 增加显式 `native_groups` 标记。仅 owner 明确创建的 native group 使用原生路径；既有组保持既有执行语义。native group 成员必须是有效 native Agent，不混合执行器。
2. 复用已有 main conversation 与 group-linked conversation 作为子话题边界。成员分别拥有独立 `(conversation, agent, binding generation)` 原生 Session；服务端按现有 structured `mentions` 精确路由。无 mention 时负责人优先，否则 membership 首成员。未选中成员有显式 exclusion 记录，不被唤醒。纯文本 mention 解析目前不支持。
3. 016 是 additive native-development-only migration：保留业务 event 与 per-session delivery 的来源、因果根、revision、priority、状态、attempt 和 execution fence。event/delivery 与 user/assistant 业务消息在同一事务。模型 reply 的来源作者通过 `native_self_origin` exclusion，不能唤醒其作者。非目标成员的用户消息仍留在其 inbox 为 pending（不建立 Run、不启动模型），后续明确唤醒时可消费尚 pending 的相关群聊事件，避免把 selective wakeup 误做永久丢弃。017 安全回填 016 早期 `not_selected` 且 `run_id IS NULL/attempt=0` 的成员消息到 pending；这些事件没有通过 durable submission barrier，未进行 native prompt 写入。
4. 仅被路由的成员触发运行；NativeInput 读取当前用户指令及有限的 pending event bundle，不重放旧 Pi 历史。提交前的 pending event 与当前 run/fence 绑定，提交、接受、结算/unknown 分别写状态；已终态事件不因其他消息而隐式确认。未知不自动重试。SQLite fencing 不证明 OS 进程停止或外部副作用唯一。
5. Membership revoke 拒绝 busy/quarantined Session。可撤权时退休其原生 Session；同 binding generation 不可再加入，须显式重绑以生成全新上下文。已发送内容无法撤回。
6. Owner 的只读 native-deliveries 查询按完整 message sequence 分页，保证单一事件所有成员收据处于同一页。`next_cursor` 是展示/核对游标，不确认、不跳过 pending/unknown，不触发重放。
6. 当前 native group 只允许 owner 手动消息触发；scheduler jobs 对其拒绝。模型工具依旧全部关闭。此 ADR 不授予组织工具权限或自治权限。

## 已知缺口

Web 已新增 native 组创建/成员筛选、成员状态、逐成员结构化 @，创建/mention 组合有 Vitest 与 Chromium fixture 检查；专属子话题管理 UX、生产化错误/重试状态仍有缺口。只读 delivery API 当前可按完整消息事件序分页，但不等于 ACK。Extension→服务端 scoped authorization、完整 idempotency/audit、按目标 Session 查询与 cursor、群聊故障矩阵与全量 race 仍未交付。真实 Pi CLI + synthetic Provider 的产品 E2E 已验证基本默认路由/结构化 mention/self-exclusion/子话题 Session、后续被唤醒成员读取先前 pending 群消息、事件分页不拆成员回执，各 3 次 race；不构成真实模型或完整可靠投递验收。不得宣称完整可靠投递或 exactly-once。

## 取舍

使用结构化 Agent ID mention 避免名称歧义；旧 group 路径不自动迁移。队列只对明确目标创建 Run，其他成员事件标为不选中，避免群聊每条消息唤醒所有 Agent，同时保留审计记录。Native Session 文件与模型历史仍由 Pi 管理。
