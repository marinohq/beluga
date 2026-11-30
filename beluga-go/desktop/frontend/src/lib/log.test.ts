import { describe, expect, it } from "vitest";
import type { Message } from "./chat";
import { arrivals, atBottom, dayLabel, rows, type MsgRow, stamp } from "./log";

const at = (y: number, mo: number, d: number, h = 12, mi = 0, s = 0) => new Date(y, mo - 1, d, h, mi, s).getTime();
let n = 0;
const msg = (sent_at_ms: number, more: Partial<Message> = {}): Message => ({
  id: `m${++n}`, contact: "c", outgoing: false, text: "x", sent_at_ms, state: "received", ...more,
});

describe("conversation rows", () => {
  it("puts one separator before each day", () => {
    const now = at(2026, 11, 29);
    const ms = [msg(at(2026, 11, 27, 23, 59)), msg(at(2026, 11, 28, 0, 1)), msg(at(2026, 11, 28, 9)), msg(at(2026, 11, 29, 8))];
    const r = rows(ms, now, "en-GB");
    expect(r.map((x) => (x.kind === "day" ? x.label : x.m.id))).toEqual([
      "Friday", ms[0].id, "Yesterday", ms[1].id, ms[2].id, "Today", ms[3].id,
    ]);
    expect(new Set(r.map((x) => x.key)).size).toBe(r.length);
    expect(rows([], now)).toEqual([]);
  });

  it("labels days by how far away they are", () => {
    const now = at(2026, 11, 29, 0, 5); // a Sunday
    expect(dayLabel(at(2026, 11, 28, 23, 50), now, "en-GB")).toBe("Yesterday");
    expect(dayLabel(at(2026, 11, 23), now, "en-GB")).toBe("Monday");
    expect(dayLabel(at(2026, 11, 22), now, "en-GB")).toBe("22 November"); // a week ago: "Sunday" would read as today
    expect(dayLabel(at(2025, 11, 22), now, "en-GB")).toBe("22 November 2025");
    expect(dayLabel(at(2026, 11, 30), now, "en-GB")).toBe("30 November"); // a sender's clock ahead of ours
  });

  it("groups a run by one sender within three minutes and shows the time once", () => {
    const t = at(2026, 11, 29, 9);
    const ms = [
      msg(t), msg(t + 60_000), msg(t + 120_000),
      msg(t + 125_000, { outgoing: true, state: "delivered" }),
      msg(t + 600_000, { outgoing: true, state: "delivered" }),
    ];
    const r = rows(ms, t).filter((x): x is MsgRow => x.kind === "msg");
    expect(r.map((x) => [x.cont, x.last])).toEqual([[false, false], [true, false], [true, true], [false, true], [false, true]]);
    expect(r.map((x) => x.meta)).toEqual([false, false, true, true, true]);
  });

  it("never hides what a message still waits for, or a file's actions", () => {
    const t = at(2026, 11, 29, 9);
    const file = { name: "a.pdf", size: 1, mime: "application/pdf" };
    const ms = [
      msg(t, { outgoing: true, state: "pending" }),
      msg(t + 1, { outgoing: true, state: "delivered" }),
      msg(t + 2, { outgoing: true, state: "delivered", file }),
      msg(t + 3, { outgoing: true, state: "failed" }),
      msg(t + 4, { outgoing: true, state: "delivered" }),
    ];
    const r = rows(ms, t).filter((x): x is MsgRow => x.kind === "msg");
    expect(r.map((x) => x.meta)).toEqual([true, false, true, true, true]);
  });
});

describe("arrivals", () => {
  const list = (...ids: string[]) => ids.map((id) => msg(1, { id }));
  it("animates up to three new messages at the end", () => {
    expect([...arrivals(["a"], list("a", "b"))]).toEqual(["b"]);
    expect([...arrivals(["a"], list("a", "b", "c", "d"))]).toEqual(["b", "c", "d"]);
    expect([...arrivals([], list("a"))]).toEqual(["a"]);
  });
  it("doesn't animate history, a batch, an insert, or a state change", () => {
    expect([...arrivals(null, list("a", "b"))]).toEqual([]); // the conversation was just opened
    expect([...arrivals(["a"], list("a", "b", "c", "d", "e"))]).toEqual([]);
    expect([...arrivals(["b"], list("a", "b"))]).toEqual([]);
    expect([...arrivals(["a", "b"], list("a", "b"))]).toEqual([]);
  });
});

