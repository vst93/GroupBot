import { chromium } from "playwright";
const base = "http://localhost:5173";
const browser = await chromium.launch();
const page = await browser.newPage({ viewport: { width: 1440, height: 1000 } });
let createBody = null;
await page.route("**/api/v1/**", (route) => {
  const req = route.request();
  const p = new URL(req.url()).pathname;
  const j = (b, s = 200) => route.fulfill({ status: s, contentType: "application/json", body: JSON.stringify(b) });
  if (req.method() === "POST" && p.endsWith("/groups")) {
    createBody = JSON.parse(req.postData() ?? "{}");
    return j({ id: "g9", name: createBody.name, leader_id: createBody.leader_id ?? "", main_conversation_id: "c9", native: true }, 201);
  }
  if (p.endsWith("/status")) return j({ native_development: true, native_chat_ready: true, runtimes: ["pi-native"] });
  if (p.endsWith("/agents")) return j({ items: [
    { id: "a1", name: "原生甲", runtime: "pi-native", model_id: "", instructions: "", personality: "" },
    { id: "a2", name: "原生乙", runtime: "pi-native", model_id: "", instructions: "", personality: "" },
  ]});
  if (p.endsWith("/groups")) return j({ items: [] });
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
await page.waitForTimeout(500);
await page.getByRole("button", { name: /创建小组/ }).first().click();
await page.waitForTimeout(500);
const dialog = page.getByRole("dialog");
await dialog.getByLabel("小组名称").fill("新工程组");
await dialog.getByRole("checkbox", { name: /使用 Pi 原生成员/ }).check();
await page.waitForTimeout(200);
const boxes = dialog.locator(".member-picker input[type=checkbox]");
await boxes.nth(0).check();
const leaderBefore = await dialog.locator("#new-group-leader").count();
await boxes.nth(1).check();
const leaderSelect = dialog.locator("#new-group-leader");
const leaderAfter = await leaderSelect.count();
const opts = await leaderSelect.locator("option").allInnerTexts();
await leaderSelect.selectOption("a2");
await page.screenshot({ path: ".tmp/ia-create-group.png" });
await dialog.getByRole("button", { name: "创建", exact: true }).click();
await page.waitForTimeout(700);
console.log(JSON.stringify({ leaderHiddenForSingle: leaderBefore === 0, leaderAfter, opts, createBody, errors }));
await browser.close();
