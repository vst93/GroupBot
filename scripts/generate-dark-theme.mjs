#!/usr/bin/env node
// Generates web/src/dark-theme.css from web/src/styles.css.
//
// The app's light theme is 5.8k lines of hand-written CSS with ~600 literal
// colours. Rather than hand-write a dark variant (which would drift the moment
// someone edits the light theme), this script derives one: for every rule that
// declares a colour, it emits the same rule under :root[data-theme="dark"] with
// each colour inverted by lightness.
//
// Inverting by lightness is the right rule here because the light theme uses
// light values for surfaces and dark values for ink. Flipping lightness maps a
// white card to a dark card and dark text to light text in one operation, and it
// keeps hue, so blue stays blue. Saturation is damped slightly so inverted
// accents do not turn neon.
//
// The light theme is never touched, so this cannot regress it. Re-run with
// `npm run theme:dark` after editing styles.css.
import { readFileSync, writeFileSync } from "node:fs";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const root = resolve(here, "..");
const source = readFileSync(resolve(root, "web/src/styles.css"), "utf8");

// Minimum and maximum lightness for generated colours. Pure inversion would turn
// #ffffff into #000000, which is too harsh for a surface; clamping keeps the
// ramp readable at both ends.
const MIN_L = 0.07;
const MAX_L = 0.95;

function parseHex(token) {
  let body = token.slice(1);
  if (body.length === 3) body = body.split("").map((c) => c + c).join("");
  if (body.length !== 6) return null;
  if (!/^[0-9a-fA-F]{6}$/.test(body)) return null;
  return [
    parseInt(body.slice(0, 2), 16),
    parseInt(body.slice(2, 4), 16),
    parseInt(body.slice(4, 6), 16),
  ];
}

function rgbToHsl([r, g, b]) {
  const rn = r / 255;
  const gn = g / 255;
  const bn = b / 255;
  const max = Math.max(rn, gn, bn);
  const min = Math.min(rn, gn, bn);
  const l = (max + min) / 2;
  if (max === min) return [0, 0, l];
  const d = max - min;
  const s = l > 0.5 ? d / (2 - max - min) : d / (max + min);
  let h;
  if (max === rn) h = ((gn - bn) / d + (gn < bn ? 6 : 0)) / 6;
  else if (max === gn) h = ((bn - rn) / d + 2) / 6;
  else h = ((rn - gn) / d + 4) / 6;
  return [h, s, l];
}

function hslToHex([h, s, l]) {
  let r;
  let g;
  let b;
  if (s === 0) {
    r = g = b = l;
  } else {
    const hue = (p, q, t) => {
      let tt = t;
      if (tt < 0) tt += 1;
      if (tt > 1) tt -= 1;
      if (tt < 1 / 6) return p + (q - p) * 6 * tt;
      if (tt < 1 / 2) return q;
      if (tt < 2 / 3) return p + (q - p) * (2 / 3 - tt) * 6;
      return p;
    };
    const q = l < 0.5 ? l * (1 + s) : l + s - l * s;
    const p = 2 * l - q;
    r = hue(p, q, h + 1 / 3);
    g = hue(p, q, h);
    b = hue(p, q, h - 1 / 3);
  }
  const toHex = (v) =>
    Math.round(Math.min(1, Math.max(0, v)) * 255)
      .toString(16)
      .padStart(2, "0");
  return `#${toHex(r)}${toHex(g)}${toHex(b)}`;
}

// invertColour flips lightness and damps saturation. This is the right transform
// for a SURFACE: white becomes near-black, a pale tint becomes a dark tint.
export function invertColour(token) {
  const rgb = parseHex(token);
  if (!rgb) return token;
  const [h, s, l] = rgbToHsl(rgb);
  const inverted = Math.min(MAX_L, Math.max(MIN_L, 1 - l));
  const damped = s * 0.75;
  return hslToHex([h, damped, inverted]);
}

// Ink lightness for text on a dark surface. Mirroring an ink colour is wrong:
// the light theme's accent ink (#1d4ed8) already sits at L≈0.48, so mirroring it
// lands at 0.52 — still mid-tone, and unreadable on a dark surface. Ink has to be
// lifted, not mirrored. Measured before this change: the active context tab read
// 3.45:1 in dark against 6.52:1 in light.
const INK_MIN_L = 0.76;
const INK_MAX_L = 0.94;

// inkColour maps a text colour to something readable on a dark surface. A colour
// that was already light (white text on an accent button) is kept: it was chosen
// to sit on a saturated background, and darkening it would break that pairing.
export function inkColour(token) {
  const rgb = parseHex(token);
  if (!rgb) return token;
  const [h, s, l] = rgbToHsl(rgb);
  if (l >= 0.65) return token;
  // Lift to the readable band while keeping hue, so blue stays blue.
  const lifted = Math.min(INK_MAX_L, Math.max(INK_MIN_L, 1 - l * 0.45));
  return hslToHex([h, Math.min(0.62, s * 0.9), lifted]);
}

