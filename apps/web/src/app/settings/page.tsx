"use client";

import { useEffect, useState } from "react";
import { checkProvider, formatBytes, getSession, type ProviderCheck, type SessionState } from "@/lib/api";
import { useStore } from "@/lib/store";
import { useToast } from "@/components/shell/Toasts";

type Motion = "system" | "reduced";

/**
 * What this instance is, and the three things an operator can change from a
 * browser.
 *
 * Everything else lives in environment variables, and this page says so rather
 * than pretending there is a settings store — a form that silently fails to
 * persist would be worse than no form.
 */
export default function SettingsPage() {
  const { catalog, library, usage, error, prune, reload } = useStore();
  const [checks, setChecks] = useState<Record<string, ProviderCheck | "checking">>({});
  const [session, setSession] = useState<SessionState | null>(null);
  const [motion, setMotion] = useState<Motion>("system");
  const toast = useToast();

  useEffect(() => {
    void getSession().then(setSession).catch(() => {});
    const stored = localStorage.getItem("lyra.motion");
    if (stored === "reduced" || stored === "system") setMotion(stored);
  }, []);

  function setMotionPref(next: Motion) {
    setMotion(next);
    localStorage.setItem("lyra.motion", next);
    document.documentElement.dataset.motion = next;
  }

  async function check(name: string) {
    setChecks((prev) => ({ ...prev, [name]: "checking" }));
    try {
      const result = await checkProvider(name);
      setChecks((prev) => ({ ...prev, [name]: result }));
    } catch (err) {
      setChecks((prev) => ({
        ...prev,
        [name]: { provider: name, ok: false, error: err instanceof Error ? err.message : "check failed" },
      }));
    }
  }

  return (
    <div className="pane">
      <h1 className="title" tabIndex={-1}>Settings</h1>
      <p className="sub">
        Configuration lives in the server&rsquo;s environment. This page reads it back
        and tells you whether it works.
      </p>

      <div className="sec"><span className="label">Engines</span></div>
      <div className="flex flex-col gap-2">
        {catalog.length === 0 && (
          <p className="text-[0.8125rem] text-ink3">
            {error
              ? "Cannot read the catalogue — see the banner above."
              : "No providers are registered."}
          </p>
        )}
        {catalog.map((entry) => {
          const state = checks[entry.provider];
          const tone =
            state === "checking" ? "checking" : state ? (state.ok ? "ok" : "bad") : "idle";
          return (
            <div key={entry.provider} className="panel">
              <div className="flex flex-wrap items-center gap-3">
                <span className="dot" data-tone={tone} />
                <div className="min-w-0 flex-1">
                  <p className="text-[0.8125rem]">{entry.provider}</p>
                  <p className="mt-px font-mono text-[0.65rem] text-ink3">
                    {entry.models.map((m) => m.id).join(", ")}
                  </p>
                </div>
                <button type="button" className="btn btn-sm" onClick={() => void check(entry.provider)}>
                  {state === "checking" ? "Checking…" : "Check credentials"}
                </button>
              </div>

              {state && state !== "checking" && !state.ok && (
                <div className="fail mt-3">
                  <p className="text-[0.78125rem] text-ink2">{state.hint ?? "This engine did not answer."}</p>
                  {state.error && <code className="pick">{state.error}</code>}
                </div>
              )}
              {state && state !== "checking" && state.ok && (
                <p className="mt-2.5 font-mono text-[0.65rem] text-ok">credentials accepted</p>
              )}

              <dl className="kv mt-3">
                {entry.models.map((m) => (
                  <div key={m.id} className="contents">
                    <dt>{m.id}</dt>
                    <dd>
                      {m.maxSec}s max
                      {m.supportsLyrics ? " · lyrics" : ""}
                      {m.costPerRunUsd === undefined
                        ? " · price unknown"
                        : m.costPerRunUsd === 0
                          ? " · free"
                          : ` · $${m.costPerRunUsd.toFixed(3)}/run`}
                      {m.tasks?.length ? ` · ${m.tasks.join(", ")}` : ""}
                    </dd>
                  </div>
                ))}
              </dl>
            </div>
          );
        })}
      </div>

      <div className="sec"><span className="label">Storage</span></div>
      <div className="panel flex flex-wrap items-center gap-4">
        <dl className="kv flex-1" style={{ gridTemplateColumns: "92px 1fr" }}>
          <dt>takes</dt><dd>{library?.takes ?? "—"}</dd>
          <dt>kept</dt><dd>{library?.favourites ?? "—"}</dd>
          <dt>on disk</dt><dd>{library ? formatBytes(library.storageBytes) : "—"}</dd>
          <dt>this month</dt>
          <dd>
            {usage
              ? `${usage.takes} takes${usage.estimatedUsd > 0 ? ` · $${usage.estimatedUsd.toFixed(2)}` : ""}${
                  usage.unpricedTakes > 0 ? ` · ${usage.unpricedTakes} unpriced` : ""
                }`
              : "—"}
          </dd>
        </dl>
        <button
          type="button" className="btn btn-sm" disabled={!library?.prunable}
          onClick={() => {
            if (!library) return;
            const going = library.prunable;
            if (window.confirm(`Delete ${going} tracks you have not kept, and their audio? This cannot be undone.`)) {
              void prune()
                .then(() => toast.ok(`Deleted ${going} track${going === 1 ? "" : "s"}.`))
                .catch((err) => toast.bad(err instanceof Error ? err.message : "delete failed"));
            }
          }}
        >
          Clean up {library?.prunable ?? 0} unkept
        </button>
      </div>

      <div className="sec"><span className="label">Motion</span></div>
      <div className="panel flex flex-wrap items-center justify-between gap-4">
        <p className="max-w-prose text-[0.78125rem] leading-relaxed text-ink3">
          Reduced keeps progress, the playhead and focus at full fidelity and
          drops everything else to a crossfade. It is the same design in a
          quieter register, not a kill switch.
        </p>
        <div className="flex overflow-hidden rounded-3 border border-[var(--hairline)]">
          {(["system", "reduced"] as const).map((v) => (
            <button
              key={v} type="button" onClick={() => setMotionPref(v)} aria-pressed={motion === v}
              className={`px-3 py-1.5 text-[0.78125rem] transition-colors duration-[var(--m-1)] ease-[var(--ease-out)] ${
                motion === v ? "bg-s3 text-ink" : "text-ink3 hover:bg-s2"
              }`}
            >
              {v === "system" ? "Follow system" : "Reduced"}
            </button>
          ))}
        </div>
      </div>

      <div className="sec"><span className="label">Access</span></div>
      <div className="panel">
        <p className="text-[0.8125rem] text-ink2">
          {session?.required
            ? "This instance requires a password."
            : "This instance is open to anyone who can reach it."}
        </p>
        <p className="mt-1.5 font-mono text-[0.65rem] text-ink3">
          set LYRA_ACCESS_PASSWORD on the server to change this
        </p>
        <button type="button" className="btn btn-sm mt-3" onClick={reload}>
          Reload library
        </button>
      </div>
    </div>
  );
}
