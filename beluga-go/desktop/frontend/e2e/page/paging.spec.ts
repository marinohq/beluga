// Older messages: they come by themselves near the top, the place stays, and a button does the same.
import { expect, test, type Page } from "@playwright/test";
import { bob, emit, msg, people, start } from "./people";

const many = (n: number) => Array.from({ length: n }, (_, i) => msg({ text: `number ${i} ` + "and some words ".repeat(i % 7), outgoing: i % 3 === 0, state: i % 3 ? "received" : "delivered" }));
async function open(page: Page, more: object = {}) {
  const all = many(900);
  await start(page, { contacts: people, history: { [bob.short]: all.slice(700) }, older: { [bob.short]: all.slice(0, 700) }, ...more } as never);
  await page.getByRole("navigation", { name: "Contacts" }).getByRole("button", { name: /Bob/ }).click();
  await expect(page.locator(".msg")).toHaveCount(200);
  await page.waitForTimeout(300);
}
const log = (p: Page) => p.locator(".log-scroll");
/** A message in view (the first one, or the one that says [text]) and where it is. */
const place = (p: Page, text = "") =>
  log(p).evaluate((e, t) => {
    const top = e.getBoundingClientRect().top;
    const m = [...e.querySelectorAll(".msg")].find((x) => (t ? x.querySelector(".bubble")!.textContent === t : x.getBoundingClientRect().top >= top))!;
    return { text: m.querySelector(".bubble")!.textContent!, at: m.getBoundingClientRect().top - top };
  }, text);
/** It didn't move (a scroll position is a whole pixel, the rest may be rounded). */
const still = async (p: Page, before: { text: string; at: number }, what = "the place") => expect(Math.abs((await place(p, before.text)).at - before.at), what).toBeLessThanOrEqual(1);
const asked = (p: Page) => p.evaluate(() => (window as unknown as { stub: { asked?: string[] } }).stub.asked?.length ?? 0);
const button = (p: Page) => p.getByRole("button", { name: "Show older messages" });

test("near the top the next page comes, and the place stays", async ({ page }) => {
  await open(page);
  expect(await asked(page), "nothing is loaded at the end").toBe(0);
  for (const [count, total] of [[1, 400], [2, 600], [3, 800], [4, 900]]) {
    await log(page).evaluate((e) => (e.scrollTop = 200));
    const before = await place(page);
    await expect(page.locator(".msg")).toHaveCount(total);
    expect(await asked(page)).toBe(count);
    await still(page, before, `page ${count}`);
    await page.waitForTimeout(100);
    await still(page, before, `page ${count}, later`);
  }
  await expect(button(page)).toHaveCount(0);
  await log(page).evaluate((e) => (e.scrollTop = 0));
  await expect(page.locator(".msg").first()).toContainText("number 0 ");
  await page.waitForTimeout(150);
  expect(await asked(page)).toBe(4);
  // In order, once each.
  const n = await page.locator(".msg .bubble").evaluateAll((es) => es.map((e) => Number(/number (\d+)/.exec(e.textContent!)![1])));
  expect(n).toEqual(Array.from({ length: 900 }, (_, i) => i));
  // Nothing of it counts as new, or moves.
  await expect(page.locator(".new-pill, .msg.arrive")).toHaveCount(0);
});

test("the button, with the keyboard, while a message arrives", async ({ page }) => {
  await open(page, { slow: 200 });
  await button(page).focus(); // brings it into view, which is near the top
  await expect(page.getByRole("button", { name: "Loading older messages…" })).toBeVisible();
  await page.keyboard.press("Enter"); // asked already
  await emit(page, { type: "chat.message", short: bob.short, message: msg({ text: "number 900 just now" }) });
  const before = await place(page);
  await expect(page.locator(".msg")).toHaveCount(401);
  await still(page, before);
  expect(await asked(page)).toBe(1);
  await expect(page.locator(".new-pill")).toContainText("1 new message");
  await expect(page.getByRole("log")).toHaveAttribute("aria-live", "off");
  await expect(page.getByRole("log")).toHaveAttribute("aria-live", "polite");
  expect(await page.evaluate(() => document.activeElement?.className)).toContain("log-scroll");
});

