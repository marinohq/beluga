// Made-up people and messages for the page tests.
import type { Page } from "@playwright/test";
import type { Contact, Message } from "../../src/lib/chat";
import type { Stub } from "./stub";

export const bob: Contact = { node_id: "b", short: "bbbb0000bbbb0000", name: "Bob", verified: true, online: true };
export const carol: Contact = { node_id: "c", short: "cccc0000cccc0000", name: "Carol", verified: false, online: false };
export const dora: Contact = { node_id: "d", short: "dddd0000dddd0000", name: "Dora", verified: true, online: false };
export const people = [bob, carol, dora];
const at = Date.now() - 36e5;
let n = 0;
export const msg = (more: Partial<Message> = {}): Message => ({
  id: `m${++n}`, contact: bob.short, outgoing: false, text: `message ${n}`, sent_at_ms: at + n * 2e5, state: "received", ...more,
});
export const mine = (more: Partial<Message> = {}) => msg({ outgoing: true, state: "delivered", ...more });
const file = (name: string, size = 3 << 20) => ({ name, size, mime: "application/pdf" });
/** One of every kind of row. */
export const allKinds = (): Message[] => [
  msg({ sent_at_ms: at - 2 * 864e5, text: "from before" }),
  msg({ text: "a plain message" }),
  mine({ text: "an answer" }),
  mine({ text: "one that waits", state: "pending" }),
  msg({ text: "", file: file("notes.pdf") }),
  mine({ text: "", file: file("plan.pdf"), state: "waiting" }),
  mine({ text: "", file: file("broken.pdf"), state: "failed" }),
  mine({ text: "", file: file("sent.pdf"), state: "delivered" }),
];

export async function start(page: Page, stub: Omit<Stub, "emit">): Promise<void> {
  await page.addInitScript((s) => ((window as unknown as { stub: object }).stub = s), stub as never);
  await page.goto("/");
}
export const emit = (page: Page, e: object) => page.evaluate((ev) => (window as unknown as { stub: { emit: (e: object) => void } }).stub.emit(ev), e);
/** What has the keyboard, in words. */
export const at_ = (page: Page) =>
  page.evaluate(() => {
    const a = document.activeElement as HTMLElement | null;
    if (!a || a === document.body) return "BODY";
    return a.getAttribute("aria-label") || (a as HTMLInputElement).labels?.[0]?.textContent?.trim() || a.textContent?.trim().replace(/\s+/g, " ") || a.tagName;
  });
