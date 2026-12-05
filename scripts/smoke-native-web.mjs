// Invoked by TestNativeProductWebBrowser against a generated Profile/local Provider.
// No personal credentials or remote model are used. Fixture controls are test-only.
import assert from "node:assert/strict";
import { mkdir, writeFile } from "node:fs/promises";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { chromium } from "playwright";

const root = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const artifacts = resolve(root, ".tmp/v3-p0-chat/web");
await mkdir(artifacts, { recursive: true });
const base = process.env.GROUPBOT_WEB_BASE;
const token = process.env.GROUPBOT_WEB_FIXTURE_TOKEN;
assert.ok(base && token, "Run via the Go native product browser fixture");
const checks = [];
const request = async (path, body, method = body ? "POST" : "GET") => {
  const response = await fetch(
    `${path.startsWith("/__fixture/") ? process.env.GROUPBOT_WEB_FIXTURE_CONTROL : base}${path}`,
    {
      method,
      headers: {
        Authorization: `Bearer ${token}`,
        ...(body ? { "Content-Type": "application/json" } : {}),
      },
      body: body ? JSON.stringify(body) : undefined,
    },
  );
  assert.ok(response.ok, `${method} ${path}: ${response.status}`);
  return response.status === 204 ? undefined : response.json();
};
const browser = await chromium.launch({
  headless: true,
  executablePath:
    process.env.CHROMIUM_PATH ??
    (process.platform === "linux" ? "/usr/bin/chromium" : undefined),
  args: ["--no-sandbox"],
});
const errors = [];
try {
  const context = await browser.newContext({
    viewport: { width: 1440, height: 1000 },
    reducedMotion: "reduce",
  });
  const page = await context.newPage();
  page.on("pageerror", (error) => errors.push(error.message));
  const shot = async (name) => {
    await page.screenshot({
      path: resolve(artifacts, `${name}.png`),
      fullPage: false,
    });
    const geometry = await page.evaluate(() => ({
      width: window.innerWidth,
      document: document.documentElement.scrollWidth,
    }));
    assert.ok(
      geometry.document <= geometry.width + 1,
      `${name}: horizontal document overflow`,
    );
  };
  const section = async (key) => {
    await page.evaluate(() => document.activeElement?.blur());
    await page.keyboard.press(`Control+${key}`);
  };
  await page.goto(base);
  await page.getByLabel("Owner token").fill(token);
  await page.getByRole("button", { name: /进入工作区/ }).click();
  await section("7");
  await page
    .getByRole("heading", { name: "原生 Profile", exact: true })
    .waitFor();
  await page.getByText(/尚无 Profile/).waitFor();
  await shot("desktop-profile-empty");
  await page.getByRole("button", { name: "登记 Profile", exact: true }).click();
  await page.getByLabel("Profile 名称").fill("浏览器原生 Profile");
  await page
    .getByLabel("Pi CLI 绝对路径")
    .fill(process.env.GROUPBOT_WEB_FIXTURE_BINARY);
  await page
    .getByLabel("工作目录绝对路径")
    .fill(process.env.GROUPBOT_WEB_FIXTURE_CWD);
  await page
    .getByLabel("原生配置目录（可选）")
    .fill(process.env.GROUPBOT_WEB_FIXTURE_AGENT_DIR);
  await page.getByLabel("每次运行时限（秒）").fill("30");
  await page.getByLabel(/我信任该 Profile/).check();
  await shot("desktop-profile-form");
  await page.getByLabel("Pi CLI 绝对路径").fill("/usr/bin/false");
  await page.getByRole("button", { name: "保存 Profile", exact: true }).click();
  const cliError = page
    .getByRole("alert")
    .filter({ hasText: "Pi CLI 在此工作目录下未能启动" });
  await cliError.waitFor();
  assert.equal(
    await page.getByLabel("Pi CLI 绝对路径").inputValue(),
    "/usr/bin/false",
  );
  assert.equal((await request("/api/v1/profiles")).items.length, 0);
  await shot("desktop-profile-cli-error");
  await page.setViewportSize({ width: 390, height: 844 });
  await cliError.scrollIntoViewIfNeeded();
  await shot("mobile-profile-cli-error");
  await page.setViewportSize({ width: 1440, height: 1000 });
  await page
    .getByLabel("Pi CLI 绝对路径")
    .fill(process.env.GROUPBOT_WEB_FIXTURE_BINARY);
  await page.getByRole("button", { name: "保存 Profile", exact: true }).click();
  await page.getByText("浏览器原生 Profile", { exact: true }).waitFor();
  checks.push(
    "Profile registration rejects a failed CLI launch, preserves inputs and saves after correction",
  );

  await section("2");
  const create = page
    .locator(".section-overlay")
    .getByRole("button", { name: "创建 Agent", exact: true })
    .first();
  await create.click();
  let dialog = page.getByRole("dialog");
  await page.getByLabel("Agent 名称").fill("原生浏览器伙伴");
  assert.equal(await dialog.getByLabel("工具载体").inputValue(), "pi-native");
  await dialog.getByLabel(/我信任此配置/).waitFor();
  assert.equal(await dialog.getByLabel("已有 Profile").inputValue(), "system");
  assert.equal(
    await dialog
      .getByRole("button", { name: "创建", exact: true })
      .isDisabled(),
    true,
  );
  const custom = (await request("/api/v1/profiles")).items[0];
  await dialog.getByLabel("已有 Profile").selectOption(custom.id);
  assert.equal(await dialog.getByLabel("已有 Profile").inputValue(), custom.id);
  const submit = dialog.getByRole("button", { name: "创建", exact: true });
  await submit.focus();
  await page.keyboard.press("Tab");
  assert.equal(
    await dialog
      .getByRole("button", { name: "关闭弹窗" })
      .evaluate((el) => el === document.activeElement),
    true,
  );
  await page.keyboard.press("Shift+Tab");
  assert.equal(
    await submit.evaluate((el) => el === document.activeElement),
    true,
  );
  await page.keyboard.press("Escape");
  await dialog.waitFor({ state: "hidden" });
  await page.waitForFunction(() =>
    document.activeElement?.textContent?.includes("创建 Agent"),
  );
  checks.push(
    "native Agent modal Tab/Shift+Tab trap, Escape and trigger focus return",
  );
  await create.click();
  await page.getByLabel("Agent 名称").fill("原生浏览器伙伴");
  await page.getByLabel(/我信任此配置/).check();
  await shot("desktop-system-pi");
  await page
    .getByRole("dialog")
    .getByRole("button", { name: "创建", exact: true })
    .click();
  await page.getByLabel("会话标题").fill("原生浏览器私聊");
  await page
    .getByRole("dialog")
    .getByRole("button", { name: "创建", exact: true })
    .click();
  await page.getByText("Pi 原生 · 尚未启动", { exact: true }).waitFor();
  const conversations = (await request("/api/v1/conversations")).items;
  const conversation = conversations.find((c) => c.title === "原生浏览器私聊");
  assert.ok(conversation);
  const binding = await request(
    `/api/v1/agents/${conversation.agent_id}/native-profile`,
  );
  const saved = (await request("/api/v1/profiles")).items.find(
    (p) => p.id === binding.profile_id,
  );
  assert.equal(saved.binary_path, process.env.GROUPBOT_WEB_FIXTURE_BINARY);
  assert.equal(saved.agent_dir, "");
  assert.notEqual(saved.id, custom.id);
  checks.push(
    "discovered CLI and inherited Pi settings selected by default, with custom Profile choice and explicit trust",
  );
  const path = `/api/v1/conversations/${conversation.id}`;
  const composer = page.getByLabel("撰写消息");
  const send = async (text) => {
    await composer.fill(text);
    await composer.press("Enter");
  };
  await send("browser first marker");
  await page
    .locator(".streaming-copy")
    .filter({ hasText: "fixture reply" })
    .waitFor();
  await shot("desktop-native-stream");
  await page.reload();
  await page
    .locator(".streaming-copy")
    .filter({ hasText: "fixture reply" })
    .waitFor();
  await page.getByRole("button", { name: "停止当前运行" }).waitFor();
  await page
    .getByText("Pi 原生 · 可继续对话", { exact: true })
    .waitFor({ timeout: 15000 });
  assert.equal((await page.locator(".message-body").count()) > 0, true);
  const firstRef = (await request(`${path}/native-sessions`)).items[0];
  assert.ok(firstRef.native_id);
  checks.push(
    "real Pi CLI streaming, reload snapshot preview, running stop control, settled reply",
  );

  await page.goto("about:blank");
  await request("/__fixture/restart", {});
  await page.goto(base);
  await page.getByText("Pi 原生 · 可继续对话", { exact: true }).waitFor();
  await send("browser second marker");
  await page
    .getByText("Pi 原生 · 可继续对话", { exact: true })
    .waitFor({ timeout: 15000 });
  // Wait on durable business messages, not a stale ready label from before claim.
  await page.waitForFunction(
    async ({ path, token }) => {
      const r = await fetch(path + "/messages", {
        headers: { Authorization: `Bearer ${token}` },
      });
      return (
        (await r.json()).items.filter((m) => m.role === "assistant").length ===
        2
      );
    },
    { path, token },
  );
  const resumed = (await request(`${path}/native-sessions`)).items[0];
  assert.equal(resumed.native_id, firstRef.native_id);
  assert.equal(resumed.reference, firstRef.reference);
  checks.push(
    "service restart and browser reload continue same native ID/file without platform history replay",
  );

  await request("/__fixture/hold", {});
  await send("browser reconnect marker");
  await page.getByText("Pi 原生 · 执行或资源核对中", { exact: true }).waitFor();
  await request("/__fixture/wait-held", {});
  await context.setOffline(true);
  await page.getByText("离线模式", { exact: false }).waitFor();
  assert.equal(await composer.isDisabled(), true);
  await request("/__fixture/release", {});
  // Wait for persisted completion, not a sleep or a pre-claim ready label.
  const completionDeadline = Date.now() + 15000;
  while (
    (await request(`${path}/messages`)).items.filter(
      (m) => m.role === "assistant",
    ).length !== 3
  ) {
    assert.ok(
      Date.now() < completionDeadline,
      "offline execution did not publish its third reply",
    );
    await new Promise((resolve) => setTimeout(resolve, 100));
  }
  await context.setOffline(false);
  await page
    .getByText("Pi 原生 · 可继续对话", { exact: true })
    .waitFor({ timeout: 15000 });
  const messages = (await request(`${path}/messages`)).items;
  assert.equal(
    messages.filter((m) => m.content === "browser reconnect marker").length,
    1,
  );
  assert.equal(messages.filter((m) => m.role === "assistant").length, 3);
  await page.waitForFunction(
    () =>
      [...document.querySelectorAll(".message-agent .message-content")].filter(
        (el) => el.textContent.trim() === "fixture reply",
      ).length === 3,
  );
  checks.push(
    "offline disables send; server execution continues; reconnect replays display without duplicate user input",
  );

  await page.setViewportSize({ width: 390, height: 844 });
  await page.locator(".error-banner").waitFor({ state: "hidden" });
  await shot("mobile-native-chat");
  await page.getByText("Profile 与能力边界", { exact: true }).click();
  await shot("mobile-native-details");
  await page
    .locator(".native-session-status dd")
    .last()
    .scrollIntoViewIfNeeded();
  await shot("mobile-native-reference");
  await page.getByText("Profile 与能力边界", { exact: true }).click();
  await request("/__fixture/hold", {});
  await send("browser stop marker");
  await request("/__fixture/wait-held", {});
  await page.getByRole("button", { name: "停止当前运行" }).waitFor();
  await page.getByRole("button", { name: "停止当前运行" }).click();
  await page
    .getByText(/已取消/)
    .first()
    .waitFor();
  await page.waitForFunction(
    async ({ path, token }) => {
      const r = await fetch(path + "/native-sessions", {
        headers: { Authorization: `Bearer ${token}` },
      });
      return !["busy", "quarantined"].includes((await r.json()).items[0].state);
    },
    { path, token },
  );
  const stoppedMessages = (await request(`${path}/messages`)).items;
  assert.equal(stoppedMessages.filter((m) => m.role === "assistant").length, 3);
  await page.getByRole("button", { name: "刷新原生状态", exact: true }).click();
  await page.waitForFunction(() => {
    const text = document.querySelector(
      ".native-session-heading strong",
    )?.textContent;
    return text?.includes("可继续对话") || text?.includes("会话不可继续");
  });
  await page.locator(".message-scroll").evaluate((el) => {
    el.scrollTop = el.scrollHeight;
  });
  await shot("mobile-native-stopped");
  checks.push(
    "mobile stop persists cancellation, settles resource status, and publishes no cancelled assistant output",
  );

  const stopped = (await request(`${path}/native-sessions`)).items[0];
  assert.equal(
    stopped.state,
    "ready",
    `stopped Session: ${stopped.error_code}`,
  );
  await send("browser after confirmed stop");
  await page.waitForFunction(
    () =>
      [...document.querySelectorAll(".message-agent .message-content")].filter(
        (el) => el.textContent.trim() === "fixture reply",
      ).length === 4,
  );
  const afterStop = (await request(`${path}/native-sessions`)).items[0];
  assert.equal(afterStop.state, "ready");
  assert.equal(afterStop.native_id, firstRef.native_id);
  assert.equal(afterStop.reference, firstRef.reference);
  checks.push("confirmed stop followed by a new reply on the original Session");

  // A separate conversation exercises missing-reference refusal.
  const another = await request("/api/v1/conversations", {
    agent_id: conversation.agent_id,
    title: "引用故障验收",
  });
  await page.setViewportSize({ width: 1440, height: 1000 });
  await page.reload();
  await page
    .getByRole("button", { name: /引用故障验收/ })
    .first()
    .click();
  await page.getByText("Pi 原生 · 尚未启动", { exact: true }).waitFor();
  await send("seed missing reference check");
  await page
    .getByText("Pi 原生 · 可继续对话", { exact: true })
    .waitFor({ timeout: 15000 });
  const [seeded] = (
    await request(`/api/v1/conversations/${another.id}/native-sessions`)
  ).items;
  await request("/__fixture/remove-reference", { reference: seeded.reference });
  await send("must not reconstruct native history");
  await page
    .getByText("Pi 原生 · 会话不可继续", { exact: true })
    .waitFor({ timeout: 15000 });
  assert.equal(await composer.isDisabled(), true);
  await page.getByText(/系统不会重建历史或盲目重发/).waitFor();
  await shot("desktop-native-degraded");
  await page.reload();
  await page.getByText("Pi 原生 · 会话不可继续", { exact: true }).waitFor();
  assert.equal(await composer.isDisabled(), true);
  checks.push(
    "missing native file shows degraded/error, blocks sending, persists after reload without replacement",
  );

  const existingProfile = (await request("/api/v1/profiles")).items[0];
  const replacement = await request("/api/v1/profiles", {
    name: "显式新 Profile",
    binary_path: existingProfile.binary_path,
    cwd: existingProfile.cwd,
    agent_dir: existingProfile.agent_dir,
    trust_mode: "personal_trusted_local",
    trust_acknowledged: true,
    max_run_seconds: 30,
  });
  await page.reload();
  await section("2");
  await page.getByText("执行 Profile", { exact: true }).click();
  await page.getByLabel("更换为").selectOption(replacement.id);
  assert.equal(
    await page
      .getByRole("button", { name: "更换 Profile", exact: true })
      .isDisabled(),
    true,
  );
  await page.getByLabel(/我确认启用新上下文/).check();
  await page.getByRole("button", { name: "更换 Profile", exact: true }).click();
  await page.getByText(/绑定代次 2/).waitFor();
  await page.getByRole("button", { name: "返回会话", exact: true }).click();
  await page.getByText("Pi 原生 · 新上下文待启动", { exact: true }).waitFor();
  assert.equal(await composer.isDisabled(), false);
  await send("explicit new context marker");
  await page
    .getByText("Pi 原生 · 可继续对话", { exact: true })
    .waitFor({ timeout: 15000 });
  const generations = (
    await request(`/api/v1/conversations/${another.id}/native-sessions`)
  ).items;
  assert.equal(generations.length, 2);
  assert.equal(generations[0].state, "retired");
  assert.equal(generations[1].generation, 2);
  assert.notEqual(generations[1].native_id, generations[0].native_id);
  checks.push(
    "explicit Profile change requires new-context confirmation, retires old ref and enables first new input without replay",
  );

  let releaseState;
  await page.route("**/native-sessions", async (route) => {
    await new Promise((resolve) => {
      releaseState = resolve;
    });
    await route.continue();
  });
  await page.reload({ waitUntil: "domcontentloaded" });
  await page.getByText("Pi 原生 · 正在读取状态…", { exact: true }).waitFor();
  assert.equal(await composer.isDisabled(), true);
  await shot("desktop-native-loading");
  releaseState();
  await page.getByText("Pi 原生 · 可继续对话", { exact: true }).waitFor();
  await page.unroute("**/native-sessions");
  await page.route("**/native-sessions", (route) =>
    route.fulfill({
      status: 503,
      contentType: "application/json",
      body: JSON.stringify({
        error: { code: "unavailable", message: "状态服务暂不可用" },
      }),
    }),
  );
  await page.getByRole("button", { name: "刷新原生状态", exact: true }).click();
  await page.getByText(/无法确认状态时暂停发送/).waitFor();
  assert.equal(await composer.isDisabled(), true);
  await shot("desktop-native-state-error");
  await page.unroute("**/native-sessions");
  await page.getByRole("button", { name: "刷新原生状态", exact: true }).click();
  await page.getByText(/无法确认状态时暂停发送/).waitFor({ state: "hidden" });
  assert.equal(await composer.isDisabled(), false);
  checks.push(
    "browser fault injection: loading and failed native state disable send; explicit refresh recovers without model work",
  );

  await page.setViewportSize({ width: 390, height: 844 });
  await section("7");
  await page.getByRole("button", { name: "登记 Profile", exact: true }).click();
  await shot("mobile-profile-form");
  await page
    .getByRole("button", { name: "保存 Profile", exact: true })
    .scrollIntoViewIfNeeded();
  await shot("mobile-profile-actions");
  assert.deepEqual(errors, []);
  const result = {
    scope:
      "actual Go API + Pi CLI + synthetic local Provider browser engineering",
    checks,
    screenshots: ".tmp/v3-p0-chat/web/*.png",
    browser: await browser.version(),
    pageErrors: errors,
    realModel: false,
    visualHumanReview: false,
  };
  await writeFile(
    resolve(artifacts, "result.json"),
    JSON.stringify(result, null, 2) + "\n",
  );
  console.log(JSON.stringify(result));
} catch (error) {
  console.error(error);
  const pages = browser.contexts().flatMap((c) => c.pages());
  if (pages[0]) {
    await pages[0]
      .screenshot({ path: resolve(artifacts, "failure.png"), fullPage: false })
      .catch(() => {});
  }
  process.exitCode = 1;
} finally {
  await browser.close();
}
