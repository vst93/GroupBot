import assert from "node:assert/strict";
import { execFileSync, spawn } from "node:child_process";
import { once } from "node:events";
import { mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { createServer } from "node:http";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";

const binary = resolve(process.argv[2] ?? ".tmp/groupbot");
const tempRoot = await mkdtemp(join(tmpdir(), "groupbot-server-smoke-"));
const root = join(tempRoot, "server");
const children = [];
const checks = [];
let token;
const withPi = process.argv.includes("--pi");
const providerKey = "local-smoke-credential-no-remote-access";
const providerRequests = [];
let provider;
let workspaceRoot;
let backupArchive;
let restoredRoot;
let nativeConversation;
let nativeAgent;
let nativeFirst;
let mockAgentID;
let holdEntered;
let holdSignal = new Promise((resolve) => {
  holdEntered = resolve;
});

try {
  const initialized = execFileSync(
    binary,
    ["init", "--legacy", "--data-dir", root],
    {
      encoding: "utf8",
      timeout: 10000,
    },
  );
  token = (await readFile(join(root, "owner.token"), "utf8")).trim();
  assert.equal(token.length, 64);
  assert.ok(!initialized.includes(token));
  const config = JSON.parse(await readFile(join(root, "config.json"), "utf8"));
  config.listen = "127.0.0.1:0";
  if (withPi) {
    provider = createServer(async (req, res) => {
      let body = "";
      for await (const part of req) body += part;
      const payload = JSON.parse(body);
      providerRequests.push(payload);
      assert.equal(req.headers.authorization, `Bearer ${providerKey}`);
      const hasTools = Array.isArray(payload.tools);
      if (hasTools) {
        const names = payload.tools
          .map((tool) => tool.function?.name ?? tool.name)
          .sort();
        assert.ok(
          JSON.stringify(names) ===
            JSON.stringify([
              "memory_propose",
              "memory_read",
              "memory_revise",
              "memory_search",
              "read_message",
              "search_messages",
            ]) ||
            JSON.stringify(names) ===
              JSON.stringify([
                "claim_task",
                "create_task",
                "get_group_state",
                "list_tasks",
                "memory_propose",
                "memory_read",
                "memory_revise",
                "memory_search",
                "read_message",
                "register_artifact",
                "request_approval",
                "search_messages",
                "send_message",
                "update_task",
                "write_resource",
              ]),
        );
      } else assert.equal(payload.tools, undefined);
      res.writeHead(200, { "content-type": "text/event-stream" });
      res.flushHeaders();
      if (JSON.stringify(payload.messages.at(-1)).includes("Hold this run")) {
        holdEntered();
        return;
      }
      const latestUser = [...(payload.messages ?? [])]
        .reverse()
        .find((message) => message.role === "user")?.content;
      const hasToolResult = payload.messages?.at(-1)?.role === "tool";
      const latestUserText =
        typeof latestUser === "string"
          ? latestUser
          : JSON.stringify(latestUser);
      let requestedTool;
      if (latestUserText && !hasToolResult) {
        if (latestUserText.includes("TOOL_HANDOFF"))
          requestedTool = {
            name: "send_message",
            arguments: {
              agent_id: mockAgentID,
              content: "Review the durable handoff",
              key: "smoke-review",
            },
          };
        else {
          const claim = latestUserText.match(/CLAIM_TASK:([a-f0-9-]+)/);
          const write = latestUserText.match(/WRITE_TASK:([a-f0-9-]+)/);
          const complete = latestUserText.match(/COMPLETE_TASK:([a-f0-9-]+)/);
          if (claim)
            requestedTool = {
              name: "claim_task",
              arguments: { task_id: claim[1] },
            };
          else if (write)
            requestedTool = {
              name: "write_resource",
              arguments: {
                task_id: write[1],
                content: "durable workspace content",
              },
            };
          else if (complete)
            requestedTool = {
              name: "update_task",
              arguments: {
                task_id: complete[1],
                action: "complete",
                note: "local provider requested and observed the committed write",
              },
            };
        }
      }
      if (requestedTool) {
        const argumentsText = JSON.stringify(requestedTool.arguments);
        res.write(
          `data: ${JSON.stringify({ id: "smoke-tool", choices: [{ index: 0, delta: { tool_calls: [{ index: 0, id: "smoke-call", type: "function", function: { name: requestedTool.name, arguments: argumentsText } }] }, finish_reason: null }] })}\n\n`,
        );
        res.end(
          'data: {"id":"smoke-tool","choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":20,"completion_tokens":4,"prompt_tokens_details":{"cached_tokens":3}}}\n\ndata: [DONE]\n\n',
        );
        return;
      }
      res.write(
        'data: {"id":"smoke","choices":[{"index":0,"delta":{"content":"Pi smoke reply"},"finish_reason":null}]}\n\n',
      );
      res.end(
        'data: {"id":"smoke","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":20,"completion_tokens":4,"prompt_tokens_details":{"cached_tokens":3}}}\n\ndata: [DONE]\n\n',
      );
    });
    provider.listen(0, "127.0.0.1");
    await once(provider, "listening");
    config.pi_worker = resolve("workers/pi/dist/worker.js");
    config.models = [
      {
        id: "smoke",
        name: "Local Pi smoke",
        provider: "groupbot-local",
        model: "local-model",
        api: "openai-completions",
        base_url: `http://127.0.0.1:${provider.address().port}/v1`,
        api_key_env: "GROUPBOT_MODEL_SMOKE",
        context_window: 16384,
        max_output_tokens: 128,
        timeout_ms: 10000,
        max_requests_per_run: 2,
      },
    ];
  }

  await writeFile(join(root, "config.json"), `${JSON.stringify(config)}\n`, {
    mode: 0o600,
  });
  checks.push("private init without credential output");

  async function start(dataRoot = root) {
    const child = spawn(binary, ["serve", "--data-dir", dataRoot], {
      stdio: ["ignore", "pipe", "pipe"],
      env: { ...process.env, GROUPBOT_MODEL_SMOKE: providerKey },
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
    if (process.platform === "win32") {
      // Node emulates SIGTERM with TerminateProcess on Windows.
      assert.ok(signal === "SIGTERM" || code === 1);
    } else {
      assert.equal(code, 0);
      assert.equal(signal, null);
    }
    assert.ok(!entry.output.includes(token));
    assert.ok(!entry.output.includes(providerKey));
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
  async function waitCompleted(server, conversation, run) {
    const response = await fetch(
      `${server.url}/api/v1/conversations/${conversation}/events`,
      {
        headers: {
          Authorization: `Bearer ${token}`,
          Accept: "text/event-stream",
        },
        signal: AbortSignal.timeout(15000),
      },
    );
    assert.equal(response.status, 200);
    const reader = response.body.getReader();
    const decoder = new TextDecoder();
    let pending = "";
    let finished = false;
    try {
      while (!finished) {
        const { value, done } = await reader.read();
        assert.equal(done, false);
        pending += decoder.decode(value, { stream: true });
        let end;
        while ((end = pending.indexOf("\n")) >= 0) {
          const line = pending.slice(0, end);
          pending = pending.slice(end + 1);
          if (!line.startsWith("data: ")) continue;
          const event = JSON.parse(line.slice(6));
          if (event.data.id !== run.id) continue;
          assert.notEqual(event.type, "run.failed", JSON.stringify(event.data));
          assert.notEqual(
            event.type,
            "run.interrupted",
            `unexpected interrupted Run: ${JSON.stringify(event.data)}\n${server.output}`,
          );
          if (event.type === "run.completed") finished = true;
        }
      }
    } finally {
      await reader.cancel();
    }
  }
  async function waitNative(
    server,
    conversation,
    run,
    multiplier = 1,
    dataRoot = root,
  ) {
    await waitCompleted(server, conversation, run);
    const usage = await request(server, "GET", `/api/v1/runs/${run.id}/usage`);
    assert.equal(usage.body.source, "provider-stream");
    assert.equal(usage.body.input_tokens, 20 * multiplier);
    assert.equal(usage.body.cached_input_tokens, 3 * multiplier);
    assert.equal(usage.body.cost_usd, null);
    return JSON.parse(
      await readFile(
        join(
          dataRoot,
          "runtimes",
          "pi",
          run.session_id,
          `${run.id}.receipt.json`,
        ),
        "utf8",
      ),
    );
  }
  async function nativeTurn(
    server,
    conversation,
    key,
    content,
    multiplier = 1,
    dataRoot = root,
  ) {
    const sent = await request(
      server,
      "POST",
      `/api/v1/conversations/${conversation}/messages`,
      { content },
      key,
    );
    assert.equal(sent.status, 202);
    const receipt = await waitNative(
      server,
      conversation,
      sent.body.run,
      multiplier,
      dataRoot,
    );
    return { run: sent.body.run, receipt };
  }
  const server = await start();
  assert.equal((await fetch(server.url + "/healthz")).status, 200);
  assert.equal((await fetch(server.url + "/api/v1/agents")).status, 401);
  const page = await fetch(server.url + "/");
  assert.equal(page.status, 200);
  const asset = (await page.text()).match(/src="(\/assets\/[^"/]+\.js)"/);
  assert.ok(asset);
  assert.equal((await fetch(server.url + asset[1])).status, 200);
  const service = await request(server, "GET", "/api/v1/status");
  assert.equal(service.status, 200);
  assert.equal(service.body.native_chat_ready, false);
  assert.equal(
    service.body.native_chat_unavailable_reason,
    ["linux", "darwin", "win32"].includes(process.platform)
      ? "native_chat_unavailable"
      : "native_platform_unsupported",
  );
  checks.push(
    "embedded Web shell and asset, authenticated execution capability",
  );
  const agent = await request(server, "POST", "/api/v1/agents", {
    name: "Smoke Agent",
    runtime: "mock",
  });
  assert.equal(agent.status, 201);
  mockAgentID = agent.body.id;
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
  if (withPi) {
    const models = await request(server, "GET", "/api/v1/models");
    assert.equal(models.body.items[0].configured, true);
    assert.ok(!JSON.stringify(models).includes(providerKey));
    const agent = await request(server, "POST", "/api/v1/agents", {
      name: "Pi smoke",
      runtime: "pi",
      model_id: "smoke",
    });
    assert.equal(agent.status, 201);
    const chat = await request(server, "POST", "/api/v1/conversations", {
      agent_id: agent.body.id,
    });
    assert.equal(chat.status, 201);
    nativeConversation = chat.body.id;
    nativeAgent = agent.body.id;
    nativeFirst = await nativeTurn(
      server,
      nativeConversation,
      "native-1",
      "First persisted native message",
    );
    assert.equal(nativeFirst.receipt.result.receipt.restored, false);
    checks.push(
      "Go API to real Pi SDK to local HTTP provider, including usage and durable receipt",
    );
  }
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
  if (withPi) {
    const second = await nativeTurn(
      restarted,
      nativeConversation,
      "native-2",
      "Second native message",
    );
    assert.equal(second.receipt.result.receipt.restored, true);
    assert.equal(providerRequests.length, 2);
    assert.ok(
      JSON.stringify(providerRequests[1]).includes(
        "First persisted native message",
      ),
    );
    checks.push("native Session restore after full Go service restart");
    const held = await request(
      restarted,
      "POST",
      `/api/v1/conversations/${nativeConversation}/messages`,
      { content: "Hold this run" },
      "native-held",
    );
    assert.equal(held.status, 202);
    const timeout = new Promise((_, reject) => {
      const timer = setTimeout(
        () => reject(new Error("held provider did not start")),
        15000,
      );
      timer.unref();
    });
    await Promise.race([holdSignal, timeout]);
    const queued = await request(
      restarted,
      "POST",
      `/api/v1/conversations/${nativeConversation}/messages`,
      { content: "Continue only after acknowledgement" },
      "native-queued",
    );
    assert.equal(queued.status, 202);
    restarted.child.kill("SIGKILL");
    assert.equal((await restarted.exited)[1], "SIGKILL");
    const recovered = await start();
    const interrupted = await request(
      recovered,
      "GET",
      `/api/v1/runs/${held.body.run.id}`,
    );
    assert.equal(interrupted.body.status, "interrupted");
    const waiting = await request(
      recovered,
      "GET",
      `/api/v1/runs/${queued.body.run.id}`,
    );
    assert.equal(waiting.body.status, "queued");
    assert.equal(providerRequests.length, 3);
    const acknowledged = await request(
      recovered,
      "POST",
      `/api/v1/runs/${held.body.run.id}/cancel`,
    );
    assert.equal(acknowledged.body.status, "cancelled");
    const resumed = await waitNative(
      recovered,
      nativeConversation,
      queued.body.run,
    );
    assert.equal(resumed.result.receipt.restored, true);
    const recoveredNative = await readFile(
      join(
        root,
        "runtimes",
        "pi",
        queued.body.run.session_id,
        resumed.result.receipt.native_file,
      ),
      "utf8",
    );
    const recoveredEntries = recoveredNative
      .trim()
      .split("\n")
      .map((line) => JSON.parse(line));
    assert.ok(
      !recoveredEntries.some(
        (entry) =>
          entry.type === "message" &&
          entry.message.role === "assistant" &&
          ["aborted", "error"].includes(entry.message.stopReason),
      ),
    );
    assert.equal(providerRequests.length, 4);
    const group = await request(recovered, "POST", "/api/v1/groups", {
      name: "Native team",
      member_ids: [nativeAgent, agent.body.id],
    });
    assert.equal(group.status, 201);
    const main = await nativeTurn(
      recovered,
      group.body.main_conversation_id,
      "group-first",
      "GROUP_MAIN_CANARY",
    );
    assert.notEqual(main.run.session_id, nativeFirst.run.session_id);
    assert.equal(main.receipt.result.receipt.restored, false);
    assert.ok(
      !JSON.stringify(providerRequests[4]).includes(
        "First persisted native message",
      ),
    );
    const peer = await request(
      recovered,
      "POST",
      `/api/v1/conversations/${group.body.main_conversation_id}/messages`,
      { content: "PEER_CONTEXT", mentions: [agent.body.id] },
      "group-peer",
    );
    assert.equal(peer.status, 202);
    assert.equal(peer.body.runs.length, 1);
    assert.equal(peer.body.run.agent_id, agent.body.id);
    await waitCompleted(
      recovered,
      group.body.main_conversation_id,
      peer.body.run,
    );
    const incremental = await nativeTurn(
      recovered,
      group.body.main_conversation_id,
      "group-next",
      "Continue with the new peer context",
    );
    assert.equal(incremental.receipt.result.receipt.restored, true);
    const groupPayload = JSON.stringify(providerRequests[5]);
    assert.ok(groupPayload.includes("PEER_CONTEXT"));
    assert.equal(groupPayload.split("GROUP_MAIN_CANARY").length - 1, 1);
    const thread = await request(
      recovered,
      "POST",
      `/api/v1/groups/${group.body.id}/conversations`,
      { title: "Isolated discussion" },
    );
    assert.equal(thread.status, 201);
    const isolated = await nativeTurn(
      recovered,
      thread.body.id,
      "thread-first",
      "THREAD_ONLY",
    );
    assert.notEqual(isolated.run.session_id, main.run.session_id);
    const threadPayload = JSON.stringify(providerRequests[6]);
    assert.ok(threadPayload.includes("THREAD_ONLY"));
    assert.ok(!threadPayload.includes("GROUP_MAIN_CANARY"));
    assert.ok(!threadPayload.includes("First persisted native message"));
    assert.equal(providerRequests.length, 7);
    const handed = await request(
      recovered,
      "POST",
      `/api/v1/conversations/${group.body.main_conversation_id}/messages`,
      { content: "TOOL_HANDOFF", mentions: [nativeAgent] },
      "tool-handoff",
    );
    assert.equal(handed.status, 202);
    await waitNative(
      recovered,
      group.body.main_conversation_id,
      handed.body.run,
      2,
    );
    const eventPage = await request(
      recovered,
      "GET",
      `/api/v1/conversations/${group.body.main_conversation_id}/events?limit=100`,
    );
    const handoff = eventPage.body.items.find(
      (event) =>
        event.type === "collaboration.handoff" &&
        event.data.causation_id === handed.body.run.id,
    );
    assert.ok(handoff, JSON.stringify(eventPage.body.items));
    assert.equal(handoff.data.from, nativeAgent);
    assert.equal(handoff.data.to, mockAgentID);
    await waitCompleted(recovered, group.body.main_conversation_id, {
      id: handoff.data.run_id,
    });
    const audit = await request(
      recovered,
      "GET",
      `/api/v1/runs/${handed.body.run.id}/tools`,
    );
    assert.equal(audit.body.items.length, 1);
    assert.equal(audit.body.items[0].name, "send_message");
    assert.equal(audit.body.items[0].outcome, "allowed");
    const handedMessages = await request(
      recovered,
      "GET",
      `/api/v1/conversations/${group.body.main_conversation_id}/messages?limit=100`,
    );
    const durable = handedMessages.body.items.find(
      (message) => message.id === handoff.data.message_id,
    );
    assert.equal(durable.author_agent_id, nativeAgent);
    assert.equal(durable.source_run_id, handed.body.run.id);
    assert.equal(providerRequests.length, 9);
    workspaceRoot = await mkdtemp(join(tmpdir(), "groupbot-workspace-"));
    const workspacePath = workspaceRoot;
    const workspace = await request(
      recovered,
      "POST",
      `/api/v1/groups/${group.body.id}/workspaces`,
      { name: "Smoke workspace", path: workspacePath },
    );
    assert.equal(workspace.status, 201);
    const task = await request(
      recovered,
      "POST",
      `/api/v1/groups/${group.body.id}/tasks`,
      {
        title: "Write verified smoke artifact",
        work_type: "integration",
        target: "workspace-result",
        target_version: "smoke-v1",
        lane: "execute",
        workspace_root_id: workspace.body.id,
        resource_path: "result.txt",
      },
    );
    assert.equal(task.status, 201);
    const claim = await nativeTurn(
      recovered,
      group.body.main_conversation_id,
      "task-claim",
      `CLAIM_TASK:${task.body.id}`,
      2,
    );
    assert.equal(claim.run.agent_id, nativeAgent);
    const claimedTask = await request(
      recovered,
      "GET",
      `/api/v1/tasks/${task.body.id}`,
    );
    const claimAudit = await request(
      recovered,
      "GET",
      `/api/v1/runs/${claim.run.id}/tools`,
    );
    assert.equal(
      claimedTask.body.status,
      "claimed",
      JSON.stringify({
        audit: claimAudit.body,
        requests: providerRequests.slice(-2),
      }),
    );
    await nativeTurn(
      recovered,
      group.body.main_conversation_id,
      "task-write",
      `WRITE_TASK:${task.body.id}`,
      2,
    );
    assert.equal(
      await readFile(join(workspacePath, "result.txt"), "utf8"),
      "durable workspace content",
    );
    await nativeTurn(
      recovered,
      group.body.main_conversation_id,
      "task-complete",
      `COMPLETE_TASK:${task.body.id}`,
      2,
    );
    const completedTask = await request(
      recovered,
      "GET",
      `/api/v1/tasks/${task.body.id}`,
    );
    assert.equal(completedTask.body.status, "completed");
    assert.equal(providerRequests.length, 15);
    const memory = await request(recovered, "POST", "/api/v1/memories", {
      scope_type: "group",
      group_id: group.body.id,
      kind: "decision",
      content: "SMOKE_MEMORY_CANARY",
      status: "active",
      sensitivity: "normal",
      tags: ["smoke"],
    });
    assert.equal(memory.status, 201);
    const memoryTurn = await nativeTurn(
      recovered,
      group.body.main_conversation_id,
      "memory-visible",
      "MEMORY_CHECK",
    );
    assert.equal(memoryTurn.receipt.result.receipt.restored, false);
    assert.ok(
      JSON.stringify(providerRequests.at(-1)).includes("SMOKE_MEMORY_CANARY"),
    );
    const exported = await fetch(
      recovered.url +
        `/api/v1/memories/export?scope_type=group&group_id=${group.body.id}`,
      {
        headers: { Authorization: `Bearer ${token}` },
        signal: AbortSignal.timeout(5000),
      },
    );
    assert.equal(exported.status, 200);
    assert.ok((await exported.text()).includes("SMOKE_MEMORY_CANARY"));
    const archived = await request(
      recovered,
      "PATCH",
      `/api/v1/memories/${memory.body.id}`,
      { expected_revision: 1, status: "archived" },
    );
    assert.equal(archived.status, 200);
    const revokedTurn = await nativeTurn(
      recovered,
      group.body.main_conversation_id,
      "memory-revoked",
      "MEMORY_REVOKED_CHECK",
    );
    assert.equal(revokedTurn.receipt.result.receipt.restored, false);
    assert.ok(
      !JSON.stringify(providerRequests.at(-1)).includes("SMOKE_MEMORY_CANARY"),
    );
    assert.equal(providerRequests.length, 17);
    checks.push(
      "group default/mention routing, peer-context incremental native injection, and private/main/thread isolation",
      "native Pi tool callback performs one audited durable handoff to a scoped teammate without implicit identity",
      "native Pi claims exact work, holds a canonical workspace lock, atomically writes an owner-granted file, and completes with evidence",
      "owner-approved scoped memory enters native context, export stays scoped, and archive forces a snapshot rebuild",
    );
    await stop(recovered);
    backupArchive = `${root}.backup.tar.gz`;
    restoredRoot = `${root}.restored`;
    const backupOutput = execFileSync(
      binary,
      ["backup", "--data-dir", root, "--output", backupArchive],
      { encoding: "utf8", timeout: 10000 },
    );
    assert.ok(backupOutput.includes("1 external workspaces excluded"));
    const restoreOutput = execFileSync(
      binary,
      ["restore", "--data-dir", restoredRoot, "--input", backupArchive],
      { encoding: "utf8", timeout: 10000 },
    );
    assert.ok(restoreOutput.includes("1 external workspaces remain external"));
    assert.equal(
      await readFile(join(restoredRoot, "owner.token"), "utf8"),
      `${token}\n`,
    );
    const restoredServer = await start(restoredRoot);
    const restoredMessages = await request(
      restoredServer,
      "GET",
      path + "/messages",
    );
    assert.deepEqual(restoredMessages.body.items, messages.body.items);
    const restoredMemory = await request(
      restoredServer,
      "GET",
      `/api/v1/memories/${memory.body.id}`,
    );
    assert.equal(restoredMemory.body.status, "archived");
    assert.equal(restoredMemory.body.content, "SMOKE_MEMORY_CANARY");
    const restoredNative = await nativeTurn(
      restoredServer,
      group.body.main_conversation_id,
      "backup-runtime-restore",
      "BACKUP_RUNTIME_CHECK",
      1,
      restoredRoot,
    );
    assert.equal(restoredNative.receipt.result.receipt.restored, true);
    assert.equal(providerRequests.length, 18);
    await stop(restoredServer);
    checks.push(
      "SIGKILL marks uncertain Pi Run interrupted, blocks queued work, and resumes committed native state after explicit acknowledgement",
      "offline backup and atomic restore preserve messages, scoped memory, owner credentials, and native Pi state while excluding external workspace content",
    );
  } else {
    await stop(restarted);
  }
  checks.push(
    process.platform === "win32"
      ? "persistent restart after TerminateProcess"
      : "graceful shutdown and persistent restart",
    "event replay cursor remains valid across restart",
  );
  console.log(
    JSON.stringify(
      {
        passed: true,
        checks,
        realModelRequests: 0,
        localProviderRequests: providerRequests.length,
      },
      null,
      2,
    ),
  );
} finally {
  for (const entry of children) {
    if (entry.child.exitCode === null && entry.child.signalCode === null) {
      entry.child.kill("SIGKILL");
      await entry.exited;
    }
  }
  if (provider) {
    provider.closeAllConnections();
    await new Promise((resolve) => provider.close(resolve));
  }
  await rm(tempRoot, { recursive: true, force: true });
  if (backupArchive) await rm(backupArchive, { force: true });
  if (restoredRoot) await rm(restoredRoot, { recursive: true, force: true });
  if (workspaceRoot) await rm(workspaceRoot, { recursive: true, force: true });
}
