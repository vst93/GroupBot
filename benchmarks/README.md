> **历史 v2 fixture 说明**：本文 SDK/上下文装配实验仅作迁移回归，不是新版基准。v3 唯一标准是 [plan-v3/BENCHMARKS.md](../plan-v3/BENCHMARKS.md)，当前实测与缺口见 [docs/V3-PHASE0.md](../docs/V3-PHASE0.md)。

## v3 终端 Pi 与 GroupBot 私聊试测

Linux 主机需要 user systemd、cgroup v2、Python 3 和已安装的完整 Pi CLI。请为已授权的本机 `127.0.0.1:3425` 网关设置 `GROUPBOT_BENCHMARK_GATEWAY_KEY`。运行器使用生成的 Profile 和空工作区。每组按顺序运行两端，每端最多转发两次请求。标准输出记录脱敏的回复断言、工具声明摘要、网关用量和进程采样。

```sh
mkdir -p .tmp
go build -trimpath -o .tmp/groupbot-bench ./cmd/groupbot
for pair in 1 2 3; do
  python3 benchmarks/native-private-chat.py --pi "$(command -v pi)" \
    --groupbot .tmp/groupbot-bench --pair "$pair"
done
```

当前试测让两端加载产品扩展，比较网关收到的完整工具声明，并采样 Linux Pi 和 GroupBot 进程的 CPU 与 RSS。两轮任务只检查原生会话的回忆与修改。终端工具指向无记忆路由的本机观测器，若任务需要使用工具，应另行验证两端的工具执行能力。供应商缓存条件、实际费用和代表性项目质量仍待核对，A30 保持 `inconclusive`。[工具声明匹配试测](../docs/evidence/v3-native-private-chat-matched-tools.json) · [首次工具声明不同的试测](../docs/evidence/v3-native-private-chat-pilot.json)

## v3 三成员群聊路由

在配置了 `GROUPBOT_BENCHMARK_GATEWAY_KEY` 的同一 Linux 测试环境运行下列命令。脚本使用独立开发库和临时 Profile，最多转发三个模型请求。它通过 Owner API 核对投递台账、子话题 Session 以及模型请求中的合成记忆标记。

```sh
mkdir -p .tmp
go build -trimpath -o .tmp/groupbot-bench ./cmd/groupbot
node benchmarks/native-group-routing.mjs --pi "$(command -v pi)" --groupbot .tmp/groupbot-bench
```

[实测记录](../docs/evidence/v3-real-native-group-routing.json)

## v3 原生群暂停

在同一 Linux 环境运行下列命令。测试向已授权网关转发一次请求并暂扣响应，然后通过 Owner API 暂停群。脚本检查两条 Run 的取消状态、Drive Job、后续提交和原执行 cgroup。

```sh
mkdir -p .tmp
go build -trimpath -o .tmp/groupbot-bench ./cmd/groupbot
node benchmarks/native-group-pause.mjs --pi "$(command -v pi)" --groupbot .tmp/groupbot-bench
```

[实测记录](../docs/evidence/v3-real-native-group-pause.json)

## v3 私聊记忆检索和会话隔离

使用同一 Linux 测试环境、已构建的 GroupBot 和 `GROUPBOT_BENCHMARK_GATEWAY_KEY`。每次运行在独立开发库中验证已有会话的 `memory_search`、新会话的 Agent 记忆和作用域隔离，最多转发四个网关请求。

```sh
python3 benchmarks/native-private-memory.py --pi "$(command -v pi)" \
  --groupbot .tmp/groupbot-bench
```

同一脚本的 `--scenario membership` 场景覆盖私聊与项目隔离、两名成员的记忆范围和离组撤权。每次运行最多转发七个网关请求，单个 Run 最长 90 秒。

[私聊实测](../docs/evidence/v3-real-native-private-memory.json) · [成员与撤权实测](../docs/evidence/v3-real-native-membership-memory.json)

