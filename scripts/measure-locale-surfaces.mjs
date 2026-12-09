// Two-direction locale measurement: a real binary served over HTTP, a real
// Chromium reading the rendered text of each surface, and a scan for the other
// language's script. Neither direction alone proves anything.
import { chromium } from "playwright";
import { spawn } from "node:child_process";
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

// The binary is built by the caller so this script measures exactly the tree that
// is about to be pushed, not a stale artifact.
const BIN = process.env.GROUPBOT_BIN || join(process.cwd(), ".tmp/groupbot");
const root = mkdtempSync(join(tmpdir(), "gb-i18n-"));
const port = 18080 + Math.floor(Math.random() * 400);

function run(args) {
  return new Promise((resolve, reject) => {
    const p = spawn(BIN, args, { stdio: ["ignore", "pipe", "pipe"] });
    let out = "";
    p.stdout.on("data", (d) => (out += d));
    p.stderr.on("data", (d) => (out += d));
    p.on("exit", (c) => (c === 0 ? resolve(out) : reject(new Error(out))));
  });
}

await run(["init", "--data-dir", root]);
const token = readFileSync(join(root, "owner.token"), "utf8").trim();
// The listen address is configuration, not a flag: edit the file the init wrote.
const cfgPath = join(root, "config.json");
const cfg = JSON.parse(readFileSync(cfgPath, "utf8"));
cfg.listen = `127.0.0.1:${port}`;
writeFileSync(cfgPath, JSON.stringify(cfg, null, 2));

const server = spawn(BIN, ["serve", "--data-dir", root], {
  stdio: ["ignore", "pipe", "pipe"],
});
const base = `http://127.0.0.1:${port}`;
for (let i = 0; i < 100; i++) {
  try {
    await fetch(base + "/api/v1/status");
    break;
  } catch {
    await new Promise((r) => setTimeout(r, 100));
  }
}

const CJK = /[\u3400-\u4dbf\u4e00-\u9fff\uf900-\ufaff]/;
const LATIN_SENTENCE = /\b[A-Za-z][A-Za-z'’-]*(?:\s+[A-Za-z'’-]+){2,}/;

const browser = await chromium.launch();
const page = await browser.newPage({ viewport: { width: 1600, height: 1100 } });


// Walk the surfaces the app exposes. The nav labels are found by their own
// translated text, so the walk works in either locale.
// The app switches views by state, not by URL, so each surface is reached the way
// a user reaches it: by clicking the rail item whose label is in their language.
const SURFACES = {
  en: ["Messages", "Agents", "Groups", "Schedules", "Usage", "Inbox", "Settings", "Memory"],
  zh: ["消息", "Agent", "小组", "定时任务", "用量", "人工收件箱", "设置", "记忆"],
};

async function signIn(locale) {
  await page.goto(base + "/");
  await page.evaluate((l) => localStorage.setItem("groupbot.locale", l), locale);
  await page.reload();
  await page.waitForTimeout(500);
  if (process.env.SANITY)
    console.error(`[${locale}] after reload: ${(await page.locator("body").innerText()).slice(0, 90).replace(/\n/g, " / ")}`);
  page.on("console", (m) => {
    if (process.env.SANITY && m.type() === "error") console.error(`[${locale}] console: ${m.text().slice(0, 200)}`);
  });
  page.on("pageerror", (e) => {
    if (process.env.SANITY) console.error(`[${locale}] pageerror: ${String(e).slice(0, 300)}`);
  });
  page.on("response", (r) => {
    if (r.url().includes("/api/") && r.status() >= 400)
      console.error(`[${locale}] ${r.status()} ${r.request().method()} ${new URL(r.url()).pathname}`);
  });
  const field = page.locator("#owner-token");
  if (await field.count()) {
    await field.fill(token);
    if (process.env.SANITY) {
      const btn = page.locator(".login-button");
      console.error(`[${locale}] button disabled=${await btn.isDisabled()} valueLen=${(await field.inputValue()).length} tokenLen=${token.length}`);
    }
    await page.locator(".login-button").click();
    await page.waitForTimeout(1500);
    if (process.env.SANITY) {
      const alert = await page.locator('[role="alert"]').allInnerTexts();
      const navCount = await page.locator(".primary-nav .nav-item").count();
      console.error(`[${locale}] after login: navItems=${navCount} alerts=${JSON.stringify(alert)}`);
      console.error(`[${locale}] body: ${(await page.locator("body").innerText()).slice(0, 160).replace(/\n/g, " / ")}`);
    }
  }
}

// Create one group so the group panels exist to be measured; the panels are where
// the archive hint, the tab strip and the governance copy live.
async function seed(base, token) {
  const h = { "Content-Type": "application/json", Authorization: `Bearer ${token}` };
  const agents = await (await fetch(base + "/api/v1/agents", { headers: h })).json();
  let agentId = agents.items?.[0]?.id;
  if (!agentId) {
    const made = await (
      await fetch(base + "/api/v1/agents", {
        method: "POST",
        headers: h,
        body: JSON.stringify({ name: "Scout", runtime: "mock" }),
      })
    ).json();
    agentId = made.id;
  }
  const group = await (
    await fetch(base + "/api/v1/groups", {
      method: "POST",
      headers: h,
      body: JSON.stringify({ name: "Audit group", member_ids: [agentId] }),
    })
  ).json();
  return group.id;
}

