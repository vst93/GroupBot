> **历史 v2 验收映射（冻结于 v3 迁移审计）**：仅作历史证据，不是开发依据。当前规范见 `plan-v3/`，进度见 [STATUS.md](STATUS.md)。本文旧 A/E 编号、SDK/Context Engine 及阶段豁免不得用于 v3 验收。

# 需求与验收证据映射

设计依据为 plan/ 全部 2.0 文档。下表是开发追踪表；“待实现/验收”表示没有产品完成证据。阶段 0 原型通过不改变 A/E 项状态。

| 里程碑 | 验收项 | 产品范围 | 状态 |
|---|---|---|---|
| P0 服务与 Pi 会话 | A01（与部署共同验收）、A02、A04、E03、E04、E06 | 配置鉴权、Agent、私聊、流式、Session、上下文预算、usage | 离线/本地确定性部分由 `p0-foundation`、`p0-native-runtime`、`p0-groups`、`p0-team-tools`、`p0-memory`、`p0-backup-recovery` 及当前 `verify:p0` 覆盖；真实 Provider/模型质量与费用实测按用户决定后补，不能由 mock 推断 |
| P0 协作与可靠性 | A03、A05–A09、E01、E02、E05 | 群聊/子会话、@、记忆、消息恢复、权限、资源锁、认领 | 小组/Inbox/路由/隔离、团队工具/交接、精确认领、基本写锁及五作用域记忆有本地测试/二进制证据；远程模型协作品质待后补。Artifact 与人工 Owner 复核基础已在 P1 分段实现；自动测试证据与完整独立评审治理仍保留至后续 P1/P2 |
| P0 Web 与交付 | A01、A06、A21，复核 P0 A/E | 现代化响应式聊天与管理页面、重连、同源部署、备份恢复 | Linux Go 二进制源构建及 `npm ci` 干净依赖安装可运行；本地 Chromium 覆盖聊天、SSE 离线补发、管理、PWA 壳与桌面/移动流，备份/恢复见 A21 专项证据。18 项 `verify:p0` 通过。Docker Hub 受限导致 Compose 镜像运行未验证；systemd 只通过语法检查；远程真实模型验证按用户决定后补。 |
| P1 自主协作 | A10–A14、E07–E11 | Goal/Task/Drive、Inbox、持久调度、Codex、审批/停止、检查点、黑板、预算 | Mission/Goal/Drive、Agent 在 active Goal 下幂等创建 Task（含 Codex Service fake-peer 回调链 `docs/evidence/p1-agent-task-decomposition.json`、双成员并发去重 Race `docs/evidence/p1-agent-task-concurrency.json`）、显式 Job（入队与 wakeup event 同事务，故障回滚见 `docs/evidence/p1-job-event-atomicity.json`；waiting Job 按关联 Run 终态对账见 `docs/evidence/p1-scheduler-job-reconciliation.json`）、fenced lease/watchdog、组暂停/紧急停止、Agent Artifact/Owner 审批与响应式控制页已有本地测试；审批拒绝跨 Owner/stale replay 且记录 Owner 决定见 `docs/evidence/p1-owner-approval-boundaries.json`；Chromium 移动端 stop confirm→persisted stopped→无普通恢复→拒绝新消息的端到端检查见 `docs/evidence/p1-goal-workspace.json`；Codex active-turn cancel 后 fake child process 的 SIGKILL 清理见 `docs/evidence/p1-codex-descendant-cancellation.json`，取消结果仍是 uncertain 且不回滚副作用；foreign-thread delta 会拒绝且不发布，见 `docs/evidence/p1-codex-thread-binding.json`；Service.Cancel 对活动 Codex Run 持久取消且不发布 partial output，见 `docs/evidence/p1-codex-service-cancellation.json`；仅为分段证据。stale/invalid Group control revision 不会先取消活跃 Run、有效紧停在 Worker drain 后返回且不可普通恢复的 race 回归见 `docs/evidence/p1-control-preflight.json`、`docs/evidence/p1-emergency-stop-worker-drain.json`；过期 lease 在 watchdog reaper 前后均由 deadline/fence 拒绝 stale Finish，见 `docs/evidence/p1-lease-expiry-fencing.json`；Task-only Job 继承 Goal scope、legacy Job 迁移回填且不可绕过 pause，见 `docs/evidence/p1-task-goal-job-scope.json`。Codex adapter 的本地 fake-server/配置/工具 UI 测试、populated legacy Group schema upgrade `docs/evidence/p1-codex-populated-upgrade.json` 与零 turn 真 CLI 探测见 `docs/evidence/p1-codex-runtime-local.json`、`p1-codex-protocol.json`；仅是 Runtime 原型，不代表真实模型或 A13 通过。Pi SDK worker 与 Codex fake App Server 的同组双 Runtime 路由/身份隔离见 `docs/evidence/p1-pi-codex-group-fixture.json`，仍非真实模型协作证据；Pi→Codex 真实 Go handoff 路径和双成员署名仅由本地 fixtures 驱动，见 `docs/evidence/p1-pi-codex-handoff-fixture.json`。定时/持续自治、长时租约续期、Codex 真实模型 Runtime/A13 Pi-Codex 成员协作、检查点/黑板及整体 A10–A14 仍待验收，见 `p1-goal-scheduler-foundation.json` 与 `p1-goal-workspace.json` |
| P1 长期稳定与效率 | A15、E12，完整复核 P1 A/E | 72h 三组九成员模拟负载、24h 空闲组基准、真实模型抽样及成本质量报告 | 待实现/验收 |
| P2 成长治理 | A16–A18、E13 | 晋升、Reflection、技能版本、Proposal/Charter、Human Inbox、独立评审、能力发现 | 待实现/验收 |
| P2 可选能力实现 | 实现前补充可观察验收条件 | System Model、语义事件过滤/相似任务建议；不得吞用户请求或独立评审 | 待实现/验收 |
| P3 生态 | A19–A20；其他项目实现前补充 | 授权跨组协作、飞书渠道去重及同会话同步、更多 Runtime、Hooks、远程 Worker 原型 | 待实现/验收 |
| P4 高级增强 | 实现前补充可观察验收条件 | Embedding、记忆关联、场景化信任历史、可撤销授权委托及 Web 入口 | 待实现/验收 |
| 最终交付 | 全部 A01–A21、E01–E13 及补充验收 | 干净环境安装、恢复、Web 核心流程与视觉复核、交付文档、远端同步 | 待实现/验收 |

