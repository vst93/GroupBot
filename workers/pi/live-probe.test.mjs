import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { spawnSync } from "node:child_process";
import { createServer } from "node:http";
import { test } from "node:test";
import { observeUsage, parseProbeConfig, runLiveProbe } from "./live-probe.mjs";

const sentinel = "test-only-key-not-a-real-credential";
const baseEnv = {
  GROUPBOT_TEST_PROVIDER: "groupbot-live-fixture",
  GROUPBOT_TEST_MODEL: "fixture-model",
  GROUPBOT_TEST_API_KEY: sentinel,
  GROUPBOT_TEST_MAX_REQUESTS: "5",
  GROUPBOT_TEST_API: "openai-completions",
};

async function endpoint(t, mode = "normal") {
  const requests = [];
  const server = createServer(async (request, response) => {
    const chunks = [];
    for await (const chunk of request) chunks.push(chunk);
    const body = JSON.parse(Buffer.concat(chunks).toString());
    requests.push(body);
    assert.equal(request.url, "/v1/chat/completions");
    assert.equal(request.headers.authorization, `Bearer ${sentinel}`);
    const limit = body.max_tokens ?? body.max_completion_tokens;
    assert.ok(limit > 0 && limit <= 128);
    if (mode === "hang") return;
    if (mode === "redirect") {
      response.writeHead(307, {
        Location: `http://127.0.0.1:${server.address().port}/wrong`,
      });
      response.end();
      return;
    }
    if (mode === "error") {
      response.writeHead(429, { "Content-Type": "application/json" });
      response.end(
        JSON.stringify({
          error: {
            message: `do not log ${sentinel}`,
            type: "rate_limit_error",
          },
        }),
      );
      return;
    }
    response.writeHead(200, { "Content-Type": "text/event-stream" });
    const packet = (data) =>
      response.write(
        `data: ${JSON.stringify({ id: "chatcmpl-probe", object: "chat.completion.chunk", created: 1, model: "fixture-model", ...data })}\n\n`,
      );
    const needsTool =
      mode !== "skip-tool" &&
      body.tools?.some((tool) => tool.function?.name === "probe_lookup") &&
      !body.messages.some((message) => message.role === "tool");
    if (needsTool) {
      packet({
        choices: [
          {
            index: 0,
            delta: {
              role: "assistant",
              tool_calls: [
                {
                  index: 0,
                  id: "lookup-1",
                  type: "function",
                  function: {
                    name: "probe_lookup",
                    arguments: '{"key":"delivery"}',
                  },
                },
              ],
            },
            finish_reason: null,
          },
        ],
      });
      packet({
        choices: [{ index: 0, delta: {}, finish_reason: "tool_calls" }],
      });
    } else {
      packet({
        choices: [
          {
            index: 0,
            delta: {
              role: "assistant",
              content: mode === "echo-secret" ? sentinel : "GROUPBOT_",
            },
            finish_reason: null,
          },
        ],
      });
      packet({
        choices: [
          {
            index: 0,
            delta: { content: mode === "echo-secret" ? "" : "READY_42" },
            finish_reason: null,
          },
        ],
      });
      packet({ choices: [{ index: 0, delta: {}, finish_reason: "stop" }] });
    }
    if (mode !== "missing-usage") {
      const usage = {
        prompt_tokens: 40,
        completion_tokens: 5,
        total_tokens: 45,
        prompt_tokens_details: { cached_tokens: 8 },
      };
      packet({ choices: [], usage });
      packet({ choices: [], usage }); // Cumulative/repeated accounting is a snapshot, not a second bill.
    }
    response.end("data: [DONE]\n\n");
  });
  await new Promise((resolve) => server.listen(0, "127.0.0.1", resolve));
  t.after(async () => {
    server.closeAllConnections();
    await new Promise((resolve) => server.close(resolve));
  });
  return { requests, url: `http://127.0.0.1:${server.address().port}/v1` };
}

function config(url, overrides = {}) {
  return parseProbeConfig({
    ...baseEnv,
    GROUPBOT_TEST_BASE_URL: url,
    ...overrides,
  });
}

