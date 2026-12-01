# 开发状态（v3.0）

更新时间：2026-12-01。**当前阶段：Phase 0；审计、并行原生 RPC、压缩/usage 与监督故障实验已实现并通过本地检查，Phase 0 总体验收未完成。** 唯一开发依据为 `plan-v3/`，持久目标已改为 Phase 0 → P0 → P1 → P2。旧进度完整保留在 [STATUS-v2.md](STATUS-v2.md)，不继承旧 P0/P1 或 A/E 完成状态。

## 本次交付

- 完整阅读新版 15 份规划文档；审查现有生产执行路径、13 个数据库迁移、38 张表（含 SQLite/FTS 内部表）、测试与 ADR。输出 [keep/refactor/remove/unknown 迁移清单](V3-MIGRATION-AUDIT.md)，明确复用 Go/SQLite/权限/消息/任务/记忆/Web，不推倒重来。
- 根 `AGENTS.md`、`README.md`、[v3 验收映射 A01–A38](ACCEPTANCE-MAP.md) 和[真实测试说明](REAL-MODEL-TESTING.md) 已切换新版；旧 ADR、证据、API/基准说明明确标注迁移历史。旧 `plan/` 暂留对照，**新版迁移全部完成并核对引用后再按用户授权清理**。
- 新增 `probes/pirpc/` 最小 Go RPC harness 和 `extensions/pi/phase0-probe.ts` 薄诊断 Extension。直接启动用户安装的 Pi 1.7.0 CLI，不内嵌 SDK、不改模型上下文/全局配置、不增加中央模型。
- 实验覆盖 ACK/agent_end/agent_settled、同 Session 多轮/工具/恢复、steer/follow-up、原生重试、取消清队列、SIGKILL 后 unknown 不自动重放、两个 Session 并行、配置文件不变、审批对话传输和损坏/缺失引用拒绝。
- 上轮新增 `probes/pirpc/compaction_test.go`：原生手动/阈值压缩、overflow 成功/失败、摘要取消/SIGKILL、压缩后同 Session 恢复、缺失摘要 usage；11 个 CLI 叶用例连续 3 次 race 通过。原始历史仅由 Pi 追加，不由平台重组。
- `extensions/pi/usage-observation.ts` 只读观测普通 OpenAI-compatible 回复的数字白名单，区分缺失/显式零/部分值；3 项脱敏和非法输入测试通过。**摘要 raw hook 无回执的覆盖缺口仍存在**，不声称完整记账或真实费用已测。
- 本轮新增 `probes/pirpc/supervision_test.go`：控制端退出/挂起 Pi、systemd 独立时限、显式停止、不可用 bus 拒绝、cgroup unknown、直接 RPC bash 取消域；修复 harness 后代持有 stdout/stderr 导致退出等待无界的问题。新增 6 用例与相关回归连续 3 次 race 通过；不接入生产、不自动释放资源。见 [ADR 0015](adr/0015-v3-process-exit-and-supervision-boundaries.md)。
- `probes/migration/audit_test.go` 以临时库重现 schema 盘点/完整性/外键核对，不打开或修改用户部署数据库。
- 生产 `internal/service → Context Assembler → SDK Worker / Codex ephemeral` 路径**尚未切换**，业务 schema/API/UI 未改动。它是待迁移旧实现，不是 v3 原生产品；新增诊断工具没有生产 scoped credential/组织授权功能。

## 已执行检查

入口：`node scripts/verify-v3-phase0.mjs --personal --systemd`。证据：[v3-phase0-local.json](evidence/v3-phase0-local.json)，详细步骤/预期/实际见 [V3-PHASE0.md](V3-PHASE0.md)。

- **18/18 检查通过**（systemd opt-in 新增实际版本检查；默认入口 17 项）：Go/Node/Pi 版本、TS Extension 类型与格式、现有脚本格式、`go vet ./...`、全量 `go test -count=1 -race ./...`、Go 二进制构建、原生 RPC 专项、SQLite/迁移库存、Storage/Backup race。
- 现有 Node SDK fixture **39/39**，Web Vitest **8/8** 与 Web 类型检查通过；仅为旧实现复用回归，不作新版真实模型证据。本次未改前端，不新增视觉/UI 验收声明。
- 个人 Profile **元数据**：默认 `magpie / group/dsv41`，本轮 17 Skills（上轮快照 16）、1 context file、4 Packages、25 extension commands（20 来自 package）；settings/models/auth 前后一致。未向该模型提交任务，**登录/真实响应尚未验证**。
- 完整 Pi CLI 的多轮/工具/恢复/取消等由本机**合成 Provider**驱动；记录的 usage 为合成值，实际费用 unknown。没有用这些结果声称节省 Token 或真实模型质量。
- 本地源码备份分支：`backup/pre-v3-6aadf73`。仅是代码回退点，不是生产数据备份。起始工作树只有用户新增 `plan-v3/`，未覆盖用户改动。

