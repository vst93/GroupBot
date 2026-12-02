import assert from "node:assert/strict";
import { readFile, mkdir } from "node:fs/promises";
import { resolve } from "node:path";
import { chromium } from "playwright";

const fixture = JSON.parse(await readFile(process.argv[2], "utf8"));
const output = resolve(
  process.env.GROUPBOT_TASK_GATE_OUTPUT ?? "../../.tmp/project-task-web",
);
await mkdir(output, { recursive: true });
const browser = await chromium.launch({
  headless: true,
  executablePath:
    process.env.CHROMIUM_PATH ??
    (process.platform === "linux" ? "/usr/bin/chromium" : undefined),
  args: ["--no-sandbox"],
});
const errors = [];
try {
  const page = await browser.newPage({
    viewport: { width: 1440, height: 1000 },
    reducedMotion: "reduce",
  });
  page.on("pageerror", (e) => errors.push(e.message));
  async function shot(name) {
    await page.screenshot({ path: resolve(output, name + ".png") });
    assert.ok(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth + 1,
      ),
      "horizontal overflow",
    );
  }
  await page.goto(fixture.origin + "/?view=tasks");
  await page.getByLabel("Owner token").fill(fixture.token);
  await page.getByRole("button", { name: /进入工作区/ }).click();
  await page.getByLabel("选择任务小组").selectOption(fixture.native_group_id);
  await page
    .getByLabel("允许维护此任务的原生成员（可选）")
    .selectOption(fixture.native_agent_id);
  await page.getByLabel("任务标题").fill("Web created criterion");
  await page.getByLabel("目标", { exact: true }).fill("browser-created");
  await page.getByLabel(/独立执行者签名确认/).check();
  await page
    .getByLabel("目标版本", { exact: true })
    .fill("git:" + fixture.commit);
  await shot("desktop-create");
  await page.setViewportSize({ width: 390, height: 844 });
  await page
    .getByLabel("允许维护此任务的原生成员（可选）")
    .scrollIntoViewIfNeeded();
  await shot("mobile-native-assignment");
  await page.setViewportSize({ width: 1440, height: 1000 });
  const created = page.waitForResponse(
    (r) => r.url().endsWith("/tasks") && r.request().method() === "POST",
  );
  await page.getByRole("button", { name: "创建任务", exact: true }).click();
  const response = await created;
  assert.equal(response.status(), 201);
  const task = await response.json();
  assert.equal(task.required_test, "go-test/v1");
  assert.equal(task.native_agent_id, fixture.native_agent_id);
  await page.goto(fixture.origin + "/?view=goals");
  await page.locator(".goal-toolbar select").selectOption(fixture.group_id);
  const card = page
    .locator(".review-card")
    .filter({ hasText: "Review candidate" });
  const approve = card.getByRole("button", { name: /审核通过/ });
  let reviewed = page.waitForResponse((r) => r.url().endsWith("/review"));
  await approve.click();
  assert.equal((await reviewed).status(), 409);
  const input = card.getByLabel(/导入 Go 测试签名回执/);
  await input.setInputFiles({
    name: "failed.json",
    mimeType: "application/json",
    buffer: Buffer.from(JSON.stringify(fixture.receipts[0])),
  });
  await card
    .getByRole("status")
    .filter({ hasText: /Go 测试失败/ })
    .waitFor();
  await card.scrollIntoViewIfNeeded();
  await shot("desktop-failed");
  reviewed = page.waitForResponse((r) => r.url().endsWith("/review"));
  await approve.click();
  assert.equal((await reviewed).status(), 409);
  await page.setViewportSize({ width: 390, height: 844 });
  await input.setInputFiles({
    name: "passed.json",
    mimeType: "application/json",
    buffer: Buffer.from(JSON.stringify(fixture.receipts[1])),
  });
  await card
    .getByRole("status")
    .filter({ hasText: /Go 测试通过/ })
    .waitFor();
  await card.scrollIntoViewIfNeeded();
  await shot("mobile-passed");
  reviewed = page.waitForResponse((r) => r.url().endsWith("/review"));
  await approve.click();
  assert.equal((await reviewed).status(), 200);
  await page.reload();
  await page.locator(".goal-toolbar select").selectOption(fixture.group_id);
  await card.getByText("已批准", { exact: true }).waitFor();
  assert.deepEqual(errors, []);
  console.log(
    JSON.stringify({
      browser: browser.version(),
      checks: [
        "Owner form persists native assignee, required_test and pinned version",
        "absent evidence blocks approval",
        "failed receipt import blocks approval",
        "passing receipt allows approval",
        "approval survives reload",
        "desktop/mobile no horizontal overflow",
      ],
      pageErrors: errors,
    }),
  );
} finally {
  await browser.close();
}
