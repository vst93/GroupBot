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

  it("keeps every white-on-token fill dark enough in both themes", () => {
    // A filled button pairs a white label with a token background. The token must
    // stay dark enough for white in BOTH themes. This was broken twice: --blue
    // became the ink colour and lightened in dark (primary button 2.67:1), and
    // --blue-ink was used as a fill while being a light blue in dark (1.90:1).
    // A rendered check cannot see a surface that only appears in native mode, so
    // the pairing is asserted statically over the whole stylesheet.
    const tokenValue = (css: string, name: string): string | undefined => {
      const match = new RegExp(`--${name}\\s*:\\s*(#[0-9a-fA-F]{3,8})`).exec(
        css,
      );
      return match?.[1];
    };
    const luminance = (hex: string) => {
      const body =
        hex.length === 4
          ? hex
              .slice(1)
              .split("")
              .map((c) => c + c)
              .join("")
          : hex.slice(1, 7);
      const channels = [0, 2, 4].map(
        (i) => parseInt(body.slice(i, i + 2), 16) / 255,
      );
      const [r, g, b] = channels.map((v) =>
        v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4,
      );
      return 0.2126 * r + 0.7152 * g + 0.0722 * b;
    };
    const whiteOn = (hex: string) => {
      const l = luminance(hex);
      return 1.05 / (l + 0.05);
    };
    const rules = [...light.matchAll(/([^{}]+)\{([^{}]*)\}/g)];
    const problems: string[] = [];
    for (const [, selector, body] of rules) {
      const white = /color:\s*(white|#fff\b|#ffffff)/i.test(body);
      const fill = /background:\s*var\(--([a-z0-9-]+)\)/i.exec(body);
      if (!white || !fill) continue;
      const name = fill[1];
      for (const [theme, css] of [
        ["light", light],
        ["dark", dark],
      ] as const) {
        const value = tokenValue(css, name);
        if (!value) {
          problems.push(
            `${selector.trim()} uses --${name} with no ${theme} value`,
          );
          continue;
        }
        const ratio = whiteOn(value);
        if (ratio < 4.5) {
          problems.push(
            `${selector.trim()} is white on --${name} (${value}) in ${theme}: ${ratio.toFixed(2)}:1`,
          );
        }
      }
    }
    expect(problems).toEqual([]);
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
