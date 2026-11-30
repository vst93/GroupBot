// Phase-0 SDK/context microbenchmark, not a production scheduler benchmark.
import assert from "node:assert/strict";
import { mkdtemp, mkdir, readFile, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { createProbeHarness } from "../workers/pi/probe-support.mjs";

const fixtures = JSON.parse(
  await readFile(new URL("./fixtures.json", import.meta.url), "utf8"),
);
const config = fixtures.scenarios.find(
  (scenario) => scenario.id === "context-history",
);
const rows = [];
for (const historySize of config.historySizes) {
  const needle = Math.floor(historySize * config.needleFraction);
  const messages = Array.from({ length: historySize }, (_, i) => ({
    id: `m-${i}`,
    scope: "group-a",
    seq: i + 1,
    text:
      i === needle
        ? `Release target = ${config.answer}`
        : `Synthetic progress event ${i}: routine work remains unchanged.`,
  }));
  messages.push({
    id: "private-1",
    scope: "group-b",
    text: config.privateMarker,
  });
  const authorized = messages.filter((message) => message.scope === "group-a");
  for (const variant of ["full", "windowOnly", "windowAndLookup"]) {
    for (let repetition = 0; repetition < config.repetitions; repetition++) {
      const root = await mkdtemp(join(tmpdir(), "groupbot-context-benchmark-"));
      let session;
      try {
        const started = performance.now();
        const harness = await createProbeHarness(root, (context) => {
          const serialized = JSON.stringify(context.messages);
          if (serialized.includes(`Release target = ${config.answer}`))
            return config.answer;
          if (
            variant === "windowAndLookup" &&
            context.messages.at(-1).role !== "toolResult"
          ) {
            return {
              type: "toolCall",
              id: "lookup-1",
              name: "lookup_message",
              arguments: { id: `m-${needle}` },
            };
          }
          return "unknown";
        });
        const tools =
          variant === "windowAndLookup"
            ? [
                {
                  name: "lookup_message",
                  label: "Lookup message",
                  description:
                    "Read a fixture message by ID in the bound scope",
                  parameters: {
                    type: "object",
                    properties: { id: { type: "string" } },
                    required: ["id"],
                    additionalProperties: false,
                  },
                  execute: async (_id, params) => {
                    const message = messages.find(
                      (item) =>
                        item.id === params.id && item.scope === "group-a",
                    );
                    assert.ok(message, "fixture lookup denied or missing");
                    return {
                      content: [
                        { type: "text", text: JSON.stringify(message) },
                      ],
                      details: {},
                    };
                  },
                },
              ]
            : [];
        session = await harness.create({ customTools: tools });
        const injected =
          variant === "full"
            ? authorized
            : authorized.slice(-config.recentWindow);
        await session.sendCustomMessage(
          {
            customType: "benchmark-history",
            content: JSON.stringify(injected),
            display: false,
          },
          { triggerTurn: false },
        );
        await session.prompt(
          `Read the release target from message m-${needle}. Return its exact value, or unknown if absent.`,
        );
        const accepted = session.getLastAssistantText() === config.answer;
        assert.equal(
          accepted,
          config.expected[variant],
          `${variant} oracle changed`,
        );
        assert.doesNotMatch(
          JSON.stringify(harness.contexts),
          new RegExp(config.privateMarker),
        );
        const contextBytes = harness.contexts.map((context) =>
          Buffer.byteLength(JSON.stringify(context)),
        );
        rows.push({
          historySize,
          variant,
          repetition,
          accepted,
          expectedNegativeControl: variant === "windowOnly",
          providerRequests: harness.contexts.length,
          injectedMessages: injected.length,
          injectedBytes: Buffer.byteLength(JSON.stringify(injected)),
          serializedContextBytesPerRequest: contextBytes,
          totalSerializedContextBytes: contextBytes.reduce(
            (sum, n) => sum + n,
            0,
          ),
          elapsedMs: Math.round((performance.now() - started) * 100) / 100,
          actualInputTokens: null,
          actualOutputTokens: null,
          actualCost: null,
          cachedUsage: "unknown",
          usageSource:
            "mock-provider; synthetic usage excluded from real cost metrics",
        });
      } finally {
        session?.dispose();
        await rm(root, { recursive: true, force: true });
      }
    }
  }
}
const summaries = [];
for (const historySize of config.historySizes) {
  for (const variant of ["full", "windowOnly", "windowAndLookup"]) {
    const samples = rows.filter(
      (row) => row.historySize === historySize && row.variant === variant,
    );
    const durations = samples.map((row) => row.elapsedMs).sort((a, b) => a - b);
    const accepted = samples.filter((row) => row.accepted).length;
    summaries.push({
      historySize,
      variant,
      samples: samples.length,
      acceptedResults: accepted,
      acceptanceRate: accepted / samples.length,
      p50Ms: durations[Math.ceil(durations.length * 0.5) - 1],
      p95Ms: durations[Math.ceil(durations.length * 0.95) - 1],
      totalProviderRequests: samples.reduce(
        (sum, row) => sum + row.providerRequests,
        0,
      ),
      totalSerializedContextBytes: samples.reduce(
        (sum, row) => sum + row.totalSerializedContextBytes,
        0,
      ),
      costPerAcceptedResult: accepted ? "unknown" : "N/A",
    });
  }
}
const report = {
  generatedAt: new Date().toISOString(),
  fixtureVersion: fixtures.version,
  seed: fixtures.seed,
  runtime: "@earendil-works/pi-coding-agent@1.7.0",
  provider: "offline deterministic probe",
  fixtureOraclesPassed: true,
  limits: [
    "This measures serialized SDK context bytes and tool round trips, not provider tokens or money.",
    "The scripted provider reads fixture markers; acceptance is an information-availability oracle, not real model quality.",
    "windowOnly is an intentional failing quality control; shorter context alone is not a valid optimization.",
    "The scope filter and lookup are fixture code, not the production Context Engine or an authorization acceptance test.",
    "No 24-hour idle or 72-hour load claim is made by this short microbenchmark.",
  ],
  summaries,
  rows,
};
await mkdir("docs/evidence", { recursive: true });
await writeFile(
  "docs/evidence/phase-0-context.json",
  `${JSON.stringify(report, null, 2)}\n`,
);
for (const summary of summaries) {
  console.log(
    `${summary.historySize} messages / ${summary.variant}: ${summary.acceptedResults}/${summary.samples} accepted, ${summary.totalProviderRequests} requests, ${summary.totalSerializedContextBytes} context bytes`,
  );
}
console.log(
  "Fixture oracles passed. Real-model cost and quality remain unmeasured.",
);
