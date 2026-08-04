"use client";

import { useEffect } from "react";
import { Download, Pause, Play, SkipBack, SkipForward, X } from "lucide-react";
import { audioUrl } from "@/lib/api";
import { usePlayer } from "@/lib/player";
import { signature } from "@/lib/signature";

function clock(seconds: number): string {
  if (!Number.isFinite(seconds)) return "0:00";
  const m = Math.floor(seconds / 60);
  const s = Math.floor(seconds % 60);
  return `${m}:${s.toString().padStart(2, "0")}`;
}

/**
 * What is playing, and the controls for it.
 *
 * Absent until something is playing rather than sitting there empty — a
 * permanently dead control strip is the sort of thing that makes a product
 * feel like a mockup of itself.
 */
export function Transport() {
  const { current, playing, time, duration, toggle, seek, stop, skip } = usePlayer();

  // Everything that clears the transport — the scroll padding that keeps a
  // focused control above it, the toasts that stack on top of it — measures
  // from this. When there is no transport, that distance is zero.
  useEffect(() => {
    document.documentElement.style.setProperty("--transport-h", current ? "72px" : "0px");
  }, [current]);

  if (!current) return null;

  const total = duration || current.durationSec || 0;
  const progress = total > 0 ? time / total : 0;

  return (
    <div className="border-t border-[var(--hairline)] bg-s1/85 backdrop-blur-md">
      {/* The seek bar spans the whole transport and sits on its top edge, so
          the strip reads as one instrument rather than a row of parts. */}
      <label className="relative block h-[3px] cursor-pointer bg-s3">
        <span
          className="absolute inset-y-0 left-0 w-full origin-left bg-gradient-to-r from-accent to-accent-hi"
          style={{ transform: `scaleX(${progress})` }}
        />
        <input
          type="range" min={0} max={Math.max(1, total)} step={0.1} value={time}
          onChange={(e) => seek(Number(e.target.value))}
          aria-label="Seek"
          className="absolute inset-0 h-full w-full cursor-pointer opacity-0"
        />
      </label>

      <div className="flex h-[calc(var(--transport-h)-2px)] items-center gap-3 px-4">
        <div className="flex items-center gap-1">
          <Icon label="Previous take" onClick={() => skip(-1)}><SkipBack size={15} /></Icon>
          <button
            type="button" onClick={toggle} aria-label={playing ? "Pause" : "Play"}
            className="grid size-[34px] place-items-center rounded-full bg-accent text-s0 transition-[opacity,transform] duration-[var(--m-1)] ease-[var(--ease-out)] hover:opacity-[.88] active:scale-[var(--press-sm)]"
          >
            {playing ? <Pause size={15} fill="currentColor" /> : <Play size={15} fill="currentColor" className="ml-0.5" />}
          </button>
          <Icon label="Next take" onClick={() => skip(1)}><SkipForward size={15} /></Icon>
        </div>

        <div className="flex min-w-0 flex-1 items-center gap-2.5">
          {current.seed !== undefined && (
            /* eslint-disable-next-line @next/next/no-img-element */
            <img src={signature(current.seed, 40)} alt="" width={40} height={40}
                 className={`size-10 shrink-0 rounded-3 ${playing ? "shadow-[0_0_16px_rgba(124,92,255,0.35)]" : ""}`} />
          )}
          <div className="min-w-0">
            <p className="truncate text-[0.8125rem] leading-tight">{current.prompt}</p>
            <p className="mt-px hidden truncate font-mono text-[0.65rem] text-ink3 sm:block">
              seed {current.seed ?? "—"} · {current.model}
            </p>
          </div>
        </div>

        <span className="tnum hidden shrink-0 font-mono text-[0.65rem] text-ink3 sm:inline">
          {clock(time)} <span className="text-ink3/50">/</span> {clock(total)}
        </span>

        <div className="flex items-center gap-1">
          <a href={audioUrl(current.id)} download={`lyra-${current.id.slice(0, 8)}`}
             aria-label="Download" title="Download"
             className="grid size-[30px] place-items-center rounded-2 text-ink3 transition-[background-color,color] duration-[var(--m-1)] ease-[var(--ease-out)] hover:bg-s3 hover:text-ink">
            <Download size={15} />
          </a>
          <Icon label="Close player" onClick={stop}><X size={15} /></Icon>
        </div>
      </div>
    </div>
  );
}

function Icon({ label, onClick, children }: { label: string; onClick: () => void; children: React.ReactNode }) {
  return (
    <button
      type="button" onClick={onClick} aria-label={label} title={label}
      className="grid size-[30px] place-items-center rounded-2 text-ink3 transition-[background-color,color,transform] duration-[var(--m-1)] ease-[var(--ease-out)] hover:bg-s3 hover:text-ink hover:duration-[var(--m-0)] active:scale-[var(--press-sm)]"
    >
      {children}
    </button>
  );
}
