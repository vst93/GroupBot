import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  Activity,
  ArrowDown,
  CalendarClock,
  ArrowLeft,
  ArrowRight,
  Archive,
  Bot,
  Check,
  ChevronDown,
  CircleAlert,
  Command,
  Download,
  Hash,
  Inbox as InboxIcon,
  LoaderCircle,
  Link2,
  LockKeyhole,
  RotateCcw,
  Search,
  Menu,
  MessageCircle,
  MoreHorizontal,
  Plus,
  RefreshCw,
  Send,
  Settings2,
  ShieldCheck,
  Square,
  Sun,
  Moon,
  Users,
  Wifi,
  WifiOff,
  X,
} from "lucide-react";
import {
  api,
  ApiError,
  clearToken,
  hasToken,
  saveToken,
  setUnauthorizedHandler,
} from "../lib/api";
import {
  messageFromEvent,
  useConversationStream,
  useOnlineStatus,
} from "../lib/sse";
import {
  NativeSessionStatus,
  NativeProfileBinding,
  ProfileManager,
  nativeError,
  nativeRequestError,
  nativeSessionSummary,
} from "./NativeChat";
import { ServiceSwitch } from "./ServiceSwitch";
import { GoalsManager } from "./GoalsManager";
import { GroupKnowledge } from "./GroupKnowledge";
import { GroupGovernance } from "./GroupGovernance";
import { HumanInbox } from "./HumanInbox";
import { NativeHistoryPanel } from "./NativeHistoryPanel";
import { ToolPolicyCard } from "./ToolPolicy";
import { MentionTextarea, mentionedAgentIds } from "./MentionTextarea";
import { CopyMessage, MarkdownBlock } from "./MarkdownBlock";
import type { Attachment, ContextRef, MessageSearchHit } from "../lib/types";
import { translate, usePreferences } from "../lib/prefs";
import type { Locale, Theme } from "../lib/prefs";
import { ScheduleManager } from "./ScheduleManager";
import { ScheduleOverview } from "./ScheduleOverview";
import { UsageOverview } from "./UsageOverview";
import { MCPServerManager } from "./MCPServerManager";
import { IMBindings } from "./IMBindings";
import { APITokenManager } from "./APITokenManager";
import type {
  Agent,
  NativeProfile,
  NativeSession,
  NativeHistoryItem,
  NativeMessageDelivery,
  NativeCollaborationAudit,
  ServiceStatus,
  Conversation,
  Event as StreamEvent,
  Goal,
  Group,
  Member,
  Memory,
  Message,
  Model,
  AgentTool,
  NativeModel,
  Run,
  RuntimeEvent,
  Task,
  Workspace,
} from "../lib/types";

type Connection = "connecting" | "live" | "reconnecting" | "offline";
type Section =
  | "chats"
  | "agents"
  | "groups"
  | "schedules"
  | "inbox"
  | "memories"
  | "usage"
  | "settings";
// Tasks and goals are properties of one group, so they live inside the group
// management surface instead of competing with it in the primary rail.
type GroupTab =
  | "overview"
  | "members"
  | "tasks"
  | "goals"
  | "knowledge"
  | "governance"
  | "schedule";
type Modal = "agent" | "group" | "conversation" | null;

// Operation and delivery codes are a closed set from the service, so each maps
// to a dictionary key; an unknown code still gets a readable label.
const operationKeys: Record<string, string> = {
  list_members: "app.op.list_members",
  get_group_state: "app.op.get_group_state",
  list_tasks: "app.op.list_tasks",
  claim_task: "app.op.claim_task",
  update_task: "app.op.update_task",
  register_artifact: "app.op.register_artifact",
};

function nativeCollaborationOperationLabel(
  operation: string,
  t: (key: string, params?: Record<string, string | number>) => string,
) {
  const key = operationKeys[operation];
  return key ? t(key) : t("app.op.unauthorized");
}

// The service names its runtimes in one language, so the client maps the known ids
// to the dictionary and only falls back to the server's own name for an id it does
// not know. Otherwise an English UI would show Chinese runtime names.
function toolLabel(
  tool: { id: string; name: string },
  t: (key: string) => string,
) {
  if (tool.id === "mock") return t("create.toolLocal");
  if (tool.id === "pi-native") return t("create.toolNative");
  return tool.name;
}

function nativeDeliveryLabel(
  delivery: NativeMessageDelivery,
  t: (key: string, params?: Record<string, string | number>) => string,
) {
  if (delivery.exclusion === "native_self_origin")
    return t("app.delivery.selfOrigin");
  if (delivery.exclusion === "not_selected")
    return t("app.delivery.notSelected");
  switch (delivery.state) {
    case "pending":
      return delivery.run_id
        ? t("app.delivery.routed")
        : t("app.delivery.pending");
    case "submitted":
      return t("app.delivery.submitted");
    case "accepted":
      return t("app.delivery.accepted");
    case "settled":
      return t("app.delivery.settled");
    case "unknown":
      return t("app.delivery.unknown");
    default:
      return t("app.delivery.unavailable");
  }
}

const prettyTime = (value: string) => {
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return "";
  return new Intl.DateTimeFormat("zh-CN", {
    hour: "2-digit",
    minute: "2-digit",
  }).format(date);
};
const shortId = (value: string) => value.slice(0, 8);

type ContextTab = "overview" | "runs" | "native" | "workspace";

