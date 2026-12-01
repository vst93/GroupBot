> **历史 v2 开发状态（冻结于 v3 迁移审计）**：仅作历史证据，不是开发依据。当前规范见 `plan-v3/`，进度见 [STATUS.md](STATUS.md)。本文旧 A/E 编号、SDK/Context Engine 及阶段豁免不得用于 v3 验收。

# 开发状态

更新时间：2026-12-01。当前阶段：**P0 已交付，P1 自主协作持续开发**。最近已推送的 Web/PWA 切片 `b2d455757b8dca56f3b2dd7c7dd7f8d580e2367c` 已提交并成功推送 `origin/main`。P0 本地/离线验收入口 18 项通过，先前服务及 A/E 单项证据已汇总；真实远程模型验证按用户决定后补，不以 Mock 替代。Docker Hub 不可达导致容器 build 未验证，Compose 属可选打包方式，不影响已验证的 Linux Go 二进制源构建和自托管运行；systemd 仅有示例与语法检查，非生产部署承诺。

用户已明确“真实模型验证后补，先继续开发”。真实模型基线保留待验收，不阻塞无凭证开发；Web/Mock 浏览器检查不是远程模型证据。

## 当前 Web 切片

- 方向 A「安静工作台」：React 19 / TypeScript / Vite 7，Go `embed` 同源静态服务；桌面聊天优先布局，移动导航/对话两层；Owner 登录、持久消息、发送、可信 Agent ID 提及、Run 流式/停止、会话筛选和键盘导航。
- Agent/小组/会话创建，Task 创建/列表/状态和可选 workspace 文件锁字段，五作用域 Memory 浏览/新建/激活/归档/敏感级别控制/Markdown 导出；服务状态、模型元信息、PWA 安装提示及退出。
- SSE fetch 使用 bearer header、`after=latest` checkpoint 和 `Last-Event-ID`，有界退避；消息分页能读取最新页并向前取历史。Service worker 只缓存应用壳和同源静态文件，不缓存 `/api/`、凭证或私有数据。PWA offline 仅可打开应用壳，不承诺离线聊天或离线写入。
- Provider 密钥和运行时配置不通过前端写入；模型页为非敏感元信息与凭证 configured 状态。
- Go `internal/webui/dist` 嵌入同一二进制。新增 Dockerfile/Compose 非 root、只读根文件系统配置和 systemd 示例；Compose 语法通过，但镜像构建因本环境访问 Docker Hub 超时而未验证，不能宣称部署整项通过。
- 设计决策与安全限制见 [ADR 0009](adr/0009-web-pwa-workbench.md)，运行方式见 [API.md](API.md)。

## 当前 Web 验证

- `npm ci --ignore-scripts` 从 lockfile 干净安装 280 packages，0 vulnerabilities；随后 `npm run format:check`、`npm run typecheck:web`、`npm run test:web` 通过，Vitest 7/7。
- `npm run smoke:web`：真实 Go 二进制 + 临时 SQLite 数据目录 + Mock Runtime + 本机 Chromium 环境，11 项浏览器场景通过，0 次远程模型请求；实际验证 Owner 登录、聊天历史、浏览器发送/Mock 回复、浏览器离线期间服务端消息提交及联网后 SSE 补发、小组主会话导航、Task/Memory/设置导航、PWA manifest/service worker、1440×1000 与 390×844 无横向溢出、键盘切换、零浏览器错误。
- 视觉截图证据：`docs/evidence/p0-web-chat-mobile.png`、`p0-web-tasks-desktop.png`、`p0-web-memory-desktop.png`、`p0-web-settings-mobile.png`；自动化输出 `docs/evidence/p0-web.json`。Chromium/Mock 仅证明本地 UI/API/事件边界，不证明真实模型质量、费用或工具选择。
- `npm run verify:p0` 全部 18 项通过；Go 全量测试（含 race）77 项，`go vet ./...` 通过；事件最近页与 latest cursor 另有 API 测试。`npm run smoke:web` 已重新构建 Web、Go 二进制并完成浏览器流程。
- `docker compose config --quiet` 通过；`docker compose build` 两次失败：解析 `golang:1.26-bookworm` manifest 时访问 `registry-1.docker.io` TCP 超时，属于环境网络限制，镜像实际 build/run 待联网环境重试。`systemd-analyze verify` 仅以临时替换 ExecStart 的副本验证语法，未运行服务或验证 workspace 沙箱。失败及范围见 `docs/evidence/p0-deployment-attempt.json`。

