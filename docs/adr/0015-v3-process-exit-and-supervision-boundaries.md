# ADR 0015：协议退出、取消域与真实进程终止分开核对

日期：2026-12-01。状态：**Phase 0 实验证实边界；生产监督/资源准入未实现。** 前置：[ADR 0014](0014-v3-native-ownership-and-parallel-probe.md)。

## 背景与实测

Pi 1.7.0 原生 shell 可脱离父进程组。systemd user service 能清理 cgroup，但 `systemd-run --pipe --wait` 是连接/waiter，不是原生 MainPID；连接退出不代表工作停止。后代继承 stdout/stderr 还会掩盖直接子进程退出。Agent `abort` 与直接 RPC `bash` 分属不同取消域。

证据见 [V3-PHASE0](../V3-PHASE0.md) 与 `docs/evidence/v3-phase0-local.json`：

- Go 独立 reaper + stdout 有界排空和 stderr WaitDelay，进程退出不再无限等后代管道；不能确认投递则 unknown。
- 冻结 fixture Pi、杀 waiter，RPC 先退出但 cgroup 仍在；systemd 260.2 的独立 6s RuntimeMaxSec + 1s TimeoutStopSec 真正产生 `Result=timeout`，清理二次 setsid/忽略 TERM 的 shell。
- 显式停止临时 unit 可清理；不存在的测试 bus 导致 Open 拒绝，不裸启动回退。
- clear_queue → abort 返回后，直接 RPC bash 仍执行；abort_bash + 原命令 cancelled 结果 + 实际进程核对才确认该实验 shell 停止。

## 决策

1. 分开表达协议连接、Agent settled、RPC bash、原生 MainPID、cgroup/后代与业务资源状态。任何单一 ACK、父进程退出、租约超时或 unit not-found 都不能独立作为资源可重新分配的证明。
2. `probes/pirpc.Client.Cancel` 保持明确的 Agent/摘要取消语义；直接 RPC bash 使用其原生独立取消命令。不伪造“统一 abort 等于杀掉所有工作”。未来服务暂停还须先停止新调度，再按活动能力取消并核对实际执行范围。
3. stdout 排空设 100ms，os/exec stderr WaitDelay 100ms；预算耗尽时允许诊断尾部不完整，但未结算操作保持 unknown，不自动重放。harness 的 Close/Kill 是 best-effort，不是资源释放 API。
4. systemd 目前仅为 test-only wrapper；可用则实验，指定监督不可用则拒绝，不自动降级。仅创建/停止本次临时 unit，不改全局配置，不停止用户 manager，不加载真实模型做监督故障实验。
5. 生产设计必须持久关联 unit/InvocationID/执行代次/资源、对不可观测状态保持隔离并拒绝重分配，另有可执行 OS 文件/网络/凭证边界。systemd cgroup 清理不等于沙箱，Personal Profile 仍可信本地环境；当前不得获得 Autonomous 资格。

## 未解决

systemd manager 本身退出/恢复、服务重启后的所有权恢复、执行代次与引用复用、恶意逃逸、真实文件/网络隔离、外部副作用核对、生产资源锁和拒绝逻辑均未验收。真实 Profile 登录/模型调用及成本 A/B 仍需授权与额度；后续 [ADR 0016](0016-v3-bounded-phase0-and-product-first.md) 已授权将真实验收后置、允许无凭证产品开发；该时序调整不代表局部监督实验已满足生产/自治资格。
