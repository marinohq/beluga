// Custom themes: reading them (stored data is never trusted), building one from a few main colours, and finding the
// nearest shade that can be read. Pure functions, so Vitest tests them directly.
import { check, contrast, isHex, luminance, pairs, roleNames, themes, type Issue, type Role, type Roles, type Theme } from "./themes";

/** A custom theme as the settings carry it; the files are internal/theme's format. */
export interface CustomTheme {
  id: string;
  name: string;
  dark: boolean;
  roles: { [role: string]: string | undefined };
}

const builtin = (id: unknown) => themes.find((t) => t.id === id);
const validID = (s: unknown): s is string => typeof s === "string" && /^[a-z0-9][a-z0-9-]{0,39}$/.test(s) && !/^(con|prn|aux|nul|(com|lpt)[0-9])$/.test(s);
/** What tells names apart: no spaces, accents or marks that only change how a letter is drawn (internal/theme nameKey). */
const nameKey = (s: string): string =>
  s.replace(/[\s\p{Mn}]/gu, "").replace(/[éÉ]/g, "e").replace(/[\uff01-\uff5e]/g, (c) => String.fromCharCode(c.charCodeAt(0) - 0xfee0));
// Control, formatting (bidi overrides too) and invisible characters have no place in a name.
export const validName = (s: unknown): s is string =>
  typeof s === "string" && nameKey(s) !== "" && [...s].length <= 40 && !/[\p{Cc}\p{Cf}\p{Zl}\p{Zp}\p{Cs}\u115f\u1160\u3164\uffa0\u2800\ufffd]/u.test(s);
/** A built-in's name, or one that looks like it: a theme of one's own can't pass for it. /iu folds case as Go does (ſ is an s). */
export const takenName = (s: string): boolean => {
  const same = new RegExp(`^${nameKey(s).replace(/[\\^$.*+?()[\]{}|/]/g, "\\$&")}$`, "iu");
  return themes.some((t) => same.test(nameKey(t.name)));
};

const keys = ["format", "version", "id", "name", "group", "dark", "pair", "inherit", "roles"];

/** One custom theme in the file format, or null: the same rules as internal/theme Parse (theme-vectors.json). */
export function parseTheme(data: unknown): Theme | null {
  if (!data || typeof data !== "object" || Array.isArray(data)) return null;
  const o = data as Record<string, unknown>;
  if (Object.keys(o).some((k) => !keys.includes(k))) return null;
  if (o.format !== "beluga-theme" || o.version !== 1 || !validID(o.id) || builtin(o.id) || !validName(o.name) || takenName(o.name)) return null;
  if (o.dark !== undefined && typeof o.dark !== "boolean") return null;
  if (o.group !== undefined && typeof o.group !== "string") return null;
  if (o.pair !== undefined && o.pair !== "" && !validID(o.pair)) return null;
  const parent = o.inherit === undefined || o.inherit === "" ? undefined : builtin(o.inherit);
  if (o.inherit !== undefined && o.inherit !== "" && !parent) return null;
  if (!o.roles || typeof o.roles !== "object" || Array.isArray(o.roles)) return null;
  const roles: Partial<Roles> = { ...parent?.roles };
  for (const [k, v] of Object.entries(o.roles)) {
    if (!roleNames.includes(k as Role) || typeof v !== "string" || !isHex(v)) return null;
    roles[k as Role] = v.toLowerCase();
  }
  if (roleNames.some((r) => !roles[r]) || check(roles as Roles).length) return null;
  return { id: o.id, name: o.name, group: "mine", dark: (o.dark as boolean | undefined) ?? parent?.dark ?? false, roles: roles as Roles };
}

/** The usable ones among stored themes; anything damaged, repeated or unreadable is left out. */
export function customThemes(list: unknown): Theme[] {
  if (!Array.isArray(list)) return [];
  const out: Theme[] = [];
  for (const c of list.slice(0, 50)) {
    if (!c || typeof c !== "object") continue;
    const { id, name, dark, roles } = c as Record<string, unknown>;
    const t = parseTheme({ format: "beluga-theme", version: 1, id, name, dark, roles });
    if (t && !out.some((x) => x.id === t.id)) out.push(t);
  }
  return out;
}