it("knows when the log is at the bottom", () => {
  expect(atBottom({ scrollTop: 500, clientHeight: 400, scrollHeight: 900 })).toBe(true);
  expect(atBottom({ scrollTop: 440, clientHeight: 400, scrollHeight: 900 })).toBe(true);
  expect(atBottom({ scrollTop: 400, clientHeight: 400, scrollHeight: 900 })).toBe(false);
});

it("starts a new run where the clock jumps back", () => {
  const noon = at(2026, 11, 28);
  const r = rows([msg(noon), msg(noon - 10 * 60_000), msg(noon - 9 * 60_000)], noon).filter((x) => x.kind === "msg");
  expect(r.map((x) => x.kind === "msg" && x.cont)).toEqual([false, false, true]);
});

it("keeps the rows that didn't change", () => {
  const noon = at(2026, 11, 28);
  const [a, b, c] = [msg(noon), msg(noon + 60_000), msg(noon + 2 * 60_000)];
  const one = rows([a, b], noon);
  const two = rows([a, b, c], noon);
  expect(two[1]).toBe(one[1]);
  expect(two[2]).not.toBe(one[2]); // b no longer ends its run
  expect(two[2]).toMatchObject({ last: false, meta: false });
  // One that waits keeps its line but isn't the last of its run any more.
  const [w, x] = [msg(noon, { outgoing: true, state: "pending" }), msg(noon + 1000, { outgoing: true, state: "delivered" })];
  expect(rows([w], noon)[1]).toMatchObject({ last: true, meta: true });
  expect(rows([w, x], noon)[1]).toMatchObject({ last: false, meta: true });
  // Older messages above: one that was first may go on a run now.
  expect(rows([b, c], noon)[1]).toMatchObject({ cont: false });
  expect(rows([a, b, c], noon)[2]).toMatchObject({ cont: true });
  expect(rows([a, { ...b, state: "pending", outgoing: true }], noon)[2]).not.toBe(one[2]);
});

describe("absurd times (QA MF3)", () => {
  // Whatever a message says about its time, nothing throws and nothing after it is lost.
  const absurd = [9e15, 2 ** 63, 2 ** 64, -9e15, -1, 8.64e15, -8.64e15, NaN, Infinity, -Infinity, null, undefined, "soon", {}, 10n ** 30n] as unknown as number[];
  const noon = at(2026, 11, 28);

  it("draws every message", () => {
    for (const ms of absurd) {
      const list = [msg(noon), { ...msg(noon), id: "bad", sent_at_ms: ms }, msg(noon + 1000), { ...msg(noon), id: "last", sent_at_ms: ms }];
      const r = rows(list, noon);
      expect(r.filter((x) => x.kind === "msg").map((x) => x.kind === "msg" && x.m)).toEqual(list);
      for (const x of r) if (x.kind === "day") expect(x.label).not.toBe("");
      expect(() => dayLabel(ms, noon)).not.toThrow();
      expect(() => dayLabel(noon, ms)).not.toThrow();
    }
  });

  it("says nothing about a time that is none, and draws no day for it", () => {
    const f = new Intl.DateTimeFormat("en", { hour: "numeric", minute: "2-digit" });
    for (const ms of [9e15, 2 ** 63, -9e15, NaN, Infinity, undefined, "soon"] as number[]) {
      expect(stamp(f, ms)).toBe("");
      expect(dayLabel(ms, noon)).toBe("");
      expect(rows([{ ...msg(noon), sent_at_ms: ms }], noon).map((x) => x.kind)).toEqual(["msg"]);
      // The day before it goes on after it.
      expect(rows([msg(noon), { ...msg(noon), sent_at_ms: ms }, msg(noon)], noon).map((x) => x.kind)).toEqual(["day", "msg", "msg", "msg"]);
    }
    expect(stamp(f, noon)).toBe(f.format(new Date(noon)));
  });
});