export function App() {
  const { t, locale, theme, setLocale, setTheme } = usePreferences();
  const [authenticated, setAuthenticated] = useState(hasToken);
  const [token, setToken] = useState("");
  const [loginError, setLoginError] = useState("");
  const [loginPending, setLoginPending] = useState(false);
  const [section, setSection] = useState<Section>(() => {
    const view = new URLSearchParams(location.search).get("view");
    return [
      "agents",
      "groups",
      "schedules",
      "inbox",
      "memories",
      "usage",
      "settings",
    ].includes(view ?? "")
      ? (view as Section)
      : "chats";
  });
  const [groups, setGroups] = useState<Group[]>([]);
  const [agents, setAgents] = useState<Agent[]>([]);
  const [conversations, setConversations] = useState<Conversation[]>([]);
  const [serviceStatus, setServiceStatus] = useState<ServiceStatus>();
  const [profiles, setProfiles] = useState<NativeProfile[]>([]);
  const [nativeSessions, setNativeSessions] = useState<NativeSession[]>([]);
  const [nativeHistory, setNativeHistory] = useState<NativeHistoryItem[]>([]);
  const [nativeHistoryLoading, setNativeHistoryLoading] = useState(false);
  const [nativeHistoryError, setNativeHistoryError] = useState("");
  const [nativeHistoryHasMore, setNativeHistoryHasMore] = useState(false);
  const [nativeHistoryCursor, setNativeHistoryCursor] = useState(0);
  const [nativeLoading, setNativeLoading] = useState(false);
  const [nativeLoadError, setNativeLoadError] = useState("");
  const [nativeDeliveries, setNativeDeliveries] = useState<
    NativeMessageDelivery[]
  >([]);
  const [nativeDeliveryLoading, setNativeDeliveryLoading] = useState(false);
  const [nativeDeliveryError, setNativeDeliveryError] = useState("");
  const [nativeDeliveryHasMore, setNativeDeliveryHasMore] = useState(false);
  const [nativeDeliveryCursor, setNativeDeliveryCursor] = useState(0);
  const [nativeDeliveryVisibleCount, setNativeDeliveryVisibleCount] =
    useState(12);
  const [nativeAuditItems, setNativeAuditItems] = useState<
    NativeCollaborationAudit[]
  >([]);
  const [nativeAuditLoading, setNativeAuditLoading] = useState(false);
  const [nativeAuditError, setNativeAuditError] = useState("");
  const [nativeAuditHasMore, setNativeAuditHasMore] = useState(false);
  const [nativeAuditCursor, setNativeAuditCursor] = useState(0);
  // Unread counts are Owner-level and server-derived. A badge clears only when
  // the Owner actually reaches the messages, never because a tab happens to be
  // open in the background.
  const [unread, setUnread] = useState<Record<string, number>>({});
  // The message being quoted, if any. Cleared on send and on conversation
  // switch so a quote can never leak into the next message by accident.
  const [replyTo, setReplyTo] = useState<Message | null>(null);
  // Cross-conversation excerpts the Owner explicitly picked. Only ids travel to
  // the server, which reads the text, so a client cannot inject arbitrary
  // "context" into a prompt.
  const [contextRefs, setContextRefs] = useState<ContextRef[]>([]);
  const [refPickerOpen, setRefPickerOpen] = useState(false);
  const [refQuery, setRefQuery] = useState("");
  const [refResults, setRefResults] = useState<MessageSearchHit[]>([]);
  const [refSearching, setRefSearching] = useState(false);
  const [pendingAttachments, setPendingAttachments] = useState<Attachment[]>(
    [],
  );
  const [attachmentError, setAttachmentError] = useState("");
  const [groupMembers, setGroupMembers] = useState<Member[]>([]);
  const [groupMembersLoading, setGroupMembersLoading] = useState(false);
  const [groupMembersError, setGroupMembersError] = useState("");
  const nativeRequest = useRef(0);
  const nativeDeliveryRequest = useRef(0);
  const nativeAuditRequest = useRef(0);
  const [models, setModels] = useState<Model[]>([]);
  const [tools, setTools] = useState<AgentTool[]>([]);
  const [activeId, setActiveId] = useState(
    () => new URLSearchParams(location.search).get("conversation") ?? "",
  );
  const [messages, setMessages] = useState<Message[]>([]);
  const [loadingOlder, setLoadingOlder] = useState(false);
  const [hasOlder, setHasOlder] = useState(false);
  const [draft, setDraft] = useState("");
  const [searchQuery, setSearchQuery] = useState("");
  const [loading, setLoading] = useState(true);
  const [loadingMessages, setLoadingMessages] = useState(false);
  const [pageError, setPageError] = useState("");
  const [messageError, setMessageError] = useState("");
  const [connection, setConnection] = useState<Connection>(
    navigator.onLine ? "connecting" : "offline",
  );
  const [online, setOnline] = useState(navigator.onLine);
  const [streamStart, setStreamStart] = useState<{
    conversation: string;
    cursor: number;
  }>();
  const [previewTruncated, setPreviewTruncated] = useState<
    Record<string, boolean>
  >({});
  const [runs, setRuns] = useState<Run[]>([]);
  const [streamingText, setStreamingText] = useState<Record<string, string>>(
    {},
  );
  const [modal, setModalState] = useState<Modal>(null);
  const modalTrigger = useRef<HTMLElement | null>(null);
  const setModal = useCallback((next: Modal) => {
    if (next && !modalTrigger.current)
      modalTrigger.current = document.activeElement as HTMLElement;
    setModalState(next);
    if (!next) {
      const trigger = modalTrigger.current;
      modalTrigger.current = null;
      window.setTimeout(() => {
        if (trigger?.isConnected) trigger.focus();
      }, 0);
    }
  }, []);
  const [sending, setSending] = useState(false);
  const [notice, setNotice] = useState("");
  // The notice bar used to decide its tone by substring-matching the Chinese
  // copy, which breaks as soon as the copy is translated. The tone is explicit.
  const [noticeTone, setNoticeTone] = useState<"" | "warning">("");
  // Setting the text and the tone separately let a warning style outlive the
  // message that caused it, so they are set together.
  const notify = useCallback((text: string, tone: "" | "warning" = "") => {
    setNotice(text);
    setNoticeTone(tone);
  }, []);
  // Wide layouts show the detail rail by default; narrow layouts start closed
  // because there the panel is an overlay drawer, not a column.
  const [contextOpen, setContextOpen] = useState(() =>
    typeof window !== "undefined" && typeof window.matchMedia === "function"
      ? !window.matchMedia("(max-width: 1080px)").matches
      : true,
  );
  // The detail panel is tabbed so run/delivery bookkeeping cannot push the
  // conversation out of the way; the chat column stays the only scroll owner.
  const [contextTab, setContextTab] = useState<ContextTab>("overview");
  const [selectedGroup, setSelectedGroup] = useState("");
  const [managementGroupId, setManagementGroupId] = useState("");
  // Which sub-surface of group management a deep link should open.
  const [managementGroupTab, setManagementGroupTab] =
    useState<GroupTab>("overview");
  const [selectedAgent, setSelectedAgent] = useState("");
  // A Human Inbox memory candidate deep-links to its exact scope instead of
  // dropping the Owner on the default global tab.
  const [memoryFocus, setMemoryFocus] = useState<{
    scope: string;
    id: string;
  } | null>(null);
  const [mobileNav, setMobileNav] = useState(false);
  const [installPrompt, setInstallPrompt] =
    useState<BeforeInstallPromptEvent | null>(null);
  const [deferredMessage, setDeferredMessage] = useState("");
  const listEndRef = useRef<HTMLDivElement>(null);
  // The mention composer owns the textarea ref; focus is forwarded by id so the
  // empty state and the deferred-message button still reach the same field.
  const focusComposer = () =>
    document.getElementById("composer-input")?.focus();
  const searchRef = useRef<HTMLInputElement>(null);
  const idempotencyRef = useRef<
    | { key: string; content: string; conversation: string; mentions: string[] }
    | undefined
  >(undefined);
  const activeRef = useRef(activeId);
  activeRef.current = activeId;
  const lastCursor = useRef(0);
  const messageMap = useRef(new Map<string, Message>());
  const messageRequest = useRef(0);

  useOnlineStatus((value) => {
    setOnline(value);
    if (value) {
      notify(t("offline.replaying"));
      if (activeRef.current) {
        void refreshMessages(activeRef.current);
        if (nativeConversation) void refreshNative(activeRef.current);
      }
    }
  });

  useEffect(() => {
    if (!authenticated) return;
    const url = new URL(location.href);
    if (activeId) url.searchParams.set("conversation", activeId);
    else url.searchParams.delete("conversation");
    if (section !== "chats") url.searchParams.set("view", section);
    else url.searchParams.delete("view");
    history.replaceState(null, "", url);
  }, [activeId, section, authenticated]);
  useEffect(() => {
    if (online && connection === "live")
      setNotice((value) =>
        value.startsWith(t("offline.recovered")) ? "" : value,
      );
  }, [online, connection, notice]);
  useEffect(() => {
    const onShortcut = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        if (modal) setModal(null);
        else if (mobileNav) setMobileNav(false);
        else if (section !== "chats") setSection("chats");
        return;
      }
      if (!(event.metaKey || event.ctrlKey) || event.altKey) return;
      const target = event.target as HTMLElement | null;
      if (
        target &&
        ["INPUT", "TEXTAREA", "SELECT"].includes(target.tagName) &&
        event.key.toLowerCase() !== "j"
      )
        return;
      const key = event.key.toLowerCase();
      const sections: Record<string, Section> = {
        "1": "chats",
        "2": "agents",
        "3": "groups",
        "4": "schedules",
        "5": "inbox",
        "6": "memories",
        "7": "settings",
      };
      if (sections[key]) {
        event.preventDefault();
        setSection(sections[key]);
        setMobileNav(false);
      } else if (key === "j") {
        event.preventDefault();
        setModal("conversation");
      } else if (key === "k") {
        event.preventDefault();
        setSection("chats");
        window.setTimeout(() => searchRef.current?.focus(), 0);
      }
    };
    window.addEventListener("keydown", onShortcut);
    return () => window.removeEventListener("keydown", onShortcut);
  }, [mobileNav, modal, section]);

  useEffect(() => {
    setUnauthorizedHandler(() => {
      clearToken();
      setAuthenticated(false);
      setLoginError(t("login.invalidCredential"));
    });
    const capture = (event: globalThis.Event) => {
      const prompt = event as BeforeInstallPromptEvent;
      if (typeof prompt.prompt === "function") {
        event.preventDefault();
        setInstallPrompt(prompt);
      }
    };
    window.addEventListener("beforeinstallprompt", capture);
    return () => window.removeEventListener("beforeinstallprompt", capture);
  }, []);

  const loadWorkspace = useCallback(async () => {
    setLoading(true);
    setPageError("");
    try {
      const [
        nextGroups,
        nextAgents,
        nextConversations,
        nextModels,
        nextTools,
        nextStatus,
      ] = await Promise.all([
        api.groups(),
        api.agents(),
        api.conversations(),
        api.models(),
        api.tools(),
        api.status(),
      ]);
      setServiceStatus(nextStatus);
      setProfiles(nextStatus.native_development ? await api.profiles() : []);
      setGroups(nextGroups);
      setAgents(nextAgents);
      setConversations(nextConversations);
      setModels(nextModels);
      setTools(nextTools);
      setActiveId((current) =>
        current && nextConversations.some((item) => item.id === current)
          ? current
          : (nextConversations[0]?.id ?? ""),
      );
    } catch (error) {
      setPageError(
        error instanceof Error ? error.message : t("app.workspaceLoadFailed"),
      );
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    if (authenticated) void loadWorkspace();
  }, [authenticated, loadWorkspace]);

  const archiveResource = useCallback(
    async (kind: "agent" | "group" | "conversation", id: string) => {
      const labels = {
        agent: t("app.kindAgent"),
        group: t("app.kindGroup"),
        conversation: t("app.kindConversation"),
      };
      if (!window.confirm(t("app.archiveConfirm", { kind: labels[kind] })))
        return;
      try {
        if (kind === "agent") await api.archiveAgent(id);
        else if (kind === "group") await api.archiveGroup(id);
        else await api.archiveConversation(id);
        await loadWorkspace();
        notify(t("notice.archived", { kind: labels[kind] }));
      } catch (error) {
        setPageError(
          error instanceof Error
            ? error.message
            : t("notice.archiveFailed", { kind: labels[kind] }),
        );
      }
    },
    [loadWorkspace],
  );

  const active = useMemo(
    () => conversations.find((item) => item.id === activeId),
    [activeId, conversations],
  );
  const activeAgent = useMemo(
    () => agents.find((item) => item.id === active?.agent_id),
    [active, agents],
  );
  const activeGroup = useMemo(
    () => groups.find((item) => item.id === active?.group_id),
    [active, groups],
  );
  const activeRuns = useMemo(
    () => runs.filter((run) => run.conversation_id === activeId),
    [runs, activeId],
  );
  const nativeDeliveryGroups = useMemo(() => {
    const bySequence = new Map<number, NativeMessageDelivery[]>();
    for (const delivery of nativeDeliveries) {
      const group = bySequence.get(delivery.conversation_sequence) ?? [];
      group.push(delivery);
      bySequence.set(delivery.conversation_sequence, group);
    }
    return [...bySequence.entries()]
      .sort(([left], [right]) => right - left)
      .map(([sequence, items]) => ({ sequence, items }));
  }, [nativeDeliveries]);
  const isNative = activeAgent?.runtime === "pi-native";
  const isACP = activeAgent?.runtime === "acp";
  const nativeGroupConversation = Boolean(activeGroup?.native);
  const nativeConversation = isNative || nativeGroupConversation;
  const historyConversation = nativeConversation || isACP;
  const currentNativeSession = [...nativeSessions]
    .reverse()
    .find((item) => item.state !== "retired");
  const nativeBlocked =
    nativeConversation &&
    (!serviceStatus?.native_chat_ready ||
      serviceStatus?.native_execution_blocked ||
      Boolean(nativeLoadError) ||
      (isNative &&
        ((nativeLoading && !currentNativeSession) ||
          (!currentNativeSession &&
            !nativeSessions.some((s) => s.state === "retired")) ||
          (currentNativeSession &&
            ["degraded", "quarantined"].includes(
              currentNativeSession.state,
            )))) ||
      (nativeGroupConversation &&
        (nativeLoading ||
          groupMembersLoading ||
          Boolean(groupMembersError) ||
          nativeSessions.some((s) =>
            ["degraded", "quarantined"].includes(s.state),
          ))));
  const refreshNativeDeliveries = useCallback(
    async (conversationId: string) => {
      const request = ++nativeDeliveryRequest.current;
      const latestSequence = Math.max(
        0,
        ...[...messageMap.current.values()].map((message) => message.seq),
      );
      const after = Math.max(0, latestSequence - 199);
      setNativeDeliveryLoading(true);
      try {
        const page = await api.nativeDeliveries(conversationId, after, 199);
        if (
          activeRef.current !== conversationId ||
          nativeDeliveryRequest.current !== request
        )
          return;
        setNativeDeliveries(page.items);
        setNativeDeliveryHasMore(page.has_more);
        setNativeDeliveryCursor(page.next_cursor);
        setNativeDeliveryError("");
      } catch (error) {
        if (
          activeRef.current === conversationId &&
          nativeDeliveryRequest.current === request
        )
          setNativeDeliveryError(
            error instanceof Error
              ? error.message
              : t("app.deliveryLoadFailed"),
          );
      } finally {
        if (
          activeRef.current === conversationId &&
          nativeDeliveryRequest.current === request
        )
          setNativeDeliveryLoading(false);
      }
    },
    [],
  );
  const loadMoreNativeDeliveries = useCallback(
    async (conversationId: string) => {
      const request = ++nativeDeliveryRequest.current;
      setNativeDeliveryLoading(true);
      try {
        const page = await api.nativeDeliveries(
          conversationId,
          nativeDeliveryCursor,
          199,
        );
        if (
          activeRef.current !== conversationId ||
          nativeDeliveryRequest.current !== request
        )
          return;
        setNativeDeliveries((current) => {
          const byKey = new Map(
            current.map((item) => [
              `${item.event_id}:${item.session_id}`,
              item,
            ]),
          );
          for (const item of page.items)
            byKey.set(`${item.event_id}:${item.session_id}`, item);
          return [...byKey.values()].sort(
            (left, right) =>
              left.conversation_sequence - right.conversation_sequence,
          );
        });
        setNativeDeliveryHasMore(page.has_more);
        setNativeDeliveryCursor(page.next_cursor);
        setNativeDeliveryVisibleCount((count) => count + 12);
        setNativeDeliveryError("");
      } catch (error) {
        if (
          activeRef.current === conversationId &&
          nativeDeliveryRequest.current === request
        )
          setNativeDeliveryError(
            error instanceof Error
              ? error.message
              : t("app.deliveryMoreFailed"),
          );
      } finally {
        if (
          activeRef.current === conversationId &&
          nativeDeliveryRequest.current === request
        )
          setNativeDeliveryLoading(false);
      }
    },
    [nativeDeliveryCursor],
  );
  const refreshNativeAudit = useCallback(
    async (groupId: string) => {
      const request = ++nativeAuditRequest.current;
      setNativeAuditLoading(true);
      try {
        const page = await api.nativeCollaborationAudit(groupId, 0, 50);
        if (
          activeRef.current !== activeId ||
          nativeAuditRequest.current !== request
        )
          return;
        setNativeAuditItems(page.items);
        setNativeAuditCursor(page.next_cursor);
        setNativeAuditHasMore(page.has_more);
        setNativeAuditError("");
      } catch (error) {
        if (
          activeRef.current === activeId &&
          nativeAuditRequest.current === request
        )
          setNativeAuditError(
            error instanceof Error ? error.message : t("app.auditLoadFailed"),
          );
      } finally {
        if (
          activeRef.current === activeId &&
          nativeAuditRequest.current === request
        )
          setNativeAuditLoading(false);
      }
    },
    [activeId],
  );
  const loadMoreNativeAudit = useCallback(
    async (groupId: string) => {
      const request = ++nativeAuditRequest.current;
      setNativeAuditLoading(true);
      try {
        const page = await api.nativeCollaborationAudit(
          groupId,
          nativeAuditCursor,
          50,
        );
        if (
          activeRef.current !== activeId ||
          nativeAuditRequest.current !== request
        )
          return;
        setNativeAuditItems((current) => [...current, ...page.items]);
        setNativeAuditCursor(page.next_cursor);
        setNativeAuditHasMore(page.has_more);
        setNativeAuditError("");
      } catch (error) {
        if (
          activeRef.current === activeId &&
          nativeAuditRequest.current === request
        )
          setNativeAuditError(
            error instanceof Error ? error.message : t("app.auditMoreFailed"),
          );
      } finally {
        if (
          activeRef.current === activeId &&
          nativeAuditRequest.current === request
        )
          setNativeAuditLoading(false);
      }
    },
    [activeId, nativeAuditCursor],
  );
  const refreshNativeHistory = useCallback(
    async (conversationId: string, after = 0, append = false) => {
      setNativeHistoryLoading(true);
      try {
        const page = await api.nativeHistory(conversationId, after, 100);
        if (activeRef.current !== conversationId) return;
        setNativeHistory((current) =>
          append ? [...current, ...page.items] : page.items,
        );
        setNativeHistoryCursor(page.next_cursor);
        setNativeHistoryHasMore(page.has_more);
        setNativeHistoryError("");
      } catch (error) {
        if (activeRef.current === conversationId)
          setNativeHistoryError(
            error instanceof Error ? error.message : t("app.historyLoadFailed"),
          );
      } finally {
        if (activeRef.current === conversationId)
          setNativeHistoryLoading(false);
      }
    },
    [],
  );
  const refreshNative = useCallback(
    async (conversationId: string) => {
      const request = ++nativeRequest.current;
      setNativeLoading(true);
      try {
        const [sessions, status] = await Promise.all([
          api.nativeSessions(conversationId),
          api.status(),
        ]);
        if (
          activeRef.current === conversationId &&
          nativeRequest.current === request
        ) {
          setNativeSessions(sessions);
          setServiceStatus(status);
          setNativeLoadError("");
          if (nativeGroupConversation) {
            void refreshNativeDeliveries(conversationId);
            if (activeGroup?.id) void refreshNativeAudit(activeGroup.id);
          }
        }
      } catch (e) {
        if (
          activeRef.current === conversationId &&
          nativeRequest.current === request
        )
          setNativeLoadError(
            e instanceof Error ? e.message : t("app.statusLoadFailed"),
          );
      } finally {
        if (
          activeRef.current === conversationId &&
          nativeRequest.current === request
        )
          setNativeLoading(false);
      }
    },
    [
      activeGroup?.id,
      nativeGroupConversation,
      refreshNativeAudit,
      refreshNativeDeliveries,
    ],
  );
  useEffect(() => {
    nativeRequest.current++;
    nativeDeliveryRequest.current++;
    nativeAuditRequest.current++;
    setNativeSessions([]);
    setNativeHistory([]);
    setNativeHistoryCursor(0);
    setNativeHistoryHasMore(false);
    setNativeHistoryError("");
    setNativeDeliveries([]);
    setNativeDeliveryError("");
    setNativeDeliveryHasMore(false);
    setNativeDeliveryCursor(0);
    setNativeDeliveryVisibleCount(12);
    setNativeAuditItems([]);
    setNativeAuditError("");
    setNativeAuditHasMore(false);
    setNativeAuditCursor(0);
    setNativeAuditLoading(false);
    setNativeLoadError("");
    setNativeLoading(false);
    setNativeDeliveryLoading(false);
    if (historyConversation && activeId) {
      if (nativeConversation) void refreshNative(activeId);
      void refreshNativeHistory(activeId);
    }
  }, [
    activeId,
    historyConversation,
    nativeConversation,
    refreshNative,
    refreshNativeHistory,
  ]);
  useEffect(() => {
    setPendingAttachments([]);
    setAttachmentError("");
    setReplyTo(null);
    setContextRefs([]);
    setRefPickerOpen(false);
  }, [activeId]);
  useEffect(() => {
    let current = true;
    setGroupMembers([]);
    setGroupMembersError("");
    if (!nativeGroupConversation || !activeGroup) {
      setGroupMembersLoading(false);
      return () => {
        current = false;
      };
    }
    setGroupMembersLoading(true);
    void api
      .members(activeGroup.id)
      .then((members) => {
        if (current)
          setGroupMembers(members.filter((member) => !member.archived));
      })
      .catch((error) => {
        if (current)
          setGroupMembersError(
            error instanceof Error ? error.message : t("app.membersLoadFailed"),
          );
      })
      .finally(() => {
        if (current) setGroupMembersLoading(false);
      });
    return () => {
      current = false;
    };
  }, [activeGroup?.id, nativeGroupConversation]);
  // A different conversation can quarantine shared native resources. Refresh
  // only while this conversation has queued/active work; no model heartbeat.
  const latestMessageSequence = messages[messages.length - 1]?.seq ?? 0;
  useEffect(() => {
    if (nativeGroupConversation && activeId && latestMessageSequence > 0)
      void refreshNativeDeliveries(activeId);
  }, [
    activeId,
    latestMessageSequence,
    nativeGroupConversation,
    refreshNativeDeliveries,
  ]);
  useEffect(() => {
    if (
      !nativeConversation ||
      !activeId ||
      (!activeRuns.some((r) => ["queued", "running"].includes(r.status)) &&
        currentNativeSession?.state !== "busy")
    )
      return;
    const timer = window.setInterval(() => void refreshNative(activeId), 3000);
    return () => window.clearInterval(timer);
  }, [
    activeId,
    nativeConversation,
    activeRuns,
    currentNativeSession?.state,
    refreshNative,
  ]);
  const refreshProfiles = useCallback(async () => {
    setProfiles(await api.profiles());
  }, []);
  const refreshMessages = useCallback(
    async (conversationId: string) => {
      const request = ++messageRequest.current;
      try {
        const page = await api.messages(conversationId, "latest");
        if (
          activeRef.current !== conversationId ||
          messageRequest.current !== request
        )
          return;
        setMessageError("");
        setHasOlder(page.items.length === 200);
        setMessages((current) => {
          const byId = new Map(current.map((message) => [message.id, message]));
          for (const message of page.items) byId.set(message.id, message);
          messageMap.current = byId;
          return [...byId.values()].sort((a, b) => a.seq - b.seq);
        });
      } catch (error) {
        if (
          activeRef.current === conversationId &&
          messageRequest.current === request
        )
          setMessageError(t("chat.syncFailed"));
      }
    },
    [t],
  );

  const streamEvent = useCallback(
    (event: StreamEvent) => {
      if (event.conversation_id !== activeRef.current) return;
      if (
        nativeConversation &&
        [
          "native.session",
          "native.profile_changed",
          "native.delivery",
          "run.started",
          "run.queued",
          "run.cancelled",
          "run.interrupted",
        ].includes(event.type)
      )
        void refreshNative(event.conversation_id);
      if (
        historyConversation &&
        [
          "native.session",
          "native.profile_changed",
          "run.queued",
          "run.started",
          "run.completed",
          "run.failed",
          "run.cancelled",
          "run.interrupted",
        ].includes(event.type)
      )
        void refreshNativeHistory(event.conversation_id);
      if (event.cursor <= lastCursor.current) return;
      lastCursor.current = event.cursor;
      let data: RuntimeEvent;
      try {
        data =
          typeof event.data === "string"
            ? (JSON.parse(event.data) as RuntimeEvent)
            : (event.data as RuntimeEvent);
      } catch {
        return;
      }
      if (event.type === "native.tool_refused") {
        // The reply still stands; only the refused tool is advisory. Show it
        // without turning the conversation into an error state.
        notify(
          t("notice.toolRefused", {
            tool:
              typeof data.tool === "string"
                ? data.tool
                : t("notice.toolUnknown"),
          }),
        );
        return;
      }
      if (event.type === "message.created") {
        const message = messageFromEvent(data, event.conversation_id);
        if (message) {
          messageMap.current.set(message.id, message);
          setMessages(
            [...messageMap.current.values()].sort((a, b) => a.seq - b.seq),
          );
        }
      } else if (event.type.startsWith("run.")) {
        const runId = data.run_id ?? data.id;
        if (!runId) return;
        if (event.type === "run.delta" && typeof data.text === "string") {
          setStreamingText((current) => ({
            ...current,
            [runId]: (current[runId] ?? "") + data.text,
          }));
        }
        if (
          [
            "run.completed",
            "run.failed",
            "run.cancelled",
            "run.interrupted",
          ].includes(event.type)
        ) {
          setStreamingText((current) => {
            const next = { ...current };
            delete next[runId];
            return next;
          });
        }
        setRuns((current) => {
          const existing = current.find((run) => run.id === runId);
          const next: Run = {
            ...(existing ?? {
              id: runId,
              conversation_id: event.conversation_id,
              agent_id: data.agent_id ?? "",
              status: "queued",
            }),
            status:
              event.type === "run.delta" || event.type === "run.started"
                ? "running"
                : event.type === "run.queued"
                  ? "queued"
                  : event.type.slice("run.".length),
            error_code: data.error_code ?? existing?.error_code,
          };
          return [...current.filter((run) => run.id !== runId), next];
        });
        if (
          event.type === "run.completed" ||
          event.type === "run.failed" ||
          event.type === "run.cancelled" ||
          event.type === "run.interrupted"
        ) {
          void refreshMessages(event.conversation_id);
        }
      }
    },
    [
      historyConversation,
      nativeConversation,
      refreshNative,
      refreshNativeHistory,
      refreshMessages,
    ],
  );

  const loadOlderMessages = useCallback(async () => {
    const oldest = messages[0]?.seq;
    const scroller = document.querySelector<HTMLElement>(".message-scroll");
    if (
      !activeId ||
      !hasOlder ||
      loadingOlder ||
      oldest === undefined ||
      !scroller
    )
      return;
    setLoadingOlder(true);
    const oldHeight = scroller.scrollHeight;
    try {
      const page = await api.messages(activeId, oldest);
      if (activeRef.current !== activeId) return;
      setMessages((current) => {
        const byId = new Map(
          page.items.map((message) => [message.id, message]),
        );
        for (const message of current) byId.set(message.id, message);
        messageMap.current = byId;
        return [...byId.values()].sort((a, b) => a.seq - b.seq);
      });
      setHasOlder(page.items.length === 200);
      requestAnimationFrame(() => {
        scroller.scrollTop += scroller.scrollHeight - oldHeight;
      });
    } catch (error) {
      setPageError(
        error instanceof Error ? error.message : t("app.olderMessagesFailed"),
      );
    } finally {
      setLoadingOlder(false);
    }
  }, [activeId, hasOlder, loadingOlder, messages]);

  useEffect(() => {
    setMessages([]);
    setHasOlder(false);
    messageMap.current.clear();
    lastCursor.current = 0;
    setRuns([]);
    setStreamingText({});
    setStreamStart(undefined);
    setPreviewTruncated({});
    setDraft("");
    setDeferredMessage("");
    setPageError("");
    setMessageError("");
    if (!activeId) return;
    let current = true;
    setLoadingMessages(true);
    void Promise.all([refreshMessages(activeId), api.runState(activeId)])
      .then(([, snapshot]) => {
        if (current) {
          lastCursor.current = snapshot.cursor ?? 0;
          setRuns(snapshot.runs ?? []);
          setStreamingText(snapshot.previews ?? {});
          setPreviewTruncated(snapshot.preview_truncated ?? {});
          setStreamStart({
            conversation: activeId,
            cursor: snapshot.cursor ?? 0,
          });
          // Fetch messages after the snapshot boundary; events after cursor are replayed.
          void refreshMessages(activeId);
        }
        if (!current) return;
      })
      .catch((error) => {
        if (current)
          setPageError(
            error instanceof Error
              ? error.message
              : t("app.conversationLoadFailed"),
          );
      })
      .finally(() => {
        if (current) setLoadingMessages(false);
      });
    return () => {
      current = false;
    };
  }, [activeId, refreshMessages]);

  useEffect(() => {
    const scroller = document.querySelector<HTMLElement>(".message-scroll");
    if (scroller) scroller.scrollTop = scroller.scrollHeight;
  }, [messages, activeRuns.length]);

  useConversationStream(
    streamStart?.conversation === activeId ? activeId : undefined,
    streamStart?.cursor ?? 0,
    {
      onEvent: streamEvent,
      onState: (state) => {
        setConnection(state);
        if (state === "live" && activeId) {
          void refreshMessages(activeId);
          if (nativeConversation) void refreshNative(activeId);
        }
        if (state === "live" && notice.startsWith(t("offline.recovered")))
          setNotice("");
      },
    },
  );

  const login = async (event: React.FormEvent) => {
    event.preventDefault();
    setLoginPending(true);
    setLoginError("");
    saveToken(token);
    try {
      await api.status();
      setAuthenticated(true);
      setToken("");
    } catch (error) {
      clearToken();
      setLoginError(
        error instanceof Error ? error.message : t("app.tokenFailed"),
      );
    } finally {
      setLoginPending(false);
    }
  };

  const selectConversation = (id: string) => {
    setActiveId(id);
    setSection("chats");
    setMobileNav(false);
    setNotice("");
    // Opening a conversation is the Owner reading it. The server keeps the
    // cursor monotonic, so a stale tab cannot un-read newer messages.
    void markConversationRead(id);
  };

  const createConversation = async (agentId: string, title: string) => {
    const conversation = await api.createConversation({
      agent_id: agentId,
      title,
    });
    setConversations((current) => [conversation, ...current]);
    selectConversation(conversation.id);
    setModal(null);
  };

  const createThread = async (groupId: string, title: string) => {
    const conversation = await api.createThread(groupId, title);
    setConversations((current) => [conversation, ...current]);
    selectConversation(conversation.id);
    setModal(null);
  };

  const submitMessage = async (event?: React.FormEvent) => {
    event?.preventDefault();
    const content = draft.trim();
    if (!content || !active || sending || nativeBlocked) return;
    // Mentioned members are read back out of the text, so deleting an "@Name"
    // always removes the recipient instead of leaving a hidden selection.
    const mentions = nativeGroupConversation ? groupMentions : [];
    if (nativeConversation && content.startsWith("/")) {
      setPageError(t("app.slashRefused"));
      return;
    }
    if (!online) {
      setDeferredMessage(content);
      notify(t("offline.sendRefused"), "warning");
      return;
    }
    if (
      idempotencyRef.current &&
      (idempotencyRef.current.content !== content ||
        idempotencyRef.current.conversation !== active.id ||
        idempotencyRef.current.mentions.join("\\0") !==
          [...groupMentions].sort().join("\\0"))
    ) {
      setPageError(t("app.previousUnconfirmed"));
      return;
    }
    if (!idempotencyRef.current)
      idempotencyRef.current = {
        key: crypto.randomUUID(),
        content,
        conversation: active.id,
        mentions: [...groupMentions].sort(),
      };
    const key = idempotencyRef.current.key;
    setSending(true);
    setPageError("");
    try {
      const result = await api.send(
        active.id,
        content,
        mentions,
        key,
        pendingAttachments.map((item) => item.id),
        replyTo?.id ?? "",
        contextRefs,
      );
      idempotencyRef.current = undefined;
      if (activeRef.current !== active.id) return;
      setDraft("");
      setDeferredMessage("");
      setPendingAttachments([]);
      setReplyTo(null);
      setContextRefs([]);
      setRuns((current) => [
        ...current.filter(
          (run) => !result.runs.some((next) => next.id === run.id),
        ),
        ...result.runs.map(
          (run) => current.find((item) => item.id === run.id) ?? run,
        ),
      ]);
      setMessages((current) => {
        const next = new Map(current.map((message) => [message.id, message]));
        next.set(result.message.id, result.message);
        messageMap.current = next;
        return [...next.values()].sort((a, b) => a.seq - b.seq);
      });
      setNotice("");
      void refreshMessages(active.id);
    } catch (error) {
      if (
        error instanceof ApiError &&
        (error.status === 0 || error.status >= 500)
      ) {
        if (activeRef.current === active.id)
          notify(t("notice.sendUnconfirmed"), "warning");
      } else {
        idempotencyRef.current = undefined;
        if (activeRef.current === active.id)
          setPageError(
            error instanceof Error ? error.message : t("app.sendFailed"),
          );
      }
    } finally {
      setSending(false);
    }
  };

  const cancelRun = async (run: Run) => {
    try {
      const cancelled = await api.cancel(run.id);
      if (activeRef.current !== run.conversation_id) return;
      setRuns((current) =>
        current.map((item) =>
          item.id === run.id ? { ...item, status: cancelled.status } : item,
        ),
      );
      if (nativeConversation) void refreshNative(run.conversation_id);
    } catch (error) {
      if (activeRef.current === run.conversation_id)
        setPageError(
          error instanceof Error ? error.message : t("app.stopFailed"),
        );
    }
  };

  const refreshUnread = useCallback(async () => {
    try {
      const page = await api.unread();
      const next: Record<string, number> = {};
      for (const item of page.items) {
        if (item.unread > 0) next[item.conversation_id] = item.unread;
      }
      setUnread(next);
    } catch {
      // A failed badge must not block the conversation view.
    }
  }, []);

  // Marking read is explicit: it happens when the Owner opens or sends in a
  // conversation, not on every render.
  const markConversationRead = useCallback(async (conversationId: string) => {
    try {
      await api.markRead(conversationId);
      setUnread((current) => {
        if (!(conversationId in current)) return current;
        const next = { ...current };
        delete next[conversationId];
        return next;
      });
    } catch {
      // The badge stays until the server confirms; it is never cleared locally.
    }
  }, []);

  useEffect(() => {
    void refreshUnread();
  }, [refreshUnread, conversations.length]);

  // Referencing another conversation starts from the Owner's own search, so a
  // message can only be picked from conversations they already own.
  const searchRefs = useCallback(async (query: string) => {
    setRefQuery(query);
    if (query.trim().length < 2) {
      setRefResults([]);
      return;
    }
    setRefSearching(true);
    try {
      const page = await api.searchMessages(query, 20);
      setRefResults(
        page.items.filter((hit) => hit.conversation_id !== activeId),
      );
    } catch {
      setRefResults([]);
    } finally {
      setRefSearching(false);
    }
  }, []);

  const attachFiles = async (files: FileList) => {
    if (!active) return;
    setAttachmentError("");
    const room = 5 - pendingAttachments.length;
    if (room <= 0) {
      setAttachmentError(t("app.tooManyAttachments"));
      return;
    }
    const chosen = Array.from(files).slice(0, room);
    const uploaded: Attachment[] = [];
    for (const file of chosen) {
      if (file.size > 8 * 1024 * 1024) {
        setAttachmentError(t("app.fileTooLarge", { name: file.name }));
        continue;
      }
      try {
        uploaded.push(await api.uploadAttachment(active.id, file));
      } catch (error) {
        setAttachmentError(
          error instanceof Error
            ? error.message
            : t("app.uploadFailed", { name: file.name }),
        );
      }
    }
    if (uploaded.length)
      setPendingAttachments((current) => [...current, ...uploaded]);
  };

  const retryRun = async (run: Run) => {
    try {
      const queued = await api.retryRun(run.id);
      if (activeRef.current !== run.conversation_id) return;
      setRuns((current) =>
        current.map((item) =>
          item.id === run.id
            ? { ...item, status: queued.status, error_code: null }
            : item,
        ),
      );
      setPageError("");
    } catch (error) {
      if (activeRef.current === run.conversation_id)
        setPageError(
          error instanceof Error ? error.message : t("app.retryRefused"),
        );
    }
  };

  const signOut = () => {
    clearToken();
    setAuthenticated(false);
    setConversations([]);
    setGroups([]);
    setAgents([]);
    setMessages([]);
    activeRef.current = "";
    idempotencyRef.current = undefined;
    setActiveId("");
  };

  const handleInstall = async () => {
    if (!installPrompt) return;
    await installPrompt.prompt();
    setInstallPrompt(null);
  };

  const shownRuns = activeRuns.filter((run) =>
    [
      "queued",
      "running",
      "cancelling",
      "interrupted",
      "failed",
      "cancelled",
    ].includes(run.status),
  );
  const normalizedQuery = searchQuery.trim().toLocaleLowerCase();
  const [messageHits, setMessageHits] = useState<MessageSearchHit[]>([]);
  const [hitsLoading, setHitsLoading] = useState(false);
  const [hitsError, setHitsError] = useState("");
  useEffect(() => {
    const query = searchQuery.trim();
    if (query.length < 1) {
      setMessageHits([]);
      setHitsError("");
      return;
    }
    let current = true;
    const timer = window.setTimeout(() => {
      setHitsLoading(true);
      void api
        .searchMessages(query, 20)
        .then((page) => {
          if (!current) return;
          setMessageHits(page.items);
          setHitsError("");
        })
        .catch((error) => {
          if (!current) return;
          setMessageHits([]);
          setHitsError(
            error instanceof Error ? error.message : t("app.searchFailed"),
          );
        })
        .finally(() => {
          if (current) setHitsLoading(false);
        });
    }, 220);
    return () => {
      current = false;
      window.clearTimeout(timer);
    };
  }, [searchQuery]);
  const visibleConversations = conversations.filter((conversation) => {
    if (!normalizedQuery) return true;
    const label = [
      conversation.title,
      agents.find((agent) => agent.id === conversation.agent_id)?.name,
      groups.find((group) => group.id === conversation.group_id)?.name,
    ]
      .filter(Boolean)
      .join(" ")
      .toLocaleLowerCase();
    return label.includes(normalizedQuery);
  });
  const grouped = groups.map((group) => ({
    group,
    items: visibleConversations.filter(
      (conversation) => conversation.group_id === group.id,
    ),
  }));
  const nativeSummary = nativeSessionSummary({
    sessions: nativeSessions,
    loading: nativeLoading,
    error: nativeLoadError,
    ready: Boolean(serviceStatus?.native_chat_ready),
    unavailableReason: serviceStatus?.native_chat_unavailable_reason,
    globallyBlocked: Boolean(serviceStatus?.native_execution_blocked),
    t,
  });
  const unreadTotal = Object.values(unread).reduce(
    (sum, value) => sum + value,
    0,
  );
  const activeLabel = active?.group_id
    ? (activeGroup?.name ?? t("app.groupConversation"))
    : (activeAgent?.name ??
      (active
        ? conversationLabel(active, t, activeGroup)
        : t("chat.privateFallback")));
  // Only native groups route to specific members. A private chat or a
  // non-native group never has a recipient picker.
  const mentionCandidates = useMemo(
    () =>
      nativeGroupConversation
        ? groupMembers.map((member) => ({
            id: member.agent_id,
            name: member.name,
          }))
        : [],
    [nativeGroupConversation, groupMembers],
  );
  const groupMentions = useMemo(
    () =>
      nativeGroupConversation
        ? mentionedAgentIds(draft, mentionCandidates)
        : [],
    [draft, mentionCandidates, nativeGroupConversation],
  );


  // Search covers message bodies, not just conversation titles. It is debounced
  // and only runs for a real query, so typing in the sidebar cannot hammer the
  // index on every keystroke.
  if (!authenticated) {
    return (
      <main className="login-shell">
        <div className="login-orbit" aria-hidden="true">
          <span />
          <span />
          <span />
        </div>
        <section className="login-card" aria-labelledby="login-title">
          <div className="brand-mark">
            <MessageCircle size={22} strokeWidth={2.2} />
            <span className="brand-presence" />
          </div>
          <p className="eyebrow">{t("eyebrow.login")}</p>
          <h1 id="login-title">{t("login.title")}</h1>
          <p className="login-copy">
            {t("login.copy", { host: location.host })}
          </p>
          <form onSubmit={login} className="login-form">
            <label htmlFor="owner-token">{t("login.tokenLabel")}</label>
            <div className="token-field">
              <LockKeyhole size={17} aria-hidden="true" />
              <input
                id="owner-token"
                type="password"
                autoComplete="current-password"
                value={token}
                onChange={(event) => setToken(event.target.value)}
                placeholder={t("login.tokenPlaceholder")}
                required
                autoFocus
              />
            </div>
            {loginError && (
              <p className="field-error" role="alert">
                {loginError}
              </p>
            )}
            <button
              className="primary-button login-button"
              type="submit"
              disabled={loginPending || !token.trim()}
            >
              {loginPending ? (
                <>
                  <LoaderCircle className="spin" size={17} />{" "}
                  {t("login.verifying")}
                </>
              ) : (
                <>
                  {t("login.submit")} <ArrowRight size={17} />
                </>
              )}
            </button>
          </form>
          <ServiceSwitch />
          <p className="security-note">
            <ShieldCheck size={15} /> {t("login.security")}
          </p>
        </section>
        <div className="login-footer">
          <span>{t("login.brandTag")}</span>
          <span>{t("login.footer")}</span>
        </div>
      </main>
    );
  }

  return (
    <div className={`app-shell ${activeId ? "has-active" : ""}`}>
      <aside
        className={`nav-rail ${mobileNav ? "nav-open" : ""}`}
        inert={Boolean(modal)}
        aria-label={t("shell.primaryNav")}
      >
        <div className="rail-brand">
          <div className="brand-mark small">
            <MessageCircle size={18} strokeWidth={2.2} />
            <span className="brand-presence" />
          </div>
          <span translate="no">GroupBot</span>
          <button
            className="icon-button rail-close"
            aria-label={t("shell.closeNav")}
            onClick={() => setMobileNav(false)}
          >
            <X size={18} />
          </button>
        </div>
        <div className="workspace-switch">
          <span className="workspace-avatar">G</span>
          <span className="workspace-meta">
            <b>{t("shell.workspace")}</b>
            <small>{t("shell.workspaceSub")}</small>
          </span>
          <ChevronDown size={15} />
        </div>
        <nav className="primary-nav" aria-label={t("shell.navLabel")}>
          <p className="nav-caption">{t("shell.navLabel")}</p>
          <button
            className={section === "chats" ? "nav-item active" : "nav-item"}
            onClick={() => setSection("chats")}
          >
            <MessageCircle size={17} />
            <span>{t("nav.chats")}</span>
            {unreadTotal > 0 ? (
              <span
                className="nav-count nav-unread"
                aria-label={t("unread.count", { count: unreadTotal })}
              >
                {unreadTotal > 99 ? "99+" : unreadTotal}
              </span>
            ) : (
              <span className="nav-shortcut">⌘ 1</span>
            )}
          </button>
          <button
            className={section === "agents" ? "nav-item active" : "nav-item"}
            onClick={() => setSection("agents")}
          >
            <Bot size={17} />
            <span>{t("nav.agents")}</span>
            <span className="nav-count">{agents.length}</span>
          </button>
          <button
            className={section === "groups" ? "nav-item active" : "nav-item"}
            onClick={() => setSection("groups")}
          >
            <Users size={17} />
            <span>{t("nav.groups")}</span>
            <span className="nav-count">{groups.length}</span>
          </button>
          <button
            className={section === "schedules" ? "nav-item active" : "nav-item"}
            onClick={() => setSection("schedules")}
          >
            <CalendarClock size={17} />
            <span>{t("nav.schedules")}</span>
          </button>
          <button
            className={section === "inbox" ? "nav-item active" : "nav-item"}
            onClick={() => setSection("inbox")}
          >
            <InboxIcon size={17} />
            <span>{t("nav.inbox")}</span>
          </button>
          <button
            className={section === "memories" ? "nav-item active" : "nav-item"}
            onClick={() => setSection("memories")}
          >
            <Archive size={17} />
            <span>{t("nav.memories")}</span>
          </button>
          <button
            className={section === "usage" ? "nav-item active" : "nav-item"}
            onClick={() => setSection("usage")}
          >
            <Activity size={17} />
            <span>{t("nav.usage")}</span>
          </button>
          <button
            className={section === "settings" ? "nav-item active" : "nav-item"}
            onClick={() => setSection("settings")}
          >
            <Settings2 size={17} />
            <span>{t("nav.settings")}</span>
          </button>
        </nav>
        <div className="rail-bottom">
          <div className="connection-row">
            <span
              className={`connection-dot ${connection === "live" ? "healthy" : ""}`}
            />
            <span>{connectionLabel(connection, t)}</span>
            <span className="connection-tail">
              {connection === "live" ? t("state.live") : ""}
            </span>
          </div>
          <button className="user-card" onClick={signOut}>
            <span className="user-avatar">{t("shell.avatarYou")}</span>
            <span className="user-meta">
              <b>{t("shell.owner")}</b>
              <small>{t("shell.ownerSub")}</small>
            </span>
            <MoreHorizontal size={17} />
          </button>
        </div>
      </aside>
      {mobileNav && (
        <button
          className="mobile-scrim"
          aria-label={t("shell.closeNav")}
          onClick={() => setMobileNav(false)}
        />
      )}

      <section
        className={`conversation-sidebar ${section !== "chats" ? "sidebar-muted" : ""}`}
        aria-label={t("shell.conversationList")}
        inert={section !== "chats" || Boolean(modal)}
      >
        <header className="sidebar-heading">
          <div>
            <p className="eyebrow">{t("eyebrow.conversations")}</p>
            <h2>{t("shell.sidebarTitle")}</h2>
          </div>
          <button
            className="icon-button create-trigger"
            aria-label={t("shell.newConversation")}
            onClick={() => setModal("conversation")}
          >
            <Plus size={19} />
          </button>
          <button
            className="icon-button mobile-menu"
            aria-label={t("shell.openNav")}
            onClick={() => setMobileNav(true)}
          >
            <Menu size={19} />
          </button>
        </header>
        <label className="conversation-search">
          <Command size={15} />
          <input
            ref={searchRef}
            aria-label={t("shell.searchConversationsLabel")}
            value={searchQuery}
            onChange={(event) => setSearchQuery(event.target.value)}
            placeholder={t("shell.searchPlaceholder")}
          />
          <kbd>⌘ K</kbd>
        </label>
        <div className="conversation-list">
          {normalizedQuery && (
            <div className="message-search-results" aria-live="polite">
              <div className="list-section-heading">
                <span>
                  <Search size={13} /> {t("shell.messageContent")}
                </span>
                <span className="search-count">
                  {hitsLoading ? t("shell.searching") : `${messageHits.length}`}
                </span>
              </div>
              {hitsError && (
                <p className="search-empty" role="alert">
                  {hitsError}
                </p>
              )}
              {!hitsError && !hitsLoading && messageHits.length === 0 && (
                <p className="search-empty">{t("shell.searchEmpty")}</p>
              )}
              {messageHits.map((hit) => (
                <button
                  type="button"
                  className="message-hit"
                  key={hit.id}
                  onClick={() => selectConversation(hit.conversation_id)}
                >
                  <span className="message-hit-where">
                    {hit.group_name || hit.conversation_title}
                  </span>
                  <span className="message-hit-text">
                    {highlight(hit.content, searchQuery.trim())}
                  </span>
                </button>
              ))}
            </div>
          )}
          {loading ? (
            <div className="sidebar-loading">
              <LoaderCircle className="spin" size={18} />{" "}
              {t("app.preparingWorkspace")}
            </div>
          ) : (
            <>
              {grouped.map(({ group, items }) => (
                <div className="list-section" key={group.id}>
                  <div className="list-section-heading">
                    <span>
                      <Users size={13} /> {group.name}
                    </span>
                    <button
                      aria-label={t("shell.newConversationIn", {
                        name: group.name,
                      })}
                      onClick={() => {
                        setSelectedGroup(group.id);
                        setModal("conversation");
                      }}
                    >
                      <Plus size={14} />
                    </button>
                  </div>
                  {items.map((conversation) => (
                    <ConversationItem
                      key={conversation.id}
                      conversation={conversation}
                      agent={agents.find(
                        (agent) => agent.id === conversation.agent_id,
                      )}
                      group={group}
                      active={activeId === conversation.id}
                      unread={unread[conversation.id] ?? 0}
                      onClick={() => selectConversation(conversation.id)}
                    />
                  ))}
                </div>
              ))}
              {visibleConversations.filter(
                (conversation) => !conversation.group_id,
              ).length > 0 && (
                <div className="list-section">
                  <div className="list-section-heading">
                    <span>
                      <Bot size={13} /> {t("shell.sectionDirect")}
                    </span>
                  </div>
                  {visibleConversations
                    .filter((conversation) => !conversation.group_id)
                    .map((conversation) => (
                      <ConversationItem
                        key={conversation.id}
                        conversation={conversation}
                        agent={agents.find(
                          (agent) => agent.id === conversation.agent_id,
                        )}
                        active={activeId === conversation.id}
                        unread={unread[conversation.id] ?? 0}
                        onClick={() => selectConversation(conversation.id)}
                      />
                    ))}
                </div>
              )}
              {visibleConversations.length === 0 && (
                <div className="sidebar-empty">
                  <div className="empty-icon">
                    <MessageCircle size={19} />
                  </div>
                  <b>
                    {normalizedQuery
                      ? t("shell.noMatchingConversations")
                      : t("shell.startFromConversation")}
                  </b>
                  <span>
                    {normalizedQuery
                      ? t("shell.tryOtherKeywords")
                      : t("shell.startCollaborating")}
                  </span>
                  {normalizedQuery ? (
                    <button
                      className="text-button"
                      onClick={() => setSearchQuery("")}
                    >
                      {t("shell.clearSearch")}
                    </button>
                  ) : (
                    <button
                      className="text-button"
                      onClick={() => setModal("agent")}
                    >
                      <Plus size={15} /> {t("shell.createAgent")}
                    </button>
                  )}
                </div>
              )}
            </>
          )}
        </div>
        <button
          className="sidebar-create"
          onClick={() => setModal("conversation")}
        >
          <Plus size={16} /> {t("shell.newConversation")} <span>⌘ J</span>
        </button>
      </section>

      <main
        className="main-panel"
        inert={section !== "chats" || Boolean(modal)}
      >
        <header className="chat-toolbar">
          <button
            className="icon-button chat-back"
            aria-label={t("shell.backToList")}
            onClick={() => setActiveId("")}
          >
            <ArrowLeft size={18} />
          </button>
          <div className="chat-title-wrap">
            <span
              className={`title-avatar ${active?.group_id ? "group-avatar" : ""}`}
            >
              {active?.group_id ? <Users size={16} /> : <Bot size={17} />}
            </span>
            <div className="chat-title">
              <h1>{activeLabel}</h1>
              <span>
                {active
                  ? conversationLabel(active, t, activeGroup)
                  : t("chat.selectConversation")}
              </span>
            </div>
          </div>
          <div className="toolbar-status">
            <span
              className={`presence-dot ${connection === "live" ? "healthy" : ""}`}
            />
            {connectionLabel(connection, t)}
            <span className="toolbar-separator" />
            <span className="model-label">
              {activeAgent?.model_id || activeAgent?.runtime || "—"}
            </span>
          </div>
          <button
            className="icon-button context-toggle"
            aria-label={
              contextOpen ? t("shell.hideContext") : t("shell.showContext")
            }
            aria-pressed={contextOpen}
            onClick={() => setContextOpen((current) => !current)}
          >
            <Activity size={18} />
          </button>
          <button
            className="icon-button toolbar-more"
            aria-label={t("shell.archiveConversation")}
            onClick={() => {
              if (active) void archiveResource("conversation", active.id);
            }}
            disabled={!active}
          >
            <Archive size={19} />
          </button>
          <button
            className="icon-button toolbar-more"
            aria-label={t("shell.moreConversationOptions")}
          >
            <MoreHorizontal size={19} />
          </button>
        </header>

        {notice && (
          <div
            className={`notice-bar ${noticeTone === "warning" ? "notice-warning" : ""}`}
            role="status"
          >
            <Wifi size={15} />
            {notice}
            <button aria-label={t("notice.close")} onClick={() => notify("")}>
              <X size={15} />
            </button>
          </div>
        )}
        {(pageError || messageError) && (
          <div className="error-banner" role="alert">
            <CircleAlert size={16} />
            <span>{pageError || messageError}</span>
            <button
              onClick={() => {
                setPageError("");
                setMessageError("");
                if (activeId) {
                  void refreshMessages(activeId);
                  void api
                    .runState(activeId)
                    .then((snapshot) => {
                      if (
                        activeRef.current !== activeId ||
                        snapshot.cursor < lastCursor.current
                      )
                        return;
                      setRuns(snapshot.runs ?? []);
                      setStreamingText(snapshot.previews ?? {});
                      setPreviewTruncated(snapshot.preview_truncated ?? {});
                      lastCursor.current = snapshot.cursor;
                      setStreamStart({
                        conversation: activeId,
                        cursor: snapshot.cursor,
                      });
                    })
                    .catch(() => setPageError(t("app.runStateFailed")));
                }
              }}
            >
              {t("app.retry")}
            </button>
            <button
              className="bare-icon"
              aria-label={t("app.closeError")}
              onClick={() => {
                setPageError("");
                setMessageError("");
              }}
            >
              <X size={15} />
            </button>
          </div>
        )}

        {active && isNative && nativeSummary.blocking && (
          <div className="native-blocking-banner" role="status">
            <CircleAlert size={15} />
            <div>
              <strong>
                {t("app.nativeHeading", { state: nativeSummary.title })}
              </strong>
              <span>{nativeSummary.reason}</span>
            </div>
            <button
              className="text-button"
              onClick={() => {
                setContextOpen(true);
                setContextTab("native");
              }}
            >
              {t("app.viewDetails")}
            </button>
          </div>
        )}
        {!active ? (
          <EmptyChat
            loading={loading}
            error={pageError}
            onRetry={loadWorkspace}
            onCreate={() => setModal("conversation")}
          />
        ) : (
          <>
            <div
              className="message-scroll"
              role="log"
              aria-label={t("shell.messageLog", { name: activeLabel })}
              aria-live="polite"
              aria-relevant="additions text"
              onScroll={(event) => {
                if (event.currentTarget.scrollTop < 45 && hasOlder)
                  void loadOlderMessages();
              }}
            >
              {loadingMessages && messages.length === 0 ? (
                <div className="chat-loading">
                  <div className="loading-orb">
                    <LoaderCircle size={22} className="spin" />
                  </div>
                  <b>{t("chat.loadingThread")}</b>
                  <span>{t("chat.loadingHint")}</span>
                </div>
              ) : messages.length === 0 ? (
                <ChatEmpty name={activeLabel} onFocus={focusComposer} />
              ) : (
                <div className="message-thread">
                  {loadingOlder && (
                    <div className="older-loading">
                      <LoaderCircle className="spin" size={14} />{" "}
                      {t("app.loadingOlder")}
                    </div>
                  )}
                  <div className="thread-day">
                    <span /> {t("shell.threadStart")} <span />
                  </div>
                  {messages.map((message) => (
                    <MessageBubble
                      key={message.id}
                      message={message}
                      quoted={messages.find(
                        (item) => item.id === message.reply_to_id,
                      )}
                      agentName={
                        agents.find(
                          (agent) => agent.id === message.author_agent_id,
                        )?.name
                      }
                      onReply={() => {
                        setReplyTo(message);
                        focusComposer();
                      }}
                    />
                  ))}
                  {shownRuns.map((run) => (
                    <RunIndicator
                      key={run.id}
                      run={run}
                      agent={agents.find((item) => item.id === run.agent_id)}
                      text={
                        (previewTruncated[run.id]
                          ? t("app.streamPartial")
                          : "") + (streamingText[run.id] ?? "")
                      }
                      onCancel={() => void cancelRun(run)}
                      onRetry={() => void retryRun(run)}
                    />
                  ))}
                  <div ref={listEndRef} />
                </div>
              )}
            </div>
            <div className="composer-wrap">
              {deferredMessage && (
                <div className="deferred-row">
                  <span>
                    <WifiOff size={14} /> {t("app.pendingSend")}
                  </span>
                  <span>{deferredMessage}</span>
                  <button
                    onClick={() => {
                      setDraft(deferredMessage);
                      setDeferredMessage("");
                      focusComposer();
                    }}
                  >
                    {t("app.editAndRetry")}
                  </button>
                </div>
              )}
              <form className="composer" onSubmit={submitMessage}>
                {replyTo && (
                  <div className="reply-preview">
                    <div>
                      <b>
                        {replyTo.role === "user"
                          ? t("composer.replyToSelf")
                          : t("composer.replyToAgent")}
                      </b>
                      <span>{replyTo.content.slice(0, 140)}</span>
                    </div>
                    <button
                      type="button"
                      className="reply-cancel"
                      aria-label={t("composer.cancelQuote")}
                      onClick={() => setReplyTo(null)}
                    >
                      <X size={13} />
                    </button>
                  </div>
                )}
                {contextRefs.length > 0 && (
                  <div className="ref-chips">
                    {contextRefs.map((ref) => (
                      <span className="ref-chip" key={ref.message_id}>
                        <b>{t("ref.otherConversation")}</b>
                        <span>
                          {ref.conversation_title || t("ref.untitled")}
                        </span>
                        <button
                          type="button"
                          aria-label={t("composer.removeRef")}
                          onClick={() =>
                            setContextRefs((current) =>
                              current.filter(
                                (item) => item.message_id !== ref.message_id,
                              ),
                            )
                          }
                        >
                          <X size={11} />
                        </button>
                      </span>
                    ))}
                  </div>
                )}
                {refPickerOpen && (
                  <div className="ref-picker">
                    <div className="ref-picker-head">
                      <b>{t("ref.title")}</b>
                      <button
                        type="button"
                        aria-label={t("composer.cancelQuote")}
                        onClick={() => setRefPickerOpen(false)}
                      >
                        <X size={12} />
                      </button>
                    </div>
                    <input
                      className="ref-picker-input"
                      value={refQuery}
                      placeholder={t("ref.searchPlaceholder")}
                      aria-label={t("ref.searchLabel")}
                      onChange={(event) => void searchRefs(event.target.value)}
                    />
                    <div className="ref-picker-results">
                      {refSearching && (
                        <span className="ref-picker-hint">
                          {t("app.searching")}
                        </span>
                      )}
                      {!refSearching && refQuery.trim().length < 2 && (
                        <span className="ref-picker-hint">
                          {t("ref.hintShort")}
                        </span>
                      )}
                      {!refSearching &&
                        refQuery.trim().length >= 2 &&
                        refResults.length === 0 && (
                          <span className="ref-picker-hint">
                            {t("ref.hintNone")}
                          </span>
                        )}
                      {refResults.map((hit) => (
                        <button
                          type="button"
                          key={hit.id}
                          className="ref-picker-hit"
                          onClick={() => {
                            setContextRefs((current) =>
                              current.some((item) => item.message_id === hit.id)
                                ? current
                                : [
                                    ...current,
                                    {
                                      conversation_id: hit.conversation_id,
                                      message_id: hit.id,
                                      conversation_title:
                                        hit.conversation_title,
                                    },
                                  ].slice(0, 5),
                            );
                            setRefPickerOpen(false);
                            setRefQuery("");
                            setRefResults([]);
                          }}
                        >
                          <b>{hit.conversation_title || t("ref.untitled")}</b>
                          <span>{hit.content.slice(0, 120)}</span>
                        </button>
                      ))}
                    </div>
                  </div>
                )}
                <MentionTextarea
                  value={draft}
                  onChange={setDraft}
                  onSubmit={() => void submitMessage()}
                  candidates={mentionCandidates}
                  disabled={!online || nativeBlocked}
                  placeholder={
                    nativeGroupConversation
                      ? t("composer.placeholderMentions", { name: activeLabel })
                      : t("composer.placeholder", { name: activeLabel })
                  }
                  ariaLabel={t("composer.compose")}
                  attachLabel={t("composer.attach")}
                  attachments={pendingAttachments}
                  onAttach={(files) => void attachFiles(files)}
                  onRemoveAttachment={(id) =>
                    setPendingAttachments((current) =>
                      current.filter((item) => item.id !== id),
                    )
                  }
                  attachmentError={attachmentError}
                />
                <div className="composer-footer">
                  <div className="composer-hints">
                    <span>
                      <kbd>↵</kbd> {t("composer.hintSend")}
                    </span>
                    <span>
                      <kbd>⇧ ↵</kbd> {t("composer.hintNewline")}
                    </span>
                  </div>
                  <div className="composer-actions">
                    <button
                      type="button"
                      className="composer-ref"
                      aria-label={t("composer.quoteOther")}
                      title={t("shell.refPickerTitle")}
                      onClick={() => {
                        setRefPickerOpen((open) => !open);
                        setRefQuery("");
                        setRefResults([]);
                      }}
                    >
                      <Link2 size={14} />
                    </button>
                    <span className="composer-model">
                      {isNative
                        ? t("app.nativeCostUnknown")
                        : activeAgent?.runtime === "pi"
                          ? "Pi runtime"
                          : activeAgent?.runtime === "codex"
                            ? "Codex App Server"
                            : activeAgent?.runtime === "acp"
                              ? t("app.acpCostUnknown")
                              : "GroupBot"}
                    </span>
                    <button
                      type="submit"
                      className="send-button"
                      aria-label={t("composer.send")}
                      disabled={
                        !draft.trim() || sending || !online || nativeBlocked
                      }
                    >
                      {sending ? (
                        <LoaderCircle className="spin" size={17} />
                      ) : (
                        <Send size={17} />
                      )}
                    </button>
                  </div>
                </div>
              </form>
              <p className="composer-disclaimer">
                {nativeConversation
                  ? nativeGroupConversation
                    ? t("app.groupBoundary")
                    : t("app.privateBoundary")
                  : t("shell.disclaimer")}
              </p>
            </div>
          </>
        )}
      </main>

      {contextOpen && (
        <aside
          className="context-panel"
          aria-label={t("shell.context")}
          inert={section !== "chats" || Boolean(modal)}
        >
          <header className="context-header">
            <div>
              <p className="eyebrow">{t("eyebrow.context")}</p>
              <h2>{t("shell.contextTitle")}</h2>
            </div>
            <button
              className="icon-button context-close"
              aria-label={t("shell.closeDetails")}
              onClick={() => setContextOpen(false)}
            >
              <X size={17} />
            </button>
          </header>
          <div
            className="context-tabs"
            role="tablist"
            aria-label={t("shell.contextTabs")}
          >
            {(
              [
                ["overview", t("shell.tabOverview")],
                ["runs", t("shell.tabRuns")],
                ...(nativeConversation
                  ? [["native", t("shell.tabNative")] as const]
                  : []),
                ["workspace", t("shell.tabWorkspace")],
              ] as [ContextTab, string][]
            ).map(([id, label]) => (
              <button
                key={id}
                role="tab"
                id={`context-tab-${id}`}
                aria-selected={contextTab === id}
                aria-controls={`context-panel-${id}`}
                tabIndex={contextTab === id ? 0 : -1}
                className={`context-tab ${contextTab === id ? "active" : ""}`}
                onClick={() => setContextTab(id)}
              >
                {label}
              </button>
            ))}
          </div>
          {!active ? (
            <div className="context-placeholder">
              {t("chat.contextPlaceholder")}
            </div>
          ) : (
            <div
              className="context-content"
              role="tabpanel"
              id={`context-panel-${contextTab}`}
              aria-labelledby={`context-tab-${contextTab}`}
            >
              {contextTab === "overview" && (
                <>
                  <section className="context-card current-card">
                    <div className="context-card-heading">
                      <span className="context-icon blue">
                        <MessageCircle size={15} />
                      </span>
                      <div>
                        <b>{t("shell.currentConversation")}</b>
                        <small>
                          {active.group_id
                            ? t("shell.groupConversation")
                            : t("shell.privateConversation")}
                        </small>
                      </div>
                      <span
                        className={`mini-status ${connection === "live" ? "healthy" : ""}`}
                      />
                    </div>
                    <dl>
                      <div>
                        <dt>{t("shell.sectionChats")}</dt>
                        <dd>{conversationLabel(active, t, activeGroup)}</dd>
                      </div>
                      <div>
                        <dt>{t("shell.runtime")}</dt>
                        <dd>{activeAgent?.runtime ?? "—"}</dd>
                      </div>
                      <div>
                        <dt>{t("shell.model")}</dt>
                        <dd>
                          {isNative
                            ? t("shell.inheritsProfile")
                            : activeAgent?.model_id || t("shell.notConfigured")}
                        </dd>
                      </div>
                    </dl>
                  </section>
                  {active.group_id && activeGroup && (
                    <ContextMembers
                      group={activeGroup}
                      agents={agents}
                      onChanged={() => {
                        void refreshMessages(activeId);
                        void loadWorkspace();
                      }}
                      onManage={() => {
                        setManagementGroupId(activeGroup.id);
                        setManagementGroupTab("members");
                        setSection("groups");
                      }}
                    />
                  )}
                </>
              )}
              {contextTab === "runs" && (
                <>
                  <section className="context-section">
                    <div className="context-section-title">
                      <h3>{t("context.runState")}</h3>
                      <Activity size={15} />
                    </div>
                    {activeRuns.length === 0 ? (
                      <div className="quiet-state">
                        <Check size={15} />
                        <span>{t("context.noRuns")}</span>
                      </div>
                    ) : (
                      activeRuns.map((run) => (
                        <div className="run-card" key={run.id}>
                          <div className="run-card-head">
                            <span className={`run-dot ${run.status}`} />
                            <b>
                              {run.status === "running"
                                ? t("status.runningActive")
                                : statusText(run.status, t)}
                            </b>
                            <time>{shortId(run.id)}</time>
                          </div>
                          <small>
                            {agents.find((agent) => agent.id === run.agent_id)
                              ?.name ?? "Agent"}{" "}
                            · {prettyTime(new Date().toISOString())}
                          </small>
                          {run.status === "running" && (
                            <button
                              className="run-stop-link"
                              onClick={() => void cancelRun(run)}
                            >
                              <Square size={12} fill="currentColor" />{" "}
                              {t("chat.stopRunning")}
                            </button>
                          )}
                        </div>
                      ))
                    )}
                  </section>
                </>
              )}
              {contextTab === "native" && nativeConversation && (
                <>
                  {active && nativeGroupConversation && (
                    <section
                      className="native-group-status"
                      aria-label={t("app.nativeGroupAria")}
                    >
                      <div className="native-group-status-heading">
                        <strong>{t("app.nativeGroupHeading")}</strong>
                        <button
                          className="text-button"
                          onClick={() => void refreshNative(active.id)}
                          disabled={nativeLoading}
                        >
                          {nativeLoading
                            ? t("app.refreshing")
                            : t("app.refreshStatus")}
                        </button>
                      </div>
                      <p>
                        {serviceStatus?.native_execution_blocked
                          ? t("app.blockedSessions")
                          : !serviceStatus?.native_chat_ready
                            ? nativeError(
                                serviceStatus?.native_chat_unavailable_reason ||
                                  "native_chat_unavailable",
                                t,
                              )
                            : t("app.nativeManualBoundary")}
                      </p>
                      {nativeLoadError && <p role="alert">{nativeLoadError}</p>}
                      <ul>
                        {groupMembers.map((member) => {
                          const session = [...nativeSessions]
                            .reverse()
                            .find(
                              (item) =>
                                item.agent_id === member.agent_id &&
                                item.state !== "retired",
                            );
                          const label =
                            session?.state ?? t("app.awaitingFirstMessage");
                          return (
                            <li key={member.agent_id}>
                              <span>{member.name}</span>
                              <span>{label}</span>
                            </li>
                          );
                        })}
                      </ul>
                      <div
                        className="native-delivery-ledger"
                        role="region"
                        aria-label={t("app.deliveryAria")}
                      >
                        <div className="native-delivery-heading">
                          <h3>{t("app.recentDelivery")}</h3>
                          {nativeDeliveryLoading &&
                            nativeDeliveries.length > 0 && (
                              <span aria-live="polite">{t("app.syncing")}</span>
                            )}
                        </div>
                        {nativeDeliveryError ? (
                          <div className="native-delivery-error" role="alert">
                            <span>
                              {t("app.deliveryError", {
                                error: nativeDeliveryError,
                              })}
                            </span>
                            <button
                              className="text-button"
                              onClick={() =>
                                void refreshNativeDeliveries(active.id)
                              }
                            >
                              {t("app.retryRead")}
                            </button>
                          </div>
                        ) : nativeDeliveryLoading &&
                          nativeDeliveries.length === 0 ? (
                          <p role="status">{t("app.readingDeliveries")}</p>
                        ) : nativeDeliveryGroups.length === 0 ? (
                          <p>{t("app.noDeliveries")}</p>
                        ) : (
                          <ol className="native-delivery-events">
                            {nativeDeliveryGroups
                              .slice(0, nativeDeliveryVisibleCount)
                              .map(({ sequence, items }) => {
                                const authorID = items.find(
                                  (item) => item.source_agent_id,
                                )?.source_agent_id;
                                const author = authorID
                                  ? (agents.find((item) => item.id === authorID)
                                      ?.name ?? "Agent")
                                  : t("app.user");
                                return (
                                  <li
                                    className="native-delivery-event"
                                    key={sequence}
                                  >
                                    <div className="native-delivery-event-heading">
                                      <strong>
                                        {t("app.messageSeq", { seq: sequence })}
                                      </strong>
                                      <span>{author}</span>
                                    </div>
                                    <ul>
                                      {items.map((delivery) => {
                                        const memberName =
                                          groupMembers.find(
                                            (item) =>
                                              item.agent_id ===
                                              delivery.agent_id,
                                          )?.name ??
                                          agents.find(
                                            (item) =>
                                              item.id === delivery.agent_id,
                                          )?.name ??
                                          t("app.leftMember");
                                        const status = nativeDeliveryLabel(
                                          delivery,
                                          t,
                                        );
                                        const tone =
                                          delivery.state === "unknown"
                                            ? "unknown"
                                            : delivery.exclusion
                                              ? "excluded"
                                              : delivery.state;
                                        return (
                                          <li
                                            key={`${delivery.event_id}:${delivery.session_id}`}
                                          >
                                            <span>{memberName}</span>
                                            <span
                                              className={`native-delivery-state delivery-${tone}`}
                                            >
                                              {status}
                                            </span>
                                          </li>
                                        );
                                      })}
                                    </ul>
                                  </li>
                                );
                              })}
                          </ol>
                        )}
                        {nativeDeliveryGroups.length >
                          nativeDeliveryVisibleCount && (
                          <button
                            className="text-button native-delivery-more"
                            onClick={() =>
                              setNativeDeliveryVisibleCount(
                                (count) => count + 12,
                              )
                            }
                          >
                            {t("app.showEarlier")}
                          </button>
                        )}
                        {nativeDeliveryHasMore && (
                          <button
                            className="text-button native-delivery-more"
                            onClick={() =>
                              void loadMoreNativeDeliveries(active.id)
                            }
                            disabled={nativeDeliveryLoading}
                          >
                            {nativeDeliveryLoading
                              ? t("app.reading")
                              : t("app.readLater")}
                          </button>
                        )}
                      </div>
                      <div
                        className="native-collaboration-audit"
                        role="region"
                        aria-label={t("app.auditAria")}
                      >
                        <div className="native-delivery-heading">
                          <h3>{t("app.auditTitle")}</h3>
                          {nativeAuditLoading &&
                            nativeAuditItems.length > 0 && (
                              <span aria-live="polite">{t("app.syncing")}</span>
                            )}
                        </div>
                        {nativeAuditError ? (
                          <div className="native-delivery-error" role="alert">
                            <span>
                              {t("app.auditError", { error: nativeAuditError })}
                            </span>
                            <button
                              className="text-button"
                              onClick={() =>
                                activeGroup &&
                                void refreshNativeAudit(activeGroup.id)
                              }
                            >
                              {t("app.retryRead")}
                            </button>
                          </div>
                        ) : nativeAuditLoading &&
                          nativeAuditItems.length === 0 ? (
                          <p role="status">{t("app.readingAudit")}</p>
                        ) : nativeAuditItems.length === 0 ? (
                          <p>{t("app.noAudit")}</p>
                        ) : (
                          <ol className="native-collaboration-audit-list">
                            {nativeAuditItems.map((item) => {
                              const member = agents.find(
                                (agent) => agent.id === item.agent_id,
                              );
                              return (
                                <li key={item.cursor}>
                                  <span>
                                    {member?.name ?? t("app.leftMember")}
                                  </span>
                                  <span>
                                    {nativeCollaborationOperationLabel(
                                      item.operation,
                                      t,
                                    )}
                                  </span>
                                  <span
                                    className={
                                      item.outcome === "refused"
                                        ? "audit-refused"
                                        : "audit-succeeded"
                                    }
                                  >
                                    {item.outcome === "refused"
                                      ? t("app.refused")
                                      : t("app.completed")}
                                  </span>
                                  <span title={`Run ${item.run_id}`}>
                                    {prettyTime(item.occurred_at)} ·{" "}
                                    {shortId(item.run_id)}
                                  </span>
                                </li>
                              );
                            })}
                          </ol>
                        )}
                        {nativeAuditHasMore && activeGroup && (
                          <button
                            className="text-button native-delivery-more"
                            onClick={() =>
                              void loadMoreNativeAudit(activeGroup.id)
                            }
                            disabled={nativeAuditLoading}
                          >
                            {nativeAuditLoading
                              ? t("app.reading")
                              : t("app.readMoreAudit")}
                          </button>
                        )}
                      </div>
                    </section>
                  )}
                  {active && isNative && (
                    <NativeSessionStatus
                      sessions={nativeSessions}
                      loading={nativeLoading}
                      error={nativeLoadError}
                      ready={Boolean(serviceStatus?.native_chat_ready)}
                      unavailableReason={
                        serviceStatus?.native_chat_unavailable_reason
                      }
                      globallyBlocked={Boolean(
                        serviceStatus?.native_execution_blocked,
                      )}
                      profiles={profiles}
                      onRefresh={() => {
                        void refreshNative(active.id);
                        void refreshNativeHistory(active.id);
                        void api
                          .status()
                          .then(setServiceStatus)
                          .catch(() =>
                            setNativeLoadError(t("app.serviceStatusFailed")),
                          );
                      }}
                    />
                  )}
                  {active && historyConversation && (
                    <NativeHistoryPanel
                      items={nativeHistory}
                      loading={nativeHistoryLoading}
                      error={nativeHistoryError}
                      hasMore={nativeHistoryHasMore}
                      onRefresh={() => void refreshNativeHistory(active.id)}
                      onMore={() =>
                        void refreshNativeHistory(
                          active.id,
                          nativeHistoryCursor,
                          true,
                        )
                      }
                    />
                  )}
                </>
              )}
              {contextTab === "workspace" && (
                <>
                  <section className="context-section usage-section">
                    <div className="context-section-title">
                      <h3>{t("context.workspace")}</h3>
                      <Hash size={14} />
                    </div>
                    <p>
                      {isNative
                        ? t("context.workspaceNative")
                        : t("context.workspaceLocal")}
                    </p>
                    <button
                      className="text-button"
                      onClick={() => setSection("settings")}
                    >
                      {t("context.viewServiceState")} <ArrowRight size={14} />
                    </button>
                  </section>
                </>
              )}
            </div>
          )}
        </aside>
      )}

      {section !== "chats" && (
        <SectionOverlay
          section={section}
          locale={locale}
          theme={theme}
          setLocale={setLocale}
          setTheme={setTheme}
          modalOpen={Boolean(modal)}
          agents={agents}
          groups={groups}
          conversations={conversations}
          models={models}
          serviceStatus={serviceStatus}
          profiles={profiles}
          onProfileSaved={(p) => setProfiles((items) => [p, ...items])}
          onRefreshProfiles={refreshProfiles}
          onClose={() => setSection("chats")}
          onCreateAgent={() => setModal("agent")}
          onCreateGroup={() => setModal("group")}
          onNewConversation={(agentId) => {
            if (agentId) setSelectedAgent(agentId);
            setModal("conversation");
          }}
          onSelectConversation={selectConversation}
          onArchiveResource={archiveResource}
          onInstall={installPrompt ? handleInstall : undefined}
          onSignOut={signOut}
          onRefresh={loadWorkspace}
          onError={setPageError}
          onOpenInboxItem={(item) => {
            if (item.kind === "memory") {
              // A memory candidate belongs to the memory surface, not a group tab.
              setMemoryFocus({
                scope: item.scope ?? "global",
                id: item.scope_id ?? "",
              });
              setSection("memories");
              return;
            }
            setManagementGroupId(item.group_id);
            setManagementGroupTab(item.kind === "task" ? "tasks" : "goals");
            setSection("groups");
          }}
          memoryFocus={memoryFocus}
          managementGroupId={managementGroupId}
          managementGroupTab={managementGroupTab}
        />
      )}
      {modal && (
        <CreateModal
          key={modal}
          modal={modal}
          agents={agents}
          groups={groups}
          tools={tools}
          nativeDevelopment={Boolean(serviceStatus?.native_development)}
          nativeReady={Boolean(serviceStatus?.native_chat_ready)}
          unsupported={
            serviceStatus?.native_chat_unavailable_reason ===
            "native_platform_unsupported"
          }
          onProfileSaved={(profile) =>
            setProfiles((items) => [profile, ...items])
          }
          profiles={profiles}
          onProfiles={() => {
            setModal(null);
            setSection("settings");
          }}
          initialGroupId={selectedGroup}
          initialAgentId={selectedAgent}
          onStartCreateAgent={() => setModal("agent")}
          onClose={() => setModal(null)}
          onCreateAgent={async (
            name,
            tool,
            modelId,
            personality,
            instructions,
            profile,
          ) => {
            const agent = await api.createAgent({
              name,
              tool,
              ...(instructions ? { instructions } : {}),
              ...(personality ? { personality } : {}),
              ...(modelId ? { model_id: modelId } : {}),
              ...(profile
                ? {
                    profile_id: profile.id,
                    profile_generation: profile.generation,
                  }
                : {}),
            });
            setAgents((items) => [agent, ...items]);
            setSelectedAgent(agent.id);
            setModal("conversation");
          }}
          onCreateGroup={async (name, memberIds, native, leaderId) => {
            const group = await api.createGroup({
              name,
              member_ids: memberIds,
              ...(native ? { native: true } : {}),
              ...(leaderId ? { leader_id: leaderId } : {}),
            });
            setGroups((items) => [group, ...items]);
            const updated = await api.conversations();
            setConversations(updated);
            selectConversation(group.main_conversation_id);
            setModal(null);
          }}
          onCreateConversation={createConversation}
          onCreateThread={createThread}
        />
      )}
      <div className="toast" role="status" aria-live="polite">
        {notice && !notice.includes(t("offline.recovered")) ? notice : ""}
      </div>
      {!online && (
        <div className="offline-dock" role="status">
          <WifiOff size={15} /> {t("offline.mode")}{" "}
          <span>{t("offline.paused")}</span>
          <button onClick={() => notify(t("offline.notice"), "warning")}>
            {t("offline.learn")}
          </button>
        </div>
      )}
    </div>
  );
}

