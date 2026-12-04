> **迁移期现有实现参考（v2 执行链）**：本文件描述当前仍可运行的旧 API/配置，不是 v3 设计依据，也不代表 Pi RPC 已接入生产。不要按此新增 SDK/Assembler 功能；v3 迁移范围见 [V3-MIGRATION-AUDIT.md](V3-MIGRATION-AUDIT.md)，状态见 [STATUS.md](STATUS.md)。现有数据与 API 暂不破坏性改动。

# GroupBot 服务 API：P0 私聊、小组、工作与记忆；P1 控制与调度基础

当前服务支持 mock，以及显式配置的原生 Pi Runtime；同一 Go 二进制也提供 React/Vite 构建的 Web/PWA 静态资源。所有业务路由使用 `/api/v1` 前缀，除 GET /healthz 外均要求 `Authorization: Bearer <owner token>`。静态页面不含密钥，浏览器通过 bearer header 访问业务 API。token 在数据目录的 owner.token 文件中；身份由服务端绑定，JSON 中不接受 owner_id 等身份覆盖字段。

## 初始化与运行

```sh
mkdir -p .tmp
go build -o .tmp/groupbot ./cmd/groupbot
.tmp/groupbot init
.tmp/groupbot serve
```

默认目录 `~/.groupbot`，默认监听 `127.0.0.1:8080`。可在 init、serve、backup 和 restore 中传入 `--data-dir /absolute/path`，或设置 `GROUPBOT_DATA_DIR`。初始化不会覆盖已有配置/token，不会打印 token。

正式部署使用 `npm run build:web` 生成嵌入式静态文件，再构建 Go 二进制；Go `embed` 将 Web/PWA 打包进同一个可执行文件。生产二进制不依赖 Vite 服务或外部 CDN。首次访问 `/` 输入 owner token（可从私有数据目录的 `owner.token` 读取）。浏览器 token 保存在本地存储，通过 Authorization header 发送；service worker 只缓存应用壳和同源静态资源，不缓存 `/api/`、`/healthz` 或凭证。没有网络时可打开缓存的应用壳，但私有历史与写入仍要求服务在线。

### Web 开发与验证

```sh
npm ci --ignore-scripts
npm run dev:web       # Vite 代理 /api 和 /healthz 到 127.0.0.1:8080
npm run typecheck:web
npm run test:web
npm run smoke:web     # 本机 Go mock 服务 + Chromium；不访问远程模型
```

`smoke:web` 需要 Chromium；可用 `CHROMIUM_PATH` 指定可执行文件。正式部署前必须运行 `npm run build:web`，生成文件位于 `internal/webui/dist/` 并随 Go embed 打包。模型凭证不会通过 Web API 配置或显示；须按下文编辑私有 config.json 并设置宿主专用环境变量。

`config.json`：

```json
{
  "listen": "127.0.0.1:8080",
  "max_concurrent_runs": 4,
  "max_agent_runs": 3,
  "max_group_runs": 4,
  "context_max_bytes": 16384
}
```

`GROUPBOT_LISTEN`、`GROUPBOT_MAX_CONCURRENT_RUNS`、`GROUPBOT_PI_WORKER` 和 `GROUPBOT_CODEX_PATH` 可覆盖对应配置。`codex_path` 可选；配置它只启用 Codex adapter，不验证 CLI 登录、服务连通性或可用额度。Codex 的本地模型项须指定 `"runtime":"codex"`，不得配置 `api`、`base_url` 或 `api_key_env`；这些配置使用运行服务进程的 Codex CLI 登录态。全局、Agent、Group 并发范围均为 1–32，上下文范围 1024–1048576 字节。当前外部访问需要用户自行提供 HTTPS 反向代理；本轮没有生产部署承诺。

## P1：Mission / Goal / Drive、Owner 控制、Artifact 与调度

P1 功能尚在逐切片开发；下述 API 是有限能力，不代表持续自治、独立评审或 Codex 的真实模型协作已经完成。