test("live probe requires explicit credentials, model and request authorization", () => {
  assert.throws(() => parseProbeConfig({}), /Missing GROUPBOT_TEST_PROVIDER/);
  assert.throws(
    () =>
      parseProbeConfig({
        ...baseEnv,
        GROUPBOT_TEST_API: undefined,
        GROUPBOT_TEST_MAX_REQUESTS: "",
      }),
    /Missing GROUPBOT_TEST_MAX_REQUESTS/,
  );
  assert.throws(
    () =>
      config("https://example.test/v1", {
        GROUPBOT_TEST_MAX_REQUESTS: "Infinity",
      }),
    /integer/,
  );
  assert.throws(
    () =>
      config("https://example.test/v1", {
        GROUPBOT_TEST_MAX_OUTPUT_TOKENS: "513",
      }),
    /integer/,
  );
  assert.throws(() => config("http://example.test/v1"), /HTTPS/);
  assert.throws(
    () => config("https://user:password@example.test/v1"),
    /without credentials/,
  );
  assert.throws(
    () => config("https://example.test/v1?key=secret"),
    /without credentials/,
  );
  assert.throws(
    () => config("https://example.test/v1", { GROUPBOT_TEST_API: "unknown" }),
    /supported/,
  );
});

test("wire usage preserves unknowns and replaces cumulative fields without summing", () => {
  assert.deepEqual(observeUsage("openai-completions", {}), {});
  assert.deepEqual(
    observeUsage("openai-completions", { usage: { prompt_tokens: 0 } }),
    { inputTokens: 0 },
  );
  const start = observeUsage("anthropic-messages", {
    message: { usage: { input_tokens: 10, output_tokens: 1 } },
  });
  const end = observeUsage(
    "anthropic-messages",
    { usage: { output_tokens: 8 } },
    start,
  );
  assert.deepEqual(end, { inputTokens: 10, outputTokens: 8 });
  assert.deepEqual(
    observeUsage("openai-responses", {
      response: {
        usage: {
          input_tokens: 4,
          output_tokens: 2,
          input_tokens_details: { cached_tokens: 0 },
        },
      },
    }),
    { inputTokens: 4, outputTokens: 2, cachedInputTokens: 0 },
  );
});

test(
  "real SDK HTTP path runs four samples within five requests and strips secrets",
  { timeout: 20000 },
  async (t) => {
    const server = await endpoint(t);
    const report = await runLiveProbe(config(server.url));
    assert.equal(report.passed, true, JSON.stringify(report));
    assert.equal(report.samples.length, 4);
    assert.equal(report.networkAttempts, 5);
    assert.equal(server.requests.length, 5);
    assert.equal(report.toolCalls, 1);
    assert.ok(
      report.samples.every(
        (sample) => sample.accepted && sample.deltaEvents > 0,
      ),
    );
    assert.ok(
      server.requests[2].messages.some(
        (message) =>
          message.role === "assistant" &&
          message.content?.includes("GROUPBOT_READY_42"),
      ),
    );
    assert.ok(
      report.requests.every(
        (request) =>
          request.observedUsage.inputTokens === 40 &&
          request.observedUsage.outputTokens === 5 &&
          request.observedUsage.cachedInputTokens === 8,
      ),
    );
    assert.equal(report.actualCostUSD, null);
    assert.doesNotMatch(JSON.stringify(report), new RegExp(sentinel));
    assert.ok(
      report.requests.every(
        (request) =>
          request.normalizedSdkUsage.catalogEstimatedCostUSD === null,
      ),
    );
  },
);

test(
  "request cap blocks the next SDK round trip before any second HTTP request",
  { timeout: 15000 },
  async (t) => {
    const server = await endpoint(t);
    const report = await runLiveProbe(
      config(server.url, { GROUPBOT_TEST_MAX_REQUESTS: "1" }),
    );
    assert.equal(report.passed, false);
    assert.equal(report.failure, "request-budget-exhausted");
    assert.equal(report.networkAttempts, 1);
    assert.equal(server.requests.length, 1);
    assert.equal(report.requests[0].stopReason, "stop");
  },
);

