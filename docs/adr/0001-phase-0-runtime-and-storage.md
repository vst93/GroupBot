> **v2 历史 ADR**：保留实现来源与当时限制，不作为 v3 开发依据。SDK/Context Assembler/Codex ephemeral 等冲突设计由 [ADR 0014](0014-v3-native-ownership-and-parallel-probe.md) 取代；可复用业务部分须按 `plan-v3/` 重新验收。

# ADR 0001：阶段 0 Runtime、协议与存储验证

状态：采纳当前原型选择；阶段 0 总体验收仍待完成。

## 依据与依赖

2026-11-30 在 Linux amd64 上检查 npm 实际发布包、安装后的类型定义及实现。旧 `@mariozechner/pi-*` 0.73.1 包已在 npm 标记弃用，指向 `@earendil-works/pi-*`。锁定 `@earendil-works/pi-coding-agent` 和 `@earendil-works/pi-ai` **1.7.0**，不依赖宿主机 Pi CLI。`typebox` **1.3.27** 用于 SDK 自定义工具的参数 schema。所有直接/传递依赖由 package-lock.json 锁定。

SDK 包元数据声明 MIT；已核对上游 v1.7.0 标签的 LICENSE，副本见 `docs/licenses/pi-1.7.0-MIT.txt`。这是 Pi 许可证核查，不是全部发行依赖许可证审计。当前 npm audit 为零已知漏洞，审计只代表本次数据源结果。项目整体许可证已按用户最新决定改用 Apache-2.0（见根目录 LICENSE）；完整发行依赖清单仍须在产品发布前核查。

SQLite 使用 `modernc.org/sqlite` **v1.63.0**，实测 SQLite **3.54.1**，支持纯 Go、WAL、FTS5。直接使用 database/sql；目前实验不足以证明需要 sqlc 或迁移框架。版本由 go.mod/go.sum 锁定。协议原型和 SDK 实验使用独立 probes/ 与 JavaScript 脚本，生产 Worker 在 P0 使用 TypeScript。

## 实测结论

| 能力 | 证据 | 边界与实现影响 |
|---|---|---|
| SDK 嵌入、流式、工具调用 | workers/pi/sdk.test.mjs | 使用真实 Pi Agent Loop，Provider 为离线确定性实现；不证明真实模型工具使用质量 |
| Session 保存/恢复 | SDK 测试重新打开真实 JSONL | 后续新消息不重复旧用户输入；这是正常进程恢复，不证明掉电持久性 |
| 取消、同会话重入 | SDK 测试 abort 及重叠 prompt | Provider 遵循 AbortSignal；真实网络、子进程和外部副作用取消仍待验证 |
| 不同 Session 隔离 | 并行实例的历史互不包含对方内容 | 不构成 OS 沙箱；生产初期选择进程隔离，不承诺热 Worker 安全复用 |
| Extension 发现边界 | 显式 ResourceLoader 对工作区恶意扩展/AGENTS 哨兵不加载 | 生产禁用隐式发现，批准的扩展另行注入；扩展本身具有宿主进程代码执行能力 |
| 上下文注入 | 自定义消息批次重复注入实测重复出现 | SDK 不按 details.batchId 去重；Go/桥接必须跟踪批次、generation 与确认 |
| 首次注入持久化 | 对话开始前 custom message 不创建 JSONL | 不能把 sendCustomMessage 返回视为持久确认 |
| 压缩 | SessionManager 写入压缩条目后重建上下文，原始记录保留 | 验证的是压缩结构与恢复；模型生成摘要的质量、费用和安全尚未验证 |
| Usage/cached usage | 完成消息保留 mock usage/cacheRead | 仅验证数据通道；真实 Provider、计费语义和缓存冷热尚未验证 |
| 双向协议 | Go 启动 Node fixture，工具回调、超时、取消、崩溃重启、stderr、64 KiB 限制 | 目前仅实验，不是通用生产协议客户端；重启不重放有副作用 Run |
| WAL/迁移/并发 | probes/sqlite 测试与 race | 事务化 DDL 可回滚，迁移重复不改版本，16 并发更新不丢失，精确认领唯一 |
| 中文检索 | unicode61/trigram/子串实测 | unicode61 无法按中文词内片段匹配，trigram 少于三个字符不能 MATCH；短查询用授权过滤后的 instr 回退，后续用真实语料验证质量和性能 |

## 持久确认策略

当前 SDK SessionManager 使用同步文件追加，但未发现 fsync 保证；首次只有 setup/custom 条目时还可能不落盘。生产桥接必须先以 SQLite 持久化业务消息及注入意图，在 Worker 确认 JSONL 中对应批次并完成必要刷盘后提交业务游标；遇到不确定状态，重建有界上下文，不盲目推进或重复追加。具体故障窗口协议将在 P0 实现并通过故障注入验收。本 ADR 不声称该生产确认协议已经实现。

## Codex 探测

本机为 `codex-cli 0.172.0`。通过 App Server stdio initialize/initialized；对不存在的线程调用 turn/interrupt 得到业务错误，确认方法可识别。由实际安装版本生成的 experimental schema 包含 thread/resume、turn/interrupt、sandbox、approvalPolicy、dynamicTools 与 config。

