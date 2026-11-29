import { describe, expect, it } from "vitest";
import vectors from "../../../../../assets/brand/contrast-vectors.json";
import { defaults } from "./settings";
import css from "../app.css?raw";
import gate from "../../../../internal/theme/theme.go?raw";
import kotlin from "../../../../../beluga-android/app/src/main/java/io/github/marinohq/beluga/ui/Themes.kt?raw";
import boot from "../../public/boot.js?raw";
import { applyTheme, check, contrast, cssVar, findTheme, pairs, partnerHint, rememberTheme, roleNames, themeFor, themes, themesFor } from "./themes";

describe("themes", () => {
  it("computes the shared contrast vectors", () => {
    for (const v of vectors.contrast) {
      const got = contrast(v.a, v.b);
      expect(Math.abs(got - v.ratio), `${v.a} ${v.b}`).toBeLessThan(0.006);
      expect(got >= 4.5).toBe(v.pass);
    }
    expect(contrast("blue", "#ffffff")).toBe(0);
  });

  it("bundles every brand theme, complete, readable, Beluga first", () => {
    expect(themes.slice(0, 2).map((t) => t.id)).toEqual(["beluga-light", "beluga-dark"]);
    expect(themes.length).toBeGreaterThanOrEqual(19);
    for (const t of themes) {
      expect(Object.keys(t.roles).sort(), t.id).toEqual([...roleNames].sort());
      expect(check(t.roles), t.id).toEqual([]);
      if (t.pair) expect(findTheme(t.pair)?.dark, t.id).toBe(!t.dark);
    }
    expect(themesFor(false).every((g) => g.themes.every((t) => !t.dark))).toBe(true);
    expect(themesFor(true).map((g) => g.label)).toEqual(["Beluga", "Community"]);
  });

  it("names the pair that is hard to read", () => {
    const roles = { ...findTheme("beluga-light")!.roles, muted: "#dddddd" };
    expect(check(roles)[0]).toMatchObject({ fg: "muted", bg: "bg", wanted: 4.5 });
  });

  it("picks the theme for the mode, following the desktop only in system mode", () => {
    const s = { ...defaults, light_theme: "catppuccin-latte", dark_theme: "nord" };
    expect(themeFor(s, false).id).toBe("catppuccin-latte");
    expect(themeFor(s, true).id).toBe("nord");
    expect(themeFor({ ...s, theme: "light" }, true).id).toBe("catppuccin-latte");
    expect(themeFor({ ...s, theme: "dark" }, false).id).toBe("nord");
    expect(themeFor({ ...s, dark_theme: "gone" }, true).id).toBe("beluga-dark");
  });

  it("offers the partner theme only when it isn't in use yet", () => {
    const s = { ...defaults, light_theme: "catppuccin-latte", dark_theme: "nord" };
    expect(partnerHint(s)).toEqual({ key: "dark_theme", theme: findTheme("catppuccin-mocha") });
    expect(partnerHint({ ...s, dark_theme: "catppuccin-mocha" })).toBeNull();
    expect(partnerHint({ ...s, theme: "light" })).toBeNull(); // the other side isn't in use
    expect(partnerHint(defaults)).toBeNull();
  });

  it("keeps the deep accent for the Beluga themes only", () => {
    expect(themeFor({ ...defaults, accent: "deep" }, false).roles.accent).toBe("#1d4f9c");
    expect(check(themeFor({ ...defaults, accent: "deep" }, true).roles)).toEqual([]);
    expect(check(themeFor({ ...defaults, accent: "deep" }, false).roles)).toEqual([]);
    expect(themeFor({ ...defaults, accent: "deep", dark_theme: "nord" }, true)).toBe(findTheme("nord"));
  });

  it("sets every role as a CSS variable", () => {
    const root = document.createElement("html");
    const t = findTheme("nord")!;
    applyTheme(t, root);
    expect(cssVar("onOutBubble")).toBe("--on-out-bubble");
    for (const r of roleNames) expect(root.style.getPropertyValue(cssVar(r))).toBe(t.roles[r]);
    expect(root.style.colorScheme).toBe("dark");
    expect(root.classList.contains("theme-fade")).toBe(false); // nothing to fade from the first time
    applyTheme(findTheme("beluga-light")!, root);
    expect(root.classList.contains("theme-fade")).toBe(true);
    applyTheme(findTheme("beluga-light")!, root);
    expect(root.style.colorScheme).toBe("light");
  });

  it("restores the last theme before the first paint, colours only", () => {
    const root = document.documentElement;
    const run = () => new Function(boot)();
    localStorage.clear();
    run();
    expect(root.getAttribute("style")).toBeNull();
    rememberTheme(findTheme("nord")!);
    run();
    for (const r of roleNames) expect(root.style.getPropertyValue(cssVar(r))).toBe(findTheme("nord")!.roles[r]);
    expect(root.style.colorScheme).toBe("dark");
    root.removeAttribute("style");
    const bad = { "--bg": "url(https://x)", background: "#000000", "--belu-font-body": "#000000", "--bgx": "#000000", "--constructor": "#000000" };
    localStorage.setItem("beluga.theme", JSON.stringify({ colors: bad }));
    run();
    for (const k of Object.keys(bad)) expect(root.style.getPropertyValue(k), k).toBe("");
    expect(root.style.getPropertyValue("--bg")).toBe("");
    expect(root.style.background).toBe("");
    root.removeAttribute("style");
  });

  it("has Beluga's colours in app.css for the first start", () => {
    for (const id of ["beluga-light", "beluga-dark"]) {
      const roles = findTheme(id)!.roles;
      for (const r of roleNames) expect(css, `${id} ${r}`).toContain(`${cssVar(r)}: ${roles[r]};`);
    }
  });

  it("has the same gate as Go", () => {
    const go = [...gate.matchAll(/\{"(\w+)", "(\w+)", (AA|Large|Edge)\}/g)].map(([, f, b, l]) => [f, b, { AA: 4.5, Large: 3, Edge: 1.15 }[l as "AA"]]);
    expect(go.length).toBeGreaterThan(25);
    expect(pairs).toEqual(go);
  });

  it("has the same gate as Android, which has no me role", () => {
    const body = kotlin.slice(kotlin.indexOf("fun readable"), kotlin.indexOf("object Themes"));
    const least: Record<string, number> = Object.fromEntries([...body.matchAll(/(\w+)\.all \{ \(f, b\) -> contrast\(f, b\) >= ([\d.]+)f \}/g)].map(([, n, v]) => [n, Number(v)]));
    const got = [...body.matchAll(/val (\w+) = listOf\(([\s\S]*?)\)\s*(?:\/\/.*)?\n/g)].flatMap(([, n, list]) => [...list.matchAll(/r\.(\w+) to r\.(\w+)/g)].map(([, f, b]) => `${f}/${b} ${least[n]}`));
    expect(got.sort()).toEqual(pairs.filter(([f]) => f !== "me").map((p) => `${p[0]}/${p[1]} ${p[2]}`).sort());
  });

  it("lets no shared button style win over a filled button's", () => {
    // ".box button { background }" ties with "button.primary" and the later one wins: a label in its own colour.
    const rules = [...css.matchAll(/^([^{}@/]+)\{([^}]*)\}/gm)].filter(([, , body]) => /(^|[;\s])background(-color)?:/.test(body)).flatMap(([, sel]) => sel.split(/,(?![^(]*\))/).map((x) => x.trim()));
    const risky = rules.filter((x) => !x.startsWith(":where(") && /\sbutton(:hover)?$/.test(x));
    // These hold no filled buttons.
    expect(risky.filter((x) => !/^\.(menu|tab-list|viewer-bar) button/.test(x))).toEqual([]);
  });

  it("draws no text with opacity: it would slip under the gate", () => {
    const rules = [...css.matchAll(/([^{}]+)\{[^{}]*\bopacity: 0?\.\d+/g)].map((m) => m[1].trim().split("\n").pop()!.trim());
    // Disabled controls, and the bars of the theme cards (drawings, not text).
    expect(rules.filter((r) => ![".mini-in span, .mini-out span", "button:disabled"].includes(r))).toEqual([]);
  });
});
