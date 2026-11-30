# 开发状态

更新时间：2026-11-30。当前阶段：**P0 小组协作，进行中**。基础私聊、小组/Inbox、团队工具/交接、精确 Task/工作空间锁以及五作用域记忆切片已完成；Artifact/备份恢复与 Web 界面仍待交付，P0 整阶段尚未完成。

用户已明确“真实模型验证后补，先继续开发”。真实模型基线保留待验收，不阻塞无凭证开发。

## 本轮交付

- SQLite 权威的 global、agent、group、membership、session 五作用域记忆；作用域不是继承链，Agent 自提的 agent 记忆额外绑定来源组/私聊，防止项目秘密自动携带。
- owner 完整 CRUD、精确作用域分页、revision 乐观并发、live 内容去重、来源/派生关系、删除保护、哈希审计及完整 Markdown 导出。
- Agent `memory_search/read/propose/revise` 工具。身份及 scope ID 由 running Run 绑定；Agent 只能提交带授权来源的 candidate，不能创建 global/restricted 或自行激活。
- 先授权后 FTS5 trigram/短字符串检索；restricted 隐藏，sensitive 仅按需读取，active + normal 才进入基础上下文。中文查询、跨组/私聊隔离、他人 candidate 隔离和离组撤权均有负例。
- 上下文以明确标记为不可信数据的 JSON 注入，保留 ID/revision/scope/kind/source；最多 32 个候选并服从统一精确字节预算，实际注入版本固定在 context batch。
- Prepare 前再次核验权限/状态/revision。运行中已经发送的记忆不能伪装成即时撤回；结束 Run 后归档会改变 Pi system lineage，下一 Run 重建且不恢复旧快照内容。
- Markdown 导出一次只覆盖一个精确作用域，正文作为引用块；不作为可直接回写的第二权威源。

API 见 [API.md](API.md)，设计与限制见 [ADR 0007](adr/0007-scoped-memory-and-context-revocation.md)。当前仍无 Web 页面。

## 本轮验证

入口：`npm run verify:p0`。证据：`docs/evidence/p0-memory.json`。

13 项检查全部通过：58 项 Go 测试、37 项 Node 测试、race/vet、TypeScript、格式、依赖审计、迁移和真实二进制冒烟。记忆专项覆盖五作用域组合、中文检索、并发 revision 单胜者、live 去重、来源与派生删除保护、restricted/sensitive、他人 candidate、跨组/私聊/Session 隔离、上下文预算、Prepare 竞态、离组撤权、审计和 Markdown 导出。环境与逐项输出保存在证据 JSON。

真实二进制通过 Go → Node → Pi SDK → 本地 HTTP Provider，先确认 active 小组记忆出现在 Provider system context，再归档并确认下一 Run 放弃旧快照重建，旧 canary 不再出现。完整冒烟共 17 次本地 Provider 请求，0 次远程真实模型请求；当前无失败检查。

本地 Provider 文本与 usage 为合成数据，只证明协议、授权、持久化、上下文和恢复边界，不证明真实模型会正确选择记忆、提出高质量经验，也不证明真实费用或缓存收益。

## 已完成切片

- `174de55` 已 push：精确 Task 认领、独立 lane、工作空间授权、跨组物理锁与崩溃保守原子写。证据 `docs/evidence/p0-work-claims.json`。
- `c21f811` 已 push：Go 授权团队工具、主动交接、工具审计和多轮 Pi usage。证据 `docs/evidence/p0-team-tools.json`。
- `ec99cc9` 已 push：小组/成员、选择性 @、子会话、Inbox、并发和上下文增量。证据 `docs/evidence/p0-groups.json`。
- `852e3d8` 已 push：原生 Pi 私聊、模型配置、持久 receipt、会话恢复和原始 usage。证据 `docs/evidence/p0-native-runtime.json`。
- `7c8a4c9` 已 push：Go CLI/鉴权、SQLite、Agent/私聊、mock 流式、幂等、预算与恢复。证据 `docs/evidence/p0-foundation.json`。
- 阶段 0 技术准备证据：`docs/evidence/phase-0-offline.json`、`docs/evidence/phase-0-context.json`。

本轮 commit/push 状态在提交完成后以 Git 记录更新。

## 下一切片与待完成

1. 继续 P0 协作：补 Artifact/实际验证证据、独立评审边界及备份恢复。
2. Task 当前不是 P1 完整调度：没有 Goal、依赖、租约、Watchdog、优先级、后台自治或外部进程锁；完成 note 也不是独立验证。
3. 成熟现代化响应式 Web/PWA、模型/Agent/小组/Task/记忆管理、加载/空白/错误/断线交互、安装与部署。
4. 原生快照保留策略及资源基准；当前每轮冷启动 Worker，字节准入不冒充精确 Token 预算。
5. 真实模型基线仍需明确 Provider、模型、凭证与额度，按 [REAL-MODEL-TESTING.md](REAL-MODEL-TESTING.md) 后补。
6. P1–P4、72h 模拟负载、24h 空闲组、真实成本质量及全部 A/E 门槛继续按计划验收；原生桌面/手机客户端不在范围。

仓库 https://github.com/vst93/GroupBot ，origin/main，Apache-2.0。每个验收切片检查通过后 commit/push，提交和同步状态以 Git 记录为准。
