> **v2 历史 ADR**：保留实现来源与当时限制，不作为 v3 开发依据。SDK/Context Assembler/Codex ephemeral 等冲突设计由 [ADR 0014](0014-v3-native-ownership-and-parallel-probe.md) 取代；可复用业务部分须按 `plan-v3/` 重新验收。

# ADR 0013：Codex App Server P1 Runtime adapter

- 状态：已采纳（实验性最小 adapter；A13 尚未验收）
- 日期：2026-12-01

## 背景

GroupBot 的 Agent/Run 表已绑定 Runtime 与 model ID，Pi Worker 是可插拔 Runtime；P1 需要 Codex 作为独立小组成员。已确认本机 Codex CLI 0.172.0 的 App Server v2 能启动 ephemeral thread、返回 `:read-only` profile、接受动态工具描述与无网络 sandbox。尚无真实模型调用额度验证。

## 决策

- 新增 Runtime `codex`。Codex Model 配置没有 Provider endpoint/API key；鉴权使用运行服务进程的 Codex CLI 登录态。`codex_path` / `GROUPBOT_CODEX_PATH` 可选，未启用时不影响 mock/Pi。UI 只显示配置状态，不暴露凭证。
- 每个 Run 启动独立 Codex App Server 子进程、空 MCP 配置和 ephemeral thread；Go SQLite 历史是权威上下文，每次显式构造单个 turn。Codex 原生 thread 不作为持久 receipt，不声明 Codex session resume。
- thread 必须回报 active permission profile `:read-only`、`readOnly` sandbox、`networkAccess=false`，且 `runtimeWorkspaceRoots` 唯一指向独立临时目录；否则在 `turn/start` 前拒绝。该限制不是完整 OS 沙箱或宿主文件读取隔离证明，实际宿主仍应使用低权限专用服务账户。
- 所有动态工具由 Go 根据当前 Run 已授权名称注册，调用必须匹配 thread、turn、tool allowlist、调用大小和总数限制；handler 再执行既有 Go 授权/幂等事务。取消/进程退出若发生在 turn/start 请求发出后被标记 uncertain，不盲目重试。
- Provider usage/成本在 Codex 返回可信、适配前不伪造，保持 unknown/null。App Server CLI 升级需重新 capability probe。

## 后果与限制

本地 fake-server 测试证明 GroupBot 协议桥、动态工具回调、流式输出、policy fail-closed 与 uncertain cancellation 分支；真实 CLI probe 只启动 ephemeral thread、零模型 turn。Codex 实际登录、模型 turn、工具调用、活动中断、usage、持久恢复、隔离有效性、真实质量/费用与 Pi/Codex 独立成员协作仍待验收；A13 不得标完成。App Server API 为 experimental、版本敏感。见 `docs/evidence/p1-codex-runtime-local.json` 与 `p1-codex-protocol.json`。
