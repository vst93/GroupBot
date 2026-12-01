# ADR 0020：原生执行回调身份、代次与一次性收尾

- 日期：2026-12-01
- 状态：已实现，`v3-p0-delivery` 的执行层子切片；群聊/完整可靠投递仍进行中
- 承接：[ADR 0018](0018-native-manual-chat-execution.md)、[ADR 0019](0019-native-chat-web-and-display-recovery.md)

## 可复现问题

推进群聊/并发前审查现有原生回调，发现部分存储方法只检查 Run ID，未完整匹配 Session、Agent、Conversation、Message 和运行时。内部调用若携带混合身份，可能写错 native ID、把 delta/progress 投到另一会话或提前确认 delivery。另一次未知结果收尾之后，Run 保持 interrupted，但没有一次性关闭回调权限；迟到的第二次 CompleteNative 可以把 unknown 改为 settled。首轮负例实际失败，记录于 [证据](../evidence/v3-p0-delivery-fencing.json)。这是内部存储边界问题，没有声称远程用户可调用这些方法。

## 决策

1. 新增开发库专用 migration **015**。`native_sessions.execution_fence` 是单调递增的写者代次；`native_execution_claims` 持久化 `(run_id, session_id, fence, state, created_at, finished_at)`，同 Session 只有一个 open claim。它与 Profile 版本、绑定 generation、delivery attempt 是不同概念。领取队列、分配 fence、置 busy 与 run.started 在同一事务中完成。
2. NativeInput、submitted、accepted、progress、delta、CompleteNative 全部在各自事务内核对数据库中的完整身份元组和匹配的 open claim/current fence。不能信任调用方 Run.Runtime；legacy Input/Assembler/Finish/Fail/Usage 也检查持久 runtime。旧 ExecuteTool 不接受 native Run，等待未来独立 scoped credential 路径，不靠本次 fencing 开放工具。
3. CompleteNative 在同一事务中保存输出/delivery/Session/Run/usage/事件并关闭 claim，包括结果仍 unknown 的情况。重复、过期、错误代次回调返回 inactive，不发布重复回复，也不把已关闭 unknown 的 delivery 重新解释成完成。
4. Cancel 仍只记录意图及 quarantine；保留当前 claim，让同一个执行器有机会完成资源核对。取消后的 delta 被拒绝，最终回调不能覆盖 cancelled 成功发布。服务 Recover 把所有遗留 open claim 标 abandoned，旧回调不能再结算；资源仍为 quarantine，不因 claim 废止而释放。
5. `GET /runs/{id}` 可读 `native_fence`（未领取/升级前运行不伪造值）。run.started/最终回调事件带实际代次。该整数不是秘密或鉴权凭证，owner API 不接受它作为模型自报权限。Session 原生 ID/file、消息、Profile 和模型历史不因 fence 改变。
6. 普通部署仍固定 001–013。新原生开发库到 015；已有 014 开发库可应用追加迁移。015 不给历史运行补造 claim，未知运行仍需核对。已应用旧 migration 的 checksum 不改，不切换用户部署数据。旧二进制不可直接打开升级库，回滚恢复升级前一致备份。

## 验证

- 6 类回调 × 8 类身份/代次变化：48 个负例，以**实际存在的其他引用**测试拒绝，避免依赖外键错误的假通过。被拒请求不改变本会话展示/引用；正确回调仍可用。
- fence 每次领取递增、同 ID/ref/绑定 generation 不变；旧 claim 和伪造未来/缺失 fence 拒绝。Recover 后旧 callback 不能解除 quarantine。unknown 一次性收尾、8 个并发收尾只有一个成功和一条回复。
- 旧上下文装配/完成/用量/工具入口不能接受 native Run，即便传入 Run.Runtime=mock。
- 生成 014 库的 015 dry run/外键检查/事务 rollback、实际升级及 Recover、旧行数/内容/原生引用保持、0600 数据库/备份和原备份回滚核对通过。既有 legacy 拒绝和实际 CLI 原生文件备份/恢复回归继续通过。
- 实际 Go service/API＋Pi CLI＋生成 Profile/合成 Provider 验证 HTTP fence 1→2→3、伪造代次 ACK/delta 拒绝且不入 SSE、正常重启同引用续聊；完整产品专项含 Chromium 浏览器连续三次通过。代码全量 race、静态检查、17 个 Web 单元通过。详见证据 JSON。

## 未完成边界

这是 Go 执行回调的事务 fencing，不是 OS 资源 fencing、租约回收、原生进程确实退出、scoped credential 或 exactly-once 证明。当前仍全局原生串行、工具拒绝、可信本地手动私聊；没有增加模型调用或后台调度。主群聊/子话题、逐事件投递与确认、组织工具鉴权、并发/取消域和自动核对仍属 `v3-p0-delivery`。真实模型/质量/成本/A/B/72h/24h 保留后置待验；本子切片不完成整个任务或 P0。
