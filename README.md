# GroupBot

自托管的通用 Agent 组织，以聊天和小组协作为主要入口。

**唯一产品与架构基线是 [`plan-v3/`](plan-v3/README.md)。** GroupBot 管理组织身份、组、消息、权限、记忆、目标、任务、审批、调度及成果引用；原生 Agent 独占模型上下文、工具循环、Session、Compaction、模型配置与缓存。原生 Pi 通过用户安装的完整 CLI、RPC 与薄 Extension 接入；不内嵌 Pi SDK、不重组模型历史、不强制中央 Agent。

真实模型、费用质量对照及长时自治验证保留为后置必需验收；没有凭证或额度时继续推进不依赖它们的工程工作，但不把待验能力标为通过。默认不启用无人值守自治，不以未知费用作为零费用。

## 当前状态

- 已交付：原生 Profile／独立 Session 到私聊、流式 Web、停止及恢复展示；受限原生群聊/子话题与逐事件投递、运行代次、unknown 不自动重放；作用域记忆与撤权。
- 正推进 P0 Goal/Task 与受门槛保护的 Durable Group Loop：包括同 Goal Task 依赖、就绪任务自动排队、每日运行/成本限制、未知费用 fail-closed、显式配置的失败退避与无进展暂停，以及 Owner 暂停/恢复控制。
- Goal 预算和 Loop 监督仅在显式启用的原生开发库中可配置；已有普通数据目录不自动应用后续迁移或切换执行器。Web 会明确显示默认无限/未启用状态；不支持的数据库对写入请求返回拒绝。
- Artifact 支持关联独立 Go 测试执行者的签名回执，验收仍需 Owner 审阅。Drive 已提供按需候选查询，Human Inbox 已提供 owner 摘要。自动触发、审核/恢复工作流、生产安全与迁移资格、真实模型质量与费用和长时自治仍待完成。

详细进度、限制和验证等级见 [`docs/STATUS.md`](docs/STATUS.md)、[P0 验收映射](docs/ACCEPTANCE-MAP.md) 与 [脱敏工程证据](docs/evidence/README.md)。

## 本地运行

基础 Web/PWA 与 Owner API 使用同一 Go 服务，可构建 Linux、macOS（含 Apple Silicon）和 Windows x64 版本。用 Go 1.26.3+ 构建，二进制已内嵌 Web 资源。重新构建前端时需要 Node.js 22.19+。

```sh
mkdir -p .tmp
go build -o .tmp/groupbot ./cmd/groupbot
.tmp/groupbot init --data-dir "$HOME/.groupbot"
.tmp/groupbot serve --data-dir "$HOME/.groupbot"
```

在 Linux/macOS 上，普通 `init` 会创建可使用原生 Pi 的新开发工作区；`init --legacy` 仅用于旧执行器兼容测试。已有数据目录不会被重新初始化或自动切换。

首次初始化会生成 `$HOME/.groupbot/owner.token`。在浏览器打开 `http://127.0.0.1:8080`，使用文件中的 token 登录。默认仅本机监听。妥善保管数据目录与凭证，不要提交 token、数据库、原生 Session 或运行数据。默认配置不等于原生 Agent /自治运行授权。

Windows PowerShell 使用以下命令从一个新的私有数据目录启动本机服务。

```powershell
go build -o groupbot.exe ./cmd/groupbot
.\groupbot.exe init --data-dir "$env:USERPROFILE\.groupbot"
.\groupbot.exe serve --data-dir "$env:USERPROFILE\.groupbot"
```

Windows 版使用 NTFS 访问控制保护凭证和数据目录，基础聊天使用 `mock`。本机 Pi 原生执行的进度见下文。

### 在本机与远端之间切换

直接运行构建好的 `groupbot`（Windows 为 `groupbot.exe`），或运行 `groupbot desktop`，即可初始化本机工作区、启动内置服务并打开系统浏览器。已有数据目录会继续使用。关闭终端中的 GroupBot 进程会停止本机服务。也可运行 `groupbot desktop --remote https://groupbot.example.com` 直接进入远端工作区。

在登录页或 **设置 → 所有者访问 → 切换服务** 打开目标工作区。桌面可使用本机服务（默认 `http://127.0.0.1:8080`），也可输入远端服务的 HTTPS 首页地址。自定义本机端口可填在同一地址栏。手机直接打开远端地址，并可在登录页切换服务。凭证和登录状态按服务地址保存。消息、任务和正在执行的 Run 归原服务管理。

Linux、macOS 和 Windows 均为桌面服务端目标，共用 Go 后端和内嵌 Web 界面。三端当前的运行与构建进度见 [状态记录](docs/STATUS.md)。

### 原生 Pi 私聊开发模式

