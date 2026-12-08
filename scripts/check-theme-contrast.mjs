#!/usr/bin/env node
// Sweeps every rendered text node in both themes and fails on dark-only
// regressions.
//
// Three audits rejected earlier versions of this work for the same reason: a
// check that enumerates selectors only guards what someone thought to list. Each
// time, the real defect was on a surface nobody had listed (rgba() panels, the
// already-dark rail, the inherited root colour, accent ink). So this script does
// not use an allowlist. It walks every element with text in every view, measures
// the composited contrast in light and dark, and compares the two.
//
// Two thresholds, for two different reasons:
//   - A dark-only regression (light >= 4.5, dark < 4.5) is our bug and fails the
//     run. This is the class the audits kept finding.
//   - Text below 4.5:1 in BOTH themes is pre-existing design, reported but not
//     failed, because fixing the light theme's existing palette is outside this
//     change. It is printed so it stays visible rather than silently accepted.
//
// Usage: npm run check:theme
import assert from "node:assert/strict";
import { spawn, spawnSync } from "node:child_process";
import { once } from "node:events";
import { mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { createServer } from "node:net";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { chromium } from "playwright";

const binary = process.argv[2] ?? ".tmp/groupbot";
const AA = 4.5;
const VIEWS = [
  "chats",
  "agents",
  "groups",
  "schedules",
  "inbox",
  "memories",
  "usage",
  "settings",
];

// measureInPage runs in the browser. It composites ancestor backgrounds so a
// translucent surface is measured against what is actually behind it, and it keys
// each row by class plus text so the same element can be paired across themes.
function measureInPage() {
  const luminance = ([r, g, b]) => {
    const channel = (value) => {
      const scaled = value / 255;
      return scaled <= 0.03928 ? scaled / 12.92 : ((scaled + 0.055) / 1.055) ** 2.4;
    };
    return 0.2126 * channel(r) + 0.7152 * channel(g) + 0.0722 * channel(b);
  };
  const parse = (value) => {
    const match = /rgba?\(([^)]+)\)/.exec(value || "");
    if (!match) return null;
    const parts = match[1].split(/[,\s/]+/).filter(Boolean).map(Number);
    return { rgb: [parts[0], parts[1], parts[2]], alpha: parts.length > 3 ? parts[3] : 1 };
  };
  const composite = (front, back) =>
    front.rgb.map((value, index) =>
      Math.round(value * front.alpha + back[index] * (1 - front.alpha)),
    );
  const background = (element) => {
    const chain = [];
    for (let node = element; node; node = node.parentElement) chain.push(node);
    let result = [255, 255, 255];
    for (const node of chain.reverse()) {
      const colour = parse(getComputedStyle(node).backgroundColor);
      if (colour && colour.alpha > 0) result = composite(colour, result);
    }
    return result;
  };
  const rows = [];
  // Walk TEXT NODES, not elements. Skipping elements that contain a child is what
  // hid every icon+label button from this check: <button><svg/><span>Create</span>
  // </button> has children, so it was never measured, and a dark-only regression
  // on the primary call to action went unseen. The text node's parent element is
  // the thing whose colour applies, and background() walks ancestors, so a label
  // inside a button is measured against the button's own background.
  const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
  const seenNodes = new Set();
  while (walker.nextNode()) {
    const node = walker.currentNode;
    const text = (node.textContent || "").trim();
    if (!text) continue;
    const element = node.parentElement;
    if (!element || seenNodes.has(element)) continue;
    seenNodes.add(element);
    const rect = element.getBoundingClientRect();
    if (rect.width < 4 || rect.height < 4) continue;
    const style = getComputedStyle(element);
    if (style.visibility === "hidden" || style.display === "none") continue;
    if (Number(style.opacity) < 0.1) continue;
    const colour = parse(style.color);
    if (!colour) continue;
    const back = background(element);
    const front = colour.alpha < 1 ? composite(colour, back) : colour.rgb;
    const one = luminance(front);
    const two = luminance(back);
    const ratio = (Math.max(one, two) + 0.05) / (Math.min(one, two) + 0.05);
    const classes = (element.className || "")
      .toString()
      .split(/\s+/)
      .filter(Boolean)
      .slice(0, 2)
      .join(".");
    rows.push({
      key: `${classes || element.tagName}|${text.slice(0, 24)}`,
      classes,
      text: text.slice(0, 30),
      ratio: Number(ratio.toFixed(2)),
      foreground: style.color,
      background: `rgb(${back.join(",")})`,
    });
  }
  return rows;
}

