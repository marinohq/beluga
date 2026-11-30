import { describe, expect, it } from "vitest";
import { check, contrast, themes } from "./themes";
import { applyWallpaper, tile, tint, wallpapers } from "./wallpaper";

describe("wallpapers", () => {
  it("are our own one-colour line drawings, small, with nothing that could load or run", () => {
    expect(wallpapers.map((w) => w.id)).toEqual(["bubbles", "carved", "chart", "depths", "signals", "waves"]);
    for (const w of wallpapers) {
      expect(w.svg.length, w.id).toBeLessThan(5120);
      const rest = w.svg.replace(/  <path d="[MCQHVZ0-9 .-]+"\/>\n/g, "");
      expect(rest, w.id).toMatch(
        /^<svg xmlns="http:\/\/www\.w3\.org\/2000\/svg" width="\d+" height="\d+" viewBox="0 0 \d+ \d+" fill="none" stroke="currentColor" stroke-width="[\d.]+" stroke-linecap="round" stroke-linejoin="round">\n<\/svg>\n$/,
      );
    }
  });

  it("stay faint on every theme", () => {
    for (const t of themes) {
      const c = contrast(tint(t), t.roles.bg);
      expect(c, t.id).toBeGreaterThan(1.1);
      expect(c, t.id).toBeLessThan(1.3);
      expect(check(t.roles), t.id).toEqual([]); // text keeps its own opaque background, so the gate still holds
    }
  });

  it("become an image of the theme's tint, or nothing", () => {
    const t = themes[0];
    const url = tile("waves", t)!;
    expect(url.startsWith("data:image/svg+xml,")).toBe(true);
    const svg = decodeURIComponent(url.slice("data:image/svg+xml,".length));
    expect(svg).toContain(`stroke="${tint(t)}"`);
    expect(svg).not.toContain("currentColor");
    expect(url).not.toMatch(/["'()\\\s]/); // safe inside url("…")
    expect(tile("none", t)).toBeNull();
    expect(tile("../x", t)).toBeNull();
  });

  it("are set on the root and cleared again", () => {
    const root = document.createElement("html");
    applyWallpaper("depths", themes[0], root);
    expect(root.hasAttribute("data-wallpaper")).toBe(true);
    expect(root.style.getPropertyValue("--wallpaper")).toContain("data:image/svg+xml,");
    applyWallpaper("none", themes[0], root);
    expect(root.hasAttribute("data-wallpaper")).toBe(false);
    expect(root.style.getPropertyValue("--wallpaper")).toBe("");
  });
});
