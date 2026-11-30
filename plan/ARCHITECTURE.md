# 技术架构

## 总体
Go 模块化单体 + SQLite WAL + 本地文件 + Node/TypeScript Pi Worker + Web/PWA。HTTP API 与实时事件独立于客户端。初期本地执行，未来远程 Worker 不要求分布式数据库。建议 Chi、modernc.org/sqlite、sqlc（或简单 database/sql）、slog、React/TypeScript/Vite；具体依赖以原型为准。Web 静态资源可 go:embed。Go 主程序并不意味着整个发行物是单二进制，Node 及 Pi 依赖随发行包或安装器提供。

```mermaid
flowchart TD
 Web[Web/PWA] --> API[Go HTTP + WebSocket]
 IM[Channel adapters] --> API
 API --> Core[Agent / Group / Conversation]
 Core --> S[Scheduler / Inbox / Policy]
 Core --> M[Memory / Artifacts]
 S --> CX[Context Engine]
 CX --> R[Runtime manager]
 CX --> DB
 R --> Pi[Node Pi SDK worker]
 R --> C[Codex App Server adapter]
 Core --> DB[(SQLite)]
 S --> DB
 M --> DB
 M --> FS[Local files]
```

## 模块及目录建议
`cmd/groupbot`, `internal/{api,auth,agent,group,conversation,scheduler,contextengine,runtime,memory,resource,storage,channel}`, `workers/pi`, `web`, `migrations`, `protocol`, `docs`, `deployments`。Goal/Proposal/Artifact 可先归入 group/resource，不为每个名词建模块。单仓库，Go 与 JS 锁定依赖版本。

## Runtime 合约
原生 Pi 直接嵌入官方 coding-agent SDK，不要求预装 Pi CLI。实际 npm 包名、版本、API 以阶段 0 验证为准。Go 与 Worker 采用双向 JSON-RPC over stdio（建议逐行 JSON framing），stdout 仅协议，stderr 日志；限制帧大小、请求超时、版本握手、关联 ID、事件序号、取消及进程退出处理。Worker 仅在授权上下文中执行；避免任意路径、环境变量继承。

建议接口语义：Capabilities、OpenSession、Run、Steer、Cancel、Restore、Close；Run 产生流式事件，包含 run_id、session_id、seq、type、payload。工具调用可由 Worker 回调 Go，服务端依据已绑定的执行身份鉴权，不能相信模型传入的 agent_id/group_id。事件包括文本增量、工具开始/结束、使用量、错误、最终结果。支持能力标记（工具注入、恢复、取消、steer、流式、usage 等）；不支持时显式报错或降级。Codex 通过 App Server 等实际支持接口，协作工具优先 MCP；验证后实现，不用屏幕抓取作为默认协议。

Session 唯一键建议 agent_id + conversation_id + generation；同 Session 单活 Run。切换 Runtime 生成新 generation，保留历史映射及摘要。每个 Run 按需启动/复用隔离 Worker，初期优先进程隔离，回收空闲 Worker；不要假设 SDK 支持安全的多会话复用。

## 持久化
SQLite 是业务状态权威来源。建议表：agents、groups、memberships、conversations、messages、sessions、runs、inbox_items、jobs、events、memory_records、memory_revisions、artifacts、goals、tasks、routines、approvals、usage_records、channel_bindings；按阶段增加。ID 使用 UUID/ULID，UTC 时间；外键、唯一约束、必要索引；事务短小，busy timeout，迁移版本化。大文件及 Runtime 原生会话在文件系统；保存路径、摘要、校验值与归属。禁止多个 Worker 覆盖共享记忆文件。

消息、投递和待执行 job 在同一事务写入；事件/outbox 用于可靠通知，至少一次投递 + 幂等消费，不承诺 exactly-once 外部副作用。事件按持久化游标补发，流式 token 可合并为快照，最终消息必须落盘。任务领取使用事务、租约、心跳和 fencing token；过期执行者不能更新业务状态，但外部副作用仍需核对。启动时扫描过期 Run，按恢复能力决定恢复、重试或待人工核对。

## API 建议
`/api/v1/agents`, `/groups`, `/groups/{id}/members`, `/conversations`, `/conversations/{id}/messages`, `/runs/{id}/cancel`, `/memory`, `/artifacts`, `/inbox`, `/approvals`, `/events`（WebSocket）。CRUD 与发送消息分离，发送返回持久化消息 ID；客户端提供幂等键。事件 envelope 包含 event_id、type、scope、occurred_at、payload、cursor。断线以游标补齐，过期游标全量同步；鉴权与资源范围检查覆盖订阅和下载。具体 OpenAPI 在实现阶段维护。

## 资源与部署
工作空间记录 node_id、路径、类型、授权范围；默认共享，写冲突时资源锁或独立 worktree/目录，合并显式执行。远程节点未来采用主动连接、节点认证、能力注册、租约及结果回传；第一版不实现远程协议。

数据根目录 `~/.groupbot/`：config.yaml、data/、agents/、groups/、skills/、runtimes/、workspaces/、attachments/、logs/。配置支持环境变量覆盖，凭证独立保护。CLI 建议 init、serve、status、doctor、backup、restore；systemd/Docker 支持重启，默认监听 loopback，远程访问由自建 HTTPS 反代/frp 等实现。备份用 SQLite backup API 或停机一致性快照，覆盖必要文件并验证恢复；外部工作目录明确是否纳入备份。提供健康检查、结构化日志、队列/运行统计。渠道映射与 Conversation 分离，外部消息去重、身份验证、回环抑制。

## 效率基础架构（2.0）
调度路径：持久化事件 → Go 规则过滤/合并 → Session 队列与认领 → 预算检查 → Context Engine → Runtime → 结构化结果与 usage → 按需学习。P0 增加 context_cursors、context_batches（或等价记录）、任务认领唯一约束及 usage 来源字段；P1 增加共享检查点和预算预留记录。Group State 从现有表投影，黑板是统一视图。Runtime 能力增加增量注入确认、上下文压缩、usage/cached usage、工具输出拦截等标记。具体协议与恢复见 CONTEXT.md；效率约束见 EFFICIENCY.md。