schema 存在不证明 MCP 注入、恢复或权限隔离已可用。尚未执行真实模型 turn，未验证实际中断、恢复持久对话、MCP 协作工具或费用。`scripts/probe-codex.mjs` 不启动模型调用，只报告能力探测，并禁止将它作为 A13 完整验收。生产适配必须使用版本/能力探测与明确拒绝不支持模式。

## 尚待阶段 0 完成

- 获得项目专用模型配置和明确测试额度后，执行有限预算真实 Pi 基线，分别记录缓存冷热、质量、usage 与估算差异。
- 真实 Provider 的压缩/工具/usage 边界尚待验证；生产持久确认和核对状态机在 P0 实现并故障注入。
- BENCHMARKS 十类 fixture 及可执行上下文微基准已建立；其余场景随 P0/P1 生产路径接入，不用原型虚构成本节省。
- 仓库发布条件已解决：用户授权创建公开仓库 `vst93/GroupBot`，已配置 `origin` 并首次推送 `main`；后续继续推送已验收的切片。

## 第二切片：Extension、故障窗口与上下文微基准

实测 `DefaultResourceLoader` 的 `noExtensions: true` 禁止自动发现，同时允许 `additionalExtensionPaths` 中明确批准的 TypeScript 扩展；全局和工作区哨兵扩展均未执行。`noContextFiles/noSkills/noPromptTemplates/noThemes` 同时关闭隐式资源。调用 `session.bindExtensions({})` 启动扩展；1.7.0 实际类型要求参数对象，文档中省略参数的写法会报错。

`tool_result` 对原生 read 生效，实验保留日志中间的关键 ERROR、末尾上下文及完整原文引用，原文文件权限为 0600，原失败状态可保留。但**钩子抛错时 SDK 记录扩展错误并继续传递原始输出**，因此不能用该钩子单独落实安全过滤或硬上下文限额。生产工具包装/执行环境必须在进入 SDK 前落实必要限制，错误时明确拒绝或暂停；这属于尚待实现的 P0/P1 边界。

新增两个真正子进程 SIGKILL 实验：在 Provider 等待期间，以及工具已写入并刷盘外部副作用但尚未返回时杀死 Worker。独立进程恢复后保留已完成及中断的用户消息；副作用记录只有一份，未重放工具。该试验由恢复模式只执行新的只读检查，**不证明 SDK 自动判断未知副作用**；生产仍须先核对再决定恢复/重试。模拟 JSONL 尾行撕裂时，SDK 会跳过损坏行并插入换行，使后续追加消息可以再次恢复；损坏证据仍在原文件。不能将“open 成功”视为所有批次完整，也未验证 OS 掉电耐久性。

`benchmarks/context.mjs` 对 100/1000 条历史各运行三种配置，每种重复三次。只保留最近 20 条的负对照全部缺失指定旧信息，窗口加 ID 查询与全量历史都通过信息可用性 oracle；查询增加一次 Provider 往返。记录序列化字节和时间，**不记录虚构的真实 Token/费用收益**。这不是生产 Context Engine，也不是模型推理质量评估。报告与十类场景追踪见 benchmarks/README.md。

增加锁定版本的 Prettier 作为开发依赖，用于脚本、fixture 与 package.json 的统一格式检查，不进入产品运行依赖。

## 第三切片：有限额度的真实模型验证入口

`workers/pi/live-probe.mjs` 和 `scripts/probe-pi.mjs` 使用显式模型/凭证与隔离目录运行 Pi SDK，不复用宿主 Pi/Codex 配置。强制配置请求额度，关闭自动重试、缓存预热、自动压缩及隐式扩展，在实际 HTTP 发包处计数并拒绝超额请求；同时检查输出 Token 参数、单请求/总超时及端点范围，拒绝重定向。仅暴露无副作用的测试查询工具。

14 项新增测试通过：OpenAI completions 的四项完整基础流程，OpenAI responses/Anthropic 的基础 HTTP 流、参数与 usage，额度耗尽、429 不重试、超时取消、重定向拒绝、缺失与零 usage 区分、重复累计事件去重、工具调用证据、SDK 持久化前凭证脱敏及 CLI 配置拒绝。全部使用本机模拟服务器和测试专用哨兵值，**没有调用真实远程模型**。

SDK 的 streamFunction 可以异步返回流，因此脱敏转发必须等待实际流对象。原始 Provider 事件仅提取数字 usage 字段；SDK 归一化记录可能包含默认零值，两者分开保存。原始错误不进入报告，凭证回显在事件进入 SDK 前替换。计费保持未知，目录价格仅为估算；请求/输出参数上限不承诺金额硬上限。响应文本仅记录哈希、长度及验收结果，工具项必须有实际工具调用。

首次/重复前缀、持久会话恢复和工具调用构成基础探测，通常至少需要五次 HTTP 请求；失败时不会自动提高额度。完整 Provider 质量、长上下文缓存和成本基线仍需在用户配置后实测。当前环境专用变量缺失且无本地 .env，CLI 配置检查返回 2，阶段 0 继续保持未完成。配置说明见 docs/REAL-MODEL-TESTING.md。
