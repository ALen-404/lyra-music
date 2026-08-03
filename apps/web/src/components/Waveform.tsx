"use client";

import { useEffect, useRef, useState } from "react";
import type WaveSurfer from "wavesurfer.js";
import { Bars } from "./Bars";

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
  seed,
  tone = "gen",
  active = false,
  currentTime = 0,
  onSeek,
  selection,
  onSelect,
}: {
  url: string;
  /** Draws the placeholder while the real peaks decode. */
  seed?: number;
  /** Provenance: violet for audio a model made, teal for audio you brought. */
  tone?: "gen" | "src";
  /** True when this take is the one loaded in the transport. */
  active?: boolean;
  currentTime?: number;
  /** Called with the seconds clicked, which also makes this take current. */
  onSeek: (seconds: number) => void;
  /** A stretch in seconds, drawn over the peaks. */
  selection?: [number, number] | null;
  /** Set to make the waveform draggable. Dragging replaces clicking to seek. */
  onSelect?: (range: [number, number] | null) => void;
}) {
  const containerRef = useRef<HTMLDivElement>(null);
  const waveRef = useRef<WaveSurfer | null>(null);
  const seekRef = useRef(onSeek);
  seekRef.current = onSeek;
  const selectRef = useRef(onSelect);
  selectRef.current = onSelect;

  const [ready, setReady] = useState(false);
  const [failed, setFailed] = useState(false);
  const [duration, setDuration] = useState(0);
  const [dragging, setDragging] = useState<[number, number] | null>(null);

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
        waveColor: "#676771",
        progressColor: tone === "src" ? "#4fc3a9" : "#7c5cff",
        cursorWidth: 0,
        barWidth: 2,
        barGap: 1,
        barRadius: 0,
        normalize: true,
      });

      // `decode` gives the duration, which the range picker needs. `ready`
      // fires when the audio can play — before the peaks are drawn — so hiding
      // the placeholder on it left a blank hole for the couple of seconds a
      // thirty-second WAV takes to render. `redrawcomplete` is the event that
      // actually means "there is a waveform on screen".
      ws.on("decode", (seconds: number) => setDuration(seconds));
      ws.on("redrawcomplete", () => setReady(true));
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
      <p className="fail text-[0.8125rem] text-ink2">
        Could not decode this audio.{" "}
        <a href={url} className="underline underline-offset-2" download>
          Download it
        </a>{" "}
        to inspect the file.
      </p>
    );
  }

  const shown = dragging ?? selection ?? null;

  /*
   * Drag-to-select, drawn over wavesurfer rather than inside it.
   *
   * "Redo a part" is the one verb that needs a range, and until this existed
   * the API rejected every repaint the UI could send — a button that could not
   * succeed. The peaks are already the picture of the take, so the range
   * belongs on them rather than in two number fields.
   */
  function pointToSeconds(clientX: number): number {
    const box = containerRef.current?.getBoundingClientRect();
    if (!box || box.width === 0 || duration === 0) return 0;
    const at = (clientX - box.left) / box.width;
    return Math.min(duration, Math.max(0, at * duration));
  }

  function startDrag(e: React.PointerEvent) {
    if (!onSelect || !ready) return;
    const from = pointToSeconds(e.clientX);
    e.currentTarget.setPointerCapture(e.pointerId);
    setDragging([from, from]);
  }

  function moveDrag(e: React.PointerEvent) {
    // Guarded here rather than by attaching the handler conditionally: the
    // handler would then only exist after the re-render that pointerdown
    // triggers, and the opening moves of a quick drag would be dropped.
    setDragging((prev) => (prev ? [prev[0], pointToSeconds(e.clientX)] : null));
  }

  function endDrag() {
    if (!dragging) return;
    const [a, b] = dragging;
    setDragging(null);
    const [start, end] = a <= b ? [a, b] : [b, a];
    // A drag shorter than this is a click that wobbled, and the click handler
    // below has already treated it as one.
    selectRef.current?.(end - start < 0.4 ? null : [start, end]);
  }

  return (
    <div className="relative">
      <div ref={containerRef} className="cursor-pointer" />

      {onSelect && ready && (
        <div
          role="presentation"
          onPointerDown={startDrag}
          onPointerMove={moveDrag}
          onPointerUp={endDrag}
          onPointerCancel={endDrag}
          className="absolute inset-0 cursor-text touch-none"
        />
      )}

      {shown && duration > 0 && (
        <div
          aria-hidden
          className="pointer-events-none absolute inset-y-0 border-x border-accent bg-accent/20"
          style={{
            left: `${(Math.min(shown[0], shown[1]) / duration) * 100}%`,
            width: `${(Math.abs(shown[1] - shown[0]) / duration) * 100}%`,
          }}
        />
      )}

      {!ready && (
        /*
         * The take's own shape, dimmed, until the real peaks arrive.
         *
         * Decoding a thirty-second WAV in the browser takes a couple of
         * seconds, and this used to be a `bg-s2` rectangle on `s0` — a
         * two-percent lightness difference, so what a user actually saw was a
         * blank hole between the buttons and the tabs, then a waveform
         * appearing from nowhere. The seeded bars are already the picture of
         * this take, so the placeholder is the right shape rather than an
         * apology for not having one.
         */
        <div className="absolute inset-0 flex items-center opacity-40">
          <Bars seed={seed} count={96} height={48} />
        </div>
      )}
    </div>
  );
}
