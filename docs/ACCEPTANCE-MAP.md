# v3 需求与验收证据映射

唯一标准：[plan-v3/ACCEPTANCE.md](../plan-v3/ACCEPTANCE.md) 与 [BENCHMARKS.md](../plan-v3/BENCHMARKS.md)。日期：2026-12-03。旧编号/报告见 [ACCEPTANCE-MAP-v2.md](ACCEPTANCE-MAP-v2.md)，**不继承其通过状态**。

当前版本与逐实验步骤/预期/实际/限制统一见 [V3-PHASE0.md](V3-PHASE0.md)，源码差距见 [V3-MIGRATION-AUDIT.md](V3-MIGRATION-AUDIT.md)。`docs/evidence/v3-phase0-local.json` 保存实际 CLI 1.7.0、Go/Node/SQLite 版本及原始测试输出。以下“部分”均表示整项仍未验收；没有无证据的“不适用”。

新增产品数据/API 子切片见 [ADR 0017](adr/0017-native-chat-profile-storage.md)、[使用说明](NATIVE-CHAT-DEVELOPMENT.md) 和 [T 证据](evidence/v3-p0-profile-data.json)。后续 [ADR 0018](adr/0018-native-manual-chat-execution.md) 已接完整 CLI/HTTP/SSE，见 [T/N 执行证据](evidence/v3-p0-native-execution.json)；[ADR 0019](adr/0019-native-chat-web-and-display-recovery.md) 与 [T/N/Web 证据](evidence/v3-p0-native-web.json) 新增原生 Web、展示快照、状态安全拒绝及真实 native 文件备份恢复。[ADR 0020](adr/0020-native-execution-callback-fencing.md) 与 [fencing 证据](evidence/v3-p0-delivery-fencing.json) 新增持久执行代次、完整身份匹配、一次性结算及 014→015 开发库迁移；不代表 OS 资源 fencing 或完整群聊投递。[ADR 0024](adr/0024-native-scoped-memory-bootstrap-and-revocation.md) 与 [作用域记忆证据](evidence/v3-p0-memory-scoped-native.json) 记录原生 Session 的有限记忆、按需读取、撤权退休和 A08–A12 工程状态。各项真实模型证据见下表。“部分”表示整项仍待正式验收。

证据分级：**D**=文档/源码观察；**T**=确定性 fixture/业务测试；**N**=真实 Pi CLI、合成 Provider；**P**=个人 Profile 元数据、无模型任务；**R**=真实远程模型/账单/基准。本表收录 D/T/N/P 和已完成的 R 实测。

