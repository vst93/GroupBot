# 原生手动私聊开发入口（Web／CLI／API）

**当前可通过 Web 登记 Profile、创建原生 Agent/私聊、流式交互及查看停止/恢复状态；实际 CLI＋合成 Provider 工程闭环已通过，真实模型验收待补。** 仅用于独立开发数据目录、可信本地、手动私聊，不用于迁移部署库或无人值守。依据 [ADR 0017](adr/0017-native-chat-profile-storage.md)、[ADR 0018](adr/0018-native-manual-chat-execution.md)、[ADR 0019](adr/0019-native-chat-web-and-display-recovery.md)。

## 模式与前提

- macOS 手动聊天使用系统 `/usr/bin/sandbox-exec` 限制 Pi 派生子进程。独立监督进程负责超时、服务退出时停止以及回收确认。Profile 选择完整 Pi CLI 的可执行入口，以下开发目录和 Web 步骤适用。
- Profile 表单的「继承该 Profile 的扩展、包和 MCP 服务」默认关闭。关闭时只加载 GroupBot 扩展，技能、模型、登录、项目说明仍照常继承；打开后 Pi 会加载该配置自己的扩展、包和 MCP。加载期派生子进程的扩展、包安装或 stdio MCP 会导致启动失败。
- 「严格单进程策略」仅在 macOS 生效，默认关闭。开启后监督器用 `/usr/bin/sandbox-exec` 的 `(deny process-fork)` 拒绝 Pi 派生子进程，边界更紧，但**连 Pi 的启动脚本本身也会被拦**：Volta、nvm、Homebrew 和自建 wrapper 入口靠 fork 解析自身路径，开启后 Pi 往往在应答握手前就退出。只有入口是真正的可执行文件、且不需要任何子进程时才建议开启。关闭时仍保留独立监督进程、时限与回收确认。
- 保存 Profile 时会实际启动一次 Pi 并等待 RPC 握手（不使用 Session、不发 prompt）。启动失败返回 `native_cli_startup_failed` 且不保存配置；这比只看 `--version` 更接近真实聊天，但登录和模型仍需另行验证。
- Linux 需要用户安装的完整 Pi CLI（已测 1.7.0），可用的 **user systemd manager + cgroup v2**。没有监督能力就拒绝执行，不回退裸 CLI。服务账号须能使用自己的 user manager；其他系统/容器布局未验。
- Personal Profile 直接继承所选目录/cwd/账号环境与原生模型、登录、Skills、Packages、Extensions。**这是信任本地代码，不是沙箱**。原生扩展仍能以账号权限操作 OS；user manager 的额外环境变量也可能被继承，不提供环境 allowlist 隔离。不要装载不可信扩展、挂载生产秘密或把此模式开放给不可信用户。
- 当前所有模型工具调用被拒绝并终止本次工具循环；不自动批准 RPC UI 问询，不提供组织工具或扩大权限。原生 Session switch/fork/tree 被取消。群聊、隔离配置和自治尚未开放。
- Profile 每次运行时长为 5–3600 秒，执行过程由 Go 期限与独立 systemd `RuntimeMaxSec` 约束。原生执行全局串行，冷进程每 turn 重开原文件，不代表成本硬限或缓存保证。Pi 内部重试/压缩仍由 Pi 管理。
- 登记 Profile 不调用模型。**发送私聊会使用所选原生 Profile 的模型与额度**；运行者应先确认模型及允许的本次调用/时长/费用。项目自动验证目前只使用生成 Profile 和本机合成 Provider，未获真实模型授权。

## 使用系统 Pi

在 Linux 或 macOS 上首次启动 `groupbot desktop --data-dir /absolute/new-directory`，桌面服务会使用随程序发布的扩展。用该目录的 `owner.token` 登录后打开 **Agent → 创建 Agent**。默认的「系统 Pi」展示服务账号找到的 CLI 和启动工作目录。首次创建时确认信任，Pi 会自行读取 `PI_CODING_AGENT_DIR` 或原生默认目录中的配置。连接远端服务时，这些路径属于远端主机。

系统 Pi 从服务账号的 `PATH` 查找入口。若 PATH 首选 Volta shim，则优先提供 PATH 上其他位置的 Pi。只找到 Volta shim 时，表单会提示该入口依赖工作目录，并在首次保存时检查版本。若入口无法启动，可通过「自定义 Profile」填写实际安装的 Pi CLI 绝对路径。未找到入口时，按安装提示操作并点击「重新检测 Pi」。

## 手动配置独立开发目录

