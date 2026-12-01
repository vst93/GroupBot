# ADR 0018：可信本地手动私聊的原生执行/API 子切片

日期：2026-12-01。状态：**执行/API 工程子切片通过；Web 配置和状态闭环待接，`v3-p0-chat` 仍未完成。** 承接 [ADR 0017](0017-native-chat-profile-storage.md)，不改变 [ADR 0016](0016-v3-bounded-phase0-and-product-first.md) 的产品先行/真实验收后补顺序。

## 路径与原生所有权

将已经验证的 RPC transport 提升到 `internal/execution/pi/rpc.go`；`probes/pirpc/client.go` 仅作别名，旧实验与产品使用同一实现。新增 `chat.go`、`supervisor.go`、`internal/service/native.go`、`internal/storage/native_runs.go` 与薄 `extensions/pi/groupbot.ts`。

```text
owner HTTP → Message/Run/Inbox/pending delivery 事务 → 原生 claim
  → NativeInput（当前用户输入；仅新上下文附加一次组织身份）
  → 原始 Profile 引用 + systemd user service + 完整 Pi CLI RPC
  → submitted 落库 → 唯一 prompt 写尝试 → accepted ACK
  → text delta / 有限进度 SSE → agent_settled
  → 停止 cgroup 并验证原生文件 → CompleteNative 事务
```

- 不调用旧 `Store.Input`、Assembler、SDK Worker 或 `Store.Finish`；不从平台消息表拼接模型历史/工具结果/摘要，不注入旧记忆。后续 turn 只发本次消息。原生模型、重试、压缩和持久历史仍由 Pi 管理。
- 每 turn 冷启动完整 CLI，重开同一个原生 ID/file。先做有时限的冷进程方案，暂不宣称 warm pool、跨进程缓存命中或效率目标达成。
- `native_extension` 必须是显式绝对文件引用，且 `native_development=true`。不填 Extension 时保持引用/API-only，不启用模型执行；不存在的 Extension 在正常启动时拒绝，离线备份配置校验不要求宿主该路径存在。
- 执行前检查 CLI 可执行文件、cwd、Extension 和显式 `agent_dir` 的存在/类型；不得把不存在的 Profile 创建为新空目录。`--agent-dir` 直接引用用户选择的目录，空值保持原生环境选择，不复制配置。Profile 保存本身仍不是能力/登录验证。
- 检查实际加载的 status 命令路径、RPC 模式、idle 状态和原生 ID，再提交当前输入。斜杠命令在入队前拒绝，包括首轮；避免原生命令/模板变成未授权控制面。传输有帧/累计记录上限，错误不泄漏原始 native stderr 或 Provider 内容。

## 受限能力与监督边界

本子切片仅支持 **可信本地、用户手动发起、私聊**。Personal Profile 的 Extensions、Packages、环境和账号仍然受信任且可执行代码；这不是隔离沙箱、在线凭证隔离或自治授权。systemd unit 逐键继承服务环境覆盖值，也可能保留 user manager 的额外环境变量；不承诺严格环境 allowlist。

- 操作绑定审批尚未接入。薄 Extension 对所有 `tool_call` 返回 block + terminate，不隐式批准 read/bash/write 或用户工具；取消原生 Session switch/fork/tree。RPC UI 问询返回 cancelled，通知原文不透传展示。没有组织工具/scoped credential 入口，不借旧工具 API 伪造 v3 能力。
- 需要可用的 Linux user systemd manager/cgroup v2；启动 transient service，`KillMode=control-group`、独立 `RuntimeMaxSec=Profile.max_run_seconds`、`TimeoutStopSec=2s`。监督不可用不降级裸 CLI。
- 提交 prompt 前打开并观察**活的 `cgroup.events` 文件描述符**。停止以该已固定描述符的 `populated 0` 或内核移除后的 `ENODEV` 为证据，不以 PID/连接退出或 pathname/unit 消失推断释放。Linux 不允许删除仍驻留进程的 cgroup；可信代码主动逃到其他 cgroup 不在此边界内。
- 取消分开处理 `clear_queue → abort`、独立 `abort_bash`、systemd stop 和最终资源核对。API 的 cancelled 是用户意图，不先行证明进程停止；Session 的 quarantined/后续状态另行持久化。
- 当前 Service **原生进程全局串行**，即使配置允许更多 Run；数据库仍保留不同 Session 的独立映射/认领能力。存在任何 quarantined 引用就不启动新的原生进程，避免在未知共享账号资源上继续工作。跨会话并行、资源粒度锁/fencing/监督协调仍属于后续交付，不把保守串行说成 A06 全通过。
- Go 期限和独立服务期限可能先后获胜；在没观察到精确原因时报告 unknown，而非编造 deadline 回执。时长限制不是费用硬限，也不保证原生内部重试只有一次模型请求。

