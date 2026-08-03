"use client";

import { useRef, useState } from "react";
import { useRouter } from "next/navigation";
import { Upload } from "lucide-react";
import { useStore } from "@/lib/store";
import { useToast } from "@/components/shell/Toasts";

const ACCEPT = ".wav,.mp3,.flac,.ogg,.opus,.m4a,.aac,audio/*";

/**
 * Bring in a file you already have.
 *
 * Every repair workflow in every comparable tool starts here — the demo a
 * client already approved, the track to extend, the recording to cover — and
 * until now nothing in this product accepted an audio file at all. Every verb
 * that acts on audio could only act on a take Lyra generated itself, which
 * excluded the case that matters most: the audio you care about already exists.
 *
 * It lands as a take, so the next thing to do is whatever you would do to a
 * take. That is why this hands off to the take page rather than presenting a
 * menu of verbs itself: the take page already is that menu.
 */
export function Import({ className = "" }: { className?: string }) {
  const { importFile } = useStore();
  const toast = useToast();
  const router = useRouter();
  const input = useRef<HTMLInputElement>(null);
  const [busy, setBusy] = useState(false);
  const [over, setOver] = useState(false);

  async function take(file: File | undefined) {
    if (!file || busy) return;
    setBusy(true);
    try {
      const imported = await importFile(file);
      toast.ok(`Imported ${file.name}.`, { href: `/takes/${imported.id}`, label: "Open" });
      router.push(`/takes/${imported.id}`);
    } catch (err) {
      toast.bad(err instanceof Error ? err.message : "could not import that file");
    } finally {
      setBusy(false);
      if (input.current) input.current.value = "";
    }
  }

  return (
    <div
      // Drop anywhere on the control, not only on a small target. Someone
      // arriving with a file is already holding it.
      onDragOver={(e) => { e.preventDefault(); setOver(true); }}
      onDragLeave={() => setOver(false)}
      onDrop={(e) => {
        e.preventDefault();
        setOver(false);
        void take(e.dataTransfer.files?.[0]);
      }}
      data-over={over}
      className={`rounded-3 transition-colors duration-[var(--m-1)] ease-[var(--ease-out)] data-[over=true]:bg-s2 ${className}`}
    >
      <input
        ref={input}
        type="file"
        accept={ACCEPT}
        className="sr-only"
        onChange={(e) => void take(e.target.files?.[0])}
      />
      <button
        type="button"
        className="btn btn-sm w-full"
        disabled={busy}
        onClick={() => input.current?.click()}
        title="Bring in audio you already have — it becomes a take you can extend, redo part of, or cover"
      >
        <Upload size={13} />
        {busy ? "Importing…" : over ? "Drop it" : "Import audio"}
      </button>
    </div>
  );
}
