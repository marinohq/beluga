// A clicked notification opens its conversation: the app sends the contact's short ID.
import { expect, test, type Page } from "@playwright/test";
import { bob, carol, emit, msg, people, start } from "./people";

const click = (page: Page, short: string) => emit(page, { type: "notification.open", short });
const chat = (page: Page, name: string) => page.getByRole("heading", { name, exact: true });
const history = { [bob.short]: [msg({ text: "from Bob" })], [carol.short]: [msg({ contact: carol.short, text: "from Carol" })] };

test("a clicked notification opens its conversation, over another one and an idle dialog", async ({ page }) => {
  await start(page, { contacts: people, history });
  await click(page, carol.short);
  await expect(chat(page, "Carol")).toBeVisible();
  await expect(page.locator(".log")).toContainText("from Carol");
  await page.getByRole("button", { name: "Settings" }).click();
  await expect(page.getByRole("dialog")).toBeVisible();
  await click(page, bob.short);
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await expect(page.locator(".log")).toContainText("from Bob");
  await expect(page.locator("#draft")).toBeFocused();
});

test("typed words in a dialog are kept, and the conversation opens after it", async ({ page }) => {
  await start(page, { contacts: people, history });
  await click(page, bob.short);
  await page.getByRole("button", { name: "Add contact" }).click();
  const link = page.getByLabel("Invite link from your friend");
  await link.fill("beluga://invite/half");
  await click(page, carol.short);
  await page.waitForTimeout(400); // longer than a dialog takes to leave
  await expect(link).toHaveValue("beluga://invite/half");
  await expect(page.locator(".log")).toContainText("from Bob");
  await page.getByRole("dialog").getByRole("button", { name: "Close" }).click();
  await expect(page.locator(".log")).toContainText("from Carol");
});

test("a click before the contacts are loaded counts once they are", async ({ page }) => {
  await page.addInitScript((list) => {
    const w = window as unknown as { stub: object; loaded: () => void };
    w.stub = { contacts: new Promise((r) => (w.loaded = () => r(list))) };
  }, people);
  await page.goto("/");
  await expect(page.getByText("Loading…")).toBeAttached();
  await click(page, carol.short);
  await page.evaluate(() => (window as unknown as { loaded: () => void }).loaded());
  await expect(chat(page, "Carol")).toBeVisible();
});

test("an ID that names no contact does nothing", async ({ page }) => {
  await start(page, { contacts: people, history });
  await click(page, bob.short);
  await page.getByRole("button", { name: "Settings" }).click();
  await click(page, "eeee0000eeee0000");
  await page.waitForTimeout(400);
  await expect(page.getByRole("dialog")).toBeVisible();
  await expect(page.getByText("from Bob")).toBeVisible();
});