- `GET|POST|PATCH /api/v1/groups/{id}/mission`：每组可选 Mission；无 Mission 时 GET 返回 JSON `null`。Mission/Goal 编辑与 Goal 状态迁移使用 `expected_revision`。活动/租约工作存在时 Mission pause/archive 会冲突；含未完成 Goal 的 Mission 不可归档。
- `GET|POST /api/v1/groups/{id}/goals`、`GET|PATCH /api/v1/goals/{id}`、`POST /api/v1/goals/{id}/transition`：Goal 初始为 draft，显式 `start` 后 active；支持 pause/resume/cancel/complete。每次 transition 都需 `expected_revision`。Goal-linked Task 仅在 Goal 与 Mission 均 active 时可认领；完成 Goal 需要任务和 Artifact 审核闭环。
- `GET|PATCH /api/v1/agents/{id}/drive`：owner 控制 Agent 的 L0–L3 initiative、focus、enabled 与 revision。Drive 仅配置状态，未触发自治调度。
- `GET|POST /api/v1/groups/{id}/jobs`、`GET /api/v1/jobs/{id}`、`POST /api/v1/jobs/{id}/cancel`：显式入队的持久任务，需同组 Goal 或 pending Task、组成员 Agent、每组唯一 event key。Payload 为不可信 JSON object，最大 16 KiB。重复 event key 冲突；发送消息以 scheduler job ID 幂等。仅传 `task_id` 时，若 Task 关联 Goal，Job 会继承该 Goal scope；因此 Goal/Mission 暂停仍会挡住任务 Job 认领，恢复后继续原队列。
- `GET|PATCH /api/v1/groups/{id}/control` 使用 running/paused/stopped 与 `expected_revision`。pause/stop 在同一事务中关闭新群聊与 Job 准入，取消待处理 Run 和未开始或等待中的 Job，随后通知执行中的 worker 退出。等待超时或请求断开时，已提交的暂停或停止仍然生效，可通过 GET 核对。worker 退出前拒绝恢复。`stopped` 需要单独恢复流程。原生资源状态以 Session 的监督核对为准。
- `GET|PATCH /api/v1/groups/{id}/native-autonomy` 是 Native Group 的 Owner 级后台准入开关，使用 `expected_revision`；无记录默认关闭。PATCH body 为 `{ "enabled": true|false, "expected_revision": n }`。开启后，Native `CreateJob` 仍必须绑定 Goal 或 Task，且 `ClaimJob` 会再次检查 Group running、Goal/Mission active、Task pending、依赖证据、Goal 预算和 Goal Loop backoff/Watchdog；Native fencing、未知结算与资源释放门禁继续生效。关闭只阻止后续 Claim，不自动终止已租约工作。该入口是受监督自治的工程准入，不代表真实模型、长时运行、OS sandbox、细粒度并行或正式验收。
- `GET /api/v1/groups/{id}/artifacts`、`POST /api/v1/artifacts/{id}/review`：列出成果记录并按 revision 批准/退回。Agent 通过 Go Run tool `register_artifact` 提交；URI/hash/summary 是未验证声明，并不证明测试运行。Goal Task 完成会记录对应的 `completion_run_id`，Owner reset 后需由新尝试提交并获批 Artifact；旧尝试的 approved Artifact 不会满足新的 Goal 完成门槛。
- `GET /api/v1/groups/{id}/approvals`、`POST /api/v1/approvals/{id}/review`：查看与决定 Agent `request_approval` 创建的提案。参数只接受有限 JSON object；敏感键拒绝。决定只记录授权结论，不触发动作或提升权限。

Job lease 带 attempt、单调 fence、owner、heartbeat/deadline；只有正确 owner/fence 才能 heartbeat/finish。Watchdog 将过期 lease 标为 `interrupted`，不自动重放可能已产生副作用的工作。Owner 可 `POST /api/v1/jobs/{id}/resolve` 提交 `{ "action":"reconcile", "expected_fence": n }`；只对 `lease_expired` 状态有效，将原 Job 排队复核。调度器在同一事务写入消息与 Run、关联 Job 并记录审计事件。旧版本留下的未关联排队 Run 要等 Owner 核对并恢复关联后才能认领。核对复用 `scheduler/<jobID>` 消息键。已有 Run 时关联原记录，保留其投递与执行状态。该确认不是外部副作用 exactly-once 保证，仍须复核 Run/Artifact。服务把显式 Job 投递给指定 Agent，并依据 Run 终态完成 Job；这不是定时器或无人值守的持续自主循环。详细边界见 [ADR 0010](adr/0010-p1-goals-leases-and-user-control.md) 与 [STATUS.md](STATUS.md)。

## 启用原生 Pi

先安装依赖并编译 Worker：

