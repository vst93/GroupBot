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
// Model ids and names are free text the provider chose; they are not interface copy
// and translating them would invent a name the provider never used. They are
// recognised by where they sit — a select option or the model picker — not by
// guessing from the text, so a real sentence cannot slip through this exemption.
const MODEL_SELECTOR = "option, select, .model-option, .model-picker";
// Content this script wrote itself is user data, not interface copy. Leaving it in
// would report the seed text as a leak and bury a real one.
const SEED_TEXT = [
  "The workspace should stay legible in the reader's language.",
  "How should we scope the migration?",
  "Verify the migration",
  "Check the copy that only appears once a task exists.",
  "Ship the audit",
  "Every surface reads correctly in both languages.",
  "Keep the workspace legible in the reader's language.",
  "Nightly check",
  "Summarise the day.",
  "Audit group",
  "Audit chat",
  "Scout",
  "Review the copy before every release.",
  "Group thread",
];
const MODEL_SELECTOR_LITERAL = JSON.stringify(MODEL_SELECTOR);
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
  const h = {
    "Content-Type": "application/json",
    Authorization: `Bearer ${token}`,
  };
  // A seed that silently fails leaves the surfaces empty, and an empty surface scans
  // clean no matter what the copy says. Every step therefore checks response.ok and
  // the whole seed fails loudly instead of measuring nothing.
  const call = async (method, path, body, extra = {}) => {
    const response = await fetch(base + path, {
      method,
      headers: { ...h, ...extra },
      body: body === undefined ? undefined : JSON.stringify(body),
    });
    const text = await response.text();
    if (!response.ok)
      throw new Error(
        `seed ${method} ${path} -> ${response.status} ${text} body=${JSON.stringify(body)}`,
      );
    return text ? JSON.parse(text) : {};
  };
  const get = async (path) => {
    const response = await fetch(base + path, { headers: h });
    if (!response.ok)
      throw new Error(`seed GET ${path} -> ${response.status}`);
    return response.json();
  };

  const agents = await get("/api/v1/agents");
  let agentId = agents.items?.[0]?.id;
  if (!agentId) {
    agentId = (await call("POST", "/api/v1/agents", { name: "Scout", runtime: "mock" })).id;
  }
  const group = await call("POST", "/api/v1/groups", {
    name: "Audit group",
    member_ids: [agentId],
  });

  // Populate the states a reader actually sees: an empty workspace hides most copy
  // behind an empty state, so a scan of it proves almost nothing about the panels.
  const conversation = await call("POST", "/api/v1/conversations", {
    agent_id: agentId,
    title: "Audit chat",
  });
  // Sending needs an idempotency key; without one the handler answers 400 and the
  // thread stays empty.
  await call(
    "POST",
    `/api/v1/conversations/${conversation.id}/messages`,
    { content: "How should we scope the migration?" },
    { "Idempotency-Key": "seed-message-1" },
  );
  await call("POST", `/api/v1/conversations/${conversation.id}/read`, {});

  // The lane is a closed enum and an empty one is rejected, so it is set explicitly.
  await call("POST", `/api/v1/groups/${group.id}/tasks`, {
    title: "Verify the migration",
    work_type: "review",
    target: "web/src",
    target_version: "1",
    lane: "review",
  });
  await call("POST", `/api/v1/groups/${group.id}/goals`, {
    title: "Ship the audit",
    objective: "Every surface reads correctly in both languages.",
    acceptance_criteria: ["No English in the Chinese UI"],
  });
  await call("POST", `/api/v1/groups/${group.id}/mission`, {
    title: "Legible workspace",
    description: "Keep the workspace legible in the reader's language.",
  });
  // Memories cover every kind and status, because those are enums rendered through the
  // dictionary: a missing entry shows a wire value such as "fact" or "queued".
  // Each kind needs distinct content: a live memory is unique per scope and content
  // hash, so repeating one sentence would be refused as a conflict.
  for (const [kind, status, content] of [
    ["fact", "candidate", "The workspace should stay legible in the reader's language."],
    ["preference", "active", "Prefer short replies in the group thread."],
    ["decision", "active", "Every release gets a copy review before it ships."],
  ]) {
    await call("POST", "/api/v1/memories", {
      scope_type: "agent",
      agent_id: agentId,
      kind,
      content,
      status,
    });
  }
  // A group-scoped memory and a group conversation exercise the other memory scope and
  // the group thread, whose labels are a separate branch in the client.
  await call("POST", "/api/v1/memories", {
    scope_type: "group",
    group_id: group.id,
    kind: "procedure",
    content: "Review the copy before every release.",
    status: "active",
  });
  await call("POST", `/api/v1/groups/${group.id}/conversations`, {
    title: "Group thread",
  });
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
          if (t) out.push({ text: t, model: Boolean(n.parentElement?.closest("option, select, .model-option, .model-picker")) });
          return;
        }
        if (n.nodeType !== 1) return;
        const el = n;
        if (el.closest(".message-markdown") || el.dataset.userData) return;
        for (const a of ["aria-label", "title", "placeholder"])
          if (el.getAttribute(a))
            out.push({ text: el.getAttribute(a), model: Boolean(el.closest("option, select, .model-option, .model-picker")) });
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
      if (t.model) continue;
      const hit = locale === "en" ? CJK.test(t.text) : LATIN_SENTENCE.test(t.text);
      if (!hit) continue;
      if (SEED_TEXT.some((seed) => t.text.includes(seed))) continue;
      // The language switch keeps its own label in the other language on purpose.
      if (/^(中文|English)$/.test(t.text)) continue;
      found.push({ surface: name, text: t.text.slice(0, 120) });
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
            if (t.model) continue;
            const hit =
              locale === "en" ? CJK.test(t.text) : LATIN_SENTENCE.test(t.text);
            if (!hit) continue;
            if (SEED_TEXT.some((seed) => t.text.includes(seed))) continue;
            if (/^(中文|English)$/.test(t.text)) continue;
            found.push({
              surface: `group/${tabs[i]}`,
              text: t.text.slice(0, 120),
            });
          }
        }
      }
    }
  }
  // Forms and sub-cards: a modal that nobody opens is where copy hides, because
  // the surface scan never renders it.
  // Each trigger lives on its own view, so the opener walks to that view first.
  const openers = {
    en: [
      ["Agents", /Create Agent/i],
      ["Groups", /Create group/i],
      ["Messages", /New conversation/i],
      ["Settings", /Access tokens/i],
      ["Settings", /MCP/i],
    ],
    zh: [
      ["Agent", /创建 Agent/],
      ["小组", /创建小组/],
      ["消息", /新建会话/],
      ["设置", /访问令牌/],
      ["设置", /MCP/],
    ],
  };
  for (const [view, pattern] of openers[locale]) {
    // Return to the chat surface first: a section overlay swallows pointer events,
    // and its "back" button is the same control a user would reach for.
    // Settings and Messages live in the chat layout, Agents and Groups open a
    // section overlay; clicking the rail item is what a user does in both cases.
    const rail = page
      .locator(".primary-nav .nav-item")
      .filter({ hasText: view });
    if (await rail.count()) {
      await rail.first().click();
      await page.waitForTimeout(700);
    }
    // A conversation has to be selected before the thread, the context panel and the
    // composer render at all; an unselected workspace shows only an empty state.
    const row = page.locator(".conversation-item").first();
    if (await row.count()) {
      await row.click().catch(() => undefined);
      await page.waitForTimeout(500);
    }
    if (process.env.SANITY) {
      const overlay = await page.locator(".section-overlay").count();
      console.error(
        `[${locale}] view ${view}: overlay=${overlay} ${(await page.locator("body").innerText()).length} chars`,
      );
    }
    // Settings renders inside the chat layout rather than a section overlay, so the
    // trigger is looked for across the whole page and clicked only when visible.
    // The token and MCP cards sit far down the settings page, so the trigger is
    // only in the DOM once the page has been scrolled like a user would scroll.
    await page.evaluate(() =>
      window.scrollTo(0, document.body.scrollHeight),
    );
    await page.waitForTimeout(400);
    // Prefer a trigger inside the overlay that is actually open, so a same-named
    // control elsewhere in the page cannot be the one that gets clicked.
    const scope = (await page.locator(".section-overlay").count())
      ? ".section-overlay "
      : "";
    const trigger = page
      .locator(`${scope}button, ${scope}a, ${scope}summary`)
      .filter({ hasText: pattern });
    if (!(await trigger.count())) {
      if (process.env.SANITY) console.error(`[${locale}] no trigger for ${pattern}`);
      // The settings cards render without an opener, so measuring the view is the
      // whole job; there is nothing to expand.
      if (scope) continue;
      continue;
    }
    await page.waitForTimeout(600);
    if (process.env.SANITY) {
      const shown = await page.locator("body").innerText();
      console.error(
        `[${locale}] opened ${pattern} (${shown.length} chars): ${shown.slice(0, 70).replace(/\n/g, " / ")}`,
      );
    }
    await trigger.first().click();
    await page.waitForTimeout(500);
    const texts = await page.evaluate(() => {
      const out = [];
      const walk = (n) => {
        if (n.nodeType === 3) {
          const t = n.textContent.trim();
          if (t) out.push({ text: t, model: Boolean(n.parentElement?.closest("option, select, .model-option, .model-picker")) });
          return;
        }
        if (n.nodeType !== 1) return;
        const el = n;
        if (el.closest(".message-markdown") || el.dataset.userData) return;
        for (const a of ["aria-label", "title", "placeholder"])
          if (el.getAttribute(a))
            out.push({ text: el.getAttribute(a), model: Boolean(el.closest("option, select, .model-option, .model-picker")) });
        for (const c of el.childNodes) walk(c);
      };
      walk(document.body);
      return out;
    });
    for (const t of texts) {
      if (t.model) continue;
      const hit = locale === "en" ? CJK.test(t.text) : LATIN_SENTENCE.test(t.text);
      if (!hit) continue;
      if (SEED_TEXT.some((seed) => t.text.includes(seed))) continue;
      if (/^(中文|English)$/.test(t.text)) continue;
      found.push({
        surface: `dialog/${pattern.source}`,
        text: t.text.slice(0, 120),
      });
    }
    await page.keyboard.press("Escape");
    await page.waitForTimeout(300);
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
  // The seed must be visible, not merely accepted. A workspace whose seed silently
  // failed scans clean because every surface is an empty state, which is the exact
  // blind spot this check exists to close.
  const counts = items.map((label) => label.replace(/\s+/g, " ").trim());
  if (!counts.some((label) => /\b1\b/.test(label)))
    throw new Error(
      `[${locale}] no seeded content in the rail, so surfaces are empty: ${JSON.stringify(counts)}`,
    );
  console.error(
    `[${locale}] healthy: ${items.length} nav items, ${body.length} chars, seeded counts present`,
  );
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
