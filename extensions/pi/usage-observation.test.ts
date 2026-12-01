import assert from "node:assert/strict";
import test from "node:test";
import { observeUsage } from "./usage-observation.ts";

const api = "openai-completions";

test("only whitelisted numeric usage escapes; the input is unchanged", () => {
  const data = Object.freeze({
    choices: [{ delta: { content: "private-response-marker" } }],
    headers: { authorization: "private-header-marker" },
    usage: Object.freeze({
      prompt_tokens: 24,
      completion_tokens: 3,
      total_tokens: 27,
      prompt_tokens_details: Object.freeze({ cached_tokens: 8 }),
      unrelated: "private-usage-marker",
    }),
  });
  const before = JSON.stringify(data);
  assert.deepEqual(observeUsage(api, data), {
    source: "provider_stream_event",
    api,
    promptTokens: 24,
    outputTokens: 3,
    totalTokens: 27,
    cacheReadTokens: 8,
    uncachedInputTokens: 16,
    cacheWriteTokens: null,
    actualCostUSD: null,
  });
  assert.equal(JSON.stringify(data), before);
  assert.ok(!JSON.stringify(observeUsage(api, data)).includes("private-"));
});

test("reported zero differs from missing, null, partial and unsupported usage", () => {
  assert.equal(observeUsage(api, {}), null);
  assert.equal(
    observeUsage("unsupported", { usage: { total_tokens: 3 } }),
    null,
  );
  for (const value of [null, {}, [], { total_tokens: "3" }]) {
    assert.equal(observeUsage(api, { usage: value })?.totalTokens, null);
  }
  const zero = observeUsage(api, {
    usage: {
      prompt_tokens: 0,
      completion_tokens: 0,
      total_tokens: 0,
      prompt_tokens_details: { cached_tokens: 0 },
    },
  });
  assert.equal(zero?.totalTokens, 0);
  assert.equal(zero?.uncachedInputTokens, 0);
  assert.equal(zero?.actualCostUSD, null);
  const partial = observeUsage(api, { usage: { completion_tokens: 3 } });
  assert.equal(partial?.outputTokens, 3);
  assert.equal(partial?.promptTokens, null);
  assert.equal(partial?.cacheReadTokens, null);
  assert.equal(partial?.uncachedInputTokens, null);
});

test("malformed counts are not coerced or used to invent uncached tokens", () => {
  for (const value of [
    -1,
    0.5,
    NaN,
    Infinity,
    Number.MAX_SAFE_INTEGER + 1,
    "3",
    true,
  ]) {
    const result = observeUsage(api, {
      usage: { prompt_tokens: value, total_tokens: value },
    });
    assert.equal(result?.promptTokens, null);
    assert.equal(result?.totalTokens, null);
  }
  const result = observeUsage(api, {
    usage: { prompt_tokens: 2, prompt_tokens_details: { cached_tokens: 8 } },
  });
  assert.equal(result?.uncachedInputTokens, null);
});
