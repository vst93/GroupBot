// Test-only helpers. Never import this deterministic provider in production.
import { join } from "node:path";
import { AssistantMessageEventStream } from "@earendil-works/pi-ai";
import {
  createAgentSession,
  createExtensionRuntime,
  ModelRuntime,
  SessionManager,
  SettingsManager,
} from "@earendil-works/pi-coding-agent";

// Real Pi SDK and agent loop; only the provider is deterministic and offline.
// These counts are synthetic, never evidence of actual provider billing or savings.
const usage = {
  input: 20,
  output: 5,
  cacheRead: 3,
  cacheWrite: 0,
  totalTokens: 28,
  cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, total: 0 },
};

export function provider(respond, contexts) {
  return (model, context, options) => {
    contexts.push(structuredClone(context));
    const stream = new AssistantMessageEventStream();
    const message = {
      role: "assistant",
      content: [],
      api: model.api,
      provider: model.provider,
      model: model.id,
      usage: structuredClone(usage),
      stopReason: "stop",
      timestamp: Date.now(),
    };
    queueMicrotask(async () => {
      try {
        const response = await respond(context, options.signal);
        if (options.signal?.aborted) throw new Error("aborted");
        stream.push({ type: "start", partial: message });
        if (typeof response === "string") {
          message.content = [{ type: "text", text: response }];
          stream.push({
            type: "text_start",
            contentIndex: 0,
            partial: message,
          });
          stream.push({
            type: "text_delta",
            contentIndex: 0,
            delta: response,
            partial: message,
          });
          stream.push({
            type: "text_end",
            contentIndex: 0,
            content: response,
            partial: message,
          });
        } else {
          message.content = [response];
          message.stopReason = "toolUse";
        }
        stream.push({ type: "done", reason: message.stopReason, message });
      } catch (error) {
        message.stopReason = options.signal?.aborted ? "aborted" : "error";
        message.errorMessage = error.message;
        stream.push({
          type: "error",
          reason: message.stopReason,
          error: message,
        });
      }
    });
    return stream;
  };
}

export async function createProbeHarness(root, respond = () => "hello") {
  const contexts = [];
  const modelRuntime = await ModelRuntime.create({
    authPath: join(root, "auth.json"),
    modelsPath: null,
    modelsStorePath: join(root, "models-cache.json"),
    refreshOnCreate: false,
  });
  modelRuntime.registerProvider("groupbot-probe", {
    api: "openai-completions",
    apiKey: "offline-probe-only",
    baseUrl: "http://127.0.0.1:1/never-called",
    streamSimple: provider(respond, contexts),
    models: [
      {
        id: "mock",
        name: "Deterministic probe",
        reasoning: false,
        input: ["text"],
        cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0 },
        contextWindow: 8192,
        maxTokens: 512,
      },
    ],
  });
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
    getSystemPrompt: () => "GroupBot offline SDK verification.",
    getSystemPromptSource: () => undefined,
    getAppendSystemPrompt: () => [],
    getAppendSystemPromptSources: () => [],
    extendResources: () => {},
    reload: async () => {},
  };
  const create = async ({
    manager = SessionManager.create(root, join(root, "sessions")),
    customTools = [],
    loader = resourceLoader,
    tools = customTools.map((tool) => tool.name),
  } = {}) => {
    const { session } = await createAgentSession({
      cwd: root,
      agentDir: root,
      modelRuntime,
      model: modelRuntime.getModel("groupbot-probe", "mock"),
      thinkingLevel: "off",
      tools,
      customTools,
      resourceLoader: loader,
      sessionManager: manager,
      settingsManager: SettingsManager.inMemory({
        compaction: { enabled: false },
        retry: { enabled: false },
      }),
    });
    return session;
  };
  return { root, contexts, create };
}
