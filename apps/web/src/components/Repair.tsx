"use client";

import { useEffect, useId, useMemo, useRef, useState } from "react";
import { Play, SlidersHorizontal, X } from "lucide-react";
import {
  modelHonours,
  takesStrength,
  TASK_HINTS,
  TASK_LABELS,
  type Generation,
  type Model,
  type Task,
} from "@/lib/api";

/** m:ss, the only clock format anywhere in this app. */
function clock(seconds: number): string {
  const m = Math.floor(seconds / 60);
  const s = Math.floor(seconds % 60);
  return `${m}:${s.toString().padStart(2, "0")}`;
}

/**
 * Lyra's own defaults for the dial, which are not the model's.
 *
 * ACE-Step defaults `audio_cover_strength` to 1.0 — maximum influence from the
 * source — and its own notes say to set it near 0.2 for style transfer. But
 * "cover" *is* style transfer: a cover at the upstream default comes back
 * sounding like the take you already have, which is the one result the verb
 * promises you will not get. So the dial opens where the verb means something,
 * and the person can walk it back.
 *
 * Repaint's 0.5 is the model's own default and needs no second-guessing.
 */
const OPENS_AT: Record<string, number> = { repaint: 0.5, cover: 0.8 };

/**
 * What a position on the dial actually gets you, in words.
 *
 * A 0–1 float with a number beside it is a developer control. The number is
 * still shown — you may want to land on the same value twice — but the sentence
 * is what the control is for, and the two verbs mean different things by the
 * same number, so they get different sentences.
 */
function describe(task: Task, v: number): string {
  if (task === "repaint") {
    if (v <= 0.15) return "almost the same part again, tidied";
    if (v <= 0.4) return "keeps the shape of what is there";
    if (v <= 0.65) return "a fresh take on the same idea";
    if (v <= 0.85) return "loosely related to what was there";
    return "ignores what was there and plays the span again from nothing";
  }
  if (v <= 0.15) return "follows the original closely";
  if (v <= 0.4) return "the same arrangement, performed differently";
  if (v <= 0.65) return "the same song, a different record";
  if (v <= 0.85) return "keeps the bones, changes everything else";
  return "barely holds on to the original";
}

/**
 * Ready-made spans, for when the part you mean has a name rather than a
 * timecode. Each returns null when the track is too short for it to mean
 * anything — the "middle" of a six-second take is not a section.
 */
const SPANS: { label: string; of: (len: number) => [number, number] | null }[] = [
  { label: "The opening", of: (l) => (l >= 6 ? [0, Math.min(10, l / 3)] : null) },
  { label: "The middle", of: (l) => (l >= 15 ? [l / 2 - l / 6, l / 2 + l / 6] : null) },
  { label: "The ending", of: (l) => (l >= 6 ? [Math.max(0, l - Math.min(10, l / 3)), l] : null) },
];

/** How much longer an extend can add in one go, in seconds. */
const ADD_CHOICES = [10, 15, 30, 60];

export interface RepairRequest {
  prompt: string;
  avoid?: string;
  strength?: number;
  range?: [number, number];
  /**
   * Total length wanted out, for an extend. Absent for every other verb, which
   * keep the source's length.
   */
  durationSec?: number;
}

/**
 * Say what should be different, then run the verb.
 *
 * Before this, every verb fired on the first click with the source's own prompt
 * carried over verbatim. "Same song, new style" queued a run whose description
 * was identical to the one it was covering — the button's name promised a
 * change the interface gave you no way to make, and the honest result was a
 * reroll. Extending and redoing a part had the same hole: you could pick *where*
 * but never *what*.
 *
 * So the verb arms a panel instead of firing. Everything in it is optional and
 * everything is pre-filled from the take, which means the old behaviour is
 * still one Enter away — it is just no longer the only behaviour.
 */
