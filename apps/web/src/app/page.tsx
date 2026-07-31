"use client";

import { useEffect, useMemo, useState } from "react";
import {
  createGeneration,
  getCatalog,
  groupIntoBatches,
  listGenerations,
  UnauthorizedError,
  type CatalogEntry,
  type Generation,
  type Recipe,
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
  const [submitting, setSubmitting] = useState(false);
  const [submitError, setSubmitError] = useState<string | null>(null);

  const [reloadKey, setReloadKey] = useState(0);

  useEffect(() => {
    void (async () => {
      try {
        const [entries, past] = await Promise.all([
          getCatalog(),
          listGenerations(60),
        ]);
        setCatalog(entries);
        setHistory(past);
        setLocked(false);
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

  async function queue(input: Parameters<typeof createGeneration>[0]) {
    setSubmitting(true);
    setSubmitError(null);
    try {
      const takes = await createGeneration(input);
      setHistory((prev) => [...takes, ...prev]);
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

        {submitError && <Banner tone="error">{submitError}</Banner>}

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

      <section className="mt-10">
        <h2 className="mb-4 text-sm font-medium tracking-wide text-ink-400 uppercase">
          History
        </h2>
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
