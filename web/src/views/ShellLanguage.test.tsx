import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { renderApp } from "./testRender";

// The docs claim the navigation and conversation shell switch to English. That
// claim was false once already: the rail kept hard-coded Chinese labels while the
// dictionary was being used for the nav items only. A dictionary test cannot catch
// that, because the strings simply were not in the dictionary. So this test
// renders the real shell in English and asserts no CJK remains in it.
const CJK = /[\u4e00-\u9fff]/;

// cjkLeaks scans text nodes AND accessible names. Scanning only elements that
// have no children was the blind spot that let an icon+label button stay Chinese:
// <button><svg/><span>新建会话</span></button> has children, so it was skipped,
// and aria-label/title/placeholder were never inspected at all.
function cjkLeaks(root: Element, userData: string[] = []): string[] {
  const leaks: string[] = [];
  const consider = (where: string, value: string | null) => {
    if (!value) return;
    let rest = value.trim();
    if (!rest) return;
    // A user-supplied name can appear inside an English sentence, so strip it
    // before deciding whether what remains is interface copy.
    for (const item of userData) rest = rest.split(item).join("");
    if (CJK.test(rest)) leaks.push(`${where}: ${value.trim()}`);
  };
  const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT);
  while (walker.nextNode()) {
    const node = walker.currentNode;
    const parent = node.parentElement;
    consider(
      (parent?.className || parent?.tagName || "text").toString(),
      node.textContent,
    );
  }
  // The root itself is not returned by querySelectorAll, so an aria-label on the
  // element under test was never checked — the attachment strip's own label was
  // the case that exposed it.
  for (const element of [
    root,
    ...Array.from(
      root.querySelectorAll("[aria-label], [title], [placeholder]"),
    ),
  ]) {
    const name = (element.className || element.tagName).toString();
    consider(`${name}[aria-label]`, element.getAttribute("aria-label"));
    consider(`${name}[title]`, element.getAttribute("title"));
    consider(`${name}[placeholder]`, element.getAttribute("placeholder"));
  }
  return [...new Set(leaks)];
}

const agent = {
  id: "agent-1",
  name: "研究伙伴",
  runtime: "mock",
  model_id: "",
};
const conversation = {
  id: "conversation-1",
  agent_id: agent.id,
  group_id: "",
  parent_id: "",
  title: "产品方向",
  created_at: "2026-11-30T12:00:00Z",
};
// An assistant message is what mounts the thread, the copy control and the
// unread badge. Without one, every case below only ever sees the empty state.
const assistantMessage = {
  id: "message-1",
  conversation_id: conversation.id,
  seq: 1,
  role: "assistant",
  content: "Here is the plan.",
  author_agent_id: agent.id,
  created_at: "2026-11-30T12:00:00Z",
};
// A USER message is what mounts the user avatar (我) and author label (你). The
// previous fixture was assistant-only, so those two never rendered and stayed
// Chinese while the shell was reported clean.
const userMessage = {
  id: "message-2",
  conversation_id: conversation.id,
  seq: 2,
  role: "user",
  content: "What should we do first?",
  author_agent_id: "",
  created_at: "2026-11-30T12:01:00Z",
};

const runningRun = {
  id: "run-1",
  conversation_id: conversation.id,
  message_id: assistantMessage.id,
  agent_id: agent.id,
  session_id: "session-1",
  group_id: "",
  runtime: "mock",
  model_id: "",
  status: "running",
  created_at: "2026-11-30T12:01:00Z",
};

function json(data: unknown, status = 200) {
  return new Response(JSON.stringify(data), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

beforeEach(() => {
  history.replaceState(null, "", "/");
  localStorage.clear();
  localStorage.setItem("groupbot.owner-token", "valid-token");
  // Start in English so the shell must render without falling back to Chinese.
  localStorage.setItem("groupbot.locale", "en");
  Object.defineProperty(navigator, "onLine", {
    configurable: true,
    value: true,
  });
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: RequestInfo | URL) => {
      const path = String(input);
      if (path.endsWith("/api/v1/status"))
        return json({
          version: "test",
          runtimes: ["mock"],
          event_transport: "sse",
        });
      if (path.endsWith("/api/v1/agents")) return json({ items: [agent] });
      if (path.endsWith("/api/v1/groups")) return json({ items: [] });
      if (path.endsWith("/api/v1/conversations/unread"))
        return json({ items: [], total: 0 });
      if (path.endsWith("/api/v1/conversations"))
        return json({ items: [conversation] });
      if (path.includes("/messages?"))
        return json({
          items: [assistantMessage, userMessage],
          next_cursor: 0,
        });
      // A run in flight is what renders RunIndicator: queued/running labels, the
      // stop control and the retry control.
      if (path.includes("/run-state"))
        return json({
          cursor: 1,
          runs: [runningRun],
          previews: {},
          preview_truncated: {},
        });
      if (path.includes("/events?after=latest"))
        return json({ items: [], next_cursor: 0 });
      if (path.includes("/events"))
        return new Response(new ReadableStream(), {
          status: 200,
          headers: { "Content-Type": "text/event-stream" },
        });
      return json({ items: [] });
    }),
  );
});
afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

