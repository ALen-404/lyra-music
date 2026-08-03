"use client";

import { use, useMemo, useState } from "react";
import Link from "next/link";
import { ArrowLeft, Check, Copy, Download, RotateCw, Star } from "lucide-react";
import {
  audioUrl,
  detectedOf,
  detectedToParams,
  exportTakes,
  modelSupports,
  TASK_HINTS,
  TASK_LABELS,
  type Generation,
  type Task,
} from "@/lib/api";
import { usePlayer } from "@/lib/player";
import { useStore } from "@/lib/store";
import { useToast } from "@/components/shell/Toasts";
import { Sig } from "@/components/Sig";
import { Waveform } from "@/components/Waveform";
import { TakeRow } from "@/components/TakeRow";

function clock(seconds: number): string {
  const m = Math.floor(seconds / 60);
  const s = Math.floor(seconds % 60);
  return `${m}:${s.toString().padStart(2, "0")}`;
}

const TABS = ["reported", "recipe", "lineage"] as const;
type Tab = (typeof TABS)[number];

/**
 * One take: what it sounds like, what produced it, and what it produced.
 *
 * The tabs are not three views of the same thing. "Reported" is what the model
 * said it did — the record that only exists because Lyra keeps it. "Recipe" is
 * what was asked. They differ, and the difference is usually the interesting
 * part.
 */
