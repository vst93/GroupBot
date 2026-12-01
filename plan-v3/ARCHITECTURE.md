# 技术架构
Go 单体 + SQLite WAL + 文件系统；Linux 服务端长期在线，Web/PWA 通过 HTTP/SSE 或 WS 交互。无 Redis、Kafka、独立向量库或 Node SDK Worker。Pi 自身运行依赖由用户安装。

```text
Web/PWA / IM → API → Organization Core
                       ├─ Identity / Group / Conversation
                       ├─ Inbox / Scheduler / Drive / Health
                       ├─ Memory / Goal / Task / Artifact / Policy
                       ├─ Execution Port → Pi RPC | ACP (P1)
                       └─ Collaboration API ← Pi Extension | MCP (P1)
                            SQLite + Filesystem
```

## 权威边界
SQLite 持有身份、成员、消息、任务、目标、记忆、审批、执行状态、原生 Session 引用；原生 Agent 持有模型历史、工具调用、压缩、缓存、模型配置。平台仅保存展示所需事件和成果，不重放原生历史给模型。无第二套 Prompt assembler。

## 模块
internal/{identity,group,conversation,organization,scheduler,memory,collaboration,execution,workspace,policy,storage,api,mcp}；execution/pi、execution/acp；extensions/pi（薄 TS）；web。模块间使用 Go 接口及事务，不建微服务。初期单 owner，预留真实用户权限。

## 数据模型
agents、profiles、groups、memberships、conversations、messages、sessions、runs、jobs、inbox_events、deliveries、goals、tasks、claims、artifacts、memories、memory_revisions、approvals、audit、usage。唯一键 session(agent_id,conversation_id,profile_generation)，delivery(session_id,event_id)，任务活跃认领唯一；执行代次 fencing。SQLite 事务同时写业务状态与 outbox，消费幂等；大日志文件化，索引及哈希入库。迁移版本化，备份含 DB 和原生会话引用及可恢复文件，验证恢复。

## API
聊天、成员、记忆、任务、运行、审批、成果使用普通 HTTP；流式事件带序号，断线按游标恢复显示，不触发模型重跑。所有写操作验证身份和资源范围。调度使用持久化队列与有界并发；不以客户端连接存活为运行条件。
