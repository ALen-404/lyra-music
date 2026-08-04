"use client";

import Link from "next/link";
import { ArrowRight } from "lucide-react";
import type { Run } from "@/lib/store";
import { TakeRow, ago } from "@/components/TakeRow";

/**
 * One press of Generate, as a block in the library.
 *
 * Without this the library was the prompt printed once per take: nine rows of
 * the same ninety characters, with the only differences — the seed, the mark,
 * the length — in the small line underneath. The prompt is a title for a run,
 * so it is printed once and the takes under it lead with what is different.
 *
 * A run of one renders as a plain row: a header over a single take is a header
 * that says nothing.
 */
export function RunGroup({ run, matched }: { run: Run; matched?: number }) {
  if (run.takes.length === 1) {
    return <TakeRow take={run.takes[0]} />;
  }

  return (
    <div className="mt-1 first:mt-0">
      <div className="flex items-baseline gap-3 px-2.5 pt-2 pb-1">
        <Link
          href={`/sessions/${run.id}`}
          className="min-w-0 flex-1 truncate text-[0.8125rem] text-ink2 hover:text-ink"
        >
          {/* The prompt, always. A name belongs to a take, so titling the group
              from its first one would mean naming take 1 silently retitled the
              whole run while naming take 2 did nothing. */}
          {run.prompt || "untitled"}
        </Link>
        <span className="shrink-0 text-[0.6875rem] text-ink3">
          {/* When a filter is on, say how many of the run survived it, so a
              partial run does not look like the whole run. */}
          {matched !== undefined && matched < run.takes.length
            ? `${matched} of ${run.takes.length} takes`
            : `${run.takes.length} takes`}
          {" · "}
          {ago(run.createdAt)}
        </span>
        <Link
          href={`/sessions/${run.id}`}
          aria-label="Open this session"
          className="icon-btn size-[22px] shrink-0"
        >
          <ArrowRight size={13} />
        </Link>
      </div>

      {/* Indented, so the block reads as one thing rather than as rows that
          happen to be adjacent. */}
      <div className="ml-2.5 flex flex-col gap-0.5 border-l border-[var(--hairline)] pl-2">
        {run.takes.map((t, i) => (
          <TakeRow key={t.id} take={t} index={i} inRun />
        ))}
      </div>
    </div>
  );
}
