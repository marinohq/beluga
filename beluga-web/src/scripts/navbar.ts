// The bar at the top and the dock on small screens: which section is being read, the calf in the bar, and getting out of the
// way. Positions are read only when something changed; everything moves by transform.
import type { Calf } from "./calf";

export function navbar(nav: HTMLElement, dock: HTMLElement, calf: Calf | null): void {
  const still = matchMedia("(prefers-reduced-motion: reduce)");
  const bar = nav.querySelector<HTMLElement>(".links")!;
  const links = [...bar.querySelectorAll<HTMLAnchorElement>("a")];
  const swell = bar.querySelector<HTMLElement>(".swell")!;
  const mini = bar.querySelector<HTMLElement>(".lane-calf")!;
  const blob = dock.querySelector<HTMLElement>(".blob")!;
  const docked = [...dock.querySelectorAll<HTMLAnchorElement>("a")];

  // Which section the middle of the window is in. The first screen counts as "Get it" in the dock and as nothing in the bar.
  const ids = [...new Set([...links, ...docked].map((a) => a.getAttribute("href")!).filter((h) => h.startsWith("#")))];
  const sections = ids.map((h) => (h === "#download" ? document.querySelector(".surface") : document.querySelector(h))).filter((s) => s !== null);
  let here = "";
  const spy = new IntersectionObserver(
    (entries) => {
      for (const e of entries) {
        const id = e.target.classList.contains("surface") ? "#download" : `#${e.target.id}`;
        if (e.isIntersecting) here = id;
        else if (here === id) here = "";
      }
      mark();
    },
    { rootMargin: "-45% 0px -54%" },
  );
  sections.forEach((s) => spy.observe(s));

  function mark(): void {
    for (const a of [...links, ...docked]) {
      if (a.getAttribute("href") === here) a.setAttribute("aria-current", "location");
      else a.removeAttribute("aria-current");
    }
    const a = links.find((x) => x.ariaCurrent);
    swell.style.opacity = a ? "1" : "0";
    if (a?.offsetWidth) {
      // Sized by width, not scaled (a scaled wave is stretched), in whole waves so both ends match, centred on the link.
      const w = Math.max(20, Math.floor((a.offsetWidth - 20) / 20) * 20);
      swell.style.width = `${w}px`;
      swell.style.transform = `translateX(${a.offsetLeft + (a.offsetWidth - w) / 2}px)`;
    }
    const d = docked.find((x) => x.ariaCurrent);
    blob.style.opacity = d ? "1" : "0";
    if (d?.offsetWidth) (blob.style.width = `${d.offsetWidth}px`), (blob.style.transform = `translateX(${d.offsetLeft}px)`);
  }
  new ResizeObserver(mark).observe(bar);
  new ResizeObserver(mark).observe(dock);
  document.fonts?.ready.then(mark);

  // One calf: pointing into the bar calls it up from the water, leaving lets it go from there.
  let at: number | null = null;
  function swim(a: HTMLElement): void {
    const x = a.offsetLeft + a.offsetWidth / 2;
    if (at === x) return;
    if (at === null) {
      mini.style.transition = "none"; // it comes up here, not across the bar
      mini.style.transform = `translateX(${x}px)`;
      void mini.offsetWidth;
      mini.style.transition = "";
    } else {
      mini.style.setProperty("--side", x < at ? "-1" : "1");
      if (!still.matches) wake(at, x);
    }
    mini.style.transform = `translateX(${x}px)`;
    mini.classList.add("up");
    at = x;
    const r = a.getBoundingClientRect();
    calf?.call(r.left + r.width / 2);
  }
  function dive(): void {
    if (at === null) return;
    mini.classList.remove("up");
    calf?.release(bar.getBoundingClientRect().left + at);
    at = null;
  }
  function wake(from: number, to: number): void {
    for (let i = 0; i < 4; i++) {
      const b = document.createElement("i");
      b.className = "air";
      b.style.left = `${from + ((to - from) * i) / 4}px`;
      bar.append(b);
      b.animate([{ opacity: 0.8, transform: "scale(0.6)" }, { opacity: 0, transform: "translateY(-22px)" }], { duration: 650, delay: i * 95, fill: "backwards" }).onfinish = () => b.remove();
    }
  }
  for (const a of links) {
    a.addEventListener("pointerenter", (e) => e.pointerType !== "touch" && swim(a));
    a.addEventListener("focus", () => a.matches(":focus-visible") && swim(a));
    a.addEventListener("blur", dive);
  }
  bar.addEventListener("pointerleave", () => !bar.querySelector("a:focus-visible") && dive());

  // Getting out of the way, and the download that comes along.
  const get = document.querySelector(".get");
  if (get) new IntersectionObserver(([e]) => nav.classList.toggle("past", !e.isIntersecting && e.boundingClientRect.bottom < 0)).observe(get);
  let y = scrollY, queued = false;
  addEventListener("scroll", () => {
    if (queued) return;
    queued = true;
    requestAnimationFrame(() => {
      queued = false;
      const dy = scrollY - y;
      if (Math.abs(dy) < 8 && scrollY > 80) return;
      nav.classList.toggle("away", dy > 0 && scrollY > innerHeight * 0.6 && at === null);
      y = scrollY;
    });
  }, { passive: true });
  addEventListener("pointermove", (e) => e.pointerType !== "touch" && e.clientY < 48 && nav.classList.remove("away"), { passive: true });
}
