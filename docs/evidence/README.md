# 工程证据索引

本目录报告记录工程实现与验证结果，不替代 `plan-v3/ACCEPTANCE.md` 的逐项验收。历史测试输出只用于追溯失败和迁移决策，不构成当前产品逻辑或通过状态。

- `v3-phase0-local.json`：新版 Phase 0 并行实验与迁移基础回归。`localChecksPassed` 不代表 `phase0Accepted`；具体预期/结果/限制见 [V3-PHASE0.md](../V3-PHASE0.md)。存在成功复现的能力失败，不能把测试 PASS 当产品能力通过。
- `v3-phase0-isolation-first-failure.json`：隔离切片首次完整回归失败原始记录，旧执行器 3s/5s 启动超时。后来完整成功结果不覆盖此失败；被用户暂停的中间重跑没有完整报告，不算通过。当前入口将全量代码回归和显式 native opt-in 专项分开调度，记录各自环境。
- `v3-p0-profile-data.json`：原生 Profile/Session 数据/API 工程测试汇总；不是 CLI/Web 闭环或真实模型验收。native opt-in 的跳过单列，保留初次旧 API 错误码回归失败及修复。
- `v3-p0-native-execution.json`：完整 Pi CLI + 本机合成 Provider 的手动私聊执行/HTTP/SSE 子切片；含三次产品 race、共享 transport 回归、全量 Go skip 清单及首次旧 SDK 失败。不代表 Web/真实质量/费用/自治验收。
- `v3-p0-native-web.json`、`v3-native-web/`：原生 Profile/Session/实际 CLI/流式 Web 工程闭环、实际 native JSONL 备份恢复、桌面/移动浏览器及助手图像审阅。保留失败/中断/skip；不是 R 或 P0 整体验收。旧 smoke 输出另存临时目录，不覆盖历史快照。
- `v3-p0-delivery-fencing.json`：可靠投递任务的回调身份/执行代次/一次性收尾子切片，含首次复现失败、014→015 开发库迁移与完整原生产品回归；不是群聊/完整可靠投递完成或 OS 资源 fencing 证明。
- `v3-p0-delivery-group-routing.json`：显式 native group、structured mention 路由、逐成员事件记录、016/017 迁移与旧未提交消息安全回填、撤权换上下文；Pi 1.7.0 + synthetic Provider 群聊 API E2E ×3 race、Extension 错 Session 拒绝 ×3 race 通过。早期 race 超时与首次 E2E 断言失败均保留。
- `v3-p0-delivery-scoped-collaboration.json`：每个 native Group Run 的短期 scoped credential、只读成员/组状态协作 API、操作 ID 幂等审计、其他操作拒绝、Pi CLI 实际 Extension 工具调用、Web 权限文案及只读逐事件 delivery 台账；记录原生群聊工程测试及失败复跑。两类台账有 DOM/API 测试，附 Chromium 148 的合成 API UI fixture 桌面/移动截图（1440×1000、390×844）及复现脚本；没有把它提升为真实后端 E2E 或人类用户验收。协作审计 UI 仅显示必要元数据，不暴露原始工具响应或请求 hash。不是完整可靠投递、恶意本机 Extension 隔离或真实模型验收。
- `v3-p0-memory-scoped-native.json`：Global/Agent/Group/Membership/Session 范围过滤、五作用域 CRUD/来源/revision/删除审计、限额新原生 Session 记忆引导、Pi Extension run-scoped memory_search/read、SQLite 查询审计、Web DOM/API 与 Pi 1.7.0 + synthetic Provider 群聊实际调用；记录 Go race、连续三次原生产品测试、Web timeout 并发失败及隔离复跑。没有真实模型记忆有效性、费用、视觉人工验收或 P0 整体验收声明。
- `v3-p0-autonomy-policy-ui.json` 与 `v3-p0-autonomy-policy-ui/`：Goal Owner Web 的 opt-in 日运行/成本预算、失败退避与无进展暂停策略面板；记录 TypeScript/Vitest/格式/构建及 Chromium Mock-runtime desktop/mobile smoke、浏览器错误和限制。仅为 UI 工程证据，非迁移库策略写入、真实模型成本或自治验收。
- `v3-p0-human-inbox.json`：owner-scoped 待处理摘要 API 与 Web 收件箱，包括 pending approval、submitted artifact、needs-review task、paused goal、failed/interrupted job。记录 SQL/API/前端测试、Go race、类型检查和嵌入式 Web 构建。明确首轮 Web 仅 paused Goal 可直达管理页面；其它事项还不是一站式审核/恢复动作流程；保留一次既有 NativeChat 测试超时及完整重跑通过。无浏览器人工视觉/无障碍、真实模型、生产迁移或自治验收。
- `v3-p0-safety.json`：P0 安全工程资格摘要。记录审批短时执行绑定、单次消费、过期/撤销/跨身份/参数/Run 负例，native fence、unknown/quarantine、取消/撤权、Workspace 锁、备份恢复和 014→015 开发迁移回滚的来源测试及全量 Go/Web 回归。明确真实 OS 隔离、生产迁移、真实模型/费用、72h/24h 和 Docker 运行时未验，正式 P0 仍为部分。
- `v3-p0-evidence-successor-wakeup.json`：P0 证据等待后的依赖 Job 唤醒工程切片。当前完成 Run 的 Artifact 未经 Owner 审核时不唤醒；审核在事务中按稳定 event key 唤醒，预算/退避关闭时保留等待并由 Service 规则重检；ClaimJob 与 Owner Drive 预览复用证据条件；不启动模型、不解除 native 后台门禁。记录 Go 串行 305/305、专项 218、storage/API race 194/194、vet/build/diff check 通过；新增拒绝 Artifact 不唤醒、旧 Run 不能修改已重新 Claim 的 Task、暂停/停止 Group 与 native manual Group 状态机覆盖；默认并行回归中既有 Pi Bridge `provider never called` 失败及独立/串行通过重跑均已记录；真实组织、长时自治、生产迁移和正式 A24/A26 仍待验收。
- `v3-p1-governance.json`：P1 共享 checkpoint/blackboard 与 Owner 批量记忆治理工程切片。记录 029 native 迁移、结构化组织投影、source/revision/audit、native Run/fence 受限读取、Pi Worker 工具目录边界修复、API/storage/native/Node/Web 回归和失败重跑。明确 ACP、真实模型、后台预算、长时运行及 A33–A38 正式验收仍未完成。
- `v3-p1-mcp.json`：受限 MCP/JSON-RPC 协作传输工程切片。记录 capability 绑定、工具发现、checkpoint 调用、幂等审计和 Owner token 负例；明确不负责唤醒，不证明第三方 MCP client、真实模型或正式 A36 验收。
- `v3-p1-acp.json`：能力协商 ACP JSON-RPC client、连续 Session、new/load、prompt/update、取消、权限拒绝、opaque Session reference 恢复和 opt-in runtime 工程切片；记录主机 Codex 0.172.0 无 ACP 入口，明确真实 Codex ACP、混合组和 A33–A35 正式验收仍待完成。
- `v3-p1-acp-ui-history.json`：A33 的 dedicated UI-only GroupBot Run/状态投影；接口与 Web 仅展示 cursor、事件类型、状态、错误码和时间，明确不读取或回灌 Pi/ACP transcript；记录 API 42/42、Web 29/29 和 typecheck 通过，真实 ACP Agent 仍待验收。
- `v3-p1-reflection-budget.json`：反思候选去重、Owner 开关、Group 每日预算 lease、source-linked candidate memory、敏感数据负例、原子晋升和 strategy proposal review 工程切片；明确默认不唤醒、不调用模型，完整反思执行器、净收益和 A37–A38 正式验收仍待完成。
- `v3-p1-reflection-claim-budget.json` 记录 UTC 日领取配额、开发库迁移及过期的已绑定 Run 恢复结算。包含修复前后的回归和迁移当天的配额估算限制。
- `v3-p1-reflection-heartbeat.json`：A38 已绑定 dispatch Run 的 lease 不可被过期回收，Service 对 queued/running dispatch 续租，原始 worker/foreign worker 身份边界和 Owner-enabled settlement 证据；记录 Go 298/298、storage/API race 188/188，真实 usage/cost、净收益和正式 A38 仍待验收。
- `v3-p1-memory-governance-hardening.json`：A37 共享 normal-memory credential-shaped 内容守门、Agent propose/revise 入口拒绝、敏感记录不可 promote，以及 Run 结束后的 membership revoke/search deny 证据；记录 Go 297/297、storage/API race 187/187 和 vet/diff check 通过，真实检索效果和正式 A37 仍待验收。
- `v3-p2-organization-network.json`：P2 Charter/Proposal、受控策略 apply/rollback、Group capability discovery、跨组请求/审核/已批准 Artifact 交换、native P2 tools 和条件性 Feishu webhook 入口；明确无真实 Feishu tenant、无 outbound credential、无远程执行和正式 P2/发布验收。
- `v3-qualification.json`：Phase 0 opt-in 回归、Codex App Server 只读探测、离线 context 基准、跨平台编译及 A01–A38/24h/72h 状态；同时记录一个已排除的未授权事件、后续获授权网关测试与 Linux 产品私聊实测。实际费用未知，尚无匹配条件的 A/B 或正式整体验收。
- `v3-authorized-gateway.json`：用户授权后通过原生 Pi 临时 Profile 实测此前的网关；保留一次 CLI 超时、一次非流式精确匹配失败和三次流式精确匹配通过，记录网关报告 tokens 与未知费用；不代替产品或成本对照验收。
- `v3-real-native-chat.json`：获授权的 Linux GroupBot Owner API 实测，两轮 `group/dsv41` 私聊、正常重启后沿用原生 Session、精确取回随机值、HTTP 重放不新增请求；网关报告用量，实际费用未知。不代替个人 Profile 或 A/B 验收。
- `v3-real-native-group-pause.json` 记录 Linux 原生群暂停、活跃及排队 Run 取消、原执行 cgroup 移除和手动 Drive Job 的后台门禁。
- `v3-real-native-backup-restore.json` 记录真实模型 Session 的停机备份、独立数据目录恢复和原生续聊。包含外键、记录数和私有文件权限检查。
- `v3-real-native-group-routing.json` 记录真实三成员手动群的默认路由、定向投递、子话题原生 Session、共享记忆范围与同键重发。保留初测、计数断言失败和修正后通过的结果。
- `v3-real-native-service-crash.json`：持有真实网关响应时强制结束 Linux 测试服务。重启后隔离 Session，同键提交复用原 Run。记录两秒观测窗内的请求计数和中断状态。
- `v3-native-private-chat-pilot.json`：三组终端 Pi 和 GroupBot Owner API 两轮试测，12 个回复精确通过。记录工具声明、网关用量、缓存字段和延迟。A30 为 `inconclusive`，实际费用未知。
- `v3-real-model-smoke.json`：早期未授权 prompt 的事件记录，不作为 qualification evidence。后续另有用户授权的测试（见 `v3-authorized-gateway.json`），不追认早期事件。
- `v3-release-audit.json`：完整 15 份 plan-v3 规范、A01–A38、基准、条件性决定、迁移与发布门槛的逐项审计；记录 origin/main、工作区、每项剩余缺口及 release_blocked 结论。
- [v3-p0-drive-selection.json](v3-p0-drive-selection.json)：按需 Drive 工作选择的原生组 HTTP 测试、SQLite 门控和 Go 回归，含旧 Pi Bridge 失败及分包重跑记录。
- `phase-0-*`、`p0-*`、`p1-*`（包括截图）：**旧 v2 阶段证据**。其 A/E 编号、SDK/Context Engine、Codex App Server 或旧模拟长期门槛不映射成 v3 完成状态。参考 [STATUS-v2.md](../STATUS-v2.md) 和 [ACCEPTANCE-MAP-v2.md](../ACCEPTANCE-MAP-v2.md)。保留历史，不抹去失败，不复用为新版真实质量/成本结论。
- 新回归可能重跑旧测试；报告必须明确“旧实现复用基础”，不改写其架构含义。旧脚本仍会写旧报告路径，使用时应审查差异而非覆盖原验收结论。
- 只提交复核过的脱敏测试输出。运行数据、数据库、原生 Session、原始模型 payload、凭证、隐藏推理及 `.pi` 状态不在公开证据范围。
