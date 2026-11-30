# 开发状态

更新时间：2026-11-30。当前阶段：**P0 基础开发，进行中**。首个 Go 服务/mock 私聊切片已经可以运行；Pi Worker 接入和 Web 界面尚未交付。

用户最新指示：“真实模型验证后补，先继续开发”。真实模型基线保留待补验收，不再阻塞不依赖凭证的实现。阶段 0 和 P0 均未宣称整阶段完成。

## 当前产品切片

- Go CLI：init/serve、严格 JSON 配置、环境覆盖、随机 256 位 owner token、私有文件权限、默认 loopback 监听和优雅退出。
- SQLite WAL/FULL、嵌入迁移及校验值、数据目录单实例文件锁；消息/Run/事件事务持久化。
- 单所有者鉴权、Origin 检查、Agent 创建/读取/更新/归档、私聊创建与列表、消息幂等提交、游标分页。
- mock Runtime 实际执行与 SSE 文本事件；客户端断线不停止执行，重连/服务重启可补发事件并读取最终消息。
- Session 串行、跨会话全局并发限制、1000 待处理 Run 背压；取消后等待旧执行器退出再复用 Session，禁止迟到结果覆盖取消状态。
- 固定历史上界与排队用户消息过滤、必要上下文保留、JSON 字节预算、context_batches 和完成游标；mock usage 来源明确，未知 Token/费用保持 NULL。
- 重启/优雅退出将结果不明的 running Run 标为 interrupted/recovery_required，禁止盲目重放；queued 工作保持持久化。

使用说明见 [API.md](API.md)，决策及边界见 [ADR 0002](adr/0002-runnable-service-slice.md)。当前只提供 API，没有 Web 页面；请求 pi Runtime 会明确返回未支持。

## 本切片验证

入口：`npm run verify:p0`。证据：`docs/evidence/p0-foundation.json`。

10 项检查通过：Prettier/gofmt、Go vet、20 项 Go 测试（14 项产品测试 + 6 项阶段 0 探测）及 race、二进制构建、脚本语法、真实二进制 HTTP/SSE/重启冒烟。覆盖并发幂等、身份/权限负例、时钟回退时的 Session 排序、排队上下文、取消排空不双活、预算拒绝和恢复状态。

二进制冒烟实际验证初始化不输出凭证、鉴权资源创建、mock 流式回复与落盘、幂等重试、unknown usage、优雅退出、重启后消息和事件游标不丢失。当前没有失败检查。

## 已完成的阶段 0 准备

- Pi SDK 1.7.0 锁定及 MIT 许可证核查，28 项 SDK/本地 HTTP 测试；Go↔Node 协议和 SQLite 各 3 项技术实验。
- 显式 Extension 加载、工具输出钩子边界、真正 SIGKILL 故障窗口、注入确认/JSONL 尾行/压缩结构实验。
- Codex 0.172.0 的 App Server 握手、schema 能力探测，未启动真实模型 turn。
- 十类基准 fixture 和 100/1000 条历史上下文微基准；信息可用性 oracle 不冒充真实模型质量或费用。
- 有限额度真实 Pi 入口 `npm run probe:pi`、`.env.example` 及 [REAL-MODEL-TESTING.md](REAL-MODEL-TESTING.md)。真实模型配置仍未提供，但按用户指示后补，不再据此阻塞开发。

阶段 0 既有证据：`docs/evidence/phase-0-offline.json`、`docs/evidence/phase-0-context.json`；与当前产品切片的证据分开。

## 待完成

1. P0 基础下一切片：TypeScript Pi Worker、Go 生产桥接、模型配置、原生会话/注入确认及取消；使用本地可控 Provider 验证，真实 Provider 验收后补。
2. P0 后续：小组/子会话、选择性唤醒、Inbox、记忆授权、工作空间冲突控制、完整审计、现代化响应式 Web、部署及备份恢复。
3. P1–P4 按原里程碑继续推进；72h 负载、24h 空闲组、真实模型成本质量和全部 A/E 出口均保留待验收。
4. 当前字节预算不冒充模型 Token 预算，mock 重建上下文不冒充真实 Pi 的增量确认。尚无完整沙箱/文件执行能力，不提供未经验证的受限执行模式。
5. 原生桌面/手机客户端不在本轮范围。

仓库为 https://github.com/vst93/GroupBot ，origin/main，许可证 Apache-2.0。每个切片检查通过后 commit/push，实际提交与同步状态以 Git 记录为准。
