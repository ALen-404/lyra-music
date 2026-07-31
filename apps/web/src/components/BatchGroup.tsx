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
 * One entry in the session log: the prompt that was asked for, and the takes it
 * produced.
 *
 * Stating the recipe once above the takes is what makes several of them legible
 * rather than a wall of near-identical rows — they differ only by seed, so the
 * thing they share belongs at the top, not repeated on each.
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
    <section>
      <header className="mb-4">
        <p className="text-[0.9375rem] leading-snug text-ink-100">{first.prompt}</p>
        <p className="mt-1.5 font-mono text-[0.6875rem] text-ink-600">
          {first.provider}
          <span className="text-ink-700"> · </span>
          {first.model}
          <span className="text-ink-700"> · </span>
          {batch.takes.length > 1 ? `${done}/${batch.takes.length} takes` : "1 take"}
          <span className="text-ink-700"> · </span>
          {relativeTime(first.createdAt)}
        </p>
      </header>

      <div className="space-y-6">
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
