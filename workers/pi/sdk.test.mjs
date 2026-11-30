import assert from "node:assert/strict";
import {
  appendFile,
  mkdtemp,
  mkdir,
  readFile,
  rm,
  writeFile,
} from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { test } from "node:test";
import { Type } from "typebox";
import { SessionManager } from "@earendil-works/pi-coding-agent";
import { createProbeHarness } from "./probe-support.mjs";

async function fixture(t, respond) {
  const root = await mkdtemp(join(tmpdir(), "groupbot-sdk-"));
  t.after(() => rm(root, { recursive: true, force: true }));
  const harness = await createProbeHarness(root, respond);
  return {
    ...harness,
    create: async (manager, customTools) => {
      const session = await harness.create({ manager, customTools });
      t.after(() => session.dispose());
      return session;
    },
  };
}

test(
  "SDK embeds, streams, persists and restores incremental context and synthetic usage",
  { timeout: 15000 },
  async (t) => {
    const f = await fixture(t);
    const session = await f.create();
    const events = [];
    session.subscribe((event) => events.push(event));
    await session.prompt("first-message");
    assert.equal(session.getLastAssistantText(), "hello");
    assert.ok(
      events.some(
        (e) =>
          e.type === "message_update" &&
          e.assistantMessageEvent.type === "text_delta",
      ),
    );
    assert.ok(events.some((e) => e.type === "agent_settled"));
    const completed = events.filter(
      (e) => e.type === "message_end" && e.message.role === "assistant",
    );
    assert.equal(completed.length, 1);
    assert.equal(completed[0].message.usage.cacheRead, 3);
    const file = session.sessionFile;
    assert.ok(file);
    const entries = (await readFile(file, "utf8"))
      .trim()
      .split("\n")
      .map(JSON.parse);
    assert.equal(
      entries.filter((e) => e.message?.role === "assistant").length,
      1,
    );
    session.dispose();
    const restored = await f.create(SessionManager.open(file));
    await restored.prompt("second-message");
    const users = f.contexts.at(-1).messages.filter((m) => m.role === "user");
    assert.equal(users.length, 2);
    assert.match(JSON.stringify(users[0]), /first-message/);
    assert.match(JSON.stringify(users[1]), /second-message/);
    assert.equal(restored.sessionId, session.sessionId);
  },
);

test(
  "SDK invokes an explicit custom tool through the real agent loop",
  { timeout: 15000 },
  async (t) => {
    const f = await fixture(t, (context) =>
      context.messages.at(-1).role === "toolResult"
        ? "tool complete"
        : {
            type: "toolCall",
            id: "call-probe",
            name: "group_state",
            arguments: { group: "alpha" },
          },
    );
    let calls = 0;
    const session = await f.create(undefined, [
      {
        name: "group_state",
        label: "Group state",
        description: "Read synthetic group state",
        parameters: Type.Object({ group: Type.String() }),
        execute: async (_id, params) => {
          calls++;
          assert.equal(params.group, "alpha");
          return {
            content: [{ type: "text", text: "ready" }],
            details: { source: "mock" },
          };
        },
      },
    ]);
    await session.prompt("read state");
    assert.equal(calls, 1);
    assert.equal(session.getLastAssistantText(), "tool complete");
    assert.deepEqual(session.getActiveToolNames(), ["group_state"]);
  },
);

test(
  "SDK cancels an active provider and rejects an ambiguous overlapping prompt",
  { timeout: 15000 },
  async (t) => {
    let started;
    const ready = new Promise((resolve) => {
      started = resolve;
    });
    const f = await fixture(
      t,
      (_context, signal) =>
        new Promise((_resolve, reject) => {
          started();
          if (signal.aborted) reject(new Error("aborted"));
          else
            signal.addEventListener(
              "abort",
              () => reject(new Error("aborted")),
              { once: true },
            );
        }),
    );
    const session = await f.create();
    const running = session.prompt("wait");
    await ready;
    await assert.rejects(session.prompt("overlap"), /streaming|running|steer/i);
    await session.abort();
    await running;
    assert.equal(session.isStreaming, false);
    assert.equal(session.messages.at(-1).stopReason, "aborted");
  },
);