```sh
npm ci --ignore-scripts
npm run build:worker
export GROUPBOT_PI_WORKER="$PWD/workers/pi/dist/worker.js"
read -r -s -p 'Provider API key: ' GROUPBOT_MODEL_CHAT_KEY
export GROUPBOT_MODEL_CHAT_KEY
```

将模型追加到数据目录 config.json 的 models 数组。下面的 YOUR_MODEL_ID 必须替换为 Provider 实际提供的模型 ID；endpoint/API 也应与目标服务一致。该配置示例不代表已经验证此远程模型。

```json
{
  "listen": "127.0.0.1:8080",
  "max_concurrent_runs": 4,
  "max_agent_runs": 3,
  "max_group_runs": 4,
  "context_max_bytes": 16384,
  "models": [{
    "id": "chat",
    "name": "私聊模型",
    "provider": "configured-provider",
    "model": "YOUR_MODEL_ID",
    "api": "openai-completions",
    "base_url": "https://api.openai.com/v1",
    "api_key_env": "GROUPBOT_MODEL_CHAT_KEY",
    "context_window": 16384,
    "max_output_tokens": 512,
    "timeout_ms": 30000,
    "max_requests_per_run": 2
  }]
}
```

重新运行服务。也可在 config.json 中设置绝对路径 pi_worker；模型配置在启动时读取，当前没有写入模型/凭证的 HTTP 路由。支持 openai-completions、openai-responses、anthropic-messages；仅允许 HTTPS 或 loopback HTTP，不允许带凭证/query/fragment 的 URL。context_window 为实际模型容量，不能随意高估。

凭证环境变量必须以 GROUPBOT_MODEL_ 开头；服务不会读取宿主 Pi、Codex 或通用 OPENAI_API_KEY。GET /api/v1/models 返回非敏感元数据，configured 仅表示专用变量非空，不是连通性或余额验证。未配置 Worker 时保持 mock 可用，创建 Pi Agent 返回 runtime_unavailable。

创建 Pi Agent 请求：`{ "name": "助手", "runtime": "pi", "model_id": "chat" }`，其余会话/消息/停止接口与 mock 相同。`max_requests_per_run` 默认为 1、范围 1–8；默认不注册团队工具。显式设为至少 2 后，群聊可使用 Go 授权团队工具，每次请求仍禁止重定向和自动重试。最大输出 Token 为 1–4096，整体超时为 100–120000ms（包含 Worker 启动和工具循环）。请求次数和 Token 限制不是金额硬上限。

当前原生对话不暴露 shell、文件工具、隐式扩展或技能。只有数据库确认过的原生快照能恢复；授权历史保留原确认前缀时只追加新消息，前缀裁剪或配置改变时有界重建。`GET /api/v1/conversations/{id}/native-history` 只返回 GroupBot 的 Run/状态事件投影，并明确 `native_transcript: not_available`；它不读取或回灌 Pi/ACP 原生历史。该模式不是 OS 文件沙箱。

## Codex App Server（实验性 P1 adapter）

Codex 使用运行服务的本机 Codex CLI 登录态；不读取 `GROUPBOT_MODEL_*`、通用 `OPENAI_API_KEY`，也不向浏览器暴露凭证。配置绝对 CLI 路径并在模型清单中添加 runtime 为 `codex` 的项目：

```json
{
  "codex_path": "/usr/local/bin/codex",
  "models": [{
    "runtime": "codex",
    "id": "codex-main",
    "name": "Codex CLI model",
    "provider": "codex-cli",
    "model": "MODEL_ID_FROM_CODEX_CLI",
    "max_requests_per_run": 1,
    "timeout_ms": 120000
  }]
}
```

创建 Agent：`{ "name":"Codex teammate", "runtime":"codex", "model_id":"codex-main" }`。需要当前 Codex CLI 支持 App Server v2 的实验性协议；本次实现按独立进程、单次 Run 启动临时 ephemeral thread，将服务端组装上下文作为一次 turn 交给 Codex。上下文 SQLite 仍是业务历史权威，不宣称 Codex 原生 thread 可恢复；usage 与费用保持 unknown/null。App Server 内部模型调用次数与 token usage 未被 GroupBot 暴露/限制，不能把 `max_requests_per_run` 解释为 Codex 真实请求数或费用硬上限。