// Run status labels are interface copy, so they come from the dictionary. An
// unknown status falls through as the raw code rather than a translated guess.
function statusText(status: string, t: (key: string) => string) {
  const known: Record<string, string> = {
    queued: "status.queued",
    running: "status.running",
    cancelling: "status.cancelling",
    interrupted: "status.interrupted",
    completed: "status.completed",
    failed: "status.failed",
    cancelled: "status.cancelled",
  };
  const key = known[status];
  return key ? t(key) : status;
}
function connectionLabel(connection: Connection, t: (key: string) => string) {
  return connection === "live"
    ? t("state.connected")
    : connection === "connecting"
      ? t("state.connecting")
      : connection === "reconnecting"
        ? t("state.reconnecting")
        : t("state.offline");
}

// Neither the scheduler nor the group creator stores a title for these
// conversations: the database must not hold one language, so the reader's
// language decides what they are called.
export function conversationLabel(
  conversation: { id: string; title: string },
  t: (key: string) => string,
  group?: { name: string; main_conversation_id: string },
) {
  // A group's main conversation is named by the group, and the sidebar already
  // shows the group as the section heading, so repeating the group name on the row
  // would print it twice. A real title is still honoured; what must not be read back
  // is the English placeholder "Main" that the creator used to store, because a
  // Chinese reader would then see it.
  const isMain = Boolean(
    group && conversation.id === group.main_conversation_id,
  );
  const stored = conversation.title.trim();
  if (isMain && (stored === "" || stored === "Main"))
    return t("chat.mainDiscussion");
  // "New conversation" is the English placeholder an older server wrote into every
  // untitled conversation. Reading it back would show English in a Chinese sidebar,
  // so it is treated as untitled and named in the reader's language.
  if (stored && stored !== "New conversation") return stored;
  return t("chat.untitledConversation");
}

