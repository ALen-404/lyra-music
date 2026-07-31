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
    <main className="mx-auto w-full max-w-3xl px-5 py-12 sm:py-16">
      <header className="mb-10">
        <h1 className="text-3xl font-semibold tracking-tight text-white">Lyra</h1>
        <p className="mt-1.5 text-sm text-ink-400">
          Self-hosted AI music generation. Your keys, your storage, your takes.
        </p>
      </header>

      {loadError && (
        <Banner tone="error">
          Could not reach the API at{" "}
          <code className="font-mono">{process.env.NEXT_PUBLIC_API_URL}</code>:{" "}
          {loadError}
        </Banner>
      )}

      {onlyMock && (
        <Banner tone="warn">
          <p className="font-medium">You are on the offline model.</p>
          <p className="mt-1 opacity-90">
            It synthesises a chord locally so you can see the whole pipeline
            work — queue, progress, waveform, download — but it is not music.
            For that, put a{" "}
            <a
              href="https://replicate.com/account/api-tokens"
              className="underline underline-offset-2"
              target="_blank"
              rel="noreferrer"
            >
              Replicate token
            </a>{" "}
            in <code className="font-mono">REPLICATE_API_TOKEN</code> and restart
            the API. Generation is billed to your own account; Lyra never proxies
            it.
          </p>
        </Banner>
      )}

      <form
        onSubmit={submit}
        className="space-y-4 rounded-2xl border border-ink-800 bg-ink-900/60 p-5 backdrop-blur"
      >
        {presets.length > 0 && (
          <Field label="Start from" hint="Swaps the prompt below. Edit it freely.">
            <div className="flex flex-wrap gap-2">
              {presets.map((p) => (
                <button
                  key={p.id}
                  type="button"
                  onClick={() => applyPreset(p)}
                  title={p.description}
                  aria-pressed={prompt === p.prompt}
                  className={`rounded-lg border px-3 py-1.5 text-xs transition ${
                    prompt === p.prompt
                      ? "border-lyra-500 bg-lyra-500/15 text-lyra-300"
                      : "border-ink-700 bg-ink-950/70 text-ink-400 hover:border-ink-400"
                  }`}
                >
                  {p.label}
                </button>
              ))}
            </div>
          </Field>
        )}

        <Field label="Prompt" hint="Describe the style, instruments, and mood.">
          <textarea
            value={prompt}
            onChange={(e) => setPrompt(e.target.value)}
            rows={3}
            placeholder="dreamy lo-fi hip hop, warm rhodes, vinyl crackle, 80 bpm"
            className="w-full resize-y rounded-lg border border-ink-700 bg-ink-950/70 px-3 py-2 text-sm text-ink-200 outline-none placeholder:text-ink-700 focus:border-lyra-500"
          />
        </Field>

        {model?.supportsLyrics && (
          <Field label="Lyrics" hint="Optional. Leave empty for an instrumental.">
            <textarea
              value={lyrics}
              onChange={(e) => setLyrics(e.target.value)}
              rows={4}
              placeholder={"[verse]\n..."}
              className="w-full resize-y rounded-lg border border-ink-700 bg-ink-950/70 px-3 py-2 font-mono text-xs text-ink-200 outline-none placeholder:text-ink-700 focus:border-lyra-500"
            />
          </Field>
        )}

        <div className="grid gap-4 sm:grid-cols-2">
          <Field label="Model" hint={model?.description}>
            <select
              value={selected}
              onChange={(e) => setSelected(e.target.value)}
              disabled={!catalog?.length}
              className="w-full rounded-lg border border-ink-700 bg-ink-950/70 px-3 py-2 text-sm text-ink-200 outline-none focus:border-lyra-500 disabled:opacity-50"
            >
              {catalog?.map((entry) =>
                entry.models.map((m) => (
                  <option
                    key={`${entry.provider}:${m.id}`}
                    value={`${entry.provider}:${m.id}`}
                  >
                    {m.label} ({entry.provider})
                  </option>
                )),
              )}
            </select>
          </Field>

          <Field
            label={`Length — ${duration}s`}
            hint={`Up to ${model?.maxSec ?? 30}s for this model.`}
          >
            <input
              type="range"
              min={5}
              max={model?.maxSec ?? 30}
              step={5}
              value={duration}
              onChange={(e) => setDuration(Number(e.target.value))}
              className="mt-3 w-full accent-lyra-500"
            />
          </Field>
        </div>

        <Field
          label="Takes"
          hint="Several versions of the same recipe, differing only by seed. Pick the one you like."
        >
          <div className="flex gap-2">
            {TAKE_COUNTS.map((n) => (
              <button
                key={n}
                type="button"
                onClick={() => setCount(n)}
                aria-pressed={count === n}
                className={`rounded-lg border px-3 py-1.5 font-mono text-xs transition ${
                  count === n
                    ? "border-lyra-500 bg-lyra-500/15 text-lyra-300"
                    : "border-ink-700 bg-ink-950/70 text-ink-400 hover:border-ink-400"
                }`}
              >
                {n}
              </button>
            ))}
          </div>
        </Field>

        {pinned && (
          <div className="flex flex-wrap items-center gap-2 rounded-lg border border-lyra-500/40 bg-lyra-500/10 px-3 py-2 text-xs">
            <span className="text-lyra-300">Asking for:</span>
            {Object.entries(pinned).map(([k, v]) => (
              <span key={k} className="font-mono text-lyra-300/90">
                {String(v)}
              </span>
            ))}
            <button
              type="button"
              onClick={() => setPinned(null)}
              className="ml-auto text-ink-400 underline underline-offset-2 hover:text-ink-200"
            >
              Clear
            </button>
          </div>
        )}

        {lyricsWarning && (
          <p className="rounded-lg border border-amber-900/60 bg-amber-950/30 px-3 py-2 text-xs text-amber-300">
            {lyricsWarning}
          </p>
        )}

        {submitError && <Banner tone="error">{submitError}</Banner>}

        <p className="text-xs text-ink-700">{estimateLine}</p>

        <button
          type="submit"
          disabled={submitting || !model || !prompt.trim()}
          className="w-full rounded-lg bg-lyra-500 px-4 py-2.5 text-sm font-medium text-ink-950 transition hover:bg-lyra-400 disabled:cursor-not-allowed disabled:opacity-40"
        >
          {submitting
            ? "Queueing…"
            : `Generate ${count > 1 ? `${count} takes` : ""}`}
        </button>
      </form>

      {usage && usage.takes > 0 && (
        <p className="mt-4 text-xs text-ink-700">
          This month: {usage.takes} take{usage.takes === 1 ? "" : "s"}
          {usage.failedTakes > 0 && `, ${usage.failedTakes} failed`}
          {usage.estimatedUsd > 0 &&
            ` · about $${usage.estimatedUsd.toFixed(2)} estimated`}
          {usage.unpricedTakes > 0 &&
            ` (${usage.unpricedTakes} with no known price)`}
        </p>
      )}

      <section className="mt-10">
        <div className="mb-4 flex flex-wrap items-baseline justify-between gap-3">
          <h2 className="text-sm font-medium tracking-wide text-ink-400 uppercase">
            History
          </h2>
          {library && library.takes > 0 && (
            <div className="flex flex-wrap items-center gap-3 text-xs text-ink-700">
              <span>
                {library.takes} take{library.takes === 1 ? "" : "s"}
                {library.favourites > 0 && ` · ${library.favourites} kept`} ·{" "}
                {formatBytes(library.storageBytes)}
              </span>
              <button
                type="button"
                onClick={() => void exportAll()}
                className="underline underline-offset-2 transition hover:text-lyra-300"
              >
                Export all
              </button>
              {library.prunable > 0 && (
                <button
                  type="button"
                  onClick={() => void prune()}
                  className="underline underline-offset-2 transition hover:text-red-300"
                >
                  Delete {library.prunable} unkept
                </button>
              )}
            </div>
          )}
        </div>
        {batches.length === 0 ? (
          <p className="rounded-xl border border-dashed border-ink-800 px-4 py-8 text-center text-sm text-ink-700">
            Nothing generated yet.
          </p>
        ) : (
          <div className="space-y-3">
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
  );
}

function Field({
  label,
  hint,
  children,
}: {
  label: string;
  hint?: string;
  children: React.ReactNode;
}) {
  return (
    <label className="block">
      <span className="mb-1.5 block text-xs font-medium text-ink-200">
        {label}
      </span>
      {children}
      {hint && <span className="mt-1.5 block text-xs text-ink-700">{hint}</span>}
    </label>
  );
}

function Banner({
  tone,
  children,
}: {
  tone: "error" | "warn";
  children: React.ReactNode;
}) {
  const styles =
    tone === "error"
      ? "border-red-900/60 bg-red-950/40 text-red-300"
      : "border-amber-900/60 bg-amber-950/30 text-amber-300";
  return (
    <div className={`mb-5 rounded-xl border px-4 py-3 text-sm ${styles}`}>
      {children}
    </div>
  );
}
