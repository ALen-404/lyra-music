"use client";

import { useEffect, useRef, useState } from "react";
import { usePathname, useRouter } from "next/navigation";
import { Menu, X } from "lucide-react";
import { trapFocus } from "@/lib/focus";
import { useStore } from "@/lib/store";
import { PasswordGate } from "@/components/PasswordGate";
import { Offline } from "./Offline";
import { Palette, Shortcuts } from "./Palette";
import { Rail } from "./Rail";
import { Transport } from "./Transport";

/** True when a keystroke belongs to whatever the user is typing into. */
function typing(e: KeyboardEvent): boolean {
  const el = e.target as HTMLElement | null;
  return !!el && (el.isContentEditable || ["INPUT", "TEXTAREA", "SELECT"].includes(el.tagName));
}

/**
 * Chrome that never moves, content that changes inside it, a transport docked
 * at the foot.
 *
 * This lives in the root layout, so client-side navigation between routes
 * never remounts it — which is what lets audio keep playing while you move
 * around, and is the whole reason the transport is worth having.
 */
export function Shell({ children }: { children: React.ReactNode }) {
  const { locked, unlock } = useStore();
  const router = useRouter();
  const path = usePathname();
  // First run happens before there is an application to navigate around.
  const solo = path === "/connect";
  const [navOpen, setNavOpen] = useState(false);
  const [palette, setPalette] = useState(false);
  const [sheet, setSheet] = useState(false);
  const drawerRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!navOpen) return;
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && setNavOpen(false);
    window.addEventListener("keydown", onKey);
    const release = trapFocus(drawerRef.current);
    return () => {
      window.removeEventListener("keydown", onKey);
      release();
    };
  }, [navOpen]);

  /*
   * Focus the new page's heading after a client-side navigation.
   *
   * Every route already carries `tabIndex={-1}` on its h1 — the intent was
   * always this — and nothing ever called focus(), so a screen-reader user who
   * pressed Generate had no idea the run page had loaded, and a keyboard user
   * kept a focus ring on an element that no longer existed.
   *
   * Skipped on first paint: the browser's own initial focus is correct, and
   * stealing it would move a returning user away from wherever they were.
   */
  const firstPaint = useRef(true);
  useEffect(() => {
    if (firstPaint.current) {
      firstPaint.current = false;
      return;
    }
    const heading = document.querySelector<HTMLElement>('main h1[tabindex="-1"]');
    heading?.focus({ preventScroll: true });
  }, [path]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k") {
        e.preventDefault();
        setPalette((v) => !v);
        return;
      }
      // An unmodified letter is only a shortcut when it is not a character
      // someone is trying to type.
      if (e.metaKey || e.ctrlKey || e.altKey || typing(e)) return;
      if (palette || sheet || navOpen) return;
      if (e.key === "?") { e.preventDefault(); setSheet((v) => !v); return; }
      // "," was advertised beside Settings in the rail and mapped nowhere, so
      // pressing it read as the app dropping keystrokes.
      const to = { c: "/", l: "/library", n: "/history", ",": "/settings" }[e.key.toLowerCase()];
      if (to) { e.preventDefault(); router.push(to); }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [router]);

  if (locked) return <PasswordGate onUnlocked={unlock} />;
  if (solo) {
    return (
      <div data-scroll-region className="h-dvh overflow-y-auto">
        {children}
      </div>
    );
  }

  return (
    <div className="flex h-dvh flex-col overflow-hidden">
      <div className="flex min-h-0 flex-1">
        <aside className="hidden w-[212px] shrink-0 md:block">
          <Rail />
        </aside>

        {navOpen && (
          <div
            className="fixed inset-0 z-40 md:hidden"
            role="dialog" aria-modal="true" aria-label="Navigation"
            ref={drawerRef}
          >
            <button type="button" aria-label="Close navigation"
                    onClick={() => setNavOpen(false)}
                    className="absolute inset-0 bg-s0/70" />
            <div className="absolute inset-y-0 left-0 w-60" onClick={() => setNavOpen(false)}>
              <Rail />
            </div>
          </div>
        )}

        <main data-scroll-region className="min-w-0 flex-1 overflow-y-auto">
          <button
            type="button" onClick={() => setNavOpen((v) => !v)}
            aria-label={navOpen ? "Close navigation" : "Open navigation"}
            className="sticky top-0 z-30 flex w-full items-center gap-2 border-b border-[var(--hairline)] bg-s0/90 px-5 py-3 text-[0.8125rem] text-ink2 backdrop-blur md:hidden"
          >
            {navOpen ? <X size={16} /> : <Menu size={16} />} Lyra
          </button>
          {/* Above the route, not inside it, so every screen says the same
              thing instead of each inventing an empty state for it. */}
          <Offline />
          {children}
        </main>
      </div>

      <Transport />
      <Palette open={palette} onClose={() => setPalette(false)} />
      <Shortcuts open={sheet} onClose={() => setSheet(false)} />
    </div>
  );
}
