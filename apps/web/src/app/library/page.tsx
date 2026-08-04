"use client";

import { useEffect, useMemo, useState } from "react";
import { Download, Grid2x2, List, Music, Search, Trash2 } from "lucide-react";
import { exportTakes, formatBytes, type Generation } from "@/lib/api";
import { usePlayer } from "@/lib/player";
import { useStore, type Run } from "@/lib/store";
import { useToast } from "@/components/shell/Toasts";
import { Empty, RowSkeleton } from "@/components/Empty";
import { Import } from "@/components/Import";
import { RunGroup } from "@/components/RunGroup";
import { TakeTile } from "@/components/TakeRow";

type FilterKey = "kept" | "roots" | "latest" | "failed";

/**
 * Filters as things you can say about a take, not as a taxonomy.
 *
 * "Roots only" and "Latest only" are the two ends of a lineage: what you
 * started from, and what you ended up with. In a tool where one idea becomes
 * nine takes, those are the two lists worth having, and neither is expressible
 * as a tag.
 */
const FILTERS: { key: FilterKey; label: string; hint: string }[] = [
  { key: "kept", label: "Kept", hint: "Starred, and therefore safe when you clean up" },
  { key: "roots", label: "Roots", hint: "Takes that were not rolled from anything" },
  { key: "latest", label: "Latest", hint: "Takes nothing has been rolled from yet" },
  { key: "failed", label: "Failed", hint: "Only the ones that produced no usable audio" },
];

