"use client";

import Link from "next/link";
import { usePathname } from "next/navigation";
import { GitBranch, Library, Settings, Sparkles } from "lucide-react";
import { formatBytes } from "@/lib/api";
import { useStore } from "@/lib/store";

const ITEMS = [
  { href: "/", label: "Create", icon: Sparkles, key: "C" },
  { href: "/library", label: "Library", icon: Library, key: "L" },
  { href: "/history", label: "History", icon: GitBranch, key: "N" },
  { href: "/settings", label: "Settings", icon: Settings, key: "," },
];

/**
 * Primary navigation, and the three facts an operator of their own instance
 * wants permanently in view: which engine is answering, what the month has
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
    <nav className="flex h-full flex-col gap-6 border-r border-[var(--hairline)] bg-s1/70 px-3 py-5 backdrop-blur-sm">
      <div className="px-2">
        {/* The wordmark carries the only gradient in the chrome — enough to
            say which product this is without shouting over the content. */}
        <p className="bg-gradient-to-r from-[#b3a1ff] via-accent to-src bg-clip-text text-[1.0625rem] leading-none font-[640] tracking-[-0.02em] text-transparent">
          Lyra
        </p>
        <p className="mt-2 text-[0.65rem] leading-tight text-ink3">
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
                className={`flex items-center gap-2.5 rounded-4 px-2.5 py-2 text-[0.8125rem] transition-[background-color,color,box-shadow] duration-[var(--m-1)] ease-[var(--ease-out)] hover:duration-[var(--m-0)] ${
                  active
                    ? "bg-accent/12 text-ink shadow-[inset_0_0_0_1px_rgba(124,92,255,0.22)]"
                    : "text-ink2 hover:bg-s2 hover:text-ink"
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

      {/*
        * Three facts an operator of their own instance wants permanently in
        * view — but said the way a person would say them. This was a stack of
        * uppercase monospace stencils reading ANSWERING / THIS MONTH / STORED,
        * which is the corner of a monitoring dashboard, not the corner of a
        * music app.
        */}
      <div className="mt-auto flex flex-col gap-2 border-t border-[var(--hairline)] px-2 pt-3.5 text-[0.6875rem] leading-snug text-ink3">
        <p className="flex items-center gap-2">
          <span className="dot" data-tone={onlyMock ? "idle" : "ok"} />
          <span className="text-ink2">{answering === "offline" ? "Offline engine" : answering}</span>
        </p>
        {usage && (
          <p>
            <span className="text-ink2">
              {usage.estimatedUsd > 0
                ? `$${usage.estimatedUsd.toFixed(2)}`
                : `${usage.takes} track${usage.takes === 1 ? "" : "s"}`}
            </span>{" "}
            this month
            {usage.failedTakes > 0 && `, ${usage.failedTakes} didn’t land`}
          </p>
        )}
        {library && (
          <p>
            <span className="text-ink2">{formatBytes(library.storageBytes)}</span> on your disk
          </p>
        )}
      </div>
    </nav>
  );
}
