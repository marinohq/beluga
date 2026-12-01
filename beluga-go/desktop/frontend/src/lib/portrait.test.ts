import { describe, expect, it } from "vitest";
import data from "../../../../../assets/brand/portraits/portraits.json";
import { portrait } from "./portrait";
import { contrast } from "./themes";

describe("portrait", () => {
  it("matches the shared vectors (Android tests them too)", () => {
    expect(data.vectors.length).toBeGreaterThan(5);
    for (const v of data.vectors) expect(portrait(v.id), v.id).toMatchObject({ pose: v.pose, tint: v.tint });
  });

  it("has a drawing for every pose, and Balu's outline shows on every colour", () => {
    const seen = new Set<string>();
    for (let i = 0; i < 2000; i++) {
      const p = portrait(i.toString(16).padStart(16, "0"));
      expect(p.url).toBeTruthy();
      seen.add(p.pose + p.tint);
    }
    expect(seen.size).toBe(data.poses.length * data.tints.length);
    for (const t of data.tints) expect(contrast("#1f2a3c", t), t).toBeGreaterThanOrEqual(4.5);
  });
});
