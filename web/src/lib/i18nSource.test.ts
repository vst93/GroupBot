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
// The web app is not the only thing that authors interface copy. The Go service
// used to send its own labels ("全部", "未知模型", "记忆候选") and a conversation
// title, which an English UI then printed verbatim. Scanning only web/src left
// that class of defect completely unguarded, so the service is scanned too.
const repo = join(root, "..", "..");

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

// Go files carry the same rule. Comments are English throughout the project, but a
// comment quoting a Chinese term is documentation rather than copy, so comments are
// stripped first. Test files are excluded because fixtures may legitimately contain
// Chinese user data.
function goFiles(dir: string): string[] {
  const found: string[] = [];
  for (const entry of readdirSync(dir)) {
    const path = join(dir, entry);
    if (statSync(path).isDirectory()) {
      found.push(...goFiles(path));
      continue;
    }
    if (!entry.endsWith(".go")) continue;
    if (entry.endsWith("_test.go")) continue;
    found.push(path);
  }
  return found;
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

  it("has no Chinese literal in the Go service either", () => {
    const offenders: string[] = [];
    // cmd and extensions are part of the shipped surface too: the CLI prints help
    // text and the extension is loaded by the native Agent, so neither may carry
    // copy that only one language can read.
    const dirs = [join(repo, "internal"), join(repo, "cmd")].flatMap(goFiles);
    for (const file of dirs) {
      const rel = relative(repo, file).split("\\").join("/");
      const lines = stripComments(readFileSync(file, "utf8")).split("\n");
      lines.forEach((line, index) => {
        if (CJK.test(line))
          offenders.push(`${rel}:${index + 1}: ${line.trim()}`);
      });
    }
    // A service that localises its own copy cannot serve a client that knows the
    // reader's language: it must send keys and facts, not sentences.
    expect(offenders.join("\n")).toBe("");
  });
});

// The mirror of the CJK rule. Two ways English copy can reach a Chinese reader:
// a literal in a component, or an English value sitting in the zh dictionary
// (groups.archiveHint and prefs.note were both overwritten that way). Both are
// invisible to a render test that only mounts the English UI.
describe("Chinese UI carries no English interface copy", () => {
  // Product names, protocol names and identifiers stay as they are in both
  // languages; they are data, not sentences.
  const proper = [
    "Agent",
    "GroupBot",
    "Pi",
    "ACP",
    "MCP",
    "SSE",
    "JSON",
    "UTF-8",
    "USD",
    "UTC",
    "Goal",
    "Task",
    "Mission",
    "Session",
    "Profile",
    "Drive",
    "Markdown",
    "Telegram",
    "Feishu",
    "DingTalk",
    "Token",
    "Token",
    "L0",
    "L1",
    "L2",
    "L3",
  ];

  // A Chinese string may legitimately contain English technical terms
  // ("粘贴 owner.token 中的凭证", "本地 Mock runtime"). The defect is a value with no
  // Chinese at all, which is how groups.archiveHint and prefs.note ended up as
  // English sentences in the Chinese dictionary.
  function looksLikeEnglishProse(value: string): boolean {
    if (CJK.test(value)) return false;
    const stripped = proper.reduce(
      (text, word) => text.split(word).join(" "),
      value,
    );
    return /[A-Za-z]{3,}[\s,.;:!?]+[A-Za-z]{2,}/.test(stripped);
  }

  it("has no English value in the zh dictionary", () => {
    const source = readFileSync(join(root, "lib", "prefs.tsx"), "utf8");
    const zh = source.slice(0, source.indexOf("  en: {"));
    const offenders: string[] = [];
    const entries = /"([\w.]+)":\s*\n?\s*"([^"]+)"/g;
    let match: RegExpExecArray | null;
    while ((match = entries.exec(zh)) !== null) {
      const [, key, value] = match;
      if (!looksLikeEnglishProse(value)) continue;
      offenders.push(`${key}: ${value.slice(0, 70)}`);
    }
    expect(offenders.join("\n")).toBe("");
  });

  it("has no English sentence rendered from a component", () => {
    const offenders: string[] = [];
    for (const file of sourceFiles(root)) {
      const rel = relative(root, file).split("\\").join("/");
      if (allowed.has(rel)) continue;
      const source = stripComments(readFileSync(file, "utf8"));
      // Only text that actually renders: the body of a JSX text node.
      const nodes = />([^<>{}\n]{4,})</g;
      let match: RegExpExecArray | null;
      while ((match = nodes.exec(source)) !== null) {
        const text = match[1].trim();
        if (!looksLikeEnglishProse(text)) continue;
        offenders.push(`${rel}: ${text.slice(0, 70)}`);
      }
    }
    expect(offenders.join("\n")).toBe("");
  });
});

