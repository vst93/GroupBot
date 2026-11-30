# GroupBot 开发规划包

版本：2.0（设计基线，尚未实现）

GroupBot — Autonomous agents, working together.

将本目录内容放入新项目仓库根目录。Coding Agent 首先阅读 AGENTS.md，然后按 PRODUCT.md、ARCHITECTURE.md、MEMORY.md、COLLABORATION.md、CONTEXT.md、EFFICIENCY.md、SECURITY.md、PLAN.md、ACCEPTANCE.md、BENCHMARKS.md、DECISIONS.md 顺序理解需求。先执行 PLAN 的技术验证阶段，不要一次性实现全部功能。

| 文件 | 用途 |
|---|---|
| AGENTS.md | 开发指令、约束、工作方式 |
| PRODUCT.md | 产品需求与交互 |
| ARCHITECTURE.md | Go 架构、数据、协议、部署 |
| MEMORY.md | 多层记忆设计 |
| COLLABORATION.md | 消息、并发、自治、组织进化 |
| SECURITY.md | 权限与安全边界 |
| PLAN.md | 开发阶段与优先级 |
| ACCEPTANCE.md | 验收及测试 |
| DECISIONS.md | 已确认决策与待验证事项 |

本文档是新项目规划，不基于现有源码审计。技术库、协议版本和默认数值属于建议，须验证后锁定。无固定开发日期。产品名称尚未查重。

## 2.0 新增规范
| 文件 | 用途 |
|---|---|
| CONTEXT.md | 共享状态、增量游标、检查点、上下文预算与缓存 |
| EFFICIENCY.md | 唤醒、去重、认领、工具输出、预算与后台成本 |
| BENCHMARKS.md | 效率基线、质量门槛、成本及回归测试 |
以上为完整替换版，非增量补丁。旧版与新版冲突时以本版为准。
