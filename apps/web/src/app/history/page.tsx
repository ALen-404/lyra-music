"use client";

import { useMemo } from "react";
import Link from "next/link";
import { GitBranch } from "lucide-react";
import { titleOf, VERB_PAST, type Generation } from "@/lib/api";
import { usePlayer } from "@/lib/player";
import { useStore } from "@/lib/store";
import { Empty } from "@/components/Empty";
import { Sig } from "@/components/Sig";

const COL = 168; // horizontal step, one generation
const ROW = 84;  // vertical step, one leaf
const MARK = 44; // the signature mark's edge

interface Node {
  take: Generation;
  x: number;
  y: number;
  parent?: Node;
}

/**
 * Every take, and what came out of what.
 *
 * A tidy tree rather than a list: rolling again, extending and covering all
 * record the take they came from, so the archive is already a forest — this
 * screen just stops pretending it is a flat list. Leaves take the next row and
 * a parent centres on its children, which is the cheap half of Reingold–Tilford
 * and enough for trees this shape: it cannot overlap, because no two subtrees
 * ever share a row.
 */
function layout(roots: Generation[], kidsOf: (id: string) => Generation[]): { nodes: Node[]; height: number } {
  const nodes: Node[] = [];
  let row = 0;

  const walk = (take: Generation, depth: number, parent?: Node): Node => {
    const kids = kidsOf(take.id);
    const node: Node = { take, x: depth * COL, y: 0, parent };
    if (kids.length === 0) {
      node.y = row * ROW;
      row += 1;
    } else {
      const placed = kids.map((k) => walk(k, depth + 1, node));
      node.y = (placed[0].y + placed[placed.length - 1].y) / 2;
    }
    nodes.push(node);
    return node;
  };

  for (const r of roots) {
    walk(r, 0);
    row += 0.6; // a gap between families, so two roots never read as siblings
  }
  return { nodes, height: row * ROW };
}

export default function LineagePage() {
  const { takes, loading, error } = useStore();
  const { play, current, playing } = usePlayer();

  const { nodes, height, width, alone } = useMemo(() => {
    const byParent = new Map<string, Generation[]>();
    const ids = new Set(takes.map((t) => t.id));
    const roots: Generation[] = [];

    // Oldest first, so a family reads left to right and top to bottom in the
    // order it actually happened.
    for (const t of [...takes].reverse()) {
      const up = t.parentId ?? t.sourceId;
      if (up && ids.has(up)) {
        if (!byParent.has(up)) byParent.set(up, []);
        byParent.get(up)!.push(t);
      } else {
        roots.push(t);
      }
    }

    // A take nothing came out of has no lineage, and drawing it here would
    // make this screen a worse copy of the library. They are counted instead.
    const families = roots.filter((r) => (byParent.get(r.id) ?? []).length > 0);
    const { nodes, height } = layout(families, (id) => byParent.get(id) ?? []);
    const width = Math.max(...nodes.map((n) => n.x), 0) + COL;
    return { nodes, height, width, alone: roots.length - families.length };
  }, [takes]);

  return (
    <div className="pane max-w-none">
      <h1 className="title" tabIndex={-1}>History</h1>
      <p className="sub">
        What came out of what. Every time you roll a track again, extend it or
        cover it, it remembers where it came from — so your library is already
        this shape.
      </p>

      {loading ? (
        <p className="mt-6 text-[0.8125rem] text-ink3">Loading…</p>
      ) : nodes.length === 0 ? (
        <div className="mt-6">
          <Empty
            icon={<GitBranch size={20} />}
            title={error ? "Nothing to show" : "Nothing has grown from anything yet"}
            body={
              error
                ? "Your tracks are still there; this screen just cannot read them. See the banner above."
              : alone > 0
                ? `${alone} track${alone === 1 ? " has" : "s have"} nothing made from ${alone === 1 ? "it" : "them"} yet. Roll one again, or extend it, and the new one appears here joined to the track it came from.`
                : "Roll a track again, or extend one, and the new one appears here joined to the track it came from."
            }
            action={<Link href="/library" className="btn btn-sm">Open the library</Link>}
          />
        </div>
      ) : (
        <div className="mt-6 overflow-x-auto pb-4">
          <div className="relative" style={{ width, height: height + 48 }}>
            <svg
              width={width} height={height + 48} aria-hidden
              className="pointer-events-none absolute inset-0"
            >
              {nodes.filter((n) => n.parent).map((n) => {
                const x1 = n.parent!.x + MARK;
                const y1 = n.parent!.y + MARK / 2;
                const x2 = n.x;
                const y2 = n.y + MARK / 2;
                const mid = (x1 + x2) / 2;
                return (
                  <path
                    key={n.take.id}
                    d={`M${x1} ${y1} C${mid} ${y1}, ${mid} ${y2}, ${x2} ${y2}`}
                    fill="none"
                    stroke={n.take.task === "generate" ? "rgba(255,255,255,0.13)" : "rgba(79,195,169,0.4)"}
                    strokeWidth={1}
                  />
                );
              })}
            </svg>

            {nodes.map((n) => {
              const t = n.take;
              const active = current?.id === t.id;
              return (
                <div
                  key={t.id}
                  className="absolute"
                  style={{ left: n.x, top: n.y, width: COL - 20 }}
                >
                  <button
                    type="button"
                    onClick={() => t.status === "succeeded" && play(t)}
                    aria-label={`Play ${titleOf(t)}`}
                    className="block rounded-3"
                  >
                    <Sig
                      seed={t.seed} from={t.id} size={MARK}
                      className={`${t.status === "succeeded" ? "" : "opacity-30 grayscale"} ${active ? "ring-2 ring-accent" : ""}`}
                    />
                  </button>
                  {/*
                    * Under the mark rather than beside it. A track's title is
                    * as long as a sentence where a seed was six digits, so
                    * beside the mark it ran straight through the connector
                    * lines and every label came out struck through.
                    */}
                  <Link href={`/takes/${t.id}`} className="mt-1.5 block">
                    <span className={`block truncate text-[0.6875rem] leading-tight ${active && playing ? "text-accent" : "text-ink2"}`}>
                      {titleOf(t)}
                    </span>
                    {t.task !== "generate" && (
                      <span className="block truncate text-[0.625rem] text-ink3">
                        {VERB_PAST[t.task]}
                      </span>
                    )}
                  </Link>
                </div>
              );
            })}
          </div>

          {alone > 0 && (
            <p className="mt-4 text-[0.6875rem] text-ink3">
              {alone} more track{alone === 1 ? " has" : "s have"} nothing growing from{" "}
              {alone === 1 ? "it" : "them"} yet —{" "}
              <Link href="/library" className="text-ink3 underline underline-offset-2 hover:text-ink2">
                they are in the library
              </Link>
            </p>
          )}
        </div>
      )}
    </div>
  );
}
