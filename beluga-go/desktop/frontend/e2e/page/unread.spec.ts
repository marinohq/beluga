// What counts as read: a conversation that is open, loaded, and in a window someone looks at.
import { expect, test, type Page } from "@playwright/test";
import { bob, carol, emit, msg, people, start } from "./people";

const contact = (p: Page, name: RegExp) => p.getByRole("navigation", { name: "Contacts" }).getByRole("button", { name });
const read = (p: Page) => p.evaluate(() => (window as unknown as { stub: { read?: string[] } }).stub.read ?? []);
/** The window is hidden, behind another one, or in front again. */
const look = (p: Page, on: boolean) =>
  p.evaluate((v) => {
    document.hasFocus = () => v;
    window.dispatchEvent(new Event(v ? "focus" : "blur"));
  }, on);
const arrives = (p: Page, unread = 1) => emit(p, { type: "chat.message", message: msg({ text: "hello" }), unread });

test("a message in the open conversation is read only while someone looks", async ({ page }) => {
  await start(page, { contacts: people, history: { [bob.short]: [msg()] } });
  await contact(page, /Bob/).click();
  await expect.poll(() => read(page)).toEqual([bob.short]);
  await arrives(page);
  await expect.poll(() => read(page)).toEqual([bob.short, bob.short]);
  await look(page, false);
  await arrives(page, 1);
  await arrives(page, 2);
  await expect(contact(page, /Bob.*2 unread/)).toBeVisible();
  expect(await read(page)).toHaveLength(2);
  await look(page, true);
  await expect(contact(page, /unread/)).toHaveCount(0);
  await expect.poll(() => read(page)).toHaveLength(3);
});

test("coming back with nothing new asks the node for nothing", async ({ page }) => {
  await start(page, { contacts: people, history: { [bob.short]: [msg()] } });
  await contact(page, /Bob/).click();
  await expect.poll(() => read(page)).toHaveLength(1);
  await look(page, false);
  await look(page, true);
  await page.waitForTimeout(100);
  expect(await read(page)).toHaveLength(1);
});

test("a conversation that couldn't be loaded stays unread", async ({ page }) => {
  await start(page, { contacts: [{ ...carol, unread: 4 }], history: {}, failing: true });
  await contact(page, /Carol.*4 unread/).click();
  await expect(page.locator(".banner")).toContainText("The node is busy.");
  expect(await read(page)).toEqual([]);
  await page.evaluate(() => ((window as unknown as { stub: { failing: boolean } }).stub.failing = false));
  await contact(page, /Carol/).click();
  await expect.poll(() => read(page)).toEqual([carol.short]);
});
