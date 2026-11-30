import { createHash } from "node:crypto";
import { copyFile, open, readFile, rename } from "node:fs/promises";
import { basename, join } from "node:path";
import {
  type AssistantMessage,
  type AssistantMessageEvent,
  type Api,
  type Model,
} from "@earendil-works/pi-ai";
import { AssistantMessageEventStream } from "@earendil-works/pi-ai/utils/event-stream";
import {
  createAgentSession,
  createExtensionRuntime,
  ModelRuntime,
  SessionManager,
  SettingsManager,
  type AgentSession,
  type ResourceLoader,
} from "@earendil-works/pi-coding-agent";

const frameLimit = 2 * 1024 * 1024;
const outputLimit = 64 * 1024;
process.umask(0o077);
// stdout is exclusively the versioned protocol. Never forward SDK diagnostics.
console.log = console.info = console.warn = console.error = () => {};
interface Message {
  role: "user" | "assistant";
  content: string;
  source_id: string;
}
interface Request {
  run_id: string;
  session_id: string;
  last_committed_run_id: string;
  context_hash: string;
  context: { system: string; messages: Message[] };
  model: {
    provider: string;
    model: string;
    api: Api;
    base_url: string;
    api_key: string;
    context_window: number;
    max_output_tokens: number;
    timeout_ms: number;
  };
}
interface Usage {
  source: string;
  provider: string;
  model: string;
  api: string;
  network_attempts: number;
  input_tokens?: number;
  output_tokens?: number;
  cached_input_tokens?: number;
  cache_write_tokens?: number;
  cost_usd: null;
}
interface Result {
  text: string;
  usage: Usage;
  receipt: {
    run_id: string;
    session_id: string;
    context_hash: string;
    native_file: string;
    restored: boolean;
    replayed: boolean;
  };
}
interface Receipt {
  fingerprint: string;
  lineage: string;
  after: string;
  after_hashes?: string[];
  result: Result;
}
class Failure extends Error {}
const hash = (value: unknown) =>
  createHash("sha256").update(JSON.stringify(value)).digest("hex");
