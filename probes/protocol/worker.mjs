// Offline protocol fault fixture. Not the production Pi worker.
import { createInterface } from "node:readline";
const send = (message) =>
  process.stdout.write(`${JSON.stringify({ jsonrpc: "2.0", ...message })}\n`);
const pending = new Map();
const callbacks = new Map();
process.stderr.write("fixture startup: stderr is not protocol\n");
createInterface({ input: process.stdin }).on("line", (line) => {
  const request = JSON.parse(line);
  if (!request.method) {
    const original = callbacks.get(request.id);
    if (original !== undefined) {
      callbacks.delete(request.id);
      send({ id: original, result: request.result });
    }
    return;
  }
  switch (request.method) {
    case "hello":
      if (request.params.version !== 1)
        send({
          id: request.id,
          error: { code: -32602, message: "unsupported protocol" },
        });
      else send({ id: request.id, result: { version: 1, runtime: "mock" } });
      break;
    case "run":
      callbacks.set(`tool-${request.id}`, request.id);
      send({
        id: `tool-${request.id}`,
        method: "tool.call",
        params: { name: "group_state" },
      });
      break;
    case "wait":
      pending.set(request.id, true);
      send({ method: "run.started", params: { id: request.id, seq: 1 } });
      break;
    case "cancel":
      if (pending.delete(request.params.id)) {
        send({
          id: request.params.id,
          error: { code: -32800, message: "cancelled" },
        });
      }
      send({ id: request.id, result: { cancelled: true } });
      break;
    case "crash":
      process.exit(23);
      break;
    case "oversize":
      process.stdout.write(`${"x".repeat(70 * 1024)}\n`);
      break;
    default:
      send({
        id: request.id,
        error: { code: -32601, message: "method not found" },
      });
  }
});
