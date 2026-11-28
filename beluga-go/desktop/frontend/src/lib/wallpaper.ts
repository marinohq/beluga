// Chat wallpapers (assets/brand/wallpapers, rules in its README): one seamless tile, coloured from the theme and set as
// a background image. The browser caches the tile's bitmap, so scrolling costs nothing extra.
import { contrast, type Theme } from "./themes";

export interface Wallpaper {
  id: string;
  label: string;
  svg: string;
}

const labels: Record<string, string> = {
  bubbles: "Bubbles",
  carved: "Block print",
  chart: "Drafting paper",
  depths: "Depths",
  signals: "Signals",
  waves: "Waves",
};

export const wallpapers: Wallpaper[] = Object.entries(
  import.meta.glob<string>("../../../../../assets/brand/wallpapers/*.svg", { eager: true, query: "?raw", import: "default" }),
)
  .map(([file, svg]) => ({ id: file.replace(/^.*\/|\.svg$/g, ""), svg }))
  .map((w) => ({ ...w, label: labels[w.id] ?? w.id }))
  .sort((a, b) => a.id.localeCompare(b.id, "en"));

function mix(a: string, b: string, t: number): string {
  const [x, y] = [a, b].map((h) => parseInt(h.slice(1), 16));
  const ch = (s: number) => Math.round(((x >> s) & 255) * (1 - t) + ((y >> s) & 255) * t);
  return "#" + ((1 << 24) | (ch(16) << 16) | (ch(8) << 8) | ch(0)).toString(16).slice(1);
}

/** The accent mixed into the background until it just shows: 1.16:1 on light themes, 1.22:1 on dark ones. */
export function tint(t: Theme): string {
  const want = t.dark ? 1.22 : 1.16;
  let [lo, hi] = [0, 1];
  for (let i = 0; i < 12; i++) {
    const mid = (lo + hi) / 2;
    if (contrast(mix(t.roles.bg, t.roles.accent, mid), t.roles.bg) < want) lo = mid;
    else hi = mid;
  }
  return mix(t.roles.bg, t.roles.accent, hi);
}

/** The tile as a data URL (the CSP allows data: images only), or null for no wallpaper. */
export function tile(id: string, t: Theme): string | null {
  const w = wallpapers.find((x) => x.id === id);
  if (!w) return null;
  return "data:image/svg+xml," + encodeURIComponent(w.svg.replace("currentColor", tint(t)).replace(/\n\s*/g, "")).replace(/[()']/g, (c) => "%" + c.charCodeAt(0).toString(16));
}

export function applyWallpaper(id: string, t: Theme, root: HTMLElement = document.documentElement): void {
  const url = tile(id, t);
  if (url) {
    root.style.setProperty("--wallpaper", `url("${url}")`);
    root.setAttribute("data-wallpaper", "");
  } else {
    root.style.removeProperty("--wallpaper");
    root.removeAttribute("data-wallpaper");
  }
}