export const stored = (t: Theme): CustomTheme => ({ id: t.id, name: t.name, dark: t.dark, roles: { ...t.roles } });

/** A fresh ID, never a built-in's or one in use. */
export function newID(taken: string[]): string {
  for (;;) {
    const id = "mine-" + [...crypto.getRandomValues(new Uint8Array(4))].map((b) => b.toString(16).padStart(2, "0")).join("");
    if (!taken.includes(id)) return id;
  }
}

export function mix(a: string, b: string, t: number): string {
  const [x, y] = [a, b].map((h) => parseInt(h.slice(1), 16));
  const ch = (s: number) => Math.round(((x >> s) & 255) * (1 - t) + ((y >> s) & 255) * t);
  return "#" + ((1 << 24) | (ch(16) << 16) | (ch(8) << 8) | ch(0)).toString(16).slice(1);
}

/** The colours a person picks; everything else follows from them. */
export const mainRoles = ["bg", "text", "accent", "outBubble"] as const;
export type Main = Record<(typeof mainRoles)[number], string>;

export const mainOf = (r: Roles): Main => ({ bg: r.bg, text: r.text, accent: r.accent, outBubble: r.outBubble });

/** Darker than mid grey: the window counts as dark (scroll bars, form controls, which slot it goes in). */
export const isDark = (bg: string): boolean => contrast(bg, "#ffffff") > contrast(bg, "#000000");

const best = (on: string, ...options: string[]) => options.reduce((a, b) => (contrast(b, on) > contrast(a, on) + 0.001 ? b : a));

/** Every role from the main colours. States (green, orange, red) come from Beluga's own light or dark theme. */
export function derive(m: Main): Roles {
  const dark = isDark(m.bg);
  const base = builtin(dark ? "beluga-dark" : "beluga-light")!.roles;
  const towards = (t: number) => mix(m.bg, m.text, t);
  const r: Roles = {
    ...base,
    ...m,
    panel: dark ? towards(0.05) : mix(m.bg, "#ffffff", 0.55),
    line: towards(0.17),
    muted: mix(m.text, m.bg, 0.3),
    onAccent: best(m.accent, m.bg, m.text, "#ffffff", "#000000"),
    onOutBubble: best(m.outBubble, m.bg, m.text, "#ffffff", "#000000"),
    inBubble: mix(m.bg, mix(m.text, m.accent, 0.6), 0.16),
    hover: towards(0.07),
    me: m.accent,
    focus: m.accent,
    warnBg: mix(m.bg, base.warn, 0.12),
  };
  // Derived colours must be readable on their own; the main ones are the person's choice, and the editor says so.
  return repair(r, roleNames.filter((x) => !(mainRoles as readonly string[]).includes(x)));
}

/** The text on a filled colour follows that colour, so it never limits it. */
const follower: Partial<Record<Role, Role>> = { accent: "onAccent", outBubble: "onOutBubble" };

/** The nearest shade of one colour (towards black or white) that clears every pair it takes part in, or null. */
export function suggest(r: Roles, role: Role): string | null {
  // What this colour has to differ from, and by how much. Computed once: this runs on every move of a colour picker.
  const own = pairs.filter(([fg, bg]) => (fg === role || bg === role) && fg !== follower[role]);
  const against = own.map(([fg, bg, least]) => [luminance(r[fg === role ? bg : fg]), least]);
  const clears = (c: string) => {
    const l = luminance(c);
    return against.every(([o, least]) => (Math.max(l, o) + 0.05) / (Math.min(l, o) + 0.05) >= least);
  };
  if (clears(r[role])) return null;
  const ends = contrast(r[role], "#ffffff") > contrast(r[role], "#000000") ? ["#ffffff", "#000000"] : ["#000000", "#ffffff"];
  for (let i = 1; i <= 50; i++) {
    for (const end of ends) {
      const c = mix(r[role], end, i / 50);
      if (clears(c)) return c;
    }
  }
  return null;
}