describe("English shell", () => {
  it("renders the navigation rail and chat shell without Chinese text", async () => {
    renderApp();
    // Wait for the workspace to load so the shell is fully populated.
    await screen.findByText("Start with a question.");
    const shell = document.querySelector(".app-shell") as HTMLElement;
    expect(shell).toBeTruthy();
    // User data is not interface copy: the agent name and conversation title are
    // whatever the Owner typed, so Chinese there is correct, not a gap.
    const leaked = cjkLeaks(shell, [conversation.title, agent.name]);
    // No interface string in the shell may stay Chinese.
    expect(leaked.join(" | ")).toBe("");
  });

  it("uses the English labels for the rail and the composer", async () => {
    renderApp();
    await screen.findByText("Start with a question.");
    const rail = document.querySelector(".nav-rail") as HTMLElement;
    // The rail's own accessible name is translated too, not just its items.
    expect(rail.getAttribute("aria-label")).toBe("Primary navigation");
    expect(rail.textContent).toContain("My workspace");
    expect(rail.textContent).toContain("Self-hosted");
    expect(rail.textContent).toContain("Owner");
    expect(rail.textContent).toContain("Single-user workspace");
    // The connection label is translated, but which of the four words appears
    // depends on the SSE stream, so assert the language rather than the word.
    expect(rail.textContent).toMatch(
      /Connected|Connecting|Reconnecting|Offline/,
    );
    // The composer's placeholder follows the language.
    const composer = await screen.findByLabelText("Compose message");
    expect(composer.getAttribute("placeholder")).toContain("Message");
  });
});

// The login screen is the first thing a user sees, and it was entirely
// hard-coded Chinese: title, copy, token placeholder, submit label, security
// note, footer and the service switcher. It is covered by the same rule as the
// shell, because "the interface language switches" is false if the first screen
// does not switch.
describe("English login screen", () => {
  it("renders without Chinese text when no credential is present", async () => {
    // No token: the app must show the login screen.
    localStorage.removeItem("groupbot.owner-token");
    renderApp();
    const title = await screen.findByText("Keep collaboration clear.");
    expect(title).toBeTruthy();
    const shell = document.querySelector(".login-shell") as HTMLElement;
    expect(shell).toBeTruthy();
    // The host name is data, not copy.
    const leaked = cjkLeaks(shell, [location.host]);
    expect(leaked.join(" | ")).toBe("");
  });
});

// Surfaces that only exist after an interaction. A test that only renders the
// default view cannot see them, which is exactly how the new-conversation modal
// and the reference picker stayed Chinese while the shell was reported clean.
describe("English surfaces behind an interaction", () => {
  it("renders the new-conversation modal without Chinese text", async () => {
    renderApp();
    await screen.findByText("Start with a question.");
    await userEvent.click(
      screen.getByRole("button", { name: "New conversation" }),
    );
    const modal = document.querySelector(".create-modal") as HTMLElement;
    expect(modal).toBeTruthy();
    const leaked = cjkLeaks(modal, [agent.name, conversation.title]);
    expect(leaked.join(" | ")).toBe("");
  });

  it("renders the reference picker without Chinese text", async () => {
    renderApp();
    await screen.findByText("Start with a question.");
    await userEvent.click(screen.getByRole("button", { name: /产品方向/ }));
    await userEvent.click(
      await screen.findByLabelText("Quote another conversation"),
    );
    const picker = document.querySelector(".ref-picker") as HTMLElement;
    expect(picker).toBeTruthy();
    const leaked = cjkLeaks(picker, [agent.name, conversation.title]);
    expect(leaked.join(" | ")).toBe("");
  });
});

// The message thread, the copy control, the unread badge and the whole context
// panel only mount after a conversation is selected. Every case above starts from
// the empty state, so they never saw those surfaces — which is why 会话开始, 复制,
// 条未读 and the panel body copy stayed Chinese while the shell was reported clean.
describe("English conversation view", () => {
  async function openConversation() {
    renderApp();
    await userEvent.click(
      await screen.findByRole("button", { name: /产品方向/ }),
    );
    // Wait for the thread so the assertions run against a populated view.
    await screen.findByText("Here is the plan.");
  }

  it("renders the message thread without Chinese text", async () => {
    await openConversation();
    const shell = document.querySelector(".app-shell") as HTMLElement;
    const leaked = cjkLeaks(shell, [conversation.title, agent.name]);
    expect(leaked.join(" | ")).toBe("");
  });

  it("renders the empty search result without Chinese text", async () => {
    await openConversation();
    // The sidebar has its own empty state for a query that matches nothing. It
    // only appears while searching, so the other cases never render it.
    const search = document.querySelector(
      ".conversation-sidebar input",
    ) as HTMLInputElement;
    expect(search).toBeTruthy();
    await userEvent.type(search, "zzzz-no-match");
    await screen.findByText("No matching conversations");
    const sidebar = document.querySelector(
      ".conversation-sidebar",
    ) as HTMLElement;
    const leaked = cjkLeaks(sidebar, [conversation.title, agent.name]);
    expect(leaked.join(" | ")).toBe("");
  });

  it("renders every context panel tab without Chinese text", async () => {
    await openConversation();
    // Open the panel if it is closed, then visit each tab: the body copy differs
    // per tab, so one tab is not enough.
    const toggle = screen.getByRole("button", { name: /context|Hide|Show/i });
    if (toggle.getAttribute("aria-pressed") !== "true")
      await userEvent.click(toggle);
    const tabs = Array.from(
      document.querySelectorAll<HTMLElement>("[role='tab']"),
    );
    expect(tabs.length).toBeGreaterThan(0);
    for (const tab of tabs) {
      await userEvent.click(tab);
      const panel = document.querySelector(".context-panel") as HTMLElement;
      expect(panel).toBeTruthy();
      const leaked = cjkLeaks(panel, [conversation.title, agent.name]);
      expect(`${tab.textContent}: ${leaked.join(" | ")}`).toBe(
        `${tab.textContent}: `,
      );
    }
  });
});

