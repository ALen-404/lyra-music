"use client";

import { useEffect, useMemo, useRef, useState } from "react";
import Link from "next/link";
import { useRouter, useSearchParams } from "next/navigation";
import { ArrowRight, Minus, Plus, Sparkles } from "lucide-react";
import { estimateLyricsSeconds, recipeOf, type Preset } from "@/lib/api";
import { usePlayer } from "@/lib/player";
import { useStore } from "@/lib/store";
import { firstRunSeen } from "@/lib/firstRun";
import { Import } from "@/components/Import";
import { Sig } from "@/components/Sig";
import { Suspense } from "react";
import { ago } from "@/components/TakeRow";

const COUNTS = [1, 2, 4, 8];

/*
 * Create, wrapped because useSearchParams opts the route into client rendering
 * and Next wants the boundary named.
 */
export default function CreatePage() {
  return (
    <Suspense>
      <Create />
    </Suspense>
  );
}

function Create() {
  const router = useRouter();
  const params = useSearchParams();
  const { catalog, presets, runs, loading, error, queue, takeById, fetchTake } = useStore();
  const { setQueue } = usePlayer();

  const [prompt, setPrompt] = useState("");
  const [lyrics, setLyrics] = useState("");
  const [wordsOpen, setWordsOpen] = useState(false);
  const [selected, setSelected] = useState("");
  const [duration, setDuration] = useState(15);
  const [count, setCount] = useState(2);
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState<string | null>(null);
  // Provider knobs carried over from a take, so "change one field" does not
  // silently drop the tempo and key it was generated at.
  const [carried, setCarried] = useState<Record<string, unknown> | null>(null);
  const [from, setFrom] = useState<string | null>(null);

  /*
   * Filled in once. Doing it in an effect that re-runs would overwrite what the
   * user typed every time the store settles.
   *
   * `?from=<take>` wins over the default preset: arriving with a recipe is a
   * deliberate act, and it must not be stamped over by the starting point the
   * form falls back to when nobody asked for anything.
   */
  const seeded = useRef(false);
  const fromId = params.get("from");
  useEffect(() => {
    if (seeded.current || loading) return;

    if (fromId) {
      const take = takeById(fromId);
      if (!take) {
        // Older than the loaded page. Fetch it before deciding there is
        // nothing to start from.
        void fetchTake(fromId);
        return;
      }
      const recipe = recipeOf(take);
      setPrompt(recipe.prompt);
      setLyrics(recipe.lyrics);
      setWordsOpen(recipe.lyrics.trim().length > 0);
      setSelected(`${recipe.provider}:${recipe.model}`);
      setDuration(recipe.durationSec);
      setCarried(Object.keys(recipe.params).length > 0 ? recipe.params : null);
      setFrom(fromId);
      seeded.current = true;
      return;
    }

    const start = presets.find((p) => p.default) ?? presets[0];
    if (start) apply(start);
    const first = catalog[0];
    if (first?.models[0]) setSelected(`${first.provider}:${first.models[0].id}`);
    seeded.current = true;
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [loading, presets, catalog, fromId, takeById, fetchTake]);

  // "provider:model" is one value so the two cannot drift apart in state.
  const model = useMemo(() => {
    const [provider, id] = selected.split(":");
    const entry = catalog.find((c) => c.provider === provider);
    const found = entry?.models.find((m) => m.id === id);
    return found ? { provider, ...found } : null;
  }, [catalog, selected]);

  useEffect(() => {
    if (model?.maxSec && duration > model.maxSec) setDuration(model.maxSec);
  }, [model, duration]);

  // Lyrics that outrun the take get truncated by the model, which is much
  // easier to explain here than after the fact.
  const lyricsWarning = useMemo(() => {
    if (!model?.supportsLyrics || !lyrics.trim()) return null;
    const needed = estimateLyricsSeconds(lyrics);
    if (needed <= duration * 1.15) return null;
    return `Your words run about ${Math.round(needed)}s; this take is ${duration}s — the model will drop lines.`;
  }, [lyrics, duration, model]);

  const onlyMock = catalog.length > 0 && catalog.every((c) => c.provider === "mock");

  // First run, nothing configured: say how to point Lyra at a model before
  // showing a form whose only option is a sine wave. Once. Anyone who chooses
  // the mock, or who has a provider working, never sees it.
  useEffect(() => {
    if (loading || !onlyMock) return;
    if (firstRunSeen()) return;
    router.replace("/connect");
  }, [loading, onlyMock, router]);

  function apply(p: Preset) {
    setPrompt(p.prompt);
    setLyrics(p.lyrics ?? "");
    setDuration(p.durationSec);
    if (p.lyrics) setWordsOpen(true);
    // A preset is a fresh start, so it drops whatever a take carried in.
    setCarried(null);
    setFrom(null);
  }

  async function generate() {
    if (!model || !prompt.trim() || busy) return;
    setBusy(true);
    setFailure(null);
    try {
      const created = await queue({
        prompt: prompt.trim(),
        lyrics: model.supportsLyrics ? lyrics : "",
        provider: model.provider,
        model: model.id,
        durationSec: duration,
        count,
        params: carried ?? undefined,
        // Recorded, so a take started from another is joined to it in lineage
        // rather than looking like it appeared from nowhere.
        parentId: from ?? undefined,
      });
      // Straight to the run. What happens next is the thing worth watching,
      // and it has a URL you can send someone.
      const run = created[0]?.batchId ?? created[0]?.id;
      if (run) router.push(`/runs/${run}`);
    } catch (err) {
      setFailure(err instanceof Error ? err.message : "could not queue this run");
    } finally {
      setBusy(false);
    }
  }

  // G, because this screen has exactly one verb.
  //
  // Not while a dialog is open: the shortcut sheet lists "G — Generate", so
  // reading it and then pressing G to see what it does queued eight paid takes
  // and navigated away behind the sheet the user was still looking at.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key.toLowerCase() !== "g" || e.metaKey || e.ctrlKey || e.altKey) return;
      if (document.querySelector('[role="dialog"]')) return;
      const el = e.target as HTMLElement | null;
      if (el && (el.isContentEditable || ["INPUT", "TEXTAREA", "SELECT"].includes(el.tagName))) return;
      e.preventDefault();
      void generate();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  });

  const last = runs[0];

  // Skipping in the transport follows what this screen offers, which here is
  // the run it shows.
  useEffect(() => { setQueue(last?.takes ?? []); }, [last, setQueue]);

  return (
    <div>
      {onlyMock && (
        <div className="strip">
          <span className="flex-1">
            No model is configured, so you are on the offline mock — it proves the
            pipeline works, but it is not music.
          </span>
          <Link href="/connect" className="btn btn-sm shrink-0">Connect one</Link>
        </div>
      )}

      <div className="pane max-w-[820px]">
        {/* The one screen that is allowed a display size: it is the front door,
            and the door was previously a form label. */}
        <h1
          className="title mt-[4vh] text-center text-[clamp(1.6rem,3.2vw,2.1rem)]"
          tabIndex={-1}
        >
          What should exist?
        </h1>
        <p className="sub mb-7 text-center">
          Describe it once. Roll it until it is right. Every take keeps its recipe.
        </p>

        {/* Arriving with a recipe is a deliberate act, so the form says whose
            it is and offers the way out. Without this the fields are simply
            mysteriously full. */}
        {from && (
          <div className="mt-3 flex flex-wrap items-center gap-2.5 rounded-3 border border-[var(--hairline)] bg-s1 px-3 py-2 text-[0.78125rem] text-ink2">
            <Sig seed={takeById(from)?.seed} from={from} size={22} />
            <span>
              Starting from a take you already have — change what you want and
              generate.
            </span>
            {carried && (
              <span className="font-mono text-[0.65rem] text-ink3">
                carrying {Object.entries(carried).map(([k, v]) => `${k} ${v}`).join(" · ")}
              </span>
            )}
            <Link href={`/takes/${from}`} className="text-ink3 underline underline-offset-2 hover:text-ink2">
              open it
            </Link>
            <button
              type="button"
              onClick={() => { setFrom(null); setCarried(null); router.replace("/"); }}
              className="ml-auto text-ink3 underline underline-offset-2 hover:text-ink2"
            >
              start fresh
            </button>
          </div>
        )}

        {error && (
          <p className="fail mt-4 text-[0.8125rem] text-ink2">
            {error}
            <code>the API is not answering — check LYRA_API_URL and that the container is up</code>
          </p>
        )}

        {presets.length > 0 && (
          <div className="mt-[22px] mb-3.5 flex flex-wrap items-center justify-center gap-1.5">
            <span className="label mr-1">start from</span>
            {presets.map((p) => (
              <button
                key={p.id} type="button" onClick={() => apply(p)}
                title={p.description} aria-pressed={prompt === p.prompt}
                className="chip"
              >
                {p.label}
              </button>
            ))}
          </div>
        )}

        {/* One card is the instrument. Prompt on top at reading size, the
            knobs in its footer, the verb on the card itself — the parts were
            previously scattered down the page with the button at the end of
            the scroll, which is the opposite of how every tool people love
            arranges the same five controls. */}
        <div className="panel p-0">
        <textarea
          value={prompt}
          onChange={(e) => setPrompt(e.target.value)}
          rows={3}
          aria-label="Prompt"
          placeholder="Describe the style, instruments, and mood…"
          className="field-sizing-content w-full resize-none select-text bg-transparent px-5 pt-5 pb-2 text-[1.1875rem] leading-[1.4] tracking-[-0.02em] outline-none placeholder:text-ink3"
        />

        {model?.supportsLyrics && (
          <div className="mt-1 px-5">
            <button type="button" onClick={() => setWordsOpen((v) => !v)} className="btn btn-ghost">
              {wordsOpen ? <Minus size={13} /> : <Plus size={13} />}
              {lyrics.trim() ? "Words" : "Add words"}
            </button>
            <div className="reveal" data-open={wordsOpen}>
              <div>
                <textarea
                  value={lyrics} onChange={(e) => setLyrics(e.target.value)}
                  rows={5} aria-label="Lyrics" placeholder={"[verse]\n…"}
                  className="field mt-2 resize-y font-mono text-[0.78125rem] leading-relaxed"
                />
                {lyricsWarning && (
                  <p className="mt-1.5 font-mono text-[0.71875rem] text-warn">{lyricsWarning}</p>
                )}
              </div>
            </div>
          </div>
        )}

        <div className="mt-4 flex flex-wrap items-end gap-x-[26px] gap-y-5 border-t border-[var(--hairline)] px-5 pt-4">
          <label className="min-w-[210px] flex-1">
            <span className="label mb-[7px] block">model</span>
            <span className="select">
            <select
              value={selected} onChange={(e) => setSelected(e.target.value)}
              disabled={catalog.length === 0} className="field"
            >
              {catalog.map((entry) =>
                entry.models.map((m) => (
                  <option key={`${entry.provider}:${m.id}`} value={`${entry.provider}:${m.id}`}>
                    {m.label} — {entry.provider}
                  </option>
                )),
              )}
            </select>
            </span>
          </label>

          <label className="min-w-[170px] flex-1">
            <span className="label mb-[7px] flex items-baseline justify-between">
              length
              <span className="tnum font-mono text-ink2 normal-case tracking-normal">{duration}s</span>
            </span>
            <input
              type="range" min={5} max={model?.maxSec ?? 30} step={5} value={duration}
              onChange={(e) => setDuration(Number(e.target.value))}
              className="dial w-full"
            />
          </label>

          <div>
            <span className="label mb-[7px] block">takes</span>
            <div className="flex overflow-hidden rounded-3 border border-[var(--hairline)]">
              {COUNTS.map((n) => (
                <button
                  key={n} type="button" onClick={() => setCount(n)} aria-pressed={count === n}
                  className={`w-[38px] py-1.5 font-mono text-[0.78125rem] transition-colors duration-[var(--m-1)] ease-[var(--ease-out)] ${
                    count === n ? "bg-s3 text-ink" : "text-ink3 hover:bg-s2 hover:text-ink2"
                  }`}
                >
                  {n}
                </button>
              ))}
            </div>
          </div>
        </div>

        {failure && (
          <p className="fail mx-5 mt-4 text-[0.8125rem] text-ink2">
            Could not queue this run.<code>{failure}</code>
          </p>
        )}

        {/* Said before the click, not discovered after. A price we do not know
            is reported as unknown rather than guessed at or shown as free. */}
        <div className="mt-4 flex flex-wrap items-center justify-between gap-3.5 px-5 pb-5">
          <p className="tnum font-mono text-[0.75rem] text-ink3">
            {count} take{count > 1 ? "s" : ""}
            {model?.costPerRunUsd
              ? <> × ${model.costPerRunUsd.toFixed(3)} = <span className="text-ink2">${(model.costPerRunUsd * count).toFixed(3)}</span> on your {model.provider} key</>
              : model?.costPerRunUsd === 0
                ? <> · free · runs on your machine</>
                : <> · cost unknown for this model</>}
          </p>
          <button
            type="button" onClick={() => void generate()}
            disabled={busy || !model || !prompt.trim()}
            title="Generate (G)"
            className="btn btn-primary"
          >
            <Sparkles size={15} />
            {busy ? "Queueing…" : count > 1 ? `Generate ${count} takes` : "Generate"}
          </button>
        </div>
        </div>

        {/* The other way in. Someone whose audio already exists should not
            have to describe it into being first. */}
        <div className="sec">
          <span className="label">or start from audio you have</span>
          <Import className="ml-auto w-auto" />
        </div>

        <div className="sec">
          <span className="label">last run</span>
          <Link href="/library" className="font-mono text-[0.65rem] text-ink3 hover:text-ink2">
            all takes →
          </Link>
        </div>

        {last ? (
          <Link
            href={`/runs/${last.id}`}
            className="row"
            style={{ gridTemplateColumns: "40px 1fr auto" }}
          >
            <Sig seed={last.takes[0]?.seed} from={last.takes[0]?.id} size={40} />
            <span className="min-w-0">
              <span className="block truncate text-[0.8125rem]">{last.prompt}</span>
              <span className="mt-px block font-mono text-[0.65rem] text-ink3">
                {last.provider} · {last.takes.length} take{last.takes.length > 1 ? "s" : ""} · {ago(last.createdAt)}
              </span>
            </span>
            <ArrowRight size={15} className="text-ink3" />
          </Link>
        ) : (
          <p className="px-2.5 py-3 text-[0.8125rem] text-ink3">
            {loading ? "Loading…" : "Nothing generated yet. Press Generate — it works with no API key."}
          </p>
        )}
      </div>
    </div>
  );
}