## 已交付备份切片（此前）

- `groupbot backup` 获取 SQLite 单实例锁，执行 WAL checkpoint 与 integrity check，在同一停机窗口归档配置、owner token、数据库和 Pi 原生 Runtime 状态；活跃服务存在时拒绝备份。
- 版本化 manifest 记录每个文件的路径、大小、SHA-256 和被排除的外部 workspace 数量。归档时二次核验文件身份/哈希，拒绝 runtime symlink，0600 临时文件 fsync 后原子发布且不覆盖已有输出。
- `groupbot restore` 只恢复到不存在的目录；限制归档/文件/数量，拒绝路径穿越、绝对/重复/未声明路径、link/设备、checksum 篡改和损坏数据库。
- 恢复先写同级 0700 staging，校验配置、0600 token、迁移、workspace scope 和 SQLite 完整性后才原子安装；失败不留下目标目录。
- 外部 workspace 只恢复 SQLite 授权记录，不复制目录内容；Pi Worker 构建物、Provider 环境凭证、源码和日志也明确排除。恢复保留原 owner token，归档本身按高敏感数据处理。
- 真实二进制完成停止服务、备份、恢复到新目录、重启和继续 Pi Session 的闭环；消息、记忆、凭证及 Runtime receipt 均核对一致。

CLI/API 运维说明见 [API.md](API.md)，设计与限制见 [ADR 0008](adr/0008-offline-backup-and-atomic-restore.md)。

## 备份恢复验证（此前切片）

入口：`npm run verify:p0`。证据：`docs/evidence/p0-backup-recovery.json`。当前入口 18 项检查全部通过，包含 Go 全量 race、Node、Web 类型/单测/生产构建、本地依赖审计及服务端和浏览器二进制冒烟；Web 部分的分项报告见 `docs/evidence/p0-web.json`。备份专项覆盖消息/记忆/配置/token/runtime 往返、外部 workspace 排除、活跃锁冲突、runtime symlink、目标/输出覆盖、路径穿越、tar link、checksum 篡改、损坏数据库和失败原子性。环境与逐项输出保存在证据 JSON。

真实二进制通过 Go → Node → Pi SDK → 本地 HTTP Provider，在 18 次本地请求中完成原有恢复场景及一次从全新恢复目录继续原生 Pi Session；0 次远程真实模型请求，当前无失败检查。

本地 Provider 文本与 usage 为合成数据，只证明协议、持久化和恢复边界，不证明真实模型质量、费用或缓存收益。备份是停机一致性方案，不宣称在线热备；归档未内置加密。

## 已完成切片

- `48d879c` 已 push：五作用域记忆、授权检索、有界上下文注入、Markdown 导出和 Pi 撤权重建。证据 `docs/evidence/p0-memory.json`。
- `174de55` 已 push：精确 Task 认领、独立 lane、工作空间授权、跨组物理锁与崩溃保守原子写。证据 `docs/evidence/p0-work-claims.json`。
- `c21f811` 已 push：Go 授权团队工具、主动交接、工具审计和多轮 Pi usage。证据 `docs/evidence/p0-team-tools.json`。
- `ec99cc9` 已 push：小组/成员、选择性 @、子会话、Inbox、并发和上下文增量。证据 `docs/evidence/p0-groups.json`。
- `852e3d8` 已 push：原生 Pi 私聊、模型配置、持久 receipt、会话恢复和原始 usage。证据 `docs/evidence/p0-native-runtime.json`。
- `7c8a4c9` 已 push：Go CLI/鉴权、SQLite、Agent/私聊、mock 流式、幂等、预算与恢复。证据 `docs/evidence/p0-foundation.json`。
- 阶段 0 技术准备证据：`docs/evidence/phase-0-offline.json`、`docs/evidence/phase-0-context.json`。

P0 Web/PWA commit/push：`b2d455757b8dca56f3b2dd7c7dd7f8d580e2367c`，`git push origin main` 成功（远端从 `a22dea5` 前进到 `b2d4557`）。

## P1：Goal/Drive 与持久调度基础切片（已提交并推送）