// The auditor's list of states the suite still could not reach. Each one mounts a
// different set of copy: the user avatar and author label, the run indicator's
// status/stop/retry controls, the thread loading state, and the empty workspace.
describe("English states the earlier cases could not reach", () => {
  it("renders a user message and a live run without Chinese text", async () => {
    renderApp();
    await userEvent.click(
      await screen.findByRole("button", { name: /产品方向/ }),
    );
    // A user message mounts the avatar (我) and the author label (你); a running
    // run mounts RunIndicator with its stop control.
    await screen.findByText("What should we do first?");
    const shell = document.querySelector(".app-shell") as HTMLElement;
    const leaked = cjkLeaks(shell, [conversation.title, agent.name]);
    expect(leaked.join(" | ")).toBe("");
  });

  it("renders the run indicator controls without Chinese text", async () => {
    renderApp();
    await userEvent.click(
      await screen.findByRole("button", { name: /产品方向/ }),
    );
    const indicator = document.querySelector(".run-indicator") as HTMLElement;
    expect(indicator).toBeTruthy();
    const leaked = cjkLeaks(indicator, [conversation.title, agent.name]);
    expect(leaked.join(" | ")).toBe("");
  });

  it("renders the empty workspace without Chinese text", async () => {
    // No agents and no conversations: the workspace empty state, which also has a
    // loading branch and an error branch, is the only thing on screen.
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL) => {
        const path = String(input);
        if (path.endsWith("/api/v1/status"))
          return json({
            version: "test",
            runtimes: ["mock"],
            event_transport: "sse",
          });
        if (path.endsWith("/api/v1/conversations/unread"))
          return json({ items: [], total: 0 });
        if (path.includes("/events"))
          return new Response(new ReadableStream(), {
            status: 200,
            headers: { "Content-Type": "text/event-stream" },
          });
        return json({ items: [] });
      }),
    );
    renderApp();
    await screen.findByText("Start with a clear conversation.");
    const shell = document.querySelector(".app-shell") as HTMLElement;
    const leaked = cjkLeaks(shell);
    expect(leaked.join(" | ")).toBe("");
  });
});

// The offline dock and its notice only render when the browser goes offline, so
// no other case reaches them.
describe("English offline state", () => {
  it("renders the offline dock and notice without Chinese text", async () => {
    renderApp();
    await userEvent.click(
      await screen.findByRole("button", { name: /产品方向/ }),
    );
    await screen.findByText("Here is the plan.");
    // Simulate going offline: the app listens to the online/offline events.
    Object.defineProperty(navigator, "onLine", {
      configurable: true,
      value: false,
    });
    window.dispatchEvent(new Event("offline"));
    const dock = await screen.findByText("Offline", {}, { timeout: 3000 });
    expect(dock).toBeTruthy();
    const dockElement = document.querySelector(".offline-dock") as HTMLElement;
    expect(dockElement).toBeTruthy();
    const leaked = cjkLeaks(dockElement, [conversation.title, agent.name]);
    expect(leaked.join(" | ")).toBe("");
  });
});

