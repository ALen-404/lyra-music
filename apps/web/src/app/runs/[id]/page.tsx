"use client";

import { use, useEffect, useState } from "react";
import Link from "next/link";
import { ArrowLeft, Check, Copy, Pencil, RotateCw, Square } from "lucide-react";
import { detectedOf, isTerminal, type Generation } from "@/lib/api";
import { usePlayer } from "@/lib/player";
import { useStore } from "@/lib/store";
import { useToast } from "@/components/shell/Toasts";
import { Sig, SigPlay } from "@/components/Sig";
import { Bars } from "@/components/Bars";
import { Compare } from "@/components/Compare";

/**
 * One press of Generate, and everything the model reported about it.
 *
 * This screen is the product's argument. Every other tool shows you the audio
 * and throws the run away; here the recipe sits beside the takes, marked where
 * it was a default nobody chose and where the provider rewrote what you asked
 * for.
 */
export default function RunPage({ params }: { params: Promise<{ id: string }> }) {
  const { id } = use(params);
  const { runById, modelOf, queue, loading, fetchRun, stop } = useStore();
  const { setQueue } = usePlayer();
  const toast = useToast();
  const [copied, setCopied] = useState(false);
  const [busy, setBusy] = useState(false);

  const run = runById(id);
  const takes = run?.takes ?? [];

  // A run's id is its batch id, not any take's, and Create routes here
  // precisely because the URL is shareable. Fetch the batch before saying no.
  const [missing, setMissing] = useState(false);
  useEffect(() => {
    if (run || loading) return;
    let cancelled = false;
    void fetchRun(id).then((found) => {
      if (!cancelled && !found) setMissing(true);
    });
    return () => { cancelled = true; };
  }, [id, run, loading, fetchRun]);

  useEffect(() => {
    setQueue(takes);
  }, [takes, setQueue]);

  if (!run) {
    return (
      <div className="pane">
        <p className="text-[0.8125rem] text-ink3">
          {missing ? "That run is not in this library." : "Loading…"}
        </p>
      </div>
    );
  }

  const model = modelOf(run.takes[0]);
  const done = takes.filter((t) => t.status === "succeeded").length;
  const failed = takes.filter((t) => t.status === "failed").length;
  const stopped = takes.filter((t) => t.status === "canceled").length;
  const inflight = takes.some((t) => !isTerminal(t.status));
  const first = takes[0];
  const requested =
    typeof first.params?.durationSec === "number" ? first.params.durationSec : first.durationSec;

  /** Re-run this recipe. Same seeds reproduces; new seeds explores. */
  async function again(sameSeeds: boolean) {
    setBusy(true);
    try {
      let landed;
      for (const t of sameSeeds ? takes : takes.slice(0, 1)) {
        const created = await queue({
          prompt: t.prompt,
          lyrics: t.lyrics,
          provider: t.provider,
          model: t.model,
          durationSec: typeof t.params?.durationSec === "number" ? t.params.durationSec : (t.durationSec ?? 15),
          seed: sameSeeds ? t.seed : undefined,
          parentId: t.id,
          count: sameSeeds ? 1 : takes.length,
          params: t.params,
        });
        landed = landed ?? created[0];
      }
      const to = landed?.batchId ?? landed?.id;
      toast.ok(
        sameSeeds
          ? "Re-running the same seeds — the audio should come back identical."
          : "Re-running with new seeds.",
        to ? { href: `/runs/${to}`, label: "Open" } : undefined,
      );
    } catch (err) {
      toast.bad(err instanceof Error ? err.message : "could not queue that run");
    } finally {
      setBusy(false);
    }
  }

  function copyJson() {
    void navigator.clipboard
      .writeText(JSON.stringify({ run: run!.id, takes: takes.map(recipeJson) }, null, 2))
      .then(() => {
        setCopied(true);
        setTimeout(() => setCopied(false), 1600);
      })
      .catch(() => toast.bad("The browser would not give this page the clipboard."));
  }

  // Wide enough for four takes beside the recipe, bounded so a run of one does
  // not strand its content against the left edge of a desert.
  return (
    <div className="pane max-w-[1180px]">
      <div className="flex flex-wrap items-start justify-between gap-5">
        <div>
          <Link href="/" className="btn btn-ghost mb-1.5"><ArrowLeft size={14} /> Create</Link>
          <h1 className="title" tabIndex={-1}>Run</h1>
          {/* Polite, and only the sentence that changes: a screen-reader user
              who pressed Generate had no way to learn the takes had landed
              short of re-reading the page. */}
          <p className="sub" aria-live="polite">
            {inflight
              ? `${done} of ${takes.length} landed`
              : `${done} of ${takes.length} succeeded` +
                (failed ? ` — ${failed} seed${failed > 1 ? "s" : ""} failed` : "") +
                (stopped ? ` — ${stopped} stopped` : "")}
            {" · "}
            {spent(takes)}
          </p>
        </div>

        <div className="flex flex-wrap gap-1.5">
          {/* Between seeing the price and paying it is the only moment a user
              can still act, and until now nothing was there. */}
          {inflight && (
            <button
              type="button" className="btn btn-sm text-warn" disabled={busy}
              onClick={() => {
                setBusy(true);
                void stop({ runId: run!.id })
                  .then((n) =>
                    toast.ok(
                      n === 0
                        ? "Nothing left to stop — they had already landed."
                        : `Stopped ${n} take${n > 1 ? "s" : ""}.`,
                    ),
                  )
                  .catch((err) => toast.bad(err instanceof Error ? err.message : "could not stop this run"))
                  .finally(() => setBusy(false));
              }}
            >
              <Square size={12} fill="currentColor" /> Stop
            </button>
          )}
          <button type="button" className="btn btn-sm" disabled={busy} onClick={() => void again(true)}>
            <RotateCw size={13} /> Run again, same seeds
          </button>
          <button type="button" className="btn btn-sm" disabled={busy} onClick={() => void again(false)}>
            Run again, new seeds
          </button>
          <Link href={`/?from=${takes[0].id}`} className="btn btn-sm">
            <Pencil size={13} /> Start from this
          </Link>
          <button type="button" className="btn btn-sm" onClick={copyJson}>
            {copied ? <Check size={13} className="text-ok" /> : <Copy size={13} />}
            {copied ? "Copied" : "Copy as JSON"}
          </button>
        </div>
      </div>

      <Compare takes={takes} />

      <div className="mt-[22px] grid gap-[26px] lg:grid-cols-[340px_1fr]">
        <div className="panel self-start">
          <span className="label">what actually ran</span>
          <dl className="kv mt-3">
            <dt>prompt</dt>
            <dd className="pick">{run.prompt}</dd>
            {rewritten(first) && (
              <>
                <dt>rewritten</dt>
                <dd className="pick !text-ink">{rewritten(first)}</dd>
              </>
            )}
            <dt>provider</dt><dd>{run.provider}</dd>
            <dt>model</dt><dd>{run.model}</dd>
            <dt>seeds</dt>
            <dd className="pick">{takes.map((t) => t.seed ?? "—").join(", ")}</dd>
            <dt>length</dt><dd>{requested}s requested</dd>
            {Object.entries(first.params ?? {})
              .filter(([k]) => k !== "durationSec")
              .map(([k, v]) => (
                <div key={k} className="contents">
                  <dt>{k}</dt>
                  <dd className="pick">{String(v)}</dd>
                </div>
              ))}
            {first.lyrics && (
              <>
                <dt>words</dt>
                <dd className="pick whitespace-pre-wrap">{first.lyrics}</dd>
              </>
            )}
          </dl>
        </div>

        <div className="stagger grid content-start gap-3 sm:grid-cols-2">
          {takes.map((t, i) => (
            <Slot key={t.id} take={t} index={i} />
          ))}
        </div>
      </div>
    </div>
  );
}

