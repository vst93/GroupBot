> **v2 历史 ADR**：保留实现来源与当时限制，不作为 v3 开发依据。SDK/Context Assembler/Codex ephemeral 等冲突设计由 [ADR 0014](0014-v3-native-ownership-and-parallel-probe.md) 取代；可复用业务部分须按 `plan-v3/` 重新验收。

# ADR 0012：Codex App Server 能力探测边界

- 状态：已采纳（P1 集成前置验证；不是 Runtime 接入）
- 日期：2026-12-01

## 背景

P1 要求 Codex 作为独立 Agent 成员接入，但阶段 0 的 App Server 探测仅完成握手、schema 观察与不存在线程的取消错误验证。不能从 schema 字段推断实际工具调用、沙箱或恢复已经工作。

## 决策

- 将 `scripts/probe-codex.mjs` 扩展为查询 permission profiles、确认 `:read-only` 已允许，实际启动一个 ephemeral thread 并声明单个无副作用动态工具，同时限定 `runtimeWorkspaceRoots` 为临时目录、设置 `approvalPolicy: never` 与空 MCP servers；脚本不发送 `turn/start`。注意此 App Server 版本禁止将 `permissions` 与 `sandbox` 同时传入，故使用 permission profile 单独选择沙箱。
- 探测从 App Server thread/start 回复断言 active profile 为 `:read-only`、`readOnly` 与 `networkAccess: false`，且 root 仅指向临时目录。Codex CLI 版本、实测设置及限制落盘在 `docs/evidence/p1-codex-protocol.json`。
- 探测临时使用专用 `CODEX_HOME`，结束时删除，避免读取或修改用户 Codex 会话。此机制仅验证当前已安装 CLI 的协议行为。
- 独立 Runtime 实现仍须按 Agent/Session 身份隔离线程、通过 Go 服务端授权工具回调、限制模型/执行能力，并实测 active turn cancellation、resume、usage、失败恢复及真实 Pi/Codex 协作；未完成这些前不得宣称 A13 通过。

## 后果与限制

该探测证明当前 Codex App Server 接受 ephemeral thread、动态工具描述及返回的只读/无网络策略元数据，不证明模型实际调用动态工具，也不证明对本机文件或进程的完整 OS 隔离。它不产生模型请求、费用或质量证据。App Server 为 experimental、版本需锁定并重新探测。真实模型实测待授权凭证/额度，开发可继续。
