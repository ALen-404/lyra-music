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
      <h1 className="text-[1.375rem] leading-none font-[560] tracking-[-0.02em]">Lyra</h1>
      <p className="mt-2 text-[0.8125rem] text-ink3">This instance is password protected.</p>

      <form onSubmit={submit} className="mt-6 space-y-3">
        <input
          type="password"
          value={password}
          onChange={(e) => setPassword(e.target.value)}
          autoFocus
          autoComplete="current-password"
          placeholder="Password"
          aria-label="Password"
          className="field"
        />

        {error && (
          <p role="alert" className="text-[0.75rem] text-bad">
            {error}
          </p>
        )}

        <button type="submit" disabled={busy || !password} className="btn btn-primary w-full">
          {busy ? "Checking…" : "Unlock"}
        </button>
      </form>

      <p className="mt-6 font-mono text-[0.6875rem] text-ink3">
        set by LYRA_ACCESS_PASSWORD on the server
      </p>
    </main>
  );
}
