"use client";

import { useEffect, useMemo, useRef, useState } from "react";
import { useRouter } from "next/navigation";
import { GitBranch, Library, Music, Search, Settings, Sparkles } from "lucide-react";
import { useStore } from "@/lib/store";
import { usePlayer } from "@/lib/player";
import { trapFocus } from "@/lib/focus";

interface Command {
  id: string;
  label: string;
  hint?: string;
  icon: React.ReactNode;
  group: string;
  run: () => void;
}

/**
 * ⌘K.
 *
 * Two things in one list because they are the same question: destinations,
 * and takes. Takes match on prompt *and* on seed — searching for `481203` and
 * landing on the take is the sort of thing this product exists to make
 * possible, and it costs one extra string comparison.
 */
export function Palette({ open, onClose }: { open: boolean; onClose: () => void }) {
  const router = useRouter();
  const { takes } = useStore();
  const { play } = usePlayer();
  const [query, setQuery] = useState("");
  const [at, setAt] = useState(0);
  const listRef = useRef<HTMLDivElement>(null);
  const dialogRef = useRef<HTMLDivElement>(null);

  // Tab stays inside, and closing puts focus back where it was rather than on
  // <body> — which is what made Escape lose a keyboard user's place in a
  // two-hundred-row library.
  useEffect(() => {
    if (!open) return;
    return trapFocus(dialogRef.current);
  }, [open]);

  useEffect(() => {
    if (open) { setQuery(""); setAt(0); }
  }, [open]);

  const commands = useMemo<Command[]>(() => {
    const go = (href: string) => () => { router.push(href); onClose(); };
    const nav: Command[] = [
      { id: "n:create", label: "Create", icon: <Sparkles size={15} />, group: "Go", run: go("/") },
      { id: "n:library", label: "Library", icon: <Library size={15} />, group: "Go", run: go("/library") },
      { id: "n:history", label: "History", icon: <GitBranch size={15} />, group: "Go", run: go("/history") },
      { id: "n:settings", label: "Settings", icon: <Settings size={15} />, group: "Go", run: go("/settings") },
    ];

    const q = query.trim().toLowerCase();
    const hits = (q
      ? takes.filter(
          (t) =>
            t.prompt.toLowerCase().includes(q) ||
            String(t.seed ?? "").includes(q) ||
            t.model.toLowerCase().includes(q),
        )
      : takes.slice(0, 5)
    )
      .slice(0, 8)
      .map<Command>((t) => ({
        id: t.id,
        label: t.prompt || "untitled",
        hint: `seed ${t.seed ?? "—"}`,
        icon: <Music size={15} />,
        group: "Takes",
        run: () => {
          if (t.status === "succeeded") play(t);
          router.push(`/takes/${t.id}`);
          onClose();
        },
      }));

    const matchedNav = q ? nav.filter((c) => c.label.toLowerCase().includes(q)) : nav;
    return [...matchedNav, ...hits];
  }, [query, takes, router, play, onClose]);

  useEffect(() => setAt(0), [query]);

  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") { onClose(); return; }
      if (e.key === "ArrowDown" || e.key === "ArrowUp") {
        e.preventDefault();
        setAt((i) => {
          const n = commands.length;
          if (n === 0) return 0;
          return (i + (e.key === "ArrowDown" ? 1 : -1) + n) % n;
        });
      }
      if (e.key === "Enter") {
        e.preventDefault();
        commands[at]?.run();
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [open, commands, at, onClose]);

  // Keep the active row in view when arrowing past the fold.
  useEffect(() => {
    listRef.current?.querySelector<HTMLElement>('[data-active="true"]')
      ?.scrollIntoView({ block: "nearest" });
  }, [at]);

  if (!open) return null;

  let lastGroup = "";
  return (
    <div
      className="fixed inset-0 z-50 grid content-start justify-items-center bg-[rgba(5,5,7,0.62)] pt-[15vh] animate-[enter_var(--m-2)_var(--ease-out)_both]"
      onClick={onClose}
      role="presentation"
    >
      <div
        ref={dialogRef}
        role="dialog" aria-modal="true" aria-label="Command palette"
        onClick={(e) => e.stopPropagation()}
        className="w-[min(600px,92%)] overflow-hidden rounded-5 border border-[var(--hairline-2)] bg-s2 shadow-[0_32px_80px_-30px_#000]"
      >
        <div className="flex items-center gap-2.5 border-b border-[var(--hairline)] px-4">
          <Search size={15} className="shrink-0 text-ink3" />
          <input
            // No autoFocus: React applies it during commit, before the effect
            // that records where focus came from — so the trap captured the
            // input itself as "previous" and Escape restored to nothing.
            // trapFocus focuses the first item, which is this.
            value={query} onChange={(e) => setQuery(e.target.value)}
            placeholder="Search takes, seeds, or jump somewhere…"
            aria-label="Search"
            className="w-full select-text border-0 bg-transparent py-3.5 font-mono text-[0.84375rem] outline-none placeholder:text-ink3"
          />
        </div>

        <div ref={listRef} className="max-h-[312px] overflow-y-auto p-1.5">
          {commands.length === 0 && (
            <p className="px-3 py-6 text-center text-[0.8125rem] text-ink3">
              Nothing matches “{query}”.
            </p>
          )}
          {commands.map((c, i) => {
            const header = c.group !== lastGroup ? ((lastGroup = c.group), c.group) : null;
            return (
              <div key={c.id}>
                {header && <p className="label px-2.5 pt-2.5 pb-1">{header}</p>}
                <button
                  type="button"
                  data-active={i === at}
                  onMouseMove={() => setAt(i)}
                  onClick={c.run}
                  className="flex w-full items-center gap-2.5 rounded-3 px-2.5 py-2 text-left text-[0.8125rem] text-ink2 data-[active=true]:bg-s3 data-[active=true]:text-ink"
                >
                  <span className="shrink-0 text-ink3">{c.icon}</span>
                  <span className="min-w-0 flex-1 truncate">{c.label}</span>
                  {c.hint && <span className="shrink-0 font-mono text-[0.65rem] text-ink3">{c.hint}</span>}
                </button>
              </div>
            );
          })}
        </div>
      </div>
    </div>
  );
}

