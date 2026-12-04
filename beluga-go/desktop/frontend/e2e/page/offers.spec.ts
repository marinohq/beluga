// One press answers one offer, the one that was looked at.
import { expect, test, type Page } from "@playwright/test";
import { at_, bob, carol, emit, people, start } from "./people";

const contact = (p: Page, name: RegExp) => p.getByRole("navigation", { name: "Contacts" }).getByRole("button", { name });
async function offers(page: Page) {
  await start(page, { contacts: people, history: { [bob.short]: [], [carol.short]: [] } });
  await contact(page, /Bob/).click();
  for (let i = 1; i <= 4; i++) await emit(page, { type: "file.offer", transfer: `b${i}`, short: bob.short, name: `bob${i}.zip`, size: 5e7 });
  await emit(page, { type: "file.offer", transfer: "c1", short: carol.short, name: "carol.zip", size: 5e7 });
  // Past the 500 ms accidental-click guard so these tests exercise deliberate answers.
  await page.waitForTimeout(550);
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
  await page.waitForTimeout(100); // past Carol's offer guard (hold already waited ~510 ms)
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

test("Accept ignores a click in the same frame an offer appears, and works after", async ({ page }) => {
  await start(page, { contacts: people, history: { [bob.short]: [] } });
  await contact(page, /Bob/).click();
  // Click Accept the instant the offer card enters the DOM (same frame as it appears).
  await page.evaluate((short) => new Promise<void>((resolve) => {
    const obs = new MutationObserver(() => {
      const accept = document.querySelector<HTMLButtonElement>(".transfer button.primary");
      if (!accept) return;
      obs.disconnect();
      accept.click();
      resolve();
    });
    obs.observe(document.body, { childList: true, subtree: true });
    (window as unknown as { stub: { emit: (e: object) => void } }).stub.emit({
      type: "file.offer", transfer: "q1", short, name: "surprise.zip", size: 5e7,
    });
  }), bob.short);
  await page.waitForTimeout(100);
  expect(await answered(page)).toEqual([]);
  await expect(button(page, "Accept")).toBeVisible();
  // After the guard window (~500 ms), clicking Accept works normally.
  await page.waitForTimeout(450);
  await button(page, "Accept").click();
  await expect.poll(() => answered(page)).toEqual(["q1 yes"]);
  // Decline stays immediate even in the first frame.
  await page.evaluate((short) => new Promise<void>((resolve) => {
    const obs = new MutationObserver(() => {
      const decline = document.querySelector<HTMLButtonElement>('.transfer[data-id="q2"] button:not(.primary)');
      if (!decline) return;
      obs.disconnect();
      decline.click();
      resolve();
    });
    obs.observe(document.body, { childList: true, subtree: true });
    (window as unknown as { stub: { emit: (e: object) => void } }).stub.emit({
      type: "file.offer", transfer: "q2", short, name: "unwanted.zip", size: 5e7,
    });
  }), bob.short);
  await expect.poll(() => answered(page)).toEqual(["q1 yes", "q2 no"]);
});

test("executable offers warn, and failed transfers can be dismissed", async ({ page }) => {
  await start(page, { contacts: people, history: { [bob.short]: [] } });
  await contact(page, /Bob/).click();
  await emit(page, { type: "file.offer", transfer: "e1", short: bob.short, name: "setup.exe", size: 5e7 });
  await emit(page, { type: "file.offer", transfer: "e2", short: bob.short, name: "photos.zip", size: 5e7 });
  await expect(page.locator('.transfer[data-id="e1"]')).toContainText("Only accept files you expect.");
  await expect(page.locator('.transfer[data-id="e2"]')).not.toContainText("Only accept files you expect.");
  await emit(page, { type: "file.failed", transfer: "f1", short: bob.short, direction: "in", name: "movie.mkv", size: 5e7 });
  const failed = page.locator('.transfer[data-id="f1"]');
  await expect(failed).toContainText("try again automatically");
  await failed.getByRole("button", { name: "Dismiss movie.mkv" }).press("Enter");
  await expect(failed).toHaveCount(0);
  await page.waitForTimeout(100);
  await expect.poll(() => at_(page)).not.toBe("BODY"); // the keyboard moves a frame later
});

test("an offer pushed under the pointer by the next one is not taken (round 3 review)", async ({ page }) => {
  await start(page, { contacts: people, history: { [bob.short]: [] } });
  await contact(page, /Bob/).click();
  await emit(page, { type: "file.offer", transfer: "p1", short: bob.short, name: "first.zip", size: 5e7 });
  await page.waitForTimeout(700); // the first one is past its own guard
  await emit(page, { type: "file.offer", transfer: "p2", short: bob.short, name: "second.zip", size: 5e7 });
  // Both moved: whatever was under the pointer a moment ago is something else now.
  await page.evaluate(() => document.querySelectorAll<HTMLButtonElement>(".transfer button.primary").forEach((e) => e.click()));
  await page.waitForTimeout(100);
  expect(await answered(page)).toEqual([]);
  await page.waitForTimeout(550);
  await button(page, "Accept").click();
  await expect.poll(() => answered(page)).toEqual(["p1 yes"]);
  // The answer moved the second one's row on purpose: it can be answered at once.
  await button(page, "Accept").click();
  await expect.poll(() => answered(page)).toEqual(["p1 yes", "p2 yes"]);
});
