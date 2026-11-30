import { mkdir, writeFile } from "node:fs/promises";
import { join } from "node:path";
import {
  parseProbeConfig,
  ProbeConfigurationError,
  runLiveProbe,
} from "../workers/pi/live-probe.mjs";

try {
  if (process.argv.slice(2).some((arg) => arg !== "--check"))
    throw new ProbeConfigurationError(
      "Usage: node scripts/probe-pi.mjs [--check]",
    );
  const config = parseProbeConfig(process.env);
  if (process.argv.includes("--check")) {
    console.log(
      JSON.stringify(
        {
          configured: true,
          provider: config.provider,
          model: config.model,
          customEndpoint: Boolean(config.baseUrl),
          maxRequests: config.maxRequests,
          maxOutputTokens: config.maxOutputTokens,
          timeoutMs: config.timeoutMs,
          totalTimeoutMs: config.totalTimeoutMs,
          networkRequests: 0,
        },
        null,
        2,
      ),
    );
  } else {
    const report = await runLiveProbe(config);
    const dir = ".tmp/live-probes";
    await mkdir(dir, { recursive: true, mode: 0o700 });
    const path = join(
      dir,
      `pi-${new Date().toISOString().replace(/[:.]/g, "-")}.json`,
    );
    await writeFile(path, `${JSON.stringify(report, null, 2)}\n`, {
      mode: 0o600,
      flag: "wx",
    });
    console.log(
      JSON.stringify(
        {
          passed: report.passed,
          networkAttempts: report.networkAttempts,
          acceptedResults: report.acceptedResults,
          failure: report.failure,
          actualCostUSD: report.actualCostUSD,
          report: path,
        },
        null,
        2,
      ),
    );
    if (!report.passed) process.exitCode = 1;
  }
} catch (error) {
  if (error instanceof ProbeConfigurationError) {
    console.error(`Configuration required: ${error.message}`);
    process.exitCode = 2;
  } else {
    // Runtime/provider errors can contain credentials or response bodies. Do not print them.
    console.error("Probe could not finish. No raw provider error was logged.");
    process.exitCode = 1;
  }
}
