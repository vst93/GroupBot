# 开发状态

更新时间：2026-11-30。当前阶段：**P0，进行中**。配置/鉴权、mock 与原生 Pi 私聊闭环已经可运行；下一切片推进小组协作。尚无 Web 界面，P0 整阶段未完成。

用户已明确“真实模型验证后补，先继续开发”。真实模型基线继续保留待验收，不阻塞不依赖凭证的实现。

## 本轮交付：原生 Pi 私聊

- TypeScript Pi Worker + Go 生产协议桥接，使用锁定的真实 Pi SDK 1.7.0；每 Run 独立进程，支持流式输出、取消、超时和失联后的保守中断状态。
- 私有 config.json 的 models 配置、专用 GROUPBOT_MODEL_* 凭证引用、非敏感模型列表 API、Agent 的 model_id 绑定；无宿主 Pi/Codex 凭证读取。
- 原生独立快照、持久 receipt、数据库 last_run_id 确认链；只恢复已提交且历史/配置吻合的快照，否则从 Go 授权上下文重建。相同批次重放不重复发起模型请求。
- endpoint 边界、禁止重定向/自动重试、每 Run 一次 HTTP 尝试、输出 Token 参数与 64 KiB 输出限制、Go 字节预算及发送前保守预算检查。
- 三种 API 原始 usage 观察与落盘：OpenAI Completions/Responses、Anthropic Messages；Token/缓存/网络次数缺失时保持 NULL，费用不冒充真实账单。
- 凭证在原生持久化前脱敏，流式分块保留潜在凭证后缀；不暴露 shell/文件工具，不隐式发现扩展、技能或配置。
- 002 事务迁移保留旧 Agent、会话、消息、Run 和 usage；新增模型绑定、提交链、receipt 及 usage 字段。

说明见 [API.md](API.md)，设计与限制见 [ADR 0003](adr/0003-native-pi-private-chat.md)。当前模型配置通过文件与环境变量维护，尚无模型设置 Web 页面或写入凭证的 HTTP 路由。

## 本轮验证

入口：`npm run verify:p0`。证据：`docs/evidence/p0-native-runtime.json`。

13 项检查全部通过，包括 TypeScript 编译、33 项 Node 测试、29 项 Go 主测试（另含 4 个协议子用例）及 race/vet、格式检查、依赖审计、SQLite 旧数据迁移、生产协议负例和真实二进制冒烟。覆盖持久批次幂等、上下文预算拒绝、凭证分块反射、隐式扩展拒绝、跨进程原生恢复、取消 HTTP、无重定向/重试、失联/超大帧/错误 Run 拒绝及不响应取消时强制退出。

二进制冒烟贯穿 API → Go → Node → Pi SDK → 本地 HTTP → SQLite：重启后恢复原生 Session，实际 SIGKILL 后 running Run 变为 interrupted、排队工作保持等待，用户取消确认后恢复执行并从授权上下文重建。该路径有 4 次本地 Provider 请求、0 次远程真实模型请求。

本地 Provider 的文本与 usage 为合成数据，只证明 SDK/协议及业务边界。不得据此宣称真实模型质量、价格、缓存收益或阶段 0 出口通过。正式结果和测试数量以本轮证据为准。

## 前序切片

- 首个 Go 服务切片：CLI init/serve、私有 token、SQLite WAL/FULL、迁移校验与单实例锁、单所有者/Origin 鉴权、Agent/私聊 API、幂等发送、SSE 游标补发、跨会话并发与 Session 串行、1000 待处理 Run 背压、取消排空、上下文预算及重启恢复。证据 `docs/evidence/p0-foundation.json`，提交 7c8a4c9 已 push。
- 阶段 0：Pi SDK 离线与本地 HTTP、Go↔Node、SQLite、Codex App Server 握手/schema、上下文微基准及有限额度真实模型入口。证据 `docs/evidence/phase-0-offline.json`、`docs/evidence/phase-0-context.json`。

## 待完成

1. P0 小组/子会话、选择性唤醒、Inbox、增量游标、五作用域记忆、权限及工作空间冲突控制、完整审计。
2. 成熟现代化响应式 Web/PWA、模型/Agent/小组管理、完整加载/空白/错误/断线交互、安装与备份恢复。
3. 原生快照/receipt 保留策略、工具执行权限及资源基准；当前每轮冷启动 Worker，未宣称满足全部性能/资源出口。
4. 真实模型基线仍需明确 Provider、模型、凭证与额度，按 [REAL-MODEL-TESTING.md](REAL-MODEL-TESTING.md) 后补。
5. P1–P4、72h 模拟负载、24h 空闲组、真实成本质量及全部 A/E 门槛继续按计划验收。当前字节准入不冒充精确模型 Token 预算。
6. 原生桌面/手机客户端不在本轮范围。

仓库 https://github.com/vst93/GroupBot ，origin/main，Apache-2.0。每个验收切片检查通过后 commit/push，实际提交与同步状态以 Git 记录为准。
