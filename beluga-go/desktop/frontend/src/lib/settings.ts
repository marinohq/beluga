// App settings (desktop.toml through internal/desktop) and how they reach the page: data attributes on <html> that
// app.css reads. Pure functions, no Wails imports, so Vitest tests them directly.

import type { CustomTheme } from "./custom";

export interface Settings {
  version: number;
  theme: "system" | "light" | "dark";
  light_theme: string; // theme IDs (themes.ts): used while the window is light, and while it is dark
  dark_theme: string;
  accent: "blue" | "deep";
  reduce_motion: boolean;
  wallpaper: string; // a drawing in assets/brand/wallpapers, or "none"
  bubbles: "round" | "soft" | "square";
  text_size: "normal" | "large" | "larger";
  compact: boolean;
  onboarded: boolean;
  custom: CustomTheme[]; // the user's own themes; never trusted, see customThemes()
  backup_nudged: boolean; // the recovery-file reminder was answered: never again
  recovery_pending: boolean; // a recovery file was saved, its code not confirmed as written down (never the code itself)
  updates_off: boolean; // no daily check for a newer Beluga
  update_dismissed: string; // the newest version answered "Not now": not shown again, a later one is
}

export const defaults: Settings = {
  version: 1,
  theme: "system",
  light_theme: "beluga-light",
  dark_theme: "beluga-dark",
  accent: "blue",
  reduce_motion: false,
  wallpaper: "bubbles",
  bubbles: "round",
  text_size: "normal",
  compact: false,
  onboarded: false,
  custom: [],
  backup_nudged: false,
  recovery_pending: false,
  updates_off: false,
  update_dismissed: "",
};

export interface Nearby {
  on: boolean;
  available: boolean;
}

/**
 * Applies the appearance to the document root as data attributes; "system" leaves light/dark to the desktop. The
 * colours themselves are set by applyTheme (themes.ts).
 */
export function applyAppearance(s: Settings, root: HTMLElement = document.documentElement): void {
  const set = (name: string, v: string | null) => (v === null ? root.removeAttribute(name) : root.setAttribute(name, v));
  set("data-theme", s.theme === "system" ? null : s.theme);
  set("data-motion", s.reduce_motion ? "reduce" : null);
  set("data-bubbles", s.bubbles === "round" ? null : s.bubbles);
  set("data-text", s.text_size === "normal" ? null : s.text_size);
  set("data-compact", s.compact ? "" : null);
}

/** What a save sends: only what changed, so a window with an old view can't undo another's change. */
export type Change = Partial<Omit<Settings, "version" | "custom">>;
export interface Save {
  change?: Change;
  saveTheme?: CustomTheme;
  deleteTheme?: string;
}

/** A save as the Go side takes it: the whole shape, with the changed settings named in "set". Never a theme list. */
export function request(s: Settings, { change = {}, saveTheme, deleteTheme }: Save) {
  return {
    ...s,
    ...change,
    custom: null,
    set: Object.keys(change),
    ...(saveTheme ? { save_theme: saveTheme } : {}),
    ...(deleteTheme ? { delete_theme: deleteTheme } : {}),
  };
}

export interface SettingsApi {
  read: () => Promise<Settings>;
  write: (r: ReturnType<typeof request>) => Promise<Settings>;
}

/**
 * The settings of this window. After a failed read nothing is saved: the next save reads again first, and fails when
 * that does. Saves go one after another.
 */
export class SettingsStore {
  #api: SettingsApi;
  #known: Settings | null = null;
  #queue: Promise<unknown> = Promise.resolve();

  constructor(api: SettingsApi) {
    this.#api = api;
  }

  async load(): Promise<Settings> {
    return (this.#known = await this.#api.read());
  }

  save(s: Save): Promise<Settings> {
    const run = async () => (this.#known = await this.#api.write(request(this.#known ?? (await this.load()), s)));
    const next = this.#queue.then(run, run);
    this.#queue = next.catch(() => {});
    return next;
  }
}

/** The welcome screens show once, on a fresh install: never to someone who already has contacts. */
export const needsWelcome = (s: Settings, contacts: number): boolean => !s.onboarded && contacts === 0;
