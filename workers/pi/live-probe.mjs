// Bounded real-provider probe. Credentials/configuration are explicit; no host Pi profile is loaded.
import { createHash } from "node:crypto";
import { mkdtemp, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { AssistantMessageEventStream } from "@earendil-works/pi-ai";
import {
  createAgentSession,
  createExtensionRuntime,
  ModelRuntime,
  SessionManager,
  SettingsManager,
} from "@earendil-works/pi-coding-agent";

const supportedApis = new Set([
  "openai-completions",
  "openai-responses",
  "anthropic-messages",
]);
const answer = "GROUPBOT_READY_42";

export class ProbeConfigurationError extends Error {}

function integer(env, name, fallback, min, max) {
  const value = env[name] ?? fallback;
  if (
    !/^\d+$/.test(String(value)) ||
    !Number.isSafeInteger(Number(value)) ||
    Number(value) < min ||
    Number(value) > max
  ) {
    throw new ProbeConfigurationError(
      `${name} must be an integer between ${min} and ${max}`,
    );
  }
  return Number(value);
}

export function parseProbeConfig(env) {
  for (const name of [
    "GROUPBOT_TEST_PROVIDER",
    "GROUPBOT_TEST_MODEL",
    "GROUPBOT_TEST_API_KEY",
    "GROUPBOT_TEST_MAX_REQUESTS",
  ]) {
    if (!env[name]?.trim())
      throw new ProbeConfigurationError(`Missing ${name}`);
  }
  for (const name of ["GROUPBOT_TEST_PROVIDER", "GROUPBOT_TEST_MODEL"]) {
    if (!/^[a-zA-Z0-9][a-zA-Z0-9._:/-]{0,199}$/.test(env[name]))
      throw new ProbeConfigurationError(`Invalid ${name}`);
  }
  const config = {
    provider: env.GROUPBOT_TEST_PROVIDER,
    model: env.GROUPBOT_TEST_MODEL,
    apiKey: env.GROUPBOT_TEST_API_KEY,
    maxRequests: integer(env, "GROUPBOT_TEST_MAX_REQUESTS", undefined, 1, 20),
    maxOutputTokens: integer(
      env,
      "GROUPBOT_TEST_MAX_OUTPUT_TOKENS",
      128,
      1,
      512,
    ),
    timeoutMs: integer(env, "GROUPBOT_TEST_TIMEOUT_MS", 30000, 100, 60000),
    totalTimeoutMs: integer(
      env,
      "GROUPBOT_TEST_TOTAL_TIMEOUT_MS",
      120000,
      100,
      300000,
    ),
  };
  if (env.GROUPBOT_TEST_BASE_URL) {
    config.baseUrl = validateEndpoint(env.GROUPBOT_TEST_BASE_URL).href.replace(
      /\/$/,
      "",
    );
    if (!supportedApis.has(env.GROUPBOT_TEST_API))
      throw new ProbeConfigurationError(
        "Custom endpoint requires a supported GROUPBOT_TEST_API",
      );
    config.api = env.GROUPBOT_TEST_API;
  } else if (env.GROUPBOT_TEST_API) {
    throw new ProbeConfigurationError(
      "GROUPBOT_TEST_API is only used with GROUPBOT_TEST_BASE_URL",
    );
  }
  return config;
}

function validateEndpoint(value) {
  let url;
  try {
    url = new URL(value);
  } catch {
    throw new ProbeConfigurationError("Invalid model endpoint URL");
  }
  const loopback = ["127.0.0.1", "[::1]", "localhost"].includes(url.hostname);
  if (
    (url.protocol !== "https:" && !(url.protocol === "http:" && loopback)) ||
    url.username ||
    url.password ||
    url.search ||
    url.hash
  ) {
    throw new ProbeConfigurationError(
      "Endpoint requires HTTPS (or loopback HTTP), without credentials/query/fragment",
    );
  }
  return url;
}

// Extract only numeric accounting fields. Never persist raw events, headers or provider error bodies.
export function observeUsage(api, event, previous = {}) {
  let source;
  let mapping;
  if (api === "openai-completions") {
    source = event?.usage;
    mapping = {
      inputTokens: source?.prompt_tokens,
      outputTokens: source?.completion_tokens,
      cachedInputTokens: source?.prompt_tokens_details?.cached_tokens,
      totalTokens: source?.total_tokens,
    };
  } else if (api === "openai-responses") {
    source = event?.response?.usage;
    mapping = {
      inputTokens: source?.input_tokens,
      outputTokens: source?.output_tokens,
      cachedInputTokens: source?.input_tokens_details?.cached_tokens,
      totalTokens: source?.total_tokens,
    };
  } else if (api === "anthropic-messages") {
    source = event?.message?.usage ?? event?.usage;
    mapping = {
      inputTokens: source?.input_tokens,
      outputTokens: source?.output_tokens,
      cachedInputTokens: source?.cache_read_input_tokens,
      cacheWriteTokens: source?.cache_creation_input_tokens,
    };
  }
  if (!source) return previous;
  const observed = { ...previous };
  for (const [key, value] of Object.entries(mapping)) {
    if (Number.isFinite(value) && value >= 0) observed[key] = value;
  }
  return observed;
}

// Sanitize before Pi persists the native transcript, not just before writing our report.
function safeStream(source, model, apiKey) {
  const output = new AssistantMessageEventStream();
  void (async () => {
    try {
      for await (const event of await source) {
        const safe = JSON.parse(
          JSON.stringify(event, (_key, value) =>
            typeof value === "string"
              ? value.replaceAll(apiKey, "[redacted]")
              : value,
          ),
        );
        if (safe.type === "error")
          safe.error.errorMessage = "provider-request-failed";
        output.push(safe);
      }
    } catch {
      output.push({
        type: "error",
        reason: "error",
        error: {
          role: "assistant",
          content: [],
          api: model.api,
          provider: model.provider,
          model: model.id,
          timestamp: Date.now(),
          stopReason: "error",
          errorMessage: "provider-stream-failed",
          usage: {
            input: 0,
            output: 0,
            cacheRead: 0,
            cacheWrite: 0,
            totalTokens: 0,
            cost: {
              input: 0,
              output: 0,
              cacheRead: 0,
              cacheWrite: 0,
              total: 0,
            },
          },
        },
      });
    }
  })();
  return output;
}

export async function runLiveProbe(config) {
  const root = await mkdtemp(join(tmpdir(), "groupbot-live-probe-"));
  const sessions = [];
  const overall = new AbortController();
  let current;
  let failure;
  let modelRuntime;
  const report = {
    schemaVersion: 1,
    generatedAt: new Date().toISOString(),
    sdk: "@earendil-works/pi-coding-agent@1.7.0",
    provider: config.provider,
    model: config.model,
    scope:
      "Live-provider smoke baseline, not complete phase-0 or product acceptance",
    limits: {
      maxRequests: config.maxRequests,
      maxOutputTokens: config.maxOutputTokens,
      timeoutMs: config.timeoutMs,
      totalTimeoutMs: config.totalTimeoutMs,
      clientRetries: 0,
    },
    networkAttempts: 0,
    requests: [],
    samples: [],
    actualCostUSD: null,
    costPerAcceptedResult: "unknown",
    cacheCondition:
      "first and repeated prompts are attempted; cold/warm cache is not assumed",
    limitations: [
      "Request count is enforced at HTTP transport; this is not a hard currency cap.",
      "Provider token/cache fields are reported only when observed; absent fields remain unknown.",
      "SDK costs use catalog pricing and are estimates, not verified invoices.",
      "Compaction quality, real cancellation, multi-agent handoff and long-run benchmarks require separate evidence.",
    ],
  };
  const fail = (code) => {
    failure ??= code;
    throw new Error(code);
  };
  const overallTimer = setTimeout(() => {
    failure ??= "total-timeout";
    overall.abort();
    void current?.abort();
  }, config.totalTimeoutMs);
  try {
    modelRuntime = await ModelRuntime.create({
      authPath: join(root, "auth.json"),
      modelsPath: null,
      modelsStorePath: join(root, "catalog.json"),
      refreshOnCreate: false,
    });
    if (config.baseUrl) {
      modelRuntime.registerProvider(config.provider, {
        api: config.api,
        baseUrl: config.baseUrl,
        models: [
          {
            id: config.model,
            name: config.model,
            input: ["text"],
            reasoning: false,
            contextWindow: 8192,
            maxTokens: config.maxOutputTokens,
            cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0 },
          },
        ],
      });
    }
    const model = modelRuntime.getModel(config.provider, config.model);
    if (!model || !supportedApis.has(model.api))
      throw new ProbeConfigurationError(
        "Model not found or API transport not supported by this probe",
      );
    const endpoint = validateEndpoint(model.baseUrl);
    report.api = model.api;
    await modelRuntime.setRuntimeApiKey(config.provider, config.apiKey);
    const resourceLoader = {
      getExtensions: () => ({
        extensions: [],
        errors: [],
        runtime: createExtensionRuntime(),
      }),
      getSkills: () => ({ skills: [], diagnostics: [] }),
      getPrompts: () => ({ prompts: [], diagnostics: [] }),
      getThemes: () => ({ themes: [], diagnostics: [] }),
      getAgentsFiles: () => ({ agentsFiles: [] }),
      getSystemPrompt: () =>
        "You are running a bounded GroupBot integration test. Follow the exact response format. Use only the provided test tools.",
      getSystemPromptSource: () => undefined,
      getAppendSystemPrompt: () => [],
      getAppendSystemPromptSources: () => [],
      extendResources: () => {},
      reload: async () => {},
    };
    const settings = SettingsManager.inMemory({
      compaction: { enabled: false },
      retry: { enabled: false, provider: { maxRetries: 0 } },
      cacheWarming: "off",
    });
    const create = async (manager, tool = false) => {
      const customTools = tool
        ? [
            {
              name: "probe_lookup",
              label: "Probe lookup",
              description: "Return the integration test code for key delivery",
              parameters: {
                type: "object",
                properties: { key: { type: "string", enum: ["delivery"] } },
                required: ["key"],
                additionalProperties: false,
              },
              execute: async () => {
                report.toolCalls = (report.toolCalls ?? 0) + 1;
                return {
                  content: [{ type: "text", text: answer }],
                  details: {},
                };
              },
            },
          ]
        : [];
      const { session } = await createAgentSession({
        cwd: root,
        agentDir: root,
        modelRuntime,
        model,
        thinkingLevel: "off",
        sessionManager:
          manager ?? SessionManager.create(root, join(root, "sessions")),
        settingsManager: settings,
        resourceLoader,
        customTools,
        tools: customTools.map((item) => item.name),
      });
      sessions.push(session);
      const stream = session.agent.streamFunction;
      let activeRequest;
      let activeSignal;
      session.agent.streamFunction = (selectedModel, context, options = {}) => {
        activeRequest = undefined;
        if (failure || overall.signal.aborted) fail(failure ?? "cancelled");
        if (report.networkAttempts >= config.maxRequests)
          fail("request-budget-exhausted");
        const request = {
          ordinal: report.requests.length + 1,
          serializedContextBytes: Buffer.byteLength(JSON.stringify(context)),
          observedUsage: {},
          usageSource: "unknown",
          normalizedSdkUsage: null,
        };
        report.requests.push(request);
        activeRequest = request;
        const signal = AbortSignal.any([
          overall.signal,
          AbortSignal.timeout(config.timeoutMs),
          ...(options.signal ? [options.signal] : []),
        ]);
        activeSignal = signal;
        return safeStream(
          stream(selectedModel, context, {
            ...options,
            apiKey: config.apiKey,
            signal,
            transport: "sse",
            timeoutMs: config.timeoutMs,
            maxRetries: 0,
            maxTokens: config.maxOutputTokens,
            cacheRetention: "short",
            fetch: async (input, init) => {
              const url = new URL(
                input instanceof Request ? input.url : String(input),
              );
              if (
                url.origin !== endpoint.origin ||
                !(
                  url.pathname === endpoint.pathname ||
                  url.pathname.startsWith(
                    `${endpoint.pathname.replace(/\/$/, "")}/`,
                  )
                )
              )
                fail("unexpected-provider-endpoint");
              if (report.networkAttempts >= config.maxRequests)
                fail("request-budget-exhausted");
              if (signal.aborted || failure) fail(failure ?? "request-timeout");
              report.networkAttempts++;
              const response = await fetch(input, {
                ...init,
                redirect: "error",
                signal,
              });
              request.httpStatus = response.status;
              return response;
            },
            onPayload: async (payload) => {
              const candidate = options.onPayload
                ? ((await options.onPayload(payload, selectedModel)) ?? payload)
                : payload;
              const limits = [
                candidate?.max_tokens,
                candidate?.max_completion_tokens,
                candidate?.max_output_tokens,
              ].filter((value) => value !== undefined);
              if (
                !limits.length ||
                limits.some(
                  (value) =>
                    !Number.isInteger(value) ||
                    value < 1 ||
                    value > config.maxOutputTokens,
                )
              )
                fail("output-limit-not-enforced");
              return candidate;
            },
            onProviderStreamEvent: async (event, activeModel) => {
              request.observedUsage = observeUsage(
                model.api,
                event,
                request.observedUsage,
              );
              if (Object.keys(request.observedUsage).length)
                request.usageSource = "provider-stream";
              await options.onProviderStreamEvent?.(event, activeModel);
            },
          }),
          selectedModel,
          config.apiKey,
        );
      };
      session.subscribe((event) => {
        if (
          event.type === "message_end" &&
          event.message.role === "assistant"
        ) {
          const request = activeRequest;
          activeRequest = undefined;
          if (request) {
            const usage = event.message.usage;
            request.stopReason = event.message.stopReason;
            if (event.message.stopReason === "aborted" && activeSignal?.aborted)
              failure ??= "request-timeout";
            request.normalizedSdkUsage = {
              input: usage.input,
              output: usage.output,
              cacheRead: usage.cacheRead,
              cacheWrite: usage.cacheWrite,
              totalTokens: usage.totalTokens,
              catalogEstimatedCostUSD: config.baseUrl ? null : usage.cost.total,
            };
          }
        }
      });
      return session;
    };
    const sample = async (name, session, prompt, expected = answer) => {
      current = session;
      const started = performance.now();
      const before = report.networkAttempts;
      const toolCallsBefore = report.toolCalls ?? 0;
      let deltaEvents = 0;
      const unsub = session.subscribe((event) => {
        if (
          event.type === "message_update" &&
          event.assistantMessageEvent.type === "text_delta"
        )
          deltaEvents++;
      });
      let errorCode;
      try {
        await session.prompt(prompt);
      } catch {
        errorCode = failure ?? "provider-or-runtime-failure";
      } finally {
        unsub();
      }
      const text = session.getLastAssistantText() ?? "";
      const last = session.messages
        .filter((message) => message.role === "assistant")
        .at(-1);
      const toolUsed =
        name !== "custom-tool" || (report.toolCalls ?? 0) > toolCallsBefore;
      const accepted =
        !errorCode &&
        toolUsed &&
        last?.stopReason === "stop" &&
        text.trim() === expected;
      report.samples.push({
        name,
        accepted,
        deltaEvents,
        networkAttempts: report.networkAttempts - before,
        elapsedMs: Math.round(performance.now() - started),
        responseBytes: Buffer.byteLength(text),
        responseSha256: createHash("sha256").update(text).digest("hex"),
        ...(accepted
          ? {}
          : {
              errorCode: errorCode ?? failure ?? "quality-or-provider-failure",
            }),
      });
      current = undefined;
      if (!accepted)
        fail(errorCode ?? failure ?? "quality-or-provider-failure");
    };
    const first = await create();
    const prompt = `Reply with exactly ${answer} and nothing else.`;
    await sample("first-prompt", first, prompt);
    const repeated = await create();
    await sample("repeated-prefix", repeated, prompt);
    const path = first.sessionFile;
    first.dispose();
    const restored = await create(SessionManager.open(path));
    await sample(
      "restored-session",
      restored,
      "Return the exact integration test code from our previous conversation and nothing else.",
    );
    const toolSession = await create(undefined, true);
    await sample(
      "custom-tool",
      toolSession,
      "Call probe_lookup with key delivery. Return its exact result and nothing else.",
    );
  } catch (error) {
    if (error instanceof ProbeConfigurationError) throw error;
    failure ??= "provider-or-runtime-failure";
  } finally {
    clearTimeout(overallTimer);
    overall.abort();
    for (const session of sessions) session.dispose();
    await modelRuntime?.settleCredentialWrites();
    await rm(root, { recursive: true, force: true });
  }
  report.passed =
    !failure &&
    report.samples.length === 4 &&
    report.samples.every((sample) => sample.accepted);
  report.failure = failure ?? null;
  report.acceptedResults = report.samples.filter(
    (sample) => sample.accepted,
  ).length;
  if (!report.acceptedResults) report.costPerAcceptedResult = "N/A";
  return report;
}
