import { chromium } from "playwright";
const base = "http://localhost:5173";
const browser = await chromium.launch();
const page = await browser.newPage({ viewport: { width: 1440, height: 1000 } });
let policyPuts = [];
let agentAllow = false, groupAllow = false;
const group = { id: "g1", name: "工程组", leader_id: "a1", main_conversation_id: "c1", native: true };
await page.route("**/api/v1/**", (route) => {
  const req = route.request();
  const p = new URL(req.url()).pathname;
  const j = (b, s = 200) => route.fulfill({ status: s, contentType: "application/json", body: JSON.stringify(b) });
  if (req.method() === "PATCH" && p.includes("/tool-policy")) {
    const body = JSON.parse(req.postData() ?? "{}");
    policyPuts.push({ path: p, body });
    if (p.includes("/agents/")) agentAllow = body.allow_tools;
    else groupAllow = body.allow_tools;
    return j(p.includes("/agents/")
      ? { agent_allow_tools: agentAllow, revision: 1, is_sandbox: false }
      : { group_allow_tools: groupAllow, revision: 1, is_sandbox: false });
  }
  if (p.endsWith("/tool-policy")) return j(p.includes("/agents/")
    ? { agent_allow_tools: agentAllow, revision: 0, is_sandbox: false }
    : { group_allow_tools: groupAllow, revision: 0, is_sandbox: false });
  if (p.endsWith("/status")) return j({ native_development: true, native_chat_ready: true, runtimes: ["pi-native"] });
  if (p.endsWith("/agents")) return j({ items: [
    { id: "a1", name: "原生甲", runtime: "pi-native", model_id: "", instructions: "", personality: "" },
    { id: "a2", name: "原生乙", runtime: "pi-native", model_id: "", instructions: "", personality: "" },
  ]});
  if (p.endsWith("/groups")) return j({ items: [group] });
  if (p.endsWith("/groups/g1/members")) return j({ items: [{ agent_id: "a1", name: "原生甲", archived: false }] });
  if (p.endsWith("/conversations/c1")) return j({ id: "c1", agent_id: "", group_id: "g1", title: "主群聊", created_at: "2026-12-07T00:00:00Z" });
  if (p.endsWith("/conversations")) return j({ items: [{ id: "c1", agent_id: "", group_id: "g1", title: "主群聊", created_at: "2026-12-07T00:00:00Z" }] });
  if (p.includes("/messages")) return j({ items: [], next_cursor: 0 });
  if (p.includes("/native-sessions") || p.includes("/native-history") || p.includes("/native-deliveries")) return j({ items: [], next_cursor: 0, has_more: false });
  if (p.endsWith("/run-state")) return j({ cursor: 0, runs: [], previews: {}, preview_truncated: {} });
  if (p.includes("/events")) return j({ items: [], next_cursor: 0 });
  if (p.endsWith("/models") || p.endsWith("/tools") || p.endsWith("/profiles")) return j({ items: [] });
  return j({ items: [] });
});
const errors = [];
page.on("pageerror", (e) => errors.push(e.message));
await page.addInitScript(() => localStorage.setItem("groupbot.owner-token", "t"));
await page.goto(`${base}/?conversation=c1`);
await page.waitForTimeout(1200);

const panel = page.locator(".context-panel");
const memberCount = await panel.locator(".member-row").count();
const addBtn = await panel.getByRole("button", { name: "添加" }).count();
await panel.getByRole("button", { name: "添加" }).click();
await page.waitForTimeout(300);
const addableRows = await panel.locator(".member-add-list .member-row").allInnerTexts();
const addableAgentNames = addableRows.map(t => t.split("\n")[0]);
await page.screenshot({ path: ".tmp/tools-context.png" });

// group tool policy
await page.getByRole("button", { name: /管理小组/ }).click();
await page.waitForTimeout(600);
await page.locator(".group-detail-tabs").getByRole("tab", { name: "概览" }).click();
await page.waitForTimeout(500);
const groupPolicy = await page.locator(".group-detail-body .tool-policy-card").count();
await page.locator(".group-detail-body .tool-policy-toggle input").click();
await page.waitForTimeout(500);

// agent tool policy
await page.keyboard.press("Control+2");
await page.waitForTimeout(600);
await page.getByRole("button", { name: /编辑 Agent/ }).first().click();
await page.waitForTimeout(400);
const agentPolicy = await page.locator(".entity-editor .tool-policy-card").count();
await page.locator(".entity-editor .tool-policy-toggle input").click();
await page.waitForTimeout(500);
await page.screenshot({ path: ".tmp/tools-agent.png" });

console.log(JSON.stringify({ memberCount, addBtn, addableAgentNames, groupPolicy, agentPolicy, policyPuts, errors }));
await browser.close();
