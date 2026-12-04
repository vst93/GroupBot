import { spawnSync } from "node:child_process";
import { mkdir, writeFile } from "node:fs/promises";
import { arch, platform, release } from "node:os";

// The default run never loads a personal profile or calls a remote model.
// Native integration uses generated profiles + a loopback synthetic provider.
const flags = new Set(process.argv.slice(2));
for (const flag of flags) {
  if (!["--personal", "--systemd", "--sandbox"].includes(flag)) {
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
  GROUPBOT_PI_SANDBOX_PROBE: flags.has("--sandbox") ? "1" : "0",
};
const checks = [
  ["go", ["version"]],
  ["node", ["--version"]],
  [binary, ["--version"]],
  ...(flags.has("--systemd") ? [["systemd-run", ["--version"]]] : []),
  ...(flags.has("--sandbox") ? [["bwrap", ["--version"]]] : []),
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
  ["gofmt", ["-l", "probes/pirpc", "probes/migration"], { emptyStdout: true }],
  ["go", ["vet", "./..."]],
  ["npm", ["run", "format:check"]],
  ["npm", ["test"]],
  ["npm", ["run", "typecheck:web"]],
  // Keep Vitest’s per-test deadline while avoiding contention between Web files.
  ["npm", ["run", "test:web", "--", "--no-file-parallelism"]],
  // Backup and storage run here. Retain their detailed output in the report.
  [
    "go",
    ["test", "-p", "1", "-count=1", "-race", "-v", "./..."],
    { timeoutMs: 900000 },
  ],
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
];
const report = {
  generatedAt: new Date().toISOString(),
  baseline: "plan-v3; Phase 0 parallel experiment, production path unchanged",
  environment: { platform: platform(), arch: arch(), kernel: release() },
  personalMetadataProbe: flags.has("--personal"),
  transientSystemdProbe: flags.has("--systemd"),
  offlineSandboxProbe: flags.has("--sandbox"),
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
    "Offline bubblewrap probe uses only generated Profile/resources and the installed runtime, not Personal Profile; all networking blocked, no online-model or full autonomy acceptance.",
    "Approved profile state/workspace/session mounts remain writable; credential visibility inside the allowed process, resource ceilings, online egress and malicious escape resistance are not proven.",
    "Pi does not persist a new session containing only setup/RPC bash entries; returned reference alone is not durable acceptance.",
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
    {
      issue:
        "Mounting the entire generated Profile read-only prevented Pi startup: EROFS creating trust.json.lock.",
      resolution:
        "Keep selected synthetic settings/models/auth/resources read-only but allow generated native state/lock directory writes; no personal profile mounts or host configuration changes.",
    },
    {
      issue:
        "Initial offline bash-only test expected a resumable file, but Pi defers session creation until a user/assistant message exists.",
      resolution:
        "Assert missing initial reference is refused; separately seed an actual native file with one local synthetic call, then verify offline reopen twice without replay or further requests.",
    },
    {
      issue:
        "First all-opt-in full Go race run failed legacy cancellation startup deadlines: TestCodexCancellationKillsDescendantProcessGroup (3s heartbeat), TestPiBridgeCancellationAbortsHTTP (5s provider). Native/sandbox package passed separately.",
      resolution:
        "Both unchanged legacy tests passed 3 isolated race repetitions. Separate baseline Go regressions from the explicit native-probe pass to avoid duplicate concurrent heavyweight CLI startup; retain original test deadlines and record skips separately.",
    },
  ],
  checks: [],
};
for (const [
  command,
  args,
  { emptyStdout, timeoutMs = 180000 } = {},
] of checks) {
  const start = performance.now();
  // Run the full codebase regression without opt-in native experiments; these
  // run explicitly in the later -v ./probes/pirpc check. Avoid duplicate heavy
  // CLI startup competing with legacy 3–5s startup deadlines across packages.
  const baselineGo = command === "go" && args.includes("./...");
  const checkEnv = baselineGo
    ? {
        ...env,
        GROUPBOT_PI_RPC_BINARY: "",
        GROUPBOT_PI_PERSONAL_PROBE: "0",
        GROUPBOT_PI_SYSTEMD_PROBE: "0",
        GROUPBOT_PI_SANDBOX_PROBE: "0",
      }
    : env;
  const result = spawnSync(command, args, {
    env: checkEnv,
    encoding: "utf8",
    timeout: timeoutMs,
    maxBuffer: 8 * 1024 * 1024,
  });
  const passed =
    result.status === 0 &&
    !result.error &&
    (!emptyStdout || !result.stdout.trim());
  report.checks.push({
    command: [command, ...args].join(" "),
    nativeProbeEnvironment: baselineGo
      ? "disabled; tested separately"
      : "selected opt-ins",
    passed,
    exitCode: result.status,
    timeoutMs,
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
