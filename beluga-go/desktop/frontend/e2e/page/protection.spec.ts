// "Protect this computer" and the one-time recovery code: nothing the user does elsewhere may lose them.
import { expect, test, type Page } from "@playwright/test";
import { at_, bob, people, start } from "./people";
import type { Stub } from "./stub";

const CODE = "K7QD-2MXP-9WTR-FH4C-BE3N-8VYJ";
const drive = <T>(p: Page, fn: (s: Stub, arg: T) => unknown, arg?: T) =>
  p.evaluate(([f, a]) => new Function("s", "a", `return (${f})(s, a)`)((window as unknown as { stub: Stub }).stub, a), [fn.toString(), arg] as const);
const open = (p: Page, protection: string, more: object = {}) =>
  start(p, { contacts: people, history: { [bob.short]: [] }, protect: true, info: { name: "Alice", short: "a", protection, backup_made: true }, ...more });
test.use({ bypassCSP: true }); // "drive" builds functions
const code = (p: Page) => p.getByRole("dialog", { name: "Your recovery code" });
async function card(p: Page) {
  await p.getByRole("button", { name: "Settings" }).click();
  await p.getByRole("tab", { name: "Protection" }).click();
}
const save = async (p: Page) => {
  await card(p);
  await p.getByRole("button", { name: /Save a (new )?recovery file/ }).press("Enter");
  await drive(p, (s, c: string) => s.answerRecovery!({ code: c }), CODE);
  await expect(code(p)).toBeVisible();
};

test("nothing shows while the node reports nothing", async ({ page }) => {
  await open(page, "something new");
  await page.getByRole("button", { name: "Settings" }).click();
  await expect(page.getByRole("tab", { name: "Protection" })).toHaveCount(0);
  await expect(page.locator(".nudge")).toHaveCount(0);
  for (const protection of ["keyring", "none"]) {
    const p = await page.context().newPage();
    await open(p, protection, { protect: false });
    await card(p);
    await expect(p.locator(".protect-main button")).toHaveCount(0);
  }
});

test("the code holds", async ({ page, context }) => {
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  const logs: string[] = [];
  page.on("console", (m) => logs.push(m.text()));
  await open(page, "keyring");
  await save(page);
  expect(await drive(page, (s) => s.saved!.at(-1)!.change)).toEqual({ recovery_pending: true });
  expect(await at_(page)).toBe("Recovery code");
  // Escape again and again, a click outside, the tabs and × behind it, Enter on the code.
  for (let i = 0; i < 4; i++) await page.keyboard.press("Escape");
  await page.mouse.click(5, 5);
  await page.locator(".dialog.wide .icon-btn").click({ force: true, position: { x: 5, y: 5 } }).catch(() => {});
  await page.getByRole("tab", { name: "You", includeHidden: true }).click({ force: true, timeout: 500 }).catch(() => {});
  await page.keyboard.press("Enter");
  await expect(code(page)).toContainText(CODE);
  await expect(code(page).getByRole("alert")).toContainText("Write the code down first");
  // A browser that closes it on its own.
  for (let i = 0; i < 3; i++) {
    await code(page).evaluate((e) => (e as HTMLDialogElement).close());
    await expect(code(page)).toContainText(CODE);
    // close() queues the "close" event asynchronously while allow-discrete keeps the dialog visible.
    await expect.poll(() => code(page).evaluate((e) => e.matches(":modal")), { timeout: 2000 }).toBe(true);
  }
  expect(await page.locator("dialog[open]").count()).toBe(2); // Settings is still behind it
  await expect(page.locator('[role="tab"][aria-selected="true"]')).toHaveText("Protection");
  // Tab stays inside.
  for (let i = 0; i < 6; i++) {
    await page.keyboard.press("Tab");
    expect(await page.evaluate(() => document.activeElement === document.body || !!document.activeElement!.closest("dialog")?.textContent!.includes("recovery code"))).toBe(true);
  }
  await expect(code(page)).toContainText("Other apps on this computer can read what you copy");
  await code(page).getByRole("button", { name: "Copy" }).click();
  expect(await drive(page, (s) => s.copied)).toEqual([CODE]);
  await code(page).getByRole("button", { name: "I wrote it down" }).press("Enter");
  await expect(code(page)).toHaveCount(0);
  await expect(page.getByRole("dialog", { name: "Settings" })).toBeVisible();
  expect(await at_(page)).toBe("Save a new recovery file");
  expect(await drive(page, (s) => s.saved!.at(-1)!.change)).toEqual({ recovery_pending: false });
  const kept = await page.evaluate(() => JSON.stringify([{ ...localStorage }, { ...sessionStorage }, document.cookie, location.href]) + document.documentElement.outerHTML);
  expect(kept).not.toContain(CODE.slice(0, 9));
  expect(logs.join()).not.toContain(CODE.slice(0, 9));
});