function ConversationItem({
  conversation,
  agent,
  group,
  active,
  unread,
  onClick,
}: {
  conversation: Conversation;
  agent?: Agent;
  group?: { name: string; main_conversation_id: string };
  active: boolean;
  unread: number;
  onClick: () => void;
}) {
  const { t } = usePreferences();
  const title = conversationLabel(conversation, t, group);
  const heading = agent?.name ?? title;
  return (
    <button
      className={`conversation-item ${active ? "selected" : ""}`}
      onClick={onClick}
      aria-current={active ? "page" : undefined}
    >
      <span
        className={`conversation-avatar ${conversation.group_id ? "group-avatar" : ""}`}
      >
        {conversation.group_id ? <Users size={15} /> : <Bot size={15} />}
      </span>
      <span className="conversation-copy">
        <b>{heading}</b>
        {/* A group's main conversation takes the group's name as its title, and
            the group is already the section heading, so repeating it here would
            print the same words three times. */}
        {title !== heading && <small>{title}</small>}
      </span>
      <span className="conversation-tail">
        <span className="conversation-time">
          {prettyTime(conversation.created_at)}
        </span>
        {unread > 0 && (
          <span
            className="unread-badge"
            aria-label={t("unread.aria", { count: unread })}
            title={t("unread.aria", { count: unread })}
          >
            {unread > 99 ? "99+" : unread}
          </span>
        )}
      </span>
    </button>
  );
}

