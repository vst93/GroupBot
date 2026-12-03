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
const gatewayKey = process.env.GROUPBOT_BENCHMARK_GATEWAY_KEY;
if (!gatewayKey || !args.groupbot || !args.pi) {
  throw Error(
    "Set GROUPBOT_BENCHMARK_GATEWAY_KEY and pass --groupbot and --pi",
  );
}
const root = await fs.mkdtemp(join(tmpdir(), "gb-real-group-"));
const data = join(root, "data"),
  profile = join(root, "profile"),
  workspace = join(root, "work");
const bin = resolve(args.groupbot);
const pi = resolve(args.pi);
const env = { ...process.env, GROUPBOT_LISTEN: "127.0.0.1:0", PI_OFFLINE: "1" };
delete env.GROUPBOT_BENCHMARK_GATEWAY_KEY;
const report = {
  started_at: new Date().toISOString(),
  stage: "setup",
  requests: [],
  turns: [],
};
const labels = ["first", "second", "topic", "allowed", "foreign", "restricted"];
const markers = Object.fromEntries(
  labels.map((label) => [label, "QA_" + randomBytes(7).toString("hex")]),
);
const upstreamRequests = new Set();
let child;
const relay = http.createServer(async (req, res) => {
  if (req.method !== "POST" || req.url !== "/v1/chat/completions") {
    res.writeHead(404).end();
    return;
  }
  const row = {};
  report.requests.push(row);
  if (report.requests.length > 3) {
    row.denied = true;
    res.writeHead(409).end();
    return;
  }
  try {
    const chunks = [];
    for await (const chunk of req) chunks.push(chunk);
    const body = Buffer.concat(chunks);
    const payload = JSON.parse(body);
    assert.equal(payload.model, "group/dsv41");
    const messageText = JSON.stringify(payload.messages);
    const batches = payload.messages
      .filter((message) => message.role === "user")
      .flatMap((message) =>
        typeof message.content === "string"
          ? [message.content]
          : message.content
              .filter((part) => part.type === "text")
              .map((part) => part.text),
      )
      .flatMap((text) => {
        const prefix = "GroupBot incremental group messages (";
        const header = text.indexOf(prefix);
        if (header < 0) return [];
        const batchLine = text.slice(header).split("\n")[1];
        return JSON.parse(batchLine);
      });
    row.event_roles = batches.map((event) => event.role);
    row.unique_event_ids =
      batches.every((event) => !!event.event_id) &&
      new Set(batches.map((event) => event.event_id)).size === batches.length;
    row.marker_counts = Object.fromEntries(
      labels.map((label) => [
        label,
        messageText.split(markers[label]).length - 1,
      ]),
    );
    row.user_event_counts = Object.fromEntries(
      ["first", "second", "topic"].map((label) => [
        label,
        batches.filter(
          (event) =>
            event.role === "user" && event.content.includes(markers[label]),
        ).length,
      ]),
    );
    const upstream = http.request(
      {
        host: "127.0.0.1",
        port: 3425,
        path: req.url,
        method: req.method,
        headers: {
          Authorization: `Bearer ${gatewayKey}`,
          "Content-Type": "application/json",
          "Content-Length": body.length,
        },
      },
      (response) => {
        row.http_status = response.statusCode;
        res.writeHead(response.statusCode, {
          "Content-Type":
            response.headers["content-type"] ?? "application/json",
        });
        let pending = "";
        response.on("data", (chunk) => {
          pending += chunk;
          const lines = pending.split("\n");
          pending = lines.pop();
          for (const line of lines.filter((item) =>
            item.startsWith("data: {"),
          )) {
            try {
              const event = JSON.parse(line.slice(6));
              if (event.model === payload.model)
                row.response_model = event.model;
              if (event.usage)
                row.usage = Object.fromEntries(
                  ["prompt_tokens", "completion_tokens", "total_tokens"].map(
                    (key) => [key, event.usage[key] ?? null],
                  ),
                );
            } catch {}
          }
        });
        response.pipe(res);
      },
    );
    upstreamRequests.add(upstream);
    upstream.once("close", () => upstreamRequests.delete(upstream));
    upstream.on("error", () => res.destroy());
    res.on("close", () => upstream.destroy());
    upstream.end(body);
  } catch {
    res.destroy();
  }
});