| ID | 验收预期 | 当前实际 / 证据 | 状态与下一验证 |
|---|---|---|---|
| A01 | 用户原生模型、登录、Skills、常用扩展加载且不改全局配置 | P：个人默认模型及资源计数；settings/models/auth 前后一致。N：生成 Profile 的实际认证和资源 canary；Linux/macOS 普通 `init` 默认打开原生开发入口。[入口证据](evidence/v3-linux-pi-selection.json)。Agent 创建以工具载体为入口，Pi 模型目录按所选 Profile 只读发现并脱敏。[Agent 证据](evidence/v3-p0-agent-tool-profile.json) | 部分；真实模型已在生成 Profile 上调用，个人登录、Skills 和常用扩展待验 |
| A02 | RPC 生命周期与真实完成事件 | N：ACK 不等于 settled；503/overflow 多个 agent_end；原生阈值压缩在 end 后、settled 前完成；摘要失败不重试。R：[两轮真实模型经产品 RPC 结算](evidence/v3-real-native-chat.json)，含持久 delta/completed 事件 | Linux Owner API 正常完成路径实测通过；未覆盖真实模型异常路径与其他主机 |
| A03 | 同成员同会话连续多任务不新建 Session | N：多轮与工具链同 ID/file。[Agent 证据](evidence/v3-p0-agent-tool-profile.json)。R：[真实两轮私聊](evidence/v3-real-native-chat.json)在服务正常重启后保留 ID、引用和代次 | 部分；真实多任务与部署场景待验 |
| A04 | 进程退出后恢复原生历史、不平台重放 | N：重开原引用、历史/工具/压缩及缺失文件拒绝恢复。R：[真实两轮私聊](evidence/v3-real-native-chat.json)重启后取回随机值，两个用户指令在续接请求中各出现一次 | 部分。Linux 异常退出保持隔离，部署恢复待验。[实测](evidence/v3-real-native-service-crash.json) |
| A05 | 运行中消息按能力 steer 或排队 | N：Pi 原生 steer/follow_up 和 GroupBot FIFO 分别通过合成 Provider 验证。R：Linux 私聊两次通过验证，两条后续 Run 保持排队，按提交顺序结算，幂等重发复用 Run。 | 部分。产品支持 FIFO。群聊、Web 和其他平台的同场景待验。[真实模型实测](evidence/v3-real-native-private-fifo.json) |
| A06 | 同 Session 单写者、跨组并行 | T/N：会话锁与不同 cwd/ref 独立进展。R：同一私聊 Session 的真实 Run 依次结算，fence 递增。[私聊实测](evidence/v3-real-native-private-fifo.json) | 部分。产品原生 Run 仍全局串行，结算失败后的持久 `busy` 状态继续阻止新 Run 领取。跨组并行和共享资源 fencing 待交付。[故障回归](evidence/v3-p0-native-settlement-barrier.json) |
| A07 | 私聊/项目会话隔离 | N：两个临时 Session 不串 marker；T：旧 service 隔离回归 | 部分。合成标记实测覆盖两次独立私聊，以及项目请求和离组后私聊之间的双向隔离。生产场景待验。[私聊实测](evidence/v3-real-native-private-memory.json) · [成员实测](evidence/v3-real-native-membership-memory.json) |
| A08 | 个人助手记忆跨会话有效 | T：SQLite Agent scope、来源/revision/乐观并发；新 native Session 限额 bootstrap 与已有 Session 不重放；私聊 context 查询按 Global/Agent/Session scope 检索 | 部分。真实模型在原会话检索后录入的记录，并在新会话通过 Agent 记忆取回同一值，两次均通过。更广的检索样本和费用待验。[实测](evidence/v3-real-native-private-memory.json) |
| A09 | 新成员读取项目共享记忆 | T/N：native group 新 Session 仅装载当前 Group/成员授权 active normal memory；Pi Extension memory_search 经短期 Run/Session/Agent/fence capability 检索，并由 synthetic Provider 实际调用 | 部分。第二名成员的新项目 Session 收到共享记忆和自己的成员记忆。原成员在已有会话通过检索取得共享记忆。更广的检索样本待验。[实测](evidence/v3-real-native-membership-memory.json) |
| A10 | Membership 记忆权限正确 | T：五作用域私聊/组/不同成员/Session 非继承测试；Native `memory_search/read` 在服务端先过滤作用域，foreign memory_read 为 not-found；每次调用写入去内容审计 | 部分。实际载荷与工具结果验证了两名成员各自的作用域。生产隔离待验。[实测](evidence/v3-real-native-membership-memory.json) |
| A11 | 离组撤权、不泄漏私聊 | T：当前 run 无权读取 foreign Group/Membership/Agent 与 restricted 内容；撤权阻止 busy/quarantined 状态，既有 native session retire，不以重新加入恢复旧 session；native private bootstrap 和 search 不含项目 scope | 部分。移除成员使原项目 Session 进入 retired，定向发送返回 404，后续私聊检索只返回个人记忆。并发撤权与生产数据待验。[实测](evidence/v3-real-native-membership-memory.json) |
| A12 | 记忆版本、来源、冲突和删除可审计 | T：版本冲突、来源依赖、删除后审计及 Web 管理入口通过工程测试。退休 Session 的待处理 Run 在事务中取消。[队列回归](evidence/v3-p0-memory-retirement-queue.json)R：两次 Linux 原生私聊验证修订保留来源、过期写入返回 409、删除后仍可查审计。 | 部分。已验证 Agent 记忆和暴露会话退休，生产与个人 Profile 待验。[实测](evidence/v3-real-native-memory-audit.json) |
| A13 | @ 精确唤醒、普通消息不全员调用 | T/N：原生组主会话与子话题均经现有路由，显式 mention 定向投递，普通消息只选择一个成员。[群聊证据](evidence/v3-p0-delivery-group-routing.json) | 三成员手动群的默认路由和定向投递通过。持续运行待验。[实测](evidence/v3-real-native-group-routing.json) |
| A14 | 自身回复不重复注入 | T/N：自身回复的逐成员 delivery 记录 native_self_origin，已交付事件按会话核对。[群聊证据](evidence/v3-p0-delivery-group-routing.json) | 部分。真实回复的台账排除了作者。长对话待验。[实测](evidence/v3-real-native-group-routing.json) |
| A15 | 重复事件幂等且不漏相关事件 | T/N：按事件与成员 Session 跟踪 pending 到 settled，未获处理的用户指令留待后续定向投递。[投递证据](evidence/v3-p0-delivery-group-routing.json) | 部分。真实请求中的事件 ID 唯一，先前未投递事件在定向唤醒后补送。同键重发复用原 Run。故障基准待验。[实测](evidence/v3-real-native-group-routing.json) |
| A16 | 崩溃未知投递不盲重放 | N：SIGKILL 后 unknown，重开不自动请求；T：新 Run 恢复/取消后持久 quarantine，不盲领取 | 部分；产品崩溃/落库失败不重试 N 与 attempt=1/unknown T 通过；旧回调在 Recover 废止、关闭 unknown 不被迟到结果重解释 T 通过；真实网关响应被暂扣时服务异常退出，同一请求键复用原 Run。自动资源核对及完整投递待交付。[实测](evidence/v3-real-native-service-crash.json) |
| A17 | 服务重启恢复组织状态 | T：旧恢复回归与新 Profile/ref/待处理消息重开、run.interrupted SSE 通过 | 部分；产品 HTTP/SSE/Web 正常重启同原生引用、刷新恢复流式展示/停止入口 N 通过，真实私聊中断重启后进入 quarantine。自动核对和多成员场景待验。[实测](evidence/v3-real-native-service-crash.json) |
| A18 | 唯一认领及执行代次 | T：旧 Task 唯一认领与 Job fence/lease | 部分；原生 Session 单调 execution fence、claim 身份与过期回调拒绝 T/N 已测；[Owner 指定任务的原生工具链](evidence/v3-p0-native-task-tools.json) 已测；Workspace 资源生存期与完整自治整合待验 |
| A19 | 旧进程未停不重分配冲突资源 | N：detached shell/连接退出后 cgroup 存活已复现；独立 timeout/显式 stop 清理，bus 不可用拒绝 | **裸进程组方案失败**；产品可信本地模式固定活 cgroup descriptor、停止核对/崩溃后代清理 N 通过，quarantine 全局阻止新原生进程；生产资源/fencing/逃逸边界待验 |
| A20 | Workspace 锁与真实隔离区别明确 | D/T：旧锁仅约束 Go write_resource；N：父 PID 退出不含子组；离线 namespace 限定挂载/网络 | 离线 bwrap 文件/宿主网络负例局部通过；在线出口/凭证/生产隔离待验 |
| A21 | 审批绑定身份、资源、参数 | T：Owner revision 审阅创建 15 分钟执行绑定；服务端要求同一 Owner、Group、source Run、Agent、action 和完整参数 hash，单次消费；过期、撤销、重复、跨身份/动作/Run 均拒绝并审计。审批参数仍禁止秘密字段。[P0 安全证据](evidence/v3-p0-safety.json) | 工程门禁通过；当前产品审批仍是提案入口，没有现成高风险外部执行器。生产授权委托、真实 OS 隔离和正式自治仍待验 |
| A22 | 暂停/取消阻止新工作并处理进程组 | T：暂停与 Run 取消在同一事务提交。请求断开后暂停继续生效，审计事件失败则回滚。R：Linux 原生群暂停取消两条 Run，原 cgroup 已移除。[回归和复测](evidence/v3-p0-group-pause-atomic.json) | 部分。生产监督故障和其他主机待验 |
| A23 | 空闲零模型调用 | T：高主动级 Drive 空闲、Watchdog 暂停均经 runtime 计数。N：短时打开/恢复。P：cacheWarming=idle | 部分。已启用的 Drive 在 3.2 秒短测中保持零模型请求，24 小时空闲待验。[实测](evidence/v3-real-native-group-pause.json) |
| A24 | 依赖完成自动推进 | T：前置 Task 完成时，事务为已就绪 successor 插入唯一 Job；Goal/evidence-gated predecessor 还必须有当前 completion Run 的 Owner-approved Artifact，审核通过或后续规则重检才唤醒。[依赖证据](evidence/v3-p0-autonomy-dependencies.json) · [证据等待唤醒证据](evidence/v3-p0-evidence-successor-wakeup.json)。Owner Drive 提交再检查依赖和快照，并以 `drive/{goal}/{task}/{agent}` 幂等键入队。[受控派发证据](evidence/v3-p0-drive-dispatch.json) | 真实模型完成任务且 Owner 审批后生成一条后继 Job。[实测](evidence/v3-real-native-task-receipt.json)。原生组后台 Claim、后继任务执行和正式自治仍待验 |
| A25 | 失败退避、无进展暂停 | T：已知失败触发有界退避或暂停，Watchdog 检查持久状态，Owner 收件箱展示暂停 Goal。[监督证据](evidence/v3-p0-autonomy-loop-supervision.json)。Drive 写入端重新检查 backoff、预算和 interrupted/unknown/quarantined 副作用。[受控派发证据](evidence/v3-p0-drive-dispatch.json) | 工程门禁已验；Human Inbox 完整恢复动作、带故障的实际组织运行和正式自治仍待验 |
| A26 | Artifact 关联实际测试证据 | T：Owner 核验 [JSON 语法](evidence/v3-p0-artifact-json-check.json)，或导入独立执行者对指定项目提交的 [Go 测试回执](evidence/v3-p0-project-test-receipts.json)。退出码与原始日志摘要均可复核 | 开发库已验证 [JSON 文件任务完成条件与证据审核后依赖唤醒](evidence/v3-p0-task-json-gate.json) · [证据等待唤醒](evidence/v3-p0-evidence-successor-wakeup.json)。[项目测试完成条件及 Web 回执导入](evidence/v3-p0-task-test-gate.json) 已有工程证据；[Owner 指定任务的原生工具链](evidence/v3-p0-native-task-tools.json) 已测。[真实模型与独立回执](evidence/v3-real-native-task-receipt.json) 已核对同一 Run 在无回执及仅失败回执时拒绝完成，导入通过回执后完成，Owner 批准后生成唯一后继 Job；受控 Drive 提交入口及其未知副作用门禁见 [受控派发证据](evidence/v3-p0-drive-dispatch.json)；Human Inbox 的 Task/Job 恢复动作见 [恢复证据](evidence/v3-p0-human-inbox-recovery.json)；真实组织交接和正式验收仍待完成 |
| A27 | 普通聊天不强制 Task | T：普通私聊和群聊可直接发消息。N：原生 Web 聊天通过工程测试。R：新建开发库在没有创建 Task 的情况下完成真实模型私聊和三成员手动群聊。[私聊](evidence/v3-real-native-chat.json) · [群聊](evidence/v3-real-native-group-routing.json) | 部分。Linux Owner API 已实测，真实模型的 Web 流程与其他平台待验 |
| A28 | 未知费用保留 unknown | T：配置了 Goal 成本上限时，缺少 usage 或费用的同日 Run 阻止新租用。日次数包含活动预留。[预算证据](evidence/v3-p0-autonomy-budget.json) | 部分。两轮真实私聊中，网关各自返回 token 数，GroupBot 保留 `usage_source=unknown` 和空费用。原生摘要、实际账单与生产预留待验。[私聊实测](evidence/v3-real-native-chat.json) |
| A29 | 无中央推理或每任务总结 | D/T/N：原生私聊绕过旧 Assembler 和 SDK。R：真实私聊两轮共两次网关请求，幂等重放无额外请求。真实手动群聊三次目标成员 Run 共三次网关请求。[私聊](evidence/v3-real-native-chat.json) · [群聊](evidence/v3-real-native-group-routing.json) | 部分。已追踪临时 Profile 的前台路径，默认部署与长时组织运行待验 |
| A30 | 单成员原生对照成本/质量 | R：三组两轮对照共 12 次精确回复，完整工具声明摘要一致。每组网关总 token 中位数 A 1,727、B 1,864，逐组相对增量中位数 11.46%。记录 Linux 进程 CPU 和 RSS 采样。[工具声明匹配试测](evidence/v3-native-private-chat-matched-tools.json) · [首次试测](evidence/v3-native-private-chat-pilot.json) | `inconclusive`。缓存条件未控制，代表性项目质量和实际费用待验 |
| A31 | 72h 自治及故障注入报告 | 短时故障实验与[三成员手动群聊实测](evidence/v3-real-native-group-routing.json) | 待 P0 72h 三成员真实运行，不能以模拟替代 |
| A32 | 备份恢复及迁移回滚 | T：停机备份/锁定 WAL checkpoint/integrity_check、manifest hash、外部 Workspace 排除、恢复覆盖/穿越/符号链接/校验和/坏库负例；native busy/quarantined 阻止一致备份；014→015 开发库 dry run、外键/数量/权限/rollback 与 unknown Recover 通过。[P0 安全证据](evidence/v3-p0-safety.json) | 开发环境已通过真实模型 Session 恢复，核对了记录数、外键、权限和恢复后续聊。生产快照、切换及回滚待验。[实测](evidence/v3-real-native-backup-restore.json) |
| A33 | ACP 历史仅 UI、不回灌（P1） | ACP adapter 只发送当前用户 turn，opaque Session reference 可持久化恢复，不序列化或回灌 GroupBot transcript、checkpoint/blackboard 或 Pi/Codex 历史；Pi 原生和 ACP 私聊的 UI 通过 `native-history` 只显示 GroupBot Run/状态投影，并明确 transcript 不可用。[ACP 工程证据](evidence/v3-p1-acp.json) · [UI 边界证据](evidence/v3-p1-acp-ui-history.json) | 真实 ACP Agent、恢复和正式验收待完成 |
| A34 | Codex ACP 原生配置/恢复（P1） | 可选 `acp_path`、能力协商、session/new/load、prompt/update、cancel、permission fail-closed 和 transport restart fixture 已交付；主机 Codex 0.172.0 实测无 ACP 入口，旧 App Server 不改称 ACP。[ACP 工程证据](evidence/v3-p1-acp.json) | 待真实 Codex ACP bridge、原生配置和混合组恢复 |
| A35 | 新增 ACP 不改组织核心（P1） | ACP runtime 复用既有 Runtime/Session key，工具和组织状态仍由 Go Run/Session/Agent/Group/fence 核心决定；ACP client 不提供身份或权限。[ACP/MCP 工程证据](evidence/v3-p1-acp.json) | 待 Pi/ACP 混合组、第三方兼容和正式验收 |
| A36 | MCP 身份授权/语义一致（P1） | `POST /api/v1/native/mcp` 提供 JSON-RPC/MCP initialize、tools/list、tools/call；工具复用 native capability、Run/Session/Agent/Group/fence、幂等和审计，Owner bearer/跨 scope/无 Group 工具均受拒。[MCP 工程证据](evidence/v3-p1-mcp.json) | 工程 transport 已接通；待第三方 MCP client、真实 MCP Agent、混合组和正式授权验收 |
| A37 | 经验晋升不泄漏项目秘密（P1） | 031/032 reflection queue 将完成结果绑定 source Run/message；candidate memory 保留 source。Owner 创建/修订、Agent `memory_propose`/`memory_revise`、reflection Capture 与 batch activate/promote 共用 bounded credential-shaped 内容守门；sensitive/restricted 不能 promote 为 normal experience；运行中撤权拒绝，Run 结束后旧 Run search 返回 `tool_denied`。[反思/预算证据](evidence/v3-p1-reflection-budget.json) · [治理加固证据](evidence/v3-p1-memory-governance-hardening.json) | 待更完整敏感数据策略、更多泄漏负例、真实检索效果与正式验收 |
| A38 | 后台预算及受控改进（P1） | Owner 显式开启 Group reflection control 后，backend 才能按 lease 和 daily limit claim 并向 Group member dispatch bounded Run；按群和 UTC 领取日持久化配额，失败、取消和过期仍计数。Service 对 queued/running Run 用原 worker 身份续租，恢复后按已绑定 Run 的终态结算。消息、Run 与派发关联原子提交，旧版本的未关联 Run 可在恢复时通过原消息补齐关联。[配额记录](evidence/v3-p1-reflection-claim-budget.json) · [派发与恢复记录](evidence/v3-p1-reflection-dispatch-atomicity.json)。native Agent 可经当前 Run/fence 的 `request_reflection` 入队；strategy proposal 只能经 Owner review 变为 approved，审批不自动改执行策略；默认插入队列不唤醒、不调用模型。[反思/预算证据](evidence/v3-p1-reflection-budget.json) · [heartbeat 证据](evidence/v3-p1-reflection-heartbeat.json) | 真实原生反思短测通过日配额 1、关联 Run 结算和 Owner 审批检查。审批后策略应用历史为空。自适应行为、代表性任务质量、实际费用和净收益待验。[实测](evidence/v3-real-native-reflection.json) |