export function Repair({
  take,
  task,
  model,
  runsOn,
  range,
  onRange,
  onPlayRange,
  onCancel,
  onSubmit,
}: {
  take: Generation;
  task: Exclude<Task, "generate">;
  /** The model that will perform it, for what it honours. */
  model: Model | null;
  /** "acestep-v15-turbo · acestep", shown because it may not be the take's own. */
  runsOn: string;
  /** The stretch a repaint replaces, owned by the page so the waveform shares it. */
  range: [number, number] | null;
  onRange: (next: [number, number] | null) => void;
  onPlayRange: (from: number, to: number) => void;
  onCancel: () => void;
  onSubmit: (req: RepairRequest) => void;
}) {
  const original = take.prompt || take.name || "";
  const [prompt, setPrompt] = useState(original);
  const [avoid, setAvoid] = useState(take.avoid ?? "");
  const [strength, setStrength] = useState(OPENS_AT[task] ?? 0.5);
  // The number is not the question. It opens closed, under a sentence that
  // already says what will happen, and is there for the second attempt — when
  // you have heard the first and know it went too far.
  const [fine, setFine] = useState(false);
  // How many seconds to add. Only an extend reads it, and it is a real request
  // now: the window the model paints runs from the source's end to this.
  const [addSec, setAddSec] = useState(ADD_CHOICES[1]);
  const formRef = useRef<HTMLFormElement>(null);
  const ids = useId();

  const wantsStrength = takesStrength(task) && modelHonours(model, "strength");
  const wantsAvoid = modelHonours(model, "avoid");
  const needsRange = task === "repaint";
  const length = take.durationSec ?? 0;

  // Opening the panel on a different verb is a different question, so the
  // answers reset rather than carry over.
  useEffect(() => {
    setPrompt(original);
    setAvoid(take.avoid ?? "");
    setStrength(OPENS_AT[task] ?? 0.5);
    setFine(false);
    setAddSec(ADD_CHOICES[1]);
  }, [task, original, take.avoid]);

  // Escape abandons. Cmd/Ctrl+Enter commits from anywhere inside, including
  // from the middle of the textarea, where plain Enter has to mean a newline.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        e.preventDefault();
        onCancel();
      }
      if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) {
        e.preventDefault();
        formRef.current?.requestSubmit();
      }
    };
    const node = formRef.current;
    node?.addEventListener("keydown", onKey);
    return () => node?.removeEventListener("keydown", onKey);
  }, [onCancel]);

  const changed = prompt.trim() !== original.trim();
  const ready = !needsRange || !!range;

  /**
   * One line saying what is about to happen, in the same words as the controls.
   *
   * The case worth naming is the one this whole panel exists for: a cover with
   * the description untouched. It will run, it will cost the same as any other
   * run, and it will not be a new style — so it says so instead of letting the
   * button's name make the promise.
   */
  const consequence = useMemo(() => {
    if (needsRange && !range) return "Drag across the waveform to choose the part to redo.";
    const span = range ? `${clock(range[0])}–${clock(range[1])}` : "";
    if (task === "repaint") {
      return changed
        ? `Replaces ${span} using the words above, and keeps the rest.`
        : `Replaces ${span} with the same description it already had, and keeps the rest.`;
    }
    if (task === "extend") {
      const total = clock(length + addSec);
      return changed
        ? `Keeps all ${clock(length)} and plays on to ${total}, following the words above.`
        : `Keeps all ${clock(length)} and plays on to ${total} on the same description.`;
    }
    return changed
      ? "Performs it again from the words above."
      : "You have not changed the description, so this is the same recipe on a new seed.";
  }, [task, changed, needsRange, range]);

  return (
    <form
      ref={formRef}
      className="panel mt-3"
      onSubmit={(e) => {
        e.preventDefault();
        if (!ready) return;
        onSubmit({
          prompt: prompt.trim() || original,
          avoid: wantsAvoid && avoid.trim() ? avoid.trim() : undefined,
          strength: wantsStrength ? strength : undefined,
          range: range ?? undefined,
          durationSec: task === "extend" ? length + addSec : undefined,
        });
      }}
    >
      <div className="flex items-start gap-3">
        <div className="min-w-0 flex-1">
          <p className="text-[0.8125rem] text-ink">{TASK_LABELS[task]}</p>
          <p className="mt-0.5 text-[0.78125rem] leading-relaxed text-ink3">{TASK_HINTS[task]}</p>
        </div>
        <button
          type="button" onClick={onCancel} title="Leave it alone (Esc)"
          className="icon-btn -mt-1 text-ink3 hover:text-ink"
        >
          <X size={14} />
          <span className="sr-only">Cancel</span>
        </button>
      </div>

      <label htmlFor={`${ids}-prompt`} className="label mt-4 block">
        What should be different?
      </label>
      <textarea
        id={`${ids}-prompt`} value={prompt} rows={2}
        onChange={(e) => setPrompt(e.target.value)}
        placeholder={original || "describe what you want"}
        className="field mt-1.5 resize-y leading-relaxed"
      />
      <p className="mt-1.5 flex flex-wrap items-center gap-2 text-[0.6875rem] text-ink3">
        {changed ? (
          <>
            <span className="text-accent">Changed</span>
            <button
              type="button" onClick={() => setPrompt(original)}
              className="underline underline-offset-2 hover:text-ink2"
            >
              put the original back
            </button>
          </>
        ) : (
          <span>These are the words it was made with — edit them.</span>
        )}
      </p>

      {wantsAvoid && (
        <>
          <label htmlFor={`${ids}-avoid`} className="label mt-4 block">
            Anything to keep out?
          </label>
          <input
            id={`${ids}-avoid`} value={avoid}
            onChange={(e) => setAvoid(e.target.value)}
            placeholder="drums, spoken word"
            className="field mt-1.5"
          />
        </>
      )}

      {task === "extend" && (
        <>
          <span className="label mt-4 block">How much longer</span>
          {/*
            * A real question now. This used to send the source's own length,
            * on a task type that ignored it — so "Make it longer" asked for the
            * take to be re-orchestrated at exactly the length it already was.
            * The number is the far edge of the window the model paints, so it
            * has to come from somebody.
            */}
          <div className="mt-1.5 flex flex-wrap items-center gap-2">
            <div className="flex overflow-hidden rounded-4 border border-[var(--hairline)]">
              {ADD_CHOICES.map((n) => (
                <button
                  key={n} type="button" onClick={() => setAddSec(n)}
                  aria-pressed={addSec === n}
                  className={`tnum px-3 py-1.5 text-[0.8125rem] transition-colors duration-[var(--m-1)] ease-[var(--ease-out)] ${
                    addSec === n ? "bg-s3 text-ink" : "text-ink3 hover:bg-s2 hover:text-ink2"
                  }`}
                >
                  +{n}s
                </button>
              ))}
            </div>
            <span className="tnum text-[0.78125rem] text-ink3">
              {clock(length)} → {clock(length + addSec)}
            </span>
          </div>
        </>
      )}

      {needsRange && (
        <>
          <span className="label mt-4 block">Which part</span>
          {range ? (
            <div className="mt-1.5 flex flex-wrap items-center gap-x-3 gap-y-2">
              <span className="tnum font-mono text-[0.8125rem] text-ink">
                {clock(range[0])} – {clock(range[1])}
              </span>
              <span className="tnum text-[0.6875rem] text-ink3">
                {(range[1] - range[0]).toFixed(1)}s
              </span>
              {/*
                * A drag cannot land on a beat. These can, and they are the
                * reason the range is editable at all rather than only
                * draggable — the boundary between "keeps the rest" and "redoes
                * a bar you liked" is a tenth of a second wide.
                */}
              <span className="flex items-center gap-1">
                {([
                  ["start", 0], ["end", 1],
                ] as const).map(([which, i]) => (
                  <span key={which} className="flex items-center gap-1">
                    <span className="text-[0.6875rem] text-ink3">{which}</span>
                    {([-0.1, 0.1] as const).map((by) => (
                      <button
                        key={by} type="button"
                        className="btn btn-sm px-1.5 py-0.5 text-[0.6875rem]"
                        title={`${by < 0 ? "earlier" : "later"} by 0.1s`}
                        onClick={() => {
                          const next: [number, number] = [range[0], range[1]];
                          next[i] = Math.min(length || next[i] + by, Math.max(0, next[i] + by));
                          if (next[1] - next[0] >= 0.2) onRange(next);
                        }}
                      >
                        {by < 0 ? "−" : "+"}
                      </button>
                    ))}
                  </span>
                ))}
              </span>
              <button
                type="button" className="btn btn-sm"
                onClick={() => onPlayRange(range[0], range[1])}
              >
                <Play size={11} fill="currentColor" /> Hear just this
              </button>
              <button
                type="button"
                onClick={() => onRange(null)}
                className="text-[0.6875rem] text-ink3 underline underline-offset-2 hover:text-ink2"
              >
                pick again
              </button>
            </div>
          ) : (
            <div className="mt-1.5">
              <p className="text-[0.78125rem] text-ink3">
                Drag across the waveform above, or start from one of these:
              </p>
              {/*
                * A drag is a bad way to say "the intro". These are — and they
                * are still exact, because each one lands a real span you can
                * then nudge a tenth of a second at a time.
                */}
              <div className="mt-2 flex flex-wrap gap-1.5">
                {SPANS.map((sp) => {
                  const picked = sp.of(length);
                  if (!picked) return null;
                  return (
                    <button
                      key={sp.label} type="button" className="chip"
                      onClick={() => onRange(picked)}
                    >
                      {sp.label}
                    </button>
                  );
                })}
              </div>
            </div>
          )}
        </>
      )}

      {wantsStrength && (
        <div className="mt-4">
          {/* The sentence is the control; the number is for the second attempt. */}
          <button
            type="button" onClick={() => setFine((v) => !v)}
            aria-pressed={fine} aria-expanded={fine}
            className="flex flex-wrap items-center gap-2 text-left text-[0.78125rem] text-ink3 hover:text-ink2"
          >
            <SlidersHorizontal size={13} className="shrink-0" />
            <span className="text-ink2">{describe(task, strength)}</span>
            <span>— adjust</span>
          </button>

          <div className="reveal" data-open={fine}>
            <div>
              <div className="pt-3">
                <label htmlFor={`${ids}-strength`} className="label block">
                  How far from the original
                </label>
                <div className="mt-2 flex items-center gap-3">
                  <input
                    id={`${ids}-strength`} type="range" min={0} max={1} step={0.05}
                    value={strength}
                    onChange={(e) => setStrength(Number(e.target.value))}
                    className="dial min-w-0 flex-1"
                  />
                  <span className="tnum w-9 shrink-0 text-right font-mono text-[0.6875rem] text-ink3">
                    {strength.toFixed(2)}
                  </span>
                </div>
                <div className="mt-1 flex justify-between text-[0.6875rem] text-ink3">
                  <span>As it was</span>
                  <span>Somewhere else entirely</span>
                </div>
              </div>
            </div>
          </div>
        </div>
      )}

      <div className="mt-5 flex flex-wrap items-center gap-x-3 gap-y-2 border-t border-[var(--hairline)] pt-4">
        <button type="submit" className="btn btn-primary btn-sm" disabled={!ready}>
          {TASK_LABELS[task]}
        </button>
        <p className="min-w-0 flex-1 text-[0.78125rem] leading-relaxed text-ink3">
          {consequence}
        </p>
      </div>
      <p className="mt-2 text-[0.6875rem] text-ink3">
        {runsOn} will perform it · ⌘⏎ to start · esc to leave it alone
      </p>
    </form>
  );
}
