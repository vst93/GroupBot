# 增量协作协议（替代 Context Engine）
原生 Agent 唯一模型上下文所有者。GroupBot 不拼装模型请求、不重写历史、不双重压缩、不合并跨 Agent 推理。群聊是公共通信记录，不是公共 Prompt。

## 投递
新 Session 仅提供稳定身份/职责/协作规则、当前场景及必要核心记忆；后续仅追加当前用户指令、相关未处理消息、重要决策/记忆变化及成果引用。不重复发送成员自己的原生回复（需来源可确认）。明确 @、任务依赖、审批优先；普通消息合并；用户指令不得被过滤。详细历史、记忆、成果通过工具按需检索。稳定前缀不插入动态时间/在线状态。不得宣称增量等于 API 只计增量。

## 可靠投递
事件 ID、conversation sequence、来源、因果链、目标 Session、revision、priority、权限范围；每 Session delivery 记录 pending/submitted/accepted/settled/unknown。事务创建事件与投递；发送前记录 attempt；收到协议 ACK 只表示对应语义，不等于模型已处理。可确认持久接收时推进游标；相关性跳过单独记录，不以最大序号掩盖遗漏。崩溃窗口内无法证明是否已处理则标 unknown，先核对原生会话/回执，避免盲目重放。无法核对时人工或受限恢复策略。不要承诺 exactly-once。

## 共享状态
Group State/Blackboard 是目标、任务、决策、问题、证据的业务投影，不是另一份模型历史。共享检查点仅用于新成员、会话丢失及组织恢复；按变化生成，不定时全量总结。结构化交接包含 objective、constraints、artifact_refs、open_questions；不复制完整工具日志。撤权后停止旧 Session 使用，必要时重建；无法撤回已发送模型信息。
