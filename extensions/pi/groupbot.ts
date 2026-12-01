// Thin product lifecycle Extension. No SDK session construction, model changes,
// context hook, history replay, compaction override or global configuration writes.
import type { ExtensionAPI } from "@earendil-works/pi-coding-agent";

export default function (pi: ExtensionAPI) {
  pi.registerCommand("groupbot-native-status", {
    description: "GroupBot native connection status (no model call)",
    handler: async (_args, ctx) => {
      ctx.ui.notify(
        JSON.stringify({
          groupbot: "native-status-v1",
          sessionId: ctx.sessionManager.getSessionId(),
          sessionFile: ctx.sessionManager.getSessionFile(),
          mode: ctx.mode,
          tools: "approval-unavailable-denied",
        }),
        "info",
      );
    },
  });
  // Until operation-bound approvals are connected, no tool invocation receives
  // implicit permission merely because the owner sent a chat message. Trusted
  // user extensions still run with the account's OS privileges: NOT a sandbox.
  pi.on("tool_call", () => ({
    block: true,
    reason:
      "GroupBot manual chat: tool approvals are not connected; operation denied.",
    terminate: true,
  }));
  // GroupBot's explicit Profile generation is the only context replacement path.
  pi.on("session_before_switch", () => ({ cancel: true }));
  pi.on("session_before_fork", () => ({ cancel: true }));
  pi.on("session_before_tree", () => ({ cancel: true }));
}