// inkColourRgba is inkColour for an rgb()/rgba() text colour, keeping alpha.
function inkColourRgba(token) {
  const match = /^rgba?\(\s*([0-9.]+)[,\s]+([0-9.]+)[,\s]+([0-9.]+)(?:[,\s/]+([0-9.]+))?\s*\)$/i.exec(
    token,
  );
  if (!match) return token;
  const rgb = [Number(match[1]), Number(match[2]), Number(match[3])];
  if (rgb.some((value) => Number.isNaN(value))) return token;
  const hex = inkColour(hslToHex(rgbToHsl(rgb)));
  const [r, g, b] = [
    parseInt(hex.slice(1, 3), 16),
    parseInt(hex.slice(3, 5), 16),
    parseInt(hex.slice(5, 7), 16),
  ];
  const alpha = match[4] === undefined ? "" : `, ${match[4]}`;
  return `rgba(${r}, ${g}, ${b}${alpha})`;
}

// namedColours maps the CSS colour keywords this stylesheet actually uses to
// hex. `white` is used for surfaces, so missing it leaves a light panel with
// inverted text. `transparent` and `currentColor` are keywords, not colours to
// invert, and must be left alone.
const namedColours = {
  white: "#ffffff",
  black: "#000000",
  silver: "#c0c0c0",
  gray: "#808080",
  grey: "#808080",
};

// invertNamed replaces a standalone colour keyword. The word boundary check
// avoids rewriting a class name or a value such as `white-space`.
function invertNamed(value) {
  return value.replace(/\b(white|black|silver|gray|grey)\b/gi, (token) =>
    invertColour(namedColours[token.toLowerCase()]),
  );
}

// invertRgba inverts an rgb()/rgba() colour. Surfaces in this stylesheet are
// written both ways, so handling only hex left every rgba() surface white while
// its text was inverted, which is unreadable. Alpha is preserved: a translucent
// overlay stays translucent, it just flips to a dark tint.
function invertRgba(token) {
  const match = /^rgba?\(\s*([0-9.]+)[,\s]+([0-9.]+)[,\s]+([0-9.]+)(?:[,\s/]+([0-9.]+))?\s*\)$/i.exec(
    token,
  );
  if (!match) return token;
  const rgb = [Number(match[1]), Number(match[2]), Number(match[3])];
  if (rgb.some((value) => Number.isNaN(value))) return token;
  const [h, s, l] = rgbToHsl(rgb);
  const inverted = Math.min(MAX_L, Math.max(MIN_L, 1 - l));
  const hex = hslToHex([h, s * 0.75, inverted]);
  const [r, g, b] = [
    parseInt(hex.slice(1, 3), 16),
    parseInt(hex.slice(3, 5), 16),
    parseInt(hex.slice(5, 7), 16),
  ];
  const alpha = match[4] === undefined ? "" : `, ${match[4]}`;
  return `rgba(${r}, ${g}, ${b}${alpha})`;
}

// railSelectors are the navigation rail's own rules. The rail is already a dark
// surface in the light theme, so inverting its colours produces dark text on a
// dark background: the brand, workspace name and connection label become
// invisible. The rail keeps its light-theme colours in dark mode.
const railSelectors = [
  ".nav-rail",
  ".rail-brand",
  ".rail-close",
  ".workspace-switch",
  ".workspace-avatar",
  ".workspace-meta",
  ".user-avatar",
  ".user-meta",
  ".primary-nav",
  ".nav-caption",
  ".nav-item",
  ".nav-count",
  ".nav-shortcut",
  ".nav-unread",
  ".rail-bottom",
  ".connection-row",
  ".connection-dot",
  ".connection-tail",
  ".rail-install",
  ".nav-section",
  ".nav-flyout",
];

// isRailSelector reports whether a selector targets the rail subtree. Matching is
// by class token so compound selectors such as `.nav-item.active svg` count.
function isRailSelector(selector) {
  return railSelectors.some((rail) => {
    const name = rail.slice(1);
    return new RegExp(`\\.${name}(?![a-zA-Z0-9_-])`).test(selector);
  });
}

