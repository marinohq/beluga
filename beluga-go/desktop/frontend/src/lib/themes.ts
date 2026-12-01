// Colour themes: the shared data (assets/brand/themes/*.json, format in its README), the contrast gate, and how a
// theme reaches the page: one CSS variable per role on <html>. No Wails imports, so Vitest tests it directly.
import { customThemes } from "./custom";
import type { Settings } from "./settings";

export const roleNames = [
  "bg", "panel", "line", "text", "muted", "accent", "onAccent", "inBubble", "outBubble", "onOutBubble", "me", "ok",
  "warn", "warnBg", "danger", "focus", "hover",
] as const;
export type Role = (typeof roleNames)[number];
export type Roles = Record<Role, string>;

export interface Theme {
  id: string;
  name: string;
  group: "beluga" | "community" | "mine";
  dark: boolean;
  pair?: string;
  inherit?: string;
  roles: Roles;
}

/** Beluga light and dark, then the other Beluga themes, then the community ones, each by name (as internal/theme). */
const rank = (t: Theme) =>
  t.id === "beluga-light" ? 0 : t.id === "beluga-dark" ? 1 : t.group === "beluga" ? 2 : 3;

export const themes: Theme[] = Object.values(
  import.meta.glob<Theme>("../../../../../assets/brand/themes/*.json", { eager: true, import: "default" }),
).sort((a, b) => rank(a) - rank(b) || a.name.localeCompare(b.name, "en"));

export const findTheme = (id: string): Theme | undefined => themes.find((t) => t.id === id);

/** The themes of one brightness, grouped for the picker; [own] are the user's. */
export function themesFor(dark: boolean, own: Theme[] = []): { label: string; themes: Theme[] }[] {
  const of = (group: string) => [...themes, ...own].filter((t) => t.dark === dark && t.group === group);
  return [
    { label: "Beluga", themes: of("beluga") },
    { label: "Community", themes: of("community") },
    { label: "Mine", themes: of("mine") },
  ].filter((g) => g.themes.length);
}

/** WCAG relative luminance of a #rrggbb colour. */
export function luminance(hex: string): number {
  const n = parseInt(hex.slice(1), 16);
  const lin = (v: number) => {
    const c = (v & 0xff) / 255;
    return c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
  };
  return 0.2126 * lin(n >> 16) + 0.7152 * lin(n >> 8) + 0.0722 * lin(n);
}

export const isHex = (s: string): boolean => /^#[0-9a-f]{6}$/i.test(s);

/** The WCAG 2 contrast ratio of two #rrggbb colours (1 to 21); 0 when either isn't one. */
export function contrast(a: string, b: string): number {
  if (!isHex(a) || !isHex(b)) return 0;
  const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x);
  return (hi + 0.05) / (lo + 0.05);
}

/** The contrast gate (README "Contrast gate"), the same pairs as internal/theme. */
export const pairs: [Role, Role, number][] = [
  ["text", "bg", 4.5], ["text", "panel", 4.5], ["text", "inBubble", 4.5], ["text", "hover", 4.5], ["text", "warnBg", 4.5],
  ["muted", "bg", 4.5], ["muted", "panel", 4.5], ["muted", "inBubble", 4.5], ["muted", "hover", 4.5], ["accent", "bg", 4.5],
  ["accent", "panel", 4.5], ["accent", "inBubble", 4.5], ["onAccent", "accent", 4.5], ["onOutBubble", "outBubble", 4.5], ["ok", "bg", 4.5],
  ["ok", "panel", 4.5], ["ok", "inBubble", 4.5], ["ok", "hover", 4.5], ["danger", "hover", 4.5], ["danger", "bg", 4.5], ["danger", "panel", 4.5], ["warn", "bg", 4.5],
  ["warn", "panel", 4.5], ["warn", "warnBg", 4.5],
  ["me", "bg", 3], ["focus", "bg", 3], ["focus", "panel", 3],
  // Edges: bubbles, the selected row and lines must show against what is behind them.
  ["inBubble", "bg", 1.15], ["inBubble", "panel", 1.15], ["outBubble", "bg", 1.15], ["line", "bg", 1.15],
];

