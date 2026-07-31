"use client";

import { useEffect, useState } from "react";
import {
  audioUrl,
  isTerminal,
  streamGeneration,
  type Generation,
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
 * One generation in the history list. A card that is not yet finished opens its
 * own SSE stream and closes it as soon as the generation settles, so a long
 * history costs one connection per in-flight item rather than per row.
 */
export function GenerationCard({ initial }: { initial: Generation }) {
  const [gen, setGen] = useState(initial);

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
    // Re-subscribing on every status change would churn connections; the guard
    // above means this only ever runs for an unfinished generation.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [gen.id]);

  const running = gen.status === "running" || gen.status === "queued";

  return (
    <article className="rounded-xl border border-ink-800 bg-ink-900/60 p-4 backdrop-blur">
      <header className="flex flex-wrap items-start justify-between gap-3">
        <p className="min-w-0 flex-1 text-sm text-ink-200">{gen.prompt}</p>
        <span
          className={`shrink-0 rounded-full px-2.5 py-1 text-xs font-medium ${
            STATUS_STYLES[gen.status] ?? STATUS_STYLES.queued
          }`}
        >
          {gen.status}
        </span>
      </header>

      <p className="mt-1.5 font-mono text-xs text-ink-400">
        {gen.provider} · {gen.model}
        {gen.durationSec ? ` · ${Math.round(gen.durationSec)}s` : ""}
      </p>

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
        <p className="mt-3 rounded-lg bg-red-950/40 px-3 py-2 font-mono text-xs break-words text-red-300">
          {gen.error}
        </p>
      )}

      {gen.status === "succeeded" && (
        <div className="mt-4 space-y-2">
          <Waveform url={audioUrl(gen.id)} />
          <a
            href={audioUrl(gen.id)}
            download={`lyra-${gen.id.slice(0, 8)}`}
            className="inline-block text-xs text-ink-400 underline underline-offset-2 transition hover:text-lyra-300"
          >
            Download
          </a>
        </div>
      )}
    </article>
  );
}
