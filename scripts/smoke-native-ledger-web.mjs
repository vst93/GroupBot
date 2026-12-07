import assert from "node:assert/strict";
import { mkdir } from "node:fs/promises";
import { chromium } from "playwright";

// Deterministic UI-only smoke fixture; backend contracts are tested separately.
const base = process.env.GROUPBOT_WEB_BASE ?? "http://127.0.0.1:5173";
const out = process.env.GROUPBOT_LEDGER_ARTIFACTS ?? ".tmp/v3-p0-delivery/web";
await mkdir(out, { recursive: true });
const leader = {
  id: "agent-leader",
  name: "协作组长",
  runtime: "pi-native",
  model_id: "",
};
const reviewer = {
  id: "agent-reviewer",
  name: "代码审阅员",
  runtime: "pi-native",
  model_id: "",
};
const group = {
  id: "native-group",
  name: "工程协作组",
  leader_id: leader.id,
  main_conversation_id: "native-main",
  native: true,
};
const conversation = {
  id: "native-main",
  agent_id: "",
  group_id: group.id,
  parent_id: "",
  title: "主群聊",
  created_at: "2026-12-02T12:00:00Z",
};
const messages = [
  {
    id: "msg-user-1",
    conversation_id: conversation.id,
    seq: 12,
    role: "user",
    content: "请审阅这个变更",
    author_agent_id: "",
    created_at: "2026-12-02T12:01:00Z",
  },
  {
    id: "msg-agent-1",
    conversation_id: conversation.id,
    seq: 13,
    role: "assistant",
    content: "我已核对主要路径。",
    author_agent_id: leader.id,
    created_at: "2026-12-02T12:02:00Z",
  },
];
const deliveries = [
  {
    session_id: "session-leader",
    event_id: "msg-user-1",
    conversation_sequence: 12,
    agent_id: leader.id,
    source_agent_id: "",
    source_run_id: "",
    root_message_id: "msg-user-1",
    revision: 1,
    priority: 100,
    state: "unknown",
    exclusion: "",
    run_id: "run-12345678",
    execution_fence: 3,
    attempt: 1,
  },
  {
    session_id: "session-reviewer",
    event_id: "msg-user-1",
    conversation_sequence: 12,
    agent_id: reviewer.id,
    source_agent_id: "",
    source_run_id: "",
    root_message_id: "msg-user-1",
    revision: 1,
    priority: 100,
    state: "pending",
    exclusion: "",
    run_id: "",
    execution_fence: 0,
    attempt: 0,
  },
  {
    session_id: "session-leader",
    event_id: "msg-agent-1",
    conversation_sequence: 13,
    agent_id: leader.id,
    source_agent_id: leader.id,
    source_run_id: "run-12345678",
    root_message_id: "msg-agent-1",
    revision: 1,
    priority: 100,
    state: "",
    exclusion: "native_self_origin",
    run_id: "",
    execution_fence: 0,
    attempt: 0,
  },
  {
    session_id: "session-reviewer",
    event_id: "msg-agent-1",
    conversation_sequence: 13,
    agent_id: reviewer.id,
    source_agent_id: leader.id,
    source_run_id: "run-12345678",
    root_message_id: "msg-agent-1",
    revision: 1,
    priority: 100,
    state: "pending",
    exclusion: "",
    run_id: "",
    execution_fence: 0,
    attempt: 0,
  },
];
const audit = [
  {
    cursor: 1,
    run_id: "run-12345678",
    operation_id: "tool-call-1",
    agent_id: leader.id,
    operation: "list_members",
    outcome: "succeeded",
    occurred_at: "2026-12-02T12:02:01Z",
  },
  {
    cursor: 2,
    run_id: "run-abcdefgh",
    operation_id: "tool-call-2",
    agent_id: reviewer.id,
    operation: "delete_files",
    outcome: "refused",
    occurred_at: "2026-12-02T12:03:01Z",
  },
];
const json = (
  data,
  status = 200,
  headers = { "content-type": "application/json" },
) => ({ status, headers, body: JSON.stringify(data) });
const browser = await chromium.launch({
  headless: true,
  executablePath: process.env.CHROMIUM_PATH ?? "/usr/bin/chromium",
  args: ["--no-sandbox"],
});
try {
  const context = await browser.newContext({
    viewport: { width: 1440, height: 1000 },
    reducedMotion: "reduce",
  });
  await context.addInitScript(() => {
    localStorage.setItem("groupbot.owner-token", "fixture-token");
  });
  const page = await context.newPage();
  const apiCalls = [];
  await page.route("**/api/v1/**", async (route) => {
    const url = new URL(route.request().url());
    const path = url.pathname;
    apiCalls.push(path);
    let body = { items: [] };
    if (path.endsWith("/status"))
      body = {
        version: "fixture",
        native_development: true,
        native_chat_ready: true,
        native_execution_blocked: false,
      };
    else if (path.endsWith("/groups/native-group/members"))
      body = {
        items: [
          { agent_id: leader.id, name: leader.name, archived: false },
          { agent_id: reviewer.id, name: reviewer.name, archived: false },
        ],
      };
    else if (path.endsWith("/groups/native-group/native-collaboration-audit"))
      body = { items: audit, next_cursor: 2, has_more: false };
    else if (path.endsWith("/conversations/native-main/native-deliveries"))
      body = { items: deliveries, next_cursor: 13, has_more: false };
    else if (path.endsWith("/conversations/native-main/native-sessions"))
      body = { items: [] };
    else if (path.endsWith("/conversations/native-main/messages"))
      body = { items: messages, next_cursor: 13, has_more: false };
    else if (path.endsWith("/conversations/native-main/run-state"))
      body = { cursor: 0, runs: [], previews: {}, preview_truncated: {} };
    else if (path.endsWith("/conversations/native-main/events"))
      body = { items: [], next_cursor: 0 };
    else if (path.endsWith("/groups")) body = { items: [group] };
    else if (path.endsWith("/agents")) body = { items: [leader, reviewer] };
    else if (path.endsWith("/conversations")) body = { items: [conversation] };
    else if (path.endsWith("/models") || path.endsWith("/profiles"))
      body = { items: [] };
    return route.fulfill(json(body));
  });
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.goto(`${base}/?conversation=native-main`);
  // Bookkeeping lives in the detail panel's native tab; the chat column keeps
  // its own height, so the ledger must not sit above the messages.
  await page.getByRole("tab", { name: "原生" }).click();
  await page.getByRole("region", { name: "原生小组执行状态" }).waitFor();
  await page.getByRole("region", { name: "原生协作操作审计" }).waitFor();
  const layout = await page.evaluate(() => {
    const log = document.querySelector('[role="log"]');
    const panel = document.querySelector(".context-panel");
    const tabs = document.querySelector(".context-tabs");
    return {
      logHeight: log ? log.getBoundingClientRect().height : 0,
      panelWidth: panel ? panel.getBoundingClientRect().width : 0,
      tabsVisible: Boolean(tabs && tabs.getBoundingClientRect().height > 0),
      ledgerInMain: Boolean(
        document.querySelector(
          '.main-panel .native-group-status, .main-panel .native-delivery-ledger',
        ),
      ),
    };
  });
  assert.ok(
    layout.logHeight > 300,
    `chat log collapsed: ${JSON.stringify(layout)}`,
  );
  assert.ok(layout.tabsVisible, "detail tabs missing");
  assert.ok(!layout.ledgerInMain, "bookkeeping still occupies the chat column");
  await page.getByText("结果未知 · 需核对", { exact: true }).waitFor();
  await page.getByText("已完成", { exact: true }).waitFor();
  await page.getByText("未授权操作", { exact: true }).waitFor();
  assert.deepEqual(errors, []);
  for (const [name, size] of [
    ["desktop", { width: 1440, height: 1000 }],
    ["mobile", { width: 390, height: 844 }],
  ]) {
    await page.setViewportSize(size);
    const overflow = await page.evaluate(() => ({
      width: innerWidth,
      scrollWidth: document.documentElement.scrollWidth,
    }));
    assert.ok(
      overflow.scrollWidth <= overflow.width + 1,
      `${name} horizontal overflow ${JSON.stringify(overflow)}`,
    );
    await page.screenshot({
      path: `${out}/ledger-${name}.png`,
      fullPage: false,
    });
  }
  assert.ok(
    apiCalls.includes("/api/v1/groups/native-group/native-collaboration-audit"),
  );
  console.log(
    JSON.stringify({
      browser: await browser.version(),
      screenshots: ["ledger-desktop.png", "ledger-mobile.png"],
      apiCalls: [...new Set(apiCalls)],
      pageErrors: errors,
    }),
  );
} finally {
  await browser.close();
}
