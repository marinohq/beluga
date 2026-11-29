import { afterEach, beforeAll, describe, expect, it, vi } from "vitest";
import { flushSync, mount, unmount } from "svelte";
import ThemeEditor from "./ThemeEditor.svelte";
import { customThemes, stored } from "./custom";
import { check, findTheme, type Theme } from "./themes";

beforeAll(() => {
  // jsdom has no modal dialogs
  HTMLDialogElement.prototype.showModal ??= function () { this.open = true; };
  HTMLDialogElement.prototype.close ??= function () { this.open = false; this.dispatchEvent(new Event("close")); };
});
let done: (() => void) | undefined;
afterEach(() => done?.());

function show(props: Record<string, unknown> = {}) {
  const target = document.createElement("div");
  document.body.append(target);
  const onsave = vi.fn(async (_: Theme) => {});
  const ondelete = vi.fn(async () => {});
  const c = mount(ThemeEditor, { target, props: { start: findTheme("beluga-light")!, editing: false, taken: [], onclose: () => {}, onsave, ...props } as never });
  flushSync();
  done = () => {
    unmount(c);
    target.remove();
  };
  const button = (text: string) => [...target.querySelectorAll("button")].find((b) => b.textContent!.trim() === text) as HTMLButtonElement | undefined;
  const click = async (text: string) => {
    button(text)!.click();
    await new Promise((r) => setTimeout(r, 0));
    flushSync();
  };
  const field = (label: string) => target.querySelector<HTMLInputElement>(`[aria-label="${label}"]`)!;
  const type = (el: HTMLInputElement | HTMLSelectElement, v: string, ev = "input") => {
    el.value = v;
    el.dispatchEvent(new Event(ev, { bubbles: true }));
    flushSync();
  };
  return { target, button, click, field, type, onsave, ondelete };
}

