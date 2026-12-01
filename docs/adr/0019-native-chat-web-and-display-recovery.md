# ADR 0019：原生私聊 Web 与展示状态恢复

- 日期：2026-12-01
- 状态：已实现，工程闭环通过；真实模型及阶段整体验收待补
- 承接：[ADR 0017](0017-native-chat-profile-storage.md)、[ADR 0018](0018-native-manual-chat-execution.md)

## 问题

执行/API 可用不代表用户能完成私聊。旧 Web 使用平台模型配置，刷新后只订阅最新事件，可能丢失正在运行的输出及停止入口。取消、资源未知、不可恢复引用也不能只用一个 Run 状态表达。

## 决策

1. 保留现有聊天工作台、视觉 token、React/PWA 和鉴权。设置区登记已有 Profile 引用及可信本地确认；原生 Agent 选择 Profile 而非平台模型。保存配置不调用模型、不证明登录。原生成员不进入旧群聊执行。
2. Profile 版本与 Agent 绑定代次分别展示。更换绑定要求当前代次 CAS 和明确的新上下文确认；保留旧记录，不向新 Session 重放。服务端仍拒绝运行、排队、interrupted、未知所有权时的换绑。
3. Session 状态在主聊天区域显示，移动端不依赖右侧栏。区分 new/ready/busy/degraded/quarantined/retired；状态不可读取、执行端未配置和全局 quarantine 都禁用发送。`/status.native_execution_blocked` 读取与 claim 相同的全局隔离条件，只报告状态，不解除门禁。
4. 增加只读 `GET /conversations/{id}/run-state`。owner 校验、事件 cursor、活动/interrupted Run 及最近 20 条 Run 在同一 SQLite 读事务中获取。运行中的文本预览来自业务 `run.delta`，每 Run 最多 256 段 / 64 KiB，超限明确标注截断。**不是读取或重组原生模型历史，不产生模型工作。**
5. Web 先 hydrate 展示快照，再从 cursor 订阅 SSE；业务消息另补取并按 ID 去重。流回调拒绝清理后的连接、其他会话和重复 cursor。迟到请求不能覆盖较新的消息/原生状态；延迟发送响应不覆盖较新的 Run 事件。错误重试快照不能倒退已消费 cursor。
6. 浏览器 offline 禁用发送，online 主动刷新展示，即便旧 SSE socket 没有断开。重连只补显示事件，不重发输入。网络/5xx 发送结果未知时，当前页面保留原 key、内容和会话，只允许同指令核对；不同内容不能复用该 key。未知发送不要刷新/离开后盲重发，当前尚无跨页面持久发送草稿恢复。
7. 停止使用 API 返回的真实 Run 状态，随后核对 Session。`cancelled` 不证明资源停止；过早取消仍可能保守 quarantine。当前没有自动核对/解除 API，不提供绕过隔离、隐式重发或重建按钮。
8. 模态管理 Tab/Shift+Tab、Escape 与触发器焦点返回，覆盖区后的工作台设为 inert。当前会话/管理页进入 URL 以支持刷新恢复。长引用可换行，原生详情可折叠和键盘滚动；没有主题重设计或外部设计模型调用。

## 证据与失败

- [工程证据](../evidence/v3-p0-native-web.json)、[视觉检查](../NATIVE-CHAT-WEB-QA.md)、[操作说明](../NATIVE-CHAT-DEVELOPMENT.md)。真实安装 Pi 1.7.0 + 生成 Profile + 本机合成 Provider，不是个人模型授权或真实质量/费用证明。
- 浏览器测 Profile/Agent/私聊、流式中刷新/停止入口、服务重启同引用、离线后执行持续、重连不重复输入、移动取消、缺文件 degraded、显式换 Profile、新状态加载/503/刷新。三次产品专项与最终三次浏览器均通过。
- 实际 native JSONL 停机备份 → 新数据根恢复 → 同 ID/ref 续聊通过；原文件字节不变、恢复权限私有、模型输入各一次。外部 Profile 仍为原引用，没有复制个人凭证；不是部署迁移资格。
- 保留首轮错误：测试选择了被覆盖的旧按钮；过早取消令资源 unknown、阻止另一个会话；固定 sleep/旧 ready 标签被误当持久完成；测试误把包含作者和时间的父节点当纯消息文本；旧 SSE 在离线时不立即断开，导致消息同步错误残留。分别修测试作用域/等待实际 Provider、基于持久事实等待、精确选择内容、online 刷新与请求代次。没有放宽安全条件、隐藏 quarantine 或把中断运行算通过。
- 旧 Web smoke 的总报告错误地要求 4 个 P1 检查，但已有 5 个，曾退出 0 同时报 `passed=false`。修正陈旧计数并新增总报告断言；支持独立输出目录，避免重写旧 v2 证据。后续旧 UI 11 + 5 项通过，仅为回归。

## 边界与后续

`v3-p0-chat` 可按工程契约收口，不代表 Phase 0/P0 整体验收。当前仍为显式开发库、可信本地、手动私聊、原生串行、工具拒绝、费用 unknown。群聊/子话题、scoped 身份和组织工具、逐事件可靠投递、并发 fencing 与自动资源核对留给后续切片。真实 Profile/常用扩展、质量/费用/终端 A/B、72h/24h 和生产迁移保持待验；不切换旧部署执行器。
