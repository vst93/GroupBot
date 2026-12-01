> **v2 历史 ADR**：保留实现来源与当时限制，不作为 v3 开发依据。SDK/Context Assembler/Codex ephemeral 等冲突设计由 [ADR 0014](0014-v3-native-ownership-and-parallel-probe.md) 取代；可复用业务部分须按 `plan-v3/` 重新验收。

# ADR 0006：精确 Task 认领与工作空间写锁

状态：已实现并通过本切片检查。该模型满足 P0 的精确认领和基本写冲突边界，不替代 P1 的 Goal/Task 依赖、租约、Watchdog 或 Artifact 验证。

## 最小 Task 语义

Task 是当前小组内可认领的具体工作意图，由 owner API 创建并绑定一个组内 Conversation。精确指纹由 `group + work_type + target + target_version + lane + variant + workspace_root + resource_path` 确定；数据库唯一约束使并发创建相同工作只有一项有效。

lane 固定为：

- `execute`：执行目标工作；有资源时必须持有写锁。
- `review`：显式独立评审，与 execute 指纹不同，不被误去重，也不取得写锁。
- `experiment`：允许显式重复实验，但 variant 必填；不同 variant 是不同精确工作。

状态为 pending、claimed、completed、cancelled、needs_review。Agent 通过 `list_tasks` 查看本组 Task，通过 `claim_task` 原子认领；数据库条件更新保证同一 Task 的并发认领只有一个胜者。认领者可用 `update_task` complete 或 release。完成必须提供 result_note，但该 note 仍是模型自报，不作为独立测试或 Artifact 证据。

当前没有 Goal、依赖图、优先级、租约、重试策略或后台自治调度。Task 创建仍由 owner API 发起，Agent 不能借工具扩大工作范围。

## 工作空间授权

owner 可为小组注册一个已经存在的绝对目录。服务在注册时解析根目录 symlink，并保存规范路径及设备/inode 身份；每次写入在打开受限 root 后重新比对身份，根路径后来被替换为 symlink 或另一个目录也会拒绝。GroupBot 私有数据目录、其祖先和子目录一律拒绝，防止任务覆盖数据库、owner token、配置或原生 Session。

Task 可选择一个 workspace root 和一个相对资源文件。绝对路径、空路径、`.` 和 `..` 逃逸被拒绝。Agent 看见 root ID 和相对路径，不得到宿主绝对路径。授权不跨组复用；但资源锁按最终规范绝对路径，而不是 Group ID 或 root ID 建键，所以两个组、嵌套 root 或不同逻辑 Task 指向同一文件时仍会冲突。

review lane 只读且不能调用 `write_resource`。execute/experiment 认领时原子取得资源锁；冲突返回 resource_locked，不覆盖现有工作。锁在 complete/release 或 owner 明确 resolve 时释放。存在 claimed/needs_review Task 时不能撤员或归档认领 Agent。

这只约束 GroupBot 经授权工具执行的写入，不能阻止 owner 或其他宿主进程绕过 GroupBot 修改同一文件；不宣称为操作系统级独占沙箱。

## 原子文件写入

`write_resource` 只接受当前 Agent 已认领且持锁的 Task，单次内容最多 12 KiB。Go 使用 `os.OpenRoot` 将所有操作约束在 owner 授权根目录中，拒绝目标 symlink；在目标目录创建 0600 随机临时文件，写入并 fsync，再原子 rename 到唯一目标并 fsync 目录。工具不能 mkdir、枚举目录、读取任意文件或选择另一个路径。

写入采用保守两阶段记录：

1. 写入临时文件，并在 SQLite 提交 prepared write、内容哈希、Task/Run/call 和资源键。
2. 原子 rename 后，将 write 和工具审计提交为 committed。

若服务在两阶段之间崩溃，恢复将 prepared 标为 uncertain、Task 标为 needs_review、保留锁并清理遗留临时文件；不会自动重试或释放。若 rename/目录同步/最终数据库确认结果不可信，也返回 write_outcome_unknown 并进入同一核对路径。owner 通过 Task resolve 明确 reset 或 cancel 后才能继续。

同 call ID + 同参数重放返回原结果，不再次写文件；同 ID 改参数冲突。写入内容只存文件和 SHA-256，工具审计不保存原文。Provider 产生的参数在 Worker 凭证脱敏后才进入 Go。

## API 与工具

owner API 新增：

- Group workspace root 创建/列表。
- Group Task 创建/分页列表。
- Task 查询和 needs_review/claimed 的 reset 或 cancel。

群聊 Pi 工具目录增至 8 项：原有 Group State、历史、交接，加上 list_tasks、claim_task、update_task、write_resource。仍要求模型 `max_requests_per_run >= 2`，每次工具回调继续绑定 running Run 的 owner、Agent、Group 和成员关系。

事件新增 task.created、task.claimed、task.released、task.completed、task.needs_review、task.resolved 和 resource.write_uncertain。工具允许与拒绝仍写 tool.completed 和哈希审计。

## 验证与限制

`npm run verify:p0` 生成 `docs/evidence/p0-work-claims.json`：13 项检查通过，50 项 Go 主测试、37 项 Node 测试，含 race、vet、迁移、协议、故障恢复和真实二进制冒烟。

测试覆盖：并发 Task 只有一个认领者；execute 与 review 不误去重；experiment 必须显式 variant；同一物理文件的嵌套 root 和跨组引用互斥；review 无写锁且不能写；路径穿越、目标 symlink、注册后 root 替换、跨 owner 和私有数据目录拒绝；原子写为 0600；重放不重写；完成释放锁；准备态崩溃进入 needs_review 并由 owner 解决；持锁 Agent 不能撤员/归档。

真实 Go → Node → Pi SDK → 本地 HTTP Provider 冒烟让 Pi Agent 分三个 Run 执行 claim_task、write_resource、update_task，实际文件内容和最终 Task 状态一致。完整冒烟共 15 次本地 Provider 请求、0 次远程请求。确定性 Provider 直接指定工具，不能证明真实模型的任务选择、代码质量或证据可信度。

尚未完成：目录读取与大文件分块、Artifact/测试证据、独立评审结论关联、Task 依赖/租约/Watchdog、外部进程协作锁、五作用域记忆、备份恢复和 Web 管理界面。
