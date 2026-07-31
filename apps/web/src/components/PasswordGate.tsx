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
    <main className="mx-auto flex min-h-dvh w-full max-w-sm flex-col justify-center px-5">
      <h1 className="text-2xl font-semibold tracking-tight text-white">Lyra</h1>
      <p className="mt-1.5 text-sm text-ink-400">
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
          className="w-full rounded-lg border border-ink-700 bg-ink-950/70 px-3 py-2 text-sm text-ink-200 outline-none placeholder:text-ink-700 focus:border-lyra-500"
        />

        {error && (
          <p role="alert" className="text-xs text-red-300">
            {error}
          </p>
        )}

        <button
          type="submit"
          disabled={busy || !password}
          className="w-full rounded-lg bg-lyra-500 px-4 py-2.5 text-sm font-medium text-ink-950 transition hover:bg-lyra-400 disabled:cursor-not-allowed disabled:opacity-40"
        >
          {busy ? "Checking…" : "Unlock"}
        </button>
      </form>

      <p className="mt-6 text-xs text-ink-700">
        Set by <code className="font-mono">LYRA_ACCESS_PASSWORD</code> on the
        server.
      </p>
    </main>
  );
}