export interface Issue {
  fg: Role;
  bg: Role;
  got: number;
  wanted: number;
}

/** Every pair below the gate. */
export function check(r: Roles): Issue[] {
  return pairs
    .map(([fg, bg, wanted]) => ({ fg, bg, wanted, got: contrast(r[fg], r[bg]) }))
    .filter((i) => i.got < i.wanted);
}

/** The "Deep sea" accent of the two default themes (7.9:1 on white, 10:1 on abyss). */
const deep: Record<string, string> = { "beluga-light": "#1d4f9c", "beluga-dark": "#a7e4fd" };

/** Which theme the settings mean, with the desktop's own preference for "system". */
export function themeFor(s: Settings, systemDark: boolean): Theme {
  const dark = s.theme === "system" ? systemDark : s.theme === "dark";
  const id = dark ? s.dark_theme : s.light_theme;
  // A theme that is gone, damaged or of the wrong brightness means Beluga's.
  const t = [...themes, ...customThemes(s.custom)].find((x) => x.id === id && x.dark === dark) ?? findTheme(dark ? "beluga-dark" : "beluga-light")!;
  const accent = s.accent === "deep" ? deep[t.id] : undefined;
  return accent ? { ...t, roles: { ...t.roles, accent, outBubble: accent } } : t;
}

/** In system mode: a light or dark theme whose partner isn't chosen for the other side yet. */
export function partnerHint(s: Settings): { key: "light_theme" | "dark_theme"; theme: Theme } | null {
  if (s.theme !== "system") return null;
  const light = findTheme(s.light_theme);
  const dark = findTheme(s.dark_theme);
  const forLight = light?.pair ? findTheme(light.pair) : undefined;
  const forDark = dark?.pair ? findTheme(dark.pair) : undefined;
  // Already partners, in either direction (several dark themes may share one light theme).
  if (forLight?.id === s.dark_theme || forDark?.id === s.light_theme) return null;
  if (forLight && light!.id !== "beluga-light") return { key: "dark_theme", theme: forLight };
  if (forDark && dark!.id !== "beluga-dark") return { key: "light_theme", theme: forDark };
  return null;
}

export const cssVar = (r: Role): string => "--" + r.replace(/[A-Z]/g, (c) => "-" + c.toLowerCase());

let fade: ReturnType<typeof setTimeout> | undefined;

/**
 * Sets the theme's colours on the root. A change of theme fades the surfaces for 120 ms (app.css .theme-fade); the
 * first one, at startup, doesn't. Nothing is re-rendered.
 */
export function applyTheme(t: Theme, root: HTMLElement = document.documentElement): void {
  const changed = root.style.getPropertyValue("--bg") !== "" && roleNames.some((r) => root.style.getPropertyValue(cssVar(r)) !== t.roles[r]);
  if (changed) {
    root.classList.add("theme-fade");
    clearTimeout(fade);
    fade = setTimeout(() => root.classList.remove("theme-fade"), 200);
  }
  for (const r of roleNames) root.style.setProperty(cssVar(r), t.roles[r]);
  root.style.colorScheme = t.dark ? "dark" : "light";
  root.dataset.scheme = root.style.colorScheme; // for the few rules that differ (app.css .scene)
}

/** Where public/boot.js finds the colours of the last run, so the window opens in its theme. */
export const BOOT_KEY = "beluga.theme";

export function rememberTheme(t: Theme, store: Storage = localStorage): void {
  try {
    store.setItem(BOOT_KEY, JSON.stringify({ dark: t.dark, colors: Object.fromEntries(roleNames.map((r) => [cssVar(r), t.roles[r]])) }));
  } catch {
    // no storage: the next start shows Beluga's colours until the settings are read
  }
}
