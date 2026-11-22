// Closes a popover menu with its ripple running backwards, then hides it.
// CSS alone can't do this everywhere: the exit transition needs `overlay`, which only Chromium has, so in
// Firefox/LibreWolf the popover leaves the top layer at once and just vanishes. `.closing` plays the exit while the
// popover is still open; hidePopover() runs when the ripple is done.
const reduced = matchMedia("(prefers-reduced-motion: reduce)");

export function closeWithRipple(el: HTMLElement) {
  if (!el.matches(":popover-open") || el.classList.contains("closing")) return;
  if (reduced.matches) {
    el.hidePopover();
    return;
  }
  el.classList.add("closing");
  const done = () => {
    clearTimeout(timer);
    el.removeEventListener("transitionend", onEnd);
    el.hidePopover();
    el.classList.remove("closing");
  };
  const onEnd = (e: TransitionEvent) => {
    if (e.target === el && e.propertyName === "clip-path") done();
  };
  el.addEventListener("transitionend", onEnd);
  const timer = setTimeout(done, 1000); // in case transitionend never fires
}

/** Route every way of closing `el` through the ripple: its toggle buttons, Escape, and (optionally) links inside. */
export function rippleMenu(el: HTMLElement, buttons: Iterable<Element>, { links = false } = {}) {
  for (const b of buttons) {
    b.addEventListener("click", (e) => {
      if (!el.matches(":popover-open")) return; // opening stays native
      e.preventDefault(); // cancels the button's own popovertarget action
      closeWithRipple(el);
    });
  }
  document.addEventListener(
    "keydown",
    (e) => {
      if (e.key === "Escape" && el.matches(":popover-open")) {
        e.preventDefault(); // stops the native close request
        closeWithRipple(el);
      }
    },
    true,
  );
  if (links) el.querySelectorAll("a").forEach((a) => a.addEventListener("click", () => closeWithRipple(el)));
}
