# 原生手动私聊开发入口（执行/API 子切片）

**当前 CLI/HTTP/SSE 已接通；Web 原生 Profile 表单、能力与 Session 状态闭环仍待接。** 仅用于独立开发数据目录、可信本地、手动私聊，不用于迁移部署库或无人值守。依据 [ADR 0017](adr/0017-native-chat-profile-storage.md)、[ADR 0018](adr/0018-native-manual-chat-execution.md)。

## 模式与前提

- Linux、用户安装的完整 Pi CLI（已测 1.7.0），可用的 **user systemd manager + cgroup v2**。没有监督能力就拒绝执行，不回退裸 CLI。服务账号须能使用自己的 user manager；其他系统/容器布局未验。
- Personal Profile 直接继承所选目录/cwd/账号环境与原生模型、登录、Skills、Packages、Extensions。**这是信任本地代码，不是沙箱**。原生扩展仍能以账号权限操作 OS；user manager 的额外环境变量也可能被继承，不提供环境 allowlist 隔离。不要装载不可信扩展、挂载生产秘密或把此模式开放给不可信用户。
- 当前所有模型工具调用被拒绝并终止本次工具循环；不自动批准 RPC UI 问询，不提供组织工具或扩大权限。原生 Session switch/fork/tree 被取消。群聊、隔离配置和自治尚未开放。
- Profile 每次运行时长为 5–3600 秒，执行过程由 Go 期限与独立 systemd `RuntimeMaxSec` 约束。原生执行全局串行，冷进程每 turn 重开原文件，不代表成本硬限或缓存保证。Pi 内部重试/压缩仍由 Pi 管理。
- 登记 Profile 不调用模型。**发送私聊会使用所选原生 Profile 的模型与额度**；运行者应先确认模型及允许的本次调用/时长/费用。项目自动验证目前只使用生成 Profile 和本机合成 Provider，未获真实模型授权。

## 使用独立开发目录

1. `go run ./cmd/groupbot init --data-dir /absolute/new-development-directory`。
2. 在首次 `serve` 之前为该目录的 `config.json` 加入：

   ```json
   {
     "native_development": true,
     "native_extension": "/absolute/GroupBot/extensions/pi/groupbot.ts"
   }
   ```

   这是**增补字段**，保留原监听、并发等配置，不是覆盖整个文件。不要配置旧 `pi_worker`、`codex_path` 或平台 `models`；不要指向已有部署库。不填 `native_extension` 时仍为 Profile/API-only 模式，不启动原生聊天。
3. `go run ./cmd/groupbot serve --data-dir /absolute/new-development-directory`。
4. 所有 API 使用该目录 `owner.token` 的 Bearer 鉴权，不把 token 放到 URL、聊天、文档或提交。默认只监听 loopback，远程访问另需 TLS/可信网络配置。
5. `GET /api/v1/status` 的 `native_chat_ready=true` 表示服务已连接执行端，**不是 Profile/登录/systemd/真实模型/UI 验证成功**。具体 Profile 的路径、扩展、监督与原生引用在运行时验证，不能满足则失败且不裸启动。

普通模式仍只打开 001–013；原生模式只接受新库或已有 014 开发库。开关不是生产迁移授权。回滚使用一致备份，不用旧二进制直接打开新 schema。

## API 顺序

以下路径均以 `/api/v1` 为前缀。

1. `POST /profiles`，路径替换为已有原生引用，不上传凭证：

   ```json
   {
     "name": "My installed Pi",
     "binary_path": "/absolute/path/to/pi",
     "cwd": "/absolute/approved/workspace",
     "agent_dir": "",
     "trust_mode": "personal_trusted_local",
     "trust_acknowledged": true,
     "max_run_seconds": 120
   }
   ```

   `agent_dir` 空值表示保留 Pi 默认/环境选择；非空必须是已有的原生配置目录引用，不复制目录。保存只校验字段；CLI 可执行性、目录存在和扩展加载在执行时检查，不自动创建替代 Profile。不能把文件路径有效当登录或模型可用证明。
2. `GET /profiles` 查看最新版本；创建 Agent：

   ```json
   {"name":"Assistant","runtime":"pi-native","profile_id":"returned-profile-id","profile_generation":1}
   ```

   不填写 `model_id`，模型归原生工具选择。`GET /agents/{id}/native-profile` 查询实际绑定的 Profile 版本与 Agent 绑定代次。