// The section views (agents, groups, schedules, inbox, memories, usage, settings)
// were translated in later batches and had no automated English assertion at all:
// only a manual Chromium sweep covered them. They mount from ?view=, so each one is
// reachable here, and the group panels mount by clicking their tab.
describe("English section views", () => {
  const group = {
    id: "group-1",
    name: "Fixture Group",
    leader_id: agent.id,
    main_conversation_id: conversation.id,
    native: true,
    created_at: "2026-11-30T12:00:00Z",
  };

  beforeEach(() => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL) => {
        const path = String(input);
        if (path.endsWith("/api/v1/status"))
          return json({
            version: "test",
            runtimes: ["mock"],
            event_transport: "sse",
            native_development: true,
            native_chat_ready: true,
          });
        if (path.endsWith("/api/v1/agents")) return json({ items: [agent] });
        if (path.endsWith("/api/v1/groups")) return json({ items: [group] });
        if (path.endsWith("/api/v1/conversations/unread"))
          return json({ items: [], total: 0 });
        if (path.endsWith("/api/v1/conversations"))
          return json({ items: [conversation] });
        if (path.endsWith("/api/v1/memories")) return json({ items: [] });
        if (path.includes("/api/v1/usage")) return json(usageReport);
        // The group knowledge panel needs a charter object, not a list; a bare
        // {items:[]} makes it throw while rendering.
        if (path.includes("/charter"))
          return json({
            id: "charter-1",
            group_id: group.id,
            decision_rules: [],
            boundaries: [],
            revision: 1,
          });
        if (path.includes("/checkpoint/history")) return json({ items: [] });
        if (path.endsWith("/checkpoint")) return json({ checkpoint: null });
        if (path.includes("/blackboard")) return json({ items: [] });
        if (path.includes("/proposals")) return json({ items: [] });
        if (path.endsWith("/api/v1/scheduled-tasks"))
          return json({ items: [] });
        if (path.endsWith("/api/v1/human-inbox"))
          return json({
            items: [
              {
                kind: "memory",
                id: "memory-1",
                group_id: "",
                group_name: "",
                conversation_id: "",
                title: "Remember the deploy window",
                status: "candidate",
                occurred_at: "2026-11-30T12:00:00Z",
                scope: "agent",
                scope_id: agent.id,
              },
            ],
          });
        if (path.endsWith("/api/v1/profiles")) return json({ items: [] });
        if (path.endsWith("/api/v1/mcp-servers")) return json({ items: [] });
        if (path.endsWith("/api/v1/api-tokens"))
          return json({ items: [], scopes: ["read"] });
        if (path.includes("/goals")) return json({ items: [] });
        if (path.includes("/tasks")) return json({ items: [] });
        return json({ items: [] });
      }),
    );
  });

  // The service no longer sends a label it would have to localise: an empty label
  // means "the client names this case". An empty by_agent/by_model made the earlier
  // sweep read zero while the page actually printed Chinese, so the fixture now
  // carries the payload a real workspace produces.
  const usageReport = {
    days: 30,
    since: "2026-11-01T00:00:00Z",
    total: {
      key: "total",
      label: "",
      runs: 3,
      input_tokens: 1200,
      output_tokens: 300,
      cached_input_tokens: null,
      cost_usd: null,
      unknown_runs: 3,
    },
    by_day: [
      {
        key: "2026-11-30",
        label: "2026-11-30",
        runs: 3,
        input_tokens: 1200,
        output_tokens: 300,
        cached_input_tokens: null,
        cost_usd: null,
        unknown_runs: 3,
      },
    ],
    // An unknown bucket is the normal case for a mock or native run: no model was
    // reported, so the label is empty and the client has to name it.
    by_agent: [
      {
        key: "unknown",
        label: "",
        runs: 3,
        input_tokens: 1200,
        output_tokens: 300,
        cached_input_tokens: null,
        cost_usd: null,
        unknown_runs: 3,
      },
    ],
    by_model: [
      {
        key: "unknown",
        label: "",
        runs: 3,
        input_tokens: 1200,
        output_tokens: 300,
        cached_input_tokens: null,
        cost_usd: null,
        unknown_runs: 3,
      },
    ],
    native_runs: 3,
    unknown_runs: 3,
  };

  async function openSection(view: string) {
    history.replaceState(null, "", `/?view=${view}`);
    renderApp();
    await screen.findByText("Start with a question.");
    // The overlay only mounts once the section is active. Waiting on the heading
    // role is ambiguous because the chat header has one too, so wait on the
    // overlay itself and let the caller assert its contents.
    return waitFor(() => {
      const element = document.querySelector(".section-overlay");
      expect(element).toBeTruthy();
      return element as HTMLElement;
    });
  }

  function overlay() {
    const element = document.querySelector(".section-overlay") as HTMLElement;
    expect(element).toBeTruthy();
    return element;
  }

  // User data is not interface copy, so the fixture names are stripped before the
  // CJK check; everything left must be English.
  const userData = [agent.name, conversation.title, group.name];

  for (const view of [
    "agents",
    "groups",
    "schedules",
    "inbox",
    "memories",
    "usage",
    "settings",
  ]) {
    it(`renders the ${view} view without Chinese text`, async () => {
      await openSection(view);
      // The language switch labels its Chinese option "中文" on purpose: an English
      // word there would stop a Chinese reader from finding the control at all.
      // It is the one interface string allowed to stay Chinese, so it is stripped
      // by name rather than by loosening the check.
      const leaked = cjkLeaks(overlay(), userData).filter(
        (item) => item !== "BUTTON: 中文",
      );
      expect(leaked.join(" | ")).toBe("");
    });
  }

  it("renders every group panel without Chinese text", async () => {
    await openSection("groups");
    const tabs = document.querySelectorAll(
      ".group-detail-tabs [role='tab']",
    ) as NodeListOf<HTMLElement>;
    // The panels are only reachable by clicking their tab, so measuring the
    // default panel alone was how 128 strings stayed Chinese unnoticed.
    expect(tabs.length).toBe(7);
    for (const tab of Array.from(tabs)) {
      await userEvent.click(tab);
      const leaked = cjkLeaks(overlay(), userData);
      expect(`${tab.textContent}: ${leaked.join(" | ")}`).toBe(
        `${tab.textContent}: `,
      );
    }
  });
});

