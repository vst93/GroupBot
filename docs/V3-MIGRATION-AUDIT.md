# v3 Phase 0：现有代码迁移审计

基线：`plan-v3/` 全部 15 份文档。审计起点：`6aadf73`，Linux amd64，2026-12-01。此文是源码审计和迁移方案，**不是生产迁移完成报告**。

## 1. 保护现状与审查方法

文件清单：AGENTS、README、DECISIONS、MIGRATION、PRODUCT、ARCHITECTURE、NATIVE_INTEGRATION、CONTEXT、MEMORY、COLLABORATION、SECURITY、EFFICIENCY、PLAN、ACCEPTANCE、BENCHMARKS。实际共 **15** 份 Markdown；此前对话/目标草案中的“16”是助手计数笔误，列举的文件本身完整，不代表还缺一份规划。不自行修改不可变目标，不为凑数新增文件。

- 起始 `git status --short` 只有用户新增、尚未跟踪的 `plan-v3/`，没有已跟踪文件修改。完整阅读新版全部文件，按其要求检查旧实现及 ADR 0001–0013；旧规划仅用于辨识冲突，不再作开发依据。用户提供的新版规划原文保持不变。
- 本地备份分支 `backup/pre-v3-6aadf73` 指向迁移前提交。工作分支 `main` 跟踪 `origin/main`，远端 `git@github.com:vst93/GroupBot.git`。这只是**源码回退点**，不是用户数据库/原生会话备份。
- 初始 `go test -count=1 -race ./...` 全部包通过；`npm test` 39/39、Web 8/8 和类型检查通过。可重跑结果见 `docs/evidence/v3-phase0-local.json`。测试中的旧 SDK/local Provider 不作为 v3 真实模型证据。
- 通过现有 `storage.Open` 在**临时目录**应用迁移 001–013，核对 schema、外键、完整性；未打开部署数据库。可重复入口 `go test -v ./probes/migration`。默认 `~/.groupbot` 在本次检查时不存在；未扫描其他部署位置，生产数据数量/实际使用配置/遗留进程仍 unknown，不能据此称“无用户数据”。
- 个人 Pi 仅做显式元数据探测：读取其自身加载的资源，不复制账号配置，不发送模型任务。`settings.json`、`models.json`、`auth.json` 前后内容摘要在内存比较一致，不输出凭证/摘要。没有证明其他扩展的外部行为、OAuth 刷新或所有配置文件并发写入都安全。

## 后续产品实现更新（2026-12-01）

[ADR 0017](adr/0017-native-chat-profile-storage.md) 新增显式新开发库的 migration 014、Profile 引用与绑定代次、Session/ref/delivery 数据/API。普通模式仍 001–013，原生模式拒绝已有部署库；旧 schema/上下文不自动转换。临时数据 dry run/外键/数量/rollback/备份通过，不能替代部署迁移资格。随后 [ADR 0018](adr/0018-native-manual-chat-execution.md) 接通显式开发模式的 CLI/HTTP/SSE；`pi-native` 绕过旧 Assembler/SDK，后续 [ADR 0019](adr/0019-native-chat-web-and-display-recovery.md) 已完成 Web 原生配置/状态与实际 CLI 浏览器工程闭环、实际 native JSONL 备份恢复。没有切换旧部署库。未配置 `native_extension` 仍拒绝原生发送。执行层后续 [ADR 0020](adr/0020-native-execution-callback-fencing.md) 添加 015 与原生 callback fencing；[ADR 0021](adr/0021-native-group-routing-and-incremental-delivery.md) 增加 016 原生群组/逐事件投递记录与 017 未提交历史成员事件安全回填。只升级已有开发库或新建开发库，不伪造旧运行的 claim，未知引用保持隔离。下面 13 migrations/38 tables 与执行路径保留为审计起点，非新开发模式 schema。用户时序变更见 ADR 0016：真实基准后补，开发不再以其为前置。

## 2. 审计时生产执行路径

```text
cmd/groupbot → internal/config → internal/api → internal/service
  → storage.SendMessage（message / run / inbox / event 同事务）
  → storage.ClaimAvailable / Input
  → contextengine.Assemble（system + memory + selected history）
  → PrepareContextWithMemories
  → runtime.Router
       ├─ Mock
       ├─ Pi.Run → node workers/pi/dist/worker.js → createAgentSession SDK
       └─ Codex.Run → app-server → 每 Run 新 ephemeral thread
  → storage.Finish（receipt / message / cursor / usage）
```

关键冲突的源码位置：

