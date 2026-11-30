import assert from "node:assert/strict";
import { fork } from "node:child_process";
import { once } from "node:events";
import { mkdtemp, readFile, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { test } from "node:test";

function start(t, args) {
  const child = fork(new URL("./crash.fixture.mjs", import.meta.url), args, {
    stdio: ["ignore", "ignore", "pipe", "ipc"],
  });
  let stderr = "";
  child.stderr.on("data", (chunk) => {
    stderr += chunk.toString();
  });
  const exited = once(child, "exit");
  const message = new Promise((resolve, reject) => {
    const timer = setTimeout(
      () => reject(new Error(`child timed out: ${stderr}`)),
      10000,
    );
    child.once("message", (value) => {
      clearTimeout(timer);
      resolve(value);
    });
    child.once("error", (error) => {
      clearTimeout(timer);
      reject(error);
    });
    child.once("exit", (code) => {
      clearTimeout(timer);
      reject(new Error(`child exited before message (${code}): ${stderr}`));
    });
  });
  t.after(async () => {
    if (child.exitCode === null && child.signalCode === null)
      child.kill("SIGKILL");
    await exited;
  });
  return { child, exited, message };
}

for (const mode of ["provider-pending", "tool-effect"]) {
  test(
    `SIGKILL at ${mode} preserves history without replaying unknown effects`,
    { timeout: 20000 },
    async (t) => {
      const root = await mkdtemp(join(tmpdir(), "groupbot-crash-"));
      t.after(() => rm(root, { recursive: true, force: true }));
      const first = start(t, [root, mode]);
      const ready = await first.message;
      assert.equal(ready.type, "crash-window");
      assert.equal(ready.mode, mode);
      assert.equal(first.child.kill("SIGKILL"), true);
      const [code, signal] = await first.exited;
      assert.equal(code, null);
      assert.equal(signal, "SIGKILL");
      const raw = await readFile(ready.sessionFile, "utf8");
      const entries = raw.trim().split("\n").map(JSON.parse);
      assert.match(raw, /completed-checkpoint/);
      assert.equal(entries.filter((e) => e.message?.role === "user").length, 2);
      if (mode === "tool-effect") {
        assert.match(raw, /external-effect-1/);
        assert.equal(
          entries.filter((e) => e.message?.role === "toolResult").length,
          0,
        );
        assert.equal(
          await readFile(join(root, "external-effect.txt"), "utf8"),
          "effect-applied\n",
        );
      }
      const restarted = start(t, [root, "resume", ready.sessionFile]);
      const result = await restarted.message;
      assert.equal(result.type, "resumed");
      assert.match(JSON.stringify(result.before), /interrupted-user-message/);
      assert.equal(result.modelRequests, 1);
      assert.equal((await restarted.exited)[0], 0);
      if (mode === "tool-effect") {
        assert.equal(
          await readFile(join(root, "external-effect.txt"), "utf8"),
          "effect-applied\n",
        );
      }
      const finalEntries = (await readFile(ready.sessionFile, "utf8"))
        .trim()
        .split("\n")
        .map(JSON.parse);
      assert.equal(
        finalEntries.filter((e) => e.message?.role === "user").length,
        3,
      );
    },
  );
}
