import assert from "node:assert/strict";
import { execFileSync, spawn, spawnSync } from "node:child_process";
import {
  createHash,
  generateKeyPairSync,
  randomBytes,
  randomUUID,
  sign,
} from "node:crypto";
import { once } from "node:events";
import fs from "node:fs/promises";
import http from "node:http";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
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
const root = await fs.mkdtemp(join(tmpdir(), "gb-real-task-"));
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
  actual_cost_usd: null,
};
const verifiedReceipts = [];
const relayKey = randomBytes(24).toString("hex");
const { publicKey, privateKey } = generateKeyPairSync("ed25519");
const signer = Buffer.from(
  publicKey.export({ format: "jwk" }).x,
  "base64url",
).toString("base64");
const verifier = fileURLToPath(
  new URL("../scripts/verify-test-receipt.mjs", import.meta.url),
);
const hash = (value) => createHash("sha256").update(value).digest("hex");
let onDenial;
const upstreamRequests = new Set();
let child;
const relay = http.createServer(async (req, res) => {
  if (req.method !== "POST" || req.url !== "/v1/chat/completions") {
    res.writeHead(404).end();
    return;
  }
  if (req.headers.authorization !== `Bearer ${relayKey}`) {
    res.writeHead(403).end();
    return;
  }
  const row = {};
  report.requests.push(row);
  if (report.requests.length > 9) {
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
    row.evidence_denials = payload.messages.filter(
      (message) =>
        message.role === "tool" &&
        JSON.stringify(message.content).includes(
          "task_verified_artifact_required",
        ),
    ).length;
    if (row.evidence_denials && onDenial) await onDenial(row.evidence_denials);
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
  } catch (error) {
    report.observer_failure =
      error.name === "AssertionError"
        ? error.message.split("\n")[0]
        : error.name;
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
  const configPath = join(data, "config.json");
  const config = JSON.parse(await fs.readFile(configPath, "utf8"));
  config.test_receipt_public_key = signer;
  await fs.writeFile(configPath, JSON.stringify(config), { mode: 0o600 });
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
    report.last_owner_http_status = response.status;
    assert.equal(
      response.status,
      status,
      `${path.split("/").at(-1)} HTTP status`,
    );
    return response.json();
  }
  const create = (path, body, status = 201) => api(path, { body, status });
  report.stage = "project";
  const project = join(root, "receipt-project");
  await fs.mkdir(project);
  await fs.writeFile(
    join(project, "go.mod"),
    "module local.test/receipt\n\ngo 1.22\n",
  );
  await fs.writeFile(
    join(project, "project_test.go"),
    `package project
import ("os"; "testing")
func TestDelivery(t *testing.T) { if os.Getenv("FIXTURE_READY") != "yes" { t.Fatal("fixture is not ready") } }
`,
  );
  const gitEnv = {
    ...env,
    GIT_CONFIG_GLOBAL: "/dev/null",
    GIT_CONFIG_NOSYSTEM: "1",
  };
  const git = (...params) =>
    execFileSync("git", params, {
      cwd: project,
      env: gitEnv,
      encoding: "utf8",
      timeout: 5000,
    }).trim();
  git("init", "--quiet");
  git("add", "go.mod", "project_test.go");
  git(
    "-c",
    "user.name=GroupBot QA",
    "-c",
    "user.email=fixture@example.invalid",
    "-c",
    "core.hooksPath=/dev/null",
    "commit",
    "--quiet",
    "-m",
    "Local test project",
  );
  const commit = git("rev-parse", "HEAD");
  const results = [];
  for (const [input, expected] of [
    ["no", 1],
    ["yes", 0],
  ]) {
    assert.equal(git("rev-parse", "HEAD"), commit);
    assert.equal(git("status", "--porcelain"), "");
    const outputPath = join(root, "go-test.log");
    const log = await fs.open(outputPath, "w", 0o600);
    let result;
    try {
      result = spawnSync("go", ["test", "-count=1", "./..."], {
        cwd: project,
        env: {
          PATH: env.PATH,
          GOCACHE: join(root, "go-cache"),
          GOWORK: "off",
          GOPROXY: "off",
          GOTOOLCHAIN: "local",
          FIXTURE_READY: input,
        },
        timeout: 60000,
        stdio: ["ignore", log.fd, log.fd],
      });
    } finally {
      await log.close();
    }
    assert.equal(result.status, expected, "Independent test exit");
    const output = await fs.readFile(outputPath);
    if (expected) assert.ok(output.includes("fixture is not ready"));
    results.push({ exit: result.status, output });
  }
  assert.equal((await api("/status")).native_chat_ready, true);
  const binding = await create("/profiles", {
    name: "Receipt qualification",
    binary_path: pi,
    agent_dir: profile,
    cwd: workspace,
    trust_mode: "personal_trusted_local",
    trust_acknowledged: true,
    max_run_seconds: 150,
  });
  const agent = await create("/agents", {
    name: "Native receipt agent",
    runtime: "pi-native",
    profile_id: binding.id,
    profile_generation: 1,
  });
  const group = await create("/groups", {
    name: "Receipt qualification",
    native: true,
    member_ids: [agent.id],
  });
  const groupPath = "/groups/" + group.id;
  const chat = "/conversations/" + group.main_conversation_id;
  const task = await create(groupPath + "/tasks", {
    title: "Register fixture revision",
    work_type: "implementation",
    target: "receipt-project",
    target_version: "git:" + commit,
    lane: "execute",
    required_test: "go-test/v1",
    native_agent_id: agent.id,
  });
  const next = await create(groupPath + "/tasks", {
    title: "Review verified fixture",
    work_type: "document",
    target: "receipt-review",
    target_version: "1",
    lane: "review",
    depends_on: [task.id],
    native_agent_id: agent.id,
  });
  let artifact;

  const attemptApproval = (item, status) =>
    create(
      "/artifacts/" + item.id + "/review",
      {
        decision: "approve",
        expected_revision: item.revision,
        note: "Verify fixture receipt",
      },
      status,
    );
  const taskState = () => api("/tasks/" + task.id);
  const jobs = async () => (await api(groupPath + "/jobs")).items;
  report.receipts = [];
  onDenial = async (count) => {
    if (
      report.receipts.length >= count ||
      report.receipts.length === results.length
    )
      return;
    assert.equal(count, report.receipts.length + 1, "One new evidence denial");
    report.stage = "import_receipt";
    if (!artifact) {
      const items = (await api(groupPath + "/artifacts")).items;
      assert.equal(items.length, 1, "One artifact registered");
      artifact = items[0];
      assert.equal(artifact.task_id, task.id, "Artifact bound to task");
      assert.equal(artifact.version, "git:" + commit, "Artifact pinned commit");
    }
    assert.equal(
      (await taskState()).status,
      "claimed",
      "Completion remains blocked",
    );
    await attemptApproval(artifact, 409);
    report[
      count === 1 ? "approval_without_receipt" : "approval_after_failed_receipt"
    ] = 409;
    assert.equal((await jobs()).length, 0, "No successor before approval");

    const result = results[count - 1];
    const receipt = {
      execution_id: randomUUID(),
      artifact_id: artifact.id,
      task_id: task.id,
      source_run_id: artifact.source_run_id,
      commit,
      command: "go test -count=1 ./...",
      output_sha256: hash(result.output),
      exit_code: result.exit,
    };
    const bytes = [
      "groupbot/test-receipt/v1",
      receipt.execution_id,
      receipt.artifact_id,
      receipt.task_id,
      receipt.source_run_id,
      receipt.commit,
      receipt.command,
      receipt.output_sha256,
      receipt.exit_code,
      "",
    ].join("\n");
    receipt.signature = sign(null, Buffer.from(bytes), privateKey).toString(
      "base64",
    );
    const stored = await create(
      "/artifacts/" + artifact.id + "/test-receipts",
      receipt,
      200,
    );
    assert.equal(stored.execution_id, receipt.execution_id);
    assert.equal(stored.output_sha256, receipt.output_sha256);
    assert.equal(stored.exit_code, result.exit);
    const receiptFile = join(root, "receipt.json"),
      logFile = join(root, "receipt.log");
    await fs.writeFile(receiptFile, JSON.stringify(stored), { mode: 0o600 });
    await fs.writeFile(logFile, result.output, { mode: 0o600 });
    const verified = spawnSync(
      process.execPath,
      [verifier, receiptFile, logFile, signer],
      { encoding: "utf8", timeout: 7000 },
    );
    assert.equal(verified.status, result.exit, "Separate verifier exit");
    assert.equal(
      JSON.parse(verified.stdout).verified,
      true,
      "Separate verifier checks receipt and log digest",
    );
    verifiedReceipts.push({
      receipt: { ...receipt, public_key: signer },
      combined_output: result.output.toString("utf8"),
    });
    report.receipts.push({
      exit_code: stored.exit_code,
      independently_verified: true,
    });
    report.stage = "await_completion";
  };
  const prompt = `Use groupbot_collaborate for these operations in this order. Task ID is ${task.id}. First call claim_task with arguments task_id. Then call register_artifact with arguments task_id, kind source, title Receipt fixture, summary Local committed test fixture, version git:${commit}. Then call update_task with arguments task_id, action complete, and note Observed independent Go test receipt. Whenever update_task returns task_verified_artifact_required, call update_task again with the same arguments and a new tool call. An independent Owner will attach receipts between attempts. Expect the first two attempts to be denied. Stop after a successful update_task and reply only DONE.`;
  report.stage = "model_run";
  const sent = await api(chat + "/messages", {
    body: { content: prompt, mentions: [agent.id] },
    key: "task-evidence",
    status: 202,
  });
  const run = sent.run;
  const settled = await poll(async () => {
    const item = await api("/runs/" + run.id);
    return ["queued", "running"].includes(item.status) ? null : item;
  }, 155000);
  report.run_status = settled.status;
  report.run_error = settled.error_code;
  const audit = (await api(groupPath + "/native-collaboration-audit")).items;
  report.tool_audit = audit
    .filter((x) => x.run_id === run.id)
    .map((x) => ({ operation: x.operation, outcome: x.outcome }));
  assert.equal(settled.status, "completed", "Run completed");
  assert.ok(
    artifact && artifact.source_run_id === run.id,
    "Artifact from executing Run",
  );
  assert.deepEqual(
    report.receipts.map((r) => r.exit_code),
    [1, 0],
    "Both receipts imported",
  );
  report.task_status = (await taskState()).status;
  assert.equal(
    report.task_status,
    "completed",
    "Task completed after passing receipt",
  );
  assert.equal((await taskState()).completion_run_id, run.id);
  assert.deepEqual(
    report.tool_audit
      .filter((e) => e.operation === "update_task")
      .map((e) => e.outcome),
    ["refused", "refused", "succeeded"],
  );
  assert.equal((await jobs()).length, 0, "No successor before Owner approval");
  const approved = await attemptApproval(artifact, 200);
  report.artifact_status = approved.status;
  const queued = await jobs();
  assert.equal(queued.length, 1, "One successor after approval");
  assert.equal(queued[0].task_id, next.id, "Correct successor");
  assert.equal(queued[0].status, "queued");
  assert.equal(queued[0].attempt, 0);
  report.successor = { status: queued[0].status, attempt: queued[0].attempt };
  assert.equal(report.artifact_status, "approved");
  assert.ok(
    report.requests.every(
      (row) => row.http_status === 200 && row.response_model === "group/dsv41",
    ),
  );
  assert.ok(!report.observer_failure);
  assert.equal(
    Math.max(...report.requests.map((row) => row.evidence_denials)),
    2,
  );
  report.pinned_test_runner_public_key = signer;
  report.receipt_evidence = verifiedReceipts;
  report.stage = "passed";
} catch (error) {
  report.failure =
    error.name === "AssertionError"
      ? { kind: error.name, check: error.message.split("\n")[0] }
      : { kind: error.name };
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