const knownApis = new Set([
  "openai-completions",
  "openai-responses",
  "anthropic-messages",
]);
let active: Request | undefined;
let session: AgentSession | undefined;
let usage: Usage | undefined;
let initialized = false;
let started = false;
const abort = new AbortController();
function send(value: unknown, terminal = false) {
  const line = JSON.stringify(value) + "\n";
  if (Buffer.byteLength(line) > frameLimit) process.exit(2);
  process.stdout.write(line, () => {
    if (terminal) process.exit(0);
  });
}
function cancel() {
  abort.abort();
  void session?.abort().catch(() => {});
}
process.on("SIGTERM", cancel);
async function durable(path: string, body: unknown) {
  const temporary = path + ".tmp";
  const file = await open(temporary, "w", 0o600);
  try {
    await file.writeFile(JSON.stringify(body));
    await file.sync();
  } finally {
    await file.close();
  }
  await rename(temporary, path);
  const directory = await open(process.cwd(), "r");
  try {
    await directory.sync();
  } finally {
    await directory.close();
  }
}
async function receipt(path: string): Promise<Receipt | undefined> {
  try {
    return JSON.parse(await readFile(path, "utf8")) as Receipt;
  } catch (error) {
    if ((error as NodeJS.ErrnoException).code === "ENOENT") return undefined;
    throw new Failure("native_state_invalid");
  }
}
function observe(api: Api, event: unknown) {
  if (!usage || typeof event !== "object" || event === null) return;
  const e = event as Record<string, any>;
  const source =
    api === "openai-responses"
      ? e.response?.usage
      : api === "anthropic-messages"
        ? (e.message?.usage ?? e.usage)
        : e.usage;
  if (!source) return;
  const values =
    api === "openai-completions"
      ? {
          input_tokens: source.prompt_tokens,
          output_tokens: source.completion_tokens,
          cached_input_tokens: source.prompt_tokens_details?.cached_tokens,
        }
      : {
          input_tokens: source.input_tokens,
          output_tokens: source.output_tokens,
          cached_input_tokens:
            api === "anthropic-messages"
              ? source.cache_read_input_tokens
              : source.input_tokens_details?.cached_tokens,
          cache_write_tokens: source.cache_creation_input_tokens,
        };
  for (const [key, value] of Object.entries(values)) {
    if (Number.isSafeInteger(value) && value >= 0) {
      (usage as unknown as Record<string, unknown>)[key] = value;
      usage.source = "provider-stream";
    }
  }
}
const zeroUsage = {
  input: 0,
  output: 0,
  cacheRead: 0,
  cacheWrite: 0,
  totalTokens: 0,
  cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, total: 0 },
};
function safeStream(
  source: ReturnType<AgentSession["agent"]["streamFunction"]>,
  model: Model<Api>,
  secret: string,
) {
  const output = new AssistantMessageEventStream();
  void (async () => {
    try {
      for await (const event of await source) {
        const safe = JSON.parse(
          JSON.stringify(event, (_key, value) =>
            typeof value === "string"
              ? value.replaceAll(secret, "[redacted]")
              : value,
          ),
        ) as AssistantMessageEvent;
        if (safe.type === "error")
          safe.error.errorMessage = "provider_request_failed";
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
          errorMessage: "provider_request_failed",
          usage: structuredClone(zeroUsage),
        },
      });
    }
  })();
  return output;
}
async function run(request: Request): Promise<Result> {
  const { model, context } = request;
  const uuid = /^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$/;
  if (
    !/^[a-f0-9]{64}$/.test(request.context_hash) ||
    !uuid.test(request.run_id) ||
    !uuid.test(request.session_id) ||
    !knownApis.has(model.api) ||
    !model.api_key ||
    model.api_key.length > 4096 ||
    !context.messages.length ||
    context.messages.at(-1)?.role !== "user"
  )
    throw new Failure("invalid_request");
  const endpoint = new URL(model.base_url);
  if (
    (endpoint.protocol !== "https:" &&
      !(
        endpoint.protocol === "http:" &&
        ["localhost", "127.0.0.1", "[::1]"].includes(endpoint.hostname)
      )) ||
    endpoint.username ||
    endpoint.password ||
    endpoint.search ||
    endpoint.hash
  )
    throw new Failure("invalid_endpoint");
  if (
    !Number.isInteger(model.max_output_tokens) ||
    model.max_output_tokens < 1 ||
    model.max_output_tokens > 4096 ||
    !Number.isInteger(model.context_window) ||
    model.context_window < 1024 ||
    model.context_window > 2000000 ||
    !Number.isInteger(model.timeout_ms) ||
    model.timeout_ms < 100 ||
    model.timeout_ms > 120000
  )
    throw new Failure("invalid_limits");
  usage = {
    source: "unknown",
    provider: model.provider,
    model: model.model,
    api: model.api,
    network_attempts: 0,
    cost_usd: null,
  };
  const { api_key: _secret, ...publicModel } = model;
  const fingerprint = hash({ ...request, model: publicModel });
  const root = process.cwd();
  const receiptPath = join(root, request.run_id + ".receipt.json");
  const cached = await receipt(receiptPath);
  if (cached) {
    if (cached.fingerprint !== fingerprint) throw new Failure("batch_conflict");
    return {
      ...cached.result,
      receipt: { ...cached.result.receipt, replayed: true },
    };
  }
  // Only committed business history may authorize restoration of a native snapshot.
  const previous =
    request.last_committed_run_id && uuid.test(request.last_committed_run_id)
      ? await receipt(
          join(root, request.last_committed_run_id + ".receipt.json"),
        )
      : undefined;
  const lineage = hash({ model: publicModel, system: context.system });
  const history = context.messages
    .slice(0, -1)
    .map(({ role, content }) => ({ role, content }));
  let manager: SessionManager;
  let restored = false;
  const historyHashes = history.map(hash);
  const prefixLength = previous?.after_hashes?.length ?? history.length;
  const compatible = previous?.after_hashes
    ? prefixLength <= history.length &&
      previous.after_hashes.every(
        (value, index) => value === historyHashes[index],
      )
    : previous?.after === hash(history);
  let additions = history;
  if (previous && previous.lineage === lineage && compatible) {
    const oldFile = previous.result.receipt.native_file;
    if (!oldFile || basename(oldFile) !== oldFile)
      throw new Failure("native_state_invalid");
    const newFile = join(root, request.run_id + ".jsonl");
    await copyFile(join(root, oldFile), newFile);
    manager = SessionManager.open(newFile);
    restored = true;
    additions = history.slice(prefixLength);
  } else {
    manager = SessionManager.create(root, root);
  }
  for (const message of additions) {
    if (message.role === "user")
      manager.appendMessage({
        role: "user",
        content: message.content.replaceAll(model.api_key, "[redacted]"),
        timestamp: Date.now(),
      });
    else
      manager.appendMessage({
        role: "assistant",
        content: [
          {
            type: "text",
            text: message.content.replaceAll(model.api_key, "[redacted]"),
          },
        ],
        api: model.api,
        provider: model.provider,
        model: model.model,
        usage: structuredClone(zeroUsage),
        stopReason: "stop",
        timestamp: Date.now(),
      });
  }
  manager.appendCustomEntry("groupbot.context_batch", {
    run_id: request.run_id,
    context_hash: request.context_hash,
    mode: restored ? "native_restore" : "bounded_rebuild",
  });
  const modelRuntime = await ModelRuntime.create({
    authPath: join(root, "auth.json"),
    modelsPath: null,
    modelsStorePath: join(root, "models-cache.json"),
    refreshOnCreate: false,
  });
  modelRuntime.registerProvider(model.provider, {
    api: model.api,
    apiKey: model.api_key,
    baseUrl: model.base_url,
    models: [
      {
        id: model.model,
        name: model.model,
        reasoning: false,
        input: ["text"],
        contextWindow: model.context_window,
        maxTokens: model.max_output_tokens,
        cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0 },
      },
    ],
  });
  const loader: ResourceLoader = {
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
      context.system.replaceAll(model.api_key, "[redacted]"),
    getSystemPromptSource: () => undefined,
    getAppendSystemPrompt: () => [],
    getAppendSystemPromptSources: () => [],
    extendResources: () => {},
    reload: async () => {},
  };
  ({ session } = await createAgentSession({
    cwd: root,
    agentDir: root,
    modelRuntime,
    model: modelRuntime.getModel(model.provider, model.model),
    thinkingLevel: "off",
    tools: [],
    customTools: [],
    resourceLoader: loader,
    sessionManager: manager,
    settingsManager: SettingsManager.inMemory({
      compaction: { enabled: false },
      retry: { enabled: false, provider: { maxRetries: 0 } },
      cacheWarming: "off",
    }),
  }));
  const original = session.agent.streamFunction;
  let failure: string | undefined;
  const fail = (code: string): never => {
    failure = code;
    throw new Failure(code);
  };
  const signal = AbortSignal.any([
    abort.signal,
    AbortSignal.timeout(model.timeout_ms),
  ]);
  signal.addEventListener(
    "abort",
    () => {
      void session?.abort().catch(() => {});
    },
    { once: true },
  );
  session.agent.streamFunction = (selected, transcript, options = {}) =>
    safeStream(
      original(selected, transcript, {
        ...options,
        apiKey: model.api_key,
        signal: AbortSignal.any([
          signal,
          ...(options.signal ? [options.signal] : []),
        ]),
        transport: "sse",
        timeoutMs: model.timeout_ms,
        maxRetries: 0,
        maxTokens: model.max_output_tokens,
        fetch: async (input, init) => {
          const url = new URL(
            input instanceof globalThis.Request ? input.url : String(input),
          );
          if (
            url.origin !== endpoint.origin ||
            !(
              url.pathname === endpoint.pathname ||
              url.pathname.startsWith(
                endpoint.pathname.replace(/\/$/, "") + "/",
              )
            )
          )
            fail("unexpected_endpoint");
          if (usage!.network_attempts >= 1) fail("request_budget_exceeded");
          if (signal.aborted) fail("cancelled");
          usage!.network_attempts++;
          return fetch(input, { ...init, redirect: "error", signal });
        },
        onPayload: async (payload) => {
          const value = payload as Record<string, unknown>;
          const limits = [
            value.max_tokens,
            value.max_completion_tokens,
            value.max_output_tokens,
          ].filter((v) => v !== undefined);
          if (
            !limits.length ||
            limits.some(
              (v) =>
                !Number.isInteger(v) ||
                Number(v) < 1 ||
                Number(v) > model.max_output_tokens,
            )
          )
            fail("output_limit_not_enforced");
          // Conservative admission bound. This is not an observed token count.
          if (
            Buffer.byteLength(JSON.stringify(payload)) +
              model.max_output_tokens >
            model.context_window
          )
            fail("model_context_budget_exceeded");
          return payload;
        },
        onProviderStreamEvent: async (event) => {
          observe(model.api, event);
        },
      }),
      selected,
      model.api_key,
    );
  let pending = "";
  let total = 0;
  let final: AssistantMessage | undefined;
  const emit = (text: string) => {
    if (text)
      send({
        jsonrpc: "2.0",
        method: "delta",
        params: { run_id: request.run_id, text },
      });
  };
  session.subscribe((event) => {
    if (
      event.type === "message_update" &&
      event.assistantMessageEvent.type === "text_delta"
    ) {
      pending += event.assistantMessageEvent.delta;
      total += Buffer.byteLength(event.assistantMessageEvent.delta);
      if (total > outputLimit) {
        failure = "output_limit_exceeded";
        cancel();
        return;
      }
      // Hold possible secret suffixes so a key split across chunks cannot leak.
      pending = pending.replaceAll(model.api_key, "[redacted]");
      let end = Math.max(0, pending.length - model.api_key.length + 1);
      if (end > 0 && /[\uDC00-\uDFFF]/.test(pending[end] ?? "")) end--;
      emit(pending.slice(0, end));
      pending = pending.slice(end);
    }
    if (event.type === "message_end" && event.message.role === "assistant")
      final = event.message;
  });
  try {
    if (signal.aborted) throw new Failure("cancelled");
    await session.prompt(
      context.messages.at(-1)!.content.replaceAll(model.api_key, "[redacted]"),
    );
    if (failure) throw new Failure(failure);
    if (signal.aborted) throw new Failure("cancelled");
    if (
      !final ||
      final.stopReason === "error" ||
      final.stopReason === "aborted" ||
      final.stopReason === "toolUse"
    )
      throw new Failure("provider_request_failed");
    emit(pending.replaceAll(model.api_key, "[redacted]"));
    const text = final.content
      .filter((part) => part.type === "text")
      .map((part) => part.text)
      .join("");
    if (Buffer.byteLength(text) > outputLimit)
      throw new Failure("output_limit_exceeded");
    const file = manager.getSessionFile();
    if (!file) throw new Failure("native_state_invalid");
    const handle = await open(file, "r");
    try {
      await handle.sync();
    } finally {
      await handle.close();
    }
    const result: Result = {
      text,
      usage: usage!,
      receipt: {
        run_id: request.run_id,
        session_id: request.session_id,
        context_hash: request.context_hash,
        native_file: basename(file),
        restored,
        replayed: false,
      },
    };
    const afterMessages = [
      ...context.messages.map(({ role, content }) => ({ role, content })),
      { role: "assistant", content: text },
    ];
    await durable(receiptPath, {
      fingerprint,
      lineage,
      after: hash(afterMessages),
      after_hashes: afterMessages.map(hash),
      result,
    } satisfies Receipt);
    return result;
  } finally {
    session.dispose();
  }
}

