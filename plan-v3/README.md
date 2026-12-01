# GroupBot v3.0 — 正式候选开发基线
2026-12-01 · 完整替换 v2.0。目标：高效、稳定、低成本、长期自迭代的通用 Agent 组织，而非 Coding Agent 管理器。

先读 AGENTS、DECISIONS、MIGRATION，再读 PRODUCT、ARCHITECTURE、NATIVE_INTEGRATION、CONTEXT、MEMORY、COLLABORATION、SECURITY、EFFICIENCY、PLAN、ACCEPTANCE、BENCHMARKS。所有文件均为本版规范；不与旧版混用。未验证的接口是技术验证项，不是已实现承诺。

核心：Go + SQLite；完整用户原生 Pi CLI（RPC + 薄 Extension）；后续 ACP + MCP；原生 Session 唯一模型上下文权威；GroupBot 唯一组织状态权威。无强制中央模型、无 Brain/Hands 分流、无 SDK 内嵌。
