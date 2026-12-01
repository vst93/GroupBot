> **v2 历史 ADR**：保留实现来源与当时限制，不作为 v3 开发依据。SDK/Context Assembler/Codex ephemeral 等冲突设计由 [ADR 0014](0014-v3-native-ownership-and-parallel-probe.md) 取代；可复用业务部分须按 `plan-v3/` 重新验收。

# ADR 0003：原生 Pi 私聊、独立快照与凭证边界

状态：已实现；通过真实 Pi SDK + 本地 HTTP Provider 集成。远程模型质量、账单和缓存收益尚未验收。

## 本切片

Go 继续负责配置、鉴权、持久化、队列、上下文选择和状态确认；TypeScript Worker 直接调用锁定的 Pi SDK 1.7.0，不重写 Agent Loop。编译依赖固定为 TypeScript 7.0.2 与 @types/node 26.6.11，新增依赖仅用于开发/构建。当前只启用对话，tools/customTools 为空，显式 ResourceLoader 不发现宿主扩展、技能、AGENTS.md 或认证配置。文件/命令工具与 Go 权限回调留在后续协作切片。

模型配置放在私有 config.json 的 models 数组中，凭证仅引用 GROUPBOT_MODEL_* 专用环境变量。API 只列出非敏感元数据，不接受客户端传入任意 endpoint、凭证或 Worker 路径。Worker 的环境仅含 PATH/LANG；单次模型凭证经 stdin 传入，不写入配置缓存、原生历史或错误日志，不读取助手/宿主 Pi 的凭证。

这不是 OS 沙箱。当前无文件/命令执行能力，不把普通进程隔离描述为受限文件执行。

## 进程与协议

每个 Run 使用一个 Worker 进程，避免一个挂死的执行器影响其他 Session。Go 仍保证同一 Session 实际退出前不复用执行槽。代价是每轮 SDK 冷启动；暂未声称达到资源/性能出口，后续基准再决定是否需要进程池。

stdout 专用于 JSON-RPC 2.0 行协议：initialize（版本 1）→ run，delta 通知，最终 Result/结构化错误；支持 cancel 通知。生产 Go 桥接使用 SIGTERM 触发 SDK abort，避免取消写入被满 stdin 管道阻塞；超过两秒宽限则强制终止。整体超时包含进程启动，Worker 也有独立请求超时。

生产协议协商固定 2 MiB 帧上限，以容纳最大 1 MiB Go 上下文及协议元数据；阶段 0 的 64 KiB 是实验配置，不直接作为所有生产输入的限制。最终输出及累计 delta 均限 64 KiB。错误版本、错误 Run、超大帧和进程丢失被拒绝；已开始执行但没有可靠最终结果时标 interrupted，禁止自动重放。

## 原生会话与确认

每轮先查 run_id 对应的持久 receipt。同 Run 相同请求在 receipt 存在时返回原结果，不再次调用 Provider；同 Run 不同请求拒绝。不存在 receipt 的未知执行不允许业务层自动重试。

Go 从 SQLite 传入 last_committed_run_id。Worker 只考虑这一轮对应的原生快照；模型/系统指令签名一致、完整历史序列也一致时，将快照复制到新 Run 的文件后恢复。Go 历史窗口改变、配置改变或提交链不吻合时，由 Go 已授权的有界历史重建原生会话。取消、失败及未提交执行不会成为下一轮的恢复来源。

独立快照防止在已提交文件上追加失败/取消内容。Worker 对完成后的原生 JSONL 执行 fsync，再通过临时文件、rename 和目录 fsync 保存 receipt。receipt 包含 Run/Session、Go context hash、原生文件和恢复模式。Go 验证 tuple/hash 后，在同一 SQLite 事务中保存最终消息、usage、receipt、ContextBatch 确认及 last_run_id。没有匹配 receipt 的 Pi 完成操作被拒绝。

崩溃窗口仍按保守规则处理：即使 Worker 完成但 Go 尚未确认，也将运行中的业务 Run 标为 interrupted；用户取消该中断 Run 后才解除 Session 阻塞。不会把原生文件存在等同于业务提交成功。

当前原生文件与 receipt 尚无自动清理策略，完整备份/保留策略及 72h/24h 资源基准待后续交付。

## 网络、预算和 usage

- 每 Run 最多一次 Provider HTTP 尝试，关闭 SDK/HTTP 重试、缓存预热及自动压缩请求；重定向直接拒绝，目的 origin/路径必须属于配置 endpoint。
- endpoint 要求 HTTPS，或明确 loopback HTTP；不允许 URL 用户信息、query 或 fragment。
- 显式最大输出 Token 参数（1–4096，默认 512），参数不能落实时拒绝调用。Go 有精确序列化上下文字节预算；Worker 另以 payload 字节数加输出预留作保守准入，不把该值冒充精确输入 Token 数。
- 只保存 Provider 流中实际出现的数字 usage；缺失值为 NULL。保留 API/provider/model、缓存读写计数和实际观察到的网络尝试数；Worker 丢失时网络尝试数为 NULL。费用始终未知，不把 SDK 未配置价格时的零估算当作账单。
- Anthropic input_tokens 与 OpenAI prompt_tokens 的缓存包含关系不同，保留 API 身份和原始计数，不据此直接推导节省金额。
- 脱敏在 Pi 原生持久化之前完成，流式通道额外保留潜在凭证后缀，防止跨 chunk 拼出完整 key。Provider 错误正文不进入业务事件/日志。

## 数据迁移

002 迁移保留旧 Agent ID/字段和全部关联记录，扩展 runtime 约束并新增 model_id、last_run_id、receipt 与 usage 字段。旧表约束需要在事务内重建，使用延迟外键检查，非删除业务数据的迁移。旧数据升级与 foreign_key_check 已实测通过；未知未来迁移版本拒绝打开。旧版本二进制的降级不受支持，应使用匹配版本或完整备份恢复。

## 验证

`npm run verify:p0` 运行 TypeScript 编译、完整 Node 测试、Go race/vet、迁移/协议负例及实际 Go 二进制冒烟。证据：docs/evidence/p0-native-runtime.json。

本地 HTTP 覆盖 OpenAI Completions、OpenAI Responses、Anthropic Messages 的原生 Worker 首轮/恢复/幂等、原始 usage、凭证反射与隐式扩展拒绝。Go 桥接覆盖取消连接、重定向、无重试、超时杀死挂起 Worker 和不可信协议帧。二进制冒烟贯穿 API → Go → Node → SDK → HTTP → SQLite，并执行真正 SIGKILL、重启、排队阻塞、显式确认和有界重建。

本地服务器提供的是合成模型输出与合成 usage，证明集成路径和边界，不证明真实模型质量、费用或缓存收益。阶段 0 的真实模型验证继续后补。