- 新增 SQLite migrations 007/008：可选 Mission、带验收标准和 revision 的 Goal、Agent L0–L3 Drive、Goal-linked Task、组级运行控制及持久 scheduler job。
- Owner API 支持 Mission/Goal 状态管理、Drive 更新、显式 Job 入队/查询/取消、组级 running/paused/stopped 与乐观 revision。组控制先停止并等待运行中的 Worker；暂停/停止后阻止新群聊响应及 Job。
- Go scheduler 对唯一 event key 去重，将 job 以原有组 Inbox/Run/可信 mention 边界投递；lease 有 heartbeat/deadline、attempt/fence，终态对账；Watchdog 过期标为 interrupted，保守不自动重试未知副作用。
- 测试当前覆盖状态迁移、权限/revision、Job 去重/lease fence/过期恢复与 Owner reconcile、暂停/紧急停止、Goal Artifact 提交/审核/拒绝重做、审批决策与敏感字段负例、真实 Go API+Mock Run 完成链。`npm run verify:p0` 18/18 通过，含全量 Go race、vet、Node/Web 回归与 Chromium、Go 二进制 Pi+本地 HTTP provider 与浏览器冒烟；另 `go test -race ./internal/storage ./internal/api ./internal/service` 通过。P1 浏览器 evidence 在 `docs/evidence/p1-goal-workspace.json`，P1 数据/审批证据在 `p1-goal-scheduler-foundation.json`。
- 已推送 P1 分段切片：基础 Goal/Job `9d49001ac98308dd1d446ab0b73e827266d6ef04`；Artifact/Owner Inbox/响应式 Web `cfe05ddffeb5d10bb831a26357b2edcbb879e8cd`（`feat: add goal evidence review and owner controls`）。两次 push 均成功更新 `origin/main`，未强推。
- 已推送的 migration 010 增加 `completion_run_id`，Goal-linked Task 的 Goal 完成只接受与最新完成 Run 匹配的 approved Artifact；Owner reset 或 Agent release 清除绑定。migration 011 已将旧库 completed Task 的最后 `claim_run_id` 回填并保留来源匹配检查。回归覆盖旧尝试批准不可复用于 reset 后的新 Run，另测 011 对 legacy completion、reset 和缺失 claim 的回填边界。证据 `docs/evidence/p1-artifact-attempt-binding.json`；代码切片 commit `24ce0cb`/`8c9cbae` 已 push。
- Group control 预检/串行化切片已提交并推送（`74e0df3`）：无效 state/reason 和 stale revision 在取消活跃 Run 前拒绝，同一 Service 内 group-control 请求串行化，Storage 写入复验 revision。Race 回归验证 stale/invalid stop 不打断活跃 Run，合法紧停返回前确认 Worker 已观察取消并退出；新增断言 stopped 不能普通恢复、且不接新 Job，证据 `docs/evidence/p1-control-preflight.json`、`docs/evidence/p1-emergency-stop-worker-drain.json`；格式检查、相关 Race/vet 与当次 `npm run verify:p0` 通过。
- Scheduler Job 入队与 `scheduler.job_queued` 持久 wakeup event 的 SQLite 原子性故障注入通过：事件插入触发器故障后 Job/event 均回滚，同 key 修复后可完整重试，race 证据 `docs/evidence/p1-job-event-atomicity.json`。
- 新增 Go service→scheduler→Job waiting→Run terminal→Job terminal 的端到端 reconciliation Race 测试，覆盖 completed、runtime failed、Owner cancelled、interrupted 四条路径，并确认对账使用原关联 Run，证据 `docs/evidence/p1-scheduler-job-reconciliation.json`。
- P1 Agent `create_task` 工具现可在既有 active Goal 中创建有界 Task；Go 绑定 Group/owner/creator Run，要求 Mission active、Group running，并以 Task 指纹与 Run/call_id 保持去重；不允许 Agent 创建 Goal/Mission 或越权激活。Goal/Mission 状态、幂等、work fingerprint/身份字段负例、Pi/Codex schema 与 Go Service→Codex fake App Server `create_task` 持久化链的回归见 `docs/evidence/p1-agent-task-decomposition.json`。另有两成员并发提交同 fingerprint 时一方成功、一方 conflict 的 Race 测试重复 10 次全通过，见 `docs/evidence/p1-agent-task-concurrency.json`。该集成仍非真实 Codex CLI/model turn。
- 扩展 Chromium Goal UI smoke 至 5 项 P1 场景：含移动视口 emergency-stop confirm，核对 persisted `stopped`、不显示普通 resume，且停止后新增 Group 消息返回 HTTP 409；报告 `docs/evidence/p1-goal-workspace.json`，no page errors/remote requests。全量 `npm run verify:p0` 18/18、格式与 race 通过；该浏览器验收增量本切片待 commit/push。
- 后续 P1 切片已增加 Agent `register_artifact`/`request_approval`、Owner 成果复核/审批 API 与响应式 Goals 控制页。审批负例现覆盖跨 Owner 拒绝、正确 Owner revision-bound 决定、过期/重复决定拒绝及审计归属，见 `docs/evidence/p1-owner-approval-boundaries.json`。Goal 完成要求所有关联 Task 完成、每项 Task 有 Owner 批准 Artifact、无活跃 Run/Job，且可选 Mission 为 active；拒绝 Artifact 可由 Owner reset Task 重做。过期 lease 只有在 Owner 按 fence 显式核对后才恢复排队，沿用相同 Job 幂等键；仍不自动重放未知副作用。
- Codex Runtime 切片已实现实验性 App Server adapter、Codex model/runtime 配置与 Agent Web 选择、Go 动态工具回调、read-only policy fail-closed 校验、临时线程及取消不确定性处理。验收中 `npm run verify:p0` 18/18、全 Go race 98 项、go vet、Node 检查、Web typecheck/Vitest 8/8/production build、真实 Go+Pi local-provider server 与 Chromium smoke 均通过；单独 `node scripts/probe-codex.mjs` 对实际 CLI 0 模型 turn 通过。详细边界见 `docs/evidence/p1-codex-runtime-local.json` 与 `p1-codex-protocol.json`。API、ADR 0013 与 model UI 说明已更新；此为本地 Runtime adapter 切片验收，不等同真实模型或 A13 完整验收。另补 populated legacy Pi Group/member/session/run 图从迁移 001–011 升级到 012/013 的 race/外键验证，见 `docs/evidence/p1-codex-populated-upgrade.json`。
- 新增 Go Service→Router→双 Runtime 同组集成回归：Pi SDK worker 连接 loopback SSE provider fixture，Codex Runtime 启动独立 fake App Server；覆盖同一消息并发唤醒两成员、Agent/Runtime/Model/Session 隔离及回复身份持久化。Race 证据 `docs/evidence/p1-pi-codex-group-fixture.json`。另覆盖 Pi `send_message` → Go 持久化 handoff → Codex 独立 Runtime 执行 → 两方回复署名，且 Pi fixture 恰好使用其 2 次 Run request 预算，见 `docs/evidence/p1-pi-codex-handoff-fixture.json`。这是协议路由的本地 fixture 验证，不是模型协作质量/真实权限效果/成本证据；无远程模型请求、不计 A13 通过，真实限额验收仍待授权。上一双成员切片提交 `095aebf` 已 push；handoff 测试提交 `6833b8a` 已 push。
- 新增 Codex active-turn cancellation 的子进程组故障注入：fake App Server 启动忽略 SIGTERM 并持续写 heartbeat 的 child，取消后验证 Codex.Run 标记 uncertain 且 heartbeat 停止；race/vet 通过，见 `docs/evidence/p1-codex-descendant-cancellation.json`。这是 POSIX 子进程清理本地证据，不代表真实 CLI 中断语义或外部副作用回滚。
- 新增 Codex event 线程绑定安全负例：当前 turn 收到 foreign thread 的 agent delta 时，Runtime 以 `codex_protocol_error`/uncertain 拒绝且不发布内容；Race/vet 通过，见 `docs/evidence/p1-codex-thread-binding.json`。
- 新增 Go Service 实际 Owner Cancel 路径的 Codex 活跃 Run 集成测试：fake App Server 启动未完成的 turn，Service.Cancel 返回后 Run 保持 cancelled、无部分 assistant 消息泄露，Race 证据 `docs/evidence/p1-codex-service-cancellation.json`。这是本地子进程/Run 状态链，不是真实 Codex turn 中断或副作用回滚证据。该切片首轮 `verify:p0` 的 Go race step 出现一次无详细诊断的非零退出；随后独立 `go test -count=1 -race ./...` 与完整 `npm run verify:p0` 均重跑通过，未复现。

