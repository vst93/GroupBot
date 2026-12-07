import { chromium } from "playwright";
const base = "http://localhost:5173";
const browser = await chromium.launch();
const page = await browser.newPage({ viewport: { width: 1440, height: 1000 } });
const calls = [];
const group = { id: "group-1", name: "协作组", leader_id: "", main_conversation_id: "c-1", native: true };
await page.route("**/api/v1/**", (route) => {
  const req = route.request();
  const p = new URL(req.url()).pathname;
  const j = (b) => route.fulfill({ contentType: "application/json", body: JSON.stringify(b) });
  calls.push(`${req.method()} ${p}`);
  if (p.endsWith("/status")) return j({ native_development: true, native_chat_ready: true, runtimes: ["pi-native"] });
  if (p.endsWith("/agents")) return j({ items: [
    { id: "a1", name: "原生甲", runtime: "pi-native", model_id: "", instructions: "旧说明", personality: "" },
    { id: "a2", name: "原生乙", runtime: "pi-native", model_id: "", instructions: "", personality: "" },
    { id: "a3", name: "Mock", runtime: "mock", model_id: "", instructions: "", personality: "" },
  ]});
  if (p.endsWith("/groups")) return j({ items: [group] });
  if (p.endsWith("/groups/group-1/members")) return j({ items: [{ agent_id: "a1", name: "原生甲", archived: false }] });
  if (p.endsWith("/conversations")) return j({ items: [] });
  if (p.endsWith("/models") || p.endsWith("/tools") || p.endsWith("/profiles")) return j({ items: [] });
  return j({ items: [] });
});
const errors = [];
page.on("pageerror", (e) => errors.push(e.message));
await page.addInitScript(() => localStorage.setItem("groupbot.owner-token", "t"));
await page.goto(base);
await page.waitForTimeout(800);
await page.keyboard.press("Control+3");
await page.waitForTimeout(700);
console.log("body:", (await page.locator("body").innerText()).slice(0, 400));
const btns = await page.locator(".section-overlay button").allInnerTexts();
console.log("buttons:", JSON.stringify(btns));
await page.getByRole("button", { name: /成员管理/ }).click();
await page.waitForTimeout(600);
const members = await page.locator(".member-editor-list li").allInnerTexts();
const addButtons = await page.getByRole("button", { name: "加入小组" }).count();
await page.screenshot({ path: ".tmp/entity-groups.png" });
console.log(JSON.stringify({ members, addButtons, errors, calls: calls.filter(c => !c.startsWith("GET")) }));
await browser.close();
