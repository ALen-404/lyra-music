"use client";

import { useEffect, useState } from "react";
import { Pause, Play } from "lucide-react";
import { identity, signature } from "@/lib/signature";

/**
 * A take's signature mark, rendered client-side.
 *
 * The mark is drawn on a canvas, which the server does not have, so the first
 * paint is the empty surface and the image arrives on the next frame. Both
 * states occupy the same box, so nothing moves.
 */
export function Sig({
  seed, size, fill = false, from, className = "",
}: {
  seed?: number;
  /** Drawn at this many CSS pixels. With `fill`, still the resolution. */
  size: number;
  /** Stretch to the container instead of sitting at `size`. */
  fill?: boolean;
  /**
   * An id to draw from when there is no seed, which is the case for a take
   * somebody brought in. The mark then identifies the file rather than
   * claiming a recipe — an empty grey square in a column of marks reads as a
   * broken take, not an imported one.
   */
  from?: string;
  className?: string;
}) {
  const [src, setSrc] = useState("");
  useEffect(() => {
    const n = seed ?? (from ? identity(from) : undefined);
    setSrc(n === undefined ? "" : signature(n, size));
  }, [seed, from, size]);

  return (
    // eslint-disable-next-line @next/next/no-img-element
    <img
      src={src || undefined}
      alt=""
      width={size}
      height={size}
      style={fill ? undefined : { width: size, height: size }}
      className={`block shrink-0 overflow-hidden rounded-3 bg-s3 ${fill ? "aspect-square w-full" : ""} ${className}`}
    />
  );
}

/**
 * The mark, doubling as the play button for its take.
 *
 * Giving the picture the job means the row needs no separate control, and the
 * thing you click is the thing you are choosing. The overlay is permanent
 * while this take is loaded, and hover-only otherwise — on touch there is no
 * hover, so it stays out of the way until it is the current take.
 */
export function SigPlay({
  seed, size, playing, active, onClick, label, from,
}: {
  seed?: number;
  size: number;
  playing: boolean;
  active: boolean;
  onClick: () => void;
  label: string;
  /** Stands in for the seed on a take somebody brought in. */
  from?: string;
}) {
  return (
    <button
      type="button"
      onClick={(e) => { e.stopPropagation(); onClick(); }}
      aria-label={label}
      className="group relative z-10 shrink-0 rounded-3"
    >
      <Sig seed={seed} from={from} size={size} />
      <span
        data-on={active}
        className="absolute inset-0 grid place-items-center rounded-3 bg-[rgba(6,6,8,0.5)] text-white opacity-0 transition-opacity duration-[var(--m-1)] ease-[var(--ease-out)] group-hover:opacity-100 group-hover:duration-[var(--m-0)] group-focus-visible:opacity-100 data-[on=true]:opacity-100"
      >
        {playing ? <Pause size={size > 40 ? 18 : 14} fill="currentColor" /> : <Play size={size > 40 ? 18 : 14} fill="currentColor" />}
      </span>
    </button>
  );
}