function MessageBubble({
  message,
  quoted,
  agentName,
  onReply,
}: {
  message: Message;
  quoted?: Message;
  agentName?: string;
  onReply: () => void;
}) {
  const { t } = usePreferences();
  const user = message.role === "user";
  return (
    <article
      className={`message-row ${user ? "message-user" : "message-agent"}`}
    >
      <div
        className={`message-avatar ${user ? "user-message-avatar" : "agent-message-avatar"}`}
      >
        {user ? t("chat.me") : <Bot size={16} />}
      </div>
      <div className="message-body">
        <div className="message-meta">
          <b>{user ? t("chat.you") : (agentName ?? "Agent")}</b>
          <time>{prettyTime(message.created_at)}</time>
        </div>
        {quoted && (
          <blockquote className="quoted-message">
            <b>{quoted.role === "user" ? t("chat.you") : "Agent"}</b>
            <span>{quoted.content.slice(0, 160)}</span>
          </blockquote>
        )}
        {user ? (
          <div className="message-content user-content">{message.content}</div>
        ) : (
          // Agent replies are Markdown; user text stays literal so an accidental
          // backtick or asterisk in your own message is not reinterpreted.
          <MarkdownBlock content={message.content} />
        )}
        <div className="message-actions">
          <button type="button" className="message-copy" onClick={onReply}>
            {t("composer.quote")}
          </button>
          <CopyMessage text={message.content} />
        </div>
      </div>
    </article>
  );
}

function RunIndicator({
  run,
  agent,
  text,
  onCancel,
  onRetry,
}: {
  run: Run;
  agent?: Agent;
  text: string;
  onCancel: () => void;
  onRetry: () => void;
}) {
  const { t } = usePreferences();
  const label =
    run.status === "queued"
      ? t("chat.queued")
      : run.status === "cancelling"
        ? t("chat.cancelling")
        : run.status === "interrupted"
          ? t("chat.interrupted")
          : run.status === "failed"
            ? t("chat.failed")
            : run.status === "cancelled"
              ? t("chat.cancelled")
              : t("chat.running");
  return (
    <div className="run-indicator">
      <div className="message-avatar agent-message-avatar">
        <Bot size={16} />
      </div>
      <div className="run-indicator-content">
        <div className="run-indicator-line">
          {["running", "queued", "cancelling"].includes(run.status) ? (
            <span className="thinking-dots">
              <i />
              <i />
              <i />
            </span>
          ) : (
            <CircleAlert size={14} />
          )}
          <span>
            {agent?.name ?? "Agent"} · {label}
          </span>
          {["running", "queued"].includes(run.status) && (
            <button aria-label={t("chat.stopRun")} onClick={onCancel}>
              <Square size={12} fill="currentColor" /> {t("chat.stop")}
            </button>
          )}
        </div>
        {text && <div className="streaming-copy">{text}</div>}
        {run.error_code && (
          <p className="native-error">
            {agent?.runtime === "pi-native"
              ? nativeError(run.error_code, t)
              : run.error_code}
          </p>
        )}
        {run.status === "interrupted" && (
          <span className="interrupted-copy">
            {agent?.runtime === "pi-native"
              ? t("chat.interruptedNative")
              : t("chat.interruptedLegacy")}
          </span>
        )}
        {(run.status === "failed" || run.status === "cancelled") && (
          <button className="run-retry" onClick={onRetry}>
            <RotateCcw size={12} /> {t("chat.retryRun")}
          </button>
        )}
      </div>
    </div>
  );
}

// A hit is already a bounded preview; mark the matched span so a long preview
// still shows why it matched. Only the query text is wrapped, never HTML.
function highlight(text: string, query: string) {
  if (!query) return text;
  const index = text.toLocaleLowerCase().indexOf(query.toLocaleLowerCase());
  if (index < 0) return text;
  return (
    <>
      {text.slice(0, index)}
      <mark>{text.slice(index, index + query.length)}</mark>
      {text.slice(index + query.length)}
    </>
  );
}

function ChatEmpty({ name, onFocus }: { name: string; onFocus: () => void }) {
  const { t } = usePreferences();
  return (
    <div className="chat-empty">
      <div className="empty-illustration">
        <div className="empty-orbit orbit-one" />
        <div className="empty-orbit orbit-two" />
        <div className="empty-center">
          <MessageCircle size={25} />
        </div>
        <span className="orbit-node node-one">
          <Bot size={15} />
        </span>
        <span className="orbit-node node-two">
          <span />
        </span>
        <span className="orbit-node node-three">
          <Hash size={14} />
        </span>
      </div>
      <p className="eyebrow">{t("eyebrow.emptyChat")}</p>
      <h2>{t("shell.emptyTitle")}</h2>
      <p>{t("shell.emptyBody", { name })}</p>
      <button className="text-button" onClick={onFocus}>
        {t("shell.startWriting")} <ArrowDown size={15} />
      </button>
    </div>
  );
}

function EmptyChat({
  loading,
  error,
  onRetry,
  onCreate,
}: {
  loading: boolean;
  error: string;
  onRetry: () => void;
  onCreate: () => void;
}) {
  const { t } = usePreferences();
  return (
    <div className="workspace-empty">
      <div className="workspace-empty-mark">
        <MessageCircle size={25} />
        <span />
      </div>
      <p className="eyebrow">{t("eyebrow.emptyWorkspace")}</p>
      <h2>
        {loading
          ? t("chat.preparingWorkspace")
          : error
            ? t("chat.connectionTrouble")
            : t("chat.startClear")}
      </h2>
      <p>
        {loading
          ? t("chat.syncingWorkspace")
          : error
            ? error
            : t("shell.emptyAllTitle")}
      </p>
      {loading ? (
        <LoaderCircle className="spin muted-spinner" size={19} />
      ) : error ? (
        <button className="secondary-button" onClick={onRetry}>
          <RefreshCw size={15} /> {t("app.retryConnection")}
        </button>
      ) : (
        <button className="primary-button" onClick={onCreate}>
          <Plus size={16} /> {t("shell.newConversation")}
        </button>
      )}
    </div>
  );
}

function CreateModal({
  modal,
  agents,
  groups,
  tools,
  nativeDevelopment,
  nativeReady,
  unsupported,
  onProfileSaved,
  profiles,
  onProfiles,
  initialGroupId,
  initialAgentId,
  onStartCreateAgent,
  onClose,
  onCreateAgent,
  onCreateGroup,
  onCreateConversation,
  onCreateThread,
}: {
  modal: Modal;
  agents: Agent[];
  groups: Group[];
  tools: AgentTool[];
  nativeDevelopment: boolean;
  nativeReady: boolean;
  unsupported: boolean;
  onProfileSaved: (profile: NativeProfile) => void;
  profiles: NativeProfile[];
  onProfiles: () => void;
  initialGroupId: string;
  initialAgentId: string;
  onStartCreateAgent: () => void;
  onClose: () => void;
  onCreateAgent: (
    name: string,
    tool: string,
    model: string,
    personality: string,
    instructions: string,
    profile?: NativeProfile,
  ) => Promise<void>;
  onCreateGroup: (
    name: string,
    members: string[],
    native: boolean,
    leaderId?: string,
  ) => Promise<void>;
  onCreateConversation: (agentId: string, title: string) => Promise<void>;
  onCreateThread: (groupId: string, title: string) => Promise<void>;
}) {
  const { t } = usePreferences();
  const [name, setName] = useState("");
  const [runtime, setRuntime] = useState(
    nativeDevelopment && nativeReady ? "pi-native" : "mock",
  );
  const [personality, setPersonality] = useState("");
  const [instructions, setInstructions] = useState("");
  const [chosenProfile, setProfileId] = useState<string>();
  const [discovery, setDiscovery] = useState<{
    binary_path: string;
    cwd: string;
    launcher?: "volta";
  }>();
  const [discoveryFailed, setDiscoveryFailed] = useState(false);
  const [attempt, setAttempt] = useState(0);
  const [trustSystem, setTrustSystem] = useState(false);
  useEffect(() => {
    if (modal !== "agent" || unsupported) return;
    let current = true;
    setDiscovery(undefined);
    setDiscoveryFailed(false);
    setTrustSystem(false);
    api
      .discoverPi()
      .then((value) => {
        if (current) setDiscovery(value);
      })
      .catch(() => {
        if (current) setDiscoveryFailed(true);
      });
    return () => {
      current = false;
    };
  }, [modal, unsupported, attempt]);
  const systemProfile =
    discovery?.binary_path &&
    profiles.find(
      (p) =>
        p.binary_path === discovery.binary_path &&
        p.cwd === discovery.cwd &&
        p.agent_dir === "" &&
        p.trust_mode === "personal_trusted_local" &&
        p.max_run_seconds === 120,
    );
  const offerSystem = Boolean(nativeReady && discovery?.binary_path);
  const profileId =
    chosenProfile ??
    (offerSystem
      ? (systemProfile && systemProfile.id) || "system"
      : (profiles[0]?.id ?? ""));
  const usingSystem = profileId === "system";

  const dialogRef = useRef<HTMLElement>(null);
  useEffect(() => {
    const dialog = dialogRef.current;
    const keydown = (event: KeyboardEvent) => {
      if (event.key !== "Tab" || !dialog) return;
      const elements = [...dialog.querySelectorAll<HTMLElement>("*")].filter(
        (element) =>
          element.matches(
            'button:not(:disabled),input:not(:disabled),select:not(:disabled),a[href],[tabindex="0"]',
          ),
      );
      const first = elements[0],
        last = elements[elements.length - 1];
      if (event.shiftKey && document.activeElement === first) {
        event.preventDefault();
        last?.focus();
      } else if (!event.shiftKey && document.activeElement === last) {
        event.preventDefault();
        first?.focus();
      }
    };
    dialog?.addEventListener("keydown", keydown);
    return () => {
      dialog?.removeEventListener("keydown", keydown);
    };
  }, []);
  const [modelId, setModelId] = useState("");
  const [nativeModels, setNativeModels] = useState<NativeModel[]>([]);
  const [nativeDefaultModel, setNativeDefaultModel] = useState("");
  const [nativeModelsLoading, setNativeModelsLoading] = useState(false);
  const [nativeModelsError, setNativeModelsError] = useState("");
  useEffect(() => {
    if (modal !== "agent" || runtime !== "pi-native" || !nativeDevelopment) {
      setNativeModels([]);
      setNativeDefaultModel("");
      setNativeModelsError("");
      return;
    }
    let current = true;
    setNativeModelsLoading(true);
    setNativeModelsError("");
    const request: Promise<{
      items: NativeModel[];
      default_model?: string;
      source: string;
    }> =
      profileId === "system"
        ? api.discoverPiModels()
        : profileId
          ? api.profileModels(
              profileId,
              profiles.find((profile) => profile.id === profileId)?.generation,
            )
          : Promise.resolve({ items: [], source: "pi-profile" });
    request
      .then((catalog) => {
        if (!current) return;
        setNativeModels(catalog.items);
        setNativeDefaultModel(catalog.default_model ?? "");
        setModelId((selected) => selected || catalog.default_model || "");
      })
      .catch((reason) => {
        if (current) {
          setNativeModelsError(
            reason instanceof Error
              ? reason.message
              : t("create.readModelsFailed"),
          );
          setNativeModels([]);
          setNativeDefaultModel("");
        }
      })
      .finally(() => {
        if (current) setNativeModelsLoading(false);
      });
    return () => {
      current = false;
    };
  }, [modal, runtime, nativeDevelopment, profileId, discovery]);
  const [agentId, setAgentId] = useState(
    agents.find((agent) => agent.id === initialAgentId)?.id ??
      agents[0]?.id ??
      "",
  );
  const [groupId, setGroupId] = useState(initialGroupId || groups[0]?.id || "");
  const [selected, setSelected] = useState<string[]>(
    initialGroupId ? ["__group__"] : [],
  );
  const [nativeGroup, setNativeGroup] = useState(false);
  // A leader is optional, but when several members are picked the choice must be
  // explicit here instead of being edited afterwards.
  const [leaderId, setLeaderId] = useState("");
  const [error, setError] = useState("");
  const [pending, setPending] = useState(false);
  const title =
    modal === "agent"
      ? t("shell.createAgent")
      : modal === "group"
        ? t("shell.createGroup")
        : t("shell.newConversation");
  const submit = async (event: React.FormEvent) => {
    event.preventDefault();
    setPending(true);
    setError("");
    try {
      if (modal === "agent") {
        let profile =
          runtime === "pi-native"
            ? profiles.find((p) => p.id === profileId)
            : undefined;
        if (runtime === "pi-native" && (!nativeDevelopment || !nativeReady))
          throw new Error(t("create.nativeNotEnabledShort"));
        if (runtime === "pi-native" && usingSystem) {
          if (!offerSystem || !discovery || !trustSystem)
            throw new Error(t("create.confirmHostPi"));
          profile = await api.createProfile({
            name: t("create.systemPiName"),
            binary_path: discovery.binary_path,
            cwd: discovery.cwd,
            agent_dir: "",
            trust_mode: "personal_trusted_local",
            trust_acknowledged: true,
            max_run_seconds: 120,
            // System Pi keeps the form's conservative default: a Profile
            // extension that spawns cannot start under the macOS supervisor.
            inherit_extensions: false,
            // Launcher shims must spawn to resolve themselves, so the strict
            // policy stays off for the discovered system Pi.
            deny_child_processes: false,
            skills_dirs: [],
          });
          onProfileSaved(profile);
          setProfileId(profile.id);
        }
        await onCreateAgent(
          name.trim(),
          runtime,
          modelId,
          personality.trim(),
          instructions.trim(),
          profile,
        );
      } else if (modal === "group")
        await onCreateGroup(name.trim(), selected, nativeGroup, leaderId);
      else if (
        groups.length &&
        (selected.includes("__group__") || initialGroupId)
      )
        await onCreateThread(groupId, name.trim() || t("create.newDiscussion"));
      else
        await onCreateConversation(
          agentId,
          name.trim() || t("create.newConversation"),
        );
    } catch (reason) {
      setError(nativeRequestError(reason, t));
      setPending(false);
    }
  };
  const canSubmit =
    modal === "agent"
      ? Boolean(name.trim()) &&
        (runtime === "pi-native"
          ? nativeDevelopment &&
            nativeReady &&
            (usingSystem
              ? offerSystem && trustSystem
              : profiles.some((p) => p.id === profileId))
          : runtime === "mock" || Boolean(modelId))
      : modal === "group"
        ? Boolean(name.trim()) &&
          (!nativeGroup ||
            (selected.length > 0 &&
              selected.every(
                (id) =>
                  agents.find((agent) => agent.id === id)?.runtime ===
                  "pi-native",
              )))
        : groups.length
          ? selected.includes("__group__") || initialGroupId
            ? Boolean(groupId)
            : Boolean(agentId)
          : Boolean(agentId);
  return (
    <div
      className="modal-backdrop"
      role="presentation"
      onMouseDown={(event) => {
        if (event.target === event.currentTarget) onClose();
      }}
    >
      <section
        className="create-modal"
        ref={dialogRef}
        role="dialog"
        aria-modal="true"
        aria-labelledby="modal-title"
      >
        <header>
          <div>
            <p className="eyebrow">{t("eyebrow.workspace")}</p>
            <h2 id="modal-title">{title}</h2>
          </div>
          <button
            className="icon-button"
            aria-label={t("modal.close")}
            onClick={onClose}
          >
            <X size={18} />
          </button>
        </header>
        <form onSubmit={submit}>
          {modal === "agent" ? (
            <>
              <label htmlFor="new-agent-name">{t("create.agentName")}</label>
              <input
                id="new-agent-name"
                autoFocus
                maxLength={80}
                value={name}
                onChange={(event) => setName(event.target.value)}
                placeholder={t("create.agentNamePlaceholder")}
                required
              />
              <label htmlFor="new-agent-personality">
                {t("create.agentPersonality")}
              </label>
              <textarea
                id="new-agent-personality"
                maxLength={8000}
                value={personality}
                onChange={(event) => setPersonality(event.target.value)}
                placeholder={t("create.agentPersonalityPlaceholder")}
                rows={3}
              />
              <label htmlFor="new-agent-instructions">
                {t("create.agentInstructions")}
              </label>
              <textarea
                id="new-agent-instructions"
                maxLength={8000}
                value={instructions}
                onChange={(event) => setInstructions(event.target.value)}
                placeholder={t("create.agentInstructionsPlaceholder")}
                rows={4}
              />
              <label htmlFor="new-agent-tool">{t("create.tool")}</label>
              <select
                id="new-agent-tool"
                aria-label={t("create.tool")}
                value={runtime}
                onChange={(event) => {
                  const nextTool = event.target.value;
                  setRuntime(nextTool);
                  setModelId("");
                }}
              >
                {(tools.length
                  ? tools
                  : [
                      {
                        id: "mock",
                        name: t("create.toolLocal"),
                        description: "",
                        available: true,
                      },
                      {
                        id: "pi-native",
                        name: t("create.toolNative"),
                        description: "",
                        available: true,
                      },
                    ]
                ).map((tool) => (
                  <option
                    key={tool.id}
                    value={tool.id}
                    disabled={!tool.available}
                  >
                    {toolLabel(tool, t)}
                    {tool.available ? "" : t("create.toolUnavailable")}
                  </option>
                ))}
              </select>
              <p className="field-hint">{t("create.toolHint")}</p>
              {runtime === "pi-native" && nativeDevelopment && (
                <>
                  <label htmlFor="new-agent-profile">
                    {t("create.existingProfile")}
                  </label>
                  <select
                    id="new-agent-profile"
                    value={profileId}
                    onChange={(e) => setProfileId(e.target.value)}
                    required
                  >
                    {offerSystem && !systemProfile && (
                      <option value="system">{t("create.systemPi")}</option>
                    )}
                    {!offerSystem && !profiles.length && (
                      <option value="">{t("create.noProfile")}</option>
                    )}
                    {profiles.map((p) => (
                      <option key={p.id} value={p.id}>
                        {p.name} · v{p.generation}
                      </option>
                    ))}
                  </select>
                  {usingSystem && discovery && (
                    <>
                      <p className="field-hint">
                        {t("create.systemPiHintPrefix")}{" "}
                        <code>{discovery.binary_path}</code>
                        {t("create.systemPiHintMiddle")}{" "}
                        <code>{discovery.cwd}</code>
                        {t("create.systemPiHintSuffix")}
                      </p>
                      {discovery.launcher === "volta" && (
                        <p className="field-hint">{t("create.voltaHint")}</p>
                      )}
                      <label className="native-confirm">
                        <input
                          type="checkbox"
                          checked={trustSystem}
                          onChange={(e) => setTrustSystem(e.target.checked)}
                        />
                        {t("create.trust")}
                      </label>
                    </>
                  )}
                  {modal === "agent" && !nativeReady && (
                    <p className="field-hint">
                      {unsupported
                        ? t("create.platformUnsupported")
                        : t("create.extensionRequired")}
                    </p>
                  )}
                  <button
                    type="button"
                    className="text-button"
                    onClick={onProfiles}
                  >
                    {t("create.customProfile")}
                  </button>
                </>
              )}
              {!unsupported &&
                (runtime === "pi-native" || !nativeDevelopment) && (
                  <>
                    {discoveryFailed ? (
                      <p role="alert">{t("create.discoveryFailed")}</p>
                    ) : discovery && !discovery.binary_path ? (
                      <p className="field-hint">
                        {t("create.discoveryHint", {
                          command:
                            "npm install -g --ignore-scripts @earendil-works/pi-coding-agent",
                          pi: "pi",
                        })}
                      </p>
                    ) : null}
                    {(discoveryFailed ||
                      (discovery && !discovery.binary_path)) && (
                      <button
                        type="button"
                        className="text-button"
                        onClick={() => setAttempt((n) => n + 1)}
                      >
                        {t("create.redetect")}
                      </button>
                    )}
                    {!nativeDevelopment && (
                      <div className="native-setup-guidance">
                        <p>
                          {discovery?.binary_path ? (
                            <>
                              {t("create.foundPi")}
                              <code>{discovery.binary_path}</code>.
                            </>
                          ) : (
                            t("create.nativeNotEnabled")
                          )}{" "}
                          {t("create.nativeNotEnabledHint")}
                        </p>
                        <p>{t("create.restartSteps")}</p>
                        <pre>
                          <code>
                            groupbot desktop --data-dir "$HOME/.groupbot-native"
                          </code>
                        </pre>
                        <p>{t("create.loginHint")}</p>
                      </div>
                    )}
                  </>
                )}
              {unsupported && !nativeDevelopment && (
                <p className="field-hint">{t("create.unsupportedHost")}</p>
              )}
              {runtime === "pi-native" && nativeDevelopment && (
                <>
                  <label htmlFor="new-agent-model">
                    {t("create.modelLabel")}
                  </label>
                  <select
                    id="new-agent-model"
                    value={modelId}
                    onChange={(event) => setModelId(event.target.value)}
                    disabled={nativeModelsLoading}
                  >
                    <option value="">
                      {nativeDefaultModel
                        ? t("create.useProfileDefault", {
                            model: nativeDefaultModel,
                          })
                        : t("create.usePiDefault")}
                    </option>
                    {nativeModels.map((model) => (
                      <option key={model.id} value={model.id}>
                        {model.name} · {model.provider}
                      </option>
                    ))}
                  </select>
                  {nativeModelsLoading && (
                    <p className="field-hint">{t("create.readingModels")}</p>
                  )}
                  {nativeModelsError && (
                    <p className="field-hint" role="alert">
                      {nativeModelsError}
                    </p>
                  )}
                  {!nativeModelsLoading &&
                    !nativeModelsError &&
                    nativeModels.length === 0 && (
                      <p className="field-hint">{t("create.noExtraModels")}</p>
                    )}
                </>
              )}
            </>
          ) : modal === "group" ? (
            <>
              <label htmlFor="new-group-name">{t("create.groupName")}</label>
              <input
                id="new-group-name"
                autoFocus
                maxLength={80}
                value={name}
                onChange={(event) => setName(event.target.value)}
                placeholder={t("create.groupNamePlaceholder")}
                required
              />
              <span className="field-label">
                {nativeGroup ? t("create.nativeMembers") : t("create.members")}
              </span>
              {nativeDevelopment && (
                <div className="native-group-choice">
                  <label>
                    <input
                      type="checkbox"
                      checked={nativeGroup}
                      onChange={(event) => {
                        const enabled = event.target.checked;
                        setNativeGroup(enabled);
                        setSelected((items) =>
                          items.filter((id) =>
                            agents.some(
                              (agent) =>
                                agent.id === id &&
                                (agent.runtime === "pi-native") === enabled,
                            ),
                          ),
                        );
                      }}
                    />
                    {t("create.useNativeMembers")}
                  </label>
                  <p className="field-hint">{t("create.groupNativeHint")}</p>
                </div>
              )}
              <div className="member-picker">
                {agents.length === 0 ? (
                  <p>{t("create.groupAfterCreate")}</p>
                ) : (
                  agents
                    .filter((agent) =>
                      nativeGroup
                        ? agent.runtime === "pi-native"
                        : agent.runtime !== "pi-native",
                    )
                    .map((agent) => (
                      <label key={agent.id}>
                        <input
                          type="checkbox"
                          checked={selected.includes(agent.id)}
                          onChange={() =>
                            setSelected((items) => {
                              const next = items.includes(agent.id)
                                ? items.filter((item) => item !== agent.id)
                                : [...items, agent.id];
                              // Dropping the leader from the member set must not
                              // leave a leader who is not a member.
                              setLeaderId((current) =>
                                next.includes(current) ? current : "",
                              );
                              return next;
                            })
                          }
                        />
                        <Bot size={15} />
                        <span>
                          {agent.name}
                          {nativeGroup ? t("create.nativeTag") : ""}
                        </span>
                      </label>
                    ))
                )}
              </div>
              {nativeGroup && selected.length === 0 && (
                <p className="field-hint native-group-hint">
                  {t("create.groupNeedsNative")}
                </p>
              )}
              {selected.length > 1 && (
                <>
                  <label htmlFor="new-group-leader">
                    {t("create.groupLeader")}
                  </label>
                  <select
                    id="new-group-leader"
                    value={selected.includes(leaderId) ? leaderId : ""}
                    onChange={(event) => setLeaderId(event.target.value)}
                  >
                    <option value="">{t("create.noLeader")}</option>
                    {selected.map((id) => {
                      const member = agents.find((agent) => agent.id === id);
                      return (
                        <option key={id} value={id}>
                          {member?.name ?? id}
                        </option>
                      );
                    })}
                  </select>
                  <p className="field-hint">{t("create.groupLeaderHint")}</p>
                </>
              )}
            </>
          ) : (
            <>
              <label htmlFor="new-conversation-name">
                {t("modal.conversationTitle")}
              </label>
              <input
                id="new-conversation-name"
                autoFocus
                maxLength={120}
                value={name}
                onChange={(event) => setName(event.target.value)}
                placeholder={t("modal.namePlaceholder")}
              />
              {groups.length > 0 && (
                <>
                  <span className="field-label">
                    {t("modal.conversationType")}
                  </span>
                  <div className="choice-row">
                    <button
                      type="button"
                      className={
                        !selected.includes("__group__")
                          ? "choice selected"
                          : "choice"
                      }
                      onClick={() => setSelected([])}
                    >
                      <Bot size={16} /> {t("modal.privateChat")}
                    </button>
                    <button
                      type="button"
                      className={
                        selected.includes("__group__")
                          ? "choice selected"
                          : "choice"
                      }
                      onClick={() => setSelected(["__group__"])}
                    >
                      <Users size={16} /> {t("modal.groupDiscussion")}
                    </button>
                  </div>
                </>
              )}
              {selected.includes("__group__") ? (
                <>
                  <label htmlFor="new-thread-group">
                    {t("modal.chooseGroup")}
                  </label>
                  <select
                    id="new-thread-group"
                    value={groupId}
                    onChange={(event) => setGroupId(event.target.value)}
                  >
                    {groups.map((group) => (
                      <option key={group.id} value={group.id}>
                        {group.name}
                      </option>
                    ))}
                  </select>
                </>
              ) : (
                <>
                  <label htmlFor="new-conversation-agent">
                    {t("modal.chooseAgent")}
                  </label>
                  <select
                    id="new-conversation-agent"
                    value={agentId}
                    onChange={(event) => setAgentId(event.target.value)}
                  >
                    {agents.map((agent) => (
                      <option key={agent.id} value={agent.id}>
                        {agent.name} · {agent.runtime}
                      </option>
                    ))}
                  </select>
                  {agents.length === 0 && (
                    <p className="field-hint">
                      {t("modal.noAgents")}
                      <button
                        type="button"
                        className="inline-link"
                        onClick={onStartCreateAgent}
                      >
                        {t("modal.createFirst")}
                      </button>
                    </p>
                  )}
                </>
              )}
            </>
          )}
          {error && (
            <p className="field-error" role="alert">
              {error}
            </p>
          )}
          <footer>
            <button
              type="button"
              className="secondary-button"
              onClick={onClose}
            >
              {t("modal.cancel")}
            </button>
            <button
              className="primary-button"
              type="submit"
              disabled={!canSubmit || pending}
            >
              {pending ? (
                <>
                  <LoaderCircle className="spin" size={16} />{" "}
                  {t("modal.creating")}
                </>
              ) : (
                <>
                  <Plus size={16} /> {t("modal.create")}
                </>
              )}
            </button>
          </footer>
        </form>
      </section>
    </div>
  );
}

