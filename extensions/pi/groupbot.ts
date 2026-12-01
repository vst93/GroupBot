// Thin product lifecycle Extension. No SDK session construction, model changes,
// context hook, history replay, compaction override or global configuration writes.
import type { ExtensionAPI } from "@earendil-works/pi-coding-agent";
import { Type } from "typebox";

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
          tools: "owner-bearer-not-exposed-v1",
        }),
        "info",
      );
    },
  });
  // A per-run capability exists only for native group executions. It permits
  // audited, read-only queries; it is never the owner API token.
  const apiURL = process.env.GROUPBOT_NATIVE_API_URL;
  const capability = process.env.GROUPBOT_NATIVE_CAPABILITY;
  if (apiURL && capability) {
    pi.registerTool({
      name: "groupbot_collaborate",
      label: "Group collaboration query",
      description:
        "Read the current native group's members or execution state. This tool cannot message, wake, assign, or modify anything.",
      parameters: Type.Object({
        operation: Type.Union([
          Type.Literal("list_members"),
          Type.Literal("get_group_state"),
        ]),
      }),
      async execute(toolCallId, params, signal) {
        try {
          const response = await fetch(
            new URL("/api/v1/native/collaboration", apiURL),
            {
              method: "POST",
              headers: {
                Authorization: `Bearer ${capability}`,
                "Content-Type": "application/json",
              },
              body: JSON.stringify({
                operation: params.operation,
                operation_id: toolCallId,
              }),
              signal,
            },
          );
          if (!response.ok)
            return {
              content: [
                {
                  type: "text",
                  text: "GroupBot refused this collaboration operation.",
                },
              ],
              details: {},
              isError: true,
            };
          const result: unknown = await response.json();
          const refused =
            typeof result === "object" && result !== null && "error" in result;
          return {
            content: [{ type: "text", text: JSON.stringify(result) }],
            details: {},
            isError: refused,
          };
        } catch {
          return {
            content: [
              {
                type: "text",
                text: "GroupBot collaboration query failed closed.",
              },
            ],
            details: {},
            isError: true,
          };
        }
      },
    });
  }
  // Personal trusted extensions still have account OS privileges; this policy
  // is not a sandbox. No other model tool or collaboration write is authorized.
  pi.on("tool_call", (event) => {
    if (event.toolName === "groupbot_collaborate" && apiURL && capability)
      return;
    return {
      block: true,
      reason:
        "GroupBot has no operation-bound approval for this tool; operation denied.",
      terminate: true,
    };
  });
  // GroupBot's explicit Profile generation is the only context replacement path.
  pi.on("session_before_switch", () => ({ cancel: true }));
  pi.on("session_before_fork", () => ({ cancel: true }));
  pi.on("session_before_tree", () => ({ cancel: true }));
}
