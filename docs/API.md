# P0 服务与原生 Pi 私聊 API

当前服务支持 mock，以及显式配置的原生 Pi Runtime，尚无 Web 页面。所有业务路由使用 `/api/v1` 前缀，除 GET /healthz 外均要求 `Authorization: Bearer <owner token>`。token 在数据目录的 owner.token 文件中；身份由服务端绑定，JSON 中不接受 owner_id 等身份覆盖字段。

## 初始化与运行

```sh
mkdir -p .tmp
go build -o .tmp/groupbot ./cmd/groupbot
.tmp/groupbot init
.tmp/groupbot serve
```

默认目录 `~/.groupbot`，默认监听 `127.0.0.1:8080`。可在 init 和 serve 中都传入 `--data-dir /absolute/path`，或设置 `GROUPBOT_DATA_DIR`。初始化不会覆盖已有配置/token，不会打印 token。

`config.json`：

```json
{
  "listen": "127.0.0.1:8080",
  "max_concurrent_runs": 4,
  "context_max_bytes": 16384
}
```

`GROUPBOT_LISTEN` 和 `GROUPBOT_MAX_CONCURRENT_RUNS` 可覆盖对应配置。并发范围 1–32，上下文范围 1024–1048576 字节。当前外部访问需要用户自行提供 HTTPS 反向代理；本轮没有生产部署承诺。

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
    "timeout_ms": 30000
  }]
}
```

重新运行服务。也可在 config.json 中设置绝对路径 pi_worker；模型配置在启动时读取，当前没有写入模型/凭证的 HTTP 路由。支持 openai-completions、openai-responses、anthropic-messages；仅允许 HTTPS 或 loopback HTTP，不允许带凭证/query/fragment 的 URL。context_window 为实际模型容量，不能随意高估。

凭证环境变量必须以 GROUPBOT_MODEL_ 开头；服务不会读取宿主 Pi、Codex 或通用 OPENAI_API_KEY。GET /api/v1/models 返回非敏感元数据，configured 仅表示专用变量非空，不是连通性或余额验证。未配置 Worker 时保持 mock 可用，创建 Pi Agent 返回 runtime_unavailable。

创建 Pi Agent 请求：`{ "name": "助手", "runtime": "pi", "model_id": "chat" }`，其余会话/消息/停止接口与 mock 相同。每个 Run 最多一次 HTTP 尝试、禁止重定向和自动重试；最大输出 Token 为 1–4096，整体超时为 100–120000ms（包含 Worker 启动）。请求次数和 Token 限制不是金额硬上限。

当前原生对话不暴露 shell、文件工具、隐式扩展或技能。只有数据库确认过的原生快照能恢复；历史窗口或配置改变时改用已授权历史重建。该模式不是 OS 文件沙箱。

## 资源路由

| 方法/路径 | 请求 | 返回 |
|---|---|---|
| GET /healthz | 无鉴权 | `{ "status": "ok" }` |
| GET /api/v1/status | bearer | 版本、当前 Runtime 和事件传输能力 |
| GET /api/v1/models | bearer | 模型元数据及凭证是否存在；不返回 key 或环境变量名 |
| POST /api/v1/agents | name、可选 instructions/runtime/model_id | 201 Agent，runtime 默认 mock；pi 要求有效 model_id 和已配置 Worker |
| GET /api/v1/agents | bearer | `{ "items": [...] }`，至多 500 个未归档 Agent |
| GET /api/v1/agents/{id} | bearer | Agent |
| PATCH /api/v1/agents/{id} | name 和/或 instructions | 更新后的 Agent；独立字段更新不覆盖其他字段 |
| DELETE /api/v1/agents/{id} | bearer | 204，归档；存在 queued/running/interrupted Run 时返回 409 |
| POST /api/v1/conversations | agent_id、可选 title | 201 私聊；当前每个会话绑定一个 Agent |
| GET /api/v1/conversations | bearer | `{ "items": [...] }`，至多 500 项 |
| GET /api/v1/conversations/{id} | bearer | 会话 |
| POST /api/v1/conversations/{id}/messages | content；Idempotency-Key 请求头 | 202 `{ message, run, replayed: false }` |
| GET /api/v1/conversations/{id}/messages | after、limit | `{ items, next_cursor }`；after 为消息 seq |
| GET /api/v1/conversations/{id}/events | after、limit | 默认 JSON 分页；Accept: text/event-stream 时推送 SSE |
| GET /api/v1/runs/{id} | bearer | Run 状态、上下文上界、失败代码 |
| POST /api/v1/runs/{id}/cancel | bearer，无需 body | 持久化取消后的 Run；重复取消幂等 |
| GET /api/v1/runs/{id}/usage | bearer | 完成 Run 的 usage；失败/取消时尽量记录已观察 usage；未生成记录时 404 |

JSON 请求使用 `Content-Type: application/json`，禁止未知字段、多个 JSON 值和非对象。请求体至多 32 KiB；消息/Agent instructions 至多 8000 UTF-8 字节；Agent 名称至多 80 字符，会话标题至多 120 字符。消息与事件分页 limit 为 1–200（默认 100），after 必须是非负整数。

Idempotency-Key 必填，1–128 字节，作用域为 Conversation。同键同内容重试返回 200 和原始消息/Run（replayed=true），不会重复执行；同键改变内容返回 409。发送响应表示已持久化，不表示执行完成。

错误格式为 `{ "error": { "code": "...", "message": "..." } }`。常见状态：400 输入无效、401 缺少/错误 token、403 Origin 拒绝、404 不存在或不属于当前身份、409 状态/幂等冲突、413 body 超限、415 Content-Type 错误、422 Runtime 未支持、429 待执行队列达到 1000。

## SSE 与断线恢复

在事件路由附加 `Accept: text/event-stream`，通过 `after` 或 `Last-Event-ID` 指定最后确认的事件 cursor。显式 after 优先；事件只返回该会话当前身份有权访问的记录。cursor 是全局递增值，跨会话有间隙是正常现象。

每条事件：

```text
id: 12
event: run.delta
data: {"cursor":12,"conversation_id":"...","type":"run.delta","data":{"run_id":"...","text":"Mock reply: "},"occurred_at":"..."}
```

事件类型包括 message.created、run.queued、run.started、run.delta、run.completed、run.failed、run.cancelled、run.interrupted。服务器每 15 秒发送心跳注释；心跳不是业务事件。默认保留所有事件，本切片未启用游标过期/压缩策略。

使用 fetch 流或 curl 的自定义 Authorization 头；不要把 token 放在 URL 查询参数中。客户端断开事件流不停止 Run。重连从最后处理的 cursor 继续，消息历史也可独立分页查询。

## 执行、停止与恢复

同 Session 排队执行，跨 Session 可并行。取消先持久化再终止执行器，旧执行器实际退出前不复用该 Session。已完成/失败 Run 的取消请求返回 409；不声称撤销已发生的外部副作用。

重启将结果不明的 running Run 标为 interrupted，error_code 为 recovery_required，阻止该 Session 后续自动运行。用户可取消该中断 Run 解除阻塞；完整核对/重试交互将在后续切片实现。服务不会自行重放未知副作用。queued 消息与任务保留。

Go 上下文保留必要指令和触发消息，超过 JSON 字节预算时以 context_budget_exceeded 失败，不启动 Runtime。Pi 在发送前另检查保守 payload 预算，超限为 model_context_budget_exceeded，不发送 HTTP。它们不冒充精确模型 Token 计数。

mock 输出为 `Mock reply: ...`，usage.source 为 mock，Token/费用为 null。Pi usage.source 为 provider-stream 或 unknown，仅保存真实收到的 Provider 数字字段：input_tokens、output_tokens、cached_input_tokens、cache_write_tokens，以及 provider/model/api、network_attempts。缺失字段或 Worker 丢失后未知的网络次数为 null，cost_usd 始终 null。Anthropic 与 OpenAI 对缓存 Token 的包含关系不同，应结合 api 解释原始计数。历史回填时 SDK 的零 usage 占位不作为业务账本。

原生快照及 receipt 位于 runtimes/pi/{session_id}/；私有文件不可作为 Web 静态目录公开。完整保留/清理策略、群聊、记忆及其他 Runtime 尚未交付。

## 可重复验证

```sh
npm ci --ignore-scripts
npm run verify:p0
```

该命令编译 TypeScript、运行 SDK/协议及 Go 测试，构建真实 Go 二进制，在临时目录验证 mock/Pi、SSE、幂等、原生恢复、真正 SIGKILL 和中断确认，并清理进程/测试数据。本地 Provider 使用合成回复与 usage，远程请求数为零。原始结果见 docs/evidence/p0-native-runtime.json，不需要外部模型凭证。