同一脚本的 `--scenario audit` 场景覆盖来源引用、修订冲突、删除、受影响 Session 退休及删除后的审计。使用临时开发库和合成记忆，每次最多转发四个网关请求。[实测记录](../docs/evidence/v3-real-native-memory-audit.json)

## v3 原生任务与独立测试回执

使用同一 Linux 测试环境、已构建的 GroupBot、Git、Go 和 `GROUPBOT_BENCHMARK_GATEWAY_KEY`。脚本在同一提交上运行两次 Go 测试，分别产生失败和通过回执。模型先认领任务并登记成果。Owner 在两次完成请求被拒后依次导入回执，核对完成、审批和后继 Job。每次运行最多转发九个网关请求，单个 Run 上限 150 秒。

```sh
node benchmarks/native-task-receipt.mjs --pi "$(command -v pi)" --groupbot .tmp/groupbot-bench
```

成功报告中的 `attempts[-1].receipt_evidence` 位于已存档报告。逐项将 `receipt` 写入 JSON 文件，将 `combined_output` 的 UTF-8 字节原样写入日志，再运行 `node scripts/verify-test-receipt.mjs RECEIPT.json OUTPUT.log TRUSTED_PUBLIC_KEY_BASE64`，使用同一试次记录的 `pinned_test_runner_public_key`。有效失败回执退出 1，有效通过回执退出 0。

[实测记录](../docs/evidence/v3-real-native-task-receipt.json)

## v3 原生私聊排队

使用同一 Linux 测试环境、已构建的 GroupBot 和 `GROUPBOT_BENCHMARK_GATEWAY_KEY`。脚本暂扣首轮网关响应，提交两条后续私聊消息，再核对队列、持久事件、网关输入与幂等重发。每次最多转发三个网关请求。

```sh
python3 benchmarks/native-private-fifo.py --pi "$(command -v pi)" --groupbot .tmp/groupbot-bench
```

[实测记录](../docs/evidence/v3-real-native-private-fifo.json)

## v3 原生反思的日配额

在相同的 Linux 测试环境使用已构建的 GroupBot 和 `GROUPBOT_BENCHMARK_GATEWAY_KEY`。先在关闭反思的群组通过原生工具排队两项请求，再从 Owner API 开启反思并设定日配额 1。脚本核对关联 Run、持久领取计数、第二项请求和策略审批历史。每轮最多转发六个网关请求。

```sh
python3 benchmarks/native-reflection.py --pi "$(command -v pi)" --groupbot .tmp/groupbot-bench
```

[实测记录](../docs/evidence/v3-real-native-reflection.json)

# 阶段 0 基准与后续产品场景

`fixtures.json` 固定十类场景的输入规模、事件和预期约束，对应 plan/BENCHMARKS.md。它是后续真实产品运行器的测试数据，不表示十类场景均已实现。产品缺少对应能力时不得把 fixture 本身视为验收证据。

## 当前可执行的上下文微基准

```sh
npm run benchmark:context
```

`context.mjs` 在真实 Pi SDK/Agent Loop 上运行确定性离线 Provider，分别构造 100/1000 条公开历史，加入一条不应注入的其他组记录，并将所需信息放在历史前四分之一处。每种配置重复三次：

| 配置 | 注入策略 | 预期信息完整性 |
|---|---|---|
| full | 全部授权历史 | 能取得指定历史信息 |
| windowOnly | 最近 20 条历史 | 故意缺失早期信息，作为质量失败对照 |
| windowAndLookup | 最近 20 条 + 精确 ID 查询工具 | 通过真实工具调用取回缺失信息 |

Provider 按 fixture 标记返回答案或发起查询，验证的是上下文/工具信息通道，不是模型推理能力。fixture 内过滤不替代服务端授权验收。windowOnly 的失败是预期负对照；报告保留其 0% 成果率及 `N/A` 每成果费用，不能将它解释为成功优化。

报告写入 `docs/evidence/phase-0-context.json`，包含每次请求数、注入消息数、序列化上下文字节、执行时间和重复运行分布。真实 Token、费用与缓存命中均为 unknown/null；mock usage 不计入真实费用。序列化字节不等于 Provider 的计费 Token，SDK 内部 Prompt 改变也会影响结果。

