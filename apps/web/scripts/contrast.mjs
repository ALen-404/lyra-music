/**
 * Asserts that every colour carrying information is legible on the surface it
 * lands on.
 *
 * Written as a script rather than a test because it needs no runner and no
 * dependencies, and because the thing it protects is a two-line change anybody
 * might make: ink4 was 1.87:1 for a whole release while carrying the seed on
 * every row, the field names in every recipe and the transport's timecode. The
 * one piece of information this product exists to preserve was the least
 * legible thing on screen, and nothing said so.
 *
 * Run: node apps/web/scripts/contrast.mjs
 */
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { dirname, join } from "node:path";

const css = readFileSync(
  join(dirname(fileURLToPath(import.meta.url)), "../src/app/globals.css"),
  "utf8",
);

/** Reads a custom property's value out of the stylesheet, so this cannot drift. */
function token(name) {
  const m = css.match(new RegExp(`--${name}:\\s*(#[0-9a-fA-F]{6})`));
  if (!m) throw new Error(`--${name} is not defined as a hex literal in globals.css`);
  return m[1];
}

function luminance(hex) {
  const channel = (at) => {
    const c = parseInt(hex.slice(at, at + 2), 16) / 255;
    return c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
  };
  return 0.2126 * channel(1) + 0.7152 * channel(3) + 0.0722 * channel(5);
}

function ratio(a, b) {
  const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x);
  return (hi + 0.05) / (lo + 0.05);
}

const surfaces = ["color-s0", "color-s1", "color-s2", "color-s3"].map((n) => [n, token(n)]);

/**
 * The unplayed bar is a literal rather than a token, because it is the only
 * thing that colour is for. Read out of the rule so this cannot drift either.
 */
function waveBar() {
  const m = css.match(/\.wave i \{[^}]*background:\s*(#[0-9a-fA-F]{6})/);
  if (!m) throw new Error("could not find the .wave bar colour in globals.css");
  return m[1];
}

// AA is 4.5:1 for text and 3:1 for a UI element that carries meaning.
const checks = [
  { what: "color-ink", value: token("color-ink"), min: 4.5 },
  { what: "color-ink2", value: token("color-ink2"), min: 4.5 },
  { what: "color-ink3", value: token("color-ink3"), min: 4.5 },
  // ink4 is deliberately absent: it is decoration now — separators, an idle
  // dot — and nothing readable may use it. If a `text-ink4` reappears, that is
  // the bug, and the grep below catches it.
  { what: "the unplayed waveform bar", value: waveBar(), min: 3 },
];

let failed = false;
for (const { what, value, min } of checks) {
  for (const [name, surface] of surfaces) {
    const r = ratio(value, surface);
    if (r < min) {
      console.error(`${what} (${value}) is ${r.toFixed(2)}:1 on ${name} — needs ${min}:1`);
      failed = true;
    }
  }
}

// The token is only safe as decoration for as long as nothing sets text in it.
const sources = process.argv.slice(2);
for (const file of sources) {
  const body = readFileSync(file, "utf8");
  if (body.includes("text-ink4")) {
    console.error(`${file} sets text in ink4, which is 3.3:1 and is not a text colour`);
    failed = true;
  }
}

if (failed) process.exit(1);
console.log("contrast: every informational colour clears AA on every surface");
