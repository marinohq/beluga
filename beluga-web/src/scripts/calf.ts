// Balu's calf follows you down: the cursor, or on a touch screen a place at the side and where you last tapped. It lives in
// page coordinates, so scrolling leaves it behind and it swims after, though never up to the top edge of the window, where
// the bars are. No work while it rests, none under reduced motion.

export interface Calf {
  /** It swims up towards this place at the top edge of the window and stays out of sight, until let go from there. */
  call(x: number): void;
  release(x: number): void;
}

export function followMe(pod: HTMLElement): Calf | null {
  const calf = pod.querySelector<HTMLElement>(".calf");
  const reduced = matchMedia("(prefers-reduced-motion: reduce)");
  if (!calf) return null;

  const REST = 84; // how far behind the cursor it stays, so it never lies under what you point at
  // Its place at the side. In a small window the words fill the width: there it keeps to the very edge.
  const sideX = () => (innerWidth < 768 ? innerWidth - 22 : innerWidth * 0.84);
  // Where to, in the window. Until the cursor moves (or on a touch screen): the right-hand side.
  let tx = sideX(), ty = innerHeight * 0.5, pointing = false;
  let x = tx, y = scrollY + ty; // it starts where it rests and fades in there
  let vx = 0, vy = 0, side = 1, wag = 0;
  let raf = 0, last = 0, breath = 0, next = 0, called = false;

  const air = Array.from({ length: 8 }, () => {
    const b = document.createElement("i");
    b.className = "air";
    pod.append(b);
    return b;
  });
  function bubble(): void {
    const b = air[next++ % air.length];
    const s = 0.5 + Math.random() * 0.9;
    const at = (dy: number, k: number) => `translate(${x - side * 26 + (Math.random() - 0.5) * 8}px, ${y + dy}px) scale(${k})`;
    b.animate([{ transform: at(-6, s * 0.6), opacity: 0.9 }, { transform: at(-70 - Math.random() * 40, s), opacity: 0 }], {
      duration: 1300 + Math.random() * 500,
      easing: "ease-out",
    });
  }

  function frame(now: number): void {
    const dt = Math.min(0.04, (now - last) / 1000 || 0.016);
    last = now;
    // Scrolling leaves it behind, but only so far: it stays in the middle of the window, below the bar and the
    // browser's own bar above it, and above the dock. Only where it's going (the cursor) can take it higher or lower.
    if (!called) {
      const top = scrollY + Math.min(ty, innerHeight * 0.35), bottom = scrollY + Math.max(ty, innerHeight * 0.8);
      const was = y;
      y = Math.max(top, Math.min(bottom, y));
      // Held in by the window, it swims along instead of being dragged flat: the push becomes its speed, so it tilts,
      // wags and breathes the way the window goes.
      if (y !== was) {
        const push = Math.max(-620, Math.min(620, (y - was) / dt));
        vy += (push - vy) * (1 - Math.exp(-dt * 12));
      }
    }

    let dx = tx - x, dy = ty + scrollY - y;
    const far = Math.hypot(dx, dy);
    const stop = pointing ? REST : 12;
    const go = Math.max(0, far - stop);
    if (far > 1) (dx /= far), (dy /= far);
    const speed = Math.min(620, go * 2.4);
    const ease = 1 - Math.exp(-dt * 4.5);
    vx += (dx * speed - vx) * ease;
    vy += (dy * speed - vy) * ease;
    x += vx * dt;
    y += vy * dt;

    const v = Math.hypot(vx, vy);
    if (Math.abs(vx) > 24) side = vx > 0 ? 1 : -1; // not at every little drift
    wag += dt * (3 + v / 45);
    const nose = Math.max(-38, Math.min(38, (Math.atan2(vy, Math.abs(vx) + 60) * 180) / Math.PI));
    const roll = Math.sin(wag) * Math.min(7, v / 40);
    calf!.style.transform = `translate(${x.toFixed(1)}px, ${y.toFixed(1)}px) scaleX(${side}) rotate(${(nose + roll).toFixed(1)}deg)`;

    if (v > 130 && (breath += dt) > 0.22) (breath = 0), bubble();
    pod.classList.toggle("swims", v > 45);
    raf = v > 4 || go > 4 ? requestAnimationFrame(frame) : 0;
  }
  function wake(): void {
    if (reduced.matches || raf) return;
    pod.classList.add("awake");
    last = performance.now();
    raf = requestAnimationFrame(frame);
  }

  addEventListener("pointermove", (e) => {
    if (e.pointerType === "touch" || called) return; // touch: that is scrolling
    (tx = e.clientX), (ty = e.clientY), (pointing = true);
    wake();
  }, { passive: true });
  addEventListener("click", (e) => {
    if (called || !matchMedia("(hover: none)").matches || !e.clientX) return;
    (tx = e.clientX), (ty = e.clientY), (pointing = true);
    wake();
  });
  addEventListener("scroll", () => {
    // On a touch screen it goes back to the side: the last tap has nothing to do with what is read now.
    if (matchMedia("(hover: none)").matches) (tx = sideX()), (ty = innerHeight * 0.5), (pointing = false);
    wake();
  }, { passive: true });
  addEventListener("resize", () => {
    if (!pointing) (tx = sideX()), (ty = innerHeight * 0.5);
    wake();
  });
  wake();

  return {
    call(at) {
      called = true;
      pod.classList.add("called");
      (tx = at), (ty = -110), (pointing = false);
      wake();
    },
    release(at) {
      if (!called) return;
      called = false;
      pod.classList.remove("called");
      (x = at), (y = scrollY - 30), (vx = 0), (vy = 160);
      wake();
    },
  };
}