- `internal/service/service.go: execute` 每轮调用 `contextengine.Assemble`；`internal/contextengine/assembler.go` 拼装系统身份、记忆及历史，平台拥有第二套模型上下文。
- `workers/pi/src/worker.ts` 用 `createAgentSession`、`SessionManager.create/open`；复制每 Run 快照，按 lineage/hash 判断恢复或 `bounded_rebuild`，并 `appendMessage` 重建历史。它主动禁用用户扩展/Skills/AGENTS，覆盖模型、thinking、重试、压缩及预热配置，**不是完整用户 Pi CLI 继承**。
- `internal/runtime/pi.go` 每 Run 冷启动 Node Worker，只传 PATH/LANG 与显式模型凭证；旧 receipt 证明旧协议提交，不是 v3 原生持久接收保证。
- `internal/runtime/codex.go` 每 Run 创建 ephemeral thread，注释和实现都把 Go 历史当权威；不能按 v3 宣称原生 Session 恢复，更不能直接改名为 ACP。
- 未在当前生产链发现强制中央模型、Group Brain 或 Brain + Hands 动态分流。`TestPiHandsOffToCodexMemberAcrossGroupBoundary` 的 HandsOff 是成员交接测试名，不是 Brain/Hands 架构证据。继续禁止新增这些架构。

审计时新实验独立位于 `probes/pirpc/` 与 `extensions/pi/phase0-probe.ts`。后续 ADR 0018 将 transport 提升到 `internal/execution/pi/`，显式开发模式调用该端口及独立的产品 Extension；旧部署默认链未切换。实验直接启动安装的 `pi --mode rpc -e ... --session ...`，只提交当前输入/控制命令，无历史装配器、无 SDK 内嵌、无额外模型层。

## 3. keep / refactor / remove / unknown

`keep` 表示有复用价值，不代表 v3 完整验收已通过。`remove` 表示切换验证后移除，不在此次审计直接删除。

| 分类 | 现有模块/数据 | 源码与测试证据 | 迁移处理 |
|---|---|---|---|
| keep | Go HTTP、鉴权、SSE、消息显示事件 | `internal/api/`、`internal/webui/`；API owner/origin/cursor 测试 | 继续服务组织与展示数据；SSE 重连不触发模型重跑 |
| keep | 身份、组、成员、私聊/主群聊/子话题 | `storage/storage.go`、`groups.go`、`groups_test.go` | 保留实体 ID、成员与权限；调整执行 Profile 绑定，不重建组织 |
| keep + refactor | 消息、@、去重、交接、工具授权/审计 | `groups.go:SendMessage`、`tools.go:ExecuteTool`；routing/handoff/atomic rollback 测试 | 保留事务与服务端身份语义；改从进程 scoped credential 绑定 Run，经薄 Extension 本地 API 回调；不用模型指定身份 |
| refactor | Service 队列/并发/暂停与 Runtime 边界 | `service.go`、`membership.go`、取消排空/组暂停测试 | 保留公平扫描和并发基础；改薄 Execution Port、长寿命原生 Session、热冷进程、可靠终止与 fencing，不复制全功能 Runtime |
| refactor | Session / Inbox / context batches | migrations 002–004、`runs.go` | 新增版本化 Profile generation、原生引用及逐事件 delivery 状态；旧确认链只读保留，不能直接映射成 accepted/settled |
| remove → replace | SDK Worker 及生产 SDK 依赖 | `workers/pi/src/worker.ts`、`runtime/pi.go`、`package*.json`、Docker Worker 构建 | 验收后用完整 Pi CLI RPC 代替；移除生产内嵌依赖。历史 fixture 归档/隔离，不把旧 SDK 入口继续当产品路径 |
| remove → replace | Context assembler / 历史重建 / 每轮记忆 system 注入 | `contextengine/assembler.go`、`storage/runs.go:Input`、Worker lineage/bounded_rebuild | 改为当前场景的增量组织事件投递与按需工具查询；不重新组织原生历史或强制摘要 |
| remove from v3 path | Codex ephemeral App Server adapter | `runtime/codex.go`、ADR 0013、fake-server 测试 | 不启用为 v3 自治能力；保留旧数据/历史回归，P1 先验证 ACP+MCP，失败再评估专用 RPC，不伪造连续性 |
| keep + refactor | SQLite 记忆、来源、revision、敏感级别、FTS、审计、导出 | `storage/memory.go`、migration 006、`memory_test.go` | 保留四长期作用域和结构化记录；旧 scope=session 记录是用户数据，不删除也不当原生历史。移除每轮全量注入；改首次有限加载/相关 revision 变化；撤权使旧 Session 停用 |
| keep + extend | Task 指纹、认领、资源写锁/原子写 | `work.go`、`writes.go`、work tests | 保留物理资源键/权限、未知写核对；补 Task/Run 执行代次。原锁仅约束 Go write_resource，不限制原生 bash/write |
| keep + extend | Mission/Goal/Drive/Jobs | migrations 007/008/013、`goals.go`、`jobs.go`、lease tests | 现有显式 Job、fence、pause 可用；缺依赖自动推进、持续 Group Loop、健康/任务/组织进展分层、退避与完整预算。v3 将这些列为 P0，不沿用旧 P1 排期 |
| keep + refactor | Artifact / approval_requests | `artifacts.go`、migration 009–011、artifact/approval tests | 记录可保留；Owner 批准只是人工采纳，不是实际测试。需补实际验证证据与审批过期/执行绑定，不把 UI 对话当授权令牌 |
| keep + refactor | 停机一致性 backup/restore | `internal/backup`、`storage/backup.go`、3 项往返/负例测试 | 现有 DB/配置/runtimes 备份可复用；原生 CLI Session 可能不在 runtimes 内，需覆盖可恢复文件、引用/cwd 和监督进程排空；旧备份测试不证明新引用迁移/回滚 |
| keep + refactor | React Web/PWA、样式、同源应用壳 | `web/`、`webui/`、Vitest/Chromium 历史证据 | 保留成熟聊天工作台，不重做 UI；首个 P0 切片已接原生 Profile 和能力/降级展示，新增只读展示快照；桌面/移动工程浏览器通过。后续原生群聊待接 |
| refactor | 根指引、状态、验收映射、测试/部署说明 | `AGENTS.md`、`README.md`、`docs/`、`scripts/` | 当前入口指向 v3；旧状态/验收/SDK 实测说明单独标历史；旧 plan 在新版迁移全部核对后清理，不混用 |
| unknown | 现网 DB、旧 Session 格式/语义、外部 workspace/副作用、账号额度 | 未取得部署快照及真实调用授权 | 切换前需指定部署数据根，停机备份，逐引用检查；不能从同为 JSONL 或版本号相同推断兼容 |
| unknown | 真实模型质量、费用、冷热缓存、长期稳定性、用户扩展兼容性 | 本次无远程模型任务，只有本地合成 Provider 与个人元数据 | Phase 0/阶段实测后才能下结论；72h、24h、ACP/竞品未执行 |

