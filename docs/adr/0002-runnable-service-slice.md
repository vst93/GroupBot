> **v2 历史 ADR**：保留实现来源与当时限制，不作为 v3 开发依据。SDK/Context Assembler/Codex ephemeral 等冲突设计由 [ADR 0014](0014-v3-native-ownership-and-parallel-probe.md) 取代；可复用业务部分须按 `plan-v3/` 重新验收。

# ADR 0002：P0 首个可运行服务切片

状态：已实现并通过本切片验证。P0 整体仍在开发。

## 交付顺序

用户明确要求：“真实模型验证后补，先继续开发”。因此阶段 0 的真实模型基线保留未完成，不再作为无凭证开发的前置阻塞。不会把 mock/本地 HTTP 证据用于宣称真实模型验收通过；无需再次为同一个配置缺失停止所有开发。

## 当前实现选择

- Go 标准库 net/http + ServeMux；当前路由和鉴权不需要额外 HTTP 框架。配置采用严格解析的 config.json，避免为基础配置增加 YAML 依赖；设计中的 config.yaml 是建议而非硬协议。
- SQLite WAL + synchronous=FULL，短事务、单连接访问；Runtime 执行不持有事务。迁移嵌入二进制，记录版本及内容校验值，重复启动不重跑已应用迁移，校验值变化明确失败。
- 数据库旁的 OS 文件锁限制同一数据目录只运行一个服务实例，防止第二个实例将正在执行的 Run 误标为重启中断。Linux 为当前实测平台；其他未支持锁的平台拒绝启动。
- 使用已在依赖树中的 github.com/google/uuid v1.6.0 生成实体 ID，提升为直接依赖，没有新增外部服务。
- 单所有者 bearer token，随机 256 位、0600 文件保存，不进入配置 JSON/HTTP 响应/日志；默认监听 loopback。所有业务 API 及事件流鉴权，含 Origin 的请求进行同源检查，不依赖客户端传入 owner_id。
- 初始数据表仅覆盖当前闭环：Agent、Conversation、Session、Message、Run、Event、ContextBatch、Usage。Run 的 queued 行兼作持久化工作队列，不提前建立未使用的任务/组织框架。

## 执行与可靠性

用户消息、待执行 Run 和发送/排队事件同一事务提交后才响应。Idempotency-Key 在会话内唯一：同键同内容返回原始消息/Run，同键不同内容返回 409。最多保留 1000 个未完成 Run，避免无限积压。

同一 Session 按用户消息 seq 处理，不能被系统时钟回退打乱；跨会话受全局执行槽位限制。数据库部分唯一索引约束每个 Session 一个 running Run。取消会先持久化状态再通知执行器；调度器仍保留旧执行器的 Session 占用，直到其实际退出，不能把 cancelled 状态误当作资源已释放。

执行产生的文本增量写入事件表。最终回复、usage、上下文批次确认、Session 游标和完成事件原子提交。迟到的执行器不能覆盖 cancelled 状态或追加最终回复。客户端断开不取消服务端执行，之后可按游标补齐已持久化事件。

重启及优雅退出把仍为 running 的 Run 标记 interrupted/recovery_required，不自动重放；该 Session 后续排队任务等待用户取消该中断 Run 后再继续。queued Run 保持可执行。本切片不实现重试/人工核对的完整 UI，且取消不保证撤销外部副作用。

## 上下文与 usage

Run 领取时固定历史上界，同时排除比当前触发消息更晚的排队用户消息。先前 Run 刚生成的 assistant 回复即使 seq 晚于当前用户消息，也应进入当前上下文。装配器保留身份/指令和当前消息，按精确 JSON 字节预算加载最近历史；必要上下文放不下则失败，不启动 Runtime。

当前 mock Runtime 无原生持久会话，每轮由权威消息重建有界上下文。context_batches 记录装配大小、覆盖上界、generation 和确认状态；Session 游标代表已完成的用户触发消息。不得将其解释为已经完成真实 Pi 的增量注入确认协议。当前字节预算也不冒充模型 Token 预算。

mock 仅回显带 Mock 标识的文本，不调用模型或文件工具。usage 明确 source=mock，Token/费用为 NULL；未产出完成记录的 Run 暂无 usage 行，不应被客户端视为零成本。

## 实时传输

当前选择 HTTP 命令 + SSE 事件流，满足单向增量推送与持久化游标补发，避免新增 WebSocket 依赖。浏览器端应使用携带 Authorization 的 fetch 读取流；原生 EventSource 无法直接附加 bearer header。事件契约独立于传输，未来有实际双向需求时可增加 WebSocket，不改变产品的群聊语义。

## 本切片验证与边界

`npm run verify:p0` 覆盖格式、静态检查、20 项 Go 测试（包含阶段 0 的 6 项）、race、真实二进制构建和 HTTP/SSE/重启冒烟。测试覆盖权限与身份负例、并发幂等、排队上下文、取消迟到结果、取消排空期间不双活、跨 Session 继续执行、预算拒绝、迁移/数据目录锁及重启恢复。

尚无 Web 界面、真实 Pi Worker 接入、模型管理、群聊、五作用域记忆、完整审计、备份恢复或部署包。Agent/Conversation 列表当前至多返回 500 项，消息/事件具备游标分页。不得把本切片完成等同于 A01–A21/E01–E13 全部通过。
