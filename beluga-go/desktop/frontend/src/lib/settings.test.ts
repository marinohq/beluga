import { describe, expect, it, vi } from "vitest";
import { applyAppearance, defaults, needsWelcome, request, SettingsStore, type Settings } from "./settings";

describe("settings", () => {
  it("maps the appearance onto data attributes and clears them again", () => {
    const root = document.createElement("html");
    applyAppearance({ ...defaults, theme: "dark", reduce_motion: true, bubbles: "square", text_size: "larger", compact: true }, root);
    expect(root.dataset).toMatchObject({ theme: "dark", motion: "reduce", bubbles: "square", text: "larger", compact: "" });
    applyAppearance(defaults, root);
    expect(root.getAttributeNames()).toEqual([]);
  });

  it("welcomes only fresh installs", () => {
    expect(needsWelcome(defaults, 0)).toBe(true);
    expect(needsWelcome(defaults, 2)).toBe(false);
    expect(needsWelcome({ ...defaults, onboarded: true }, 0)).toBe(false);
  });
});

describe("saving settings (QA T8)", () => {
  const onDisk: Settings = { ...defaults, theme: "dark", custom: [{ id: "mine-1", name: "Sea", dark: true, roles: {} }] };

  it("names only what changed and never sends a theme list", () => {
    const r = request(onDisk, { change: { compact: true } });
    expect(r).toMatchObject({ compact: true, theme: "dark", set: ["compact"], custom: null });
    expect(r).not.toHaveProperty("save_theme");
    expect(r).not.toHaveProperty("delete_theme");
    expect(request(onDisk, { deleteTheme: "mine-1" })).toMatchObject({ set: [], custom: null, delete_theme: "mine-1" });
    const t = onDisk.custom[0];
    expect(request(onDisk, { saveTheme: t, change: { dark_theme: t.id } })).toMatchObject({ set: ["dark_theme"], save_theme: t });
  });

  it("never saves after a failed read: it reads again first", async () => {
    const read = vi.fn<() => Promise<Settings>>().mockRejectedValueOnce(new Error("500")).mockRejectedValueOnce(new Error("500")).mockResolvedValue(onDisk);
    const write = vi.fn(async (_: ReturnType<typeof request>) => onDisk);
    const store = new SettingsStore({ read, write });
    await expect(store.load()).rejects.toThrow("500");
    await expect(store.save({ change: { compact: true } })).rejects.toThrow("500");
    expect(write).not.toHaveBeenCalled();
    await store.save({ change: { compact: true } });
    expect(write.mock.calls[0][0]).toMatchObject({ theme: "dark", compact: true, set: ["compact"] });
  });

  it("saves one after another, and a failed one doesn't stop the next", async () => {
    const order: string[] = [];
    const write = vi.fn(async (r: ReturnType<typeof request>) => {
      order.push("start " + r.set);
      await new Promise((f) => setTimeout(f, 5));
      order.push("end " + r.set);
      if (r.set.includes("accent")) throw new Error("no");
      return { ...onDisk };
    });
    const store = new SettingsStore({ read: async () => onDisk, write });
    const all = await Promise.allSettled([store.save({ change: { compact: true } }), store.save({ change: { accent: "deep" } }), store.save({ change: { theme: "light" } })]);
    expect(all.map((a) => a.status)).toEqual(["fulfilled", "rejected", "fulfilled"]);
    expect(order).toEqual(["start compact", "end compact", "start accent", "end accent", "start theme", "end theme"]);
  });
});
