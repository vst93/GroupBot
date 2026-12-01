# v3 Phase 0：原生 Pi 并行验证报告

产品后续更新：[ADR 0018](adr/0018-native-manual-chat-execution.md) 将共享 RPC transport 接入显式开发模式的私聊 HTTP/SSE；[ADR 0019](adr/0019-native-chat-web-and-display-recovery.md) 随后接通 Web 并通过实际 CLI＋合成 Provider 浏览器工程闭环。本文保留技术准备阶段的证据与失败，不因此升级真实验收状态。

日期：2026-12-01。依据：`plan-v3/PLAN.md`、`NATIVE_INTEGRATION.md`、`ACCEPTANCE.md`、`BENCHMARKS.md`。**技术准备已收口，可进入 P0 产品开发；真实整体验收后补，生产执行链尚未切换。** 用户已确认该时序调整，见 [ADR 0016](adr/0016-v3-bounded-phase0-and-product-first.md)。不再将真实额度或所有未知边界作为无凭证产品开发前置门槛；生产数据迁移和自治安全资格不因此放宽。

迁移审计见 [V3-MIGRATION-AUDIT.md](V3-MIGRATION-AUDIT.md)，验收追踪见 [ACCEPTANCE-MAP.md](ACCEPTANCE-MAP.md)。本切片没有改 UI、业务数据库或用户 Pi 全局配置。

## 版本与入口

| 项 | 本次实际值 | 证据范围 |
|---|---|---|
| OS | Linux amd64，内核见 JSON environment | 其他平台未验证 |
| Go | go1.26.3-X:nodwarf5 | 本地 race/vet |
| Node | v26.2.0 | 用户 Pi CLI 自身运行依赖 |
| Pi CLI | 1.7.0，用户安装的 `pi` | `pi --help` 核对 `--mode rpc`、`-e`、`--session`；不是项目 SDK 启动器 |
| SQLite 驱动/引擎 | modernc.org/sqlite v1.63.0 / SQLite 3.54.1 | 真实临时库 WAL/FTS5/事务/恢复 |
| 原生 RPC | Pi 1.7.0 JSONL，无 JSON-RPC 2.0 envelope | get_state/get_commands/prompt/steer/follow_up/clear_queue/abort/abort_bash/compact/get_messages/get_session_stats/bash |
| 生产旧实现 | 源码起点 6aadf73，schema 001–013 | 保留待迁移，不是新原生执行器 |
| systemd | 260.2-2-arch，本机 user manager + cgroup v2 | 临时 service 故障实验；非生产部署、安全沙箱或所有宿主支持承诺 |
| bubblewrap | 0.11.2，非特权 namespaces | 生成的离线 Profile；只验证已列负例，不是在线模型/生产自治资格 |

实施前已完整读取安装版 `rpc.md`、`rpc-commands.md`、`json.md`、`rpc-extension-ui.md`、`extensions.md`、配置/CLI/Session/消息/资源等相关文档，以及 RPC/Extension 示例。Pi MIT 许可证副本见 `docs/licenses/pi-1.7.0-MIT.txt`。文档和源码观察单列，不作为实际运行证据。

```sh
# 默认：临时生成测试 Profile、loopback 合成 Provider，不加载个人 Profile
node scripts/verify-v3-phase0.mjs

# 显式：附加个人配置元数据检查及临时 systemd user service 故障实验
node scripts/verify-v3-phase0.mjs --personal --systemd

# 可选生成 Profile 的离线 namespace 实验，不挂载个人配置
node scripts/verify-v3-phase0.mjs --personal --systemd --sandbox

# 仅运行原生 CLI 集成（普通 go test 不会擅自启动个人模型）
GROUPBOT_PI_RPC_BINARY="$(command -v pi)" go test -count=1 -race -v ./probes/pirpc
```

报告：`docs/evidence/v3-phase0-local.json`。`localChecksPassed=true` 只表示所列自动化测试通过，`phase0Accepted=false` 明确整体验收未完成。普通 `go test ./...` 不设置 opt-in 时会跳过真实 CLI 测试，**跳过不是通过**。全量代码回归显式关闭 native opt-in，之后独立执行完整 `-v ./probes/pirpc` 专项；报告 `nativeProbeEnvironment` 标注环境，避免重复并行重型 CLI 启动。该脚本保留原始测试 stdout/stderr；只提交复核过的脱敏结果，不提交原生 Session、配置、用户历史和凭证。

