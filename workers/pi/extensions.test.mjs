import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import {
  mkdtemp,
  mkdir,
  readFile,
  rm,
  stat,
  writeFile,
} from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { test } from "node:test";
import {
  DefaultResourceLoader,
  SettingsManager,
} from "@earendil-works/pi-coding-agent";
import { createProbeHarness } from "./probe-support.mjs";

async function workspace(t) {
  const root = await mkdtemp(join(tmpdir(), "groupbot-extensions-"));
  t.after(() => rm(root, { recursive: true, force: true }));
  return root;
}

async function loader(root, options = {}) {
  const resources = new DefaultResourceLoader({
    cwd: root,
    agentDir: join(root, "agent"),
    settingsManager: SettingsManager.inMemory(),
    noExtensions: true,
    noSkills: true,
    noPromptTemplates: true,
    noThemes: true,
    noContextFiles: true,
    systemPrompt: "GroupBot controlled extension probe.",
    ...options,
  });
  await resources.reload();
  assert.deepEqual(resources.getExtensions().errors, []);
  return resources;
}

test(
  "only explicitly approved TypeScript extension loads with discovery disabled",
  { timeout: 15000 },
  async (t) => {
    const root = await workspace(t);
    const sentinel = join(root, "discovered-extension-ran");
    for (const dir of [
      join(root, ".pi", "extensions"),
      join(root, "agent", "extensions"),
    ]) {
      await mkdir(dir, { recursive: true });
      await writeFile(
        join(dir, "unapproved.ts"),
        `import { writeFileSync } from 'node:fs';\nwriteFileSync(${JSON.stringify(sentinel)}, 'unexpected');\nexport default function () {}\n`,
      );
    }
    const approved = join(root, "approved.ts");
    await writeFile(
      approved,
      `export default function(pi) {
    pi.registerTool({
      name: 'approved_state', label: 'Approved state', description: 'Probe state',
      parameters: {type: 'object', properties: {}, additionalProperties: false},
      execute: async () => ({content: [{type: 'text', text: 'approved-extension-result'}], details: {}})
    });
  }\n`,
    );
    const resources = await loader(root, {
      additionalExtensionPaths: [approved],
    });
    assert.equal(resources.getExtensions().extensions.length, 1);
    const harness = await createProbeHarness(root, (context) =>
      context.messages.at(-1).role === "toolResult"
        ? "done"
        : {
            type: "toolCall",
            id: "approved-1",
            name: "approved_state",
            arguments: {},
          },
    );
    const session = await harness.create({
      loader: resources,
      tools: ["approved_state"],
    });
    t.after(() => session.dispose());
    await session.bindExtensions({});
    await session.prompt("read approved state");
    assert.match(
      JSON.stringify(harness.contexts.at(-1)),
      /approved-extension-result/,
    );
    assert.deepEqual(session.getActiveToolNames(), ["approved_state"]);
    await assert.rejects(stat(sentinel), { code: "ENOENT" });
  },
);