## P0 首个切片证据

`docs/evidence/p0-foundation.json` 记录 20 项 Go 测试、race/静态检查及真实二进制 HTTP/SSE/重启冒烟。产品测试分别位于 internal/config、internal/storage、internal/contextengine、internal/service 和 internal/api，验证单所有者隔离、幂等、并发会话、上下文预算、取消和消息恢复。

这只是对应 A/E 场景的一部分：首个服务切片当时没有小组、原生 Pi 接入、模型 Token 预算、完整权限沙箱或备份恢复，因此不将任何跨这些能力的整项验收标为完成。用户已明确真实模型验证后补，阶段 0 的未完成项不再阻塞 P0 的无凭证开发。

## 原生 Pi 私聊证据

`docs/evidence/p0-native-runtime.json` 增补 TypeScript Worker、Go 生产协议、三个实际 SDK API 传输、原生 Session 恢复、持久 receipt 幂等、凭证分块脱敏、无隐式扩展、无重定向/重试，以及真实二进制 SIGKILL 与排队恢复验证。Provider 输出和 usage 为本地合成数据，只用于接口与边界验证。

原生 Pi 接入已交付；模型质量、实际缓存收益、费用、完整工具权限、群聊/记忆和 Web 仍不在这一证据的通过结论内。A02 的文字配置/私聊路径有代码与集成证据，完整 UI 验收待 P0 Web 切片。

## 小组路由与 Inbox 证据

