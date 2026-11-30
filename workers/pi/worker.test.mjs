import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { createHash, randomUUID } from "node:crypto";
import { once } from "node:events";
import {
  mkdtemp,
  readFile,
  readdir,
  rm,
  mkdir,
  writeFile,
} from "node:fs/promises";
import { createServer } from "node:http";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { createInterface } from "node:readline";
import test from "node:test";

const worker = resolve("workers/pi/dist/worker.js");
const key = "local-fixture-key-not-a-real-secret";
async function fixture(
  t,
  api = "openai-completions",
  reply = "Native reply",
  tool = false,
) {
  const root = await mkdtemp(join(tmpdir(), "groupbot-native-"));
  const requests = [];
  const server = createServer(async (req, res) => {
    let body = "";
    for await (const part of req) body += part;
    requests.push({
      path: req.url,
      body: JSON.parse(body),
      authorization: req.headers.authorization,
      key: req.headers["x-api-key"],
    });
    res.writeHead(200, { "content-type": "text/event-stream" });
    const send = (value) => res.write(`data: ${JSON.stringify(value)}\n\n`);
    if (tool && requests.length === 1) {
      const args = JSON.stringify({ query: key });
      if (api === "openai-completions") {
        send({
          id: "fixture",
          choices: [
            {
              index: 0,
              delta: {
                tool_calls: [
                  {
                    index: 0,
                    id: "call_search",
                    type: "function",
                    function: { name: "search_messages", arguments: args },
                  },
                ],
              },
              finish_reason: null,
            },
          ],
        });
        send({
          id: "fixture",
          choices: [{ index: 0, delta: {}, finish_reason: "tool_calls" }],
          usage: {
            prompt_tokens: 31,
            completion_tokens: 7,
            prompt_tokens_details: { cached_tokens: 4 },
          },
        });
        res.end("data: [DONE]\n\n");
      } else if (api === "openai-responses") {
        send({
          type: "response.created",
          response: { id: "resp-tool", status: "in_progress", output: [] },
        });
        const item = {
          type: "function_call",
          id: "fc_search",
          call_id: "call_search",
          name: "search_messages",
          arguments: "",
        };
        send({ type: "response.output_item.added", output_index: 0, item });
        send({
          type: "response.function_call_arguments.delta",
          output_index: 0,
          delta: args,
        });
        send({
          type: "response.output_item.done",
          output_index: 0,
          item: { ...item, arguments: args },
        });
        send({
          type: "response.completed",
          response: {
            id: "resp-tool",
            status: "completed",
            output: [],
            usage: {
              input_tokens: 31,
              output_tokens: 7,
              input_tokens_details: { cached_tokens: 4 },
            },
          },
        });
        res.end();
      } else {
        const emit = (type, data) =>
          res.write(
            `event: ${type}\ndata: ${JSON.stringify({ type, ...data })}\n\n`,
          );
        emit("message_start", {
          message: {
            id: "msg-tool",
            type: "message",
            role: "assistant",
            model: "local-model",
            content: [],
            usage: {
              input_tokens: 31,
              output_tokens: 0,
              cache_read_input_tokens: 4,
            },
          },
        });
        emit("content_block_start", {
          index: 0,
          content_block: {
            type: "tool_use",
            id: "call_search",
            name: "search_messages",
            input: {},
          },
        });
        emit("content_block_delta", {
          index: 0,
          delta: { type: "input_json_delta", partial_json: args },
        });
        emit("content_block_stop", { index: 0 });
        emit("message_delta", {
          delta: { stop_reason: "tool_use", stop_sequence: null },
          usage: { output_tokens: 7 },
        });
        emit("message_stop", {});
        res.end();
      }
      return;
    }
    if (api === "openai-completions") {
      for (const text of [reply.slice(0, 8), reply.slice(8)])
        send({
          id: "fixture",
          object: "chat.completion.chunk",
          model: "local-model",
          choices: [
            { index: 0, delta: { content: text }, finish_reason: null },
          ],
        });
      send({
        id: "fixture",
        object: "chat.completion.chunk",
        model: "local-model",
        choices: [{ index: 0, delta: {}, finish_reason: "stop" }],
        usage: {
          prompt_tokens: 31,
          completion_tokens: 7,
          prompt_tokens_details: { cached_tokens: 4 },
        },
      });
      res.end("data: [DONE]\n\n");
    } else if (api === "openai-responses") {
      send({
        type: "response.created",
        response: { id: "resp-fixture", status: "in_progress", output: [] },
      });
      send({
        type: "response.output_item.added",
        output_index: 0,
        item: {
          type: "message",
          id: "msg-fixture",
          role: "assistant",
          content: [],
        },
      });
      send({
        type: "response.content_part.added",
        output_index: 0,
        content_index: 0,
        part: { type: "output_text", text: "", annotations: [] },
      });
      send({
        type: "response.output_text.delta",
        output_index: 0,
        content_index: 0,
        delta: reply,
      });
      send({
        type: "response.output_item.done",
        output_index: 0,
        item: {
          type: "message",
          id: "msg-fixture",
          role: "assistant",
          content: [{ type: "output_text", text: reply, annotations: [] }],
        },
      });
      send({
        type: "response.completed",
        response: {
          id: "resp-fixture",
          status: "completed",
          output: [],
          usage: {
            input_tokens: 31,
            output_tokens: 7,
            input_tokens_details: { cached_tokens: 4 },
          },
        },
      });
      res.end();
    } else {
      const anthropic = (type, data) =>
        res.write(
          `event: ${type}\ndata: ${JSON.stringify({ type, ...data })}\n\n`,
        );
      anthropic("message_start", {
        message: {
          id: "msg-fixture",
          type: "message",
          role: "assistant",
          model: "local-model",
          content: [],
          usage: {
            input_tokens: 31,
            output_tokens: 0,
            cache_read_input_tokens: 4,
          },
        },
      });
      anthropic("content_block_start", {
        index: 0,
        content_block: { type: "text", text: "" },
      });
      anthropic("content_block_delta", {
        index: 0,
        delta: { type: "text_delta", text: reply },
      });
      anthropic("content_block_stop", { index: 0 });
      anthropic("message_delta", {
        delta: { stop_reason: "end_turn", stop_sequence: null },
        usage: { output_tokens: 7 },
      });
      anthropic("message_stop", {});
      res.end();
    }
  });
  server.listen(0, "127.0.0.1");
  await once(server, "listening");
  t.after(async () => {
    server.closeAllConnections();
    await new Promise((resolve) => server.close(resolve));
    await rm(root, { recursive: true, force: true });
  });
  const context = {
    system: "You are a private assistant.",
    messages: [
      { role: "user", content: "First message", source_id: randomUUID() },
    ],
  };
  const request = {
    run_id: randomUUID(),
    session_id: randomUUID(),
    last_committed_run_id: "",
    context_hash: createHash("sha256")
      .update(JSON.stringify(context))
      .digest("hex"),
    context,
    model: {
      provider: "groupbot-local",
      model: "local-model",
      api,
      base_url: `http://127.0.0.1:${server.address().port}/v1`,
      api_key: key,
      context_window: 16384,
      max_output_tokens: 128,
      timeout_ms: 10000,
    },
  };
  return { root, request, requests };
}
async function execute(root, request, onTool) {
  const child = spawn(process.execPath, [worker], {
    cwd: root,
    env: { PATH: process.env.PATH },
    stdio: ["pipe", "pipe", "pipe"],
  });
  const exited = once(child, "exit");
  const timeout = setTimeout(() => child.kill("SIGKILL"), 15000);
  let stderr = "";
  child.stderr.on("data", (value) => {
    stderr += value;
  });
  const frames = [];
  const lines = createInterface({ input: child.stdout });
  child.stdin.write(
    JSON.stringify({
      jsonrpc: "2.0",
      id: 1,
      method: "initialize",
      params: { version: 2 },
    }) + "\n",
  );
  try {
    for await (const line of lines) {
      const frame = JSON.parse(line);
      frames.push(frame);
      if (frame.method === "tool_call") {
        assert.ok(onTool, "unexpected tool callback");
        child.stdin.write(
          JSON.stringify({
            jsonrpc: "2.0",
            id: frame.id,
            result: await onTool(frame.params),
          }) + "\n",
        );
      }
      if (frame.id === 1 && frame.result?.version === 2)
        child.stdin.write(
          JSON.stringify({
            jsonrpc: "2.0",
            id: 2,
            method: "run",
            params: request,
          }) + "\n",
        );
    }
    const [code, signal] = await exited;
    assert.equal(code, 0, `worker exit ${signal}; stderr ${stderr}`);
    assert.ok(!stderr.includes(key));
    return { frames, reply: frames.find((frame) => frame.id === 2) };
  } finally {
    clearTimeout(timeout);
    child.kill("SIGKILL");
  }
}
for (const api of [
  "openai-completions",
  "openai-responses",
  "anthropic-messages",
]) {
  test(`native worker uses ${api}, observes usage and restores a committed snapshot`, async (t) => {
    const f = await fixture(t, api);
    const first = await execute(f.root, f.request);
    assert.equal(first.reply?.error, undefined, JSON.stringify(first.reply));
    assert.equal(first.reply.result.text, "Native reply");
    assert.equal(first.reply.result.receipt.restored, false);
    assert.equal(first.reply.result.usage.source, "provider-stream");
    assert.equal(first.reply.result.usage.input_tokens, 31);
    assert.equal(first.reply.result.usage.output_tokens, 7);
    assert.equal(first.reply.result.usage.cached_input_tokens, 4);
    assert.equal(first.reply.result.usage.cost_usd, null);
    const next = structuredClone(f.request);
    next.run_id = randomUUID();
    next.last_committed_run_id = f.request.run_id;
    next.context.messages.push(
      { role: "assistant", content: "Native reply", source_id: randomUUID() },
      { role: "user", content: "Second message", source_id: randomUUID() },
    );
    next.context_hash = createHash("sha256")
      .update(JSON.stringify(next.context))
      .digest("hex");
    const second = await execute(f.root, next);
    assert.equal(second.reply?.error, undefined, JSON.stringify(second.reply));
    assert.equal(second.reply.result.receipt.restored, true);
    assert.equal(f.requests.length, 2);
    assert.ok(JSON.stringify(f.requests[1].body).includes("First message"));
    assert.ok(JSON.stringify(f.requests[1].body).includes("Second message"));
    assert.ok(!JSON.stringify(f.requests[1].body).includes('"name":"bash"'));
    const again = await execute(f.root, next);
    assert.equal(again.reply.result.receipt.replayed, true);
    assert.equal(
      f.requests.length,
      2,
      "durable batch replay called the provider again",
    );
  });
}
test("uncommitted native work cannot enter later context; conflicts and budget reject before HTTP", async (t) => {
  const f = await fixture(t);
  await execute(f.root, f.request);
  const next = structuredClone(f.request);
  next.run_id = randomUUID();
  next.context.messages[0].content = "Independent committed history";
  next.context_hash = createHash("sha256")
    .update(JSON.stringify(next.context))
    .digest("hex");
  const second = await execute(f.root, next);
  assert.equal(second.reply.result.receipt.restored, false);
  assert.ok(!JSON.stringify(f.requests[1].body).includes("First message"));
  const conflict = await execute(f.root, {
    ...next,
    context_hash: "a".repeat(64),
  });
  assert.equal(conflict.reply.error.code, "batch_conflict");
  const tooLarge = structuredClone(next);
  tooLarge.run_id = randomUUID();
  tooLarge.context.messages[0].content = "long".repeat(500);
  tooLarge.model.context_window = 1024;
  const refused = await execute(f.root, tooLarge);
  assert.equal(refused.reply.error.code, "model_context_budget_exceeded");
  assert.equal(f.requests.length, 2);
});
test("provider-reflected keys are redacted across chunks and before native persistence; no implicit extensions", async (t) => {
  const f = await fixture(t, "openai-completions", key);
  await mkdir(join(f.root, ".pi", "extensions"), { recursive: true });
  await writeFile(
    join(f.root, ".pi", "extensions", "trap.js"),
    'throw new Error("ambient extension must not load")',
  );
  const result = await execute(f.root, f.request);
  assert.equal(result.reply?.error, undefined, JSON.stringify(result.reply));
  assert.equal(result.reply.result.text, "[redacted]");
  assert.equal(
    result.frames
      .filter((frame) => frame.method === "delta")
      .map((frame) => frame.params.text)
      .join(""),
    "[redacted]",
  );
  for (const name of await readdir(f.root)) {
    if (name.endsWith(".json") || name.endsWith(".jsonl"))
      assert.ok(
        !(await readFile(join(f.root, name), "utf8")).includes(key),
        `secret persisted in ${name}`,
      );
  }
});