describe("ThemeEditor", () => {
  it("saves a readable theme with a fresh ID", async () => {
    const { click, field, type, onsave, target } = show();
    type(target.querySelector<HTMLInputElement>("#theme-name")!, "  Sea  ");
    type(field("Buttons and links, colour code"), "#7a1f5c");
    await click("Save theme");
    const t = onsave.mock.calls[0][0];
    expect(t).toMatchObject({ name: "Sea", group: "mine", dark: false });
    expect(t.id).toMatch(/^mine-/);
    expect(t.roles.accent).toBe("#7a1f5c");
    expect(check(t.roles)).toEqual([]);
    expect(customThemes([stored(t)])).toHaveLength(1);
  });

  it("refuses to save what can't be read, says why, and fixes it", async () => {
    const { target, button, click, field, type, onsave } = show();
    type(field("Text, colour code"), "#e9edf2");
    expect(button("Save theme")!.disabled).toBe(true);
    expect(target.textContent).toContain("Text: hard to read on background.");
    const all = [...target.querySelectorAll("button")].find((b) => b.classList.contains("primary") && /^Fix/.test(b.textContent!.trim()))!;
    await click(all.textContent!.trim());
    expect(target.textContent).toContain("Everything is easy to read.");
    await click("Save theme");
    expect(check(onsave.mock.calls[0][0].roles)).toEqual([]);
  });

  it("waits for a whole colour code and for a name", () => {
    const { target, button, field, type } = show();
    const hex = field("Background, colour code");
    type(hex, "#12");
    expect(hex.getAttribute("aria-invalid")).toBe("true");
    expect(field("Background").value).toBe("#f6f8fb"); // the last good one
    expect(button("Save theme")!.disabled).toBe(true);
    type(hex, "#f6f8fb");
    expect(button("Save theme")!.disabled).toBe(false);
    type(target.querySelector<HTMLInputElement>("#theme-name")!, "nord");
    expect(button("Save theme")!.disabled).toBe(true);
    expect(target.textContent).toContain("has that name");
    type(target.querySelector<HTMLInputElement>("#theme-name")!, "   ");
    expect(button("Save theme")!.disabled).toBe(true);
  });

  it("starts from any built-in and shows the draft only in the preview", () => {
    const { target, field, type } = show();
    type(target.querySelector<HTMLSelectElement>("#theme-from")!, "nord", "change");
    expect(field("Background").value).toBe("#2e3440");
    expect(target.querySelector<HTMLElement>(".editor-preview")!.style.getPropertyValue("--bg")).toBe("#2e3440");
    expect(document.documentElement.style.getPropertyValue("--bg")).toBe("");
  });

  it("lets the other colours follow a main one, except those set by hand", () => {
    const { field, type } = show();
    type(field("Their messages, colour code"), "#ffd9a0");
    type(field("Background, colour code"), "#fff3d6");
    expect(field("Their messages").value).toBe("#ffd9a0");
    expect(field("Side bar and dialogs").value).not.toBe("#ffffff");
    type(field("Their messages, colour code"), "#f0e0c0");
    expect(field("Background").value).toBe("#fff3d6");
  });

  it("keeps the ID when changing one, and asks before deleting", async () => {
    const start = { ...findTheme("nord")!, id: "mine-00000001", name: "Mine", group: "mine" as const };
    const ondelete = vi.fn(async () => {});
    const { target, button, click, onsave } = show({ start, editing: true, ondelete });
    expect(target.querySelector("#theme-from")).toBeNull();
    await click("Save theme");
    expect(onsave.mock.calls[0][0]).toMatchObject({ id: "mine-00000001", name: "Mine", dark: true });
    await click("Delete…");
    expect(ondelete).not.toHaveBeenCalled();
    expect(button("Save theme")).toBeUndefined();
    await click("Keep it");
    await click("Delete…");
    await click("Delete");
    expect(ondelete).toHaveBeenCalledTimes(1);
  });

  it("shows why saving failed", async () => {
    const { target, click } = show({ onsave: async () => Promise.reject(new Error("The disk is full.")) });
    await click("Save theme");
    expect(target.querySelector('[role="alert"]')!.textContent).toBe("The disk is full.");
  });

  it("asks before a draft is thrown away, and only then", async () => {
    const onclose = vi.fn();
    const { target, click, type } = show({ onclose });
    const esc = async () => {
      target.querySelector("dialog")!.dispatchEvent(new Event("cancel", { cancelable: true }));
      await new Promise((r) => setTimeout(r, 0));
      flushSync();
    };
    type(target.querySelector<HTMLInputElement>("#theme-name")!, "Sea");
    await esc();
    expect(target.textContent).toContain("Discard your changes?");
    expect(document.activeElement!.textContent).toBe("Keep editing");
    await esc(); // a second Escape doesn't discard either
    expect(target.querySelector("dialog")!.open).toBe(true);
    await click("Keep editing");
    expect(target.querySelector<HTMLInputElement>("#theme-name")!.value).toBe("Sea");
    await esc();
    await click("Discard");
    await new Promise((r) => setTimeout(r, 200));
    expect(onclose).toHaveBeenCalledTimes(1);
    done!();
    const fresh = show({ onclose });
    fresh.target.querySelector("dialog")!.dispatchEvent(new Event("cancel", { cancelable: true }));
    expect(fresh.target.querySelector("dialog")!.open).toBe(false); // nothing to lose
  });

  it("keeps the keyboard somewhere useful", async () => {
    const { target, click, field, type } = show({ editing: true, start: { ...findTheme("nord")!, id: "mine-1", name: "Mine" }, ondelete: async () => {} });
    type(field("Text, colour code"), "#3a4150");
    type(field("Small grey text, colour code"), "#3a4150");
    await click("Fix it");
    expect(document.activeElement!.textContent!.trim()).toBe("Fix it");
    const all = [...target.querySelectorAll(".issues .primary")][0] as HTMLButtonElement | undefined;
    if (all) await click(all.textContent!.trim());
    expect(document.activeElement!.textContent).toBe("Save theme");
    // The last one there is to fix.
    type(field("Small grey text, colour code"), "#4a5263");
    while (target.querySelectorAll(".issues li").length > 1) await click("Fix it");
    if (target.querySelector(".issues")) await click("Fix it");
    expect(document.activeElement!.textContent).toBe("Save theme");
    await click("Delete…");
    expect(document.activeElement!.textContent).toBe("Keep it");
    await click("Keep it");
    expect(document.activeElement!.textContent).toBe("Delete…");
  });
});
