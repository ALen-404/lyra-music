/**
 * Keyboard focus, which this app declared and then never managed.
 *
 * Every page heading carries `tabIndex={-1}` — the intent was clearly to move
 * focus there on navigation — and nothing ever called `.focus()`. The palette
 * declared `role="dialog" aria-modal="true"` over a page that was neither
 * `inert` nor hidden, so Tab walked straight out of it into the rail behind,
 * and closing it dropped focus on `<body>`: the next Tab started again from the
 * top of a two-hundred-row library.
 */

const FOCUSABLE = [
  "a[href]",
  "button:not([disabled])",
  "input:not([disabled])",
  "select:not([disabled])",
  "textarea:not([disabled])",
  '[tabindex]:not([tabindex="-1"])',
].join(",");

export function focusableWithin(root: HTMLElement): HTMLElement[] {
  return Array.from(root.querySelectorAll<HTMLElement>(FOCUSABLE)).filter(
    (el) => el.offsetParent !== null || el === document.activeElement,
  );
}

/**
 * Keeps Tab inside `root` until it is released, and puts focus back where it
 * was when the dialog opened.
 *
 * Returns the release function. Safe to call when `root` is null — the caller
 * is usually inside an effect that runs before the ref is attached.
 */
export function trapFocus(root: HTMLElement | null): () => void {
  if (!root) return () => {};

  const previous = document.activeElement as HTMLElement | null;
  const first = focusableWithin(root)[0];
  // The dialog itself when it holds nothing focusable yet, so the announcement
  // is at least in the right place.
  (first ?? root).focus();

  const onKey = (e: KeyboardEvent) => {
    if (e.key !== "Tab") return;
    const items = focusableWithin(root);
    if (items.length === 0) {
      e.preventDefault();
      return;
    }
    const edge = e.shiftKey ? items[0] : items[items.length - 1];
    if (document.activeElement === edge || !root.contains(document.activeElement)) {
      e.preventDefault();
      (e.shiftKey ? items[items.length - 1] : items[0]).focus();
    }
  };

  document.addEventListener("keydown", onKey, true);
  return () => {
    document.removeEventListener("keydown", onKey, true);
    // Only if it is still in the document; a dialog that navigated away has
    // nothing sensible to restore to and the route change handles it.
    if (previous && document.contains(previous)) previous.focus();
  };
}
