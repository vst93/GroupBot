# v3 需求与验收证据映射

唯一标准：[plan-v3/ACCEPTANCE.md](../plan-v3/ACCEPTANCE.md) 与 [BENCHMARKS.md](../plan-v3/BENCHMARKS.md)。日期：2026-12-02。旧编号/报告见 [ACCEPTANCE-MAP-v2.md](ACCEPTANCE-MAP-v2.md)，**不继承其通过状态**。

当前版本与逐实验步骤/预期/实际/限制统一见 [V3-PHASE0.md](V3-PHASE0.md)，源码差距见 [V3-MIGRATION-AUDIT.md](V3-MIGRATION-AUDIT.md)。`docs/evidence/v3-phase0-local.json` 保存实际 CLI 1.7.0、Go/Node/SQLite 版本及原始测试输出。以下“部分”均表示整项仍未验收；没有无证据的“不适用”。

新增产品数据/API 子切片见 [ADR 0017](adr/0017-native-chat-profile-storage.md)、[使用说明](NATIVE-CHAT-DEVELOPMENT.md) 和 [T 证据](evidence/v3-p0-profile-data.json)。后续 [ADR 0018](adr/0018-native-manual-chat-execution.md) 已接完整 CLI/HTTP/SSE，见 [T/N 执行证据](evidence/v3-p0-native-execution.json)；[ADR 0019](adr/0019-native-chat-web-and-display-recovery.md) 与 [T/N/Web 证据](evidence/v3-p0-native-web.json) 新增原生 Web、展示快照、状态安全拒绝及真实 native 文件备份恢复。[ADR 0020](adr/0020-native-execution-callback-fencing.md) 与 [fencing 证据](evidence/v3-p0-delivery-fencing.json) 新增持久执行代次、完整身份匹配、一次性结算及 014→015 开发库迁移；不代表 OS 资源 fencing 或完整群聊投递。[ADR 0024](adr/0024-native-scoped-memory-bootstrap-and-revocation.md) 与 [作用域记忆证据](evidence/v3-p0-memory-scoped-native.json) 记录原生 Session 的有限记忆、按需读取、撤权退休和 A08–A12 工程状态。R 仍待验，以下“部分”不升为整项通过。

证据分级：**D**=文档/源码观察；**T**=确定性 fixture/业务测试；**N**=真实 Pi CLI、合成 Provider；**P**=个人 Profile 元数据、无模型任务；**R**=真实远程模型/账单/基准。本次有 D/T/N/P，**无 R**。

