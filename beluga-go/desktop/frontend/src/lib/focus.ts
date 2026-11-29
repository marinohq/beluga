// The keyboard never loses its place (QA T9). A control that is used often goes away with it: an answered offer, a
// dismissed banner, a dialog that closed because its work is done. A browser then drops focus to the body, and Tab starts
// from the top; this puts it on what is nearest to where it was.

const candidates = "a[href], button, input, select, textarea, summary, [tabindex]";

const usable = (e: HTMLElement): boolean =>
  e.tabIndex >= 0 && !e.matches(":disabled") && (e.checkVisibility?.() ?? true) && !e.closest("[inert]");

const middle = (r: DOMRect) => [r.left + r.width / 2, r.top + r.height / 2];

/** The usable control nearest to a place, or undefined. */
function nearest(inside: ParentNode, to: DOMRect): HTMLElement | undefined {
  const [x, y] = middle(to);
  let best: HTMLElement | undefined;
  let least = Infinity;
  for (const e of inside.querySelectorAll<HTMLElement>(candidates)) {
    if (!usable(e)) continue;
    const [ex, ey] = middle(e.getBoundingClientRect());
    const d = (ex - x) ** 2 + (ey - y) ** 2;
    if (d < least) [best, least] = [e, d];
  }
  return best;
}

/** Starts watching; returns how to stop. */
export function keepFocus(): () => void {
  let last: HTMLElement | null = null; // what has the keyboard, or had it when it went away
  let above: Element[] = []; // everything around it, innermost first
  let rect = new DOMRect();
  let opener: HTMLElement | null = null; // what had it before a dialog took it
  let due = 0;

  function came(e: FocusEvent) {
    const el = e.target as HTMLElement;
    const dialog = el.closest("dialog");
    if (dialog && last && !dialog.contains(last) && !last.closest("dialog")) opener = last;
    if (!dialog) opener = null;
    last = el;
    above = [];
    for (let p = el.parentElement; p; p = p.parentElement) above.push(p);
    rect = el.getBoundingClientRect();
  }
  // Leaving on purpose (a click beside everything) is respected; being taken away is not leaving.
  function left(e: FocusEvent) {
    const el = e.target as HTMLElement;
    if (e.relatedTarget) return;
    rect = el.getBoundingClientRect();
    queueMicrotask(() => {
      if (el === last && el.isConnected && !el.matches(":disabled") && document.activeElement === document.body) last = null;
    });
  }
  function check() {
    due = 0;
    const at = document.activeElement;
    if (!last || (at && at !== document.body)) return;
    if (last.isConnected && usable(last)) return last.focus(); // busy for a moment
    if (last.isConnected && last.matches(":disabled")) return; // still busy
    // A dialog that is still fading out doesn't count.
    const modal = [...document.querySelectorAll<HTMLDialogElement>("dialog[open]")].pop();
    const gone = above.some((p) => p instanceof HTMLDialogElement && !(p.isConnected && p.open));
    if (gone && !modal && opener?.isConnected && usable(opener)) return opener.focus();
    for (const p of above) {
      if (!p.isConnected || (p instanceof HTMLDialogElement && !p.open)) continue;
      if (modal && !modal.contains(p) && !p.contains(modal)) continue;
      const to = nearest(modal && p.contains(modal) ? modal : p, rect);
      if (to) return to.focus();
    }
  }
  const seen = new MutationObserver(() => {
    if (last && !due && (!document.activeElement || document.activeElement === document.body || document.activeElement.matches(":disabled")))
      due = requestAnimationFrame(check);
  });
  document.addEventListener("focusin", came);
  document.addEventListener("focusout", left);
  seen.observe(document.body, { childList: true, subtree: true, attributes: true, attributeFilter: ["disabled"] });
  return () => {
    cancelAnimationFrame(due);
    seen.disconnect();
    document.removeEventListener("focusin", came);
    document.removeEventListener("focusout", left);
  };
}
