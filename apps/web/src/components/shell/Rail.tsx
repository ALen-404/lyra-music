"use client";

import Link from "next/link";
import { usePathname } from "next/navigation";
import { GitBranch, Library, Settings, Sparkles } from "lucide-react";
import { formatBytes } from "@/lib/api";
import { useStore } from "@/lib/store";

const ITEMS = [
  { href: "/", label: "Create", icon: Sparkles, key: "C" },
  { href: "/library", label: "Library", icon: Library, key: "L" },
  { href: "/lineage", label: "Lineage", icon: GitBranch, key: "N" },
  { href: "/settings", label: "Settings", icon: Settings, key: "," },
];

/**
 * Primary navigation, and the three numbers an operator of their own instance
 * wants permanently in view: which model is answering, what the month has
 * cost, how much disk it is using.
 *
 * A <nav> with aria-current, not ARIA tabs — these are destinations with their
 * own URLs, and calling them tabs would lie to a screen reader about what the
 * back button does.
 */
export function Rail() {
  const path = usePathname();
  const { usage, library, catalog } = useStore();

  const onlyMock = catalog.length > 0 && catalog.every((c) => c.provider === "mock");
  const answering = onlyMock ? "offline" : (catalog[0]?.provider ?? "—");

  return (
    <nav className="flex h-full flex-col gap-6 border-r border-[var(--hairline)] bg-s1 px-2.5 py-4">
      <div className="px-2">
        <p className="text-[0.9375rem] leading-none font-[560] tracking-[-0.02em]">Lyra</p>
        <p className="mt-1.5 text-[0.65rem] leading-tight text-ink3">
          Your keys, your storage,
          <br />
          your takes.
        </p>
      </div>

      <ul className="flex flex-col gap-px">
        {ITEMS.map(({ href, label, icon: Icon, key }) => {
          const active = href === "/" ? path === "/" : path.startsWith(href);
          return (
            <li key={href}>
              <Link
                href={href}
                aria-current={active ? "page" : undefined}
                className={`flex items-center gap-2.5 rounded-3 px-2 py-1.5 text-[0.8125rem] transition-[background-color,color] duration-[var(--m-1)] ease-[var(--ease-out)] hover:duration-[var(--m-0)] ${
                  active ? "bg-s3 text-ink" : "text-ink2 hover:bg-s2 hover:text-ink"
                }`}
              >
                <Icon size={15} className={active ? "text-accent" : "text-ink3"} />
                {label}
                <span className="ml-auto font-mono text-[0.625rem] text-ink3">{key}</span>
              </Link>
            </li>
          );
        })}
      </ul>

      <dl className="mt-auto flex flex-col gap-3 border-t border-[var(--hairline)] px-2 pt-3.5">
        <Stat label="answering" value={answering} />
        {usage && (
          <Stat
            label="this month"
            value={usage.estimatedUsd > 0 ? `$${usage.estimatedUsd.toFixed(2)}` : `${usage.takes} takes`}
            note={usage.failedTakes > 0 ? `${usage.failedTakes} failed` : undefined}
          />
        )}
        {library && <Stat label="stored" value={formatBytes(library.storageBytes)} />}
      </dl>
    </nav>
  );
}

function Stat({ label, value, note }: { label: string; value: string; note?: string }) {
  return (
    <div>
      <dt className="label">{label}</dt>
      <dd className="mt-0.5 font-mono text-[0.6875rem] text-ink2">
        {value}
        {note && <span className="ml-1.5 text-ink3">{note}</span>}
      </dd>
    </div>
  );
}
