# 开发状态

更新时间：2026-11-30。当前阶段：**P0 小组协作，进行中**。基础私聊、小组路由/Inbox 和 Go 授权团队工具切片已完成；任务认领、记忆/资源权限及 Web 界面仍在后续切片，P0 整阶段尚未完成。

用户已明确“真实模型验证后补，先继续开发”。真实模型基线保留待验收，不阻塞无凭证开发。

## 本轮交付

- Pi Worker 协议 v2 支持双向 Go 工具回调。私聊可按需搜索/分段读取当前会话；群聊可查询权威 Group State 并向同组活跃成员主动交接。
- 身份、Group、Conversation 和消息快照由 running Run 服务端绑定；模型不能指定 owner/发送者/作用域。每次调用重验归档、成员及取消状态。
- `send_message` 在 SQLite 单事务中持久化作者消息、所有成员 Inbox、目标 Session/Run、结构化因果事件和审计。父 Run 后续失败/取消不撤销已提交目标工作。
- call ID + 参数摘要重放去重，业务 key 对相同交接意图去重；同一根因最多 8 次、深度 3、同方向成员边一次，禁止自唤醒。事务故障不会留下部分消息或孤立 Run。
- 搜索只读当前 Conversation 和本轮上界，返回有限预览及来源；原文按 Unicode code point 分页。单次参数/结果约 16 KiB、每 Run 最多 16 次工具调用。
- 工具允许、拒绝、冲突及重放均写哈希审计和 `tool.completed` 事件；所有者可通过 `GET /api/v1/runs/{id}/tools` 分页读取，不保存原始参数。
- 模型配置新增 `max_requests_per_run`（默认 1，范围 1–8）。默认保持单请求且无工具；显式增加后可运行工具循环。多请求 usage 仅在每轮都有相应 Provider 数字时聚合，否则保持未知。
- Worker 递归脱敏 Provider 工具参数和 Go 工具结果，工具 transcript 随原生 Session 持久化；receipt 重放和已确认快照恢复不重复工具或 HTTP 调用。shell、文件、宿主扩展和技能仍禁用。

使用说明见 [API.md](API.md)，决策和限制见 [ADR 0005](adr/0005-scoped-team-tools-and-handoff.md)。当前仍提供 API，尚无 Web 页面。

## 本轮验证

入口：`npm run verify:p0`。证据：`docs/evidence/p0-team-tools.json`。

13 项检查全部通过：44 项 Go 主测试（另含协议子用例）、37 项 Node 测试、race/vet、TypeScript 编译、格式、依赖审计和真实二进制冒烟。存储覆盖身份/作用域伪造、未来/私聊消息拒绝、Unicode 原文分页、16 并发幂等、循环硬限制、非成员/自唤醒拒绝、事务故障注入、父取消和重启恢复；Go 桥拒绝未授权 callback。

OpenAI Completions、OpenAI Responses、Anthropic Messages 三种 Pi SDK 传输均实际运行两轮工具循环，检查 usage 聚合、递归脱敏、原生工具 transcript 和确认恢复。真实二进制通过 Go → Node → Pi SDK → 本地 HTTP Provider 创建一次审计交接并唤醒目标 mock Agent，同时复核 SIGKILL 和 Session 隔离。共 9 次本地 Provider 请求，0 次远程真实模型请求；当前无失败检查。

本地 Provider 的文本、工具选择与 usage 为合成数据，只证明接口、事务和安全边界，不证明真实模型能正确选择工具、真实质量、费用或缓存收益。

## 已完成切片

- `ec99cc9` 已 push：小组/成员、选择性 @、子会话、Inbox、并发和上下文增量。证据 `docs/evidence/p0-groups.json`。
- `852e3d8` 已 push：原生 Pi 私聊、模型配置、持久 receipt、会话恢复、取消、网络/输出预算和原始 usage。证据 `docs/evidence/p0-native-runtime.json`。
- `7c8a4c9` 已 push：Go CLI/鉴权、SQLite、Agent/私聊、mock 流式、幂等、预算与恢复。证据 `docs/evidence/p0-foundation.json`。
- 阶段 0 技术准备：Pi SDK、Go↔Node、SQLite、Codex 握手/schema、上下文微基准及有限额度真实模型入口。证据 `docs/evidence/phase-0-offline.json`、`docs/evidence/phase-0-context.json`。

本轮 commit/push 状态在提交完成后以 Git 记录更新。

## 下一切片与待完成

1. 继续 P0 协作：Task/Artifact 最小模型、精确事务认领、目标/版本指纹和独立评审边界；随后完成五作用域记忆、资源授权/写锁和更完整审计。
2. 成熟现代化响应式 Web/PWA、模型/Agent/小组管理、加载/空白/错误/断线交互、安装与备份恢复。
3. 原生快照/receipt 保留策略及资源基准；当前每轮冷启动 Worker，未宣称全部效率门槛通过。当前字节准入不冒充精确模型 Token 预算。
4. 真实模型基线仍需明确 Provider、模型、凭证与额度，按 [REAL-MODEL-TESTING.md](REAL-MODEL-TESTING.md) 后补。
5. P1–P4、72h 模拟负载、24h 空闲组、真实成本质量及全部 A/E 门槛继续按计划验收。
6. 原生桌面/手机客户端不在本轮范围。

仓库 https://github.com/vst93/GroupBot ，origin/main，Apache-2.0。每个验收切片检查通过后 commit/push，提交和同步状态以 Git 记录为准。
