# Context Engine：共享认知与上下文协议

## 原则与边界
共享认知、独立思考、按需唤醒、增量通信。公共信息只维护一份权威记录；各 Agent 保留独立 Session、私有工具历史与推理，不共享隐藏推理或模型 KV cache。Context Engine 是 Go 内部模块，不是独立服务；Memory 管长期知识，Context 管本轮需要的信息。P0 实现基本协议，P1 共享检查点，P2 可选语义筛选。

## 公共状态与黑板
- Conversation 是有序持久化消息流，每个会话独立递增 seq；Group 共享目标、任务、决策、成员状态、阻塞项和成果索引。
- Group State 从权威业务表及事件投影，事务内更新或可重建；不让模型反复总结可计算状态。P0 提供 get_group_state；P1 扩展为 Shared Blackboard 视图（事实、决策、开放问题、认领、证据、依赖），不另建重复事实库。
- 每条事实记录来源、版本、状态和权限；模型提出的观察与已验证事实区分。子会话共享组状态，不自动读取其他子会话全部历史。

## 上下文装配
1. 解析可信 Run 身份、当前权限、任务和 Session generation；安全规则始终有效。
2. 装载稳定身份、工具目录、必要小组规则；按相关性加载当前任务、状态、近期事件及授权记忆。
3. 对已有 Session 只追加尚未注入的必要变化；对新 Session 使用最近公共检查点（若存在）+ 近期事件 + 当前状态；P0 无检查点时使用有限近期窗口及历史查询工具。
4. 使用明确预算为系统规则、当前指令、工具定义、公共历史、个人记忆、输出和工具循环预留空间。预算不足优先减少低相关历史，不静默删除必要指令；必要时压缩、分段或明确暂停。
5. 提供 search_messages、get_group_state、get_task_context、get_artifact、memory.search、load_skill 等按需接口；返回分页、版本和来源，限制工具输出。

## 游标与恢复
每个 agent_id + conversation_id + generation 记录 committed_seq、state_version、checkpoint_id、runtime_session_ref。区分 Inbox 已投递、已处理和已注入上下文的游标，不能互相替代。一次 Run 固定事件上界，后续消息排队或通过已验证 steer 接口追加。游标仅在 Runtime 持久化确认后提交；记录注入批次 ID 与消息 ID，重试时幂等；若 Runtime 不支持确认，重启时重建有界上下文而非盲目推进。筛掉的普通消息仍可查询；重要未处理事件不能因游标推进丢失。压缩或切换 Runtime 后重新核对 generation 与检查点，禁止把旧游标当作新会话已知事实。

## 共享检查点（P1）
按 conversation/scope、覆盖 seq 范围、源版本及摘要策略生成唯一检查点，使用 single-flight 或事务认领避免并发重复总结。包含已确认决策、待解决问题、目标、成果引用及原始消息来源。仅总结授权公共内容，不混入成员私聊、私有工具日志。原文保留；摘要不作为事实权威，发现冲突回查来源。检查点按预算、变化量触发，不每轮生成；更新采用不可变版本，过时或撤权后失效。摘要成本计入后台预算。

## 缓存与增量的真实边界
稳定前缀优先：系统规则、身份、工具定义、组规则、阶段检查点、追加式历史、动态事件、当前任务。确定性序列化、稳定工具顺序；避免在前缀插入当前时间或随机排序。权限变更优先于缓存命中。不同 Agent 身份不同，不承诺跨 Agent 缓存共享；API 可能每轮重传完整历史，增量注入只保证应用层不重复拼接。Provider 缓存命中、计费、Runtime 压缩行为必须实测。不能控制 Prompt 的外部 Runtime 仅提供其支持的注入方式并公开限制。

## 结构化交接
协作事件 envelope 包含 event_id、causation_id、scope、from、to、type、task_id、artifact_refs、context_ref、version。review_requested 等事件可直接更新任务并唤醒目标成员；聊天展示简短自然语言，禁止同时把完整事件和重复转述都塞进上下文。引用解析必须重新授权，不能把引用视为免费 Token 或自动访问许可。任务完成依据仍是实际证据。

## 最小实现
internal/contextengine：assembler、cursor、budget、state、checkpoint（P1）。可先用普通 Go 函数及 SQLite 表，不建立独立框架。记录装配来源、估算 Token、游标变化、丢弃原因和 Runtime 能力；禁止记录秘密及隐藏推理。验收见 ACCEPTANCE、BENCHMARKS。