const SHORTCUTS: [string, string][] = [
  ["⌘K", "Command palette"],
  ["G", "Generate"],
  ["Space", "Play / pause"],
  ["1–8", "Switch to that take, keeping your place"],
  ["C", "Create"],
  ["L", "Library"],
  ["N", "Lineage"],
  [",", "Settings"],
  ["?", "This sheet"],
];

export function Shortcuts({ open, onClose }: { open: boolean; onClose: () => void }) {
  const dialogRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && onClose();
    window.addEventListener("keydown", onKey);
    const release = trapFocus(dialogRef.current);
    return () => {
      window.removeEventListener("keydown", onKey);
      release();
    };
  }, [open, onClose]);

  if (!open) return null;
  return (
    <div
      className="fixed inset-0 z-50 grid place-content-center bg-[rgba(5,5,7,0.62)] animate-[enter_var(--m-2)_var(--ease-out)_both]"
      onClick={onClose} role="presentation"
    >
      <div
        ref={dialogRef} tabIndex={-1}
        role="dialog" aria-modal="true" aria-label="Keyboard shortcuts"
        onClick={(e) => e.stopPropagation()}
        className="w-[min(460px,92vw)] rounded-5 border border-[var(--hairline-2)] bg-s2 px-6 py-5"
      >
        <p className="label">Keyboard</p>
        <dl className="mt-3">
          {SHORTCUTS.map(([key, what]) => (
            <div key={key} className="flex items-center justify-between gap-4 border-b border-[var(--hairline)] py-2 text-[0.8125rem] text-ink2 last:border-0">
              <dt>{what}</dt>
              <dd className="rounded-1 border border-[var(--hairline)] bg-s1 px-1.5 font-mono text-[0.65rem] text-ink3">
                {key}
              </dd>
            </div>
          ))}
        </dl>
      </div>
    </div>
  );
}
