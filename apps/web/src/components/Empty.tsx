/**
 * An empty state that says what belongs here and how to put something in it.
 */
export function Empty({
  icon, title, body, action,
}: {
  icon: React.ReactNode;
  title: string;
  body: string;
  action?: React.ReactNode;
}) {
  return (
    <div className="empty flex flex-col items-center">
      <span className="grid size-10 place-items-center rounded-full bg-s2 text-ink3">{icon}</span>
      <p className="mt-4 text-[0.9375rem]">{title}</p>
      <p className="mt-1.5 max-w-sm text-[0.8125rem] leading-relaxed text-ink3">{body}</p>
      {action && <div className="mt-5">{action}</div>}
    </div>
  );
}

/** A row-shaped skeleton, sized to what it replaces so nothing jumps. */
export function RowSkeleton() {
  return (
    <div className="flex animate-pulse items-center gap-3 px-2.5 py-2">
      <div className="size-10 shrink-0 rounded-3 bg-s2" />
      <div className="flex-1 space-y-2">
        <div className="h-2.5 w-2/5 rounded-1 bg-s2" />
        <div className="h-2 w-1/4 rounded-1 bg-s2" />
      </div>
    </div>
  );
}