## 规范覆盖与交付顺序

本轮起点为 `main` 提交 `f8a4f8b0053e51e72371e8adf4228463844c09c6`，与 `origin/main` 一致。起步时 `web/src/views/` 中 `App.tsx`、`GoalsManager.tsx`、`HumanInbox.tsx`、`HumanInbox.test.tsx` 有本地修改。下表补充 A01–A38 未单列的产品与发布要求。

| 规范 | 现有入口与证据 | 剩余验收 |
|---|---|---|
| [README](../plan-v3/README.md)、[AGENTS](../plan-v3/AGENTS.md)、[DECISIONS](../plan-v3/DECISIONS.md) | 完整 CLI、薄 Extension、Go 组织服务，见 ADR 0014–0024 | 每切片复核上下文所有权、能力降级、预算及暂停边界 |
| [MIGRATION](../plan-v3/MIGRATION.md) | 开发库 dry run、备份和引用恢复见 A32 与迁移审计 | 生产快照授权、核对数量/外键/权限、回滚演练、切换后核对旧资料 |
| [PRODUCT](../plan-v3/PRODUCT.md) | Web 私聊、小组、子话题、成员和作用域记忆已有工程证据，Owner 有待办摘要 | 逐项核对聊天操作、附件与任务卡片、成果来源、用户干预及跨组授权 |
| [ARCHITECTURE](../plan-v3/ARCHITECTURE.md)、[NATIVE_INTEGRATION](../plan-v3/NATIVE_INTEGRATION.md) | HTTP/SSE、SQLite、原生 Session 引用与 fencing 见 A01–A07、A15–A19 | 跨会话并行与资源约束，ACP 能力协商、恢复/取消、MCP 统一语义及混合组 |
| [CONTEXT](../plan-v3/CONTEXT.md)、[MEMORY](../plan-v3/MEMORY.md) | 原生增量投递、五作用域读取与撤权见 A08–A17；P1 结构化 checkpoint/blackboard、Owner revisioned memory batch 见 [治理证据](evidence/v3-p1-governance.json) | ACP/UI-only 历史边界、记忆整理/晋升与授权失效，真实场景检索效果 |
| [COLLABORATION](../plan-v3/COLLABORATION.md) | 任务认领、依赖、监督和组内只读工具见 A13–A26。Owner 可查看候选并通过 [受控派发](evidence/v3-p0-drive-dispatch.json) 入队；[Human Inbox](evidence/v3-p0-human-inbox-recovery.json) 提供 Task/Job 恢复动作；P1 checkpoint/blackboard 与受限提案见 [治理证据](evidence/v3-p1-governance.json)；P2 Charter/Proposal、能力发现、跨组请求和 Artifact exchange 见 [P2 证据](evidence/v3-p2-organization-network.json) | P0 工程闭环已交付；原生后台 Claim、真实组织运行和正式自治仍待验。ACP/MCP、反思和完整经验晋升。P2 真实跨组运行、飞书 tenant 与正式验收仍待 qualification |
| [SECURITY](../plan-v3/SECURITY.md)、[EFFICIENCY](../plan-v3/EFFICIENCY.md) | 运行代次、撤权、受限本地模式、预算、Unknown/quarantine、审批执行绑定和备份恢复见 A10–A11、A18–A23、A28、A32 及 [P0 安全证据](evidence/v3-p0-safety.json) | 工程门禁通过；完整 OS 隔离及在线出口、生产监督、真实高风险执行、后台预算和每项有效成果成本仍待验 |
| [PLAN](../plan-v3/PLAN.md) | Phase 0 准备与 P0 工程进度见 [状态](STATUS.md)；P2 组织治理、跨组网络和条件性 Feishu 入口见 [P2 证据](evidence/v3-p2-organization-network.json) | P0 安全与自治，P1 混合组和治理，P2 真实跨组/飞书/更多工具。OMP、Claude Code 依据兼容性实测决定，embedding 和远程执行依实际需要评估 |
| [ACCEPTANCE](../plan-v3/ACCEPTANCE.md)、[BENCHMARKS](../plan-v3/BENCHMARKS.md) | 上表 A01–A38 与分级证据，真实成本仍待测 | 待授权后对 A/B/C、可用的 D/E、P1 的 F 使用相同快照与验收标准，每组至少 3 次，报告中位数、范围、失败与未知值。覆盖 72h 三成员、24h 空闲、故障、资源使用与返工 |