- 已修复 lease fencing 边界：`FinishJob` 在 Watchdog reaper 尚未运行时也拒绝已过期 deadline 的持有者，避免 TTL 到期与 1s watchdog 先后顺序影响旧 worker 的终态写入。回归验证过期立即 finish 拒绝、显式 owner reconcile 后旧 fence 拒绝、新 fence 可完成；证据 `docs/evidence/p1-lease-expiry-fencing.json`，提交 `0a5d9c4` 已 push。
- 新发现并修复 task-only Job 绕过 Goal pause 的 scope 缺口：若 Task 关联 Goal，即使 CreateJob 调用省略 GoalID，也会继承并校验 Goal 的 active 状态；ClaimJob 对旧行也按 Task Goal 防御性 gating，migration 013 回填 legacy Goal scope；pause 阻止认领，resume 恢复原排队 Job。race/迁移回归在 `docs/evidence/p1-task-goal-job-scope.json`；相关 Race/vet 通过，完整 `npm run verify:p0` 18/18、相关 Go race/vet 与格式检查通过，提交 `b05d827` 已 push。
- **明确未完成**：定时/持续自主探索、对长时间外部 lease holder 的 heartbeat 续租、完整预算/循环限制、独立 Agent 评审/测试执行验证、Codex 真实 Runtime/A13 Pi-Codex 独立成员协作实测、共享检查点/黑板、自适应心跳、工具输出治理、预算预留/后台批处理、72 小时与 24 小时稳定性基准。当前仍不宣称 A10–A14 或 P1 完成。细节见 ADR 0010/0011/0012 与 [API.md](API.md)。