test("closed with the code on screen: the next start says so, once answered never again", async ({ page }) => {
  await open(page, "keyring");
  await save(page);
  page.on("dialog", (d) => d.accept());
  await page.reload();
  const nudge = page.getByRole("complementary", { name: "Recovery file" });
  await expect(nudge).toContainText("Save a new recovery file");
  await expect(page.getByText(CODE.slice(0, 9))).toHaveCount(0);
  await nudge.getByRole("button", { name: "Not now" }).click();
  await expect(nudge).toHaveCount(0);
  await page.reload();
  await nudge.getByRole("button", { name: "Save a new one" }).click();
  await drive(page, (s) => s.answerRecovery!(null)); // the user closed the file dialog
  await expect(nudge).toBeVisible();
  await nudge.getByRole("button", { name: "Save a new one" }).click();
  await drive(page, (s, c: string) => s.answerRecovery!({ code: c }), CODE);
  await code(page).getByRole("button", { name: "I wrote it down" }).click();
  await expect(nudge).toHaveCount(0);
  await page.reload();
  await expect(page.getByRole("heading", { name: "Pick a contact" })).toBeVisible();
  await expect(nudge).toHaveCount(0);
});

test("working goes on behind tabs, closed dialogs and chats", async ({ page }) => {
  await open(page, "none");
  await expect(page.locator(".nudge")).toHaveCount(0); // no nagging
  await card(page);
  const c = page.getByRole("tabpanel");
  await c.getByRole("button", { name: "Protect this computer" }).press("Enter");
  expect(await at_(page)).toBe("Protect now");
  await page.keyboard.press("Enter");
  await drive(page, (s) => s.answerProtect!({ ok: false, needsPassphrase: true }));
  await expect(c.getByLabel("Passphrase")).toBeFocused();
  await page.keyboard.type("three calm whales");
  await page.keyboard.press("Tab");
  await page.keyboard.type("three calm");
  await expect(c.getByText("don't match yet")).toBeVisible();
  // Looking elsewhere keeps what was typed.
  await page.getByRole("tab", { name: "You" }).click();
  await page.getByRole("tab", { name: "Protection" }).click();
  await page.keyboard.press("Escape");
  await expect(page.locator("dialog")).toHaveCount(0);
  await expect(page.locator(".nudge")).toHaveCount(0); // it was seen: no nagging
  await card(page);
  await expect(c.getByLabel("Passphrase")).toHaveValue("three calm whales");
  await c.getByLabel("Again").fill("three calm whales");
  await page.keyboard.press("Enter");
  await expect(c.getByRole("progressbar")).toBeVisible();
  await page.keyboard.press("Escape");
  await page.keyboard.press("Escape");
  const notice = page.getByRole("complementary", { name: "Protection" });
  await expect(notice).toContainText("Leave Beluga open");
  await page.getByRole("navigation", { name: "Contacts" }).getByRole("button", { name: /Bob/ }).click();
  await expect(notice).toBeVisible();
  await drive(page, (s) => s.answerProtect!({ ok: false, message: "The disk is full.", unchanged: true }));
  await expect(notice).toContainText("The disk is full.");
  await notice.getByRole("button", { name: "Details" }).click();
  await expect(c).toContainText("Nothing changed.");
  await c.getByRole("button", { name: "Try again" }).click();
  await expect(c.getByLabel("Again")).toHaveValue("three calm whales");
  await c.getByRole("button", { name: "Protect now" }).click();
  await drive(page, (s) => s.answerProtect!({ ok: true, protection: { state: "passphrase", backupMade: false } }));
  await expect(c).toContainText("Done.");
  expect(await drive(page, (s) => s.protectCalls)).toEqual([undefined, "three calm whales", "three calm whales"]);
  expect(await page.evaluate(() => document.documentElement.outerHTML + JSON.stringify({ ...localStorage, ...sessionStorage }))).not.toContain("three calm");
  await page.keyboard.press("Escape");
  await card(page);
  await expect(c).toContainText("Protected with your passphrase");
});

