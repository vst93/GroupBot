# v3 Phase 0：原生 Pi 并行验证报告

日期：2026-12-01。依据：`plan-v3/PLAN.md`、`NATIVE_INTEGRATION.md`、`ACCEPTANCE.md`、`BENCHMARKS.md`。**Phase 0 未完成；未切换生产执行链；不得进入依赖本验证的 P0 产品切换。**

迁移审计见 [V3-MIGRATION-AUDIT.md](V3-MIGRATION-AUDIT.md)，验收追踪见 [ACCEPTANCE-MAP.md](ACCEPTANCE-MAP.md)。本切片没有改 UI、业务数据库或用户 Pi 全局配置。

## 版本与入口

| 项 | 本次实际值 | 证据范围 |
|---|---|---|
| OS | Linux amd64，内核见 JSON environment | 其他平台未验证 |
| Go | go1.26.3-X:nodwarf5 | 本地 race/vet |
| Node | v26.2.0 | 用户 Pi CLI 自身运行依赖 |
| Pi CLI | 1.7.0，用户安装的 `pi` | `pi --help` 核对 `--mode rpc`、`-e`、`--session`；不是项目 SDK 启动器 |
| SQLite 驱动/引擎 | modernc.org/sqlite v1.63.0 / SQLite 3.54.1 | 真实临时库 WAL/FTS5/事务/恢复 |
| 原生 RPC | Pi 1.7.0 JSONL，无 JSON-RPC 2.0 envelope | get_state/get_commands/prompt/steer/follow_up/clear_queue/abort/get_messages/get_session_stats/bash |
| 生产旧实现 | 源码起点 6aadf73，schema 001–013 | 保留待迁移，不是新原生执行器 |
| systemd | 本机 user manager + cgroup v2 | 临时 service 故障实验；非生产部署、安全沙箱或所有宿主支持承诺 |

实施前已完整读取安装版 `rpc.md`、`rpc-commands.md`、`json.md`、`rpc-extension-ui.md`、`extensions.md`、配置/CLI/Session/消息/资源等相关文档，以及 RPC/Extension 示例。Pi MIT 许可证副本见 `docs/licenses/pi-1.7.0-MIT.txt`。文档和源码观察单列，不作为实际运行证据。

```sh
# 默认：临时生成测试 Profile、loopback 合成 Provider，不加载个人 Profile
node scripts/verify-v3-phase0.mjs

# 显式：附加个人配置元数据检查及临时 systemd user service 故障实验
node scripts/verify-v3-phase0.mjs --personal --systemd

# 仅运行原生 CLI 集成（普通 go test 不会擅自启动个人模型）
GROUPBOT_PI_RPC_BINARY="$(command -v pi)" go test -count=1 -race -v ./probes/pirpc
```

报告：`docs/evidence/v3-phase0-local.json`。`localChecksPassed=true` 只表示所列自动化测试通过，`phase0Accepted=false` 明确整体验收未完成。普通 `go test ./...` 不设置 opt-in 时会跳过真实 CLI 测试，**跳过不是通过**。该脚本保留原始测试 stdout/stderr；只提交复核过的脱敏结果，不提交原生 Session、配置、用户历史和凭证。

## 实现边界

- `probes/pirpc/client.go`：Go 直接启动完整 CLI，继承所选进程环境/cwd。Spec 没有模型、system prompt、history 或 compaction 字段；不调用 SDK、不重组上下文。创建必须显式，恢复不存在、损坏、错误 cwd、symlink 的引用拒绝并标 degraded，而非静默重建。
- JSONL 只按 LF/CRLF 拆分，接受字符串内 U+2028/U+2029；有帧/总采样容量限制。先订阅后提交，按 command ID 匹配回复；读取事件不因 ACK 返回而停止。stderr 与协议分离，当前丢弃原生诊断正文以防扩展泄密；生产需安全诊断引用，尚未实现。
- 同一 canonical 路径使用 Linux advisory lock 防止**harness 之间**双写。原生终端、旧执行器和 hardlink 别名不保证遵守该锁，测试仅用新建私有临时 Session，不打开用户正在用的 Session。生产还需统一 ownership/fencing。
- `Cancel` 先 clear_queue 再 abort：只 abort 时原生队列仍可能继续。进程关闭有期限并清理其进程组；这不覆盖脱离组的子进程，见下面负面结果。没有自动重试投递或未知副作用。
- `extensions/pi/phase0-probe.ts` 只有只读元数据命令、无副作用确认对话、echo 测试工具；不 hook/重写 system prompt、模型 payload、历史、压缩或原生工具。仅经 `-e` 加载，不全局安装。**它不是生产协作 Extension，没有实现 scoped credential/组织工具授权。**
- `/groupbot-probe-inventory` 提交前先经 get_commands 确认存在，避免扩展加载失败后 slash 文本落到模型；handled ACK 不等待不存在的 agent_settled。

