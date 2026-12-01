# ADR 0024：原生 Session 的有界记忆引导、按需读取与撤权

- 状态：accepted for bounded local trusted development
- 日期：2026-12-02
- 关联：ADR 0018、0021、0023；plan-v3/MEMORY.md、CONTEXT.md、SECURITY.md、NATIVE_INTEGRATION.md

## 背景

Go/SQLite 已提供五作用域记忆、owner CRUD、FTS 与旧执行路径的授权检索。原生 Pi Session 独占历史；把完整历史或每轮记忆快照交回 Go 组装会破坏原生所有权，也可能在成员撤权/记忆归档后继续使用旧上下文。Pi 原生 Extension 需要按当前 Run 身份查询新增的相关记忆，但不可获 owner bearer 或跨作用域权限。

## 决策

1. 新原生 Session 的首个 Run 可从 SQLite 选择最多 8 条 active、normal-sensitivity 记忆，合计内容不超过 8 KiB。权限过滤先于排序/限量；Global、Agent、Group、Membership、Session 按当前 conversation/agent/group/session 分别核验，不构成隐式继承链。记录作为明确标注的 untrusted JSON 数据附加到首次用户输入，不装配旧消息或原生历史。Session 已有 Pi native ID 后不重复注入。
2. 薄 Extension 通过一次性 Run/Session/Agent/execution-fence capability 调用只读 `memory_search` / `memory_read`。SQLite 在检索前实施相同 scope 授权并排除 restricted 记录；敏感数据仍只能由明确的按需读工具取得。能力到期或 execution 返回后撤销；Owner bearer 不进入 Pi。此 capability 不是 OS sandbox。
3. `native_memory_tool_audit` 仅记录 Run/Session/Agent、操作 ID、操作类型、请求摘要、结果摘要、结果与时间，不保存 query、内容或结果正文。操作 ID 在一个 Run 内只能使用一次；重用冲突，不提供内容缓存重放。SQLite 是记忆与审计权威。
4. `native_session_memories` 记录哪些记忆 revision 曾被该原生 Session 暴露（bootstrap 或 search/read），不保存内容并允许 memory 删除后保留关联。当记忆被修订、归档、敏感度改变或删除时：若关联 Session busy/quarantined，事务拒绝变更；否则事务退役这些 Session。Pi 文件/历史不被修改或声称擦除；后续必须建立新的 Session generation 才能继续，不能自动恢复旧引用。Membership 离组复用已有 Session retirement fence。
5. Native memory tools 只读。记忆创建、修订、促进或跨作用域分享不由模型 capability 授权，仍由 owner API/后续治理流程处理。真实模型记忆效果与成本后置验证。

## 验证

- SQLite race 测试：五作用域隔离、受限记录排除、new Session 有界引导、已有 Session 不重放引导、authorized search/read、外域 not-found、operation-ID 冲突、run audit、活跃 Run 阻止撤权、结束后归档使 Session retired 且旧引用不能继续提交。
- Pi 1.7.0 + synthetic Provider 的群聊产品测试实际触发 Extension `memory_search`，验证合格 Group memory 进入 Provider 下一轮且 foreign/restricted canary 不出现；连续三次 race 通过。
- Web DOM/API 测试验证 owner 创建与归档路径；Go 完整 race、vet、build、Web 类型/构建、Extension 类型及格式验证记录在 `docs/evidence/v3-p0-memory-scoped-native.json`。
- 不代表真实模型质量/费用、完整 A08–A12 正式验收、视觉人工/WCAG 验收、OS sandbox 或 P0 整体通过。
