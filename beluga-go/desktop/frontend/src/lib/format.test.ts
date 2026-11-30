import { describe, expect, it } from "vitest";
import { formatSize, percent } from "./format";

describe("format", () => {
  it("formats sizes like a file manager", () => {
    expect(formatSize(0)).toBe("0 B");
    expect(formatSize(1023)).toBe("1023 B");
    expect(formatSize(1536)).toBe("1.5 KiB");
    expect(formatSize(100 << 20)).toBe("100 MiB");
    expect(formatSize(3 * 2 ** 30)).toBe("3.0 GiB");
  });
  it("takes anything for a size", () => {
    for (const n of [NaN, -1, undefined] as number[]) expect(formatSize(n)).toBe("? B");
    expect(formatSize(1e300)).toMatch(/TiB$/);
    for (const [a, b] of [[NaN, 5], [5, NaN], [-5, 5], [5, -5], [Infinity, Infinity]]) expect(percent(a, b)).toBeGreaterThanOrEqual(0);
  });
  it("never says 100% before the end", () => {
    expect(percent(0, 0)).toBe(0);
    expect(percent(999, 1000)).toBe(99);
    expect(percent(1000, 1000)).toBe(99);
    expect(percent(250, 1000)).toBe(25);
  });
});
