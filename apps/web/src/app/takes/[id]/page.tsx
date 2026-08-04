"use client";

import { use, useEffect, useMemo, useRef, useState } from "react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { ArrowLeft, Check, Copy, Download, Pencil, RotateCw, Square, Star, Trash2 } from "lucide-react";
import {
  audioUrl,
  detectedOf,
  detectedToParams,
  exportTakes,
  META_LABELS,
  reportedOf,
  subtitleOf,
  titleOf,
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
import { Compare } from "@/components/Compare";
import { Rename } from "@/components/Rename";
import { TakeRow } from "@/components/TakeRow";
import { Repair, type RepairRequest } from "@/components/Repair";

/** A meta value as one line. Nested objects get their own key list. */
function renderMeta(v: unknown): React.ReactNode {
  if (v === null || v === undefined) return "—";
  if (Array.isArray(v)) return v.map(String).join(", ");
  if (typeof v === "object") {
    return Object.entries(v as Record<string, unknown>)
      .map(([k, inner]) => `${k} ${String(inner)}`)
      .join(" · ");
  }
  return String(v);
}

function clock(seconds: number): string {
  const m = Math.floor(seconds / 60);
  const s = Math.floor(seconds % 60);
  return `${m}:${s.toString().padStart(2, "0")}`;
}

const TABS = ["about", "recipe", "versions"] as const;
type Tab = (typeof TABS)[number];

/**
 * The tab strip's own words. "reported" was the provider's vocabulary for
 * "what the model said it did", and "lineage" is a data-catalogue word for
 * "what came out of this".
 */
const TAB_LABELS: Record<Tab, string> = {
  about: "About",
  recipe: "Recipe",
  versions: "Versions",
};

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
  const { takeById, modelOf, childrenOf, runById, catalog, queue, toggleFavourite, remove, rename, stop, loading, fetchTake } =
    useStore();
  const { play, current, playing, time, seek, toggle } = usePlayer();
  const toast = useToast();
  const router = useRouter();
  const [tab, setTab] = useState<Tab>("about");
  const [copied, setCopied] = useState(false);
  // The stretch a repaint will replace. Null means the verb is armed but the
  // user has not picked yet — the API refuses a repaint without a range, so
  // there is no sensible default to invent.
  const [range, setRange] = useState<[number, number] | null>(null);
  // Which verb is being set up, if any. A verb used to fire on its first click
  // carrying the source's prompt verbatim; now it opens a panel that lets you
  // say what should be different, which is the entire point of the verb.
  const [arming, setArming] = useState<Exclude<Task, "generate"> | null>(null);
  // Where "hear just this" should stop. A ref rather than state: it is read by
  // an effect that already runs on every tick of the transport, and putting it
  // in state would re-render the page four times a second to no purpose.
  const stopAt = useRef<number | null>(null);

  const take = takeById(id);

  // The loaded window is the newest page, and every take has a URL this app
  // hands out. Without this, a bookmark or a link to anything older than that
  // window rendered the same "not in this library" as a deleted take.
  const [missing, setMissing] = useState(false);
  useEffect(() => {
    if (take || loading) return;
    let cancelled = false;
    void fetchTake(id).then((got) => {
      if (!cancelled && !got) setMissing(true);
    });
    return () => { cancelled = true; };
  }, [id, take, loading, fetchTake]);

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

  /*
   * Which model performs a verb on this take.
   *
   * A generated take is acted on by the model that made it. An imported one was
   * made by nobody, so it borrows the first configured model that can do the
   * job — "cover this track I brought" means "generate with the model I have,
   * using this audio as the source". Without this the verbs never render on an
   * import, which would make importing pointless.
   *
   * Above the early return, because a hook after one is a hook that is called
   * on some renders and not others — which is a crash, not a subtlety.
   */
  const generatedBy = take ? modelOf(take) : null;
  const imported = take?.provider === "import";
  const actingModel = useMemo(() => {
    if (!take) return null;
    if (generatedBy) return { provider: take.provider, model: take.model, caps: generatedBy };
    for (const entry of catalog) {
      for (const m of entry.models) {
        if ((m.tasks ?? []).length > 0) {
          return { provider: entry.provider, model: m.id, caps: m };
        }
      }
    }
    return null;
  }, [take, generatedBy, catalog]);

  // Stop where the audition was asked to stop. The transport plays takes, not
  // ranges, so the range is enforced from here — within a tick of the clock,
  // which is close enough to judge a boundary by ear and far cheaper than
  // running a second audio element to be exact.
  useEffect(() => {
    if (stopAt.current === null || !playing) return;
    if (time >= stopAt.current) {
      stopAt.current = null;
      toggle();
    }
  }, [time, playing, toggle]);

  if (!take) {
    return (
      <div className="pane">
        <p className="text-[0.8125rem] text-ink3">
          {missing ? "That take is not in this library." : "Loading…"}
        </p>
      </div>
    );
  }

  const model = actingModel?.caps ?? null;
  const detected = detectedOf(take);
  const reported = reportedOf(take);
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

  /**
   * Run a verb against this take's audio, with whatever the panel was told.
   *
   * The prompt comes from the panel rather than from the take, because a
   * derivation whose description is copied verbatim from its source is a
   * reroll wearing the name of a verb. Everything else is carried: an
   * extension generated without the tempo and key its source was generated at
   * is a continuation of something else.
   */
  function act(task: Exclude<Task, "generate">, said: RepairRequest) {
    void derive(
      {
        prompt: said.prompt,
        lyrics: take!.lyrics,
        provider: actingModel!.provider,
        model: actingModel!.model,
        // An extend says how long it wants to end up; every other verb keeps
        // the length it started with.
        durationSec: said.durationSec ?? requested ?? 15,
        task, sourceId: take!.id, count: 1,
        params: take!.params,
        ...(said.range ? { rangeStartSec: said.range[0], rangeEndSec: said.range[1] } : {}),
        ...(said.strength !== undefined ? { strength: said.strength } : {}),
        ...(said.avoid ? { avoid: said.avoid } : {}),
      },
      `Queued: ${TASK_LABELS[task].toLowerCase()}.`,
    );
    setArming(null);
    setRange(null);
  }

  /**
   * Play a stretch and stop at its end.
   *
   * Auditioning the span you are about to destroy is the one thing that makes
   * a repaint boundary decidable, and nothing else in the app can do it: the
   * transport plays a take, not a range.
   */
  function hear(from: number, to: number) {
    if (current?.id !== take!.id) play(take!);
    seek(from);
    stopAt.current = to;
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
      <Link href={run ? `/sessions/${run.id}` : "/library"} className="btn btn-ghost">
        <ArrowLeft size={14} /> {run ? "Session" : "Library"}
      </Link>

      {line.length > 1 && (
        <div className="mt-3 mb-4 flex flex-wrap items-center gap-1.5 text-[0.6875rem] text-ink3">
          {line.map((n, i) =>
            i === line.length - 1 ? (
              <span key={n.id} className="text-ink2">this take</span>
            ) : (
              <span key={n.id} className="flex min-w-0 items-center gap-1.5">
                <Link href={`/takes/${n.id}`} className="max-w-[18ch] truncate text-ink2 hover:text-ink">
                  {titleOf(n)}
                </Link>
                →
              </span>
            ),
          )}
        </div>
      )}

      <div className="flex flex-wrap items-start gap-6">
        <Sig
          seed={take.seed} from={take.id} size={132}
          className="rounded-5 shadow-[0_12px_40px_rgba(0,0,0,0.5),0_0_0_1px_rgba(255,255,255,0.06)]"
        />
        <div className="min-w-[260px] flex-1">
          {/* The prompt titles a run; up to eight takes share it exactly. A
              take gets a name of its own the moment anyone wants to tell two
              of them apart. */}
          <h1 className="title" tabIndex={-1}>
            <Rename
              value={take.name ?? ""}
              placeholder={take.prompt || "untitled"}
              onSave={(name) =>
                rename(take.id, name)
                  .then(() => toast.ok(name.trim() ? `Renamed to “${name.trim()}”.` : "Name cleared."))
                  .catch((err) => toast.bad(err instanceof Error ? err.message : "rename failed"))
              }
              className="text-[1.25rem] leading-tight font-[560] tracking-[-0.02em]"
            />
          </h1>
          {take.name && (
            <p className="pick mt-1 max-w-prose text-[0.78125rem] leading-relaxed text-ink3">
              {take.prompt}
            </p>
          )}
          {/* What it sounds like and where it came from. The seed, the engine
              and every exact number live one tab down under Recipe — still
              precise, no longer the first thing anyone reads. */}
          <p className="sub">
            {subtitleOf(take, take.sourceId ? takeById(take.sourceId)?.name ?? undefined : undefined)}
          </p>
          {imported && actingModel && (
            <p className="mt-1 text-[0.6875rem] text-ink3">
              What you do below will be performed by {actingModel.model}.
            </p>
          )}

          {/*
            * Three groups, because nine buttons in one flat row have no
            * hierarchy — Delete sat beside Play at identical weight, which is
            * exactly backwards for the one action that cannot be undone.
            *
            * Listen · make something from this · keep it. Delete is pushed to
            * the far end, styled as a quiet icon until you are over it.
            */}
          <div className="mt-3.5 flex flex-wrap items-center gap-x-4 gap-y-2">
            <div className="flex flex-wrap items-center gap-1.5">
            <button
              type="button" className="btn btn-primary btn-sm"
              disabled={take.status !== "succeeded"}
              onClick={() => play(take)}
            >
              {active && playing ? "Playing" : "Play"}
            </button>
            {(take.status === "queued" || take.status === "running") && (
              <button
                type="button" className="btn btn-sm text-warn"
                onClick={() =>
                  void stop({ ids: [take.id] })
                    .then((n) =>
                      toast.ok(n === 0 ? "It had already landed." : "Stopped."),
                    )
                    .catch((err) => toast.bad(err instanceof Error ? err.message : "could not stop it"))
                }
              >
                <Square size={12} fill="currentColor" /> Stop
              </button>
            )}
            </div>

            <div className="flex flex-wrap items-center gap-1.5">
            {/* Rolling again means "same recipe, new seed". An import has no
                recipe and no seed, so there is nothing to roll. */}
            {!imported && (
              <button type="button" className="btn btn-sm" onClick={rollAgain}>
                <RotateCw size={13} /> Roll again
              </button>
            )}
            {/* Roll again keeps everything and moves the seed. This keeps
                everything and lets you move one field, which is the loop this
                product is for and the one it did not have — README has
                described it as shipped since v0.2. */}
            {!imported && (
              <Link href={`/?from=${take.id}`} className="btn btn-sm">
                <Pencil size={13} /> Start from this
              </Link>
            )}
            {(["extend", "repaint", "cover"] as const)
              .filter((t) => modelSupports(model, t))
              .map((t) => (
                <button
                  key={t} type="button" className="btn btn-sm" title={TASK_HINTS[t]}
                  aria-pressed={arming === t}
                  aria-expanded={arming === t}
                  onClick={() => setArming(arming === t ? null : t)}
                >
                  {TASK_LABELS[t]}
                </button>
              ))}
            </div>

            <div className="flex flex-wrap items-center gap-1.5">
            <button
              type="button" className="btn btn-sm" aria-pressed={take.favourite}
              onClick={() =>
                void toggleFavourite(take.id).catch(() =>
                  toast.bad("Could not change whether this take is kept."),
                )
              }
              title="Kept tracks stay when you clean up"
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

            {/* The only delete this product offered was "everything unstarred",
                which is the right *bulk* delete and not an argument against
                removing one thing. Kept at the far end and quiet, because it is
                the one action here that cannot be undone. */}
            <button
              type="button" title="Delete this track and its audio"
              className="icon-btn ml-auto text-ink3 hover:bg-transparent hover:text-bad"
              onClick={() => {
                const kids = childrenOf(take.id).length;
                const ok = window.confirm(
                  `Delete this take and its audio? This cannot be undone.` +
                    (kids > 0
                      ? `\n\n${kids} take${kids > 1 ? "s were" : " was"} made from it; ` +
                        `${kids > 1 ? "they" : "it"} will stay, but will no longer be able to name where ` +
                        `${kids > 1 ? "they" : "it"} came from.`
                      : ""),
                );
                if (!ok) return;
                void remove(take.id)
                  .then(() => {
                    toast.ok("Deleted.");
                    router.push(run ? `/sessions/${run.id}` : "/library");
                  })
                  .catch((err) => toast.bad(err instanceof Error ? err.message : "delete failed"));
              }}
            >
              <Trash2 size={14} />
              <span className="sr-only">Delete</span>
            </button>
          </div>
        </div>
      </div>

      {run && run.takes.length > 1 && <Compare takes={run.takes} />}

      {take.status === "succeeded" ? (
        <div className="panel mt-6 px-4 py-3">
          <Waveform
            url={audioUrl(take.id)}
            seed={take.seed}
            tone={take.task === "generate" ? "gen" : "src"}
            active={active}
            currentTime={time}
            onSeek={(s) => { if (!active) play(take); seek(s); }}
            selection={range}
            onSelect={arming === "repaint" ? setRange : undefined}
          />
          {arming && actingModel && (
            <Repair
              take={take}
              task={arming}
              model={model}
              runsOn={`${actingModel.model} · ${actingModel.provider}`}
              range={range}
              onRange={setRange}
              onPlayRange={hear}
              onCancel={() => { setArming(null); setRange(null); }}
              onSubmit={(said) => act(arming, said)}
            />
          )}
        </div>
      ) : take.status === "failed" ? (
        <div className="fail mt-6">
          <p className="text-[0.8125rem] text-ink2">{take.errorHint ?? "This take failed."}</p>
          <code className="pick">{take.error}</code>
        </div>
      ) : take.status === "canceled" ? (
        <p className="mt-6 text-[0.8125rem] text-ink3">
          Stopped before it ran. The recipe is still here — roll it again when you want it.
        </p>
      ) : (
        <div
          className="track mt-6"
          role="progressbar"
          aria-label={take.message || take.status}
          aria-valuenow={Math.round((take.progress || 0) * 100)}
          aria-valuemin={0}
          aria-valuemax={100}
        >
          <i style={{ transform: `scaleX(${take.progress || 0.02})` }} />
        </div>
      )}

      {/* role="tab" is a promise of arrow-key navigation and a panel to
          control. Declaring it without either announced a widget whose
          behaviour did not exist: NVDA said "reported, tab, 1 of 3" and the
          right arrow did nothing. */}
      <div
        className="tabs mt-7" role="tablist" aria-label="What is known about this take"
        onKeyDown={(e) => {
          const step = e.key === "ArrowRight" ? 1 : e.key === "ArrowLeft" ? -1 : 0;
          if (step === 0) return;
          e.preventDefault();
          const next = TABS[(TABS.indexOf(tab) + step + TABS.length) % TABS.length];
          setTab(next);
          document.getElementById(`tab-${next}`)?.focus();
        }}
      >
        {TABS.map((t) => (
          <button
            key={t} id={`tab-${t}`} type="button" role="tab"
            aria-selected={tab === t} aria-controls="take-panel"
            // Roving: only the selected tab is in the tab order, so Tab leaves
            // the tablist rather than walking through it.
            tabIndex={tab === t ? 0 : -1}
            onClick={() => setTab(t)}
          >
            {TAB_LABELS[t]}
          </button>
        ))}
      </div>

      <div className="mt-4" id="take-panel" role="tabpanel" aria-labelledby={`tab-${tab}`} tabIndex={-1}>
        {tab === "about" && (
          detected || reported.length > 0 ? (
            <>
              {detected && (
                <>
                  <dl className="kv">
                    {detected.bpm !== undefined && (<><dt>tempo</dt><dd className="pick">{detected.bpm} BPM</dd></>)}
                    {detected.keyScale && (<><dt>key</dt><dd className="pick">{detected.keyScale}</dd></>)}
                    {detected.timeSignature && (<><dt>time</dt><dd className="pick">{detected.timeSignature}</dd></>)}
                    {detected.genres && (<><dt>genres</dt><dd className="pick">{detected.genres}</dd></>)}
                    {detected.durationSec !== undefined && (<><dt>length</dt><dd className="pick">{detected.durationSec}s</dd></>)}
                  </dl>
                  <p className="mt-3 max-w-prose text-[0.78125rem] leading-relaxed text-ink3">
                    The model detected these. Nothing here was requested — which is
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
              )}

              {/* Everything else the provider sent back. This used to be
                  dropped entirely — a Replicate take carries a prediction id, a
                  model version and a compute time, and the page said "this
                  provider reported nothing about the run". */}
              {reported.length > 0 && (
                <dl className={`kv ${detected ? "mt-6" : ""}`}>
                  {reported.map(([k, v]) => (
                    <div key={k} className="contents">
                      <dt>{META_LABELS[k] ?? k}</dt>
                      <dd className="pick">{renderMeta(v)}</dd>
                    </div>
                  ))}
                </dl>
              )}

              <details className="mt-5">
                <summary className="label cursor-pointer list-none hover:text-ink2">
                  everything, verbatim
                </summary>
                <pre className="pick mt-2 overflow-x-auto rounded-3 bg-s1 p-3 font-mono text-[0.6875rem] leading-relaxed text-ink2">
                  {JSON.stringify(take.meta, null, 2)}
                </pre>
              </details>
            </>
          ) : (
            <p className="max-w-prose text-[0.8125rem] leading-relaxed text-ink3">
              This provider reported nothing about the run — only the file. ACE-Step
              reports the seed it used, the prompt its planner rewrote, and the tempo
              and key it detected, on every call; most hosted wrappers report none of it.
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

        {tab === "versions" && (
          <div className="flex flex-col gap-0.5">
            {kids.length === 0 && siblings.length === 0 && (
              <p className="text-[0.8125rem] text-ink3">
                Nothing has been rolled from this take yet.
              </p>
            )}
            {siblings.length > 0 && (
              <>
                <p className="label mb-1.5">From the same session</p>
                {siblings.map((t, i) => <TakeRow key={t.id} take={t} index={i} />)}
              </>
            )}
            {kids.length > 0 && (
              <>
                <p className="label mt-4 mb-1.5">Made from this</p>
                {kids.map((t, i) => <TakeRow key={t.id} take={t} index={i} />)}
              </>
            )}
          </div>
        )}
      </div>
    </div>
  );
}
