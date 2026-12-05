import { describe, expect, it } from "vitest";
import { noteLines, showUpdate, type Update } from "./update";

const u: Update = { current: "0.1.0-alpha.6", latest: "0.1.0-alpha.7", newer: true, url: "", download: "", notes: "" };

describe("showUpdate", () => {
  it("shows a newer release", () => expect(showUpdate(u, { updates_off: false, update_dismissed: "" })).toBe(true));
  it("not when checks are off", () => expect(showUpdate(u, { updates_off: true, update_dismissed: "" })).toBe(false));
  it("not again after Not now", () =>
    expect(showUpdate(u, { updates_off: false, update_dismissed: "0.1.0-alpha.7" })).toBe(false));
  it("again for a later version", () =>
    expect(showUpdate(u, { updates_off: false, update_dismissed: "0.1.0-alpha.6" })).toBe(true));
  it("not when up to date or unknown", () => {
    expect(showUpdate({ ...u, newer: false }, { updates_off: false, update_dismissed: "" })).toBe(false);
    expect(showUpdate(null, { updates_off: false, update_dismissed: "" })).toBe(false);
  });
});

describe("noteLines", () => {
  it("keeps the words, drops the Markdown", () =>
    expect(noteLines("### Fixed\n\n- **Tor works** on `LTE`, see [the PR](https://x)\n  again\n")).toEqual([
      "Fixed",
      "• Tor works on LTE, see the PR",
      "  again",
    ]));
  it("never lets HTML through as markup", () => expect(noteLines("<img src=x onerror=alert(1)>")).toEqual(["<img src=x onerror=alert(1)>"]));
});