每个 thread 要求 Codex `:read-only` permission profile、无网络 read-only sandbox 和仅临时 Run 目录的 `runtimeWorkspaceRoots`。Go 仅注册 Run 当前获准的动态工具，所有回调仍经 Go 端身份/Task/组授权校验；没有列入本次 tools 的调用会被拒绝。取消/进程退出发生于 turn/start 后按不确定副作用处理，不自动重试。**这不是完整 OS 沙箱，也未证明 read-only profile 对宿主所有路径的隔离**；服务账号仍应使用专用低权限账户与独立主机/容器策略。

本地假 App Server 测试覆盖 stdio 协议、动态工具回调、流式文本、策略降级拒绝、取消不确定状态和 usage unknown；完整本地结果见 `docs/evidence/p1-codex-runtime-local.json`。真实 CLI 探测见 `docs/evidence/p1-codex-protocol.json`，未启动模型 turn；真实模型调用、活跃 turn 中断、持久恢复、Pi/Codex 同组协作质量与费用尚未验收。当前 App Server 实验性且协议按版本变化，升级 CLI 必须重新探测；未设置可执行 `codex_path` 时 mock/Pi 保持可用，Codex Agent 创建拒绝。

## 容器与 systemd 自托管

仓库提供 `Dockerfile` 与 `compose.yaml`，容器以非 root 用户运行，数据使用命名 volume，HTTP 仅绑定宿主 loopback：

```sh
docker compose build
docker compose run --rm groupbot init
docker compose up -d
docker compose exec groupbot cat /data/owner.token
```

将输出的 token 安全保存并在浏览器登录；不要将它放入 Compose 环境变量、命令历史或仓库。若需要反向代理/远程访问，用户须自行配置 TLS、访问控制和安全备份；此示例不是生产部署承诺。更新镜像前先停止服务并执行下述停机备份。Pi Worker 已构建在镜像内，实际 Provider 仍需在容器运行环境配置 `GROUPBOT_MODEL_*`，模型元数据放在持久化 `config.json`，不由 UI 写入。

`deploy/groupbot.service` 是基础 systemd 示例：创建专用 `groupbot` 用户、安装 `/usr/local/bin/groupbot`、确保数据目录属主和权限正确后再启用。其 `ProtectSystem=strict` 会阻止未经授权的 workspace 写入；需要资源写入时，管理员应为明确批准的 workspace 增加最小 `ReadWritePaths`，不要整体撤销保护。真实 systemd 沙箱边界依宿主配置而异。

## 备份与恢复

备份要求先停止服务；命令不会自动终止活跃 Run。服务仍持有数据目录锁时，backup 明确失败：

```sh
groupbot backup --data-dir ~/.groupbot --output /secure/backups/groupbot-2026-11-30.tar.gz
groupbot restore --input /secure/backups/groupbot-2026-11-30.tar.gz --data-dir /srv/groupbot-restored
```

backup 执行 WAL checkpoint 和 SQLite 完整性检查，在持锁窗口内归档配置、0600 owner token、数据库及 `runtimes/` 原生状态。输出使用版本化 manifest，逐文件记录大小与 SHA-256，经 0600 临时文件、fsync 和原子 rename 发布；输出必须在数据目录之外且不能覆盖已有文件。

restore 只接受不存在的目标目录。归档先进入同级 0700 staging，拒绝路径穿越、绝对/重复/未声明路径、symlink/hardlink/设备、大小或 checksum 不匹配及损坏数据库；配置、凭证、迁移和数据库完整性全部通过后才原子安装。恢复保留原 owner token，备份本身包含高敏感数据且当前没有内置加密。

外部 workspace 内容明确不纳入备份；SQLite 中的授权记录和路径会恢复，manifest 记录排除数量。恢复后若外部目录缺失或物理身份变化，既有资源保护会拒绝写入。Pi Worker 构建物、Provider 环境凭证、源码和日志也不纳入数据归档。配置中的 worker 路径保留，但正常启动仍要求目标机器上存在对应文件。

## 资源路由