`docs/evidence/p0-groups.json`：39 项 Go 主测试、34 项 Node 测试及完整二进制冒烟通过。E01 有五成员普通消息/明确 @ 各一次 Runtime 调用的确定性证据；E02 有 16 并发 fanout 重试不重复创建 Run 的证据；A04 有同一 Agent 两组及私聊并行、实际 Provider 请求中私聊/主群聊/子会话隔离的证据。E03 增补消息来源批次、确认投影、未读不误确认、原生前缀追加与旧数据升级。

该小组路由切片当时尚未完成 A03 Agent 主动交接、E05 精确任务认领、A05 五作用域记忆、完整 A08 拒绝审计/A09 写锁及 E04 按需历史工具；后续团队工具证据补充其中一部分。它不替代真实模型质量/成本与 Web 验收。

## 团队工具与交接证据

`docs/evidence/p0-team-tools.json`：44 项 Go 主测试、37 项 Node 测试及二进制冒烟通过。A03/E01 增补服务端绑定身份的结构化交接、单目标唤醒、因果链深度/总量/边去重和父取消后独立投递；E04 增补当前会话快照内有界搜索、来源 ID 与 Unicode 原文分页；A08 增补每次工具调用的重新授权、安全负例与哈希审计。三种 Pi API 传输均真实运行工具循环，持久原生 transcript 和确认恢复不重复执行。

这仍只是跨验收项的一部分：当时 E05 Task 精确认领、A05 五作用域记忆、A09 资源授权/写锁、完整 Artifact/验收证据及真实模型工具选择质量尚未完成；后续切片已补前三项的实现证据。0 次远程请求，不能用本地 Provider 的确定性工具调用宣称真实 Agent 协作质量。

## 精确认领与写锁证据

`docs/evidence/p0-work-claims.json`：50 项 Go 主测试、37 项 Node 测试及二进制冒烟通过。E05 验证同一精确 Task 的并发认领只有一个胜者，execute/review lane 和显式 experiment variant 不被误去重；A09 验证嵌套 root、跨组同一物理文件的写锁冲突以及 0600 原子替换。A07/A08 增补 prepared 写崩溃进入 needs_review、路径/symlink/私有数据目录/跨 owner 拒绝及持锁撤员保护。

工作锁只能约束 GroupBot 工具，不能阻止宿主外部进程。P1 新增 Goal-linked Task 的 Artifact 提交、Owner review 与 Goal 完成条件，但 URI/hash/摘要仅是未验证声明；人工 Artifact 采纳不等于实际测试证明或独立评审，普通非 Goal Task 的完成说明仍是自报，因此不将 A18 或完整 P1 Task 调度标为完成。真实模型工具选择质量和真实文件开发流程仍待有限额度验证。P1 分段测试不是 A10–A14 完成证据；Codex 尚未接入，租约过期不自动重放。

## P1 Goal Artifact 与 Owner Inbox 分段证据

`docs/evidence/p1-goal-scheduler-foundation.json` 记录 Mission/Goal/Drive、持久 Job、fenced lease、保守 watchdog 和组级控制。`docs/evidence/p1-goal-workspace.json` 记录 Chromium 1440×1000 与 390×844 下 Mission/Goal 创建、Goal/Group pause/resume、Goal 控制页无横向溢出；`p1-goals-desktop.png` 和 `p1-goals-mobile.png` 为实际截图。`internal/storage/artifacts_test.go` 与 `internal/api/artifacts_test.go` 验证 Agent 自身认领 Task 提交 Artifact、Owner 批准/拒绝、审批决策 revision、goal 完成依赖批准证据及错误状态拒绝；还验证 reset 后仅新完成 Run 的 Artifact 获批才可完成 Goal，避免复用旧尝试的批准证据。`approval_test.go` 验证 action/参数 canonical hash 与凭证字段拒绝。Mock/本地检查没有真实模型质量或成本声明，人工审批也不是自动测试/独立评审。

## 五作用域记忆证据

`docs/evidence/p0-memory.json` 覆盖 A05/A08/E03 的记忆部分：global、agent、group、membership、session 五种作用域按当前 Run 授权组合；Agent candidate 来源绑定；owner revision 审核；并发更新只有一个胜者；中文 FTS、active/sensitive/restricted 分层、跨组/私聊/Session/他人 candidate 隔离、离组旧 Run 拒绝均有测试。

