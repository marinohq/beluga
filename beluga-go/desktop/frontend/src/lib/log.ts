// How a conversation is laid out: day separators, runs by one sender, and which messages are new. Pure functions, so
// Vitest tests them directly.
import type { Message } from "./chat";

export interface DayRow {
  kind: "day";
  key: string;
  label: string;
}
export interface MsgRow {
  kind: "msg";
  key: string;
  m: Message;
  cont: boolean; // continues the run above it
  last: boolean; // last of its run: carries the tail corner
  meta: boolean; // shows the time and state line
}
export type Row = DayRow | MsgRow;

/** Messages by one sender closer than this form a run. */
const RUN_MS = 3 * 60_000;

const startOfDay = (ms: number) => new Date(ms).setHours(0, 0, 0, 0);
/** Whole calendar days from a to b (rounded, so a 23- or 25-hour day counts as one). */
const daysBetween = (a: number, b: number) => Math.round((startOfDay(b) - startOfDay(a)) / 86_400_000);

/** "Today", "Yesterday", a weekday within the last six days, else the date (with the year when it isn't this one). */
export function dayLabel(ms: number, now: number, locale?: string): string {
  const days = daysBetween(ms, now);
  if (days === 0) return "Today";
  if (days === 1) return "Yesterday";
  const d = new Date(ms);
  if (days > 1 && days < 7) return new Intl.DateTimeFormat(locale, { weekday: "long" }).format(d);
  const year = d.getFullYear() === new Date(now).getFullYear() ? undefined : "numeric";
  return new Intl.DateTimeFormat(locale, { day: "numeric", month: "long", year }).format(d);
}

const sameRun = (a: Message | undefined, b: Message | undefined) =>
  !!a && !!b && a.outgoing === b.outgoing && Math.abs(b.sent_at_ms - a.sent_at_ms) < RUN_MS && startOfDay(a.sent_at_ms) === startOfDay(b.sent_at_ms);

const settled = (m: Message) => !m.outgoing || m.state === "delivered";

export function rows(messages: Message[], now: number, locale?: string): Row[] {
  const out: Row[] = [];
  messages.forEach((m, i) => {
    const prev = messages[i - 1];
    const next = messages[i + 1];
    if (!prev || startOfDay(prev.sent_at_ms) !== startOfDay(m.sent_at_ms)) {
      out.push({ kind: "day", key: `day-${m.id}`, label: dayLabel(m.sent_at_ms, now, locale) });
    }
    const last = !sameRun(m, next);
    out.push({ kind: "msg", key: m.id, m, cont: sameRun(prev, m), last, meta: last || !settled(m) || !!m.file });
  });
  return out;
}

/**
 * The messages that just arrived and may animate in: at most three, appended to what was shown before. [seen] is what
 * the conversation showed (null: it was just opened, so everything is history).
 */
export function arrivals(seen: string[] | null, messages: Message[]): Set<string> {
  if (!seen) return new Set();
  const known = new Set(seen);
  const fresh: string[] = [];
  for (let i = messages.length - 1; i >= 0 && !known.has(messages[i].id); i--) fresh.unshift(messages[i].id);
  return fresh.length <= 3 ? new Set(fresh) : new Set();
}

/** Within 4 rem of the end: a new message keeps the view at the bottom. */
export function atBottom(e: { scrollTop: number; clientHeight: number; scrollHeight: number }): boolean {
  return e.scrollHeight - e.clientHeight - e.scrollTop <= 64;
}
