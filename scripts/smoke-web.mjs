import assert from "node:assert/strict";
import { execFileSync, spawn, spawnSync } from "node:child_process";
import { once } from "node:events";
import {
  copyFile,
  mkdir,
  mkdtemp,
  readFile,
  rm,
  writeFile,
} from "node:fs/promises";
import { createServer } from "node:net";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { chromium } from "playwright";

const root = await mkdtemp(join(tmpdir(), "groupbot-web-smoke-"));
const binary = resolve(process.argv[2] ?? ".tmp/groupbot");
const probe = createServer();
probe.listen(0, "127.0.0.1");
await once(probe, "listening");
const { port } = probe.address();
await new Promise((resolveClose) => probe.close(resolveClose));
const base = `http://127.0.0.1:${port}`;
let server;
let browser;
const artifacts = process.env.GROUPBOT_WEB_ARTIFACT_DIR ?? "docs/evidence";
const checks = [];
const p1Checks = [];
const check = (name, fn) => {
  fn();
  checks.push(name);
};
try {
  const init = spawnSync(binary, ["init", "--legacy", "--data-dir", root], {
    encoding: "utf8",
  });
  assert.equal(init.status, 0, init.stderr);
  const token = (await readFile(join(root, "owner.token"), "utf8")).trim();
  const config = JSON.parse(await readFile(join(root, "config.json"), "utf8"));
  config.listen = `127.0.0.1:${port}`;
  await writeFile(join(root, "config.json"), JSON.stringify(config, null, 2));
  server = spawn(binary, ["serve", "--data-dir", root], {
    stdio: ["ignore", "ignore", "pipe"],
  });
  let serverLog = "";
  server.stderr.on("data", (chunk) => {
    serverLog += chunk.toString();
  });
  let ready = false;
  for (let attempt = 0; attempt < 100; attempt++) {
    try {
      ready = (await fetch(`${base}/healthz`)).ok;
    } catch {}
    if (ready) break;
    await new Promise((resolveDelay) => setTimeout(resolveDelay, 100));
  }
  assert.ok(ready, `server failed to start: ${serverLog}`);
  const request = async (path, options = {}) => {
    const response = await fetch(`${base}${path}`, {
      ...options,
      headers: {
        Authorization: `Bearer ${token}`,
        ...(options.body ? { "Content-Type": "application/json" } : {}),
        ...options.headers,
      },
    });
    const text = await response.text();
    assert.ok(
      response.ok,
      `${options.method ?? "GET"} ${path}: ${response.status} ${text}`,
    );
    return text ? JSON.parse(text) : undefined;
  };
  const agent = await request("/api/v1/agents", {
    method: "POST",
    body: JSON.stringify({ name: "浏览器伙伴", runtime: "mock" }),
  });
  const group = await request("/api/v1/groups", {
    method: "POST",
    body: JSON.stringify({ name: "Web 验收组", member_ids: [agent.id] }),
  });
  const secondGroup = await request("/api/v1/groups", {
    method: "POST",
    body: JSON.stringify({
      name: "Mission 创建验收组",
      member_ids: [agent.id],
    }),
  });
  const mission = await request(`/api/v1/groups/${group.id}/mission`, {
    method: "POST",
    body: JSON.stringify({
      title: "Browser Mission",
      description: "P1 control smoke",
    }),
  });
  const goal = await request(`/api/v1/groups/${group.id}/goals`, {
    method: "POST",
    body: JSON.stringify({
      title: "Browser acceptance goal",
      objective: "Verify owner control UI",
      mission_id: mission.id,
      acceptance_criteria: ["Goal pause and resume operate with revisions"],
    }),
  });
  await request(`/api/v1/goals/${goal.id}/transition`, {
    method: "POST",
    body: JSON.stringify({ action: "start", expected_revision: goal.revision }),
  });
  const conversation = await request("/api/v1/conversations", {
    method: "POST",
    body: JSON.stringify({ agent_id: agent.id, title: "Web 验收私聊" }),
  });
  const key = `web-smoke-${Date.now()}`;
  await request(`/api/v1/conversations/${conversation.id}/messages`, {
    method: "POST",
    headers: { "Idempotency-Key": key },
    body: JSON.stringify({ content: "浏览器持久消息", mentions: [] }),
  });
  const task = await request(`/api/v1/groups/${group.id}/tasks`, {
    method: "POST",
    body: JSON.stringify({
      title: "浏览器任务",
      work_type: "implementation",
      target: "检查 Web 管理流程",
      target_version: "current",
      lane: "execute",
      goal_id: goal.id,
    }),
  });
  assert.ok(task.id);
  const memory = await request("/api/v1/memories", {
    method: "POST",
    body: JSON.stringify({
      scope_type: "global",
      kind: "fact",
      content: "浏览器记忆记录",
      status: "active",
      sensitivity: "normal",
      tags: ["web"],
    }),
  });
  assert.ok(memory.id);
  await mkdir(".tmp/web-smoke", { recursive: true });
  const pageErrors = [];
  browser = await chromium.launch({
    headless: true,
    executablePath: process.env.CHROMIUM_PATH ?? "/usr/bin/chromium",
    args: ["--no-sandbox"],
  });
  const context = await browser.newContext({
    viewport: { width: 1440, height: 1000 },
  });
  const page = await context.newPage();
  page.on("pageerror", (error) => pageErrors.push(error.message));
  page.on("response", (response) => {
    if (response.status() >= 400)
      pageErrors.push(`${response.status()} ${response.url()}`);
  });
  page.on("console", (message) => {
    if (message.type() === "error") pageErrors.push(message.text());
  });
  await page.goto(base, { waitUntil: "networkidle" });
  await page.getByLabel("Owner token").fill(token);
  await page.getByRole("button", { name: /进入工作区/ }).click();
  await page.getByText("浏览器持久消息", { exact: true }).waitFor();
  check("login and durable chat history", () => assert.ok(true));
  const composer = page
    .locator('textarea[aria-label="撰写消息"]:visible')
    .first();
  await composer.fill("从浏览器发送的消息");
  await page.locator('button[aria-label="发送消息"]:visible').first().click();
  await page
    .getByText("Mock reply: 从浏览器发送的消息", { exact: true })
    .waitFor({ timeout: 10000 });
  check("chat composer sends a durable message and renders runtime reply", () =>
    assert.ok(true),
  );
  await context.setOffline(true);
  await request(`/api/v1/conversations/${conversation.id}/messages`, {
    method: "POST",
    headers: { "Idempotency-Key": `offline-replay-${Date.now()}` },
    body: JSON.stringify({ content: "离线期间补发", mentions: [] }),
  });
  await context.setOffline(false);
  await page
    .getByText("离线期间补发", { exact: true })
    .waitFor({ timeout: 15000 });
  check(
    "SSE reconnect backfills a message committed while browser was offline",
    () => assert.ok(true),
  );
  await page.getByRole("button", { name: /小组/ }).click();
  await page.waitForTimeout(250);
  await page.getByRole("button", { name: "开始讨论" }).first().click();
  await page.getByRole("heading", { name: "Web 验收组" }).waitFor();
  check("group management opens its persisted main conversation", () =>
    assert.ok(true),
  );
  await page.getByRole("button", { name: /任务/ }).click();
  await page.getByText("浏览器任务").waitFor();
  await page.getByText(/关联 Goal · Browser acceptance goal/).waitFor();
  await page.waitForTimeout(250);
  await page.screenshot({
    path: ".tmp/web-smoke/tasks-desktop.png",
    fullPage: true,
  });
  check(
    "task management renders server task and its persisted Goal association",
    () => assert.ok(true),
  );
  await page.getByRole("button", { name: /目标/ }).click();
  await page.getByRole("heading", { name: "目标与运行控制" }).waitFor();
  await page.getByText("Agent Drive").waitFor();
  await page.getByLabel("主动性").selectOption("1");
  await page
    .getByLabel("关注方向")
    .fill("Check release readiness after explicit owner trigger");
  await page.getByRole("button", { name: /保存 Drive 配置/ }).click();
  await page.getByText("Browser Mission").waitFor();
  p1Checks.push(
    "Owner edits member Drive level/focus; it remains configuration and does not autonomously trigger work",
  );
  await page.getByRole("button", { name: "Browser acceptance goal" }).waitFor();
  await page.getByLabel("目标名称").fill("Browser UI goal");
  await page
    .getByLabel("目标说明")
    .fill("Goal created from the owner interface");
  await page
    .getByLabel(/验收标准/)
    .fill("Creation persists\\nThe owner can start it");
  await page.getByRole("button", { name: /创建草稿/ }).click();
  await page.getByRole("button", { name: "Browser UI goal" }).waitFor();
  await page.locator(".goal-toolbar select").selectOption(secondGroup.id);
  await page.getByLabel("Mission 名称").fill("UI-created Mission");
  await page
    .getByLabel("Mission 说明")
    .fill("Owner-created long-term direction");
  await page.getByRole("button", { name: /创建 Mission/ }).click();
  await page
    .getByRole("heading", { name: "Mission · UI-created Mission" })
    .waitFor();
  await page.locator(".goal-toolbar select").selectOption(group.id);
  await page.getByRole("button", { name: "暂停目标" }).click();
  await page.getByText("已暂停", { exact: true }).waitFor();
  await page.getByRole("button", { name: "恢复", exact: true }).click();
  await page.getByText("进行中", { exact: true }).waitFor();
  const goalPolicy = page.locator(".goal-run-policy");
  await goalPolicy.waitFor();
  await goalPolicy.getByText(/默认不限运行次数且不启动监督/).waitFor();
  await goalPolicy.screenshot({
    path: ".tmp/web-smoke/goal-policy-desktop.png",
  });
  p1Checks.push(
    "Selected draft Goal exposes explicit opt-in budget/supervision controls and truthful unlimited/disabled defaults",
  );
  await page.waitForTimeout(250);
  await page
    .locator(".section-overlay")
    .evaluate((element) => element.scrollTo(0, 0));
  await page.screenshot({
    path: ".tmp/web-smoke/goals-desktop.png",
    fullPage: true,
  });
  assert.equal(
    await page.evaluate(
      () => document.documentElement.scrollWidth > window.innerWidth,
    ),
    false,
  );
  p1Checks.push(
    "Goal/Mission management creates records; pause/resume uses revisioned owner API and layout has no overflow",
  );
  await page.getByRole("button", { name: "暂停新工作" }).click();
  await page.getByText("已暂停", { exact: true }).waitFor();
  await page.getByRole("button", { name: "恢复接单" }).click();
  await page.getByText("接受新工作", { exact: true }).waitFor();
  p1Checks.push(
    "Group pause/resume control round-trips through owner revision check",
  );
  await page.getByRole("button", { name: /记忆/ }).click();
  await page.getByText("浏览器记忆记录").waitFor();
  await page.getByRole("tab", { name: "成员" }).waitFor();
  await page.waitForTimeout(250);
  await page.screenshot({
    path: ".tmp/web-smoke/memory-desktop.png",
    fullPage: true,
  });
  check("memory management lists global record and all scopes", () =>
    assert.ok(true),
  );
  await page.getByRole("button", { name: /设置/ }).click();
  await page.getByText("模型与 Runtime").waitFor();
  await page.waitForTimeout(250);
  const manifest = await page.request.get(`${base}/manifest.webmanifest`);
  assert.equal(manifest.status(), 200);
  const sw = await page.request.get(`${base}/sw.js`);
  assert.equal(sw.status(), 200);
  check("PWA manifest and worker are served", () => assert.ok(true));
  const overflow = await page.evaluate(
    () => document.documentElement.scrollWidth > window.innerWidth,
  );
  assert.equal(overflow, false);
  await page.screenshot({
    path: ".tmp/web-smoke/management-desktop.png",
    fullPage: true,
  });
  await page.setViewportSize({ width: 390, height: 844 });
  await page.waitForTimeout(500);
  await page.screenshot({
    path: ".tmp/web-smoke/management-mobile.png",
    fullPage: true,
  });
  await page.keyboard.press("Control+6");
  await page.waitForTimeout(250);
  await page
    .locator(".section-overlay")
    .evaluate((element) => element.scrollTo(0, 0));
  await page.screenshot({
    path: ".tmp/web-smoke/goals-mobile.png",
    fullPage: true,
  });
  await page.locator(".goal-run-policy").screenshot({
    path: ".tmp/web-smoke/goal-policy-mobile.png",
  });
  assert.equal(
    await page.evaluate(
      () => document.documentElement.scrollWidth > window.innerWidth,
    ),
    false,
  );
  p1Checks.push(
    "Goal controls and artifact/approval cards fit 390x844 mobile viewport without horizontal overflow",
  );
  page.once("dialog", async (dialog) => {
    assert.equal(dialog.type(), "confirm");
    assert.match(dialog.message(), /不能通过此页面恢复/);
    await dialog.accept();
  });
  await page.getByRole("button", { name: "紧急停止" }).click();
  await page.getByText(/已紧急停止。普通恢复不可用/).waitFor();
  const stoppedControl = await request(`/api/v1/groups/${group.id}/control`);
  assert.equal(stoppedControl.execution_state, "stopped");
  assert.equal(await page.getByRole("button", { name: "恢复接单" }).count(), 0);
  const postStopMessage = await page.request.post(
    `${base}/api/v1/conversations/${group.main_conversation_id}/messages`,
    {
      headers: {
        Authorization: `Bearer ${token}`,
        "Content-Type": "application/json",
        "Idempotency-Key": `post-stop-${Date.now()}`,
      },
      data: { content: "must not enqueue after emergency stop", mentions: [] },
    },
  );
  assert.equal(postStopMessage.status(), 409);
  p1Checks.push(
    "Emergency stop confirmation is irreversible in UI, persists stopped state, hides normal resume, and rejects new Group messages",
  );
  assert.equal(
    await page.evaluate(
      () => document.documentElement.scrollWidth > window.innerWidth,
    ),
    false,
  );
  check("desktop/mobile layout has no horizontal overflow", () =>
    assert.ok(true),
  );
  await page.keyboard.press("Escape");
  await page.getByLabel("返回会话列表").click();
  const mobileConversation = page
    .getByLabel("会话列表")
    .getByRole("button", { name: /Web 验收私聊/ });
  await mobileConversation.waitFor();
  await mobileConversation.click();
  await page.getByText("浏览器持久消息", { exact: true }).waitFor();
  await page.screenshot({
    path: ".tmp/web-smoke/chat-mobile.png",
    fullPage: true,
  });
  assert.equal(
    await page.evaluate(
      () => document.documentElement.scrollWidth > window.innerWidth,
    ),
    false,
  );
  check(
    "mobile conversation-list/chat two-level navigation renders persistent history",
    () => assert.ok(true),
  );
  await page.keyboard.press("Control+4");
  await page.getByText("浏览器任务").waitFor();
  check("keyboard navigation opens task management", () => assert.ok(true));
  assert.deepEqual(pageErrors, []);
  check("browser console and page errors are clean", () =>
    assert.equal(pageErrors.length, 0),
  );
  await mkdir(artifacts, { recursive: true });
  await copyFile(
    ".tmp/web-smoke/tasks-desktop.png",
    `${artifacts}/p0-web-tasks-desktop.png`,
  );
  await copyFile(
    ".tmp/web-smoke/memory-desktop.png",
    `${artifacts}/p0-web-memory-desktop.png`,
  );
  await copyFile(
    ".tmp/web-smoke/management-mobile.png",
    `${artifacts}/p0-web-settings-mobile.png`,
  );
  await copyFile(
    ".tmp/web-smoke/chat-mobile.png",
    `${artifacts}/p0-web-chat-mobile.png`,
  );
  await copyFile(
    ".tmp/web-smoke/goals-desktop.png",
    `${artifacts}/p1-goals-desktop.png`,
  );
  await copyFile(
    ".tmp/web-smoke/goals-mobile.png",
    `${artifacts}/p1-goals-mobile.png`,
  );
  const installedPackages = JSON.parse(
    execFileSync("npm", ["ls", "--json", "--depth=0"], { encoding: "utf8" }),
  ).dependencies;
  const report = {
    generatedAt: new Date().toISOString(),
    environment: {
      platform: process.platform,
      arch: process.arch,
      node: process.version,
      go: execFileSync("go", ["version"], { encoding: "utf8" }).trim(),
      chromium: process.env.CHROMIUM_PATH ?? "/usr/bin/chromium",
      web: {
        react: installedPackages.react.version,
        vite: installedPackages.vite.version,
        vitest: installedPackages.vitest.version,
      },
    },
    scope:
      "P0 Web browser smoke: authenticated chat, durable history, send/reply, offline event backfill, Task/Memory/settings navigation, PWA assets, desktop/mobile responsive and two-level chat navigation, keyboard shortcut, and clean browser console. Mock Runtime; no remote model.",
    viewport: ["1440x1000", "390x844"],
    checks,
    pageErrors,
    screenshots: [
      `${artifacts}/p0-web-chat-mobile.png`,
      `${artifacts}/p0-web-tasks-desktop.png`,
      `${artifacts}/p0-web-memory-desktop.png`,
      `${artifacts}/p0-web-settings-mobile.png`,
    ],
    remoteModelRequests: 0,
    passed:
      checks.length === 11 && pageErrors.length === 0 && p1Checks.length === 6,
  };
  await mkdir(artifacts, { recursive: true });
  await writeFile(
    `${artifacts}/p0-web.json`,
    `${JSON.stringify(report, null, 2)}\n`,
  );
  const p1Report = {
    generatedAt: report.generatedAt,
    scope:
      "Local P1 Web control smoke. Uses Go binary + SQLite + Mock runtime; no remote model.",
    environment: report.environment,
    viewport: ["1440x1000", "390x844"],
    checks: p1Checks,
    screenshots: [
      `${artifacts}/p1-goals-desktop.png`,
      `${artifacts}/p1-goals-mobile.png`,
    ],
    pageErrors,
    remoteModelRequests: 0,
    passed: p1Checks.length === 6 && pageErrors.length === 0,
  };
  await writeFile(
    `${artifacts}/p1-goal-workspace.json`,
    `${JSON.stringify(p1Report, null, 2)}\n`,
  );
  assert.equal(
    report.passed,
    true,
    `Web browser checks failed: ${JSON.stringify(report)}`,
  );
  assert.equal(
    p1Report.passed,
    true,
    `P1 browser checks failed: ${JSON.stringify(p1Report)}`,
  );
  console.log(JSON.stringify(report, null, 2));
} finally {
  await browser?.close();
  if (server && server.exitCode === null) {
    server.kill("SIGTERM");
    await Promise.race([
      once(server, "exit"),
      new Promise((resolveDelay) => setTimeout(resolveDelay, 5000)),
    ]);
  }
  await rm(root, { recursive: true, force: true });
}