Context Engine 将授权 active + normal 记忆作为带 ID/revision/source 的不可信 JSON，在必要身份/指令/触发消息之后按统一字节预算装配；context batch 固定实际版本，并在 Runtime 启动前再次核验。真实二进制本地 Provider 冒烟证明激活记忆进入 Pi system context，归档后 system lineage 改变、原生快照重建且旧 canary 不再发送。Markdown 导出按单一精确作用域完整分页，正文引用化且不含其他组记录；审计不复制正文。

该证据为本地确定性 Provider、0 次远程请求，不能证明真实模型的记忆选择、候选质量或收益。A05 的跨会话产品流程仍需 Web 验收；Embedding、关联图和自动晋升属于后续阶段，不在本切片通过结论内。

## 备份恢复证据

`docs/evidence/p0-backup-recovery.json` 增补 A21：CLI 在服务停止后获取单实例锁、checkpoint WAL、执行 integrity check，并归档配置、0600 owner token、SQLite 和 Pi Runtime。版本化 manifest 固定相对路径、大小、SHA-256 及外部 workspace 排除数量；恢复经过同级 staging、配置/凭证/迁移/完整性核验后原子安装，不覆盖现有数据目录。

测试包含消息、五作用域记忆、workspace 授权记录和原生 receipt 的往返；活跃服务锁、runtime symlink、路径穿越、tar link、checksum 篡改、损坏数据库及失败不落目标等负例。真实二进制从恢复目录重启并继续已提交 Pi Session。外部 workspace 内容、Worker 构建物、Provider 环境凭证、源码和日志明确不纳入数据备份；workspace 授权路径保留，缺失或身份变化时由既有写保护拒绝。

该证据完成 A21 的服务端停机快照实现，但 A01 Docker/systemd、Web 恢复入口/文档体验及干净环境最终复核仍在 P0 Web 切片。当前无在线热备或内置归档加密，不将本地恢复冒充生产灾备。

## Web/PWA 初步证据（P0 切片未最终验收）

`docs/evidence/p0-web.json` 由 Chromium 真实浏览器运行本机 Go 二进制产生；对应版本、视口、0 远程模型请求、9 项浏览器场景和截图文件名均保存在报告中。界面采用用户选择的方向 A「安静工作台」，聊天优先，管理面板按需展示。`npm run test:web` 目前 7/7，`npm run typecheck:web` 与格式检查通过；浏览器 smoke 覆盖持久聊天、提交/回复、服务端离线期间事件 SSE 补发、任务/记忆/设置、静态 PWA 文件、桌面/手机无横溢、键盘导航和零 console/page errors。

该证据只证明本地 Mock Runtime 的 Web、Go API 和事件游标恢复链路。浏览器 screenshot 的 Mock 文本不代表真实模型表现；不证明安装提示在各浏览器可用、真实 Pi 停止/质量、容器镜像运行、systemd 文件沙箱、外部 TLS/部署、完整 P0 A/E、72h/24h 基准或远程模型。Docker build 因 registry 网络超时失败，Compose 运行/数据卷恢复仍待可联网环境验证。

## 横跨阶段的约束

- 安全：授权身份由服务端绑定；跨组资源、工具原文、摘要/缓存均重新授权；路径逃逸、身份冒用、撤权等必须有负例证据。进程隔离不冒充沙箱。
- 效率：P0 同步实现选择性唤醒、增量游标、预算、去重、精确认领和 usage；P1 同步实现共享检查点、自适应心跳、工具输出治理与预算预留；不能拖到最后补丁。
- 质量与成本：BENCHMARKS 的每成果成本包含失败、重试和后台工作；零成果为 N/A，未知费用为 unknown，mock 数据不得用作真实节省证据。
- Web：视觉系统、键盘访问、桌面/移动视口、加载/空白/错误/断线状态与主要聊天/管理流程均需独立检查证据。
- Git：每个完成切片记录 commit 和 push 结果，远端未确认时保留未推送状态。
- 本轮不开发原生桌面/手机客户端。
