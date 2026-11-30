# GroupBot 开发约定

先阅读 plan/AGENTS.md 及 plan/README.md 指定的全部设计，再检查 docs/STATUS.md 和 docs/adr/。plan/ 是产品设计基线，不表示功能已实现。

用户已确认的补充约束：
- 顺序推进阶段 0 至 P4，每次完成一个可验收纵向切片。
- 当前只开发 Web/PWA，界面需成熟现代化；不开发原生桌面/手机客户端。
- 每次阶段性完成后 commit 并 push；本条覆盖 plan/AGENTS.md 中“不自动推送”的默认规则。不强推，远端及目标分支未明确时先询问。
- 测试、实测与文档证据必须区分。不得用 mock 证明真实模型质量或成本，不得把协议 schema 的字段存在解释为已验证运行能力。
- 更新 docs/STATUS.md，记录已完成、失败与待验证项。不要提交凭证、运行数据、node_modules 或 .pi 状态。

阶段 0 检查入口：`node scripts/verify-phase0.mjs`。该入口不替代后续产品阶段的验收。