test(
  "provider rate limit is not retried and the error body is not retained",
  { timeout: 15000 },
  async (t) => {
    const server = await endpoint(t, "error");
    const report = await runLiveProbe(config(server.url));
    assert.equal(report.passed, false);
    assert.equal(server.requests.length, 1);
    assert.equal(report.networkAttempts, 1);
    assert.equal(report.requests[0].httpStatus, 429);
    assert.doesNotMatch(JSON.stringify(report), new RegExp(sentinel));
  },
);

test(
  "missing provider usage remains unknown even when SDK normalizes it to zero",
  { timeout: 15000 },
  async (t) => {
    const server = await endpoint(t, "missing-usage");
    const report = await runLiveProbe(config(server.url));
    assert.equal(report.passed, true);
    assert.ok(
      report.requests.every(
        (request) =>
          request.usageSource === "unknown" &&
          Object.keys(request.observedUsage).length === 0,
      ),
    );
    assert.equal(report.actualCostUSD, null);
  },
);

test(
  "unresponsive provider is cancelled by the request timeout",
  { timeout: 15000 },
  async (t) => {
    const server = await endpoint(t, "hang");
    const started = performance.now();
    const report = await runLiveProbe(
      config(server.url, {
        GROUPBOT_TEST_TIMEOUT_MS: "150",
        GROUPBOT_TEST_TOTAL_TIMEOUT_MS: "3000",
      }),
    );
    assert.equal(report.passed, false);
    assert.equal(report.networkAttempts, 1);
    assert.equal(server.requests.length, 1);
    assert.equal(report.failure, "request-timeout");
    assert.ok(performance.now() - started < 2500);
  },
);

test(
  "HTTP redirects are rejected without forwarding authorization",
  { timeout: 15000 },
  async (t) => {
    const server = await endpoint(t, "redirect");
    const report = await runLiveProbe(config(server.url));
    assert.equal(report.passed, false);
    assert.equal(server.requests.length, 1);
  },
);

for (const api of ["openai-responses", "anthropic-messages"]) {
  test(
    `${api} HTTP adapter respects request/output limits and exposes raw usage`,
    { timeout: 15000 },
    async (t) => {
      let count = 0;
      const server = createServer(async (request, response) => {
        count++;
        const chunks = [];
        for await (const chunk of request) chunks.push(chunk);
        const body = JSON.parse(Buffer.concat(chunks).toString());
        assert.equal(body.max_tokens ?? body.max_output_tokens, 128);
        response.writeHead(200, { "Content-Type": "text/event-stream" });
        const event = (data) =>
          response.write(
            `event: ${data.type}\ndata: ${JSON.stringify(data)}\n\n`,
          );
        if (api === "anthropic-messages") {
          assert.equal(request.headers["x-api-key"], sentinel);
          event({
            type: "message_start",
            message: {
              id: "msg_probe",
              type: "message",
              role: "assistant",
              model: "fixture-model",
              content: [],
              stop_reason: null,
              usage: {
                input_tokens: 40,
                output_tokens: 0,
                cache_read_input_tokens: 8,
              },
            },
          });
          event({
            type: "content_block_start",
            index: 0,
            content_block: { type: "text", text: "" },
          });
          event({
            type: "content_block_delta",
            index: 0,
            delta: { type: "text_delta", text: "GROUPBOT_READY_42" },
          });
          event({ type: "content_block_stop", index: 0 });
          event({
            type: "message_delta",
            delta: { stop_reason: "end_turn", stop_sequence: null },
            usage: { output_tokens: 5 },
          });
          event({ type: "message_stop" });
        } else {
          assert.equal(request.headers.authorization, `Bearer ${sentinel}`);
          const item = {
            id: "msg_probe",
            type: "message",
            role: "assistant",
            content: [],
            status: "in_progress",
          };
          event({
            type: "response.created",
            response: { id: "resp_probe", status: "in_progress", output: [] },
          });
          event({ type: "response.output_item.added", output_index: 0, item });
          event({
            type: "response.output_text.delta",
            output_index: 0,
            content_index: 0,
            item_id: "msg_probe",
            delta: "GROUPBOT_READY_42",
          });
          const completed = {
            ...item,
            status: "completed",
            content: [
              {
                type: "output_text",
                text: "GROUPBOT_READY_42",
                annotations: [],
              },
            ],
          };
          event({
            type: "response.output_item.done",
            output_index: 0,
            item: completed,
          });
          event({
            type: "response.completed",
            response: {
              id: "resp_probe",
              status: "completed",
              output: [completed],
              usage: {
                input_tokens: 40,
                output_tokens: 5,
                total_tokens: 45,
                input_tokens_details: { cached_tokens: 8 },
              },
            },
          });
        }
        response.end();
      });
      await new Promise((resolve) => server.listen(0, "127.0.0.1", resolve));
      t.after(async () => {
        server.closeAllConnections();
        await new Promise((resolve) => server.close(resolve));
      });
      const report = await runLiveProbe(
        config(`http://127.0.0.1:${server.address().port}/v1`, {
          GROUPBOT_TEST_API: api,
          GROUPBOT_TEST_MAX_REQUESTS: "1",
        }),
      );
      assert.equal(report.samples[0].accepted, true, JSON.stringify(report));
      assert.equal(report.failure, "request-budget-exhausted");
      assert.equal(count, 1);
      assert.equal(report.requests[0].observedUsage.inputTokens, 40);
      assert.equal(report.requests[0].observedUsage.outputTokens, 5);
      assert.equal(report.requests[0].observedUsage.cachedInputTokens, 8);
    },
  );
}

