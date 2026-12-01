# 开发状态（v3.0）

更新时间：2026-12-01。**技术准备已收口；下一项实质工作进入 P0：原生 Profile／Session → 私聊 → 流式 Web。Phase 0 真实整体验收仍未完成，但不再阻塞无凭证产品开发。**

用户已明确确认“真实模型后补，先接通产品”，见 [ADR 0016](adr/0016-v3-bounded-phase0-and-product-first.md)。该授权调整开发时序，不降低原生所有权、数据安全、运行权限或最终验收要求；也不是模型调用/费用授权。唯一产品架构基线仍为 `plan-v3/` 的 15 份文档，原文未修改。旧进度保留在 [STATUS-v2.md](STATUS-v2.md)，不继承旧 P0/P1 或 A/E 完成状态。

## 当前用户可以做什么

- 现有旧服务与 Web/PWA 仍可运行，作为待迁移基础；**v3 原生产品聊天尚未接通**。
- 开发者可运行完整 Pi CLI 的独立 RPC/恢复/压缩/故障回归；可显式选择个人只读元数据、临时 systemd、生成 Profile 的离线 bubblewrap 实验。
- 不能宣称真实登录/模型质量/成本对照已验收，也不能把测试 launcher 用作生产自治执行器。

## 已完成的技术准备

- 阅读全部 15 份新版规划；盘点生产执行路径、13 个数据库迁移、38 张表（含内部表），形成 [keep/refactor/remove/unknown 清单](V3-MIGRATION-AUDIT.md)。复用 Go/SQLite/身份/权限/消息/任务/记忆/Web，不推倒重来；源码回退点 `backup/pre-v3-6aadf73` 不是数据库备份。
- `probes/pirpc/` 直接启动完整 Pi 1.7.0，薄诊断 Extension，不嵌 SDK、不装配历史。已测多轮/工具/同 Session 恢复、ACK/settled、排队/重试/压缩、取消/unknown 不重放、配置与并发边界。
- 只读 usage 数字白名单可区分普通 OpenAI-compatible 回复的缺失/零/部分值；摘要 raw hook 覆盖不足，仍保留 unknown。
- systemd 实验涵盖 MainPID 崩溃、连接退出后 cgroup 仍存活、独立 runtime timeout、显式停止与监督不可用拒绝；修复后代持 stdout/stderr 使退出等待无界的问题。不是生产资源释放或安全沙箱资格。
- 本次收尾 `probes/pirpc/isolation_test.go` 的 **4 个既有离线用例**：生成 Profile 下限定挂载/环境/网络、detached heartbeat 停止、必需挂载缺失拒绝、真实原生文件恢复。未挂载个人配置、未新增在线代理或沙箱生产功能。其范围与失败详见 [V3-PHASE0](V3-PHASE0.md)。
- 根指引、README、验收映射、真实测试说明和 ADR 已统一新的时序；**停止连续新增 Phase 0 探针**。仅修下一切片直接阻碍，其他有限缺口已分配到产品/安全/后置验收任务。

## 本次完整检查及历史失败

命令：`node scripts/verify-v3-phase0.mjs --personal --systemd --sandbox`。

- **19/19 检查通过**：版本（含 systemd 260.2、bubblewrap 0.11.2）、格式、Extension 类型、usage Node 测试、Go vet/race/build、旧 Node/Web 回归、原生 RPC 专项、SQLite/迁移、storage/backup。证据：[v3-phase0-local.json](evidence/v3-phase0-local.json)，`phase0Accepted=false`。
- 全量 Go 代码回归与 native opt-in 专项**分开调度**，报告标明环境；不是跳过原生验收后宣称通过。默认入口 17 项；另启用 systemd/sandbox 各增加版本检查。
- 旧 Node SDK fixture **39/39**、Web Vitest **8/8**、usage 白名单 **3/3**。只是旧基础回归/工程测试，不是新版真实模型证据；本次未改 UI，不新增视觉验收声明。
- 隔离 4 用例在前轮连续 3 次 race 通过，本次完整专项再次通过。个人元数据快照为 `magpie / group/dsv41`、17 Skills、1 context file、4 Packages、25 extension commands（20 package）；settings/models/auth 前后一致；没有提交真实模型 prompt。
- **保留失败**：整 Profile 只读导致 trust lock EROFS；bash-only 新会话没有持久文件；首次全量并行中旧 Codex/Pi 取消测试超过 3s/5s 启动期限。修复挂载/断言及分开调度后完整通过，未修改 Pi 或放宽旧测试时限。两项旧测试另独立 3 次 race 通过；并发争用是怀疑原因，不当成已证明的唯一原因。首次原始失败见 [v3-phase0-isolation-first-failure.json](evidence/v3-phase0-isolation-first-failure.json)。
- 调度调整后的中间重跑被用户暂停，未完成，不算通过；此处 19/19 来自恢复后的新完整运行。复跑后未见本次 transient unit/fixture shell 遗留。

## 未验证项及归属（不再返回无限 Phase 0 实验）

| 缺口 | 归属与处理 |
|---|---|
| Profile generation、独立 Session、单写者、私聊流式 Web、错误/停止/恢复 | **下一工作 `v3-p0-chat`**；以实际 CLI＋合成 Provider 验工程链路，复用现有界面 |
| 持久五态投递/attempt/fencing、scoped credential、群聊/子话题、幂等 | `v3-p0-delivery`；当前切片也不得盲重放 unknown 或暴露无授权组织工具 |
| 生产监督/OS 边界/审批/资源锁，manager 故障、在线网络策略/资源限额 | `v3-p0-safety`；未满足要求的模式拒绝，可信本地手动能力与自治资格分开 |
| 默认执行器与用户数据切换、原生引用转换 | 相应迁移切片：先暂停/进程与副作用核对、备份/dry run/数量外键权限/回滚；不双写、不静默重建、不删除旧历史 |
| 真实登录、常用扩展、真实连续性/摘要质量/故障、完整 usage/后台来源与 A/B | 后置真实验收；需 Profile/模型与有限额度，未授权不调用；费用 unknown 不补零，5% 仅目标、当前 inconclusive |
| 72h 三成员自治、24h 空闲及后续混合组/竞品 | 功能、安全、授权满足后真实运行；不以模拟或加速替代，仍为最终验收待办 |

已知硬边界继续有效：父 PID/连接退出不证明后代停止；Agent abort 不覆盖独立 RPC bash；新建返回 ref 不代表已持久；原生缺失 usage 归零不是零费用。生产执行链仍是 `internal/service → Context Assembler → SDK Worker / Codex ephemeral`，尚未切换；诊断工具不是生产权限/协作 Extension。

## Git 交付

已确认 `origin=git@github.com:vst93/GroupBot.git`，目标 `main`；不强推，不提交凭证/Session/运行数据。

- 审计及 RPC：`415eaa2`，状态记录 `c4fcb8d`，已推送并核对远端。
- 压缩/usage：`9a797f4`，状态记录 `f4086d9`，已推送并核对远端。
- 退出等待/监督：`42d47d5`，状态记录 `8982da9`，已推送并核对远端。
- 本次有界收口、隔离实验和用户授权时序调整：**`467afa12b7fd63a1875b07d99f948a740893c27e`**（`test: close native preparation and prioritize product integration`）已成功推送 `origin/main`，随后 `git ls-remote` 返回同一完整 SHA。19/19 检查及历史失败已入库；技术准备任务可完成，真实整体验收仍待补，下一工作为 `v3-p0-chat`。本状态记录的提交同步以 Git 日志为准。

旧 `plan/` 仍留作迁移对照；全部迁移与活动引用核对完成后再按既有授权清理。