let buffer = "";
process.stdin.setEncoding("utf8");
process.stdin.on("data", (chunk: string) => {
  buffer += chunk;
  if (Buffer.byteLength(buffer) > frameLimit) process.exit(2);
  let index: number;
  while ((index = buffer.indexOf("\n")) >= 0) {
    const line = buffer.slice(0, index);
    buffer = buffer.slice(index + 1);
    let message: { jsonrpc: string; id?: number; method: string; params?: any };
    try {
      message = JSON.parse(line);
    } catch {
      process.exit(2);
    }
    if (message.jsonrpc !== "2.0") process.exit(2);
    if (
      message.method === "initialize" &&
      !initialized &&
      message.params?.version === 1
    ) {
      initialized = true;
      send({
        jsonrpc: "2.0",
        id: message.id,
        result: {
          version: 1,
          max_frame_bytes: frameLimit,
          sdk: "1.7.0",
          tools: false,
        },
      });
    } else if (message.method === "run" && initialized && !started) {
      started = true;
      active = message.params as Request;
      void run(active).then(
        (result) => send({ jsonrpc: "2.0", id: message.id, result }, true),
        (error) =>
          send(
            {
              jsonrpc: "2.0",
              id: message.id,
              error: {
                code: error instanceof Failure ? error.message : "worker_error",
                usage,
              },
            },
            true,
          ),
      );
    } else if (
      message.method === "cancel" &&
      active &&
      message.params?.run_id === active.run_id
    )
      cancel();
    else
      send(
        { jsonrpc: "2.0", id: message.id, error: { code: "protocol_error" } },
        true,
      );
  }
});
process.stdin.on("end", cancel);
