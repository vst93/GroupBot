# 开发状态

更新时间：2026-11-30。当前阶段：**阶段 0，进行中**。当前切片：受额度限制的真实模型验证入口；等待实际模型配置。尚无产品服务或 Web 界面，阶段 0 及整个项目均未完成。

## 本切片已实现

- 项目本地 Git 仓库、Go/npm 依赖锁定、独立技术探测及检查入口。
- Pi SDK 1.7.0：28 项确定性离线/本地 HTTP 测试，覆盖流式、自定义工具、Session 保存恢复、取消、不同 Session 并发、资源发现/显式扩展加载、原生工具输出治理、注入/压缩、JSONL 撕裂尾行和两个真正 SIGKILL 故障窗口。
- 十类基准 fixture 与可运行上下文微基准：100/1000 条历史、三种配置各重复三次；记录信息可用性、请求数、上下文字节与耗时，真实 Token/费用保持未知。
- Go↔Node：3 项协议故障实验，覆盖双向回调、版本拒绝、stderr 分离、超时取消、崩溃/重启与超大帧拒绝。
- SQLite：3 项实验，覆盖 WAL/中文 FTS5、事务迁移回滚及重开、16 并发更新与唯一认领。
- Codex 0.172.0：实际 App Server 握手、未知线程中断拒绝、experimental schema 能力清单；没有发起模型请求。
- 真实模型入口 `npm run probe:pi`、`.env.example` 和 docs/REAL-MODEL-TESTING.md：显式凭证/请求额度、输出参数校验、网络请求计数、单请求/总超时、禁用重试、流事件脱敏、原始 usage 与 SDK 归一化记录分离。尚未使用远程真实模型。
- ADR、验收映射、检查原始证据及 Pi 许可证副本。

## 验证

入口：`node scripts/verify-phase0.mjs`。

证据：`docs/evidence/phase-0-offline.json`。本次 28 项 SDK/本地 HTTP 测试和 6 项 Go 测试通过，完整入口 23 项检查全部通过；Prettier/gofmt、Go race/vet、全部 JavaScript 语法检查、Codex 探测及 npm audit 通过。上下文微基准报告为 `docs/evidence/phase-0-context.json`，只保留窗口的质量失败对照按预期失败，其余配置通过信息可用性 oracle。正式结果以证据文件中的命令、退出状态、环境与输出为准。

已解决的验证问题：旧 Pi npm 包弃用，改用维护方现行包；Go 默认代理网络超时，调用级使用 goproxy.cn 获取后锁定；SDK 测试首次缺少直接 typebox 依赖，已显式声明并复测通过。本轮扩展绑定按实际签名使用 `bindExtensions({})`；撕裂尾行实验确认 SDK 会补换行而非丢失后续追加，已按观察结果修正测试预期。真实流包装最初未等待 SDK 返回的异步流，已修正并通过完整 HTTP 路径复测。当前离线检查无失败项。

## 待完成与外部条件

1. 阶段 0 离线切片已覆盖显式 Extension、原生 read 输出控制、Worker SIGKILL 恢复、注入/文件尾行边界及 fixture。真实模型验证入口已完成并通过本地 HTTP 测试，下一步执行有额度约束的真实 Provider 验证；产品级确认协议、权限、调度和其余场景仍须在后续阶段实现。
2. 真实模型基线尚未执行。连续三轮推进均未获得 GroupBot 测试 Provider/模型、凭证和请求额度；本轮再次确认专用环境变量未配置、`.env`/`.env.local` 不存在，`node scripts/probe-pi.mjs --check` 明确以退出码 2 拒绝运行。请按 docs/REAL-MODEL-TESTING.md 配置四个必填变量；不把当前助手的访问权限等同于产品测试授权。
3. 用户已授权通过 gh 在本人账号创建公开仓库：已创建 https://github.com/vst93/GroupBot ，配置 `origin`，首次推送 `main` 成功并设置跟踪 `origin/main`。项目许可证已按用户最新决定从 MIT 改为 Apache-2.0，见根目录 `LICENSE`；README 与 npm 项目元数据同步更新。仓库发布不代表阶段 0 或产品验收完成。后续切片继续按检查通过 → commit → push 至 origin/main 的流程交付；提交与推送状态以 Git 记录为准。
4. P0–P4 等待阶段 0 验证，逐个纵向切片推进；UI 阶段需形成成熟现代化的 Web 视觉系统与响应式交互。原生客户端不在范围内。
5. 72 小时负载、24 小时空闲组及所有产品 A/E 验收尚未执行，不使用本切片测试替代。

## 下一切片

等待用户配置 GROUPBOT_TEST_PROVIDER、GROUPBOT_TEST_MODEL、GROUPBOT_TEST_API_KEY 和 GROUPBOT_TEST_MAX_REQUESTS；随后执行真实 Pi 基础验证，核对实际接口/usage/缓存表现，再补齐 Provider 专项基线与阶段 0 出口。远端条件已解决；模型条件缺失期间保持阶段 0 未完成，不进入依赖该出口的 P0 产品开发。
