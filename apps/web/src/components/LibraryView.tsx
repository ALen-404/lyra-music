"use client";

import { useMemo, useState } from "react";
import { Download, Music4, Trash2 } from "lucide-react";
import {
  groupIntoBatches,
  type Detected,
  type Generation,
  type Library,
  type Model,
  type Recipe,
  type Task,
} from "@/lib/api";
import { BatchGroup } from "./BatchGroup";
import { EmptyState } from "./EmptyState";

type Filter = "all" | "kept";

/**
 * Everything ever generated, which is a different job from composing: here the
 * questions are what to keep, what to throw away, and what to take with you.
 */
export function LibraryView({
  history,
  library,
  onRollAgain,
  onStartFrom,
  onPinDetected,
  modelOf,
  onAct,
  onExportAll,
  onPrune,
  onGoCreate,
}: {
  history: Generation[];
  library: Library | null;
  onRollAgain: (from: Generation) => void;
  onStartFrom: (recipe: Recipe) => void;
  onPinDetected: (d: Detected) => void;
  modelOf: (g: Generation) => Model | null;
  onAct: (source: Generation, task: Task, range?: [number, number]) => void;
  onExportAll: () => void;
  onPrune: () => void;
  onGoCreate: () => void;
}) {
  const [filter, setFilter] = useState<Filter>("all");

  const shown = useMemo(
    () => (filter === "kept" ? history.filter((g) => g.favourite) : history),
    [history, filter],
  );
  const batches = useMemo(() => groupIntoBatches(shown), [shown]);

  return (
    <div className="mx-auto max-w-3xl px-6 py-8">
      <header className="mb-6 flex flex-wrap items-center justify-between gap-4">
        <div className="flex gap-1 rounded-lg bg-ink-900 p-0.5">
          {(["all", "kept"] as const).map((f) => (
            <button
              key={f}
              type="button"
              onClick={() => setFilter(f)}
              aria-pressed={filter === f}
              className={`rounded-md px-3 py-1 text-[0.8125rem] transition ${
                filter === f ? "bg-ink-800 text-ink-100" : "text-ink-500 hover:text-ink-300"
              }`}
            >
              {f === "all" ? "All" : "Kept"}
              {f === "kept" && library?.favourites ? (
                <span className="ml-1.5 font-mono text-[0.6875rem] text-ink-600">
                  {library.favourites}
                </span>
              ) : null}
            </button>
          ))}
        </div>

        <div className="flex items-center gap-1">
          <button
            type="button"
            onClick={onExportAll}
            disabled={shown.length === 0}
            className="flex items-center gap-1.5 rounded px-2.5 py-1.5 text-[0.75rem] text-ink-500 transition hover:bg-ink-850 hover:text-ink-100 disabled:pointer-events-none disabled:opacity-40"
          >
            <Download size={13} />
            Export all
          </button>
          {library && library.prunable > 0 && (
            <button
              type="button"
              onClick={onPrune}
              className="flex items-center gap-1.5 rounded px-2.5 py-1.5 text-[0.75rem] text-ink-500 transition hover:bg-bad/10 hover:text-bad"
            >
              <Trash2 size={13} />
              Delete {library.prunable} unkept
            </button>
          )}
        </div>
      </header>

      {batches.length === 0 ? (
        filter === "kept" ? (
          <EmptyState
            icon={<Music4 size={20} />}
            title="Nothing kept yet"
            body="Star a take to keep it. Starred takes survive pruning and are the ones worth coming back to."
          />
        ) : (
          <EmptyState
            icon={<Music4 size={20} />}
            title="Your library is empty"
            body="Everything you generate lands here with its seed and full recipe, so you can always run it again."
            action={{ label: "Make something", onClick: onGoCreate }}
          />
        )
      ) : (
        <div className="space-y-9">
          {batches.map((batch) => (
            <BatchGroup
              key={batch.key}
              batch={batch}
              onRollAgain={onRollAgain}
              onStartFrom={onStartFrom}
              onPinDetected={onPinDetected}
              modelOf={modelOf}
              onAct={onAct}
            />
          ))}
        </div>
      )}
    </div>
  );
}
