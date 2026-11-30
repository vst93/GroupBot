import { spawnSync } from "node:child_process";
import { mkdir, writeFile } from "node:fs/promises";
import { arch, platform, release } from "node:os";

await mkdir(".tmp", { recursive: true });
const commands = [
  ["go", ["version"]],
  ["node", ["--version"]],
  ["npm", ["run", "format:check"]],
  ["npm", ["run", "typecheck"]],
  ["npm", ["test"]],
  ["npm", ["run", "typecheck:web"]],
  ["npm", ["run", "test:web"]],
  ["npm", ["run", "build:web"]],
  ["npm", ["audit", "--audit-level=high"]],
  ["gofmt", ["-l", "cmd", "internal", "probes"], true],
  ["go", ["vet", "./..."]],
  ["go", ["test", "-count=1", "-race", "-v", "./..."]],
  ["go", ["build", "-trimpath", "-o", ".tmp/groupbot", "./cmd/groupbot"]],
  ["node", ["--check", "scripts/smoke-server.mjs"]],
  ["node", ["--check", "scripts/verify-p0.mjs"]],
  ["node", ["scripts/smoke-server.mjs", ".tmp/groupbot", "--pi"]],
  ["node", ["--check", "scripts/smoke-web.mjs"]],
  ["node", ["scripts/smoke-web.mjs", ".tmp/groupbot"]],
];
const report = {
  generatedAt: new Date().toISOString(),
  environment: { platform: platform(), arch: arch(), kernel: release() },
  scope:
    "P0 offline consistency, atomic restore, Web/PWA and local browser smoke: locked WAL checkpoint, manifest/hash verified archive, message/memory/native Pi round trip, external workspace exclusion, responsive owner chat/management, durable SSE backfill, and embedded static resources. Container image runtime and remote model acceptance remain pending.",
  checks: [],
};
for (const [command, args, emptyStdout] of commands) {
  const started = performance.now();
  const result = spawnSync(command, args, {
    encoding: "utf8",
    timeout: 120000,
    maxBuffer: 4 * 1024 * 1024,
  });
  const passed =
    result.status === 0 &&
    !result.error &&
    (!emptyStdout || !result.stdout.trim());
  report.checks.push({
    command: [command, ...args].join(" "),
    passed,
    exitCode: result.status,
    durationMs: Math.round(performance.now() - started),
    stdout: result.stdout ?? "",
    stderr: result.stderr ?? "",
    ...(result.error ? { error: result.error.message } : {}),
  });
  console.log(`${passed ? "PASS" : "FAIL"} ${command} ${args.join(" ")}`);
  if (!passed) break;
}
report.passed =
  report.checks.length === commands.length &&
  report.checks.every((check) => check.passed);
await mkdir("docs/evidence", { recursive: true });
await writeFile(
  "docs/evidence/p0-backup-recovery.json",
  `${JSON.stringify(report, null, 2)}\n`,
);
if (!report.passed) process.exitCode = 1;