| ID | 验收预期 | 当前实际 / 证据 | 状态与下一验证 |
|---|---|---|---|
| A01 | 用户原生模型、登录、Skills、常用扩展加载且不改全局配置 | P：个人默认模型及资源计数；settings/models/auth 前后一致。N：生成 Profile 的实际认证和资源 canary | 部分；个人登录和常用扩展功能需 R |
| A02 | RPC 生命周期与真实完成事件 | N：ACK 不等于 settled；503/overflow 多个 agent_end；原生阈值压缩在 end 后、settled 前完成；摘要失败不重试 | 部分；产品端等待 accepted + settled + cgroup 停止 + 原生文件后结算 N 通过；真实模型待验 |
| A03 | 同成员同会话连续多任务不新建 Session | N：多轮与工具链同 ID/file | 部分；新开发库 T + 产品多 turn/cold restart 同 ID/file N 通过；真实模型/部署迁移待验 |
| A04 | 进程退出后恢复原生历史、不平台重放 | N：关闭/重开原 ref，历史/工具/压缩投影及离线已有文件恢复；新 bash-only 引用无文件，拒绝假恢复 | 部分；产品 HTTP/Web 重启续聊、缺失/变更/损坏引用拒绝 N 通过；真实模型/部署恢复待验 |
| A05 | 运行中消息按能力 steer/排队 | N：阻塞中 steer+follow_up，最终 3 次请求完成 | 部分；产品 FIFO 当前消息队列/不提前注入 N 通过，尚不开放 steer；真实模型待验 |
| A06 | 同 Session 单写者、跨组并行 | T/N：harness 路径锁；两个 cwd/ref 独立进展 | 部分；终端/旧 Worker 不守该锁；当前 Service 原生全局串行，跨会话并行/完整 fencing 待交付 |
| A07 | 私聊/项目会话隔离 | N：两个临时 Session 不串 marker；T：旧 service 隔离回归 | 部分；新私聊 mapping 隔离 T、产品当前输入/原生连续性 N 通过；项目/真实场景待验 |
| A08 | 个人助手记忆跨会话有效 | T：SQLite Agent scope、来源/revision/乐观并发；新 native Session 限额 bootstrap 与已有 Session 不重放；私聊 context 查询按 Global/Agent/Session scope 检索 | 部分；synthetic Provider 实际 CLI 工程路径已测，真实跨会话效果及成本待验 |
| A09 | 新成员读取项目共享记忆 | T/N：native group 新 Session 仅装载当前 Group/成员授权 active normal memory；Pi Extension memory_search 经短期 Run/Session/Agent/fence capability 检索，并由 synthetic Provider 实际调用 | 部分；合成 CLI/Provider 工程验证通过，真实成员实际有效性待验 |
| A10 | Membership 记忆权限正确 | T：五作用域私聊/组/不同成员/Session 非继承测试；Native `memory_search/read` 在服务端先过滤作用域，foreign memory_read 为 not-found；每次调用写入去内容审计 | 部分；Run capability 不替代 OS sandbox，真实模型待验 |
| A11 | 离组撤权、不泄漏私聊 | T：当前 run 无权读取 foreign Group/Membership/Agent 与 restricted 内容；撤权阻止 busy/quarantined 状态，既有 native session retire，不以重新加入恢复旧 session；native private bootstrap 和 search 不含项目 scope | 部分；合成数据/API/实际 CLI边界已验证，真实模型及真实用户数据待验 |
| A12 | 记忆版本/来源/冲突/删除可审计 | T：来源引用、revision 乐观冲突、依赖阻止删除、FTS/source 事务与触发器、CRUD audit 在删除后保留；Web owner create/archive DOM/API 路径 | 部分；工程通过，真实使用/正式 P0 验收待验 |
| A13 | @ 精确唤醒、普通消息不全员调用 | T：旧五成员路由 fixture | 待新执行链与真实组织验证 |
| A14 | 自身回复不重复注入 | N：实验仅发送新输入，恢复不复制历史 | 部分；产品私聊只发新用户输入、native 历史中用户各一次 N 通过；群聊因果来源/增量协议待验 |
| A15 | 重复事件幂等且不漏相关事件 | T/N：新私聊 pending/submitted/accepted/settled/unknown 已接真实 RPC；落库屏障、HTTP 幂等/FIFO、unknown 指令保留通过，ACK 不当作持久处理证明 | 待逐事件状态、去重和遗漏负例 |
| A16 | 崩溃未知投递不盲重放 | N：SIGKILL 后 unknown，重开不自动请求；T：新 Run 恢复/取消后持久 quarantine，不盲领取 | 部分；产品崩溃/落库失败不重试 N 与 attempt=1/unknown T 通过；旧回调在 Recover 废止、关闭 unknown 不被迟到结果重解释 T 通过；自动资源核对/完整投递待交付 |
| A17 | 服务重启恢复组织状态 | T：旧恢复回归与新 Profile/ref/待处理消息重开、run.interrupted SSE 通过 | 部分；产品 HTTP/SSE/Web 正常重启同原生引用、刷新恢复流式展示/停止入口 N 通过，意外运行中重启保守 quarantine；自动核对/真实场景待验 |
| A18 | 唯一认领及执行代次 | T：旧 Task 唯一认领与 Job fence/lease | 部分；原生 Session 单调 execution fence、claim 身份与过期回调拒绝 T/N 已测；资源生存期/任务整合待验 |
| A19 | 旧进程未停不重分配冲突资源 | N：detached shell/连接退出后 cgroup 存活已复现；独立 timeout/显式 stop 清理，bus 不可用拒绝 | **裸进程组方案失败**；产品可信本地模式固定活 cgroup descriptor、停止核对/崩溃后代清理 N 通过，quarantine 全局阻止新原生进程；生产资源/fencing/逃逸边界待验 |
| A20 | Workspace 锁与真实隔离区别明确 | D/T：旧锁仅约束 Go write_resource；N：父 PID 退出不含子组；离线 namespace 限定挂载/网络 | 离线 bwrap 文件/宿主网络负例局部通过；在线出口/凭证/生产隔离待验 |
| A21 | 审批绑定身份/资源/参数、不可扩大 | N：只有 approve/deny/timeout 传输；T：旧提案 hash/revision | 未完成；产品当前全部 tool_call 拒绝并终止，不开放无绑定审批；过期、执行绑定与越权负例待验 |
| A22 | 暂停/取消阻止新工作并处理进程组 | N：Agent/摘要取消成功；独立 RPC bash 需 abort_bash；裸组杀进程不足，cgroup stop/独立时限通过 | 部分且有失败；产品手动 Run cancel/独立期限/停止核对 N 通过；生产组暂停、manager 故障/OS 边界待验 |
| A23 | 无有效事件零模型调用 | N：短时打开/恢复不发请求；P：cacheWarming=idle | 未完成；原生后台行为与实际 24h 待验 |
| A24 | 依赖完成自动推进、不依赖通知 | 现有 Job 仅显式入队，无完整 Group Loop | 待实现/验收 |
| A25 | 失败退避、无进展暂停 | T：旧租约过期保守 interrupted；不具备完整进展监测 | 待组织循环/Watchdog 实现与实测 |
| A26 | Artifact 关联真实测试证据 | T：旧 Artifact/Owner approve 只采纳模型声明 | 待实际工具/测试证据与评审验收 |
| A27 | 普通聊天不强制 Task | T：旧私聊/群聊不强制 Task | 部分；产品实际 CLI + 合成 Provider 私聊无需 Task 的 N 通过；原生 Web N 工程通过，真实模型待验 |
| A28 | 未知费用不视为零 | N：普通回复 raw hook 区分缺失/显式零/部分值；原生摘要有/无 usage 均无 hook 回执；费用=null | **完整 usage 覆盖失败**；产品 usage 一律 unknown/null 的 T/N 通过，不累计无关联回执；完整统计/预算待验 |
| A29 | 无中央推理/每任务总结 | D：未发现强制 Brain；N：harness 只透传新输入 | 部分；产品私聊 bypass Assembler/SDK、只发当前输入 T/N 通过；默认切换/全组织/真实调用追踪待验 |
| A30 | 单成员原生对照成本/质量 | 尚无 R；合成 tokens 不计入成本对照 | 待原生终端 A vs 单 Pi B ≥3 次，当前 inconclusive |
| A31 | 72h 自治及故障注入报告 | 仅短时 N 故障实验 | 待 P0 72h 三成员真实运行，不能以模拟替代 |
| A32 | 备份恢复及迁移回滚 | T：旧停机备份/负例/旧 schema 升级通过；源码备份分支已建 | 部分；新开发库引用/opaque 文件备份、临时 014、014→015 dry run/外键/数量/权限/rollback T 通过；实际 CLI 生成文件停机备份/新目录私有恢复/同 ID/ref 续聊 N 通过；真实用户数据/部署迁移待验 |
| A33 | ACP 历史仅 UI、不回灌（P1） | 旧 Codex adapter 是 ephemeral+重组历史，不可复用为通过证据 | 待 ACP 实现与验证 |
| A34 | Codex ACP 原生配置/恢复（P1） | 未运行 ACP；旧 App Server schema 不作证据 | 待实际原生配置与恢复验证 |
| A35 | 新增 ACP 不改组织核心（P1） | 尚未实现 | 待端口边界与新增兼容测试 |
| A36 | MCP 身份授权/语义一致（P1） | 旧 Go 工具语义可复用，MCP 未接入 | 待实际 MCP 授权、幂等和负例 |
| A37 | 经验晋升不泄漏项目秘密（P1） | T：旧记忆 origin 边界基础；无完整晋升 | 待治理流程/审批/泄漏负例和真实验证 |
| A38 | 后台预算及受控改进（P1） | 尚无完整后台预算/反思策略 | 待实现与成本/权限证据 |