1. `go run ./cmd/groupbot init --data-dir /absolute/new-development-directory`。
2. 在首次 `serve` 之前为该目录的 `config.json` 加入：

   ```json
   {
     "native_development": true,
     "native_extension": "/absolute/GroupBot/extensions/pi/groupbot.ts"
   }
   ```

   这是**增补字段**，保留原监听、并发等配置，不是覆盖整个文件。不要配置已删除的旧执行器字段或平台 `models`；不要指向已有部署库。不填 `native_extension` 时仍为 Profile/API-only 模式，不启动原生聊天。
3. `go run ./cmd/groupbot serve --data-dir /absolute/new-development-directory`。
4. 所有 API 使用该目录 `owner.token` 的 Bearer 鉴权，不把 token 放到 URL、聊天、文档或提交。默认只监听 loopback，远程访问另需 TLS/可信网络配置。
5. `GET /api/v1/status` 的 `native_chat_ready=true` 表示服务已连接执行端，**不是 Profile/登录/systemd/真实模型/UI 验证成功**。具体 Profile 的路径、扩展、监督与原生引用在运行时验证，不能满足则失败且不裸启动。

普通模式仍只打开 001–013；原生模式新库应用至 **015**；已有 014 开发库追加执行 fencing 迁移。升级前应停机并保留一致备份；015 不补造历史运行认领，未知资源继续隔离。开关不是生产迁移授权。回滚使用一致备份，不用旧二进制直接打开新 schema。

早期版本创建的 mock 工作区使用旧模式数据库。另选一个全新目录，按上述步骤初始化，并用新目录的 `owner.token` 登录。旧服务仍运行时，可为新服务指定单独的监听地址，例如 `GROUPBOT_LISTEN=127.0.0.1:8081 groupbot serve --data-dir /absolute/new-development-directory`。在浏览器打开对应的地址。

## Web 主路径

1. 打开服务地址，用该数据目录的 owner token 登录。**设置 → 登记 Profile**：填写服务主机上的 CLI/cwd/可选原生配置目录、每次运行时限，确认可信本地权限。路径不是浏览器文件上传，不能填写凭证。
2. **Agent → 创建 Agent**：原生开发模式选择“Pi 原生”，从已有 Profile 选择版本。无需平台模型配置；未登记时先回设置。没有执行 Extension 时只可登记，不能聊天。
3. 创建私聊，核对主区域的 Session 状态及“Profile 与能力边界”，再按已授权额度输入。Enter 发送，Shift+Enter 换行；原生斜杠命令拒绝。流式中可继续排队输入或停止当前 Run。
4. 刷新页面会恢复当前会话、正在运行的展示预览及停止入口；断线期间服务继续执行，重连只补展示，不再次发模型输入。加载/状态错误/全局 quarantine 禁用发送，使用“刷新原生状态”核对；不要把绿色网络连接点当模型或资源成功证据。
5. 原生状态 new/ready/busy/degraded/quarantined/retired 与 Run queued/running/cancelled/failed 分开。停止后查看 Session，不盲重发未知指令；当前没有自动解除 quarantine 的入口。
6. **Agent → 执行 Profile** 可按需展开换绑。明确勾选新上下文确认；旧聊天仍可读，但旧历史不会交给新 Profile。排队/运行/未知资源时服务端拒绝换绑，不能靠新建会话绕过。

当前原生 Profile 修订 API 可用，Web 先提供登记/选择/查看/换绑；修订已有版本需下方 PUT API。发送遇到网络/5xx 时当前页面保留相同请求 key 和原文；核对投递前不要刷新页面、换内容或跨会话重发。跨页面持久待发送草稿仍未提供。键盘、桌面/移动及状态证据见 [Web QA](NATIVE-CHAT-WEB-QA.md)。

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

   `agent_dir` 空值表示保留 Pi 默认或环境选择。非空须引用已有的原生配置目录。原生执行端接通后，创建或修订 Profile 会使用所填工作目录、服务环境和原生进程监督运行 `pi --version`。检查失败返回 `422` 并保留原 Profile，活跃执行或尚未核对的资源会返回 `409`。引用模式只登记字段。版本检查只验证 CLI 入口，登录、扩展和 Session 各自在后续使用时验证。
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

正常空闲重启后，下一条用户消息重开同 ID/file，由 Pi 读取其历史。每次执行的 `native_fence` 单调递增，但不改变 Profile/Session generation；它不是权限凭证。错误/过期回调拒绝，收尾只提交一次。详见 [ADR 0020](adr/0020-native-execution-callback-fencing.md)。意外重启前正在运行的 Run 则标 interrupted/unknown/quarantined，即使独立期限后来结束也不凭推测自动释放。已持久排队指令保留，不重新提交未知投递。

