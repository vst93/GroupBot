# 架构决策 v3.0
已确认：Chat-first、Group-first、Server-first；持久独立 Bot 可作通用助手，多组成员；项目独立记忆；高效稳定低成本自迭代；Go + SQLite；完整原生 Pi RPC + Extension 首发，ACP + MCP 后续；每成员固定用户选择的原生工具；原生上下文唯一权威；组织状态独立持久化。

废弃：Pi SDK 内嵌/Node Worker、全功能 Runtime、平台 Prompt assembler、Group Brain 上下文合并、强制中央 Pi Brain、Brain + Hands 动态分流、纯 CLI+MCP 作为自治唯一接口。MCP 不是唤醒协议。不得因旧文档或代码恢复上述设计。

工程建议而非已验证事实：SQLite WAL/FTS5、HTTP+SSE/WS、热冷进程、72 小时测试、5% 单成员额外 Token 目标。实际 Pi/ACP 版本、用户扩展、缓存收益、OpenBot/DS Bot 对照结果均待验证。
