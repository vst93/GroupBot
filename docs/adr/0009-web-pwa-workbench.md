> **v2 历史 ADR**：保留实现来源与当时限制，不作为 v3 开发依据。SDK/Context Assembler/Codex ephemeral 等冲突设计由 [ADR 0014](0014-v3-native-ownership-and-parallel-probe.md) 取代；可复用业务部分须按 `plan-v3/` 重新验收。

# ADR 0009：同源聊天工作台与离线应用壳

- 状态：已采纳
- 日期：2026-11-30

## 背景

P0 Web 需要完成会话聊天、持久事件恢复、所有者管理及设备安装入口，且不能把 bearer 凭证放进 URL 或 CDN。产品主导航必须保持聊天优先，移动端不得缩成不可用的桌面三栏。

## 决策

- 使用 React 19、TypeScript、Vite 7 和 lucide-react 构建单一 Web/PWA；Go `embed` 将产物编入同一服务二进制。开发时 Vite 仅代理到本地 Go API。
- 按已确认的 A「安静工作台」实现桌面三栏、移动会话列表/聊天两层导航；聊天作为唯一主焦点，Task/Memory/Agent/Group/设置以工作区面板打开。界面基础沿用 Linear 的 6px 功能圆角、8px 间距、克制状态色，以及 Intercom 的 4px 紧凑控件和无装饰阴影分区；中文界面优先易读、不使用斜体。
- 浏览器以 Authorization bearer header 访问 API。SSE 使用 fetch 流解析，以持久事件游标补发、Last-Event-ID 恢复和有界退避重连；`after=latest` 在建立订阅前取得服务端事件 checkpoint，防止历史读取与 SSE 建立之间的已提交消息空隙。消息历史按最近 seq 分页，旧消息向前加载。
- service worker 仅缓存应用壳和同源静态文件；明确绕过 API、health 与 service worker 自身，不缓存 bearer、消息、私有数据或写入结果。离线可加载应用壳，但不承诺离线私有数据/写入。
- 模型凭证和 provider 配置不通过 UI 接受或返回；界面只显示非敏感模型元数据与 configured 状态。管理 API 继续由 Go 端授权、事务和校验。
- Compose 示例以非 root、只读根文件系统运行，数据写在持久 volume；systemd 示例使用严格文件系统保护。操作者必须明确授权需写入的 workspace，不宣称这些默认设置形成 OS 级模型沙箱。

## 结果与限制

- 同源部署避免额外 CORS/凭证传递边界；静态页面有 CSP、Referrer-Policy 和缓存控制。
- 工作区局部实现包括 Owner 登录、聊天/停止、可信 Agent ID 提及选择、创建 Agent/小组/私聊、Task、五作用域 Memory、状态/模型、导出与安装提示。
- localStorage 中的 owner token 仅能由同源前端代码访问，依赖 CSP 且不加载第三方脚本；若发生 XSS，浏览器 token 可能被读取。未来应评估更强的 HttpOnly cookie/session 形态，但需单独设计 CSRF 与反向代理语义。
- PWA 是应用壳缓存，不支持离线聊天、离线写入或后台推送。
- Chromium/Mock 的浏览器验收只验证交互与协议；不验证真实模型质量、工具选择、费用、凭证连通性或远程安装体验。
- Web 页面不写入 Provider 凭证、模型 Worker 路径和运行时安全配置；应通过宿主配置管理。