## 开发准入与正式验收分开

用户已明确“真实模型后补，先接通产品”，见 [ADR 0016](adr/0016-v3-bounded-phase0-and-product-first.md)。下列正式验收继续保留；不再阻塞 P0 及后续不依赖真实证据的开发。技术准备、原生私聊 Web 和群聊/增量投递工程切片已交付；当前推进 Durable Group Loop。必要迁移、安全及模式准入仍在使用能力之前满足。

- **技术准备收口**：审计、CLI/故障/隔离实验工程验证通过，允许进入产品开发；Phase 0 真实整体验收仍未完成。详情与历史失败见 V3-PHASE0。
- **P0**：复核 A01–A32、真实成本质量和 72h/24h；安全/恢复不能推后，不因旧 P0 标“完成”省略新版要求。
- **P1**：复核 A33–A38 及长期效率/混合组；协议不满足时保留 Pi 优先并记录降级，不伪造验收。必需范围变更交用户决定。
- **P2**：依据新版组织成长/跨组/飞书等范围，实施前补充可观察验收；可选接入/Embedding/远程执行由需求与净收益决定，不继承 v2 P3/P4 强制功能清单。
- **最终**：清理旧 plan 前核对新版迁移、数据保留、活动引用和历史标注；实际检查 Git 提交/远端同步。所有必要项仍须独立证据。
