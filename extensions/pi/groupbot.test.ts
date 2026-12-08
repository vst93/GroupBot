import assert from "node:assert/strict";
import test from "node:test";

// The Extension is a thin transport: it must register the directory tool even in
// a private chat (no group id) and forward the capability header unchanged.
type Tool = {
  name: string;
  execute: (
    id: string,
    params: unknown,
    signal?: AbortSignal,
  ) => Promise<{
    content: { type: string; text: string }[];
    isError: boolean;
  }>;
};

async function loadExtension(env: Record<string, string | undefined>) {
  for (const [key, value] of Object.entries(env)) {
    if (value === undefined) delete process.env[key];
    else process.env[key] = value;
  }
  const tools: Tool[] = [];
  const module = await import("./groupbot.ts");
  module.default({
    registerCommand: () => undefined,
    registerTool: (tool: Tool) => tools.push(tool),
    on: () => undefined,
  } as never);
  return tools;
}

test("registers the directory tool in a private chat", async () => {
  const calls: { url: string; auth: string }[] = [];
  globalThis.fetch = (async (input: RequestInfo | URL, init?: RequestInit) => {
    calls.push({
      url: String(input),
      auth: new Headers(init?.headers).get("Authorization") ?? "",
    });
    return new Response(
      JSON.stringify({
        AgentID: "agent-1",
        AgentName: "原生甲",
        Groups: [
          {
            ID: "g1",
            Name: "工程组",
            Members: [{ AgentID: "agent-2", Name: "原生乙" }],
          },
        ],
      }),
      { status: 200, headers: { "Content-Type": "application/json" } },
    );
  }) as typeof fetch;
  const tools = await loadExtension({
    GROUPBOT_NATIVE_API_URL: "http://127.0.0.1:1",
    GROUPBOT_NATIVE_CAPABILITY: "cap",
    GROUPBOT_NATIVE_GROUP_ID: undefined,
  });
  const directory = tools.find((t) => t.name === "groupbot_directory");
  assert.ok(directory, "directory tool must exist without a group id");
  // The group-only collaboration tool stays unregistered without a group.
  assert.equal(
    tools.find((t) => t.name === "groupbot_collaborate"),
    undefined,
  );
  const result = await directory.execute("call-1", {});
  assert.equal(result.isError, false);
  assert.match(result.content[0].text, /原生乙/);
  assert.match(calls[0].url, /\/api\/v1\/native\/directory/);
  assert.equal(calls[0].auth, "Bearer cap");
  delete process.env.GROUPBOT_NATIVE_API_URL;
  delete process.env.GROUPBOT_NATIVE_CAPABILITY;
});

test("fails closed when the directory endpoint refuses", async () => {
  globalThis.fetch = (async () =>
    new Response("{}", { status: 401 })) as typeof fetch;
  const tools = await loadExtension({
    GROUPBOT_NATIVE_API_URL: "http://127.0.0.1:1",
    GROUPBOT_NATIVE_CAPABILITY: "cap",
    GROUPBOT_NATIVE_GROUP_ID: undefined,
  });
  const result = await tools
    .find((t) => t.name === "groupbot_directory")!
    .execute("call-2", {});
  assert.equal(result.isError, true);
  delete process.env.GROUPBOT_NATIVE_API_URL;
  delete process.env.GROUPBOT_NATIVE_CAPABILITY;
});