## 实现边界

- `probes/pirpc/client.go`：Go 直接启动完整 CLI，继承所选进程环境/cwd。Spec 没有模型、system prompt、history 或 compaction 字段；不调用 SDK、不重组上下文。创建必须显式，恢复不存在、损坏、错误 cwd、symlink 的引用拒绝并标 degraded，而非静默重建。
- JSONL 只按 LF/CRLF 拆分，接受字符串内 U+2028/U+2029；有帧/总采样容量限制。先订阅后提交，按 command ID 匹配回复；读取事件不因 ACK 返回而停止。stderr 与协议分离，当前丢弃原生诊断正文以防扩展泄密；生产需安全诊断引用，尚未实现。
- 同一 canonical 路径使用 Linux advisory lock 防止**harness 之间**双写。原生终端、旧执行器和 hardlink 别名不保证遵守该锁，测试仅用新建私有临时 Session，不打开用户正在用的 Session。生产还需统一 ownership/fencing。
- `Cancel` 先 clear_queue 再 abort：只 abort 时原生队列仍可能继续；它只覆盖 Agent/摘要域，独立 RPC bash 必须另发 `abort_bash` 并核对结果/实际进程。进程退出与 stdout EOF 分离：直接子进程退出后 stdout 最多排空 100ms，stderr 复制由 Cmd.WaitDelay=100ms 限制；遗留管道/未结算投递仍为 unknown。Close 的进程组信号是 best-effort，不覆盖 detached 子组或包装器背后的 cgroup，不能凭其返回释放资源。
- `extensions/pi/phase0-probe.ts` 提供只读元数据命令、无副作用确认对话、echo 测试工具和只读 `provider_stream_event` 数字观测；不重写 system prompt、模型 payload、历史、压缩或原生工具，不追加 Session 条目。仅经 `-e` 加载，不全局安装。**它不是生产协作 Extension，没有实现 scoped credential/组织工具授权，也不是完整记账适配器。**
- `/groupbot-probe-inventory` 提交前先经 get_commands 确认存在，避免扩展加载失败后 slash 文本落到模型；handled ACK 不等待不存在的 agent_settled。

## 实测结果与证据等级

| 场景 / 可重复步骤 | 预期 | 实际 / 证据 | 判定与限制 |
|---|---|---|---|
| 个人配置：`TestPersonalProfileMetadataOnly` | 不复制配置、不发模型任务，读取 Pi 已加载资源，前后关键文件相同 | 继承默认 provider `magpie` / model `group/dsv41`；最新复跑 17 skills（前一审计切片为 16，按实际资源快照记录）、1 context file、4 packages、25 extension commands，其中 20 来自 package；settings/models/auth 内容比较相同；未观察 agent_start | **元数据部分通过**；登录可用性、常用扩展功能与真实调用未验；不承诺所有配置/扩展外部行为 |
| 临时 Profile：`TestNativeContinuityInheritanceAndTools` | CLI 自行加载 auth/models/settings/Skill/Extension/package/AGENTS | local Provider 校验测试认证；加载 canary 资源及工具；5 次合成请求跨多任务与重启，Session ID/file 相同，历史标记各出现一次，真实工具 transcript 恢复 | **真实 CLI + 合成模型通过**；不是个人真实模型/成本质量证据 |
| ACK/排队：`TestNativeQueueRetryCancelAndCrash` | ACK 不等于完成；运行中 steer/follow_up 到达最终 settled | 阻塞 Provider 时先收到 started ACK 而无 settled；解锁后 3 次模型请求处理原任务/steer/follow-up | **真实 CLI + fixture 通过**，尚无产品 delivery 状态机 |
| 原生重试：同测试注入 HTTP 503 | agent_end 后可能继续，不能提前结束业务 Run | 出现 auto_retry_start、2 个 agent_end 后最终 agent_settled | **真实 CLI + fixture 通过**；压缩/overflow 另见下表，真实模型仍待验 |
| 取消：同测试 clear_queue → abort | 待处理 follow-up 不得继续触发模型 | 原生 settled.aborted=true，排队请求未执行 | **真实 CLI + fixture 通过**；已发生外部副作用不回滚 |
| SIGKILL：同测试在 Provider 接收后杀进程、恢复原 ref | 无 settled 则不声称完成，不自动重放 | client 返回 unresolved delivery unknown；恢复可读中断 user marker，无新的 Provider 请求 | **真实 CLI + fixture 通过**；无 DB delivery 持久化，非 exactly-once/掉电 fsync 证明 |
| 审批：`TestNativeApprovalAndParallelConfiguration` | approve/deny/timeout 匹配请求 ID | 三种 UI 确认结果正确；无业务动作 | **传输通过**，不是 A21 的身份/资源/参数/时效授权验收 |
| 并发：同测试两个 cwd/ref，共用测试 Profile | 一个 Session 阻塞时另一个可执行，不串会话，不改配置 | 两真实 Pi 进程并行；会话不含另一方 marker；settings/models/auth 前后相同 | **fixture 配置安全通过**；未测个人 OAuth 并发刷新及所有用户扩展 |
| 协议故障/引用校验：`client_test.go` | 乱帧/超大帧/退出/超时拒绝，不重试；快完成不丢失 | fake CLI 覆盖上述及 20 并发 ID 回复、missing/corrupt/torn/wrong-cwd/symlink/existing-new 拒绝 | **确定性客户端测试通过**，不冒充原生/模型质量证据 |
| SQLite/旧业务回归 | WAL、中文检索、事务队列、唯一认领、备份/恢复有效 | probes/sqlite、probes/migration、storage/backup race 等通过；完整命令见 JSON | **复用基础通过**；不是 v3 native ref 迁移/回滚完成 |

