"use client";

import { useEffect, useState } from "react";
import {
  audioUrl,
  detectedOf,
  isTerminal,
  recipeOf,
  exportTakes,
  setFavourite,
  streamGeneration,
  modelSupports,
  TASK_HINTS,
  TASK_LABELS,
  type Detected,
  type Generation,
  type Model,
  type Recipe,
  type Task,
} from "@/lib/api";
import { usePlayer } from "@/lib/player";
import { Waveform } from "./Waveform";
import {
  ChevronDown,
  Copy,
  Download,
  Pause,
  Play,
  Share2,
  Star,
} from "lucide-react";

/**
 * One take: audio first, evidence second, actions last.
 *
 * A take that has not settled opens its own progress stream and closes it as
 * soon as it does, so a long log costs one connection per in-flight take rather
 * than one per row.
 */
export function TakeCard({
  initial,
  index,
  onRollAgain,
  onStartFrom,
  onPinDetected,
  model,
  onAct,
}: {
  initial: Generation;
  index: number;
  onRollAgain: (from: Generation) => void;
  onStartFrom: (recipe: Recipe) => void;
  onPinDetected?: (d: Detected) => void;
  /** The model this take came from, for deciding which verbs can work. */
  model?: Model | null;
  onAct?: (source: Generation, task: Task, range?: [number, number]) => void;
}) {
  const [gen, setGen] = useState(initial);
  const [showRecipe, setShowRecipe] = useState(false);
  const [copied, setCopied] = useState(false);
  const [starring, setStarring] = useState(false);
  const [pickingRange, setPickingRange] = useState(false);
  const player = usePlayer();
  const isCurrent = player.current?.id === gen.id;

  useEffect(() => {
    if (isTerminal(gen.status)) return;

    return streamGeneration(gen.id, (e) => {
      setGen((prev) => ({
        ...prev,
        status: e.status,
        progress: e.progress,
        message: e.message,
        error: e.error,
        audioKey: e.audioKey,
        durationSec: e.durationSec,
      }));
    });
    // Only unfinished takes subscribe; re-running on every status change would
    // churn connections for no gain.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [gen.id]);

  const recipe = recipeOf(gen);
  const detected = detectedOf(gen);
  // Only verbs this model can actually perform. A button that cannot work is
  // worse than an absent one — especially for the zero-GPU majority, whose
  // models are generate-only.
  const verbs = (["extend", "repaint", "cover"] as const).filter((t) =>
    modelSupports(model, t),
  );
  const running = gen.status === "running" || gen.status === "queued";

  async function copyRecipe() {
    await navigator.clipboard.writeText(JSON.stringify(recipe, null, 2));
    setCopied(true);
    setTimeout(() => setCopied(false), 1500);
  }

  async function toggleStar() {
    setStarring(true);
    const next = !gen.favourite;
    // Optimistic: the star should feel instant, and the worst case is one stale
    // icon that the next load corrects.
    setGen((p) => ({ ...p, favourite: next }));
    try {
      await setFavourite(gen.id, next);
    } catch {
      setGen((p) => ({ ...p, favourite: !next }));
    } finally {
      setStarring(false);
    }
  }

  return (
    <article
      className={`rounded-lg border p-3 transition ${
        isCurrent
          ? "border-gen-700 bg-ink-850"
          : "border-ink-800 bg-ink-900 hover:border-ink-700"
      }`}
    >
      <header className="flex items-center gap-3">
        <span className="font-mono text-[0.6875rem] text-ink-600">
          {String(index + 1).padStart(2, "0")}
        </span>

        <button
          type="button"
          disabled={starring}
          aria-pressed={gen.favourite}
          aria-label={gen.favourite ? "Remove from favourites" : "Keep this take"}
          title={
            gen.favourite
              ? "Kept. Pruning will not touch it."
              : "Keep this one when pruning the rest"
          }
          onClick={() => void toggleStar()}
          className={`transition active:scale-90 ${
            gen.favourite ? "text-warn" : "text-ink-700 hover:text-ink-400"
          }`}
        >
          <Star size={13} fill={gen.favourite ? "currentColor" : "none"} />
        </button>

        {gen.seed !== undefined && (
          <span className="font-mono text-[0.6875rem] text-ink-600">
            seed {gen.seed}
          </span>
        )}

        <div className="ml-auto flex items-center gap-2 font-mono text-[0.6875rem]">
          {gen.task !== "generate" && (
            <span className="text-src-400">{gen.task}</span>
          )}
          {gen.qualityRetries > 0 && (
            <span
              className="text-warn"
              title="The first take came back empty, so it was rolled again with a new seed"
            >
              rerolled
            </span>
          )}
          {gen.parentId && (
            <span className="text-ink-600" title={`Rolled from ${gen.parentId}`}>
              re-roll
            </span>
          )}
          {gen.status === "failed" && <span className="text-bad">failed</span>}
        </div>
      </header>

      {running && (
        <div className="mt-3">
          <div
            className="h-px bg-ink-800"
            role="progressbar"
            aria-valuenow={Math.round(gen.progress)}
            aria-valuemin={0}
            aria-valuemax={100}
          >
            <div
              className="h-px bg-gen-500 transition-[width] duration-500"
              style={{ width: `${Math.max(3, gen.progress)}%` }}
            />
          </div>
          <p className="mt-2 font-mono text-[0.6875rem] text-ink-500">
            {gen.message || "waiting for a worker"}
          </p>
        </div>
      )}

      {gen.status === "failed" && gen.error && <Failure gen={gen} />}

      {gen.status === "succeeded" && (
        <div className="mt-3 flex items-center gap-3">
          <button
            type="button"
            onClick={() => (isCurrent ? player.toggle() : player.play(gen))}
            aria-label={isCurrent && player.playing ? "Pause" : "Play"}
            className={`grid size-9 shrink-0 place-items-center rounded-full border transition active:scale-95 ${
              isCurrent
                ? "border-gen-500 bg-gen-500 text-ink-950"
                : "border-ink-700 text-ink-300 hover:border-gen-500 hover:text-gen-400"
            }`}
          >
            {isCurrent && player.playing ? (
              <Pause size={14} fill="currentColor" />
            ) : (
              <Play size={14} fill="currentColor" className="ml-0.5" />
            )}
          </button>
          <div className="min-w-0 flex-1">
            <Waveform
              url={audioUrl(gen.id)}
              active={isCurrent}
              currentTime={isCurrent ? player.time : 0}
              onSeek={(seconds) => {
                if (!isCurrent) player.play(gen);
                player.seek(seconds);
              }}
            />
          </div>
        </div>
      )}

      {detected && (
        <div className="mt-3 flex flex-wrap items-center gap-x-3 gap-y-1.5">
          <span className="label">reported</span>
          {detected.bpm !== undefined && (
            <Chip label={`${Math.round(detected.bpm)} BPM`} title="Beats per minute — how fast it is" />
          )}
          {detected.keyScale && <Chip label={detected.keyScale} title="The key it settled in" />}
          {detected.timeSignature && (
            <Chip label={detected.timeSignature} title="How many beats to a bar" />
          )}
          {onPinDetected && (
            <button
              type="button"
              onClick={() => onPinDetected(detected)}
              className="text-[0.75rem] text-ink-500 underline underline-offset-2 transition hover:text-gen-400"
            >
              use these next
            </button>
          )}
        </div>
      )}

      {gen.status === "succeeded" && onAct && verbs.length > 0 && (
        <div className="mt-3 flex flex-wrap gap-2">
          {verbs.map((task) => (
            <button
              key={task}
              type="button"
              title={TASK_HINTS[task]}
              onClick={() => {
                if (task !== "repaint") return onAct(gen, task);
                setPickingRange((v) => !v);
              }}
              className="rounded border border-ink-800 px-2.5 py-1 text-[0.75rem] text-ink-400 transition hover:border-gen-700 hover:text-gen-400"
            >
              {TASK_LABELS[task]}
            </button>
          ))}
        </div>
      )}

      {pickingRange && (
        <RangePicker
          max={gen.durationSec ?? 30}
          onCancel={() => setPickingRange(false)}
          onConfirm={(from, to) => {
            setPickingRange(false);
            onAct?.(gen, "repaint", [from, to]);
          }}
        />
      )}

      <footer className="mt-3 flex flex-wrap items-center gap-1">
        <Action onClick={() => onRollAgain(gen)} icon={<Copy size={13} />}>
          Roll again
        </Action>
        <Action onClick={() => onStartFrom(recipe)} icon={<Share2 size={13} />}>
          Start from this
        </Action>
        {gen.status === "succeeded" && (
          <Action
            href={audioUrl(gen.id)}
            download={`lyra-${gen.id.slice(0, 8)}`}
            icon={<Download size={13} />}
          >
            Download
          </Action>
        )}
        <Action onClick={() => void exportTakes([gen.id])} icon={<Share2 size={13} />}>
          Export
        </Action>
        <button
          type="button"
          onClick={() => setShowRecipe((v) => !v)}
          aria-expanded={showRecipe}
          className="ml-auto flex items-center gap-1 rounded px-2 py-1 font-mono text-[0.6875rem] text-ink-600 transition hover:bg-ink-850 hover:text-ink-300"
        >
          recipe
          <ChevronDown
            size={12}
            className={`transition-transform ${showRecipe ? "rotate-180" : ""}`}
          />
        </button>
      </footer>

      {showRecipe && (
        <div className="mt-3 space-y-3 bg-ink-900 p-3">
          <dl className="grid grid-cols-[5rem_1fr] gap-x-4 gap-y-1 font-mono text-[0.75rem]">
            <Row label="prompt" value={recipe.prompt} />
            {recipe.lyrics && <Row label="lyrics" value={recipe.lyrics} />}
            <Row label="provider" value={recipe.provider} />
            <Row label="model" value={recipe.model} />
            <Row label="duration" value={`${recipe.durationSec}s`} />
            <Row label="seed" value={String(recipe.seed ?? "—")} />
          </dl>

          {Object.keys(gen.meta ?? {}).length > 0 && (
            <div>
              <p className="label mb-1.5">reported by the provider</p>
              <pre className="overflow-x-auto font-mono text-[0.75rem] leading-relaxed text-ink-500">
                {JSON.stringify(gen.meta, null, 2)}
              </pre>
            </div>
          )}

          <button
            type="button"
            onClick={() => void copyRecipe()}
            className="font-mono text-[0.6875rem] text-ink-500 underline underline-offset-2 transition hover:text-gen-400"
          >
            {copied ? "copied" : "copy recipe"}
          </button>
        </div>
      )}
    </article>
  );
}

function Action({
  onClick,
  href,
  download,
  icon,
  children,
}: {
  onClick?: () => void;
  href?: string;
  download?: string;
  icon: React.ReactNode;
  children: React.ReactNode;
}) {
  const style =
    "flex items-center gap-1.5 rounded px-2 py-1 text-[0.75rem] text-ink-500 transition hover:bg-ink-850 hover:text-ink-100 active:scale-[0.98]";

  if (href) {
    return (
      <a href={href} download={download} className={style}>
        {icon}
        {children}
      </a>
    );
  }
  return (
    <button type="button" onClick={onClick} className={style}>
      {icon}
      {children}
    </button>
  );
}

/**
 * A detected value, glossed. These are the only place musical vocabulary
 * appears, and it appears attached to audio the user already chose to listen
 * to — which teaches the word instead of demanding it up front.
 */
function Chip({ label, title }: { label: string; title: string }) {
  return (
    <span
      title={title}
      className="cursor-help border-b border-dashed border-ink-700 font-mono text-[0.75rem] text-ink-400"
    >
      {label}
    </span>
  );
}

/**
 * A failure, in full. The provider's own words are never replaced with
 * something friendlier — our users can read them, and the copy button turns a
 * failure into a bug report that already contains what we would have to ask for.
 */
function Failure({ gen }: { gen: Generation }) {
  const [copied, setCopied] = useState(false);

  async function copyReport() {
    const report = [
      `Lyra generation failed`,
      ``,
      `provider: ${gen.provider}`,
      `model:    ${gen.model}`,
      `job:      ${gen.id}`,
      `seed:     ${gen.seed ?? "—"}`,
      `attempt:  ${gen.attempt}${gen.qualityRetries ? ` (+${gen.qualityRetries} quality rerolls)` : ""}`,
      `duration: ${gen.params?.durationSec ?? "—"}s`,
      ``,
      `error:`,
      gen.error ?? "",
    ].join("\n");
    await navigator.clipboard.writeText(report);
    setCopied(true);
    setTimeout(() => setCopied(false), 1500);
  }

  return (
    <div className="mt-3 border-l-2 border-l-bad pl-3">
      {gen.errorHint && (
        <p className="text-[0.8125rem] leading-relaxed text-ink-300">{gen.errorHint}</p>
      )}
      <pre className="mt-1.5 overflow-x-auto font-mono text-[0.75rem] leading-relaxed whitespace-pre-wrap text-bad">
        {gen.error}
      </pre>
      <button
        type="button"
        onClick={() => void copyReport()}
        className="mt-2 font-mono text-[0.6875rem] text-ink-500 underline underline-offset-2 transition hover:text-ink-300"
      >
        {copied ? "copied" : "copy for a bug report"}
      </button>
    </div>
  );
}

/**
 * Picks the stretch to redo. Two sliders rather than a dragged selection on the
 * waveform: dragging is nicer, but this works on a phone, is reachable by
 * keyboard, and states the numbers out loud.
 */
function RangePicker({
  max,
  onConfirm,
  onCancel,
}: {
  max: number;
  onConfirm: (from: number, to: number) => void;
  onCancel: () => void;
}) {
  // Defaults to the last third, which is where a take most often goes wrong.
  const [from, setFrom] = useState(() => Math.round(max * 0.66));
  const [to, setTo] = useState(() => Math.round(max));

  const lo = Math.min(from, to);
  const hi = Math.max(from, to);
  const valid = hi - lo >= 1;

  return (
    <div className="mt-3 bg-ink-900 p-3">
      <p className="font-mono text-[0.75rem] text-ink-400">
        redo <span className="text-gen-400">{lo.toFixed(0)}s</span> →{" "}
        <span className="text-gen-400">{hi.toFixed(0)}s</span>
        <span className="text-ink-600"> · the rest is kept</span>
      </p>
      <div className="mt-2.5 space-y-1.5">
        <input
          type="range" min={0} max={Math.max(1, Math.floor(max))} step={1}
          value={from} onChange={(e) => setFrom(Number(e.target.value))}
          aria-label="Start of the part to redo"
          className="w-full accent-gen-500"
        />
        <input
          type="range" min={0} max={Math.max(1, Math.floor(max))} step={1}
          value={to} onChange={(e) => setTo(Number(e.target.value))}
          aria-label="End of the part to redo"
          className="w-full accent-gen-500"
        />
      </div>
      <div className="mt-2.5 flex gap-4 font-mono text-[0.6875rem]">
        <button
          type="button" disabled={!valid}
          onClick={() => onConfirm(lo, hi)}
          className="text-gen-400 underline underline-offset-2 disabled:text-ink-700 disabled:no-underline"
        >
          redo this part
        </button>
        <button type="button" onClick={onCancel} className="text-ink-600 hover:text-ink-400">
          cancel
        </button>
      </div>
    </div>
  );
}

function Row({ label, value }: { label: string; value: string }) {
  return (
    <>
      <dt className="text-ink-600">{label}</dt>
      <dd className="break-words whitespace-pre-wrap text-ink-300">{value}</dd>
    </>
  );
}
