import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { describe, expect, it } from "vitest";

// The dark theme is generated from the light theme, so these invariants are what
// keep "switching to dark" from also changing the light theme. Both were broken
// before this test existed: the generator prefixed only the first selector of a
// comma-separated rule, leaving 33 bare selectors that repainted light-mode
// elements dark.

const root = resolve(__dirname, "../..");
const light = readFileSync(resolve(root, "src/styles.css"), "utf8");
const dark = readFileSync(resolve(root, "src/dark-theme.css"), "utf8");

// selectorLists returns every selector a rule is applied to, skipping @-rule
// preludes. Keyframe steps (`0%`, `50%`) are not selectors and must stay bare:
// `:root[data-theme="dark"] 0%` is invalid CSS and breaks the animation, so the
// enclosing @keyframes carries the theme instead.
function selectorLists(
  css: string,
): { selector: string; inKeyframes: boolean }[] {
  const out: { selector: string; inKeyframes: boolean }[] = [];
  let atStack: string[] = [];
  let inKeyframes = false;
  for (const line of css.split("\n")) {
    const trimmed = line.trim();
    if (trimmed.startsWith("@keyframes")) {
      inKeyframes = true;
      continue;
    }
    if (trimmed.startsWith("@")) {
      atStack.push(trimmed);
      continue;
    }
    if (trimmed === "}" || trimmed === "};") {
      // A closing brace at column 0 ends an at-rule block.
      if (line.startsWith("}") && atStack.length) {
        const closed = atStack.pop();
        if (closed?.startsWith("@keyframes")) inKeyframes = false;
      }
      continue;
    }
    if (!trimmed.endsWith("{")) continue;
    out.push({ selector: trimmed.slice(0, -1), inKeyframes });
  }
  return out;
}

describe("generated dark theme", () => {
  it("scopes every selector to the dark theme", () => {
    const bare: string[] = [];
    for (const { selector: list, inKeyframes } of selectorLists(dark)) {
      // A keyframe step is intentionally unscoped; the enclosing block is scoped.
      if (inKeyframes) continue;
      for (const part of list.split(",")) {
        const selector = part.trim();
        if (!selector) continue;
        // Both allowed prefixes end in [data-theme="dark"], which is what makes
        // the rule inert while the light theme is active.
        if (!selector.includes('[data-theme="dark"]')) bare.push(selector);
      }
    }
    expect(bare).toEqual([]);
  });

  it("never declares a custom property it does not define", () => {
    // A var() without a definition renders as nothing, so a missing token
    // silently drops a colour and the element inherits the wrong one.
    const defined = new Set(
      [...light.matchAll(/--([a-z0-9-]+)\s*:/g)].map((m) => m[1]),
    );
    const used = new Set(
      [...light.matchAll(/var\(--([a-z0-9-]+)/g)].map((m) => m[1]),
    );
    expect([...used].filter((name) => !defined.has(name))).toEqual([]);
  });

  it("leaves the light theme free of dark values", () => {
    // The dark file must be the only place a dark-theme colour appears; if a
    // generated value leaked into styles.css, the light theme would be broken
    // for every user and no switch would fix it.
    expect(light).not.toContain('[data-theme="dark"]');
    // The light root block still declares the original light surface.
    expect(light).toContain("--surface: #ffffff");
    expect(light).toContain("--canvas: #f5f7f9");
  });
});
