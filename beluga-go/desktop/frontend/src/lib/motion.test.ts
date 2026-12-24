import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { afterExit, pop, pushUp, reducedMotion, span } from "./motion";

describe("after a dialog's exit", () => {
  beforeEach(() => void vi.useFakeTimers());
  afterEach(() => {
    vi.useRealTimers();
    delete document.documentElement.dataset.motion;
  });

  it("waits for the animation and can be cancelled", () => {
    const fn = vi.fn();
    afterExit(fn);
    expect(fn).not.toHaveBeenCalled();
    vi.advanceTimersByTime(200);
    expect(fn).toHaveBeenCalledTimes(1);
    afterExit(fn)();
    vi.advanceTimersByTime(200);
    expect(fn).toHaveBeenCalledTimes(1);
  });

  it("a mark that changed grows in, but not under reduced motion", () => {
    const e = document.createElement("i");
    expect(pop(e).duration).toBeGreaterThan(0);
    expect(pop(e).css(1)).toBe("opacity: 1; transform: scale(1)");
    document.documentElement.dataset.motion = "reduce";
    expect(pop(e).duration).toBe(0);
  });

  it("is immediate under reduced motion", () => {
    document.documentElement.dataset.motion = "reduce";
    expect(reducedMotion()).toBe(true);
    const fn = vi.fn();
    afterExit(fn);
    expect(fn).toHaveBeenCalledTimes(1);
  });
});

describe("the push when a message arrives", () => {
  it("measures content, moves by transform only and respects reduced motion", () => {
    const ol = document.createElement("ol");
    expect(span(ol)).toBe(0);
    expect(span(undefined)).toBe(0);
    for (const [top, height] of [[100, 20], [130, 40]]) {
      const li = document.createElement("li");
      Object.defineProperties(li, { offsetTop: { value: top }, offsetHeight: { value: height } });
      ol.append(li);
    }
    expect(span(ol)).toBe(70);
    const animate = vi.fn();
    ol.animate = animate as never;
    pushUp(ol, 24);
    expect(animate.mock.calls[0][0]).toEqual([{ transform: "translateY(24px)" }, { transform: "none" }]);
    document.documentElement.dataset.motion = "reduce";
    pushUp(ol, 24);
    expect(animate).toHaveBeenCalledTimes(1);
    delete document.documentElement.dataset.motion;
  });
});
