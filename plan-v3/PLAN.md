# 实施计划（按验收推进，无固定排期）
## Phase 0 技术验证与现有代码审计
按 MIGRATION 清点现状；用实际用户 Pi 配置验证 RPC、扩展加载、Session 恢复、steer/follow-up、完成事件、用量、审批、取消、并发配置安全。实现最小 Go RPC harness，测试进程崩溃与恢复；A/B 原生终端 vs 接入单 Pi，确认无额外模型层及历史重放。验证 SQLite FTS5 中文、事务队列及备份。输出版本矩阵和原始测试证据；失败先解决，不扩展 UI。
## P0 可用且可自治的 Pi 组织
1. 身份/组/成员/私聊/主群聊/子话题、原生 Session 映射、薄 Extension、流式 UI。
2. 持久化 Inbox/outbox、增量投递、去重、并发、取消、故障核对。
3. 四层长期记忆 + 原生 Session、权限、检索、个人助手和项目记忆。
4. Mission/Goal/Task、认领、依赖、Artifact、最小 Group Loop、Drive、Watchdog、预算和暂停。
5. 安全隔离、审批、审计、备份恢复；完成 72 小时三成员实测及基准。未通过不得宣称无人值守稳定。
## P1 扩展与强化
ACP Client + Codex ACP + MCP；同一组织核心接入验证；共享检查点、批量记忆治理、Human Inbox、反思、经验晋升、预算调度强化。Pi 与 Codex 混合组实测；失败则保留 Pi 优先，不强行模拟。
## P2 组织成长与生态
提案/Charter、受控协作策略改善、跨组能力发现和成果交换、飞书、更多 ACP 工具；根据实测需求决定 OMP/Claude Code。可选 embeddings、远程执行；不默认复杂化。
## 发布门槛
每阶段功能、安全、效率、恢复测试通过，记录未知能力；不因支持更多工具而降低 Session 连续性。
