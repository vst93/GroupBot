import assert from "node:assert/strict";
import { execFileSync, spawn } from "node:child_process";
import { randomBytes } from "node:crypto";
import { once } from "node:events";
import fs from "node:fs/promises";
import http from "node:http";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { setTimeout as sleep } from "node:timers/promises";
import { parseArgs } from "node:util";

const { values: args } = parseArgs({
  options: { groupbot: { type: "string" }, pi: { type: "string" } },
});
const key = process.env.GROUPBOT_BENCHMARK_GATEWAY_KEY;
assert.ok(
  key && args.groupbot && args.pi,
  "Set GROUPBOT_BENCHMARK_GATEWAY_KEY and pass --groupbot and --pi",
);
const root = await fs.mkdtemp(join(tmpdir(), "gb-group-pause-"));
const env = { ...process.env, GROUPBOT_LISTEN: "127.0.0.1:0", PI_OFFLINE: "1" };
delete env.GROUPBOT_BENCHMARK_GATEWAY_KEY;
const data = join(root, "data");
const work = join(root, "work");
const profile = join(root, "profile");
const binary = resolve(args.groupbot);
const pi = resolve(args.pi);
const relayKey = randomBytes(24).toString("hex");
const report = {
  started_at: new Date().toISOString(),
  phase: "setup",
  model_requests: 0,
  actual_cost_usd: null,
};
let service, upstream, unit, groupEvents;
const relay = http.createServer(async (req, res) => {
  if (req.url !== "/v1/chat/completions" || req.method !== "POST") {
    res.writeHead(404).end();
    return;
  }
  if (req.headers.authorization !== `Bearer ${relayKey}`) {
    res.writeHead(403).end();
    return;
  }
  report.model_requests++;
  if (report.model_requests > 1) {
    res.writeHead(409).end();
    return;
  }
  try {
    const chunks = [];
    for await (const chunk of req) chunks.push(chunk);
    const body = Buffer.concat(chunks);
    const payload = JSON.parse(body);
    if (payload.model !== "group/dsv41") {
      res.writeHead(400).end();
      return;
    }
    upstream = http.request(
      {
        host: "127.0.0.1",
        port: 3425,
        path: req.url,
        method: req.method,
        headers: {
          Authorization: `Bearer ${key}`,
          "Content-Type": "application/json",
          "Content-Length": body.length,
        },
      },
      (response) => {
        report.gateway_http = response.statusCode;
        response.pause();
      },
    );
    upstream.on("error", () => res.destroy());
    res.once("close", () => upstream?.destroy());
    upstream.end(body);
  } catch {
    res.destroy();
  }
});

