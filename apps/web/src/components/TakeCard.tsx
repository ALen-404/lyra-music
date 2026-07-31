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
  type Detected,
  type Generation,
  type Recipe,
} from "@/lib/api";
import { Waveform } from "./Waveform";

const STATUS_STYLES: Record<string, string> = {
  queued: "bg-ink-700 text-ink-200",
  running: "bg-lyra-500/20 text-lyra-300",
  succeeded: "bg-emerald-500/15 text-emerald-300",
  failed: "bg-red-500/15 text-red-300",
  canceled: "bg-ink-700 text-ink-400",
};

/**
 * One take. A take that has not settled opens its own progress stream and
 * closes it as soon as it does, so a long history costs one connection per
 * in-flight take rather than one per row.
 */
export function TakeCard({
  initial,
  index,
  onRollAgain,
  onStartFrom,
  onPinDetected,
}: {
  initial: Generation;
  index: number;
  onRollAgain: (from: Generation) => void;
  onStartFrom: (recipe: Recipe) => void;
  onPinDetected?: (d: Detected) => void;
}) {
  const [gen, setGen] = useState(initial);
  const [showRecipe, setShowRecipe] = useState(false);
  const [copied, setCopied] = useState(false);
  const [starring, setStarring] = useState(false);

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
  const running = gen.status === "running" || gen.status === "queued";

  async function copyRecipe() {
    await navigator.clipboard.writeText(JSON.stringify(recipe, null, 2));
    setCopied(true);
    setTimeout(() => setCopied(false), 1500);
  }

  return (
    <article className="rounded-lg border border-ink-800 bg-ink-950/40 p-3">
      <header className="flex items-center gap-3">
        <span className="font-mono text-xs tabular-nums text-ink-700">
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
          onClick={async () => {
            setStarring(true);
            const next = !gen.favourite;
            // Optimistic: the star should feel instant, and the worst case is
            // one stale icon that the next load corrects.
            setGen((p) => ({ ...p, favourite: next }));
            try {
              await setFavourite(gen.id, next);
            } catch {
              setGen((p) => ({ ...p, favourite: !next }));
            } finally {
              setStarring(false);
            }
          }}
          className={`transition ${gen.favourite ? "text-amber-400" : "text-ink-700 hover:text-ink-400"}`}
        >
          {gen.favourite ? "★" : "☆"}
        </button>
        <span
          className={`rounded-full px-2 py-0.5 text-xs font-medium ${
            STATUS_STYLES[gen.status] ?? STATUS_STYLES.queued
          }`}
        >
          {gen.status}
        </span>
        {gen.seed !== undefined && (
          <span className="font-mono text-xs text-ink-700">seed {gen.seed}</span>
        )}
        {gen.qualityRetries > 0 && (
          <span
            className="font-mono text-xs text-amber-400/80"
            title="The first take came back empty, so it was rolled again with a new seed"
          >
            rerolled
          </span>
        )}
        {gen.parentId && (
          <span
            className="font-mono text-xs text-ink-700"
            title={`Rolled from ${gen.parentId}`}
          >
            ↳ re-roll
          </span>
        )}
      </header>

      {running && (
        <div className="mt-3">
          <div
            className="h-1.5 overflow-hidden rounded-full bg-ink-800"
            role="progressbar"
            aria-valuenow={Math.round(gen.progress)}
            aria-valuemin={0}
            aria-valuemax={100}
          >
            <div
              className="h-full rounded-full bg-lyra-500 transition-[width] duration-500"
              style={{ width: `${Math.max(4, gen.progress)}%` }}
            />
          </div>
          <p className="mt-1.5 text-xs text-ink-400">
            {gen.message || "waiting for a worker"}
          </p>
        </div>
      )}

      {gen.status === "failed" && gen.error && (
        <Failure gen={gen} />
      )}

      {gen.status === "succeeded" && (
        <div className="mt-3">
          <Waveform url={audioUrl(gen.id)} />
        </div>
      )}

      {detected && (
        <div className="mt-3 flex flex-wrap items-center gap-1.5">
          <span className="text-xs text-ink-700">The model reports:</span>
          {detected.bpm !== undefined && (
            <Chip label={`${Math.round(detected.bpm)} BPM`} title="Beats per minute — how fast it is" />
          )}
          {detected.keyScale && (
            <Chip label={detected.keyScale} title="The key it settled in" />
          )}
          {detected.timeSignature && (
            <Chip label={detected.timeSignature} title="How many beats to a bar" />
          )}
          {onPinDetected && (
            <button
              type="button"
              onClick={() => onPinDetected(detected)}
              className="text-xs text-ink-400 underline underline-offset-2 transition hover:text-lyra-300"
            >
              Use these next
            </button>
          )}
        </div>
      )}

      <footer className="mt-3 flex flex-wrap items-center gap-x-4 gap-y-2 text-xs">
        <button
          type="button"
          onClick={() => onRollAgain(gen)}
          className="text-ink-400 underline underline-offset-2 transition hover:text-lyra-300"
        >
          Roll again
        </button>
        <button
          type="button"
          onClick={() => onStartFrom(recipe)}
          className="text-ink-400 underline underline-offset-2 transition hover:text-lyra-300"
        >
          Start from this
        </button>
        {gen.status === "succeeded" && (
          <a
            href={audioUrl(gen.id)}
            download={`lyra-${gen.id.slice(0, 8)}`}
            className="text-ink-400 underline underline-offset-2 transition hover:text-lyra-300"
          >
            Download
          </a>
        )}
        <button
          type="button"
          onClick={() => void exportTakes([gen.id])}
          title="Audio plus a sidecar with the full recipe"
          className="text-ink-400 underline underline-offset-2 transition hover:text-lyra-300"
        >
          Export
        </button>
        <button
          type="button"
          onClick={() => setShowRecipe((v) => !v)}
          aria-expanded={showRecipe}
          className="ml-auto text-ink-700 transition hover:text-ink-400"
        >
          Recipe {showRecipe ? "−" : "+"}
        </button>
      </footer>

      {showRecipe && (
        <div className="mt-3 rounded border border-ink-800 bg-ink-950/60 p-3">
          <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1 font-mono text-xs">
            <Row label="prompt" value={recipe.prompt} />
            {recipe.lyrics && <Row label="lyrics" value={recipe.lyrics} />}
            <Row label="provider" value={recipe.provider} />
            <Row label="model" value={recipe.model} />
            <Row label="duration" value={`${recipe.durationSec}s`} />
            <Row label="seed" value={String(recipe.seed ?? "—")} />
          </dl>

          {Object.keys(gen.meta ?? {}).length > 0 && (
            <>
              <p className="mt-3 mb-1 text-xs text-ink-700">
                Reported by the provider
              </p>
              <pre className="overflow-x-auto font-mono text-xs text-ink-400">
                {JSON.stringify(gen.meta, null, 2)}
              </pre>
            </>
          )}

          <button
            type="button"
            onClick={copyRecipe}
            className="mt-3 text-xs text-ink-400 underline underline-offset-2 transition hover:text-lyra-300"
          >
            {copied ? "Copied" : "Copy recipe"}
          </button>
        </div>
      )}
    </article>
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
    <div className="mt-3 rounded border border-red-900/50 bg-red-950/30 p-3">
      {gen.errorHint && (
        <p className="text-xs text-red-200">{gen.errorHint}</p>
      )}
      <pre className="mt-2 overflow-x-auto font-mono text-xs whitespace-pre-wrap text-red-300/90">
        {gen.error}
      </pre>
      <button
        type="button"
        onClick={copyReport}
        className="mt-2 text-xs text-red-300/70 underline underline-offset-2 transition hover:text-red-200"
      >
        {copied ? "Copied" : "Copy for a bug report"}
      </button>
    </div>
  );
}

/**
 * A detected value, glossed. These are the only place musical vocabulary
 * appears in the UI, and it appears attached to audio the user already chose
 * to listen to — which teaches the word instead of demanding it up front.
 */
function Chip({ label, title }: { label: string; title: string }) {
  return (
    <span
      title={title}
      className="cursor-help rounded border border-ink-800 bg-ink-900/60 px-2 py-0.5 font-mono text-xs text-ink-400"
    >
      {label}
    </span>
  );
}

function Row({ label, value }: { label: string; value: string }) {
  return (
    <>
      <dt className="text-ink-700">{label}</dt>
      <dd className="break-words whitespace-pre-wrap text-ink-200">{value}</dd>
    </>
  );
}
