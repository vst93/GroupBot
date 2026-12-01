# GroupBot 开发约定（v3.0）

唯一开发依据是 `plan-v3/`。先完整阅读 `plan-v3/AGENTS.md`、`README.md` 指定的全部 15 份文档，再检查 `docs/STATUS.md`、`docs/V3-MIGRATION-AUDIT.md`、`docs/V3-PHASE0.md` 和 `docs/adr/`。

- 当前从 v3 Phase 0 开始；先审计与并行实验，不直接推倒现有项目，不因旧版进度宣称 v3 验收通过。旧 `plan/`、ADR 0001–0013、`docs/STATUS-v2.md` 仅作迁移历史，不再指导开发。持久目标已切换为 v3，旧任务完成状态不计入新版验收。
- 原生 Agent 独占模型上下文、Session、Compaction、模型配置和缓存；GroupBot 独占组织状态。完整用户 Pi CLI + RPC + 薄 Extension，不内嵌 Pi SDK、不重放/装配模型历史、不强制中央 Agent、不采用 Brain + Hands 或动态工具分流。
- 以 `plan-v3/PLAN.md` 的 Phase 0 → P0 → P1 → P2 顺序推进，每次一个可验收切片。真实配置继承、连续性、usage、恢复须先验证；缺少凭证授权/额度时记录待验，不沿用 v2 的“真实验证后补即可继续后续阶段”豁免。
- 复用现有 Go/SQLite 身份、组、消息、任务、权限、记忆和 Web/PWA。生产切换必须备份、dry run、数据/外键/权限核对、回滚演练；未知副作用不自动重跑，同 Session 不允许新旧执行器同时写入。
- 只开发 Web/PWA，不开发原生桌面/手机客户端。Phase 0 不扩展 UI。
- 阶段性切片测试通过后 commit 并 push；已确认仓库 `origin`（`git@github.com:vst93/GroupBot.git`）、目标分支 `main`。不强推、不覆盖用户修改；远端/分支有变化时先询问。
- 测试、原生 CLI 实测、真实模型和文档证据分开。Mock 不能证明模型质量或成本，schema 不能证明运行能力；未知 usage/费用不得视为零。以 v3 `ACCEPTANCE.md` 与 `BENCHMARKS.md` 验收。
- 更新 `docs/STATUS.md`，记录通过、失败、未验证项。不要提交凭证、原生 Session、运行数据、node_modules 或 `.pi` 状态；只提交复核过的脱敏测试证据。
- 用户已同意在新版切换与核对完成后清理旧 `plan/`，届时同步修正活动文档引用；当前先保留迁移对照，不混用规范。

v3 Phase 0：`node scripts/verify-v3-phase0.mjs`。`--personal` 显式启用用户配置的只读元数据探测（无模型 prompt）；`--systemd` 显式启用临时 user service 故障实验。脚本本地检查成功不代表 Phase 0 已整体验收。
旧 `node scripts/verify-phase0.mjs` / `npm run verify:p0` 只作 v2 回归，不作为 v3 开发或验收基线。
