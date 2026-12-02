# GroupBot 开发约定（v3.0）

唯一开发依据是 `plan-v3/`。先完整阅读 `plan-v3/AGENTS.md`、`README.md` 指定的全部 15 份文档，再检查 `docs/STATUS.md`、`docs/V3-MIGRATION-AUDIT.md`、`docs/V3-PHASE0.md` 和 `docs/adr/`。

- v3 Phase 0 技术准备、原生私聊、受限群聊/子话题与作用域记忆工程切片已完成。当前 P0 推进 **Durable Group Loop**：依赖唤醒、opt-in Goal 预算/监督已落地，继续补齐独立测试执行证据、Drive 工作选择和 Human Inbox；并推进生产级安全、监督与数据迁移资格。复用既有原生链路，不重复扩大探针范围代替产品开发。
- 原生 Agent 独占模型上下文、Session、Compaction、模型配置和缓存；GroupBot 独占组织状态。完整用户 Pi CLI + RPC + 薄 Extension，不内嵌 Pi SDK、不重放/装配模型历史、不强制中央 Agent、不采用 Brain + Hands 或动态工具分流。
- **用户最新明确要求：真实模型后补，先接通产品。** 该授权覆盖此前“真实验证未完成不得开发后续产品”的前置门槛，见 `docs/adr/0016-v3-bounded-phase0-and-product-first.md`；不擅改用户 `plan-v3/`。按 P0 → P1 → P2 实现，每次一个纵向切片；缺真实授权/额度不阻塞无凭证开发。区分工程切片完成与阶段正式验收；真实模型/A/B/72h/24h 仍为必需后置验收，不伪称已通过。
- 复用现有 Go/SQLite 身份、组、消息、任务、权限、记忆和 Web/PWA。生产切换必须备份、dry run、数据/外键/权限核对、回滚演练；未知副作用不自动重跑，同 Session 不允许新旧执行器同时写入。
- 只开发 Web/PWA，不开发原生桌面/手机客户端。先在开发/测试环境接通完整 CLI 与现有 UI，可用合成 Provider 验工程链路；不以 mock-only 路径冒充原生产品。未落实监督/权限/预算的模式拒绝自治，不因真实测试后补降低数据安全或运行边界。
- 阶段性切片测试通过后 commit 并 push；已确认仓库 `origin`（`git@github.com:vst93/GroupBot.git`）、目标分支 `main`。不强推、不覆盖用户修改；远端/分支有变化时先询问。
- 测试、原生 CLI 实测、真实模型和文档证据分开。Mock 不能证明模型质量或成本，schema 不能证明运行能力；未知 usage/费用不得视为零。以 v3 `ACCEPTANCE.md` 与 `BENCHMARKS.md` 验收。
- 更新 `docs/STATUS.md`，记录通过、失败、未验证项。不要提交凭证、原生 Session、运行数据、node_modules 或 `.pi` 状态；只提交复核过的脱敏测试证据。
- 用户已同意在新版切换与核对完成后清理旧 `plan/`，届时同步修正活动文档引用；当前先保留迁移对照，不混用规范。

原生技术准备回归：`node scripts/verify-v3-phase0.mjs`。`--personal` 显式启用个人元数据探测（无模型 prompt）；`--systemd` 启用临时 user service 实验；`--sandbox` 启用生成 Profile 的离线 bubblewrap 实验（不挂载个人配置）。全量代码回归与 opt-in CLI 专项分开调度；跳过不是能力通过。脚本通过不等于真实模型/Phase 0 整体验收，也不再是重复扩展实验的理由。
旧 `node scripts/verify-phase0.mjs` / `npm run verify:p0` 只作 v2 回归，不作为 v3 开发或验收基线。