/**
 * What this run cost, from what each take recorded at the time.
 *
 * Not from the catalogue: migration 0004 stores the price per take precisely so
 * that an operator overriding LYRA_REPLICATE_MODELS, or Replicate moving its
 * list price, cannot silently restate what last month cost.
 */
function spent(takes: Generation[]): string {
  const priced = takes.filter((t) => t.costEstimateUsd !== undefined);
  if (priced.length === 0) return "cost unknown";
  const total = priced.reduce((n, t) => n + (t.costEstimateUsd ?? 0), 0);
  const unknown = takes.length - priced.length;
  if (total === 0 && unknown === 0) return "free";
  return `$${total.toFixed(3)}${unknown > 0 ? ` + ${unknown} unpriced` : ""}`;
}

/**
 * What the provider says it actually sent the model, when it says anything.
 *
 * The key is `resolvedPrompt` — what ACE-Step's provider writes, what
 * docs/providers.md and openapi.yaml both document. This read `rewrittenPrompt`
 * and fell back to `prompt`, neither of which any provider has ever written, so
 * the row could not render. On the screen whose whole subject is the difference
 * between what you asked for and what ran.
 */
function rewritten(t: Generation): string | null {
  const v = t.meta?.resolvedPrompt;
  return typeof v === "string" && v && v !== t.prompt ? v : null;
}

function recipeJson(t: Generation) {
  return {
    id: t.id,
    prompt: t.prompt,
    lyrics: t.lyrics || undefined,
    provider: t.provider,
    model: t.model,
    seed: t.seed,
    durationSec: typeof t.params?.durationSec === "number" ? t.params.durationSec : t.durationSec,
    params: t.params,
    status: t.status,
    meta: t.meta,
  };
}

