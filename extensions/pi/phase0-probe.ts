// Phase 0 diagnostics only. Not a production collaboration/authorization tool.
// Loaded per process with -e; never install into the user's global config.
import { createHash } from "node:crypto";
import type { ExtensionAPI } from "@earendil-works/pi-coding-agent";
import { Type } from "typebox";
import { observeUsage } from "./usage-observation.ts";

const hash = (value: unknown) =>
  createHash("sha256").update(JSON.stringify(value)).digest("hex");

export default function (pi: ExtensionAPI) {
  // Read-only numeric allowlist. Never serialize headers, prompts, stream
  // content, arbitrary provider fields, or mutate/replace native payloads.
  pi.on("provider_stream_event", (event, ctx) => {
    const observation = observeUsage(event.api, event.data);
    if (observation !== null) {
      ctx.ui.notify(JSON.stringify({ probe: "usage", ...observation }), "info");
    }
  });
  pi.registerCommand("groupbot-probe-inventory", {
    description: "Read-only Phase 0 resource inventory; no model call",
    handler: async (_args, ctx) => {
      const options = ctx.getSystemPromptOptions();
      const settings = pi.getSettings();
      const commands = pi.getCommands();
      ctx.ui.notify(
        JSON.stringify({
          probe: "inventory",
          mode: ctx.mode,
          provider: ctx.model?.provider ?? null,
          model: ctx.model?.id ?? null,
          thinking: ctx.thinkingLevel,
          trusted: ctx.isProjectTrusted(),
          cwdHash: hash(ctx.cwd),
          contextFileCount: options.contextFiles?.length ?? 0,
          contextFilesHash: hash(options.contextFiles ?? []),
          skillCount: options.skills?.length ?? 0,
          skillsHash: hash(options.skills ?? []),
          packageCount: settings.packages?.length ?? 0,
          extensionCommandCount: commands.filter(
            (c) => c.source === "extension",
          ).length,
          packageCommandCount: commands.filter(
            (c) => c.sourceInfo.origin === "package",
          ).length,
          activeTools: pi.getActiveTools(),
          cacheWarming: settings.cacheWarming ?? "idle",
          autoCompaction: settings.compaction?.enabled ?? true,
          autoRetry: settings.retry?.enabled ?? true,
        }),
        "info",
      );
    },
  });
  pi.registerCommand("groupbot-probe-confirm", {
    description: "No-side-effect RPC approval transport experiment",
    handler: async (_args, ctx) => {
      const confirmed = await ctx.ui.confirm(
        "GroupBot Phase 0 transport test",
        "No action will be executed. This is not an authorization grant.",
        { timeout: 1000 },
      );
      ctx.ui.notify(JSON.stringify({ probe: "confirm", confirmed }), "info");
    },
  });
  pi.registerTool({
    name: "groupbot_probe_echo",
    label: "Phase 0 echo",
    description: "Echo a test marker; no side effects or permissions.",
    parameters: Type.Object({ marker: Type.String({ maxLength: 64 }) }),
    async execute(_id, args) {
      return { content: [{ type: "text", text: args.marker }], details: {} };
    },
  });
}