## 实测结果与证据等级

| 场景 / 可重复步骤 | 预期 | 实际 / 证据 | 判定与限制 |
|---|---|---|---|
| 个人配置：`TestPersonalProfileMetadataOnly` | 不复制配置、不发模型任务，读取 Pi 已加载资源，前后关键文件相同 | 继承默认 provider `magpie` / model `group/dsv41`；16 skills、1 context file、4 packages、25 extension commands，其中 20 来自 package；settings/models/auth 内容比较相同；未观察 agent_start | **元数据部分通过**；登录可用性、常用扩展功能与真实调用未验；不承诺所有配置/扩展外部行为 |
| 临时 Profile：`TestNativeContinuityInheritanceAndTools` | CLI 自行加载 auth/models/settings/Skill/Extension/package/AGENTS | local Provider 校验测试认证；加载 canary 资源及工具；5 次合成请求跨多任务与重启，Session ID/file 相同，历史标记各出现一次，真实工具 transcript 恢复 | **真实 CLI + 合成模型通过**；不是个人真实模型/成本质量证据 |
| ACK/排队：`TestNativeQueueRetryCancelAndCrash` | ACK 不等于完成；运行中 steer/follow_up 到达最终 settled | 阻塞 Provider 时先收到 started ACK 而无 settled；解锁后 3 次模型请求处理原任务/steer/follow-up | **真实 CLI + fixture 通过**，尚无产品 delivery 状态机 |
| 原生重试：同测试注入 HTTP 503 | agent_end 后可能继续，不能提前结束业务 Run | 出现 auto_retry_start、2 个 agent_end 后最终 agent_settled | **真实 CLI + fixture 通过**；压缩/overflow 重试还未验证 |
| 取消：同测试 clear_queue → abort | 待处理 follow-up 不得继续触发模型 | 原生 settled.aborted=true，排队请求未执行 | **真实 CLI + fixture 通过**；已发生外部副作用不回滚 |
| SIGKILL：同测试在 Provider 接收后杀进程、恢复原 ref | 无 settled 则不声称完成，不自动重放 | client 返回 unresolved delivery unknown；恢复可读中断 user marker，无新的 Provider 请求 | **真实 CLI + fixture 通过**；无 DB delivery 持久化，非 exactly-once/掉电 fsync 证明 |
| 审批：`TestNativeApprovalAndParallelConfiguration` | approve/deny/timeout 匹配请求 ID | 三种 UI 确认结果正确；无业务动作 | **传输通过**，不是 A21 的身份/资源/参数/时效授权验收 |
| 并发：同测试两个 cwd/ref，共用测试 Profile | 一个 Session 阻塞时另一个可执行，不串会话，不改配置 | 两真实 Pi 进程并行；会话不含另一方 marker；settings/models/auth 前后相同 | **fixture 配置安全通过**；未测个人 OAuth 并发刷新及所有用户扩展 |
| 协议故障/引用校验：`client_test.go` | 乱帧/超大帧/退出/超时拒绝，不重试；快完成不丢失 | fake CLI 覆盖上述及 20 并发 ID 回复、missing/corrupt/torn/wrong-cwd/symlink/existing-new 拒绝 | **确定性客户端测试通过**，不冒充原生/模型质量证据 |
| SQLite/旧业务回归 | WAL、中文检索、事务队列、唯一认领、备份/恢复有效 | probes/sqlite、probes/migration、storage/backup race 等通过；完整命令见 JSON | **复用基础通过**；不是 v3 native ref 迁移/回滚完成 |

### 实际失败 F01：缺失 usage 被原生归一化为零

`TestNativeMissingUsageIsNotMeasuredZero` 中 Provider 完全不发送 usage，但 `get_session_stats` 返回 input/output/cacheRead/cacheWrite/total 全为 0。这与 Provider 真正报告 0 无法仅凭 RPC totals 区分。已报告 usage 的 fixture 中归一化 input=80、output=15、cacheRead=40、total=135（5 次合成请求），**这些不是实际 Token 或费用**。

