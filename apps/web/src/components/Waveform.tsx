"use client";

import { useEffect, useRef, useState } from "react";
import type WaveSurfer from "wavesurfer.js";

/**
 * The waveform for one take. It draws and it seeks — it does not play.
 *
 * Playback belongs to the single audio element in the shell, so this only
 * renders peaks and follows that clock. Two consequences worth knowing: the
 * cursor of the take you are listening to is driven from outside, and clicking
 * anywhere on a waveform both selects that take and seeks into it.
 */
export function Waveform({
  url,
  tone = "gen",
  active = false,
  currentTime = 0,
  onSeek,
}: {
  url: string;
  /** Provenance: violet for audio a model made, teal for audio you brought. */
  tone?: "gen" | "src";
  /** True when this take is the one loaded in the transport. */
  active?: boolean;
  currentTime?: number;
  /** Called with the seconds clicked, which also makes this take current. */
  onSeek: (seconds: number) => void;
}) {
  const containerRef = useRef<HTMLDivElement>(null);
  const waveRef = useRef<WaveSurfer | null>(null);
  const seekRef = useRef(onSeek);
  seekRef.current = onSeek;

  const [ready, setReady] = useState(false);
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

      const ws = WaveSurferCtor.create({
        container,
        url,
        // Audio is fetched from the API origin, which may require the session
        // cookie; without this the waveform silently fails when a password is set.
        fetchParams: { credentials: "include" },
        height: 48,
        // Unplayed audio is a neutral so it stays legible without competing;
        // the accent is reserved for how far you have listened.
        waveColor: "#4f4a43",
        progressColor: tone === "src" ? "#5fcfb4" : "#b79cff",
        cursorWidth: 0,
        barWidth: 2,
        barGap: 1,
        barRadius: 0,
        normalize: true,
      });

      ws.on("ready", () => setReady(true));
      ws.on("error", () => setFailed(true));
      // Clicking is a request to listen from here, handled by the shell.
      ws.on("click", (relative: number) => {
        seekRef.current(relative * ws.getDuration());
      });

      waveRef.current = ws;
    })();

    return () => {
      disposed = true;
      waveRef.current?.destroy();
      waveRef.current = null;
    };
  }, [url, tone]);

  // Follow the transport rather than run a clock of our own. A take that is not
  // current shows no progress at all, which is what makes the active one
  // obvious in a long list.
  useEffect(() => {
    const ws = waveRef.current;
    if (!ws || !ready) return;

    const total = ws.getDuration();
    if (!active) {
      ws.seekTo(0);
      return;
    }
    if (total > 0) ws.seekTo(Math.min(1, currentTime / total));
  }, [active, currentTime, ready]);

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
    <div className="relative">
      <div ref={containerRef} className="cursor-pointer" />
      {!ready && (
        // A skeleton the same height as the waveform, so the row does not jump
        // when peaks arrive.
        <div className="absolute inset-0 animate-pulse rounded-sm bg-ink-850" />
      )}
    </div>
  );
}