### 压缩切片补测：原生压缩、故障恢复和 usage 来源

代码：`probes/pirpc/compaction_test.go`、`extensions/pi/usage-observation.ts`。只为生成的临时 Profile 配置小的 `keepRecentTokens=20`；不改用户 Profile，也不由平台生成或插入摘要。Provider 返回确定性摘要文本，**仅验证原生机制，不验证摘要质量或真实成本**。

| 场景 / 测试 | 预期 | 实际 | 判定与限制 |
|---|---|---|---|
| `TestNativeManualCompactionAndRestart` | 原生摘要追加、原始历史保留，同 ref 重开不重放 | 两轮后 1 次原生摘要请求、1 条非 hook compaction；文件原前缀不变；重启同 ID、零自动请求；下次请求只有原生 summary+保留尾部+新输入，各一次，无已摘要旧 marker | N 通过；不是摘要语义/质量验收 |
| `TestNativeThresholdCompaction` | 不关闭原生自动压缩，确认发生时机 | 合成高 usage 触发 `agent_end → compaction_start/end → agent_settled`；无重复回复；新输入未因旧 usage 再次压缩 | N 通过；必须订阅到 settled，不能按 agent_end 结算 |
| `TestNativeOverflowRecovery/summary-success` | Provider overflow 后由 Pi 修复上下文再重试 | 2 次种子请求 + 1 次失败请求 + **2 次摘要（history/prefix）** + 1 次重试；两个 agent_end 后 settled；原生 context_edit 保留失败原文而移出模型投影，只有 1 条 compaction，归一化摘要 output=6（合成） | N 通过；不能把 1 条 compaction 等同 1 次模型调用 |
| `TestNativeOverflowRecovery/summary-failure` | 摘要失败不伪造成功、不盲重试 | 失败请求及遗漏编辑仍在，compaction_end 带 error、willRetry=false；0 条 compaction，4 次请求、1 个 agent_end；重启无自动请求 | N 通过；settled 仅表示静止，不表示成功 |
| `TestNativeCancelManualCompaction` | 清队列/abort 可取消摘要 | 阻塞摘要被取消、RPC compact 返回失败、compaction_end.aborted=true；历史文件不变、无 compaction；重开不重试，下次显式输入可执行 | N 通过；取消不保证零费用 |
| `TestNativeCrashDuringCompaction` | SIGKILL 后不推断完成或自动重做 | compact unresolved/unknown，原历史不变；重开无摘要/新请求，下次显式输入可继续 | N 通过；仅该故障窗口，不是所有 fsync/掉电窗口 |
| `TestNativeUsageObservation` | 区分 reported/omitted/zero/partial，不补造数字 | 普通 assistant 回复中已报告/显式零/部分值有各 1 条数字回执；缺失无回执；缺失与显式零的原生 totals 同为零；未报告字段/null 保留 | N 通过；仅已测 OpenAI-compatible SSE，非通用 Provider 支持 |
| `TestNativeSummaryMissingUsage` 与 manual 测试 | 验证原生摘要也有观测覆盖，不能据接口推断 | **无论摘要发送有效 usage 或完全省略，raw hook 均零回执**；后者 native summary usage 全零；有效 usage 会进入原生汇总 | **完整 usage 覆盖失败**；见 F01，保持 unknown |
| `usage-observation.test.ts` | 不泄露流正文/headers/任意 usage 字段，不改输入 | 3 项 Node 测试：只输出数字白名单；未报告/非法/负数/非安全整数不强转；缓存大于输入不推导负 uncached；冻结输入不变 | T 通过；没有实现请求关联/累计值去重/预算 |

