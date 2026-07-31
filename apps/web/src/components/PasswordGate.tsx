"use client";

import { useState } from "react";
import { logIn } from "@/lib/api";

/**
 * Shown when the server has LYRA_ACCESS_PASSWORD set and this browser has not
 * used it yet. One shared secret, no accounts — see docs/adr and SECURITY.md
 * for why there is deliberately no user table here.
 */
export function PasswordGate({ onUnlocked }: { onUnlocked: () => void }) {
  const [password, setPassword] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  async function submit(e: React.FormEvent) {
    e.preventDefault();
    if (!password) return;

    setBusy(true);
    setError(null);
    try {
      await logIn(password);
      onUnlocked();
    } catch {
      // The only expected failure is a wrong password; anything else surfaces
      // on the next request rather than being guessed at here.
      setError("That password was not accepted.");
    } finally {
      setBusy(false);
    }
  }

  return (
    <main className="mx-auto flex min-h-dvh w-full max-w-sm flex-col justify-center px-6">
      <h1 className="text-[1.375rem] leading-none font-semibold tracking-[-0.02em] text-ink-100">
        Lyra
      </h1>
      <p className="mt-2 text-[0.8125rem] text-ink-500">
        This instance is password protected.
      </p>

      <form onSubmit={submit} className="mt-6 space-y-3">
        <input
          type="password"
          value={password}
          onChange={(e) => setPassword(e.target.value)}
          autoFocus
          autoComplete="current-password"
          placeholder="Password"
          aria-label="Password"
          className="w-full rounded border border-ink-800 bg-ink-900 px-3 py-2 text-[0.875rem] text-ink-100 outline-none placeholder:text-ink-600 focus:border-gen-500"
        />

        {error && (
          <p role="alert" className="text-[0.75rem] text-bad">
            {error}
          </p>
        )}

        <button
          type="submit"
          disabled={busy || !password}
          className="w-full rounded bg-gen-500 px-4 py-2.5 text-[0.875rem] font-medium text-ink-950 transition hover:bg-gen-400 disabled:cursor-not-allowed disabled:bg-ink-800 disabled:text-ink-600"
        >
          {busy ? "Checking…" : "Unlock"}
        </button>
      </form>

      <p className="mt-6 font-mono text-[0.6875rem] text-ink-600">
        set by LYRA_ACCESS_PASSWORD on the server
      </p>
    </main>
  );
}