test("a failed page says so, and only the button tries again", async ({ page }) => {
  await open(page);
  await page.evaluate(() => ((window as unknown as { stub: { failing: boolean } }).stub.failing = true));
  await log(page).evaluate((e) => (e.scrollTop = 0));
  await expect(page.locator(".banner")).toContainText("The node is busy.");
  await log(page).evaluate((e) => (e.scrollTop = 60));
  await page.waitForTimeout(200);
  expect(await asked(page)).toBe(1);
  await page.evaluate(() => ((window as unknown as { stub: { failing: boolean } }).stub.failing = false));
  await button(page).press("Enter");
  await expect(page.locator(".msg")).toHaveCount(400);
  expect(await asked(page)).toBe(2);
});

test("a short conversation offers nothing", async ({ page }) => {
  await start(page, { contacts: people, history: { [bob.short]: many(3) } });
  await page.getByRole("navigation", { name: "Contacts" }).getByRole("button", { name: /Bob/ }).click();
  await expect(page.locator(".msg")).toHaveCount(3);
  await expect(button(page)).toHaveCount(0);
});

test("a long conversation draws its end first, and the rest when it is reached", async ({ page }) => {
  await start(page, { contacts: people, history: { [bob.short]: many(1000) }, older: { [bob.short]: many(100) } } as never);
  const opening = () => page.getByRole("navigation", { name: "Contacts" }).getByRole("button", { name: /Bob/ }).click();
  await opening();
  const msgs = page.locator(".msg");
  await expect(msgs).toHaveCount(200);
  await expect(msgs.last()).toContainText("number 999 ");
  await page.waitForTimeout(300);
  expect(await log(page).evaluate((e) => Math.round(e.scrollHeight - e.clientHeight - e.scrollTop))).toBeLessThanOrEqual(2);
  await log(page).evaluate((e) => (e.scrollTop = 200));
  const before = await place(page);
  await expect(msgs).toHaveCount(400);
  await still(page, before);
  // New ones come below, and nothing above goes away for them.
  await emit(page, { type: "chat.message", short: bob.short, message: msg({ text: "number 1000 just now" }) });
  await expect(msgs).toHaveCount(401);
  await expect(page.locator(".new-pill")).toContainText("1 new message");
  await still(page, before);
  for (const total of [601, 801, 1001]) {
    await log(page).evaluate((e) => (e.scrollTop = 100));
    await expect(msgs).toHaveCount(total);
  }
  expect(await asked(page)).toBe(0);
  const n = await page.locator(".msg .bubble").evaluateAll((es) => es.map((e) => Number(/number (\d+)/.exec(e.textContent!)![1])));
  expect(n).toEqual(Array.from({ length: 1001 }, (_, i) => i));
  await log(page).evaluate((e) => (e.scrollTop = 0)); // only now the node is asked
  await expect(msgs).toHaveCount(1101);
  expect(await asked(page)).toBe(1);
  await expect(page.locator(".msg.arrive")).toHaveCount(1); // the one that came, nothing that was only drawn
  await page.getByRole("navigation", { name: "Contacts" }).getByRole("button", { name: /Carol/ }).click();
  await opening();
  await expect(msgs).toHaveCount(200);
  await expect(msgs.last()).toContainText("just now");
});