压缩切片当时 `node scripts/verify-v3-phase0.mjs --personal --systemd` **17/17 检查通过**（后续监督切片为 18/18，本次加 sandbox 的完整入口为 19/19）。补测的 11 个 CLI 叶用例另以 `go test -count=3 -race` 连续复跑通过；命令如下，逐项最新原始输出在 JSON 的 `go test ... ./probes/pirpc` 检查项中。个人元数据复跑关键配置前后相同，Skills 计数为这次快照，不以旧计数硬编码能力。

```sh
GROUPBOT_PI_RPC_BINARY="$(command -v pi)" go test -count=3 -race -v ./probes/pirpc \
  -run 'TestNative(UsageObservation|ManualCompaction|ThresholdCompaction|OverflowRecovery|CancelManual|SummaryMissing|CrashDuring)'
node --test extensions/pi/usage-observation.test.ts
```

### 监督切片：进程监督与拒绝边界

代码：`probes/pirpc/supervision_test.go`，共享 test-only transient launcher；harness 只修复退出等待，未增加生产监督、权限或自动资源释放逻辑。此处“控制端退出”指 `systemd-run` waiter 被杀，**没有停止/破坏用户 systemd manager**。

| 场景 / 测试 | 预期 | 实际 | 判定与限制 |
|---|---|---|---|
| `TestChildExitDoesNotWaitForInheritedStdout` | 子进程退出不被后代继承 stdout/stderr 掩盖 | 独立 reaper + 两路有界 drain，<1s 返回 unresolved/unknown；持管道 sleep 仍活，由测试单独清理 | T 通过；不是后代已停证明 |
| `TestNativeSystemdSupervisorLossAndDeadline` | 控制端死后，不按连接结束释放资源；系统级期限独立有效 | 冻结 fixture Pi MainPID、杀 waiter；RPC <2s 退出后 cgroup 仍 populated；`RuntimeMaxSec=6s` + `TimeoutStopSec=1s` 后实际 `Result=timeout`，TERM-ignoring 二次 setsid shell 停止，cgroup 空/已移除、/proc 状态及 heartbeat 均核对 | N 通过；零模型请求，非 systemd manager 故障或 OS 沙箱验收 |
| `TestNativeSystemdExplicitStop` | 显式停止能终止忽略 TERM 的 detached 后代 | 停止自己的临时 unit，核对 cgroup、shell 状态、heartbeat；未结算命令不声称完成 | N 通过；不回滚既有副作用，不自动解锁业务资源 |
| `TestNativeUnavailableSupervisorFailsClosed` | 监督不可用时拒绝，不静默裸启动 | 仅 launcher 设置不存在的私有 bus，Open 失败，无 Session 文件、零模型请求；实际用户 manager 不变 | N 通过；不等于所有监督失效窗口已覆盖 |
| `TestCgroupPopulationUnknownIsNotEmpty` | 不把不可观测/非法状态当零进程 | 缺失、重复、非法 populated 值和不存在的路径均 error，0/1 单独识别 | T 通过；测试核对工具，不是持久资源准入实现 |
| `TestNativeAbortDoesNotCancelDirectRPCBash` | 识别两个取消域，不能仅据 Agent idle 声称全停 | `clear_queue` 然后 `abort` 成功但 heartbeat 继续；`abort_bash` 后 bash result.cancelled=true，实际 shell/heartbeat 停止 | **通用 abort 覆盖不足已确认**；正确的独立 bash 取消路径 N 通过 |