// The service answers with an error code plus an English sentence, and the sentence
// is what the client translates. That only works if every sentence the service can
// emit has an entry: a new one would silently reach a Chinese reader in English.
// This reads the Go sources and checks the table covers them, so the class cannot
// come back through a new handler.
describe("every service error sentence is translatable", () => {
  it("references every dictionary key from real code", () => {
    // A key nobody reads is a key nobody sees translated: it rots, and it makes the
    // dictionary look more complete than the interface is. The check has to exclude
    // the dictionary itself — it contains every key by definition, so including it
    // makes the assertion vacuous — and it has to understand the dynamic prefixes
    // the app really uses, such as t(`goal.state.${value}`).
    const prefsPath = join(root, "lib", "prefs.tsx");
    const prefs = readFileSync(prefsPath, "utf8");
    const dictStart = prefs.indexOf(
      "const messages: Record<Locale, Record<string, string>> = {",
    );
    const dictEnd = prefs.indexOf("export function translate(");
    expect(dictStart).toBeGreaterThan(0);
    expect(dictEnd).toBeGreaterThan(dictStart);

    const dictionary = prefs.slice(dictStart, dictEnd);
    // The rest of prefs.tsx is code (applyPrefs sets the tab title) and counts as a
    // real reference; only the dictionary region is excluded.
    const corpus = [
      prefs.slice(0, dictStart),
      prefs.slice(dictEnd),
      ...sourceFiles(root)
        .filter((file) => file !== prefsPath)
        .map((file) => readFileSync(file, "utf8")),
    ].join("\n");

    const keys = [
      ...new Set(
        [...dictionary.matchAll(/^\s{4}"([a-zA-Z0-9_.]+)":/gm)].map((m) => m[1]),
      ),
    ];
    // A guard on the guard: an empty key list would pass without checking anything.
    expect(keys.length).toBeGreaterThan(900);

    const prefixes = new Set(
      [...corpus.matchAll(/`([a-zA-Z0-9_.]+\.)\$\{/g)].map((m) => m[1]),
    );
    const unreferenced = keys.filter((key) => {
      if (corpus.includes(`"${key}"`)) return false;
      const dot = key.lastIndexOf(".");
      return !prefixes.has(key.slice(0, dot + 1));
    });
    expect(unreferenced.join("\n")).toBe("");
  });

  it("declares no key twice in the dictionary", () => {
    // A duplicate key silently shadows the earlier one, so a sentence can look
    // translated while a later copy is the one the reader gets. It also defeats a
    // coverage check: deleting one copy still leaves the other, and the guard that
    // is supposed to catch a missing sentence passes.
    const prefs = readFileSync(join(root, "lib", "prefs.tsx"), "utf8");
    const seen = new Map<string, number>();
    for (const match of prefs.matchAll(/^\s{2}"([^"]+)":/gm)) {
      const key = match[1];
      seen.set(key, (seen.get(key) ?? 0) + 1);
    }
    const duplicates = [...seen].filter(([, count]) => count > 1);
    expect(duplicates.map(([key, count]) => `${key} ×${count}`).join("\n")).toBe(
      "",
    );
  });

  it("has a Chinese entry for each sentence the API can return", () => {
    const sentences = new Set<string>();
    // Two shapes reach the screen: a problem() body and the message a request
    // guard returns before a handler runs. Scanning only problem() let the whole
    // auth path through untranslated, which is how a Chinese UI came to show
    // "The bearer credential is invalid, expired or revoked".
    const patterns = [
      /problem\(w, \d+, "[a-z_]+", "([^"]*)"/g,
      /return nil, (?:true|false), http\.Status[A-Za-z]+, "([^"]*)"/g,
    ];
    // Only the API layer's copy reaches the reader as an error. Storage prompts are
    // instructions to the model and MCP strings are a protocol, so neither is
    // interface copy and neither belongs in the reader's dictionary.
    for (const file of goFiles(join(repo, "internal"))) {
      if (!file.includes("/api/")) continue;
      if (file.endsWith("api/mcp.go")) continue;
      const source = stripComments(readFileSync(file, "utf8"));
      for (const pattern of patterns) {
        let match: RegExpExecArray | null;
        while ((match = pattern.exec(source)) !== null) sentences.add(match[1]);
      }
      // A sentence can also reach the screen through a variable: a constant, or a
      // branch that reassigns the message before problem() is called. Those bypass
      // a scan of the call site, so every user-facing-looking string constant in a
      // non-test Go file is collected too.
      const carriers = [
        /(?:^|\s)(?:const\s+)?\w*[Mm]essage\w*\s*(?::=|=)\s*"([^"]{12,})"/g,
        // A map from reason code to sentence, indexed right before problem().
        /"\w+":\s+"([^"]{12,})"/g,
      ];
      for (const carrier of carriers)
        for (const match of source.matchAll(carrier)) {
        // Only prose: a sentence has a space and no commas-as-delimiters, which
        // keeps column lists and identifiers out of the translation requirement.
          // Prose, not identifiers: a capitalised first word, a space, and no
          // comma-delimited column list. This keeps SQL and enum values out while
          // keeping every sentence a reader could see.
          if (
            /^[A-Z]/.test(match[1]) &&
            /\s/.test(match[1]) &&
            !match[1].includes(",")
          )
            sentences.add(match[1]);
        }
    }
    // A guard on the guard: if the pattern stops matching, this test would pass
    // vacuously and stop protecting anything.
    expect(sentences.size).toBeGreaterThan(50);

    const prefs = readFileSync(join(root, "lib", "prefs.tsx"), "utf8");
    const missing = [...sentences].filter(
      (sentence) => !prefs.includes(`"${sentence}":`),
    );
    expect(missing.join("\n")).toBe("");
  });
});
