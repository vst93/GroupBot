#!/usr/bin/env node
// Measures real rendered contrast in both themes against the built app.
//
// The generated dark theme is derived from the light theme, so a bug in the
// generator produces a plausible-looking stylesheet that is unreadable on
// screen. Two such bugs shipped: rgba() surfaces were left light while their
// text was inverted, and the already-dark navigation rail was inverted into
// dark-on-dark. Unit tests could not see either, because they only inspect the
// generated CSS text. This script renders the app in Chromium and measures
// computed styles, which is the only way to catch "the generator emitted
// something valid but wrong".
//
// Usage: npm run check:theme   (builds first)
import assert from "node:assert/strict";
import { spawn, spawnSync } from "node:child_process";
import { once } from "node:events";
import { mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { createServer } from "node:net";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { chromium } from "playwright";

const binary = process.argv[2] ?? ".tmp/groupbot";
// 4.5:1 is the WCAG AA threshold for body text. Small decorative hints are
// measured too, so a regression shows up rather than hiding behind an exemption.
const MIN_RATIO = 4.5;

// Every surface the audits called out by name, plus the general shell. A
// selector that no longer exists fails the run instead of silently passing.
const targets = [
  [".chat-title h1", "conversation title"],
  [".rail-brand b, .rail-brand", "rail brand"],
  [".workspace-meta b", "workspace name"],
  [".workspace-meta small", "workspace subtitle"],
  [".connection-row span:nth-child(2)", "connection label"],
  [".nav-item span", "navigation item"],
  [".sidebar-create", "new conversation button"],
];

// Surfaces that carry no colour rule of their own and therefore inherit from
// :root. The light root sets `color`, so a dark theme that only overrides custom
// properties leaves these dark-on-dark. The inbox and settings empty states
// measured 1.27:1 before the root colour was inverted, and the rendered check is
// the only thing that can see an inherited colour.
const inheritedTargets = [
  ["/?view=inbox", ".empty-state", "inbox empty state"],
  // The usage page shows an empty state only while loading or with no data, so
  // the stable surface is a card label rather than .empty-state.
  ["/?view=usage", ".field-hint", "usage empty hint"],
  ["/?view=settings", ".settings-note", "settings note"],
];

// measureInPage runs in the browser. It composites ancestor backgrounds so a
// translucent surface is measured against what is actually behind it, which is
// where the rgba() bug lived, and it reports a missing selector as missing
// rather than skipping it.
function measureInPage(pairs) {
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
  return pairs.map(([selector, label]) => {
    const element = document.querySelector(selector);
    if (!element) return { label, ratio: null, missing: true };
    const style = getComputedStyle(element);
    const colour = parse(style.color);
    if (!colour) return { label, ratio: null, missing: true };
    const back = background(element);
    const front = colour.alpha < 1 ? composite(colour, back) : colour.rgb;
    const one = luminance(front);
    const two = luminance(back);
    const ratio = (Math.max(one, two) + 0.05) / (Math.min(one, two) + 0.05);
    return {
      label,
      ratio: Number(ratio.toFixed(2)),
      foreground: style.color,
      background: `rgb(${back.join(",")})`,
    };
  });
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

  browser = await chromium.launch();
  for (const theme of ["light", "dark"]) {
    const page = await browser.newPage({ viewport: { width: 1440, height: 900 } });
    await page.addInitScript(
      ([ownerToken, chosen]) => {
        localStorage.setItem("groupbot.owner-token", ownerToken);
        localStorage.setItem("groupbot.theme", chosen);
      },
      [token, theme],
    );
    await page.goto(base + "/");
    await page.waitForTimeout(1500);
    const measured = await page.evaluate(measureInPage, targets);
    for (const item of measured) {
      if (item.missing) {
        failures.push(`${theme}: ${item.label} not found in the DOM`);
        continue;
      }
      if (item.ratio < MIN_RATIO) {
        failures.push(
          `${theme}: ${item.label} is ${item.ratio}:1 (needs ${MIN_RATIO}:1) — ${item.foreground} on ${item.background}`,
        );
      }
    }
    console.log(`${theme}: ${measured.map((item) => `${item.label}=${item.ratio ?? "n/a"}`).join(", ")}`);

    // Inherited-colour surfaces are checked per view, because each page mounts
    // its own empty state.
    for (const [path, selector, label] of inheritedTargets) {
      await page.goto(base + path);
      await page.waitForTimeout(1200);
      const inherited = await page.evaluate(measureInPage, [[selector, label]]);
      for (const item of inherited) {
        if (item.missing) {
          failures.push(`${theme} ${path}: ${item.label} not found in the DOM`);
          continue;
        }
        if (item.ratio < MIN_RATIO) {
          failures.push(
            `${theme} ${path}: ${item.label} is ${item.ratio}:1 (needs ${MIN_RATIO}:1) — ${item.foreground} on ${item.background}`,
          );
        }
      }
      console.log(`  ${path}: ${inherited.map((item) => `${item.label}=${item.ratio ?? "n/a"}`).join(", ")}`);
    }
    await page.close();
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
  console.error("\ncontrast failures:");
  for (const failure of failures) console.error(`  ${failure}`);
  process.exit(1);
}
console.log(`\nall measured surfaces meet ${MIN_RATIO}:1 in both themes`);
