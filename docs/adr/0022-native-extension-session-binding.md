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
4. 此检查本身不授予 extension 到 GroupBot API 的工具权限。后续 ADR 0023 单独引入有限的 Group Run-scoped 只读协作能力；Session 一致性检查不是 API 凭证，也不扩大其操作范围。

## 验证

真实 Pi CLI + synthetic Provider 产品集成通过；另用伪造错误 session ID 的 Extension fixture 验证在 submit/provider-call 前拒绝，三次 race 重复。无真实模型、个人凭证或用户数据。协作凭证及操作审计的追加工程证据见 [ADR 0023](0023-native-group-scoped-collaboration-tools.md)。
