import { chromium } from "playwright";
const base = "http://localhost:5173";
const browser = await chromium.launch();
const page = await browser.newPage({ viewport: { width: 1440, height: 1000 } });
const groups = [
  { id: "g1", name: "工程组", leader_id: "a2", main_conversation_id: "c1", native: true },
  { id: "g2", name: "研究组", leader_id: "", main_conversation_id: "c2", native: false },
];
const membersByGroup = {
  g1: [{ agent_id: "a1", name: "原生甲", archived: false }, { agent_id: "a2", name: "原生乙", archived: false }],
  g2: [{ agent_id: "m1", name: "Mock甲", archived: false }],
};
await page.route("**/api/v1/**", (route) => {
  const p = new URL(route.request().url()).pathname;
  const j = (b) => route.fulfill({ contentType: "application/json", body: JSON.stringify(b) });
  if (p.endsWith("/status")) return j({ native_development: true, native_chat_ready: true, runtimes: ["pi-native"] });
  if (p.endsWith("/agents")) return j({ items: [
    { id: "a1", name: "原生甲", runtime: "pi-native", model_id: "", instructions: "", personality: "" },
    { id: "a2", name: "原生乙", runtime: "pi-native", model_id: "", instructions: "", personality: "" },
    { id: "a3", name: "原生丙", runtime: "pi-native", model_id: "", instructions: "", personality: "" },
    { id: "m1", name: "Mock甲", runtime: "mock", model_id: "", instructions: "", personality: "" },
  ]});
  if (p.endsWith("/groups")) return j({ items: groups });
  const m = p.match(/groups\/(g\d)\/members/);
  if (m) return j({ items: membersByGroup[m[1]] ?? [] });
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
const rail = await page.getByRole("navigation", { name: "工作区" }).innerText();
await page.keyboard.press("Control+3");
await page.waitForTimeout(700);
const groupNames = await page.locator(".group-list-copy b").allInnerTexts();
await page.getByRole("tab", { name: "成员" }).click();
await page.waitForTimeout(500);
const addable = await page.locator(".member-editor-list li").allInnerTexts();
await page.getByRole("tab", { name: "任务" }).click();
await page.waitForTimeout(600);
const taskSurface = await page.locator(".group-detail-body").innerText();
await page.screenshot({ path: ".tmp/ia-groups.png" });
console.log(JSON.stringify({
  rail: rail.replace(/\n+/g, " | "),
  groupNames, addable,
  taskTabShows: taskSurface.slice(0, 90).replace(/\n+/g, " / "),
  errors,
}));
await browser.close();
