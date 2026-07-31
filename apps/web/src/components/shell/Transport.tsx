"use client";

import { Download, Pause, Play, SkipBack, SkipForward, Star, X } from "lucide-react";
import { audioUrl } from "@/lib/api";
import { usePlayer } from "@/lib/player";

function clock(seconds: number): string {
  if (!Number.isFinite(seconds)) return "0:00";
  const m = Math.floor(seconds / 60);
  const s = Math.floor(seconds % 60);
  return `${m}:${s.toString().padStart(2, "0")}`;
}

/**
 * The transport: what is playing, and the controls for it, fixed to the foot of
 * the shell.
 *
 * It is absent until something is playing rather than sitting there empty —
 * a permanently dead control strip is the sort of thing that makes a product
 * feel like a mockup of itself.
 */
export function Transport() {
  const { current, playing, time, duration, toggle, seek, stop, skip } = usePlayer();

  if (!current) return null;

  const total = duration || current.durationSec || 0;
  const progress = total > 0 ? (time / total) * 100 : 0;

  return (
    <div className="border-t border-ink-800 bg-ink-900/95 backdrop-blur">
      {/* The seek bar is the full width of the transport and sits on its top
          edge, so the whole strip reads as one instrument. */}
      <label className="group relative block h-1 cursor-pointer bg-ink-800">
        <span
          className="absolute inset-y-0 left-0 bg-gen-500 transition-[width] duration-100"
          style={{ width: `${progress}%` }}
        />
        <input
          type="range"
          min={0}
          max={Math.max(1, total)}
          step={0.1}
          value={time}
          onChange={(e) => seek(Number(e.target.value))}
          aria-label="Seek"
          className="absolute inset-0 h-full w-full cursor-pointer opacity-0"
        />
      </label>

      <div className="mx-auto flex max-w-6xl items-center gap-4 px-5 py-2.5">
        <div className="flex items-center gap-1">
          <IconButton label="Previous take" onClick={() => skip(-1)}>
            <SkipBack size={16} />
          </IconButton>

          <button
            type="button"
            onClick={toggle}
            aria-label={playing ? "Pause" : "Play"}
            className="grid size-9 place-items-center rounded-full bg-gen-500 text-ink-950 transition hover:bg-gen-400 active:scale-95"
          >
            {playing ? <Pause size={16} fill="currentColor" /> : <Play size={16} fill="currentColor" className="ml-0.5" />}
          </button>

          <IconButton label="Next take" onClick={() => skip(1)}>
            <SkipForward size={16} />
          </IconButton>
        </div>

        <div className="min-w-0 flex-1">
          <p className="truncate text-[0.8125rem] leading-tight text-ink-100">
            {current.prompt}
          </p>
          <p className="mt-0.5 hidden truncate font-mono text-[0.6875rem] text-ink-600 sm:block">
            {current.favourite && <Star size={10} className="mr-1 inline fill-warn text-warn" />}
            seed {current.seed ?? "—"}
            <span className="text-ink-700"> · </span>
            {current.model}
          </p>
        </div>

        <span className="hidden shrink-0 font-mono text-[0.6875rem] text-ink-500 sm:inline">
          {clock(time)}
          <span className="text-ink-700"> / </span>
          {clock(total)}
        </span>

        <div className="flex items-center gap-1">
          <span className="hidden sm:contents">
            <IconButton label="Download" href={audioUrl(current.id)} download={`lyra-${current.id.slice(0, 8)}`}>
              <Download size={15} />
            </IconButton>
          </span>
          <IconButton label="Close player" onClick={stop}>
            <X size={15} />
          </IconButton>
        </div>
      </div>
    </div>
  );
}

function IconButton({
  label,
  onClick,
  href,
  download,
  children,
}: {
  label: string;
  onClick?: () => void;
  href?: string;
  download?: string;
  children: React.ReactNode;
}) {
  const style =
    "grid size-8 place-items-center rounded text-ink-500 transition hover:bg-ink-800 hover:text-ink-100 active:scale-95";

  if (href) {
    return (
      <a href={href} download={download} aria-label={label} title={label} className={style}>
        {children}
      </a>
    );
  }
  return (
    <button type="button" onClick={onClick} aria-label={label} title={label} className={style}>
      {children}
    </button>
  );
}