// The auditor's rejection found the same blind spot a sixth time: every fixture used
// a private conversation and the default panel of each view, so the create/edit
// forms, the group conversation's member panel and the goal run-policy panel never
// mounted. A dictionary test cannot catch strings that were never moved into the
// dictionary, so these cases open each surface by hand.
describe("English surfaces behind an interaction", () => {
  // A GROUP conversation is what mounts ContextMembers; a private one never does.
  const groupConversation = {
    id: "conversation-group",
    agent_id: agent.id,
    group_id: "group-1",
    parent_id: "",
    title: "Group thread",
    created_at: "2026-11-30T12:00:00Z",
  };
  const group = {
    id: "group-1",
    name: "Fixture Group",
    leader_id: agent.id,
    main_conversation_id: groupConversation.id,
    native: true,
  };
  const activeGoal = {
    id: "goal-1",
    group_id: group.id,
    mission_id: "",
    title: "Ship the slice",
    objective: "Ship it",
    acceptance_criteria: ["tests pass"],
    status: "active",
    revision: 1,
    created_at: "2026-11-30T12:00:00Z",
    updated_at: "2026-11-30T12:00:00Z",
  };
  const submittedArtifact = {
    id: "artifact-1",
    group_id: group.id,
    goal_id: activeGoal.id,
    task_id: "task-1",
    source_run_id: "run-1",
    kind: "diff",
    title: "The change",
    summary: "Does the thing",
    uri: "",
    version: "git:abc",
    content_hash: "abc",
    status: "submitted",
    review_note: "",
    revision: 1,
    created_at: "2026-11-30T12:00:00Z",
  };
  // A submitted artifact on a task that requires the checks is what mounts
  // ArtifactFileCheck and ArtifactTestReceipt.
  const reviewedTask = {
    id: "task-1",
    group_id: group.id,
    goal_id: activeGoal.id,
    title: "Task one",
    target: "do it",
    target_version: "git:abc",
    work_type: "code",
    lane: "execute",
    variant: "",
    status: "completed",
    claimed_by: agent.id,
    native_agent_id: agent.id,
    required_check: true,
    required_test: true,
    result_note: "",
    revision: 1,
    created_at: "2026-11-30T12:00:00Z",
  };

  beforeEach(() => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL) => {
        const path = String(input);
        if (path.endsWith("/api/v1/status"))
          return json({
            version: "test",
            runtimes: ["mock", "pi-native"],
            event_transport: "sse",
            native_development: true,
            native_chat_ready: true,
          });
        if (path.endsWith("/api/v1/agents")) return json({ items: [agent] });
        // The service names its runtimes in Chinese. Returning an empty list here
        // made the modal fall back to its own local list, so the real defect — the
        // server's Chinese runtime names reaching an English UI — stayed hidden.
        if (path.endsWith("/api/v1/tools"))
          return json({
            items: [
              {
                id: "mock",
                name: "本地测试工具",
                description: "用于界面和流程验证，不调用模型。",
                available: true,
              },
              {
                id: "pi-native",
                name: "Pi 原生工具载体",
                description:
                  "由服务主机上的 Pi CLI 管理模型、Session 和工具配置。",
                available: true,
              },
            ],
          });
        if (path.endsWith("/api/v1/groups")) return json({ items: [group] });
        if (path.endsWith("/api/v1/conversations/unread"))
          return json({ items: [], total: 0 });
        if (path.endsWith("/api/v1/conversations"))
          return json({ items: [groupConversation] });
        if (path.includes("/messages?"))
          return json({ items: [assistantMessage], next_cursor: 0 });
        if (path.includes("/run-state"))
          return json({
            cursor: 0,
            runs: [],
            previews: {},
            preview_truncated: {},
          });
        if (path.includes("/events?after=latest"))
          return json({ items: [], next_cursor: 0 });
        if (path.includes("/events"))
          return new Response(new ReadableStream(), {
            status: 200,
            headers: { "Content-Type": "text/event-stream" },
          });
        if (path.includes("/members"))
          return json({
            items: [{ agent_id: agent.id, name: agent.name, archived: false }],
          });
        if (path.includes("/goals")) return json({ items: [activeGoal] });
        if (path.includes("/tasks")) return json({ items: [reviewedTask] });
        if (path.includes("/artifacts"))
          return json({ items: [submittedArtifact] });
        if (path.includes("/budget"))
          return json({
            goal_id: activeGoal.id,
            daily_run_limit: null,
            daily_cost_limit_usd: null,
            runs_used_today: 0,
            runs_reserved: 0,
            cost_used_today_usd: null,
            cost_usage_unknown: false,
            revision: 0,
          });
        if (path.includes("/loop"))
          return json({
            goal_id: activeGoal.id,
            failure_limit: 3,
            base_backoff_seconds: 30,
            max_backoff_seconds: 600,
            no_progress_seconds: 0,
            failure_count: 0,
            next_dispatch_at: "",
            last_progress_at: "",
            pause_reason: "",
            revision: 0,
            updated_at: "2026-11-30T12:00:00Z",
          });
        if (path.includes("/control"))
          return json({
            group_id: group.id,
            execution_state: "running",
            revision: 1,
            stop_reason: "",
          });
        if (path.includes("/native-autonomy"))
          return json({
            group_id: group.id,
            enabled: false,
            revision: 1,
            updated_at: "2026-11-30T12:00:00Z",
          });
        if (path.includes("/drive"))
          return json({
            agent_id: agent.id,
            initiative_level: 0,
            focus: "",
            enabled: false,
            revision: 1,
            updated_at: "2026-11-30T12:00:00Z",
          });
        if (path.includes("/native-history"))
          return json({ items: [], next_cursor: 0 });
        return json({ items: [] });
      }),
    );
  });

  const userData = [agent.name, group.name, groupConversation.title];

  function overlay() {
    const element = document.querySelector(".section-overlay") as HTMLElement;
    expect(element).toBeTruthy();
    return element;
  }

  it("renders the create-agent form without Chinese text", async () => {
    history.replaceState(null, "", "/?view=agents");
    renderApp();
    await screen.findByText("Start with a question.");
    await waitFor(() => expect(overlay()).toBeTruthy());
    await userEvent.click(
      await screen.findByRole("button", { name: "Create Agent" }),
    );
    const modal = (await waitFor(() => {
      const element = document.querySelector(".create-modal");
      expect(element).toBeTruthy();
      return element as HTMLElement;
    })) as HTMLElement;
    const leaked = cjkLeaks(modal, userData);
    expect(leaked.join(" | ")).toBe("");
  });

  it("renders the create-group form without Chinese text", async () => {
    history.replaceState(null, "", "/?view=groups");
    renderApp();
    await screen.findByText("Start with a question.");
    await waitFor(() => expect(overlay()).toBeTruthy());
    // The overlay's own create button opens the group modal.
    const create = await screen.findByRole("button", { name: /Create group/ });
    await userEvent.click(create);
    const modal = (await waitFor(() => {
      const element = document.querySelector(".create-modal");
      expect(element).toBeTruthy();
      return element as HTMLElement;
    })) as HTMLElement;
    const leaked = cjkLeaks(modal, userData);
    expect(leaked.join(" | ")).toBe("");
  });

  it("renders the Agent edit form without Chinese text", async () => {
    history.replaceState(null, "", "/?view=agents");
    renderApp();
    await screen.findByText("Start with a question.");
    await waitFor(() => expect(overlay()).toBeTruthy());
    await userEvent.click(
      await screen.findByRole("button", { name: /^Edit Agent$/ }),
    );
    const form = (await waitFor(() => {
      const element = document.querySelector(".entity-editor");
      expect(element).toBeTruthy();
      return element as HTMLElement;
    })) as HTMLElement;
    const leaked = cjkLeaks(form, userData);
    expect(leaked.join(" | ")).toBe("");
  });

  it("renders a group conversation's member panel without Chinese text", async () => {
    renderApp();
    await userEvent.click(
      await screen.findByRole("button", { name: /Group thread/ }),
    );
    await screen.findByText("Here is the plan.");
    const members = (await waitFor(() => {
      const element = document.querySelector(".context-section");
      expect(element).toBeTruthy();
      return element as HTMLElement;
    })) as HTMLElement;
    const leaked = cjkLeaks(members, userData);
    expect(leaked.join(" | ")).toBe("");
  });

  it("renders the selected goal's run policy without Chinese text", async () => {
    history.replaceState(null, "", "/?view=groups");
    renderApp();
    await screen.findByText("Start with a question.");
    await waitFor(() => expect(overlay()).toBeTruthy());
    const tabs = document.querySelectorAll(
      ".group-detail-tabs [role='tab']",
    ) as NodeListOf<HTMLElement>;
    const goalsTab = Array.from(tabs).find(
      (tab) => tab.textContent === "Goals",
    ) as HTMLElement;
    await userEvent.click(goalsTab);
    // An active goal is auto-selected, which is what mounts the run policy.
    const policy = (await waitFor(() => {
      const element = document.querySelector(".goal-run-policy");
      expect(element).toBeTruthy();
      return element as HTMLElement;
    })) as HTMLElement;
    const leaked = cjkLeaks(policy, userData);
    expect(leaked.join(" | ")).toBe("");
  });

  it("renders the artifact review forms without Chinese text", async () => {
    history.replaceState(null, "", "/?view=groups");
    renderApp();
    await screen.findByText("Start with a question.");
    await waitFor(() => expect(overlay()).toBeTruthy());
    const tabs = document.querySelectorAll(
      ".group-detail-tabs [role='tab']",
    ) as NodeListOf<HTMLElement>;
    const goalsTab = Array.from(tabs).find(
      (tab) => tab.textContent === "Goals",
    ) as HTMLElement;
    await userEvent.click(goalsTab);
    // The file check and the receipt form mount only for a submitted artifact on a
    // task that requires those checks.
    await waitFor(() => {
      expect(document.querySelector(".artifact-test-receipt")).toBeTruthy();
    });
    const receipts = document.querySelector(
      ".artifact-test-receipt",
    ) as HTMLElement;
    expect(cjkLeaks(receipts, userData).join(" | ")).toBe("");
    const card = receipts.closest(".review-card") as HTMLElement;
    expect(cjkLeaks(card, userData).join(" | ")).toBe("");
  });
});

