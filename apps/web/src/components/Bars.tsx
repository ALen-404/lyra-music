"use client";

import { useMemo } from "react";
import { barHeights } from "@/lib/signature";

/**
 * A take's shape, derived from its seed.
 *
 * Not the real peaks — decoding audio for every row in a library of hundreds
 * costs a request and a decode each. It is honest about being a fingerprint
 * rather than a waveform: it is stable, it differs between takes, and it comes
 * from the same number the audio came from. The take page draws the real thing,
 * where there is one file and the peaks are worth the fetch.
 */
export function Bars({
  seed = 0, count = 40, height = 34, progress = 0, className = "",
}: {
  seed?: number;
  count?: number;
  height?: number;
  /** 0–1. Bars behind the playhead take the accent. */
  progress?: number;
  className?: string;
}) {
  const bars = useMemo(() => barHeights(seed, count), [seed, count]);
  const played = Math.round(progress * count);

  return (
    <div className={`wave ${className}`} style={{ height }} aria-hidden>
      {bars.map((h, i) => (
        <i key={i} data-on={i < played} style={{ height: `${h}%` }} />
      ))}
    </div>
  );
}