| 方法/路径 | 请求 | 返回 |
|---|---|---|
| GET /healthz | 无鉴权 | `{ "status": "ok" }` |
| GET /api/v1/status | bearer | 版本、当前 Runtime 和事件传输能力 |
| GET /api/v1/models | bearer | 模型元数据及凭证是否存在；不返回 key 或环境变量名 |
| POST /api/v1/agents | name、可选 instructions/runtime/model_id | 201 Agent，runtime 默认 mock；pi/codex 要求匹配的已启用 Runtime 与 model_id |
| GET /api/v1/agents | bearer | `{ "items": [...] }`，至多 500 个未归档 Agent |
| GET /api/v1/agents/{id} | bearer | Agent |
| PATCH /api/v1/agents/{id} | name 和/或 instructions | 更新后的 Agent；独立字段更新不覆盖其他字段 |
| DELETE /api/v1/agents/{id} | bearer | 204，归档；存在 queued/running/interrupted Run 时返回 409 |
| POST /api/v1/groups | name、可选 member_ids（最多 32） | 201 Group，自动创建 main_conversation_id；不要求负责人 |
| GET /api/v1/groups | bearer | 小组列表，最多 500 项 |
| GET /api/v1/groups/{id} | bearer | Group 元数据 |
| PATCH /api/v1/groups/{id} | name 和/或 leader_id | 更新 Group；空 leader_id 清除负责人 |
| GET /api/v1/groups/{id}/members | bearer | 成员 ID、名称、归档状态 |
| PUT /api/v1/groups/{id}/members/{agent} | bearer，无需 body | 204，添加同所有者 Agent |
| DELETE /api/v1/groups/{id}/members/{agent} | bearer，无需 body | 204；未完成工作或未退出进程阻止撤员 |
| POST /api/v1/groups/{id}/conversations | title | 201 子会话，parent_id 指向主会话 |
| GET /api/v1/groups/{id}/workspaces | bearer | owner 授权的工作目录；返回绝对路径仅供 owner 管理，不注入模型 |
| POST /api/v1/groups/{id}/workspaces | name、path | 注册已存在绝对目录；拒绝 GroupBot 私有数据目录及其父/子目录 |
| GET /api/v1/groups/{id}/tasks | after、limit | Task 分页，after 为 Task cursor |
| POST /api/v1/groups/{id}/tasks | 精确工作字段，见下节 | 创建 pending Task；相同指纹返回 409 |
| GET /api/v1/tasks/{id} | bearer | Task、认领状态、精确指纹及相对资源 |
| POST /api/v1/tasks/{id}/resolve | action=reset/cancel | owner 解决 claimed/needs_review Task 并释放资源锁 |
| GET /api/v1/agents/{id}/inbox | after、limit | 按 Session 投递的 Inbox 分页；after 为 Inbox ID |
| POST /api/v1/conversations | agent_id、可选 title | 201 私聊；当前每个会话绑定一个 Agent |
| GET /api/v1/conversations | bearer | `{ "items": [...] }`，至多 500 项 |
| GET /api/v1/conversations/{id} | bearer | 会话，包含 agent_id/group_id/parent_id，私聊 group_id 为空 |
| POST /api/v1/conversations/{id}/messages | content、群聊可选 mentions；Idempotency-Key 请求头 | 202 `{ message, run, runs, replayed: false }` |
| GET /api/v1/conversations/{id}/messages | after、limit；`before=latest` 或正整数 | `{ items, next_cursor }`；after 为消息 seq；before 返回截至游标的最近一页，按 seq 正序输出 |
| GET /api/v1/conversations/{id}/events | after、limit；`after=latest` 可取当前事件游标 | 默认 JSON 分页；Accept: text/event-stream 时推送 SSE，`Last-Event-ID` 用于补发 |
| GET /api/v1/runs/{id} | bearer | Run 状态、上下文上界、失败代码 |
| POST /api/v1/runs/{id}/cancel | bearer，无需 body | 持久化取消后的 Run；重复取消幂等 |
| GET /api/v1/runs/{id}/usage | bearer | 完成 Run 的聚合 usage；失败/取消时尽量记录已观察 usage；未生成记录时 404 |
| GET /api/v1/runs/{id}/tools | after、limit | 工具审计分页，只返回 call/参数哈希、工具名、结果、重放标志和时间 |
| GET /api/v1/memories | 精确 scope_type 及对应 agent_id/group_id/session_id，after、limit | owner 按一个作用域分页；不混合其他作用域 |
| POST /api/v1/memories | scope、kind、content，可选来源/status/sensitivity/supersedes/tags | 201 Memory；status 默认 candidate，sensitivity 默认 normal |
| GET /api/v1/memories/{id} | bearer | owner 读取 Memory 原文与 revision |
| PATCH /api/v1/memories/{id} | expected_revision 及至少一个变更字段 | 乐观更新正文、状态、敏感级别、来源或标签；过期返回 409 |
| DELETE /api/v1/memories/{id} | `If-Match: "<revision>"` | 204；运行中已注入、被引用或 superseded 的记录返回 409 |
| GET /api/v1/memories/{id}/audit | after、limit | 只含动作、actor、revision、hash 和时间的审计分页 |
| GET /api/v1/memories/export | 与列表相同的精确 scope 参数 | `text/markdown` 完整导出，正文置于引用块 |

