> **历史 v2 SDK 测试入口（冻结于 v3 迁移审计）**：仅作历史证据，不是开发依据。当前规范见 `plan-v3/`，进度见 [STATUS.md](STATUS.md)。本文旧 A/E 编号、SDK/Context Engine 及阶段豁免不得用于 v3 验收。

# 有限额度真实 Pi 验证

当前入口是 `scripts/probe-pi.mjs`。它嵌入已锁定的 Pi SDK，通过真实 HTTP Provider 适配器进行首次提示、重复前缀、会话保存恢复及自定义工具调用四项基础验证。正常工具调用需要两次模型请求，因此完整流程通常需要至少 **5 次 HTTP 请求**；具体上限由用户配置，不因测试失败自动扩大。

此入口不代表阶段 0 已通过：仓库目前仅对本地模拟 HTTP 服务运行了测试，尚未获得远程 Provider/模型配置和调用额度。Provider 专属的长上下文缓存、压缩质量、实际取消和多 Agent 基准需要额外证据。

## 配置

复制 `.env.example` 到被 Git 忽略的 `.env`，在本机填写：

| 变量 | 含义 |
|---|---|
| `GROUPBOT_TEST_PROVIDER` | Pi 已知 Provider ID，或自定义端点的标识 |
| `GROUPBOT_TEST_MODEL` | 精确模型 ID |
| `GROUPBOT_TEST_API_KEY` | 此次测试专用的凭证；不读取宿主 Pi/Codex 的账号配置 |
| `GROUPBOT_TEST_MAX_REQUESTS` | 用户明确允许的本次 HTTP 请求上限，1–20；无默认授权值 |
| `GROUPBOT_TEST_MAX_OUTPUT_TOKENS` | 每次请求的输出 Token 参数上限，默认 128，最高 512 |
| `GROUPBOT_TEST_TIMEOUT_MS` | 单请求超时，默认 30000 ms，最高 60000 ms |
| `GROUPBOT_TEST_TOTAL_TIMEOUT_MS` | 整个探测截止时间，默认 120000 ms，最高 300000 ms |
| `GROUPBOT_TEST_BASE_URL` | 仅自定义兼容端点填写；HTTPS 或本机 loopback HTTP |
| `GROUPBOT_TEST_API` | 自定义端点必填：openai-completions、openai-responses 或 anthropic-messages |

不通过聊天或命令行参数传入密钥。`.env` 不会自动加载；使用 Node 的 env-file 选项，避免把配置作为 shell 脚本执行：

```sh
node --env-file=.env scripts/probe-pi.mjs --check
node --env-file=.env scripts/probe-pi.mjs
```

若环境变量已由运行环境注入，则可使用：

```sh
npm run probe:pi -- --check
npm run probe:pi
```

`--check` 只校验字段及范围，不调用网络、不验证账号余额或模型实际可用性。缺少配置返回退出码 2；运行/质量失败返回 1；四项基础验证都通过返回 0。中途失败保留已发生请求数和失败状态，不盲目重试。

## 边界

- 在 HTTP 发包处计数，预算耗尽不发送下一请求；关闭 SDK 和 Provider 客户端重试、自动压缩、缓存预热和隐式扩展。每轮只暴露无副作用的 `probe_lookup` 测试工具。
- 请求限制和输出参数**不是金额硬上限**；Provider 仍可能计费已发出的失败或取消请求，输出上限参数的真实遵守情况取决于服务端。金额需要结合模型价格和实际账单核对。
- 仅允许选定 API 的 HTTP/SSE 路径，不使用 WebSocket。拒绝 HTTP 重定向，检查请求仍处于已选择的端点范围；不支持的模型/API 明确报错。
- 本地模拟服务已验证三种 API 的基础流式请求、输出参数、usage 和请求额度。完整四项调用路径在 openai-completions 模拟服务验证；其他真实端点的工具与恢复行为仍须实测。
- 使用隔离临时目录及显式资源加载器，结束后清理原生会话。当前凭证若被 Provider 回显，会在 SDK 接收并持久化事件前替换；Provider 错误文本替换为固定分类，报告不保存原始消息、原始错误或 HTTP 头。

## 报告与费用含义

每次报告写入 `.tmp/live-probes/` 下独立的 0600 JSON 文件，默认不提交；复核后才能将需要的脱敏证据加入 docs/evidence。

- `networkAttempts`：真正开始的 HTTP 尝试，包含失败；`samples`：四项基础验证的结果。工具项必须实际调用工具，猜对文本不算通过。
- `observedUsage`：只保存从 Provider 原始流事件看到的数值，重复累计事件更新快照而非相加。缺少字段保持缺失，`usageSource` 为 unknown；明确报告 0 与未报告可以区分。
- OpenAI input/prompt tokens 通常包含缓存读；Anthropic 的 input、cache read、cache write 单列。报告保留各 API 原始字段含义，不跨 API 盲目求和。
- `normalizedSdkUsage`：Pi 归一化结果，可能将缺失值填零，因此不能用它证明真实零消耗。catalogEstimatedCostUSD 仅是 SDK 目录价格估算；自定义端点没有已验证价格时为 null。
- `actualCostUSD` 始终保持未知，直到有实际计费证据；每成果成本为 unknown，零成果为 N/A。
- 只保存响应长度、SHA-256、流式事件数和通过结果。序列化上下文字节不是 Token 估算；首次/重复前缀并不保证缓存冷/热，缓存只以观察到的 usage 为准。

首次真实运行后还需记录 Provider 价格来源/日期、模型版本、实际缓存条件、输出限制兼容性和所有失败，再确定阶段 0/P0 后续质量及成本回归阈值。