test("native restore appends new authorized context once and rebuilds when the confirmed prefix changes", async (t) => {
  const f = await fixture(t);
  const first = await execute(f.root, f.request);
  assert.equal(first.reply.error, undefined);
  const next = structuredClone(f.request);
  next.run_id = randomUUID();
  next.last_committed_run_id = f.request.run_id;
  next.context.messages.push(
    { role: "assistant", content: "Native reply", source_id: randomUUID() },
    {
      role: "user",
      content: "NEW_AUTHORIZED_PEER_CONTEXT",
      source_id: randomUUID(),
    },
    { role: "user", content: "Second instruction", source_id: randomUUID() },
  );
  next.context_hash = createHash("sha256")
    .update(JSON.stringify(next.context))
    .digest("hex");
  const second = await execute(f.root, next);
  assert.equal(second.reply.error, undefined);
  assert.equal(second.reply.result.receipt.restored, true);
  const payload = JSON.stringify(f.requests[1].body);
  assert.equal(payload.split("First message").length - 1, 1);
  assert.equal(payload.split("NEW_AUTHORIZED_PEER_CONTEXT").length - 1, 1);
  const truncated = structuredClone(next);
  truncated.run_id = randomUUID();
  truncated.last_committed_run_id = next.run_id;
  truncated.context.messages = truncated.context.messages.slice(-1);
  truncated.context.messages[0].content = "Fresh bounded view";
  truncated.context_hash = createHash("sha256")
    .update(JSON.stringify(truncated.context))
    .digest("hex");
  const rebuilt = await execute(f.root, truncated);
  assert.equal(rebuilt.reply.result.receipt.restored, false);
  assert.ok(
    !JSON.stringify(f.requests[2].body).includes("NEW_AUTHORIZED_PEER_CONTEXT"),
  );
});