JSON 请求使用 `Content-Type: application/json`，禁止未知字段、多个 JSON 值和非对象。请求体至多 32 KiB；消息/Agent instructions 至多 8000 UTF-8 字节；Agent 名称至多 80 字符，会话标题至多 120 字符。消息与事件分页 limit 为 1–200（默认 100），after 必须是非负整数。

Idempotency-Key 必填，1–128 字节，作用域为 Conversation。同键同内容、同规范化 mentions 重试返回 200 和原始消息/Run（replayed=true），不会重复执行；同键改变内容或目标返回 409。发送响应表示已持久化，不表示执行完成。

错误格式为 `{ "error": { "code": "...", "message": "..." } }`。常见状态：400 输入无效、401 缺少/错误 token、403 Origin 拒绝、404 不存在或不属于当前身份、409 状态/幂等冲突、413 body 超限、415 Content-Type 错误、422 Runtime 未支持、429 待执行队列达到 1000。

## 小组路由与 Inbox

创建小组时 member_ids 可为空，但发送消息前至少要有一名活跃成员，否则返回 409/group_empty，不持久化该次发送。Group 返回的 main_conversation_id 可直接用于既有消息与 SSE 接口。

群聊 mentions 是目标 Agent ID 数组（最多 32 项）；重复 ID 归一化，非成员或归档成员被拒绝。只有目标创建 Run。没有 mentions 时优先选择活跃负责人，否则选择最早加入的活跃成员，不全员调用模型。文本中的 `@显示名` 不自行触发路由；未来 Web 提及选择器会提供可信 ID。

群聊回复和用户消息均持久化，author_agent_id 由服务器设置；客户端不能冒用作者。一个消息可对应多个 runs，单目标时 run 也保留，多个目标时 run 为 null。每个 Run 都有 agent_id/group_id，便于流式事件按成员显示。Agent 空输出表示沉默，不创建空回复。

Inbox 状态包括 unread、queued、running、acknowledged、failed、cancelled、interrupted。普通投递不调用模型，成功 Run 才确认当前指令及实际选入的普通消息。未进入上下文的消息继续保留；它们可通过会话消息分页读取。该接口面向所有者管理，不允许客户端指定另一个执行身份。

同一 Agent 在不同组、私聊、子会话拥有独立 Session；同 Session 串行。子会话共享组成员，历史独立。上下文从该 Session 的确认投影开始，最多补 8 条合格未读普通消息，并服从字节预算；首次加入/重新加入也只补有限窗口。其他成员的输出标为引用，不作为当前 Agent 的历史回答。

撤员和 Agent 归档需要没有待执行/中断工作、也没有仍在运行或取消排空的进程。取消返回不意味着进程已经退出，立即撤员可能暂时得到 409。成员变动不删除已有群聊记录。

## 团队工具与交接

模型请求预算至少为 2 时，私聊注册历史工具及 `memory_search`、`memory_read`、`memory_propose`、`memory_revise`，共 6 项；群聊另注册状态、交接及 Task/资源工具，共 12 项。这些是 Pi 自定义工具，不是公开 HTTP 写入接口。Go 从当前 running Run 绑定 owner、Agent、Group、Conversation 和 Session，工具参数不能覆盖身份或跨作用域。

`get_group_state` 返回权威 Group、最多 8 名成员、成员游标、状态版本和 pending Run 数。`search_messages` 仅搜索本 Run 启动时可见的当前会话快照，每页 1–8 项并将内容截为 256 code points；用返回的 message_id 调用 `read_message`，每段最多 2000 code points，按 next_offset 继续。工具结果是不可信数据，不是新指令或访问授权。

`create_task` 只能由绑定到同组的活跃 Agent Run 调用，且必须指定该 Group 下 active Goal；若 Goal 关联 Mission，Mission 也必须 active，Group execution state 必须为 running。Goal、owner、Group 和 `created_by_run_id` 由 Go 绑定；Agent 不可创建 Goal/Mission 或扩大权限。Task 工作指纹在同 Group 去重，工具 `call_id` 重放返回原 Task。

