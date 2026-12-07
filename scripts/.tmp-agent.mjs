import { chromium } from "playwright";
const base = "http://localhost:5173";
const browser = await chromium.launch();
const page = await browser.newPage({ viewport: { width: 1440, height: 1000 } });
await page.route("**/api/v1/**", (route) => {
  const req = route.request();
  const p = new URL(req.url()).pathname;
  const j = (b) => route.fulfill({ contentType: "application/json", body: JSON.stringify(b) });
  if (p.endsWith("/status")) return j({ native_development: true, native_chat_ready: true, runtimes: ["pi-native"] });
  if (p.endsWith("/agents")) return j({ items: [
    { id: "a1", name: "原生甲", runtime: "pi-native", model_id: "", instructions: "审查改动并给出结论", personality: "简洁" },
  ]});
  if (p.endsWith("/groups") || p.endsWith("/conversations") || p.endsWith("/models") || p.endsWith("/tools") || p.endsWith("/profiles")) return j({ items: [] });
  return j({ items: [] });
});
const errors = [];
page.on("pageerror", (e) => errors.push(e.message));
await page.addInitScript(() => localStorage.setItem("groupbot.owner-token", "t"));
await page.goto(base);
await page.waitForTimeout(800);
await page.keyboard.press("Control+2");
await page.waitForTimeout(600);
await page.getByRole("button", { name: /编辑 Agent/ }).click();
await page.waitForTimeout(400);
const nameVal = await page.getByLabel("名称").inputValue();
const instr = await page.getByLabel("工作说明（可选）").inputValue();
const disabled = await page.getByRole("button", { name: "保存修改" }).isDisabled();
await page.screenshot({ path: ".tmp/entity-agents.png" });
console.log(JSON.stringify({ nameVal, instr, saveDisabledWhenClean: disabled, errors }));
await browser.close();