/** Moves the given roles to readable shades where that is possible; the others stay as they are. */
function repair(r: Roles, may: readonly Role[]): Roles {
  let out = { ...r };
  for (let round = 0; round < 4; round++) {
    const issues = check(out);
    if (!issues.length) break;
    for (const role of may) {
      if (!issues.some((i) => i.fg === role || i.bg === role)) continue;
      const c = suggest(out, role);
      if (c) out = { ...out, [role]: c };
      const on = follower[role];
      if (on && contrast(out[on], out[role]) < 4.5) out = { ...out, [on]: best(out[role], out.bg, out.text, "#ffffff", "#000000") };
    }
  }
  return out;
}

/** "Fix it" for one warning: which colour changes to what. The text side moves first, then what is behind it. */
export function fixFor(r: Roles, i: Issue): { role: Role; color: string } | null {
  for (const role of [i.fg, i.bg]) {
    const on = Object.entries(follower).find(([, f]) => f === role)?.[0] as Role | undefined;
    const color = on ? best(r[on], r.bg, r.text, "#ffffff", "#000000") : suggest(r, role);
    if (color && color !== r[role]) return { role, color };
  }
  return null;
}

const movable: Role[] = ["text", "muted", "accent", "outBubble", "ok", "warn", "danger", "me", "focus", "onAccent", "onOutBubble", "line", "inBubble", "hover", "warnBg", "panel"];

/**
 * "Fix everything": readable for any colours at all. First small moves; if that isn't enough, what the main colours
 * imply is worked out again; only a background in the middle, where neither dark nor light text works, moves too.
 */
export function fixAll(r: Roles): Roles {
  let out = repair(r, movable);
  let m = mainOf(out);
  for (let i = 0; check(out).length && i < 14; i++) {
    if (i) m = { ...m, bg: mix(m.bg, isDark(m.bg) ? "#000000" : "#ffffff", 0.15) };
    // Text straight for the readable end if it can't get there by shades (it sits on every background at once).
    const end = isDark(m.bg) ? "#ffffff" : "#000000";
    const first = derive(m);
    m = { ...m, text: suggest(first, "text") ?? (contrast(m.text, m.bg) < 4.5 ? mix(m.text, end, 0.8) : m.text) };
    out = repair(derive(m), movable);
    m = { ...mainOf(out), bg: m.bg };
  }
  return out;
}

/** Plain names of the roles, as the editor and its warnings use them. */
export const roleLabels: Record<Role, string> = {
  bg: "Background",
  panel: "Side bar and dialogs",
  line: "Lines",
  text: "Text",
  muted: "Small grey text",
  accent: "Buttons and links",
  onAccent: "Text on buttons",
  inBubble: "Their messages",
  outBubble: "Your messages",
  onOutBubble: "Text in your messages",
  me: "Your name",
  ok: "Verified",
  warn: "Warnings",
  warnBg: "Behind warnings",
  danger: "Remove buttons",
  focus: "Keyboard focus",
  hover: "Under the pointer",
};

const lower = (s: string) => s[0].toLowerCase() + s.slice(1);

export function issueText(i: Issue): string {
  const edge = i.wanted < 2;
  if (edge) return `${roleLabels[i.fg]}: hard to see against ${lower(roleLabels[i.bg])}.`;
  return `${roleLabels[i.fg]}: hard to read on ${lower(roleLabels[i.bg])}.`;
}

/**
 * Changes one colour. With a main colour, the others that depend on it follow (bubbles, lines, small text…), except
 * those in [pinned]: set by hand since the editor opened.
 */
export function edit(r: Roles, role: Role, color: string, pinned: ReadonlySet<Role> = new Set()): Roles {
  if (!isHex(color)) return r;
  const c = color.toLowerCase();
  if (!(mainRoles as readonly string[]).includes(role)) return { ...r, [role]: c };
  const before = derive(mainOf(r));
  const after = derive({ ...mainOf(r), [role]: c });
  const out = { ...r, [role]: c };
  for (const x of roleNames) {
    if (!(mainRoles as readonly string[]).includes(x) && !pinned.has(x) && after[x] !== before[x]) out[x] = after[x];
  }
  return out;
}
