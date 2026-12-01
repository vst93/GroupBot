import { spawnSync } from "node:child_process";
import { mkdir, writeFile } from "node:fs/promises";
import { arch, platform, release } from "node:os";

// The default run never loads a personal profile or calls a remote model.
// Native integration uses generated profiles + a loopback synthetic provider.
const flags = new Set(process.argv.slice(2));
for (const flag of flags) {
  if (!["--personal", "--systemd"].includes(flag)) {
    throw new Error(`Unknown flag: ${flag}`);
  }
}
await mkdir(".tmp/v3-phase0", { recursive: true });
const binary = process.env.GROUPBOT_PI_RPC_BINARY || "pi";
const env = {
  ...process.env,
  GROUPBOT_PI_RPC_BINARY: binary,
  GROUPBOT_PI_PERSONAL_PROBE: flags.has("--personal") ? "1" : "0",
  GROUPBOT_PI_SYSTEMD_PROBE: flags.has("--systemd") ? "1" : "0",
};
const checks = [
  ["go", ["version"]],
  ["node", ["--version"]],
  [binary, ["--version"]],
  ...(flags.has("--systemd") ? [["systemd-run", ["--version"]]] : []),
  [
    "npx",
    [
      "--no-install",
      "prettier",
      "--check",
      "extensions/pi/*.{ts,json}",
      "scripts/verify-v3-phase0.mjs",
    ],
  ],
  ["npx", ["--no-install", "tsc", "-p", "extensions/pi/tsconfig.json"]],
  ["node", ["--test", "extensions/pi/usage-observation.test.ts"]],
  ["gofmt", ["-l", "probes/pirpc", "probes/migration"], true],
  ["go", ["vet", "./..."]],
  ["npm", ["run", "format:check"]],
  ["npm", ["test"]],
  ["npm", ["run", "typecheck:web"]],
  ["npm", ["run", "test:web"]],
  ["go", ["test", "-count=1", "-race", "./..."]],
  [
    "go",
    ["build", "-trimpath", "-o", ".tmp/v3-phase0/groupbot", "./cmd/groupbot"],
  ],
  ["go", ["test", "-count=1", "-race", "-v", "./probes/pirpc"]],
  [
    "go",
    [
      "test",
      "-count=1",
      "-race",
      "-v",
      "./probes/sqlite",
      "./probes/migration",
    ],
  ],
  [
    "go",
    [
      "test",
      "-count=1",
      "-race",
      "-v",
      "./internal/backup",
      "./internal/storage",
    ],
  ],
];
const report = {
  generatedAt: new Date().toISOString(),
  baseline: "plan-v3; Phase 0 parallel experiment, production path unchanged",
  environment: { platform: platform(), arch: arch(), kernel: release() },
  personalMetadataProbe: flags.has("--personal"),
  transientSystemdProbe: flags.has("--systemd"),
  modelEvidence: "synthetic provider only; personal probe is metadata-only",
  remoteModelRequestsSubmittedByHarness: 0,
  actualCostUSD: null,
  nativeVsIntegratedTokenOverhead: "inconclusive: real A/B not run",
  phase0Accepted: false,
  knownLimitations: [
    "Direct process-group kill does not contain Pi detached shell children.",
    "Agent clear_queue/abort does not cancel direct RPC bash; abort_bash and process checks are separate.",
    "Transport/waiter exit is not native cgroup exit. Bounded stdout/stderr drain reports unknown, never permission to release resources.",
    "Transient systemd cgroup mitigation is opt-in, not integrated into production; not a filesystem/network sandbox.",
    "Native zero usage can mean missing provider usage; never bill as measured zero.",
    "Read-only provider_stream_event observations distinguish absent/zero/partial OpenAI-compatible assistant usage only. No request IDs; do not sum cumulative receipts.",
    "Pi 1.7.0 native summary calls emit no raw provider-stream receipt in the tested path. Normalized compaction totals alone cannot establish usage provenance or full costs.",
    "Personal cacheWarming/retry/extensions may initiate work; metadata probe does not certify idle-cost or autonomy.",
    "Personal login, real model continuity, cache/quality/cost A/B and production migration rollback remain unverified.",
  ],
  developmentFailures: [
    {
      issue:
        "Initial tool fixture assumed string content; native CLI sent content blocks, so no echo call occurred.",
      resolution:
        "Handle user content blocks in fixture; require actual tool_execution_end and 5 provider requests, then rerun.",
    },
    {
      issue:
        "Initial threshold test subscribed after the second settled event, missing compaction already emitted after agent_end and before agent_settled.",
      resolution:
        "Mark before the triggering prompt and assert agent_end -> compaction_start/end -> agent_settled; native code/settings unchanged.",
    },
    {
      issue:
        "Initial overflow-success test expected one summary request; native split-span recovery made separate history and prefix summary requests (6 total including seeded turns and retry).",
      resolution:
        "Assert both actual summary requests, combined normalized output usage and ordered retry lifecycle; no weakening to an unbounded request count.",
    },
    {
      issue:
        "An early supervision test could finish via pipe-triggered native shutdown, falsely suggesting the configured runtime deadline had fired.",
      resolution:
        "Freeze only fixture Pi MainPID before killing its waiter; assert RPC exits within 2s while cgroup remains populated, then require actual systemd Result=timeout and stopped shell/heartbeat.",
    },
    {
      issue:
        "Inherited stdout can hide direct-child exit; bounding stdout alone still left os/exec stderr copying blocked until the descendant exited.",
      resolution:
        "Reap independently, bound stdout drain and set Cmd.WaitDelay for inherited stderr; fixture holds both pipes, unresolved exit returns within 1s without claiming child cleanup.",
    },
  ],
  checks: [],
};
for (const [command, args, emptyStdout] of checks) {
  const start = performance.now();
  const result = spawnSync(command, args, {
    env,
    encoding: "utf8",
    timeout: 180000,
    maxBuffer: 8 * 1024 * 1024,
  });
  const passed =
    result.status === 0 &&
    !result.error &&
    (!emptyStdout || !result.stdout.trim());
  report.checks.push({
    command: [command, ...args].join(" "),
    passed,
    exitCode: result.status,
    durationMs: Math.round(performance.now() - start),
    stdout: result.stdout ?? "",
    stderr: result.stderr ?? "",
    ...(result.error ? { error: result.error.message } : {}),
  });
  console.log(`${passed ? "PASS" : "FAIL"} ${command} ${args.join(" ")}`);
}
report.localChecksPassed = report.checks.every((c) => c.passed);
await mkdir("docs/evidence", { recursive: true });
await writeFile(
  "docs/evidence/v3-phase0-local.json",
  `${JSON.stringify(report, null, 2)}\n`,
);
console.log("Phase 0 INCOMPLETE: see docs/V3-PHASE0.md for unverified gates.");
if (!report.localChecksPassed) process.exitCode = 1;