test("a refused tool blocks the call but never terminates the run", async () => {
  const handlers: Record<string, (event: unknown) => unknown> = {};
  globalThis.fetch = (async () =>
    new Response("{}", { status: 200 })) as typeof fetch;
  // Env is read while the Extension loads, so set it before importing.
  process.env.GROUPBOT_NATIVE_API_URL = "http://127.0.0.1:1";
  process.env.GROUPBOT_NATIVE_CAPABILITY = "cap";
  delete process.env.GROUPBOT_NATIVE_GROUP_ID;
  delete process.env.GROUPBOT_NATIVE_TOOLS;
  const module = await import("./groupbot.ts");
  module.default({
    registerCommand: () => undefined,
    registerTool: () => undefined,
    on: (name: string, handler: (event: unknown) => unknown) => {
      handlers[name] = handler;
    },
  } as never);
  const gate = handlers.tool_call;
  assert.ok(gate, "tool_call handler must be registered");
  // GroupBot's own tools are always permitted.
  assert.equal(gate({ toolName: "groupbot_memory", input: {} }), undefined);
  // A foreign tool is blocked with an actionable reason, but the Run continues
  // so the model can still answer the user.
  const refusal = gate({ toolName: "bash", input: {} }) as {
    block: boolean;
    reason: string;
    terminate?: boolean;
  };
  assert.equal(refusal.block, true);
  assert.equal(refusal.terminate, undefined);
  assert.match(refusal.reason, /bash/);
  delete process.env.GROUPBOT_NATIVE_API_URL;
  delete process.env.GROUPBOT_NATIVE_CAPABILITY;
});

test("the Owner's explicit opt-in allows foreign tools", async () => {
  const handlers: Record<string, (event: unknown) => unknown> = {};
  // The policy is read at load time, so this case loads a fresh instance.
  process.env.GROUPBOT_NATIVE_TOOLS = "allow";
  delete process.env.GROUPBOT_NATIVE_API_URL;
  delete process.env.GROUPBOT_NATIVE_CAPABILITY;
  const module = await import("./groupbot.ts");
  module.default({
    registerCommand: () => undefined,
    registerTool: () => undefined,
    on: (name: string, handler: (event: unknown) => unknown) => {
      handlers[name] = handler;
    },
  } as never);
  assert.equal(handlers.tool_call({ toolName: "bash", input: {} }), undefined);
  delete process.env.GROUPBOT_NATIVE_TOOLS;
});

test("registers Owner-approved MCP servers from the run environment", async () => {
  const registered: { name: string; config: Record<string, unknown> }[] = [];
  process.env.GROUPBOT_NATIVE_MCP_SERVERS = JSON.stringify([
    {
      name: "docs",
      transport: "http",
      target: "https://example.com/mcp",
      headers: { Authorization: "Bearer ${DOCS_TOKEN}" },
      description: "Product docs",
    },
    {
      name: "files",
      transport: "stdio",
      target: "/usr/bin/mcp-files",
      args: ["--root", "/work"],
    },
  ]);
  delete process.env.GROUPBOT_NATIVE_API_URL;
  delete process.env.GROUPBOT_NATIVE_CAPABILITY;
  const module = await import("./groupbot.ts");
  module.default({
    registerCommand: () => undefined,
    registerTool: () => undefined,
    on: () => undefined,
    registerMcpServer: (name: string, config: Record<string, unknown>) => {
      registered.push({ name, config });
    },
  } as never);
  assert.equal(registered.length, 2);
  // HTTP keeps the ${ENV} reference rather than a literal secret.
  assert.equal(registered[0].name, "docs");
  assert.equal(registered[0].config.url, "https://example.com/mcp");
  assert.deepEqual(registered[0].config.headers, {
    Authorization: "Bearer ${DOCS_TOKEN}",
  });
  // stdio maps to command/args, not a shell string.
  assert.equal(registered[1].name, "files");
  assert.equal(registered[1].config.command, "/usr/bin/mcp-files");
  assert.deepEqual(registered[1].config.args, ["--root", "/work"]);
  delete process.env.GROUPBOT_NATIVE_MCP_SERVERS;
});

test("a malformed MCP list does not stop the run", async () => {
  const registered: string[] = [];
  process.env.GROUPBOT_NATIVE_MCP_SERVERS = "{not json";
  delete process.env.GROUPBOT_NATIVE_API_URL;
  delete process.env.GROUPBOT_NATIVE_CAPABILITY;
  const module = await import("./groupbot.ts");
  module.default({
    registerCommand: () => undefined,
    registerTool: () => undefined,
    on: () => undefined,
    registerMcpServer: (name: string) => registered.push(name),
  } as never);
  assert.deepEqual(registered, []);
  delete process.env.GROUPBOT_NATIVE_MCP_SERVERS;
});
