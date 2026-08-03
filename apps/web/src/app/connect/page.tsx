"use client";

import { useEffect, useState } from "react";
import { useRouter } from "next/navigation";
import { ArrowRight, Check, Copy } from "lucide-react";
import { checkProvider, type ProviderCheck } from "@/lib/api";
import { markFirstRunSeen } from "@/lib/firstRun";
import { useStore } from "@/lib/store";
import { useToast } from "@/components/shell/Toasts";

/**
 * The choices, said in the terms a self-hoster actually decides on: what it
 * costs, how long it takes, and what it gives back.
 *
 * There is no token field here, and that is deliberate. Credentials live in
 * the server's environment — the API has no endpoint that writes them, and a
 * box that looks like it saves a key but does not would be worse than no box.
 * So this screen hands over the exact line to add, and then offers to check it.
 */
const OPTIONS = [
  {
    id: "acestep",
    name: "ACE-Step, on your own machine",
    truth: "free · needs a GPU · reports tempo, key and its own rewritten prompt on every call",
    env: "LYRA_ACESTEP_URL=http://host.docker.internal:8001",
    note: "Run ACE-Step's API server, then point Lyra at it. Nothing leaves your machine.",
  },
  {
    id: "replicate",
    name: "Replicate",
    truth: "billed to your account per run · no GPU · price shown before you press generate",
    env: "REPLICATE_API_TOKEN=r8_…",
    note: "Get a token at replicate.com/account/api-tokens. Lyra never proxies it anywhere else.",
  },
  {
    id: "mock",
    name: "The offline mock",
    truth: "instant · bundled · synthesises a chord — not music, proof the pipeline works",
    env: null,
    note: "Already running. Every screen in Lyra works with it, so you can look around before spending anything.",
  },
] as const;

export default function ConnectPage() {
  const router = useRouter();
  const { catalog, reload } = useStore();
  const toast = useToast();

  const [picked, setPicked] = useState<string | null>(null);
  const [checking, setChecking] = useState(false);
  const [result, setResult] = useState<ProviderCheck | null>(null);
  const [copied, setCopied] = useState(false);

  const option = OPTIONS.find((o) => o.id === picked);
  const configured = catalog.some((c) => c.provider === picked);

  // Someone who arrives here with a provider already working should not have
  // to guess which one it is.
  useEffect(() => {
    const real = catalog.find((c) => c.provider !== "mock");
    if (real) setPicked((p) => p ?? real.provider);
  }, [catalog]);

  function done() {
    markFirstRunSeen();
    router.push("/");
  }

  async function check() {
    if (!picked) return;
    setChecking(true);
    setResult(null);
    try {
      reload();
      setResult(await checkProvider(picked));
    } catch (err) {
      setResult({
        provider: picked,
        ok: false,
        error: err instanceof Error ? err.message : "the API did not answer",
      });
    } finally {
      setChecking(false);
    }
  }

  return (
    <div className="mx-auto max-w-[640px] px-8 pt-14 pb-16">
      <h1 className="text-[1.5rem] leading-none font-[560] tracking-[-0.02em]" tabIndex={-1}>
        Lyra
      </h1>
      <p className="sub">
        Your keys, your storage, your takes. Point it at a model to begin.
      </p>

      <div className="stagger mt-[26px] flex flex-col gap-2">
        {OPTIONS.map((o, i) => (
          <button
            key={o.id} type="button" onClick={() => { setPicked(o.id); setResult(null); }}
            aria-pressed={picked === o.id} data-on={picked === o.id}
            className="card !flex-row items-start gap-3 p-3.5"
            style={{ ["--i" as string]: i }}
          >
            <span
              className="dot mt-[6px]"
              data-tone={catalog.some((c) => c.provider === o.id) ? "ok" : "idle"}
            />
            <span className="min-w-0 text-left">
              <span className="block text-[0.84375rem]">{o.name}</span>
              <span className="mt-1 block font-mono text-[0.6875rem] leading-relaxed text-ink3">
                {o.truth}
              </span>
            </span>
          </button>
        ))}
      </div>

      <div className="reveal" data-open={!!option}>
        <div>
          {option && (
            <div className="panel mt-4">
              <p className="text-[0.78125rem] leading-relaxed text-ink2">{option.note}</p>
              {option.env && (
                <>
                  <p className="label mt-3.5">add to your .env, then restart</p>
                  <div className="mt-1.5 flex items-center gap-2">
                    <code className="pick min-w-0 flex-1 overflow-x-auto rounded-2 bg-s0 px-2.5 py-2 font-mono text-[0.71875rem] whitespace-pre text-ink2">
                      {option.env}
                    </code>
                    <button
                      type="button" className="icon-btn shrink-0" aria-label="Copy"
                      onClick={() =>
                        void navigator.clipboard
                          .writeText(option.env!)
                          .then(() => { setCopied(true); setTimeout(() => setCopied(false), 1600); })
                          .catch(() => toast.bad("The browser would not give this page the clipboard."))
                      }
                    >
                      {copied ? <Check size={14} className="text-ok" /> : <Copy size={14} />}
                    </button>
                  </div>
                </>
              )}
            </div>
          )}
        </div>
      </div>

      <div className="mt-[18px] flex flex-wrap items-center gap-3">
        {picked === "mock" ? (
          <button type="button" className="btn btn-primary" onClick={done}>
            Start with the mock <ArrowRight size={15} />
          </button>
        ) : (
          <button
            type="button" className="btn btn-primary" disabled={!picked || checking}
            title={picked ? "Ask the server whether this works" : "Pick where the music comes from first"}
            onClick={() => void check()}
          >
            {checking ? "Checking…" : "Check connection"}
          </button>
        )}
        {picked !== "mock" && (
          <button type="button" className="btn btn-ghost" onClick={done}>
            Skip — use the offline mock
          </button>
        )}
      </div>

      <div className="reveal" data-open={!!result}>
        <div>
          {result && (
            <div className="panel mt-3.5 flex items-start gap-2.5 font-mono text-[0.71875rem]">
              <span className="dot mt-[5px]" data-tone={result.ok ? "ok" : "bad"} />
              {result.ok ? (
                <span>
                  connected · <span className="text-ink">{result.provider}</span>
                  <br />
                  <span className="text-ink3">
                    {catalog.find((c) => c.provider === result.provider)?.models.length ?? 0} models
                    loaded
                  </span>
                </span>
              ) : (
                <span className="text-bad">
                  {result.error ?? "no answer"}
                  {/* The server's own hint when it has one; ours only when it
                      does not, so the panel never says the same thing twice. */}
                  <br />
                  <span className="text-ink2">
                    {result.hint ??
                      (configured
                        ? "The provider is registered but did not answer."
                        : "Lyra has not registered this provider at all — the variable is missing or empty, and the server reads it once at boot.")}
                  </span>
                </span>
              )}
            </div>
          )}
        </div>
      </div>

      {result?.ok && (
        <button type="button" className="btn btn-primary mt-4" onClick={done}>
          Start making things <ArrowRight size={15} />
        </button>
      )}
    </div>
  );
}