## v3 长时场景 runner（入口，不是已完成验收）

`native-long-duration.mjs` 提供长期场景的可审查执行入口。它默认使用规范要求的真实时长：`idle` 为 24 小时，`autonomy` 为 72 小时。完整 24 小时 idle 必须显式传入 `--authorize-long-duration`；没有该标志时 runner 在启动服务前生成 fail-closed 报告。`idle` 创建十个临时 native Group，启用 Drive 但不创建有效事件；本地 observer 拒绝任何模型请求并按轮询记录 Group 状态。idle 观察本身不需要上游凭证，因为预期是零模型调用，但仍需要明确的长期运行授权。

```sh
npm run benchmark:long-duration -- \
  --mode idle --pi "$(command -v pi)" --groupbot .tmp/groupbot-bench \
  --report .tmp/native-long-idle.json
```

短时自检必须显式传入 `--duration-seconds` 和 `--allow-short-run`，报告会写入 `acceptance_eligible: false`；短时自检用于验证启动、观察、零调用断言和清理，不得作为 24 小时证据。runner 不会自动访问上游网关或读取凭证。完整 idle 命令示例：

```sh
npm run benchmark:long-duration -- --mode idle \
  --authorize-long-duration --pi "$(command -v pi)" \
  --groupbot .tmp/groupbot-bench --report .tmp/native-long-idle.json
```


`autonomy` 当前只执行 fail-closed 资格报告：runner 不会自动开启 Group 的 `native_autonomy` Owner policy，也不会自行制造 Goal/Task 工作；外部脚本自行发消息不能证明产品自治，因此 runner 不绕过正常产品入口，也不启动模型调用。只有 Owner 通过产品入口开启策略、产品后台派发、监督释放、授权真实模型和故障核对边界具备后，才可把该模式接入 72 小时实验。

报告保留模式、实际/请求时长、主机 supervisor 前置、轮询 checkpoint、observer 请求和失败原因；默认不保存原始模型 payload。长时场景仍须结合 `plan-v3/BENCHMARKS.md`、成本/用量、故障注入和人工介入记录完成正式验收。

## 其他场景的当前覆盖

| fixture | 当前证据 | 仍待验证 |
|---|---|---|
| chat-routing | 固定输入与预期 | P0 服务端唤醒和漏响应 |
| handoff | 三角色成果与独立验收目标 | 真实多成员协作、质量和成本 |
| context-history | context.mjs 可执行微基准 | 生产 Context Engine 与真实模型 |
| join-and-restore | SDK 保存恢复、注入、压缩结构测试 | 公共检查点及 Go 确认游标 |
| idle-groups | 固定 24h 无变化场景 | 实际运行 24h，不能用时间加速替代 |
| cross-group-sessions | SDK 并行会话不串历史 | 生产并发限额、权限与资源占用 |
| duplicate-claims | SQLite 唯一认领实验 | 生产业务指纹、消息去重及独立评审 |
| large-tool-output | 原生 read 的输出治理和错误保留实验 | 服务端原文授权、配额、故障时硬限额 |
| concurrent-summaries | 固定并发范围与版本 | 生产检查点认领、来源及后台成本 |
| crash-and-budget | 真正 SIGKILL 的 Pi 会话恢复及未知副作用实验 | 生产核对状态机、预算预留和真实 Provider |

72h 三组九成员负载由 P1 验收单独安排。当前短时实验均不构成该长期测试。

## 真实模型报告要求

必须记录 Provider/模型版本、额度、价格来源和日期、硬件、权限、缓存冷热、重复样本、成功/失败证据、输入/输出/缓存 usage、后台成本与估算差异。成本按全部相关实际费用除以验收成果数计算，零成果为 N/A、未知费用不得记零。只有质量门槛通过后才比较费用。模型测试配置和额度未明确前不发起付费请求。
