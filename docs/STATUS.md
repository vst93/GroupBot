# 开发状态

更新时间：2026-11-30。当前阶段：**P0 小组协作，进行中**。基础私聊里程碑已完成；本轮交付小组路由、子会话、Inbox 和增量上下文。Agent 主动交接、记忆/资源权限及 Web 界面仍在后续切片，P0 整阶段尚未完成。

用户已明确“真实模型验证后补，先继续开发”。真实模型基线保留待验收，不阻塞无凭证开发。

## 本轮交付

- 小组创建/读取/改名、成员管理、可选负责人、自动主会话和独立子会话，无 Leader/Mission 也能响应。
- 明确 mentions 只唤醒目标；无 mentions 时选活跃负责人或最早加入的活跃成员。五成员普通消息不全员调用模型，空组发送明确拒绝。
- 一次消息事务持久化投递、目标 Run 和幂等键；多目标 fanout 与并发重复发送不重复创建业务 Run。
- Agent × Conversation 独立 Session；Inbox 区分投递、执行及确认。回复不自发唤醒自身/其他成员，空输出可沉默。
- 已确认消息投影 + 最多 8 条未读普通消息，保留未选入记录；新成员/重新加入只补有限窗口，子会话不自动读取主群聊历史。其他成员输出标注可信作者并作为引用。
- 原生 Pi 记录有序消息哈希，确认前缀一致时恢复快照并只追加新上下文；裁剪或改变前缀时有界重建，不载入未提交执行的错误/取消 assistant 内容。
- 全局/Agent/Group 并发上限，跳过受限队列；取消排空中的进程继续占用资源，撤员和归档必须等实际退出。
- 003 事务迁移保留旧私聊消息、Session ID、原生确认链、usage 和幂等键，扩展多成员消息关系。

使用说明见 [API.md](API.md)，决策和限制见 [ADR 0004](adr/0004-group-routing-and-inbox.md)。当前仍提供 API，尚无 Web 页面。

## 本轮验证

入口：`npm run verify:p0`。证据：`docs/evidence/p0-groups.json`。

13 项检查全部通过：39 项 Go 主测试（另含协议子用例）、34 项 Node 测试、race/vet、TypeScript 编译、格式、依赖审计和真实二进制冒烟。覆盖五成员路由、16 并发 fanout 幂等、组/Agent 限额、同 Agent 两组及私聊并行、子会话隔离、未读保留、新成员窗口、撤员排空、沉默、身份负例及旧数据升级。

实际 Go → Node → Pi SDK → 本地 HTTP 路径验证私聊/主群聊/子会话隔离、群聊新增上下文只追加一次、原生恢复及真正 SIGKILL。共 7 次本地 Provider 请求，0 次远程真实模型请求；检查了恢复后的原生日志不含失败/取消 assistant 记录。当前没有失败检查。

本地 Provider 的文本与 usage 为合成数据，只证明接口和业务边界，不证明真实质量、费用或缓存收益。

## 前序切片

- `852e3d8` 已 push：原生 Pi 私聊、模型配置、持久 receipt、会话恢复、取消、网络/输出预算和原始 usage。证据 `docs/evidence/p0-native-runtime.json`，基础私聊里程碑已完成。
- `7c8a4c9` 已 push：Go CLI/鉴权、SQLite、Agent/私聊、mock 流式、幂等、预算与恢复。证据 `docs/evidence/p0-foundation.json`。
- 阶段 0 技术准备：Pi SDK、Go↔Node、SQLite、Codex 握手/schema、上下文微基准及有限额度真实模型入口。证据 `docs/evidence/phase-0-offline.json`、`docs/evidence/phase-0-context.json`。

## 下一切片与待完成

1. 继续 P0 协作：Go 团队工具与 Agent 主动交接、按需历史/组状态查询、精确任务认领；随后完成五作用域记忆、资源授权/写锁和完整审计。
2. 成熟现代化响应式 Web/PWA、模型/Agent/小组管理、加载/空白/错误/断线交互、安装与备份恢复。
3. 原生快照/receipt 保留策略及资源基准；当前每轮冷启动 Worker，未宣称全部效率门槛通过。当前字节准入不冒充精确模型 Token 预算。
4. 真实模型基线仍需明确 Provider、模型、凭证与额度，按 [REAL-MODEL-TESTING.md](REAL-MODEL-TESTING.md) 后补。
5. P1–P4、72h 模拟负载、24h 空闲组、真实成本质量及全部 A/E 门槛继续按计划验收。
6. 原生桌面/手机客户端不在本轮范围。

仓库 https://github.com/vst93/GroupBot ，origin/main，Apache-2.0。每个验收切片检查通过后 commit/push，提交和同步状态以 Git 记录为准。
