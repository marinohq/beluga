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
