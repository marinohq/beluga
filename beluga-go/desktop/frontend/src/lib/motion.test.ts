import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { afterExit, reducedMotion } from "./motion";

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

  it("is immediate under reduced motion", () => {
    document.documentElement.dataset.motion = "reduce";
    expect(reducedMotion()).toBe(true);
    const fn = vi.fn();
    afterExit(fn);
    expect(fn).toHaveBeenCalledTimes(1);
  });
});
