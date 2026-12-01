// Contrast where text is really drawn: every text run and icon in view, against the pixels behind it.
import type { Page } from "@playwright/test";

interface Run {
  what: string;
  color: string;
  alpha: number;
  need: number;
  x: number;
  y: number;
  w: number;
  h: number;
}
export interface Failure {
  what: string;
  got: number;
  need: number;
  fg: string;
  bg: string;
}

/** Everything with text or an icon that a person can see now. Disabled controls are exempt (WCAG 1.4.3). */
function collect(): Run[] {
  const runs: Run[] = [];
  const add = (el: Element, rects: Iterable<DOMRect>, text: string, color: string, need?: number) => {
    if (el.closest(":disabled, [aria-hidden='true'] .theme-mini, .sr")) return;
    const s = getComputedStyle(el);
    if (!el.checkVisibility({ checkVisibilityCSS: true })) return;
    let alpha = 1;
    for (let e: Element | null = el; e; e = e.parentElement) alpha *= Number(getComputedStyle(e).opacity);
    const size = parseFloat(s.fontSize);
    const large = size >= 24 || (size >= 18.66 && Number(s.fontWeight) >= 700);
    for (const r of rects) {
      // Cut off by scrolling boxes; then it must be on top in its middle.
      let [l, t, right, b] = [r.left, r.top, r.right, r.bottom];
      for (let e: Element | null = el; e; e = e.parentElement) {
        if (getComputedStyle(e).overflow === "visible" && e !== document.documentElement) continue;
        const c = e === document.documentElement ? new DOMRect(0, 0, innerWidth, innerHeight) : e.getBoundingClientRect();
        [l, t, right, b] = [Math.max(l, c.left), Math.max(t, c.top), Math.min(right, c.right), Math.min(b, c.bottom)];
      }
      // Whole pixels, without the outermost rows: no glyph reaches them, and they blend with what is next to the box.
      const [x, y, w, h] = [Math.ceil(l) + 1, Math.ceil(t) + 2, Math.floor(right) - Math.ceil(l) - 2, Math.floor(b) - Math.ceil(t) - 4];
      if (w < 2 || h < 2) continue;
      const top = document.elementFromPoint(x + w / 2, y + h / 2);
      // An overlay that lets the pointer through may lie on top; what it covers counts as covered.
      if (!top || !(el === top || el.contains(top) || top.contains(el))) continue;
      const cls = `${el.tagName.toLowerCase()}${[...el.classList].filter((c) => !c.startsWith("svelte")).map((c) => "." + c).join("")}`;
      const up = el.parentElement ? `${el.parentElement.tagName.toLowerCase()}${[...el.parentElement.classList].map((c) => "." + c).join("")} > ` : "";
      runs.push({ what: `${up}${cls} "${text.trim().slice(0, 30)}"`, color, alpha, need: need ?? (large ? 3 : 4.5), x, y, w, h });
    }
  };
  const walk = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
  for (let n = walk.nextNode(); n; n = walk.nextNode()) {
    if (!n.textContent!.trim() || !n.parentElement) continue;
    const range = document.createRange();
    range.selectNodeContents(n);
    add(n.parentElement, range.getClientRects(), n.textContent!, getComputedStyle(n.parentElement).color);
  }
  for (const f of document.querySelectorAll<HTMLInputElement | HTMLTextAreaElement>("input:not([type=radio], [type=checkbox], [type=color]), textarea, select")) {
    const empty = !f.value;
    const [b, c] = [f.getBoundingClientRect(), getComputedStyle(f)];
    const inner = new DOMRect(b.x + parseFloat(c.paddingLeft), b.y + parseFloat(c.paddingTop), b.width - parseFloat(c.paddingLeft) * 2, b.height - parseFloat(c.paddingTop) * 2);
    add(f, [inner], f.value || f.placeholder || "", getComputedStyle(f, empty ? "::placeholder" : null).color);
  }
  for (const i of document.querySelectorAll(".icon")) add(i, [i.getBoundingClientRect()], "icon", getComputedStyle(i).color, 3);
  return runs;
}