3. `POST /conversations`：`{"agent_id":"returned-agent-id","title":"Private chat"}`。`GET /conversations/{id}/native-sessions` 此时显示 new、native_id 为空；**相对文件引用不代表文件已经存在**。不会接入用户终端正在使用的 Session。
4. 确认调用授权后，`POST /conversations/{id}/messages`，带非空唯一 `Idempotency-Key` 请求头，body 为 `{"content":"本次用户指令"}`。同一请求重试使用同一个 key、内容不变；不同内容使用新 key。不能发送斜杠控制命令。未接执行端仍返回 `409 native_chat_unavailable`，不会入队或回落 SDK。
5. `GET /conversations/{id}/events` 配合 `Accept: text/event-stream` 和 Bearer 订阅事件；断线重连使用 `Last-Event-ID`。普通 JSON 分页用 `?after=<cursor>&limit=200`。SSE 断线不取消模型工作，重连只恢复展示，不重发 prompt。
6. `POST /runs/{id}/cancel` 停止本次 Run；继续读取 Session 事件/查询，区分取消意图和资源已停止。**不要把 HTTP cancelled 直接解释为后代已清理**。运行中后续输入保留在 GroupBot 队列，不提前注入当前 prompt；当前执行明确完成后才处理下一条。
7. `GET /runs/{id}`、`/runs/{id}/usage`、`/conversations/{id}/native-sessions` 查看结果。当前原生 usage 来源 unknown，Token/费用为 null，不是零消耗。最终 assistant 消息只在 accepted + settled + 资源停止 + 文件确认后写入；失败流式片段不是完成成果。

## Session、错误与恢复

| 状态 | 意义 / 下一步 |
|---|---|
| new | 仅有引用；首次运行才可能形成原生持久文件 |
| busy | 该引用由正在执行/排空的 Run 持有，不能换 Profile 或备份 |
| ready | 上次执行已明确结算、资源停止、原生文件存在；下次仍校验完整格式/ID/cwd |
| degraded | 资源已停止，但引用缺失/损坏或投递结果未确认；不自动重建/重放。先保留记录并核对，不直接编辑数据库解除 |
| quarantined | 资源状态未知；整个原生执行入口保守停止新进程，禁止通过取消、归档、换 Profile 或备份绕过。需要后续明确的资源/副作用核对；当前没有自动解除接口 |
| retired | 显式换绑定后的旧上下文，只保留引用，不继续使用/重放 |

正常空闲重启后，下一条用户消息重开同 ID/file，由 Pi 读取其历史。意外重启前正在运行的 Run 则标 interrupted/unknown/quarantined，即使独立期限后来结束也不凭推测自动释放。已持久排队指令保留，不重新提交未知投递。

常见代码：`native_configuration_unavailable`（已有路径不可用）、`native_extension_unavailable`（产品 Extension 未验证）、`native_open_failed`（引用/启动失败）、`native_tool_approval_required`（当前模式无工具授权）、`native_model_failed`、`native_deadline`、`native_cancelled`、`native_persistence_failed`、`native_resource_unknown`。原因未观察完整时保持 `native_unknown`；原始 Provider/扩展错误不直接展示，以免泄漏凭证。

修订 Profile 用 `PUT /profiles/{id}`，完整配置加 `expected_generation`；旧版本/现有绑定不变。更换绑定用 `PUT /agents/{id}/native-profile`，携带 `profile_id`、`profile_generation`、当前绑定 `expected_generation`、`new_context_acknowledged=true`。有排队/运行/interrupted/未知资源时拒绝；旧聊天和引用保留，新上下文不重放旧历史。**新建上下文不是恢复原生历史**。

## 数据与工程验证

原生文件位于数据根 `runtimes/pi-native/`，DB 保存相对 UUID 文件引用与真实原生 ID。备份只包含 GroupBot 自有文件及外部配置引用，不复制外部 Profile/凭证。未知资源时拒绝一致性备份。生成库的迁移/外键/数量/权限/回滚与备份回归通过，不代表部署切换或真实原生备份恢复已资格化。

```sh
# 整套代码回归：与耗资源 CLI/前端任务分开，保留 skip 清单
GROUPBOT_PI_RPC_BINARY='' GROUPBOT_NATIVE_CHAT_TEST=0 \
  go test -p 1 -count=1 -race ./...
go vet ./...
go build ./cmd/groupbot
npx tsc -p extensions/pi/tsconfig.json --noEmit

# 真正安装的 CLI + 生成 Profile + 本机合成 Provider；无真实模型调用
GROUPBOT_PI_RPC_BINARY="$(command -v pi)" GROUPBOT_NATIVE_CHAT_TEST=1 \
  go test -count=3 -race -v ./probes/pirpc -run '^TestNativeProduct'
GROUPBOT_NATIVE_CHAT_TEST=1 go test -count=3 -race ./internal/execution/pi
```

证据：[数据/API](evidence/v3-p0-profile-data.json)、[执行/API 及失败记录](evidence/v3-p0-native-execution.json)。下一项继续现有 Web 的 Profile 选择与原生 Session/停止/错误/恢复显示，补桌面、移动、键盘、空白/加载/断线和端到端验证。真实模型质量、完整费用、终端 A/B、72h/24h 仍是后置必需验收。