## 发现的失败与限制

1. **缺失 usage 归零**：Provider 完全省略 usage 时，原生 totals 仍全零；不能区分未报告与实际零消耗。普通回复的只读 usage 观测已局部验证；原生摘要无论是否发送 usage 都没有 raw hook 回执，归一化摘要 usage 无法独立补齐来源。无 request ID、不能直接累加流式累计回执，生产统计仍保留 unknown。
2. **裸进程组清理不足**：Pi 原生 bash 使用 detached group，SIGKILL Pi/其进程组后实验 shell 仍运行；测试已清理自己的子进程。裸 harness 不具备 Autonomous 资格，冲突资源不能据父进程退出就重分配。
3. **已验证的局部缓解**：systemd 260.2 临时 user service/cgroup 可在 MainPID 被杀、显式 stop，以及挂起 Pi+waiter 被杀后的实际 runtime timeout 清理 detached shell。RPC 已退出而 cgroup 仍 populated 的窗口已复现，不得释放资源。测试监督不可用拒绝、不裸启动。尚未集成生产，不是文件/网络沙箱或 manager 自身故障恢复证明。
4. **原生后台成本风险**：个人配置 cacheWarming=idle、retry/compaction 启用。必须保留配置继承并实测后台调用，不能暗改设置或漏算成本来宣称 A23/5% 达标。
5. **取消域差异**：Agent 的 clear_queue → abort 不停止独立 RPC bash；后者须 abort_bash + 命令 cancelled 结果 + 实际进程核对。不能将 agent idle 解释为全部工作停止。
6. 开发中已修正 echo content-block、阈值订阅时机、split summary 请求计数。监督初测可能把管道退出误当 deadline，现强制 Result=timeout；只修 stdout 不足，stderr 也要有界等待。失败/断言不足与修复均保留在报告/JSON，不改 Pi 或降低门槛。

## 下一步（仍在 Phase 0）

1. 继续本阶段原生能力验证：摘要/后台的 usage 证据缺口、systemd manager/重启所有权及 OS 安全边界、恢复核对。已通过的合成压缩/overflow 实验不替代真实模型质量；不提前连接生产或扩展 UI。
2. 确认用户选择的原生 Profile/模型及真实实验调用/时长或费用额度后，验证登录、常用扩展和真实多轮恢复；不要求用户把密钥发到聊天。
3. 执行原生终端 A vs 接入单 Pi B 至少 3 次，记录同条件质量、Token/cache/费用/未知、CPU/RSS、延迟、中位数与范围。当前 **inconclusive / 未运行**；5% 仅目标。
4. Phase 0 出口通过后，按迁移清单逐步实现 Profile/ref/delivery；生产切换前另做停机数据备份、dry run、数量/外键/权限核对、未知副作用核对和回滚演练。旧会话不伪造恢复，新旧执行器不双写。
5. P0 72h 三成员自治、24h 空闲、完整 OS 隔离/审批及 P1 ACP/MCP、混合组尚未运行或完成，不算通过。

## Git 交付

仓库 `git@github.com:vst93/GroupBot.git`，工作/目标分支 `main`；起点与远端核对为 `6aadf73e9ed383c89fc5f202341ca788965c3a8d`。

前一审计切片提交 **`415eaa22ec2feed810b6dd3985cd568a6bc00618`**（`feat: establish v3 migration audit and native Pi RPC probes`）已成功 `git push origin main`；随后 `git ls-remote origin refs/heads/main` 返回相同完整 SHA，未强推。该记录仅确认审计/并行实验切片交付，不表示 Phase 0 整体验收完成。本状态记录的提交与同步以 Git 日志为准。

前一压缩/usage 实验提交 **`9a797f40a4e06b168f8a51df6b1b1c343d0ad74b`**（`test: verify native Pi compaction recovery and usage provenance`）已成功推送 `origin/main`，随后 `git ls-remote` 返回同一完整 SHA；没有生产切换、真实模型调用或阶段完成声明。`v3-phase0-native` 继续进行中，个人登录/真实模型额度、完整成本来源及生产安全边界仍待验证。

本轮退出等待/监督实验提交 **`42d47d57be541f4be7928948c77830a43186ac46`**（`fix: bound RPC exit and verify native supervision failure modes`）已成功推送 `origin/main`，`git ls-remote` 完整 SHA 一致。18/18 检查、6 个新增用例及相关回归 3 次 race 通过；只交付实验边界及 harness 修复，未宣称生产监督/资源释放、完整安全隔离或 Phase 0 完成。