// splitRules walks the stylesheet and yields each rule with the at-rule prelude
// stack it sits inside, so a colour inside @media stays inside @media.
function splitRules(css) {
  const rules = [];
  const stack = [];
  let buffer = "";
  let prelude = "";
  for (let i = 0; i < css.length; i += 1) {
    const ch = css[i];
    if (ch === "/" && css[i + 1] === "*") {
      const end = css.indexOf("*/", i + 2);
      i = end < 0 ? css.length : end + 1;
      continue;
    }
    if (ch === "{") {
      const head = `${prelude}${buffer}`.trim();
      buffer = "";
      prelude = "";
      if (head.startsWith("@")) {
        stack.push(head);
      } else {
        rules.push({ prelude: [...stack, head], head, body: "" });
      }
      continue;
    }
    if (ch === "}") {
      buffer = "";
      prelude = "";
      if (stack.length) stack.pop();
      continue;
    }
    if (rules.length && !stack.length && ch !== ";") {
      rules[rules.length - 1].body += ch;
      continue;
    }
    if (rules.length && stack.length) {
      // Inside an at-rule: attach to the last opened rule of that at-rule.
      const target = [...rules]
        .reverse()
        .find((rule) => rule.prelude.length > 0 && rule.prelude.at(-1) === stack.at(-1) && rule.open);
      if (target && ch !== ";") target.body += ch;
      else buffer += ch;
      continue;
    }
    buffer += ch;
  }
  return rules;
}

// A simpler and more robust reader: track brace depth, and treat any block whose
// header does not start with @ as a rule. Nested rules do not occur in this
// stylesheet, so depth 1 (or inside one at-rule) is enough.
function readBlocks(css) {
  const blocks = [];
  const atStack = [];
  let prelude = "";
  let body = null;
  for (let i = 0; i < css.length; i += 1) {
    const ch = css[i];
    if (ch === "/" && css[i + 1] === "*") {
      const end = css.indexOf("*/", i + 2);
      i = end < 0 ? css.length : end + 1;
      continue;
    }
    if (ch === "{") {
      const head = prelude.trim();
      prelude = "";
      if (head.startsWith("@")) {
        atStack.push(head);
        continue;
      }
      body = "";
      blocks.push({ at: [...atStack], head, body: "" });
      continue;
    }
    if (ch === "}") {
      prelude = "";
      if (body !== null) {
        body = null;
        continue;
      }
      atStack.pop();
      continue;
    }
    if (body !== null) {
      blocks[blocks.length - 1].body += ch;
      continue;
    }
    prelude += ch;
  }
  return blocks;
}

// splitSelectorList splits a selector list on top-level commas. Commas inside
// :is(), :not() or an attribute selector must not split, so bracket depth is
// tracked rather than using a plain split.
function splitSelectorList(head) {
  const parts = [];
  let depth = 0;
  let current = "";
  for (const ch of head) {
    if (ch === "(" || ch === "[") depth += 1;
    else if (ch === ")" || ch === "]") depth -= 1;
    if (ch === "," && depth === 0) {
      parts.push(current.trim());
      current = "";
      continue;
    }
    current += ch;
  }
  if (current.trim()) parts.push(current.trim());
  return parts;
}

// scopeSelector puts one selector under the dark theme. `html` is the root
// element itself, so it cannot be a descendant of :root.
function scopeSelector(part) {
  if (part === "html") return 'html[data-theme="dark"]';
  if (part.startsWith("html ")) {
    return `html[data-theme="dark"] ${part.slice("html ".length)}`;
  }
  return `:root[data-theme="dark"] ${part}`;
}

