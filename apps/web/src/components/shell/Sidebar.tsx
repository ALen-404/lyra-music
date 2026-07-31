"use client";

import { Library, Sparkles } from "lucide-react";
import { formatBytes, type Library as LibraryStats, type Usage } from "@/lib/api";

export type View = "create" | "library";

/**
 * Primary navigation, plus the numbers an operator of their own instance
 * actually wants in view: which model is answering, what the month has cost,
 * how much disk it is using.
 *
 * Icons support the labels rather than replacing them — an icon-only rail
 * saves space nobody here is short of, at the cost of making every item a
 * guess.
 */
export function Sidebar({
  view,
  onView,
  usage,
  library,
  provider,
}: {
  view: View;
  onView: (v: View) => void;
  usage: Usage | null;
  library: LibraryStats | null;
  provider: string | null;
}) {
  return (
    <nav className="flex h-full flex-col gap-8 border-r border-ink-800 bg-ink-900 px-4 py-5">
      <div>
        <h1 className="px-2 text-[1.25rem] leading-none font-semibold tracking-[-0.02em] text-ink-100">
          Lyra
        </h1>
        <p className="mt-1.5 px-2 text-[0.6875rem] leading-tight text-ink-600">
          Your keys, your storage,
          <br />
          your takes.
        </p>
      </div>

      <ul className="flex flex-col gap-0.5">
        <Item icon={<Sparkles size={16} />} active={view === "create"} onClick={() => onView("create")}>
          Create
        </Item>
        <Item
          icon={<Library size={16} />}
          active={view === "library"}
          onClick={() => onView("library")}
          badge={library?.takes ? String(library.takes) : undefined}
        >
          Library
        </Item>
      </ul>

      <dl className="mt-auto flex flex-col gap-3 border-t border-ink-800 px-2 pt-4">
        <Stat label="model" value={provider ?? "—"} />
        {usage && (
          <Stat
            label="this month"
            value={
              usage.estimatedUsd > 0
                ? `$${usage.estimatedUsd.toFixed(2)}`
                : `${usage.takes} take${usage.takes === 1 ? "" : "s"}`
            }
            hint={usage.failedTakes > 0 ? `${usage.failedTakes} failed` : undefined}
          />
        )}
        {library && library.storageBytes >= 0 && (
          <Stat label="stored" value={formatBytes(library.storageBytes)} />
        )}
      </dl>
    </nav>
  );
}

function Item({
  icon,
  active,
  onClick,
  badge,
  children,
}: {
  icon: React.ReactNode;
  active: boolean;
  onClick: () => void;
  badge?: string;
  children: React.ReactNode;
}) {
  return (
    <li>
      <button
        type="button"
        onClick={onClick}
        aria-current={active ? "page" : undefined}
        className={`flex w-full items-center gap-2.5 rounded px-2 py-1.5 text-[0.8125rem] transition ${
          active
            ? "bg-ink-800 text-ink-100"
            : "text-ink-400 hover:bg-ink-850 hover:text-ink-100"
        }`}
      >
        <span className={active ? "text-gen-400" : "text-ink-500"}>{icon}</span>
        {children}
        {badge && (
          <span className="ml-auto font-mono text-[0.6875rem] text-ink-600">{badge}</span>
        )}
      </button>
    </li>
  );
}

function Stat({ label, value, hint }: { label: string; value: string; hint?: string }) {
  return (
    <div>
      <dt className="label">{label}</dt>
      <dd className="mt-1 font-mono text-[0.75rem] text-ink-300">
        {value}
        {hint && <span className="ml-1.5 text-ink-600">{hint}</span>}
      </dd>
    </div>
  );
}