/**
 * One take's cell in the run.
 *
 * Three shapes, because there are three things that can be true, and a spinner
 * for all of them would tell you the least useful one.
 */
function Slot({ take, index }: { take: Generation; index: number }) {
  const { play, current, playing } = usePlayer();
  const { queue } = useStore();
  const toast = useToast();
  const detected = detectedOf(take);
  const active = current?.id === take.id;

  if (take.status === "failed") {
    return (
      <div className="rounded-4 border border-[var(--hairline)] bg-s1 p-3" style={{ ["--i" as string]: index }}>
        <div className="fail">
          <p className="text-[0.78125rem] text-ink2">
            {take.errorHint ?? "This seed did not produce usable audio."}
          </p>
          <code className="pick">{take.error}</code>
        </div>
        {take.seed !== undefined && (
          <button
            type="button"
            className="btn btn-sm mt-2.5"
            onClick={() =>
              void queue({
                prompt: take.prompt, lyrics: take.lyrics, provider: take.provider,
                model: take.model, seed: take.seed,
                durationSec: typeof take.params?.durationSec === "number" ? take.params.durationSec : (take.durationSec ?? 15),
                parentId: take.id, count: 1, params: take.params,
              })
                .then(([t]) =>
                  toast.ok(`Retrying seed ${take.seed}.`, t ? { href: `/takes/${t.id}`, label: "Open" } : undefined),
                )
                .catch((err) => toast.bad(err instanceof Error ? err.message : "could not queue that"))
            }
          >
            Try this seed again
          </button>
        )}
      </div>
    );
  }

  if (take.status === "canceled") {
    return (
      <div
        className="relative min-h-[126px] rounded-4 border border-[var(--hairline)] bg-s1 p-3"
        style={{ ["--i" as string]: index }}
      >
        <div className="flex items-center gap-3">
          <Sig seed={take.seed} from={take.id} size={48} className="opacity-25 grayscale" />
          <div className="min-w-0 flex-1">
            <p className="font-mono text-[0.6875rem] text-ink3">seed {take.seed ?? "—"}</p>
            <p className="mt-1 font-mono text-[0.71875rem] text-ink3">
              stopped before it ran
            </p>
          </div>
        </div>
      </div>
    );
  }

  if (take.status !== "succeeded") {
    return (
      <div
        className="shimmer relative min-h-[126px] overflow-hidden rounded-4 border border-[var(--hairline)] bg-s1 p-3"
        style={{ ["--i" as string]: index }}
      >
        <div className="flex items-center gap-3">
          <Sig seed={take.seed} from={take.id} size={48} className="opacity-25 grayscale-[0.7] transition-[opacity,filter] duration-[var(--m-4)] ease-[var(--ease-out)]" />
          <div className="min-w-0 flex-1">
            <p className="font-mono text-[0.6875rem] text-ink3">seed {take.seed ?? "—"}</p>
            <p className="mt-1 font-mono text-[0.71875rem] text-ink2">
              {take.message || take.status}
            </p>
            <div
              className="track mt-2"
              role="progressbar"
              aria-label={`Take ${index + 1}`}
              aria-valuenow={Math.round((take.progress || 0) * 100)}
              aria-valuemin={0}
              aria-valuemax={100}
            >
              <i style={{ transform: `scaleX(${take.progress || 0.02})` }} />
            </div>
          </div>
        </div>
      </div>
    );
  }

  return (
    <div
      data-on={active}
      className="relative min-h-[126px] rounded-4 border border-[var(--hairline)] bg-s1 p-3 data-[on=true]:border-accent"
      style={{ ["--i" as string]: index }}
    >
      <div className="flex items-center gap-3">
        <SigPlay
          seed={take.seed} from={take.id} size={48} active={active} playing={active && playing}
          onClick={() => play(take)} label={`Play take ${index + 1}`}
        />
        <div className="min-w-0 flex-1">
          <Link
            href={`/takes/${take.id}`}
            className="font-mono text-[0.6875rem] text-ink3 before:absolute before:inset-0 before:content-[''] hover:text-ink2"
          >
            take {index + 1} · seed {take.seed ?? "—"}
          </Link>
          <Bars seed={take.seed} count={40} height={26} className="mt-1.5" />
        </div>
      </div>
      {detected && (
        <p className="mt-2.5 font-mono text-[0.65rem] text-ink3">
          reported{" "}
          {[detected.bpm && `${detected.bpm} BPM`, detected.keyScale, detected.timeSignature]
            .filter(Boolean)
            .join(" · ")}
        </p>
      )}
    </div>
  );
}