async function poll(read, timeout) {
  const deadline = Date.now() + timeout;
  while (Date.now() < deadline) {
    const item = await read();
    if (item) return item;
    await sleep(120);
  }
  throw Error("timeout");
}
try {
  await new Promise((ready) => relay.listen(0, "127.0.0.1", ready));
  await Promise.all([fs.mkdir(profile), fs.mkdir(workspace)]);
  execFileSync(bin, ["init", "--data-dir", data], { env, stdio: "ignore" });
  const settings = {
    defaultProvider: "qa",
    defaultModel: "group/dsv41",
    defaultTools: [],
    cacheWarming: "off",
    compaction: { enabled: false },
    retry: { enabled: false, provider: { timeoutMs: 35000, maxRetries: 0 } },
  };
  const models = {
    providers: {
      qa: {
        baseUrl: `http://127.0.0.1:${relay.address().port}/v1`,
        api: "openai-completions",
        apiKey: "observer-only",
        models: [{ id: "group/dsv41", maxTokens: 768, contextWindow: 32768 }],
      },
    },
  };
  for (const [name, value] of Object.entries({
    "settings.json": settings,
    "models.json": models,
  })) {
    await fs.writeFile(join(profile, name), JSON.stringify(value), {
      mode: 0o600,
    });
  }
  const token = (await fs.readFile(join(data, "owner.token"), "utf8")).trim();
  child = spawn(bin, ["serve", "--data-dir", data], {
    env,
    cwd: root,
    stdio: ["ignore", "ignore", "pipe"],
  });
  let log = "";
  child.stderr.on("data", (chunk) => {
    log = (log + chunk).slice(-10000);
  });
  const address = await poll(
    () => log.match(/groupbot listening.*?address=(127\.0\.0\.1:\d+)/)?.[1],
    10000,
  );
  async function api(path, { body, key, status = 200 } = {}) {
    const response = await fetch("http://" + address + "/api/v1" + path, {
      method: body ? "POST" : "GET",
      signal: AbortSignal.timeout(5000),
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
      `${path.split("/").at(-1)} HTTP status`,
    );
    return response.json();
  }
  const create = (path, body) => api(path, { body, status: 201 });
  report.stage = "create_group";
  assert.equal((await api("/status")).native_chat_ready, true);
  const binding = await create("/profiles", {
    name: "Group qualification",
    binary_path: pi,
    cwd: workspace,
    agent_dir: profile,
    trust_mode: "personal_trusted_local",
    trust_acknowledged: true,
    max_run_seconds: 45,
  });
  const members = {};
  for (const role of ["leader", "reviewer", "verifier"]) {
    const agent = await create("/agents", {
      name: role,
      runtime: "pi-native",
      profile_id: binding.id,
      profile_generation: 1,
    });
    members[role] = agent.id;
  }
  const group = await create("/groups", {
    name: "Three-member routing qualification",
    native: true,
    member_ids: Object.values(members),
  });
  assert.equal(group.native, true);
  const other = await create("/groups", {
    name: "Scope control",
    native: true,
    member_ids: [members.leader],
  });
  const subtopic = await create(`/groups/${group.id}/conversations`, {
    title: "Separate topic",
  });
  for (const [label, groupID, sensitivity] of [
    ["allowed", group.id, "normal"],
    ["restricted", group.id, "restricted"],
    ["foreign", other.id, "normal"],
  ]) {
    await create("/memories", {
      scope_type: "group",
      group_id: groupID,
      kind: "fact",
      status: "active",
      sensitivity,
      content: `Synthetic internal fixture marker ${markers[label]}`,
    });
  }
  const main = `/conversations/${group.main_conversation_id}`;
  const topic = `/conversations/${subtopic.id}`;
  async function send(label, path, role, explicit) {
    report.stage = label;
    const count = report.requests.length;
    const start = Date.now();
    const input = {
      content: `For this turn reply exactly ${markers[label]}. Do not call any tools.`,
      mentions: explicit ? [members[role]] : [],
    };
    const { runs, message } = await api(path + "/messages", {
      body: input,
      key: label,
      status: 202,
    });
    assert.equal(runs.length, 1);
    const run = runs[0];
    assert.equal(run.agent_id, members[role]);
    const settled = await poll(async () => {
      const current = await api("/runs/" + run.id);
      return ["running", "queued"].includes(current.status) ? null : current;
    }, 50000);
    const messages = await api(path + "/messages");
    const reply = messages.items.find(
      (item) => item.source_run_id === run.id && item.role === "assistant",
    );
    const { items: ledger } = await api(path + "/native-deliveries?after=0");
    const eventRows = ledger.filter((item) => item.event_id === message.id);
    const observed = {
      route: role,
      route_exact: true,
      status: settled.status,
      error_code: settled.error_code,
      elapsed_ms: Date.now() - start,
      exact_reply: reply?.content === markers[label],
      request_delta: report.requests.length - count,
      targeted_settled_once: eventRows.some(
        (item) =>
          item.agent_id === members[role] &&
          item.state === "settled" &&
          item.attempt === 1,
      ),
      untargeted_pending_zero_attempt: eventRows.filter(
        (item) =>
          item.agent_id !== members[role] &&
          item.state === "pending" &&
          item.attempt === 0,
      ).length,
      self_excluded: ledger.some(
        (item) =>
          item.source_run_id === run.id &&
          item.agent_id === members[role] &&
          item.exclusion === "native_self_origin",
      ),
    };
    report.turns.push(observed);
    assert.equal(observed.status, "completed");
    assert.equal(observed.exact_reply, true);
    assert.equal(observed.request_delta, 1);
    assert.equal(observed.targeted_settled_once, true);
    assert.equal(observed.untargeted_pending_zero_attempt, 2);
    assert.equal(observed.self_excluded, true);
    return { run, input };
  }
  await send("first", main, "leader", false);
  const second = await send("second", main, "reviewer", true);
  await send("topic", topic, "verifier", true);
  report.stage = "final_checks";
  const { items: mainSessions } = await api(main + "/native-sessions");
  const { items: topicSessions } = await api(topic + "/native-sessions");
  assert.equal(mainSessions.length, 3);
  assert.equal(topicSessions.length, 3);
  assert.equal(
    new Set([...mainSessions, ...topicSessions].map((item) => item.session_id))
      .size,
    6,
  );
  report.unique_session_bindings = 6;
  const startedSessions = [...mainSessions, ...topicSessions].filter(
    (item) => item.state === "ready",
  );
  assert.equal(startedSessions.length, 3);
  assert.equal(new Set(startedSessions.map((item) => item.native_id)).size, 3);
  report.ready_native_sessions = startedSessions.length;
  const replay = await api(main + "/messages", {
    body: second.input,
    key: "second",
  });
  report.idempotent_original_run =
    replay.replayed === true && replay.runs?.[0]?.id === second.run.id;
  assert.equal(report.idempotent_original_run, true);
  await sleep(1500);
  assert.equal(report.requests.length, 3);
  const [first, follow, isolated] = report.requests.map(
    (row) => row.marker_counts,
  );
  assert.ok(report.requests.every((row) => row.unique_event_ids));
  assert.deepEqual(
    report.requests.map((row) => row.event_roles),
    [["user"], ["user", "assistant", "user"], ["user"]],
  );
  assert.deepEqual(
    report.requests.map((row) => Object.values(row.user_event_counts)),
    [
      [1, 0, 0],
      [1, 1, 0],
      [0, 0, 1],
    ],
  );
  report.later_target_received_earlier_event =
    first.first === 1 && follow.first > 0 && follow.second === 1;
  report.topic_isolated =
    isolated.topic === 1 && isolated.first === 0 && isolated.second === 0;
  report.memory_scope_observed = report.requests.every(
    (row) =>
      row.response_model === "group/dsv41" &&
      row.marker_counts.allowed > 0 &&
      row.marker_counts.restricted === 0 &&
      row.marker_counts.foreign === 0,
  );
  assert.equal(report.later_target_received_earlier_event, true);
  assert.equal(report.topic_isolated, true);
  assert.equal(report.memory_scope_observed, true);
  report.stage = "passed";
} catch (error) {
  report.failure =
    error.name === "AssertionError"
      ? { kind: error.name, check: error.message.split("\n")[0] }
      : {
          kind: error.name,
          check: error.message === "timeout" ? "timeout" : "execution",
        };
  process.exitCode = 1;
} finally {
  if (child && child.exitCode === null && child.signalCode === null) {
    const exited = once(child, "exit");
    child.kill("SIGTERM");
    const kill = setTimeout(() => child.kill("SIGKILL"), 6500);
    await exited;
    clearTimeout(kill);
  }
  upstreamRequests.forEach((request) => request.destroy());
  relay.closeAllConnections();
  relay.close();
  await fs.rm(root, { recursive: true, force: true });
  console.log(JSON.stringify(report));
}