新增 6 个用例及既有协议/原生 MainPID crash 回归连续 **3 次 race 通过**；完整 `node scripts/verify-v3-phase0.mjs --personal --systemd` **18/18 检查通过**（未启用 systemd 的默认入口仍 17 项，跳过不算能力通过）。本轮监督实验模型请求均为 0；整套其他 CLI 用例仍由合成 Provider 驱动。复跑后无遗留本次 transient unit/fixture shell。

```sh
GROUPBOT_PI_RPC_BINARY="$(command -v pi)" GROUPBOT_PI_SYSTEMD_PROBE=1 \
  go test -count=3 -race -v ./probes/pirpc \
  -run '(TestChildExit|TestCgroupPopulation|TestNative(Systemd|AbortDoesNot|UnavailableSupervisor)|TestFastSettled|TestProtocol)'
```

未来生产必须持久关联 unit / invocation / 执行代次及资源，核对原生进程与所有后代、外部副作用；观察超时/权限错误/引用代次不符保持 unknown。测试中对先前已核对存在的 cgroup 允许“被移除 + 已知 shell 终止 + heartbeat 停止”的联合结论，**孤立的 not-found 不是生产可重分配证据**。离线文件/网络边界已作下面有限负例；在线出口/凭证隔离、manager 故障、恶意逃逸、重启后资源 fencing 尚未验证，继续拒绝 Autonomous 资格。

### 隔离实验收尾（不继续扩展）：离线 Profile 与持久化边界

代码：`probes/pirpc/isolation_test.go`；入口 `--sandbox`，bubblewrap 0.11.2。要求本机 managed Pi 安装布局及非特权 user/mount/PID/network 等 namespaces，必需挂载或能力不可用就拒绝，不提权、不用 try/share-net 回退。仅挂载 `/usr`、指定 Pi 安装、诊断扩展和生成的测试 Profile/workspace/Session，不挂载个人 HOME、全局凭证、宿主 `/run`/Docker/DBus。指定配置资源只读，生成的原生 state/锁、workspace/Session 允许写入。它是 **test-only 离线 Isolated Profile**，不是 Personal Profile 的透明替代，也不能访问在线模型。

| 场景 / 测试 | 预期 | 实际 | 判定与限制 |
|---|---|---|---|
| `TestNativeOfflineSandboxBoundaries` | 明确挂载/环境/网络边界，不只宣称独立 HOME | 可写 workspace；选定配置可读不可写；宿主 synthetic canary 的绝对路径/symlink/traversal/proc-root 读取受阻；外层 env marker 不继承、运行时 socket 路径不可见；宿主正向可连接的 loopback listener 在内不可达；NoNewPrivs/空有效 capability/禁止新 userns 通过 | N 通过；不读取真实秘密。内部被授权挂载的 auth 对进程可读，不声称凭证对 Agent 隐藏或任意恶意逃逸安全 |
| 同测试新引用 | 新建返回 ref 不等于 durable | 仅 setup/RPC bash 不产生 Session 文件，关闭后恢复明确拒绝 | **原生持久化边界已确认**；不得把启动 ACK 当持久接收 |
| `TestNativeOfflineSandboxLauncherDeath` | launcher 被杀后 detached 后代停止 | 本次隔离域内的 setsid heartbeat 停止，不将 namespace PID 当宿主 PID 发信号 | N 局部通过；未证明任意进程树/资源限额或生产组合监督 |
| `TestNativeSandboxMissingMountRefused` | 必需 mount 缺失时拒绝 | 仅删除本次生成 Profile，启动失败，无 Session、无模型调用、无裸 CLI 回退 | N 通过；不删除用户配置 |
| `TestNativeOfflineSandboxResume` | 原生真实文件可在隔离内恢复，不平台重放 | 隔离外只用 1 次本机合成请求生成原生文件，隔离内以同 ref/ID 重开两次并持久保存 bash 条目；内部零请求 | N 通过；不是在线隔离模型/真实质量证据 |

