# GroupBot

Autonomous agents, working together.

基于 Go、SQLite 和 Pi SDK 的自托管多 Agent 群聊协作平台。当前处于**阶段 0 技术验证**，尚无可运行的产品服务或 Web 界面。完整设计见 [plan/README.md](plan/README.md)，进度见 [docs/STATUS.md](docs/STATUS.md)。

## 当前可运行内容

- 真正嵌入 Pi SDK 的离线测试：流式输出、自定义工具、保存恢复、取消、并发会话、显式扩展加载、工具输出控制、增量注入和压缩后的上下文重建。
- 真正杀死 Worker 子进程的恢复实验，以及 100/1000 条历史的可重复上下文微基准。
- Go ↔ Node 双向 stdio JSON-RPC 原型：版本协商、工具回调、超时取消、stderr 分离、崩溃重启、帧大小限制。
- SQLite WAL、FTS5 中文检索、迁移回滚、重开数据库及并发更新/唯一认领验证。
- 本机 Codex App Server 握手与协议能力探测，不发起模型调用。
- 受请求额度和超时限制的真实 Pi 验证入口；已通过本地 HTTP 模拟测试，远程模型运行尚待配置。

这些是技术实验，不是生产 Runtime 或安全沙箱。Mock usage 不代表真实费用，权限与故障原型不等同于产品验收通过。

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
```

最后一条命令运行格式化/静态检查、离线测试和微基准，并写入 `docs/evidence/phase-0-offline.json`。基准范围与质量负对照见 [benchmarks/README.md](benchmarks/README.md)。Codex 探测要求 `codex` 在 PATH 中；缺少时会如实失败，不以跳过冒充通过。Go 默认代理无法连接时可由调用方选择可用镜像，例如 `GOPROXY=https://goproxy.cn go mod download`；项目不修改全局 Go 配置。

真实模型配置与运行方式见 [docs/REAL-MODEL-TESTING.md](docs/REAL-MODEL-TESTING.md)。`npm run probe:pi -- --check` 只校验配置；正式探测须明确模型、凭证和最大请求次数，不包含在离线检查命令中。

## 交付方向

阶段 0 → P0 群聊 MVP → P1 自主协作 → P2 成长治理 → P3 生态 → P4 高级增强。客户端当前仅 Web/PWA，要求成熟现代化视觉与完整响应式体验；原生桌面和手机客户端不在本轮范围。每个验收切片完成后提交并推送代码。

依赖选择与已知限制见 [ADR 0001](docs/adr/0001-phase-0-runtime-and-storage.md)。真实模型基线、完整验收与产品开发尚未完成。

## 许可证

Copyright (c) 2026 vst93。

本项目采用 [Apache License 2.0](LICENSE)。第三方依赖保留各自许可证；已收录的许可证副本见 [docs/licenses](docs/licenses)。

公开仓库：https://github.com/vst93/GroupBot 。
