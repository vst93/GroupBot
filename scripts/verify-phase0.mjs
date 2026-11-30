import { spawnSync } from "node:child_process";
import { mkdir, readdir, writeFile } from "node:fs/promises";
import { platform, arch, release } from "node:os";

const scriptFiles = [];
for (const directory of [
  "workers/pi",
  "probes/protocol",
  "scripts",
  "benchmarks",
]) {
  for (const name of await readdir(directory)) {
    if (name.endsWith(".mjs")) scriptFiles.push(`${directory}/${name}`);
  }
}
scriptFiles.sort();
const checks = [
  ["go", ["version"]],
  ["node", ["--version"]],
  ["npm", ["--version"]],
  ["npm", ["run", "format:check"]],
  ["gofmt", ["-l", "probes"], { emptyStdout: true }],
  ["go", ["vet", "./..."]],
  ["go", ["test", "-count=1", "-race", "-v", "./probes/..."]],
  ...scriptFiles.map((file) => ["node", ["--check", file]]),
  [
    "node",
    ["--test", ...scriptFiles.filter((file) => file.endsWith(".test.mjs"))],
  ],
  ["node", ["scripts/probe-codex.mjs"]],
  ["node", ["benchmarks/context.mjs"]],
  ["npm", ["audit", "--json"]],
];
const report = {
  generatedAt: new Date().toISOString(),
  environment: { platform: platform(), arch: arch(), kernel: release() },
  scope:
    "Phase 0 offline probes. Not P0 acceptance or a real-model cost baseline.",
  checks: [],
};
for (const [command, args, options] of checks) {
  const started = performance.now();
  const result = spawnSync(command, args, {
    encoding: "utf8",
    timeout: 120000,
    maxBuffer: 4 * 1024 * 1024,
  });
  const passed =
    result.status === 0 &&
    !result.error &&
    (!options?.emptyStdout || !result.stdout.trim());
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
}
report.passed = report.checks.every((check) => check.passed);
await mkdir("docs/evidence", { recursive: true });
await writeFile(
  "docs/evidence/phase-0-offline.json",
  `${JSON.stringify(report, null, 2)}\n`,
);
if (!report.passed) process.exitCode = 1;
