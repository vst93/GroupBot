import assert from "node:assert/strict";
import { execFileSync, spawn } from "node:child_process";
import { once } from "node:events";
import { mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";

const binary = resolve(process.argv[2] ?? ".tmp/groupbot");
const root = await mkdtemp(join(tmpdir(), "groupbot-server-smoke-"));
const children = [];
const checks = [];
let token;
try {
  const initialized = execFileSync(binary, ["init", "--data-dir", root], {
    encoding: "utf8",
    timeout: 10000,
  });
  token = (await readFile(join(root, "owner.token"), "utf8")).trim();
  assert.equal(token.length, 64);
  assert.ok(!initialized.includes(token));
  const config = JSON.parse(await readFile(join(root, "config.json"), "utf8"));
  config.listen = "127.0.0.1:0";
  await writeFile(join(root, "config.json"), `${JSON.stringify(config)}\n`, {
    mode: 0o600,
  });
  checks.push("private init without credential output");

  async function start() {
    const child = spawn(binary, ["serve", "--data-dir", root], {
      stdio: ["ignore", "pipe", "pipe"],
    });
    const exited = once(child, "exit");
    const entry = { child, exited, output: "" };
    children.push(entry);
    const address = await new Promise((resolve, reject) => {
      const timer = setTimeout(
        () => reject(new Error("server startup timed out")),
        10000,
      );
      const capture = (chunk) => {
        entry.output += chunk.toString();
        const match = entry.output.match(/address=(127\.0\.0\.1:\d+)/);
        if (match) {
          clearTimeout(timer);
          resolve(match[1]);
        }
      };
      child.stdout.on("data", capture);
      child.stderr.on("data", capture);
      child.once("error", (error) => {
        clearTimeout(timer);
        reject(error);
      });
      child.once("exit", () => {
        clearTimeout(timer);
        reject(new Error("server exited during startup"));
      });
    });
    entry.url = `http://${address}`;
    return entry;
  }
  async function stop(entry) {
    const timeout = setTimeout(() => entry.child.kill("SIGKILL"), 5000);
    entry.child.kill("SIGTERM");
    const [code, signal] = await entry.exited;
    clearTimeout(timeout);
    assert.equal(code, 0);
    assert.equal(signal, null);
    assert.ok(!entry.output.includes(token));
  }
  async function request(server, method, path, body, key) {
    const response = await fetch(server.url + path, {
      method,
      headers: {
        Authorization: `Bearer ${token}`,
        "Content-Type": "application/json",
        ...(key ? { "Idempotency-Key": key } : {}),
      },
      ...(body ? { body: JSON.stringify(body) } : {}),
      signal: AbortSignal.timeout(5000),
    });
    return { status: response.status, body: await response.json() };
  }
  const server = await start();
  assert.equal((await fetch(server.url + "/healthz")).status, 200);
  assert.equal((await fetch(server.url + "/api/v1/agents")).status, 401);
  const agent = await request(server, "POST", "/api/v1/agents", {
    name: "Smoke Agent",
    runtime: "mock",
  });
  assert.equal(agent.status, 201);
  const conversation = await request(server, "POST", "/api/v1/conversations", {
    agent_id: agent.body.id,
    title: "Smoke chat",
  });
  assert.equal(conversation.status, 201);
  const path = `/api/v1/conversations/${conversation.body.id}`;
  const sent = await request(
    server,
    "POST",
    path + "/messages",
    { content: "你好 GroupBot" },
    "smoke-1",
  );
  assert.equal(sent.status, 202);
  checks.push("authenticated agent and private conversation creation");

  const stream = await fetch(server.url + path + "/events", {
    headers: { Authorization: `Bearer ${token}`, Accept: "text/event-stream" },
    signal: AbortSignal.timeout(5000),
  });
  assert.equal(stream.status, 200);
  const reader = stream.body.getReader();
  const decoder = new TextDecoder();
  let pending = "";
  let cursor = 0;
  let completed = false;
  let streamed = false;
  try {
    while (!completed) {
      const { value, done } = await reader.read();
      assert.equal(done, false, "stream ended before run completion");
      pending += decoder.decode(value, { stream: true });
      let newline;
      while ((newline = pending.indexOf("\n")) >= 0) {
        const line = pending.slice(0, newline);
        pending = pending.slice(newline + 1);
        if (!line.startsWith("data: ")) continue;
        const event = JSON.parse(line.slice(6));
        assert.ok(event.cursor > cursor);
        cursor = event.cursor;
        if (event.type === "run.delta") streamed = true;
        if (event.type === "run.completed") completed = true;
      }
    }
  } finally {
    await reader.cancel();
  }
  assert.equal(streamed, true);
  const messages = await request(server, "GET", path + "/messages");
  assert.equal(messages.body.items.length, 2);
  assert.equal(messages.body.items[1].content, "Mock reply: 你好 GroupBot");
  const retry = await request(
    server,
    "POST",
    path + "/messages",
    { content: "你好 GroupBot" },
    "smoke-1",
  );
  assert.equal(retry.status, 200);
  assert.equal(retry.body.run.id, sent.body.run.id);
  const usage = await request(
    server,
    "GET",
    `/api/v1/runs/${sent.body.run.id}/usage`,
  );
  assert.equal(usage.body.source, "mock");
  assert.equal(usage.body.cost_usd, null);
  checks.push(
    "real mock runtime streams and persists final reply",
    "idempotent message retry",
    "unknown usage stays null",
  );
  await stop(server);

  const restarted = await start();
  const restored = await request(restarted, "GET", path + "/messages");
  assert.deepEqual(restored.body.items, messages.body.items);
  const events = await request(
    restarted,
    "GET",
    path + `/events?after=${cursor}`,
  );
  assert.equal(events.body.items.length, 0);
  await stop(restarted);
  checks.push(
    "graceful shutdown and persistent restart",
    "event replay cursor remains valid across restart",
  );
  console.log(
    JSON.stringify({ passed: true, checks, realModelRequests: 0 }, null, 2),
  );
} finally {
  for (const entry of children) {
    if (entry.child.exitCode === null && entry.child.signalCode === null) {
      entry.child.kill("SIGKILL");
      await entry.exited;
    }
  }
  await rm(root, { recursive: true, force: true });
}
