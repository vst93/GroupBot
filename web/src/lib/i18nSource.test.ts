import { readFileSync, readdirSync, statSync } from "node:fs";
import { join, relative } from "node:path";
import { describe, expect, it } from "vitest";

// Six rounds of "the shell is English now" were wrong for the same reason: the
// checks rendered whatever the fixtures happened to mount, so a surface nobody
// opened could stay Chinese indefinitely. Rendering tests cannot prove the absence
// of a string on a screen no test visits.
//
// This test does not render anything. It reads the source and fails if an interface
// string exists outside the dictionary, which is a property no fixture can hide.
const CJK = /[\u4e00-\u9fff]/;
const root = join(__dirname, "..");
// The dictionary holds both languages by design; tests assert their own fixtures.
const allowed = new Set(["lib/prefs.tsx"]);

function sourceFiles(dir: string): string[] {
  const found: string[] = [];
  for (const entry of readdirSync(dir)) {
    const path = join(dir, entry);
    if (statSync(path).isDirectory()) {
      found.push(...sourceFiles(path));
      continue;
    }
    if (!/\.(ts|tsx)$/.test(entry)) continue;
    if (/\.test\.(ts|tsx)$/.test(entry)) continue;
    found.push(path);
  }
  return found;
}

// A line that only mentions CJK inside a comment is documentation, not copy. The
// project writes its comments in English, but a comment quoting a Chinese term is
// still legitimate, so comments are stripped before the check.
function stripComments(source: string): string {
  return source
    .replace(/\/\*[\s\S]*?\*\//g, "")
    .replace(/(^|[^:])\/\/.*$/gm, "$1");
}

describe("interface strings live in the dictionary", () => {
  it("has no Chinese literal outside the dictionary", () => {
    const offenders: string[] = [];
    for (const file of sourceFiles(root)) {
      const rel = relative(root, file).split("\\").join("/");
      if (allowed.has(rel)) continue;
      const lines = stripComments(readFileSync(file, "utf8")).split("\n");
      lines.forEach((line, index) => {
        if (CJK.test(line))
          offenders.push(`${rel}:${index + 1}: ${line.trim()}`);
      });
    }
    // The failure message names every file and line, so the fix is mechanical
    // rather than another manual sweep.
    expect(offenders.join("\n")).toBe("");
  });
});
