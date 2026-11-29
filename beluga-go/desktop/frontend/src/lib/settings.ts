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
}

export const defaults: Settings = {
  version: 1,
  theme: "system",
  light_theme: "beluga-light",
  dark_theme: "beluga-dark",
  accent: "blue",
  reduce_motion: false,
  wallpaper: "none",
  bubbles: "round",
  text_size: "normal",
  compact: false,
  onboarded: false,
  custom: [],
  backup_nudged: false,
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

/** The welcome screens show once, on a fresh install: never to someone who already has contacts. */
export const needsWelcome = (s: Settings, contacts: number): boolean => !s.onboarded && contacts === 0;
