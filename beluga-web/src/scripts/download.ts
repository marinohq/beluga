// The download box: guesses the system (from what the browser says by itself, nothing is asked or sent), slides the pill,
// and lets Balu's calf dive into the button. All motion is transform and opacity, once, and off under reduced motion.

interface Hints {
  userAgentData?: { platform?: string; mobile?: boolean };
}

/** The system and, on Linux, the package, as far as the browser tells. */
export function guess(ua: string, platform = ""): { os: string; format?: string } {
  const s = `${platform} ${ua}`;
  if (/android/i.test(s)) return { os: "android" };
  if (/iphone|ipad|ipod/i.test(s)) return { os: "mac" }; // no iPhone app: the likeliest computer
  if (/win/i.test(platform) || /windows/i.test(ua)) return { os: "windows" };
  if (/mac/i.test(platform) || /mac os x|macintosh/i.test(ua)) return { os: "mac" };
  if (/ubuntu|debian|mint|pop!_os|cros/i.test(s)) return { os: "linux", format: "deb" };
  if (/fedora|red hat|rhel|suse/i.test(s)) return { os: "linux", format: "rpm" };
  if (/arch|manjaro|endeavour/i.test(s.replace(/search/gi, ""))) return { os: "linux", format: "arch" };
  return { os: "linux" };
}

export function download(box: HTMLElement): void {
  const still = matchMedia("(prefers-reduced-motion: reduce)");
  const pick = (name: string, value?: string) => box.querySelector<HTMLInputElement>(`input[name="${name}"][value="${value}"]`);
  const pill = box.querySelector<HTMLElement>(".pill");
  const status = box.querySelector<HTMLElement>("[role=status]");

  const nav = navigator as Navigator & Hints;
  const g = guess(nav.userAgent, nav.userAgentData?.platform ?? nav.platform);
  const os = pick("os", g.os);
  if (os) os.checked = true;
  const format = g.format && pick(`format-${g.os}`, g.format);
  if (format) format.checked = true;

  function place(): void {
    const on = box.querySelector<HTMLElement>(".os label:has(input:checked)");
    if (!pill || !on) return;
    pill.style.transform = `translateX(${on.offsetLeft}px)`;
    pill.style.width = `${on.offsetWidth}px`;
    pill.classList.add("placed");
  }
  place();
  new ResizeObserver(place).observe(box);
  document.fonts?.ready.then(place);

  let was = [...box.querySelectorAll<HTMLInputElement>('input[name="os"]')].findIndex((i) => i.checked);
  box.addEventListener("change", (e) => {
    const i = e.target as HTMLInputElement;
    if (i.name === "os") {
      const now = [...box.querySelectorAll<HTMLInputElement>('input[name="os"]')].indexOf(i);
      place();
      slide(box.querySelector(`.p-${i.value}`), now > was ? 1 : -1);
      hop(i.parentElement?.querySelector("svg"));
      was = now;
    } else if (i.name.startsWith("format-")) {
      slide(box.querySelector(`.f-${i.value}`), 1);
    }
  });

  /** What was chosen comes in from the side it lies on, one part after the other. */
  function slide(el: Element | null, side: number): void {
    if (!el || still.matches) return;
    const parts = el.matches(".file") ? [...el.children] : [...el.querySelectorAll(".formats, .plunge, .file > .btn, .meta")];
    parts.forEach((p, n) =>
      p.animate([{ opacity: 0, transform: `translateX(${side * 28}px)` }, { opacity: 1, transform: "none" }], {
        duration: 420, delay: n * 55, easing: "cubic-bezier(0.22, 1, 0.36, 1)", fill: "backwards",
      }),
    );
  }
  function hop(el?: Element | null): void {
    if (!el || still.matches) return;
    el.animate([{ transform: "none" }, { transform: "translateY(-5px) rotate(-8deg)" }, { transform: "none" }], { duration: 420, easing: "cubic-bezier(0.3, 1.6, 0.5, 1)" });
  }

  box.querySelectorAll<HTMLElement>(".plunge").forEach((dive) => {
    const btn = dive.querySelector<HTMLElement>(".get-btn");
    let timer = 0;
    // What to do next stays under the button: the browser may show its own screen for the download, and the page
    // should still say what comes after it.
    const next = dive.closest(".file")?.querySelector<HTMLElement>(".next");
    next?.querySelector(".next-close")?.addEventListener("click", () => {
      next.hidden = true;
      btn?.focus();
    });
    btn?.addEventListener("click", () => {
      if (status) status.textContent = `Your download starts. ${next?.querySelector("p")?.textContent ?? ""}`.trim();
      if (next) {
        next.hidden = false;
        // On a small screen it may open below the fold or under the dock: bring it up just enough.
        requestAnimationFrame(() => next.scrollIntoView({ block: "nearest", behavior: still.matches ? "auto" : "smooth" }));
      }
      btn.classList.add("gone");
      clearTimeout(timer);
      timer = window.setTimeout(() => btn.classList.remove("gone"), 2600);
      if (!still.matches) plunge(dive);
    });
  });

  /** The calf leaps from the left, in an arc, and dives into the button; air comes up where it went in. */
  function plunge(dive: HTMLElement): void {
    const calf = dive.querySelector<HTMLElement>(".diver");
    if (!calf) return;
    const w = dive.offsetWidth, h = dive.offsetHeight;
    const at = (x: number, y: number, r: number, k = 1) => `translate(${x}px, ${y}px) rotate(${r}deg) scale(${k})`;
    calf.getAnimations().forEach((a) => a.cancel());
    calf.animate(
      [
        { transform: at(-30, 6, -40, 0.7), opacity: 0 },
        { transform: at(w * 0.1, -34, -30), opacity: 1, offset: 0.25, easing: "ease-out" },
        { transform: at(w * 0.4, -56, 8), opacity: 1, offset: 0.52, easing: "ease-in" },
        { transform: at(w * 0.66, -14, 58), opacity: 1, offset: 0.82 },
        { transform: at(w * 0.72, h * 0.5, 74, 0.9), opacity: 0 },
      ],
      { duration: 950 },
    );
    for (let n = 0; n < 9; n++) {
      const b = document.createElement("i");
      b.className = "drop";
      dive.append(b);
      const x = w * 0.72 + 26, dx = (Math.random() - 0.5) * 110, up = 26 + Math.random() * 46, k = 0.5 + Math.random();
      b.animate(
        [
          { transform: `translate(${x}px, 4px) scale(0)`, opacity: 1 },
          { transform: `translate(${x + dx * 0.7}px, ${-up}px) scale(${k})`, opacity: 1, offset: 0.45, easing: "ease-in" },
          { transform: `translate(${x + dx}px, 6px) scale(${k * 0.6})`, opacity: 0 },
        ],
        { duration: 720 + Math.random() * 260, delay: 780, easing: "ease-out", fill: "backwards" },
      ).onfinish = () => b.remove();
    }
    dive.querySelector(".get-btn")?.animate(
      [{ transform: "none" }, { transform: "translateY(4px) scale(1.02, 0.95)" }, { transform: "translateY(-2px) scale(0.99, 1.02)" }, { transform: "none" }],
      { duration: 460, delay: 800, easing: "ease-out" },
    );
  }
}