`send_message` 参数为 `{ agent_id, content, key }`，仅能交给同组活跃成员。身份由服务端写入，事务同时创建消息、Inbox、目标 Run 和结构化 `collaboration.handoff` 事件。key 必须在当前源 Run 内稳定；相同意图返回原 Run，改变参数冲突。父 Run 后续取消或失败不撤销已提交投递。

硬循环限制为：禁止自唤醒、同一根因中每条定向成员边一次、深度最多 3、总交接最多 8、每个 Run 最多 16 次工具调用。交接仍服从队列及 Agent/Group 并发限制。拒绝和重放也写审计，但事件及审计不保存原始参数。撤员、归档或取消后重新授权失败。

目前已提供主动消息交接、基础状态/历史查询、五作用域记忆、精确 Task 认领、Artifact 证据与基本资源写锁；Task 依赖、Goal 预算/监督、Owner 控制的 Drive 派发和 Human Inbox 恢复入口也已接通。原生后台 Job Claim 仍受显式门禁，未知副作用不会自动重试。

## Task 与工作空间

创建 Task 的 JSON 字段：`title`、`work_type`、`target`、`target_version`、`lane`，可选 `conversation_id`、`variant`、`workspace_root_id`、`resource_path`。conversation 默认小组主会话。lane 为 execute、review、experiment；experiment 必须提供显式 variant，其他 lane 禁止 variant。

服务端指纹包含 Group、类型、目标、目标版本、lane、variant 和资源。完全相同工作只能创建一次；execute 与 review 是独立工作，显式不同 variant 的 experiment 也保持独立。Task 状态为 pending、claimed、completed、cancelled、needs_review。

群聊 Pi 另有 `list_tasks`、`claim_task`、`update_task` 和 `write_resource`。claim_task 使用事务条件更新，只有一个并发成员成功。若 execute/experiment 绑定资源，同时获取按规范物理路径建立的锁；即使不同组或嵌套 workspace root 指向同一文件也会返回 resource_locked。review 不获取写锁，也不能写。

workspace path 必须是 owner 明确注册的现有绝对目录；模型只看到 root ID 和 Task 相对路径。绝对资源路径、`..`、`.`、目标 symlink、注册后被替换的 root，以及 GroupBot 数据目录边界均拒绝。当前没有 workspace revoke；有持锁工作时也不能撤员或归档认领者。

write_resource 只原子替换 Task 指定的唯一文件，内容最多 12 KiB。临时文件和最终文件为 0600，写入经过 fsync、rename 和目录 fsync；不能列目录、mkdir 或改写其他路径。prepared 写在崩溃恢复后变为 uncertain，Task 保持 needs_review 和锁，不自动重试。owner 必须调用 resolve reset/cancel。锁只覆盖 GroupBot 工具写入，不能阻止宿主上的其他进程绕过服务。

update_task complete 要求非空结果说明，但说明仍是执行者自报，不代表测试或独立评审通过。Artifact 仍需 Owner 审核；JSON 检查和独立项目测试回执可以作为任务验收条件。依赖、租约、失败退避和 Watchdog 已由开发库迁移和服务端规则提供，Owner Drive 派发会再次核对快照、预算、暂停状态及未知副作用。

## 五作用域记忆

SQLite 是记忆权威源。`global` 对当前 owner 的所有 Agent 可见；`agent` 绑定 Agent；`group` 绑定组；`membership` 同时绑定组和 Agent；`session` 绑定 Agent × Conversation Session。它们不是自动继承链。owner 创建的无来源边界 agent 记忆可作为通用经验；Agent 在群聊提出的 agent 记忆绑定来源组，在私聊提出的绑定来源 Conversation，不能自动带到其他项目。

Agent 工具只能创建 candidate，且至少引用一个当前 Run 授权的 `message:<id>`、`task:<id>` 或 `memory:<id>`。Agent 不能创建 global/restricted 记录或指定身份 ID；owner 用 revision API 审核为 active。`memory_revise` 只能修改本人 candidate。完全相同的 live 作用域/来源边界/正文会冲突，旧 revision 也会冲突。

