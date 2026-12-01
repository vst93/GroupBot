# ADR 0022：原生 Extension 身份绑定到执行 Session

- 状态：accepted for local trusted development
- 日期：2026-12-01
- 关联：ADR 0018、0020、0021；plan-v3/NATIVE_INTEGRATION.md、SECURITY.md

## 背景

原生执行端会拒绝未加载产品 Extension，但此前状态探针只验证协议版本、RPC mode 与工具关闭标志，未检查 Extension 报告的 Session 身份是否就是本次持久 Session/ref。仅检查命令名/文件路径不足以防止串用错误 Session 的状态响应。

## 决策

1. 先从 RPC `get_state` 读取当前 Session ID 与闲置状态，再调用来源路径精确匹配的 `groupbot-native-status` Extension command。
2. Extension 返回的 `sessionId` 必须等于 RPC 当前 Session ID；`sessionFile` 必须等于本次 `ChatSpec.SessionFile`。协议版本、RPC mode、明确拒绝模型工具标志仍必须匹配。任一不符均在 durable submitted barrier 前拒绝执行，无 prompt write、无 Provider 请求。
3. 该绑定是受信任本机 Extension 的一致性/错误配置检查，不是加密身份凭据，不防同一可信账户中恶意/被篡改 Extension、宿主逃逸或 PI profile 被接管。Personal Profile 中的其他扩展仍可能执行其 OS 权限。
4. 此检查不授予 extension 到 GroupBot API 的工具权限。目前仍没有 group scoped collab tool；未绑定/未授权请求不得访问组织业务 API。真正的服务端短期凭证、操作级授权、审计/idempotency 仍是 delivery 后续事项。

## 验证

真实 Pi CLI + synthetic Provider 产品集成通过；另用伪造错误 session ID 的 Extension fixture 验证在 submit/provider-call 前拒绝，三次 race 重复。无真实模型、个人凭证或用户数据。
