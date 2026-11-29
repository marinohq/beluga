import { describe, expect, it } from "vitest";
import vectors from "../../../../../assets/brand/theme-vectors.json";
import { validName, customThemes, derive, edit, fixAll, fixFor, isDark, issueText, mainOf, newID, parseTheme, stored, suggest } from "./custom";
import { check, contrast, findTheme, isHex, partnerHint, roleNames, themeFor, themes, themesFor, type Roles } from "./themes";
import { defaults } from "./settings";

const nord = findTheme("nord")!;
const mine = { id: "mine-00000001", name: "Mine", dark: true, roles: { ...nord.roles } };
let seed = 7;
const rnd = () => (seed = (seed * 1103515245 + 12345) % 2147483648) / 2147483648;
const color = () => "#" + [0, 1, 2].map(() => Math.floor(rnd() * 256).toString(16).padStart(2, "0")).join("");

describe("reading custom themes", () => {
  it("accepts and refuses the same files as Go", () => {
    for (const c of vectors.cases) {
      const t = parseTheme(c.theme);
      expect(!!t, c.name).toBe(c.ok);
      if (t) expect(t.group).toBe("mine");
    }
    for (const bad of [null, undefined, 3, "x", [], [{}]]) expect(parseTheme(bad)).toBeNull();
  });

  it("leaves out whatever is damaged in the stored list", () => {
    for (const bad of [null, undefined, "x", {}, 5]) expect(customThemes(bad)).toEqual([]);
    const list = [
      null, 7, "x", [], {},
      { ...mine, id: "nord" },
      { ...mine, id: "../x" },
      { ...mine, name: "" },
      { ...mine, dark: "yes" },
      { ...mine, roles: { ...nord.roles, bg: "url(x)" } },
      { ...mine, roles: { ...nord.roles, muted: nord.roles.bg } },
      { ...mine, roles: { bg: "#000000" } },
      mine,
      { ...mine, name: "Same ID again" },
    ];
    expect(customThemes(list).map((t) => t.name)).toEqual(["Mine"]);
    expect(customThemes(Array.from({ length: 3000 }, (_, i) => ({ ...mine, id: `mine-${i}` })))).toHaveLength(50);
    expect(customThemes(customThemes([mine]).map(stored))).toEqual(customThemes([mine]));
  });

  it("resolves a custom theme in its slot, and Beluga's when it is gone or the wrong brightness", () => {
    const s = { ...defaults, custom: [mine], theme: "system" as const, dark_theme: mine.id };
    expect(themeFor(s, true).name).toBe("Mine");
    expect(themeFor({ ...s, custom: [] }, true).id).toBe("beluga-dark"); // deleted, still selected
    expect(themeFor({ ...s, custom: undefined as never }, true).id).toBe("beluga-dark");
    expect(themeFor({ ...s, custom: [{ ...mine, roles: {} }] }, true).id).toBe("beluga-dark"); // damaged
    expect(themeFor({ ...s, light_theme: mine.id }, false).id).toBe("beluga-light"); // a dark theme in the light slot
    expect(partnerHint(s)).toBeNull();
  });

  it("lists them in a group of their own", () => {
    const own = customThemes([mine]);
    expect(themesFor(true, own).map((g) => g.label)).toEqual(["Beluga", "Community", "Mine"]);
    expect(themesFor(false, own).map((g) => g.label)).toEqual(["Beluga", "Community"]);
  });

  it("makes IDs that are free", () => {
    const id = newID([]);
    expect(id).toMatch(/^mine-[0-9a-f]{8}$/);
    expect(newID([id])).not.toBe(id);
  });
});

describe("building a theme from a few colours", () => {
  it("derives every role, readable for every built-in's main colours", () => {
    for (const t of themes) {
      const r = derive(mainOf(t.roles));
      expect(Object.keys(r).sort()).toEqual([...roleNames].sort());
      expect(check(fixAll(r)), t.id).toEqual([]);
      expect(isDark(t.roles.bg), t.id).toBe(t.dark);
    }
  });

  it("can always be fixed, whatever the colours", () => {
    for (let i = 0; i < 40; i++) {
      const r = derive({ bg: color(), text: color(), accent: color(), outBubble: color() });
      for (const x of roleNames) expect(isHex(r[x])).toBe(true);
      const fixed = fixAll(r);
      expect(check(fixed)).toEqual([]);
      for (const id of ["beluga-light", "beluga-dark"]) expect(fixed).not.toEqual(findTheme(id)!.roles); // never thrown away
      const wild = Object.fromEntries(roleNames.map((x) => [x, color()])) as Roles;
      expect(check(fixAll(wild))).toEqual([]);
    }
  });

  it("keeps the choices that were fine", () => {
    let r = findTheme("beluga-light")!.roles;
    for (const [k, v] of [["bg", "#fff3d6"], ["text", "#c9a86a"], ["accent", "#d9822b"], ["outBubble", "#2f6f5e"]] as const) r = edit(r, k, v);
    const fixed = fixAll(r);
    expect(check(fixed)).toEqual([]);
    expect(fixed).toMatchObject({ bg: "#fff3d6", outBubble: "#2f6f5e" });
    expect(fixed.text).not.toBe("#000000");
    // One warning at a time gets there too.
    let one = r;
    for (let i = 0; i < 20 && check(one).length; i++) {
      const fix = fixFor(one, check(one)[0])!;
      expect(fix).not.toBeNull();
      one = edit(one, fix.role, fix.color);
    }
    expect(check(one)).toEqual([]);
  });

  it("leaves readable themes alone", () => {
    for (const t of themes) expect(fixAll(t.roles)).toEqual(t.roles);
  });

  it("suggests the nearest shade, and says the problem in words", () => {
    const r = { ...findTheme("beluga-light")!.roles, muted: "#9aa3b2" };
    const issue = check(r)[0];
    expect(issueText(issue)).toBe("Small grey text: hard to read on background.");
    const fix = fixFor(r, issue)!;
    expect(fix.role).toBe("muted");
    expect(check({ ...r, muted: fix.color })).toEqual([]);
    expect(contrast(fix.color, r.inBubble)).toBeLessThan(5); // no further than needed
    expect(suggest(findTheme("nord")!.roles, "text")).toBeNull(); // nothing wrong, nothing to suggest
    const faint = { ...findTheme("beluga-light")!.roles, inBubble: "#f5f7fa" };
    expect(issueText(check(faint)[0])).toBe("Their messages: hard to see against background.");
  });

  it("brings dependent colours along, from any starting theme, but keeps the ones set by hand", () => {
    for (const t of themes) {
      const r = edit(t.roles, "bg", "#fff3d6");
      expect(r.inBubble, t.id).toBe(derive(mainOf(r)).inBubble); // no bubble left over from the old background
      expect(r.panel, t.id).toBe(derive(mainOf(r)).panel);
      expect(r.text).toBe(t.roles.text);
    }
    const pinned = new Set(["inBubble"] as const);
    let r = edit(findTheme("beluga-dark")!.roles, "inBubble", "#334455", pinned);
    r = edit(r, "bg", "#000010", pinned);
    expect(r.bg).toBe("#000010");
    expect(r.inBubble).toBe("#334455");
    expect(r.panel).toBe(derive(mainOf(r)).panel);
    expect(edit(r, "bg", "blue")).toBe(r);
  });
});

it("takes no name that is not text", () => {
  for (const bad of ["\ud800", "a\udc00", "\ud800 b", 5, null]) expect(validName(bad), JSON.stringify(bad)).toBe(false);
  expect(validName("🐳 blue")).toBe(true);
});