## P1 Codex App Server 前置协议复核（非 Runtime 集成）

- `node scripts/probe-codex.mjs` 在 Linux amd64、Node v26.2.0、Codex CLI 0.172.0 实跑通过：stdio 握手、`:read-only` profile 列表/激活、临时 ephemeral thread、受限 `runtimeWorkspaceRoots`、动态工具声明接受、服务端返回 `readOnly` 且 `networkAccess: false`，以及对不存在 turn 的 interrupt 被识别并拒绝。运行在临时 `CODEX_HOME`，未发送 `turn/start`，模型请求数为 0。实测发现 `permissions` 与 `sandbox` 参数不可同时设置，故以 read-only profile 选择 sandbox。
- 证据：`docs/evidence/p1-codex-protocol.json`；边界见 [ADR 0012](adr/0012-codex-app-server-capability-probe.md)。这仅是当前版本协议探测；不证明动态工具真实调用、活动 Run 取消、持久恢复、完整 OS 隔离、usage、质量或成本。A13 与 Pi/Codex 协作仍未完成，真实模型测试仍待额度授权。

## 下一步与待完成

1. 继续按 P1 完成 Pi/Codex 独立成员 Runtime 集成、目标成果证据闭环及用户控制界面；当前基础调度与协议探测不等于完整自主协作。
2. 后续完成检查点/黑板、自适应心跳、预算与工具输出治理、72 小时模拟负载、24 小时空闲组基准及有限额度真实模型抽样。
3. 真实模型基线继续等待专用 Provider、model、凭证与用户明确额度；不阻塞无凭证 P1 开发，不得宣称费用/质量已验证。
4. 复测 Docker image/volume 只在 Docker Hub 可达环境进行；当前已提供源码二进制和 Web/PWA 的本地 Linux 自托管路径。
5. Artifact 最小闭环仍属于 P1 待办；当前 Task 完成 note 仍明确只是执行者自报。
6. 原生快照保留策略及资源基准；当前每轮冷启动 Worker，字节准入不冒充精确 Token 预算。
7. 真实模型基线仍需明确 Provider、模型、凭证与额度，按 [REAL-MODEL-TESTING.md](REAL-MODEL-TESTING.md) 后补。
8. P1–P4、72h 模拟负载、24h 空闲组、真实成本质量及全部 A/E 门槛继续按计划验收；原生桌面/手机客户端不在范围。

仓库 https://github.com/vst93/GroupBot ，origin/main，Apache-2.0。每个验收切片检查通过后 commit/push，提交和同步状态以 Git 记录为准。
