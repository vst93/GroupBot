# ADR 0023：原生群聊 Run-scoped 协作查询与拒绝策略

- 状态：accepted for bounded local trusted development
- 日期：2026-12-02
- 关联：ADR 0021、0022；plan-v3/COLLABORATION.md、NATIVE_INTEGRATION.md、SECURITY.md

## 背景

native group 的逐事件路由、fencing 与 unknown 保留已有工程实现，但产品 Extension 尚无组织 API 权限。直接把 owner bearer token 放进 Pi 环境会让模型可调用的扩展继承全局所有者权限，不能接受。

## 决策

1. 每个被领取的 native Group Run 在服务端生成独立 256-bit 随机凭证，内存只保存其 SHA-256 摘要及 Run、Session、Agent、Group、execution fence 绑定。凭证通过该 Pi 子进程环境传给薄 Extension，不写数据库、Session、模型消息或日志；启动前剔除继承环境中的同名 GroupBot capability 键，再只为本次群聊 Run 注入值；执行函数返回即撤销，过期时间最多两小时。无 GroupBot owner token 暴露给 Pi。
2. 凭证只可访问 `POST /api/v1/native/collaboration`，不能作为标准 owner bearer 访问任何其他路由。每次请求由服务端检查凭证有效期、Run 仍 running、claim 仍 open 且 fence 匹配、Session/Agent/Group 完全匹配，以及执行 Agent 仍是组成员。
3. 当前只允许只读 `list_members`、`get_group_state`。操作 ID 使用 Pi tool-call ID；同一 `(run_id, operation_id)` 和相同操作返回持久化的相同 JSON，参数/操作不一致冲突。操作结果与脱敏审计记录在同一 SQLite 事务提交；不存原始提示词/工具正文。有效 scope 下的未授权操作会被拒绝并记录，不支持发送消息、唤醒/派发 Run、任务/记忆/权限变更、文件操作或审批。
4. Extension 仅在拥有 Group Run capability 的执行进程注册 `groupbot_collaborate`，提供两个只读枚举操作。其他所有 Pi 工具仍由 `tool_call` fence 拒绝。可信 Profile 的其他 Extension 与 Pi 进程同享本机 OS 权限；此凭证不是沙箱，也不抵御同账号恶意/被篡改扩展、宿主接管或本机进程读取环境变量。
5. 当前 audit 是 SQLite durable ledger，但还没有 owner 可读审计 UI、通用审批授权或组织写操作。真实模型/费用、OS 对抗隔离、可靠投递完整资格仍未证明。

## 验证

- Storage/API 测试覆盖成员读、幂等 replay、ID payload 冲突、未知写操作拒绝并记录、stale fence 和跨组拒绝、owner token 与 scoped token 路由隔离、撤销后拒绝。
- Pi 1.7.0 + loopback synthetic Provider 原生 Group 产品测试触发真实 Extension 工具调用，验证成员结果进入后续 Provider 请求；群聊/子话题总产品测试 race ×3 通过。
- 这是本机工程集成证据，不代表真实模型、恶意本机 Extension 隔离、exactly-once 或完整 `v3-p0-delivery` 验收。
