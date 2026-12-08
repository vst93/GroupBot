# 构建与运行成本（v3）

更新时间：2026-12-08。本文记录镜像、Go 构建与本地缓存的实测数据与治理方式，避免"持续迭代"变成磁盘与时间的持续堆积。

## 一、镜像：从 Node 运行时改为静态二进制

改动前 `Dockerfile` 的运行时阶段是 `node:22-bookworm-slim`，并 `COPY` 了 `npm ci --omit=dev` 的产物。实测那份生产依赖是 **51 MB**（`lucide-react` 37 MB、`react-dom` 7.1 MB、`typebox` 5.9 MB、`marked` 768 KB）。

**这些在运行时全部没被读取**：

- Web 产物由 `go:embed all:dist` 编进 Go 二进制，服务端不读 `node_modules`。
- Pi 扩展 `extensions/pi/groupbot.ts` 由 `piextension.Materialize()` 从 `go:embed` 写出到临时目录，不依赖仓库的 `node_modules`。
- 扩展 `import { Type } from "typebox"`，而 `typebox` 由 **Pi 自身**提供。实测：把 `groupbot.ts` 单独放到一个没有 `node_modules` 的空目录，Pi 仍能加载并注册 `groupbot-native-status`。

所以运行时阶段现在只装一个静态二进制。同时：

- 运行时基础镜像从 `node:22-bookworm-slim`（约 200 MB）改为 `alpine:3.21`（13 MB）+ `ca-certificates`。
- 证书从 Go 构建阶段复制，**运行时阶段不执行 `apk add`**，构建不需要 Alpine 包网络。
- 构建阶段用 `--mount=type=cache` 分别缓存 npm、Go 模块和 Go 构建缓存，改 Go 代码不重建前端，反之亦然。
- 只 `COPY` 构建真正需要的目录（`cmd`、`internal`、`extensions`、`web`），不再 `COPY . .`。
- `.dockerignore` 补上 `plan-v3`、`Dockerfile`、`compose.yaml`、`README.md` 等，避免无关文件进入构建上下文。

静态二进制实测 **14 MB**（`CGO_ENABLED=0 go build -trimpath -ldflags="-s -w"`，`file` 确认 statically linked）。

### 顺带发现的一个既有缺陷

`go.mod` 要求 `go 1.26.3`，而 `golang:1.26-alpine` 实际是 **1.26.2**，构建直接报 `go.mod requires go >= 1.26.3`。原 `Dockerfile` 用的 `golang:1.26-bookworm` 有同样问题——`docs/STATUS.md` 里"镜像构建两次因 Docker Hub 网络超时未验证"意味着这个版本错配从未暴露。已改为 `golang:1.26.3-alpine`。

**本机网络限制**：Go 模块代理与 Alpine 包源均不可达，因此完整 `docker build` 未能在本机跑通；已用 `docker build --check` 验证语法无警告，并单独验证了 Go 版本、静态二进制构建与运行。镜像端到端构建仍待有网络的环境复验。

## 二、Go 构建缓存：28 GB → 8 KB

本机 `GOCACHE` 曾累积到 **28 GB / 84575 个文件**。清空后一次全量 `go build ./...` 只要 **50 秒 / 178 MB**，说明膨胀来自反复的变体累积而非单次构建。

实测各变体的增量：

| 操作 | GOCACHE |
|---|---|
| 清空 | 8 KB |
| `go build ./...` | 178 MB |
| 反复 `go test ./internal/execution/pi/` ×3 | 179 MB（不增长） |
| `go test` storage+api+service | 195 MB |
| `go test -race ./internal/execution/pi/` | 272 MB（+77 MB） |

`-race` 变体是最主要的一次性增量；`go.mod`/`go.sum` 未变时重复构建不再增长。因此治理方式是**定期清 `-cache`、保留模块缓存**（模块是内容寻址的，重新下载需要网络）。

`scripts/clean-build-cache.sh` 提供报告与回收两种模式，`npm run clean:cache` 执行回收，`npm run clean:cache:docker` 额外清理 docker builder 缓存与悬空镜像（不碰 volumes 与命名镜像）。

## 三、本地已验证 / 未验证

- 已验证：静态二进制 14 MB 可运行；`go build ./...` 50s；清缓存后测试仍全部通过；`docker build --check` 无警告；Pi 在无本地 `node_modules` 时能加载扩展。
- 未验证：完整 `docker build`（网络不可达）、镜像实际体积、`compose.yaml` 起容器后的运行行为。
- 未处理：`node_modules` 189 MB 中大部分是前端构建依赖（`@babel`、`esbuild` 等），只在开发/构建时需要，不进镜像；本地清理用 `npm ci` 重建即可，未加入自动清理以免误删。
