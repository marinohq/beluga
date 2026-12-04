import { describe, expect, it } from "vitest";
import data from "../../../../../assets/brand/portraits/portraits.json";
import { chosen, face, portrait } from "./portrait";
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

describe("face", () => {
  const hash = "ab".repeat(32);
  it("prefers the picture, then the chosen Balu, then the one from the ID", () => {
    expect(face("aaaa0000aaaa0000", "swim-2", hash)).toEqual({ kind: "picture", url: `/media/picture/${hash}` });
    expect(face("aaaa0000aaaa0000", "swim-2")).toMatchObject({ kind: "balu", pose: "swim", tint: data.tints[2] });
    expect(face("aaaa0000aaaa0000")).toMatchObject({ kind: "balu", ...portrait("aaaa0000aaaa0000") });
  });

  it("ignores what it can't draw or what isn't a hash", () => {
    for (const bad of ["dragon-1", "swim-9", "swim", "../x-1", "Swim-1", ""]) expect(chosen(bad), bad).toBeNull();
    for (const bad of ["../../etc/passwd", "AB".repeat(32), "ab".repeat(31), "javascript:alert(1)"]) {
      expect(face("aaaa0000aaaa0000", "", bad).kind, bad).toBe("balu");
    }
  });
});