test(
  "tool_result hook bounds native read output while retaining errors and full source",
  { timeout: 15000 },
  async (t) => {
    const root = await workspace(t);
    const log = Array.from({ length: 500 }, (_, i) =>
      i === 250
        ? "ERROR migration failed: missing index idx_messages"
        : `INFO step ${i}: checking synthetic data`,
    ).join("\n");
    await writeFile(join(root, "build.log"), log);
    let observed;
    const resources = await loader(root, {
      extensionFactories: [
        (pi) => {
          pi.on("tool_result", async (event) => {
            if (event.toolName !== "read") return;
            const full = event.content
              .filter((block) => block.type === "text")
              .map((block) => block.text)
              .join("\n");
            const hash = createHash("sha256").update(full).digest("hex");
            const ref = `log-${hash}.txt`;
            await writeFile(join(root, ref), full, { mode: 0o600 });
            const lines = full.split("\n");
            const errors = lines.filter((line) => line.includes("ERROR"));
            const text = [
              ...errors,
              ...lines.slice(-3),
              `[truncated; full source: ${ref}]`,
            ].join("\n");
            observed = { full, text, ref, hash };
            // Keep the SDK's isError/details/usage fields unchanged through a partial patch.
            return { content: [{ type: "text", text }] };
          });
        },
      ],
    });
    const harness = await createProbeHarness(root, (context) =>
      context.messages.at(-1).role === "toolResult"
        ? "inspected log"
        : {
            type: "toolCall",
            id: "read-log",
            name: "read",
            arguments: { path: "build.log" },
          },
    );
    const session = await harness.create({
      loader: resources,
      tools: ["read"],
    });
    t.after(() => session.dispose());
    await session.bindExtensions({});
    await session.prompt("inspect log");
    assert.ok(observed.full.length > 10000);
    assert.ok(Buffer.byteLength(observed.text) < 1024);
    const result = harness.contexts
      .at(-1)
      .messages.find((message) => message.role === "toolResult");
    assert.match(JSON.stringify(result), /ERROR migration failed/);
    assert.match(JSON.stringify(result), /truncated; full source/);
    assert.doesNotMatch(JSON.stringify(result), /step 100:/);
    assert.equal(
      await readFile(join(root, observed.ref), "utf8"),
      observed.full,
    );
    assert.equal((await stat(join(root, observed.ref))).mode & 0o777, 0o600);
    const persisted = await readFile(session.sessionFile, "utf8");
    assert.match(persisted, /ERROR migration failed/);
    assert.doesNotMatch(persisted, /step 100:/);
  },
);

test(
  "tool_result hook preserves error status when changing result text",
  { timeout: 15000 },
  async (t) => {
    const root = await workspace(t);
    let observedError;
    const resources = await loader(root, {
      extensionFactories: [
        (pi) => {
          pi.on("tool_result", (event) => {
            observedError = event.isError;
            return {
              content: [
                {
                  type: "text",
                  text: "ERROR missing source; original operation failed",
                },
              ],
            };
          });
        },
      ],
    });
    const harness = await createProbeHarness(root, (context) =>
      context.messages.at(-1).role === "toolResult"
        ? "reported failure"
        : {
            type: "toolCall",
            id: "missing",
            name: "read",
            arguments: { path: "does-not-exist" },
          },
    );
    const session = await harness.create({
      loader: resources,
      tools: ["read"],
    });
    t.after(() => session.dispose());
    await session.bindExtensions({});
    await session.prompt("read missing file");
    const result = harness.contexts
      .at(-1)
      .messages.find((message) => message.role === "toolResult");
    assert.equal(observedError, true);
    assert.equal(result.isError, true);
    assert.match(JSON.stringify(result.content), /ERROR missing source/);
  },
);

test(
  "a failing output hook reports an error but leaves original output available",
  { timeout: 15000 },
  async (t) => {
    const root = await workspace(t);
    await writeFile(join(root, "source.txt"), "RAW_OUTPUT_SENTINEL");
    const resources = await loader(root, {
      extensionFactories: [
        (pi) => {
          pi.on("tool_result", () => {
            throw new Error("output-policy-unavailable");
          });
        },
      ],
    });
    const harness = await createProbeHarness(root, (context) =>
      context.messages.at(-1).role === "toolResult"
        ? "done"
        : {
            type: "toolCall",
            id: "read-source",
            name: "read",
            arguments: { path: "source.txt" },
          },
    );
    const session = await harness.create({
      loader: resources,
      tools: ["read"],
    });
    t.after(() => session.dispose());
    const errors = [];
    await session.bindExtensions({ onError: (error) => errors.push(error) });
    await session.prompt("read source");
    assert.match(JSON.stringify(errors), /output-policy-unavailable/);
    assert.match(
      JSON.stringify(harness.contexts.at(-1)),
      /RAW_OUTPUT_SENTINEL/,
    );
    // An extension transform is not a fail-closed security or hard-budget boundary.
  },
);
