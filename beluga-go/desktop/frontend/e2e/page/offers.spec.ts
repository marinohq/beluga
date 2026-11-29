// QA S7: one press answers one offer, the one that was looked at.
import { expect, test, type Page } from "@playwright/test";
import { at_, bob, carol, emit, people, start } from "./people";

const contact = (p: Page, name: RegExp) => p.getByRole("navigation", { name: "Contacts" }).getByRole("button", { name });
async function offers(page: Page) {
  await start(page, { contacts: people, history: { [bob.short]: [], [carol.short]: [] } });
  await contact(page, /Bob/).click();
  for (let i = 1; i <= 4; i++) await emit(page, { type: "file.offer", transfer: `b${i}`, short: bob.short, name: `bob${i}.zip`, size: 5e7 });
  await emit(page, { type: "file.offer", transfer: "c1", short: carol.short, name: "carol.zip", size: 5e7 });
}
const answered = (p: Page) => p.evaluate(() => (window as unknown as { stub: { answered?: string[] } }).stub.answered ?? []);
const button = (p: Page, name: string, i = 0) => p.locator(".transfer").getByRole("button", { name }).nth(i);
/** Holds a key as a keyboard does: one keydown, then repeats. */
async function hold(p: Page, key: string, times = 12) {
  for (let i = 0; i < times; i++) {
    await p.keyboard.down(key);
    await p.waitForTimeout(30);
  }
  await p.keyboard.up(key);
  await p.waitForTimeout(150);
}

for (const [what, reply] of [["Accept", "yes"], ["Decline", "no"]] as const) {
  test(`${what}: a held Enter answers one`, async ({ page }) => {
    await offers(page);
    await button(page, what).focus();
    await hold(page, "Enter");
    expect(await answered(page)).toEqual([`b1 ${reply}`]);
    expect(await at_(page)).toContain("bob2.zip");
    expect(await page.evaluate(() => document.activeElement!.tagName)).toBe("LI");
    // Tab goes on to its buttons.
    await page.keyboard.press("Tab");
    expect(await at_(page)).toBe("Decline");
  });

  test(`${what}: presses in a row answer one`, async ({ page }) => {
    await offers(page);
    await button(page, what, 1).focus();
    for (const key of ["Enter", "Enter", "Space", "Enter"]) await page.keyboard.press(key);
    await page.waitForTimeout(150);
    expect(await answered(page)).toEqual([`b2 ${reply}`]);
    expect(await at_(page)).toContain("bob3.zip");
  });
}

test("a key that is still held answers nothing it is moved onto", async ({ page }) => {
  await offers(page);
  await button(page, "Accept").focus();
  await page.keyboard.down("Enter");
  for (let i = 0; i < 3; i++) {
    await button(page, "Accept").last().focus(); // as the page moving it there would
    await page.keyboard.down("Enter"); // a repeat
    await page.waitForTimeout(30);
  }
  await page.keyboard.up("Enter");
  await page.waitForTimeout(150);
  expect(await answered(page)).toEqual(["b1 yes"]);
  // It is the press that counts, so a new one answers.
  await button(page, "Accept").first().press("Enter");
  expect(await answered(page)).toEqual(["b1 yes", "b2 yes"]);
});

test("Accept and Decline in one moment: the first one counts", async ({ page }) => {
  await offers(page);
  await page.locator(".transfer").first().evaluate((e) => {
    const [no, yes] = e.querySelectorAll("button");
    yes.click();
    yes.click();
    no.click();
  });
  await page.waitForTimeout(150);
  expect(await answered(page)).toEqual(["b1 yes"]);
});

test("the last one: the composer, and nothing is sent or taken", async ({ page }) => {
  await offers(page);
  for (let i = 0; i < 3; i++) await button(page, "Decline").click();
  await button(page, "Accept").focus();
  await page.keyboard.press("Enter");
  await page.keyboard.press("Enter");
  await hold(page, "Enter");
  expect(await at_(page)).toBe("Message to Bob");
  expect((await answered(page)).length).toBe(4);
  await expect(page.locator(".msg")).toHaveCount(0);
  await expect(page.locator("#draft")).toHaveValue("");
  // Another contact's offer is still waiting; nothing looked at it.
  await contact(page, /Carol/).press("Enter");
  await hold(page, "Enter");
  expect((await answered(page)).length).toBe(4);
  await button(page, "Accept").focus();
  await page.keyboard.press("Enter");
  expect(await answered(page)).toContain("c1 yes");
});

test("a draft is never sent by it", async ({ page }) => {
  await offers(page);
  for (let i = 0; i < 3; i++) await button(page, "Decline").click();
  await page.locator("#draft").fill("not finished");
  await button(page, "Accept").focus();
  for (let i = 0; i < 3; i++) await page.keyboard.press("Enter");
  await hold(page, "Enter");
  expect(await at_(page)).toBe("Messages");
  await expect(page.locator("#draft")).toHaveValue("not finished");
  await expect(page.locator(".msg")).toHaveCount(0);
});

test("an answer that failed can be given again", async ({ page }) => {
  await offers(page);
  await page.evaluate(() => ((window as unknown as { stub: { failing: boolean } }).stub.failing = true));
  await button(page, "Accept").press("Enter");
  await expect(page.locator(".banner")).toContainText("The disk is full.");
  await expect(button(page, "Accept")).toBeEnabled();
  await page.evaluate(() => ((window as unknown as { stub: { failing: boolean } }).stub.failing = false));
  await button(page, "Accept").press("Enter");
  expect(await answered(page)).toEqual(["b1 yes"]);
});
