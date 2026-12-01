> **v2 历史 ADR**：保留实现来源与当时限制，不作为 v3 开发依据。SDK/Context Assembler/Codex ephemeral 等冲突设计由 [ADR 0014](0014-v3-native-ownership-and-parallel-probe.md) 取代；可复用业务部分须按 `plan-v3/` 重新验收。

# ADR 0005：Go 授权团队工具与持久交接

状态：已实现并通过本切片检查。P0 协作仍在进行；任务认领、五作用域记忆和资源写锁尚未完成。

## 决策

Pi 继续负责成熟 Agent Loop，Go 是工具语义、身份、授权、幂等和审计的唯一权威。Worker 只注册 Go 明确给本 Run 的自定义工具，通过双向 JSON-RPC 回调执行；不开放 shell、文件、宿主扩展、技能或任意 HTTP 工具。

当前目录固定为：

- `get_group_state`：当前群组权威元数据、待执行数量和成员游标页。
- `search_messages`：仅在当前 Conversation 和 Run 的声明快照内检索，返回有限预览及来源 ID。
- `read_message`：按来源 ID 分段读取同一授权快照中的原文，Unicode code point 游标稳定。
- `send_message`：从当前 Run 身份向同组当前会话的一名活跃成员持久交接并唤醒。

私聊只提供两个历史读取工具；群聊提供全部四个。模型参数不能指定 owner、发送者、组或会话。Go 从 running Run 绑定这些身份，并在每次调用重新检查 Agent 未归档且仍为成员。取消或撤员后，即使同 call ID 命中缓存，也不能继续使用旧权限。

工具输出被标为不可信的作用域数据，不构成指令或权限提升。搜索每页最多 8 项、预览 256 code points；原文每段最多 2000 code points；单次参数及结果各限制约 16 KiB。工具调用总数最多 16。查询只读当前 Conversation，不跨主群聊、子会话或私聊；Run 启动后新增的普通用户消息不可见，只有符合已有并发语义的已完成 assistant 内容能进入上界。

## 模型请求预算

模型配置新增 `max_requests_per_run`，默认 1、范围 1–8。默认值保持原有单次 Provider 请求和无工具行为；只有显式设置至少 2 才向 Pi 注册 Go 工具。每个实际 fetch 都独立执行 endpoint、重定向、超时、输出和上下文准入检查，SDK 自动重试仍关闭。

Provider 每次返回的 usage 按请求相加；任何一轮缺少某字段时，该 Run 的对应聚合字段保持未知，不用已知子集冒充总数。`network_attempts` 是实际 fetch 总数。费用仍为 unknown。Go 为工具目录及一个有界结果预留上下文字节，但 Worker 在每次发送完整 payload 前仍做最终准入；不足会明确失败。

## 交接和循环边界

`send_message` 在一个 SQLite 事务内写入：带服务端作者的 assistant 消息、所有当前成员的 Inbox 投递、目标 Session、目标 queued Run、结构化 handoff envelope 和审计结果。envelope 包含 event/causation/root ID、scope、from/to、type、message/run、depth 和 version。目标看到的是带可信作者的引用用户上下文，不会把同伴内容当作自己的 assistant 历史。

交接 key 在源 Run 内幂等；相同意图的不同 call ID 也返回原始消息和 Run，改变目标或内容冲突。同一根因链最多 8 次交接、深度最多 3，同一 source-agent → target-agent 边只允许一次，禁止自发给自己。它们是硬边界，不依赖 Prompt。目标成员只能来自同组且未归档。

交接事务提交后独立于父模型生命周期：父 Run 随后取消、失败或 Worker 丢失，不撤销已经投递的目标 Run。相反，事务故障不会留下半条消息或孤立 Run。服务重启不自动重放 interrupted 父 Run，已经提交的目标 Run按普通队列恢复。

## 幂等、审计与原生恢复

每个工具 call ID 和规范化参数摘要在 Run 内持久化。相同 call 重试返回原结果并标记 replayed；同 ID 改参数返回冲突。每次允许、拒绝、冲突和重放都写入 `tool_audit` 与不含原始参数的 `tool.completed` 事件。所有者可通过 Run 工具审计 API 分页查询哈希、工具名、结果和时间；其他 owner 得到 404。

Worker 协议升级到版本 2，声明 `go_tools` 能力。未知工具、伪造 Run、乱序 callback ID、过大帧/结果或超出允许目录均使执行结果不可信。Worker 对 Provider 参数和 Go 结果递归脱敏后才交给 SDK；工具 transcript 保存在该 Session 原生 JSONL 中。只有业务事务确认的父结果才成为后续快照恢复点；重放 receipt 不重复工具或 HTTP 调用。已提交交接由 SQLite 保留，不依赖父原生快照。

## 证据和限制

`npm run verify:p0` 生成 `docs/evidence/p0-team-tools.json`：13 项检查通过，44 项 Go 主测试、37 项 Node 测试，含 race、vet、格式、依赖审计和二进制冒烟。

存储测试覆盖身份/作用域伪造、私聊和未来消息拒绝、Unicode 原文分页、16 并发幂等、同根边/深度/总量限制、非成员/自唤醒拒绝、事务故障注入、取消及重启恢复。Pi Worker 对 OpenAI Completions、OpenAI Responses、Anthropic Messages 三种实际 SDK 传输均验证两轮工具循环、usage 聚合、递归脱敏、原生 transcript 和无重复恢复。Go 桥测试拒绝未授权回调。

真实二进制经 Go → Node → Pi SDK → 本地 HTTP Provider 发起两轮请求，创建一次持久交接并唤醒目标 mock Agent；共 9 次本地 Provider 请求、0 次远程模型请求。本证据不证明模型能稳定选择正确工具、真实费用、缓存收益或回答质量。

当前 `search_messages` 是确定性子串查询，不是 FTS 排名或语义检索；Group State 只含基础成员和队列状态。尚无 Task/Goal、精确工作认领、Artifact、记忆、资源写锁、审批或 Agent 自主邀请。它们继续按 P0/P1 后续切片交付。
