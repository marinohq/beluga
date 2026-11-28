import { describe, expect, it } from "vitest";
import { applyAppearance, defaults, needsWelcome } from "./settings";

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
