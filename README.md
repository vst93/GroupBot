# GroupBot

Autonomous agents, working together.

基于 Go、SQLite 和 Pi SDK 的自托管多 Agent 群聊协作平台。当前处于 **P0 Web 与交付验收**：Go 服务、mock/原生 Pi 私聊、小组与子会话 API、聊天与管理 Web/PWA 均可运行；P0 整体验收和部署复核仍在进行。完整设计见 [plan/README.md](plan/README.md)，进度见 [docs/STATUS.md](docs/STATUS.md)。

用户已确认真实模型验证后补；后续开发继续推进，真实模型验收不会被 mock 结果替代。

## 启动当前服务

```sh
mkdir -p .tmp
go build -o .tmp/groupbot ./cmd/groupbot
.tmp/groupbot init
.tmp/groupbot serve
# Stop the service before backup:
.tmp/groupbot backup --output /secure/path/groupbot-backup.tar.gz
.tmp/groupbot restore --input /secure/path/groupbot-backup.tar.gz --data-dir /new/private/path
```

默认监听 `127.0.0.1:8080`，配置和私有 owner token 位于 `~/.groupbot`。当前支持鉴权 Agent/小组/私聊管理、选择性 @、独立子会话、Inbox、作用域团队工具、持久交接、五作用域记忆、精确 Task 认领、工作空间写锁、幂等发送、流式回复、停止、事件游标补发及停机一致性备份恢复；重启保留历史及队列。Pi 使用独立原生快照及数据库确认链恢复，结果不明时禁止自动重放。使用方法和限制见 [docs/API.md](docs/API.md)。默认 mock 和本地集成验证不需要远程凭证；使用 Pi 需按 API 文档显式配置 Worker、模型及专用凭证环境变量。构建 Web/PWA 并将其嵌入 Go 二进制：`npm ci --ignore-scripts && npm run build:web && go build -o groupbot ./cmd/groupbot`。登录后可在同源 Web 界面聊天、创建 Agent/小组、管理 Task 与五作用域记忆；服务 API 和部署限制见 [docs/API.md](docs/API.md)。容器与 systemd 参考文件已提供，但不代表生产环境代配置或安全审计。

## 技术验证内容

- 真正嵌入 Pi SDK 的离线测试：流式输出、自定义工具、保存恢复、取消、并发会话、显式扩展加载、工具输出控制、增量注入和压缩后的上下文重建。
- 真正杀死 Worker 子进程的恢复实验，以及 100/1000 条历史的可重复上下文微基准。
- Go ↔ Node 双向 stdio JSON-RPC 原型：版本协商、工具回调、超时取消、stderr 分离、崩溃重启、帧大小限制。
- SQLite WAL、FTS5 中文检索、迁移回滚、重开数据库及并发更新/唯一认领验证。
- 本机 Codex App Server 握手与协议能力探测，不发起模型调用。
- 受请求额度和超时限制的真实 Pi 验证入口；已通过本地 HTTP 模拟测试，远程模型运行尚待配置。

以上技术实验与产品服务的验收分开。Mock usage 不代表真实费用，进程隔离不等于安全沙箱，当前服务切片不代表完整 P0 已验收。

## 运行验证

当前验证环境为 Linux amd64、Go 1.26.3、Node 26.2.0、npm 11.14.1、Codex CLI 0.172.0。Pi SDK 要求 Node ≥22.19.0，其他版本尚未验证。

```sh
npm ci --ignore-scripts
go mod download
npm test
go test -race ./probes/...
go vet ./...
npm run probe:codex
npm run benchmark:context
npm run verify:phase0
npm run verify:p0
npm run typecheck:web
npm run test:web
npm run smoke:web
```

`verify:phase0` 运行技术实验和微基准，写入 `docs/evidence/phase-0-offline.json`；`verify:p0` 运行 Go 格式/静态/race 检查、产品测试及备份/恢复二进制冒烟，写入 `docs/evidence/p0-backup-recovery.json`。Web 单元测试由 `test:web` 执行；`smoke:web` 使用真实 Go 二进制、临时数据目录、Mock Runtime 和本机 Chromium 检查浏览器聊天、事件重连补发、任务/记忆管理、PWA 静态资源、桌面与移动视口及键盘操作，结果仅证明本地实现，不代表远程模型体验。基准范围与质量负对照见 [benchmarks/README.md](benchmarks/README.md)。Codex 探测要求 `codex` 在 PATH 中；缺少时会如实失败，不以跳过冒充通过。Go 默认代理无法连接时可由调用方选择可用镜像，例如 `GOPROXY=https://goproxy.cn go mod download`；项目不修改全局 Go 配置。

真实模型配置与运行方式见 [docs/REAL-MODEL-TESTING.md](docs/REAL-MODEL-TESTING.md)。`npm run probe:pi -- --check` 只校验配置；正式探测须明确模型、凭证和最大请求次数，不包含在离线检查命令中。

## 交付方向

阶段 0 → P0 群聊 MVP → P1 自主协作 → P2 成长治理 → P3 生态 → P4 高级增强。客户端当前仅 Web/PWA，要求成熟现代化视觉与完整响应式体验；原生桌面和手机客户端不在本轮范围。每个验收切片完成后提交并推送代码。

依赖与 Runtime 实验见 [ADR 0001](docs/adr/0001-phase-0-runtime-and-storage.md)，基础服务架构见 [ADR 0002](docs/adr/0002-runnable-service-slice.md)，原生 Pi 接入见 [ADR 0003](docs/adr/0003-native-pi-private-chat.md)，小组路由与增量上下文见 [ADR 0004](docs/adr/0004-group-routing-and-inbox.md)，Go 团队工具与持久交接见 [ADR 0005](docs/adr/0005-scoped-team-tools-and-handoff.md)，精确 Task 与工作空间锁见 [ADR 0006](docs/adr/0006-exact-task-claims-and-workspace-locks.md)，五作用域记忆与撤权恢复见 [ADR 0007](docs/adr/0007-scoped-memory-and-context-revocation.md)，停机一致性备份见 [ADR 0008](docs/adr/0008-offline-backup-and-atomic-restore.md)。真实模型基线、完整验收与产品开发尚未完成。

## 许可证

Copyright (c) 2026 vst93。

本项目采用 [Apache License 2.0](LICENSE)。第三方依赖保留各自许可证；已收录的许可证副本见 [docs/licenses](docs/licenses)。

公开仓库：https://github.com/vst93/GroupBot 。