test("first run on a computer that isn't protected", async ({ page }) => {
  await open(page, "none", { contacts: [], settings: { onboarded: false } });
  await expect(page.getByText("Anyone who can copy this computer's files can read your messages.")).toBeVisible();
  await expect(page.getByLabel("What should your friends call you?")).toBeFocused();
  await page.getByRole("button", { name: "Protect this computer" }).press("Enter");
  const d = page.getByRole("dialog", { name: "Protect this computer" });
  await d.getByRole("button", { name: "Protect now" }).click();
  await page.keyboard.press("Escape");
  await expect(page.locator(".welcome-protect")).toContainText("Locking your messages…");
  await drive(page, (s) => s.answerProtect!({ ok: true, protection: { state: "keyring", backupMade: false } }));
  await expect(page.locator(".welcome-protect")).toHaveText("Your messages are locked on this computer.");
  await expect(page.getByRole("button", { name: "Protect this computer" })).toHaveCount(0);
  for (const protection of ["something", "key_missing"]) {
    const p = await page.context().newPage();
    await open(p, protection, { contacts: [], settings: { onboarded: false } });
    await expect(p.locator(".welcome-protect")).toHaveCount(0);
  }
});

test("locked messages: try again, a passphrase, and the way back in", async ({ page }) => {
  await open(page, "key_missing");
  const c = page.getByRole("region", { name: "Protection" });
  await expect(c).toContainText("Your messages are locked");
  await expect(page.locator(".banner, .sidebar, .nudge")).toHaveCount(0); // no contacts to ask for, so no error either
  const retry = c.getByRole("button", { name: "Try again" });
  await expect(retry).toBeFocused();
  await expect(c.locator("input")).toHaveCount(0); // computer password first; passphrase behind its own disclosure
  // The computer's own password prompt took too long: nothing typed here.
  await page.keyboard.press("Enter");
  await expect(c).toContainText("Opening your messages…");
  await c.evaluate((e) => e.querySelector("form")?.requestSubmit()); // a second Enter
  await drive(page, (s) => s.answerUnlock!({ ok: false, locked: true }));
  await expect(c.getByRole("alert")).toHaveText("Still locked: this computer didn't give Beluga the key.");
  await expect(retry).toBeFocused();
  await c.getByRole("button", { name: "How to get back in" }).press("Enter");
  await expect(c).toContainText("restore it with its code");
  expect(await at_(page)).toBe("How to get back in");
  // Secondary disclosure for a Beluga passphrase.
  await c.getByRole("button", { name: "I have a passphrase" }).click();
  const pass = c.getByLabel("Beluga passphrase");
  await expect(pass).toBeFocused();
  await pass.fill("wrong words here");
  await retry.click();
  await drive(page, (s) => s.answerUnlock!({ ok: false, locked: true }));
  await expect(c.getByRole("alert")).toHaveText("That passphrase doesn't open them.");
  await expect(pass).toBeFocused();
  await retry.click();
  await drive(page, (s) => s.answerUnlock!({ ok: false, locked: false, message: "The node didn't start." }));
  await expect(c.getByRole("alert")).toHaveText("The node didn't start.");
  await pass.fill("three calm whales");
  await retry.click();
  await drive(page, (s) => s.answerUnlock!({ ok: true }, { protection: "passphrase", backup_made: true }));
  await expect(page.getByRole("navigation", { name: "Contacts" })).toContainText("Bob");
  expect(await drive(page, (s) => s.unlockCalls)).toEqual([undefined, "wrong words here", "wrong words here", "three calm whales"]);
  expect(await page.evaluate(() => document.documentElement.outerHTML + JSON.stringify({ ...localStorage, ...sessionStorage }))).not.toContain("three calm");
  await expect.poll(() => at_(page)).not.toBe("BODY"); // the keyboard moves a frame later
  // Without the binding there is no "Try again", only the explanation.
  const p = await page.context().newPage();
  await open(p, "key_missing", { protect: false });
  await expect(p.locator("main button")).toHaveText(["How to get back in"]);
  await p.close();
});

test("the titles of the card line up with its text", async ({ page }) => {
  for (const [state, title] of [["none", "Not protected"], ["keyring", "Protected"], ["key_missing", "Your messages are locked"]] as const) {
    const p = await page.context().newPage();
    await open(p, state);
    if (state !== "key_missing") await card(p);
    await p.waitForTimeout(250);
    const x = (l: ReturnType<typeof p.locator>) => l.evaluate((e) => Math.round(e.getBoundingClientRect().left + parseFloat(getComputedStyle(e).paddingLeft)));
    expect(await x(p.locator(".protect-main strong").first()), title).toBe(await x(p.locator(".protect-main p.small").first()));
    await p.close();
  }
});
