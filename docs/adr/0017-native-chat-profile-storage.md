# ADR 0017：原生聊天的数据/API 接入，显式开发模式与旧路径隔离

日期：2026-12-01。状态：**数据/API 子切片已实现；CLI 执行与 Web 闭环仍在开发，非 P0 整体验收。**

后续更新：[ADR 0018](0018-native-manual-chat-execution.md) 已接通显式开发模式的 CLI/HTTP/SSE；本文保留数据/API 子切片交付时的状态，不作为当前执行 readiness 结论。

## 决定

沿用身份、Conversation、Message、Run、鉴权及 SSE；新增 migration 014 和 Profile 引用，不把原生 Agent 塞进 SDK/Assembler。原生运行类型明确为 `pi-native`，不将旧 `pi` 的历史、model_id 或 receipt 改名充当新能力。未来迁移验收后删除旧实现，此处不扩展旧执行器。

- `native_profiles` 是不可变的 **配置引用版本**：已安装 CLI 路径、cwd、可选原生 agent directory、显式 Personal 可信模式及每次执行时长。它不保存模型、账号内容或环境密钥，不复制用户配置。保存只校验字段，不启动进程或验证登录。空 agent directory 代表未来执行时继承原生默认选择；非空为用户明确指定的已有路径。
- `native_agent_profiles.generation` 是 **Agent 的执行 Profile 绑定代次**。不同 Profile 都可能有版本 1，因此绑定代次与 Profile 自己的版本分开。只有显式 CAS 变更才产生新绑定代次，历史引用保留为 retired，不复制旧模型历史。
- `sessions` 唯一键扩展为 `(conversation_id,agent_id,generation)`；`native_sessions` 保存绑定到不可变 Profile 版本的引用、真实 native ID（未启动为空）和状态。引用是 GroupBot 自有目录中的 UUID 文件名，不附着用户正在使用的终端 Session。
- 每次用户发送仍使用原消息/Run/Inbox/event 事务，同时创建 `native_deliveries.pending`。本切片只实现 pending 与 unknown 安全状态及单次 attempt 约束；**schema 中存在 submitted/accepted/settled 不等于协议提交、持久接收或结算已实现**，下一执行切片接真实回执。
- 原生 claim 显式 opt-in，事务设 busy。普通旧 service 不能领取原生 Run；旧 `Input`/`Finish` 拒绝原生类型，避免历史装配或伪造 SDK receipt。不同私聊可独立领取，同 Session 单写；busy 时可排队，不提前注入用户消息。
- 取消/重启不视为进程停止：资源引用进入 quarantined，delivery unknown；继续保留用户队列，不自动重放。即便所有 Run 被标 cancelled，也不能通过换 Profile、归档或备份绕过 unknown。此处是数据库门禁，不是完整生产进程监督。
- 第一切片不支持原生 Agent 进入旧群聊执行器；原生成员加入被拒绝。群聊/组织工具在后续原生协作切片接入，不走旧工具身份链。

## 开发库与部署库保护

`config.json` 显式 `native_development=true` 后，仅允许**新库**应用 001–014，或重新打开已标记 014 的开发库。普通模式继续使用 001–013，并拒绝打开原生开发库；原生模式拒绝已有 001–013 部署库。不能在老目录改一个开关就自动迁移。原生模式还拒绝旧 worker、Codex path、平台模型配置及其环境覆盖。

没有修改历史 migration checksum，也没有打开部署数据库。自动测试在生成的旧数据副本 dry run 014，核对各旧表数量、消息、外键并 rollback，原备份可被旧模式重新打开。开发备份恢复保留模式、引用与自有文件；外部 Profile 配置只保留引用，不复制其凭证。opaque 文件 fixture 只证明字节保留，**不是原生恢复证据**。真实部署切换仍须停机/副作用核对/完整备份/引用兼容性/回滚资格。

## HTTP 及当前限制

`GET/POST /profiles`、`PUT /profiles/{id}`、Agent 创建的 `profile_id/profile_generation`、绑定查询/显式变更、Conversation 原生引用查询均复用现有 owner Bearer、Origin 和严格 JSON 校验。Profile 创建须确认可信本地风险，变更绑定须确认新上下文，不承诺 Isolated/Autonomous。

`/status` 明确 `native_chat_ready=false`；原生消息 API 返回 `409 native_chat_unavailable`，不入队、不调用模型、不回退旧 SDK。此门禁将在下一 CLI 实际接入和工程测试后启用；不能把此子切片说成“原生聊天已可用”。Web 本轮未改，不新增视觉通过声明。

## 检查与失败

- 全量 Go race 151 个含子用例通过，12 个有测试通过的包，27 项 skip（含原生 opt-in）单列；Go vet/build/gofmt/diff 通过。
- 最后加 unknown 归档门禁后，storage/API/backup race 与全量 vet 再次通过。
- 初次 API readiness 前检误影响旧归档 Agent 的发送错误码（409→404），原回归失败；限定仅原生开发模式后恢复，未改旧断言。
- 数据/HTTP/迁移回滚/备份是 **T 证据**，没有 N/R 模型验证。完整记录见 `docs/evidence/v3-p0-profile-data.json`；下一工作继续当前 `v3-p0-chat` 的实际 CLI 执行、停止/回执/恢复和现有 Web，不回到新增 Phase 0 探针。