// These two surfaces render only from a component-level mount: the history panel
// needs a native or ACP conversation, and the attachment strip needs an upload. A
// full-shell sweep reached neither, so each is mounted directly in English.
describe("English component surfaces", () => {
  it("renders the native run history panel without Chinese text", async () => {
    const { NativeHistoryPanel } = await import("./NativeHistoryPanel");
    const { renderWithPrefs } = await import("./testRender");
    const { container } = renderWithPrefs(
      <NativeHistoryPanel
        items={[
          {
            cursor: 7,
            type: "run.interrupted",
            occurred_at: "2026-12-03T00:00:00Z",
            run_id: "run-1",
            status: "interrupted",
            error_code: "recovery_required",
          },
        ]}
        loading={false}
        error=""
        hasMore
        onRefresh={() => undefined}
        onMore={() => undefined}
      />,
    );
    const panel = container.querySelector(
      ".native-history-panel",
    ) as HTMLElement;
    expect(panel).toBeTruthy();
    expect(cjkLeaks(panel).join(" | ")).toBe("");
  });

  it("renders the composer attachment strip without Chinese text", async () => {
    const { MentionTextarea } = await import("./MentionTextarea");
    const { renderWithPrefs } = await import("./testRender");
    const { container } = renderWithPrefs(
      <MentionTextarea
        value=""
        onChange={() => undefined}
        onSubmit={() => undefined}
        candidates={[]}
        placeholder="Message"
        ariaLabel="Message"
        attachments={[
          {
            id: "att-1",
            filename: "notes.txt",
            size_bytes: 12,
            media_type: "text/plain",
          },
        ]}
        onRemoveAttachment={() => undefined}
      />,
    );
    const strip = container.querySelector(".attachment-strip") as HTMLElement;
    expect(strip).toBeTruthy();
    expect(cjkLeaks(strip).join(" | ")).toBe("");
  });
});

