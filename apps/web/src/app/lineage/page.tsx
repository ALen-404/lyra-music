"use client";

import { useMemo } from "react";
import Link from "next/link";
import { GitBranch } from "lucide-react";
import { titleOf, type Generation } from "@/lib/api";
import { usePlayer } from "@/lib/player";
import { useStore } from "@/lib/store";
import { Empty } from "@/components/Empty";
import { Sig } from "@/components/Sig";

const COL = 168; // horizontal step, one generation
const ROW = 58;  // vertical step, one leaf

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
      <h1 className="title" tabIndex={-1}>Lineage</h1>
      <p className="sub">
        What came out of what. Rolling again, extending and covering all record
        their source, so the archive is already this shape.
      </p>

      {loading ? (
        <p className="mt-6 text-[0.8125rem] text-ink3">Loading…</p>
      ) : nodes.length === 0 ? (
        <div className="mt-6">
          <Empty
            icon={<GitBranch size={20} />}
            title={error ? "Nothing to show" : "No lineage yet"}
            body={
              error
                ? "The archive is still there; this screen just cannot read it. See the banner above."
              : alone > 0
                ? `${alone} take${alone === 1 ? " has" : "s have"} nothing rolled from ${alone === 1 ? "it" : "them"} yet. Roll one again, or extend it, and the descendant shows up here joined to its source.`
                : "Roll a take again, or extend one, and the descendant shows up here joined to its source."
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
                const x1 = n.parent!.x + 40;
                const y1 = n.parent!.y + 20;
                const x2 = n.x;
                const y2 = n.y + 20;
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
                  className="absolute flex items-center gap-2"
                  style={{ left: n.x, top: n.y, width: COL - 8 }}
                >
                  <button
                    type="button"
                    onClick={() => t.status === "succeeded" && play(t)}
                    aria-label={`Play ${titleOf(t)}`}
                    className="shrink-0 rounded-3"
                  >
                    <Sig
                      seed={t.seed} from={t.id} size={40}
                      className={`${t.status === "succeeded" ? "" : "opacity-30 grayscale"} ${active ? "ring-2 ring-accent" : ""}`}
                    />
                  </button>
                  <Link href={`/takes/${t.id}`} className="min-w-0">
                    <span className={`block truncate font-mono text-[0.65rem] ${active && playing ? "text-accent" : "text-ink2"}`}>
                      {t.seed ?? t.id.slice(0, 6)}
                    </span>
                    <span className="block truncate font-mono text-[0.5625rem] text-ink3">
                      {t.task === "generate" ? t.model : t.task}
                    </span>
                  </Link>
                </div>
              );
            })}
          </div>

          {alone > 0 && (
            <p className="mt-4 font-mono text-[0.65rem] text-ink3">
              {alone} take{alone === 1 ? "" : "s"} with no descendants{" "}
              <Link href="/library" className="text-ink3 underline underline-offset-2 hover:text-ink2">
                are in the library
              </Link>
            </p>
          )}
        </div>
      )}
    </div>
  );
}
