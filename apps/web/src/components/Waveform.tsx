"use client";

import { useEffect, useRef, useState } from "react";
import type WaveSurfer from "wavesurfer.js";

function formatTime(seconds: number): string {
  if (!Number.isFinite(seconds)) return "0:00";
  const m = Math.floor(seconds / 60);
  const s = Math.floor(seconds % 60);
  return `${m}:${s.toString().padStart(2, "0")}`;
}

/**
 * Waveform player for a single finished generation.
 *
 * wavesurfer.js touches the DOM and AudioContext on construction, so it is
 * imported dynamically inside the effect rather than at module scope — a static
 * import would break the server render.
 */
export function Waveform({ url }: { url: string }) {
  const containerRef = useRef<HTMLDivElement>(null);
  const waveRef = useRef<WaveSurfer | null>(null);

  const [ready, setReady] = useState(false);
  const [playing, setPlaying] = useState(false);
  const [current, setCurrent] = useState(0);
  const [total, setTotal] = useState(0);
  const [failed, setFailed] = useState(false);

  useEffect(() => {
    const container = containerRef.current;
    if (!container) return;

    // The dynamic import resolves after a tick, by which point the component may
    // already be gone. `disposed` prevents building a player nobody will close.
    let disposed = false;

    void (async () => {
      const { default: WaveSurferCtor } = await import("wavesurfer.js");
      if (disposed) return;

      const ws = WaveSurferCtor.create({
        container,
        url,
        // Audio is fetched from the API origin, which may require the session
        // cookie; without this the waveform silently fails when a password is set.
        fetchParams: { credentials: "include" },
        height: 64,
        waveColor: "oklch(0.45 0.06 305)",
        progressColor: "oklch(0.75 0.16 305)",
        cursorColor: "oklch(0.86 0.01 285)",
        cursorWidth: 1,
        barWidth: 2,
        barGap: 2,
        barRadius: 2,
      });

      ws.on("ready", () => {
        setReady(true);
        setTotal(ws.getDuration());
      });
      ws.on("timeupdate", setCurrent);
      ws.on("play", () => setPlaying(true));
      ws.on("pause", () => setPlaying(false));
      ws.on("finish", () => setPlaying(false));
      ws.on("error", () => setFailed(true));

      waveRef.current = ws;
    })();

    return () => {
      disposed = true;
      waveRef.current?.destroy();
      waveRef.current = null;
    };
  }, [url]);

  if (failed) {
    return (
      <p className="rounded-lg bg-red-950/40 px-3 py-2 text-sm text-red-300">
        Could not decode this audio.{" "}
        <a href={url} className="underline" download>
          Download it
        </a>{" "}
        to inspect the file.
      </p>
    );
  }

  return (
    <div className="flex items-center gap-3">
      <button
        type="button"
        onClick={() => waveRef.current?.playPause()}
        disabled={!ready}
        aria-label={playing ? "Pause" : "Play"}
        className="grid size-10 shrink-0 place-items-center rounded-full bg-lyra-500 text-ink-950 transition hover:bg-lyra-400 disabled:cursor-not-allowed disabled:opacity-40"
      >
        {playing ? (
          <svg viewBox="0 0 24 24" className="size-4" fill="currentColor" aria-hidden>
            <rect x="6" y="5" width="4" height="14" rx="1" />
            <rect x="14" y="5" width="4" height="14" rx="1" />
          </svg>
        ) : (
          <svg viewBox="0 0 24 24" className="size-4" fill="currentColor" aria-hidden>
            <path d="M8 5.5v13a1 1 0 0 0 1.5.87l11-6.5a1 1 0 0 0 0-1.74l-11-6.5A1 1 0 0 0 8 5.5Z" />
          </svg>
        )}
      </button>

      <div ref={containerRef} className="min-w-0 flex-1" />

      <span className="w-20 shrink-0 text-right font-mono text-xs tabular-nums text-ink-400">
        {formatTime(current)} / {formatTime(total)}
      </span>
    </div>
  );
}
