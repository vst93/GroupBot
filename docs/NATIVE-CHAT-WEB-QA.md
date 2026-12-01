# 原生私聊 Web 工程与视觉检查

日期：2026-12-01。设计锚：[DESIGN.md](../DESIGN.md)。实施：[ADR 0019](adr/0019-native-chat-web-and-display-recovery.md)。命令、版本、重复次数、失败与日志摘要：[v3-p0-native-web.json](evidence/v3-p0-native-web.json)。

## 范围及证据等级

保留现有浅色聊天工作台、深色导航、蓝色主操作、中文系统字体与 Lucide；只补原生能力，不重设计整个产品。Go API/SQLite、完整 Pi 1.7.0、生成 Profile、本机合成 Provider 和 Chromium 148.0.7778.178。没有个人凭证、远程模型或 K3 调用。

本页截图是**合成测试会话**，不是模型质量样本；可见的 `fixture reply`/marker 仅用于检查消息次数、输出位置与恢复。截图由执行助手逐图检查（agent visual review），**不是人类用户验收**。浏览器报告的 `visualHumanReview=false` 保留，不用 DOM 几何代替图像审阅。

## 工作流检查

| 操作 / 预期 | 实际 / 证据 |
|---|---|
| Profile 空态 → 登记 → 显式可信本地确认 | Web 表单保存现有引用；无模型/凭证字段。单元测保存失败保留输入并聚焦错误 |
| 原生 Agent → 私聊 | 默认 pi-native，选择 Profile、不发送 model_id；原生成员不列入旧组创建选项 |
| 键盘 | Tab/Shift+Tab 留在模态，Esc 关闭并返还触发器；遮盖区域 inert；Enter 发送，路径表单可键盘操作 |
| 正在流式时刷新 | 展示快照恢复前段文本、运行和停止入口，随后从快照 cursor 接续，无平台历史回灌 |
| 服务空闲重启 | 相同 native ID/file 接收下一输入；不是新建 Session 假恢复 |
| 离线/重连 | 离线禁用发送，后台实际完成；online 主动同步，SSE 补显示。持久消息/页面均为 3 条回复，重连 marker 只有一次 |
| 移动停止 | 等待实际 Provider 入场后取消；未发布取消运行的 assistant。API 证实不再 busy/quarantined 后刷新 UI，显示最终资源状态 |
| 缺失文件 | degraded、错误原因、禁用发送，刷新后保持；没有 replacement file/重放 |
| 换 Profile | 未确认按钮禁用；确认后 binding generation=2、旧引用 retired、新输入建立不同 native ID。不是恢复旧历史 |
| loading/503 状态失败 | 首次加载和状态失败时禁用发送；显式刷新恢复，无额外模型工作；失败标题为“状态待确认”，不继续宣称 ready |
| 全局 quarantine | 单元/存储负例验证其他 new 会话也禁用，底层 claim 门禁保持；不可通过换绑/归档解除 |
| 不确定发送 | 网络/5xx 保留原 key 和原内容；改内容被拒绝，同内容重试复用 key；页面不会自动重发 |

原生产品 **14 个叶用例 × 3 race 重复通过**（含浏览器与实际文件备份）；最后状态标题/详情键盘改动后浏览器额外 **3/3** 通过。Web 单元 **17/17**。旧 UI 11 项主流程 + 5 项 Goal 控制回归通过，只作旧基础回归，非新版组织能力验收。

## 两轮图像检查与修正

1. 首轮：保留工作台布局，但发现离线后消息错误条可能残留；窄屏不应依赖右栏；模态后旧按钮可被测试/键盘命中；直接等待 ready 可能读到提交前旧状态。修复 online 主动刷新、请求代次、主区域 Session、inert/焦点和基于持久完成的测试等待。
2. 后轮：桌面 1440×1000、移动 390×844。核对原生状态/错误可读、表单 label/提示/44px 输入与保存动作、长路径换行、输出和输入框不相互覆盖；文档无横向溢出。状态错误标题改为“状态待确认”，避免 ready 与禁发冲突；取消截图等待实际最终 UI，而非把瞬间 quarantine 当最终结果。
3. 详情区域有最大高度和独立滚动，防止长 native ID/ref 挤走输入框；可聚焦后键盘滚动。另检查移动详情滚到底可看到完整引用。表单在移动端纵向滚动到保存动作，未声称所有字段必须同时在首屏。
4. 没有新增装饰动效、第二套 UI 框架或媒体资产。移除导航/选中项装饰性左色条，保留整块选中底色；现有 reduced-motion 继续有效。

## 已审阅截图

- [桌面流式执行](evidence/v3-native-web/desktop-native-stream.png)
- [桌面不可恢复引用](evidence/v3-native-web/desktop-native-degraded.png)
- [桌面状态读取错误](evidence/v3-native-web/desktop-native-state-error.png)
- [移动私聊](evidence/v3-native-web/mobile-native-chat.png)
- [移动取消后的状态](evidence/v3-native-web/mobile-native-stopped.png)
- [移动 Profile 表单保存动作](evidence/v3-native-web/mobile-profile-actions.png)

其他 loading/空态/表单/详情截图在 `.tmp/v3-p0-chat/web/`，证据 JSON 保留哈希。入库截图均已检查为合成内容，无 token/原生 transcript/个人配置内容。

## 保留失败和未验证边界

- 早期点击停止（还未观察到 Provider）曾得到 `native_resource_unknown`，全局暂停使另一会话 queued 无法运行。这是有效安全拒绝，不靠改 DB、减弱检查或换会话绕过；最终浏览器主路径测的是已进入 Provider 的取消，不声称消灭所有 early-cancel unknown。
- 初版 sleep/旧 ready 标签造成预期 3 条回复却只有 2 条；改为等待实际持久完成。新 DOM 断言曾选到含作者/时间的父节点，三次超时；改为精确消息内容选择器。之后一次整套命令在 240s 外层期限中断，保留为未完成；暴露的真实残留错误条另行修复后，整套在 600s 外层限额内完成。不是扩大产品 deadline 或降低断言。
- 单元测试一次因重复提示区域的单元素选择失败，改为检查多个匹配区域后通过。旧 smoke 报告计数错误及修复见 ADR 0019。
- 仅 Chromium/Linux 与以上视口，未测真机软键盘、Safari/Firefox、屏幕阅读器或全站 WCAG 合规。旧工作台的细小辅助文字未在此切片全面重排；原生新增正文/表单提示为 14px/1.6。
- 当前未提供跨页面持久待发草稿恢复、Profile 修订表单、自动资源 reconciliation、原生群聊或组织工具。当前手动受限可用不代表隔离/自治资格、真实模型质量、费用/A/B 或 72h/24h 验收。