原生聊天使用服务主机上安装的完整 Pi CLI。Linux 使用 user systemd 与 cgroup v2。macOS 使用 `/usr/bin/sandbox-exec` 和独立的限时监督进程，手动聊天时原生进程只能在单个进程内工作。需要派生子进程的扩展受此限制。Windows 本机的 `GET /api/v1/status` 返回 `native_chat_ready=false` 和 `native_chat_unavailable_reason="native_platform_unsupported"`。在开发库发送原生消息会收到 HTTP 409 和同一原因码。新建 Linux 或 macOS 桌面工作区时，`groupbot desktop` 会接通内置扩展。登录后直接选 **Agent → 创建 Agent → 系统 Pi（当前配置）**，确认信任即可。服务会从启动账号的 `PATH` 查找 `pi`，沿用 Pi 的模型与登录。找不到时表单提供安装与重新检测入口；选择「自定义 Profile」可指定其他 CLI、工作目录或配置目录。详细步骤、API、停止/恢复语义及限制见 [`docs/NATIVE-CHAT-DEVELOPMENT.md`](docs/NATIVE-CHAT-DEVELOPMENT.md)。

该模式是可信本地代码：Pi 的用户扩展以当前 OS 账号权限运行，不是沙箱。不得装载不可信扩展、暴露 Owner bearer token，或将此开发库直接用于现有生产数据。发送真实模型请求需使用者明确授权并自行确认额度；自动化回归使用合成 Provider，不调用远程模型。

### Goal 预算与监督

在支持相应迁移的开发库中，从 **目标** 工作区为选定 Goal 配置 UTC 每日调度运行上限、USD 成本上限、连续失败阈值、指数退避范围及可选无进展暂停时限。空预算表示不设该类上限；loop 监督需显式保存才启用。未知 usage/cost 会保守阻止继续调度，不作为零费用。

退避不会自动重放失败或未知副作用；达到限制会暂停新调度，Owner 可核对后显式恢复。Watchdog 按持久化的 Task/Job/Run 状态工作，不判断语义质量、不制造任务，也不在空闲时调用模型。上述边界不能替代生产级费用预留、进程监督、安全资格或真实长时验收。

### 查看 Drive 候选任务

在独立开发库中，Owner 可调用 `GET /api/v1/goals/{goal_id}/drive-candidate/{agent_id}`，查看该组成员当前可考虑的一项已有 Task。成员须已启用 L2 或 L3 Drive，组和 Goal 处于活动状态。Go 优先选择标题或工作类型包含完整 focus 文本的候选，再按创建时间和 ID 排序。已有调度记录的 Task 留给原调度或人工核对流程。

响应含 `reason` 与 `candidate`。`ready` 返回 Task ID、标题和会话 ID；`idle` 表示没有候选。`drive_inactive`、`scope_inactive`、`budget`、`backoff` 和 `reconciliation_required` 说明本次查询被哪项条件挡住。查询只读，重复查看同一条建议不会认领、派发或调用模型。

### 原生群聊任务与成果

在 Web「任务」中选择原生小组，按需指定「允许维护此任务的原生成员」。不选择成员时，原生 Agent 只能查询，不能认领或修改。Owner API 创建任务的可选字段为 `native_agent_id`。创建任务不会启动模型；在群聊中向所选成员手动发送工作指令后，其 `groupbot_collaborate` 工具可 `list_tasks`、`claim_task`、`register_artifact` 和 `update_task`（完成或释放）。成果由 Agent 登记索引，不授予文件、shell、审批或后台执行权限。指定原生成员的任务不接受 Workspace 写锁。

操作绑定当前 Run、Session、成员和执行代次。完成需满足任务的 JSON/项目测试要求，Owner 批准另行处理。相同调用 ID 重试返回同一结果；改参数须使用新的调用 ID。执行结束仍未完成的认领进入 Human Inbox 待复核；Owner 只能在执行结果和资源状态允许时重置。需要 Owner 回执的任务，当前须在该 Run 有效期间提交证据，否则保留待复核，不能用新 Run 冒用旧认领。依赖完成可生成后继 Job，但当前手动模式不会派发原生后台 Job；自动接力仍待接入。

### 核验 JSON 成果

对于验收条件为「文件是合法的 UTF-8 JSON」的 Task，在 Artifact 的 `content_hash` 登记 `sha256:` 加原文件的 64 位小写十六进制摘要。Owner 在显式开发库中向 `PUT /api/v1/artifacts/{id}/checks/json` 提交原始字节，使用 `Content-Type: application/octet-stream`，上限 1 MiB。服务端核对摘要后执行 `utf8.Valid` 和 `json.Valid`，保存 `utf8-json-syntax/v1` 回执。哈希不匹配返回 409。有效回执的 `passed` 字段记录具体文件的语法检查结果。

