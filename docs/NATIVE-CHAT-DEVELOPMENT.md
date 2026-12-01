# 原生聊天开发入口（中间子切片）

**当前仅 Profile／Session 引用数据与 API 可用；CLI 执行、Web 表单/流式原生聊天未接通。** 不用于迁移真实用户库或无人值守。依据 [ADR 0017](adr/0017-native-chat-profile-storage.md)。

## 使用独立开发目录

1. `go run ./cmd/groupbot init --data-dir /absolute/new-development-directory`。
2. 在该目录的 `config.json` 中加入 `"native_development": true`，保留已有监听和并发字段；不要配置旧 `pi_worker`、`codex_path` 或平台 `models`。在首次 `serve` 之前设置，且不要指向已有部署库。
3. `go run ./cmd/groupbot serve --data-dir /absolute/new-development-directory`。
4. API 仍需该目录 `owner.token` 的 Bearer 鉴权，不将 token 放到 URL、文档或提交中。此入口不打印 token。

普通模式不会应用 migration 014；原生模式拒绝旧库，普通模式拒绝原生开发库。修改开关不等于批准数据切换。回滚应使用一致备份，而不是用旧二进制直接打开新 schema。

## API 顺序

以下路径均以 `/api/v1` 为前缀。

1. `POST /profiles`，示例 JSON（路径替换为自己的原生引用，无需提交凭证）：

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

`agent_dir` 留空表示继承 Pi 默认目录；非空为显式引用已有原生目录，不复制它。保存不检查 CLI 可执行性、登录或扩展兼容性，更不表示沙箱可用。可信 Profile 可访问其账号、环境与扩展；不接受 `isolated`/自治声明。`max_run_seconds` 的强制执行随执行端接入，目前无模型运行。

2. `GET /profiles` 查看最新版本；`POST /agents`：

```json
{"name":"Assistant","runtime":"pi-native","profile_id":"returned-profile-id","profile_generation":1}
```

不填写 `model_id`，模型配置归原生工具。创建返回现有 Agent 结构；`GET /agents/{id}/native-profile` 查询绑定版本。

3. `POST /conversations`：`{"agent_id":"returned-agent-id","title":"Private chat"}`。`GET /conversations/{id}/native-sessions` 显示 `new` 引用，`native_id` 为空，**不代表原生文件已存在**。
4. 此时发送原生消息会得到 `409 native_chat_unavailable`。不会创建用户消息/Run，不会触发旧 SDK。`GET /status` 显示 `native_development=true`、`native_chat_ready=false`。
5. 修改 Profile 使用 `PUT /profiles/{id}`，完整配置加 `expected_generation`；旧版本和既有绑定不动。换绑定用 `PUT /agents/{id}/native-profile`，含 `profile_id`、`profile_generation`、当前绑定 `expected_generation` 与 `new_context_acknowledged=true`。存在排队/运行/unknown 资源时拒绝。旧引用和聊天记录保留，新上下文不重放旧历史。

当前原生 Agent 不能加入旧群聊，Web 还没有原生 Profile 创建入口。**下一交付就是 CLI＋Web 私聊，而非继续配置/实验扩张。**

## 数据及验证

开发库有 14 个 migration；部署/普通模式仍 13。当前消息/Run/展示事件仍用原组织表；新增 Profile 引用、Session 绑定和逐 Run delivery，不复制模型 transcript。原生自有文件约定位于数据根 `runtimes/pi-native/`，引用为相对 UUID 文件名。备份只带自有文件和外部配置的引用，不带外部 Profile 目录；恢复不证明外部环境仍可用。

```sh
go test -count=1 -race ./internal/storage ./internal/api ./internal/backup ./internal/config ./internal/service
go vet ./...
go build ./cmd/groupbot
```

测试全部使用生成临时库；schema dry run/rollback、文件备份 fixture 不等于真实部署迁移或真实原生恢复。证据见 [v3-p0-profile-data.json](evidence/v3-p0-profile-data.json)，当前任务仍进行中，真实质量/费用验收后补。