这 4 个测试在暂停前连续 3 次 race 通过，恢复后完整 `node scripts/verify-v3-phase0.mjs --personal --systemd --sandbox` **19/19 检查通过**；无真实模型 prompt。完整当前证据见 [v3-phase0-local.json](evidence/v3-phase0-local.json)，首次全量失败见 [v3-phase0-isolation-first-failure.json](evidence/v3-phase0-isolation-first-failure.json)。未启用 systemd/sandbox 的默认入口为 17 项，跳过不表示能力通过。全量 Go 回归关闭 native opt-in、之后独立执行全部原生专项，避免重复重型进程争用；原测试时限/断言未放宽。

失败与修复：整个 Profile 只读时 Pi 创建 `trust.json.lock` 报 EROFS，改为只保护指定配置/资源、允许生成状态目录写；初测误以为 bash-only 会话已有持久文件，现明确拒绝其恢复，并另用真实原生文件验证。首次全量 Go 运行旧 `TestCodexCancellationKillsDescendantProcessGroup` / `TestPiBridgeCancellationAbortsHTTP` 超过 3s/5s 启动期限；两项不改代码独立 3 次 race 通过，怀疑重型并发争用，未证明不存在其他时序问题。调整调度后一次重跑被用户暂停中断，**不计为通过**；只有本次完整复跑计为成功。初次失败原始报告保留，不以新成功抹去。

### 实际失败 F01：缺失 usage 被原生归一化为零

`TestNativeMissingUsageIsNotMeasuredZero` 中 Provider 完全不发送 usage，但 `get_session_stats` 返回 input/output/cacheRead/cacheWrite/total 全为 0。这与 Provider 真正报告 0 无法仅凭 RPC totals 区分。已报告 usage 的 fixture 中归一化 input=80、output=15、cacheRead=40、total=135（5 次合成请求），**这些不是实际 Token 或费用**。

局部改善：通过只读 `provider_stream_event` 获取已解析的 OpenAI-compatible usage（不是原始 HTTP 字节）；仅发送 `promptTokens/outputTokens/totalTokens/cacheReadTokens` 数字白名单，uncached 仅在输入/缓存均有效且缓存不超输入时相减，cacheWrite/实际费用保持 null。缺失字段不补零，不输出正文、headers、任意嵌套内容，不修改 Provider 对象。unsupported API/无 usage 事件不发回执，**没有回执=unknown，不能断言没调用**。

**新确认的覆盖缺口**：Pi 1.7.0 默认原生摘要请求未触发该 hook；有效和缺失 usage 两种摘要都实测零回执。源码交叉检查显示原生 Agent 的流回调与默认摘要的调用选项不同，仅作解释，不替代上述运行证据。不为了补齐观测而注册/替换 Provider、接管摘要或改 Pi 源码。当前 `compaction_end.result.usage` / Session totals 仍只是归一化值。

处理：保留未知，不以原生零值记账；观测无 request ID，累计 usage 可能重复，**禁止直接累计回执**。summary、background、重试的逐调用关联/去重及其他 Provider/传输覆盖仍待验证；真实费用需要独立可信来源或明确估算。不从 schema 字段存在推断已能可靠统计成本。缺失 usage 测试“PASS”是成功复现限制，**不是 A28 已完成**。

### 实际失败 F02：直接进程组终止遗漏原生 detached shell

`TestNativeDetachedShellCrashBoundary` 通过 RPC bash 在临时 workspace 启动写 heartbeat 的原生 shell。SIGKILL Pi 后再 kill Pi 进程组，shell 仍写入。实验随后根据测试已知 PID 杀掉该 shell 组并清理；不会遗留测试工作。

源码交叉核对：Pi 1.7.0 `core/tools/bash.js` 使用 detached child。单纯父 PID/PGID 退出，或 lease 过期，**不能证明冲突资源可释放**。当前裸 harness 不具备 Autonomous 资格；生产在未落实监督/隔离前必须拒绝该模式。

可逆缓解实验：`TestNativeSystemdCgroupCrashCleanup` 使用临时 user service（`KillMode=control-group`、`TimeoutStopSec=1s`、`RuntimeMaxSec=30s`；初始切片 stop timeout 为 2s），不写入全局 unit 配置。杀死 Pi MainPID 后，systemd 清理同 cgroup 的 detached shell，heartbeat 停止。该方案在本机实测通过，**仍非文件系统/网络沙箱，未接入生产且未验证恶意 cgroup 逃逸**；本轮补测了 waiter 丢失、挂起 Pi 与独立运行时限、显式停止及不可用 bus 拒绝；systemd manager 自身故障、生产恢复与资源 fencing 仍需验证。

