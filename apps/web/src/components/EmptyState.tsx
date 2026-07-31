"use client";

/**
 * An empty state that says what belongs here and how to put something in it.
 *
 * The version this replaces was one grey sentence — which tells a newcomer
 * nothing about whether the screen is working, broken, or waiting for them.
 */
export function EmptyState({
  icon,
  title,
  body,
  action,
}: {
  icon: React.ReactNode;
  title: string;
  body: string;
  action?: { label: string; onClick: () => void };
}) {
  return (
    <div className="flex flex-col items-center rounded-xl border border-dashed border-ink-800 px-6 py-14 text-center">
      <span className="grid size-10 place-items-center rounded-full bg-ink-900 text-ink-500">
        {icon}
      </span>
      <p className="mt-4 text-[0.9375rem] text-ink-100">{title}</p>
      <p className="mt-1.5 max-w-sm text-[0.8125rem] leading-relaxed text-ink-500">{body}</p>
      {action && (
        <button
          type="button"
          onClick={action.onClick}
          className="mt-5 rounded bg-gen-500 px-4 py-2 text-[0.8125rem] font-medium text-ink-950 transition hover:bg-gen-400 active:scale-[0.98]"
        >
          {action.label}
        </button>
      )}
    </div>
  );
}

/**
 * A take-shaped skeleton, sized to the row it replaces so the layout does not
 * jump when real content arrives.
 */
export function TakeSkeleton() {
  return (
    <div className="animate-pulse rounded-lg border border-ink-800 bg-ink-900 p-3">
      <div className="flex items-center gap-3">
        <div className="h-2.5 w-6 rounded bg-ink-800" />
        <div className="h-2.5 w-24 rounded bg-ink-800" />
      </div>
      <div className="mt-3 flex items-center gap-3">
        <div className="size-9 shrink-0 rounded-full bg-ink-800" />
        <div className="h-12 flex-1 rounded bg-ink-850" />
      </div>
    </div>
  );
}