/** What can't be read on the page as it is now; [hovered]: as if the pointer were on everything at once. */
export async function unreadable(page: Page, blank: Page, hovered = false): Promise<{ runs: number; failures: Failure[] }> {
  await page.evaluate((hov) => {
    const sheet = new CSSStyleSheet();
    let css = "*, *::before, *::after, *::backdrop { transition: none !important; animation: none !important; caret-color: transparent !important; }";
    if (hov) {
      const rules = (list: CSSRuleList): string =>
        [...list]
          .map((r) => {
            if (r instanceof CSSStyleRule) return r.selectorText.includes(":hover") ? `${r.selectorText.replaceAll(":hover", ":not(.nope)")} { ${r.style.cssText} }` : "";
            return "";
          })
          .join("\n");
      for (const s of document.styleSheets) css += rules(s.cssRules);
    }
    sheet.replaceSync(css);
    document.adoptedStyleSheets = [sheet];
  }, hovered);
  const runs = await page.evaluate(collect);
  await page.evaluate(() => {
    const hide = new CSSStyleSheet();
    hide.replaceSync("*, *::placeholder { color: transparent !important; -webkit-text-fill-color: transparent !important; } .icon { visibility: hidden !important; } .icon-mask { background: none !important; }");
    document.adoptedStyleSheets = [...document.adoptedStyleSheets, hide];
  });
  const png = (await page.screenshot({ caret: "initial", animations: "allow", scale: "css" })).toString("base64");
  await page.evaluate(() => (document.adoptedStyleSheets = []));
  const failures = await blank.evaluate(
    async ({ png, runs }) => {
      const img = new Image();
      img.src = "data:image/png;base64," + png;
      await img.decode();
      const c = document.createElement("canvas");
      [c.width, c.height] = [img.width, img.height];
      const ctx = c.getContext("2d", { willReadFrequently: true })!;
      ctx.drawImage(img, 0, 0);
      // Any CSS colour (color-mix too) as sRGB bytes.
      const dot = document.createElement("canvas").getContext("2d", { willReadFrequently: true })!;
      const bytes = (color: string) => {
        dot.clearRect(0, 0, 1, 1);
        dot.fillStyle = color;
        dot.fillRect(0, 0, 1, 1);
        return dot.getImageData(0, 0, 1, 1).data;
      };
      const lin = Array.from({ length: 256 }, (_, i) => (i / 255 <= 0.03928 ? i / 255 / 12.92 : ((i / 255 + 0.055) / 1.055) ** 2.4));
      const lum = (r: number, g: number, b: number) => 0.2126 * lin[r] + 0.7152 * lin[g] + 0.0722 * lin[b];
      const out: { what: string; got: number; need: number; fg: string; bg: string }[] = [];
      for (const r of runs) {
        const f = bytes(r.color);
        const a = (f[3] / 255) * r.alpha;
        const d = ctx.getImageData(r.x, r.y, r.w, r.h).data;
        let worst = 99;
        let bg = "";
        let seen = -1;
        for (let i = 0; i < d.length; i += 4) {
          const key = (d[i] << 16) | (d[i + 1] << 8) | d[i + 2];
          if (key === seen) continue;
          seen = key;
          const mix = (n: number) => Math.round(f[n] * a + d[i + n] * (1 - a));
          const [x, y] = [lum(mix(0), mix(1), mix(2)), lum(d[i], d[i + 1], d[i + 2])];
          const got = (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05);
          if (got < worst) [worst, bg] = [got, "#" + key.toString(16).padStart(6, "0")];
        }
        // Rounding to whole screen pixels may cost a hundredth.
        if (worst < r.need - 0.02) out.push({ what: r.what, got: Math.round(worst * 100) / 100, need: r.need, fg: r.color, bg });
      }
      return out;
    },
    { png, runs },
  );
  return { runs: runs.length, failures };
}
