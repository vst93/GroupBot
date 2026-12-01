# 原生 Agent 接入规范
## P0 Pi
启动用户已安装的完整 Pi，使用原生 RPC（stdin/stdout JSONL）及按进程加载的 GroupBot Extension；不修改 Pi 源码、全局配置或安装目录。继承用户选定账号、环境、工作目录、模型、登录态、Skills、Packages、Extensions、AGENTS.md；不保证 TUI 专属扩展可用。以实际版本 help 和官方文档验证参数；候选命令 `pi --mode rpc -e /path/groupbot.ts --session /path/session.jsonl`，不可未经验证硬编码。

Pi Extension 只注册协作工具、身份绑定、必要生命周期回执；不重写 system prompt、不接管 compaction。通过本地鉴权 API 与 Go 通信；协议 stdout 不混入日志。进程启动绑定短期 scoped credential，禁止模型伪造身份。用户日常 Pi 不受影响。

## 极小执行端口
Open(spec, existingRef) -> sessionRef；Deliver(sessionRef, eventBatch) -> runRef；Observe(runRef) -> events；Cancel(runRef)；Close(sessionRef)；Capabilities()。可选 steer/follow-up/usage/approval。仅转换必要事件 started/progress/output/approval/settled/failed/cancelled/usage；原生事件保留诊断引用。RPC prompt ACK 不等于执行完成；验证 agent_end、agent_settled（若版本提供）、自动重试/压缩的实际语义。运行中普通消息排队，紧急消息按能力 steer；不支持则等待或安全取消，不模拟。

## Session / Process
每 Agent × Conversation × Profile generation 独立原生 Session；同 Session 单写者，跨组并行；任务切换不新建会话。Warm 进程按资源预算保留，空闲回收后恢复原引用；不保证缓存跨进程永久有效。进程组取消、退出核对、stderr 独立、超时及进度检测。Session 不可恢复时标记 degraded，用户或策略批准后用最小组织检查点重建；不静默丢历史。更换工具保留身份/记忆，不承诺原生历史迁移。

## P1 ACP + MCP
优先官方原生 ACP，其次成熟 bridge；若不能满足连续性/取消/权限则评估专用 RPC，普通 CLI 仅手动受限。ACP 基于 JSON-RPC；初始化能力协商、session new/load/resume（按版本）、prompt/update/cancel、权限请求；历史回放只用于 UI。验证 bridge 是否实际启动完整原生 Agent、是否继承配置、是否支持稳定会话引用。MCP 只提供统一协作工具，不负责唤醒进程。Pi 保持直接 RPC，不强制 ACP。

能力分级：Basic（手动交互）；Autonomous（可靠恢复、投递、终止、审批、故障语义）；Deep Native（额外生命周期/steer/usage）。未达到 Autonomous 不允许无人值守。未知 usage 标未知。新增 ACP 工具应主要是 profile 配置与兼容测试；不修改组织/记忆核心。先 Codex，后 OMP/Claude Code 等按实测决定。

参考（实施时核对当前版本）：https://github.com/earendil-works/pi/blob/main/packages/coding-agent/docs/rpc.md ；https://github.com/earendil-works/pi/blob/main/packages/coding-agent/docs/extensions.md ；https://agentclientprotocol.com/ 。本计划未实测这些接口。