处理：保留未知，不以原生零值记账；后续只读、无上下文修改的原始 usage 观测方案需验证传输覆盖，供应商账单费用仍独立。不得从 schema 字段存在推断已能可靠统计真实成本。缺失 usage 测试“PASS”是成功复现限制，**不是 A28 已完成**。

### 实际失败 F02：直接进程组终止遗漏原生 detached shell

`TestNativeDetachedShellCrashBoundary` 通过 RPC bash 在临时 workspace 启动写 heartbeat 的原生 shell。SIGKILL Pi 后再 kill Pi 进程组，shell 仍写入。实验随后根据测试已知 PID 杀掉该 shell 组并清理；不会遗留测试工作。

源码交叉核对：Pi 1.7.0 `core/tools/bash.js` 使用 detached child。单纯父 PID/PGID 退出，或 lease 过期，**不能证明冲突资源可释放**。当前裸 harness 不具备 Autonomous 资格；生产在未落实监督/隔离前必须拒绝该模式。

可逆缓解实验：`TestNativeSystemdCgroupCrashCleanup` 使用临时 user service（`KillMode=control-group`、`TimeoutStopSec=2s`、`RuntimeMaxSec=30s`），不写入全局 unit 配置。杀死 Pi MainPID 后，systemd 清理同 cgroup 的 detached shell，heartbeat 停止。该方案在本机实测通过，**仍非文件系统/网络沙箱，未接入生产且未验证恶意 cgroup 逃逸**；服务/监督器故障与资源 fencing 仍需继续验证。

### 原生配置与零空闲调用的冲突风险 F03

个人配置继承观察到 cacheWarming=`idle`、autoRetry=true、autoCompaction=true。原生自动行为不能被平台默认重写，同时无有效工作时零模型调用仍是目标。此元数据不是实际 idle 调用观测；后续须验证 Profile/进程回收/预算策略如何满足门槛，计入原生后台调用。不能为漂亮结果把个人设置悄悄改成 off，也不能漏算预热与压缩成本。

### 本次开发失败记录

首轮工具 fixture 未触发 echo：测试假定 OpenAI `content` 为字符串，而 Pi 发送 content blocks，结果 3 次请求且未见工具执行。修正 fixture 按 user content 表示识别标记，重跑达到实际 `tool_execution_end` 与 5 次请求；不是修改 Pi 或放宽工具通过条件。此修复后本地检查通过。前期一次源码索引 rg 表达式括号错误已改正重跑，不影响源码或验收结果。

## 尚未完成的出口

1. **真实 Profile/模型调用和额度确认**：目前仅继承元数据；需用户确认是否采用当前 Profile/默认模型及允许的请求/时长或费用额度，不需要把密钥发到聊天。
2. **原生终端 A vs 接入单 Pi B**：未执行。须相同项目快照/工具配置/任务与验收、至少 3 次，记录冷/热缓存和时间窗口、质量/Token/实际费用与 unknown、中位数/范围；5% 是目标，当前结论 `inconclusive`，不使用合成 Provider 或 SDK 当真实对照。
3. **原生压缩、overflow、usage 原始来源与后台成本**：保留原生上下文所有权，验证自动行为而非关闭/重写；登录/常用扩展/RPC 兼容性和并发认证刷新需真实配置实测。
4. **持久投递与生产安全能力**：本实验无组织 DB delivery、scoped credential、完整审批绑定、生产进程监督/OS 隔离、健康恢复状态机，不把负面实验“通过”当能力验收。
5. **旧原生文件兼容与真实数据转换**：暂未获得部署快照；未执行生产 profile/ref/delivery 迁移、数量/权限核对、备份恢复和回滚演练。现有备份回归只证明旧方案基础。
6. **P0 72h 三成员自治、24h 空闲，三 Pi/竞品及 P1 混合组**：均未执行。不能用短时本地 fixture、预设数据或旧报告替代。

## 结论

可以保留现有业务模块并沿原生 CLI 路径继续 Phase 0；目前证据支持“并行验证路径可运行”，不支持“v3 P0 已实现”“真实模型登录已验证”“额外 Token ≤5%”或“无人值守稳定”。失败及缺口保持可见，未绕过到功能/UI 扩张。