export default function LibraryPage() {
  const { takes, library, loading, error, prune, hasMore, loadingMore, loadMore } = useStore();
  const { runs } = useStore();
  const { setQueue } = usePlayer();
  const toast = useToast();

  const [query, setQuery] = useState("");
  const [on, setOn] = useState<Set<FilterKey>>(new Set());
  const [grid, setGrid] = useState(false);
  const [busy, setBusy] = useState(false);

  const parents = useMemo(
    () => new Set(takes.map((t) => t.parentId ?? t.sourceId).filter(Boolean) as string[]),
    [takes],
  );

  const shown = useMemo(() => {
    const q = query.trim().toLowerCase();
    return takes.filter((t) => {
      if (q && !t.prompt.toLowerCase().includes(q) && !String(t.seed ?? "").includes(q) && !t.model.toLowerCase().includes(q)) {
        return false;
      }
      if (on.has("kept") && !t.favourite) return false;
      // Failures are shown by default. They were hidden, which made the count
      // read "13 of 14" with no filter set — and hiding them contradicts the
      // product: a failed take keeps its recipe, can be rolled again, and is
      // exported like any other. "Failed" narrows to them rather than revealing
      // them.
      if (on.has("failed") && t.status !== "failed") return false;
      // A root has no ancestor; a latest has no descendant. Both are computed
      // from the same edge set, so they stay consistent as takes arrive.
      if (on.has("roots") && (t.parentId || t.sourceId)) return false;
      if (on.has("latest") && parents.has(t.id)) return false;
      return true;
    });
  }, [takes, query, on, parents]);

  // The runs that still have a take on screen, in the order the takes are in,
  // each carrying only the takes that survived the filter.
  const visibleRuns = useMemo(() => {
    const kept = new Set(shown.map((t) => t.id));
    const out: { run: Run; matched: number }[] = [];
    for (const run of runs) {
      const takes = run.takes.filter((t) => kept.has(t.id));
      if (takes.length === 0) continue;
      out.push({ run: { ...run, takes }, matched: takes.length });
    }
    return out;
  }, [runs, shown]);

  // Skipping in the transport follows what is on screen, filters included.
  useEffect(() => { setQueue(shown); }, [shown, setQueue]);

  // "All" is only all when nothing is filtered out *and* nothing is still
  // unloaded. library.takes is the server's count; takes.length is ours.
  const everything =
    shown.length === takes.length && (!library || takes.length >= library.takes);

  function toggle(key: FilterKey) {
    setOn((prev) => {
      const next = new Set(prev);
      if (next.has(key)) next.delete(key);
      else next.add(key);
      return next;
    });
  }

  async function pruneAll() {
    if (!library) return;
    const ok = window.confirm(
      `Delete ${library.prunable} track${library.prunable === 1 ? "" : "s"} you have not kept, and their audio? ` +
        `The ${library.favourites} you kept stay. This cannot be undone.`,
    );
    if (!ok) return;
    const going = library.prunable;
    setBusy(true);
    try {
      await prune();
      toast.ok(`Deleted ${going} unkept take${going === 1 ? "" : "s"}.`);
    } catch (err) {
      toast.bad(err instanceof Error ? err.message : "delete failed");
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="pane">
      <div className="flex flex-wrap items-start justify-between gap-4">
        <div>
          <h1 className="title" tabIndex={-1}>Library</h1>
          <p className="sub tnum">
            {library
              ? `${library.takes} track${library.takes === 1 ? "" : "s"} · ${library.favourites} kept · ${formatBytes(library.storageBytes)}`
              : "…"}
          </p>
        </div>
        <div className="flex flex-wrap gap-1.5">
          <Import />
          <button
            type="button" className="btn btn-sm" disabled={shown.length === 0}
            onClick={() =>
              void exportTakes(shown.map((t) => t.id))
                .then(() => toast.ok(`Exported ${shown.length} tracks, each with its recipe.`))
                .catch((err) => toast.bad(err instanceof Error ? err.message : "export failed"))
            }
            title="The audio, plus a file carrying its full recipe. No tier, no cap."
          >
            {/* Never "all" unless it is all. The header two lines up prints the
                true total from the server, and this button used to say "Export
                all" while sending whatever happened to be loaded — the headline
                promise silently delivering four percent of the library. */}
            <Download size={13} /> Export {everything ? "all" : `these ${shown.length}`}
          </button>
          <button
            type="button" className="btn btn-sm" disabled={busy || !library?.prunable}
            onClick={() => void pruneAll()}
          >
            <Trash2 size={13} /> Clean up {library?.prunable ?? 0}
          </button>
        </div>
      </div>

      <div className="mt-5 flex flex-wrap items-center gap-2">
        <label className="relative min-w-[220px] flex-1">
          <Search size={14} className="pointer-events-none absolute top-1/2 left-2.5 -translate-y-1/2 text-ink3" />
          <input
            value={query} onChange={(e) => setQuery(e.target.value)}
            placeholder="Search your tracks…" aria-label="Search tracks"
            className="field pl-8 text-[0.8125rem]"
          />
        </label>

        {FILTERS.map((f) => (
          <button
            key={f.key} type="button" className="chip" title={f.hint}
            aria-pressed={on.has(f.key)} onClick={() => toggle(f.key)}
          >
            {f.label}
          </button>
        ))}

        <div className="flex overflow-hidden rounded-3 border border-[var(--hairline)]">
          {[
            { on: false, icon: <List size={14} />, label: "List" },
            { on: true, icon: <Grid2x2 size={14} />, label: "Grid" },
          ].map((v) => (
            <button
              key={v.label} type="button" onClick={() => setGrid(v.on)}
              aria-pressed={grid === v.on} aria-label={v.label} title={v.label}
              className={`grid h-[34px] w-9 place-items-center transition-colors duration-[var(--m-1)] ease-[var(--ease-out)] ${
                grid === v.on ? "bg-s3 text-ink" : "text-ink3 hover:bg-s2"
              }`}
            >
              {v.icon}
            </button>
          ))}
        </div>
      </div>

      <div className="sec">
        <span className="label">
          {shown.length === takes.length
            ? `${takes.length} track${takes.length === 1 ? "" : "s"}`
            : `${shown.length} of ${takes.length}`}
          {library && takes.length < library.takes && ` · ${library.takes - takes.length} older not loaded`}
        </span>
      </div>

      {loading ? (
        <div className="flex flex-col gap-0.5">
          <RowSkeleton /><RowSkeleton /><RowSkeleton />
        </div>
      ) : shown.length === 0 ? (
        <Empty
          icon={<Music size={20} />}
          title={error ? "Nothing to show" : takes.length === 0 ? "Nothing here yet" : "Nothing matches"}
          body={
            error
              ? "The library is still there; this screen just cannot read it. See the banner above."
              : takes.length === 0
                ? "Every take you generate lands here with its seed, its recipe and whatever the model reported about it."
                : "Loosen a filter, or clear the search."
          }
          action={
            takes.length > 0 && (
              <button type="button" className="btn btn-sm" onClick={() => { setQuery(""); setOn(new Set()); }}>
                Clear filters
              </button>
            )
          }
        />
      ) : grid ? (
        <div className="grid grid-cols-[repeat(auto-fill,minmax(148px,1fr))] gap-3">
          {shown.map((t: Generation) => <TakeTile key={t.id} take={t} />)}
        </div>
      ) : (
        <div className="flex flex-col gap-0.5">
          {/* Grouped, because the prompt titles a run rather than a take. A
              filtered view still groups: the header says how many of the run
              survived, so a partial run does not read as the whole one. */}
          {visibleRuns.map(({ run, matched }) => (
            <RunGroup key={run.id} run={run} matched={matched} />
          ))}
        </div>
      )}

      {hasMore && !loading && (
        <div className="mt-5 flex justify-center">
          <button type="button" className="btn btn-sm" disabled={loadingMore} onClick={loadMore}>
            {loadingMore ? "Loading…" : "Load older takes"}
          </button>
        </div>
      )}
    </div>
  );
}
