# 开发状态

更新时间：2026-11-30。当前阶段：**P0 小组协作，进行中**。基础私聊、小组/Inbox、团队工具/交接以及精确 Task/工作空间锁切片已完成；五作用域记忆与 Web 界面仍待交付，P0 整阶段尚未完成。

用户已明确“真实模型验证后补，先继续开发”。真实模型基线保留待验收，不阻塞无凭证开发。

## 本轮交付

- 最小 Task：owner 创建/查询，Agent 按组列出、事务认领、完成或释放。精确指纹包含工作类型、目标、版本、lane、实验 variant 和资源；并发认领只有一个胜者。
- execute、review、experiment 三种 lane。独立 review 不与 execute 误去重且不取写锁；重复 experiment 必须显式不同 variant。
- owner 显式注册现有绝对 workspace root。拒绝路径穿越、目标 symlink、跨 owner，以及 GroupBot 数据目录、父目录和子目录；模型只见 root ID 和相对路径。
- 资源锁按最终规范物理路径建键，不按 Group/root ID，因此嵌套 root 和跨组指向同一文件也会冲突。持锁 Task 阻止撤员/归档。
- `write_resource` 仅能写当前 Agent 已认领的 execute/experiment Task 指定文件，最多 12 KiB；Go `os.Root` 限界，0600 临时文件、fsync、原子 rename、目录 fsync。
- 两阶段写确认：prepared 后崩溃或最终确认不可信时进入 uncertain，Task 保持 needs_review 和锁，不盲重试。owner 明确 reset/cancel 后才能释放。
- 工具 call 重放不重复写，同 ID 改参数冲突；审计保存参数/内容哈希而非文件原文。Task/写状态均通过持久事件可恢复。
- Group Pi 工具目录新增 `list_tasks`、`claim_task`、`update_task`、`write_resource`，与现有状态、历史及交接工具共用 Go 身份绑定和调用预算。

API 见 [API.md](API.md)，设计与限制见 [ADR 0006](adr/0006-exact-task-claims-and-workspace-locks.md)。当前仍无 Web 页面。

## 本轮验证

入口：`npm run verify:p0`。证据：`docs/evidence/p0-work-claims.json`。

13 项检查全部通过：50 项 Go 主测试、37 项 Node 测试、race/vet、TypeScript、格式、依赖审计、迁移和真实二进制冒烟。覆盖并发唯一认领、独立评审、显式重复实验、嵌套 root/跨组同物理文件冲突、review 写拒绝、路径/symlink/私有目录/跨 owner 负例、0600 原子写、重放、锁释放、prepared 崩溃恢复及持锁撤员边界。

真实二进制通过 Go → Node → Pi SDK → 本地 HTTP Provider，让 Pi Agent 分三个 Run 执行 claim_task、write_resource、update_task；实际文件和 Task 完成状态一致。完整冒烟共 15 次本地 Provider 请求，0 次远程真实模型请求；当前无失败检查。

本地 Provider 直接指定工具，文本与 usage 为合成数据，只证明协议、事务、文件和安全边界，不证明真实模型能正确规划、写代码、验证成果，也不证明真实费用或缓存收益。锁只约束 GroupBot 工具，不能阻止宿主其他进程绕过服务。

## 已完成切片

- `c21f811` 已 push：Go 授权团队工具、主动交接、工具审计和多轮 Pi usage。证据 `docs/evidence/p0-team-tools.json`。
- `ec99cc9` 已 push：小组/成员、选择性 @、子会话、Inbox、并发和上下文增量。证据 `docs/evidence/p0-groups.json`。
- `852e3d8` 已 push：原生 Pi 私聊、模型配置、持久 receipt、会话恢复和原始 usage。证据 `docs/evidence/p0-native-runtime.json`。
- `7c8a4c9` 已 push：Go CLI/鉴权、SQLite、Agent/私聊、mock 流式、幂等、预算与恢复。证据 `docs/evidence/p0-foundation.json`。
- 阶段 0 技术准备证据：`docs/evidence/phase-0-offline.json`、`docs/evidence/phase-0-context.json`。

本轮 commit/push 状态在提交完成后以 Git 记录更新。

## 下一切片与待完成

1. 继续 P0 协作：五作用域记忆 CRUD、并发安全、授权检索、上下文注入和 Markdown 导出。随后补 Artifact/实际验证证据及备份恢复。
2. Task 当前不是 P1 完整调度：没有 Goal、依赖、租约、Watchdog、优先级、后台自治或外部进程锁；完成 note 也不是独立验证。
3. 成熟现代化响应式 Web/PWA、模型/Agent/小组/Task/记忆管理、加载/空白/错误/断线交互、安装与部署。
4. 原生快照保留策略及资源基准；当前每轮冷启动 Worker，字节准入不冒充精确 Token 预算。
5. 真实模型基线仍需明确 Provider、模型、凭证与额度，按 [REAL-MODEL-TESTING.md](REAL-MODEL-TESTING.md) 后补。
6. P1–P4、72h 模拟负载、24h 空闲组、真实成本质量及全部 A/E 门槛继续按计划验收；原生桌面/手机客户端不在范围。

仓库 https://github.com/vst93/GroupBot ，origin/main，Apache-2.0。每个验收切片检查通过后 commit/push，提交和同步状态以 Git 记录为准。
