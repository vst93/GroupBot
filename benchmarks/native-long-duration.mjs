#!/usr/bin/env node

import assert from "node:assert/strict";
import { execFileSync, spawn } from "node:child_process";
import { randomBytes } from "node:crypto";
import fs from "node:fs/promises";
import http from "node:http";
import os from "node:os";
import { join, resolve } from "node:path";
import { setTimeout as sleep } from "node:timers/promises";
import { parseArgs } from "node:util";

const HOURS_24 = 24 * 60 * 60;
const HOURS_72 = 72 * 60 * 60;

const { values: args, tokens } = parseArgs({
  options: {
    mode: { type: "string", default: "idle" },
    groupbot: { type: "string" },
    pi: { type: "string" },
    groups: { type: "string", default: "10" },
    "duration-seconds": { type: "string" },
    "poll-seconds": { type: "string", default: "60" },
    "allow-short-run": { type: "boolean", default: false },
    "authorize-long-duration": { type: "boolean", default: false },
    "authorize-real-model": { type: "boolean", default: false },
    report: { type: "string" },
    help: { type: "boolean", short: "h", default: false },
  },
  tokens: true,
});

const usage = `Usage:
  node benchmarks/native-long-duration.mjs --mode idle \
    --pi /path/to/pi --groupbot /path/to/groupbot [--report report.json]

Modes:
  idle       Run the real 24-hour no-event observation. No model credential is
             needed; a local observer records any unexpected model request.
  autonomy   Fail closed with a qualification report until the normal Owner
             policy entry, bounded Goal/Task work and model gates are prepared.
             This mode never starts a model request.

Options:
  --duration-seconds N   Override the duration only with --allow-short-run.
                         A short run is engineering evidence, never acceptance.
  --groups N             Idle groups (default: 10).
  --poll-seconds N       State/request poll interval (default: 60).
  --report PATH          Write the redacted JSON report to PATH.
  --authorize-long-duration Required acknowledgement before a full 24h idle run;
                         short self-checks do not need this flag.
  --authorize-real-model Required acknowledgement for a future autonomy run;
                         it does not enable the Owner policy or override product gates.
`;

function printHelp() {
  process.stdout.write(usage);
}

if (args.help) {
  printHelp();
  process.exit(0);
}

if (tokens.some((token) => token.kind === "option-unknown")) {
  throw new Error("unknown option; use --help");
}

function integerOption(name, fallback) {
  const raw = args[name];
  if (raw === undefined) return fallback;
  const value = Number(raw);
  if (!Number.isInteger(value) || value < 1) {
    throw new Error(`${name} must be a positive integer`);
  }
  return value;
}

const mode = args.mode;
const groupCount = integerOption("groups", 10);
const pollSeconds = integerOption("poll-seconds", 60);
const requestedDuration = integerOption(
  "duration-seconds",
  mode === "idle" ? HOURS_24 : HOURS_72,
);
const shortRun =
  mode === "idle"
    ? requestedDuration !== HOURS_24
    : requestedDuration !== HOURS_72;

if (!new Set(["idle", "autonomy"]).has(mode)) {
  throw new Error("--mode must be idle or autonomy");
}
if (shortRun && !args["allow-short-run"]) {
  throw new Error(
    "duration override requires --allow-short-run; short runs cannot qualify acceptance",
  );
}
if (mode === "autonomy" && requestedDuration !== HOURS_72) {
  throw new Error(
    "autonomy mode requires the 72-hour duration unless it is an explicit short self-check",
  );
}

const reportPath = args.report ? resolve(args.report) : "";
const startedAt = new Date().toISOString();
const report = {
  started_at: startedAt,
  mode,
  requested_duration_seconds: requestedDuration,
  acceptance_eligible: false,
  formal_acceptance_status: "candidate_evidence_only",
};

async function saveReport() {
  if (reportPath) {
    await fs.mkdir(resolve(reportPath, ".."), { recursive: true });
    await fs.writeFile(reportPath, JSON.stringify(report, null, 2) + "\n", {
      mode: 0o600,
    });
  }
  process.stdout.write(JSON.stringify(report) + "\n");
}

async function supervisorPreflight() {
  const result = {
    platform: process.platform,
    arch: process.arch,
    cgroup_v2: false,
    user_systemd: false,
  };
  if (process.platform === "linux") {
    try {
      await fs.access("/sys/fs/cgroup/cgroup.controllers");
      result.cgroup_v2 = true;
    } catch {}
    try {
      execFileSync("systemctl", ["--user", "show-environment"], {
        stdio: "ignore",
        timeout: 6000,
      });
      result.user_systemd = true;
    } catch {}
  }
  return result;
}

function missingBenchmarkCredentials() {
  return [
    "GROUPBOT_BENCHMARK_GATEWAY_KEY",
    "GROUPBOT_GATEWAY_KEY",
    "GROUPBOT_TEST_PROVIDER",
    "GROUPBOT_NATIVE_CHAT_TEST",
  ].filter((name) => !process.env[name]);
}