test("what is here already is drawn without the node, and without scroll anchoring", async ({ page }) => {
  await start(page, { contacts: people, history: { [bob.short]: many(500) } });
  await page.getByRole("navigation", { name: "Contacts" }).getByRole("button", { name: /Bob/ }).click();
  await expect(page.locator(".msg")).toHaveCount(200);
  await page.waitForTimeout(300);
  await log(page).evaluate((e) => (e.style.overflowAnchor = "none")); // as WebKit
  for (const total of [400, 500]) {
    await log(page).evaluate((e) => (e.scrollTop = 200));
    const before = await place(page);
    await expect(page.locator(".msg")).toHaveCount(total);
    await still(page, before, `${total}`);
  }
  await expect(button(page)).toHaveCount(0);
  // The button is there as long as there is more, and does it too.
  await page.getByRole("navigation", { name: "Contacts" }).getByRole("button", { name: /Carol/ }).click();
  await page.getByRole("navigation", { name: "Contacts" }).getByRole("button", { name: /Bob/ }).click();
  await expect(page.locator(".msg")).toHaveCount(200);
  await button(page).evaluate((e) => (e as HTMLElement).click());
  await expect(page.locator(".msg")).toHaveCount(400);
});

test("a page that comes for a conversation opened again stays above", async ({ page }) => {
  await open(page, { slow: 1500 });
  await log(page).evaluate((e) => (e.scrollTop = 0));
  await expect(page.getByRole("button", { name: "Loading older messages…" })).toBeVisible();
  const contacts = page.getByRole("navigation", { name: "Contacts" });
  // Enough came meanwhile that not all of it is drawn.
  for (let i = 0; i < 3; i++) await emit(page, { type: "chat.message", short: bob.short, message: msg({ text: `late ${i}` }) });
  await contacts.getByRole("button", { name: /Carol/ }).click();
  await contacts.getByRole("button", { name: /Bob/ }).click();
  await expect(page.locator(".msg")).toHaveCount(200);
  // While the slow node page is still in flight, hidden local messages come first, so the button must NOT say "Loading…".
  const olderBtn = page.locator(".older");
  await expect(olderBtn).toHaveCount(1);
  expect(await olderBtn.textContent(), "what is here comes first").toContain("Show older messages");
  expect(await olderBtn.getAttribute("aria-busy")).toBe("false");
  const first = await page.locator(".msg .bubble").first().textContent();
  await page.waitForTimeout(1600); // the page is here
  await expect(page.locator(".msg")).toHaveCount(200);
  expect(await page.locator(".msg .bubble").first().textContent()).toBe(first);
  await expect(page.locator(".msg").last()).toContainText("late 2");
});

test("a page with nothing new was the last one", async ({ page }) => {
  await open(page);
  await page.evaluate((s) => {
    const w = window as unknown as { stub: { older: Record<string, unknown[]> } };
    w.stub.older[s] = Array.from({ length: 300 }, () => null);
  }, bob.short);
  await log(page).evaluate((e) => (e.scrollTop = 0));
  await expect.poll(() => asked(page)).toBe(1);
  await expect(page.locator(".older")).toHaveCount(0);
  await expect(page.locator(".msg")).toHaveCount(200);
  await expect(page.locator(".banner")).toHaveCount(0);
});

test("a contact removed while a page is on its way stays gone", async ({ page }) => {
  await open(page, { slow: 400 });
  await log(page).evaluate((e) => (e.scrollTop = 0));
  await expect(page.getByRole("button", { name: "Loading older messages…" })).toBeVisible();
  await emit(page, { type: "contact.removed", contact: bob });
  await page.waitForTimeout(600);
  await emit(page, { type: "contact.added", contact: bob }); // invited again: a new conversation
  await emit(page, { type: "chat.message", short: bob.short, message: msg({ text: "hello again" }) });
  await page.evaluate((s) => ((window as unknown as { stub: { history: Record<string, unknown[]> } }).stub.history[s] = []), bob.short);
  await page.getByRole("navigation", { name: "Contacts" }).getByRole("button", { name: /Bob/ }).click();
  await page.waitForTimeout(200);
  await expect(page.locator(".msg .bubble")).toHaveText(["hello again"]);
});
