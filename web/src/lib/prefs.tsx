import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useState,
} from "react";
import type { ReactNode } from "react";

// Preferences live in localStorage and are applied to <html> so CSS can react
// without a wrapper class and the browser picks up the language for its own UI
// (spellcheck, font fallback). Both are read before first paint by applyPrefs in
// main.tsx, so a dark-theme user does not see a white flash.
export type Locale = "zh" | "en";
export type Theme = "light" | "dark";

const LOCALE_KEY = "groupbot.locale";
const THEME_KEY = "groupbot.theme";

export function storedLocale(): Locale {
  try {
    return localStorage.getItem(LOCALE_KEY) === "en" ? "en" : "zh";
  } catch {
    return "zh";
  }
}

export function storedTheme(): Theme {
  try {
    return localStorage.getItem(THEME_KEY) === "dark" ? "dark" : "light";
  } catch {
    return "light";
  }
}

export function applyPrefs(locale: Locale, theme: Theme) {
  document.documentElement.dataset.theme = theme;
  document.documentElement.lang = locale === "zh" ? "zh-CN" : "en";
  // The color scheme hint tells the browser how to render form controls and
  // scrollbars, which are not styled by our CSS.
  document.documentElement.style.colorScheme = theme;
}

type Preferences = {
  locale: Locale;
  theme: Theme;
  setLocale: (next: Locale) => void;
  setTheme: (next: Theme) => void;
  // t resolves a dictionary key. A missing key returns the key itself so a gap
  // is visible in the UI instead of silently rendering an empty string.
  t: (key: string, params?: Record<string, string | number>) => string;
};

const PreferencesContext = createContext<Preferences | null>(null);

export function PreferencesProvider({ children }: { children: ReactNode }) {
  const [locale, setLocaleState] = useState<Locale>(() => storedLocale());
  const [theme, setThemeState] = useState<Theme>(() => storedTheme());

  useEffect(() => {
    applyPrefs(locale, theme);
  }, [locale, theme]);

  const setLocale = useCallback((next: Locale) => {
    setLocaleState(next);
    try {
      localStorage.setItem(LOCALE_KEY, next);
    } catch {
      // A blocked storage must not break the switch for this session.
    }
  }, []);

  const setTheme = useCallback((next: Theme) => {
    setThemeState(next);
    try {
      localStorage.setItem(THEME_KEY, next);
    } catch {
      // Same as above: the in-memory value still applies.
    }
  }, []);

  const value = useMemo<Preferences>(
    () => ({
      locale,
      theme,
      setLocale,
      setTheme,
      t: (key, params) => translate(locale, key, params),
    }),
    [locale, theme, setLocale, setTheme],
  );
  return (
    <PreferencesContext.Provider value={value}>
      {children}
    </PreferencesContext.Provider>
  );
}

export function usePreferences(): Preferences {
  const value = useContext(PreferencesContext);
  if (!value) throw new Error("usePreferences requires PreferencesProvider");
  return value;
}