if (mode === "autonomy") {
  report.phase = "blocked_before_start";
  report.capability_gap =
    "the runner does not automatically enable the Owner native-autonomy policy or manufacture a bounded Goal/Task workload; an external owner-event loop would not prove product autonomy";
  report.policy_entry =
    "GET/PATCH /api/v1/groups/{id}/native-autonomy; disabled by default and requires Owner revision CAS";
  report.required_product_evidence = [
    "Owner-enabled native-autonomy policy through the normal product entry",
    "authorized native background dispatch for a bounded Goal/Task workload",
    "supervisor ownership and release evidence on the qualified host",
    "real-model request authorization and usage/cost observation",
    "durable fault injection and reconciliation without uncertain replay",
  ];
  report.native_policy_auto_enabled = false;
  report.real_model_authorization_flag = Boolean(args["authorize-real-model"]);
  report.missing_benchmark_credentials = missingBenchmarkCredentials();
  report.acceptance_eligible = false;
  await saveReport();
  process.exitCode = 2;
} else if (!shortRun && !args["authorize-long-duration"]) {
  report.phase = "blocked_before_start";
  report.capability_gap =
    "full 24-hour idle observation requires explicit long-duration authorization; short self-checks remain available with --allow-short-run";
  report.authorization_required = "--authorize-long-duration";
  report.acceptance_eligible = false;
  report.missing_benchmark_credentials = missingBenchmarkCredentials();
  await saveReport();
  process.exitCode = 2;
} else {
  if (!args.groupbot || !args.pi) {
    throw new Error("idle mode requires --groupbot and --pi");
  }

  const binary = resolve(args.groupbot);
  const pi = resolve(args.pi);
  const host = await supervisorPreflight();
  report.host = host;
  report.group_count = groupCount;
  report.poll_seconds = pollSeconds;
  report.short_run = shortRun;
  report.model_requests = 0;
  report.request_observer = "local redacted relay; no upstream gateway";
  report.groups = [];
  report.checkpoints = [];
  report.missing_benchmark_credentials = missingBenchmarkCredentials();

  const root = await fs.mkdtemp(join(os.tmpdir(), "groupbot-long-duration-"));
  const data = join(root, "data");
  const profile = join(root, "profile");
  const workspace = join(root, "workspace");
  const env = {
    ...process.env,
    GROUPBOT_LISTEN: "127.0.0.1:0",
    PI_OFFLINE: "1",
  };
  delete env.GROUPBOT_BENCHMARK_GATEWAY_KEY;
  delete env.GROUPBOT_GATEWAY_KEY;
  let service;
  let relay;
  let address;
  let serviceLog = "";
  const observerRequests = [];

  const stopService = async () => {
    if (!service || service.exitCode !== null || service.signalCode !== null)
      return;
    await new Promise((resolveStop) => {
      const timer = setTimeout(() => {
        if (service.exitCode === null && service.signalCode === null)
          service.kill("SIGKILL");
      }, 6500);
      service.once("exit", () => {
        clearTimeout(timer);
        resolveStop();
      });
      service.kill("SIGTERM");
    });
  };

  const poll = async (read, timeoutMs) => {
    const deadline = Date.now() + timeoutMs;
    while (Date.now() < deadline) {
      const value = await read();
      if (value) return value;
      await sleep(100);
    }
    throw new Error("poll_timeout");
  };

  try {
    if (process.platform !== "linux") {
      throw new Error(
        "the long-duration native runner currently requires Linux",
      );
    }
    if (!host.cgroup_v2) {
      throw new Error("cgroup v2 is unavailable");
    }
    await Promise.all([
      fs.mkdir(profile),
      fs.mkdir(workspace),
      new Promise((resolveListen) => {
        relay = http.createServer(async (request, response) => {
          if (
            request.method !== "POST" ||
            request.url !== "/v1/chat/completions"
          ) {
            response.writeHead(404).end();
            return;
          }
          const chunks = [];
          for await (const chunk of request) chunks.push(chunk);
          const body = Buffer.concat(chunks);
          let model = null;
          try {
            model = JSON.parse(body).model ?? null;
          } catch {}
          observerRequests.push({
            at: new Date().toISOString(),
            model,
            body_bytes: body.length,
          });
          report.model_requests = observerRequests.length;
          response.writeHead(409, { "Content-Type": "application/json" });
          response.end(
            JSON.stringify({ error: "idle_observer_rejects_model_call" }),
          );
        });
        relay.listen(0, "127.0.0.1", resolveListen);
      }),
    ]);

    const relayAddress = relay.address();
    assert.ok(relayAddress && typeof relayAddress === "object");
    const relayURL = `http://127.0.0.1:${relayAddress.port}/v1`;
    execFileSync(binary, ["init", "--data-dir", data], {
      env,
      stdio: "ignore",
    });
    const settings = {
      defaultProvider: "idle_observer",
      defaultModel: "group/dsv41",
      defaultTools: [],
      cacheWarming: "off",
      compaction: { enabled: false },
      retry: { enabled: false, provider: { timeoutMs: 35000, maxRetries: 0 } },
    };
    const models = {
      providers: {
        idle_observer: {
          baseUrl: relayURL,
          api: "openai-completions",
          apiKey: "observer-only",
          models: [{ id: "group/dsv41", maxTokens: 256, contextWindow: 32768 }],
        },
      },
    };
    await fs.writeFile(
      join(profile, "settings.json"),
      JSON.stringify(settings),
      { mode: 0o600 },
    );
    await fs.writeFile(join(profile, "models.json"), JSON.stringify(models), {
      mode: 0o600,
    });

    const ownerToken = (
      await fs.readFile(join(data, "owner.token"), "utf8")
    ).trim();
    service = spawn(binary, ["serve", "--data-dir", data], {
      env,
      cwd: root,
      stdio: ["ignore", "ignore", "pipe"],
    });
    service.stderr.on("data", (chunk) => {
      serviceLog = (serviceLog + chunk).slice(-12000);
    });
    address = await poll(
      () =>
        serviceLog.match(
          /groupbot listening.*?address=(127\.0\.0\.1:\d+)/,
        )?.[1],
      10000,
    );

    async function api(path, { method = "GET", body, status = 200 } = {}) {
      const response = await fetch(`http://${address}/api/v1${path}`, {
        method,
        signal: AbortSignal.timeout(12000),
        headers: {
          Authorization: `Bearer ${ownerToken}`,
          "Content-Type": "application/json",
        },
        body: body === undefined ? undefined : JSON.stringify(body),
      });
      assert.equal(
        response.status,
        status,
        `${method} ${path} returned ${response.status}`,
      );
      return response.json();
    }
    const post = (path, body, status = 201) =>
      api(path, { method: "POST", body, status });
    const patch = (path, body, status = 200) =>
      api(path, { method: "PATCH", body, status });

    const status = await api("/status");
    assert.equal(status.native_chat_ready, true);
    const binding = await post("/profiles", {
      name: "Long-duration idle observer",
      binary_path: pi,
      cwd: workspace,
      agent_dir: profile,
      trust_mode: "personal_trusted_local",
      trust_acknowledged: true,
      max_run_seconds: 45,
    });

    for (let index = 0; index < groupCount; index += 1) {
      const agent = await post("/agents", {
        name: `idle-member-${index + 1}`,
        runtime: "pi-native",
        profile_id: binding.id,
        profile_generation: 1,
      });
      const group = await post("/groups", {
        name: `Long-duration idle group ${index + 1}`,
        native: true,
        member_ids: [agent.id],
      });
      await patch(`/agents/${agent.id}/drive`, {
        expected_revision: 0,
        initiative_level: 3,
        focus: "idle qualification observation",
        enabled: true,
      });
      report.groups.push({
        id: group.id,
        agent_id: agent.id,
        drive_enabled: true,
      });
    }

    report.phase = "observing";
    const observationStarted = Date.now();
    const endAt = observationStarted + requestedDuration * 1000;
    while (Date.now() < endAt) {
      const current = await api("/status");
      assert.equal(current.native_chat_ready, true);
      for (const group of report.groups) {
        const control = await api(`/groups/${group.id}/control`);
        assert.equal(control.execution_state, "running");
        const drive = await api(`/agents/${group.agent_id}/drive`);
        assert.equal(drive.enabled, true);
      }
      report.checkpoints.push({
        at: new Date().toISOString(),
        elapsed_seconds: Math.round((Date.now() - observationStarted) / 1000),
        model_requests: observerRequests.length,
        native_chat_ready: true,
      });
      if (observerRequests.length > 0) {
        throw new Error("unexpected_model_request_during_idle");
      }
      await sleep(
        Math.min(pollSeconds * 1000, Math.max(100, endAt - Date.now())),
      );
    }
    report.observed_duration_seconds = Math.round(
      (Date.now() - observationStarted) / 1000,
    );
    report.model_requests = observerRequests.length;
    report.observer_requests = observerRequests;
    report.phase = "passed";
    report.result = shortRun
      ? "engineering_short_idle_passed"
      : "idle_zero_model_requests";
    report.acceptance_eligible =
      !shortRun &&
      requestedDuration === HOURS_24 &&
      groupCount === 10 &&
      host.user_systemd &&
      observerRequests.length === 0;
  } catch (error) {
    report.phase = "failed";
    report.failure = {
      kind: error.name,
      check:
        error.name === "AssertionError"
          ? error.message.split("\n")[0]
          : error.message,
    };
    report.observer_requests = observerRequests;
    process.exitCode = 1;
  } finally {
    await stopService();
    relay?.closeAllConnections();
    relay?.close();
    await fs.rm(root, { recursive: true, force: true });
    await saveReport();
  }
}
