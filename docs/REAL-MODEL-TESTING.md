# v3 原生 Pi 真实模型验证

当前开发依据：`plan-v3/`。旧 `scripts/probe-pi.mjs` 使用 SDK，不符合新版原生对照要求；其说明保留于 [REAL-MODEL-TESTING-v2.md](REAL-MODEL-TESTING-v2.md)，**不要把旧入口用于 v3 A01/A30 验收**。

## 当前已经做了什么

- `node scripts/verify-v3-phase0.mjs` 用完整安装版 CLI 和临时 Profile/本机合成 Provider 测试协议、工具循环和 Session 恢复；不产生真实质量/成本结论。
- `--personal` 显式加载用户原生配置，读取资源/默认模型元数据，不提交模型任务。当前默认 provider/model 为 `magpie` / `group/dsv41`，观察到的配置前后不变；不等于登录有效、账号有额度或该模型已成功响应。
- 个人 Profile 会执行已有可信扩展/Packages，`PI_OFFLINE=1` 只限制 Pi 启动网络活动，不保证第三方扩展无网络或无副作用。不要对不可信配置使用该探测。
- 获授权的 Linux [GroupBot 两轮真实私聊](evidence/v3-real-native-chat.json)通过正常重启与原生续聊，使用临时 Profile；另有[独立 Pi 网关检查](evidence/v3-authorized-gateway.json)。两者不构成匹配条件的 A/B，实际费用未知。

## 开始真实运行前需要确认

1. 是否采用现有原生 Pi Profile 与默认模型，或由用户选择另一已配置 Profile/精确模型。不要复制用户配置，不通过聊天/命令行输出密钥。
2. 明确允许的本次模型请求/运行次数、总时长或费用额度，以及遇到原生重试/压缩/缓存预热时如何计入与停止。**提供网关地址、凭证、模型 ID 或要求“使用此配置”都不是发送 prompt 的授权；必须在发请求前取得明确的本次模型调用授权。**次数/时长上限不是金额硬上限，失败或取消也可能计费。
3. 指定无敏感数据的测试 workspace/项目快照和允许工具范围。Personal Profile 不是沙箱，原生文件/bash 工具不会自动遵守旧 Go write_resource 锁；无人值守前必须有 OS 权限边界及子进程监督。
4. 确认至少 3 次 A/B 对照所需额度；不在失败后自动扩大额度或偷偷改模型、压缩、缓存/重试配置。

## A/B 执行契约

A 为**原生 Pi 终端**，B 为单 Pi 的 GroupBot 原生接入；相同快照、任务、模型/版本、工具配置和成果验收。只用 JSON/print/SDK 的结果不能冒充终端对照；如增加这些诊断组，必须单独标注。

至少重复 3 次（建议 5），记录每次顺序、时间窗口、冷/热缓存条件与无法控制的变量、质量通过/失败、人工介入、返工、延迟、CPU/RSS、模型调用和原始 usage。工具配置若不一致则不能下同条件成本结论；薄协作工具带来的增量也需单独列明。

终端 Pi 和 GroupBot Owner API 跑了两批各三组两轮试测。后一批两端的工具声明摘要一致，12 个回复全部通过精确比对，未观察到工具调用。终端 Pi 和 GroupBot 每组网关总 token 中位数为 1,727 和 1,864，逐组相对增量中位数为 11.46%，范围为 4.98%–14.01%。记录了 Linux 进程 CPU 时间和 RSS 采样。网关缓存条件、实际费用和代表性项目质量仍待核对，A30 保持 `inconclusive`。[工具声明匹配试测](evidence/v3-native-private-chat-matched-tools.json) · [首次试测](evidence/v3-native-private-chat-pilot.json) · [复测命令](../benchmarks/README.md)

场景按 `plan-v3/BENCHMARKS.md` 渐进覆盖连续修改、历史/记忆、交接、返工、限流、审批等待、崩溃/恢复失败及重复投递。P0 另需实际 72h 三成员自治与 24h 空闲；不使用合成 Provider 或时间加速替代。

## 用量与证据规则

- 已复现 Provider 不发送 usage 时原生 RPC totals 全零，因此 `get_session_stats` 数字不能独立证明真实零 Token。只读 raw usage 白名单已在 OpenAI-compatible 普通回复通过缺失/显式零/部分值实验，但原生摘要有/无 usage 都不触发 raw hook；无 request ID，不能直接累计流式回执。仍需验证完整观测来源及后台/重试关联，不改 payload、上下文或 provider 流来补齐。
- 分别记录 uncached input、cache read/write、output、价格来源/日期、实际费用与未知。原生目录估算不是账单，缺失项保持 unknown/null；累计事件不重复相加。
- 原生重试、压缩、预热、失败和后台调用都计入；不得只比较成功前台轮次。每成果成本以全部相关费用/通过验收数计算，零成果单独报告。
- B 相对 A 额外总 Token 中位数尽量 ≤5% 是实验目标，不是保证；质量不达标、样本波动或 usage 缺失则标失败/inconclusive，不虚构节省率。
- 原生 Session、原始 payload/日志和凭证只保存在受控、Git 忽略的测试目录；公开前复核脱敏。报告保留数字、事件类别、必要诊断与证据引用，不公开隐藏推理、凭证或私有历史。

**用户已明确授权“真实模型后补，先接通产品”**，见 [ADR 0016](adr/0016-v3-bounded-phase0-and-product-first.md)。该授权只调整开发顺序，**不等于 prompt、真实模型或付费调用授权**；连接信息和模型配置也不构成本次调用授权。调用前仍需明确授权具体请求边界。此清单保留为后置必需验收，等待产品链路可用及 Profile/额度确认；不再阻塞 P0 及后续不依赖真实证据的开发，不继续扩张 Phase 0 实验。
