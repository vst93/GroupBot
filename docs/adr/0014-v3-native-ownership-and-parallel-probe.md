# ADR 0014：v3 原生上下文唯一所有权与并行迁移验证

日期：2026-12-01。状态：**采纳新版边界；Phase 0 实验已运行，生产迁移未实施。**

> 后续时序调整：[ADR 0016](0016-v3-bounded-phase0-and-product-first.md) 依据用户明确授权收口技术准备、先接通产品，真实验收后补；本 ADR 的原生所有权/数据安全边界保持有效。

## 背景

用户指定 `plan-v3/` 完整替换 v2，并要求先审计、不得推倒重来。旧服务具备可复用组织状态、权限、SQLite、Web/PWA，但生产 Pi SDK Worker 和 Context Assembler、Codex 每 Run ephemeral thread 与 v3 原生上下文权威冲突。旧 A/E、阶段进度和真实模型后补豁免不能作为新版门槛已通过的证据。

## 决策

1. 原生 Agent 唯一持有模型历史、Agent Loop、Compaction、模型/登录态/资源与缓存；GroupBot 唯一持有组织状态。禁止平台装配/重放原生 transcript、第二次摘要、强制中央推理或 Brain + Hands。
2. 先在 `probes/pirpc/` 用 Go 直接启动用户安装的 Pi CLI，`-e` 按进程加载薄诊断 Extension；不内嵌 SDK、不改 Pi/用户配置，不接入现有服务、不迁移生产数据。保留旧执行路径仅供迁移前运行/回归，不继续按旧架构扩展。
3. 资源/模型元数据通过原生 RPC 和诊断 Extension 读取，敏感内容只在进程内作摘要比较；个人探测须显式 opt-in，确认诊断命令存在后才提交，避免 slash fallback 意外调用模型。完整 Profile 登录和真实模型成本仍须实际限额验证。
4. `prompt` ACK 是 started/queued/handled，不是完成；`agent_end` 后可能自动重试/压缩/继续。等待 `agent_settled` 才视为原生自动工作静止，并另外判断 error/aborted 和业务成果。取消先清队列再 abort。无可靠结算的退出一律 unknown，不自动重投。
5. 明确新建与恢复；恢复缺失/损坏/cwd 不符时拒绝，不借 CLI 容错静默新建。实验 advisory lock 只约束 harness，生产还需唯一 ownership/fencing，并禁止与原生终端或旧 Worker 同写。
6. 原生 usage 归一化零不能证明 Provider 报告零；只读 raw usage 数字白名单已验证普通 OpenAI-compatible 回复，但默认原生摘要没有 hook 回执，无逐请求关联，禁止简单累加。真实费用与缺失来源保持未知，不替换 Provider/接管摘要来绕过覆盖缺口。保留原生 retry/compaction/cacheWarming 配置，明确后台成本及零空闲调用的待解决冲突，不暗改配置换取指标。
7. 实测 Pi detached shell 在父进程 SIGKILL 后仍存活，裸进程组管理不具备自治安全资格。临时 user systemd service/cgroup 已证明本机可清理该实验子进程，但不等于资源沙箱或生产监督已完成。先落实可验证监督/隔离，再放开自治；未知资源不重新分配。
8. `internal/storage`、API、Web、记忆、Task/Goal/Artifact、备份基础优先复用。生产替换前做版本化迁移、备份/dry run/数据与权限核对/回滚；不修改旧 migration checksum，不自动把旧确认链升级为原生持久回执。兼容性无法证明的旧会话只读保留，显式 degraded，经批准以最小授权检查点另建。

## 验证与后果

- 命令和原始脱敏测试输出：`node scripts/verify-v3-phase0.mjs --personal --systemd` → `docs/evidence/v3-phase0-local.json`。
- 真实 CLI + 合成 Provider 验证多轮/工具/恢复/排队/重试/取消/并发，以及手动/阈值/overflow 压缩、失败/取消/崩溃恢复；个人 Profile 只有元数据证据；真实 A/B、登录、摘要质量、完整审批与原生 Session 迁移仍待验。
- 详见 [迁移清单](../V3-MIGRATION-AUDIT.md)、[实验报告](../V3-PHASE0.md)、[验收映射](../ACCEPTANCE-MAP.md)。保持 Phase 0 未完成。
- ADR 0001–0013 是历史决定；涉及 SDK/Assembler/Codex ephemeral 的架构部分被本 ADR 取代。其业务权限、事务、数据保留等证据仍可复用，但必须按新版语义重新验收。历史文件不删除，避免抹去失败/限制和数据来源。
- 新版迁移与活动引用核对完成后，按用户授权清理旧 `plan/`；此次只切换开发依据，不提前删除迁移对照资料。
