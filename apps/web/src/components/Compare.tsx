"use client";

import { useEffect } from "react";
import { titleOf, type Generation } from "@/lib/api";
import { usePlayer } from "@/lib/player";
import { Sig } from "@/components/Sig";

/**
 * Switch between a run's takes without losing your place.
 *
 * Asking for four takes is asking a question — which of these is the one? —
 * and answering it means hearing the same eight seconds four times. Playing
 * each from the start and scrubbing back is not comparing; it is auditioning
 * four times and remembering.
 *
 * So this keeps the playhead. Press 2 at 0:12 and you are at 0:12 of take 2.
 * Number keys as well as clicks, because the whole gesture is repetition and
 * moving a mouse between four targets is the slow way to do it.
 */
export function Compare({ takes }: { takes: Generation[] }) {
  const { current, playing, play, swapTo, time } = usePlayer();

  const playable = takes.filter((t) => t.status === "succeeded");
  const at = playable.findIndex((t) => t.id === current?.id);
  const active = at >= 0;

  useEffect(() => {
    if (playable.length < 2) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.metaKey || e.ctrlKey || e.altKey) return;
      const el = e.target as HTMLElement | null;
      if (el && (el.isContentEditable || ["INPUT", "TEXTAREA", "SELECT"].includes(el.tagName))) return;
      if (document.querySelector('[role="dialog"]')) return;

      const n = Number(e.key);
      if (!Number.isInteger(n) || n < 1 || n > playable.length) return;
      e.preventDefault();
      const take = playable[n - 1];
      // Nothing from this run is loaded yet, so there is no position to keep.
      if (active) swapTo(take);
      else play(take);
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [playable, active, swapTo, play]);

  if (playable.length < 2) return null;

  return (
    <div className="mt-4 flex flex-wrap items-center gap-2">
      <span className="mr-1 text-[0.6875rem] text-ink3">Compare</span>
      {playable.map((t, i) => {
        const on = t.id === current?.id;
        return (
          <button
            key={t.id}
            type="button"
            onClick={() => (active ? swapTo(t) : play(t))}
            aria-pressed={on}
            title={`${titleOf(t)} — press ${i + 1}`}
            className={`flex items-center gap-2 rounded-3 border py-1 pr-2.5 pl-1 transition-colors duration-[var(--m-1)] ease-[var(--ease-out)] ${
              on
                ? "border-accent bg-s2 text-ink"
                : "border-[var(--hairline)] text-ink2 hover:bg-s2 hover:text-ink"
            }`}
          >
            <Sig seed={t.seed} from={t.id} size={22} />
            <span className="tnum text-[0.75rem]">{i + 1}</span>
            {on && playing && <span className="eq" aria-hidden><i /><i /><i /></span>}
          </button>
        );
      })}
      {active && (
        <span className="tnum ml-1 text-[0.6875rem] text-ink3">
          keeping your place at {Math.floor(time / 60)}:
          {Math.floor(time % 60).toString().padStart(2, "0")}
        </span>
      )}
    </div>
  );
}