// Agent configuration was create-only in the Web shell: the API has accepted
// PATCH /agents/{id} all along. The editor stays collapsed so the entity grid
// keeps its density.
function AgentEditor({
  agent,
  onSaved,
}: {
  agent: Agent;
  onSaved: () => void;
}) {
  const { t } = usePreferences();
  const [open, setOpen] = useState(false);
  const [name, setName] = useState(agent.name);
  const [instructions, setInstructions] = useState(agent.instructions);
  const [personality, setPersonality] = useState(agent.personality);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState("");

  const dirty =
    name.trim() !== agent.name ||
    instructions !== agent.instructions ||
    personality !== agent.personality;

  const close = () => {
    if (pending) return;
    setName(agent.name);
    setInstructions(agent.instructions);
    setPersonality(agent.personality);
    setError("");
    setOpen(false);
  };

  if (!open)
    return (
      <button
        className="text-button entity-action"
        onClick={() => setOpen(true)}
        aria-expanded={false}
      >
        <Settings2 size={14} /> {t("agents.edit")}
      </button>
    );

  return (
    <form
      className="entity-editor"
      aria-label={t("agentEdit.aria", { name: agent.name })}
      onSubmit={async (event) => {
        event.preventDefault();
        if (!name.trim()) {
          setError(t("agentEdit.nameRequired"));
          return;
        }
        setPending(true);
        setError("");
        try {
          await api.updateAgent(agent.id, {
            name: name.trim(),
            instructions,
            personality,
          });
          setOpen(false);
          onSaved();
        } catch (e) {
          setError(nativeRequestError(e, t));
        } finally {
          setPending(false);
        }
      }}
    >
      <label htmlFor={`agent-name-${agent.id}`}>{t("agentEdit.name")}</label>
      <input
        id={`agent-name-${agent.id}`}
        required
        maxLength={80}
        value={name}
        onChange={(e) => setName(e.target.value)}
      />
      <label htmlFor={`agent-personality-${agent.id}`}>
        {t("agentEdit.style")}
      </label>
      <textarea
        id={`agent-personality-${agent.id}`}
        rows={2}
        maxLength={8000}
        value={personality}
        onChange={(e) => setPersonality(e.target.value)}
      />
      <label htmlFor={`agent-instructions-${agent.id}`}>
        {t("agentEdit.instructions")}
      </label>
      <textarea
        id={`agent-instructions-${agent.id}`}
        rows={3}
        maxLength={8000}
        value={instructions}
        onChange={(e) => setInstructions(e.target.value)}
      />
      <p className="field-hint">{t("agentEdit.hint")}</p>
      {agent.runtime === "pi-native" && (
        <ToolPolicyCard kind="agent" id={agent.id} name={agent.name} />
      )}
      {agent.runtime === "pi-native" && (
        <ScheduleManager agent={agent} onError={setError} />
      )}
      {error && (
        <p className="field-error" role="alert">
          {error}
        </p>
      )}
      <div className="entity-editor-actions">
        <button
          className="secondary-button"
          type="button"
          onClick={close}
          disabled={pending}
        >
          {t("agentEdit.cancel")}
        </button>
        <button
          className="primary-button"
          type="submit"
          disabled={pending || !dirty}
        >
          {pending ? t("common.saving") : t("common.saveChanges")}
        </button>
      </div>
    </form>
  );
}

// Group membership was fixed at creation time. The API already exposes
// PUT/DELETE /groups/{id}/members/{agent}; this surfaces it with the server's
// own constraints spelled out: a native group only admits native Agents, and a
// member with active work cannot be removed.
function GroupMembersEditor({
  group,
  agents,
  onSaved,
}: {
  group: Group;
  agents: Agent[];
  onSaved: () => void;
}) {
  const { t } = usePreferences();
  const [members, setMembers] = useState<Member[]>([]);
  const [loading, setLoading] = useState(true);
  const [pendingAgent, setPendingAgent] = useState("");
  const [error, setError] = useState("");

  const load = async () => {
    setLoading(true);
    setError("");
    try {
      setMembers(await api.members(group.id));
    } catch (e) {
      setError(nativeRequestError(e, t));
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    void load();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [group.id]);

  const memberIDs = new Set(members.map((m) => m.agent_id));
  // A native group rejects non-native Agents, so only offer what the server
  // would accept instead of letting the request fail after the click.
  const addable = agents.filter(
    (a) =>
      !memberIDs.has(a.id) &&
      (group.native ? a.runtime === "pi-native" : a.runtime !== "pi-native"),
  );

  const toggle = async (agentId: string, present: boolean) => {
    setPendingAgent(agentId);
    setError("");
    try {
      await api.setGroupMember(group.id, agentId, present);
      await load();
      onSaved();
    } catch (e) {
      setError(nativeRequestError(e, t));
    } finally {
      setPendingAgent("");
    }
  };

  return (
    <section
      className="entity-editor"
      aria-label={t("members.aria", { name: group.name })}
    >
      {loading && members.length === 0 ? (
        <p role="status">{t("members.loading")}</p>
      ) : (
        <ul className="member-editor-list">
          {members.length === 0 && <li>{t("members.empty")}</li>}
          {members.map((member) => (
            <li key={member.agent_id}>
              <span>
                {member.name}
                {group.leader_id === member.agent_id && (
                  <span className="owner-tag">{t("members.leader")}</span>
                )}
              </span>
              <button
                className="text-button"
                disabled={pendingAgent === member.agent_id}
                onClick={() => void toggle(member.agent_id, false)}
              >
                {pendingAgent === member.agent_id
                  ? t("members.removing")
                  : t("members.remove")}
              </button>
            </li>
          ))}
        </ul>
      )}
      {addable.length === 0 && (
        <p className="field-hint">
          {group.native ? t("members.noNative") : t("members.noMock")}
        </p>
      )}
      {addable.length > 0 && (
        <>
          <p className="field-hint">
            {group.native ? t("members.onlyNative") : t("members.onlyMock")}
          </p>
          <ul className="member-editor-list">
            {addable.map((agent) => (
              <li key={agent.id}>
                <span>{agent.name}</span>
                <button
                  className="text-button"
                  disabled={pendingAgent === agent.id}
                  onClick={() => void toggle(agent.id, true)}
                >
                  {pendingAgent === agent.id
                    ? t("members.adding")
                    : t("members.add")}
                </button>
              </li>
            ))}
          </ul>
        </>
      )}
      <p className="field-hint">{t("members.removeHint")}</p>
      {error && (
        <p className="field-error" role="alert">
          {error}
        </p>
      )}
    </section>
  );
}

// The group name and leader were fixed at creation; PATCH /groups/{id} already
// supports both. The leader list is limited to current members because the
// server rejects a leader who is not an active member.
function GroupEditor({
  group,
  onSaved,
}: {
  group: Group;
  onSaved: () => void;
}) {
  const { t } = usePreferences();
  const [name, setName] = useState(group.name);
  const [members, setMembers] = useState<Member[]>([]);
  const [leader, setLeader] = useState(group.leader_id);
  const [loading, setLoading] = useState(true);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    let active = true;
    setLoading(true);
    void api
      .members(group.id)
      .then((items) => {
        if (active) setMembers(items);
      })
      .catch((e) => {
        if (active) setError(nativeRequestError(e, t));
      })
      .finally(() => {
        if (active) setLoading(false);
      });
    return () => {
      active = false;
    };
  }, [group.id]);

  const dirty = name.trim() !== group.name || leader !== group.leader_id;

  return (
    <form
      className="entity-editor"
      aria-label={t("groupEditor.editAria", { name: group.name })}
      onSubmit={async (event) => {
        event.preventDefault();
        if (!name.trim()) {
          setError(t("groupEditor.nameRequired"));
          return;
        }
        setPending(true);
        setError("");
        try {
          await api.updateGroup(group.id, {
            name: name.trim(),
            leader_id: leader,
          });
          onSaved();
        } catch (e) {
          setError(nativeRequestError(e, t));
        } finally {
          setPending(false);
        }
      }}
    >
      <label htmlFor={`group-name-${group.id}`}>
        {t("groupEditor.nameLabel")}
      </label>
      <input
        id={`group-name-${group.id}`}
        required
        maxLength={120}
        value={name}
        onChange={(e) => setName(e.target.value)}
      />
      <label htmlFor={`group-leader-${group.id}`}>
        {t("groupEditor.leaderLabel")}
      </label>
      <select
        id={`group-leader-${group.id}`}
        value={leader}
        disabled={loading}
        onChange={(e) => setLeader(e.target.value)}
      >
        <option value="">{t("groupEditor.unassigned")}</option>
        {members.map((member) => (
          <option key={member.agent_id} value={member.agent_id}>
            {member.name}
          </option>
        ))}
      </select>
      <p className="field-hint">{t("groupEditor.leaderHint")}</p>
      {error && (
        <p className="field-error" role="alert">
          {error}
        </p>
      )}
      <div className="entity-editor-actions">
        <button
          className="secondary-button"
          type="button"
          onClick={() => {
            setName(group.name);
            setLeader(group.leader_id);
            setError("");
          }}
          disabled={pending}
        >
          {t("common.revert")}
        </button>
        <button
          className="primary-button"
          type="submit"
          disabled={pending || !dirty}
        >
          {pending ? t("common.saving") : t("common.saveChanges")}
        </button>
      </div>
    </form>
  );
}

// Group management is one surface: pick a group on the left, then work inside
// its overview, members, tasks and goals. Tasks and goals are group-scoped, so
// they are tabs here rather than peers of "Messages" in the primary rail.
function GroupManagement({
  groups,
  agents,
  conversations,
  checksEnabled,
  initialGroupId,
  initialTab,
  onCreateGroup,
  onSelectConversation,
  onArchiveResource,
  onRefresh,
  onError,
}: {
  groups: Group[];
  agents: Agent[];
  conversations: Conversation[];
  checksEnabled: boolean;
  initialGroupId: string;
  initialTab: GroupTab;
  onCreateGroup: () => void;
  onSelectConversation: (id: string) => void;
  onArchiveResource: (kind: "group", id: string) => Promise<void>;
  onRefresh: () => void;
  onError: (message: string) => void;
}) {
  const { t } = usePreferences();
  const [selectedID, setSelectedID] = useState(initialGroupId);
  const [tab, setTab] = useState<GroupTab>(initialTab);
  const selected =
    groups.find((group) => group.id === selectedID) ?? groups[0] ?? null;

  useEffect(() => {
    if (initialGroupId) {
      setSelectedID(initialGroupId);
      setTab(initialTab);
    }
  }, [initialGroupId, initialTab]);

  useEffect(() => {
    if (groups.length && !groups.some((group) => group.id === selectedID))
      setSelectedID(groups[0].id);
  }, [groups, selectedID]);

  if (groups.length === 0)
    return (
      <div className="management-empty">
        <Users size={24} />
        <b>{t("groups.empty")}</b>
        <span>{t("groups.emptyHint")}</span>
        <button className="text-button" onClick={onCreateGroup}>
          <Plus size={15} /> {t("groups.create")}
        </button>
      </div>
    );

  // An explicit map keeps each tab's label tied to its id; deriving the key from
  // the id string produced groups.tabSchedule, which does not exist.
  const groupTabKeys: Record<GroupTab, string> = {
    overview: "groups.tabOverview",
    members: "groups.tabMembers",
    tasks: "groups.tabTasks",
    goals: "groups.tabGoals",
    knowledge: "groups.tabKnowledge",
    governance: "groups.tabGovernance",
    schedule: "groups.tabSchedules",
  };
  const tabs: GroupTab[] = [
    "overview",
    "members",
    "tasks",
    "goals",
    "knowledge",
    "governance",
    "schedule",
  ];

  return (
    <div className="group-management">
      <aside className="group-management-list" aria-label={t("groups.list")}>
        <div className="group-list-heading">
          <span>{t("groups.label")}</span>
          <button
            className="icon-button"
            aria-label={t("groups.create")}
            onClick={onCreateGroup}
          >
            <Plus size={16} />
          </button>
        </div>
        <ul>
          {groups.map((group) => (
            <li key={group.id}>
              <button
                className={`group-list-item ${group.id === selected?.id ? "active" : ""}`}
                aria-current={group.id === selected?.id ? "true" : undefined}
                onClick={() => setSelectedID(group.id)}
              >
                <span className="group-list-avatar">
                  <Users size={14} />
                </span>
                <span className="group-list-copy">
                  <b>{group.name}</b>
                  <small>
                    {group.native ? t("groups.native") : t("groups.localTest")}{" "}
                    · {shortId(group.id)}
                  </small>
                </span>
              </button>
            </li>
          ))}
        </ul>
      </aside>
      {selected && (
        <section className="group-management-detail" aria-label={selected.name}>
          <header className="group-detail-heading">
            <div>
              <h2>{selected.name}</h2>
              <p>
                {selected.native
                  ? t("groups.nativeManual")
                  : t("groups.localTestGroup")}{" "}
                · {t("groups.groupIdLabel")} {shortId(selected.id)}
              </p>
            </div>
            <button
              className="secondary-button"
              onClick={() => {
                const conversation = conversations.find(
                  (item) => item.id === selected.main_conversation_id,
                );
                if (conversation) onSelectConversation(conversation.id);
                else onError(t("groups.mainConversationMissing"));
              }}
            >
              <MessageCircle size={14} /> {t("groups.startDiscussion")}
            </button>
          </header>
          <div
            className="group-detail-tabs"
            role="tablist"
            aria-label={t("groups.categoryAria")}
          >
            {tabs.map((id) => (
              <button
                key={id}
                role="tab"
                aria-selected={tab === id}
                className={`context-tab ${tab === id ? "active" : ""}`}
                onClick={() => setTab(id)}
              >
                {t(groupTabKeys[id])}
              </button>
            ))}
          </div>
          <div className="group-detail-body">
            {tab === "overview" && (
              <div className="group-overview">
                <GroupEditor group={selected} onSaved={onRefresh} />
                <ToolPolicyCard
                  kind="group"
                  id={selected.id}
                  name={selected.name}
                  onError={onError}
                />
                <p className="field-hint">{t("groups.archiveHint")}</p>
                <button
                  className="text-button"
                  onClick={() => void onArchiveResource("group", selected.id)}
                >
                  <Archive size={14} /> {t("groups.archive")}
                </button>
              </div>
            )}
            {tab === "members" && (
              <GroupMembersEditor
                group={selected}
                agents={agents}
                onSaved={onRefresh}
              />
            )}
            {tab === "tasks" && (
              <TaskManager
                groups={[selected]}
                checksEnabled={checksEnabled}
                onError={onError}
                initialGroupId={selected.id}
              />
            )}
            {tab === "knowledge" && (
              <GroupKnowledge group={selected} onError={onError} />
            )}
            {tab === "governance" && (
              <>
                <GroupGovernance group={selected} onError={onError} />
                <IMBindings group={selected} onError={onError} />
              </>
            )}
            {tab === "goals" && (
              <GoalsManager
                groups={[selected]}
                onError={onError}
                initialGroupId={selected.id}
              />
            )}
            {tab === "schedule" && (
              <ScheduleManager group={selected} onError={onError} />
            )}
          </div>
        </section>
      )}
    </div>
  );
}