`GET /api/v1/artifacts/{id}/checks/json` 可读取同一回执。核验者可对原文件运行 `sha256sum` 比对摘要，再用 Go 标准库对同一字节切片复算 `utf8.Valid(b) && json.Valid(b)`。项目测试是否通过仍需对应测试套件的独立执行记录。

### 核验项目测试执行记录

在 Web「任务」页可勾选「要求独立执行者签名确认 Go 项目测试通过」，并将目标版本填写为 `git:<完整的小写提交哈希>`。Owner API 创建任务使用 `required_test: "go-test/v1"` 和同样的 `target_version`。该要求仅在显式开发库启用。普通任务无需添加验收要求。

「目标 → 成果证据」可上传最大 32 KiB 的签名回执 JSON。缺失、失败、版本不匹配或上一轮 Run 的回执不能完成任务；通过回执须对应本次认领 Run、Task、Artifact 和任务指定的 Git 提交。若同时选择 JSON 语法要求，同一 Artifact 须满足两项检查。重复执行各留一条回执，历史失败仍可复核；一条有效的成功回执即可满足该项要求。Owner 批准成果仍需单独操作。原生 Pi 可通过 Owner 明确指定的任务授权调用 Task/Artifact 工具，方式见下文。

Owner 可从独立执行者导入固定命令 `go test -count=1 ./...` 的回执。在开发库的 `config.json` 设置 `test_receipt_public_key` 为执行者 32 字节 Ed25519 公钥的标准 Base64 编码。私钥由执行者单独持有。登记项目 Artifact 时将 `version` 设为 `git:<完整提交哈希>`。

执行者在该提交的干净工作副本运行命令，保存 stdout 与 stderr 的合并原始字节，记录实际退出码并对日志计算 SHA-256。为每次执行分配独立 UUID。签名输入是以下各行的 UTF-8 字节，行间和最后一行末尾各有一个 LF。四个 ID 使用规范的小写 UUID，提交和摘要使用小写十六进制，退出码是 0–255 的十进制整数。

```text
groupbot/test-receipt/v1
<execution_id>
<artifact_id>
<task_id>
<source_run_id>
<commit>
go test -count=1 ./...
<output_sha256>
<exit_code>
```

用 Owner API `POST /api/v1/artifacts/{id}/test-receipts` 提交对应字段的 JSON，另含 `command` 和标准 Base64 的 `signature`。用 `GET /api/v1/artifacts/{id}/test-receipts/{execution_id}` 保存回执，再用独立获得的公钥校验原始日志。

```sh
node scripts/verify-test-receipt.mjs receipt.json combined.log "$RUNNER_PUBLIC_KEY_BASE64"
```

校验程序退出码 0 表示签名和日志有效且项目命令成功，1 表示签名和日志有效且项目命令失败，2 表示无法验证。重试保留之前的失败记录。Owner 需判断该命令与具体 Task 验收条件是否相符。证明力度取决于对执行者的信任，包括工作副本、测试环境及私钥保管。

## 开发与验证

```sh
# Web/PWA
npm run typecheck:web
npm run test:web -- --no-file-parallelism
npm run format:check
npm run build:web

# Go
go test -p 1 -count=1 -race ./...
go vet ./...
go build ./cmd/groupbot

# 有界原生技术准备回归（合成 Provider；可选个人元数据/systemd/sandbox 探测）
node scripts/verify-v3-phase0.mjs
```

Go 完整 race 回归采用串行包调度以避免共享资源争用；Web 单文件串行调度避免已知的间歇性短超时测试互相干扰。Opt-in 原生 CLI 探测需按 [`docs/V3-PHASE0.md`](docs/V3-PHASE0.md) 明确启用，跳过不算能力通过。命令通过只代表相应工程检查通过，不代表真实模型、实际成本、自治或 P0 整体验收完成。

每个通过验证的工程切片提交并推送到已确认的 `origin/main`；不强推。迁移现有用户数据前必须先暂停工作、核对未知副作用、备份数据库与原生引用、dry-run、检查数据/权限/外键并演练回滚。Web/PWA 优先；不开发原生桌面或手机客户端。

## 规划与证据

- [当前产品规划与架构基线](plan-v3/README.md)
- [当前工程状态](docs/STATUS.md)
- [迁移审计](docs/V3-MIGRATION-AUDIT.md)
- [A01–A38 验收映射](docs/ACCEPTANCE-MAP.md)
- [真实模型验证授权与记录规范](docs/REAL-MODEL-TESTING.md)
- [证据目录与边界](docs/evidence/README.md)

## 许可证

Copyright (c) 2026 vst93。采用 [Apache License 2.0](LICENSE)。第三方依赖保留各自许可证，副本见 [`docs/licenses`](docs/licenses)。