// Messages are keyed by a dotted path. Only shell-level copy is translated so
// far; the docs record which surfaces are still Chinese-only rather than
// pretending the whole app is localised.
const messages: Record<Locale, Record<string, string>> = {
  zh: {
    "nav.chats": "消息",
    "nav.agents": "Agent",
    "nav.groups": "小组",
    "nav.schedules": "定时任务",
    "nav.inbox": "人工收件箱",
    "nav.memories": "记忆",
    "nav.usage": "用量",
    "nav.settings": "设置",
    "nav.shortcutChats": "⌘ 1",
    "shell.messages": "消息",
    "shell.search": "搜索会话与消息",
    "shell.newChat": "新建会话",
    "shell.settings": "设置",
    "composer.placeholder": "发送给 {name}…",
    "composer.placeholderMentions": "发送给 {name}…  输入 @ 选择成员",
    "composer.send": "发送消息",
    "composer.compose": "撰写消息",
    "composer.hintSend": "发送",
    "composer.hintNewline": "换行",
    "composer.attach": "附件",
    "composer.quote": "引用",
    "composer.quoteOther": "引用其他会话",
    "composer.cancelQuote": "取消引用",
    "composer.removeRef": "移除引用片段",
    "composer.replyToAgent": "回复 Agent",
    "composer.replyToSelf": "回复自己",
    "composer.otherConversation": "其他会话",
    "unread.count": "{count} 条未读",
    "shell.workspace": "我的工作区",
    "shell.workspaceSub": "本地自托管",
    "shell.owner": "所有者",
    "shell.ownerSub": "单用户工作区",
    "shell.avatarYou": "我",
    "shell.navLabel": "工作区",
    "shell.primaryNav": "主导航",
    "shell.openNav": "打开主导航",
    "state.connected": "已连接",
    "state.connecting": "正在连接",
    "state.reconnecting": "正在重连",
    "shell.context": "会话上下文",
    "shell.contextTitle": "会话详情",
    "shell.contextTabs": "会话详情分类",
    "shell.closeDetails": "关闭详情",
    "shell.tabOverview": "概览",
    "shell.tabRuns": "运行",
    "shell.tabNative": "原生",
    "shell.tabWorkspace": "工作区",
    "shell.emptyTitle": "从一个问题开始。",
    "shell.emptyBody": "向 {name} 描述目标、分享上下文，或提出一个具体问题。",
    "shell.disclaimer":
      "Agent 的输出可能不准确。运行与工具权限由 GroupBot 服务端控制。",
    "shell.currentConversation": "当前会话",
    "shell.groupConversation": "小组会话",
    "shell.privateConversation": "Agent 私聊",
    "shell.runtime": "运行时",
    "shell.model": "模型",
    "shell.notConfigured": "未配置",
    "shell.inheritsProfile": "继承原生 Profile",
    "shell.sectionChats": "会话",
    "shell.emptyAllTitle":
      "创建一个 Agent 私聊，或进入小组讨论，让想法和行动并行发生。",
    "shell.sidebarTitle": "消息",
    "shell.newConversation": "新建会话",
    "shell.searchConversations": "搜索会话与消息",
    "shell.searchPlaceholder": "搜索会话…",
    "shell.messageContent": "消息内容",
    "shell.sectionDirect": "私聊",
    "shell.newConversationIn": "在 {name} 新建会话",
    "shell.searching": "搜索中…",
    "shell.searchEmpty": "没有匹配的消息正文。",
    "login.title": "让协作保持清晰。",
    "login.copy": "登录 {host} 的工作区。",
    "login.tokenLabel": "Owner token",
    "login.tokenPlaceholder": "粘贴 owner.token 中的凭证…",
    "login.verifying": "正在验证…",
    "login.submit": "进入工作区",
    "login.security": "凭证仅保存在此浏览器的本地存储中。",
    "login.footer": "你的数据由当前服务托管",
    "login.openLocal": "打开本机服务 · 127.0.0.1:8080",
    "login.serviceLabel": "其他服务地址",
    "login.serviceInvalid":
      "请输入服务首页地址。远端服务使用 HTTPS，本机服务也可使用 HTTP。",
    "login.serviceSame": "已经连接到这个服务。",
    "login.serviceOpen": "打开服务",
    "login.switchService": "切换服务",
    "login.currentService": "当前服务",
    "login.serviceHint": "首次连接时，请使用目标服务的 Owner token 登录。",
    "login.invalidCredential": "登录凭证已失效，请重新输入 owner token。",
    "shell.closeNav": "关闭导航",
    "shell.conversationList": "会话列表",
    "shell.searchConversationsLabel": "搜索会话",
    "shell.backToList": "返回会话列表",
    "shell.backToChats": "返回会话",
    "shell.hideContext": "隐藏上下文",
    "shell.showContext": "显示上下文",
    "shell.archiveConversation": "归档当前会话",
    "shell.moreConversationOptions": "更多会话选项",
    "shell.messageLog": "{name}消息",
    "shell.refPickerTitle": "引用其他会话的片段",
    "shell.startWriting": "开始撰写",
    "shell.createAgent": "创建 Agent",
    "shell.createGroup": "创建小组",
    "ref.title": "引用其他会话",
    "ref.searchPlaceholder": "搜索你其他会话里的消息…",
    "ref.searchLabel": "搜索引用片段",
    "ref.hintShort": "输入至少 2 个字符",
    "ref.hintNone": "没有匹配的消息",
    "ref.otherConversation": "其他会话",
    "ref.untitled": "未命名会话",
    "unread.aria": "{count} 条未读",
    "modal.conversationTitle": "会话标题",
    "modal.chooseAgent": "选择 Agent",
    "modal.createFirst": "先创建 Agent",
    "modal.namePlaceholder": "为这次讨论起个名字…",
    "modal.conversationType": "会话类型",
    "modal.privateChat": "Agent 私聊",
    "modal.groupDiscussion": "小组讨论",
    "modal.chooseGroup": "选择小组",
    "modal.cancel": "取消",
    "modal.close": "关闭弹窗",
    "modal.create": "创建",
    "modal.noAgents": "还没有 Agent。",
    "modal.creating": "创建中…",
    "shell.threadStart": "会话开始",
    "shell.copyMessage": "复制这条消息",
    "shell.copy": "复制",
    "shell.copied": "已复制",
    "shell.copyCode": "复制代码",
    "context.runState": "运行状态",
    "context.noRuns": "当前没有运行任务",
    "context.workspace": "工作区",
    "context.viewServiceState": "查看服务状态",
    "context.workspaceNative":
      "GroupBot 保存组织数据；Pi 管理模型历史和配置。所选原生 Profile 也可能加载工作目录指引和扩展资源。",
    "context.workspaceLocal":
      "数据保存在你的本地 GroupBot 服务中。此切片不会向模型发送会话外内容。",
    "shell.noMatchingConversations": "没有匹配的会话",
    "shell.tryOtherKeywords": "试试其他关键词，或清空搜索。",
    "shell.clearSearch": "清空搜索",
    "shell.startFromConversation": "从一次对话开始",
    "shell.startCollaborating": "创建 Agent 或小组，开始协作。",
    "chat.privateFallback": "私聊",
    "chat.selectConversation": "选择一个会话，开始交流",
    "chat.loadingThread": "正在载入会话…",
    "chat.loadingHint": "安全地同步最近消息",
    "chat.contextPlaceholder": "选择会话后查看运行与成员信息。",
    "chat.you": "你",
    "chat.me": "我",
    "chat.queued": "排队中",
    "chat.cancelling": "正在停止",
    "chat.interrupted": "运行中断",
    "chat.failed": "运行失败",
    "chat.cancelled": "已取消",
    "chat.running": "正在执行",
    "chat.stopRun": "停止当前运行",
    "chat.stop": "停止",
    "chat.retryRun": "重试这次运行",
    "chat.interruptedNative":
      "投递或资源状态未知。请先核对，不要盲目重新发送。",
    "chat.interruptedLegacy": "本次运行没有完成。你可以检查消息后重新发送。",
    "chat.preparingWorkspace": "正在准备工作区…",
    "chat.connectionTrouble": "连接遇到一点问题。",
    "chat.startClear": "从清晰的对话开始。",
    "chat.syncingWorkspace": "正在同步 Agent、小组与最近会话。",
    "status.queued": "排队中",
    "status.running": "运行中",
    "status.cancelling": "正在停止",
    "status.interrupted": "已中断",
    "status.completed": "已完成",
    "status.failed": "失败",
    "status.cancelled": "已取消",
    "status.runningActive": "正在运行",
    "chat.stopRunning": "停止运行",
    "offline.mode": "离线模式",
    "offline.paused": "已暂停发送",
    "offline.learn": "了解",
    "offline.notice": "离线状态下的消息不会自动发送，联网后可手动重试。",
    "offline.sendRefused": "当前离线。消息未发送，请联网后重试。",
    "offline.recovered": "网络已恢复",
    "offline.replaying": "网络已恢复，正在补发会话事件…",
    "notice.archived": "{kind}已归档。历史记录仍保留。",
    "notice.archiveFailed": "归档{kind}失败",
    "notice.toolRefused":
      "Agent 想调用工具「{tool}」，但当前策略拒绝了它。回复仍然有效；如需工具执行，请在 Agent 或小组配置中显式开启。",
    "notice.toolUnknown": "未知",
    "notice.sendUnconfirmed":
      "发送结果尚未确认。请保留原内容重试，系统会复用同一请求 ID 核对投递。",
    "notice.close": "关闭提示",
    "usage.title": "用量与费用",
    "usage.intro":
      "只统计你自己的 Run。供应商未报告的用量标记为「未知」，不会按零计入。",
    "usage.unknown": "未知",
    "usage.range": "时间范围",
    "usage.refresh": "刷新用量",
    "usage.loadFailed": "无法载入用量",
    "usage.loading": "正在汇总用量…",
    "usage.empty": "暂无用量数据。",
    "usage.runs": "运行次数",
    "usage.inputTokens": "输入 tokens",
    "usage.outputTokens": "输出 tokens",
    "usage.knownCost": "已知费用",
    "usage.unknownRuns": "未知费用运行",
    "usage.byAgent": "按 Agent",
    "usage.byModel": "按模型",
    "usage.byDay": "按天",
    "usage.since": "自 {date} 起",
    "usage.nativeNote":
      "原生 Pi Run 的 token 与费用常由 Profile 侧决定，GroupBot 只能记录供应商回报的值。缺失即「未知」，不能当作零成本用于预算判断。",
    "usage.noRecords": "这一范围内没有记录。",
    "usage.colObject": "对象",
    "usage.colRuns": "运行",
    "usage.colInput": "输入",
    "usage.colOutput": "输出",
    "usage.colCost": "费用",
    "usage.colUnknown": "未知",
    "usage.days": "{days} 天",
    "section.agents": "Agent",
    "section.groups": "小组",
    "section.schedules": "定时任务",
    "section.inbox": "人工收件箱",
    "section.memories": "记忆",
    "section.usage": "用量",
    "section.settings": "设置",
    "settings.serviceStatus": "服务状态",
    "settings.serviceSub": "连接与运行能力",
    "settings.apiService": "API 服务",
    "settings.connected": "已连接",
    "settings.eventTransport": "事件传输",
    "settings.sse": "SSE · 自动补发",
    "settings.currentAgents": "当前 Agent",
    "settings.groups": "协作小组",
    "settings.refresh": "刷新状态",
    "settings.nativeAbility": "原生执行能力",
    "settings.modelsRuntime": "模型与 Runtime",
    "settings.piManages": "模型与登录由 Pi 自己管理",
    "settings.hostManages": "凭证由宿主环境管理",
    "settings.nativeReady":
      "原生执行端已接通。请在 Profile 登记时验证 CLI 入口。",
    "settings.nativeNotReady":
      "执行端未接通，请配置 native_extension 后重启服务。",
    "settings.configured": "已配置",
    "settings.missingCredential": "缺少凭证",
    "settings.noRemoteModel": "尚未配置远程模型。可以先使用本地 Mock runtime。",
    "settings.installApp": "安装应用",
    "settings.installHint": "将 GroupBot 添加到主屏幕或桌面",
    "settings.installTitle": "安装 GroupBot",
    "settings.installMenu": "浏览器菜单 → 安装应用 / 添加到主屏幕",
    "settings.ownerAccess": "所有者访问",
    "settings.singleOwner": "单一所有者模式",
    "settings.currentWorkspace": "当前工作区",
    "settings.signOut": "退出并清除凭证",
    "settings.nativeBoundary":
      "当前仅可信本地手动聊天；原生进程串行，群聊可查询成员/任务，并维护 Owner 指定的任务与成果；文件工具未开放，费用未知，不提供自治资格。",
    "settings.installNote":
      "安装后可从设备应用列表快速打开此工作区。网络与消息仍由当前 GroupBot 服务提供。",
    "mcp.title": "MCP 服务",
    "mcp.subtitle": "登记后由 Agent 的 Pi 会话加载；凭证只写 ${ENV} 引用",
    "mcp.refresh": "刷新 MCP 服务",
    "mcp.loadFailed": "无法载入 MCP 服务",
    "mcp.actionFailed": "操作失败",
    "mcp.loading": "正在读取 MCP 服务…",
    "mcp.empty":
      "还没有登记服务。也可以继续使用 Profile 自身 mcp.json 里的服务。",
    "mcp.enabled": "已启用",
    "mcp.disabled": "已停用",
    "mcp.delete": "删除 {name}",
    "mcp.deleteConfirm": "删除 MCP 服务 {name}？",
    "mcp.nameLabel": "名称（字母、数字、下划线、连字符）",
    "mcp.transportLabel": "传输",
    "mcp.transportHttp": "HTTP（远程）",
    "mcp.transportStdio": "stdio（本机可执行文件）",
    "mcp.targetUrl": "服务 URL",
    "mcp.targetBinary": "可执行文件绝对路径",
    "mcp.argsLabel": "参数（每行一个）",
    "mcp.authLabel": "Authorization 头（可选）",
    "mcp.authHint":
      "只能填 ${ENV} 引用；直接写 token 会被服务端拒绝，避免凭证进入数据库备份。",
    "mcp.descriptionLabel": "描述（可选）",
    "mcp.cancel": "取消",
    "mcp.save": "保存",
    "mcp.create": "登记 MCP 服务",
    "token.title": "访问令牌",
    "token.subtitle":
      "供本机脚本或其他 Agent 调用；密钥只显示一次，之后只存哈希",
    "token.refresh": "刷新访问令牌",
    "token.loadFailed": "无法载入访问令牌",
    "token.actionFailed": "操作失败",
    "token.secretOnce": "这是唯一一次显示。关闭后无法再次查看：",
    "token.secretSaved": "我已保存，关闭",
    "token.loading": "正在读取令牌…",
    "token.empty": "还没有访问令牌。",
    "token.revoked": "已撤销",
    "token.active": "有效",
    "token.conversationOnly": "仅限会话 {id}",
    "token.expires": "到期 {date}",
    "token.revokeConfirm": "撤销令牌 {name}？调用方会立即失效。",
    "token.revoke": "撤销",
    "token.nameLabel": "名称",
    "token.scopesLabel": "权限",
    "token.daysLabel": "有效天数（0 表示不过期）",
    "token.cancel": "取消",
    "token.createSubmit": "创建",
    "token.create": "创建访问令牌",
    "token.scope.read": "读取会话与消息",
    "token.scope.send": "发送消息并触发运行",
    "token.scope.manage": "管理 Agent、小组、目标与记忆",
    "token.scope.inbox": "读取人工收件箱",
    "token.scope.usage": "读取用量",
    "token.scope.knowledge": "读取小组知识与治理",
    "native.cli.pathUnavailable":
      "Pi CLI 路径不可用。请输入服务账号可执行的 Pi CLI 绝对路径。",
    "native.cli.cwdUnavailable":
      "工作目录不可访问。请检查目录是否存在，以及服务账号是否有权限访问。",
    "native.cli.agentDirUnavailable":
      "Pi 配置目录不可访问。请检查路径和服务账号权限。",
    "native.cli.startFailed":
      "Pi CLI 在此工作目录下未能启动。请核对入口路径、工作目录和服务账号权限。",
    "native.cli.startupFailed":
      "Pi 启动后未应答握手。可能是入口是需派生进程的转发脚本（Volta、nvm、Homebrew、包装脚本）而「严格单进程策略」仍开启，也可能是继承的扩展、包或 MCP 在加载时派生子进程。请关闭严格策略或取消继承扩展。",
    "native.cli.checkTimeout":
      "Pi 未在时限内应答启动检查。请核对入口和工作目录后再保存。",
    "native.cli.versionInvalid":
      "此入口未返回 Pi 版本。请检查路径是否指向 Pi CLI。",
    "native.cli.configurationUnavailable":
      "原生扩展或所选路径对服务账号不可用。请核对扩展与目录。",
    "native.explain.configurationUnavailable":
      "原生路径不可用。请检查服务账号可访问的 CLI、工作目录和 Profile 目录。",
    "native.explain.openFailed":
      "无法打开原生会话。请检查 Session 文件和引用，系统会保留原有历史。",
    "native.explain.extensionUnavailable":
      "产品扩展未能加载。请检查 native_extension 与原生扩展兼容性。",
    "native.explain.supervisionUnavailable":
      "无法确认进程监督。请检查服务主机的进程监督。Linux 使用用户级 systemd/cgroup v2，macOS 使用 sandbox-exec，Windows 使用 Job Object。",
    "native.explain.resourceUnknown":
      "原生进程资源状态未知。已暂停新的原生执行，需要先核对进程及副作用。",
    "native.explain.unknown":
      "投递结果尚未确认。不要重复发送这条指令，请先核对原生会话。",
    "native.explain.modelFailed":
      "原生模型请求失败。请在原生工具中检查登录、模型和服务状态。",
    "native.explain.deadline":
      "已达到本次运行时限。请查看会话状态，确认资源是否停止。",
    "native.explain.cancelled":
      "已请求停止。会话状态会继续反映结算与资源核对结果。",
    "native.explain.toolApprovalRequired":
      "当前手动聊天不允许工具执行；本次工具操作已拒绝。",
    "native.explain.persistenceFailed":
      "投递状态保存失败。请检查服务存储，不要盲目重发。",
    "native.explain.referenceUnconfirmed":
      "原生会话文件尚未确认，不能继续使用此上下文。",
    "native.explain.recoveryRequired":
      "服务重启时发现未完成的运行。状态未知，系统没有自动重跑。",
    "native.explain.cancelRequiresReconciliation":
      "停止请求已记录，正在等待资源核对；尚不能视为进程已停止。",
    "native.explain.platformUnsupported":
      "这台服务器仅支持基础 Web/API。运行原生 Pi 需要 Linux、macOS 或 Windows 上可用的进程监督。",
    "native.explain.chatUnavailable":
      "服务尚未接通原生执行端。请配置 native_extension 后重启服务。",
    "native.explain.fallback": "原生执行异常（{code}）。请检查服务与会话状态。",
    "native.explain.diagnostic": "（诊断阶段：{stage}）",
    "native.err.checkBusy":
      "Pi 正在运行、检查或等待资源核对。请待当前操作结束后再保存。",
    "native.err.conflict":
      "配置或状态已变化，或存在排队/运行/未知工作。请刷新后核对；不要重复提交未知指令。",
    "native.err.requestFailed": "请求失败，请检查连接后重试。",
    "native.profile.title": "原生 Profile",
    "native.profile.subtitle": "引用已有配置，不复制模型或凭证",
    "native.profile.refresh": "刷新 Profile",
    "native.profile.empty":
      "尚无 Profile。创建 Agent 时可使用系统 Pi，也可在此登记自定义路径。",
    "native.profile.versionLine":
      "版本 {generation} · 每次 {seconds} 秒 · {extensions} · {process}",
    "native.profile.inheritExtensions": "继承扩展",
    "native.profile.onlyGroupBot": "仅 GroupBot 扩展",
    "native.profile.strictProcess": "严格单进程",
    "native.profile.allowChild": "允许子进程",
    "native.profile.archiveConfirm":
      "归档此 Profile？已绑定 Agent 的 Profile 会被拒绝。",
    "native.profile.archive": "归档 Profile",
    "native.profile.details": "查看引用",
    "native.profile.dtCli": "CLI",
    "native.profile.dtAgentDir": "原生配置目录",
    "native.profile.dtExtensions": "扩展加载",
    "native.profile.dtProcess": "进程策略",
    "native.profile.dtSkills": "技能",
    "native.profile.inheritDefaultDir": "继承原生默认目录",
    "native.profile.inheritExtensionsDetail": "继承该配置的扩展、包和 MCP 服务",
    "native.profile.onlyGroupBotDetail": "仅加载 GroupBot 扩展",
    "native.profile.strictProcessDetail":
      "严格单进程（macOS 沙箱禁止派生子进程）",
    "native.profile.allowChildDetail": "允许 Pi 派生子进程",
    "native.profile.inheritSkills": "继承该配置自动发现的技能",
    "native.profile.listSeparator": "、",
    "native.profile.boundaryTrusted": "可信本地模式，扩展拥有服务账号权限。",
    "native.profile.boundaryVerify":
      "保存时会在所填工作目录实际启动一次 Pi 并等待握手。登录需要另外验证。",
    "native.profile.boundaryNoVerify": "当前执行端未接通，保存时只登记路径。",
    "native.profile.register": "登记 Profile",
    "native.profile.discardConfirm": "放弃尚未保存的 Profile 引用？",
    "native.profile.nameLabel": "Profile 名称",
    "native.profile.binaryLabel": "Pi CLI 绝对路径",
    "native.profile.cwdLabel": "工作目录绝对路径",
    "native.profile.agentDirLabel": "原生配置目录（可选）",
    "native.profile.dirHint":
      "这些是服务主机上的已有路径，不是浏览器文件。留空继承 Pi 默认目录；不填写密钥。",
    "native.profile.inheritLabel": "继承该 Profile 的扩展、包和 MCP 服务",
    "native.profile.inheritHint":
      "默认只加载 GroupBot 扩展：技能、模型、登录和项目说明仍照常继承。勾选后 Pi 会加载该配置里的扩展、包与 MCP；加载时会派生子进程的扩展将导致启动失败。保存时会实际启动一次 Pi 来验证，失败则不保存。",
    "native.profile.strictLabel": "严格单进程策略（macOS 生效）",
    "native.profile.strictHint":
      "仅在 macOS 生效，用系统沙箱拒绝 Pi 派生子进程，收紧运行边界。默认关闭：转发脚本入口（Volta、nvm、Homebrew、自建 wrapper）解析自身路径时就要派生子进程，开启后 Pi 往往无法启动。只有入口是真正的可执行文件且不需要子进程时才建议开启。",
    "native.profile.skillsLabel": "技能目录（每行一个绝对路径，可选）",
    "native.profile.skillsHint":
      "以 `--skill` 传给 Pi。技能只在模型判断需要时才读取正文，不会每轮注入。留空则沿用该配置自动发现的技能。",
    "native.profile.secondsLabel": "每次运行时限（秒）",
    "native.profile.trustLabel":
      "我信任该 Profile 的配置和扩展，理解它继承本地账号权限，不是隔离环境。",
    "native.profile.cancel": "取消登记",
    "native.profile.checking": "正在检查 Pi CLI…",
    "native.profile.saving": "保存中…",
    "native.profile.save": "保存 Profile",
    "native.binding.summary": "执行 Profile",
    "native.binding.generationLine":
      "绑定代次 {generation} · Profile 版本 {profileGeneration}",
    "native.binding.loading": "正在读取绑定…",
    "native.binding.changeTo": "更换为",
    "native.binding.choose": "选择另一 Profile 或新版本",
    "native.binding.confirmLabel":
      "我确认启用新上下文。旧聊天和引用保留，但历史不会重放给新 Profile。",
    "native.binding.switching": "切换中…",
    "native.binding.rebind": "更换 Profile",
    "native.state.new.title": "尚未启动",
    "native.state.new.detail":
      "目前只有会话引用。首次原生回复后才确认文件持久化。",
    "native.state.ready.title": "可继续对话",
    "native.state.ready.detail":
      "下次输入沿用同一原生会话；模型和历史由 Pi 管理。",
    "native.state.busy.title": "执行或资源核对中",
    "native.state.busy.detail":
      "新输入在服务端排队；停止请求不等于资源已释放。",
    "native.state.degraded.title": "会话不可继续",
    "native.state.degraded.detail":
      "引用或投递结果未确认。请先核对文件与运行，系统不会重建历史或盲目重发。",
    "native.state.quarantined.title": "资源状态未知",
    "native.state.quarantined.detail":
      "已暂停新的原生执行。需要核对进程和副作用，不能通过新建会话绕过。",
    "native.state.retired.title": "旧上下文已停用",
    "native.state.retired.detail": "该引用仅保留，不会继续投递或重放旧历史。",
    "native.summary.pendingState": "状态待确认",
    "native.summary.globallyBlocked": "原生执行已暂停",
    "native.summary.notReady": "执行端未接通",
    "native.summary.loading": "正在读取状态…",
    "native.summary.cliFailed": "Pi CLI 检查失败",
    "native.summary.newContext": "新上下文待启动",
    "native.summary.awaiting": "等待会话引用",
    "native.summary.errorReason": "{error}。无法确认状态时暂停发送，请刷新。",
    "native.summary.blockedReason":
      "有会话的资源状态未知。新会话也不能绕过，需先核对进程与副作用。",
    "native.status.blocked":
      "原生执行已暂停：有会话的资源状态未知。当前新会话也不能绕过，需先核对进程与副作用。",
    "native.status.aria": "原生会话状态",
    "native.status.heading": "Pi 原生 · {state}",
    "native.status.refresh": "刷新原生状态",
    "native.status.replaced":
      "Profile 已显式更换。首次输入将创建新上下文，旧记录保留但不会重放；这不是恢复旧历史。",
    "native.status.details": "Profile 与能力边界",
    "native.status.boundary":
      "可信本地手动私聊，不是沙箱。GroupBot 记忆、目录与协作工具始终可用；其他原生工具默认被拒绝，需在 Agent 配置中显式开启，被拒的工具不会中断回复。发送会调用原生模型，Token 与费用未知。",
    "native.status.dtProfile": "Profile",
    "native.status.dtGeneration": "绑定代次",
    "native.status.dtNativeId": "原生 ID",
    "native.status.dtReference": "文件引用",
    "native.status.unassigned": "尚未分配",
    "memory.title": "五作用域记忆",
    "memory.intro":
      "SQLite 为唯一权威源；全局、Agent、小组、成员和 Session 作用域不会自动继承。",
    "memory.export": "导出 Markdown",
    "memory.exportFailed": "导出失败",
    "memory.exportFailedStatus": "导出失败 ({status})",
    "memory.scopeAria": "记忆作用域",
    "memory.scope.global": "全局",
    "memory.scope.agent": "Agent",
    "memory.scope.group": "小组",
    "memory.scope.membership": "成员",
    "memory.scope.session": "会话",
    "memory.membershipLabel": "成员关系",
    "memory.pickScope": "选择记忆作用域",
    "memory.scopeEmpty":
      "该作用域目前没有可选对象。先创建对应 Agent、小组或会话。",
    "memory.createTitle": "新增已审核记忆",
    "memory.createSub": "Owner 创建后直接作为 active 候选",
    "memory.kindLabel": "类型",
    "memory.kind.fact": "事实 / 备注",
    "memory.kind.preference": "偏好",
    "memory.kind.decision": "决策",
    "memory.kind.procedure": "流程",
    "memory.contentLabel": "记忆内容",
    "memory.contentPlaceholder": "记录稳定、可复用且有来源的上下文…",
    "memory.sensitivityLabel": "敏感级别",
    "memory.sensitivity.normal": "普通（可按预算注入）",
    "memory.sensitivity.sensitive": "敏感（仅按需读取）",
    "memory.sensitivity.restricted": "受限（Agent 不可见）",
    "memory.tagsLabel": "标签",
    "memory.tagsPlaceholder": "例如：产品, 决策…",
    "memory.save": "保存记忆",
    "memory.listTitle": "作用域记录",
    "memory.count": "{count} 项",
    "memory.refresh": "刷新记忆",
    "memory.emptyTitle": "尚无记忆",
    "memory.emptyHint": "为 Agent 提供经过审核的稳定上下文。",
    "memory.status.active": "已启用",
    "memory.status.candidate": "候选",
    "memory.status.archived": "已归档",
    "memory.short.normal": "普通",
    "memory.short.sensitive": "敏感",
    "memory.short.restricted": "受限",
    "memory.enable": "启用",
    "memory.archive": "归档",
    "memory.makeNormal": "设为普通",
    "memory.restrict": "限制访问",
    "memory.loadFailed": "无法载入记忆",
    "memory.membersFailed": "无法载入小组成员",
    "memory.createFailed": "创建记忆失败",
    "memory.updateFailed": "更新记忆失败",
    "agents.title": "协作成员",
    "agents.subtitle": "管理工作区中可参与私聊与小组的 Agent。",
    "agents.create": "创建 Agent",
    "agents.empty": "还没有 Agent",
    "agents.emptyHint": "创建第一个 Agent，开启私聊或邀请它加入小组。",
    "agents.newChat": "新建私聊",
    "agents.archive": "归档 Agent",
    "agents.bound": "引用已绑定",
    "agents.available": "可用",
    "agents.nativeTrusted": "Pi 原生 · 可信本地私聊",
    "agents.mockRuntime": "本地 Mock runtime",
    "groups.list": "小组列表",
    "groups.create": "创建小组",
    "groups.empty": "还没有小组",
    "groups.emptyHint": "邀请 Agent 加入一个小组，开启多方讨论。",
    "groups.label": "小组",
    "groups.startDiscussion": "开始讨论",
    "groups.archive": "归档小组",
    "groups.tabOverview": "概览",
    "groups.tabMembers": "成员",
    "groups.tabTasks": "任务",
    "groups.tabGoals": "目标",
    "groups.tabKnowledge": "知识",
    "groups.tabGovernance": "治理",
    "groups.tabSchedules": "定时",
    "groups.categoryAria": "小组管理分类",
    "groups.native": "Pi 原生",
    "groups.localTest": "本地测试",
    "groups.nativeManual": "Pi 原生 · 手动触发",
    "groups.localTestGroup": "本地测试小组",
    "groups.archiveHint":
      "Archiving keeps the message history, runs and audit records, but the group disappears from the list and the conversation sidebar.",
    "groups.mainConversationMissing": "找不到该小组的主会话，请刷新后重试。",
    "schedule.title": "定时任务",
    "schedule.intro":
      "按固定间隔派发工作。每个定时任务挂在某个小组或某个 Agent 上；到点会生成一次普通运行，仍受自治、预算与归属约束。",
    "schedule.groupCount": "{count} 个小组任务",
    "schedule.agentCount": "{count} 个 Agent 任务",
    "schedule.enabledCount": "{count} 个启用中",
    "schedule.nextRun": "下次 {time}",
    "schedule.deleteConfirm":
      "删除定时任务「{name}」？已产生的运行记录会保留。",
    "schedule.deleteAria": "删除定时任务 {name}",
    "schedule.managerAria": "{target} 定时任务",
    "schedule.gateHint":
      "原生小组还需在小组设置里开启自治，并让任务归属某个 Goal 或 Task，否则触发时会被门禁拒绝。",
    "schedule.everyDays": "每 {count} 天",
    "schedule.everyHours": "每 {count} 小时",
    "schedule.everyMinutes": "每 {count} 分钟",
    "schedule.refresh": "刷新",
    "schedule.loading": "正在读取定时任务…",
    "schedule.empty": "还没有定时任务",
    "schedule.emptyHint":
      "在小组管理的「定时」分页，或 Agent 配置里为它创建定时任务。",
    "schedule.paused": "已暂停",
    "schedule.pause": "暂停",
    "schedule.resume": "启用",
    "schedule.byAgent": " · 由 Agent 创建",
    "schedule.agentPrivate": " · Agent 私聊",
    "schedule.archivedAgent": "已归档 Agent",
    "schedule.archivedGroup": "已归档小组",
    "schedule.newSchedule": "新建定时任务",
    "schedule.nameLabel": "名称",
    "schedule.promptLabel": "每次执行的指令",
    "schedule.intervalLabel": "间隔（分钟）",
    "schedule.memberLabel": "执行成员（可选）",
    "schedule.leaderRuns": "由小组负责人执行",
    "schedule.cancel": "取消",
    "schedule.creating": "创建中…",
    "schedule.create": "创建",
    "schedule.emptyGroup": "尚无定时任务。创建后，到点会向本组派发一次工作。",
    "schedule.groupIntro":
      "按固定间隔向本组派发工作。每次触发都会成为普通调度作业，仍受自治开关、预算与归属门禁约束。",
    "schedule.agentIntro":
      "按固定间隔在该 Agent 的私聊里发起一次工作，不需要小组成员关系。",
    "inbox.title": "人工收件箱",
    "inbox.subtitle":
      "集中查看暂停目标、成果、审批和需要核对的后台工作；不展示原始工具参数。",
    "inbox.refresh": "刷新",
    "inbox.loading": "正在读取待处理事项…",
    "inbox.empty": "暂时没有待处理事项",
    "inbox.emptyHint": "规则监督不会在空闲时制造模型调用。",
    "inbox.loadFailed": "无法载入人工收件箱",
    "inbox.pending": "待你确认",
    "inbox.viewTask": "查看任务",
    "inbox.viewGoal": "查看目标",
    "inbox.reconcile": "核对调度",
    "inbox.reviewMemory": "审核记忆",
    "inbox.openReview": "打开审核",
    "inbox.reconcileResume": "核对并恢复",
    "inbox.cancelTaskConfirm": "取消这个待复核任务？",
    "inbox.taskResumeFailed": "任务恢复操作失败",
    "inbox.scheduleReconcileFailed": "调度核对失败",
    "inbox.kindApproval": "审批",
    "inbox.kindResult": "成果审核",
    "inbox.kindTask": "任务复核",
    "inbox.kindGoal": "目标暂停",
    "inbox.kindSchedule": "调度恢复",
    "inbox.kindMemory": "记忆候选",
    "common.reset": "重置",
    "common.revert": "还原",
    "common.saving": "保存中…",
    "common.saveChanges": "保存修改",
    "agents.edit": "编辑 Agent",
    "groupEditor.editAria": "编辑 {name}",
    "groupEditor.nameLabel": "名称",
    "groupEditor.leaderLabel": "负责人",
    "groupEditor.unassigned": "未指定",
    "groupEditor.leaderHint": "负责人必须是当前成员；清空即取消负责人。",
    "groupEditor.nameRequired": "小组名称不能为空。",
    "policy.title": "工具执行",
    "policy.loading": "读取中…",
    "policy.allowed": "已允许",
    "policy.denied": "已拒绝",
    "policy.agentHint":
      "允许后，该 Agent 可调用 Pi 的读取、写入与 bash 工具。bash 没有命令白名单，等同于服务账号的 shell 权限；这不是沙箱。",
    "policy.groupHint":
      "小组内还需成员 Agent 自身允许。小组级只能收紧，不能放宽 Agent 的拒绝。",
    "policy.allowAgent": "允许该 Agent 执行工具",
    "policy.allowGroup": "允许本小组成员执行工具",
    "policy.cardAria": "{name} 工具权限",
    "common.cancel": "取消",
    "state.offline": "离线",
    "state.online": "在线",
    "prefs.title": "外观与语言",
    "prefs.subtitle": "主题与界面语言，保存在本机",
    "prefs.theme": "主题",
    "prefs.themeLight": "浅色",
    "prefs.themeDark": "深色",
    "prefs.language": "界面语言",
    "prefs.languageZh": "中文",
    "prefs.languageEn": "English",
    "prefs.note":
      "语言切换目前覆盖导航、会话外壳与外观设置；其余页面的文案仍是中文。",
    "empty.chat": "还没有消息",
    "empty.chatHint": "发送第一条消息开始对话",
  },
  en: {
    "nav.chats": "Messages",
    "nav.agents": "Agents",
    "nav.groups": "Groups",
    "nav.schedules": "Schedules",
    "nav.inbox": "Inbox",
    "nav.memories": "Memory",
    "nav.usage": "Usage",
    "nav.settings": "Settings",
    "nav.shortcutChats": "⌘ 1",
    "shell.messages": "Messages",
    "shell.search": "Search conversations and messages",
    "shell.newChat": "New conversation",
    "shell.settings": "Settings",
    "composer.placeholder": "Message {name}…",
    "composer.placeholderMentions": "Message {name}…  type @ to mention",
    "composer.send": "Send message",
    "composer.compose": "Compose message",
    "composer.hintSend": "send",
    "composer.hintNewline": "newline",
    "composer.attach": "Attach",
    "composer.quote": "Quote",
    "composer.quoteOther": "Quote another conversation",
    "composer.cancelQuote": "Cancel quote",
    "composer.removeRef": "Remove referenced excerpt",
    "composer.replyToAgent": "Replying to Agent",
    "composer.replyToSelf": "Replying to yourself",
    "composer.otherConversation": "Other conversation",
    "unread.count": "{count} unread",
    "shell.workspace": "My workspace",
    "shell.workspaceSub": "Self-hosted",
    "shell.owner": "Owner",
    "shell.ownerSub": "Single-user workspace",
    "shell.avatarYou": "Me",
    "shell.navLabel": "Workspace",
    "shell.primaryNav": "Primary navigation",
    "shell.openNav": "Open primary navigation",
    "state.connected": "Connected",
    "state.connecting": "Connecting",
    "state.reconnecting": "Reconnecting",
    "shell.context": "Conversation context",
    "shell.contextTitle": "Conversation details",
    "shell.contextTabs": "Conversation detail sections",
    "shell.closeDetails": "Close details",
    "shell.tabOverview": "Overview",
    "shell.tabRuns": "Runs",
    "shell.tabNative": "Native",
    "shell.tabWorkspace": "Workspace",
    "shell.emptyTitle": "Start with a question.",
    "shell.emptyBody":
      "Describe a goal to {name}, share context, or ask a specific question.",
    "shell.disclaimer":
      "Agent output may be inaccurate. Runs and tool permissions are controlled by the GroupBot server.",
    "shell.currentConversation": "Current conversation",
    "shell.groupConversation": "Group conversation",
    "shell.privateConversation": "Agent direct message",
    "shell.runtime": "Runtime",
    "shell.model": "Model",
    "shell.notConfigured": "Not configured",
    "shell.inheritsProfile": "Inherits native profile",
    "shell.sectionChats": "Conversations",
    "shell.emptyAllTitle":
      "Start an Agent conversation, or open a group discussion, so ideas and actions can happen in parallel.",
    "shell.sidebarTitle": "Messages",
    "shell.newConversation": "New conversation",
    "shell.searchConversations": "Search conversations and messages",
    "shell.searchPlaceholder": "Search conversations…",
    "shell.messageContent": "Message content",
    "shell.sectionDirect": "Direct messages",
    "shell.newConversationIn": "New conversation in {name}",
    "shell.searching": "Searching…",
    "shell.searchEmpty": "No matching message content.",
    "login.title": "Keep collaboration clear.",
    "login.copy": "Sign in to the workspace at {host}.",
    "login.tokenLabel": "Owner token",
    "login.tokenPlaceholder": "Paste the credential from owner.token…",
    "login.verifying": "Verifying…",
    "login.submit": "Enter workspace",
    "login.security":
      "The credential is stored only in this browser's local storage.",
    "login.footer": "Your data is hosted by this service",
    "login.openLocal": "Open local service · 127.0.0.1:8080",
    "login.serviceLabel": "Another service address",
    "login.serviceInvalid":
      "Enter the service's home address. Remote services use HTTPS; a local service may use HTTP.",
    "login.serviceSame": "Already connected to this service.",
    "login.serviceOpen": "Open service",
    "login.switchService": "Switch service",
    "login.currentService": "Current service",
    "login.serviceHint":
      "On first connection, sign in with the target service's Owner token.",
    "login.invalidCredential":
      "The credential is no longer valid. Enter the owner token again.",
    "shell.closeNav": "Close navigation",
    "shell.conversationList": "Conversation list",
    "shell.searchConversationsLabel": "Search conversations",
    "shell.backToList": "Back to conversation list",
    "shell.backToChats": "Back to messages",
    "shell.hideContext": "Hide context",
    "shell.showContext": "Show context",
    "shell.archiveConversation": "Archive current conversation",
    "shell.moreConversationOptions": "More conversation options",
    "shell.messageLog": "{name} messages",
    "shell.refPickerTitle": "Excerpt from another conversation",
    "shell.startWriting": "Start writing",
    "shell.createAgent": "Create Agent",
    "shell.createGroup": "Create group",
    "ref.title": "Quote another conversation",
    "ref.searchPlaceholder": "Search messages in your other conversations…",
    "ref.searchLabel": "Search excerpts to quote",
    "ref.hintShort": "Type at least 2 characters",
    "ref.hintNone": "No matching messages",
    "ref.otherConversation": "Other conversation",
    "ref.untitled": "Untitled conversation",
    "unread.aria": "{count} unread",
    "modal.conversationTitle": "Conversation title",
    "modal.chooseAgent": "Choose an Agent",
    "modal.createFirst": "Create an Agent first",
    "modal.namePlaceholder": "Name this conversation…",
    "modal.conversationType": "Conversation type",
    "modal.privateChat": "Agent direct message",
    "modal.groupDiscussion": "Group discussion",
    "modal.chooseGroup": "Choose a group",
    "modal.cancel": "Cancel",
    "modal.close": "Close dialog",
    "modal.create": "Create",
    "modal.noAgents": "No Agent yet.",
    "modal.creating": "Creating…",
    "shell.threadStart": "Conversation started",
    "shell.copyMessage": "Copy this message",
    "shell.copy": "Copy",
    "shell.copied": "Copied",
    "shell.copyCode": "Copy code",
    "context.runState": "Run status",
    "context.noRuns": "No runs right now",
    "context.workspace": "Workspace",
    "context.viewServiceState": "View service status",
    "context.workspaceNative":
      "GroupBot stores organisation data; Pi owns model history and configuration. The selected native profile may also load workspace guidance and extension resources.",
    "context.workspaceLocal":
      "Your data stays in this local GroupBot service. This slice never sends content outside the conversation to a model.",
    "shell.noMatchingConversations": "No matching conversations",
    "shell.tryOtherKeywords": "Try different keywords, or clear the search.",
    "shell.clearSearch": "Clear search",
    "shell.startFromConversation": "Start with a conversation",
    "shell.startCollaborating":
      "Create an Agent or a group to start collaborating.",
    "chat.privateFallback": "Direct message",
    "chat.selectConversation": "Select a conversation to start",
    "chat.loadingThread": "Loading conversation…",
    "chat.loadingHint": "Syncing recent messages securely",
    "chat.contextPlaceholder": "Select a conversation to see runs and members.",
    "chat.you": "You",
    "chat.me": "Me",
    "chat.queued": "Queued",
    "chat.cancelling": "Stopping",
    "chat.interrupted": "Run interrupted",
    "chat.failed": "Run failed",
    "chat.cancelled": "Cancelled",
    "chat.running": "Running",
    "chat.stopRun": "Stop the current run",
    "chat.stop": "Stop",
    "chat.retryRun": "Retry this run",
    "chat.interruptedNative":
      "Delivery or resource state is unknown. Check before resending.",
    "chat.interruptedLegacy":
      "This run did not finish. You can review the message and send it again.",
    "chat.preparingWorkspace": "Preparing the workspace…",
    "chat.connectionTrouble": "There was a problem connecting.",
    "chat.startClear": "Start with a clear conversation.",
    "chat.syncingWorkspace": "Syncing Agents, groups and recent conversations.",
    "status.queued": "Queued",
    "status.running": "Running",
    "status.cancelling": "Stopping",
    "status.interrupted": "Interrupted",
    "status.completed": "Completed",
    "status.failed": "Failed",
    "status.cancelled": "Cancelled",
    "status.runningActive": "Running",
    "chat.stopRunning": "Stop run",
    "offline.mode": "Offline",
    "offline.paused": "Sending paused",
    "offline.learn": "Learn more",
    "offline.notice":
      "Messages are not sent while offline. You can retry once you reconnect.",
    "offline.sendRefused":
      "You are offline. The message was not sent; retry once you reconnect.",
    "offline.recovered": "Back online",
    "offline.replaying": "Back online, replaying conversation events…",
    "notice.archived": "{kind} archived. History is kept.",
    "notice.archiveFailed": "Could not archive {kind}",
    "notice.toolRefused":
      'The Agent tried to call the tool "{tool}" but the current policy refused it. The reply still stands; enable tool execution explicitly in the Agent or group settings if you want it to run.',
    "notice.toolUnknown": "unknown",
    "notice.sendUnconfirmed":
      "The send result is not confirmed. Retry with the same content; the same request id is reused to check delivery.",
    "notice.close": "Close notice",
    "usage.title": "Usage and cost",
    "usage.intro":
      'Counts only your own runs. Usage the provider did not report is marked "unknown" and never counted as zero.',
    "usage.unknown": "unknown",
    "usage.range": "Time range",
    "usage.refresh": "Refresh usage",
    "usage.loadFailed": "Could not load usage",
    "usage.loading": "Summarising usage…",
    "usage.empty": "No usage data yet.",
    "usage.runs": "Runs",
    "usage.inputTokens": "Input tokens",
    "usage.outputTokens": "Output tokens",
    "usage.knownCost": "Known cost",
    "usage.unknownRuns": "Runs with unknown cost",
    "usage.byAgent": "By Agent",
    "usage.byModel": "By model",
    "usage.byDay": "By day",
    "usage.since": "Since {date}",
    "usage.nativeNote":
      'For native Pi runs the tokens and cost are usually decided by the profile side; GroupBot can only record what the provider reports. Missing means "unknown" and must not be treated as zero cost in budget decisions.',
    "usage.noRecords": "No records in this range.",
    "usage.colObject": "Object",
    "usage.colRuns": "Runs",
    "usage.colInput": "Input",
    "usage.colOutput": "Output",
    "usage.colCost": "Cost",
    "usage.colUnknown": "Unknown",
    "usage.days": "{days} days",
    "section.agents": "Agent",
    "section.groups": "Groups",
    "section.schedules": "Schedules",
    "section.inbox": "Human inbox",
    "section.memories": "Memory",
    "section.usage": "Usage",
    "section.settings": "Settings",
    "settings.serviceStatus": "Service status",
    "settings.serviceSub": "Connectivity and runtime capability",
    "settings.apiService": "API service",
    "settings.connected": "Connected",
    "settings.eventTransport": "Event transport",
    "settings.sse": "SSE · automatic replay",
    "settings.currentAgents": "Agents",
    "settings.groups": "Groups",
    "settings.refresh": "Refresh status",
    "settings.nativeAbility": "Native execution",
    "settings.modelsRuntime": "Models and runtime",
    "settings.piManages": "Models and sign-in are managed by Pi",
    "settings.hostManages": "Credentials are managed by the host environment",
    "settings.nativeReady":
      "The native execution port is connected. Verify the CLI entry point when registering a profile.",
    "settings.nativeNotReady":
      "The execution port is not connected. Configure native_extension and restart the service.",
    "settings.configured": "Configured",
    "settings.missingCredential": "Missing credential",
    "settings.noRemoteModel":
      "No remote model configured yet. You can start with the local Mock runtime.",
    "settings.installApp": "Install app",
    "settings.installHint": "Add GroupBot to your home screen or desktop",
    "settings.installTitle": "Install GroupBot",
    "settings.installMenu": "Browser menu → Install app / Add to home screen",
    "settings.ownerAccess": "Owner access",
    "settings.singleOwner": "Single-owner mode",
    "settings.currentWorkspace": "Current workspace",
    "settings.signOut": "Sign out and clear the credential",
    "settings.nativeBoundary":
      "Trusted local manual chat only. Native processes run serially; group chat can query members and tasks and maintain Owner-assigned tasks and results. File tools are not enabled, cost is unknown, and no autonomy is granted.",
    "settings.installNote":
      "Once installed you can open this workspace from your device's app list. Network and messages still come from the current GroupBot service.",
    "mcp.title": "MCP servers",
    "mcp.subtitle":
      "Loaded by the Agent's Pi session once registered; credentials must be ${ENV} references",
    "mcp.refresh": "Refresh MCP servers",
    "mcp.loadFailed": "Could not load MCP servers",
    "mcp.actionFailed": "The action failed",
    "mcp.loading": "Reading MCP servers…",
    "mcp.empty":
      "No servers registered yet. You can also keep using the servers in the profile's own mcp.json.",
    "mcp.enabled": "Enabled",
    "mcp.disabled": "Disabled",
    "mcp.delete": "Delete {name}",
    "mcp.deleteConfirm": "Delete the MCP server {name}?",
    "mcp.nameLabel": "Name (letters, digits, underscore, hyphen)",
    "mcp.transportLabel": "Transport",
    "mcp.transportHttp": "HTTP (remote)",
    "mcp.transportStdio": "stdio (local executable)",
    "mcp.targetUrl": "Server URL",
    "mcp.targetBinary": "Absolute path to the executable",
    "mcp.argsLabel": "Arguments (one per line)",
    "mcp.authLabel": "Authorization header (optional)",
    "mcp.authHint":
      "Only ${ENV} references are accepted; a literal token is rejected by the server so credentials never reach database backups.",
    "mcp.descriptionLabel": "Description (optional)",
    "mcp.cancel": "Cancel",
    "mcp.save": "Save",
    "mcp.create": "Register MCP server",
    "token.title": "Access tokens",
    "token.subtitle":
      "For local scripts or other Agents; the secret is shown once and only its hash is stored",
    "token.refresh": "Refresh access tokens",
    "token.loadFailed": "Could not load access tokens",
    "token.actionFailed": "The action failed",
    "token.secretOnce":
      "This is the only time it is shown. You cannot view it again after closing:",
    "token.secretSaved": "I saved it, close",
    "token.loading": "Reading tokens…",
    "token.empty": "No access tokens yet.",
    "token.revoked": "Revoked",
    "token.active": "Active",
    "token.conversationOnly": "Conversation {id} only",
    "token.expires": "Expires {date}",
    "token.revokeConfirm":
      "Revoke the token {name}? Callers lose access immediately.",
    "token.revoke": "Revoke",
    "token.nameLabel": "Name",
    "token.scopesLabel": "Scopes",
    "token.daysLabel": "Valid for days (0 means no expiry)",
    "token.cancel": "Cancel",
    "token.createSubmit": "Create",
    "token.create": "Create access token",
    "token.scope.read": "Read conversations and messages",
    "token.scope.send": "Send messages and trigger runs",
    "token.scope.manage": "Manage Agents, groups, goals and memory",
    "token.scope.inbox": "Read the human inbox",
    "token.scope.usage": "Read usage",
    "token.scope.knowledge": "Read group knowledge and governance",
    "native.cli.pathUnavailable":
      "The Pi CLI path is not usable. Enter the absolute path of a Pi CLI the service account can execute.",
    "native.cli.cwdUnavailable":
      "The working directory is not accessible. Check that it exists and that the service account can read it.",
    "native.cli.agentDirUnavailable":
      "The Pi configuration directory is not accessible. Check the path and the service account's permissions.",
    "native.cli.startFailed":
      "The Pi CLI did not start in this working directory. Verify the entry point, the working directory and the service account's permissions.",
    "native.cli.startupFailed":
      "Pi started but never answered the handshake. The entry point may be a launcher shim (Volta, nvm, Homebrew, a wrapper script) while the strict single-process policy is still on, or an inherited extension, package or MCP server forks a child process while loading. Turn off the strict policy or stop inheriting extensions.",
    "native.cli.checkTimeout":
      "Pi did not answer the startup check in time. Verify the entry point and working directory, then save again.",
    "native.cli.versionInvalid":
      "This entry point did not report a Pi version. Check that the path points at the Pi CLI.",
    "native.cli.configurationUnavailable":
      "The native extension or the chosen path is not available to the service account. Verify the extension and the directory.",
    "native.explain.configurationUnavailable":
      "The native path is not usable. Check the CLI, working directory and profile directory the service account can reach.",
    "native.explain.openFailed":
      "Could not open the native session. Check the session file and the reference; the system keeps the existing history.",
    "native.explain.extensionUnavailable":
      "The product extension failed to load. Check native_extension and its compatibility with the native extension.",
    "native.explain.supervisionUnavailable":
      "Process supervision could not be confirmed. Check supervision on the service host: user-level systemd/cgroup v2 on Linux, sandbox-exec on macOS, Job Objects on Windows.",
    "native.explain.resourceUnknown":
      "The native process resource state is unknown. New native execution is paused until the process and its side effects are checked.",
    "native.explain.unknown":
      "The delivery result is not confirmed. Do not resend this instruction; check the native session first.",
    "native.explain.modelFailed":
      "The native model request failed. Check sign-in, the model and the service status in the native tool.",
    "native.explain.deadline":
      "The run reached its time limit. Check the session state to confirm the resources stopped.",
    "native.explain.cancelled":
      "A stop was requested. The session state keeps reflecting settlement and resource reconciliation.",
    "native.explain.toolApprovalRequired":
      "Manual chat does not allow tool execution; this tool call was refused.",
    "native.explain.persistenceFailed":
      "The delivery state could not be saved. Check service storage and do not resend blindly.",
    "native.explain.referenceUnconfirmed":
      "The native session file is not confirmed, so this context cannot be reused.",
    "native.explain.recoveryRequired":
      "An unfinished run was found when the service restarted. The state is unknown and the system did not rerun it.",
    "native.explain.cancelRequiresReconciliation":
      "The stop request is recorded and resource reconciliation is pending; the process cannot be considered stopped yet.",
    "native.explain.platformUnsupported":
      "This server only supports the basic Web/API surface. Running native Pi needs process supervision available on Linux, macOS or Windows.",
    "native.explain.chatUnavailable":
      "The service is not connected to the native execution port. Configure native_extension and restart the service.",
    "native.explain.fallback":
      "Native execution failed ({code}). Check the service and the session state.",
    "native.explain.diagnostic": " (diagnostic stage: {stage})",
    "native.err.checkBusy":
      "Pi is running, being checked, or waiting for resource reconciliation. Save again once the current operation finishes.",
    "native.err.conflict":
      "The configuration or state changed, or there is queued, running or unknown work. Refresh and verify; do not resubmit unknown instructions.",
    "native.err.requestFailed":
      "The request failed. Check the connection and retry.",
    "native.profile.title": "Native profiles",
    "native.profile.subtitle":
      "Reference an existing configuration; models and credentials are not copied",
    "native.profile.refresh": "Refresh profiles",
    "native.profile.empty":
      "No profiles yet. Creating an Agent can use the system Pi, or register a custom path here.",
    "native.profile.versionLine":
      "version {generation} · {seconds}s per run · {extensions} · {process}",
    "native.profile.inheritExtensions": "inherits extensions",
    "native.profile.onlyGroupBot": "GroupBot extension only",
    "native.profile.strictProcess": "strict single process",
    "native.profile.allowChild": "child processes allowed",
    "native.profile.archiveConfirm":
      "Archive this profile? A profile bound to an Agent will be refused.",
    "native.profile.archive": "Archive profile",
    "native.profile.details": "View references",
    "native.profile.dtCli": "CLI",
    "native.profile.dtAgentDir": "Native configuration directory",
    "native.profile.dtExtensions": "Extension loading",
    "native.profile.dtProcess": "Process policy",
    "native.profile.dtSkills": "Skills",
    "native.profile.inheritDefaultDir": "inherit the native default directory",
    "native.profile.inheritExtensionsDetail":
      "inherits that configuration's extensions, packages and MCP servers",
    "native.profile.onlyGroupBotDetail": "loads the GroupBot extension only",
    "native.profile.strictProcessDetail":
      "strict single process (the macOS sandbox forbids forking)",
    "native.profile.allowChildDetail": "Pi may fork child processes",
    "native.profile.inheritSkills":
      "inherit the skills that configuration discovers",
    "native.profile.listSeparator": ", ",
    "native.profile.boundaryTrusted":
      "Trusted local mode; extensions run with the service account's permissions.",
    "native.profile.boundaryVerify":
      "Saving actually starts Pi once in the given working directory and waits for the handshake. Sign-in is verified separately.",
    "native.profile.boundaryNoVerify":
      "The execution port is not connected, so saving only records the paths.",
    "native.profile.register": "Register profile",
    "native.profile.discardConfirm": "Discard the unsaved profile reference?",
    "native.profile.nameLabel": "Profile name",
    "native.profile.binaryLabel": "Absolute path to the Pi CLI",
    "native.profile.cwdLabel": "Absolute working directory",
    "native.profile.agentDirLabel": "Native configuration directory (optional)",
    "native.profile.dirHint":
      "These are existing paths on the service host, not browser files. Leave blank to inherit the Pi default directory; never enter a secret.",
    "native.profile.inheritLabel":
      "Inherit this profile's extensions, packages and MCP servers",
    "native.profile.inheritHint":
      "By default only the GroupBot extension loads: skills, models, sign-in and project instructions are still inherited. When checked, Pi also loads that configuration's extensions, packages and MCP servers, and an extension that forks while loading makes startup fail. Saving starts Pi once to verify and does not save on failure.",
    "native.profile.strictLabel": "Strict single-process policy (macOS only)",
    "native.profile.strictHint":
      "macOS only. The system sandbox refuses to let Pi fork, tightening the runtime boundary. Off by default: launcher shims (Volta, nvm, Homebrew, custom wrappers) must fork to resolve their own path, so Pi often fails to start with it on. Enable it only when the entry point is a real executable that needs no child processes.",
    "native.profile.skillsLabel":
      "Skill directories (one absolute path per line, optional)",
    "native.profile.skillsHint":
      "Passed to Pi as `--skill`. A skill's body is read only when the model decides it needs it, so nothing is injected every turn. Leave blank to inherit the skills that configuration discovers.",
    "native.profile.secondsLabel": "Time limit per run (seconds)",
    "native.profile.trustLabel":
      "I trust this profile's configuration and extensions and understand it inherits the local account's permissions rather than being an isolated environment.",
    "native.profile.cancel": "Cancel registration",
    "native.profile.checking": "Checking the Pi CLI…",
    "native.profile.saving": "Saving…",
    "native.profile.save": "Save profile",
    "native.binding.summary": "Execution profile",
    "native.binding.generationLine":
      "binding generation {generation} · profile version {profileGeneration}",
    "native.binding.loading": "Reading the binding…",
    "native.binding.changeTo": "Switch to",
    "native.binding.choose": "Choose another profile or a new version",
    "native.binding.confirmLabel":
      "I confirm enabling a new context. Old chats and references are kept, but history is not replayed to the new profile.",
    "native.binding.switching": "Switching…",
    "native.binding.rebind": "Switch profile",
    "native.state.new.title": "Not started",
    "native.state.new.detail":
      "Only a session reference exists so far. File persistence is confirmed after the first native reply.",
    "native.state.ready.title": "Can continue",
    "native.state.ready.detail":
      "The next input reuses the same native session; Pi owns the model and the history.",
    "native.state.busy.title": "Running or reconciling",
    "native.state.busy.detail":
      "New input queues on the server; a stop request does not mean the resources are released.",
    "native.state.degraded.title": "Session cannot continue",
    "native.state.degraded.detail":
      "The reference or the delivery result is unconfirmed. Check the file and the run first; the system will not rebuild history or resend blindly.",
    "native.state.quarantined.title": "Resource state unknown",
    "native.state.quarantined.detail":
      "New native execution is paused. The process and its side effects must be checked; a new session cannot bypass this.",
    "native.state.retired.title": "Old context retired",
    "native.state.retired.detail":
      "The reference is kept only; it is not delivered to and no old history is replayed.",
    "native.summary.pendingState": "State unconfirmed",
    "native.summary.globallyBlocked": "Native execution paused",
    "native.summary.notReady": "Execution port not connected",
    "native.summary.loading": "Reading state…",
    "native.summary.cliFailed": "Pi CLI check failed",
    "native.summary.newContext": "New context pending",
    "native.summary.awaiting": "Waiting for a session reference",
    "native.summary.errorReason":
      "{error}. Sending is paused while the state is unconfirmed; refresh.",
    "native.summary.blockedReason":
      "A session's resource state is unknown. A new session cannot bypass this; check the process and its side effects first.",
    "native.status.blocked":
      "Native execution is paused: a session's resource state is unknown. A new session cannot bypass this either; check the process and its side effects first.",
    "native.status.aria": "Native session status",
    "native.status.heading": "Native Pi · {state}",
    "native.status.refresh": "Refresh native status",
    "native.status.replaced":
      "The profile was changed explicitly. The first input creates a new context; old records are kept but not replayed, so this is not a resumption of old history.",
    "native.status.details": "Profile and capability boundary",
    "native.status.boundary":
      "Trusted local manual chat, not a sandbox. GroupBot memory, the directory and the collaboration tools are always available; other native tools are refused by default and must be enabled explicitly in the Agent settings, and a refused tool does not interrupt the reply. Sending calls the native model, and the tokens and cost are unknown.",
    "native.status.dtProfile": "Profile",
    "native.status.dtGeneration": "Binding generation",
    "native.status.dtNativeId": "Native ID",
    "native.status.dtReference": "File reference",
    "native.status.unassigned": "not assigned yet",
    "memory.title": "Five-scope memory",
    "memory.intro":
      "SQLite is the only source of truth; global, Agent, group, member and session scopes are never inherited from each other.",
    "memory.export": "Export Markdown",
    "memory.exportFailed": "Export failed",
    "memory.exportFailedStatus": "Export failed ({status})",
    "memory.scopeAria": "Memory scope",
    "memory.scope.global": "Global",
    "memory.scope.agent": "Agent",
    "memory.scope.group": "Group",
    "memory.scope.membership": "Member",
    "memory.scope.session": "Session",
    "memory.membershipLabel": "Membership",
    "memory.pickScope": "Choose a memory scope",
    "memory.scopeEmpty":
      "No selectable object in this scope yet. Create the matching Agent, group or conversation first.",
    "memory.createTitle": "Add a reviewed memory",
    "memory.createSub":
      "Created by the Owner, it becomes an active candidate immediately",
    "memory.kindLabel": "Type",
    "memory.kind.fact": "Fact / note",
    "memory.kind.preference": "Preference",
    "memory.kind.decision": "Decision",
    "memory.kind.procedure": "Procedure",
    "memory.contentLabel": "Memory content",
    "memory.contentPlaceholder":
      "Record stable, reusable context that has a source…",
    "memory.sensitivityLabel": "Sensitivity",
    "memory.sensitivity.normal": "Normal (may be injected within budget)",
    "memory.sensitivity.sensitive": "Sensitive (read only on demand)",
    "memory.sensitivity.restricted": "Restricted (invisible to Agents)",
    "memory.tagsLabel": "Tags",
    "memory.tagsPlaceholder": "e.g. product, decision…",
    "memory.save": "Save memory",
    "memory.listTitle": "Records in this scope",
    "memory.count": "{count}",
    "memory.refresh": "Refresh memory",
    "memory.emptyTitle": "No memories yet",
    "memory.emptyHint": "Give Agents reviewed, stable context.",
    "memory.status.active": "Active",
    "memory.status.candidate": "Candidate",
    "memory.status.archived": "Archived",
    "memory.short.normal": "Normal",
    "memory.short.sensitive": "Sensitive",
    "memory.short.restricted": "Restricted",
    "memory.enable": "Enable",
    "memory.archive": "Archive",
    "memory.makeNormal": "Make normal",
    "memory.restrict": "Restrict access",
    "memory.loadFailed": "Could not load memory",
    "memory.membersFailed": "Could not load group members",
    "memory.createFailed": "Could not create the memory",
    "memory.updateFailed": "Could not update the memory",
    "agents.title": "Collaborators",
    "agents.subtitle":
      "Manage the Agents in this workspace that can join private chats and groups.",
    "agents.create": "Create Agent",
    "agents.empty": "No Agents yet",
    "agents.emptyHint":
      "Create the first Agent, then start a private chat or invite it into a group.",
    "agents.newChat": "New private chat",
    "agents.archive": "Archive Agent",
    "agents.bound": "Reference bound",
    "agents.available": "Available",
    "agents.nativeTrusted": "Native Pi · trusted local chat",
    "agents.mockRuntime": "Local Mock runtime",
    "groups.list": "Groups",
    "groups.create": "Create group",
    "groups.empty": "No groups yet",
    "groups.emptyHint":
      "Invite Agents into a group to start a multi-party discussion.",
    "groups.label": "Group",
    "groups.startDiscussion": "Start discussion",
    "groups.archive": "Archive group",
    "groups.tabOverview": "Overview",
    "groups.tabMembers": "Members",
    "groups.tabTasks": "Tasks",
    "groups.tabGoals": "Goals",
    "groups.tabKnowledge": "Knowledge",
    "groups.tabGovernance": "Governance",
    "groups.tabSchedules": "Schedules",
    "groups.categoryAria": "Group management sections",
    "groups.native": "Native Pi",
    "groups.localTest": "Local test",
    "groups.nativeManual": "Native Pi · manual trigger",
    "groups.localTestGroup": "Local test group",
    "groups.archiveHint":
      "Archiving keeps the message history, runs and audit records, but the group disappears from the list and the conversation sidebar.",
    "groups.mainConversationMissing":
      "Could not find this group's main conversation. Refresh and try again.",
    "schedule.title": "Schedules",
    "schedule.intro":
      "Dispatches work on a fixed interval. Each schedule belongs to a group or an Agent; when it fires it creates an ordinary run that is still bound by autonomy, budget and ownership.",
    "schedule.groupCount": "{count} group schedules",
    "schedule.agentCount": "{count} Agent schedules",
    "schedule.enabledCount": "{count} enabled",
    "schedule.nextRun": "next {time}",
    "schedule.deleteConfirm":
      'Delete the schedule "{name}"? Runs it already produced are kept.',
    "schedule.deleteAria": "Delete the schedule {name}",
    "schedule.managerAria": "Schedules for {target}",
    "schedule.gateHint":
      "A native group also needs autonomy enabled in the group settings and the work attributed to a Goal or Task; otherwise the gate refuses the trigger.",
    "schedule.everyDays": "every {count} days",
    "schedule.everyHours": "every {count} hours",
    "schedule.everyMinutes": "every {count} minutes",
    "schedule.refresh": "Refresh",
    "schedule.loading": "Reading schedules…",
    "schedule.empty": "No schedules yet",
    "schedule.emptyHint":
      "Create one from the Schedules tab in group management, or from the Agent's settings.",
    "schedule.paused": "Paused",
    "schedule.pause": "Pause",
    "schedule.resume": "Enable",
    "schedule.byAgent": " · created by the Agent",
    "schedule.agentPrivate": " · Agent private chat",
    "schedule.archivedAgent": "Archived Agent",
    "schedule.archivedGroup": "Archived group",
    "schedule.newSchedule": "New schedule",
    "schedule.nameLabel": "Name",
    "schedule.promptLabel": "Instruction for each run",
    "schedule.intervalLabel": "Interval (minutes)",
    "schedule.memberLabel": "Run as (optional)",
    "schedule.leaderRuns": "Run as the group leader",
    "schedule.cancel": "Cancel",
    "schedule.creating": "Creating…",
    "schedule.create": "Create",
    "schedule.emptyGroup":
      "No schedules yet. Once created, this group receives one piece of work per interval.",
    "schedule.groupIntro":
      "Dispatches work to this group on a fixed interval. Every trigger becomes an ordinary scheduled job and is still bound by the autonomy switch, budget and ownership gates.",
    "schedule.agentIntro":
      "Starts one piece of work in this Agent's private chat on a fixed interval; no group membership is required.",
    "inbox.title": "Human inbox",
    "inbox.subtitle":
      "Paused goals, results, approvals and background work that needs checking in one place; raw tool arguments are never shown.",
    "inbox.refresh": "Refresh",
    "inbox.loading": "Reading pending items…",
    "inbox.empty": "Nothing pending",
    "inbox.emptyHint":
      "Rule-based supervision does not create model calls while idle.",
    "inbox.loadFailed": "Could not load the human inbox",
    "inbox.pending": "Waiting for you",
    "inbox.viewTask": "View task",
    "inbox.viewGoal": "View goal",
    "inbox.reconcile": "Check schedule",
    "inbox.reviewMemory": "Review memory",
    "inbox.openReview": "Open review",
    "inbox.reconcileResume": "Check and resume",
    "inbox.cancelTaskConfirm": "Cancel this task awaiting review?",
    "inbox.taskResumeFailed": "The task resume action failed",
    "inbox.scheduleReconcileFailed": "The schedule check failed",
    "inbox.kindApproval": "Approval",
    "inbox.kindResult": "Result review",
    "inbox.kindTask": "Task review",
    "inbox.kindGoal": "Goal paused",
    "inbox.kindSchedule": "Schedule recovery",
    "inbox.kindMemory": "Memory candidate",
    "common.reset": "Reset",
    "common.revert": "Revert",
    "common.saving": "Saving…",
    "common.saveChanges": "Save changes",
    "agents.edit": "Edit Agent",
    "groupEditor.editAria": "Edit {name}",
    "groupEditor.nameLabel": "Name",
    "groupEditor.leaderLabel": "Leader",
    "groupEditor.unassigned": "Unassigned",
    "groupEditor.leaderHint":
      "The leader must be a current member; clearing it removes the leader.",
    "groupEditor.nameRequired": "The group name cannot be empty.",
    "policy.title": "Tool execution",
    "policy.loading": "Reading…",
    "policy.allowed": "Allowed",
    "policy.denied": "Refused",
    "policy.agentHint":
      "When allowed, this Agent can call Pi's read, write and bash tools. bash has no command allowlist and amounts to the service account's shell access; this is not a sandbox.",
    "policy.groupHint":
      "Inside a group the member Agent must also allow it. The group level can only tighten this, never relax an Agent's refusal.",
    "policy.allowAgent": "Allow this Agent to execute tools",
    "policy.allowGroup": "Allow this group's members to execute tools",
    "policy.cardAria": "Tool permissions for {name}",
    "common.cancel": "Cancel",
    "state.offline": "Offline",
    "state.online": "Online",
    "prefs.title": "Appearance and language",
    "prefs.subtitle": "Theme and interface language, stored on this device",
    "prefs.theme": "Theme",
    "prefs.themeLight": "Light",
    "prefs.themeDark": "Dark",
    "prefs.language": "Interface language",
    "prefs.languageZh": "中文",
    "prefs.languageEn": "English",
    "prefs.note":
      "Switching the language currently covers navigation, the conversation shell and these settings; other pages are still Chinese.",
    "empty.chat": "No messages yet",
    "empty.chatHint": "Send the first message to start",
  },
};

export function translate(
  locale: Locale,
  key: string,
  params?: Record<string, string | number>,
): string {
  const template = messages[locale][key];
  if (template === undefined) return key;
  if (!params) return template;
  return template.replace(/\{(\w+)\}/g, (match, name: string) =>
    name in params ? String(params[name]) : match,
  );
}

// translationKeys is exported for the test that asserts the two dictionaries
// stay in step, so a new key cannot be added to one language only.
export function translationKeys(locale: Locale): string[] {
  return Object.keys(messages[locale]).sort();
}
