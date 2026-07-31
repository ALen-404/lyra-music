"use client";

import { useEffect, useMemo, useState } from "react";
import {
  createGeneration,
  estimateLyricsSeconds,
  getCatalog,
  getPresets,
  getLibrary,
  getUsage,
  groupIntoBatches,
  exportTakes,
  formatBytes,
  pruneUnfavourited,
  listGenerations,
  UnauthorizedError,
  detectedToParams,
  type CatalogEntry,
  type Detected,
  type Generation,
  type Preset,
  type Library,
  type Model,
  type Recipe,
  type Task,
  type Usage,
} from "@/lib/api";
import { BatchGroup } from "@/components/BatchGroup";
import { PasswordGate } from "@/components/PasswordGate";

const TAKE_COUNTS = [1, 2, 4];

export default function Home() {
  const [catalog, setCatalog] = useState<CatalogEntry[] | null>(null);
  const [history, setHistory] = useState<Generation[]>([]);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [locked, setLocked] = useState(false);

  const [prompt, setPrompt] = useState("");
  const [lyrics, setLyrics] = useState("");
  const [selected, setSelected] = useState("");
  const [duration, setDuration] = useState(15);
  const [count, setCount] = useState(2);
  const [presets, setPresets] = useState<Preset[]>([]);
  // Musical values pinned from a take the user liked. Sent as provider params
  // on the next run — the only route by which tempo and key enter the form.
  const [pinned, setPinned] = useState<Record<string, unknown> | null>(null);
  const [usage, setUsage] = useState<Usage | null>(null);
  const [library, setLibrary] = useState<Library | null>(null);
  const [submitting, setSubmitting] = useState(false);
  const [submitError, setSubmitError] = useState<string | null>(null);

  const [reloadKey, setReloadKey] = useState(0);

  useEffect(() => {
    void (async () => {
      try {
        const [entries, past, starters, spend, lib] = await Promise.all([
          getCatalog(),
          listGenerations(60),
          getPresets(),
          getUsage(),
          getLibrary(),
        ]);
        setCatalog(entries);
        setHistory(past);
        setPresets(starters);
        setUsage(spend);
        setLibrary(lib);
        setLocked(false);

        // The default preset loads silently, so the first screen is already
        // filled in and immediately generatable. Nobody should have to learn
        // the word "preset" to hear a note.
        const initial = starters.find((p) => p.default) ?? starters[0];
        if (initial) applyPreset(initial);
        const first = entries[0];
        if (first?.models[0]) {
          setSelected(`${first.provider}:${first.models[0].id}`);
        }
      } catch (err) {
        if (err instanceof UnauthorizedError) {
          setLocked(true);
          return;
        }
        setLoadError(
          err instanceof Error ? err.message : "could not reach the Lyra API",
        );
      }
    })();
  }, [reloadKey]);

  // "provider:model" is flattened into one <select> so the two cannot drift
  // apart in local state.
  const model = useMemo(() => {
    if (!catalog) return null;
    const [providerName, modelId] = selected.split(":");
    const entry = catalog.find((c) => c.provider === providerName);
    const found = entry?.models.find((m) => m.id === modelId);
    return found ? { provider: providerName, ...found } : null;
  }, [catalog, selected]);

  useEffect(() => {
    if (model?.maxSec && duration > model.maxSec) setDuration(model.maxSec);
  }, [model, duration]);

  const batches = useMemo(() => groupIntoBatches(history), [history]);

  // Said before the click, not discovered after. A price we do not know is
  // reported as unknown rather than guessed at or shown as free.
  const estimateLine = useMemo(() => {
    const takes = `${count} take${count > 1 ? "s" : ""}`;
    if (!model) return takes;

    const unit = model.costPerRunUsd;
    if (unit === undefined) {
      return `${takes} · cost unknown for this model`;
    }
    if (unit === 0) {
      return `${takes} · runs locally, costs nothing`;
    }
    return `${takes} · about $${(unit * count).toFixed(3)} on ${model.provider}, billed to your own key`;
  }, [count, model]);

  // Lyrics that outrun the take get truncated by the model, which is much
  // easier to explain here than after the fact.
  const lyricsWarning = useMemo(() => {
    if (!model?.supportsLyrics || !lyrics.trim()) return null;
    const needed = estimateLyricsSeconds(lyrics);
    if (needed <= duration * 1.15) return null;
    return `These lyrics run roughly ${Math.round(needed)}s. At ${duration}s the model will drop lines — trim them, or raise the length.`;
  }, [lyrics, duration, model]);

  async function queue(input: Parameters<typeof createGeneration>[0]) {
    setSubmitting(true);
    setSubmitError(null);
    try {
      const takes = await createGeneration(input);
      setHistory((prev) => [...takes, ...prev]);
      // Spend changes the moment something is queued, not when it finishes.
      void getUsage().then(setUsage).catch(() => {});
      void getLibrary().then(setLibrary).catch(() => {});
    } catch (err) {
      if (err instanceof UnauthorizedError) {
        setLocked(true);
        return;
      }
      setSubmitError(err instanceof Error ? err.message : "generation failed");
    } finally {
      setSubmitting(false);
    }
  }

  async function submit(e: React.FormEvent) {
    e.preventDefault();
    if (!model || !prompt.trim()) return;
    await queue({
      prompt: prompt.trim(),
      lyrics: model.supportsLyrics ? lyrics : "",
      provider: model.provider,
      model: model.id,
      durationSec: duration,
      count,
      params: pinned ?? undefined,
    });
  }

  /** Same recipe, new seed. The only axis that moves is the one we say moves. */
  function rollAgain(from: Generation) {
    const requested =
      typeof from.params?.durationSec === "number"
        ? from.params.durationSec
        : (from.durationSec ?? 15);

    void queue({
      prompt: from.prompt,
      lyrics: from.lyrics,
      provider: from.provider,
      model: from.model,
      durationSec: requested,
      parentId: from.id,
      count: 1,
    });
  }

  /** Everything on screen, audio plus recipe sidecars. No tier, no cap. */
  async function exportAll() {
    const ids = history.map((g) => g.id);
    if (ids.length === 0) return;
    try {
      await exportTakes(ids);
    } catch (err) {
      setSubmitError(err instanceof Error ? err.message : "export failed");
    }
  }

  /**
   * Deletes every unstarred take. Confirmed because it is irreversible, and
   * stated in counts rather than percentages so the number is concrete.
   */
  async function prune() {
    if (!library) return;
    const ok = window.confirm(
      `Delete ${library.prunable} unkept take${library.prunable === 1 ? "" : "s"} and their audio? ` +
        `The ${library.favourites} you starred stay. This cannot be undone.`,
    );
    if (!ok) return;

    try {
      await pruneUnfavourited();
      const [past, lib] = await Promise.all([listGenerations(60), getLibrary()]);
      setHistory(past);
      setLibrary(lib);
    } catch (err) {
      setSubmitError(err instanceof Error ? err.message : "delete failed");
    }
  }

  /**
   * The model a take came from, so its card can decide which verbs to show. A
   * take generated by a model that is no longer configured yields null, which
   * correctly hides every verb rather than offering one that cannot run.
   */
  function modelOf(g: Generation): Model | null {
    const entry = catalog?.find((c) => c.provider === g.provider);
    return entry?.models.find((m) => m.id === g.model) ?? null;
  }

  /** Act on an existing take: extend it, redo part of it, or restyle it. */
  function act(source: Generation, task: Task, range?: [number, number]) {
    const requested =
      typeof source.params?.durationSec === "number"
        ? source.params.durationSec
        : (source.durationSec ?? 15);

    void queue({
      // Cover is the one verb where a new description is the point, so it
      // takes whatever is in the form; the others keep the source's own.
      prompt: task === "cover" && prompt.trim() ? prompt.trim() : source.prompt,
      lyrics: source.lyrics,
      provider: source.provider,
      model: source.model,
      durationSec: requested,
      task,
      sourceId: source.id,
      rangeStartSec: range?.[0],
      rangeEndSec: range?.[1],
      count: 1,
    });
  }

  function pinDetected(d: Detected) {
    setPinned(detectedToParams(d));
    window.scrollTo({ top: 0, behavior: "smooth" });
  }

  function applyPreset(p: Preset) {
    setPrompt(p.prompt);
    setLyrics(p.lyrics ?? "");
    setDuration(p.durationSec);
  }

  /** Load a take's recipe back into the form so one field can be changed. */
  function startFrom(recipe: Recipe) {
    setPrompt(recipe.prompt);
    setLyrics(recipe.lyrics);
    setSelected(`${recipe.provider}:${recipe.model}`);
    setDuration(recipe.durationSec);
    window.scrollTo({ top: 0, behavior: "smooth" });
  }

  // The mock is always registered, so "no real provider" is the useful signal.
  const onlyMock =
    catalog !== null && catalog.every((entry) => entry.provider === "mock");

  if (locked) {
    return <PasswordGate onUnlocked={() => setReloadKey((k) => k + 1)} />;
  }

  return (
    <div className="min-h-dvh">
      <header className="border-b border-ink-800">
        <div className="mx-auto flex max-w-3xl flex-wrap items-end justify-between gap-x-8 gap-y-2 px-6 py-5">
          <div>
            <h1 className="text-[1.375rem] leading-none font-semibold tracking-[-0.02em] text-ink-100">
              Lyra
            </h1>
            <p className="mt-1.5 text-[0.8125rem] text-ink-500">
              Your keys, your storage, your takes.
            </p>
          </div>

          <dl className="flex items-end gap-6 font-mono text-[0.6875rem] text-ink-500">
            <Stat label="model" value={onlyMock ? "offline" : (model?.provider ?? "—")} />
            {usage && usage.takes > 0 && (
              <Stat
                label="this month"
                value={
                  usage.estimatedUsd > 0
                    ? `$${usage.estimatedUsd.toFixed(2)}`
                    : `${usage.takes} take${usage.takes === 1 ? "" : "s"}`
                }
              />
            )}
            {library && library.storageBytes >= 0 && (
              <Stat label="stored" value={formatBytes(library.storageBytes)} />
            )}
          </dl>
        </div>
      </header>

      <main className="mx-auto max-w-3xl px-6 pb-24">
        {loadError && (
          <Notice tone="bad">
            Could not reach the API at{" "}
            <code className="font-mono">{process.env.NEXT_PUBLIC_API_URL}</code>
            . {loadError}
          </Notice>
        )}

        <form onSubmit={submit} className="pt-7">
          {presets.length > 0 && (
            <div className="mb-5 flex flex-wrap items-center gap-x-2 gap-y-2">
              <span className="label mr-1">start from</span>
              {presets.map((p) => {
                const on = prompt === p.prompt;
                return (
                  <button
                    key={p.id}
                    type="button"
                    onClick={() => applyPreset(p)}
                    title={p.description}
                    aria-pressed={on}
                    className={`rounded-full border px-2.5 py-0.5 text-[0.8125rem] transition ${
                      on
                        ? "border-gen-500 bg-gen-700/30 text-gen-400"
                        : "border-ink-800 text-ink-400 hover:border-ink-600 hover:text-ink-300"
                    }`}
                  >
                    {p.label}
                  </button>
                );
              })}
            </div>
          )}

          {/* The prompt is the one thing on this screen that matters most, so
              it is the only thing set at reading size. */}
          <textarea
            value={prompt}
            onChange={(e) => setPrompt(e.target.value)}
            rows={2}
            aria-label="Prompt"
            placeholder="Describe the style, instruments, and mood…"
            className="field-sizing-content w-full resize-none border-0 border-b border-ink-800 bg-transparent pb-3 text-lg leading-snug text-ink-100 outline-none placeholder:text-ink-600 focus:border-gen-500 focus:outline-none"
          />

          {model?.supportsLyrics && (
            <details className="group mt-4">
              <summary className="label cursor-pointer list-none transition hover:text-ink-300">
                lyrics {lyrics.trim() ? "· added" : "· optional"}
              </summary>
              <textarea
                value={lyrics}
                onChange={(e) => setLyrics(e.target.value)}
                rows={6}
                aria-label="Lyrics"
                placeholder={"[verse]\n…"}
                className="mt-3 w-full resize-y rounded border border-ink-800 bg-ink-900 px-3 py-2.5 font-mono text-[0.8125rem] leading-relaxed text-ink-300 outline-none placeholder:text-ink-600 focus:border-gen-500"
              />
            </details>
          )}

          {/* Instrument panel: everything secondary, on one line, values in
              mono because they are settings rather than prose. */}
          <div className="mt-7 flex flex-wrap items-end gap-x-8 gap-y-5">
            <label className="min-w-56 flex-1">
              <span className="label mb-2 block">model</span>
              <select
                value={selected}
                onChange={(e) => setSelected(e.target.value)}
                disabled={!catalog?.length}
                className="w-full rounded border border-ink-800 bg-ink-900 px-2.5 py-1.5 text-[0.8125rem] text-ink-100 outline-none focus:border-gen-500 disabled:opacity-50"
              >
                {catalog?.map((entry) =>
                  entry.models.map((m) => (
                    <option key={`${entry.provider}:${m.id}`} value={`${entry.provider}:${m.id}`}>
                      {m.label}
                    </option>
                  )),
                )}
              </select>
            </label>

            <label className="min-w-44 flex-1">
              <span className="label mb-2 flex items-baseline justify-between">
                length
                <span className="font-mono text-ink-300 normal-case">{duration}s</span>
              </span>
              <input
                type="range"
                min={5}
                max={model?.maxSec ?? 30}
                step={5}
                value={duration}
                onChange={(e) => setDuration(Number(e.target.value))}
                className="w-full accent-gen-500"
              />
            </label>

            <div>
              <span className="label mb-2 block">takes</span>
              <div className="flex overflow-hidden rounded border border-ink-800">
                {TAKE_COUNTS.map((n) => (
                  <button
                    key={n}
                    type="button"
                    onClick={() => setCount(n)}
                    aria-pressed={count === n}
                    className={`w-10 py-1.5 font-mono text-[0.8125rem] transition not-last:border-r not-last:border-ink-800 ${
                      count === n
                        ? "bg-gen-700/40 text-gen-400"
                        : "text-ink-500 hover:bg-ink-900 hover:text-ink-300"
                    }`}
                  >
                    {n}
                  </button>
                ))}
              </div>
            </div>
          </div>

          {onlyMock && (
            <p className="mt-4 text-[0.8125rem] leading-relaxed text-ink-500">
              You are on the offline model — it proves the pipeline works but it
              is not music. Add a{" "}
              <a
                href="https://replicate.com/account/api-tokens"
                target="_blank"
                rel="noreferrer"
                className="text-ink-300 underline decoration-ink-600 underline-offset-2 hover:text-gen-400"
              >
                Replicate token
              </a>{" "}
              or point <code className="font-mono">LYRA_ACESTEP_URL</code> at a
              local server.
            </p>
          )}

          {pinned && (
            <div className="mt-4 flex flex-wrap items-center gap-2 text-[0.8125rem]">
              <span className="label">asking for</span>
              {Object.entries(pinned).map(([k, v]) => (
                <span key={k} className="rounded border border-gen-700 px-2 py-0.5 font-mono text-gen-400">
                  {String(v)}
                </span>
              ))}
              <button
                type="button"
                onClick={() => setPinned(null)}
                className="text-ink-500 underline underline-offset-2 hover:text-ink-300"
              >
                clear
              </button>
            </div>
          )}

          {lyricsWarning && <Notice tone="warn">{lyricsWarning}</Notice>}
          {submitError && <Notice tone="bad">{submitError}</Notice>}

          <div className="mt-5 flex flex-wrap items-center justify-between gap-4">
            <p className="font-mono text-[0.75rem] text-ink-500">{estimateLine}</p>
            <button
              type="submit"
              disabled={submitting || !model || !prompt.trim()}
              className="rounded bg-gen-500 px-6 py-2.5 text-[0.875rem] font-medium text-ink-950 transition hover:bg-gen-400 disabled:cursor-not-allowed disabled:bg-ink-800 disabled:text-ink-600"
            >
              {submitting ? "Queueing…" : count > 1 ? `Generate ${count} takes` : "Generate"}
            </button>
          </div>
        </form>

        <section className="mt-12">
          <div className="mb-5 flex flex-wrap items-baseline justify-between gap-x-6 gap-y-2 border-b border-ink-800 pb-3">
            <h2 className="label">session log</h2>
            {library && library.takes > 0 && (
              <div className="flex flex-wrap items-center gap-4 font-mono text-[0.6875rem] text-ink-500">
                <span>
                  {library.takes} take{library.takes === 1 ? "" : "s"}
                  {library.favourites > 0 && ` · ${library.favourites} kept`}
                </span>
                <button
                  type="button"
                  onClick={() => void exportAll()}
                  className="underline underline-offset-2 transition hover:text-gen-400"
                >
                  export all
                </button>
                {library.prunable > 0 && (
                  <button
                    type="button"
                    onClick={() => void prune()}
                    className="underline underline-offset-2 transition hover:text-bad"
                  >
                    delete {library.prunable} unkept
                  </button>
                )}
              </div>
            )}
          </div>

          {batches.length === 0 ? (
            <p className="py-14 text-center text-[0.875rem] text-ink-600">
              Nothing yet. Press Generate.
            </p>
          ) : (
            <div className="space-y-9">
              {batches.map((batch) => (
                <BatchGroup
                  key={batch.key}
                  batch={batch}
                  onRollAgain={rollAgain}
                  onStartFrom={startFrom}
                  onPinDetected={pinDetected}
                  modelOf={modelOf}
                  onAct={act}
                />
              ))}
            </div>
          )}
        </section>
      </main>
    </div>
  );
}

function Stat({ label, value }: { label: string; value: string }) {
  return (
    <div className="text-right">
      <dt className="label">{label}</dt>
      <dd className="mt-1 text-ink-300">{value}</dd>
    </div>
  );
}

function Notice({ tone, children }: { tone: "warn" | "bad"; children: React.ReactNode }) {
  const accent = tone === "bad" ? "border-l-bad text-bad" : "border-l-warn text-warn";
  return (
    <div className={`mt-4 border-l-2 py-1 pl-3 text-[0.8125rem] leading-relaxed ${accent}`}>
      {children}
    </div>
  );
}
