"use client";

import { createContext, useCallback, useContext, useMemo, useRef, useState } from "react";
import Link from "next/link";
import { AlertTriangle, Check } from "lucide-react";

interface Toast {
  id: number;
  message: string;
  tone: "ok" | "bad";
  /** Where the thing that just happened went, when it went somewhere. */
  href?: string;
  hrefLabel?: string;
}

interface Toasts {
  /** Something worked. Say what, and offer the way to it. */
  ok: (message: string, to?: { href: string; label: string }) => void;
  /** Something did not. Say what the server actually said. */
  bad: (message: string) => void;
}

const Ctx = createContext<Toasts | null>(null);

export function useToast(): Toasts {
  const ctx = useContext(Ctx);
  if (!ctx) throw new Error("useToast must be used inside ToastProvider");
  return ctx;
}

/**
 * Confirmation that a button did something.
 *
 * Queueing a take from a take page produces a row on a screen you are not
 * looking at, so without this the click has no visible effect and a failed
 * click looks exactly like a successful one. Errors stay up twice as long as
 * successes, because reading an error is work.
 */
export function ToastProvider({ children }: { children: React.ReactNode }) {
  const [items, setItems] = useState<Toast[]>([]);
  const next = useRef(0);

  const push = useCallback((t: Omit<Toast, "id">) => {
    const id = next.current++;
    setItems((prev) => [...prev.slice(-2), { ...t, id }]);
    setTimeout(() => setItems((prev) => prev.filter((x) => x.id !== id)), t.tone === "bad" ? 8000 : 4000);
  }, []);

  const value = useMemo<Toasts>(
    () => ({
      ok: (message, to) => push({ message, tone: "ok", href: to?.href, hrefLabel: to?.label }),
      bad: (message) => push({ message, tone: "bad" }),
    }),
    [push],
  );

  return (
    <Ctx.Provider value={value}>
      {children}
      {/* Polite, not assertive: none of this is urgent enough to interrupt
          whatever a screen reader is already saying. */}
      <div
        role="status" aria-live="polite"
        className="pointer-events-none fixed inset-x-0 bottom-[calc(var(--transport-h)+16px)] z-[60] flex flex-col items-center gap-2"
      >
        {items.map((t) => (
          <div
            key={t.id}
            className="pointer-events-auto flex max-w-[92vw] items-center gap-3 rounded-3 border border-[var(--hairline-2)] bg-s4 px-3.5 py-2.5 text-[0.8125rem] shadow-[0_20px_50px_-24px_#000] animate-[toast_var(--m-2)_var(--ease-out)_both]"
          >
            {t.tone === "ok"
              ? <Check size={14} className="shrink-0 text-ok" />
              : <AlertTriangle size={14} className="shrink-0 text-bad" />}
            <span className={`min-w-0 ${t.tone === "bad" ? "text-ink2" : ""}`}>{t.message}</span>
            {t.href && (
              <Link href={t.href} className="shrink-0 text-accent-hi underline underline-offset-2">
                {t.hrefLabel}
              </Link>
            )}
          </div>
        ))}
      </div>
    </Ctx.Provider>
  );
}