## 持久交付和结果语义

- `NativeDeliverySubmitted` 的事务成功是写 prompt 的前置屏障，保存实际 native ID；此时仍不证明文件已经存在。每条业务输入只有一次平台写尝试，不做自动重发。
- `accepted` 来自对应 prompt ACK。它不是持久接收/模型处理完成的证明；`agent_end` 也不是最终结算，必须等待 `agent_settled`（可能在重试/压缩之后）。
- 成功业务回复需要：本次 accepted、settled、已核对资源停止、匹配 ID/cwd 的原生文件持久存在。仅有 ACK、仅有 settled 或仅有父进程退出均不能发布成功。文件下次打开前另做完整 JSONL 格式校验；不修复或重建损坏文件。
- 资源仍未知 → quarantined；资源已停止但投递/引用不完整 → degraded；明确结算并保存原生引用 → ready。模型/tool-denied 失败可以是已结算而非成功。Inbox 仅在明确本次结算时确认，unknown 不自动吞掉用户指令。
- 取消赢过迟到的输出；失败或不确定的 stream delta 保留为展示事件，不作为最终 assistant 消息发布。重复成功结算被拒绝。服务重启保留 queued，先前运行中的引用保持 unknown/quarantined；不自动重放、换上下文或解除 quarantine。
- 所有原生 usage/费用暂存 **unknown/null**，不将原生归一化值（包括补零）冒充完整计费测量。既有 numeric usage 观察只作探针，不在本产品链虚构可相加账本。

## API、Web、迁移

实际 `Service.NativeChatEnabled()` 决定 `/status.native_chat_ready` 和发送门禁，而非 API 自报开关。true 只代表执行端已接线，**不保证当前 Profile 已登录、systemd 可用、真实模型已验或 UI 已完成**。HTTP 创建 Profile/Agent/Conversation 后可手动发送、订阅带游标的 SSE、取消并查询 native Session。浏览器关闭不停止服务执行。

本轮没有更改 Web：原生 Profile 创建/选择、受限能力说明、Session 状态/停止/错误/恢复显示，以及桌面/移动/键盘/状态/浏览器验收，是紧接着的工作。现有消息/SSE 组件可复用，但不以 HTTP 测试替代 UI 闭环。

没有新增或改写 migration；014 的 immutable Profile/generation/ref 被直接使用。开发模式仍只接受新库或已有原生开发库，未转换部署库，未切默认执行器；旧/新 Session 不共享。原有迁移 dry run、外键/数量/权限、备份/回滚回归本次重跑通过；真实部署停机/外部副作用核对、真实原生文件备份还原及切换资格不继承为完成。

## 验证与保留失败

完整命令、版本、计数和边界见 [v3-p0-native-execution.json](../evidence/v3-p0-native-execution.json)。

- T：172 个通过事件（含父测试/子用例），161 个叶测试通过；38 个测试 skip、1 个无测试包单列。使用 `go test -p 1 -count=1 -race ./...`，13 个包通过；vet/build/gofmt/diff、Extension TypeScript 和旧 Web 8/8 回归通过。
- N：12 个产品叶用例连续 **3 次 race 通过**：真实安装 Pi 1.7.0 + 生成 Profile + 本机合成 Provider，包括 HTTP/SSE、FIFO 排队、幂等、多轮/cold restart、同 ID/ref、取消、工具拒绝、落库屏障、扩展/监督不可用、deadline、模型错误/原生重试、进程崩溃/后代清理、损坏/变更引用拒绝。共 36 次叶通过，无 skip。
- 共享 transport 的完整 native 包回归（含既有 systemd/sandbox）：51 个叶测试通过；个人元数据测试未开启，单列 skip。产品 pinned-cgroup supervisor 另连续 3 次通过。
- 首个全量 Go 回归与前端类型/测试同时执行时，旧 `TestPiBridgeAuthenticatesAndRecordsProviderUsage` 返回 cancelled，旧 `TestPiBridgeCancellationAbortsHTTP` 报 provider never called。两项随后孤立 3 次 race 均通过；完整串行包回归通过。没有改旧断言或超时；资源争用仅为怀疑原因。
- 开发中 pinned-cgroup 测试发现移除后 Seek 也返回 `ENODEV`，不只 Read；修正后重复通过。曾加全局 busy SQL 门禁，破坏不同上下文独立认领测试；撤回该 SQL 条件，改在 Service 串行，数据库仅全局阻止 quarantined。首轮斜杠命令和不存在 agent-dir 的检查缺口在复核中修正并加负例。
- 没有真实模型调用、登录验证、费用/质量/A/B 或长期自治测试；没有新增 UI 截图或浏览器验收通过声明。
