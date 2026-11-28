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