### 原生配置与零空闲调用的冲突风险 F03

个人配置继承观察到 cacheWarming=`idle`、autoRetry=true、autoCompaction=true。原生自动行为不能被平台默认重写，同时无有效工作时零模型调用仍是目标。此元数据不是实际 idle 调用观测；后续须验证 Profile/进程回收/预算策略如何满足门槛，计入原生后台调用。不能为漂亮结果把个人设置悄悄改成 off，也不能漏算预热与压缩成本。

### 本次开发失败记录

监督初测仅按“最后停止”判断期限，实际可能由关闭管道使 Pi 自行退出，存在误判；已增强为冻结 fixture MainPID，RPC 退出后断言 cgroup 仍 populated，最后必须读到 systemd `Result=timeout`。直接子进程退出等待最初只修 stdout，stderr 的 os/exec 复制仍会因后代持有管道而阻塞；增加 WaitDelay，并让回归 fixture 同时持有两路管道。本轮 6 项新增测试/相关回归连续 3 次 race 及 18 项整套验证通过，不用“测试通过”掩盖先前断言不足。

压缩初测阈值测试在第二轮 settled 后才取 mark，等待 compaction_end 超时；日志显示压缩已在该轮 agent_end 后、settled 前完成。修复为触发前订阅并严格断言顺序。overflow 初测预期总请求 5，实际 6；核对两次原生 summary 请求（history+prefix）和合并摘要 usage 后，固定断言 6 及两个 agent_end，不放宽为任意请求数。修正后 11 个新增 CLI 用例连续 3 次 race 通过，17 项整套检查通过。上述失败/修正也写入 JSON developmentFailures。

首轮工具 fixture 未触发 echo：测试假定 OpenAI `content` 为字符串，而 Pi 发送 content blocks，结果 3 次请求且未见工具执行。修正 fixture 按 user content 表示识别标记，重跑达到实际 `tool_execution_end` 与 5 次请求；不是修改 Pi 或放宽工具通过条件。此修复后本地检查通过。前期一次源码索引 rg 表达式括号错误已改正重跑，不影响源码或验收结果。

## 后置验收与产品实现待办（不再阻塞无凭证开发）

1. **真实 Profile/模型调用和额度确认**：目前仅继承元数据；需用户确认是否采用当前 Profile/默认模型及允许的请求/时长或费用额度，不需要把密钥发到聊天。
2. **原生终端 A vs 接入单 Pi B**：未执行。须相同项目快照/工具配置/任务与验收、至少 3 次，记录冷/热缓存和时间窗口、质量/Token/实际费用与 unknown、中位数/范围；5% 是目标，当前结论 `inconclusive`，不使用合成 Provider 或 SDK 当真实对照。
3. **真实压缩质量、完整 usage 来源与后台成本**：本轮已补测合成 Provider 下的原生压缩/overflow/取消/崩溃；真实摘要质量仍未验。普通回复的只读 usage 观测局部通过，但摘要 raw hook 覆盖失败、后台和其他传输未验；保留 unknown，不关闭/接管原生行为。登录/常用扩展/RPC 兼容性和并发认证刷新需真实配置实测。
4. **持久投递与生产安全能力**：本实验无组织 DB delivery、scoped credential、完整审批绑定、生产进程监督/OS 隔离、健康恢复状态机，不把负面实验“通过”当能力验收。
5. **旧原生文件兼容与真实数据转换**：暂未获得部署快照；未执行生产 profile/ref/delivery 迁移、数量/权限核对、备份恢复和回滚演练。现有备份回归只证明旧方案基础。
6. **P0 72h 三成员自治、24h 空闲，三 Pi/竞品及 P1 混合组**：均未执行。不能用短时本地 fixture、预设数据或旧报告替代。

## 结论

**技术准备到此收口，下一项实质工作为 `v3-p0-chat`：原生 Profile／Session → 私聊 → 流式 Web。** 现有证据支持用完整 CLI＋合成 Provider 验产品工程链路，不支持“v3 P0 已实现”“真实模型登录已验证”“额外 Token ≤5%”或“无人值守稳定”。依据用户授权将真实验收后置，未知能力按 ADR 0016 分配到对应产品/安全/后置验收任务；不再连续扩展探针，不提前切用户数据或开放自治。
