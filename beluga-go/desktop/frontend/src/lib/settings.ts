// App settings (desktop.toml through internal/desktop) and how they reach the page: data attributes on <html> that
// app.css reads. Pure functions, no Wails imports, so Vitest tests them directly.

export interface Settings {
  version: number;
  theme: "system" | "light" | "dark";
  accent: "blue" | "deep";
  text_size: "normal" | "large" | "larger";
  compact: boolean;
  onboarded: boolean;
}

export const defaults: Settings = {
  version: 1,
  theme: "system",
  accent: "blue",
  text_size: "normal",
  compact: false,
  onboarded: false,
};

export interface Nearby {
  on: boolean;
  available: boolean;
}

/** Applies the appearance to the document root; "system" leaves light/dark to the desktop. */
export function applyAppearance(s: Settings, root: HTMLElement = document.documentElement): void {
  const set = (name: string, v: string | null) => (v === null ? root.removeAttribute(name) : root.setAttribute(name, v));
  set("data-theme", s.theme === "system" ? null : s.theme);
  set("data-accent", s.accent === "blue" ? null : s.accent);
  set("data-text", s.text_size === "normal" ? null : s.text_size);
  set("data-compact", s.compact ? "" : null);
}

/** The welcome screens show once, on a fresh install: never to someone who already has contacts. */
export const needsWelcome = (s: Settings, contacts: number): boolean => !s.onboarded && contacts === 0;
