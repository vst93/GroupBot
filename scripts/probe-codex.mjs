// Read-only App Server handshake/schema probe; never starts a model turn.
import { spawn, execFileSync } from "node:child_process";
import { mkdir, mkdtemp, readFile, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { createInterface } from "node:readline";
import assert from "node:assert/strict";

const root = await mkdtemp(join(tmpdir(), "groupbot-codex-probe-"));
let child;
try {
  const version = execFileSync("codex", ["--version"], {
    encoding: "utf8",
    timeout: 10000,
  }).trim();
  execFileSync(
    "codex",
    ["app-server", "generate-json-schema", "--experimental", "--out", root],
    { timeout: 10000 },
  );
  const schema = async (name) =>
    JSON.parse(await readFile(join(root, "v2", `${name}.json`), "utf8"));
  const start = await schema("ThreadStartParams");
  const resume = await schema("ThreadResumeParams");
  const codexHome = join(root, "codex-home");
  await mkdir(codexHome, { mode: 0o700 });
  const interrupt = await schema("TurnInterruptParams");
  child = spawn(
    "codex",
    ["-c", "mcp_servers={}", "app-server", "--listen", "stdio://"],
    {
      cwd: root,
      env: { ...process.env, CODEX_HOME: codexHome },
      stdio: ["pipe", "pipe", "pipe"],
    },
  );
  let stderrBytes = 0;
  child.stderr.on("data", (chunk) => {
    stderrBytes += chunk.length;
  });
  const pending = new Map();
  let seq = 0;
  const fail = (error) => {
    for (const p of pending.values()) p.reject(error);
    pending.clear();
  };
  child.on("error", fail);
  child.on("exit", (code) => fail(new Error(`App Server exited (${code})`)));
  createInterface({ input: child.stdout }).on("line", (line) => {
    try {
      const message = JSON.parse(line);
      const p = pending.get(message.id);
      if (p) {
        pending.delete(message.id);
        p.resolve(message);
      }
    } catch {
      fail(new Error("invalid App Server JSON frame"));
    }
  });
  const request = (method, params) =>
    new Promise((resolve, reject) => {
      const id = ++seq;
      const timer = setTimeout(() => {
        pending.delete(id);
        reject(new Error(`${method} timeout`));
      }, 10000);
      pending.set(id, {
        resolve: (value) => {
          clearTimeout(timer);
          resolve(value);
        },
        reject: (error) => {
          clearTimeout(timer);
          reject(error);
        },
      });
      child.stdin.write(`${JSON.stringify({ id, method, params })}\n`);
    });
  const init = await request("initialize", {
    clientInfo: { name: "groupbot_probe", version: "0.0.0" },
    capabilities: { experimentalApi: true },
  });
  assert.ok(init.result, "initialize failed");
  child.stdin.write(
    `${JSON.stringify({ method: "initialized", params: {} })}\n`,
  );
  const profiles = await request("permissionProfile/list", {
    cwd: root,
    limit: 20,
  });
  const readOnlyProfile = profiles.result?.data?.find(
    (profile) => profile.id === ":read-only" && profile.allowed === true,
  );
  assert.ok(readOnlyProfile, "Codex read-only permission profile unavailable");
  const threadStart = await request("thread/start", {
    cwd: root,
    ephemeral: true,
    baseInstructions: "Probe-only. No model turn will be started.",
    permissions: ":read-only",
    runtimeWorkspaceRoots: [root],
    approvalPolicy: "never",
    dynamicTools: [
      {
        type: "function",
        name: "groupbot_probe",
        description: "Probe-only no-op capability; no model turn will run.",
        inputSchema: {
          type: "object",
          properties: {},
          additionalProperties: false,
        },
      },
    ],
    config: { mcp_servers: {} },
  });
  assert.ok(
    threadStart.result?.thread?.id,
    `ephemeral read-only thread did not start: ${JSON.stringify(threadStart)}`,
  );
  assert.equal(
    threadStart.result.sandbox?.type,
    "readOnly",
    "read-only sandbox was not applied",
  );
  assert.equal(
    threadStart.result.sandbox?.networkAccess,
    false,
    "thread unexpectedly has network access",
  );
  assert.equal(
    threadStart.result.approvalPolicy,
    "never",
    "unexpected approval policy",
  );
  assert.equal(
    threadStart.result.activePermissionProfile?.id,
    ":read-only",
    "read-only permission profile was not applied",
  );
  assert.deepEqual(
    threadStart.result.runtimeWorkspaceRoots,
    [root],
    "thread workspace roots were not restricted",
  );
  const cancel = await request("turn/interrupt", {
    threadId: threadStart.result.thread.id,
    turnId: "groupbot-probe-nonexistent",
  });
  assert.ok(cancel.error, "nonexistent turn should fail");
  assert.notEqual(cancel.error.code, -32601, "turn/interrupt not recognized");
  console.log(
    JSON.stringify(
      {
        version,
        handshake: "passed",
        ephemeralThreadStart: "passed",
        appliedPolicy: threadStart.result.sandbox,
        activePermissionProfile: threadStart.result.activePermissionProfile,
        runtimeWorkspaceRoots: threadStart.result.runtimeWorkspaceRoots,
        dynamicToolRegistrationAccepted: true,
        modelRequests: 0,
        interruptUnknownThread: "recognized-and-rejected",
        schema: {
          resume: resume.required.includes("threadId"),
          interrupt: interrupt.required.includes("turnId"),
          sandbox: Boolean(start.properties.sandbox),
          approvals: Boolean(start.properties.approvalPolicy),
          dynamicTools: Boolean(start.properties.dynamicTools),
          mcpConfiguration: Boolean(start.properties.config),
        },
        stderrBytes,
        limits: [
          "The server accepted the :read-only permission profile, read-only/no-network sandbox, scoped runtimeWorkspaceRoots, and a dynamic tool declaration, but no model turn ran to exercise them.",
          "Ephemeral thread start does not verify persisted resume; real turn cancellation and usage still need an authorized model run.",
          "App Server protocol is experimental; adapter must pin/probe the deployed version.",
        ],
      },
      null,
      2,
    ),
  );
} finally {
  if (child && child.exitCode === null && child.signalCode === null) {
    const exited = new Promise((resolve) => child.once("exit", resolve));
    child.kill("SIGTERM");
    const timer = setTimeout(() => child.kill("SIGKILL"), 2000);
    await exited;
    clearTimeout(timer);
  }
  await rm(root, { recursive: true, force: true });
}