// A conversation the scheduler creates has no stored title, because the database
// must not hold one language. The sidebar therefore has to name it in the reader's
// language; before this case existed nothing asserted that an empty title does not
// render as a blank row.
describe("English untitled conversation", () => {
  it("names a scheduler-created conversation in English", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL) => {
        const path = String(input);
        if (path.endsWith("/api/v1/status"))
          return json({
            version: "test",
            runtimes: ["mock"],
            event_transport: "sse",
          });
        if (path.endsWith("/api/v1/agents")) return json({ items: [agent] });
        if (path.endsWith("/api/v1/groups")) return json({ items: [] });
        if (path.endsWith("/api/v1/conversations/unread"))
          return json({ items: [], total: 0 });
        if (path.endsWith("/api/v1/conversations"))
          return json({
            items: [
              {
                id: "conversation-scheduled",
                agent_id: agent.id,
                group_id: "",
                parent_id: "",
                title: "",
                created_at: "2026-11-30T12:00:00Z",
              },
            ],
          });
        if (path.includes("/messages?"))
          return json({ items: [], next_cursor: 0 });
        if (path.includes("/events?after=latest"))
          return json({ items: [], next_cursor: 0 });
        if (path.includes("/events"))
          return new Response(new ReadableStream(), {
            status: 200,
            headers: { "Content-Type": "text/event-stream" },
          });
        return json({ items: [] });
      }),
    );
    renderApp();
    await screen.findByText("Start with a question.");
    const sidebar = document.querySelector(".conversation-list") as HTMLElement;
    expect(sidebar).toBeTruthy();
    expect(cjkLeaks(sidebar, [agent.name]).join(" | ")).toBe("");
    // The row must not be blank: an empty title is named, not dropped.
    expect(sidebar.textContent).toContain("Untitled conversation");
  });

  // A group's main conversation has no stored title either — the database must not
  // hold one language — and the sidebar already prints the group name as the section
  // heading, so the row must not repeat it. The service used to store the English
  // placeholder "Main", which a Chinese reader then saw.
  it("names a group's main conversation without repeating the group name", async () => {
    const group = {
      id: "group-main",
      name: "Fixture Group",
      leader_id: agent.id,
      main_conversation_id: "conversation-main",
      native: true,
    };
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL) => {
        const path = String(input);
        if (path.endsWith("/api/v1/status"))
          return json({
            version: "test",
            runtimes: ["mock"],
            event_transport: "sse",
          });
        if (path.endsWith("/api/v1/agents")) return json({ items: [agent] });
        if (path.endsWith("/api/v1/groups")) return json({ items: [group] });
        if (path.endsWith("/api/v1/conversations/unread"))
          return json({ items: [], total: 0 });
        if (path.endsWith("/api/v1/conversations"))
          return json({
            items: [
              {
                id: group.main_conversation_id,
                agent_id: agent.id,
                group_id: group.id,
                parent_id: "",
                title: "",
                created_at: "2026-11-30T12:00:00Z",
              },
            ],
          });
        if (path.includes("/messages?"))
          return json({ items: [], next_cursor: 0 });
        if (path.includes("/events?after=latest"))
          return json({ items: [], next_cursor: 0 });
        if (path.includes("/events"))
          return new Response(new ReadableStream(), {
            status: 200,
            headers: { "Content-Type": "text/event-stream" },
          });
        return json({ items: [] });
      }),
    );
    renderApp();
    await screen.findByText("Start with a question.");
    const sidebar = document.querySelector(".conversation-list") as HTMLElement;
    expect(sidebar).toBeTruthy();
    const rows = Array.from(sidebar.querySelectorAll(".conversation-item")).map(
      (row) => (row.textContent ?? "").replace(/\s+/g, " ").trim(),
    );
    expect(rows).toHaveLength(1);
    // The group name belongs to the section heading, not the row.
    expect(rows[0]).not.toContain(group.name);
    expect(rows[0]).toContain("Main discussion");
    expect(cjkLeaks(sidebar, [agent.name, group.name]).join(" | ")).toBe("");
  });

  // Existing databases still hold the English placeholder "Main" that the group
  // creator used to write. Clearing it going forward is not enough: a Chinese
  // reader would keep seeing that stored word, so the client must not read it back.
  it("does not render the legacy Main placeholder stored for a group", async () => {
    const group = {
      id: "group-legacy",
      name: "Legacy Group",
      leader_id: agent.id,
      main_conversation_id: "conversation-legacy",
      native: false,
    };
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL) => {
        const path = String(input);
        if (path.endsWith("/api/v1/status"))
          return json({
            version: "test",
            runtimes: ["mock"],
            event_transport: "sse",
          });
        if (path.endsWith("/api/v1/agents")) return json({ items: [agent] });
        if (path.endsWith("/api/v1/groups")) return json({ items: [group] });
        if (path.endsWith("/api/v1/conversations/unread"))
          return json({ items: [], total: 0 });
        if (path.endsWith("/api/v1/conversations"))
          return json({
            items: [
              {
                id: group.main_conversation_id,
                agent_id: "",
                group_id: group.id,
                parent_id: "",
                // The value an older release wrote into the database.
                title: "Main",
                created_at: "2026-11-30T12:00:00Z",
              },
            ],
          });
        if (path.includes("/messages?"))
          return json({ items: [], next_cursor: 0 });
        if (path.includes("/events?after=latest"))
          return json({ items: [], next_cursor: 0 });
        if (path.includes("/events"))
          return new Response(new ReadableStream(), {
            status: 200,
            headers: { "Content-Type": "text/event-stream" },
          });
        return json({ items: [] });
      }),
    );
    renderApp();
    await screen.findByText("Start with a question.");
    const sidebar = document.querySelector(".conversation-list") as HTMLElement;
    const rows = Array.from(sidebar.querySelectorAll(".conversation-item")).map(
      (row) => (row.textContent ?? "").replace(/\s+/g, " ").trim(),
    );
    expect(rows).toHaveLength(1);
    // The stored placeholder is replaced by a label the reader can understand.
    expect(rows[0]).toContain("Main discussion");
    expect(rows[0].match(/Main/g) ?? []).toHaveLength(1);
    expect(rows[0]).not.toContain(group.name);
  });
});

