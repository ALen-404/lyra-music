"use client";

import { useEffect, useRef, useState } from "react";
import { Pencil } from "lucide-react";

/**
 * A title you can rename in place.
 *
 * In place rather than in a dialog because the thing being named is right
 * there, and because the common case is fixing one word. Escape abandons,
 * Enter and blur commit, and an unchanged value does not hit the network.
 */
export function Rename({
  value,
  placeholder,
  onSave,
  className = "",
}: {
  /** The current name, or empty when the take has never been named. */
  value: string;
  /** What is shown when there is no name — the prompt, usually. */
  placeholder: string;
  onSave: (name: string) => Promise<void>;
  className?: string;
}) {
  const [editing, setEditing] = useState(false);
  const [draft, setDraft] = useState(value);
  const inputRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    if (!editing) setDraft(value);
  }, [value, editing]);

  useEffect(() => {
    if (editing) inputRef.current?.select();
  }, [editing]);

  function commit() {
    setEditing(false);
    if (draft.trim() === value.trim()) return;
    void onSave(draft);
  }

  if (editing) {
    return (
      <input
        ref={inputRef}
        value={draft}
        autoFocus
        onChange={(e) => setDraft(e.target.value)}
        onBlur={commit}
        onKeyDown={(e) => {
          if (e.key === "Enter") { e.preventDefault(); commit(); }
          if (e.key === "Escape") { e.preventDefault(); setDraft(value); setEditing(false); }
        }}
        placeholder={placeholder}
        aria-label="Name"
        maxLength={120}
        className={`w-full rounded-2 border border-[var(--edge)] bg-s1 px-2 py-1 outline-none ${className}`}
      />
    );
  }

  return (
    <button
      type="button"
      onClick={() => setEditing(true)}
      title="Rename"
      className={`group flex w-full items-start gap-2 rounded-2 text-left ${className}`}
    >
      <span className={value ? "" : "text-ink2"}>{value || placeholder}</span>
      <Pencil
        size={14}
        className="mt-[0.35em] shrink-0 text-ink3 opacity-0 transition-opacity duration-[var(--m-1)] ease-[var(--ease-out)] group-hover:opacity-100 group-focus-visible:opacity-100"
      />
    </button>
  );
}