test(
  "correct text without the requested tool call does not pass tool acceptance",
  { timeout: 15000 },
  async (t) => {
    const server = await endpoint(t, "skip-tool");
    const report = await runLiveProbe(config(server.url));
    assert.equal(report.passed, false);
    assert.equal(report.samples.at(-1).accepted, false);
    assert.equal(report.acceptedResults, 3);
    assert.equal(server.requests.length, 4);
  },
);

test(
  "total deadline cancels an in-flight request before its longer request timeout",
  { timeout: 15000 },
  async (t) => {
    const server = await endpoint(t, "hang");
    const started = performance.now();
    const report = await runLiveProbe(
      config(server.url, {
        GROUPBOT_TEST_TIMEOUT_MS: "3000",
        GROUPBOT_TEST_TOTAL_TIMEOUT_MS: "150",
      }),
    );
    assert.equal(report.passed, false);
    assert.equal(report.failure, "total-timeout");
    assert.equal(server.requests.length, 1);
    assert.ok(performance.now() - started < 2500);
  },
);

test(
  "credential echoed by a provider is redacted before entering SDK transcript state",
  { timeout: 15000 },
  async (t) => {
    const server = await endpoint(t, "echo-secret");
    const report = await runLiveProbe(config(server.url));
    assert.equal(report.passed, false);
    assert.equal(
      report.samples[0].responseSha256,
      createHash("sha256").update("[redacted]").digest("hex"),
    );
    assert.doesNotMatch(JSON.stringify(report), new RegExp(sentinel));
  },
);

test(
  "CLI check rejects absent configuration and never prints a configured credential",
  { timeout: 15000 },
  () => {
    const env = { ...process.env };
    for (const name of Object.keys(env))
      if (name.startsWith("GROUPBOT_TEST_")) delete env[name];
    const absent = spawnSync(
      process.execPath,
      ["scripts/probe-pi.mjs", "--check"],
      { env, encoding: "utf8", timeout: 5000 },
    );
    assert.equal(absent.status, 2);
    assert.match(absent.stderr, /Missing GROUPBOT_TEST_PROVIDER/);
    const configured = spawnSync(
      process.execPath,
      ["scripts/probe-pi.mjs", "--check"],
      {
        env: {
          ...env,
          ...baseEnv,
          GROUPBOT_TEST_BASE_URL: "https://example.invalid/v1",
        },
        encoding: "utf8",
        timeout: 5000,
      },
    );
    assert.equal(configured.status, 0, configured.stderr);
    assert.equal(JSON.parse(configured.stdout).networkRequests, 0);
    assert.doesNotMatch(
      configured.stdout + configured.stderr,
      new RegExp(sentinel),
    );
  },
);
