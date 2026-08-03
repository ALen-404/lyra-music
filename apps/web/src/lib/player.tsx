"use client";

import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import { audioUrl, type Generation } from "./api";

/**
 * One audio element for the whole application, owned by the shell.
 *
 * Take rows draw their own waveform but never play it: they hand a take to
 * this player and then follow its clock. That is what lets playback survive
 * switching views, keeps exactly one thing audible at a time, and gives the
 * transport bar something real to control — three things that were impossible
 * when every row owned its own playback.
 */
interface PlayerState {
  current: Generation | null;
  playing: boolean;
  /** Seconds elapsed in the current take. */
  time: number;
  /** Length of the current take, once known. */
  duration: number;
  play: (take: Generation) => void;
  toggle: () => void;
  seek: (seconds: number) => void;
  stop: () => void;
  /** The take before or after the current one, within whatever list is showing. */
  setQueue: (takes: Generation[]) => void;
  skip: (delta: 1 | -1) => void;
  /**
   * Switches to another take without losing your place in it.
   *
   * This is the whole point of asking for four takes: you are twelve seconds
   * in, at the bar you care about, and you want to hear what the other three
   * did with it. Starting each one from zero and scrubbing back is not
   * comparing, it is auditioning four times.
   */
  swapTo: (take: Generation) => void;
}

const PlayerContext = createContext<PlayerState | null>(null);

export function usePlayer(): PlayerState {
  const ctx = useContext(PlayerContext);
  if (!ctx) throw new Error("usePlayer must be used inside PlayerProvider");
  return ctx;
}

export function PlayerProvider({ children }: { children: React.ReactNode }) {
  const audioRef = useRef<HTMLAudioElement | null>(null);
  const queueRef = useRef<Generation[]>([]);

  const [current, setCurrent] = useState<Generation | null>(null);
  const [playing, setPlaying] = useState(false);
  const [time, setTime] = useState(0);
  const [duration, setDuration] = useState(0);

  // Created imperatively rather than rendered, so nothing in the tree can
  // remount it and interrupt playback.
  useEffect(() => {
    const audio = new Audio();
    audio.preload = "metadata";
    // The API may sit behind a session cookie on another origin.
    audio.crossOrigin = "use-credentials";
    audioRef.current = audio;

    const onTime = () => setTime(audio.currentTime);
    const onMeta = () => setDuration(audio.duration || 0);
    const onEnd = () => setPlaying(false);
    const onPlay = () => setPlaying(true);
    const onPause = () => setPlaying(false);

    audio.addEventListener("timeupdate", onTime);
    audio.addEventListener("loadedmetadata", onMeta);
    audio.addEventListener("ended", onEnd);
    audio.addEventListener("play", onPlay);
    audio.addEventListener("pause", onPause);

    return () => {
      audio.pause();
      audio.removeEventListener("timeupdate", onTime);
      audio.removeEventListener("loadedmetadata", onMeta);
      audio.removeEventListener("ended", onEnd);
      audio.removeEventListener("play", onPlay);
      audio.removeEventListener("pause", onPause);
      audioRef.current = null;
    };
  }, []);

  const play = useCallback((take: Generation) => {
    const audio = audioRef.current;
    if (!audio) return;

    const next = audioUrl(take.id);
    if (audio.src !== next) {
      audio.src = next;
      setTime(0);
      setDuration(take.durationSec ?? 0);
    }
    setCurrent(take);
    void audio.play().catch(() => setPlaying(false));
  }, []);

  const toggle = useCallback(() => {
    const audio = audioRef.current;
    if (!audio || !audio.src) return;
    if (audio.paused) void audio.play().catch(() => setPlaying(false));
    else audio.pause();
  }, []);

  const seek = useCallback((seconds: number) => {
    const audio = audioRef.current;
    if (!audio) return;
    audio.currentTime = seconds;
    setTime(seconds);
  }, []);

  const stop = useCallback(() => {
    audioRef.current?.pause();
    setCurrent(null);
    setPlaying(false);
  }, []);

  const setQueue = useCallback((takes: Generation[]) => {
    // Only takes with audio can be skipped to.
    queueRef.current = takes.filter((t) => t.status === "succeeded");
  }, []);

  const skip = useCallback(
    (delta: 1 | -1) => {
      const queue = queueRef.current;
      if (!current || queue.length === 0) return;
      const at = queue.findIndex((t) => t.id === current.id);
      const next = queue[(at < 0 ? 0 : at + delta + queue.length) % queue.length];
      if (next) play(next);
    },
    [current, play],
  );

  const swapTo = useCallback((take: Generation) => {
    const audio = audioRef.current;
    if (!audio) return;

    const at = audio.currentTime;
    const wasPlaying = !audio.paused;

    audio.src = audioUrl(take.id);
    setCurrent(take);

    // The position can only be restored once the new file's length is known;
    // setting currentTime before that is discarded.
    const restore = () => {
      audio.removeEventListener("loadedmetadata", restore);
      setDuration(audio.duration || take.durationSec || 0);
      audio.currentTime = Math.min(at, audio.duration || at);
      setTime(audio.currentTime);
      if (wasPlaying) void audio.play().catch(() => setPlaying(false));
    };
    audio.addEventListener("loadedmetadata", restore);
  }, []);

  // Space toggles playback, the one shortcut a listening tool owes you. Skipped
  // while typing, so it never eats a space in the prompt.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.code !== "Space" || e.metaKey || e.ctrlKey || e.altKey) return;
      const el = e.target as HTMLElement | null;
      if (
        el &&
        (el.isContentEditable ||
          ["INPUT", "TEXTAREA", "SELECT", "BUTTON"].includes(el.tagName))
      ) {
        return;
      }
      if (!audioRef.current?.src) return;
      e.preventDefault();
      toggle();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [toggle]);

  const value = useMemo(
    () => ({ current, playing, time, duration, play, toggle, seek, stop, setQueue, skip, swapTo }),
    [current, playing, time, duration, play, toggle, seek, stop, setQueue, skip, swapTo],
  );

  return <PlayerContext.Provider value={value}>{children}</PlayerContext.Provider>;
}
