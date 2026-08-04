"use client";

import Link from "next/link";
import { Star } from "lucide-react";
import { subtitleOf, titleOf, type Generation } from "@/lib/api";
import { usePlayer } from "@/lib/player";
import { useStore } from "@/lib/store";
import { useToast } from "@/components/shell/Toasts";
import { Sig, SigPlay } from "@/components/Sig";
import { Bars } from "@/components/Bars";

export function ago(iso: string): string {
  const secs = (Date.now() - new Date(iso).getTime()) / 1000;
  if (secs < 60) return "just now";
  if (secs < 3600) return `${Math.floor(secs / 60)}m ago`;
  if (secs < 86400) return `${Math.floor(secs / 3600)}h ago`;
  return `${Math.floor(secs / 86400)}d ago`;
}

/**
 * One take, as a line in a list.
 *
 * The whole line is a link to the take; the mark inside it is a button that
 * plays. Nesting a button in a link is invalid, so the row is a <div> holding
 * a stretched link — the anchor covers the row for hit-testing and keyboard
 * focus, and the mark sits above it.
 */
export function TakeRow({
  take,
  index,
  /**
   * Inside a run, where the header already carries the prompt.
   *
   * Eight takes from one press share their prompt exactly, so repeating it per
   * row turns a library into one string printed eight times and hides the only
   * things that differ. Here the row leads with what is different.
   */
  inRun = false,
}: {
  take: Generation;
  index?: number;
  inRun?: boolean;
}) {
  const { play, current, playing } = usePlayer();
  const { toggleFavourite } = useStore();
  const toast = useToast();

  const active = current?.id === take.id;
  const ready = take.status === "succeeded";
  const failed = take.status === "failed";
  const stopped = take.status === "canceled";

  return (
    <div
      data-on={active}
      className="row relative isolate"
      style={{ gridTemplateColumns: "26px 40px 1fr auto" }}
    >
      {/* The number is a position within a run. A take that is not in one has
          no position, so printing "1" beside every standalone row was noise
          that looked like information. */}
      <span className={`tnum text-center text-[0.6875rem] ${active ? "text-accent" : "text-ink3"}`}>
        {active && playing ? (
          <span className="eq" aria-label="playing"><i /><i /><i /></span>
        ) : index !== undefined ? (
          index + 1
        ) : null}
      </span>

      {ready ? (
        <SigPlay
          seed={take.seed} from={take.id} size={40} active={active} playing={active && playing}
          onClick={() => play(take)} label={`Play ${take.prompt}`}
        />
      ) : (
        <Sig seed={take.seed} from={take.id} size={40} className={failed || stopped ? "opacity-30 grayscale" : "opacity-40"} />
      )}

      <span className="min-w-0">
        <Link
          href={`/takes/${take.id}`}
          className={`block truncate text-[0.8125rem] before:absolute before:inset-0 before:z-0 before:content-[''] ${active ? "text-accent" : ""}`}
        >
          {/* Inside a session every take shares the prompt exactly, so an
              unnamed one leads with its position — "Take 2" is a thing a
              person says, and it is what tells them apart. */}
          {inRun && !take.name ? `Take ${(index ?? 0) + 1}` : titleOf(take)}
        </Link>
        <span className="mt-px block truncate text-[0.6875rem] text-ink3">
          {failed
            ? (take.error ?? "This one did not come back.")
            : stopped
              ? "Stopped before it ran"
              : !ready
                ? `${take.message || take.status} · ${Math.round(take.progress * 100)}%`
                : subtitleOf(take)}
        </span>
      </span>

      <span className="z-10 flex items-center gap-2.5 text-[0.6875rem] text-ink3">
        <span className="hidden sm:inline">{ago(take.createdAt)}</span>
        <button
          type="button"
          onClick={() =>
            void toggleFavourite(take.id).catch(() =>
              toast.bad("Could not change whether this take is kept."),
            )
          }
          aria-pressed={take.favourite}
          aria-label={take.favourite ? "Unkeep" : "Keep"}
          title={take.favourite ? "Kept — stays when you clean up" : "Keep"}
          className="icon-btn size-[26px]"
        >
          <Star size={13} className={take.favourite ? "fill-warn text-warn" : ""} />
        </button>
      </span>
    </div>
  );
}

/** The same take as a tile, for when the marks are what you are scanning. */
export function TakeTile({ take }: { take: Generation }) {
  const { play, current, playing } = usePlayer();
  const { toggleFavourite } = useStore();
  const toast = useToast();
  const active = current?.id === take.id;
  const ready = take.status === "succeeded";

  return (
    <div data-on={active} className="card relative isolate">
      <div className="relative">
        {ready ? (
          <button
            type="button"
            onClick={() => play(take)}
            aria-label={`Play ${titleOf(take)}`}
            className="group relative z-10 block w-full"
          >
            <Sig seed={take.seed} from={take.id} size={148} fill />
            <span
              data-on={active}
              className="absolute inset-0 grid place-items-center rounded-3 bg-[rgba(6,6,8,0.45)] text-[0.6875rem] text-white opacity-0 transition-opacity duration-[var(--m-1)] ease-[var(--ease-out)] group-hover:opacity-100 group-hover:duration-[var(--m-0)] data-[on=true]:opacity-100"
            >
              {active && playing ? "playing" : "play"}
            </span>
          </button>
        ) : (
          <Sig seed={take.seed} from={take.id} size={148} fill className="opacity-40" />
        )}
      </div>

      <Link href={`/takes/${take.id}`} className="line-clamp-2 text-[0.78125rem] leading-snug before:absolute before:inset-0 before:content-['']">
        {titleOf(take)}
      </Link>
      <Bars seed={take.seed} count={24} height={16} />

      {/* Keeping a take belongs in the view you browse in. It was only on the
          list and the take page, so the one screen built for scanning was the
          one where you could not act on what you found. */}
      <span className="z-10 flex items-center justify-between text-[0.65rem] text-ink3">
        <span className="truncate">{subtitleOf(take)}</span>
        <button
          type="button"
          onClick={(e) => {
            e.stopPropagation();
            void toggleFavourite(take.id).catch(() =>
              toast.bad("Could not change whether this take is kept."),
            );
          }}
          aria-pressed={take.favourite}
          aria-label={take.favourite ? "Unkeep" : "Keep"}
          title={take.favourite ? "Kept — stays when you clean up" : "Keep"}
          className="icon-btn size-[22px] shrink-0"
        >
          <Star size={12} className={take.favourite ? "fill-warn text-warn" : ""} />
        </button>
      </span>
    </div>
  );
}
