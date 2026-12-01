// Phase 0 diagnostic only, NOT an accounting adapter. A receipt proves only
// what one parsed stream event exposed. Absence is UNKNOWN, not zero usage.
// Do not sum receipts: streams may repeat cumulative usage; hooks have no
// request ID, and native summary/background calls may not emit these hooks.
const object = (value: unknown): Record<string, unknown> =>
  value !== null && typeof value === "object" && !Array.isArray(value)
    ? (value as Record<string, unknown>)
    : {};
const tokens = (value: unknown): number | null =>
  typeof value === "number" && Number.isSafeInteger(value) && value >= 0
    ? value
    : null;

export function observeUsage(api: string, data: unknown) {
  const chunk = object(data);
  if (api !== "openai-completions" || !Object.hasOwn(chunk, "usage")) {
    return null; // Unsupported transport or no usage-bearing event.
  }
  const usage = object(chunk.usage);
  const prompt = tokens(usage.prompt_tokens);
  const cached = tokens(object(usage.prompt_tokens_details).cached_tokens);
  return {
    source: "provider_stream_event",
    api: "openai-completions",
    promptTokens: prompt,
    outputTokens: tokens(usage.completion_tokens),
    totalTokens: tokens(usage.total_tokens),
    cacheReadTokens: cached,
    uncachedInputTokens:
      prompt !== null && cached !== null && cached <= prompt
        ? prompt - cached
        : null,
    cacheWriteTokens: null, // Not provided by the observed schema.
    actualCostUSD: null, // Provider usage is not a bill or a rate guarantee.
  };
}
