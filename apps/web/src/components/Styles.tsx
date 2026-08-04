"use client";

import { useMemo, useState } from "react";
import { ChevronDown, Dices } from "lucide-react";
import { styleText, type Style, type StyleGroup } from "@/lib/api";

/** Case- and space-insensitive, so "Lo-fi hip hop " matches "lo-fi hip hop". */
const norm = (s: string) => s.trim().toLowerCase();

/**
 * Which chips are already in this prompt.
 *
 * Matched against the text rather than tracked in state, so a chip stays lit
 * when the phrase came from a preset, from a take you started from, or from
 * the person typing it themselves. The alternative — remembering which chips
 * were clicked — would show an unlit "Jazz" chip above a prompt that says jazz.
 */
function activeIn(prompt: string, styles: Style[]): Set<string> {
  const hay = norm(prompt);
  const on = new Set<string>();
  for (const s of styles) {
    const needle = norm(styleText(s));
    if (needle && hay.includes(needle)) on.add(s.label);
  }
  return on;
}

/**
 * Adds a phrase to a prompt, or takes it out again.
 *
 * Comma-joined because that is the shape every model in this field was trained
 * to read — a prompt is a list of attributes, not a sentence — and it is the
 * shape every preset in this repo already uses.
 */
export function toggleStyle(prompt: string, phrase: string): string {
  const parts = prompt.split(",").map((p) => p.trim()).filter(Boolean);
  const at = parts.findIndex((p) => norm(p) === norm(phrase));
  if (at >= 0) {
    parts.splice(at, 1);
    return parts.join(", ");
  }
  // Substring rather than exact: "warm rhodes piano" already covers "rhodes
  // piano", and appending it again would be asking twice for one thing.
  if (norm(prompt).includes(norm(phrase))) return prompt;
  return [...parts, phrase].join(", ");
}

/**
 * The vocabulary, as something you point at.
 *
 * The hard part of prompting is not typing, it is knowing which words this kind
 * of model answers to — and the only vocabulary this product offered was six
 * presets that *replaced* whatever you had written. So a chip here adds one
 * phrase and leaves the rest of your prompt alone, and clicking a lit one takes
 * it back out.
 */
export function Styles({
  groups,
  prompt,
  onPrompt,
}: {
  groups: StyleGroup[];
  prompt: string;
  onPrompt: (next: string) => void;
}) {
  const [openId, setOpenId] = useState<string | null>(null);

  const active = useMemo(() => {
    const map: Record<string, Set<string>> = {};
    for (const g of groups) map[g.id] = activeIn(prompt, g.styles);
    return map;
  }, [groups, prompt]);

  if (groups.length === 0) return null;

  /**
   * Something plausible from nothing.
   *
   * Every tool in this field has this button, and they all have it for the same
   * reason: the worst moment in a generator is the empty prompt. One phrase
   * from each group is a real starting point rather than a joke — genre, mood,
   * an instrument, a texture is the shape of a working prompt.
   */
  function surprise() {
    const picked: string[] = [];
    for (const g of groups) {
      // Deliberately not Math.random on the group order: taking one from each
      // group in order gives a prompt that reads like a prompt.
      const s = g.styles[Math.floor(Math.random() * g.styles.length)];
      if (s) picked.push(styleText(s));
    }
    onPrompt(picked.join(", "));
  }

  return (
    <div className="mt-3">
      <div className="flex flex-wrap items-center gap-1.5">
        {groups.map((g) => {
          const open = openId === g.id;
          const n = active[g.id]?.size ?? 0;
          return (
            <button
              key={g.id}
              type="button"
              onClick={() => setOpenId(open ? null : g.id)}
              aria-expanded={open}
              aria-pressed={n > 0}
              className="chip flex items-center gap-1.5"
            >
              {g.label}
              {n > 0 && <span className="tnum text-accent">{n}</span>}
              <ChevronDown
                size={12}
                className={`transition-transform duration-[var(--m-1)] ease-[var(--ease-out)] ${open ? "rotate-180" : ""}`}
              />
            </button>
          );
        })}

        <button
          type="button" onClick={surprise} title="Fill the prompt with something plausible"
          className="chip flex items-center gap-1.5 text-ink3"
        >
          <Dices size={13} /> Surprise me
        </button>
      </div>

      {groups.map((g) => (
        <div key={g.id} className="reveal" data-open={openId === g.id}>
          <div>
            <div className="flex flex-wrap gap-1.5 pt-2.5">
              {g.styles.map((s) => {
                const on = active[g.id]?.has(s.label) ?? false;
                return (
                  <button
                    key={s.label}
                    type="button"
                    aria-pressed={on}
                    title={s.phrase && s.phrase !== s.label ? s.phrase : undefined}
                    onClick={() => onPrompt(toggleStyle(prompt, styleText(s)))}
                    className="chip"
                  >
                    {s.label}
                  </button>
                );
              })}
            </div>
          </div>
        </div>
      ))}
    </div>
  );
}