// The mirror of every case above. A render test that only mounts the English UI
// cannot see English copy reaching a Chinese reader, and that is exactly how
// groups.archiveHint and prefs.note stayed English for a whole round.
describe("Chinese shell", () => {
  // Technical names stay as they are in both languages; they are identifiers, not
  // sentences, so they are stripped before deciding whether text is English prose.
  const proper = [
    "Agent",
    "GroupBot",
    "Pi",
    "ACP",
    "MCP",
    "SSE",
    "JSON",
    "UTF-8",
    "USD",
    "UTC",
    "Goal",
    "Task",
    "Mission",
    "Session",
    "Profile",
    "Drive",
    "Markdown",
    "Telegram",
    "Feishu",
    "DingTalk",
    "L0",
    "L1",
    "L2",
    "L3",
    "Mock",
    "runtime",
  ];

  function englishProseLeaks(root: Element, userData: string[] = []): string[] {
    const leaks: string[] = [];
    const consider = (where: string, value: string | null) => {
      if (!value) return;
      const text = value.trim();
      if (!text) return;
      // Chinese copy may legitimately embed technical names ("粘贴 owner.token 中的
      // 凭证", "本地 Mock runtime"). The defect is text with no Chinese at all, which
      // is how the English eyebrows and "Group ID" reached a Chinese reader.
      if (CJK.test(text)) return;
      // A bare URL or a dotted identifier is data, not interface copy.
      if (/^https?:\/\//.test(text)) return;
      if (/^[\w.-]+\.[a-z]{2,}$/i.test(text)) return;
      // A single lowercase word is an identifier the service reported (a model id
      // such as "mock"), not a sentence someone wrote for a reader.
      if (/^[a-z][a-z0-9_-]*$/.test(text)) return;
      // The language switch names each option in its own language on purpose:
      // "English" must stay English and "中文" must stay Chinese, in both locales.
      if (text === "English" || text === "中文") return;
      let rest = text;
      for (const item of userData) rest = rest.split(item).join("");
      for (const word of proper) rest = rest.split(word).join(" ");
      // Anything with letters left is English copy; a lone product name is not.
      if (/[A-Za-z]{2,}/.test(rest)) leaks.push(`${where}: ${text}`);
    };
    const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT);
    while (walker.nextNode()) {
      const node = walker.currentNode;
      const parent = node.parentElement;
      consider(
        (parent?.className || parent?.tagName || "text").toString(),
        node.textContent,
      );
    }
    for (const element of [
      root,
      ...Array.from(
        root.querySelectorAll("[aria-label], [title], [placeholder]"),
      ),
    ]) {
      const name = (element.className || element.tagName).toString();
      consider(`${name}[aria-label]`, element.getAttribute("aria-label"));
      consider(`${name}[title]`, element.getAttribute("title"));
      consider(`${name}[placeholder]`, element.getAttribute("placeholder"));
    }
    return [...new Set(leaks)];
  }

  // This describe is outside the English fixtures, so it installs its own: the
  // section views call /api/v1/usage and the group panels expect real shapes, and a
  // bare {items: []} makes them throw instead of render.
  const usageReport = {
    days: 30,
    since: "2026-11-01T00:00:00Z",
    total: {
      key: "total",
      label: "",
      runs: 0,
      input_tokens: null,
      output_tokens: null,
      cached_input_tokens: null,
      cost_usd: null,
      unknown_runs: 0,
    },
    by_day: [],
    by_agent: [],
    by_model: [],
    native_runs: 0,
    unknown_runs: 0,
  };

  beforeEach(() => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL) => {
        const path = String(input);
        if (path.endsWith("/api/v1/status"))
          return json({
            version: "test",
            runtimes: ["mock"],
            event_transport: "sse",
            native_development: true,
            native_chat_ready: true,
          });
        if (path.endsWith("/api/v1/agents")) return json({ items: [agent] });
        if (path.endsWith("/api/v1/groups")) return json({ items: [] });
        if (path.endsWith("/api/v1/conversations/unread"))
          return json({ items: [], total: 0 });
        if (path.endsWith("/api/v1/conversations"))
          return json({ items: [conversation] });
        if (path.includes("/messages?"))
          return json({ items: [assistantMessage], next_cursor: 0 });
        if (path.includes("/run-state"))
          return json({
            cursor: 0,
            runs: [],
            previews: {},
            preview_truncated: {},
          });
        if (path.includes("/events?after=latest"))
          return json({ items: [], next_cursor: 0 });
        if (path.includes("/events"))
          return new Response(new ReadableStream(), {
            status: 200,
            headers: { "Content-Type": "text/event-stream" },
          });
        if (path.includes("/api/v1/usage")) return json(usageReport);
        if (path.includes("/api/v1/memories")) return json({ items: [] });
        if (path.includes("/api/v1/scheduled-tasks"))
          return json({ items: [] });
        if (path.includes("/api/v1/human-inbox")) return json({ items: [] });
        if (path.includes("/api/v1/profiles")) return json({ items: [] });
        if (path.includes("/api/v1/mcp-servers")) return json({ items: [] });
        if (path.includes("/api/v1/api-tokens"))
          return json({ items: [], scopes: ["read"] });
        return json({ items: [] });
      }),
    );
  });

  it("renders the conversation shell without English copy", async () => {
    // Everything else in this file starts in English; this case starts in Chinese.
    localStorage.setItem("groupbot.locale", "zh");
    renderApp();
    await screen.findByText("从一个问题开始。");
    const shell = document.querySelector(".app-shell") as HTMLElement;
    expect(shell).toBeTruthy();
    const leaked = englishProseLeaks(shell, [conversation.title, agent.name]);
    expect(leaked.join(" | ")).toBe("");
  });

  it("renders the section views without English copy", async () => {
    localStorage.setItem("groupbot.locale", "zh");
    for (const view of [
      "agents",
      "groups",
      "schedules",
      "inbox",
      "memories",
      "usage",
      "settings",
    ]) {
      history.replaceState(null, "", `/?view=${view}`);
      const { unmount } = renderApp();
      await waitFor(() => {
        expect(document.querySelector(".section-overlay")).toBeTruthy();
      });
      const overlay = document.querySelector(".section-overlay") as HTMLElement;
      const leaked = englishProseLeaks(overlay, [agent.name]);
      expect(`${view}: ${leaked.join(" | ")}`).toBe(`${view}: `);
      unmount();
    }
  });
});
