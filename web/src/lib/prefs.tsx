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
