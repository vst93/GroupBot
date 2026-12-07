import { chromium } from "playwright";
const base = "http://localhost:5173";
const browser = await chromium.launch();
const page = await browser.newPage({ viewport: { width: 1440, height: 1000 } });
const calls = [];
let schedules = [];
const group = { id: "g1", name: "工程组", leader_id: "", main_conversation_id: "c1", native: true };
await page.route("**/api/v1/**", (route) => {
  const req = route.request();
  const p = new URL(req.url()).pathname;
  const j = (b, s = 200) => route.fulfill({ status: s, contentType: "application/json", body: JSON.stringify(b) });
  if (p.endsWith("/schedules")) {
    if (req.method() === "POST") {
      const body = JSON.parse(req.postData() ?? "{}");
      calls.push({ method: "POST", body });
      const created = { id: "s1", name: body.name, group_id: body.group_id, agent_id: body.agent_id ?? "", goal_id: "", task_id: "", prompt: body.prompt, interval_minutes: body.interval_minutes, enabled: true, revision: 1, next_run_at: new Date(Date.now() + 3600e3).toISOString(), last_run_at: "", created_by: "owner", created_at: "", updated_at: "" };
      schedules = [created];
      return j(created, 201);
    }
    return j({ items: schedules });
  }
  if (p.includes("/schedules/")) {
    const body = JSON.parse(req.postData() ?? "{}");
    calls.push({ method: req.method(), body });
    if (req.method() === "PATCH") {
      schedules = schedules.map(s => ({ ...s, enabled: body.enabled ?? s.enabled, revision: s.revision + 1 }));
      return j(schedules[0]);
    }
    schedules = [];
    return route.fulfill({ status: 204, body: "" });
  }
  if (p.endsWith("/status")) return j({ native_development: true, native_chat_ready: true, runtimes: ["pi-native"] });
  if (p.endsWith("/agents")) return j({ items: [{ id: "a1", name: "原生甲", runtime: "pi-native", model_id: "", instructions: "", personality: "" }] });
  if (p.endsWith("/groups")) return j({ items: [group] });
  if (p.endsWith("/groups/g1/members")) return j({ items: [{ agent_id: "a1", name: "原生甲", archived: false }] });
  if (p.endsWith("/groups/g1/tool-policy")) return j({ group_allow_tools: false, revision: 0, is_sandbox: false });
  if (p.includes("/tasks") || p.includes("/goals") || p.includes("/workspaces")) return j({ items: [] });
  if (p.endsWith("/conversations")) return j({ items: [] });
  if (p.endsWith("/models") || p.endsWith("/tools") || p.endsWith("/profiles")) return j({ items: [] });
  return j({ items: [] });
});
const errors = [];
page.on("pageerror", (e) => errors.push(e.message));
await page.addInitScript(() => localStorage.setItem("groupbot.owner-token", "t"));
await page.goto(base);
await page.waitForTimeout(900);
await page.keyboard.press("Control+3");
await page.waitForTimeout(600);
const tabs = await page.locator(".group-detail-tabs button").allInnerTexts();
await page.locator(".group-detail-tabs").getByRole("tab", { name: "定时" }).click();
await page.waitForTimeout(500);
await page.getByRole("button", { name: /新建定时任务/ }).click();
await page.waitForTimeout(300);
await page.getByLabel("名称").fill("每日摘要");
await page.getByLabel("每次执行的指令").fill("总结今天的进展");
await page.getByLabel("间隔（分钟）").fill("1440");
await page.getByLabel("执行成员（可选）").selectOption("a1");
await page.getByRole("button", { name: "创建", exact: true }).click();
await page.waitForTimeout(700);
const listed = await page.locator(".schedule-list li").allInnerTexts();
await page.screenshot({ path: ".tmp/schedule.png" });
await page.locator(".schedule-list li .text-button").click();
await page.waitForTimeout(500);
const afterPause = await page.locator(".schedule-list li").first().innerText();
console.log(JSON.stringify({ tabs, listed: listed.map(t => t.split("\n")[0]), afterPause: afterPause.includes("已暂停"), calls, errors }));
await browser.close();