// Common IM behaviour: the conversation's own detail rail can add or remove
// group members without leaving the chat. The full surface stays one click away
// for leader, rename and tool policy.
function ContextMembers({
  group,
  agents,
  onChanged,
  onManage,
}: {
  group: Group;
  agents: Agent[];
  onChanged: () => void;
  onManage: () => void;
}) {
  const { t } = usePreferences();
  const [members, setMembers] = useState<Member[]>([]);
  const [loading, setLoading] = useState(true);
  const [pending, setPending] = useState("");
  const [error, setError] = useState("");
  const [adding, setAdding] = useState(false);

  const load = async () => {
    setLoading(true);
    try {
      setMembers(await api.members(group.id));
      setError("");
    } catch (e) {
      setError(nativeRequestError(e, t));
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    void load();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [group.id]);

  const memberIDs = new Set(members.map((m) => m.agent_id));
  // Native groups only admit native Agents; the server enforces the same rule.
  const addable = agents.filter(
    (a) =>
      !memberIDs.has(a.id) &&
      (group.native ? a.runtime === "pi-native" : a.runtime !== "pi-native"),
  );

  const toggle = async (agentId: string, present: boolean) => {
    setPending(agentId);
    setError("");
    try {
      await api.setGroupMember(group.id, agentId, present);
      await load();
      onChanged();
    } catch (e) {
      setError(nativeRequestError(e, t));
    } finally {
      setPending("");
    }
  };

  return (
    <section className="context-section">
      <div className="context-section-title">
        <h3>{t("ctxMembers.title")}</h3>
        <button
          className="text-button"
          onClick={() => setAdding((value) => !value)}
          aria-expanded={adding}
          disabled={addable.length === 0}
        >
          {adding ? t("ctxMembers.collapse") : t("ctxMembers.add")}
        </button>
      </div>
      {loading && members.length === 0 ? (
        <p className="context-muted">{t("ctxMembers.loading")}</p>
      ) : members.length === 0 ? (
        <p className="context-muted">{t("ctxMembers.empty")}</p>
      ) : (
        members.map((member, index) => (
          <div className="member-row" key={member.agent_id}>
            <span className={`member-avatar avatar-${index % 4}`}>
              <Bot size={14} />
            </span>
            <span className="member-name">{member.name}</span>
            {group.leader_id === member.agent_id && (
              <span className="owner-tag">{t("ctxMembers.leader")}</span>
            )}
            <button
              className="member-remove"
              aria-label={t("ctxMembers.removeAria", { name: member.name })}
              title={t("ctxMembers.removeTitle")}
              disabled={pending === member.agent_id}
              onClick={() => void toggle(member.agent_id, false)}
            >
              <X size={13} />
            </button>
          </div>
        ))
      )}
      {adding && addable.length > 0 && (
        <div className="member-add-list">
          {addable.map((agent) => (
            <div className="member-row" key={agent.id}>
              <span className="member-avatar avatar-add">
                <Bot size={14} />
              </span>
              <span className="member-name">{agent.name}</span>
              <button
                className="text-button"
                disabled={pending === agent.id}
                onClick={() => void toggle(agent.id, true)}
              >
                {pending === agent.id
                  ? t("ctxMembers.adding")
                  : t("ctxMembers.addMember")}
              </button>
            </div>
          ))}
        </div>
      )}
      {addable.length === 0 && (
        <p className="context-muted">
          {group.native ? t("ctxMembers.noNative") : t("ctxMembers.noMock")}
        </p>
      )}
      {error && (
        <p className="native-error" role="alert">
          {error}
        </p>
      )}
      <button className="text-button context-manage" onClick={onManage}>
        {t("ctxMembers.manage")} <ArrowRight size={13} />
      </button>
    </section>
  );
}

function SectionOverlay({
  section,
  locale,
  theme,
  setLocale,
  setTheme,
  modalOpen,
  agents,
  groups,
  conversations,
  models,
  serviceStatus,
  profiles,
  onProfileSaved,
  onRefreshProfiles,
  onClose,
  onCreateAgent,
  onCreateGroup,
  onNewConversation,
  onSelectConversation,
  onArchiveResource,
  onInstall,
  onSignOut,
  onRefresh,
  onError,
  onOpenInboxItem,
  memoryFocus,
  managementGroupId,
  managementGroupTab,
}: {
  section: Section;
  locale: Locale;
  theme: Theme;
  setLocale: (next: Locale) => void;
  setTheme: (next: Theme) => void;
  modalOpen: boolean;
  agents: Agent[];
  groups: Group[];
  conversations: Conversation[];
  models: Model[];
  serviceStatus?: ServiceStatus;
  profiles: NativeProfile[];
  onProfileSaved: (p: NativeProfile) => void;
  onRefreshProfiles: () => Promise<void>;
  onClose: () => void;
  onCreateAgent: () => void;
  onCreateGroup: () => void;
  onNewConversation: (agentId?: string) => void;
  onSelectConversation: (id: string) => void;
  onArchiveResource: (
    kind: "agent" | "group" | "conversation",
    id: string,
  ) => Promise<void>;
  onInstall?: () => void;
  onSignOut: () => void;
  onRefresh: () => void;
  onError: (message: string) => void;
  onOpenInboxItem: (item: import("../lib/types").HumanInboxItem) => void;
  memoryFocus: { scope: string; id: string } | null;
  managementGroupId: string;
  managementGroupTab: GroupTab;
}) {
  const { t } = usePreferences();
  // The overlay header title is the section name, so it comes from the
  // dictionary rather than a chain of literals.
  const title = t(`section.${section}`);
  return (
    <div className="section-overlay" inert={modalOpen}>
      <header>
        <div>
          <p className="eyebrow">
            {t("eyebrow.workspaceSection", { section: t(`section.${section}`) })}
          </p>
          <h1>{title}</h1>
        </div>
        <button className="secondary-button" onClick={onClose}>
          <ArrowLeft size={15} /> {t("shell.backToChats")}
        </button>
      </header>
      {section === "agents" ? (
        <>
          <div className="section-intro">
            <div>
              <h2>{t("agents.title")}</h2>
              <p>{t("agents.subtitle")}</p>
            </div>
            <button className="primary-button" onClick={onCreateAgent}>
              <Plus size={16} /> {t("agents.create")}
            </button>
          </div>
          {agents.length === 0 ? (
            <div className="management-empty">
              <Bot size={24} />
              <b>{t("agents.empty")}</b>
              <span>{t("agents.emptyHint")}</span>
              <button className="text-button" onClick={onCreateAgent}>
                <Plus size={15} /> {t("agents.create")}
              </button>
            </div>
          ) : (
            <div className="entity-grid">
              {agents.map((agent) => (
                <article className="entity-card" key={agent.id}>
                  <div className="entity-avatar">
                    <Bot size={18} />
                  </div>
                  <div className="entity-copy">
                    <h3>{agent.name}</h3>
                    <p>
                      {agent.runtime === "pi-native"
                        ? t("agents.nativeTrusted")
                        : agent.runtime === "pi"
                          ? `${agent.model_id || "Pi runtime"} · Pi`
                          : agent.runtime === "codex"
                            ? `${agent.model_id} · Codex`
                            : agent.runtime === "acp"
                              ? `${agent.model_id} · ACP bridge`
                              : t("agents.mockRuntime")}
                    </p>
                  </div>
                  <span className="entity-state">
                    <span />{" "}
                    {agent.runtime === "pi-native"
                      ? t("agents.bound")
                      : t("agents.available")}
                  </span>
                  <button
                    className="secondary-button entity-action"
                    onClick={() => onNewConversation(agent.id)}
                  >
                    <MessageCircle size={14} /> {t("agents.newChat")}
                  </button>
                  <button
                    className="text-button entity-action"
                    onClick={() => void onArchiveResource("agent", agent.id)}
                  >
                    <Archive size={14} /> {t("agents.archive")}
                  </button>
                  <AgentEditor agent={agent} onSaved={onRefresh} />
                  {agent.runtime === "pi-native" && (
                    <NativeProfileBinding
                      agentId={agent.id}
                      profiles={profiles}
                      onChanged={onRefresh}
                    />
                  )}
                </article>
              ))}
            </div>
          )}
        </>
      ) : null}
      {section === "groups" ? (
        <GroupManagement
          groups={groups}
          agents={agents}
          conversations={conversations}
          checksEnabled={Boolean(serviceStatus?.native_development)}
          initialGroupId={managementGroupId}
          initialTab={managementGroupTab}
          onCreateGroup={onCreateGroup}
          onSelectConversation={onSelectConversation}
          onArchiveResource={onArchiveResource}
          onRefresh={onRefresh}
          onError={onError}
        />
      ) : null}

      {section === "schedules" && (
        <ScheduleOverview groups={groups} agents={agents} onError={onError} />
      )}
      {section === "inbox" && (
        <HumanInbox onError={onError} onOpenItem={onOpenInboxItem} />
      )}
      {section === "memories" && (
        <MemoryManager
          key={
            memoryFocus ? `${memoryFocus.scope}:${memoryFocus.id}` : "memory"
          }
          agents={agents}
          groups={groups}
          conversations={conversations}
          focus={memoryFocus}
          onError={onError}
        />
      )}
      {section === "usage" && <UsageOverview onError={onError} />}
      {section === "settings" && (
        <div className="settings-layout">
          <section className="settings-card" aria-label={t("prefs.title")}>
            <div className="settings-card-head">
              <div className="context-icon blue">
                <Sun size={16} />
              </div>
              <div>
                <h2>{t("prefs.title")}</h2>
                <p>{t("prefs.subtitle")}</p>
              </div>
            </div>
            <div className="settings-row">
              <span>{t("prefs.theme")}</span>
              <div
                className="pref-toggle"
                role="group"
                aria-label={t("prefs.theme")}
              >
                <button
                  type="button"
                  className={theme === "light" ? "active" : ""}
                  aria-pressed={theme === "light"}
                  onClick={() => setTheme("light")}
                >
                  <Sun size={13} /> {t("prefs.themeLight")}
                </button>
                <button
                  type="button"
                  className={theme === "dark" ? "active" : ""}
                  aria-pressed={theme === "dark"}
                  onClick={() => setTheme("dark")}
                >
                  <Moon size={13} /> {t("prefs.themeDark")}
                </button>
              </div>
            </div>
            <div className="settings-row">
              <span>{t("prefs.language")}</span>
              <div
                className="pref-toggle"
                role="group"
                aria-label={t("prefs.language")}
              >
                <button
                  type="button"
                  className={locale === "zh" ? "active" : ""}
                  aria-pressed={locale === "zh"}
                  onClick={() => setLocale("zh")}
                >
                  {t("prefs.languageZh")}
                </button>
                <button
                  type="button"
                  className={locale === "en" ? "active" : ""}
                  aria-pressed={locale === "en"}
                  onClick={() => setLocale("en")}
                >
                  {t("prefs.languageEn")}
                </button>
              </div>
            </div>
            <p className="settings-note">{t("prefs.note")}</p>
          </section>
          {serviceStatus?.native_development && (
            <ProfileManager
              profiles={profiles}
              verifyCLI={Boolean(serviceStatus.native_chat_ready)}
              onSaved={onProfileSaved}
              onRefresh={onRefreshProfiles}
            />
          )}
          <MCPServerManager onError={onError} />
          <APITokenManager onError={onError} />
          <section className="settings-card">
            <div className="settings-card-head">
              <div className="context-icon blue">
                <Activity size={16} />
              </div>
              <div>
                <h2>{t("settings.serviceStatus")}</h2>
                <p>{t("settings.serviceSub")}</p>
              </div>
              <button
                className="icon-button"
                aria-label={t("settings.refresh")}
                onClick={onRefresh}
              >
                <RefreshCw size={15} />
              </button>
            </div>
            <div className="settings-row">
              <span>{t("settings.apiService")}</span>
              <span className="healthy-label">
                <span /> {t("settings.connected")}
              </span>
            </div>
            <div className="settings-row">
              <span>{t("settings.eventTransport")}</span>
              <span>{t("settings.sse")}</span>
            </div>
            <div className="settings-row">
              <span>{t("settings.currentAgents")}</span>
              <span>{agents.length}</span>
            </div>
            <div className="settings-row">
              <span>{t("settings.groups")}</span>
              <span>{groups.length}</span>
            </div>
          </section>
          <section className="settings-card">
            <div className="settings-card-head">
              <div className="context-icon violet">
                <Bot size={16} />
              </div>
              <div>
                <h2>
                  {serviceStatus?.native_development
                    ? t("settings.nativeAbility")
                    : t("settings.modelsRuntime")}
                </h2>
                <p>
                  {serviceStatus?.native_development
                    ? t("settings.piManages")
                    : t("settings.hostManages")}
                </p>
              </div>
            </div>
            {serviceStatus?.native_chat_unavailable_reason ===
              "native_platform_unsupported" && (
              <p className="native-boundary">
                {nativeError(serviceStatus.native_chat_unavailable_reason, t)}
              </p>
            )}
            {serviceStatus?.native_development ? (
              serviceStatus.native_chat_unavailable_reason !==
                "native_platform_unsupported" && (
                <p className="native-boundary">
                  {serviceStatus.native_chat_ready
                    ? t("settings.nativeReady")
                    : t("settings.nativeNotReady")}{" "}
                  {t("settings.nativeBoundary")}
                </p>
              )
            ) : models.length === 0 ? (
              <p className="settings-empty">{t("settings.noRemoteModel")}</p>
            ) : (
              models.map((model) => (
                <div className="model-row" key={model.id}>
                  <span
                    className={`model-state ${model.configured ? "configured" : ""}`}
                  />
                  <div>
                    <b>{model.name}</b>
                    <small>
                      {model.provider} · {model.model} · {model.api}
                    </small>
                  </div>
                  <span
                    className={
                      model.configured ? "configured-label" : "missing-label"
                    }
                  >
                    {model.configured
                      ? t("settings.configured")
                      : t("settings.missingCredential")}
                  </span>
                </div>
              ))
            )}
          </section>
          <section className="settings-card install-card">
            <div className="settings-card-head">
              <div className="context-icon green">
                <Download size={16} />
              </div>
              <div>
                <h2>{t("settings.installApp")}</h2>
                <p>{t("settings.installHint")}</p>
              </div>
            </div>
            <p>{t("settings.installNote")}</p>
            {onInstall ? (
              <button className="secondary-button" onClick={onInstall}>
                <Download size={15} /> {t("settings.installTitle")}
              </button>
            ) : (
              <span className="install-hint">{t("settings.installMenu")}</span>
            )}
          </section>
          <section className="settings-card account-card">
            <div className="settings-card-head">
              <div className="context-icon neutral">
                <LockKeyhole size={16} />
              </div>
              <div>
                <h2>{t("settings.ownerAccess")}</h2>
                <p>{t("settings.singleOwner")}</p>
              </div>
            </div>
            <p>
              {t("settings.currentWorkspace")} <bdi>{location.origin}</bdi>
            </p>
            <ServiceSwitch />
            <button className="danger-quiet-button" onClick={onSignOut}>
              {t("settings.signOut")}
            </button>
          </section>
        </div>
      )}
    </div>
  );
}

function TaskManager({
  checksEnabled,
  groups,
  onError,
  initialGroupId,
}: {
  checksEnabled: boolean;
  groups: Group[];
  onError: (message: string) => void;
  initialGroupId?: string;
}) {
  const { t } = usePreferences();
  const [groupId, setGroupId] = useState(initialGroupId || groups[0]?.id || "");
  const [nativeAgentId, setNativeAgentId] = useState("");
  const [members, setMembers] = useState<Member[]>([]);
  const nativeGroup =
    checksEnabled && Boolean(groups.find((g) => g.id === groupId)?.native);
  const [tasks, setTasks] = useState<Task[]>([]);
  const [goals, setGoals] = useState<Goal[]>([]);
  const [goalId, setGoalId] = useState("");
  const [workspaces, setWorkspaces] = useState<Workspace[]>([]);
  const [title, setTitle] = useState("");
  const [target, setTarget] = useState("");
  const [version, setVersion] = useState("current");
  const [requireJSON, setRequireJSON] = useState(false);
  const [requireTest, setRequireTest] = useState(false);
  useEffect(() => {
    if (groups.length)
      setGroupId((current) =>
        groups.some((group) => group.id === current) ? current : groups[0].id,
      );
  }, [groups]);
  const [workType, setWorkType] = useState("implementation");
  const [lane, setLane] = useState("execute");
  const [variant, setVariant] = useState("");
  const [workspaceRootId, setWorkspaceRootId] = useState("");
  const [resourcePath, setResourcePath] = useState("");
  const [busy, setBusy] = useState(false);
  const refresh = useCallback(async () => {
    if (!groupId) {
      setTasks([]);
      setGoals([]);
      setGoalId("");
      setWorkspaces([]);
      return;
    }
    try {
      const [nextTasks, nextWorkspaces, nextGoals, nextMembers] =
        await Promise.all([
          api.tasks(groupId),
          api.workspaces(groupId),
          api.goals(groupId),
          api.members(groupId),
        ]);
      setMembers(nextMembers.filter((m) => !m.archived));
      setNativeAgentId((current) =>
        nextMembers.some((m) => !m.archived && m.agent_id === current)
          ? current
          : "",
      );
      setTasks(nextTasks);
      setWorkspaces(nextWorkspaces);
      setGoals(nextGoals);
      setGoalId((current) =>
        nextGoals.some((g) => g.id === current && g.status === "active")
          ? current
          : (nextGoals.find((g) => g.status === "active")?.id ?? ""),
      );
    } catch (error) {
      onError(error instanceof Error ? error.message : t("task.loadFailed"));
    }
  }, [groupId, onError]);
  useEffect(() => {
    void refresh();
  }, [refresh]);
  const create = async (event: React.FormEvent) => {
    event.preventDefault();
    if (!groupId) return;
    setBusy(true);
    try {
      await api.createTask(groupId, {
        title: title.trim(),
        work_type: workType,
        ...(nativeGroup && nativeAgentId
          ? { native_agent_id: nativeAgentId }
          : {}),
        ...(checksEnabled && requireTest
          ? { required_test: "go-test/v1" as const }
          : {}),
        ...(checksEnabled && requireJSON
          ? { required_check: "utf8-json-syntax/v1" as const }
          : {}),
        target: target.trim(),
        target_version: version.trim(),
        lane,
        ...(goalId ? { goal_id: goalId } : {}),
        ...(lane === "experiment" ? { variant: variant.trim() } : {}),
        ...(workspaceRootId && resourcePath.trim()
          ? {
              workspace_root_id: workspaceRootId,
              resource_path: resourcePath.trim(),
            }
          : {}),
      });
      setNativeAgentId("");
      setTitle("");
      setTarget("");
      setRequireJSON(false);
      setRequireTest(false);
      setVariant("");
      setResourcePath("");
      await refresh();
    } catch (error) {
      onError(error instanceof Error ? error.message : t("task.createFailed"));
    } finally {
      setBusy(false);
    }
  };
  const resolve = async (task: Task, action: "reset" | "cancel") => {
    try {
      await api.resolveTask(task.id, action);
      await refresh();
    } catch (error) {
      onError(error instanceof Error ? error.message : t("task.updateFailed"));
    }
  };
  return (
    <>
      <div className="section-intro">
        <div>
          <h2>{t("task.title")}</h2>
          <p>{t("task.subtitle")}</p>
        </div>
        <label className="inline-select">
          <span>{t("task.currentGroup")}</span>
          <select
            aria-label={t("task.pickGroup")}
            value={groupId}
            onChange={(event) => {
              setGroupId(event.target.value);
              setNativeAgentId("");
              setMembers([]);
            }}
          >
            {groups.map((group) => (
              <option key={group.id} value={group.id}>
                {group.name}
              </option>
            ))}
          </select>
        </label>
      </div>
      {groups.length === 0 ? (
        <div className="management-empty">
          <Check size={24} />
          <b>{t("task.needGroup")}</b>
          <span>{t("task.needGroupHint")}</span>
        </div>
      ) : (
        <div className="task-layout">
          <form className="settings-card task-create" onSubmit={create}>
            <div className="settings-card-head">
              <div className="context-icon blue">
                <Plus size={16} />
              </div>
              <div>
                <h2>{t("task.createTitle")}</h2>
                <p>{t("task.createSub")}</p>
              </div>
            </div>
            <label htmlFor="task-goal">{t("task.goalLabel")}</label>
            <select
              id="task-goal"
              value={goalId}
              onChange={(event) => setGoalId(event.target.value)}
            >
              <option value="">{t("task.standalone")}</option>
              {goals
                .filter((goal) => goal.status === "active")
                .map((goal) => (
                  <option key={goal.id} value={goal.id}>
                    {goal.title}
                  </option>
                ))}
            </select>
            {nativeGroup && (
              <>
                <label htmlFor="task-native-agent">
                  {t("task.membersLabel")}
                </label>
                <select
                  id="task-native-agent"
                  value={nativeAgentId}
                  onChange={(event) => {
                    setNativeAgentId(event.target.value);
                    setWorkspaceRootId("");
                    setResourcePath("");
                  }}
                >
                  <option value="">{t("task.noGrant")}</option>
                  {members.map((m) => (
                    <option key={m.agent_id} value={m.agent_id}>
                      {m.name}
                    </option>
                  ))}
                </select>
                <p className="native-task-hint">{t("task.grantHint")}</p>
              </>
            )}
            <label htmlFor="task-title">{t("task.titleLabel")}</label>
            <input
              id="task-title"
              value={title}
              onChange={(event) => setTitle(event.target.value)}
              maxLength={300}
              placeholder={t("task.titlePlaceholder")}
              required
            />
            <div className="form-grid">
              <div>
                <label htmlFor="task-type">{t("task.typeLabel")}</label>
                <input
                  id="task-type"
                  value={workType}
                  onChange={(event) => setWorkType(event.target.value)}
                  maxLength={100}
                  required
                />
              </div>
              <div>
                <label htmlFor="task-lane">{t("task.laneLabel")}</label>
                <select
                  id="task-lane"
                  value={lane}
                  onChange={(event) => setLane(event.target.value)}
                >
                  <option value="execute">{t("task.lane.execute")}</option>
                  <option value="review">{t("task.lane.review")}</option>
                  <option value="experiment">
                    {t("task.lane.experiment")}
                  </option>
                </select>
              </div>
            </div>
            {checksEnabled && (
              <label className="native-confirm">
                <input
                  type="checkbox"
                  checked={requireJSON}
                  onChange={(e) => setRequireJSON(e.target.checked)}
                />
                {t("task.checkJSON")}
              </label>
            )}
            {checksEnabled && (
              <label className="native-confirm">
                <input
                  type="checkbox"
                  checked={requireTest}
                  onChange={(e) => setRequireTest(e.target.checked)}
                />
                {t("task.checkGoTests")}
              </label>
            )}
            <label htmlFor="task-target">{t("task.targetLabel")}</label>
            <input
              id="task-target"
              value={target}
              onChange={(event) => setTarget(event.target.value)}
              maxLength={500}
              placeholder={t("task.targetPlaceholder")}
              required
            />
            <div className="form-grid">
              <div>
                <label htmlFor="task-version">{t("task.versionLabel")}</label>
                <input
                  id="task-version"
                  pattern={
                    checksEnabled && requireTest
                      ? "git:([0-9a-f]{40}|[0-9a-f]{64})"
                      : undefined
                  }
                  title={
                    checksEnabled && requireTest
                      ? t("task.versionHint")
                      : undefined
                  }
                  aria-describedby={
                    checksEnabled && requireTest
                      ? "task-test-version-hint"
                      : undefined
                  }
                  value={version}
                  onChange={(event) => setVersion(event.target.value)}
                  maxLength={200}
                  required
                />
              </div>
              {lane === "experiment" && (
                <div>
                  <label htmlFor="task-variant">{t("task.variantLabel")}</label>
                  <input
                    id="task-variant"
                    value={variant}
                    onChange={(event) => setVariant(event.target.value)}
                    placeholder={t("task.variantPlaceholder")}
                    required
                  />
                </div>
              )}
            </div>
            {checksEnabled && requireTest && (
              <p id="task-test-version-hint" className="field-hint">
                {t("task.versionNote")}
              </p>
            )}
            {workspaces.length > 0 && !nativeAgentId && (
              <>
                <label htmlFor="task-workspace">
                  {t("task.workspaceLabel")}
                </label>
                <select
                  id="task-workspace"
                  value={workspaceRootId}
                  onChange={(event) => setWorkspaceRootId(event.target.value)}
                >
                  <option value="">{t("task.noLock")}</option>
                  {workspaces.map((workspace) => (
                    <option key={workspace.id} value={workspace.id}>
                      {workspace.name}
                    </option>
                  ))}
                </select>
                {workspaceRootId && (
                  <>
                    <label htmlFor="task-resource">
                      {t("task.resourceLabel")}
                    </label>
                    <input
                      id="task-resource"
                      value={resourcePath}
                      onChange={(event) => setResourcePath(event.target.value)}
                      maxLength={1000}
                      placeholder={t("task.resourcePlaceholder")}
                      required
                    />
                  </>
                )}
                <p className="field-hint">{t("task.resourceHint")}</p>
              </>
            )}
            <button
              className="primary-button"
              type="submit"
              disabled={busy || !title.trim() || !target.trim()}
            >
              {busy ? (
                <LoaderCircle size={15} className="spin" />
              ) : (
                <Plus size={15} />
              )}{" "}
              {t("task.create")}
            </button>
          </form>
          <section className="task-list-panel">
            <div className="task-list-heading">
              <div>
                <h2>{t("task.queue")}</h2>
                <span>{t("task.count", { count: tasks.length })}</span>
              </div>
              <button
                className="icon-button"
                aria-label={t("task.refresh")}
                onClick={() => void refresh()}
              >
                <RefreshCw size={15} />
              </button>
            </div>
            {tasks.length === 0 ? (
              <div className="management-empty compact-empty">
                <Check size={21} />
                <b>{t("task.emptyTitle")}</b>
                <span>{t("task.emptyHint")}</span>
              </div>
            ) : (
              <div className="task-list">
                {tasks.map((task) => (
                  <article className="task-row" key={task.id}>
                    <div className={`task-state-icon ${task.status}`}>
                      <Check size={14} />
                    </div>
                    <div className="task-row-copy">
                      <div>
                        <b>{task.title}</b>
                        <span className={`task-status ${task.status}`}>
                          {taskStatus(task.status, t)}
                        </span>
                      </div>
                      <p>
                        {task.work_type} · {laneLabel(task.lane, t)}
                        {task.variant ? ` · ${task.variant}` : ""}
                      </p>
                      <small>
                        {task.target} · {task.target_version}
                      </small>
                      {task.native_agent_id && (
                        <small>
                          {t("task.granted")} ·{" "}
                          {members.find(
                            (m) => m.agent_id === task.native_agent_id,
                          )?.name ?? task.native_agent_id}
                        </small>
                      )}
                      {task.required_test && (
                        <small>{t("task.checkGoShort")}</small>
                      )}
                      {task.required_check && (
                        <small>{t("task.checkJSONShort")}</small>
                      )}
                      {task.goal_id && (
                        <small>
                          {t("task.linkedGoal")} ·{" "}
                          {goals.find((goal) => goal.id === task.goal_id)
                            ?.title ?? task.goal_id.slice(0, 8)}
                        </small>
                      )}
                      {task.claimed_by && (
                        <small>
                          {t("task.claimedBy")} · {agentsName(task.claimed_by)}
                        </small>
                      )}
                      {task.result_note && (
                        <p className="task-result">
                          {t("task.resultNote", { note: task.result_note })}
                        </p>
                      )}
                    </div>
                    {["claimed", "needs_review"].includes(task.status) && (
                      <div className="task-controls">
                        <button onClick={() => void resolve(task, "reset")}>
                          {t("common.reset")}
                        </button>
                        <button onClick={() => void resolve(task, "cancel")}>
                          {t("common.cancel")}
                        </button>
                      </div>
                    )}
                  </article>
                ))}
              </div>
            )}
          </section>
        </div>
      )}
    </>
  );
}

function agentsName(id: string) {
  return id.slice(0, 8);
}
// Memory kinds are a closed enum the service validates; an unknown one is shown
// verbatim so a new kind is visible rather than blank.
function memoryKindLabel(kind: string, t: (key: string) => string) {
  const known = [
    "fact",
    "preference",
    "decision",
    "procedure",
    "experience",
    "observation",
  ];
  return known.includes(kind) ? t(`memory.kind.${kind}`) : kind;
}

// A lane is a closed enum, so it reads from the dictionary. work_type stays as
// the Owner typed it, because that field is free text.
function laneLabel(lane: string, t: (key: string) => string) {
  const known = ["execute", "review", "experiment"];
  return known.includes(lane) ? t(`task.lane.${lane}`) : lane;
}

function taskStatus(status: string, t: (key: string) => string) {
  const known = [
    "pending",
    "claimed",
    "completed",
    "cancelled",
    "needs_review",
  ];
  // An unknown status is shown verbatim rather than as a made-up label.
  return known.includes(status) ? t(`task.status.${status}`) : status;
}

function MemoryManager({
  agents,
  groups,
  conversations,
  focus,
  onError,
}: {
  agents: Agent[];
  groups: Group[];
  conversations: Conversation[];
  focus?: { scope: string; id: string } | null;
  onError: (message: string) => void;
}) {
  const { t } = usePreferences();
  const [scope, setScope] = useState(focus?.scope ?? "global");
  const [scopeId, setScopeId] = useState(focus?.id ?? agents[0]?.id ?? "");
  const [memories, setMemories] = useState<Memory[]>([]);
  const [memberships, setMemberships] = useState<
    Array<{ id: string; name: string }>
  >([]);
  const [content, setContent] = useState("");
  const [kind, setKind] = useState("fact");
  const [tags, setTags] = useState("");
  const [sensitivity, setSensitivity] = useState("normal");
  const [busy, setBusy] = useState(false);
  const refresh = useCallback(async () => {
    if (
      ["agent", "group", "membership", "session"].includes(scope) &&
      !scopeId
    ) {
      setMemories([]);
      return;
    }
    try {
      setMemories(await api.memories(scope, scopeId));
    } catch (error) {
      onError(error instanceof Error ? error.message : t("memory.loadFailed"));
    }
  }, [scope, scopeId, onError, t]);
  useEffect(() => {
    void refresh();
  }, [refresh]);
  useEffect(() => {
    let active = true;
    void Promise.all(
      groups.map(async (group) =>
        (await api.members(group.id))
          .filter((member) => !member.archived)
          .map((member) => ({
            id: `${group.id}|${member.agent_id}`,
            name: `${group.name} · ${member.name}`,
          })),
      ),
    )
      .then((items) => {
        if (active) setMemberships(items.flat());
      })
      .catch((error) =>
        onError(
          error instanceof Error ? error.message : t("memory.membersFailed"),
        ),
      );
    return () => {
      active = false;
    };
  }, [groups, onError, t]);
  const create = async (event: React.FormEvent) => {
    event.preventDefault();
    setBusy(true);
    try {
      const [membershipGroup, membershipAgent] =
        scope === "membership" ? scopeId.split("|") : ["", ""];
      await api.createMemory({
        scope_type: scope,
        ...(scope === "agent" ? { agent_id: scopeId } : {}),
        ...(scope === "group" ? { group_id: scopeId } : {}),
        ...(scope === "membership"
          ? { group_id: membershipGroup, agent_id: membershipAgent }
          : {}),
        ...(scope === "session" ? { session_id: scopeId } : {}),
        kind,
        content: content.trim(),
        status: "active",
        sensitivity,
        tags: tags
          .split(",")
          .map((item) => item.trim())
          .filter(Boolean),
      });
      setContent("");
      setTags("");
      await refresh();
    } catch (error) {
      onError(
        error instanceof Error ? error.message : t("memory.createFailed"),
      );
    } finally {
      setBusy(false);
    }
  };
  const update = async (
    memory: Memory,
    patch: Partial<Pick<Memory, "status" | "sensitivity">>,
  ) => {
    try {
      await api.updateMemory(memory.id, memory.revision, patch);
      await refresh();
    } catch (error) {
      onError(
        error instanceof Error ? error.message : t("memory.updateFailed"),
      );
    }
  };
  const scopes = ["global", "agent", "group", "membership", "session"];
  const candidates =
    scope === "agent"
      ? agents.map((item) => ({ id: item.id, name: item.name }))
      : scope === "group"
        ? groups.map((item) => ({ id: item.id, name: item.name }))
        : scope === "membership"
          ? memberships
          : conversations.flatMap((conversation) =>
              (conversation.session_ids ?? []).map((sessionId) => ({
                id: sessionId,
                name: `${conversationLabel(conversation, t)} · ${shortId(sessionId)}`,
              })),
            );
  return (
    <>
      <div className="section-intro">
        <div>
          <h2>{t("memory.title")}</h2>
          <p>{t("memory.intro")}</p>
        </div>
        <a
          className="secondary-button export-link"
          href={`/api/v1/memories/export?scope_type=${encodeURIComponent(scope)}${scope === "agent" ? `&agent_id=${encodeURIComponent(scopeId)}` : scope === "group" ? `&group_id=${encodeURIComponent(scopeId)}` : ""}`}
          target="_blank"
          rel="noreferrer"
          onClick={(event) => {
            event.preventDefault();
            void downloadMemoryExport(scope, scopeId, t).catch((error) =>
              onError(
                error instanceof Error
                  ? error.message
                  : t("memory.exportFailed"),
              ),
            );
          }}
        >
          <Download size={14} /> {t("memory.export")}
        </a>
      </div>
      <div
        className="memory-tabs"
        role="tablist"
        aria-label={t("memory.scopeAria")}
      >
        {scopes.map((item) => (
          <button
            role="tab"
            aria-selected={scope === item}
            className={scope === item ? "active" : ""}
            key={item}
            onClick={() => {
              setScope(item);
              setScopeId(
                item === "agent"
                  ? (agents[0]?.id ?? "")
                  : item === "group"
                    ? (groups[0]?.id ?? "")
                    : item === "membership"
                      ? (memberships[0]?.id ?? "")
                      : item === "session"
                        ? (conversations.flatMap(
                            (conversation) => conversation.session_ids ?? [],
                          )[0] ?? "")
                        : "",
              );
            }}
          >
            {t(`memory.scope.${item}`)}
          </button>
        ))}
      </div>
      {scope !== "global" && (
        <label className="scope-picker">
          <span>
            {scope === "membership"
              ? t("memory.membershipLabel")
              : t(`memory.scope.${scope}`)}
          </span>
          <select
            aria-label={t("memory.pickScope")}
            value={scopeId}
            onChange={(event) => setScopeId(event.target.value)}
          >
            {candidates.map((item) => (
              <option key={item.id} value={item.id}>
                {item.name}
              </option>
            ))}
          </select>
        </label>
      )}
      {scope !== "global" && candidates.length === 0 && (
        <p className="field-hint scope-empty">{t("memory.scopeEmpty")}</p>
      )}
      <div className="memory-layout">
        <form className="settings-card memory-create" onSubmit={create}>
          <div className="settings-card-head">
            <div className="context-icon violet">
              <Archive size={16} />
            </div>
            <div>
              <h2>{t("memory.createTitle")}</h2>
              <p>{t("memory.createSub")}</p>
            </div>
          </div>
          <label htmlFor="memory-kind">{t("memory.kindLabel")}</label>
          <select
            id="memory-kind"
            value={kind}
            onChange={(event) => setKind(event.target.value)}
          >
            <option value="fact">{t("memory.kind.fact")}</option>
            <option value="preference">{t("memory.kind.preference")}</option>
            <option value="decision">{t("memory.kind.decision")}</option>
            <option value="procedure">{t("memory.kind.procedure")}</option>
          </select>
          <label htmlFor="memory-content">{t("memory.contentLabel")}</label>
          <textarea
            id="memory-content"
            rows={5}
            value={content}
            onChange={(event) => setContent(event.target.value)}
            maxLength={12000}
            placeholder={t("memory.contentPlaceholder")}
            required
          />
          <div className="form-grid">
            <div>
              <label htmlFor="memory-sensitivity">
                {t("memory.sensitivityLabel")}
              </label>
              <select
                id="memory-sensitivity"
                value={sensitivity}
                onChange={(event) => setSensitivity(event.target.value)}
              >
                <option value="normal">{t("memory.sensitivity.normal")}</option>
                <option value="sensitive">
                  {t("memory.sensitivity.sensitive")}
                </option>
                <option value="restricted">
                  {t("memory.sensitivity.restricted")}
                </option>
              </select>
            </div>
            <div>
              <label htmlFor="memory-tags">{t("memory.tagsLabel")}</label>
              <input
                id="memory-tags"
                value={tags}
                onChange={(event) => setTags(event.target.value)}
                placeholder={t("memory.tagsPlaceholder")}
              />
            </div>
          </div>
          <button
            className="primary-button"
            type="submit"
            disabled={busy || !content.trim()}
          >
            {busy ? (
              <LoaderCircle size={15} className="spin" />
            ) : (
              <Plus size={15} />
            )}{" "}
            {t("memory.save")}
          </button>
        </form>
        <section className="memory-list-panel">
          <div className="task-list-heading">
            <div>
              <h2>{t("memory.listTitle")}</h2>
              <span>{t("memory.count", { count: memories.length })}</span>
            </div>
            <button
              className="icon-button"
              aria-label={t("memory.refresh")}
              onClick={() => void refresh()}
            >
              <RefreshCw size={15} />
            </button>
          </div>
          {memories.length === 0 ? (
            <div className="management-empty compact-empty">
              <Archive size={21} />
              <b>{t("memory.emptyTitle")}</b>
              <span>{t("memory.emptyHint")}</span>
            </div>
          ) : (
            <div className="memory-list">
              {memories.map((memory) => (
                <article className="memory-card" key={memory.id}>
                  <div className="memory-card-head">
                    <span className={`memory-kind ${memory.kind}`}>
                      {memoryKindLabel(memory.kind, t)}
                    </span>
                    <span className={`memory-state ${memory.status}`}>
                      {t(`memory.status.${memory.status}`)}
                    </span>
                    <span className="memory-revision">r{memory.revision}</span>
                  </div>
                  <p>{memory.content}</p>
                  <div className="memory-card-foot">
                    <span>{t(`memory.short.${memory.sensitivity}`)}</span>
                    <span>{memory.tags.join(" · ")}</span>
                    <time>{prettyTime(memory.updated_at)}</time>
                  </div>
                  <div className="memory-actions">
                    {memory.status !== "active" && (
                      <button
                        onClick={() =>
                          void update(memory, { status: "active" })
                        }
                      >
                        {t("memory.enable")}
                      </button>
                    )}
                    {memory.status === "active" && (
                      <button
                        onClick={() =>
                          void update(memory, { status: "archived" })
                        }
                      >
                        {t("memory.archive")}
                      </button>
                    )}
                    <button
                      onClick={() =>
                        void update(memory, {
                          sensitivity:
                            memory.sensitivity === "restricted"
                              ? "normal"
                              : "restricted",
                        })
                      }
                    >
                      {memory.sensitivity === "restricted"
                        ? t("memory.makeNormal")
                        : t("memory.restrict")}
                    </button>
                  </div>
                </article>
              ))}
            </div>
          )}
        </section>
      </div>
    </>
  );
}

async function downloadMemoryExport(
  scope: string,
  id: string,
  t: (key: string, params?: Record<string, string | number>) => string = (
    key,
    params,
  ) => translate("zh", key, params),
) {
  const params = new URLSearchParams({ scope_type: scope });
  if (scope === "agent") params.set("agent_id", id);
  if (scope === "group") params.set("group_id", id);
  if (scope === "membership") {
    const [groupId, agentId] = id.split("|");
    params.set("group_id", groupId ?? "");
    params.set("agent_id", agentId ?? "");
  }
  if (scope === "session") params.set("session_id", id);
  const token = localStorage.getItem("groupbot.owner-token") ?? "";
  const response = await fetch(`/api/v1/memories/export?${params}`, {
    headers: { Authorization: `Bearer ${token}` },
  });
  if (!response.ok)
    throw new Error(
      t("memory.exportFailedStatus", { status: response.status }),
    );
  const blob = await response.blob();
  const url = URL.createObjectURL(blob);
  const link = document.createElement("a");
  link.href = url;
  link.download = "groupbot-memories.md";
  link.click();
  URL.revokeObjectURL(url);
}

type BeforeInstallPromptEvent = Event & {
  prompt: () => Promise<void>;
  userChoice: Promise<{ outcome: "accepted" | "dismissed" }>;
};
