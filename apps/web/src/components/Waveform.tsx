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
 * The player for one take, and the largest thing in its row — a take is audio
 * first and metadata second, and the layout should say so.
 *
 * wavesurfer.js touches the DOM and AudioContext on construction, so it is
 * imported dynamically inside the effect; a static import would break the
 * server render.
 */
export function Waveform({
  url,
  tone = "gen",
}: {
  url: string;
  /** Provenance: violet for audio a model made, teal for audio you brought. */
  tone?: "gen" | "src";
}) {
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

    // The dynamic import resolves after a tick, by which point the component
    // may already be gone. `disposed` prevents building a player nobody closes.
    let disposed = false;

    void (async () => {
      const { default: WaveSurferCtor } = await import("wavesurfer.js");
      if (disposed) return;

      // Unplayed audio is a neutral so it stays legible without competing;
      // the accent is reserved for how far you have listened. Using the
      // provenance colour for both made the whole waveform too dark to read.
      const wave = "#5b554c";
      const progress = tone === "src" ? "#5fcfb4" : "#b79cff";

      const ws = WaveSurferCtor.create({
        container,
        url,
        // Audio is fetched from the API origin, which may require the session
        // cookie; without this the waveform silently fails when a password is set.
        fetchParams: { credentials: "include" },
        height: 56,
        waveColor: wave,
        progressColor: progress,
        cursorColor: "#ece7dd",
        cursorWidth: 1,
        barWidth: 2,
        barGap: 1,
        barRadius: 0,
        normalize: true,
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
  }, [url, tone]);

  if (failed) {
    return (
      <p className="border-l-2 border-l-bad py-1 pl-3 text-[0.8125rem] text-bad">
        Could not decode this audio.{" "}
        <a href={url} className="underline underline-offset-2" download>
          Download it
        </a>{" "}
        to inspect the file.
      </p>
    );
  }

  return (
    <div className="flex items-center gap-4">
      <button
        type="button"
        onClick={() => waveRef.current?.playPause()}
        disabled={!ready}
        aria-label={playing ? "Pause" : "Play"}
        className={`grid size-9 shrink-0 place-items-center rounded-full border transition ${
          tone === "src"
            ? "border-src-700 text-src-400 hover:border-src-400"
            : "border-gen-700 text-gen-400 hover:border-gen-400"
        } disabled:cursor-not-allowed disabled:border-ink-800 disabled:text-ink-600`}
      >
        {playing ? (
          <svg viewBox="0 0 24 24" className="size-3.5" fill="currentColor" aria-hidden>
            <rect x="6" y="5" width="4" height="14" rx="0.5" />
            <rect x="14" y="5" width="4" height="14" rx="0.5" />
          </svg>
        ) : (
          <svg viewBox="0 0 24 24" className="ml-0.5 size-3.5" fill="currentColor" aria-hidden>
            <path d="M8 5.5v13a1 1 0 0 0 1.5.87l11-6.5a1 1 0 0 0 0-1.74l-11-6.5A1 1 0 0 0 8 5.5Z" />
          </svg>
        )}
      </button>

      <div ref={containerRef} className="min-w-0 flex-1" />

      <span className="shrink-0 font-mono text-[0.6875rem] text-ink-500">
        {formatTime(current)}
        <span className="text-ink-700"> / </span>
        {formatTime(total)}
      </span>
    </div>
  );
}
