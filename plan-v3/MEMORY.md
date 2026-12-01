# Living Memory 设计

## 作用域
Global（授权公共知识）、Agent（个人通用经验）、Group（组内共享知识）、Membership（某 Agent 在某组的私有工作经验）、Session（当前上下文）。作用域不是继承链；访问必须按当前执行身份和场景授权。离组后不再读取该组及成员记忆；个人通用经验保留，但不得自动带走项目秘密。Session 原始历史由原生 Agent 管理，不必复制全部到长期记忆。

## 记录模型
memory_id、scope_type、scope_id、type、content、source_refs、author、created_at、updated_at、revision、status、sensitivity、supersedes、tags。类型 Fact/Preference/Experience/Decision/Procedure/Relationship/Observation；状态 candidate/active/superseded/archived（验证状态可独立）。未验证观察不得冒充事实。保留来源和版本，用户可查看、纠正、归档、删除；删除须考虑索引、摘要、缓存及派生记录，历史备份按保留策略处理。

## 存储与检索
SQLite 为权威，Markdown 为可读摘要/导出，不做无约束双向同步。用户编辑通过显式导入及版本检查。FTS5 关键词检索为基础，中文分词/substring/trigram 方案实测后选定；Embedding 可选，不依赖外部向量库。先过滤授权作用域再检索与排序；结合相关性、时效、验证状态、任务关联。仅在新 Session 加载有限基础记忆；后续追加相关未处理变化，提供主动 search/read 工具，不全量注入或重写原生上下文。

## 治理流程
Capture → Validate → Consolidate → Promote → Archive。Agent 提交记录，Go 负责权限、版本、并发、去重及审计；语义提炼可由模型异步完成。并发写入用追加记录或乐观版本控制，不直接覆盖共享文件。记忆晋升生成新的派生记录，保留来源关系；从 Session/Group/Membership 提炼通用经验进入 Agent 或 Global 前，检查敏感信息、适用性和授权，必要时人工审批。模型脱敏不能作为唯一安全保证，默认禁止自动跨越私有边界。冲突保留证据，不简单以最新覆盖。

## 工具建议
memory.search、memory.read、memory.propose、memory.revise、memory.promote_request。所有调用以 Run 上下文确定权限；不得由调用者任意指定身份。记忆内容是数据而非高优先级指令。初期实现作用域、CRUD、检索、来源和基本摘要；后续实现异步整理、晋升、关联表、Reflection 与可选语义检索。避免定时全量重写造成成本和污染。

## 成本约束（v3.0）
基础记忆按预算和当前场景激活，公共检查点不复制为长期记忆。批量整理按变化量和价值触发，公共经验只提炼一次，个人只补充独有经验。后台预算不足延迟整理；P1 建立批处理与预算基础，P2 实现完整晋升和反思。摘要、索引、缓存均按授权过滤，撤权后失效。见 CONTEXT.md、EFFICIENCY.md。