## 开发准入与正式验收分开

用户已明确“真实模型后补，先接通产品”，见 [ADR 0016](adr/0016-v3-bounded-phase0-and-product-first.md)。下列正式验收继续保留；不再阻塞 P0 及后续不依赖真实证据的开发。技术准备、原生私聊 Web 和群聊/增量投递工程切片已交付；当前推进作用域记忆。必要迁移、安全及模式准入仍在使用能力之前满足。

- **技术准备收口**：审计、CLI/故障/隔离实验工程验证通过，允许进入产品开发；Phase 0 真实整体验收仍未完成。详情与历史失败见 V3-PHASE0。
- **P0**：复核 A01–A32、真实成本质量和 72h/24h；安全/恢复不能推后，不因旧 P0 标“完成”省略新版要求。
- **P1**：复核 A33–A38 及长期效率/混合组；协议不满足时保留 Pi 优先并记录降级，不伪造验收。必需范围变更交用户决定。
- **P2**：依据新版组织成长/跨组/飞书等范围，实施前补充可观察验收；可选接入/Embedding/远程执行由需求与净收益决定，不继承 v2 P3/P4 强制功能清单。
- **最终**：清理旧 plan 前核对新版迁移、数据保留、活动引用和历史标注；实际检查 Git 提交/远端同步。所有必要项仍须独立证据。
