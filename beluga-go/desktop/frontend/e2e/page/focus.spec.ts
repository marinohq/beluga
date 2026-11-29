// T9: whatever goes away when it is used, the keyboard goes on from there.
import { expect, test, type Page } from "@playwright/test";
import { allKinds, at_, bob, carol, emit, people, start } from "./people";

const contacts = (p: Page) => p.getByRole("navigation", { name: "Contacts" });
async function chat(p: Page, more: object = {}) {
  await start(p, { contacts: people, history: { [bob.short]: allKinds() }, ...more });
  await contacts(p).getByRole("button", { name: /Bob/ }).press("Enter");
}
/** What has the keyboard once everything settled (dialogs fade for 120 ms). */
async function after(p: Page) {
  await p.waitForTimeout(250);
  return at_(p);
}

test("opening a chat is ready to write", async ({ page }) => {
  await chat(page);
  expect(await after(page)).toBe("Message to Bob");
  await contacts(page).getByRole("button", { name: /Carol/ }).click();
  expect(await after(page)).toBe("Message to Carol");
});

test("dialogs give the keyboard back", async ({ page }) => {
  await chat(page);
  await page.getByRole("button", { name: "Settings" }).press("Enter");
  await page.keyboard.press("Escape");
  expect(await after(page)).toBe("Settings");
  await page.getByRole("button", { name: "Invite", exact: true }).press("Enter");
  await page.getByRole("button", { name: "Close" }).press("Enter");
  expect(await after(page)).toBe("Invite");
  await page.getByRole("button", { name: "✓ Verified" }).press("Enter");
  await page.keyboard.press("Escape");
  expect(await after(page)).toContain("Verified");
  const menu = async (item: string) => {
    await page.getByRole("button", { name: "More" }).press("Enter");
    await page.getByRole("menuitem", { name: item }).press("Enter");
  };
  await menu("Rename");
  await page.getByLabel("Name", { exact: true }).fill("Bobby");
  await page.keyboard.press("Enter");
  expect(await after(page)).toBe("More");
  await menu("Remove");
  await page.getByRole("button", { name: "Keep" }).press("Enter");
  expect(await after(page)).toBe("More");
  await menu("Remove");
  await page.getByRole("button", { name: /^Remove/ }).press("Enter");
  expect(await after(page)).not.toBe("BODY"); // the conversation is gone
  await page.getByRole("button", { name: "Add contact" }).press("Enter");
  await page.getByLabel("Invite link from your friend").fill("beluga://invite/x");
  await page.getByLabel(/Name for them/).fill("Zoe");
  await page.getByRole("button", { name: "Add", exact: true }).press("Enter");
  expect(await after(page)).toBe("Message to Zoe");
});

test("banners, offers and retries", async ({ page }) => {
  await chat(page, { settings: { theme: "light", light_theme: "mine-gone" } });
  await emit(page, { type: "file.offer", transfer: "t1", short: bob.short, name: "a.zip", size: 5e7 });
  await page.getByRole("button", { name: "Decline" }).press("Enter");
  expect(await after(page)).not.toBe("BODY");
  await emit(page, { type: "file.offer", transfer: "t2", short: bob.short, name: "b.zip", size: 5e7 });
  await page.waitForTimeout(550);
  await page.getByRole("button", { name: "Accept" }).press("Enter");
  expect(await after(page)).not.toBe("BODY");
  const failed = page.locator(".msg.failed");
  await failed.getByRole("button", { name: "Retry" }).focus();
  const m = await page.evaluate((s) => (window as unknown as { stub: { history: Record<string, { state: string }[]> } }).stub.history[s].find((x) => x.state === "failed"), bob.short);
  await emit(page, { type: "chat.state", short: bob.short, message: { ...m, state: "sending" } });
  await expect(failed).toHaveCount(0);
  expect(await after(page)).not.toBe("BODY");
  // A failing save says so; its message can be dismissed.
  await page.evaluate(() => ((window as unknown as { stub: { failing: boolean } }).stub.failing = true));
  await page.getByRole("button", { name: "Settings" }).press("Enter");
  await page.getByLabel("Compact layout").press("Space");
  await expect(page.getByRole("dialog").getByRole("alert")).toContainText("The disk is full.");
  await expect(page.getByLabel("Compact layout")).not.toBeChecked();
  expect(await after(page)).toBe("Compact layout");
  // A theme that is gone shows as Beluga's, and so it does after a save that failed.
  await page.getByRole("radiogroup", { name: "Light theme" }).getByLabel("Lagoon", { exact: true }).evaluate((e) => (e as HTMLElement).click());
  await expect(page.getByRole("radiogroup", { name: "Light theme" }).getByLabel("Beluga light", { exact: true })).toBeChecked();
  await page.getByLabel("Square").focus();
  await page.keyboard.press("Space");
  expect(await after(page)).toBe("Square");
});

test("an error banner that is dismissed, and what it stood for", async ({ page }) => {
  await chat(page, { protect: true, info: { name: "A", short: "a", protection: "keyring", backup_made: false }, failing: true });
  await page.getByRole("complementary", { name: "Recovery file" }).getByRole("button", { name: "Not now" }).press("Enter");
  const banner = page.locator(".banner");
  await expect(banner).toContainText("The disk is full.");
  expect(await after(page)).toBe("Not now"); // it failed, so it is still there
  await banner.getByRole("button", { name: "Dismiss" }).press("Enter");
  await expect(banner).toHaveCount(0);
  expect(await after(page)).not.toBe("BODY");
});

test("the partner theme, and the welcome screens", async ({ page, context }) => {
  await chat(page, { settings: { light_theme: "catppuccin-latte" } });
  await page.getByRole("button", { name: "Settings" }).press("Enter");
  await page.getByRole("button", { name: /^use .* too$/ }).press("Enter");
  expect(await after(page)).not.toBe("BODY");
  expect(await page.evaluate(() => !!document.activeElement!.closest("dialog"))).toBe(true);
  const p = await context.newPage();
  await start(p, { contacts: [], settings: { onboarded: false } });
  await p.keyboard.press("Enter");
  expect(await after(p)).toBe("Add your first friend");
  await p.getByRole("button", { name: "Later" }).press("Enter");
  expect(await after(p)).not.toBe("BODY");
});

test("the reminder, and a click beside everything", async ({ page }) => {
  await chat(page, { protect: true, info: { name: "A", short: "a", protection: "keyring", backup_made: false } });
  const nudge = page.getByRole("complementary", { name: "Recovery file" });
  await nudge.getByRole("button", { name: "Not now" }).press("Enter");
  await expect(nudge).toHaveCount(0);
  expect(await after(page)).not.toBe("BODY");
  // On purpose: nothing pulls the keyboard back when something else on the page changes.
  await page.getByRole("button", { name: "Settings" }).focus();
  await page.locator(".contacts").click({ position: { x: 20, y: 400 } });
  expect(await after(page)).toBe("BODY");
  await emit(page, { type: "contact.presence", short: carol.short, online: true });
  expect(await after(page)).toBe("BODY");
  // Neither does a message that arrives while writing take it away.
  await page.getByLabel("Message to Bob").focus();
  await emit(page, { type: "chat.message", short: bob.short, message: { id: "x1", contact: bob.short, outgoing: false, text: "hi", sent_at_ms: Date.now(), state: "received" } });
  expect(await after(page)).toBe("Message to Bob");
});
