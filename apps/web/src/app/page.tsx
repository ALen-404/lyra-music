"use client";

import { useEffect, useMemo, useState } from "react";
import {
  createGeneration,
  getCatalog,
  listGenerations,
  type CatalogEntry,
  type Generation,
} from "@/lib/api";
import { GenerationCard } from "@/components/GenerationCard";

export default function Home() {
  const [catalog, setCatalog] = useState<CatalogEntry[] | null>(null);
  const [history, setHistory] = useState<Generation[]>([]);
  const [loadError, setLoadError] = useState<string | null>(null);

  const [prompt, setPrompt] = useState("");
  const [lyrics, setLyrics] = useState("");
  const [selected, setSelected] = useState("");
  const [duration, setDuration] = useState(15);
  const [submitting, setSubmitting] = useState(false);
  const [submitError, setSubmitError] = useState<string | null>(null);

  useEffect(() => {
    void (async () => {
      try {
        const [entries, past] = await Promise.all([
          getCatalog(),
          listGenerations(),
        ]);
        setCatalog(entries);
        setHistory(past);
        const first = entries[0];
        if (first?.models[0]) {
          setSelected(`${first.provider}:${first.models[0].id}`);
        }
      } catch (err) {
        setLoadError(
          err instanceof Error ? err.message : "could not reach the Lyra API",
        );
      }
    })();
  }, []);

  // "provider:model" is flattened into one <select> so the two can never drift
  // out of sync in local state.
  const model = useMemo(() => {
    if (!catalog) return null;
    const [providerName, modelId] = selected.split(":");
    const entry = catalog.find((c) => c.provider === providerName);
    const found = entry?.models.find((m) => m.id === modelId);
    return found ? { provider: providerName, ...found } : null;
  }, [catalog, selected]);

  // Keep the requested length inside whatever the chosen model actually allows.
  useEffect(() => {
    if (model?.maxSec && duration > model.maxSec) setDuration(model.maxSec);
  }, [model, duration]);

  async function submit(e: React.FormEvent) {
    e.preventDefault();
    if (!model || !prompt.trim()) return;

    setSubmitting(true);
    setSubmitError(null);
    try {
      const created = await createGeneration({
        prompt: prompt.trim(),
        lyrics: model.supportsLyrics ? lyrics : "",
        provider: model.provider,
        model: model.id,
        durationSec: duration,
      });
      setHistory((prev) => [created, ...prev]);
      setPrompt("");
    } catch (err) {
      setSubmitError(err instanceof Error ? err.message : "generation failed");
    } finally {
      setSubmitting(false);
    }
  }

  const noProviders = catalog !== null && catalog.length === 0;

  return (
    <main className="mx-auto w-full max-w-3xl px-5 py-12 sm:py-16">
      <header className="mb-10">
        <h1 className="text-3xl font-semibold tracking-tight text-white">
          Lyra
        </h1>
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

      {noProviders && (
        <Banner tone="warn">
          No provider is configured. Set{" "}
          <code className="font-mono">REPLICATE_API_TOKEN</code> in your{" "}
          <code className="font-mono">.env</code> and restart the API.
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

          <Field label={`Length — ${duration}s`} hint={`Up to ${model?.maxSec ?? 30}s for this model.`}>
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

        {submitError && <Banner tone="error">{submitError}</Banner>}

        <button
          type="submit"
          disabled={submitting || !model || !prompt.trim()}
          className="w-full rounded-lg bg-lyra-500 px-4 py-2.5 text-sm font-medium text-ink-950 transition hover:bg-lyra-400 disabled:cursor-not-allowed disabled:opacity-40"
        >
          {submitting ? "Queueing…" : "Generate"}
        </button>
      </form>

      <section className="mt-10">
        <h2 className="mb-4 text-sm font-medium tracking-wide text-ink-400 uppercase">
          History
        </h2>
        {history.length === 0 ? (
          <p className="rounded-xl border border-dashed border-ink-800 px-4 py-8 text-center text-sm text-ink-700">
            Nothing generated yet.
          </p>
        ) : (
          <div className="space-y-3">
            {history.map((g) => (
              <GenerationCard key={g.id} initial={g} />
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