function systemctl(...args) {
  return execFileSync("systemctl", ["--user", ...args], {
    encoding: "utf8",
    timeout: 6000,
    stdio: ["ignore", "pipe", "pipe"],
  }).trim();
}
async function poll(read, ms) {
  const deadline = performance.now() + ms;
  while (performance.now() < deadline) {
    const value = await read();
    if (value) return value;
    await sleep(100);
  }
  throw Error("poll_timeout");
}
async function population() {
  const buffer = Buffer.alloc(1024);
  try {
    const { bytesRead } = await groupEvents.read(buffer, 0, buffer.length, 0);
    return buffer
      .subarray(0, bytesRead)
      .toString()
      .match(/^populated ([01])$/m)?.[1];
  } catch (error) {
    if (error.code === "ENODEV") return "removed";
    throw error;
  }
}
try {
  await Promise.all([
    fs.mkdir(work),
    fs.mkdir(profile),
    new Promise((resolve) => relay.listen(0, "127.0.0.1", resolve)),
  ]);
  execFileSync(binary, ["init", "--data-dir", data], { env, stdio: "ignore" });
  const settings = {
    defaultProvider: "qa",
    defaultModel: "group/dsv41",
    defaultTools: [],
    cacheWarming: "off",
    compaction: { enabled: false },
    retry: { enabled: false, provider: { timeoutMs: 40000, maxRetries: 0 } },
  };
  const models = {
    providers: {
      qa: {
        baseUrl: `http://127.0.0.1:${relay.address().port}/v1`,
        api: "openai-completions",
        apiKey: relayKey,
        models: [{ id: "group/dsv41", maxTokens: 256, contextWindow: 32768 }],
      },
    },
  };
  for (const [file, value] of Object.entries({
    "settings.json": settings,
    "models.json": models,
  })) {
    await fs.writeFile(join(profile, file), JSON.stringify(value), {
      mode: 0o600,
    });
  }
  const token = (await fs.readFile(join(data, "owner.token"), "utf8")).trim();
  let logs = "";
  service = spawn(binary, ["serve", "--data-dir", data], {
    env,
    cwd: root,
    stdio: ["ignore", "ignore", "pipe"],
  });
  service.stderr.on("data", (chunk) => {
    logs = (logs + chunk).slice(-12000);
  });
  const address = await poll(
    () => logs.match(/groupbot listening.*?address=(127\.0\.0\.1:\d+)/)?.[1],
    9000,
  );
  async function api(path, { method = "GET", body, status = 200, key } = {}) {
    const response = await fetch(`http://${address}/api/v1${path}`, {
      method,
      signal: AbortSignal.timeout(12000),
      headers: {
        Authorization: "Bearer " + token,
        "Content-Type": "application/json",
        ...(key && { "Idempotency-Key": key }),
      },
      body: body && JSON.stringify(body),
    });
    assert.equal(
      response.status,
      status,
      path.replace(/\/[a-f0-9-]{36}/g, "/{id}") + " returned unexpected status",
    );
    return response.json();
  }
  const post = (path, body, status = 201, key) =>
    api(path, { method: "POST", body, status, key });
  const patch = (path, body) => api(path, { method: "PATCH", body });
  assert.equal((await api("/status")).native_chat_ready, true);
  const binding = await post("/profiles", {
    name: "Pause test",
    binary_path: pi,
    cwd: work,
    agent_dir: profile,
    trust_mode: "personal_trusted_local",
    trust_acknowledged: true,
    max_run_seconds: 45,
  });
  const leader = await post("/agents", {
    name: "Leader",
    runtime: "pi-native",
    profile_id: binding.id,
    profile_generation: 1,
  });
  const reviewer = await post("/agents", {
    name: "Reviewer",
    runtime: "pi-native",
    profile_id: binding.id,
    profile_generation: 1,
  });
  const group = await post("/groups", {
    name: "Pause test",
    native: true,
    member_ids: [leader.id, reviewer.id],
  });
  const groupPath = "/groups/" + group.id;
  const chat = "/conversations/" + group.main_conversation_id;
  report.phase = "drive_gate";
  const goal = await post(groupPath + "/goals", {
    title: "Fixture goal",
    objective: "Observe dispatch gate",
    acceptance_criteria: ["Manual group stays manual"],
  });
  await post(
    "/goals/" + goal.id + "/transition",
    { action: "start", expected_revision: goal.revision },
    200,
  );
  await patch("/agents/" + leader.id + "/drive", {
    expected_revision: 0,
    initiative_level: 3,
    focus: "review",
    enabled: true,
  });
  const task = await post(groupPath + "/tasks", {
    title: "Review fixture",
    work_type: "review",
    lane: "review",
    target: "fixture",
    target_version: "v1",
    goal_id: goal.id,
  });
  const drivePath = `/goals/${goal.id}/drive-candidate/${leader.id}`;
  const selection = await api(drivePath);
  assert.equal(selection.candidate.task_id, task.id);
  const job = await post(drivePath + "/dispatch", selection.candidate);
  await post(
    groupPath + "/jobs",
    { agent_id: leader.id, event_key: "generic-fixture" },
    409,
  );
  report.generic_job_rejected = true;
  await sleep(3200);
  const heldJob = await api("/jobs/" + job.id);
  report.drive_before_pause = {
    state: heldJob.status,
    attempt: heldJob.attempt,
    model_requests: report.model_requests,
  };
  assert.equal(heldJob.status, "queued");
  assert.equal(heldJob.attempt, 0);
  assert.equal(report.model_requests, 0);
  assert.equal((await api(chat + "/run-state")).runs.length, 0);
  report.phase = "running_and_queued";
  const active = (
    await post(
      chat + "/messages",
      { content: "Reply with the word READY.", mentions: [leader.id] },
      202,
      "first",
    )
  ).run;
  await poll(() => report.gateway_http, 22000);
  assert.equal(report.gateway_http, 200);
  const units = systemctl(
    "list-units",
    "--plain",
    "--no-legend",
    "--state=running",
    "groupbot-native-*",
  );
  for (const line of units.split("\n").filter(Boolean)) {
    const candidate = line.trim().split(/\s+/)[0];
    const working = systemctl(
      "show",
      candidate,
      "--property=WorkingDirectory",
      "--value",
    );
    if (working === work) {
      unit = candidate;
      break;
    }
  }
  assert.ok(unit, "Find transient unit by disposable workspace");
  const cgroup = systemctl("show", unit, "--property=ControlGroup", "--value");
  assert.match(cgroup, /^\/user\.slice\//);
  groupEvents = await fs.open(
    join("/sys/fs/cgroup", cgroup, "cgroup.events"),
    "r",
  );
  report.population_before = await population();
  assert.equal(report.population_before, "1");
  assert.equal((await api("/runs/" + active.id)).status, "running");
  const queued = (
    await post(
      chat + "/messages",
      { content: "Reply with the word SECOND.", mentions: [reviewer.id] },
      202,
      "second",
    )
  ).run;
  report.second_before_pause = (await api("/runs/" + queued.id)).status;
  assert.equal(report.second_before_pause, "queued");
  assert.equal(report.model_requests, 1);
  report.phase = "pause";
  const control = await api(groupPath + "/control");
  const start = performance.now();
  const result = await patch(groupPath + "/control", {
    state: "paused",
    reason: "Observe controlled pause",
    expected_revision: control.revision,
  });
  report.pause_ms = Math.round(performance.now() - start);
  report.group_state = result.execution_state;
  report.population_after = await population();
  report.run_states = [
    (await api("/runs/" + active.id)).status,
    (await api("/runs/" + queued.id)).status,
  ];
  const { items: deliveries } = await api(chat + "/native-deliveries?after=0");
  const firstDelivery = deliveries.find((item) => item.run_id === active.id);
  report.dispatched_delivery = {
    state: firstDelivery?.state,
    attempt: firstDelivery?.attempt,
  };
  const secondDelivery = deliveries.find((item) => item.run_id === queued.id);
  report.queued_delivery_attempt = secondDelivery?.attempt;
  report.drive_after_pause = (await api("/jobs/" + job.id)).status;
  await post(
    chat + "/messages",
    { content: "A post-pause submission." },
    409,
    "third",
  );
  report.new_message_rejected = true;
  await sleep(1500);
  report.assistant_replies = (await api(chat + "/messages")).items.filter(
    (message) => message.role === "assistant",
  ).length;
  assert.equal(report.group_state, "paused");
  assert.ok(["0", "removed"].includes(report.population_after));
  assert.deepEqual(report.run_states, ["cancelled", "cancelled"]);
  assert.equal(report.dispatched_delivery.attempt, 1);
  assert.equal(report.queued_delivery_attempt, 0);
  assert.equal(report.drive_after_pause, "cancelled");
  assert.equal(report.assistant_replies, 0);
  assert.equal(report.model_requests, 1);
  report.phase = "passed";
} catch (error) {
  report.failure = {
    name: error.name,
    check:
      error.name === "AssertionError"
        ? error.message.split("\n")[0]
        : error.message === "poll_timeout"
          ? "poll_timeout"
          : "execution",
  };
  process.exitCode = 1;
} finally {
  if (service && service.exitCode === null && service.signalCode === null) {
    const exited = once(service, "exit");
    service.kill("SIGTERM");
    const timer = setTimeout(() => service.kill("SIGKILL"), 6500);
    await exited;
    clearTimeout(timer);
  }
  if (unit) {
    try {
      systemctl("stop", unit);
    } catch {}
  }
  await groupEvents?.close();
  upstream?.destroy();
  relay.closeAllConnections();
  relay.close();
  await fs.rm(root, { recursive: true, force: true });
  console.log(JSON.stringify(report, null, 2));
}
