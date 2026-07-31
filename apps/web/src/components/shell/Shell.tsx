"use client";

import { useState } from "react";
import { Menu, X } from "lucide-react";
import type { Library as LibraryStats, Usage } from "@/lib/api";
import { Sidebar, type View } from "./Sidebar";
import { Transport } from "./Transport";

/**
 * The application shell: navigation that never moves, a content area that
 * changes, and a transport fixed to the foot.
 *
 * Views are state rather than routes on purpose. Both of them read the same
 * list of takes, and keeping the tree mounted is what lets audio keep playing
 * while you move between them — which is the entire point of having a
 * transport at all.
 */
export function Shell({
  view,
  onView,
  usage,
  library,
  provider,
  children,
}: {
  view: View;
  onView: (v: View) => void;
  usage: Usage | null;
  library: LibraryStats | null;
  provider: string | null;
  children: React.ReactNode;
}) {
  const [navOpen, setNavOpen] = useState(false);

  return (
    <div className="flex h-dvh flex-col overflow-hidden">
      <div className="flex min-h-0 flex-1">
        {/* Permanent rail from md up. Below that it slides over the content,
            because a 208px rail on a phone leaves nothing for the content. */}
        <aside className="hidden w-52 shrink-0 md:block">
          <Sidebar view={view} onView={onView} usage={usage} library={library} provider={provider} />
        </aside>

        {navOpen && (
          <div className="fixed inset-0 z-40 md:hidden">
            <button
              type="button"
              aria-label="Close navigation"
              onClick={() => setNavOpen(false)}
              className="absolute inset-0 bg-ink-950/70"
            />
            <div className="absolute inset-y-0 left-0 w-60 shadow-2xl">
              <Sidebar
                view={view}
                onView={(v) => {
                  onView(v);
                  setNavOpen(false);
                }}
                usage={usage}
                library={library}
                provider={provider}
              />
            </div>
          </div>
        )}

        <main className="min-w-0 flex-1 overflow-y-auto">
          <button
            type="button"
            onClick={() => setNavOpen((v) => !v)}
            aria-label={navOpen ? "Close navigation" : "Open navigation"}
            className="sticky top-0 z-30 flex items-center gap-2 border-b border-ink-800 bg-ink-950/90 px-5 py-3 text-[0.8125rem] text-ink-300 backdrop-blur md:hidden"
          >
            {navOpen ? <X size={16} /> : <Menu size={16} />}
            Lyra
          </button>

          {children}
        </main>
      </div>

      <Transport />
    </div>
  );
}