const blocks = readBlocks(source);
const out = [];
let converted = 0;
for (const block of blocks) {
  // The light theme's own token block is skipped: dark values come from the
  // inverting rules below, and redefining tokens under the dark selector would
  // double-apply.
  if (block.head.startsWith(":root")) continue;
  // A trailing comment without its own terminator leaves a bare fragment such
  // as "undefined"; drop it rather than emitting invalid CSS.
  const declarations = block.body
    .split(";")
    .map((line) => line.trim())
    .filter((line) => line && line.includes(":"));
  const changed = [];
  for (const declaration of declarations) {
    const colon = declaration.indexOf(":");
    if (colon < 0) continue;
    const property = declaration.slice(0, colon).trim();
    const value = declaration.slice(colon + 1).trim();
    // Both notations appear in this stylesheet, and a rule that mixes them (a
    // dark hex text colour on an rgba surface) must have both inverted or the
    // result is unreadable.
    const hasColour =
      /#[0-9a-fA-F]{3,8}\b/.test(value) ||
      /rgba?\(/i.test(value) ||
      /\b(white|black|silver|gray|grey)\b/i.test(value);
    if (!hasColour) continue;
    // Text colour is ink; everything else is a surface, border or shadow. Ink is
    // lifted so it stays readable on a dark background, while surfaces are
    // mirrored. Treating both the same is what produced unreadable accent text.
    const isInk =
      property === "color" || property === "accent-color" || property === "fill" || property === "stroke";
    const mapColour = isInk ? inkColour : invertColour;
    const next = isInk
      ? value
          .replace(/#[0-9a-fA-F]{3,8}\b/g, (token) => {
            if (token.length === 9) {
              return `${mapColour(token.slice(0, 7))}${token.slice(7)}`;
            }
            return mapColour(token);
          })
          .replace(/rgba?\([^)]*\)/gi, (token) => inkColourRgba(token))
      : invertNamed(
          value
            .replace(/#[0-9a-fA-F]{3,8}\b/g, (token) => {
              if (token.length === 9) {
                // #rrggbbaa keeps its alpha.
                return `${invertColour(token.slice(0, 7))}${token.slice(7)}`;
              }
              return invertColour(token);
            })
            .replace(/rgba?\([^)]*\)/gi, (token) => invertRgba(token)),
        );
    if (next !== value) {
      changed.push(`  ${property}: ${next};`);
      converted += 1;
    }
  }
  if (!changed.length) continue;
  if (!block.head) continue;
  // The rail is already dark; inverting it would make it unreadable, so its
  // rules are left exactly as the light theme defines them.
  if (isRailSelector(block.head)) continue;
  // A keyframe step such as `0%` is not a selector and must never be prefixed:
  // `:root[data-theme="dark"] 0%` is invalid CSS and breaks the animation. The
  // enclosing @keyframes already carries the theme, so the step stays bare.
  const inKeyframes = block.at.some((wrapper) =>
    wrapper.startsWith("@keyframes"),
  );
  const selector = inKeyframes
    ? block.head
    : splitSelectorList(block.head)
        .map((part) => scopeSelector(part))
        .join(",\n");
  const rule = `${selector} {\n${changed.join("\n")}\n}`;
  const at = block.at;
  if (!at.length) {
    out.push(rule);
    continue;
  }
  // Keep the at-rule wrapper so a mobile-only colour stays mobile-only.
  let nested = rule;
  for (const wrapper of [...at].reverse()) nested = `${wrapper} {\n${nested}\n}`;
  out.push(nested);
}

const header = `/* Generated by scripts/generate-dark-theme.mjs — do not edit by hand.
 *
 * Every rule below mirrors a rule in styles.css that declares a literal colour,
 * with the colour inverted by lightness. Run \`npm run theme:dark\` after editing
 * styles.css.
 */\n\n`;

// The root token block is the one exception: the design tokens are the shared
// vocabulary, so they are inverted explicitly and keep their names.
const tokenBlock = `:root[data-theme="dark"] {
  /* The light root sets an inherited text colour, not just tokens. Overriding
   * only the custom properties leaves every element that inherits colour (an
   * empty state with no rule of its own, for instance) dark text on a dark
   * surface. */
  color: #e4e9ee;
  background: #101418;
${[
  ["canvas", "#101418"],
  ["surface", "#171c21"],
  ["surface-soft", "#1b2127"],
  ["surface-raised", "#1f262d"],
  ["ink", "#e4e9ee"],
  ["ink-strong", "#f4f7fa"],
  ["ink-secondary", "#a9b4c0"],
  ["ink-muted", "#8792a0"],
  ["ink-faint", "#6c7783"],
  ["line", "#2a323a"],
  ["line-strong", "#39434d"],
  // --blue is ink in the dark theme, so it is lightened. The fill token must stay
  // dark enough for white text on top, otherwise the primary button reads 2.67:1.
  ["blue-fill", "#2f68d4"],
  ["blue-fill-hover", "#356fdd"],
  ["blue", "#6a9dff"],
  ["blue-hover", "#85b0ff"],
  ["blue-soft", "#1b2a44"],
  ["blue-ink", "#9cbcff"],
  ["green", "#4dbf8d"],
  ["green-soft", "#142c22"],
  ["amber", "#e0a952"],
  ["amber-soft", "#2e2515"],
  ["red", "#ef8f93"],
  ["red-soft", "#31201f"],
  ["rail", "#0b0e12"],
  ["rail-muted", "#8f9aa6"],
  ["shadow-card", "0 0 0 1px rgba(0, 0, 0, 0.4), 0 2px 5px rgba(0, 0, 0, 0.35)"],
  ["shadow-dialog", "0 0 0 1px rgba(0, 0, 0, 0.5), 0 8px 22px rgba(0, 0, 0, 0.5), 0 24px 52px rgba(0, 0, 0, 0.45)"],
]
  .map(([name, value]) => `  --${name}: ${value};`)
  .join("\n")}
}

html[data-theme="dark"] {
  background: #101418;
}
`;

writeFileSync(
  resolve(root, "web/src/dark-theme.css"),
  `${header}${tokenBlock}\n${out.join("\n\n")}\n`,
);
console.log(
  `dark theme: ${blocks.length} rules scanned, ${converted} colour declarations inverted, ${out.length} rules emitted`,
);