export default function TakePage({ params }: { params: Promise<{ id: string }> }) {
  const { id } = use(params);
  const { takeById, modelOf, childrenOf, runById, queue, toggleFavourite, loading } = useStore();
  const { play, current, playing, time, seek } = usePlayer();
  const toast = useToast();
  const [tab, setTab] = useState<Tab>("reported");
  const [copied, setCopied] = useState(false);
  // The stretch a repaint will replace. Null means the verb is armed but the
  // user has not picked yet — the API refuses a repaint without a range, so
  // there is no sensible default to invent.
  const [range, setRange] = useState<[number, number] | null>(null);
  const [picking, setPicking] = useState(false);

  const take = takeById(id);

  // Root first, this take last. Walks parentId, which is set whenever a take
  // was rolled from another, and sourceId when it was made out of one.
  const line = useMemo(() => {
    const chain: Generation[] = [];
    let at = take;
    const seen = new Set<string>();
    while (at && !seen.has(at.id)) {
      seen.add(at.id);
      chain.unshift(at);
      const up = at.parentId ?? at.sourceId;
      at = up ? takeById(up) : undefined;
    }
    return chain;
  }, [take, takeById]);

  if (!take) {
    return (
      <div className="pane">
        <p className="text-[0.8125rem] text-ink3">
          {loading ? "Loading…" : "That take is not in this library."}
        </p>
      </div>
    );
  }

  const model = modelOf(take);
  const detected = detectedOf(take);
  const kids = childrenOf(take.id);
  const run = take.batchId ? runById(take.batchId) : undefined;
  const siblings = (run?.takes ?? []).filter((t) => t.id !== take.id);
  const active = current?.id === take.id;
  const requested =
    typeof take.params?.durationSec === "number" ? take.params.durationSec : take.durationSec;

  /**
   * Queue something derived from this take, and say where it went.
   *
   * The new take lands on a screen you are not looking at, so without the
   * toast a click has no visible effect — and a failed click looks exactly
   * like a successful one.
   */
  async function derive(input: Parameters<typeof queue>[0], said: string) {
    try {
      const [created] = await queue(input);
      toast.ok(said, created ? { href: `/takes/${created.id}`, label: "Open" } : undefined);
    } catch (err) {
      toast.bad(err instanceof Error ? err.message : "could not queue that");
    }
  }

  /** Same recipe, new seed. The only axis that moves is the one we say moves. */
  function rollAgain() {
    void derive(
      {
        prompt: take!.prompt, lyrics: take!.lyrics, provider: take!.provider, model: take!.model,
        durationSec: requested ?? 15, parentId: take!.id, count: 1, params: take!.params,
      },
      "Rolled again with a new seed.",
    );
  }

  /** Act on this take's audio rather than its recipe. */
  function act(task: Task) {
    if (task === "repaint" && !range) {
      // Arm the picker instead of sending a request the API will refuse.
      setPicking(true);
      toast.ok("Drag across the waveform to choose the part to redo.");
      return;
    }
    void derive(
      {
        prompt: take!.prompt, lyrics: take!.lyrics, provider: take!.provider, model: take!.model,
        durationSec: requested ?? 15, task, sourceId: take!.id, count: 1,
        // Carried through like rollAgain does: an extension generated without
        // the tempo and key its source was generated at is a continuation of
        // something else.
        params: take!.params,
        ...(task === "repaint" && range
          ? { rangeStartSec: range[0], rangeEndSec: range[1] }
          : {}),
      },
      `Queued: ${TASK_LABELS[task as Exclude<Task, "generate">].toLowerCase()}.`,
    );
    setPicking(false);
    setRange(null);
  }

  function copyRecipe() {
    void navigator.clipboard
      .writeText(
        JSON.stringify(
          {
            prompt: take!.prompt, lyrics: take!.lyrics || undefined, provider: take!.provider,
            model: take!.model, seed: take!.seed, durationSec: requested, params: take!.params,
          },
          null, 2,
        ),
      )
      .then(() => { setCopied(true); setTimeout(() => setCopied(false), 1600); })
      .catch(() => toast.bad("The browser would not give this page the clipboard."));
  }

  return (
    <div className="pane">
      <Link href={run ? `/runs/${run.id}` : "/library"} className="btn btn-ghost">
        <ArrowLeft size={14} /> {run ? "Run" : "Library"}
      </Link>

      {line.length > 1 && (
        <div className="mt-3 mb-4 flex flex-wrap items-center gap-1.5 font-mono text-[0.6875rem] text-ink4">
          {line.map((n, i) =>
            i === line.length - 1 ? (
              <span key={n.id} className="text-ink2">this take</span>
            ) : (
              <span key={n.id} className="flex items-center gap-1.5">
                <Link href={`/takes/${n.id}`} className="text-ink2 hover:text-ink">
                  seed {n.seed ?? n.id.slice(0, 6)}
                </Link>
                →
              </span>
            ),
          )}
        </div>
      )}

      <div className="flex flex-wrap items-start gap-5">
        <Sig seed={take.seed} size={132} className="rounded-4" />
        <div className="min-w-[260px] flex-1">
          <h1 className="title pick" tabIndex={-1}>{take.prompt || "untitled"}</h1>
          <p className="sub tnum font-mono">
            seed {take.seed ?? "—"} · {take.model} · {take.provider}
            {take.durationSec ? ` · ${Math.round(take.durationSec)}s` : ""}
            {take.qualityRetries > 0 && ` · ${take.qualityRetries} reroll${take.qualityRetries > 1 ? "s" : ""}`}
          </p>

          <div className="mt-3.5 flex flex-wrap gap-1.5">
            <button
              type="button" className="btn btn-primary btn-sm"
              disabled={take.status !== "succeeded"}
              onClick={() => play(take)}
            >
              {active && playing ? "Playing" : "Play"}
            </button>
            <button type="button" className="btn btn-sm" onClick={rollAgain}>
              <RotateCw size={13} /> Roll again
            </button>
            {(["extend", "repaint", "cover"] as const)
              .filter((t) => modelSupports(model, t))
              .map((t) => (
                <button
                  key={t} type="button" className="btn btn-sm" title={TASK_HINTS[t]}
                  aria-pressed={t === "repaint" ? picking : undefined}
                  onClick={() => act(t)}
                >
                  {t === "repaint" && range
                    ? `Redo ${clock(range[0])}–${clock(range[1])}`
                    : TASK_LABELS[t]}
                </button>
              ))}
            <button
              type="button" className="btn btn-sm" aria-pressed={take.favourite}
              onClick={() =>
                void toggleFavourite(take.id).catch(() =>
                  toast.bad("Could not change whether this take is kept."),
                )
              }
              title="Kept takes survive a prune"
            >
              <Star size={13} className={take.favourite ? "fill-warn text-warn" : ""} />
              {take.favourite ? "Kept" : "Keep"}
            </button>
            {take.status === "succeeded" && (
              <a className="btn btn-sm" href={audioUrl(take.id)} download={`lyra-${take.id.slice(0, 8)}`}>
                <Download size={13} /> Audio
              </a>
            )}
            <button
              type="button" className="btn btn-sm"
              onClick={() =>
                void exportTakes([take.id])
                  .then(() => toast.ok("Exported: audio plus its recipe."))
                  .catch((err) => toast.bad(err instanceof Error ? err.message : "export failed"))
              }
            >
              Export with recipe
            </button>
          </div>
        </div>
      </div>

      {take.status === "succeeded" ? (
        <div className="mt-6">
          <Waveform
            url={audioUrl(take.id)}
            tone={take.task === "generate" ? "gen" : "src"}
            active={active}
            currentTime={time}
            onSeek={(s) => { if (!active) play(take); seek(s); }}
            selection={range}
            onSelect={picking ? setRange : undefined}
          />
          {picking && (
            <p className="mt-2 flex items-center gap-2.5 font-mono text-[0.65rem] text-ink3">
              {range
                ? <>redoing {clock(range[0])}–{clock(range[1])}, keeping the rest</>
                : <>drag across the waveform to choose the part to redo</>}
              <button
                type="button"
                onClick={() => { setPicking(false); setRange(null); }}
                className="text-ink4 underline underline-offset-2 hover:text-ink2"
              >
                cancel
              </button>
            </p>
          )}
        </div>
      ) : take.status === "failed" ? (
        <div className="fail mt-6">
          <p className="text-[0.8125rem] text-ink2">{take.errorHint ?? "This take failed."}</p>
          <code className="pick">{take.error}</code>
        </div>
      ) : (
        <div className="track mt-6">
          <i style={{ transform: `scaleX(${take.progress || 0.02})` }} />
        </div>
      )}

      <div className="tabs mt-7" role="tablist">
        {TABS.map((t) => (
          <button
            key={t} type="button" role="tab" aria-selected={tab === t}
            onClick={() => setTab(t)}
          >
            {t}
          </button>
        ))}
      </div>

      <div className="mt-4">
        {tab === "reported" && (
          detected ? (
            <>
              <dl className="kv">
                {detected.bpm !== undefined && (<><dt>tempo</dt><dd className="pick">{detected.bpm} BPM</dd></>)}
                {detected.keyScale && (<><dt>key</dt><dd className="pick">{detected.keyScale}</dd></>)}
                {detected.timeSignature && (<><dt>time</dt><dd className="pick">{detected.timeSignature}</dd></>)}
                {detected.genres && (<><dt>genres</dt><dd className="pick">{detected.genres}</dd></>)}
                {detected.durationSec !== undefined && (<><dt>length</dt><dd className="pick">{detected.durationSec}s</dd></>)}
              </dl>
              <p className="mt-3 max-w-prose text-[0.78125rem] leading-relaxed text-ink3">
                The model reported these. Nothing here was requested — which is
                what makes them worth keeping: they are the only description of
                what actually came out.
              </p>
              <button
                type="button" className="btn btn-sm mt-3"
                onClick={() =>
                  void derive(
                    {
                      prompt: take.prompt, lyrics: take.lyrics, provider: take.provider,
                      model: take.model, durationSec: requested ?? 15, parentId: take.id, count: 1,
                      params: { ...take.params, ...detectedToParams(detected) },
                    },
                    "Queued with the reported tempo and key.",
                  )
                }
              >
                Ask for these next time
              </button>
            </>
          ) : (
            <p className="max-w-prose text-[0.8125rem] leading-relaxed text-ink3">
              This provider reported nothing about the run — only the file. ACE-Step
              reports tempo, key and its own rewritten prompt on every call; most
              hosted wrappers report none of it.
            </p>
          )
        )}

        {tab === "recipe" && (
          <>
            <dl className="kv">
              <dt>prompt</dt><dd className="pick">{take.prompt}</dd>
              {take.lyrics && (<><dt>words</dt><dd className="pick whitespace-pre-wrap">{take.lyrics}</dd></>)}
              <dt>provider</dt><dd>{take.provider}</dd>
              <dt>model</dt><dd>{take.model}</dd>
              <dt>seed</dt><dd className="pick">{take.seed ?? "—"}</dd>
              <dt>length</dt><dd>{requested}s requested</dd>
              <dt>task</dt><dd>{take.task}</dd>
              {take.rangeStartSec !== undefined && (
                <><dt>range</dt><dd>{take.rangeStartSec}s – {take.rangeEndSec}s</dd></>
              )}
              {Object.entries(take.params ?? {})
                .filter(([k]) => k !== "durationSec")
                .map(([k, v]) => (
                  <div key={k} className="contents">
                    <dt>{k}</dt><dd className="pick">{String(v)}</dd>
                  </div>
                ))}
            </dl>
            <button type="button" className="btn btn-sm mt-3" onClick={copyRecipe}>
              {copied ? <Check size={13} className="text-ok" /> : <Copy size={13} />}
              {copied ? "Copied" : "Copy recipe"}
            </button>
          </>
        )}

        {tab === "lineage" && (
          <div className="flex flex-col gap-0.5">
            {kids.length === 0 && siblings.length === 0 && (
              <p className="text-[0.8125rem] text-ink3">
                Nothing has been rolled from this take yet.
              </p>
            )}
            {siblings.length > 0 && (
              <>
                <p className="label mb-1.5">from the same run</p>
                {siblings.map((t, i) => <TakeRow key={t.id} take={t} index={i} />)}
              </>
            )}
            {kids.length > 0 && (
              <>
                <p className="label mt-4 mb-1.5">rolled from this</p>
                {kids.map((t, i) => <TakeRow key={t.id} take={t} index={i} />)}
              </>
            )}
          </div>
        )}
      </div>
    </div>
  );
}
