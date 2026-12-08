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