常见代码：`native_configuration_unavailable`（已有路径不可用）、`native_extension_unavailable`（产品 Extension 未验证）、`native_open_failed`（引用/启动失败）、`native_tool_approval_required`（当前模式无工具授权）、`native_model_failed`、`native_deadline`、`native_cancelled`、`native_persistence_failed`、`native_resource_unknown`。原因未观察完整时保持 `native_unknown`；原始 Provider/扩展错误不直接展示，以免泄漏凭证。

Owner 修改或删除已进入原生上下文的记忆时，系统拒绝变更仍为 `busy` 或 `quarantined` 的 Session。其他受影响会话退休，绑定它们的待处理 Run 取消并记录 `memory_context_invalidated`。原消息仍可核对，继续对话需要新建会话或显式更新绑定。

`GET /conversations/{id}/run-state` 提供同一读事务的展示 cursor、活动/interrupted 与近期 Run、受限流式预览。Web 由此从边界接续 SSE；预览截断会标注，不读取/重建 Pi 历史。`GET /status` 的 `native_execution_blocked=true` 表示存在 `quarantined` Session，或存在没有活跃 worker 的 `busy` Session。正常 worker 运行时仍可提交 FIFO 消息。

修订 Profile 用 `PUT /profiles/{id}`，完整配置加 `expected_generation`；旧版本/现有绑定不变。更换绑定用 `PUT /agents/{id}/native-profile`，携带 `profile_id`、`profile_generation`、当前绑定 `expected_generation`、`new_context_acknowledged=true`。有排队/运行/interrupted/未知资源时拒绝；旧聊天和引用保留，新上下文不重放旧历史。**新建上下文不是恢复原生历史**。

## 数据与工程验证

原生文件位于数据根 `runtimes/pi-native/`，DB 保存相对 UUID 文件引用与真实原生 ID。备份只包含 GroupBot 自有文件及外部配置引用，不复制外部 Profile/凭证。未知资源时拒绝一致性备份。生成库的迁移/外键/数量/权限/回滚与备份回归通过；新增实际 CLI 生成的 native JSONL 停机备份、私有权限恢复到新数据根、同 ID/ref 续聊测试通过，原数据根未被恢复执行器写入。仅使用合成 Provider，不代表用户数据部署切换或真实模型恢复已资格化。

```sh
# 整套代码回归：与耗资源 CLI/前端任务分开，保留 skip 清单
GROUPBOT_PI_RPC_BINARY='' GROUPBOT_NATIVE_CHAT_TEST=0 GROUPBOT_NATIVE_WEB_TEST=0 \
  go test -p 1 -count=1 -race ./...
go vet ./...
go build ./cmd/groupbot
npx tsc -p extensions/pi/tsconfig.json --noEmit

# 真正安装的 CLI + 生成 Profile + 本机合成 Provider；无真实模型调用
GROUPBOT_PI_RPC_BINARY="$(command -v pi)" GROUPBOT_NATIVE_CHAT_TEST=1 \
  go test -count=3 -race -v ./probes/pirpc -run '^TestNativeProduct'
GROUPBOT_NATIVE_CHAT_TEST=1 go test -count=3 -race ./internal/execution/pi

# 构建后测试嵌入 Web 的独立服务进程。Linux 默认 /usr/bin/chromium，macOS 使用 Playwright Chromium
npm run typecheck:web && npm run test:web && npm run build:web
mkdir -p .tmp && go build -o .tmp/groupbot ./cmd/groupbot
# macOS: npx --no-install playwright install chromium
GROUPBOT_PI_RPC_BINARY="$(command -v pi)" GROUPBOT_NATIVE_CHAT_TEST=1 \
  GROUPBOT_WEB_SERVER_BINARY="$PWD/.tmp/groupbot" GROUPBOT_NATIVE_WEB_TEST=1 go test -count=3 -race ./probes/pirpc \
  -run '^TestNativeProductWebBrowser$'
```

证据：[数据/API](evidence/v3-p0-profile-data.json)、[执行/API 及失败记录](evidence/v3-p0-native-execution.json)、[Web/实际文件备份恢复及失败记录](evidence/v3-p0-native-web.json)。下一产品切片为群聊/子话题与可靠增量协作，不重复扩展 Phase 0。真实模型质量、完整费用、终端 A/B、72h/24h 仍是后置必需验收。