async function measure(locale) {
  await signIn(locale);
  const found = [];
  if (process.env.SANITY)
    console.error(
      `[${locale}] nav items: ${JSON.stringify(await page.locator(".primary-nav .nav-item").allInnerTexts())}`,
    );
  for (const name of SURFACES[locale]) {
    const item = page.locator(".primary-nav .nav-item", { hasText: name });
    if (await item.count()) {
      await item.first().click();
    } else {
      console.error(`[${locale}] MISSING nav item: ${name}`);
    }
    await page.waitForTimeout(700);
    const texts = await page.evaluate(() => {
      const out = [];
      const walk = (n) => {
        if (n.nodeType === 3) {
          const t = n.textContent.trim();
          if (t) out.push(t);
          return;
        }
        if (n.nodeType !== 1) return;
        const el = n;
        if (el.closest(".message-markdown") || el.dataset.userData) return;
        for (const a of ["aria-label", "title", "placeholder"])
          if (el.getAttribute(a)) out.push(el.getAttribute(a));
        for (const c of el.childNodes) walk(c);
      };
      walk(document.body);
      return out;
    });
    if (process.env.SANITY) {
      const sample = texts.filter((x) => x.length > 2).slice(-6);
      console.error(`[${locale}] ${name}: ${texts.length} nodes | ${sample.join(" | ")}`);
    }
    for (const t of texts) {
      const hit = locale === "en" ? CJK.test(t) : LATIN_SENTENCE.test(t);
      if (!hit) continue;
      // The language switch keeps its own label in the other language on purpose.
      if (/^(中文|English)$/.test(t)) continue;
      found.push({ surface: name, text: t.slice(0, 120) });
    }
  }
  // The group panels: overview, members, tasks, goals, knowledge, governance,
  // schedules. Each is a tab inside the group management view.
  if (groupIds.length) {
    const groupsItem = page.locator(".primary-nav .nav-item", {
      hasText: SURFACES[locale][2],
    });
    if (await groupsItem.count()) {
      await groupsItem.first().click();
      await page.waitForTimeout(500);
      const open = page.locator(".group-list-item", { hasText: groupIds[0].name });
      if (await open.count()) await open.first().click();
      await page.waitForTimeout(800);
      const tabs = await page
        .locator('.group-detail-tabs [role="tab"]')
        .allInnerTexts();
      if (process.env.SANITY) console.error(`[${locale}] group tabs: ${JSON.stringify(tabs)}`);
      for (let i = 0; i < tabs.length; i++) {
        const tab = page.locator('.group-detail-tabs [role="tab"]').nth(i);
        if (await tab.count()) {
          await tab.click();
          await page.waitForTimeout(500);
          const texts = await page.evaluate(() => {
            const out = [];
            const walk = (n) => {
              if (n.nodeType === 3) {
                const t = n.textContent.trim();
                if (t) out.push(t);
                return;
              }
              if (n.nodeType !== 1) return;
              const el = n;
              if (el.closest(".message-markdown") || el.dataset.userData) return;
              for (const a of ["aria-label", "title", "placeholder"])
                if (el.getAttribute(a)) out.push(el.getAttribute(a));
              for (const c of el.childNodes) walk(c);
            };
            walk(document.body);
            return out;
          });
          for (const t of texts) {
            const hit = locale === "en" ? CJK.test(t) : LATIN_SENTENCE.test(t);
            if (!hit) continue;
            if (/^(中文|English)$/.test(t)) continue;
            found.push({ surface: `group/${tabs[i]}`, text: t.slice(0, 120) });
          }
        }
      }
    }
  }
  return found;
}

const groupIds = [];
{
  const id = await seed(base, token);
  const h = { Authorization: `Bearer ${token}` };
  const g = await (await fetch(`${base}/api/v1/groups/${id}`, { headers: h })).json();
  groupIds.push(g);
}
// A measurement that walked nothing proves nothing. Every surface must have
// rendered real content before its silence means anything, so the node counts are
// asserted rather than eyeballed.
async function assertHealthy(locale) {
  await signIn(locale);
  const items = await page.locator(".primary-nav .nav-item").allInnerTexts();
  if (items.length !== 8)
    throw new Error(`[${locale}] expected 8 nav items, saw ${items.length}`);
  const body = await page.locator("body").innerText();
  if (body.trim().length < 100)
    throw new Error(`[${locale}] shell rendered almost nothing: ${body.slice(0, 80)}`);
  if (locale === "zh" && !/[\u4e00-\u9fff]/.test(body))
    throw new Error(`[${locale}] Chinese shell has no Chinese at all`);
  if (locale === "en" && /[\u4e00-\u9fff]/.test(body))
    throw new Error(`[${locale}] English shell already carries Chinese`);
  console.error(`[${locale}] healthy: ${items.length} nav items, ${body.length} chars`);
}

await assertHealthy("en");
await assertHealthy("zh");
const en = await measure("en");
const zh = await measure("zh");
console.log(
  JSON.stringify(
    { english_surfaces_with_chinese: en, chinese_surfaces_with_english: zh },
    null,
    2,
  ),
);

await browser.close();
server.kill();
rmSync(root, { recursive: true, force: true });

// A leak is a failure, not a report: this is meant to gate a slice, so a non-empty
// result has to stop the run rather than scroll past.
if (en.length || zh.length) process.exitCode = 1;
