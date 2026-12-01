> **v2 历史 ADR**：保留实现来源与当时限制，不作为 v3 开发依据。SDK/Context Assembler/Codex ephemeral 等冲突设计由 [ADR 0014](0014-v3-native-ownership-and-parallel-probe.md) 取代；可复用业务部分须按 `plan-v3/` 重新验收。

# ADR 0007：五作用域记忆、来源治理与上下文撤权

状态：已实现并通过本切片检查。该实现完成 P0 的结构化记忆边界，不包含 P2 Reflection/晋升治理、P4 Embedding/关联图，也不以本地 Provider 证明真实模型记忆质量。

## 权威数据与五个作用域

SQLite 是唯一权威源，Markdown 只是 owner 可读导出。记忆具有 kind、正文、来源、作者、时间、revision、状态、敏感级别、supersedes、标签及内容哈希。五个作用域不是继承链：

- `global`：当前单 owner 的所有 Agent 可见，只能由 owner 创建。
- `agent`：绑定一个 Agent。owner 创建且没有来源边界的记录可跨该 Agent 的场景使用；Agent 自己提出的记录额外绑定来源 Group 或私聊 Conversation，不能自动携带项目秘密。
- `group`：仅当前 Group 的成员 Run 可见。
- `membership`：同时绑定 Group 与 Agent；离组后不可见。
- `session`：仅绑定的 Agent × Conversation Session 可见。

Agent 只能通过 Go 工具创建 `candidate`，且必须引用当前 Run 授权范围内的 message、task 或 memory。owner 通过带 expected_revision 的 API 审核并改为 `active`。Agent 不能创建 global、restricted 或无来源记录，也不能指定 owner、Agent、Group、Session 或来源边界 ID。完全相同作用域、来源边界和正文的 active/candidate 记录由数据库唯一约束去重。

## 并发、审计与派生关系

所有 owner 更新和 Agent 修订使用乐观 revision；过期 revision 返回冲突，不覆盖并发结果。正文、状态、敏感级别、来源和标签更新在同一事务中提交。memory_audit 只保存 actor、动作、前后 revision、内容哈希和时间，不复制敏感正文；删除后审计仍保留。

来源另存为规范化 `memory_sources`，支持 message/task/memory。引用或 supersedes 关系存在时，源记忆不能硬删除；应先处理派生记录或归档。Markdown 导出逐条使用引用块，避免正文中的标题或 HTML 成为导出文档结构；导出按一个精确作用域授权，不混入其他组或 Session。

## 检索与注入

Go 先用当前 Run 绑定的 Agent、Group、Conversation、Session 构造作用域谓词，再执行 FTS5 trigram 或短字符串检索。搜索最多返回 8 条、256 code point 预览；`memory_read` 再按当前权限读取原文。restricted 对 Agent 等同不存在；sensitive 可主动搜索读取但不自动注入；只有 active + normal 进入基础上下文。Agent 只能看到自己提出的 candidate。

每个 Run 最多候选 32 条，按 session、membership、group、agent、global 排序，并继续服从统一的精确 JSON 字节预算。记忆以带 ID、revision、scope、kind、sources 的 JSON 放入 system prompt，并明确标为不可信数据，不作为指令或授权。放不下的记录逐条省略，不挤掉身份、必要指令和触发消息。context_batches 记录省略数，context_batch_memories 固定实际注入的 ID/revision；Prepare 阶段再次检查权限、状态和 revision，防止查询与启动之间的竞态。

## 撤权与原生恢复

每次搜索、读取、提出和修订都重新验证 running Run 与当前成员关系。撤员仍会等待活跃 Worker 退出，之后旧 Run 的工具调用被拒绝。已进入运行中模型上下文的 active/normal 记忆不能在该 Run 尚未结束时直接归档、改为 sensitive/restricted 或删除；owner 需先结束/取消 Run，避免 UI 声称已经撤回但模型仍持有已发送数据。

原生 Pi 的 lineage 哈希包含完整 system prompt，因此记忆新增、正文变化、归档或撤权都会使后续 Run 放弃旧快照增量路径并有界重建。真实二进制冒烟验证 active canary 进入 Provider 请求，归档后下一次请求重建且不含 canary。历史 Run 的 context_batch_memories 只保留 ID/revision 证据，不通过外键阻止合规硬删除。

## API、工具与限制

owner API 提供作用域列表、创建、读取、revision 更新、If-Match 删除、审计分页和 Markdown 导出。Pi 在私聊和群聊均增加 `memory_search`、`memory_read`、`memory_propose`、`memory_revise`；私聊共 6 项工具，群聊共 12 项，仍要求 `max_requests_per_run >= 2` 并共享每 Run 16 次调用上限。

当前检索是授权后的 SQLite FTS/子串检索，没有 Embedding、语义排序、关联图或自动摘要。没有自动跨边界晋升；owner 若要形成可携带经验，必须显式创建新的无来源边界 agent/global 记录并承担审核责任。Markdown 不能直接编辑回写；后续导入必须另做显式版本检查。真实模型是否会正确提出、检索和使用记忆仍待有限额度验证。
