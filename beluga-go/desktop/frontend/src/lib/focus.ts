// The keyboard never loses its place. A control that is used often goes away with it: an answered offer, a
// dismissed banner, a dialog that closed because its work is done. A browser then drops focus to the body, and Tab starts
// from the top; this puts it on what is nearest to where it was.

const candidates = "a[href], button, input, select, textarea, summary, [tabindex]";

/** Never where one more Enter would answer, send or delete something nobody looked at. */
const binding = ".primary, .danger, [type=submit], [data-once]";

const usable = (e: HTMLElement): boolean =>
  // visibility: hidden can't take focus either (a message's menu button until the pointer or the keyboard is there).
  e.tabIndex >= 0 && !e.matches(":disabled") && (e.checkVisibility?.({ checkVisibilityCSS: true }) ?? true) && !e.closest("[inert]");

const middle = (r: DOMRect) => [r.left + r.width / 2, r.top + r.height / 2];

/** The usable control nearest to a place, or undefined. */
function nearest(inside: ParentNode, to: DOMRect): HTMLElement | undefined {
  const [x, y] = middle(to);
  let best: HTMLElement | undefined;
  let least = Infinity;
  for (const e of inside.querySelectorAll<HTMLElement>(candidates)) {
    if (!usable(e) || e.matches(binding)) continue;
    const [ex, ey] = middle(e.getBoundingClientRect());
    const d = (ex - x) ** 2 + (ey - y) ** 2;
    if (d < least) [best, least] = [e, d];
  }
  return best;
}

/** Where the keyboard was: the control, everything around it (innermost first), and where it was drawn. */
interface Place {
  el: HTMLElement;
  above: Element[];
  rect: DOMRect;
}

const shut = (e: Element) => e instanceof HTMLDialogElement && !(e.isConnected && e.open);

/** Starts watching; returns how to stop. */
export function keepFocus(): () => void {
  let last: Place | null = null; // what has the keyboard, or had it when it went away
  const openers = new WeakMap<Element, Place>(); // what had it before a dialog took it
  let due = 0;

  function came(e: FocusEvent) {
    const el = e.target as HTMLElement;
    const dialog = el.closest("dialog");
    if (dialog && last && !dialog.contains(last.el) && !openers.has(dialog)) openers.set(dialog, last);
    const above: Element[] = [];
    for (let p = el.parentElement; p; p = p.parentElement) above.push(p);
    last = { el, above, rect: el.getBoundingClientRect() };
  }
  // Leaving on purpose (a click beside everything) is respected; being taken away, or a dialog that closes around it, is
  // not leaving.
  function left(e: FocusEvent) {
    const el = e.target as HTMLElement;
    if (e.relatedTarget || el !== last?.el) return;
    last.rect = el.getBoundingClientRect();
    queueMicrotask(() => {
      if (el === last?.el && el.isConnected && !el.matches(":disabled") && !last.above.some(shut) && document.activeElement === document.body) last = null;
    });
  }
  function next(from: Place): HTMLElement | undefined {
    // Behind a modal nothing takes the keyboard. (A dialog that is still fading out doesn't count.)
    const modal = [...document.querySelectorAll<HTMLDialogElement>("dialog[open]")].pop();
    const ok = (e: HTMLElement) => e.isConnected && usable(e) && (!modal || modal.contains(e));
    const gone = from.above.find(shut);
    const opener = gone && openers.get(gone);
    if (opener) return ok(opener.el) ? opener.el : next(opener);
    for (const p of from.above) {
      if (!p.isConnected || shut(p) || (modal && !modal.contains(p) && !p.contains(modal))) continue;
      const to = nearest(modal && p.contains(modal) ? modal : p, from.rect);
      if (to) return to;
    }
  }
  function check() {
    due = 0;
    const at = document.activeElement;
    if (!last || (at && at !== document.body)) return;
    const busy = last.el.isConnected && !last.above.some(shut);
    if (busy && usable(last.el)) return last.el.focus();
    if (busy && last.el.matches(":disabled")) return; // it comes back
    next(last)?.focus();
  }
  // A key that is held down answers one thing, not everything that comes into its way (new lines excepted).
  function held(e: KeyboardEvent) {
    if (e.key !== "Enter" || !e.repeat || e.isComposing) return;
    if (e.target instanceof HTMLTextAreaElement && e.shiftKey) return;
    e.preventDefault();
    e.stopImmediatePropagation();
  }
  const seen = new MutationObserver(() => {
    if (last && !due && (!document.activeElement || document.activeElement === document.body || document.activeElement.matches(":disabled")))
      due = requestAnimationFrame(check);
  });
  document.addEventListener("focusin", came);
  document.addEventListener("focusout", left);
  window.addEventListener("keydown", held, true);
  seen.observe(document.body, { childList: true, subtree: true, attributes: true, attributeFilter: ["disabled", "open"] });
  return () => {
    cancelAnimationFrame(due);
    seen.disconnect();
    document.removeEventListener("focusin", came);
    document.removeEventListener("focusout", left);
    window.removeEventListener("keydown", held, true);
  };
}