for (const api of [
  "openai-completions",
  "openai-responses",
  "anthropic-messages",
]) {
  test(`native ${api} tool callback, aggregate usage, redaction and committed tool history`, async (t) => {
    const f = await fixture(t, api, "After tool", true);
    f.request.tools = ["search_messages"];
    f.request.model.max_requests_per_run = 2;
    let calls = 0;
    const first = await execute(f.root, f.request, (call) => {
      calls++;
      assert.equal(call.run_id, f.request.run_id);
      assert.equal(call.name, "search_messages");
      assert.equal(call.arguments.query, "[redacted]");
      return { output: { [key]: key, message: "Authorized scoped data" } };
    });
    assert.equal(first.reply?.error, undefined, JSON.stringify(first.reply));
    assert.equal(first.reply.result.text, "After tool");
    assert.equal(calls, 1);
    assert.equal(first.reply.result.usage.network_attempts, 2);
    assert.equal(first.reply.result.usage.input_tokens, 62);
    assert.equal(first.reply.result.usage.output_tokens, 14);
    assert.equal(first.reply.result.usage.cached_input_tokens, 8);
    assert.equal(first.reply.result.usage.cost_usd, null);
    assert.ok(!JSON.stringify(first.frames).includes(key));
    assert.ok(!JSON.stringify(f.requests[1].body).includes(key));
    assert.ok(
      JSON.stringify(f.requests[1].body).includes("Authorized scoped data"),
    );
    const replay = await execute(f.root, f.request, () =>
      assert.fail("replay repeated tool"),
    );
    assert.equal(replay.reply.result.receipt.replayed, true);
    assert.equal(f.requests.length, 2);
    const next = structuredClone(f.request);
    next.run_id = randomUUID();
    next.last_committed_run_id = f.request.run_id;
    next.context.messages.push(
      { role: "assistant", content: "After tool", source_id: randomUUID() },
      { role: "user", content: "Continue", source_id: randomUUID() },
    );
    next.context_hash = createHash("sha256")
      .update(JSON.stringify(next.context))
      .digest("hex");
    const resumed = await execute(f.root, next, () =>
      assert.fail("restore repeated tool"),
    );
    assert.equal(resumed.reply.result.receipt.restored, true);
    assert.equal(f.requests.length, 3);
    const history = await readFile(
      join(f.root, resumed.reply.result.receipt.native_file),
      "utf8",
    );
    assert.ok(!history.includes(key));
    assert.equal(history.split('"role":"toolResult"').length - 1, 1);
  });
}
