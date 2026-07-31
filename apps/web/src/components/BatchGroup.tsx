"use client";

import type { Batch, Detected, Generation, Model, Recipe, Task } from "@/lib/api";
import { TakeCard } from "./TakeCard";

function relativeTime(iso: string): string {
  const seconds = Math.round((Date.now() - new Date(iso).getTime()) / 1000);
  if (seconds < 60) return "just now";
  const minutes = Math.round(seconds / 60);
  if (minutes < 60) return `${minutes}m ago`;
  const hours = Math.round(minutes / 60);
  if (hours < 24) return `${hours}h ago`;
  return `${Math.round(hours / 24)}d ago`;
}

/**
 * Takes that were requested together, under the prompt that produced them.
 *
 * Grouping is what makes several takes legible rather than a wall of
 * undifferentiated rows: the recipe is stated once, and the takes below it
 * differ only by seed.
 */
export function BatchGroup({
  batch,
  onRollAgain,
  onStartFrom,
  onPinDetected,
  modelOf,
  onAct,
}: {
  batch: Batch;
  onRollAgain: (from: Generation) => void;
  onStartFrom: (recipe: Recipe) => void;
  onPinDetected: (d: Detected) => void;
  modelOf: (g: Generation) => Model | null;
  onAct: (source: Generation, task: Task, range?: [number, number]) => void;
}) {
  const first = batch.takes[0];
  if (!first) return null;

  const done = batch.takes.filter((t) => t.status === "succeeded").length;

  return (
    <section className="rounded-xl border border-ink-800 bg-ink-900/60 p-4 backdrop-blur">
      <header className="mb-3">
        <p className="text-sm text-ink-200">{first.prompt}</p>
        <p className="mt-1 font-mono text-xs text-ink-700">
          {first.provider} · {first.model} ·{" "}
          {batch.takes.length > 1
            ? `${done}/${batch.takes.length} takes`
            : "1 take"}{" "}
          · {relativeTime(first.createdAt)}
        </p>
      </header>

      <div className="space-y-2">
        {batch.takes.map((take, i) => (
          <TakeCard
            key={take.id}
            initial={take}
            index={i}
            onRollAgain={onRollAgain}
            onStartFrom={onStartFrom}
            onPinDetected={onPinDetected}
            model={modelOf(take)}
            onAct={onAct}
          />
        ))}
      </div>
    </section>
  );
}