const root = await mkdtemp(join(tmpdir(), "groupbot-contrast-"));
const probe = createServer();
probe.listen(0, "127.0.0.1");
await once(probe, "listening");
const { port } = probe.address();
await new Promise((resolveClose) => probe.close(resolveClose));
const base = `http://127.0.0.1:${port}`;
let server;
let browser;
const failures = [];
try {
  const init = spawnSync(binary, ["init", "--data-dir", root], { encoding: "utf8" });
  assert.equal(init.status, 0, init.stderr);
  const token = (await readFile(join(root, "owner.token"), "utf8")).trim();
  const config = JSON.parse(await readFile(join(root, "config.json"), "utf8"));
  config.listen = `127.0.0.1:${port}`;
  await writeFile(join(root, "config.json"), JSON.stringify(config, null, 2));
  server = spawn(binary, ["serve", "--data-dir", root], { stdio: ["ignore", "ignore", "pipe"] });
  let log = "";
  server.stderr.on("data", (chunk) => {
    log += chunk.toString();
  });
  let ready = false;
  for (let attempt = 0; attempt < 150; attempt += 1) {
    try {
      ready = (await fetch(`${base}/healthz`)).ok;
    } catch {}
    if (ready) break;
    await new Promise((resolveDelay) => setTimeout(resolveDelay, 100));
  }
  assert.ok(ready, `server failed to start: ${log}`);

  // Seed content so the chat detail surface, not just empty shells, is measured.
  const call = async (path, options = {}) => {
    const response = await fetch(base + path, {
      ...options,
      headers: {
        Authorization: `Bearer ${token}`,
        "Content-Type": "application/json",
        ...(options.headers ?? {}),
      },
    });
    return response.json();
  };
  const agent = await call("/api/v1/agents", {
    method: "POST",
    body: JSON.stringify({ name: "Contrast probe", runtime: "mock" }),
  });
  const conversation = await call("/api/v1/conversations", {
    method: "POST",
    body: JSON.stringify({ agent_id: agent.id, title: "Contrast conversation" }),
  });
  await call(`/api/v1/conversations/${conversation.id}/messages`, {
    method: "POST",
    body: JSON.stringify({ content: "Contrast probe message" }),
  });

  browser = await chromium.launch();

  // sweep measures a set of pages in one theme and returns the worst instance of
  // each element. `scenario` decides which pages and which viewport, because the
  // surfaces differ: the workspace needs an owner token, the login page must not
  // have one, and the narrow viewport exercises different layout rules.
  const sweep = async (theme, scenario) => {
    const page = await browser.newPage({ viewport: scenario.viewport });
    await page.addInitScript(
      ([ownerToken, chosen, signedIn]) => {
        if (signedIn) localStorage.setItem("groupbot.owner-token", ownerToken);
        localStorage.setItem("groupbot.theme", chosen);
      },
      [token, theme, scenario.signedIn],
    );
    const seen = new Map();
    for (const view of scenario.views) {
      const url = view === "login" ? base + "/" : `${base}/?view=${view}`;
      await page.goto(url);
      await page.waitForTimeout(1300);
      for (const row of await page.evaluate(measureInPage)) {
        const key = `${view}::${row.key}`;
        // Keep the worst instance of a repeated element.
        if (!seen.has(key) || row.ratio < seen.get(key).ratio) seen.set(key, row);
      }
    }
    await page.close();
    return seen;
  };

  // Three scenarios, because each one was a blind spot at some point: the
  // workspace at desktop width, the login page (which needs no token and was
  // never rendered before), and the workspace at phone width.
  const scenarios = [
    {
      name: "desktop",
      signedIn: true,
      viewport: { width: 1440, height: 900 },
      views: VIEWS,
    },
    {
      name: "login",
      signedIn: false,
      viewport: { width: 1440, height: 900 },
      views: ["login"],
    },
    {
      name: "narrow",
      signedIn: true,
      viewport: { width: 390, height: 844 },
      views: VIEWS,
    },
  ];

  const light = new Map();
  const dark = new Map();
  for (const scenario of scenarios) {
    for (const [row, theme] of [
      [await sweep("light", scenario), "light"],
      [await sweep("dark", scenario), "dark"],
    ]) {
      const target = theme === "light" ? light : dark;
      for (const [key, value] of row) {
        const scoped = `${scenario.name}::${key}`;
        if (!target.has(scoped) || value.ratio < target.get(scoped).ratio) {
          target.set(scoped, value);
        }
      }
    }
  }

  // Two ways the dark theme can be wrong:
  //
  //   1. It pushes text below AA that the light theme passes.
  //   2. It makes text materially HARDER to read than the light theme, even when
  //      both are below AA. This is the case that was missed: the primary button
  //      went from 4.09:1 to 2.67:1 and was filed as "pre-existing" because the
  //      light value was also below 4.5. Comparing against the light theme is not
  //      a regression test; comparing dark to light is.
  //
  // A surface that is identical in both themes (the nav count, the shortcut hint)
  // is existing design and is reported without failing.
  const REGRESSION_MARGIN = 0.25;
  const regressions = [];
  const preExisting = [];
  for (const [key, darkRow] of dark) {
    const lightRow = light.get(key);
    if (!lightRow) continue;
    // Only a value below AA can be a readability defect. Within that, if the dark
    // theme made it materially worse than light, it is our regression; if the two
    // themes are about the same, the palette predates this work.
    const worseThanLight = darkRow.ratio < lightRow.ratio - REGRESSION_MARGIN;
    if (darkRow.ratio < AA && (lightRow.ratio >= AA || worseThanLight)) {
      regressions.push({ key, lightRow, darkRow });
    } else if (darkRow.ratio < AA) {
      preExisting.push({ key, lightRow, darkRow });
    }
  }

  console.log(
    `measured ${light.size} text nodes per theme across ${scenarios.length} scenarios (${scenarios
      .map((scenario) => `${scenario.name}:${scenario.views.length}`)
      .join(", ")})`,
  );
  console.log(`dark-only regressions below ${AA}:1: ${regressions.length}`);
  for (const item of regressions.sort((a, b) => a.darkRow.ratio - b.darkRow.ratio)) {
    console.log(
      `  ${item.darkRow.ratio}:1 (light ${item.lightRow.ratio}:1)  .${item.darkRow.classes}  "${item.darkRow.text}"  ${item.darkRow.foreground} on ${item.darkRow.background}`,
    );
    failures.push(
      `${item.key}: ${item.darkRow.ratio}:1 in dark but ${item.lightRow.ratio}:1 in light — ${item.darkRow.foreground} on ${item.darkRow.background}`,
    );
  }
  if (preExisting.length) {
    console.log(
      `\nbelow ${AA}:1 in BOTH themes (pre-existing design, not failed): ${preExisting.length}`,
    );
    for (const item of preExisting.sort((a, b) => a.darkRow.ratio - b.darkRow.ratio).slice(0, 10)) {
      console.log(
        `  dark ${item.darkRow.ratio}:1 / light ${item.lightRow.ratio}:1  .${item.darkRow.classes}  "${item.darkRow.text}"`,
      );
    }
  }
} finally {
  await browser?.close();
  if (server && server.exitCode === null) {
    server.kill("SIGTERM");
    await Promise.race([once(server, "exit"), new Promise((r) => setTimeout(r, 5000))]);
  }
  await rm(root, { recursive: true, force: true });
}

if (failures.length) {
  console.error("\ndark-theme contrast regressions:");
  for (const failure of failures) console.error(`  ${failure}`);
  process.exit(1);
}
console.log("\nno dark-only contrast regressions");