test(
  "separate SDK sessions do not share conversation context",
  { timeout: 15000 },
  async (t) => {
    const f = await fixture(t);
    const a = await f.create();
    const b = await f.create();
    await Promise.all([a.prompt("secret-a"), b.prompt("secret-b")]);
    assert.notEqual(a.sessionId, b.sessionId);
    assert.doesNotMatch(JSON.stringify(a.messages), /secret-b/);
    assert.doesNotMatch(JSON.stringify(b.messages), /secret-a/);
  },
);

test(
  "explicit resource loader does not discover workspace extensions or instructions",
  { timeout: 15000 },
  async (t) => {
    const f = await fixture(t);
    await mkdir(join(f.root, ".pi", "extensions"), { recursive: true });
    await writeFile(
      join(f.root, ".pi", "extensions", "unexpected.ts"),
      'throw new Error("UNTRUSTED_EXTENSION_EXECUTED");',
    );
    await writeFile(join(f.root, "AGENTS.md"), "UNTRUSTED_CONTEXT_MARKER");
    const session = await f.create();
    await session.prompt("check loader");
    assert.deepEqual(session.getActiveToolNames(), []);
    assert.doesNotMatch(JSON.stringify(f.contexts), /UNTRUSTED_CONTEXT_MARKER/);
  },
);

test(
  "custom injection is queryable after persistence but SDK does not deduplicate batch IDs",
  { timeout: 15000 },
  async (t) => {
    const f = await fixture(t);
    const session = await f.create();
    const message = {
      customType: "groupbot-context",
      content: "public-state-v1",
      display: false,
      details: { batchId: "batch-1" },
    };
    await session.sendCustomMessage(message, { triggerTurn: false });
    // Setup/custom entries alone are not flushed until a conversational message exists.
    await assert.rejects(readFile(session.sessionFile, "utf8"), {
      code: "ENOENT",
    });
    await session.prompt("start");
    await session.sendCustomMessage(message, { triggerTurn: false });
    const entries = (await readFile(session.sessionFile, "utf8"))
      .trim()
      .split("\n")
      .map(JSON.parse);
    assert.equal(
      entries.filter(
        (e) => e.type === "custom_message" && e.details?.batchId === "batch-1",
      ).length,
      2,
    );
    // The bridge/Go cursor protocol, not Pi's customType/details, must enforce exactly-once injection.
  },
);

test(
  "persisted compaction rebuilds bounded context while retaining raw history",
  { timeout: 15000 },
  async (t) => {
    const f = await fixture(t);
    const session = await f.create();
    await session.prompt("old-history-marker");
    await session.prompt("retained-message");
    const file = session.sessionFile;
    session.dispose();
    const manager = SessionManager.open(file);
    const retained = manager
      .getEntries()
      .find(
        (e) =>
          e.type === "message" &&
          e.message.role === "user" &&
          JSON.stringify(e.message.content).includes("retained-message"),
      );
    assert.ok(retained);
    manager.appendCompaction("public-summary", retained.id, 100);
    const compacted = await f.create(manager);
    await compacted.prompt("after-compaction");
    const context = JSON.stringify(f.contexts.at(-1));
    assert.match(context, /public-summary/);
    assert.match(context, /retained-message/);
    assert.doesNotMatch(context, /old-history-marker/);
    assert.match(await readFile(file, "utf8"), /old-history-marker/);
  },
);

test(
  "SDK skips a torn trailing line and separates subsequent appends",
  { timeout: 15000 },
  async (t) => {
    const f = await fixture(t);
    const original = await f.create();
    await original.prompt("before-tail-corruption");
    const file = original.sessionFile;
    original.dispose();
    await appendFile(file, '{"type":"message"');
    const restored = await f.create(SessionManager.open(file));
    assert.match(JSON.stringify(restored.messages), /before-tail-corruption/);
    await restored.prompt("after-tail-corruption");
    restored.dispose();
    const lines = (await readFile(file, "utf8")).trim().split("\n");
    const malformed = lines.filter((line) => {
      try {
        JSON.parse(line);
        return false;
      } catch {
        return true;
      }
    });
    assert.equal(malformed.length, 1);
    assert.equal(malformed[0], '{"type":"message"');
    const reopened = SessionManager.open(file).buildSessionContext();
    assert.match(JSON.stringify(reopened.messages), /after-tail-corruption/);
    // Pi inserts a newline but retains the malformed evidence. The bridge still must
    // reconcile any unconfirmed batch against authoritative SQLite records.
  },
);
