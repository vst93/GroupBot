# GroupBot

Autonomous agents, working together.

以群聊为核心的自托管通用 Agent 组织。**唯一开发基线是 [plan-v3/](plan-v3/README.md)，原生技术准备已收口，P0 首个原生 Profile／Session → 私聊 → 流式 Web 工程闭环已通过。真实模型验收后补，不再阻塞无凭证产品开发。**

目标是高效、稳定、低 Token 消耗和长期自主迭代，而非接入更多工具。原生 Agent 独占模型上下文、Session、Compaction 和缓存；GroupBot 管理组织状态。无内嵌 Pi SDK、无平台历史装配、无强制中央 Agent 或 Brain + Hands。

> **迁移状态**：现有 Go/SQLite/API/Web/PWA 可运行，但生产执行链仍是待替换的 v2 SDK Worker/Assembler/Codex adapter。显式新开发库已接完整 Pi CLI 的手动私聊与 Web 原生配置/停止/错误/恢复展示；不能称为 v3/P0 整体验收。不会直接推倒现有模块或丢弃用户数据。

## 进度与证据

- [开发状态](docs/STATUS.md)
- [保留 / 重构 / 移除 / 未知：迁移审计](docs/V3-MIGRATION-AUDIT.md)
- [Phase 0 实测、失败与待验证](docs/V3-PHASE0.md)
- [v3 A01–A38 验收映射](docs/ACCEPTANCE-MAP.md)
- [原生所有权与并行迁移 ADR](docs/adr/0014-v3-native-ownership-and-parallel-probe.md)
- [原生聊天开发入口（Web/CLI/HTTP/SSE，可信本地手动受限模式）](docs/NATIVE-CHAT-DEVELOPMENT.md)
- [产品先行与后置验收 ADR](docs/adr/0016-v3-bounded-phase0-and-product-first.md)
- [后置真实模型测试及授权要求](docs/REAL-MODEL-TESTING.md)

## v3 Phase 0 验证

要求 Linux、Go（当前 1.26.3）、Node（当前 26.2.0）及用户已安装的 Pi CLI（本次验证 1.7.0）。其他版本/平台需重新验证。Pi 自身依赖由其安装方式提供，新路径不嵌入 SDK。

```sh
npm ci --ignore-scripts
go mod download
node scripts/verify-v3-phase0.mjs
```

默认用临时生成的 Profile 与本机合成 Provider，验证完整 Pi 进程，而不使用个人凭证或调用远程模型。可显式选择：

```sh
# 个人配置只读元数据（不发模型 prompt）+ 临时 user systemd service 故障实验
node scripts/verify-v3-phase0.mjs --personal --systemd
# 另加生成 Profile 的离线文件/网络隔离实验（不使用个人配置）
node scripts/verify-v3-phase0.mjs --personal --systemd --sandbox
```

`--personal` 会加载用户的原生扩展/Packages：与日常 Pi 一样具有当前账号权限，不能把 `--offline` 或无模型 prompt 当安全沙箱/零网络保证。`--systemd` 需要可用的 user manager/cgroup v2，不写全局服务配置。`--sandbox` 需要 bubblewrap、可用的非特权 namespaces 和本机 managed Pi 安装布局；只验证离线临时 Profile，不是个人配置/在线模型/生产自治验收。

输出在 `docs/evidence/v3-phase0-local.json`。本地检查成功**不代表 Phase 0 整体验收通过**。当前已复现：缺失 Provider usage 会被 Pi 归一化为零；裸进程组终止不能覆盖原生 detached shell。临时 systemd cgroup 的 MainPID 崩溃、控制端丢失后的独立超时与显式停止已补测，但不是文件/网络沙箱或生产监督。Agent abort 不覆盖独立 RPC bash；连接退出也不代表 cgroup 已停止。原生压缩/overflow/摘要取消与崩溃已通过真实 CLI＋合成 Provider 测试；普通回复 usage 只读观测局部通过，但摘要 raw hook 没有回执。真实模型登录、摘要质量、A/B 成本质量仍待验证，费用保持 unknown。

## 运行现有服务（迁移前参考）

```sh
mkdir -p .tmp
go build -o .tmp/groupbot ./cmd/groupbot
.tmp/groupbot init
.tmp/groupbot serve
```

默认 loopback `127.0.0.1:8080`，数据根 `~/.groupbot`；默认 Mock 不调用模型。已有聊天、组/成员、任务、记忆、成果/审批基础和 Web/PWA 可保留复用。具体当前 API/旧配置见 [docs/API.md](docs/API.md)，它描述的是迁移前实现，不指导新增 SDK 功能。

Web 源构建：`npm run build:web && go build -o .tmp/groupbot ./cmd/groupbot`。停机一致性备份：

```sh
# 先安全停止服务及执行器；备份含敏感数据，使用受控目录
.tmp/groupbot backup --output /secure/path/groupbot-backup.tar.gz
.tmp/groupbot restore --input /secure/path/groupbot-backup.tar.gz --data-dir /new/private/path
```

现有备份只证明旧数据布局，不自动覆盖新的原生 Session 外部引用；生产迁移需另做副本 dry run、数据/权限核对和回滚演练。

## 回归与交付顺序

```sh
npm test                       # 历史 SDK fixture 回归，不是 v3 原生验收
npm run typecheck:web
npm run test:web
go test -count=1 -race ./...
go vet ./...
```

旧 `npm run verify:phase0`、`npm run verify:p0` 仅为历史回归入口，会生成旧命名报告；不能用来宣称 v3 阶段通过。旧阶段结果见 [STATUS-v2.md](docs/STATUS-v2.md)，ADR 0001–0013 的冲突架构由 ADR 0014 取代。

按 **技术准备 → P0 聊天及协作闭环 → P1 ACP/长期运行强化 → P2 成长与生态** 实现。依据用户最新授权，真实模型、A/B 与长时运行验收后补，不阻塞不依赖它们的工程开发，但不提前宣称验收完成。停止新增 Phase 0 探针，下一步实现群聊/子话题与可靠增量协作。原生私聊的浏览器/实际文件备份恢复证据见 [Web QA](docs/NATIVE-CHAT-WEB-QA.md)，不等于真实模型验收。Web/PWA 优先，不开发原生桌面/手机客户端；生产迁移、自治安全资格不后补。通过验收的切片提交并推送到已确认的 `origin/main`，不强推。新版迁移与引用核对全部完成后清理旧 `plan/`，当前暂留历史对照。

## 许可证

Copyright (c) 2026 vst93。采用 [Apache License 2.0](LICENSE)。第三方依赖保留各自许可证，副本见 [docs/licenses](docs/licenses)。

公开仓库：https://github.com/vst93/GroupBot 。