## 4. 当前 schema 与转换约束

临时库执行 13 个版本迁移后共有 **38 张表（含 FTS5 内部表及 sqlite_sequence）**：

- 身份/组织/通信：agents、groups、memberships、conversations、messages、message_submissions、sessions、runs、events、inbox、handoffs。
- 历史装配：context_batches、context_batch_items、context_batch_memories、session_context_items。新执行链不能再依赖这些表构建模型 transcript，但历史来源/审计不能直接丢弃。
- 工作：tasks、workspace_roots、resource_locks、resource_writes、missions、goals、agent_drives、scheduler_jobs。
- 治理：memories、memory_sources、memory_audit、artifacts、approval_requests、tool_calls、tool_audit、usage_records。
- 系统/索引：schema_migrations、memory_fts、memory_fts_config/data/docsize/idx、sqlite_sequence。

`session` 当前唯一键是 `(conversation_id, agent_id)`，`generation` 仅为字段；无原生 Profile 表和独立 native ref。`inbox` 只有 `acknowledged`，不是 v3 五态 delivery；`last_run_id/runtime_receipt` 依赖旧 Worker 快照。`scheduler_jobs` 有 attempt/fence/deadline，但不能把它推断成所有原生进程的 fencing。`usage_records` 支持 NULL，保留未知语义。

历史 migration checksum 不修改；新转换必须新增迁移，避免老库启动因校验失败。此次没有增加生产 schema 迁移，也没有尝试把旧 context 数据自动转换为原生 Session。

## 5. 后续安全切换顺序（尚未执行）

1. 技术准备已收口，真实成本/模型验收后补（ADR 0016）。明确 Personal/Isolated Profile、资源隔离、监督方式和不支持能力；使用相应模式前满足工程/安全条件，不可用就拒绝自治，不默认退回 SDK。
2. 指定部署数据根及外部 workspace，暂停组与所有调度，确认旧 Worker/新 Pi/子进程全部停止；保留 claimed/interrupted/uncertain 清单，人工核对外部副作用。
3. 停机备份 DB、配置、权限、原生文件及引用映射；记录数量、哈希和 schema 版本。源码分支不替代此步骤。
4. 在备份副本 dry run 新迁移；Profile 指向用户原配置，不复制凭证。旧 Agent/Group/Message/Task/Memory/Artifact ID 保持；逐 Session 验证格式、cwd、model/tool 语义与权限，不兼容者只读归档/标 degraded。
5. 对比实体数量、外键、权限/来源关系、未完成任务、未知投递、引用可访问性；演练回滚至原数据库及原生文件的一致副本。不得拿旧二进制直接打开新 schema。
6. 单写者/进程监督上线后才路由到新执行器，任何 Session 不双写；真实恢复/取消/断线不重跑验收通过后移除旧执行器、Assembler 和生产 SDK 依赖。
7. 复核部署文档与引用；新版切换全部完成后清理旧 `plan/`，保留必要历史记录，不让旧规范重新成为开发依据。

## 6. 审计切片范围（历史快照）

交付的是**审计、基线切换和并行验证起点**。现有业务服务继续保持原样，避免未经验证的生产替换；不能把该服务称作 v3 原生执行实现。新增实验、具体失败/缓解和待验收项见 [V3-PHASE0.md](V3-PHASE0.md)、[ADR 0014](adr/0014-v3-native-ownership-and-parallel-probe.md)。
