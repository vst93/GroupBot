import assert from "node:assert/strict";
import { execFileSync, spawn } from "node:child_process";
import { once } from "node:events";
import { mkdtemp, readFile, rm } from "node:fs/promises";
import { createServer } from "node:https";
import { request } from "node:http";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { chromium } from "playwright";

const binary = resolve(process.argv[2] ?? ".tmp/groupbot");
const root = await mkdtemp(join(tmpdir(), "groupbot-switch-"));
const children = [];
let browser, proxy;
try {
  async function start(name) {
    const dir = join(root, name);
    execFileSync(binary, ["init", "--data-dir", dir], {
      stdio: "ignore",
      timeout: 10000,
    });
    const token = (await readFile(join(dir, "owner.token"), "utf8")).trim();
    const child = spawn(binary, ["serve", "--data-dir", dir], {
      env: { ...process.env, GROUPBOT_LISTEN: "127.0.0.1:0" },
      stdio: ["ignore", "ignore", "pipe"],
    });
    children.push(child);
    let output = "";
    const origin = await new Promise((resolve, reject) => {
      const timeout = setTimeout(
        () => reject(new Error("startup timeout")),
        10000,
      );
      child.stderr.on("data", (chunk) => {
        output += chunk;
        const match = output.match(/address=(127\.0\.0\.1:\d+)/);
        if (match) {
          clearTimeout(timeout);
          resolve("http://" + match[1]);
        }
      });
      child.once("exit", () => {
        clearTimeout(timeout);
        reject(new Error("service exited"));
      });
    });
    return { origin, token };
  }
  const local = await start("local"),
    remote = await start("remote");
  // Terminate TLS on loopback just for this browser fixture.
  const keyFile = join(root, "key.pem"),
    certFile = join(root, "cert.pem");
  execFileSync(
    "openssl",
    [
      "req",
      "-x509",
      "-newkey",
      "rsa:2048",
      "-nodes",
      "-subj",
      "/CN=localhost",
      "-days",
      "1",
      "-keyout",
      keyFile,
      "-out",
      certFile,
    ],
    { stdio: "ignore", timeout: 10000 },
  );
  let leaked = false,
    remoteAuthorized = false;
  proxy = createServer(
    { key: await readFile(keyFile), cert: await readFile(certFile) },
    (req, res) => {
      if (
        req.headers.authorization === `Bearer ${local.token}` ||
        req.url.includes(local.token)
      )
        leaked = true;
      if (req.headers.authorization === `Bearer ${remote.token}`)
        remoteAuthorized = true;
      const upstream = request(
        new URL(req.url, remote.origin),
        { method: req.method, headers: req.headers },
        (response) => {
          res.writeHead(response.statusCode, response.headers);
          response.pipe(res);
        },
      );
      upstream.on("error", () => res.destroy());
      res.on("close", () => upstream.destroy());
      req.pipe(upstream);
    },
  );
  proxy.listen(0, "127.0.0.1");
  await once(proxy, "listening");
  const target = `https://127.0.0.1:${proxy.address().port}`;
  browser = await chromium.launch({
    executablePath: process.env.CHROMIUM_PATH ?? "/usr/bin/chromium",
  });
  const ctx = await browser.newContext({
    ignoreHTTPSErrors: true,
    viewport: { width: 1440, height: 900 },
  });
  const page = await ctx.newPage();
  page.setDefaultTimeout(8000);
  async function login(token) {
    await page.getByLabel("Owner token").fill(token);
    await page.getByRole("button", { name: "进入工作区" }).click();
    await page.getByRole("button", { name: "设置", exact: true }).click();
  }
  async function switchTo(origin) {
    await page.getByLabel("其他服务地址").fill(origin);
    await page.getByRole("button", { name: "打开服务", exact: true }).click();
    await page.waitForURL(origin + "/");
  }
  await page.goto(local.origin);
  await login(local.token);
  await page.getByText("切换服务", { exact: true }).click();
  for (const invalid of [
    "http://workspace.example.com",
    "https://fixture-user@example.com",
    "https://example.com/?token=fixture",
  ]) {
    await page.getByLabel("其他服务地址").fill(invalid);
    await page.getByRole("button", { name: "打开服务", exact: true }).click();
    await page
      .getByRole("alert")
      .filter({ hasText: "请输入服务首页地址" })
      .waitFor();
    assert.equal(new URL(page.url()).origin, local.origin);
  }
  await switchTo(target);
  await page.getByLabel("Owner token").waitFor();
  assert.equal(
    await page.evaluate(() => localStorage.getItem("groupbot.owner-token")),
    null,
  );
  await login(remote.token);
  await page.getByText("切换服务", { exact: true }).click();
  await switchTo(local.origin);
  await page.getByRole("button", { name: "设置", exact: true }).click();
  await page.getByText("切换服务", { exact: true }).click();
  assert.equal(await page.getByLabel("其他服务地址").inputValue(), target);
  await switchTo(target);
  await page.getByRole("button", { name: "设置", exact: true }).waitFor();
  assert.ok(remoteAuthorized);
  assert.equal(leaked, false);
  const mobile = await browser.newContext({
    viewport: { width: 390, height: 844 },
    isMobile: true,
    ignoreHTTPSErrors: true,
  });
  const phone = await mobile.newPage();
  await phone.goto(local.origin);
  await phone.getByText("切换服务", { exact: true }).click();
  await phone.getByLabel("其他服务地址").fill(target);
  await phone.getByRole("button", { name: "打开服务", exact: true }).click();
  await phone.waitForURL(target + "/");
  await phone.getByLabel("Owner token").waitFor();
  assert.equal(
    await phone.evaluate(
      () => document.documentElement.scrollWidth > innerWidth,
    ),
    false,
  );
  console.log(
    "PASS desktop local → HTTPS → local → HTTPS, separate owner credentials, saved target, mobile login routing",
  );
} finally {
  await browser?.close();
  proxy?.closeAllConnections();
  proxy?.close();
  for (const child of children) {
    if (child.exitCode === null && child.signalCode === null) {
      const exit = once(child, "exit");
      child.kill();
      await exit;
    }
  }
  await rm(root, { recursive: true, force: true });
}
