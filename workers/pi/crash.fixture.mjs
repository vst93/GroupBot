// Child-process fault fixture: real SDK, offline provider, controlled side effect.
import { open, readFile } from "node:fs/promises";
import { join } from "node:path";
import { SessionManager } from "@earendil-works/pi-coding-agent";
import { createProbeHarness } from "./probe-support.mjs";

const [root, mode, file] = process.argv.slice(2);
const send = (message) => process.send(message);
const effectPath = join(root, "external-effect.txt");
let calls = 0;
let session;
const harness = await createProbeHarness(root, () => {
  calls++;
  if (mode === "resume" || calls === 1) return "completed-checkpoint";
  if (mode === "provider-pending") {
    send({ type: "crash-window", mode, sessionFile: session.sessionFile });
    return new Promise(() => {});
  }
  return {
    type: "toolCall",
    id: "external-effect-1",
    name: "write_effect",
    arguments: {},
  };
});

if (mode === "resume") {
  session = await harness.create({ manager: SessionManager.open(file) });
  const before = session.messages.map((message) => ({
    role: message.role,
    content: message.content,
  }));
  await session.prompt("inspect recovered state");
  send({
    type: "resumed",
    before,
    sessionId: session.sessionId,
    modelRequests: calls,
  });
  session.dispose();
  process.disconnect();
} else {
  session = await harness.create({
    customTools: [
      {
        name: "write_effect",
        label: "Write effect",
        description: "Fault-injection fixture",
        parameters: {
          type: "object",
          properties: {},
          additionalProperties: false,
        },
        execute: async () => {
          const handle = await open(effectPath, "a", 0o600);
          try {
            await handle.writeFile("effect-applied\n");
            await handle.sync();
          } finally {
            await handle.close();
          }
          send({
            type: "crash-window",
            mode,
            sessionFile: session.sessionFile,
          });
          return new Promise(() => {});
        },
      },
    ],
  });
  await session.prompt("completed-user-message");
  await session.prompt("interrupted-user-message");
  // The parent must SIGKILL this process while the provider/tool is unresolved.
  throw new Error(
    `unexpected completion: ${await readFile(session.sessionFile, "utf8")}`,
  );
}
