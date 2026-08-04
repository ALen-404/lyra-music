"use client";

import { RefreshCw, ServerCrash } from "lucide-react";
import { API_URL } from "@/lib/api";
import { useStore } from "@/lib/store";

/**
 * Shown above every route when the API cannot be reached.
 *
 * Without it, the store caught the failure into `error`, left `takes` empty,
 * and only the Create page ever read it — so Library rendered its fully
 * designed "Nothing here yet — every take you generate lands here with its
 * seed, its recipe...", History said it had nothing to show, and Settings said "No
 * providers are registered". A self-hoster who had just restarted the stack had
 * every reason to conclude the volume was wiped.
 */
export function Offline() {
  const { error, reload } = useStore();
  if (!error) return null;

  return (
    <div className="strip !text-bad" style={{ background: "rgba(248,113,113,0.08)", borderColor: "rgba(248,113,113,0.2)" }}>
      <ServerCrash size={15} className="shrink-0" />
      <span className="min-w-0 flex-1">
        Cannot reach the API at <code className="pick font-mono">{API_URL}</code>.
        Nothing is lost — this screen just cannot read it. <span className="text-ink3">{error}</span>
      </span>
      <button type="button" onClick={reload} className="btn btn-sm shrink-0">
        <RefreshCw size={13} /> Try again
      </button>
    </div>
  );
}