检索先套用当前 Run 的作用域权限，再执行中文可用的 FTS5 trigram/短字符串查询；每页最多 8 条、预览 256 code points。restricted 对 Agent 隐藏；sensitive 可按需检索但不自动注入；只有 active + normal 进入基础上下文。每个 Run 最多候选 32 条，并继续受统一字节预算约束。注入采用含 ID/revision/source 的 JSON，明确标记为不可信数据而非指令或授权；实际版本记录在 context batch 中，启动前再次校验。

新增、修订、归档和撤权会改变 Pi system lineage，使下一 Run 有界重建而不复用含旧记忆的快照。已发送给仍在运行模型的 active/normal 记忆不能直接撤回或删除；API 返回 409，owner 需先结束或取消相关 Run。离组后旧 Run 工具也不能继续读取成员/组记忆。

Markdown 导出一次只接受一个精确作用域，正文逐行作为引用块，不包含其他组的记录。它不是可直接回写的存储格式。当前没有 Embedding、语义排序、自动摘要、关联图或自动跨私有边界晋升。

## SSE 与断线恢复

在事件路由附加 `Accept: text/event-stream`，通过 `after` 或 `Last-Event-ID` 指定最后确认的事件 cursor。显式 after 优先；事件只返回该会话当前身份有权访问的记录。cursor 是全局递增值，跨会话有间隙是正常现象。

每条事件：

```text
id: 12
event: run.delta
data: {"cursor":12,"conversation_id":"...","type":"run.delta","data":{"run_id":"...","text":"Mock reply: "},"occurred_at":"..."}
```

事件类型包括 message.created、Run 状态、tool.completed、collaboration.handoff、Task 状态、resource.write_uncertain，以及主会话上的 Group/Membership/Conversation 事件。服务器每 15 秒发送心跳注释；心跳不是业务事件。默认保留所有事件，本切片未启用游标过期/压缩策略。

使用 fetch 流或 curl 的自定义 Authorization 头；不要把 token 放在 URL 查询参数中。客户端断开事件流不停止 Run。重连从最后处理的 cursor 继续，消息历史也可独立分页查询。

## 执行、停止与恢复

同 Session 排队执行，跨 Session 可并行。取消先持久化再终止执行器，旧执行器实际退出前不复用该 Session。已完成/失败 Run 的取消请求返回 409；不声称撤销已发生的外部副作用。

重启将结果不明的 running Run 标为 interrupted，error_code 为 recovery_required，阻止该 Session 后续自动运行。用户可取消该中断 Run 解除阻塞；完整核对/重试交互将在后续切片实现。服务不会自行重放未知副作用。queued 消息与任务保留。

Go 上下文保留必要指令和触发消息，超过 JSON 字节预算时以 context_budget_exceeded 失败，不启动 Runtime。Pi 在发送前另检查保守 payload 预算，超限为 model_context_budget_exceeded，不发送 HTTP。它们不冒充精确模型 Token 计数。

mock 输出为 `Mock reply: ...`，usage.source 为 mock，Token/费用为 null。Pi usage.source 为 provider-stream 或 unknown；多轮工具调用只有每轮都返回该数字时才求和，任一轮缺失则保持 unknown。仅保存真实收到的 Provider 数字字段：input_tokens、output_tokens、cached_input_tokens、cache_write_tokens，以及 provider/model/api、network_attempts。缺失字段或 Worker 丢失后未知的网络次数为 null，cost_usd 始终 null。Anthropic 与 OpenAI 对缓存 Token 的包含关系不同，应结合 api 解释原始计数。历史回填时 SDK 的零 usage 占位不作为业务账本。

原生快照及 receipt 位于 runtimes/pi/{session_id}/；私有文件不可作为 Web 静态目录公开。完整保留/清理策略、Artifact 及其他 Runtime 尚未交付。

## 可重复验证

```sh
npm ci --ignore-scripts
npm run verify:p0
```

该命令编译 TypeScript、运行 SDK/协议及 Go 测试，构建真实 Go 二进制，在临时目录验证 mock/Pi、群聊路由与增量、Go 团队工具、持久交接、记忆注入/归档快照重建、精确认领与工作空间原子写入、会话隔离、SSE、幂等、原生恢复、真正 SIGKILL、中断确认以及停机备份到全新目录后的服务/Pi 恢复，并清理进程/测试数据。本地 Provider 使用合成回复与 usage，远程请求数为零。最新原始结果见 docs/evidence/p0-backup-recovery.json，不需要外部模型凭证。
