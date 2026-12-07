import assert from "node:assert/strict";
import test from "node:test";

// The Extension is a thin transport: it must register the directory tool even in
// a private chat (no group id) and forward the capability header unchanged.
type Tool = {
  name: string;
  execute: (id: string, params: unknown, signal?: AbortSignal) => Promise<{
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
