// Motion that CSS alone can't do: keeping a closed <dialog> in the page while it fades out
// (assets/brand/design-system.md "Motion").

/** The exit time, --belu-motion-fast. */
const FAST = 120;

export function reducedMotion(): boolean {
  return document.documentElement.dataset.motion === "reduce" || !!window.matchMedia?.("(prefers-reduced-motion: reduce)").matches;
}

/**
 * Calls fn once the exit animation is over; at once under reduced motion. The dialog itself is closed already, so the
 * page behind it takes focus and keys without waiting. Returns a cancel function.
 */
export function afterExit(fn: () => void): () => void {
  if (reducedMotion()) {
    fn();
    return () => {};
  }
  const t = setTimeout(fn, FAST);
  return () => clearTimeout(t);
}

/**
 * For a small mark that changed in place (a delivery state, your reaction): it grows in, once. As a local Svelte
 * transition it doesn't play when the conversation around it is drawn, so history stays still.
 */
export function pop(_: Element): { duration: number; css: (t: number) => string } {
  return { duration: reducedMotion() ? 0 : 180, css: (t) => `opacity: ${t}; transform: scale(${0.6 + 0.4 * t})` };
}

/** The height of a list's content, whatever is around it. */
export function span(list: HTMLElement | undefined): number {
  const [a, b] = [list?.firstElementChild, list?.lastElementChild] as [HTMLElement | null, HTMLElement | null];
  return a && b ? b.offsetTop + b.offsetHeight - a.offsetTop : 0;
}

/** Slides a list up by what it just grew, as one layer (transform only), instead of jumping. */
export function pushUp(list: HTMLElement, grown: number): void {
  if (reducedMotion() || !list.animate) return;
  list.animate([{ transform: `translateY(${grown}px)` }, { transform: "none" }], { duration: 180, easing: "cubic-bezier(0.2, 0, 0, 1)" });
}
